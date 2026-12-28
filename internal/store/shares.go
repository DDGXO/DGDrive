package store

import (
	"database/sql"
	"errors"
)

type Share struct {
	ID               string `json:"id"`
	NodeID           string `json:"-"`
	GranteeID        string `json:"-"`
	Username         string `json:"username"`
	Display          string `json:"displayName"`
	Permission       string `json:"permission"`
	RestrictDownload bool   `json:"restrictDownload"`
	CreatedBy        string `json:"-"`
	CreatedAt        int64  `json:"createdAt"`
}

const shareCols = `sh.id, sh.node_id, sh.grantee_id, u.username, u.display_name,
	sh.permission, sh.restrict_download, sh.created_by, sh.created_at`

func scanShare(row interface{ Scan(...any) error }) (*Share, error) {
	var sh Share
	var restrict int
	err := row.Scan(&sh.ID, &sh.NodeID, &sh.GranteeID, &sh.Username, &sh.Display,
		&sh.Permission, &restrict, &sh.CreatedBy, &sh.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	sh.RestrictDownload = restrict != 0

	sh.Permission = NormalizeRole(sh.Permission)
	return &sh, nil
}

func (s *Store) UpsertShare(nodeID, granteeID, permission, createdBy string) (*Share, error) {
	return s.UpsertShareAs(nodeID, granteeID, permission, false, UserActor(createdBy))
}

func (s *Store) UpsertShareAs(nodeID, granteeID, permission string, restrictDownload bool, actor Actor) (*Share, error) {
	role := NormalizeRole(permission)
	if role == "" {
		return nil, ErrInvalidInput
	}
	if role == "editor" {
		restrictDownload = false
	}
	sh := &Share{ID: NewID(), NodeID: nodeID, GranteeID: granteeID,
		Permission: role, RestrictDownload: restrictDownload,
		CreatedBy: actor.CreatedBy(), CreatedAt: Now()}
	err := s.Tx(func(tx *sql.Tx) error {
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
		if node.ParentID == "" || granteeID == node.OwnerID || granteeID == actor.UserID {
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
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ? AND disabled = 0`,
			granteeID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		restrict := 0
		if sh.RestrictDownload {
			restrict = 1
		}
		_, err = tx.Exec(`INSERT INTO shares
			(id, node_id, grantee_id, permission, created_by, created_at, restrict_download)
			VALUES (?,?,?,?,?,?,?)
			ON CONFLICT(node_id, grantee_id) DO UPDATE SET
			  permission = excluded.permission,
			  restrict_download = excluded.restrict_download`,
			sh.ID, sh.NodeID, sh.GranteeID, sh.Permission, sh.CreatedBy, sh.CreatedAt, restrict)
		return err
	})
	if err != nil {
		return nil, err
	}
	return s.ShareFor(nodeID, granteeID)
}

func (s *Store) ShareFor(nodeID, granteeID string) (*Share, error) {
	return scanShare(s.db.QueryRow(`SELECT `+shareCols+`
		FROM shares sh JOIN users u ON u.id = sh.grantee_id
		WHERE sh.node_id = ? AND sh.grantee_id = ?`, nodeID, granteeID))
}

func (s *Store) SharesOfNode(nodeID string) ([]*Share, error) {
	rows, err := s.db.Query(`SELECT `+shareCols+`
		FROM shares sh JOIN users u ON u.id = sh.grantee_id
		WHERE sh.node_id = ? ORDER BY u.username COLLATE NOCASE LIMIT ?`, nodeID, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Share{}
	for rows.Next() {
		sh, err := scanShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

func (s *Store) DeleteShare(id, actorID string) error {
	return s.DeleteShareAs(id, UserActor(actorID))
}

func (s *Store) DeleteShareAs(id string, actor Actor) error {
	return s.Tx(func(tx *sql.Tx) error {
		var nodeID, granteeID string
		err := tx.QueryRow(`SELECT node_id, grantee_id FROM shares WHERE id = ?`, id).
			Scan(&nodeID, &granteeID)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		node, err := nodeByIDTx(tx, nodeID)
		if err != nil {
			return err
		}
		if actor.UserID != "" && granteeID == actor.UserID {
			_, err = tx.Exec(`DELETE FROM shares WHERE id = ?`, id)
			return err
		}
		canShare, _, err := canShareActorTx(tx, actor, node)
		if err != nil {
			return err
		}
		if !canShare {
			return ErrNotFound
		}
		_, err = tx.Exec(`DELETE FROM shares WHERE id = ?`, id)
		return err
	})
}

func (s *Store) ShareByID(id string) (*Share, error) {
	return scanShare(s.db.QueryRow(`SELECT `+shareCols+`
		FROM shares sh JOIN users u ON u.id = sh.grantee_id WHERE sh.id = ?`, id))
}

func (s *Store) SharedWithMe(granteeID string) ([]*Node, error) {
	return queryNodes(s.db, `SELECT `+prefixedNodeCols("n")+` FROM nodes n
		WHERE n.trashed_at IS NULL AND `+noTrashedAncestor+`
		  AND (EXISTS (SELECT 1 FROM shares sh
		         WHERE sh.node_id = n.id AND sh.grantee_id = ?)
		    OR EXISTS (SELECT 1 FROM group_shares gs
		         JOIN group_members gm ON gm.group_id = gs.group_id
		         WHERE gs.node_id = n.id AND gm.user_id = ?))
		ORDER BY n.updated_at DESC LIMIT ?`, granteeID, granteeID, MaxListNodes)
}

func (s *Store) SearchSharedWithMe(granteeID, q string) ([]*Node, error) {
	return queryNodes(s.db, `
		WITH RECURSIVE shared(id) AS (
		  SELECT n.id FROM nodes n
		    WHERE n.trashed_at IS NULL AND `+noTrashedAncestor+`
		      AND (EXISTS (SELECT 1 FROM shares sh
		             WHERE sh.node_id = n.id AND sh.grantee_id = ?)
		        OR EXISTS (SELECT 1 FROM group_shares gs
		             JOIN group_members gm ON gm.group_id = gs.group_id
		             WHERE gs.node_id = n.id AND gm.user_id = ?))
		  UNION
		  SELECT c.id FROM nodes c JOIN shared s ON c.parent_id = s.id
		    WHERE c.trashed_at IS NULL
		)
		SELECT `+prefixedNodeCols("n")+` FROM nodes n JOIN shared s ON s.id = n.id
		WHERE n.name LIKE ? ESCAPE '\' AND n.parent_id IS NOT NULL
		ORDER BY n.updated_at DESC LIMIT 100`, granteeID, granteeID, "%"+escapeLike(q)+"%")
}

func prefixedNodeCols(alias string) string {
	return alias + ".id, " + alias + ".owner_id, COALESCE(" + alias + ".parent_id,''), " +
		alias + ".name, " + alias + ".kind, COALESCE(" + alias + ".blob_id,''), " +
		alias + ".size, " + alias + ".mime, COALESCE(" + alias + ".trashed_at,0), " +
		alias + ".created_at, " + alias + ".updated_at, " +
		alias + ".allow_editor_share, " + alias + ".restrict_download"
}
