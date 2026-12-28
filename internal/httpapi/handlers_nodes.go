package httpapi

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"dgxodrive/internal/access"
	"dgxodrive/internal/store"
)

const maxSearchQueryRunes = 128

func (s *Server) handleList(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	view := r.URL.Query().Get("view")
	parentID := r.URL.Query().Get("parent")

	var nodes []*store.Node
	var folder *store.Node
	var err error
	switch {
	case parentID != "":
		folder, _, err = s.resolveFolder(user, parentID)
		if err != nil {
			s.nodeErr(w, err)
			return
		}
		nodes, err = s.st().Children(folder.ID)
	case view == "shared":
		nodes, err = s.st().SharedWithMe(user.ID)
	case view == "trash":
		nodes, err = s.st().TrashedNodes(user.ID)
	case view == "recent":
		nodes, err = s.st().RecentNodes(user.ID)
	default:
		folder, _, err = s.resolveFolder(user, "")
		if err == nil {
			nodes, err = s.st().Children(folder.ID)
		}
	}
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if nodes == nil {
		nodes = []*store.Node{}
	}
	resp := map[string]any{"nodes": s.viewNodes(user, nodes)}
	if folder != nil {
		resp["folder"] = s.viewNodes(user, []*store.Node{folder})[0]
		resp["breadcrumb"] = s.breadcrumb(user, folder)
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleSearch(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	q := strings.TrimSpace(r.URL.Query().Get("q"))
	if utf8.RuneCountInString(q) > maxSearchQueryRunes {
		writeErr(w, http.StatusBadRequest, "Kata pencarian terlalu panjang.")
		return
	}
	if q == "" {
		writeJSON(w, http.StatusOK, map[string]any{"nodes": []nodeView{}})
		return
	}
	own, err := s.st().SearchNodes(user.ID, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Pencarian gagal.")
		return
	}
	shared, err := s.st().SearchSharedWithMe(user.ID, q)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Pencarian gagal.")
		return
	}
	seen := map[string]bool{}
	merged := []*store.Node{}
	for _, n := range append(own, shared...) {
		if !seen[n.ID] {
			seen[n.ID] = true
			merged = append(merged, n)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"nodes": s.viewNodes(user, merged)})
}

type createFolderReq struct {
	ParentID string `json:"parentId"`
	Name     string `json:"name"`
}

func (s *Server) handleCreateFolder(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	var req createFolderReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if !store.ValidNodeName(req.Name) {
		writeErr(w, http.StatusBadRequest, "Nama folder tidak valid.")
		return
	}
	parent, level, err := s.resolveFolder(user, req.ParentID)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	if !level.CanWrite() {
		writeErr(w, http.StatusForbidden, "Kamu tidak punya izin menulis di folder ini.")
		return
	}
	node, err := s.st().CreateFolder(parent.OwnerID, parent.ID, req.Name, user.ID)
	if err != nil {
		s.storeErr(w, err, "Gagal membuat folder.")
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{
		"node": s.viewNodes(user, []*store.Node{node})[0]})
}

type patchNodeReq struct {
	Name     *string `json:"name"`
	ParentID *string `json:"parentId"`
}

func (s *Server) handlePatchNode(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node, level, ok := s.writableNode(w, r)
	if !ok {
		return
	}
	_ = level
	var req patchNodeReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	if req.Name != nil && !store.ValidNodeName(*req.Name) {
		writeErr(w, http.StatusBadRequest, "Nama tidak valid.")
		return
	}
	var targetID *string
	if req.ParentID != nil {
		target, targetLevel, err := s.resolveFolder(user, *req.ParentID)
		if err != nil {
			s.nodeErr(w, err)
			return
		}
		if !targetLevel.CanWrite() {
			writeErr(w, http.StatusForbidden, "Kamu tidak punya izin menulis di folder tujuan.")
			return
		}
		if target.OwnerID != node.OwnerID {
			writeErr(w, http.StatusBadRequest, "Item hanya bisa dipindah di dalam drive pemilik yang sama.")
			return
		}
		targetID = &target.ID
	}

	mime := ""
	if req.Name != nil && node.Kind == "file" {
		mime = mimeOf(*req.Name)
	}
	if err := s.st().PatchNode(node.ID, user.ID, req.Name, mime, targetID); err != nil {
		s.storeErr(w, err, "Gagal mengubah item.")
		return
	}
	fresh, err := s.st().NodeByID(node.ID)
	if err != nil {
		s.nodeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"node": s.viewNodes(user, []*store.Node{fresh})[0]})
}

func (s *Server) writableNode(w http.ResponseWriter, r *http.Request) (*store.Node, access.Level, bool) {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return nil, access.None, false
	}
	level, err := s.resolver().Level(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat item.")
		return nil, access.None, false
	}
	if !level.CanRead() {
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
		return nil, access.None, false
	}
	if node.ParentID == "" {
		writeErr(w, http.StatusBadRequest, "Root drive tidak bisa diubah.")
		return nil, access.None, false
	}
	if !level.CanWrite() {
		writeErr(w, http.StatusForbidden, "Kamu tidak punya izin mengubah item ini.")
		return nil, access.None, false
	}
	if s.isShareRoot(user.ID, node) {
		writeErr(w, http.StatusForbidden, "Item yang dibagikan ke kamu tidak bisa diganti nama, dipindah, atau dihapus.")
		return nil, access.None, false
	}
	return node, level, true
}

func (s *Server) handleTrashNode(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node, _, ok := s.writableNode(w, r)
	if !ok {
		return
	}
	if err := s.st().TrashNode(node.ID, user.ID); err != nil {
		s.storeErr(w, err, "Gagal memindah ke sampah.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) ownedNode(w http.ResponseWriter, r *http.Request) *store.Node {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return nil
	}
	if node.OwnerID != user.ID {
		level, err := s.resolver().Level(user.ID, node)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "Gagal memuat item.")
			return nil
		}
		if !level.CanRead() {
			writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
		} else {
			writeErr(w, http.StatusForbidden, "Hanya pemilik yang bisa melakukan ini.")
		}
		return nil
	}
	if node.ParentID == "" {
		writeErr(w, http.StatusBadRequest, "Root drive tidak bisa dihapus.")
		return nil
	}
	return node
}

func (s *Server) handleRestoreNode(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node := s.ownedNode(w, r)
	if node == nil {
		return
	}
	if err := s.st().RestoreNode(node.ID, user.ID); err != nil {
		s.storeErr(w, err, "Gagal memulihkan item.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handlePermanentDelete(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node := s.ownedNode(w, r)
	if node == nil {
		return
	}
	if node.TrashedAt == 0 {
		writeErr(w, http.StatusBadRequest, "Pindahkan ke sampah dulu sebelum menghapus permanen.")
		return
	}
	if err := s.deletePermanently(node.ID, user.ID); err != nil {
		s.storeErr(w, err, "Gagal menghapus permanen.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) handleEmptyTrash(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	for {
		trashed, err := s.st().TrashedNodes(user.ID)
		if err != nil {
			writeErr(w, http.StatusInternalServerError, "Gagal mengosongkan sampah.")
			return
		}
		if len(trashed) == 0 {
			break
		}
		for _, n := range trashed {
			if err := s.deletePermanently(n.ID, user.ID); err != nil {
				s.storeErr(w, err, "Gagal mengosongkan sampah.")
				return
			}
		}
		if len(trashed) < store.MaxListNodes {
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *Server) deletePermanently(nodeID, actorID string) error {
	blobIDs, err := s.st().DeleteSubtree(nodeID, actorID)
	if err != nil {
		return err
	}
	for _, b := range blobIDs {
		s.blobStore().Remove(b)
	}
	return nil
}

func (s *Server) nodeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
	case errors.Is(err, store.ErrForbidden) || errors.Is(err, errForbidden):
		writeErr(w, http.StatusForbidden, "Kamu tidak punya akses ke item ini.")
	default:
		writeErr(w, http.StatusInternalServerError, "Server bermasalah.")
	}
}

func (s *Server) storeErr(w http.ResponseWriter, err error, msg string) {
	switch {
	case errors.Is(err, store.ErrNotFound):
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
	case errors.Is(err, store.ErrForbidden):
		writeErr(w, http.StatusForbidden, "Kamu tidak punya izin untuk ini.")
	case errors.Is(err, store.ErrConflict):
		writeErr(w, http.StatusConflict, "Sudah ada item dengan nama itu di folder tujuan.")
	case errors.Is(err, store.ErrCycle):
		writeErr(w, http.StatusBadRequest, "Folder tidak bisa dipindah ke dalam isinya sendiri.")
	case errors.Is(err, store.ErrTooDeep):
		writeErr(w, http.StatusBadRequest, "Folder terlalu dalam, batasnya 64 tingkat.")
	case errors.Is(err, store.ErrTooManyNodes):
		writeErr(w, http.StatusInsufficientStorage, "Jumlah item di drive ini sudah mencapai batas.")
	case errors.Is(err, store.ErrInvalidName):
		writeErr(w, http.StatusBadRequest, "Nama tidak valid.")
	case errors.Is(err, store.ErrInvalidInput):
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
	default:
		writeErr(w, http.StatusInternalServerError, msg)
	}
}

func (s *Server) conflictOr500(w http.ResponseWriter, err error, msg string) {
	s.storeErr(w, err, msg)
}
