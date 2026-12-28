package httpapi

import (
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

const (
	sessionCookie = "drive_session"
	csrfCookie    = "drive_csrf"
	defaultQuota  = 15 << 30
)

func sessionPolicy(remember bool) (ttl, idle time.Duration) {
	if remember {
		return time.Duration(store.SessionTTLSeconds) * time.Second,
			time.Duration(store.SessionIdleSeconds) * time.Second
	}
	return time.Duration(store.ShortSessionTTLSeconds) * time.Second,
		time.Duration(store.ShortSessionIdleSeconds) * time.Second
}

func (s *Server) sessionCookieName() string {
	if s.cfg.SecureCookies {
		return "__Host-" + sessionCookie
	}
	return sessionCookie
}

func (s *Server) csrfCookieName() string {
	if s.cfg.SecureCookies {
		return "__Host-" + csrfCookie
	}
	return csrfCookie
}

func (s *Server) sessionCookieNames() []string {
	if s.cfg.SecureCookies {
		return []string{"__Host-" + sessionCookie, sessionCookie}
	}
	return []string{sessionCookie, "__Host-" + sessionCookie}
}

type userView struct {
	*store.User
	UsedBytes int64 `json:"usedBytes"`
	Disabled  bool  `json:"disabled"`
}

func (s *Server) viewUser(u *store.User) userView {
	used, _ := s.st().UsedBytes(u.ID)
	disabled, _ := s.st().UserDisabled(u.ID)
	return userView{User: u, UsedBytes: used, Disabled: disabled}
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	count, err := s.st().CountUsers()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}

	resp := map[string]any{
		"setupRequired":      count == 0 && (s.setupAllowed(r) || s.cfg.SetupToken != ""),
		"setupTokenRequired": count == 0 && !s.setupAllowed(r),
	}
	if count == 0 && s.setupAllowed(r) {

		resp["dataDir"] = s.DataDir()
		resp["canChooseDataDir"] = true
	}
	if user, sess, err := s.sessionUser(r); err == nil {
		resp["user"] = s.viewUser(user)
		resp["mfa"] = s.mfaStateFor(user, sess)
	}
	writeJSON(w, http.StatusOK, resp)
}

type credentialsReq struct {
	Username    string `json:"username"`
	DisplayName string `json:"displayName"`
	Password    string `json:"password"`
	Remember    *bool  `json:"remember"`
}

func (s *Server) setupAllowed(r *http.Request) bool {
	if s.cfg.SetupToken != "" &&
		auth.EqualToken(r.Header.Get("X-Setup-Token"), s.cfg.SetupToken) {
		return true
	}
	ip := net.ParseIP(s.clientIP(r))
	if ip == nil {
		return false
	}
	return ip.IsLoopback() || (s.cfg.AllowLANSetup && ip.IsPrivate())
}

func (s *Server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "Permintaan lintas situs ditolak.")
		return
	}
	if !s.setupAllowed(r) {
		s.audit(r, "setup_denied")
		writeErr(w, http.StatusForbidden, "Setup hanya bisa dari server ini sendiri.")
		return
	}

	if count, err := s.st().CountUsers(); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	} else if count > 0 {
		writeErr(w, http.StatusConflict, "Setup sudah selesai, langsung masuk saja.")
		return
	}
	var req credentialsReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	displayName, msg := s.validateNewAccount(req.Username, req.DisplayName, req.Password)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	hash, err := auth.HashPassword(req.Password)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	user, err := s.st().CreateFirstAdmin(req.Username, displayName, hash, s.policy().DefaultQuotaBytes)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "Setup sudah selesai, langsung masuk saja.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membuat akun admin.")
		return
	}
	remember := req.Remember == nil || *req.Remember
	expires, err := s.startSession(w, r, user, remember)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	s.audit(r, "setup_success", "userId", user.ID, "username", user.Username)
	writeJSON(w, http.StatusCreated, map[string]any{
		"user": s.viewUser(user), "session": sessionView(remember, expires)})
}

func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "Permintaan lintas situs ditolak.")
		return
	}
	var req credentialsReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if !auth.ValidUsername(req.Username) {
		writeErr(w, http.StatusBadRequest, "Username tidak valid.")
		return
	}

	accountKey := "account|" + strings.ToLower(req.Username)
	if res := s.limiter.Allow(accountKey, 15, 5*time.Minute); !res.Allowed {
		writeRateLimited(w, res)
		return
	}
	if len(req.Password) > auth.MaxPasswordBytes {
		auth.CheckPasswordDummy(req.Password)
		s.audit(r, "login_failed", "username", req.Username)
		writeErr(w, http.StatusUnauthorized, "Username atau password salah.")
		return
	}
	user, err := s.st().UserByUsername(req.Username)
	if err != nil {
		auth.CheckPasswordDummy(req.Password)
		s.audit(r, "login_failed", "username", req.Username)
		writeErr(w, http.StatusUnauthorized, "Username atau password salah.")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.Password) {
		s.audit(r, "login_failed", "username", req.Username, "userId", user.ID)
		writeErr(w, http.StatusUnauthorized, "Username atau password salah.")
		return
	}
	if disabled, err := s.st().UserDisabled(user.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	} else if disabled {
		s.audit(r, "login_disabled", "username", req.Username, "userId", user.ID)
		writeErr(w, http.StatusForbidden, "Akun ini dinonaktifkan, hubungi admin ya.")
		return
	}
	s.limiter.Reset(accountKey)
	remember := req.Remember != nil && *req.Remember

	enabled, err := s.st().TOTPEnabled(user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	required := s.policy().RequireTOTP
	pending := enabled || required
	expires, err := s.startSessionPending(w, r, user, remember, pending)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	s.audit(r, "login_success", "username", user.Username, "userId", user.ID,
		"remember", remember, "mfaPending", pending)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": s.viewUser(user), "session": sessionView(remember, expires),
		"mfa": mfaState{Pending: pending, EnrollRequired: required && !enabled,
			Enabled: enabled, Required: required}})
}

func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	s.deleteCookieSessions(r)
	s.clearSessionCookies(w)
	s.audit(r, "logout", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleLogoutAll(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	if _, err := s.st().DeleteUserSessions(user.ID); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	s.clearSessionCookies(w)
	s.audit(r, "logout_all", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type passwordReq struct {
	CurrentPassword string `json:"currentPassword"`
	NewPassword     string `json:"newPassword"`
}

func (s *Server) handlePassword(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var req passwordReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if msg := s.passwordMeetsPolicy(req.NewPassword); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	if req.NewPassword == req.CurrentPassword {
		writeErr(w, http.StatusBadRequest, "Password baru harus berbeda dari password saat ini.")
		return
	}
	if !auth.CheckPassword(user.PasswordHash, req.CurrentPassword) {
		s.audit(r, "password_change_failed", "userId", user.ID)
		writeErr(w, http.StatusUnauthorized, "Password saat ini salah.")
		return
	}
	hash, err := auth.HashPassword(req.NewPassword)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	if err := s.st().SetUserPassword(user.ID, hash); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	keep := ""
	if sess := currentSession(r); sess != nil {
		keep = sess.TokenHash
	}
	if _, err := s.st().DeleteUserSessionsExcept(user.ID, keep); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	s.audit(r, "password_changed", "userId", user.ID)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	writeJSON(w, http.StatusOK, map[string]any{
		"user": s.viewUser(user),
		"mfa":  s.mfaStateFor(user, currentSession(r))})
}

func sessionView(remember bool, expires time.Time) map[string]any {
	ttl, idle := sessionPolicy(remember)
	return map[string]any{
		"remember":    remember,
		"expiresAt":   expires.Unix(),
		"ttlSeconds":  int64(ttl.Seconds()),
		"idleSeconds": int64(idle.Seconds()),
	}
}

func (s *Server) startSession(w http.ResponseWriter, r *http.Request,
	user *store.User, remember bool) (time.Time, error) {
	return s.startSessionPending(w, r, user, remember, false)
}

func (s *Server) startSessionPending(w http.ResponseWriter, r *http.Request,
	user *store.User, remember, mfaPending bool) (time.Time, error) {
	s.deleteCookieSessions(r)
	token := auth.NewToken()
	csrf := auth.NewToken()
	ttl, idle := sessionPolicy(remember)
	expires := time.Now().Add(ttl)
	create := s.st().CreateSessionWithPolicy
	if mfaPending {
		create = s.st().CreateMFAPendingSession
	}
	if err := create(auth.TokenHash(token), user.ID,
		auth.TokenHash(csrf), expires.Unix(), int64(idle.Seconds()), remember); err != nil {
		return time.Time{}, err
	}
	http.SetCookie(w, &http.Cookie{
		Name: s.sessionCookieName(), Value: token, Path: "/", Expires: expires,
		MaxAge: int(ttl.Seconds()), HttpOnly: true,
		SameSite: http.SameSiteLaxMode, Secure: s.cfg.SecureCookies,
	})
	http.SetCookie(w, &http.Cookie{
		Name: s.csrfCookieName(), Value: csrf, Path: "/", Expires: expires,
		MaxAge:   int(ttl.Seconds()),
		SameSite: http.SameSiteLaxMode, Secure: s.cfg.SecureCookies,
	})
	return expires, nil
}

func (s *Server) deleteCookieSessions(r *http.Request) {
	for _, name := range s.sessionCookieNames() {
		if cookie, err := r.Cookie(name); err == nil && cookie.Value != "" {
			s.st().DeleteSession(auth.TokenHash(cookie.Value))
		}
	}
}

func (s *Server) clearSessionCookies(w http.ResponseWriter) {
	for _, name := range []string{
		sessionCookie, "__Host-" + sessionCookie,
		csrfCookie, "__Host-" + csrfCookie,
	} {
		http.SetCookie(w, &http.Cookie{
			Name: name, Value: "", Path: "/", MaxAge: -1,
			Expires:  time.Unix(0, 0),
			HttpOnly: strings.Contains(name, sessionCookie),
			SameSite: http.SameSiteLaxMode,
			Secure:   s.cfg.SecureCookies || strings.HasPrefix(name, "__Host-"),
		})
	}
}

func (s *Server) validateNewAccount(username, displayName, password string) (string, string) {
	if !auth.ValidUsername(username) {
		return "", "Username 3-32 karakter: huruf, angka, titik, garis bawah, atau strip."
	}
	if msg := s.passwordMeetsPolicy(password); msg != "" {
		return "", msg
	}
	displayName = strings.TrimSpace(displayName)
	if displayName == "" {
		displayName = username
	}
	if !auth.ValidDisplayName(displayName) {
		return "", "Nama tampil harus 1-80 karakter tanpa karakter kontrol."
	}
	return displayName, ""
}

var errForbidden = errors.New("forbidden")
