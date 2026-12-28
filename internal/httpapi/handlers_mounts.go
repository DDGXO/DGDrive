package httpapi

import (
	"errors"
	"io/fs"
	"net/http"

	"dgxodrive/internal/mountfs"
	"dgxodrive/internal/store"
)

type mountAccessReq struct {
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
	Access      string `json:"access"`
}

type mountReq struct {
	Name     string           `json:"name"`
	RootPath string           `json:"rootPath"`
	ReadOnly *bool            `json:"readOnly"`
	Access   []mountAccessReq `json:"access"`
}

func (s *Server) validateMountRoot(rootPath string, readOnly bool) string {
	forbidden := []string{s.DataDir()}
	if s.cfg.BootstrapDir != "" {
		forbidden = append(forbidden, s.cfg.BootstrapDir)
	}
	if _, err := mountfs.New(rootPath, readOnly, forbidden); err != nil {
		switch {
		case errors.Is(err, mountfs.ErrForbiddenRoot):
			return "Folder itu tumpang tindih dengan folder data drive atau folder sistem."
		case errors.Is(err, fs.ErrNotExist):
			return "Folder itu tidak ada di server."
		case errors.Is(err, mountfs.ErrNotDir):
			return "Path itu bukan folder."
		default:
			return "Path folder tidak valid."
		}
	}
	return ""
}

func (s *Server) applyMountAccess(mountID string, access []mountAccessReq) error {
	for _, a := range access {
		if err := s.st().SetMountAccess(mountID, a.SubjectType, a.SubjectID, a.Access); err != nil {
			return err
		}
	}
	return nil
}

type adminMountView struct {
	*store.Mount
	AccessList []*store.MountAccess `json:"accessList"`
}

func (s *Server) viewAdminMount(m *store.Mount) adminMountView {
	list, _ := s.st().MountAccessList(m.ID)
	if list == nil {
		list = []*store.MountAccess{}
	}
	return adminMountView{Mount: m, AccessList: list}
}

func (s *Server) handleAdminListMounts(w http.ResponseWriter, r *http.Request) {
	if s.requireAdmin(w, r) == nil {
		return
	}
	mounts, err := s.st().ListMounts()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat mount.")
		return
	}
	out := []adminMountView{}
	for _, m := range mounts {
		out = append(out, s.viewAdminMount(m))
	}
	writeJSON(w, http.StatusOK, map[string]any{"mounts": out})
}

func (s *Server) handleAdminCreateMount(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	var req mountReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	readOnly := req.ReadOnly == nil || *req.ReadOnly
	if msg := s.validateMountRoot(req.RootPath, readOnly); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	mount, err := s.st().CreateMount(req.Name, req.RootPath, readOnly)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "Nama mount itu sudah dipakai.")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeErr(w, http.StatusBadRequest, "Nama mount atau path tidak valid.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal membuat mount.")
		return
	}
	if err := s.applyMountAccess(mount.ID, req.Access); err != nil {
		s.st().DeleteMount(mount.ID)
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Pengguna atau grup akses tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusBadRequest, "Daftar akses tidak valid.")
		return
	}
	s.audit(r, "admin_create_mount", "actorId", admin.ID, "mountId", mount.ID)
	writeJSON(w, http.StatusCreated, map[string]any{"mount": s.viewAdminMount(mount)})
}

func (s *Server) handleAdminPatchMount(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	current, err := s.st().MountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "Mount tidak ditemukan.")
		return
	}
	var req mountReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	name, rootPath, readOnly := current.Name, current.RootPath, current.ReadOnly
	if req.Name != "" {
		name = req.Name
	}
	if req.RootPath != "" {
		rootPath = req.RootPath
	}
	if req.ReadOnly != nil {
		readOnly = *req.ReadOnly
	}
	if msg := s.validateMountRoot(rootPath, readOnly); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	mount, err := s.st().UpdateMount(current.ID, name, rootPath, readOnly)
	if errors.Is(err, store.ErrConflict) {
		writeErr(w, http.StatusConflict, "Nama mount itu sudah dipakai.")
		return
	}
	if errors.Is(err, store.ErrInvalidInput) {
		writeErr(w, http.StatusBadRequest, "Nama mount atau path tidak valid.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengubah mount.")
		return
	}
	s.audit(r, "admin_update_mount", "actorId", admin.ID, "mountId", mount.ID)
	writeJSON(w, http.StatusOK, map[string]any{"mount": s.viewAdminMount(mount)})
}

func (s *Server) handleAdminDeleteMount(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	if err := s.st().DeleteMount(r.PathValue("id")); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "Mount tidak ditemukan.")
			return
		}
		writeErr(w, http.StatusInternalServerError, "Gagal melepas mount.")
		return
	}
	s.audit(r, "admin_delete_mount", "actorId", admin.ID,
		"mountId", r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

type mountAccessListReq struct {
	Access []mountAccessReq `json:"access"`
}

func (s *Server) handleAdminPutMountAccess(w http.ResponseWriter, r *http.Request) {
	admin := s.requireAdmin(w, r)
	if admin == nil {
		return
	}
	mount, err := s.st().MountByID(r.PathValue("id"))
	if err != nil {
		writeErr(w, http.StatusNotFound, "Mount tidak ditemukan.")
		return
	}
	var req mountAccessListReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}

	for _, a := range req.Access {
		if (a.SubjectType != "user" && a.SubjectType != "group") ||
			(a.Access != "read" && a.Access != "write") {
			writeErr(w, http.StatusBadRequest, "Daftar akses tidak valid.")
			return
		}
		var err error
		if a.SubjectType == "user" {
			_, err = s.st().UserByID(a.SubjectID)
		} else {
			_, err = s.st().GroupByID(a.SubjectID)
		}
		if err != nil {
			writeErr(w, http.StatusNotFound, "Pengguna atau grup akses tidak ditemukan.")
			return
		}
	}
	old, err := s.st().MountAccessList(mount.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengubah akses mount.")
		return
	}
	keep := map[string]bool{}
	for _, a := range req.Access {
		keep[a.SubjectType+"|"+a.SubjectID] = true
	}
	for _, a := range old {
		if !keep[a.SubjectType+"|"+a.SubjectID] {
			s.st().DeleteMountAccess(mount.ID, a.SubjectType, a.SubjectID)
		}
	}
	if err := s.applyMountAccess(mount.ID, req.Access); err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengubah akses mount.")
		return
	}
	s.audit(r, "admin_mount_access", "actorId", admin.ID, "mountId", mount.ID)
	writeJSON(w, http.StatusOK, map[string]any{"mount": s.viewAdminMount(mount)})
}
