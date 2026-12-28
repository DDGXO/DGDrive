package store

import (
	"database/sql"
	"errors"
	"strings"
)

var ErrQuota = errors.New("quota exceeded")

func validHexID(id string) bool {
	if len(id) != 32 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func validSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (s *Store) ReserveUpload(ownerID string, size int64) (string, error) {
	if size < 0 {
		return "", ErrInvalidInput
	}
	id := NewID()
	err := s.Tx(func(tx *sql.Tx) error {
		var quota int64
		err := tx.QueryRow(`SELECT quota_bytes FROM users WHERE id = ?`, ownerID).Scan(&quota)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		var pending int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM uploads WHERE owner_id = ?`, ownerID).Scan(&pending); err != nil {
			return err
		}
		if pending >= 64 {
			return ErrQuota
		}
		if quota > 0 {
			used, err := usedBytesTx(tx, ownerID)
			if err != nil {
				return err
			}
			reserved, err := reservedBytesTx(tx, ownerID)
			if err != nil {
				return err
			}

			if size > quota-used-reserved {
				return ErrQuota
			}
		}
		_, err = tx.Exec(`INSERT INTO uploads (id, owner_id, size, created_at) VALUES (?,?,?,?)`,
			id, ownerID, size, Now())
		return err
	})
	if err != nil {
		return "", err
	}
	return id, nil
}

func (s *Store) ReleaseUpload(id string) error {
	_, err := s.db.Exec(`DELETE FROM uploads WHERE id = ?`, id)
	return err
}

func (s *Store) CommitUpload(reservationID, blobID, sha256 string, size int64,
	ownerID, parentID, name, mime, actorID string) (*Node, error) {
	return s.CommitUploadAs(reservationID, blobID, sha256, size,
		ownerID, parentID, name, mime, UserActor(actorID))
}

func (s *Store) CommitUploadAs(reservationID, blobID, sha256 string, size int64,
	ownerID, parentID, name, mime string, actor Actor) (*Node, error) {
	if !ValidNodeName(name) {
		return nil, ErrInvalidName
	}
	if !validHexID(blobID) || !validSHA256(sha256) || size < 0 {
		return nil, ErrInvalidInput
	}
	n := &Node{ID: NewID(), OwnerID: ownerID, ParentID: parentID, Name: name,
		Kind: "file", BlobID: blobID, Size: size, Mime: mime,
		CreatedAt: Now(), UpdatedAt: Now(), AllowEditorShare: true}
	err := s.Tx(func(tx *sql.Tx) error {
		var resOwner string
		var resSize int64
		err := tx.QueryRow(`SELECT owner_id, size FROM uploads WHERE id = ?`, reservationID).
			Scan(&resOwner, &resSize)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if resOwner != ownerID || resSize != size {
			return ErrInvalidInput
		}
		parent, err := nodeByIDTx(tx, parentID)
		if err != nil {
			return err
		}
		if parent.OwnerID != ownerID {
			return ErrNotFound
		}
		if err := checkWritableParentActorTx(tx, actor, parent); err != nil {
			return err
		}
		depth, err := depthTx(tx, parent)
		if err != nil {
			return err
		}
		if depth+1 > MaxFolderDepth {
			return ErrTooDeep
		}
		if err := checkNodeBudgetTx(tx, ownerID); err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO blobs (id, size, sha256, created_at) VALUES (?,?,?,?)`,
			blobID, size, sha256, Now()); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		if _, err := tx.Exec(`INSERT INTO nodes
			(id, owner_id, parent_id, name, kind, blob_id, size, mime, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?,?)`,
			n.ID, n.OwnerID, n.ParentID, n.Name, n.Kind, n.BlobID, n.Size, n.Mime,
			n.CreatedAt, n.UpdatedAt); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		_, err = tx.Exec(`DELETE FROM uploads WHERE id = ?`, reservationID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return n, nil
}

func (s *Store) PurgeStaleUploads(maxAge int64) ([]string, error) {
	var ids []string
	err := s.Tx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT id FROM uploads WHERE created_at < ?`, Now()-maxAge)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		_, err = tx.Exec(`DELETE FROM uploads WHERE created_at < ?`, Now()-maxAge)
		return err
	})
	return ids, err
}

func (s *Store) BlobExists(blobID string) (bool, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM blobs WHERE id = ?`, blobID).Scan(&n)
	return n > 0, err
}

func (s *Store) PurgeOrphanBlobsOlderThan(graceSeconds int64) ([]string, error) {
	var ids []string
	err := s.Tx(func(tx *sql.Tx) error {
		rows, err := tx.Query(`SELECT b.id FROM blobs b
			WHERE b.created_at < ?
			AND NOT EXISTS (SELECT 1 FROM nodes n WHERE n.blob_id = b.id)
			LIMIT ?`, Now()-graceSeconds, MaxListNodes)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return err
			}
			ids = append(ids, id)
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, id := range ids {

			if _, err := tx.Exec(`DELETE FROM blobs WHERE id = ?
				AND NOT EXISTS (SELECT 1 FROM nodes WHERE blob_id = ?)`, id, id); err != nil {
				return err
			}
		}
		return nil
	})
	return ids, err
}
