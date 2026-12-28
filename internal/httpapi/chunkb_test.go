package httpapi_test

import (
	"bytes"
	"encoding/json"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/blob"
	"dgxodrive/internal/httpapi"
	"dgxodrive/internal/store"
)

func userIDOf(t *testing.T, admin *client, username string) string {
	t.Helper()
	code, resp := admin.do("GET", "/api/admin/users", nil)
	if code != http.StatusOK {
		t.Fatalf("list users: %d %v", code, resp)
	}
	for _, item := range resp["users"].([]any) {
		u := item.(map[string]any)
		if u["username"] == username {
			return u["id"].(string)
		}
	}
	t.Fatalf("user %s not found", username)
	return ""
}

func TestChunkBGroupsAndGroupShare(t *testing.T) {
	base := newServer(t)
	andi, budi, citra := setupThreeUsers(t, base)

	if code, _ := budi.do("GET", "/api/admin/groups", nil); code != http.StatusForbidden {
		t.Fatalf("non-admin groups: %d", code)
	}
	code, resp := andi.do("POST", "/api/admin/groups", map[string]any{"name": "Tim"})
	if code != http.StatusCreated {
		t.Fatalf("create group: %d %v", code, resp)
	}
	groupID := resp["group"].(map[string]any)["id"].(string)
	budiID := userIDOf(t, andi, "budi")
	if code, resp := andi.do("POST", "/api/admin/groups/"+groupID+"/members",
		map[string]any{"userId": budiID}); code != http.StatusCreated {
		t.Fatalf("add member: %d %v", code, resp)
	}

	code, resp = andi.upload("", "rahasia.txt", []byte("isi grup"))
	if code != http.StatusCreated {
		t.Fatalf("upload: %d %v", code, resp)
	}
	fileID := nodeID(t, resp)
	code, resp = andi.do("POST", "/api/nodes/"+fileID+"/group-shares",
		map[string]any{"groupId": groupID, "role": "viewer"})
	if code != http.StatusCreated {
		t.Fatalf("group share: %d %v", code, resp)
	}
	shareID := resp["groupShare"].(map[string]any)["id"].(string)

	if code, data := budi.download(fileID); code != http.StatusOK ||
		string(data) != "isi grup" {
		t.Fatalf("member download: %d %q", code, data)
	}
	if code, _ := citra.download(fileID); code != http.StatusNotFound {
		t.Fatalf("non-member download: %d", code)
	}

	code, resp = andi.do("GET", "/api/nodes/"+fileID+"/shares", nil)
	if code != http.StatusOK || len(resp["groupShares"].([]any)) != 1 {
		t.Fatalf("shares list: %d %v", code, resp)
	}

	if code, _ := andi.do("DELETE",
		"/api/admin/groups/"+groupID+"/members/"+budiID, nil); code != http.StatusOK {
		t.Fatalf("remove member: %d", code)
	}
	if code, _ := budi.download(fileID); code != http.StatusNotFound {
		t.Fatalf("download after removal: %d", code)
	}
	if code, _ := andi.do("DELETE", "/api/group-shares/"+shareID, nil); code != http.StatusOK {
		t.Fatalf("delete group share: %d", code)
	}
	if code, _ := andi.do("DELETE", "/api/admin/groups/"+groupID, nil); code != http.StatusOK {
		t.Fatalf("delete group: %d", code)
	}
}

func TestChunkBPolicy(t *testing.T) {
	base := newServer(t)
	andi, _, _ := setupThreeUsers(t, base)

	policy := map[string]any{
		"minPasswordLength": 12, "allowPublicLinks": false,
		"maxLinkExpiryDays": 7, "requireTotp": false,
		"defaultQuotaBytes": 12345,
	}
	if code, resp := andi.do("PUT", "/api/admin/policy", policy); code != http.StatusOK {
		t.Fatalf("put policy: %d %v", code, resp)
	}

	if code, _ := andi.do("POST", "/api/admin/users", map[string]any{
		"username": "dodi", "password": "short-pass"}); code != http.StatusBadRequest {
		t.Fatalf("short password: %d", code)
	}
	code, resp := andi.do("POST", "/api/admin/users", map[string]any{
		"username": "dodi", "password": "password-dodi-panjang"})
	if code != http.StatusCreated {
		t.Fatalf("create dodi: %d %v", code, resp)
	}
	if quota := resp["user"].(map[string]any)["quotaBytes"].(float64); quota != 12345 {
		t.Fatalf("default quota: %v", quota)
	}

	code, resp = andi.upload("", "tautan.txt", []byte("x"))
	fileID := nodeID(t, resp)

	if code, _ := andi.do("POST", "/api/nodes/"+fileID+"/links",
		map[string]any{"role": "viewer"}); code != http.StatusForbidden {
		t.Fatalf("link while disabled: %d", code)
	}
	policy["allowPublicLinks"] = true
	if code, _ := andi.do("PUT", "/api/admin/policy", policy); code != http.StatusOK {
		t.Fatalf("re-put policy: %d", code)
	}

	if code, _ := andi.do("POST", "/api/nodes/"+fileID+"/links",
		map[string]any{"role": "viewer"}); code != http.StatusForbidden {
		t.Fatalf("link without expiry: %d", code)
	}
	far := time.Now().Add(30 * 24 * time.Hour).Unix()
	if code, _ := andi.do("POST", "/api/nodes/"+fileID+"/links",
		map[string]any{"role": "viewer", "expiresAt": far}); code != http.StatusForbidden {
		t.Fatalf("link past cap: %d", code)
	}
	near := time.Now().Add(24 * time.Hour).Unix()
	code, resp = andi.do("POST", "/api/nodes/"+fileID+"/links",
		map[string]any{"role": "viewer", "expiresAt": near})
	if code != http.StatusCreated {
		t.Fatalf("link within cap: %d %v", code, resp)
	}
	linkID := resp["link"].(map[string]any)["id"].(string)
	if code, _ := andi.do("PATCH", "/api/links/"+linkID,
		map[string]any{"expiresAt": 0}); code != http.StatusForbidden {
		t.Fatalf("clear expiry past cap: %d", code)
	}
}

func enrollTOTP(t *testing.T, c *client, password string) []any {
	t.Helper()
	code, resp := c.do("POST", "/api/totp/enroll",
		map[string]any{"password": password})
	if code != http.StatusOK {
		t.Fatalf("enroll: %d %v", code, resp)
	}
	secret := resp["secret"].(string)
	code6, err := auth.TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	code, resp = c.do("POST", "/api/totp/confirm", map[string]any{"code": code6})
	if code != http.StatusOK {
		t.Fatalf("confirm: %d %v", code, resp)
	}
	codes := resp["backupCodes"].([]any)
	if len(codes) != 10 {
		t.Fatalf("backup codes: %d", len(codes))
	}
	return codes
}

func TestChunkBTOTPLoginAndForcedEnroll(t *testing.T) {
	base := newServer(t)
	andi, budi, citra := setupThreeUsers(t, base)

	codes := enrollTOTP(t, budi, "password-budi")
	if code, resp := budi.do("GET", "/api/totp/status", nil); code != http.StatusOK ||
		resp["enabled"] != true {
		t.Fatalf("status: %d %v", code, resp)
	}
	budi.do("POST", "/api/logout", nil)
	code, resp := budi.do("POST", "/api/login", map[string]any{
		"username": "budi", "password": "password-budi"})
	if code != http.StatusOK || resp["mfa"].(map[string]any)["pending"] != true {
		t.Fatalf("pending login: %d %v", code, resp)
	}
	code, resp = budi.do("GET", "/api/list", nil)
	if code != http.StatusForbidden || resp["code"] != "mfa_required" {
		t.Fatalf("pending gate: %d %v", code, resp)
	}
	if code, _ := budi.do("POST", "/api/totp/verify",
		map[string]any{"code": "000000"}); code != http.StatusUnauthorized {
		t.Fatalf("wrong verify: %d", code)
	}

	if code, resp := budi.do("POST", "/api/totp/verify",
		map[string]any{"code": codes[0]}); code != http.StatusOK {
		t.Fatalf("verify: %d %v", code, resp)
	}
	if code, _ := budi.do("GET", "/api/list", nil); code != http.StatusOK {
		t.Fatalf("list after verify: %d", code)
	}

	if code, resp := andi.do("PUT", "/api/admin/policy", map[string]any{
		"minPasswordLength": 8, "allowPublicLinks": true,
		"maxLinkExpiryDays": 0, "requireTotp": true,
		"defaultQuotaBytes": 0}); code != http.StatusOK {
		t.Fatalf("require totp: %d %v", code, resp)
	}
	citra.do("POST", "/api/logout", nil)
	code, resp = citra.do("POST", "/api/login", map[string]any{
		"username": "citra", "password": "password-citra"})
	mfa := resp["mfa"].(map[string]any)
	if code != http.StatusOK || mfa["pending"] != true ||
		mfa["enrollRequired"] != true {
		t.Fatalf("forced enroll login: %d %v", code, resp)
	}
	if code, _ := citra.do("GET", "/api/list", nil); code != http.StatusForbidden {
		t.Fatalf("forced gate: %d", code)
	}
	enrollTOTP(t, citra, "password-citra")
	if code, _ := citra.do("GET", "/api/list", nil); code != http.StatusOK {
		t.Fatalf("list after forced enroll: %d", code)
	}

	if code, _ := citra.do("POST", "/api/totp/disable", map[string]any{
		"password": "password-citra", "code": "000000"}); code != http.StatusForbidden {
		t.Fatalf("disable while required: %d", code)
	}

	citraID := userIDOf(t, andi, "citra")
	if code, _ := andi.do("POST", "/api/admin/users/"+citraID+"/reset-totp",
		nil); code != http.StatusOK {
		t.Fatalf("admin reset totp: %d", code)
	}
}

func TestChunkBHealthAdminOnly(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	if code, _ := budi.do("GET", "/api/admin/health", nil); code != http.StatusForbidden {
		t.Fatalf("non-admin health: %d", code)
	}
	code, resp := andi.do("GET", "/api/admin/health", nil)
	if code != http.StatusOK {
		t.Fatalf("health: %d %v", code, resp)
	}
	health := resp["health"].(map[string]any)
	ids := map[string]bool{}
	for _, item := range health["checks"].([]any) {
		ids[item.(map[string]any)["id"].(string)] = true
	}
	for _, want := range []string{"integrity", "secure-cookies", "tls", "lan-setup", "public-links"} {
		if !ids[want] {
			t.Fatalf("health missing check %s in %v", want, ids)
		}
	}
}

func (c *client) mountUpload(mountID, dir, name string, data []byte) (int, map[string]any) {
	c.t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	part, _ := mw.CreateFormFile("file", name)
	part.Write(data)
	mw.Close()
	req, err := http.NewRequest("POST",
		c.base+"/api/mounts/"+mountID+"/upload?path="+dir, &buf)
	if err != nil {
		c.t.Fatal(err)
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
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

func (c *client) getRaw(path string) (int, []byte) {
	c.t.Helper()
	resp, err := c.http.Get(c.base + path)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, raw
}

func TestChunkBMounts(t *testing.T) {
	base := newServer(t)
	andi, budi, citra := setupThreeUsers(t, base)
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "halo.txt"), []byte("dari mount"), 0o644)
	os.Symlink("/etc/passwd", filepath.Join(root, "tautan"))

	budiID := userIDOf(t, andi, "budi")
	code, resp := andi.do("POST", "/api/admin/mounts", map[string]any{
		"name": "Arsip", "rootPath": root, "readOnly": false,
		"access": []map[string]any{
			{"subjectType": "user", "subjectId": budiID, "access": "write"}},
	})
	if code != http.StatusCreated {
		t.Fatalf("create mount: %d %v", code, resp)
	}
	mountID := resp["mount"].(map[string]any)["id"].(string)

	if code, resp := budi.do("GET", "/api/mounts", nil); code != http.StatusOK ||
		len(resp["mounts"].([]any)) != 1 {
		t.Fatalf("budi mounts: %d %v", code, resp)
	}
	if code, _ := citra.do("GET", "/api/mounts/"+mountID+"/list", nil); code != http.StatusNotFound {
		t.Fatalf("citra mount list: %d", code)
	}
	if code, data := budi.getRaw("/api/mounts/" + mountID +
		"/download?path=halo.txt"); code != http.StatusOK ||
		string(data) != "dari mount" {
		t.Fatalf("mount download: %d %q", code, data)
	}

	if code, _ := budi.getRaw("/api/mounts/" + mountID +
		"/download?path=../halo.txt"); code != http.StatusBadRequest {
		t.Fatalf("traversal: %d", code)
	}
	if code, _ := budi.getRaw("/api/mounts/" + mountID +
		"/download?path=tautan"); code != http.StatusBadRequest {
		t.Fatalf("symlink: %d", code)
	}

	if code, resp := budi.mountUpload(mountID, "", "baru.txt",
		[]byte("unggahan")); code != http.StatusCreated {
		t.Fatalf("mount upload: %d %v", code, resp)
	}
	if code, _ := budi.do("POST", "/api/mounts/"+mountID+"/mkdir",
		map[string]any{"path": "sub"}); code != http.StatusCreated {
		t.Fatalf("mount mkdir: %d", code)
	}
	if code, _ := budi.do("PATCH", "/api/mounts/"+mountID+"/rename",
		map[string]any{"from": "baru.txt", "to": "sub/baru.txt"}); code != http.StatusOK {
		t.Fatalf("mount rename: %d", code)
	}
	if code, _ := budi.do("DELETE",
		"/api/mounts/"+mountID+"/entry?path=sub&recursive=true", nil); code != http.StatusOK {
		t.Fatalf("mount delete: %d", code)
	}

	if code, _ := andi.do("PATCH", "/api/admin/mounts/"+mountID,
		map[string]any{"readOnly": true}); code != http.StatusOK {
		t.Fatalf("patch mount: %d", code)
	}
	if code, _ := budi.mountUpload(mountID, "", "lagi.txt",
		[]byte("x")); code != http.StatusForbidden {
		t.Fatalf("read-only upload: %d", code)
	}

	if code, _ := andi.do("DELETE", "/api/admin/mounts/"+mountID, nil); code != http.StatusOK {
		t.Fatalf("delete mount: %d", code)
	}
	if data, err := os.ReadFile(filepath.Join(root, "halo.txt")); err != nil ||
		string(data) != "dari mount" {
		t.Fatalf("folder after detach: %q %v", data, err)
	}
}

func TestChunkBWizardDataDirRestart(t *testing.T) {
	bootstrap := t.TempDir()
	chosen := filepath.Join(t.TempDir(), "drive-data")
	st, err := store.Open(bootstrap)
	if err != nil {
		t.Fatal(err)
	}
	webFS := fstest.MapFS{"index.html": {Data: []byte("<html>drive</html>")}}
	srv := httpapi.New(st, blob.New(bootstrap), webFS,
		httpapi.Config{BootstrapDir: bootstrap})
	ts := httptest.NewServer(srv.Handler())
	admin := newClient(t, ts.URL)

	code, resp := admin.do("GET", "/api/status", nil)
	if code != http.StatusOK || resp["canChooseDataDir"] != true {
		t.Fatalf("status wizard: %d %v", code, resp)
	}
	code, resp = admin.do("POST", "/api/setup/data-dir",
		map[string]any{"path": chosen})
	if code != http.StatusOK || resp["dataDir"] != chosen {
		t.Fatalf("wizard: %d %v", code, resp)
	}
	code, resp = admin.do("POST", "/api/setup", map[string]any{
		"username": "andi", "displayName": "Andi", "password": "password-andi"})
	if code != http.StatusCreated {
		t.Fatalf("setup after wizard: %d %v", code, resp)
	}

	if code, _ := admin.do("POST", "/api/setup/data-dir",
		map[string]any{"path": filepath.Join(t.TempDir(), "lain")}); code != http.StatusConflict {
		t.Fatalf("wizard after setup: %d", code)
	}
	ts.Close()
	srv.Close()

	resolved, err := store.ResolveDataDir(bootstrap)
	if err != nil || resolved != chosen {
		t.Fatalf("resolve: %q %v", resolved, err)
	}
	if _, err := os.Stat(filepath.Join(chosen, "drive.db")); err != nil {
		t.Fatalf("db in chosen: %v", err)
	}
	st2, err := store.Open(resolved)
	if err != nil {
		t.Fatal(err)
	}
	defer st2.Close()
	srv2 := httpapi.New(st2, blob.New(resolved), webFS,
		httpapi.Config{BootstrapDir: bootstrap})
	ts2 := httptest.NewServer(srv2.Handler())
	defer ts2.Close()
	again := newClient(t, ts2.URL)
	if code, resp := again.do("POST", "/api/login", map[string]any{
		"username": "andi", "password": "password-andi"}); code != http.StatusOK {
		t.Fatalf("login after restart: %d %v", code, resp)
	}
	if !strings.Contains(chosen, "drive-data") {
		t.Fatal("chosen path sanity")
	}
}
