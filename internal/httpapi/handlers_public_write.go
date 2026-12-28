package httpapi

import (
	"errors"
	"net/http"

	"dgxodrive/internal/access"
	"dgxodrive/internal/store"
)

func (s *Server) publicMutation(w http.ResponseWriter, r *http.Request) *publicCtx {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "Permintaan lintas situs ditolak.")
		return nil
	}
	return s.resolvePublic(w, r)
}

func requirePublicEditor(w http.ResponseWriter, pc *publicCtx) bool {
	if !pc.level.CanWrite() {
		writeErr(w, http.StatusForbidden,
			"Tautan ini hanya untuk melihat atau berkomentar.")
		return false
	}
	return true
}

func (s *Server) handlePublicCreateFolder(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil || !requirePublicEditor(w, pc) {
		return
	}
	var req createFolderReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if !store.ValidNodeName(req.Name) {
		writeErr(w, http.StatusBadRequest, "Nama folder tidak valid.")
		return
	}
	parent, _, _, _ := s.publicNode(w, pc, req.ParentID)
	if parent == nil {
		return
	}
	if parent.Kind != "folder" {
		writeErr(w, http.StatusNotFound, publicNotFoundMsg)
		return
	}
	node, err := s.st().CreateFolderAs(parent.OwnerID, parent.ID, req.Name, pc.actor)
	if err != nil {
		s.storeErr(w, err, "Gagal membuat folder.")
		return
	}
	s.audit(r, "public_folder_created", "linkId", pc.link.ID,
		"nodeId", node.ID, "role", pc.level.RoleName())
	writeJSON(w, http.StatusCreated, map[string]any{
		"node": s.publicViewFresh(pc, node)})
}

func (s *Server) handlePublicUpload(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil || !requirePublicEditor(w, pc) {
		return
	}
	resolve := func(parentID string) (*store.Node, access.Level, error) {
		node := pc.root
		if parentID != "" && parentID != pc.root.ID {
			loaded, err := s.st().NodeByID(parentID)
			if err != nil {
				return nil, access.None, store.ErrNotFound
			}
			node = loaded
		}
		if node.Kind != "folder" {
			return nil, access.None, store.ErrNotFound
		}
		level, _, _, err := s.st().ActorAccess(pc.actor, node)
		if err != nil || level == store.LevelNone {
			return nil, access.None, store.ErrNotFound
		}
		return node, access.Level(level), nil
	}
	node, ok := s.uploadCore(w, r, pc.actor, "link:"+pc.link.ID, resolve)
	if !ok {
		return
	}
	s.audit(r, "public_upload", "linkId", pc.link.ID, "nodeId", node.ID,
		"role", pc.level.RoleName())
	writeJSON(w, http.StatusCreated, map[string]any{
		"node": s.publicViewFresh(pc, node)})
}

func (s *Server) handlePublicPatchNode(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil || !requirePublicEditor(w, pc) {
		return
	}
	node, _, _, _ := s.publicNode(w, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	if node.ID == pc.root.ID {
		writeErr(w, http.StatusForbidden,
			"Item utama tautan tidak bisa diganti nama atau dipindah.")
		return
	}
	var req patchNodeReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if req.Name != nil && !store.ValidNodeName(*req.Name) {
		writeErr(w, http.StatusBadRequest, "Nama tidak valid.")
		return
	}
	var targetID *string
	if req.ParentID != nil {
		target, _, _, _ := s.publicNode(w, pc, *req.ParentID)
		if target == nil {
			return
		}
		if target.Kind != "folder" {
			writeErr(w, http.StatusNotFound, publicNotFoundMsg)
			return
		}
		targetID = &target.ID
	}
	mime := ""
	if req.Name != nil && node.Kind == "file" {
		mime = mimeOf(*req.Name)
	}
	if err := s.st().PatchNodeAs(node.ID, pc.actor, req.Name, mime, targetID); err != nil {
		s.storeErr(w, err, "Gagal mengubah item.")
		return
	}
	fresh, err := s.st().NodeByID(node.ID)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	s.audit(r, "public_node_patched", "linkId", pc.link.ID, "nodeId", node.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"node": s.publicViewFresh(pc, fresh)})
}

func (s *Server) handlePublicTrashNode(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil || !requirePublicEditor(w, pc) {
		return
	}
	node, _, _, _ := s.publicNode(w, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	if node.ID == pc.root.ID {
		writeErr(w, http.StatusForbidden,
			"Item utama tautan tidak bisa dihapus lewat tautan.")
		return
	}
	if err := s.st().TrashNodeAs(node.ID, pc.actor); err != nil {
		s.storeErr(w, err, "Gagal memindah ke sampah.")
		return
	}
	s.audit(r, "public_node_trashed", "linkId", pc.link.ID, "nodeId", node.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePublicListComments(w http.ResponseWriter, r *http.Request) {
	pc := s.resolvePublic(w, r)
	if pc == nil {
		return
	}
	node, _, _, _ := s.publicNode(w, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	s.listComments(w, node, "")
}

func (s *Server) handlePublicCreateComment(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil {
		return
	}
	if !pc.level.CanComment() {
		writeErr(w, http.StatusForbidden,
			"Tautan ini hanya untuk melihat, belum bisa berkomentar.")
		return
	}
	node, _, _, _ := s.publicNode(w, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	var req createCommentReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	name, ok := guestName(req.DisplayName)
	if !ok {
		writeErr(w, http.StatusBadRequest, "Nama tampil tidak valid.")
		return
	}
	s.addComment(w, r, node, pc.actor, name, req)
}

func (s *Server) publicShareManager(w http.ResponseWriter, r *http.Request,
	pc *publicCtx, nodeID string) *store.Node {
	node, _, _, canShare := s.publicNode(w, pc, nodeID)
	if node == nil {
		return nil
	}
	if node.ParentID == "" {
		writeErr(w, http.StatusBadRequest, "Root drive tidak bisa dibagikan.")
		return nil
	}
	if !canShare {
		writeErr(w, http.StatusForbidden,
			"Pemilik membatasi siapa yang bisa membagikan item ini.")
		return nil
	}
	return node
}

func (s *Server) handlePublicListShares(w http.ResponseWriter, r *http.Request) {
	pc := s.resolvePublic(w, r)
	if pc == nil {
		return
	}
	node := s.publicShareManager(w, r, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	shares, err := s.st().SharesOfNode(node.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat daftar berbagi.")
		return
	}
	links, err := s.st().LinksOfNode(node.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat daftar berbagi.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shares": viewShares(shares), "links": viewLinks(links),
		"settings": viewSettings(node), "canShare": true})
}

func (s *Server) handlePublicCreateShare(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil {
		return
	}
	node := s.publicShareManager(w, r, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	s.createShare(w, r, node, pc.actor)
}

func (s *Server) handlePublicDeleteShare(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil {
		return
	}
	if err := s.st().DeleteShareAs(r.PathValue("shareId"), pc.actor); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Berbagi tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal mencabut berbagi.")
		return
	}
	s.audit(r, "share_revoked", "shareId", r.PathValue("shareId"),
		"actor", pc.actor.CreatedBy())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePublicListLinks(w http.ResponseWriter, r *http.Request) {
	pc := s.resolvePublic(w, r)
	if pc == nil {
		return
	}
	node := s.publicShareManager(w, r, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	links, err := s.st().LinksOfNode(node.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat tautan.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"links": viewLinks(links), "settings": viewSettings(node)})
}

func (s *Server) handlePublicCreateLink(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil {
		return
	}
	node := s.publicShareManager(w, r, pc, r.PathValue("id"))
	if node == nil {
		return
	}
	s.createLink(w, r, node, pc.actor)
}

func (s *Server) handlePublicPatchLink(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil {
		return
	}
	s.patchLink(w, r, r.PathValue("linkId"), pc.actor)
}

func (s *Server) handlePublicDeleteLink(w http.ResponseWriter, r *http.Request) {
	pc := s.publicMutation(w, r)
	if pc == nil {
		return
	}
	s.deleteLink(w, r, r.PathValue("linkId"), pc.actor)
}
