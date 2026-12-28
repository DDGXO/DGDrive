package store

import (
	"database/sql"
	"strings"
	"unicode"
	"unicode/utf8"
)

type Comment struct {
	ID         string `json:"id"`
	NodeID     string `json:"-"`
	AuthorID   string `json:"-"`
	AuthorName string `json:"authorName"`
	Body       string `json:"body"`
	CreatedAt  int64  `json:"createdAt"`
}

const MaxCommentRunes = 2000
const MaxListComments = 200

func ValidCommentBody(body string) bool {
	body = strings.TrimSpace(body)
	if body == "" || !utf8.ValidString(body) ||
		utf8.RuneCountInString(body) > MaxCommentRunes {
		return false
	}
	for _, r := range body {
		if r == '\n' {
			continue
		}
		if unicode.IsControl(r) {
			return false
		}
		switch {
		case r >= 0x202A && r <= 0x202E:
		case r >= 0x2066 && r <= 0x2069:
		case r == 0x200E || r == 0x200F || r == 0x061C || r == 0xFEFF:
		default:
			continue
		}
		return false
	}
	return true
}

func (s *Store) AddComment(nodeID string, actor Actor, authorName, body string) (*Comment, error) {
	body = strings.TrimSpace(body)
	if !ValidCommentBody(body) {
		return nil, ErrInvalidInput
	}
	c := &Comment{ID: NewID(), NodeID: nodeID, AuthorID: actor.UserID,
		AuthorName: authorName, Body: body, CreatedAt: Now()}
	err := s.Tx(func(tx *sql.Tx) error {
		node, err := nodeByIDTx(tx, nodeID)
		if err != nil {
			return err
		}
		level, err := levelActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if level < levelCommenter {
			if level == levelNone {
				return ErrNotFound
			}
			return ErrForbidden
		}
		var authorID any
		if actor.UserID != "" {
			authorID = actor.UserID
		}
		_, err = tx.Exec(`INSERT INTO comments
			(id, node_id, author_id, author_name, body, created_at)
			VALUES (?,?,?,?,?,?)`,
			c.ID, c.NodeID, authorID, c.AuthorName, c.Body, c.CreatedAt)
		return err
	})
	if err != nil {
		return nil, err
	}
	return c, nil
}

func (s *Store) ListComments(nodeID string) ([]*Comment, error) {
	rows, err := s.db.Query(`SELECT id, node_id, COALESCE(author_id,''),
		author_name, body, created_at FROM comments
		WHERE node_id = ? ORDER BY created_at DESC, rowid DESC LIMIT ?`,
		nodeID, MaxListComments)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Comment{}
	for rows.Next() {
		var c Comment
		if err := rows.Scan(&c.ID, &c.NodeID, &c.AuthorID, &c.AuthorName,
			&c.Body, &c.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, &c)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, nil
}
