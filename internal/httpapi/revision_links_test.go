package httpapi_test

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dgxodrive/internal/store"
)

func revCreateLink(t *testing.T, c *client, nodeID string, body map[string]any) (map[string]any, string) {
	t.Helper()
	code, resp := c.do("POST", "/api/nodes/"+nodeID+"/links", body)
	if code != http.StatusCreated {
		t.Fatalf("create link %v: %d %v", body, code, resp)
	}
	token, _ := resp["token"].(string)
	if len(token) < 32 {
		t.Fatalf("link token too short: %q", token)
	}
	if resp["path"] != "/api/public/"+token {
		t.Fatalf("link path = %v", resp["path"])
	}
	return resp["link"].(map[string]any), token
}

func revPublicUpload(t *testing.T, c *client, token, parentID, name string, data []byte) (int, map[string]any) {
	t.Helper()
	q := url.Values{"parentId": {parentID}, "name": {name}}
	req, err := http.NewRequest("POST",
		c.base+"/api/public/"+token+"/upload?"+q.Encode(), bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	req.ContentLength = int64(len(data))
	resp, err := c.http.Do(req)
	if err != nil {
		t.Fatal(err)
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

func TestRevisionPublicViewerRestricted(t *testing.T) {
	base, st := newRevServer(t)
	andi, _, _ := setupThreeUsers(t, base)
	anon := newClient(t, base)
	_, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Publik"})
	folderID := nodeID(t, resp)
	_, resp = andi.upload(folderID, "baca.txt", []byte("halo publik"))
	fileID := nodeID(t, resp)
	_, resp = andi.upload("", "rahasia.txt", []byte("jangan bocor"))
	secretID := nodeID(t, resp)

	link, token := revCreateLink(t, andi, folderID, map[string]any{
		"role": "viewer", "label": "Untuk tamu", "restrictDownload": true})
	if link["role"] != "viewer" || link["label"] != "Untuk tamu" ||
		link["restrictDownload"] != true {
		t.Fatalf("link view = %v", link)
	}

	sum := sha256.Sum256([]byte(token))
	var storedHash string
	if err := st.DB().QueryRow(`SELECT token_hash FROM public_links WHERE id = ?`,
		link["id"]).Scan(&storedHash); err != nil {
		t.Fatal(err)
	}
	if storedHash != hex.EncodeToString(sum[:]) || storedHash == token {
		t.Fatalf("stored token hash mismatch")
	}
	code, resp := andi.do("GET", "/api/nodes/"+folderID+"/links", nil)
	if code != http.StatusOK || len(resp["links"].([]any)) != 1 {
		t.Fatalf("link list: %d %v", code, resp)
	}
	listed := resp["links"].([]any)[0].(map[string]any)
	for _, banned := range []string{"token", "tokenHash", "nodeId", "createdBy"} {
		if _, present := listed[banned]; present {
			t.Fatalf("link DTO leaks %s: %v", banned, listed)
		}
	}

	code, resp = anon.do("GET", "/api/public/"+token, nil)
	if code != http.StatusOK || resp["role"] != "viewer" ||
		resp["canDownload"] != false || resp["canEdit"] != false {
		t.Fatalf("public root: %d %v", code, resp)
	}
	if len(nodesOf(resp)) != 1 {
		t.Fatalf("public children = %v", resp["nodes"])
	}
	if code, _ := revGet(t, anon, "/api/public/"+token+"/nodes/"+fileID+"/download"); code != http.StatusForbidden {
		t.Fatalf("restricted public download: %d, want 403", code)
	}
	if code, raw := revGet(t, anon, "/api/public/"+token+"/nodes/"+fileID+"/content"); code != http.StatusOK ||
		!bytes.Contains(raw, []byte("halo publik")) {
		t.Fatalf("restricted public preview: %d %q", code, raw)
	}

	if code, _ := anon.do("PATCH", "/api/public/"+token+"/nodes/"+fileID,
		map[string]any{"name": "baru.txt"}); code != http.StatusForbidden {
		t.Fatalf("public viewer rename: %d", code)
	}
	if code, _ := anon.do("DELETE", "/api/public/"+token+"/nodes/"+fileID, nil); code != http.StatusForbidden {
		t.Fatalf("public viewer trash: %d", code)
	}
	if code, _ := anon.do("POST", "/api/public/"+token+"/folders",
		map[string]any{"parentId": folderID, "name": "Sub"}); code != http.StatusForbidden {
		t.Fatalf("public viewer folder: %d", code)
	}
	if code, _ := revPublicUpload(t, anon, token, folderID, "x.txt", []byte("x")); code != http.StatusForbidden {
		t.Fatalf("public viewer upload: %d", code)
	}
	if code, _ := anon.do("POST", "/api/public/"+token+"/nodes/"+fileID+"/comments",
		map[string]any{"body": "hai"}); code != http.StatusForbidden {
		t.Fatalf("public viewer comment: %d", code)
	}

	codeSecret, rawSecret := revGet(t, anon, "/api/public/"+token+"/nodes/"+secretID+"/download")
	codeWrong, rawWrong := revGet(t, anon, "/api/public/"+strings.Repeat("A", 43))
	if codeSecret != http.StatusNotFound || codeWrong != http.StatusNotFound ||
		!bytes.Equal(rawSecret, rawWrong) {
		t.Fatalf("uniform 404: secret %d %q wrong %d %q",
			codeSecret, rawSecret, codeWrong, rawWrong)
	}
	if code, _ := anon.do("GET", "/api/public/"+token+"/list?parent="+secretID, nil); code != http.StatusNotFound {
		t.Fatalf("public list outside subtree: %d", code)
	}

	if code, resp := andi.do("PATCH", "/api/links/"+link["id"].(string),
		map[string]any{"role": "commenter", "restrictDownload": false}); code != http.StatusOK ||
		resp["link"].(map[string]any)["role"] != "commenter" {
		t.Fatalf("patch link: %d %v", code, resp)
	}
	if code, _ := revGet(t, anon, "/api/public/"+token+"/nodes/"+fileID+"/download"); code != http.StatusOK {
		t.Fatalf("commenter link download after patch: %d", code)
	}
	if code, resp := anon.do("POST", "/api/public/"+token+"/nodes/"+fileID+"/comments",
		map[string]any{"body": "dari tamu", "displayName": "Tamu Baik"}); code != http.StatusCreated {
		t.Fatalf("public commenter comment: %d %v", code, resp)
	}

	if code, _ := andi.do("DELETE", "/api/links/"+link["id"].(string), nil); code != http.StatusOK {
		t.Fatalf("revoke link: %d", code)
	}
	if code, _ := anon.do("GET", "/api/public/"+token, nil); code != http.StatusNotFound {
		t.Fatalf("revoked link: %d, want 404", code)
	}
}

func TestRevisionPublicLinkExpiry(t *testing.T) {
	base, st := newRevServer(t)
	andi, _, _ := setupThreeUsers(t, base)
	anon := newClient(t, base)
	_, resp := andi.upload("", "sementara.txt", []byte("sebentar"))
	fileID := nodeID(t, resp)

	if code, _ := andi.do("POST", "/api/nodes/"+fileID+"/links", map[string]any{
		"role": "viewer", "expiresAt": time.Now().Add(-time.Hour).Unix(),
	}); code != http.StatusBadRequest {
		t.Fatalf("past expiry create: %d", code)
	}
	link, token := revCreateLink(t, andi, fileID, map[string]any{
		"role": "viewer", "expiresAt": time.Now().Add(time.Hour).Unix()})
	if code, _ := anon.do("GET", "/api/public/"+token, nil); code != http.StatusOK {
		t.Fatalf("live link: %d", code)
	}

	if _, err := st.DB().Exec(`UPDATE public_links SET expires_at = ? WHERE id = ?`,
		time.Now().Add(-time.Minute).Unix(), link["id"]); err != nil {
		t.Fatal(err)
	}
	if code, _ := anon.do("GET", "/api/public/"+token, nil); code != http.StatusNotFound {
		t.Fatalf("expired link: %d, want 404", code)
	}
}

func TestRevisionPublicEditorUploadQuotaAndReshare(t *testing.T) {
	base := newServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	anon := newClient(t, base)
	_, resp := andi.do("POST", "/api/folders", map[string]any{"parentId": "", "name": "Kolab"})
	folderID := nodeID(t, resp)
	_, token := revCreateLink(t, andi, folderID, map[string]any{"role": "editor"})

	_, before := andi.do("GET", "/api/me", nil)
	usedBefore := before["user"].(map[string]any)["usedBytes"].(float64)
	payload := bytes.Repeat([]byte("e"), 5000)
	code, resp := revPublicUpload(t, anon, token, "", "dari-tamu.bin", payload)
	if code != http.StatusCreated {
		t.Fatalf("public editor upload: %d %v", code, resp)
	}
	uploadedID := nodeID(t, resp)
	_, after := andi.do("GET", "/api/me", nil)
	usedAfter := after["user"].(map[string]any)["usedBytes"].(float64)
	if usedAfter-usedBefore != float64(len(payload)) {
		t.Fatalf("owner quota for link upload: before %v after %v", usedBefore, usedAfter)
	}

	if code, _ := anon.do("POST", "/api/public/"+token+"/folders",
		map[string]any{"parentId": "", "name": "SubTamu"}); code != http.StatusCreated {
		t.Fatalf("public editor folder: %d", code)
	}
	if code, _ := anon.do("PATCH", "/api/public/"+token+"/nodes/"+uploadedID,
		map[string]any{"name": "diganti.bin"}); code != http.StatusOK {
		t.Fatalf("public editor rename: %d", code)
	}
	if code, _ := anon.do("DELETE", "/api/public/"+token+"/nodes/"+folderID, nil); code != http.StatusForbidden {
		t.Fatalf("public editor trash root: %d, want 403", code)
	}
	if code, _ := anon.do("PATCH", "/api/public/"+token+"/nodes/"+folderID,
		map[string]any{"name": "AkarBaru"}); code != http.StatusForbidden {
		t.Fatalf("public editor rename root: %d, want 403", code)
	}

	if code, resp := anon.do("POST", "/api/public/"+token+"/nodes/"+folderID+"/shares",
		map[string]any{"username": "budi", "role": "viewer"}); code != http.StatusCreated {
		t.Fatalf("public editor reshare: %d %v", code, resp)
	}
	if code, resp := budi.do("GET", "/api/list?view=shared", nil); code != http.StatusOK ||
		len(nodesOf(resp)) != 1 {
		t.Fatalf("budi shared after reshare: %d %v", code, resp)
	}

	if code, _ := andi.do("PATCH", "/api/nodes/"+folderID+"/settings",
		map[string]any{"allowEditorShare": false}); code != http.StatusOK {
		t.Fatalf("disable editor share: %d", code)
	}
	if code, _ := anon.do("POST", "/api/public/"+token+"/nodes/"+folderID+"/shares",
		map[string]any{"username": "budi", "role": "editor"}); code != http.StatusForbidden {
		t.Fatalf("public reshare while disabled: %d, want 403", code)
	}
	if code, _ := anon.do("POST", "/api/public/"+token+"/nodes/"+folderID+"/links",
		map[string]any{"role": "viewer"}); code != http.StatusForbidden {
		t.Fatalf("public link create while disabled: %d, want 403", code)
	}

	if code, _ := revPublicUpload(t, anon, token, "", "lagi.txt", []byte("x")); code != http.StatusCreated {
		t.Fatalf("public editor upload after share-disable: %d", code)
	}
	if code, _ := anon.do("DELETE", "/api/public/"+token+"/nodes/"+uploadedID, nil); code != http.StatusOK {
		t.Fatalf("public editor trash child: %d", code)
	}
}

func TestRevisionMigrationFromLegacySchema(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "drive.db")
	db, err := sql.Open("sqlite3", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	legacy := `
CREATE TABLE users (
  id TEXT PRIMARY KEY, username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  display_name TEXT NOT NULL, password_hash TEXT NOT NULL,
  is_admin INTEGER NOT NULL DEFAULT 0, quota_bytes INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL, disabled INTEGER NOT NULL DEFAULT 0);
CREATE TABLE blobs (
  id TEXT PRIMARY KEY, size INTEGER NOT NULL, sha256 TEXT NOT NULL,
  created_at INTEGER NOT NULL);
CREATE TABLE nodes (
  id TEXT PRIMARY KEY, owner_id TEXT NOT NULL REFERENCES users(id),
  parent_id TEXT REFERENCES nodes(id), name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('file','folder')),
  blob_id TEXT REFERENCES blobs(id), size INTEGER NOT NULL DEFAULT 0,
  mime TEXT NOT NULL DEFAULT '', trashed_at INTEGER,
  created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL);
CREATE TABLE shares (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  grantee_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  permission TEXT NOT NULL CHECK (permission IN ('read','write')),
  created_by TEXT NOT NULL, created_at INTEGER NOT NULL,
  UNIQUE(node_id, grantee_id));
CREATE TABLE sessions (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL, expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL, last_seen_at INTEGER NOT NULL DEFAULT 0);
CREATE TABLE uploads (
  id TEXT PRIMARY KEY, owner_id TEXT NOT NULL, size INTEGER NOT NULL,
  created_at INTEGER NOT NULL);
INSERT INTO users VALUES
  ('u-owner','pemilik','Pemilik','x',1,1000000,1700000000,0),
  ('u-read','pembaca','Pembaca','x',0,1000000,1700000000,0),
  ('u-write','penulis','Penulis','x',0,1000000,1700000000,0);
INSERT INTO nodes VALUES
  ('n-root','u-owner',NULL,'','folder',NULL,0,'',NULL,1700000000,1700000000),
  ('n-folder','u-owner','n-root','Arsip','folder',NULL,0,'',NULL,1700000000,1700000000);
INSERT INTO shares VALUES
  ('s-read','n-folder','u-read','read','u-owner',1700000000),
  ('s-write','n-folder','u-write','write','u-owner',1700000000);
INSERT INTO sessions VALUES
  ('hash-1','u-owner','csrf-hash',1999999999,1700000000,1700000000);`
	if _, err := db.Exec(legacy); err != nil {
		t.Fatal(err)
	}
	db.Close()

	for round := 0; round < 2; round++ {
		st, err := store.Open(dir)
		if err != nil {
			t.Fatalf("open round %d: %v", round, err)
		}
		shares, err := st.SharesOfNode("n-folder")
		if err != nil {
			t.Fatal(err)
		}
		roles := map[string]string{}
		for _, sh := range shares {
			roles[sh.Username] = sh.Permission
			if sh.RestrictDownload {
				t.Fatalf("migrated share restricted by default: %+v", sh)
			}
		}
		if roles["pembaca"] != "viewer" || roles["penulis"] != "editor" {
			t.Fatalf("round %d migrated roles = %v", round, roles)
		}
		node, err := st.NodeByID("n-folder")
		if err != nil {
			t.Fatal(err)
		}
		if !node.AllowEditorShare || node.RestrictDownload {
			t.Fatalf("round %d node defaults = %+v", round, node)
		}
		sess, err := st.SessionByHash("hash-1")
		if err != nil {
			t.Fatalf("round %d legacy session lost: %v", round, err)
		}
		if !sess.Remember || sess.IdleSeconds != store.SessionIdleSeconds {
			t.Fatalf("round %d legacy session policy = %+v", round, sess)
		}

		if links, err := st.LinksOfNode("n-folder"); err != nil || len(links) != 0 {
			t.Fatalf("round %d links = %v %v", round, links, err)
		}
		if comments, err := st.ListComments("n-folder"); err != nil || len(comments) != 0 {
			t.Fatalf("round %d comments = %v %v", round, comments, err)
		}
		if _, err := os.Stat(dbPath); err != nil {
			t.Fatal(err)
		}
		st.Close()
	}
}
