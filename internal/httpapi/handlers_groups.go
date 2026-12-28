package httpapi

import (
	"errors"
	"net/http"

	"dgxodrive/internal/store"
)

func (s *Server) handleAdminListGroups(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	groups, err := s.st().ListGroups()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat grup.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": groups})
}

type groupReq struct {
	Name string `json:"name"`
}

func (s *Server) handleAdminCreateGroup(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req groupReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	group, err := s.st().CreateGroup(req.Name)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "Nama grup itu sudah dipakai.")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeErr(w, http.StatusBadRequest, "Nama grup harus 1-80 karakter.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membuat grup.")
		return
	}
	s.audit(r, "admin_create_group", "actorId", admin.ID, "groupId", group.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"group": group})
}

func (s *Server) handleAdminPatchGroup(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req groupReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	group, err := s.st().RenameGroup(r.PathValue("id"), req.Name)
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Grup tidak ditemukan.")
		return
	}
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "Nama grup itu sudah dipakai.")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeErr(w, http.StatusBadRequest, "Nama grup harus 1-80 karakter.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengubah grup.")
		return
	}
	s.audit(r, "admin_rename_group", "actorId", admin.ID, "groupId", group.ID)
	writeJSON(w, http.StatusOK, map[string]any{"group": group})
}

func (s *Server) handleAdminDeleteGroup(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	if err := s.st().DeleteGroup(r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Grup tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal menghapus grup.")
		return
	}
	s.audit(r, "admin_delete_group", "actorId", admin.ID,
		"groupId", r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminListGroupMembers(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	members, err := s.st().GroupMembers(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Grup tidak ditemukan.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat anggota grup.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"members": members})
}

type addMemberReq struct {
	UserID   string `json:"userId"`
	Username string `json:"username"`
}

func (s *Server) handleAdminAddGroupMember(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req addMemberReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	userID := req.UserID
	if userID == "" && req.Username != "" {
		user, err := s.st().UserByUsername(req.Username)
		if err != nil {
			writeErr(w, http.StatusNotFound, "Pengguna itu tidak ditemukan.")
			return
		}
		userID = user.ID
	}
	if userID == "" {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if err := s.st().AddGroupMember(r.PathValue("id"), userID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Grup atau pengguna tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal menambah anggota grup.")
		return
	}
	s.audit(r, "admin_group_add_member", "actorId", admin.ID,
		"groupId", r.PathValue("id"), "userId", userID)
	members, err := s.st().GroupMembers(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat anggota grup.")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"members": members})
}

func (s *Server) handleAdminRemoveGroupMember(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	err := s.st().RemoveGroupMember(r.PathValue("id"), r.PathValue("userId"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Anggota grup tidak ditemukan.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengeluarkan anggota grup.")
		return
	}
	s.audit(r, "admin_group_remove_member", "actorId", admin.ID,
		"groupId", r.PathValue("id"), "userId", r.PathValue("userId"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleListGroups(w http.ResponseWriter, r *http.Request) {
	groups, err := s.st().ListGroups()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat grup.")
		return
	}
	type groupRef struct {
		ID   string `json:"id"`
		Name string `json:"name"`
	}
	out := make([]groupRef, 0, len(groups))
	for _, g := range groups {
		out = append(out, groupRef{ID: g.ID, Name: g.Name})
	}
	writeJSON(w, http.StatusOK, map[string]any{"groups": out})
}

type groupShareView struct {
	ID               string `json:"id"`
	GroupID          string `json:"groupId"`
	GroupName        string `json:"groupName"`
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
	CreatedAt        int64  `json:"createdAt"`
}

func viewGroupShare(gs *store.GroupShare) groupShareView {
	return groupShareView{
		ID: gs.ID, GroupID: gs.GroupID, GroupName: gs.GroupName,
		Role: gs.Permission, Permission: legacyRoleName(gs.Permission),
		RestrictDownload: gs.RestrictDownload, CreatedAt: gs.CreatedAt,
	}
}

func viewGroupShares(shares []*store.GroupShare) []groupShareView {
	out := make([]groupShareView, 0, len(shares))
	for _, gs := range shares {
		out = append(out, viewGroupShare(gs))
	}
	return out
}

func (s *Server) handleListGroupShares(w http.ResponseWriter, r *http.Request) {
	node := s.shareManagerNode(w, r)
	if node == nil {
		return
	}
	shares, err := s.st().GroupSharesOfNode(node.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat daftar berbagi grup.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"groupShares": viewGroupShares(shares)})
}

type createGroupShareReq struct {
	GroupID          string `json:"groupId"`
	Role             string `json:"role"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
}

func (s *Server) handleCreateGroupShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node := s.shareManagerNode(w, r)
	if node == nil {
		return
	}
	var req createGroupShareReq
	if err := readJSON(w, r, &req); err != nil || req.GroupID == "" {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	role := parseRole(req.Role, req.Permission)
	if role == "" {
		writeErr(w, http.StatusBadRequest,
			"Peran harus viewer, commenter, atau editor.")
		return
	}
	share, err := s.st().UpsertGroupShareAs(node.ID, req.GroupID, role,
		req.RestrictDownload, store.UserActor(user.ID))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Grup tidak ditemukan.")
		return
	}
	if err != nil {
		s.storeErr(w, err, "Gagal membagikan item ke grup.")
		return
	}
	s.audit(r, "group_share_created", "nodeId", node.ID,
		"shareId", share.ID, "groupId", share.GroupID,
		"role", role, "actor", user.ID)
	writeJSON(w, http.StatusCreated, map[string]any{
		"groupShare": viewGroupShare(share)})
}

func (s *Server) handleDeleteGroupShare(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	err := s.st().DeleteGroupShareAs(r.PathValue("id"), store.UserActor(user.ID))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "Berbagi grup tidak ditemukan.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mencabut berbagi grup.")
		return
	}
	s.audit(r, "group_share_revoked", "shareId", r.PathValue("id"),
		"actor", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
