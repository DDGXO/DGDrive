package httpapi

import (
	"errors"
	"net/http"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

func (s *Server) requireAdmin(w http.ResponseWriter, r *http.Request) *store.User {
	user := currentUser(r)
	if !user.IsAdmin {
		writeErr(w, http.StatusForbidden, "Hanya admin yang bisa melakukan ini.")
		return nil
	}
	return user
}

func (s *Server) handleAdminListUsers(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	users, err := s.st().ListUsers()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat pengguna.")
		return
	}
	out := []userView{}
	for _, u := range users {
		out = append(out, s.viewUser(u))
	}
	writeJSON(w, http.StatusOK, map[string]any{"users": out})
}

type createUserReq struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Password    string `json:"password"`
	IsAdmin     bool   `json:"isAdmin"`
	QuotaBytes  int64  `json:"quotaBytes"`
}

func (s *Server) handleAdminCreateUser(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req createUserReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	displayName, msg := s.validateNewAccount(req.Username, req.DisplayName, req.Password)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if req.QuotaBytes < 0 {
		writeErr(w, http.StatusBadRequest, "Kuota tidak boleh negatif.")
		return
	}
	quota := req.QuotaBytes
	if quota == 0 {

		quota = s.policy().DefaultQuotaBytes
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	user, err := s.st().CreateUser(req.Username, displayName, hash, req.IsAdmin, quota)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "Username itu sudah dipakai.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membuat pengguna.")
		return
	}
	s.audit(r, "admin_create_user", "actorId", admin.ID, "userId", user.ID, "username", user.Username)
	writeJSON(w, http.StatusCreated, map[string]any{"user": s.viewUser(user)})
}

type patchUserReq struct {
	QuotaBytes *int64 `json:"quotaBytes"`
}

func (s *Server) handleAdminPatchUser(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req patchUserReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if req.QuotaBytes != nil && *req.QuotaBytes < 0 {
		writeErr(w, http.StatusBadRequest, "Kuota tidak boleh negatif.")
		return
	}
	user, err := s.st().UserByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "Pengguna tidak ditemukan.")
		return
	}
	if req.QuotaBytes != nil {
		if err := s.st().SetQuota(user.ID, *req.QuotaBytes); err != nil {
			writeErr(w, http.StatusInternalServerError, "Gagal mengubah kuota.")
			return
		}
		s.audit(r, "admin_set_quota", "actorId", admin.ID, "userId", user.ID,
			"quotaBytes", *req.QuotaBytes)
		user, err = s.st().UserByID(user.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"user": s.viewUser(user)})
}

func (s *Server) adminTarget(w http.ResponseWriter, r *http.Request) *store.User {
	user, err := s.st().UserByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "Pengguna tidak ditemukan.")
		return nil
	}
	return user
}

func (s *Server) handleAdminDisableUser(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	if r.PathValue("id") == admin.ID {
		writeErr(w, http.StatusBadRequest, "Admin tidak bisa menonaktifkan akun sendiri.")
		return
	}
	user := s.adminTarget(w, r)
	if user == nil {
		return
	}
	if err := s.st().SetUserDisabled(user.ID, true); err != nil {
		if errors.Is(err, store.ErrLastAdmin) {
			writeErr(w, http.StatusBadRequest,
				"Admin aktif terakhir tidak bisa dinonaktifkan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal menonaktifkan pengguna.")
		return
	}
	s.audit(r, "admin_disable_user", "actorId", admin.ID, "userId", user.ID, "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]any{"user": s.viewUser(user)})
}

func (s *Server) handleAdminEnableUser(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	user := s.adminTarget(w, r)
	if user == nil {
		return
	}
	if err := s.st().SetUserDisabled(user.ID, false); err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengaktifkan pengguna.")
		return
	}
	s.audit(r, "admin_enable_user", "actorId", admin.ID, "userId", user.ID, "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]any{"user": s.viewUser(user)})
}

type resetPasswordReq struct {
	Password string `json:"password"`
}

func (s *Server) handleAdminResetPassword(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	if r.PathValue("id") == admin.ID {
		writeErr(w, http.StatusBadRequest,
			"Password sendiri diganti lewat menu Ganti password.")
		return
	}
	var req resetPasswordReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if msg := s.passwordMeetsPolicy(req.Password); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	user := s.adminTarget(w, r)
	if user == nil {
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	if err := s.st().SetUserPassword(user.ID, hash); err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengatur ulang password.")
		return
	}
	if _, err := s.st().DeleteUserSessions(user.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	s.audit(r, "admin_reset_password", "actorId", admin.ID, "userId", user.ID, "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminRevokeSessions(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	user := s.adminTarget(w, r)
	if user == nil {
		return
	}
	if _, err := s.st().DeleteUserSessions(user.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	s.audit(r, "admin_revoke_sessions", "actorId", admin.ID, "userId", user.ID, "username", user.Username)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
