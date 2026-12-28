package httpapi_test

import (
	"bytes"
	"encoding/json"
	"hash/crc32"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"

	"dgxodrive/internal/blob"
	"dgxodrive/internal/httpapi"
	"dgxodrive/internal/store"
	"dgxodrive/internal/thumb"
)

func secServer(t *testing.T) (string, *store.Store, string, *httpapi.Server) {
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
	return ts.URL, st, dir, srv
}

func secUnwrap(resp map[string]any) map[string]any {
	if result, ok := resp["result"].(map[string]any); ok {
		return result
	}
	return resp
}

func secDo(c *client, method, path string, body any) (int, map[string]any) {
	code, resp := c.do(method, path, body)
	return code, secUnwrap(resp)
}

func secNodeID(t *testing.T, resp map[string]any) string {
	t.Helper()
	node, ok := secUnwrap(resp)["node"].(map[string]any)
	if !ok {
		t.Fatalf("no node in %v", resp)
	}
	return node["id"].(string)
}

func secUpload(t *testing.T, c *client, parentID, name string, data []byte) string {
	t.Helper()
	code, resp := c.upload(parentID, name, data)
	if code != http.StatusCreated {
		t.Fatalf("upload %s: %d %v", name, code, resp)
	}
	return secNodeID(t, resp)
}

func secFolder(t *testing.T, c *client, parentID, name string) string {
	t.Helper()
	code, resp := secDo(c, "POST", "/api/folders", map[string]any{
		"parentId": parentID, "name": name})
	if code != http.StatusCreated {
		t.Fatalf("create folder %s: %d %v", name, code, resp)
	}
	return secNodeID(t, resp)
}

func secRaw(t *testing.T, c *client, path string) (int, http.Header, []byte) {
	t.Helper()
	resp, err := c.http.Get(c.base + path)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, resp.Header, raw
}

func secShare(t *testing.T, c *client, nodeID, username, perm string) string {
	t.Helper()
	code, resp := secDo(c, "POST", "/api/nodes/"+nodeID+"/shares",
		map[string]any{"username": username, "permission": perm})
	if code != http.StatusCreated {
		t.Fatalf("share to %s: %d %v", username, code, resp)
	}
	share, ok := resp["share"].(map[string]any)
	if !ok {
		t.Fatalf("no share in %v", resp)
	}
	return share["id"].(string)
}

func secNames(resp map[string]any) map[string]bool {
	out := map[string]bool{}
	for _, n := range nodesOf(secUnwrap(resp)) {
		if name, ok := n["name"].(string); ok {
			out[name] = true
		}
	}
	return out
}

func TestSecurityStoredXSSAndRenameMime(t *testing.T) {
	base, st, _, _ := secServer(t)
	andi, _, _ := setupThreeUsers(t, base)

	for _, name := range []string{"evil.html", "data.xml", "img.svg", "app.js", "page.xhtml"} {
		id := secUpload(t, andi, "", name, []byte("<script>alert(1)</script>"))
		code, header, _ := secRaw(t, andi, "/api/nodes/"+id+"/content")
		if code != http.StatusOK {
			t.Fatalf("%s content: %d", name, code)
		}
		ctype := header.Get("Content-Type")
		if strings.Contains(ctype, "text/html") || strings.Contains(ctype, "svg") ||
			strings.Contains(ctype, "xml") || strings.Contains(ctype, "javascript") {
			t.Errorf("%s served as %q", name, ctype)
		}
		if !strings.HasPrefix(ctype, "application/octet-stream") {
			t.Errorf("%s content-type = %q, want octet-stream", name, ctype)
		}
		if !strings.HasPrefix(header.Get("Content-Disposition"), "attachment") {
			t.Errorf("%s disposition = %q, want attachment", name, header.Get("Content-Disposition"))
		}
		if got := header.Get("Content-Security-Policy"); got != "default-src 'none'; sandbox" {
			t.Errorf("%s CSP = %q", name, got)
		}
		if header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s missing nosniff", name)
		}

		_, dlHeader, _ := secRaw(t, andi, "/api/nodes/"+id+"/download")
		if dlHeader.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
			t.Errorf("%s download CSP = %q", name, dlHeader.Get("Content-Security-Policy"))
		}
	}

	for _, name := range []string{"note.md", "data.json", "plain.txt"} {
		id := secUpload(t, andi, "", name, []byte("<b>halo</b>"))
		_, header, _ := secRaw(t, andi, "/api/nodes/"+id+"/content")
		if !strings.HasPrefix(header.Get("Content-Type"), "text/plain") {
			t.Errorf("%s content-type = %q, want text/plain", name, header.Get("Content-Type"))
		}
		if !strings.HasPrefix(header.Get("Content-Disposition"), "inline") {
			t.Errorf("%s disposition = %q, want inline", name, header.Get("Content-Disposition"))
		}
	}

	legacy := secUpload(t, andi, "", "legacy.txt", []byte("<script>alert(2)</script>"))
	if _, err := st.DB().Exec(`UPDATE nodes SET mime = 'text/html' WHERE id = ?`, legacy); err != nil {
		t.Fatal(err)
	}
	_, header, _ := secRaw(t, andi, "/api/nodes/"+legacy+"/content")
	if strings.Contains(header.Get("Content-Type"), "text/html") {
		t.Errorf("legacy stored mime leaked: %q", header.Get("Content-Type"))
	}

	id := secUpload(t, andi, "", "ren.txt", []byte("isi"))
	code, resp := secDo(andi, "PATCH", "/api/nodes/"+id, map[string]any{"name": "ren.html"})
	if code != http.StatusOK {
		t.Fatalf("rename to html: %d %v", code, resp)
	}
	if mime := resp["node"].(map[string]any)["mime"]; mime != "application/octet-stream" {
		t.Errorf("mime after rename to .html = %v", mime)
	}
	_, header, _ = secRaw(t, andi, "/api/nodes/"+id+"/content")
	if !strings.HasPrefix(header.Get("Content-Disposition"), "attachment") {
		t.Errorf("renamed .html disposition = %q", header.Get("Content-Disposition"))
	}
	code, resp = secDo(andi, "PATCH", "/api/nodes/"+id, map[string]any{"name": "ren.md"})
	if code != http.StatusOK {
		t.Fatalf("rename to md: %d %v", code, resp)
	}
	_, header, _ = secRaw(t, andi, "/api/nodes/"+id+"/content")
	if !strings.HasPrefix(header.Get("Content-Type"), "text/plain") ||
		!strings.HasPrefix(header.Get("Content-Disposition"), "inline") {
		t.Errorf("renamed .md served %q %q", header.Get("Content-Type"), header.Get("Content-Disposition"))
	}
}

func secPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{200, 30, 30, 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func secHugePNGHeader(width, height uint32) []byte {
	var buf bytes.Buffer
	buf.Write([]byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'})
	ihdr := []byte{'I', 'H', 'D', 'R',
		byte(width >> 24), byte(width >> 16), byte(width >> 8), byte(width),
		byte(height >> 24), byte(height >> 16), byte(height >> 8), byte(height),
		8, 2, 0, 0, 0}
	buf.Write([]byte{0, 0, 0, 13})
	buf.Write(ihdr)
	crc := crc32.ChecksumIEEE(ihdr)
	buf.Write([]byte{byte(crc >> 24), byte(crc >> 16), byte(crc >> 8), byte(crc)})
	return buf.Bytes()
}

type secBlockReader struct{ ch chan struct{} }

func (r secBlockReader) Read([]byte) (int, error) {
	<-r.ch
	return 0, io.EOF
}

func TestSecurityThumbGuards(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, _, _ := setupThreeUsers(t, base)

	real := secUpload(t, andi, "", "real.png", secPNG(t, 16, 16))
	code, header, body := secRaw(t, andi, "/api/nodes/"+real+"/thumb")
	if code != http.StatusOK || header.Get("Content-Type") != "image/jpeg" || len(body) == 0 {
		t.Fatalf("thumb real png: %d %q %d bytes", code, header.Get("Content-Type"), len(body))
	}
	if header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Errorf("thumb CSP = %q", header.Get("Content-Security-Policy"))
	}

	fake := secUpload(t, andi, "", "fake.png", []byte("bukan gambar sama sekali"))
	if code, _, _ := secRaw(t, andi, "/api/nodes/"+fake+"/thumb"); code != http.StatusUnsupportedMediaType {
		t.Errorf("thumb fake png: %d, want 415", code)
	}

	fakeWebP := secUpload(t, andi, "", "pic.webp", secPNG(t, 4, 4))
	if code, _, _ := secRaw(t, andi, "/api/nodes/"+fakeWebP+"/thumb"); code != http.StatusUnsupportedMediaType {
		t.Errorf("thumb fake webp: %d, want 415 (magic mismatch)", code)
	}

	realWebP := secUpload(t, andi, "", "real.webp",
		[]byte("RIFF\x10\x00\x00\x00WEBPVP8 \x04\x00\x00\x00\x00\x00\x00\x00"))
	code, header, body = secRaw(t, andi, "/api/nodes/"+realWebP+"/thumb")
	if code != http.StatusOK || header.Get("Content-Type") != "image/webp" || len(body) == 0 {
		t.Fatalf("thumb real webp: %d %q %d bytes", code, header.Get("Content-Type"), len(body))
	}
	if header.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
		t.Errorf("thumb webp CSP = %q", header.Get("Content-Security-Policy"))
	}

	huge := secUpload(t, andi, "", "huge.png", secHugePNGHeader(12001, 10))
	if code, _, _ := secRaw(t, andi, "/api/nodes/"+huge+"/thumb"); code != http.StatusRequestEntityTooLarge {
		t.Errorf("thumb 12001px wide: %d, want 413", code)
	}
	bomb := secUpload(t, andi, "", "bomb.png", secHugePNGHeader(8000, 8000))
	if code, _, _ := secRaw(t, andi, "/api/nodes/"+bomb+"/thumb"); code != http.StatusRequestEntityTooLarge {
		t.Errorf("thumb 64MP: %d, want 413", code)
	}

	release := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			thumb.Render(&bytes.Buffer{}, secBlockReader{release}, 480)
		}()
	}
	time.Sleep(150 * time.Millisecond)
	err := thumb.Render(&bytes.Buffer{}, bytes.NewReader(secPNG(t, 4, 4)), 480)
	if err != thumb.ErrBusy {
		t.Errorf("5th concurrent thumb err = %v, want ErrBusy", err)
	}
	close(release)
	wg.Wait()
}

func secPatchCode(c *client, id, parentID string) int {
	raw, _ := json.Marshal(map[string]any{"parentId": parentID})
	req, err := http.NewRequest("PATCH", c.base+"/api/nodes/"+id, bytes.NewReader(raw))
	if err != nil {
		return -1
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-CSRF-Token", c.csrf)
	resp, err := c.http.Do(req)
	if err != nil {
		return -1
	}
	defer resp.Body.Close()
	io.Copy(io.Discard, resp.Body)
	return resp.StatusCode
}

func TestSecurityMoveCycleParallelAndCorruptAncestors(t *testing.T) {
	base, st, _, _ := secServer(t)
	andi, _, _ := setupThreeUsers(t, base)
	a := secFolder(t, andi, "", "FolderA")
	b := secFolder(t, andi, "", "FolderB")

	codes := make(chan int, 2)
	go func() { codes <- secPatchCode(andi, a, b) }()
	go func() { codes <- secPatchCode(andi, b, a) }()
	first, second := <-codes, <-codes
	okCount := 0
	for _, code := range []int{first, second} {
		if code == http.StatusOK {
			okCount++
		} else if code != http.StatusBadRequest {
			t.Errorf("parallel move code = %d, want 200 or 400", code)
		}
	}
	if okCount != 1 {
		t.Fatalf("parallel opposing moves: %d succeeded, want exactly 1", okCount)
	}
	for _, id := range []string{a, b} {
		node, err := st.NodeByID(id)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.Ancestors(node); err != nil {
			t.Errorf("ancestors after parallel move: %v (cycle formed?)", err)
		}
	}

	parent := secFolder(t, andi, "", "Induk")
	child := secFolder(t, andi, parent, "Anak")
	if code := secPatchCode(andi, parent, child); code != http.StatusBadRequest {
		t.Errorf("move into descendant: %d, want 400", code)
	}
	if code := secPatchCode(andi, parent, parent); code != http.StatusBadRequest {
		t.Errorf("move into self: %d, want 400", code)
	}

	x := secFolder(t, andi, "", "SiklusX")
	y := secFolder(t, andi, "", "SiklusY")
	if _, err := st.DB().Exec(`UPDATE nodes SET parent_id = ? WHERE id = ?`, y, x); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE nodes SET parent_id = ? WHERE id = ?`, x, y); err != nil {
		t.Fatal(err)
	}
	xNode, err := st.NodeByID(x)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.Ancestors(xNode); err == nil {
		t.Error("Ancestors on cycle: no error")
	}
	if _, err := st.IsDescendant(parent, x); err == nil {
		t.Error("IsDescendant on cycle: no error")
	}
}

func TestSecuritySearchEscapeAndUserSearch(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	secUpload(t, andi, "", "100%_done.txt", []byte("a"))
	secUpload(t, andi, "", "100xdone.txt", []byte("b"))

	for q, want := range map[string][]string{
		"%":   {"100%_done.txt"},
		"_":   {"100%_done.txt"},
		"100": {"100%_done.txt", "100xdone.txt"},
	} {
		code, resp := secDo(andi, "GET", "/api/search?q="+url.QueryEscape(q), nil)
		if code != http.StatusOK {
			t.Fatalf("search %q: %d", q, code)
		}
		names := secNames(resp)
		if len(names) != len(want) {
			t.Errorf("search %q = %v, want %v", q, names, want)
		}
		for _, name := range want {
			if !names[name] {
				t.Errorf("search %q missing %s (got %v)", q, name, names)
			}
		}
	}
	if code, _ := secDo(andi, "GET", "/api/search?q="+strings.Repeat("a", 129), nil); code != http.StatusBadRequest {
		t.Errorf("search 129 runes: %d, want 400", code)
	}

	_, resp := secDo(budi, "GET", "/api/users/search?q=a", nil)
	if users, _ := resp["users"].([]any); len(users) != 0 {
		t.Errorf("user search 1 rune returned %v", users)
	}
	_, resp = secDo(budi, "GET", "/api/users/search?q="+url.QueryEscape("a%"), nil)
	if users, _ := resp["users"].([]any); len(users) != 0 {
		t.Errorf("user search wildcard returned %v", users)
	}
	_, resp = secDo(budi, "GET", "/api/users/search?q=an", nil)
	users, _ := resp["users"].([]any)
	found := false
	for _, u := range users {
		if m, ok := u.(map[string]any); ok && m["username"] == "andi" {
			found = true
		}
	}
	if !found {
		t.Errorf("user search 'an' = %v, want andi", users)
	}
}

func TestSecuritySharesVisibilityAndDTO(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, budi, citra := setupThreeUsers(t, base)
	file := secUpload(t, andi, "", "rahasia.txt", []byte("isi"))
	budiShare := secShare(t, andi, file, "budi", "read")

	randomID := strings.Repeat("0", 32)
	for _, path := range []string{
		"/api/nodes/" + file + "/shares",
		"/api/nodes/" + randomID + "/shares",
		"/api/nodes/" + file + "/download",
		"/api/nodes/" + randomID + "/download",
		"/api/list?parent=" + file,
		"/api/list?parent=" + randomID,
	} {
		if code, _, _ := secRaw(t, citra, path); code != http.StatusNotFound {
			t.Errorf("citra GET %s: %d, want uniform 404", path, code)
		}
	}

	secShare(t, andi, file, "citra", "read")

	_, resp := secDo(budi, "GET", "/api/nodes/"+file+"/shares", nil)
	shares, _ := resp["shares"].([]any)
	if len(shares) != 1 {
		t.Fatalf("budi share list = %v, want only his own", shares)
	}
	share := shares[0].(map[string]any)
	if share["username"] != "budi" {
		t.Errorf("budi sees share of %v", share["username"])
	}
	for _, banned := range []string{"granteeId", "createdBy", "nodeId"} {
		if _, present := share[banned]; present {
			t.Errorf("share DTO leaks %s", banned)
		}
	}
	_, resp = secDo(andi, "GET", "/api/nodes/"+file+"/shares", nil)
	if shares, _ := resp["shares"].([]any); len(shares) != 2 {
		t.Errorf("owner share list = %v, want 2", shares)
	}

	_, resp = secDo(andi, "GET", "/api/list", nil)
	for _, n := range nodesOf(resp) {
		for _, banned := range []string{"ownerId", "blobId"} {
			if _, present := n[banned]; present {
				t.Errorf("node DTO leaks %s: %v", banned, n)
			}
		}
	}
	_, resp = secDo(budi, "GET", "/api/list?view=shared", nil)
	shared := nodesOf(resp)
	if len(shared) != 1 || shared[0]["permission"] != "read" {
		t.Errorf("budi shared list = %v", shared)
	}

	if code, _ := secDo(citra, "DELETE", "/api/shares/"+budiShare, nil); code != http.StatusNotFound {
		t.Errorf("citra delete budi share: %d, want 404", code)
	}
	if code, _ := secDo(andi, "DELETE", "/api/shares/"+randomID, nil); code != http.StatusNotFound {
		t.Errorf("delete nonexistent share: %d, want 404", code)
	}

	if code, _ := secDo(budi, "PATCH", "/api/nodes/"+file,
		map[string]any{"name": "baru.txt"}); code != http.StatusForbidden {
		t.Errorf("read grantee rename: %d, want 403", code)
	}
}

func TestSecurityTrashAncestorHidesSharedAndSearch(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	folder := secFolder(t, andi, "", "Bersama")
	file := secUpload(t, andi, folder, "didalam.txt", []byte("isi"))
	secShare(t, andi, folder, "budi", "read")

	_, resp := secDo(budi, "GET", "/api/list?view=shared", nil)
	if len(nodesOf(resp)) != 1 {
		t.Fatalf("budi shared before trash = %v", resp)
	}
	_, resp = secDo(budi, "GET", "/api/search?q=didalam", nil)
	if len(nodesOf(resp)) != 1 {
		t.Fatalf("budi search before trash = %v", resp)
	}

	if code, _ := secDo(andi, "DELETE", "/api/nodes/"+folder, nil); code != http.StatusOK {
		t.Fatalf("trash folder: %d", code)
	}
	_, resp = secDo(budi, "GET", "/api/list?view=shared", nil)
	if len(nodesOf(resp)) != 0 {
		t.Errorf("budi shared after ancestor trash = %v", resp)
	}
	_, resp = secDo(budi, "GET", "/api/search?q=didalam", nil)
	if len(nodesOf(resp)) != 0 {
		t.Errorf("budi search after ancestor trash = %v", resp)
	}
	if code, _, _ := secRaw(t, budi, "/api/nodes/"+file+"/content"); code != http.StatusNotFound {
		t.Errorf("budi content after ancestor trash: %d, want 404", code)
	}
	if code, _, _ := secRaw(t, budi, "/api/list?parent="+folder); code != http.StatusNotFound {
		t.Errorf("budi list trashed shared folder: %d, want 404", code)
	}

	if code, _ := andi.upload(folder, "baru.txt", []byte("x")); code != http.StatusNotFound {
		t.Errorf("owner upload into trashed folder: %d, want 404", code)
	}

	_, resp = secDo(andi, "GET", "/api/search?q=didalam", nil)
	if len(nodesOf(resp)) != 0 {
		t.Errorf("owner search under trashed ancestor = %v", resp)
	}
	_, resp = secDo(andi, "GET", "/api/list?view=recent", nil)
	if secNames(resp)["didalam.txt"] {
		t.Errorf("owner recent under trashed ancestor = %v", resp)
	}
}

func TestSecurityNodeNamesAndDepth(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, _, _ := setupThreeUsers(t, base)

	for _, name := range []string{
		"CON.txt", "nul", "com1.log", "berkas.txt.", "berkas.txt ",
		"jahat\u202etxt", "nol\u200bwidth.txt", "a/b.txt", `a\b.txt`,
		"..", "tanda<tanya>.txt",
	} {
		if code, resp := andi.upload("", name, []byte("x")); code != http.StatusBadRequest {
			t.Errorf("upload name %q: %d %v, want 400", name, code, resp)
		}
	}
	if code, _ := secDo(andi, "POST", "/api/folders",
		map[string]any{"parentId": "", "name": "PRN"}); code != http.StatusBadRequest {
		t.Errorf("folder PRN: %d, want 400", code)
	}

	parent := ""
	for depth := 1; depth <= 64; depth++ {
		parent = secFolder(t, andi, parent, "tingkat")
	}
	if code, resp := secDo(andi, "POST", "/api/folders",
		map[string]any{"parentId": parent, "name": "terlalu-dalam"}); code != http.StatusBadRequest {
		t.Errorf("folder depth 65: %d %v, want 400", code, resp)
	}

	if code, _ := andi.upload(parent, "dalam.txt", []byte("x")); code != http.StatusBadRequest {
		t.Errorf("upload depth 65: %d, want 400", code)
	}
}

func TestSecurityNodeBudgetAndListLimit(t *testing.T) {
	base, st, _, _ := secServer(t)
	setupThreeUsers(t, base)
	andi, err := st.UserByUsername("andi")
	if err != nil {
		t.Fatal(err)
	}
	root, err := st.RootNode(andi.ID)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := st.DB().Exec(`
		WITH RECURSIVE seq(n) AS (
		  SELECT 1 UNION ALL SELECT n + 1 FROM seq WHERE n < 99999
		)
		INSERT INTO nodes (id, owner_id, parent_id, name, kind, created_at, updated_at)
		SELECT printf('%032x', n + 1000000), ?, ?, 'bulk-' || n, 'folder', 1, 1 FROM seq`,
		andi.ID, root.ID); err != nil {
		t.Fatal(err)
	}
	children, err := st.Children(root.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(children) != store.MaxListNodes {
		t.Errorf("Children returned %d, want LIMIT %d", len(children), store.MaxListNodes)
	}
	if _, err := st.CreateFolder(andi.ID, root.ID, "satu-lagi", andi.ID); err != store.ErrTooManyNodes {
		t.Errorf("CreateFolder at budget err = %v, want ErrTooManyNodes", err)
	}
}

func secStartUpload(c *client, parentID, name string, contentLength int64) (*io.PipeWriter, chan int) {
	pr, pw := io.Pipe()
	q := url.Values{"parentId": {parentID}, "name": {name}}
	req, _ := http.NewRequest("POST", c.base+"/api/upload?"+q.Encode(), pr)
	req.ContentLength = contentLength
	req.Header.Set("X-CSRF-Token", c.csrf)
	codes := make(chan int, 1)
	go func() {
		resp, err := c.http.Do(req)
		if err != nil {
			codes <- -1
			return
		}
		defer resp.Body.Close()
		io.Copy(io.Discard, resp.Body)
		codes <- resp.StatusCode
	}()
	return pw, codes
}

func TestSecurityUploadSemaphorePerUser(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, _, _ := setupThreeUsers(t, base)

	var writers []*io.PipeWriter
	var codes []chan int
	for i := 0; i < 4; i++ {
		pw, ch := secStartUpload(andi, "", "sem-"+string(rune('a'+i))+".txt", 10)
		go pw.Write([]byte("hello"))
		writers = append(writers, pw)
		codes = append(codes, ch)
	}
	time.Sleep(300 * time.Millisecond)
	if code, _ := andi.upload("", "kelima.txt", []byte("x")); code != http.StatusTooManyRequests {
		t.Errorf("5th concurrent upload: %d, want 429", code)
	}
	for _, pw := range writers {
		go pw.Write([]byte("world"))
	}
	time.Sleep(100 * time.Millisecond)
	for _, pw := range writers {
		pw.Close()
	}
	for _, ch := range codes {
		if code := <-ch; code != http.StatusCreated {
			t.Errorf("blocked upload finished %d, want 201", code)
		}
	}
}

func TestSecurityUploadRevalidatesPermissionBeforeCommit(t *testing.T) {
	base, _, _, _ := secServer(t)
	andi, budi, _ := setupThreeUsers(t, base)
	folder := secFolder(t, andi, "", "Titipan")
	shareID := secShare(t, andi, folder, "budi", "write")

	pw, codes := secStartUpload(budi, folder, "titipan.txt", 10)
	go pw.Write([]byte("hello"))
	time.Sleep(300 * time.Millisecond)
	if code, _ := secDo(andi, "DELETE", "/api/shares/"+shareID, nil); code != http.StatusOK {
		t.Fatalf("revoke share mid-upload: %d", code)
	}
	go pw.Write([]byte("world"))
	time.Sleep(100 * time.Millisecond)
	pw.Close()
	if code := <-codes; code != http.StatusNotFound {
		t.Errorf("upload after revoke: %d, want 404", code)
	}
	_, resp := secDo(andi, "GET", "/api/list?parent="+folder, nil)
	if len(nodesOf(resp)) != 0 {
		t.Errorf("revoked upload landed anyway: %v", resp)
	}
}

func TestSecurityRetentionCleanup(t *testing.T) {
	base, st, dir, srv := secServer(t)
	andi, _, _ := setupThreeUsers(t, base)
	andiUser, err := st.UserByUsername("andi")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().Unix()

	file := secUpload(t, andi, "", "lama.txt", []byte("isi lama"))
	node, err := st.NodeByID(file)
	if err != nil {
		t.Fatal(err)
	}
	blobPath := filepath.Join(dir, "blobs", node.BlobID[:2], node.BlobID)
	if code, _ := secDo(andi, "DELETE", "/api/nodes/"+file, nil); code != http.StatusOK {
		t.Fatalf("trash: %d", code)
	}
	if _, err := st.DB().Exec(`UPDATE nodes SET trashed_at = ? WHERE id = ?`,
		now-31*24*3600, file); err != nil {
		t.Fatal(err)
	}

	staleID := store.NewID()
	if _, err := st.DB().Exec(`INSERT INTO uploads (id, owner_id, size, created_at)
		VALUES (?, ?, 1, ?)`, staleID, andiUser.ID, now-25*3600); err != nil {
		t.Fatal(err)
	}
	tmpPath := filepath.Join(dir, "tmp", staleID+".part")
	if err := os.WriteFile(tmpPath, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-25 * time.Hour)
	os.Chtimes(tmpPath, old, old)

	mkBlob := func(created int64, mtime time.Time) (string, string) {
		id := store.NewID()
		if _, err := st.DB().Exec(`INSERT INTO blobs (id, size, sha256, created_at)
			VALUES (?, 1, ?, ?)`, id, strings.Repeat("a", 64), created); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "blobs", id[:2], id)
		os.MkdirAll(filepath.Dir(path), 0o700)
		if err := os.WriteFile(path, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		os.Chtimes(path, mtime, mtime)
		return id, path
	}
	oldOrphanID, oldOrphanPath := mkBlob(now-25*3600, old)
	freshOrphanID, freshOrphanPath := mkBlob(now, time.Now())
	rowlessID := store.NewID()
	rowlessPath := filepath.Join(dir, "blobs", rowlessID[:2], rowlessID)
	os.MkdirAll(filepath.Dir(rowlessPath), 0o700)
	os.WriteFile(rowlessPath, []byte("x"), 0o600)
	os.Chtimes(rowlessPath, old, old)

	if err := srv.RunRetentionCleanup(); err != nil {
		t.Fatal(err)
	}

	if _, err := st.NodeByID(file); err != store.ErrNotFound {
		t.Errorf("old trash node still present: %v", err)
	}
	for _, path := range []string{blobPath, tmpPath, oldOrphanPath, rowlessPath} {
		if _, err := os.Stat(path); !os.IsNotExist(err) {
			t.Errorf("%s still exists after retention", path)
		}
	}
	var count int
	st.DB().QueryRow(`SELECT COUNT(*) FROM uploads WHERE id = ?`, staleID).Scan(&count)
	if count != 0 {
		t.Error("stale upload reservation remains")
	}
	st.DB().QueryRow(`SELECT COUNT(*) FROM blobs WHERE id = ?`, oldOrphanID).Scan(&count)
	if count != 0 {
		t.Error("old orphan blob row remains")
	}
	st.DB().QueryRow(`SELECT COUNT(*) FROM blobs WHERE id = ?`, freshOrphanID).Scan(&count)
	if count != 1 {
		t.Error("fresh orphan blob row was purged inside grace period")
	}
	if _, err := os.Stat(freshOrphanPath); err != nil {
		t.Error("fresh orphan blob file was purged inside grace period")
	}
}

func TestSecurityBlobIDSymlinkAndTmpExcl(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "blobs"), 0o700)
	os.MkdirAll(filepath.Join(dir, "tmp"), 0o700)
	blobs := blob.New(dir)
	victim := filepath.Join(dir, "victim.txt")
	os.WriteFile(victim, []byte("penting"), 0o600)

	if _, err := blobs.Open("../victim.txt"); err == nil {
		t.Error("Open traversal id succeeded")
	}
	blobs.Remove("../victim.txt")
	blobs.Discard("../victim.txt")
	if _, err := os.Stat(victim); err != nil {
		t.Error("traversal Remove/Discard deleted victim")
	}
	if err := blobs.Commit(strings.Repeat("a", 32), "../victim.txt"); err == nil {
		t.Error("Commit traversal blob id succeeded")
	}

	uploadID := strings.Repeat("a", 32)
	if _, _, err := blobs.Receive(uploadID, strings.NewReader("isi"), 3); err != nil {
		t.Fatal(err)
	}
	if _, _, err := blobs.Receive(uploadID, strings.NewReader("isi"), 3); err == nil {
		t.Error("second Receive with same id succeeded, want O_EXCL failure")
	}
	blobID := strings.Repeat("b", 32)
	if err := blobs.Commit(uploadID, blobID); err != nil {
		t.Fatal(err)
	}
	f, err := blobs.Open(blobID)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(f)
	f.Close()
	if string(raw) != "isi" {
		t.Errorf("blob content = %q", raw)
	}

	linkID := strings.Repeat("c", 32)
	linkPath := filepath.Join(dir, "blobs", linkID[:2], linkID)
	os.MkdirAll(filepath.Dir(linkPath), 0o700)
	if err := os.Symlink(victim, linkPath); err != nil {
		t.Fatal(err)
	}
	if _, err := blobs.Open(linkID); err == nil {
		t.Error("Open followed symlink blob")
	}
}

func TestSecurityDBErrorVsNotFound(t *testing.T) {
	base, st, _, _ := secServer(t)
	andi, budi, citra := setupThreeUsers(t, base)
	file := secUpload(t, andi, "", "bedakan.txt", []byte("isi"))
	secShare(t, andi, file, "budi", "read")

	randomID := strings.Repeat("1", 32)
	if code, _, _ := secRaw(t, citra, "/api/nodes/"+file+"/content"); code != http.StatusNotFound {
		t.Errorf("no-access content: %d, want 404", code)
	}
	if code, _, _ := secRaw(t, citra, "/api/nodes/"+randomID+"/content"); code != http.StatusNotFound {
		t.Errorf("nonexistent content: %d, want 404", code)
	}

	if _, err := st.DB().Exec(`UPDATE nodes SET parent_id = id WHERE id = ?`, file); err != nil {
		t.Fatal(err)
	}
	if code, _, _ := secRaw(t, budi, "/api/nodes/"+file+"/content"); code != http.StatusInternalServerError {
		t.Errorf("corrupt ancestry content: %d, want 500", code)
	}
	if _, err := st.NodeByID(randomID); err != store.ErrNotFound {
		t.Errorf("NodeByID nonexistent err = %v, want ErrNotFound", err)
	}
}
