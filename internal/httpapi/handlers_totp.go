package httpapi

import (
	"errors"
	"net/http"
	"time"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

const totpIssuer = "DGXO Drive"

type mfaState struct {
	Pending        bool `json:"pending"`
	EnrollRequired bool `json:"enrollRequired"`
	Enabled        bool `json:"enabled"`
	Required       bool `json:"required"`
}

func (s *Server) mfaStateFor(user *store.User, sess *store.Session) mfaState {
	enabled, _ := s.st().TOTPEnabled(user.ID)
	required := s.policy().RequireTOTP
	state := mfaState{Enabled: enabled, Required: required}
	if sess != nil && sess.MFAPending {
		state.Pending = true
		state.EnrollRequired = required && !enabled
	}
	return state
}

func mfaPendingAllowed(r *http.Request, user *store.User, s *Server) bool {
	switch r.Method + " " + r.URL.Path {
	case "POST /api/logout", "GET /api/totp/status", "GET /api/me":
		return true
	}
	enabled, err := s.st().TOTPEnabled(user.ID)
	if err != nil {
		return false
	}
	if enabled {
		return r.Method == http.MethodPost && r.URL.Path == "/api/totp/verify"
	}
	if s.policy().RequireTOTP {
		return r.Method == http.MethodPost &&
			(r.URL.Path == "/api/totp/enroll" || r.URL.Path == "/api/totp/confirm")
	}

	return false
}

func (s *Server) handleTOTPStatus(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	enabled, err := s.st().TOTPEnabled(user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	remaining, err := s.st().BackupCodesRemaining(user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	state := s.mfaStateFor(user, currentSession(r))
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":              enabled,
		"backupCodesRemaining": remaining,
		"required":             state.Required,
		"pending":              state.Pending,
		"enrollRequired":       state.EnrollRequired,
	})
}

type totpPasswordReq struct {
	Password string `json:"password"`
	Code     string `json:"code"`
}

func (s *Server) handleTOTPEnroll(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var req totpPasswordReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		s.audit(r, "totp_enroll_failed", "userId", user.ID)
		writeErr(w, http.StatusUnauthorized, "Password saat ini salah.")
		return
	}
	secret, err := s.st().BeginTOTPEnrollment(user.ID)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict,
			"Verifikasi dua langkah sudah aktif; matikan dulu untuk mendaftar ulang.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memulai pendaftaran.")
		return
	}
	s.audit(r, "totp_enroll_started", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"secret":     secret,
		"otpauthUrl": auth.OTPAuthURL(totpIssuer, user.Username, secret),
	})
}

func (s *Server) handleTOTPConfirm(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var req totpPasswordReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if res := s.limiter.Allow("totp|"+user.ID, 10, 5*time.Minute); !res.Allowed {
		writeRateLimited(w, res)
		return
	}
	codes, err := s.st().ConfirmTOTP(user.ID, req.Code)
	if errors.Is(err, store.ErrInvalidInput) {
		s.audit(r, "totp_confirm_failed", "userId", user.ID)
		writeErr(w, http.StatusBadRequest, "Kode tidak valid atau pendaftaran kedaluwarsa.")
		return
	}
	if errors.Is(err, store.ErrConflict) || errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusConflict, "Tidak ada pendaftaran yang menunggu konfirmasi.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengaktifkan verifikasi dua langkah.")
		return
	}
	s.limiter.Reset("totp|" + user.ID)
	if sess := currentSession(r); sess != nil && sess.MFAPending {
		s.st().ClearSessionMFAPending(sess.TokenHash)
	}
	s.audit(r, "totp_enabled", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]any{"backupCodes": codes})
}

func (s *Server) handleTOTPVerify(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	sess := currentSession(r)
	var req totpPasswordReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if res := s.limiter.Allow("totp|"+user.ID, 10, 5*time.Minute); !res.Allowed {
		writeRateLimited(w, res)
		return
	}
	ok, err := s.st().VerifyTOTP(user.ID, req.Code)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	if !ok {
		s.audit(r, "totp_verify_failed", "userId", user.ID)
		writeErr(w, http.StatusUnauthorized, "Kode verifikasi salah.")
		return
	}
	s.limiter.Reset("totp|" + user.ID)
	if sess != nil && sess.MFAPending {
		cleared, err := s.st().ClearSessionMFAPending(sess.TokenHash)
		if err != nil || !cleared {
			writeErr(w, http.StatusUnauthorized, "Sesi habis, masuk lagi ya.")
			return
		}
	}
	s.audit(r, "totp_verify_success", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": s.viewUser(user), "mfa": s.mfaStateFor(user, nil)})
}

func (s *Server) handleTOTPDisable(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var req totpPasswordReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if s.policy().RequireTOTP {
		writeErr(w, http.StatusForbidden,
			"Admin mewajibkan verifikasi dua langkah; tidak bisa dimatikan.")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		s.audit(r, "totp_disable_failed", "userId", user.ID)
		writeErr(w, http.StatusUnauthorized, "Password saat ini salah.")
		return
	}
	if res := s.limiter.Allow("totp|"+user.ID, 10, 5*time.Minute); !res.Allowed {
		writeRateLimited(w, res)
		return
	}
	ok, err := s.st().VerifyTOTP(user.ID, req.Code)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	if !ok {
		s.audit(r, "totp_disable_failed", "userId", user.ID)
		writeErr(w, http.StatusUnauthorized, "Kode verifikasi salah.")
		return
	}
	if err := s.st().DisableTOTP(user.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusConflict, "Verifikasi dua langkah belum aktif.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal mematikan verifikasi dua langkah.")
		return
	}
	s.audit(r, "totp_disabled", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleAdminResetTOTP(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	user := s.adminTarget(w, r)
	if user == nil {
		return
	}
	if err := s.st().ResetTOTP(user.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengatur ulang verifikasi dua langkah.")
		return
	}
	if user.ID != admin.ID {
		s.st().DeleteUserSessions(user.ID)
	}
	s.audit(r, "admin_reset_totp", "actorId", admin.ID, "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
