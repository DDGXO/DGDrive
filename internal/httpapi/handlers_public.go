package httpapi

import (
	"net/http"
	"strings"

	"dgxodrive/internal/access"
	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

const publicNotFoundMsg = "Tautan tidak ditemukan."

type publicCtx struct {
	link     *store.PublicLink
	root     *store.Node
	actor    store.Actor
	level    access.Level
	restrict bool
	canShare bool
}

func (s *Server) resolvePublic(w http.ResponseWriter, r *http.Request) *publicCtx {
	w.Header().Set("Referrer-Policy", "no-referrer")
	token := r.PathValue("token")
	if len(token) < 32 || len(token) > 128 || strings.ContainsAny(token, "/\\ \t") {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil
	}
	link, err := s.st().PublicLinkByTokenHash(auth.TokenHash(token))
	if err != nil {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil
	}
	root, err := s.st().NodeByID(link.NodeID)
	if err != nil || root.ParentID == "" {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil
	}
	if disabled, err := s.st().UserDisabled(root.OwnerID); err != nil || disabled {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil
	}
	actor := store.LinkActor(link.ID)
	level, restrict, canShare, err := s.st().ActorAccess(actor, root)
	if err != nil || level == store.LevelNone {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil
	}
	return &publicCtx{link: link, root: root, actor: actor,
		level: access.Level(level), restrict: restrict, canShare: canShare}
}

func (s *Server) publicNode(w http.ResponseWriter, pc *publicCtx,
	id string) (*store.Node, access.Level, bool, bool) {
	node := pc.root
	if id != "" && id != pc.root.ID {
		loaded, err := s.st().NodeByID(id)
		if err != nil {
			writeErr(w, http.StatusNotFound, publicNotFoundMsg)
			return nil, access.None, false, false
		}
		node = loaded
	}
	level, restrict, canShare, err := s.st().ActorAccess(pc.actor, node)
	if err != nil || level == store.LevelNone {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil, access.None, false, false
	}
	return node, access.Level(level), restrict, canShare
}

func (s *Server) publicView(pc *publicCtx, n *store.Node,
	level access.Level, restrict bool) nodeView {
	ownerName := ""
	if owner, err := s.st().UserByID(n.OwnerID); err == nil {
		ownerName = owner.DisplayName
	}
	view := makeNodeView(n, ownerName, level, restrict, false)

	if n.ID == pc.root.ID {
		view.ParentID = ""
	}
	return view
}

func (s *Server) publicViewFresh(pc *publicCtx, n *store.Node) nodeView {
	level, restrict, _, err := s.st().ActorAccess(pc.actor, n)
	if err != nil {
		return s.publicView(pc, n, pc.level, pc.restrict)
	}
	return s.publicView(pc, n, access.Level(level), restrict)
}

func (s *Server) publicChildren(pc *publicCtx, folder *store.Node,
	level access.Level, restrict bool) []nodeView {
	children, err := s.st().Children(folder.ID)
	if err != nil {
		return []nodeView{}
	}
	out := make([]nodeView, 0, len(children))
	for _, child := range children {
		childRestrict := restrict || (level < access.Editor && child.RestrictDownload)
		out = append(out, s.publicView(pc, child, level, childRestrict))
	}
	return out
}

func (s *Server) publicBreadcrumb(pc *publicCtx, folder *store.Node) []crumb {
	chain, err := s.st().Ancestors(folder)
	if err != nil {
		return []crumb{}
	}
	crumbs := []crumb{}
	inside := false
	for _, anc := range chain {
		if anc.ID == pc.root.ID {
			inside = true
		}
		if inside {
			crumbs = append(crumbs, crumb{ID: anc.ID, Name: anc.Name})
		}
	}
	return crumbs
}

func (s *Server) publicMeta(pc *publicCtx) map[string]any {
	return map[string]any{
		"role":             pc.level.RoleName(),
		"permission":       pc.level.LegacyName(),
		"label":            pc.link.Label,
		"expiresAt":        pc.link.ExpiresAt,
		"restrictDownload": pc.restrict,
		"canDownload":      !pc.restrict,
		"canComment":       pc.level.CanComment(),
		"canEdit":          pc.level.CanWrite(),
		"canShare":         pc.canShare,
	}
}

func (s *Server) handlePublicRoot(w http.ResponseWriter, r *http.Request) {
	pc := s.resolvePublic(w, r)
	if pc == nil {
		return
	}
	resp := s.publicMeta(pc)
	resp["node"] = s.publicView(pc, pc.root, pc.level, pc.restrict)
	resp["nodes"] = []nodeView{}
	resp["breadcrumb"] = s.publicBreadcrumb(pc, pc.root)
	if pc.root.Kind == "folder" {
		resp["nodes"] = s.publicChildren(pc, pc.root, pc.level, pc.restrict)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handlePublicList(w http.ResponseWriter, r *http.Request) {
	pc := s.resolvePublic(w, r)
	if pc == nil {
		return
	}
	folder, level, restrict, _ := s.publicNode(w, pc, r.URL.Query().Get("parent"))
	if folder == nil {
		return
	}
	if folder.Kind != "folder" {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return
	}
	resp := s.publicMeta(pc)
	resp["folder"] = s.publicView(pc, folder, level, restrict)
	resp["nodes"] = s.publicChildren(pc, folder, level, restrict)
	resp["breadcrumb"] = s.publicBreadcrumb(pc, folder)
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) publicFile(w http.ResponseWriter, r *http.Request) (*publicCtx, *store.Node, bool) {
	pc := s.resolvePublic(w, r)
	if pc == nil {
		return nil, nil, false
	}
	node, _, restrict, _ := s.publicNode(w, pc, r.PathValue("id"))
	if node == nil {
		return nil, nil, false
	}
	if node.Kind != "file" || node.BlobID == "" {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return nil, nil, false
	}
	return pc, node, restrict
}

func (s *Server) handlePublicDownload(w http.ResponseWriter, r *http.Request) {
	_, node, restrict := s.publicFile(w, r)
	if node == nil {
		return
	}
	s.serveDownload(w, r, node, restrict)
}

func (s *Server) handlePublicContent(w http.ResponseWriter, r *http.Request) {
	_, node, restrict := s.publicFile(w, r)
	if node == nil {
		return
	}
	s.serveContent(w, r, node, restrict)
}

func (s *Server) handlePublicThumb(w http.ResponseWriter, r *http.Request) {
	_, node, _ := s.publicFile(w, r)
	if node == nil {
		return
	}
	s.serveThumb(w, r, node)
}
