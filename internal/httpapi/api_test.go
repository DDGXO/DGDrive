package httpapi_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"testing/fstest"

	"dgxodrive/internal/blob"
	"dgxodrive/internal/httpapi"
	"dgxodrive/internal/store"
)

type client struct {
	t    *testing.T
	base string
	http *http.Client
	csrf string
}

func newServer(t *testing.T) string {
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
	return ts.URL
}

func newClient(t *testing.T, base string) *client {
	jar, _ := cookiejar.New(nil)
	return &client{t: t, base: base, http: &http.Client{Jar: jar}}
}

func (c *client) do(method, path string, body any) (int, map[string]any) {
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
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	for _, cookie := range resp.Cookies() {
		if (cookie.Name == "drive_csrf" || cookie.Name == "__Host-drive_csrf") && cookie.Value != "" {
			c.csrf = cookie.Value
		}
	}
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	if len(raw) > 0 {
		json.Unmarshal(raw, &out)
	}
	if inner, ok := out["result"].(map[string]any); ok {
		return resp.StatusCode, inner
	}
	return resp.StatusCode, out
}

func (c *client) upload(parentID, name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	q := url.Values{"parentId": {parentID}, "name": {name}}
	req, err := http.NewRequest("POST", c.base+"/api/upload?"+q.Encode(), bytes.NewReader(data))
	if err != nil {
		c.t.Fatal(err)
	}
	req.ContentLength = int64(len(data))
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.http.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	out := map[string]any{}
	json.Unmarshal(raw, &out)
	if inner, ok := out["result"].(map[string]any); ok {
		return resp.StatusCode, inner
	}
	return resp.StatusCode, out
}

func (c *client) download(id string) (int, []byte) {
	c.t.Helper()
	resp, err := c.http.Get(c.base + "/api/nodes/" + id + "/download")
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func nodeID(t *testing.T, resp map[string]any) string {
	t.Helper()
	node, ok := resp["node"].(map[string]any)
	if !ok {
		t.Fatalf("no node in %v", resp)
	}
	return node["id"].(string)
}

func nodesOf(resp map[string]any) []map[string]any {
	raw, _ := resp["nodes"].([]any)
	out := []map[string]any{}
	for _, item := range raw {
		if m, ok := item.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

func setupThreeUsers(t *testing.T, base string) (andi, budi, citra *client) {
	t.Helper()
	andi = newClient(t, base)
	code, _ := andi.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi", "password": "password-andi"})
	if code != http.StatusCreated {
		t.Fatalf("setup: %d", code)
	}
	for _, name := range []string{"budi", "citra"} {
		code, resp := andi.do("POST", "/api/admin/users", map[string]any{
			"username": name, "displayName": strings.Title(name),
			"password": "password-" + name})
		if code != http.StatusCreated {
			t.Fatalf("create %s: %d %v", name, code, resp)
		}
	}
	budi = newClient(t, base)
	if code, _ := budi.do("POST", "/api/login", map[string]any{
		"username": "budi", "password": "password-budi"}); code != http.StatusOK {
		t.Fatalf("budi login: %d", code)
	}
	citra = newClient(t, base)
	if code, _ := citra.do("POST", "/api/login", map[string]any{
		"username": "citra", "password": "password-citra"}); code != http.StatusOK {
		t.Fatalf("citra login: %d", code)
	}
	return andi, budi, citra
}

func TestAuthAndSetup(t *testing.T) {
	base := newServer(t)
	anon := newClient(t, base)
	if code, _ := anon.do("GET", "/api/me", nil); code != http.StatusUnauthorized {
		t.Fatalf("anon me: %d", code)
	}
	andi, _, _ := setupThreeUsers(t, base)
	if code, _ := andi.do("POST", "/api/setup", map[string]any{
		"username": "x", "password": "password-x"}); code != http.StatusConflict {
		t.Fatalf("second setup: %d", code)
	}
	bad := newClient(t, base)
	if code, _ := bad.do("POST", "/api/login", map[string]any{
		"username": "andi", "password": "salah-password"}); code != http.StatusUnauthorized {
		t.Fatalf("bad login: %d", code)
	}

	andi.csrf = "token-palsu"
	if code, _ := andi.do("POST", "/api/folders", map[string]any{
		"parentId": "", "name": "Tanpa CSRF"}); code != http.StatusForbidden {
		t.Fatalf("csrf: %d", code)
	}
}

func TestUploadDownloadIsolation(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)

	code, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Proyek"})
	if code != http.StatusCreated {
		t.Fatalf("folder: %d %v", code, resp)
	}
	folderID := nodeID(t, resp)

	payload := bytes.Repeat([]byte("dgxo-drive-"), 5000)
	code, resp = andi.upload(folderID, "laporan.txt", payload)
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, resp)
	}
	fileID := nodeID(t, resp)

	code, got := andi.download(fileID)
	if code != http.StatusOK || !bytes.Equal(got, payload) {
		t.Fatalf("download mismatch: %d, %d bytes", code, len(got))
	}

	if code, _ := budi.download(fileID); code != http.StatusNotFound {
		t.Fatalf("budi download should be 404 (uniform no-access), got %d", code)
	}
	if code, _ := budi.do("GET", "/api/list?parent="+folderID, nil); code != http.StatusNotFound {
		t.Fatalf("budi list should be 404, got %d", code)
	}
	if code, resp := budi.do("GET", "/api/list?view=my", nil); code != http.StatusOK ||
		len(nodesOf(resp)) != 0 {
		t.Fatalf("budi root should be empty: %d %v", code, resp)
	}

	if code, _ := andi.upload(folderID, "laporan.txt", []byte("x")); code != http.StatusConflict {
		t.Fatalf("conflict upload: %d", code)
	}
	if code, _ := andi.upload(folderID, "../jahat.txt", []byte("x")); code != http.StatusBadRequest {
		t.Fatalf("traversal upload: %d", code)
	}
	if code, _ := andi.do("POST", "/api/folders", map[string]any{
		"parentId": "", "name": "Proyek"}); code != http.StatusConflict {
		t.Fatalf("conflict folder: %d", code)
	}
}

func TestShareReadWriteAndQuota(t *testing.T) {
	base := newServer(t)
	andi, budi, citra := setupThreeUsers(t, base)

	_, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Bersama"})
	folderID := nodeID(t, resp)
	_, resp = andi.upload(folderID, "milik-andi.txt", []byte("isi andi"))
	fileID := nodeID(t, resp)

	if code, resp := andi.do("POST", fmt.Sprintf("/api/nodes/%s/shares", folderID),
		map[string]any{"username": "budi", "permission": "read"}); code != http.StatusCreated {
		t.Fatalf("share budi: %d %v", code, resp)
	}
	if code, resp := andi.do("POST", fmt.Sprintf("/api/nodes/%s/shares", folderID),
		map[string]any{"username": "citra", "permission": "write"}); code != http.StatusCreated {
		t.Fatalf("share citra: %d %v", code, resp)
	}

	if code, resp := budi.do("GET", "/api/list?view=shared", nil); code != http.StatusOK ||
		len(nodesOf(resp)) != 1 {
		t.Fatalf("budi shared list: %d %v", code, resp)
	}
	if code, _ := budi.download(fileID); code != http.StatusOK {
		t.Fatalf("budi read download: %d", code)
	}
	if code, _ := budi.upload(folderID, "budi.txt", []byte("x")); code != http.StatusForbidden {
		t.Fatalf("budi read-only upload should be 403, got %d", code)
	}
	if code, _ := budi.do("DELETE", "/api/nodes/"+fileID, nil); code != http.StatusForbidden {
		t.Fatalf("budi read-only delete should be 403, got %d", code)
	}

	_, before := andi.do("GET", "/api/me", nil)
	usedBefore := before["user"].(map[string]any)["usedBytes"].(float64)
	payload := bytes.Repeat([]byte("c"), 10000)
	if code, resp := citra.upload(folderID, "dari-citra.bin", payload); code != http.StatusCreated {
		t.Fatalf("citra upload: %d %v", code, resp)
	}
	_, after := andi.do("GET", "/api/me", nil)
	usedAfter := after["user"].(map[string]any)["usedBytes"].(float64)
	if usedAfter-usedBefore != float64(len(payload)) {
		t.Fatalf("owner quota: before %v after %v", usedBefore, usedAfter)
	}
	_, citraMe := citra.do("GET", "/api/me", nil)
	if used := citraMe["user"].(map[string]any)["usedBytes"].(float64); used != 0 {
		t.Fatalf("citra used should be 0, got %v", used)
	}

	if code, _ := citra.do("DELETE", "/api/nodes/"+folderID, nil); code != http.StatusForbidden {
		t.Fatalf("citra trash share root should be 403, got %d", code)
	}
}

func TestTrashRestorePermanentAndQuotaLimit(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)

	_, resp := andi.upload("", "buang.txt", []byte("sampah"))
	fileID := nodeID(t, resp)
	if code, _ := andi.do("DELETE", "/api/nodes/"+fileID, nil); code != http.StatusOK {
		t.Fatalf("trash: %d", code)
	}
	if code, resp := andi.do("GET", "/api/list?view=trash", nil); code != http.StatusOK ||
		len(nodesOf(resp)) != 1 {
		t.Fatalf("trash list: %d %v", code, resp)
	}
	if code, _ := andi.do("POST", "/api/nodes/"+fileID+"/restore", nil); code != http.StatusOK {
		t.Fatalf("restore: %d", code)
	}
	if code, _ := andi.download(fileID); code != http.StatusOK {
		t.Fatalf("download after restore: %d", code)
	}
	andi.do("DELETE", "/api/nodes/"+fileID, nil)
	if code, _ := andi.do("DELETE", "/api/nodes/"+fileID+"/permanent", nil); code != http.StatusOK {
		t.Fatalf("permanent: %d", code)
	}
	if code, _ := andi.download(fileID); code != http.StatusNotFound {
		t.Fatalf("download after permanent should be 404, got %d", code)
	}

	_, users := andi.do("GET", "/api/admin/users", nil)
	var budiID string
	for _, u := range users["users"].([]any) {
		m := u.(map[string]any)
		if m["username"] == "budi" {
			budiID = m["id"].(string)
		}
	}
	if code, _ := andi.do("PATCH", "/api/admin/users/"+budiID,
		map[string]any{"quotaBytes": 100}); code != http.StatusOK {
		t.Fatalf("set quota: %d", code)
	}
	if code, _ := budi.upload("", "besar.bin", bytes.Repeat([]byte("x"), 1000)); code != http.StatusInsufficientStorage {
		t.Fatalf("over-quota upload should be 507, got %d", code)
	}
	if code, _ := budi.upload("", "kecil.bin", bytes.Repeat([]byte("x"), 50)); code != http.StatusCreated {
		t.Fatalf("under-quota upload: %d", code)
	}

	if code, _ := budi.do("GET", "/api/admin/users", nil); code != http.StatusForbidden {
		t.Fatalf("budi admin list should be 403, got %d", code)
	}
}
