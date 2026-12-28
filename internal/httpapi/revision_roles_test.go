package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dgxodrive/internal/blob"
	"dgxodrive/internal/httpapi"
	"dgxodrive/internal/store"
)

func newRevServer(t *testing.T) (string, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	webFS := fstest.MapFS{"index.html": {Data: []byte("<html>drive</html>")}}
	srv := httpapi.New(st, blob.New(dir), webFS, httpapi.Config{})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts.URL, st
}

func revShare(t *testing.T, c *client, nodeID string, body map[string]any) map[string]any {
	t.Helper()
	code, resp := c.do("POST", "/api/nodes/"+nodeID+"/shares", body)
	if code != http.StatusCreated {
		t.Fatalf("share %v: %d %v", body, code, resp)
	}
	return resp["share"].(map[string]any)
}

func revGet(t *testing.T, c *client, path string) (int, []byte) {
	t.Helper()
	resp, err := c.http.Get(c.base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func TestRevisionCommenterCannotModify(t *testing.T) {
	base := newServer(t)
	andi, budi, citra := setupThreeUsers(t, base)
	_, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Tim"})
	folderID := nodeID(t, resp)
	_, resp = andi.upload(folderID, "catatan.txt", []byte("isi catatan"))
	fileID := nodeID(t, resp)

	share := revShare(t, andi, folderID, map[string]any{
		"username": "budi", "role": "commenter"})
	if share["role"] != "commenter" || share["permission"] != "read" {
		t.Fatalf("commenter share view = %v", share)
	}

	share = revShare(t, andi, folderID, map[string]any{
		"username": "citra", "permission": "read"})
	if share["role"] != "viewer" {
		t.Fatalf("legacy read share role = %v", share)
	}

	if code, _ := budi.download(fileID); code != http.StatusOK {
		t.Fatalf("commenter download: %d", code)
	}
	if code, resp := budi.do("POST", "/api/nodes/"+fileID+"/comments",
		map[string]any{"body": "Bagus, lanjutkan ya."}); code != http.StatusCreated {
		t.Fatalf("commenter comment: %d %v", code, resp)
	}
	if code, resp := andi.do("GET", "/api/nodes/"+fileID+"/comments", nil); code != http.StatusOK ||
		len(resp["comments"].([]any)) != 1 {
		t.Fatalf("owner comment list: %d %v", code, resp)
	}

	if code, _ := citra.do("GET", "/api/nodes/"+fileID+"/comments", nil); code != http.StatusOK {
		t.Fatalf("viewer comment list: %d", code)
	}
	if code, _ := citra.do("POST", "/api/nodes/"+fileID+"/comments",
		map[string]any{"body": "ikut"}); code != http.StatusForbidden {
		t.Fatalf("viewer comment should be 403, got %d", code)
	}

	if code, _ := budi.do("PATCH", "/api/nodes/"+fileID,
		map[string]any{"name": "baru.txt"}); code != http.StatusForbidden {
		t.Fatalf("commenter rename: %d", code)
	}
	if code, _ := budi.do("PATCH", "/api/nodes/"+fileID,
		map[string]any{"parentId": folderID}); code != http.StatusForbidden {
		t.Fatalf("commenter move: %d", code)
	}
	if code, _ := budi.do("DELETE", "/api/nodes/"+fileID, nil); code != http.StatusForbidden {
		t.Fatalf("commenter trash: %d", code)
	}
	if code, _ := budi.upload(folderID, "budi.txt", []byte("x")); code != http.StatusForbidden {
		t.Fatalf("commenter upload: %d", code)
	}
	if code, _ := budi.do("POST", "/api/folders",
		map[string]any{"parentId": folderID, "name": "Sub"}); code != http.StatusForbidden {
		t.Fatalf("commenter folder: %d", code)
	}

	_, resp = budi.do("GET", "/api/list?view=shared", nil)
	shared := nodesOf(resp)
	if len(shared) != 1 || shared[0]["role"] != "commenter" ||
		shared[0]["permission"] != "read" || shared[0]["canComment"] != true {
		t.Fatalf("commenter node view = %v", shared)
	}

	if code, _ := budi.do("POST", "/api/nodes/"+fileID+"/comments",
		map[string]any{"body": strings.Repeat("a", 2001)}); code != http.StatusBadRequest {
		t.Fatalf("oversized comment: %d", code)
	}
	if code, _ := budi.do("POST", "/api/nodes/"+fileID+"/comments",
		map[string]any{"body": "halo\x07"}); code != http.StatusBadRequest {
		t.Fatalf("control comment: %d", code)
	}
}

func TestRevisionRestrictedDownloadInternal(t *testing.T) {
	base := newServer(t)
	andi, budi, citra := setupThreeUsers(t, base)
	_, resp := andi.upload("", "pratinjau.txt", []byte("teks pratinjau"))
	txtID := nodeID(t, resp)
	_, resp = andi.upload("", "arsip.bin", []byte{1, 2, 3})
	binID := nodeID(t, resp)

	revShare(t, andi, txtID, map[string]any{
		"username": "budi", "role": "viewer", "restrictDownload": true})
	revShare(t, andi, binID, map[string]any{
		"username": "budi", "role": "viewer", "restrictDownload": true})
	if code, _ := budi.download(txtID); code != http.StatusForbidden {
		t.Fatalf("restricted download should be 403, got %d", code)
	}

	if code, raw := revGet(t, budi, "/api/nodes/"+txtID+"/content"); code != http.StatusOK ||
		!bytes.Contains(raw, []byte("pratinjau")) {
		t.Fatalf("restricted text preview: %d %q", code, raw)
	}
	if code, _ := revGet(t, budi, "/api/nodes/"+binID+"/content"); code != http.StatusForbidden {
		t.Fatalf("restricted bin content should be 403, got %d", code)
	}

	if code, _ := andi.download(txtID); code != http.StatusOK {
		t.Fatalf("owner download: %d", code)
	}

	revShare(t, andi, txtID, map[string]any{"username": "citra", "role": "viewer"})
	if code, _ := citra.download(txtID); code != http.StatusOK {
		t.Fatalf("citra unrestricted download: %d", code)
	}
	if code, resp := andi.do("PATCH", "/api/nodes/"+txtID+"/settings",
		map[string]any{"restrictDownload": true}); code != http.StatusOK {
		t.Fatalf("settings patch: %d %v", code, resp)
	}
	if code, _ := citra.download(txtID); code != http.StatusForbidden {
		t.Fatalf("node-restricted download should be 403, got %d", code)
	}

	revShare(t, andi, txtID, map[string]any{"username": "citra", "role": "editor"})
	if code, _ := citra.download(txtID); code != http.StatusOK {
		t.Fatalf("editor download under restriction: %d", code)
	}

	if code, _ := citra.do("PATCH", "/api/nodes/"+txtID+"/settings",
		map[string]any{"restrictDownload": false}); code != http.StatusForbidden {
		t.Fatalf("editor settings patch should be 403, got %d", code)
	}
}

func TestRevisionEditorShareToggle(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	_, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Bersama"})
	folderID := nodeID(t, resp)
	revShare(t, andi, folderID, map[string]any{"username": "budi", "role": "editor"})

	revShare(t, budi, folderID, map[string]any{"username": "citra", "role": "viewer"})
	if code, resp := budi.do("GET", "/api/nodes/"+folderID+"/shares", nil); code != http.StatusOK ||
		len(resp["shares"].([]any)) != 2 || resp["canShare"] != true {
		t.Fatalf("editor share list: %d %v", code, resp)
	}

	if code, _ := andi.do("PATCH", "/api/nodes/"+folderID+"/settings",
		map[string]any{"allowEditorShare": false}); code != http.StatusOK {
		t.Fatalf("disable editor share: %d", code)
	}
	if code, _ := budi.do("POST", "/api/nodes/"+folderID+"/shares",
		map[string]any{"username": "citra", "role": "editor"}); code != http.StatusForbidden {
		t.Fatalf("editor share while disabled: %d", code)
	}
	if code, _ := budi.do("GET", "/api/nodes/"+folderID+"/links", nil); code != http.StatusForbidden {
		t.Fatalf("editor links while disabled: %d", code)
	}
	if code, _ := budi.do("GET", "/api/users/search?q=ci&nodeId="+folderID, nil); code != http.StatusForbidden {
		t.Fatalf("editor autocomplete while disabled: %d", code)
	}

	revShare(t, andi, folderID, map[string]any{"username": "citra", "role": "commenter"})
}

func TestRevisionUserAutocomplete(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	_, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Acara"})
	folderID := nodeID(t, resp)
	revShare(t, andi, folderID, map[string]any{"username": "budi", "role": "viewer"})

	search := func(c *client, q string) []map[string]any {
		t.Helper()
		code, resp := c.do("GET", "/api/users/search?q="+url.QueryEscape(q), nil)
		if code != http.StatusOK {
			t.Fatalf("search %q: %d %v", q, code, resp)
		}
		out := []map[string]any{}
		for _, u := range resp["users"].([]any) {
			out = append(out, u.(map[string]any))
		}
		return out
	}

	if got := search(andi, "bu"); len(got) != 1 || got[0]["username"] != "budi" {
		t.Fatalf("prefix bu = %v", got)
	}
	if got := search(andi, "ud"); len(got) != 0 {
		t.Fatalf("non-prefix ud = %v, want empty", got)
	}
	if got := search(andi, "b"); len(got) != 0 {
		t.Fatalf("1-char search = %v, want empty", got)
	}
	if got := search(andi, "b%"); len(got) != 0 {
		t.Fatalf("wildcard search = %v, want empty", got)
	}

	for _, u := range search(andi, "bu") {
		for _, banned := range []string{"id", "email", "passwordHash", "quotaBytes", "isAdmin"} {
			if _, present := u[banned]; present {
				t.Fatalf("autocomplete leaks %s: %v", banned, u)
			}
		}
	}

	if got := search(budi, "bu"); len(got) != 0 {
		t.Fatalf("self search = %v, want empty", got)
	}

	code, resp := andi.do("GET", "/api/users/search?q=bu&nodeId="+folderID, nil)
	if code != http.StatusOK || len(resp["users"].([]any)) != 0 {
		t.Fatalf("node-scoped search should exclude budi: %d %v", code, resp)
	}
	code, resp = andi.do("GET", "/api/users/search?q=ci&nodeId="+folderID, nil)
	if code != http.StatusOK || len(resp["users"].([]any)) != 1 {
		t.Fatalf("node-scoped search should find citra: %d %v", code, resp)
	}

	if code, _ := andi.do("GET",
		"/api/users/search?q=ci&nodeId="+strings.Repeat("0", 32), nil); code != http.StatusNotFound {
		t.Fatalf("unknown node search: %d", code)
	}
	_ = budi
}

func TestRevisionRememberMe(t *testing.T) {
	base, st := newRevServer(t)
	andi, _, _ := setupThreeUsers(t, base)
	_ = andi

	login := func(remember *bool) (*client, []*http.Cookie, map[string]any) {
		t.Helper()
		jar, _ := cookiejar.New(nil)
		c := &client{t: t, base: base, http: &http.Client{Jar: jar}}
		body := map[string]any{"username": "budi", "password": "password-budi"}
		if remember != nil {
			body["remember"] = *remember
		}
		raw, _ := json.Marshal(body)
		req, _ := http.NewRequest("POST", base+"/api/login", bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.http.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		data, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("login remember=%v: %d %s", remember, resp.StatusCode, data)
		}
		var envelope map[string]any
		json.Unmarshal(data, &envelope)
		result := envelope["result"].(map[string]any)
		for _, cookie := range resp.Cookies() {
			if cookie.Name == "drive_csrf" {
				c.csrf = cookie.Value
			}
		}
		return c, resp.Cookies(), result
	}
	sessionCookieMaxAge := func(cookies []*http.Cookie) int {
		for _, cookie := range cookies {
			if cookie.Name == "drive_session" {
				return cookie.MaxAge
			}
		}
		return -1
	}
	tru, fals := true, false

	plain, cookies, result := login(&fals)
	sess := result["session"].(map[string]any)
	if sess["remember"] != false || sess["ttlSeconds"] != float64(7*24*3600) ||
		sess["idleSeconds"] != float64(24*3600) {
		t.Fatalf("plain session view = %v", sess)
	}
	if got := sessionCookieMaxAge(cookies); got != 7*24*3600 {
		t.Fatalf("plain cookie MaxAge = %d", got)
	}

	_, cookies, _ = login(nil)
	if got := sessionCookieMaxAge(cookies); got != 7*24*3600 {
		t.Fatalf("absent-remember cookie MaxAge = %d", got)
	}
	remembered, cookies, result := login(&tru)
	sess = result["session"].(map[string]any)
	if sess["remember"] != true || sess["ttlSeconds"] != float64(30*24*3600) ||
		sess["idleSeconds"] != float64(7*24*3600) {
		t.Fatalf("remember session view = %v", sess)
	}
	if got := sessionCookieMaxAge(cookies); got != 30*24*3600 {
		t.Fatalf("remember cookie MaxAge = %d", got)
	}

	var plainRows, rememberRows int
	st.DB().QueryRow(`SELECT COUNT(*) FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE u.username = 'budi' AND s.remember = 0 AND s.idle_seconds = 86400`).Scan(&plainRows)
	st.DB().QueryRow(`SELECT COUNT(*) FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE u.username = 'budi' AND s.remember = 1 AND s.idle_seconds = 604800`).Scan(&rememberRows)
	if plainRows < 1 || rememberRows != 1 {
		t.Fatalf("stored sessions plain=%d remember=%d", plainRows, rememberRows)
	}

	twoDaysAgo := time.Now().Add(-48 * time.Hour).Unix()
	if _, err := st.DB().Exec(`UPDATE sessions SET last_seen_at = ?
		WHERE user_id = (SELECT id FROM users WHERE username = 'budi')`, twoDaysAgo); err != nil {
		t.Fatal(err)
	}
	if code, _ := plain.do("GET", "/api/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("plain session after 2d idle: %d, want 401", code)
	}
	if code, _ := remembered.do("GET", "/api/me", nil); code != http.StatusOK {
		t.Fatalf("remember session after 2d idle: %d, want 200", code)
	}
}
