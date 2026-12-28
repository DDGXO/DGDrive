package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"mime"
	"net/http"
	"net/url"
	"path"
	"strings"
	"sync"
	"time"

	"dgxodrive/internal/access"
	"dgxodrive/internal/auth"
	"dgxodrive/internal/blob"
	"dgxodrive/internal/store"
)

type Config struct {
	MaxUploadBytes int64
	SecureCookies  bool

	TrustedProxy bool

	SetupToken string

	AllowLANSetup bool

	BootstrapDir string

	TLSEnabled bool
}

type rateSpec struct {
	perIP  int
	global int
	window time.Duration
}

type Server struct {
	mu      sync.RWMutex
	setupMu sync.Mutex
	store   *store.Store
	blobs   *blob.Store
	access  *access.Resolver
	limiter *auth.Limiter
	limits  map[string]rateSpec
	cfg     Config
	webFS   fs.FS
}

func New(st *store.Store, blobs *blob.Store, webFS fs.FS, cfg Config) *Server {
	return &Server{
		store: st, blobs: blobs, access: access.New(st),
		limiter: auth.NewLimiter(),
		limits: map[string]rateSpec{
			"setup":   {perIP: 10, global: 60, window: 10 * time.Minute},
			"auth":    {perIP: 30, global: 600, window: 5 * time.Minute},
			"search":  {perIP: 120, global: 1200, window: time.Minute},
			"upload":  {perIP: 120, global: 1200, window: time.Minute},
			"public":  {perIP: 600, global: 6000, window: time.Minute},
			"comment": {perIP: 60, global: 600, window: time.Minute},
			"share":   {perIP: 120, global: 1200, window: time.Minute},
			"general": {perIP: 1200, global: 12000, window: time.Minute},
		},
		cfg: cfg, webFS: webFS,
	}
}

func (s *Server) st() *store.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.store
}

func (s *Server) blobStore() *blob.Store {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.blobs
}

func (s *Server) resolver() *access.Resolver {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.access
}

func (s *Server) DataDir() string { return s.st().DataDir() }

type ctxKey int

const (
	userKey ctxKey = iota
	sessionKey
	requestIDKey
)

func (s *Server) handlePing(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func handleRobots(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	io.WriteString(w, "User-agent: *\nDisallow: /\n")
}

const contentSecurityPolicy = "default-src 'self'; script-src 'self'; " +
	"style-src 'self' 'unsafe-inline'; img-src 'self' data:; media-src 'self'; " +
	"frame-src 'self'; connect-src 'self'; font-src 'self'; object-src 'none'; " +
	"base-uri 'none'; form-action 'self'; frame-ancestors 'self'"

func (s *Server) securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", contentSecurityPolicy)
		h.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "SAMEORIGIN")
		if s.cfg.SecureCookies {
			h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		}
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			h.Set("Cache-Control", "no-store")
		}
		next.ServeHTTP(w, r)
	})
}

func requestIDMiddleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b := make([]byte, 8)
		id := "unknown"
		if _, err := rand.Read(b); err == nil {
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", id)
		next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), requestIDKey, id)))
	})
}

func requestID(r *http.Request) string {
	id, _ := r.Context().Value(requestIDKey).(string)
	return id
}

type responseWriter struct {
	http.ResponseWriter
	status   int
	wrote    bool
	suppress bool
	api      bool
}

func (rw *responseWriter) WriteHeader(code int) {
	if rw.wrote || rw.suppress {
		return
	}
	rw.status = code
	if rw.api && code == http.StatusMethodNotAllowed {
		rw.suppress = true
		return
	}
	rw.wrote = true
	rw.ResponseWriter.WriteHeader(code)
}

func (rw *responseWriter) Write(b []byte) (int, error) {
	if rw.suppress {
		return len(b), nil
	}
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
		if rw.suppress {
			return len(b), nil
		}
	}
	return rw.ResponseWriter.Write(b)
}

func (rw *responseWriter) Flush() {
	if rw.suppress {
		return
	}
	if !rw.wrote {
		rw.WriteHeader(http.StatusOK)
	}
	if f, ok := rw.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func (rw *responseWriter) Unwrap() http.ResponseWriter { return rw.ResponseWriter }

func (rw *responseWriter) finish() {
	if !rw.suppress {
		return
	}
	rw.suppress = false
	rw.wrote = true
	rw.Header().Del("Content-Length")
	writeErr(rw.ResponseWriter, http.StatusMethodNotAllowed, "Metode tidak diizinkan.")
}

func (s *Server) recovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		rw := &responseWriter{
			ResponseWriter: w,
			api:            r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/"),
		}
		defer func() {
			if rec := recover(); rec != nil {
				slog.Error("panic recovered",
					"requestId", requestID(r),
					"method", r.Method,
					"pattern", r.Pattern,
					"error", fmt.Sprint(rec))
				if !rw.wrote && !rw.suppress {
					rw.wrote = true
					writeEnvelope(rw.ResponseWriter, http.StatusInternalServerError, map[string]any{
						"status": false, "error": "Server bermasalah.", "requestId": requestID(r),
					})
				}
			}
			rw.finish()
		}()
		next.ServeHTTP(rw, r)
	})
}

func sameOrigin(r *http.Request) bool {
	if strings.EqualFold(r.Header.Get("Sec-Fetch-Site"), "cross-site") {
		return false
	}
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(u.Host, r.Host)
}

func (s *Server) staticHandler() http.Handler {
	fileServer := http.FileServer(http.FS(s.webFS))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/") {
			writeErr(w, http.StatusNotFound, "Endpoint tidak ditemukan.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			writeErr(w, http.StatusMethodNotAllowed, "Metode tidak diizinkan.")
			return
		}
		clean := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if clean == "." {
			clean = ""
		}
		for _, segment := range strings.Split(clean, "/") {
			if strings.HasPrefix(segment, ".") && segment != "" {
				writeErr(w, http.StatusNotFound, "Tidak ditemukan.")
				return
			}
		}
		if clean == "index.html" {
			s.serveIndex(w, r)
			return
		}
		if clean != "" {
			if info, err := fs.Stat(s.webFS, clean); err == nil && !info.IsDir() {
				if strings.HasPrefix(clean, "assets/") {
					w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
				} else {
					w.Header().Set("Cache-Control", "public, max-age=3600")
				}
				r2 := r.Clone(r.Context())
				r2.URL.Path = "/" + clean
				fileServer.ServeHTTP(w, r2)
				return
			}
		}

		if strings.HasPrefix(clean, "assets/") || path.Ext(clean) != "" {
			writeErr(w, http.StatusNotFound, "Tidak ditemukan.")
			return
		}
		if clean != "" && !strings.Contains(r.Header.Get("Accept"), "text/html") {
			writeErr(w, http.StatusNotFound, "Tidak ditemukan.")
			return
		}
		s.serveIndex(w, r)
	})
}

func (s *Server) serveIndex(w http.ResponseWriter, r *http.Request) {
	f, err := s.webFS.Open("index.html")
	if err != nil {
		writeErr(w, http.StatusNotFound, "Tidak ditemukan.")
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil || info.IsDir() {
		writeErr(w, http.StatusNotFound, "Tidak ditemukan.")
		return
	}
	content, err := io.ReadAll(f)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	}
	w.Header().Set("Cache-Control", "no-cache")
	http.ServeContent(w, r, "index.html", info.ModTime(), bytes.NewReader(content))
}

func (s *Server) authed(next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, sess, err := s.sessionUser(r)
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "Sesi habis, masuk lagi ya.")
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !sameOrigin(r) {
				writeErr(w, http.StatusForbidden, "Permintaan lintas situs ditolak.")
				return
			}
			if !auth.EqualTokenHash(r.Header.Get("X-CSRF-Token"), sess.CSRFHash) {
				writeErr(w, http.StatusForbidden, "Token keamanan tidak cocok, muat ulang halaman.")
				return
			}
		}
		if sess.MFAPending && !mfaPendingAllowed(r, user, s) {
			writeErrCode(w, http.StatusForbidden,
				"Verifikasi dua langkah diperlukan.", "mfa_required")
			return
		}
		ctx := context.WithValue(r.Context(), userKey, user)
		ctx = context.WithValue(ctx, sessionKey, sess)
		next(w, r.WithContext(ctx))
	})
}

func (s *Server) sessionUser(r *http.Request) (*store.User, *store.Session, error) {
	now := store.Now()
	for _, name := range s.sessionCookieNames() {
		cookie, err := r.Cookie(name)
		if err != nil || cookie.Value == "" {
			continue
		}
		sess, err := s.st().SessionByHash(auth.TokenHash(cookie.Value))
		if err != nil {
			continue
		}
		if sess.ExpiresAt <= now || sess.LastSeenAt+sess.IdleSeconds < now {
			s.st().DeleteSession(sess.TokenHash)
			continue
		}
		user, err := s.st().UserByID(sess.UserID)
		if err != nil {
			continue
		}
		disabled, err := s.st().UserDisabled(user.ID)
		if err != nil {
			continue
		}
		if disabled {
			s.st().DeleteSession(sess.TokenHash)
			continue
		}
		if now-sess.LastSeenAt > 3600 {

			if err := s.st().TouchSession(sess.TokenHash, now); err == nil {
				sess.LastSeenAt = now
			}
		}
		return user, sess, nil
	}
	return nil, nil, errors.New("no valid session")
}

func currentUser(r *http.Request) *store.User {
	return r.Context().Value(userKey).(*store.User)
}

func currentSession(r *http.Request) *store.Session {
	sess, _ := r.Context().Value(sessionKey).(*store.Session)
	return sess
}

func (s *Server) audit(r *http.Request, event string, attrs ...any) {
	args := []any{"event", event, "requestId", requestID(r), "ip", s.clientIP(r)}
	args = append(args, attrs...)
	slog.Info("audit", args...)
}

func writeEnvelope(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(payload)
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	writeEnvelope(w, status, map[string]any{"status": true, "result": v})
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeEnvelope(w, status, map[string]any{"status": false, "error": msg})
}

func writeErrCode(w http.ResponseWriter, status int, msg, code string) {
	writeEnvelope(w, status, map[string]any{
		"status": false, "error": msg, "code": code})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/json" {
		return errors.New("content type must be application/json")
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		return errors.New("body must hold a single JSON value")
	}
	return nil
}
