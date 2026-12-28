package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"dgxodrive/internal/access"
	"dgxodrive/internal/blob"
	"dgxodrive/internal/store"
)

type dataDirReq struct {
	Path string `json:"path"`
}

func (s *Server) bootstrapDir() string {
	if s.cfg.BootstrapDir != "" {
		return s.cfg.BootstrapDir
	}
	return s.DataDir()
}

func pathWithin(child, parent string) bool {
	return child == parent ||
		strings.HasPrefix(child, parent+string(filepath.Separator))
}

func servedFolderWarning(target string) string {
	for _, prefix := range []string{
		"/var/www", "/srv/www", "/srv/http", "/usr/share/nginx",
		"/usr/share/apache2", "/var/lib/nginx",
	} {
		if pathWithin(target, prefix) {
			return "Folder ini di bawah direktori yang biasa disajikan web server; database bisa ikut terunduh publik."
		}
	}
	if strings.Contains(target, "/public_html/") ||
		strings.HasSuffix(target, "/public_html") {
		return "Folder ini di dalam public_html; database bisa ikut terunduh publik."
	}
	return ""
}

func insideRepo(target string) bool {
	for dir := target; ; dir = filepath.Dir(dir) {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				return true
			}
		}
		if parent := filepath.Dir(dir); parent == dir {
			return false
		}
	}
}

func (s *Server) handleSetupDataDir(w http.ResponseWriter, r *http.Request) {
	if !sameOrigin(r) {
		writeErr(w, http.StatusForbidden, "Permintaan lintas situs ditolak.")
		return
	}
	if !s.setupAllowed(r) {
		s.audit(r, "setup_data_dir_denied")
		writeErr(w, http.StatusForbidden, "Setup hanya bisa dari server ini sendiri.")
		return
	}
	s.setupMu.Lock()
	defer s.setupMu.Unlock()
	if count, err := s.st().CountUsers(); err != nil {
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
		return
	} else if count > 0 {
		writeErr(w, http.StatusConflict, "Setup sudah selesai; folder data tidak bisa diganti lewat wizard.")
		return
	}
	var req dataDirReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	target := filepath.Clean(strings.TrimSpace(req.Path))
	if !filepath.IsAbs(target) || strings.ContainsRune(target, 0) {
		writeErr(w, http.StatusBadRequest, "Path folder data harus absolut.")
		return
	}
	current := s.DataDir()
	if pathWithin(target, current) || pathWithin(current, target) {
		writeErr(w, http.StatusBadRequest,
			"Folder data baru tidak boleh di dalam atau memuat folder data sekarang.")
		return
	}
	if insideRepo(target) {
		writeErr(w, http.StatusBadRequest,
			"Folder data tidak boleh di dalam folder kode sumber.")
		return
	}

	if info, err := os.Stat(target); err == nil {
		if !info.IsDir() {
			writeErr(w, http.StatusBadRequest, "Path itu bukan folder.")
			return
		}
		entries, err := os.ReadDir(target)
		if err != nil {
			writeErr(w, http.StatusBadRequest, "Folder itu tidak bisa dibaca server.")
			return
		}
		if len(entries) > 0 {
			writeErr(w, http.StatusConflict,
				"Folder itu tidak kosong; pilih folder baru atau kosongkan dulu.")
			return
		}
	} else if !os.IsNotExist(err) {
		writeErr(w, http.StatusBadRequest, "Folder itu tidak bisa diperiksa server.")
		return
	}
	if err := os.MkdirAll(target, 0o700); err != nil {
		writeErr(w, http.StatusBadRequest, "Folder itu tidak bisa dibuat server.")
		return
	}
	probe, err := os.CreateTemp(target, ".probe-*")
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Folder itu tidak bisa ditulis server.")
		return
	}
	probeName := probe.Name()
	_, werr := probe.WriteString("ok")
	cerr := probe.Close()
	os.Remove(probeName)
	if werr != nil || cerr != nil {
		writeErr(w, http.StatusBadRequest, "Folder itu tidak bisa ditulis server.")
		return
	}
	newStore, err := store.Open(target)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membuka folder data baru.")
		return
	}

	if err := store.WriteDataDirPointer(s.bootstrapDir(), target); err != nil {
		newStore.Close()
		writeErr(w, http.StatusInternalServerError, "Gagal mencatat folder data baru.")
		return
	}
	s.mu.Lock()
	old := s.store
	s.store = newStore
	s.blobs = blob.New(target)
	s.access = access.New(newStore)
	s.mu.Unlock()
	if old != nil {
		old.Close()
	}
	warnings := []string{}
	if warning := servedFolderWarning(target); warning != "" {
		warnings = append(warnings, warning)
	}
	s.audit(r, "setup_data_dir", "dataDir", target)
	writeJSON(w, http.StatusOK, map[string]any{
		"dataDir": target, "warnings": warnings})
}

func (s *Server) Close() error { return s.st().Close() }
