package store

import "database/sql"

func (s *Store) UpdateNodeSettings(nodeID, ownerID string,
	allowEditorShare, restrictDownload *bool) (*Node, error) {
	var node *Node
	err := s.Tx(func(tx *sql.Tx) error {
		fresh, err := nodeByIDTx(tx, nodeID)
		if err != nil {
			return err
		}
		if fresh.OwnerID != ownerID {
			level, err := levelTx(tx, ownerID, fresh)
			if err != nil {
				return err
			}
			if level == levelNone {
				return ErrNotFound
			}
			return ErrForbidden
		}
		if fresh.ParentID == "" {
			return ErrInvalidInput
		}
		allow, restrict := fresh.AllowEditorShare, fresh.RestrictDownload
		if allowEditorShare != nil {
			allow = *allowEditorShare
		}
		if restrictDownload != nil {
			restrict = *restrictDownload
		}
		allowInt, restrictInt := 0, 0
		if allow {
			allowInt = 1
		}
		if restrict {
			restrictInt = 1
		}
		if _, err := tx.Exec(`UPDATE nodes SET allow_editor_share = ?,
			restrict_download = ?, updated_at = ? WHERE id = ?`,
			allowInt, restrictInt, Now(), nodeID); err != nil {
			return err
		}
		fresh.AllowEditorShare = allow
		fresh.RestrictDownload = restrict
		node = fresh
		return nil
	})
	return node, err
}
