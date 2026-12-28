package httpapi

import (
	"net/http"
	"strings"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

type commentView struct {
	ID         string `json:"id"`
	AuthorName string `json:"authorName"`
	Body       string `json:"body"`
	CreatedAt  int64  `json:"createdAt"`
	Mine       bool   `json:"mine"`
}

func viewComments(comments []*store.Comment, callerID string) []commentView {
	out := make([]commentView, 0, len(comments))
	for _, c := range comments {
		out = append(out, commentView{ID: c.ID, AuthorName: c.AuthorName,
			Body: c.Body, CreatedAt: c.CreatedAt,
			Mine: callerID != "" && c.AuthorID == callerID})
	}
	return out
}

func (s *Server) listComments(w http.ResponseWriter, node *store.Node, callerID string) {
	comments, err := s.st().ListComments(node.ID)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat komentar.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"comments": viewComments(comments, callerID)})
}

type createCommentReq struct {
	Body        string `json:"body"`
	DisplayName string `json:"displayName"`
}

func (s *Server) addComment(w http.ResponseWriter, r *http.Request,
	node *store.Node, actor store.Actor, authorName string, req createCommentReq) {
	comment, err := s.st().AddComment(node.ID, actor, authorName, req.Body)
	if err != nil {
		s.storeErr(w, err, "Gagal mengirim komentar.")
		return
	}

	s.audit(r, "comment_created", "nodeId", node.ID,
		"commentId", comment.ID, "actor", actor.CreatedBy())
	writeJSON(w, http.StatusCreated, map[string]any{
		"comment": viewComments([]*store.Comment{comment}, actor.UserID)[0]})
}

func (s *Server) readableNode(w http.ResponseWriter, r *http.Request) *store.Node {
	user := currentUser(r)
	node, err := s.st().NodeByID(r.PathValue("id"))
	if err != nil {
		s.nodeErr(w, err)
		return nil
	}
	level, err := s.resolver().Level(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal memuat item.")
		return nil
	}
	if !level.CanRead() {
		writeErr(w, http.StatusNotFound, "Item tidak ditemukan.")
		return nil
	}
	return node
}

func (s *Server) handleListComments(w http.ResponseWriter, r *http.Request) {
	node := s.readableNode(w, r)
	if node == nil {
		return
	}
	s.listComments(w, node, currentUser(r).ID)
}

func (s *Server) handleCreateComment(w http.ResponseWriter, r *http.Request) {
	user := currentUser(r)
	node := s.readableNode(w, r)
	if node == nil {
		return
	}
	level, err := s.resolver().Level(user.ID, node)
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "Gagal mengirim komentar.")
		return
	}
	if !level.CanComment() {
		writeErr(w, http.StatusForbidden,
			"Kamu hanya bisa melihat item ini, belum bisa berkomentar.")
		return
	}
	var req createCommentReq
	if err := readJSON(w, r, &req); err != nil {
		writeErr(w, http.StatusBadRequest, "Data tidak valid.")
		return
	}
	s.addComment(w, r, node, store.UserActor(user.ID), user.DisplayName, req)
}

func guestName(raw string) (string, bool) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "Tamu", true
	}
	if !auth.ValidDisplayName(name) {
		return "", false
	}
	return name + " (tamu)", true
}
