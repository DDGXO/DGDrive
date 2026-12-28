package httpapi

import (
	"errors"
	"io"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"

	"dgxodrive/internal/mountfs"
	"dgxodrive/internal/store"
)

type userMountView struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	ReadOnly  bool   `json:"readOnly"`
	Access    string `json:"access"`
	CreatedAt int64  `json:"createdAt"`
}

func (s *Server) handleListMounts(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	mounts, err := s.st().MountsForUser(user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat mount.")
		return
	}
	out := []userMountView{}
	for _, m := range mounts {
		out = append(out, userMountView{
			ID: m.ID, Name: m.Name, ReadOnly: m.ReadOnly,
			Access: m.Access, CreatedAt: m.CreatedAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"mounts": out})
}

func (s *Server) mountForUser(w http.ResponseWriter, r *http.Request,
	needWrite bool) (*store.Mount, string, *mountfs.FS) {
	user := currentUser(r)
	access, err := s.st().MountAccessForUser(r.PathValue("id"), user.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat mount.")
		return nil, "", nil
	}
	if access == "" {
		writeErr(w, http.StatusNotFound, "Mount tidak ditemukan.")
		return nil, "", nil
	}
	mount, err := s.st().MountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "Mount tidak ditemukan.")
		return nil, "", nil
	}
	if needWrite && access != "write" {
		writeErr(w, http.StatusForbidden, "Mount ini hanya bisa dibaca.")
		return nil, "", nil
	}
	fsys, err := mountfs.New(mount.RootPath, mount.ReadOnly || access != "write",
		[]string{s.DataDir()})
	if err != nil {
		writeErr(w, http.StatusInternalServerError,
			"Folder mount tidak bisa dibuka di server.")
		return nil, "", nil
	}
	return mount, access, fsys
}

func mountErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
	case errors.Is(err, mountfs.ErrReadOnly):
		writeErr(w, http.StatusForbidden, "Mount ini hanya bisa dibaca.")
	case errors.Is(err, fs.ErrExist):
		writeErr(w, http.StatusConflict, "Sudah ada item dengan nama itu.")
	case errors.Is(err, mountfs.ErrInvalidPath),
		errors.Is(err, mountfs.ErrSymlink),
		errors.Is(err, mountfs.ErrSpecialFile),
		errors.Is(err, mountfs.ErrNotDir),
		errors.Is(err, mountfs.ErrIsDir):
		writeErr(w, http.StatusBadRequest, "Path tidak valid.")
	case errors.Is(err, fs.ErrPermission):
		writeErr(w, http.StatusForbidden, "Server tidak punya izin ke item itu.")
	default:
		writeErr(w, http.StatusInternalServerError, "Operasi mount gagal.")
	}
}

func (s *Server) handleMountList(w http.ResponseWriter, r *http.Request) {
	mount, access, fsys := s.mountForUser(w, r, false)
	if mount == nil {
		return
	}
	rel := r.URL.Query().Get("path")
	entries, err := fsys.List(rel)
	if err != nil {
		mountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"mount": userMountView{ID: mount.ID, Name: mount.Name,
			ReadOnly: mount.ReadOnly, Access: access, CreatedAt: mount.CreatedAt},
		"path":    rel,
		"entries": entries,
	})
}

func (s *Server) serveMountFile(w http.ResponseWriter, r *http.Request,
	attachment bool) {
	_, _, fsys := s.mountForUser(w, r, false)
	if fsys == nil {
		return
	}
	rel := r.URL.Query().Get("path")
	file, entry, err := fsys.Open(rel)
	if err != nil {
		mountErr(w, err)
		return
	}
	defer file.Close()
	name := path.Base(rel)
	base := mimeBase(mimeOf(name))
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
		disposition+"; filename*=UTF-8''"+urlEscape(name))
	http.ServeContent(w, r, name, time.Unix(entry.ModTime, 0), file)
}

func (s *Server) handleMountDownload(w http.ResponseWriter, r *http.Request) {
	s.serveMountFile(w, r, true)
}

func (s *Server) handleMountContent(w http.ResponseWriter, r *http.Request) {
	s.serveMountFile(w, r, false)
}

func (s *Server) handleMountUpload(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	mount, _, fsys := s.mountForUser(w, r, true)
	if mount == nil {
		return
	}
	release, ok := acquireUpload(user.ID)
	if !ok {
		writeErr(w, http.StatusTooManyRequests, "Terlalu banyak upload bersamaan, coba lagi sebentar.")
		return
	}
	defer release()
	mr, err := r.MultipartReader()
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Upload harus multipart.")
		return
	}
	dir := strings.Trim(r.URL.Query().Get("path"), "/")
	for {
		part, err := mr.NextPart()
		if errors.Is(err, io.EOF) {
			writeErr(w, http.StatusBadRequest, "Tidak ada file yang diupload.")
			return
		}
		if err != nil {
			writeErr(w, http.StatusBadRequest, "Upload terputus, coba lagi.")
			return
		}
		if part.FormName() != "file" {
			io.Copy(io.Discard, io.LimitReader(part, 1<<20))
			continue
		}
		name := r.URL.Query().Get("name")
		if name == "" {
			name = path.Base(strings.ReplaceAll(part.FileName(), "\\", "/"))
		}
		if !store.ValidNodeName(name) {
			writeErr(w, http.StatusBadRequest, "Nama file tidak valid.")
			return
		}
		dest := name
		if dir != "" {
			dest = dir + "/" + name
		}
		var reader io.Reader = part
		if s.cfg.MaxUploadBytes > 0 {
			reader = io.LimitReader(part, s.cfg.MaxUploadBytes+1)
		}
		size, err := fsys.Create(dest, reader)
		if err != nil {
			mountErr(w, err)
			return
		}
		if s.cfg.MaxUploadBytes > 0 && size > s.cfg.MaxUploadBytes {
			fsys.Delete(dest)
			writeErr(w, http.StatusRequestEntityTooLarge, "File terlalu besar.")
			return
		}
		entry, _ := fsys.Stat(dest)
		writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
		return
	}
}

type mountPathReq struct {
	Path string `json:"path"`
}

func (s *Server) handleMountMkdir(w http.ResponseWriter, r *http.Request) {
	_, _, fsys := s.mountForUser(w, r, true)
	if fsys == nil {
		return
	}
	var req mountPathReq
	if err := readJSON(w, r, &req); err != nil || req.Path == "" {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if err := fsys.Mkdir(req.Path); err != nil {
		mountErr(w, err)
		return
	}
	entry, _ := fsys.Stat(req.Path)
	writeJSON(w, http.StatusCreated, map[string]any{"entry": entry})
}

type mountRenameReq struct {
	From string `json:"from"`
	To   string `json:"to"`
}

func (s *Server) handleMountRename(w http.ResponseWriter, r *http.Request) {
	_, _, fsys := s.mountForUser(w, r, true)
	if fsys == nil {
		return
	}
	var req mountRenameReq
	if err := readJSON(w, r, &req); err != nil || req.From == "" || req.To == "" {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if err := fsys.Rename(req.From, req.To); err != nil {
		mountErr(w, err)
		return
	}
	entry, _ := fsys.Stat(req.To)
	writeJSON(w, http.StatusOK, map[string]any{"entry": entry})
}

func (s *Server) handleMountDeleteEntry(w http.ResponseWriter, r *http.Request) {
	_, _, fsys := s.mountForUser(w, r, true)
	if fsys == nil {
		return
	}
	rel := r.URL.Query().Get("path")
	if rel == "" {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	var err error
	if r.URL.Query().Get("recursive") == "true" {
		err = fsys.DeleteRecursive(rel)
	} else {
		err = fsys.Delete(rel)
	}
	if err != nil {
		mountErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
