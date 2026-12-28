package httpapi

import (
	"errors"
	"net/http"
	"strings"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

type linkView struct {
	ID               string `json:"id"`
	Label            string `json:"label"`
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
	ExpiresAt        int64  `json:"expiresAt,omitempty"`
	CreatedAt        int64  `json:"createdAt"`
}

func viewLink(l *store.PublicLink) linkView {
	return linkView{ID: l.ID, Label: l.Label, Role: l.Permission,
		Permission:       legacyRoleName(l.Permission),
		RestrictDownload: l.RestrictDownload, ExpiresAt: l.ExpiresAt,
		CreatedAt: l.CreatedAt}
}

func viewLinks(links []*store.PublicLink) []linkView {
	out := make([]linkView, 0, len(links))
	for _, l := range links {
		out = append(out, viewLink(l))
	}
	return out
}

type createLinkReq struct {
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	Label            string `json:"label"`
	RestrictDownload bool   `json:"restrictDownload"`
	ExpiresAt        *int64 `json:"expiresAt"`
}

func (s *Server) createLink(w http.ResponseWriter, r *http.Request,
	node *store.Node, actor store.Actor) {
	var req createLinkReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	role := parseRole(req.Role, req.Permission)
	if role == "" {
		writeErr(w, http.StatusBadRequest,
			"Peran harus viewer, commenter, atau editor.")
		return
	}
	var expiresAt int64
	if req.ExpiresAt != nil {
		expiresAt = *req.ExpiresAt
	}
	if msg := s.checkLinkCreatePolicy(expiresAt); msg != "" {
		writeErr(w, http.StatusForbidden, msg)
		return
	}
	token := auth.NewToken()
	link, err := s.st().CreatePublicLink(node.ID, auth.TokenHash(token), role,
		strings.TrimSpace(req.Label), req.RestrictDownload, expiresAt, actor)
	if err != nil {
		s.storeErr(w, err, "Gagal membuat tautan.")
		return
	}
	s.audit(r, "link_created", "nodeId", node.ID, "linkId", link.ID,
		"role", role, "actor", actor.CreatedBy())
	writeJSON(w, http.StatusCreated, map[string]any{
		"link":  viewLink(link),
		"token": token,
		"path":  "/api/public/" + token,
	})
}

type patchLinkReq struct {
	Role             *string `json:"role"`
	Permission       *string `json:"permission"`
	Label            *string `json:"label"`
	RestrictDownload *bool   `json:"restrictDownload"`
	ExpiresAt        *int64  `json:"expiresAt"`
}

func (s *Server) patchLink(w http.ResponseWriter, r *http.Request,
	linkID string, actor store.Actor) {
	var req patchLinkReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	var role *string
	if req.Role != nil || req.Permission != nil {
		roleVal, permVal := "", ""
		if req.Role != nil {
			roleVal = *req.Role
		}
		if req.Permission != nil {
			permVal = *req.Permission
		}
		parsed := parseRole(roleVal, permVal)
		if parsed == "" {
			writeErr(w, http.StatusBadRequest,
				"Peran harus viewer, commenter, atau editor.")
			return
		}
		role = &parsed
	}
	if req.ExpiresAt != nil {
		if msg := checkLinkExpiry(s.policy(), *req.ExpiresAt); msg != "" {
			writeErr(w, http.StatusForbidden, msg)
			return
		}
	}
	link, err := s.st().UpdatePublicLink(linkID, role, req.Label,
		req.RestrictDownload, req.ExpiresAt, actor)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Tautan tidak ditemukan.")
			return
		}
		s.storeErr(w, err, "Gagal mengubah tautan.")
		return
	}
	s.audit(r, "link_updated", "linkId", link.ID, "role", link.Permission,
		"actor", actor.CreatedBy())
	writeJSON(w, http.StatusOK, map[string]any{"link": viewLink(link)})
}

func (s *Server) deleteLink(w http.ResponseWriter, r *http.Request,
	linkID string, actor store.Actor) {
	if err := s.st().DeletePublicLink(linkID, actor); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Tautan tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal mencabut tautan.")
		return
	}
	s.audit(r, "link_revoked", "linkId", linkID, "actor", actor.CreatedBy())
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) shareManagerNode(w http.ResponseWriter, r *http.Request) *store.Node {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return nil
	}
	canShare, level, err := s.resolver().CanShare(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat item.")
		return nil
	}
	if !level.CanRead() {
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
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

func (s *Server) handleListLinks(w http.ResponseWriter, r *http.Request) {
	node := s.shareManagerNode(w, r)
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

func (s *Server) handleCreateLink(w http.ResponseWriter, r *http.Request) {
	node := s.shareManagerNode(w, r)
	if node == nil {
		return
	}
	s.createLink(w, r, node, store.UserActor(currentUser(r).ID))
}

func (s *Server) handlePatchLink(w http.ResponseWriter, r *http.Request) {
	s.patchLink(w, r, r.PathValue("id"), store.UserActor(currentUser(r).ID))
}

func (s *Server) handleDeleteLink(w http.ResponseWriter, r *http.Request) {
	s.deleteLink(w, r, r.PathValue("id"), store.UserActor(currentUser(r).ID))
}
