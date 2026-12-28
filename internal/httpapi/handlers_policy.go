package httpapi

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

func (s *Server) policy() store.Policy {
	p, err := s.st().GetPolicy()
	if err != nil {

		return store.Policy{MinPasswordLength: 8, AllowPublicLinks: false}
	}
	return p
}

func (s *Server) passwordMeetsPolicy(password string) string {
	min := s.policy().MinPasswordLength
	if min < auth.MinPasswordBytes {
		min = auth.MinPasswordBytes
	}
	if len(password) < min || len(password) > auth.MaxPasswordBytes {
		return fmt.Sprintf("Password harus %d-72 byte.", min)
	}
	return ""
}

func (s *Server) handleAdminGetPolicy(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": s.policy()})
}

func (s *Server) handleAdminPutPolicy(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req store.Policy
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if err := store.ValidatePolicy(req); err != nil {
		writeErr(w, http.StatusBadRequest,
			"Kebijakan tidak valid: password minimal 8-72, masa tautan 0-3650 hari, kuota tidak negatif.")
		return
	}
	if err := s.st().SetPolicy(req); err != nil {
		if errors.Is(err, store.ErrInvalidInput) {
			writeErr(w, http.StatusBadRequest, "Kebijakan tidak valid.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal menyimpan kebijakan.")
		return
	}
	s.audit(r, "admin_set_policy", "actorId", admin.ID,
		"minPasswordLength", req.MinPasswordLength,
		"allowPublicLinks", req.AllowPublicLinks,
		"maxLinkExpiryDays", req.MaxLinkExpiryDays,
		"requireTotp", req.RequireTOTP,
		"defaultQuotaBytes", req.DefaultQuotaBytes)
	writeJSON(w, http.StatusOK, map[string]any{"policy": s.policy()})
}

func (s *Server) checkLinkCreatePolicy(expiresAt int64) string {
	p := s.policy()
	if !p.AllowPublicLinks {
		return "Tautan publik dimatikan oleh admin."
	}
	return checkLinkExpiry(p, expiresAt)
}

func checkLinkExpiry(p store.Policy, expiresAt int64) string {
	if p.MaxLinkExpiryDays <= 0 {
		return ""
	}
	if expiresAt == 0 {
		return fmt.Sprintf(
			"Tautan wajib punya masa berlaku, maksimal %d hari.",
			p.MaxLinkExpiryDays)
	}
	limit := time.Now().Unix() + int64(p.MaxLinkExpiryDays)*24*3600
	if expiresAt > limit {
		return fmt.Sprintf(
			"Masa berlaku tautan maksimal %d hari.", p.MaxLinkExpiryDays)
	}
	return ""
}

func (s *Server) handleAdminHealth(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	report, err := s.st().Health()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memeriksa kesehatan sistem.")
		return
	}
	add := func(id, level, message, action string) {
		report.Checks = append(report.Checks, store.HealthCheck{
			ID: id, Level: level, Message: message, Action: action})
	}
	if s.cfg.SecureCookies {
		add("secure-cookies", "ok", "Session cookies are Secure.", "")
	} else {
		add("secure-cookies", "warning",
			"Session cookies are not Secure (loopback development mode).",
			"Enable DRIVE_SECURE_COOKIES behind TLS before exposing the drive.")
	}
	if s.cfg.TLSEnabled {
		add("tls", "ok", "The listener terminates TLS.", "")
	} else {
		add("tls", "warning", "The listener serves plain HTTP.",
			"Terminate TLS here (DRIVE_TLS_CERT/DRIVE_TLS_KEY) or at a trusted proxy.")
	}
	count, _ := s.st().CountUsers()
	if s.cfg.AllowLANSetup && count == 0 {
		add("lan-setup", "warning",
			"First-run setup is open to the LAN without a token.",
			"Finish setup now, then turn off DRIVE_SETUP_ALLOW_LAN.")
	} else if s.cfg.AllowLANSetup {
		add("lan-setup", "warning",
			"DRIVE_SETUP_ALLOW_LAN is still on after setup.",
			"Turn it off; it only matters before the first account exists.")
	} else {
		add("lan-setup", "ok", "LAN setup without a token is off.", "")
	}
	p := s.policy()
	if p.AllowPublicLinks {
		add("public-links", "ok",
			"Public links are allowed by policy.", "")
	} else {
		add("public-links", "ok",
			"Public links are disabled by policy; existing links still work until revoked or expired.", "")
	}
	if p.RequireTOTP {
		missing := 0
		if users, err := s.st().ListUsers(); err == nil {
			for _, u := range users {
				if !u.IsAdmin {
					continue
				}
				if disabled, err := s.st().UserDisabled(u.ID); err == nil && disabled {
					continue
				}
				if enabled, err := s.st().TOTPEnabled(u.ID); err == nil && !enabled {
					missing++
				}
			}
		}
		if missing > 0 {
			add("admin-totp", "warning",
				fmt.Sprintf("%d active admin(s) have no second factor while policy requires one.", missing),
				"Have them enroll at next login; the login flow already forces enrollment.")
		} else {
			add("admin-totp", "ok",
				"Every active admin has a second factor.", "")
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"health": report})
}
