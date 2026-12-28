package store

import (
	"database/sql"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"
)

type PublicLink struct {
	ID               string `json:"id"`
	NodeID           string `json:"-"`
	TokenHash        string `json:"-"`
	Label            string `json:"label"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
	ExpiresAt        int64  `json:"expiresAt,omitempty"`
	CreatedBy        string `json:"-"`
	CreatedAt        int64  `json:"createdAt"`
}

const MaxLinksPerNode = 50
const MaxLinkLabelRunes = 80

const linkCols = `id, node_id, token_hash, label, permission,
	restrict_download, COALESCE(expires_at,0), created_by, created_at`

func scanLink(row interface{ Scan(...any) error }) (*PublicLink, error) {
	var l PublicLink
	var restrict int
	err := row.Scan(&l.ID, &l.NodeID, &l.TokenHash, &l.Label, &l.Permission,
		&restrict, &l.ExpiresAt, &l.CreatedBy, &l.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	l.RestrictDownload = restrict != 0
	l.Permission = NormalizeRole(l.Permission)
	return &l, nil
}

func linkLive(l *PublicLink) bool {
	return l.ExpiresAt == 0 || l.ExpiresAt > Now()
}

func ValidLinkLabel(label string) bool {
	if utf8.RuneCountInString(label) > MaxLinkLabelRunes || !utf8.ValidString(label) {
		return false
	}
	for _, r := range label {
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

func validateLinkFields(role, label string, expiresAt int64) (string, error) {
	canonical := NormalizeRole(role)
	if canonical == "" {
		return "", ErrInvalidInput
	}
	if !ValidLinkLabel(label) {
		return "", ErrInvalidInput
	}
	if expiresAt != 0 && expiresAt <= Now() {
		return "", ErrInvalidInput
	}
	return canonical, nil
}

func (s *Store) CreatePublicLink(nodeID, tokenHash, role, label string,
	restrictDownload bool, expiresAt int64, actor Actor) (*PublicLink, error) {
	canonical, err := validateLinkFields(role, label, expiresAt)
	if err != nil {
		return nil, err
	}
	if len(tokenHash) != 64 {
		return nil, ErrInvalidInput
	}
	if canonical == "editor" {
		restrictDownload = false
	}
	link := &PublicLink{ID: NewID(), NodeID: nodeID, TokenHash: tokenHash,
		Label: strings.TrimSpace(label), Permission: canonical,
		RestrictDownload: restrictDownload, ExpiresAt: expiresAt,
		CreatedBy: actor.CreatedBy(), CreatedAt: Now()}
	err = s.Tx(func(tx *sql.Tx) error {
		node, err := nodeByIDTx(tx, nodeID)
		if err != nil {
			return err
		}
		canShare, level, err := canShareActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if !canShare {
			if level == levelNone {
				return ErrNotFound
			}
			return ErrForbidden
		}
		if node.ParentID == "" {
			return ErrInvalidInput
		}
		chain, err := chainTx(tx, node)
		if err != nil {
			return err
		}
		for _, anc := range chain {
			if anc.TrashedAt != 0 {
				return ErrInvalidInput
			}
		}
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM public_links WHERE node_id = ?`,
			nodeID).Scan(&count); err != nil {
			return err
		}
		if count >= MaxLinksPerNode {
			return ErrInvalidInput
		}
		restrict := 0
		if link.RestrictDownload {
			restrict = 1
		}
		var expires any
		if expiresAt != 0 {
			expires = expiresAt
		}
		_, err = tx.Exec(`INSERT INTO public_links
			(id, node_id, token_hash, label, permission, restrict_download,
			 expires_at, created_by, created_at)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			link.ID, link.NodeID, link.TokenHash, link.Label, link.Permission,
			restrict, expires, link.CreatedBy, link.CreatedAt)
		if err != nil && strings.Contains(err.Error(), "UNIQUE") {
			return ErrConflict
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return link, nil
}

func (s *Store) LinksOfNode(nodeID string) ([]*PublicLink, error) {
	rows, err := s.db.Query(`SELECT `+linkCols+` FROM public_links
		WHERE node_id = ? ORDER BY created_at DESC LIMIT ?`, nodeID, MaxLinksPerNode)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*PublicLink{}
	for rows.Next() {
		l, err := scanLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) PublicLinkByID(id string) (*PublicLink, error) {
	return scanLink(s.db.QueryRow(`SELECT `+linkCols+` FROM public_links WHERE id = ?`, id))
}

func publicLinkByIDTx(tx *sql.Tx, id string) (*PublicLink, error) {
	return scanLink(tx.QueryRow(`SELECT `+linkCols+` FROM public_links WHERE id = ?`, id))
}

func (s *Store) PublicLinkByTokenHash(tokenHash string) (*PublicLink, error) {
	link, err := scanLink(s.db.QueryRow(
		`SELECT `+linkCols+` FROM public_links WHERE token_hash = ?`, tokenHash))
	if err != nil {
		return nil, err
	}
	if !linkLive(link) {
		return nil, ErrNotFound
	}
	return link, nil
}

func (s *Store) UpdatePublicLink(id string, role, label *string,
	restrictDownload *bool, expiresAt *int64, actor Actor) (*PublicLink, error) {
	err := s.Tx(func(tx *sql.Tx) error {
		link, err := publicLinkByIDTx(tx, id)
		if err != nil {
			return err
		}
		node, err := nodeByIDTx(tx, link.NodeID)
		if err != nil {
			return err
		}
		canShare, _, err := canShareActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if !canShare {
			return ErrNotFound
		}
		newRole, newLabel := link.Permission, link.Label
		newRestrict, newExpires := link.RestrictDownload, link.ExpiresAt
		if role != nil {
			newRole = *role
		}
		if label != nil {
			newLabel = strings.TrimSpace(*label)
		}
		if restrictDownload != nil {
			newRestrict = *restrictDownload
		}
		if expiresAt != nil {
			newExpires = *expiresAt
		}
		canonical, err := validateLinkFields(newRole, newLabel, newExpires)
		if err != nil {
			return err
		}
		if canonical == "editor" {
			newRestrict = false
		}
		restrict := 0
		if newRestrict {
			restrict = 1
		}
		var expires any
		if newExpires != 0 {
			expires = newExpires
		}
		_, err = tx.Exec(`UPDATE public_links SET permission = ?, label = ?,
			restrict_download = ?, expires_at = ? WHERE id = ?`,
			canonical, newLabel, restrict, expires, id)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.PublicLinkByID(id)
}

func (s *Store) DeletePublicLink(id string, actor Actor) error {
	return s.Tx(func(tx *sql.Tx) error {
		link, err := publicLinkByIDTx(tx, id)
		if err != nil {
			return err
		}
		node, err := nodeByIDTx(tx, link.NodeID)
		if err != nil {
			return err
		}
		canShare, _, err := canShareActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if !canShare {
			return ErrNotFound
		}
		_, err = tx.Exec(`DELETE FROM public_links WHERE id = ?`, id)
		return err
	})
}

func (s *Store) NodeHasLinks(nodeID string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM public_links WHERE node_id = ?`, nodeID).Scan(&n)
	return n > 0, err
}
