package httpapi

import (
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"

	"dgxodrive/internal/auth"
)

func rateCategory(r *http.Request) string {
	path := r.URL.Path
	switch {
	case r.Method == http.MethodPost && (path == "/api/setup" || path == "/api/setup/data-dir"):
		return "setup"
	case r.Method == http.MethodPost &&
		(path == "/api/login" || path == "/api/password" || strings.HasPrefix(path, "/api/totp/")):
		return "auth"
	case r.Method == http.MethodGet &&
		(path == "/api/search" || path == "/api/users/search"):
		return "search"
	case r.Method == http.MethodPost && strings.HasSuffix(path, "/comments"):
		return "comment"
	case r.Method == http.MethodPost &&
		(path == "/api/upload" || strings.HasSuffix(path, "/upload")):
		return "upload"
	case (r.Method == http.MethodPost || r.Method == http.MethodPatch ||
		r.Method == http.MethodDelete) &&
		(strings.HasSuffix(path, "/shares") || strings.HasSuffix(path, "/links") ||
			strings.HasSuffix(path, "/settings") ||
			strings.Contains(path, "/shares/") || strings.Contains(path, "/links/")):
		return "share"
	case strings.HasPrefix(path, "/api/public/"):
		return "public"
	default:
		return "general"
	}
}

func (s *Server) rateLimit(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/ping" ||
			!(r.URL.Path == "/api" || strings.HasPrefix(r.URL.Path, "/api/")) {
			next.ServeHTTP(w, r)
			return
		}
		category := rateCategory(r)
		spec := s.limits[category]
		ipResult := s.limiter.Allow(category+"|ip|"+s.clientIP(r), spec.perIP, spec.window)
		if !ipResult.Allowed {
			writeRateLimited(w, ipResult)
			return
		}
		globalResult := s.limiter.Allow(category+"|global", spec.global, spec.window)
		if !globalResult.Allowed {
			writeRateLimited(w, globalResult)
			return
		}
		setRateHeaders(w, ipResult)
		next.ServeHTTP(w, r)
	})
}

func setRateHeaders(w http.ResponseWriter, res auth.RateResult) {
	h := w.Header()
	h.Set("X-RateLimit-Limit", strconv.Itoa(res.Limit))
	h.Set("X-RateLimit-Remaining", strconv.Itoa(res.Remaining))
	h.Set("X-RateLimit-Reset", strconv.FormatInt(res.ResetAt.Unix(), 10))
}

func writeRateLimited(w http.ResponseWriter, res auth.RateResult) {
	setRateHeaders(w, res)
	retry := int(math.Ceil(res.RetryAfter.Seconds()))
	if retry < 1 {
		retry = 1
	}
	w.Header().Set("Retry-After", strconv.Itoa(retry))
	writeErr(w, http.StatusTooManyRequests, "Terlalu banyak permintaan, tunggu sebentar ya.")
}

func (s *Server) clientIP(r *http.Request) string {
	if s.cfg.TrustedProxy {
		for _, header := range []string{"CF-Connecting-IP", "X-Real-IP"} {
			if ip := parseIP(r.Header.Get(header)); ip != "" {
				return ip
			}
		}
		for _, part := range strings.Split(r.Header.Get("X-Forwarded-For"), ",") {
			if ip := parseIP(part); ip != "" {
				return ip
			}
		}
	}
	return remoteIP(r)
}

func parseIP(value string) string {
	value = strings.TrimSpace(value)
	if i := strings.IndexByte(value, '%'); i >= 0 {
		value = value[:i]
	}
	ip := net.ParseIP(value)
	if ip == nil {
		return ""
	}
	return ip.String()
}

func remoteIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := parseIP(host); ip != "" {
		return ip
	}
	return host
}
