package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"dgxodrive/internal/store"
)

type shareView struct {
	ID               string `json:"id"`
	Username         string `json:"username"`
	Display          string `json:"displayName"`
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
	CreatedAt        int64  `json:"createdAt"`
}

func legacyRoleName(role string) string {
	if role == "editor" {
		return "write"
	}
	return "read"
}

func viewShare(sh *store.Share) shareView {
	return shareView{ID: sh.ID, Username: sh.Username, Display: sh.Display,
		Role: sh.Permission, Permission: legacyRoleName(sh.Permission),
		RestrictDownload: sh.RestrictDownload, CreatedAt: sh.CreatedAt}
}

func viewShares(shares []*store.Share) []shareView {
	out := make([]shareView, 0, len(shares))
	for _, sh := range shares {
		out = append(out, viewShare(sh))
	}
	return out
}

type nodeSettingsView struct {
	AllowEditorShare bool `json:"allowEditorShare"`
	RestrictDownload bool `json:"restrictDownload"`
}

func viewSettings(n *store.Node) nodeSettingsView {
	return nodeSettingsView{AllowEditorShare: n.AllowEditorShare,
		RestrictDownload: n.RestrictDownload}
}

func parseRole(role, permission string) string {
	r, p := store.NormalizeRole(role), store.NormalizeRole(permission)
	if role != "" && r == "" {
		return ""
	}
	if permission != "" && p == "" {
		return ""
	}
	if r != "" && p != "" && r != p {
		return ""
	}
	if r != "" {
		return r
	}
	return p
}

func (s *Server) handleListShares(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	canShare, level, err := s.resolver().CanShare(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat daftar berbagi.")
		return
	}
	if !level.CanRead() {
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
		return
	}
	settings := viewSettings(node)
	if canShare {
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
		groupShares, err := s.st().GroupSharesOfNode(node.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "Gagal memuat daftar berbagi.")
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"shares": viewShares(shares), "links": viewLinks(links),
			"groupShares": viewGroupShares(groupShares),
			"settings":    settings, "canShare": true})
		return
	}
	own, err := s.st().ShareFor(node.ID, user.ID)
	if errors.Is(err, store.ErrNotFound) {
		writeJSON(w, http.StatusOK, map[string]any{
			"shares": []shareView{}, "links": []linkView{}, "groupShares": []groupShareView{},
			"settings": settings, "canShare": false})
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat daftar berbagi.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"shares": viewShares([]*store.Share{own}), "links": []linkView{}, "groupShares": []groupShareView{},
		"settings": settings, "canShare": false})
}

type createShareReq struct {
	Username         string `json:"username"`
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
}

func (s *Server) createShare(w http.ResponseWriter, r *http.Request,
	node *store.Node, actor store.Actor) {
	var req createShareReq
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
	grantee, err := s.st().UserByUsername(strings.TrimSpace(req.Username))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Pengguna itu tidak ditemukan.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membagikan item.")
		return
	}
	if disabled, err := s.st().UserDisabled(grantee.ID); err != nil || disabled {
		writeErr(w, http.StatusNotFound, "Pengguna itu tidak ditemukan.")
		return
	}
	if grantee.ID == node.OwnerID || grantee.ID == actor.UserID {
		writeErr(w, http.StatusBadRequest, "Item ini sudah milik pengguna itu.")
		return
	}
	share, err := s.st().UpsertShareAs(node.ID, grantee.ID, role,
		req.RestrictDownload, actor)
	if err != nil {
		s.storeErr(w, err, "Gagal membagikan item.")
		return
	}
	s.audit(r, "share_created", "nodeId", node.ID, "shareId", share.ID,
		"role", role, "actor", actor.CreatedBy())
	writeJSON(w, http.StatusCreated, map[string]any{"share": viewShare(share)})
}

func (s *Server) handleCreateShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	canShare, level, err := s.resolver().CanShare(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membagikan item.")
		return
	}
	if !level.CanRead() {
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
		return
	}
	if node.ParentID == "" {
		writeErr(w, http.StatusBadRequest, "Root drive tidak bisa dibagikan.")
		return
	}
	if !canShare {
		writeErr(w, http.StatusForbidden,
			"Pemilik membatasi siapa yang bisa membagikan item ini.")
		return
	}
	s.createShare(w, r, node, store.UserActor(user.ID))
}

func (s *Server) handleDeleteShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)

	if err := s.st().DeleteShare(r.PathValue("id"), user.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Berbagi tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal mencabut berbagi.")
		return
	}
	s.audit(r, "share_revoked", "shareId", r.PathValue("id"), "actor", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type patchSettingsReq struct {
	AllowEditorShare *bool `json:"allowEditorShare"`
	RestrictDownload *bool `json:"restrictDownload"`
}

func (s *Server) handlePatchSettings(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	var req patchSettingsReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if req.AllowEditorShare == nil && req.RestrictDownload == nil {
		writeErr(w, http.StatusBadRequest, "Tidak ada pengaturan yang diubah.")
		return
	}
	updated, err := s.st().UpdateNodeSettings(node.ID, user.ID,
		req.AllowEditorShare, req.RestrictDownload)
	if err != nil {
		s.storeErr(w, err, "Gagal mengubah pengaturan berbagi.")
		return
	}
	s.audit(r, "node_settings_updated", "nodeId", node.ID, "actor", user.ID,
		"allowEditorShare", updated.AllowEditorShare,
		"restrictDownload", updated.RestrictDownload)
	writeJSON(w, http.StatusOK, map[string]any{"settings": viewSettings(updated)})
}

func (s *Server) handleSearchUsers(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > maxSearchQueryRunes {
		writeErr(w, http.StatusBadRequest, "Kata pencarian terlalu panjang.")
		return
	}
	type lite struct {
		Username    string `json:"username"`
		DisplayName string `json:"displayName"`
	}
	out := []lite{}
	nodeID := strings.TrimSpace(r.URL.Query().Get("nodeId"))
	if nodeID != "" {
		node, err := s.st().NodeByID(nodeID)
		if err != nil {
			s.nodeErr(w, err)
			return
		}
		canShare, level, err := s.resolver().CanShare(user.ID, node)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "Pencarian pengguna gagal.")
			return
		}
		if !level.CanRead() {
			writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
			return
		}
		if !canShare {
			writeErr(w, http.StatusForbidden,
				"Pemilik membatasi siapa yang bisa membagikan item ini.")
			return
		}
	}
	if utf8.RuneCountInString(q) < 2 {
		writeJSON(w, http.StatusOK, map[string]any{"users": out})
		return
	}
	users, err := s.st().SearchUsersForShare(q, user.ID, nodeID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Pencarian pengguna gagal.")
		return
	}
	for _, u := range users {
		out = append(out, lite{u.Username, u.DisplayName})
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}
