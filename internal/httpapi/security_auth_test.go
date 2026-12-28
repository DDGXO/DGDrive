package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"dgxodrive/internal/blob"
	"dgxodrive/internal/store"
)

type secClient struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func newSecServer(t *testing.T, cfg Config) (string, *Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	webFS := fstest.MapFS{
		"index.html":    {Data: []byte("<html>drive</html>")},
		"assets/app.js": {Data: []byte("console.log(1)")},
	}
	srv := New(st, blob.New(dir), webFS, cfg)
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts.URL, srv, st
}

func newSecClient(t *testing.T, base string) *secClient {
	t.Helper()
	jar, _ := cookiejar.New(nil)
	return &secClient{t: t, base: base, http: &http.Client{Jar: jar}}
}

func (c *secClient) do(method, path string, body any, headers map[string]string) (int, map[string]any, http.Header) {
	c.t.Helper()
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.base+path, reader)
	if err != nil {
		c.t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.csrf != "" {
		req.Header.Set("X-CSRF-Token", c.csrf)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, cookie := range resp.Cookies() {
		if strings.Contains(cookie.Name, "drive_csrf") && cookie.Value != "" {
			c.csrf = cookie.Value
		}
	}
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(raw) > 0 {
		json.Unmarshal(raw, &out)
	}
	return resp.StatusCode, out, resp.Header
}

func resultOf(t *testing.T, envelope map[string]any) map[string]any {
	t.Helper()
	if envelope["status"] != true {
		t.Fatalf("envelope not success: %v", envelope)
	}
	result, ok := envelope["result"].(map[string]any)
	if !ok {
		t.Fatalf("envelope result missing: %v", envelope)
	}
	return result
}

func secSetupAdmin(t *testing.T, base string) *secClient {
	t.Helper()
	admin := newSecClient(t, base)
	code, resp, _ := admin.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi", "password": "password-andi"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("setup: %d %v", code, resp)
	}
	return admin
}

func secLogin(t *testing.T, base, username, password string) *secClient {
	t.Helper()
	c := newSecClient(t, base)
	code, resp, _ := c.do("POST", "/api/login", map[string]any{
		"username": username, "password": password}, nil)
	if code != http.StatusOK {
		t.Fatalf("login %s: %d %v", username, code, resp)
	}
	return c
}

func TestSecEnvelopePingRobotsSPA(t *testing.T) {
	base, _, _ := newSecServer(t, Config{})
	anon := newSecClient(t, base)

	code, resp, header := anon.do("GET", "/api/ping", nil, nil)
	if code != http.StatusOK || resultOf(t, resp)["ok"] != true {
		t.Fatalf("ping: %d %v", code, resp)
	}
	if header.Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("CORS must stay closed, got %q", header.Get("Access-Control-Allow-Origin"))
	}

	code, resp, _ = anon.do("GET", "/api/tidak-ada", nil, nil)
	if code != http.StatusNotFound || resp["status"] != false || resp["error"] == nil {
		t.Fatalf("api 404 envelope: %d %v", code, resp)
	}
	code, resp, _ = anon.do("GET", "/assets/hilang.js", nil, nil)
	if code != http.StatusNotFound || resp["status"] != false {
		t.Fatalf("asset 404 envelope: %d %v", code, resp)
	}
	code, resp, _ = anon.do("OPTIONS", "/api/login", nil, nil)
	if code != http.StatusMethodNotAllowed || resp["status"] != false {
		t.Fatalf("405 envelope: %d %v", code, resp)
	}

	raw, err := http.Get(base + "/robots.txt")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(raw.Body)
	raw.Body.Close()
	if raw.StatusCode != http.StatusOK || !strings.Contains(string(body), "Disallow: /") {
		t.Fatalf("robots: %d %q", raw.StatusCode, body)
	}

	req, _ := http.NewRequest("GET", base+"/folder/apa", nil)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	nav, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ = io.ReadAll(nav.Body)
	nav.Body.Close()
	if nav.StatusCode != http.StatusOK || !strings.Contains(string(body), "drive") {
		t.Fatalf("spa fallback: %d %q", nav.StatusCode, body)
	}
	code, _, _ = anon.do("GET", "/folder/apa", nil, map[string]string{"Accept": "application/json"})
	if code != http.StatusNotFound {
		t.Fatalf("non-html navigation should 404, got %d", code)
	}
}

func TestSecHeadersAndHostCookie(t *testing.T) {
	base, _, _ := newSecServer(t, Config{SecureCookies: true})
	resp, err := http.Get(base + "/api/ping")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	csp := resp.Header.Get("Content-Security-Policy")
	for _, want := range []string{
		"default-src 'self'", "script-src 'self'", "style-src 'self' 'unsafe-inline'",
		"img-src 'self' data:", "media-src 'self'", "frame-src 'self'",
		"connect-src 'self'", "font-src 'self'", "object-src 'none'",
		"base-uri 'none'", "form-action 'self'", "frame-ancestors 'self'",
	} {
		if !strings.Contains(csp, want) {
			t.Fatalf("CSP missing %q in %q", want, csp)
		}
	}
	if hsts := resp.Header.Get("Strict-Transport-Security"); !strings.Contains(hsts, "includeSubDomains") {
		t.Fatalf("HSTS: %q", hsts)
	}
	if pp := resp.Header.Get("Permissions-Policy"); pp != "camera=(), microphone=(), geolocation=()" {
		t.Fatalf("Permissions-Policy: %q", pp)
	}
	if rp := resp.Header.Get("Referrer-Policy"); rp != "strict-origin-when-cross-origin" {
		t.Fatalf("Referrer-Policy: %q", rp)
	}

	admin := newSecClient(t, base)
	_, _, header := admin.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi", "password": "password-andi"}, nil)
	cookies := strings.Join(header.Values("Set-Cookie"), "\n")
	if !strings.Contains(cookies, "__Host-drive_session=") ||
		!strings.Contains(cookies, "__Host-drive_csrf=") ||
		!strings.Contains(cookies, "Secure") {
		t.Fatalf("host cookies: %q", cookies)
	}

	plainBase, _, _ := newSecServer(t, Config{})
	resp, err = http.Get(plainBase + "/api/ping")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Strict-Transport-Security") != "" {
		t.Fatal("HSTS must be absent without secure cookies")
	}
}

func TestSecSetupParallelOneAdmin(t *testing.T) {
	base, _, st := newSecServer(t, Config{})
	const attempts = 8
	codes := make(chan int, attempts)
	var wg sync.WaitGroup
	for i := 0; i < attempts; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			body, _ := json.Marshal(map[string]any{
				"username":    "admin" + string(rune('a'+i)),
				"displayName": "Admin",
				"password":    "password-admin",
			})
			req, _ := http.NewRequest("POST", base+"/api/setup", bytes.NewReader(body))
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				codes <- -1
				return
			}
			resp.Body.Close()
			codes <- resp.StatusCode
		}(i)
	}
	wg.Wait()
	close(codes)
	created, conflict := 0, 0
	for code := range codes {
		switch code {
		case http.StatusCreated:
			created++
		case http.StatusConflict:
			conflict++
		default:
			t.Fatalf("unexpected setup code %d", code)
		}
	}
	if created != 1 || conflict != attempts-1 {
		t.Fatalf("created=%d conflict=%d", created, conflict)
	}
	if count, err := st.CountUsers(); err != nil || count != 1 {
		t.Fatalf("users=%d err=%v", count, err)
	}
}

func directRequest(srv *Server, method, path, remoteAddr string, body any, headers map[string]string) (int, map[string]any) {
	var reader io.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	}
	req := httptest.NewRequest(method, "http://drive.example"+path, reader)
	req.RemoteAddr = remoteAddr
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	srv.Handler().ServeHTTP(rec, req)
	out := map[string]any{}
	json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func TestSecSetupNonLoopbackDenied(t *testing.T) {
	_, srv, _ := newSecServer(t, Config{})
	setupBody := map[string]any{
		"username": "andi", "displayName": "Andi", "password": "password-andi"}

	code, resp := directRequest(srv, "POST", "/api/setup", "203.0.113.9:1234", setupBody, nil)
	if code != http.StatusForbidden {
		t.Fatalf("non-loopback setup: %d %v", code, resp)
	}
	code, resp = directRequest(srv, "GET", "/api/status", "203.0.113.9:1234", nil, nil)
	if code != http.StatusOK || resultOf(t, resp)["setupRequired"] != false {
		t.Fatalf("status must hide setupRequired remotely: %d %v", code, resp)
	}
	code, resp = directRequest(srv, "GET", "/api/status", "127.0.0.1:1234", nil, nil)
	if code != http.StatusOK || resultOf(t, resp)["setupRequired"] != true {
		t.Fatalf("status loopback: %d %v", code, resp)
	}

	_, srvToken, _ := newSecServer(t, Config{SetupToken: "token-setup-rahasia-123"})
	code, _ = directRequest(srvToken, "POST", "/api/setup", "203.0.113.9:1234",
		setupBody, map[string]string{"X-Setup-Token": "token-salah"})
	if code != http.StatusForbidden {
		t.Fatalf("wrong setup token: %d", code)
	}
	code, resp = directRequest(srvToken, "POST", "/api/setup", "203.0.113.9:1234",
		setupBody, map[string]string{"X-Setup-Token": "token-setup-rahasia-123"})
	if code != http.StatusCreated {
		t.Fatalf("setup with token: %d %v", code, resp)
	}

	_, srvLAN, _ := newSecServer(t, Config{AllowLANSetup: true})
	code, resp = directRequest(srvLAN, "GET", "/api/status", "192.168.1.50:1234", nil, nil)
	if code != http.StatusOK || resultOf(t, resp)["setupRequired"] != true ||
		resultOf(t, resp)["setupTokenRequired"] != false {
		t.Fatalf("status LAN setup window: %d %v", code, resp)
	}
	code, _ = directRequest(srvLAN, "POST", "/api/setup", "203.0.113.9:1234", setupBody, nil)
	if code != http.StatusForbidden {
		t.Fatalf("public setup with LAN window open: %d", code)
	}
	code, resp = directRequest(srvLAN, "POST", "/api/setup", "192.168.1.50:1234", setupBody, nil)
	if code != http.StatusCreated {
		t.Fatalf("LAN setup without token: %d %v", code, resp)
	}

	_, srvProxy, _ := newSecServer(t, Config{TrustedProxy: true})
	code, _ = directRequest(srvProxy, "POST", "/api/setup", "127.0.0.1:1234",
		setupBody, map[string]string{"CF-Connecting-IP": "203.0.113.9"})
	if code != http.StatusForbidden {
		t.Fatalf("setup via trusted proxy remote ip: %d", code)
	}

	_, srvPlain, _ := newSecServer(t, Config{})
	code, resp = directRequest(srvPlain, "POST", "/api/setup", "127.0.0.1:1234",
		setupBody, map[string]string{"CF-Connecting-IP": "203.0.113.9"})
	if code != http.StatusCreated {
		t.Fatalf("setup loopback ignoring spoofed header: %d %v", code, resp)
	}
}

func TestSecLoginOriginAndValidation(t *testing.T) {
	base, _, _ := newSecServer(t, Config{})
	secSetupAdmin(t, base)
	anon := newSecClient(t, base)
	creds := map[string]any{"username": "andi", "password": "password-andi"}

	code, _, _ := anon.do("POST", "/api/login", creds,
		map[string]string{"Origin": "https://evil.example"})
	if code != http.StatusForbidden {
		t.Fatalf("cross-origin login: %d", code)
	}
	code, _, _ = anon.do("POST", "/api/login", creds,
		map[string]string{"Sec-Fetch-Site": "cross-site"})
	if code != http.StatusForbidden {
		t.Fatalf("cross-site login: %d", code)
	}
	code, _, _ = anon.do("POST", "/api/login", map[string]any{
		"username": "andi!", "password": "password-andi"}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("invalid username login: %d", code)
	}

	req, _ := http.NewRequest("POST", base+"/api/login",
		strings.NewReader(`{"username":"andi","password":"password-andi"}`))
	req.Header.Set("Content-Type", "text/plain")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("non-json login: %d", resp.StatusCode)
	}

	code, _, _ = anon.do("POST", "/api/login", map[string]any{
		"username": "andi", "password": strings.Repeat("x", 73)}, nil)
	if code != http.StatusUnauthorized {
		t.Fatalf("login password >72: %d", code)
	}
}

func TestSecPasswordAndDisplayNameValidation(t *testing.T) {
	base, _, _ := newSecServer(t, Config{})
	anon := newSecClient(t, base)
	code, resp, _ := anon.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi",
		"password": strings.Repeat("x", 73)}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("setup password >72: %d %v", code, resp)
	}
	code, _, _ = anon.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi", "password": "pendek"}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("setup password <8: %d", code)
	}
	code, _, _ = anon.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi\u202egnp.exe",
		"password": "password-andi"}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("setup bidi displayName: %d", code)
	}
	code, _, _ = anon.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": strings.Repeat("a", 81),
		"password": "password-andi"}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("setup displayName >80: %d", code)
	}

	admin := secSetupAdmin(t, base)
	code, _, _ = admin.do("POST", "/api/admin/users", map[string]any{
		"username": "budi", "displayName": "Budi", "password": "password-budi",
		"quotaBytes": -1}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("negative quota create: %d", code)
	}
	code, resp, _ = admin.do("POST", "/api/admin/users", map[string]any{
		"username": "budi", "displayName": "Budi", "password": "password-budi"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create budi: %d %v", code, resp)
	}
	budiID := resultOf(t, resp)["user"].(map[string]any)["id"].(string)
	code, _, _ = admin.do("PATCH", "/api/admin/users/"+budiID,
		map[string]any{"quotaBytes": -5}, nil)
	if code != http.StatusBadRequest {
		t.Fatalf("negative quota patch: %d", code)
	}
}

func TestSecRateLimit429Headers(t *testing.T) {
	base, srv, _ := newSecServer(t, Config{})
	srv.limits["general"] = rateSpec{perIP: 3, global: 100, window: time.Minute}
	anon := newSecClient(t, base)
	var header http.Header
	var code int
	var resp map[string]any
	for i := 0; i < 4; i++ {
		code, resp, header = anon.do("GET", "/api/me", nil, nil)
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("expected 429, got %d %v", code, resp)
	}
	if resp["status"] != false || resp["error"] == nil {
		t.Fatalf("429 envelope: %v", resp)
	}
	if header.Get("Retry-After") == "" ||
		header.Get("X-RateLimit-Limit") != "3" ||
		header.Get("X-RateLimit-Remaining") != "0" ||
		header.Get("X-RateLimit-Reset") == "" {
		t.Fatalf("429 headers: %v", header)
	}

	code, _, _ = anon.do("GET", "/api/ping", nil, nil)
	if code != http.StatusOK {
		t.Fatalf("ping while limited: %d", code)
	}
}

func TestSecLogoutAllAndPasswordChange(t *testing.T) {
	base, _, _ := newSecServer(t, Config{})
	first := secSetupAdmin(t, base)
	second := secLogin(t, base, "andi", "password-andi")

	code, resp, _ := first.do("POST", "/api/password", map[string]any{
		"currentPassword": "password-andi", "newPassword": "password-baru-andi"}, nil)
	if code != http.StatusOK {
		t.Fatalf("change password: %d %v", code, resp)
	}
	if code, _, _ := second.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("other session must die after password change: %d", code)
	}
	if code, _, _ := first.do("GET", "/api/me", nil, nil); code != http.StatusOK {
		t.Fatalf("current session must survive password change: %d", code)
	}

	anon := newSecClient(t, base)
	if code, _, _ := anon.do("POST", "/api/login", map[string]any{
		"username": "andi", "password": "password-andi"}, nil); code != http.StatusUnauthorized {
		t.Fatalf("old password login: %d", code)
	}
	second = secLogin(t, base, "andi", "password-baru-andi")

	if code, _, _ := first.do("POST", "/api/logout-all", nil, nil); code != http.StatusOK {
		t.Fatalf("logout-all: %d", code)
	}
	if code, _, _ := first.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("own session after logout-all: %d", code)
	}
	if code, _, _ := second.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("other session after logout-all: %d", code)
	}
}

func TestSecDisabledUserRejected(t *testing.T) {
	base, _, _ := newSecServer(t, Config{})
	admin := secSetupAdmin(t, base)
	code, resp, _ := admin.do("POST", "/api/admin/users", map[string]any{
		"username": "budi", "displayName": "Budi", "password": "password-budi"}, nil)
	if code != http.StatusCreated {
		t.Fatalf("create budi: %d %v", code, resp)
	}
	budiID := resultOf(t, resp)["user"].(map[string]any)["id"].(string)
	budi := secLogin(t, base, "budi", "password-budi")

	_, meResp, _ := admin.do("GET", "/api/me", nil, nil)
	adminID := resultOf(t, meResp)["user"].(map[string]any)["id"].(string)
	if code, _, _ := admin.do("POST", "/api/admin/users/"+adminID+"/disable", nil, nil); code != http.StatusBadRequest {
		t.Fatalf("disable self: %d", code)
	}

	code, resp, _ = admin.do("POST", "/api/admin/users/"+budiID+"/disable", nil, nil)
	if code != http.StatusOK || resultOf(t, resp)["user"].(map[string]any)["disabled"] != true {
		t.Fatalf("disable budi: %d %v", code, resp)
	}
	if code, _, _ := budi.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("disabled session: %d", code)
	}
	anon := newSecClient(t, base)
	if code, _, _ := anon.do("POST", "/api/login", map[string]any{
		"username": "budi", "password": "password-budi"}, nil); code != http.StatusForbidden {
		t.Fatalf("disabled login: %d", code)
	}

	code, resp, _ = admin.do("POST", "/api/admin/users/"+budiID+"/enable", nil, nil)
	if code != http.StatusOK || resultOf(t, resp)["user"].(map[string]any)["disabled"] != false {
		t.Fatalf("enable budi: %d %v", code, resp)
	}
	secLogin(t, base, "budi", "password-budi")

	budi = secLogin(t, base, "budi", "password-budi")
	if code, _, _ := admin.do("POST", "/api/admin/users/"+budiID+"/reset-password",
		map[string]any{"password": "password-reset-budi"}, nil); code != http.StatusOK {
		t.Fatalf("reset password: %d", code)
	}
	if code, _, _ := budi.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("session after reset: %d", code)
	}
	secLogin(t, base, "budi", "password-reset-budi")

	budi = secLogin(t, base, "budi", "password-reset-budi")
	if code, _, _ := admin.do("POST", "/api/admin/users/"+budiID+"/revoke-sessions", nil, nil); code != http.StatusOK {
		t.Fatalf("revoke sessions: %d", code)
	}
	if code, _, _ := budi.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("session after revoke: %d", code)
	}
}

func TestSecSessionIdleExpiryAndCap(t *testing.T) {
	base, _, st := newSecServer(t, Config{})
	admin := secSetupAdmin(t, base)

	if _, err := st.DB().Exec(`UPDATE sessions SET last_seen_at = ?`,
		store.Now()-store.SessionIdleSeconds-60); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := admin.do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("idle session: %d", code)
	}
	var remaining int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("idle session not deleted, %d left", remaining)
	}

	clients := make([]*secClient, 0, store.MaxSessionsPerUser+1)
	for i := 0; i < store.MaxSessionsPerUser+1; i++ {
		clients = append(clients, secLogin(t, base, "andi", "password-andi"))
	}
	if code, _, _ := clients[0].do("GET", "/api/me", nil, nil); code != http.StatusUnauthorized {
		t.Fatalf("oldest session should be evicted: %d", code)
	}
	last := clients[len(clients)-1]
	if code, _, _ := last.do("GET", "/api/me", nil, nil); code != http.StatusOK {
		t.Fatalf("newest session should live: %d", code)
	}
	var count int
	if err := st.DB().QueryRow(`SELECT COUNT(*) FROM sessions`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != store.MaxSessionsPerUser {
		t.Fatalf("session count %d, want cap %d", count, store.MaxSessionsPerUser)
	}
}
