package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"dgxodrive/internal/access"
	"dgxodrive/internal/store"
	"dgxodrive/internal/thumb"
)

var uploadGlobalSem = make(chan struct{}, 8)

type userSem struct {
	sem  chan struct{}
	refs int
}

var (
	uploadUserMu   sync.Mutex
	uploadUserSems = map[string]*userSem{}
)

func acquireUpload(userID string) (release func(), ok bool) {
	select {
	case uploadGlobalSem <- struct{}{}:
	default:
		return nil, false
	}
	uploadUserMu.Lock()
	us, exists := uploadUserSems[userID]
	if !exists {
		us = &userSem{sem: make(chan struct{}, 4)}
		uploadUserSems[userID] = us
	}
	us.refs++
	uploadUserMu.Unlock()

	select {
	case us.sem <- struct{}{}:
	default:
		<-uploadGlobalSem
		releaseUserSem(userID, us, false)
		return nil, false
	}
	return func() {
		<-us.sem
		<-uploadGlobalSem
		releaseUserSem(userID, us, true)
	}, true
}

func releaseUserSem(userID string, us *userSem, held bool) {
	_ = held
	uploadUserMu.Lock()
	us.refs--
	if us.refs <= 0 {
		delete(uploadUserSems, userID)
	}
	uploadUserMu.Unlock()
}

func (s *Server) handleUpload(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	resolve := func(parentID string) (*store.Node, access.Level, error) {
		return s.resolveFolder(user, parentID)
	}
	node, ok := s.uploadCore(w, r, store.UserActor(user.ID), user.ID, resolve)
	if !ok {
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"node": s.viewNodes(user, []*store.Node{node})[0]})
}

func (s *Server) uploadCore(w http.ResponseWriter, r *http.Request,
	actor store.Actor, semKey string,
	resolve func(parentID string) (*store.Node, access.Level, error)) (*store.Node, bool) {
	name := r.URL.Query().Get("name")
	if !store.ValidNodeName(name) {
		writeErr(w, http.StatusBadRequest, "Nama file tidak valid.")
		return nil, false
	}
	if r.ContentLength < 0 {
		writeErr(w, http.StatusLengthRequired, "Ukuran file harus diketahui sebelum upload.")
		return nil, false
	}
	if s.cfg.MaxUploadBytes > 0 && r.ContentLength > s.cfg.MaxUploadBytes {
		writeErr(w, http.StatusRequestEntityTooLarge,
			fmt.Sprintf("File terlalu besar, batasnya %s.", humanBytes(s.cfg.MaxUploadBytes)))
		return nil, false
	}
	release, ok := acquireUpload(semKey)
	if !ok {
		writeErr(w, http.StatusTooManyRequests, "Terlalu banyak upload bersamaan, coba lagi sebentar.")
		return nil, false
	}
	defer release()

	parentID := r.URL.Query().Get("parentId")
	parent, level, err := resolve(parentID)
	if err != nil {
		s.nodeErr(w, err)
		return nil, false
	}
	if !level.CanWrite() {
		writeErr(w, http.StatusForbidden, "Kamu tidak punya izin upload di folder ini.")
		return nil, false
	}

	exists, err := s.st().ChildNameExists(parent.ID, name)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Upload gagal dimulai.")
		return nil, false
	}
	if exists {
		writeErr(w, http.StatusConflict, "Sudah ada file atau folder dengan nama itu.")
		return nil, false
	}

	reservation, err := s.st().ReserveUpload(parent.OwnerID, r.ContentLength)
	if errors.Is(err, store.ErrQuota) {
		writeErr(w, http.StatusInsufficientStorage, "Penyimpanan pemilik folder sudah penuh.")
		return nil, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Upload gagal dimulai.")
		return nil, false
	}

	deadline := 2 * time.Hour
	if r.ContentLength < 2*3600*(1<<20) {
		deadline = 2*time.Minute + time.Duration(r.ContentLength/(1<<20))*time.Second
	}
	rc := http.NewResponseController(w)
	rc.SetReadDeadline(time.Now().Add(deadline))
	size, sum, err := s.blobStore().Receive(reservation, r.Body, r.ContentLength)
	rc.SetReadDeadline(time.Time{})
	if err != nil || size != r.ContentLength {
		s.blobStore().Discard(reservation)
		s.st().ReleaseUpload(reservation)
		writeErr(w, http.StatusBadRequest, "Upload terputus, coba lagi.")
		return nil, false
	}

	freshParent, freshLevel, err := resolve(parentID)
	if err != nil || freshParent.ID != parent.ID || freshParent.OwnerID != parent.OwnerID {
		s.blobStore().Discard(reservation)
		s.st().ReleaseUpload(reservation)
		if err != nil {
			s.nodeErr(w, err)
		} else {
			writeErr(w, http.StatusNotFound, "Folder tujuan tidak ditemukan.")
		}
		return nil, false
	}
	if !freshLevel.CanWrite() {
		s.blobStore().Discard(reservation)
		s.st().ReleaseUpload(reservation)
		writeErr(w, http.StatusForbidden, "Kamu tidak punya izin upload di folder ini.")
		return nil, false
	}
	blobID := store.NewID()
	if err := s.blobStore().Commit(reservation, blobID); err != nil {
		s.blobStore().Discard(reservation)
		s.st().ReleaseUpload(reservation)
		writeErr(w, http.StatusInternalServerError, "Upload gagal disimpan.")
		return nil, false
	}
	node, err := s.st().CommitUploadAs(reservation, blobID, sum, size,
		parent.OwnerID, parent.ID, name, mimeOf(name), actor)
	if err != nil {
		s.blobStore().Remove(blobID)
		s.st().ReleaseUpload(reservation)
		s.storeErr(w, err, "Upload gagal disimpan.")
		return nil, false
	}
	return node, true
}

func (s *Server) readableFile(w http.ResponseWriter, r *http.Request) (*store.Node, access.Level, bool) {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, "File tidak ditemukan.")
		return nil, access.None, false
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat file.")
		return nil, access.None, false
	}
	if node.Kind != "file" || node.BlobID == "" {
		writeErr(w, http.StatusNotFound, "File tidak ditemukan.")
		return nil, access.None, false
	}
	level, restrict, err := s.resolver().Effective(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat file.")
		return nil, access.None, false
	}
	if !level.CanRead() {
		writeErr(w, http.StatusNotFound, "File tidak ditemukan.")
		return nil, access.None, false
	}
	return node, level, restrict
}

const downloadRestrictedMsg = "Pemilik membatasi unduhan item ini; pratinjau tetap bisa dibuka."

func (s *Server) serveDownload(w http.ResponseWriter, r *http.Request,
	node *store.Node, restrict bool) {
	if restrict {
		writeErr(w, http.StatusForbidden, downloadRestrictedMsg)
		return
	}
	s.serveBlob(w, r, node, true)
}

func (s *Server) serveContent(w http.ResponseWriter, r *http.Request,
	node *store.Node, restrict bool) {
	if restrict && !isPreviewMime(mimeBase(mimeOf(node.Name))) {
		writeErr(w, http.StatusForbidden, downloadRestrictedMsg)
		return
	}
	s.serveBlob(w, r, node, false)
}

func (s *Server) handleDownload(w http.ResponseWriter, r *http.Request) {
	node, _, restrict := s.readableFile(w, r)
	if node == nil {
		return
	}
	s.serveDownload(w, r, node, restrict)
}

func (s *Server) handleContent(w http.ResponseWriter, r *http.Request) {
	node, _, restrict := s.readableFile(w, r)
	if node == nil {
		return
	}
	s.serveContent(w, r, node, restrict)
}

const fileContentSecurityPolicy = "default-src 'none'; sandbox"

func setFileHeaders(w http.ResponseWriter) {
	w.Header().Set("Content-Security-Policy", fileContentSecurityPolicy)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func (s *Server) serveBlob(w http.ResponseWriter, r *http.Request, node *store.Node, attachment bool) {
	f, err := s.blobStore().Open(node.BlobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Isi file tidak ditemukan di penyimpanan.")
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membaca file.")
		return
	}

	base := mimeBase(mimeOf(node.Name))
	ctype := "application/octet-stream"
	disposition := "attachment"
	if isPreviewMime(base) {
		ctype = serveMime(base)
		if !attachment {
			disposition = "inline"
		}
	}
	setFileHeaders(w)
	w.Header().Set("Content-Type", ctype)
	w.Header().Set("Content-Disposition",
		disposition+"; filename*=UTF-8''"+urlEscape(node.Name))
	http.ServeContent(w, r, node.Name, stat.ModTime(), f)
}

func (s *Server) serveWebPThumb(w http.ResponseWriter, r *http.Request, node *store.Node) {
	f, err := s.blobStore().Open(node.BlobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Isi file tidak ditemukan di penyimpanan.")
		return
	}
	defer f.Close()
	stat, err := f.Stat()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membaca file.")
		return
	}
	if stat.Size() > thumb.MaxInputBytes {
		writeErr(w, http.StatusRequestEntityTooLarge, "Gambar terlalu besar untuk thumbnail.")
		return
	}
	magic := make([]byte, 12)
	if _, err := f.ReadAt(magic, 0); err != nil ||
		string(magic[0:4]) != "RIFF" || string(magic[8:12]) != "WEBP" {
		writeErr(w, http.StatusUnsupportedMediaType, "Gambar tidak bisa dibaca untuk thumbnail.")
		return
	}
	setFileHeaders(w)
	w.Header().Set("Content-Type", "image/webp")
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''thumb.webp")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "thumb.webp", stat.ModTime(), f)
}

func (s *Server) handleThumb(w http.ResponseWriter, r *http.Request) {
	node, _, _ := s.readableFile(w, r)
	if node == nil {
		return
	}
	s.serveThumb(w, r, node)
}

func (s *Server) serveThumb(w http.ResponseWriter, r *http.Request, node *store.Node) {
	if mimeBase(mimeOf(node.Name)) == "image/webp" {
		s.serveWebPThumb(w, r, node)
		return
	}
	switch mimeBase(mimeOf(node.Name)) {
	case "image/jpeg", "image/png", "image/gif":
	default:
		writeErr(w, http.StatusUnsupportedMediaType, "Tidak ada thumbnail untuk tipe file ini.")
		return
	}
	f, err := s.blobStore().Open(node.BlobID)
	if err != nil {
		writeErr(w, http.StatusNotFound, "Isi file tidak ditemukan di penyimpanan.")
		return
	}
	defer f.Close()

	var buf bytes.Buffer
	if err := thumb.Render(&buf, f, 480); err != nil {
		switch {
		case errors.Is(err, thumb.ErrBusy):
			writeErr(w, http.StatusTooManyRequests, "Thumbnail sedang sibuk, coba lagi sebentar.")
		case errors.Is(err, thumb.ErrTooLarge):
			writeErr(w, http.StatusRequestEntityTooLarge, "Gambar terlalu besar untuk thumbnail.")
		default:
			writeErr(w, http.StatusUnsupportedMediaType, "Gambar tidak bisa dibaca untuk thumbnail.")
		}
		return
	}
	setFileHeaders(w)
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Content-Disposition", "inline; filename*=UTF-8''thumb.jpg")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	w.Write(buf.Bytes())
}

func mimeOf(name string) string {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".png":
		return "image/png"
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	case ".txt", ".log":
		return "text/plain; charset=utf-8"
	case ".md", ".markdown":
		return "text/markdown; charset=utf-8"
	case ".json":
		return "application/json"
	case ".pdf":
		return "application/pdf"
	case ".mp4":
		return "video/mp4"
	case ".webm":
		return "video/webm"
	case ".mp3":
		return "audio/mpeg"
	case ".ogg", ".oga":
		return "audio/ogg"
	case ".wav", ".wave":
		return "audio/wav"
	default:
		return "application/octet-stream"
	}
}

func mimeBase(ctype string) string {
	return strings.TrimSpace(strings.ToLower(strings.Split(ctype, ";")[0]))
}

func isPreviewMime(base string) bool {
	switch base {
	case "image/png", "image/jpeg", "image/gif", "image/webp",
		"text/plain", "text/markdown",
		"application/json", "application/pdf",
		"video/mp4", "video/webm",
		"audio/mpeg", "audio/ogg", "audio/wav":
		return true
	}
	return false
}

func serveMime(base string) string {
	switch base {
	case "text/plain", "text/markdown", "application/json":
		return "text/plain; charset=utf-8"
	default:
		return base
	}
}

func urlEscape(s string) string {
	var b strings.Builder
	for _, c := range []byte(s) {
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') ||
			c == '-' || c == '_' || c == '.' || c == '~' {
			b.WriteByte(c)
		} else {
			fmt.Fprintf(&b, "%%%02X", c)
		}
	}
	return b.String()
}

func humanBytes(n int64) string {
	units := []string{"B", "KB", "MB", "GB", "TB"}
	v := float64(n)
	i := 0
	for v >= 1024 && i < len(units)-1 {
		v /= 1024
		i++
	}
	if i == 0 {
		return fmt.Sprintf("%d B", n)
	}
	return fmt.Sprintf("%.1f %s", v, units[i])
}
