package store

import (
	"database/sql"
	"errors"
	"path/filepath"
	"strings"
)

type Mount struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	RootPath  string `json:"rootPath"`
	ReadOnly  bool   `json:"readOnly"`
	CreatedAt int64  `json:"createdAt"`

	Access string `json:"access,omitempty"`
}

type MountAccess struct {
	MountID     string `json:"mountId"`
	SubjectType string `json:"subjectType"`
	SubjectID   string `json:"subjectId"`
	SubjectName string `json:"subjectName"`
	Access      string `json:"access"`
}

const mountCols = `id, name, root_path, read_only, created_at`

func scanMount(row interface{ Scan(...any) error }) (*Mount, error) {
	var m Mount
	var readOnly int
	err := row.Scan(&m.ID, &m.Name, &m.RootPath, &readOnly, &m.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	m.ReadOnly = readOnly != 0
	return &m, nil
}

func (s *Store) CreateMount(name, rootPath string, readOnly bool) (*Mount, error) {
	clean, ok := validGroupName(name)
	if !ok || !filepath.IsAbs(rootPath) || strings.ContainsRune(rootPath, 0) {
		return nil, ErrInvalidInput
	}
	m := &Mount{ID: NewID(), Name: clean, RootPath: filepath.Clean(rootPath),
		ReadOnly: readOnly, CreatedAt: Now()}
	ro := 0
	if readOnly {
		ro = 1
	}
	_, err := s.db.Exec(`INSERT INTO mounts (id, name, root_path, read_only, created_at)
		VALUES (?,?,?,?,?)`, m.ID, m.Name, m.RootPath, ro, m.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrConflict
		}
		return nil, err
	}
	return m, nil
}

func (s *Store) MountByID(id string) (*Mount, error) {
	return scanMount(s.db.QueryRow(`SELECT `+mountCols+` FROM mounts WHERE id = ?`, id))
}

func (s *Store) ListMounts() ([]*Mount, error) {
	rows, err := s.db.Query(`SELECT `+mountCols+` FROM mounts
		ORDER BY name COLLATE NOCASE LIMIT ?`, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Mount{}
	for rows.Next() {
		m, err := scanMount(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMount(id, name, rootPath string, readOnly bool) (*Mount, error) {
	clean, ok := validGroupName(name)
	if !ok || !filepath.IsAbs(rootPath) || strings.ContainsRune(rootPath, 0) {
		return nil, ErrInvalidInput
	}
	ro := 0
	if readOnly {
		ro = 1
	}
	res, err := s.db.Exec(`UPDATE mounts SET name = ?, root_path = ?, read_only = ?
		WHERE id = ?`, clean, filepath.Clean(rootPath), ro, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return nil, ErrConflict
		}
		return nil, err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return nil, ErrNotFound
	}
	return s.MountByID(id)
}

func (s *Store) DeleteMount(id string) error {
	res, err := s.db.Exec(`DELETE FROM mounts WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetMountAccess(mountID, subjectType, subjectID, access string) error {
	if (subjectType != "user" && subjectType != "group") ||
		(access != "read" && access != "write") {
		return ErrInvalidInput
	}
	return s.Tx(func(tx *sql.Tx) error {
		var exists int
		table := "users"
		if subjectType == "group" {
			table = "groups"
		}
		if err := tx.QueryRow(`SELECT
			(SELECT COUNT(*) FROM mounts WHERE id = ?) +
			(SELECT COUNT(*) FROM `+table+` WHERE id = ?)`,
			mountID, subjectID).Scan(&exists); err != nil {
			return err
		}
		if exists != 2 {
			return ErrNotFound
		}
		_, err := tx.Exec(`INSERT INTO mount_access
			(mount_id, subject_type, subject_id, access) VALUES (?,?,?,?)
			ON CONFLICT(mount_id, subject_type, subject_id)
			DO UPDATE SET access = excluded.access`,
			mountID, subjectType, subjectID, access)
		return err
	})
}

func (s *Store) DeleteMountAccess(mountID, subjectType, subjectID string) error {
	res, err := s.db.Exec(`DELETE FROM mount_access
		WHERE mount_id = ? AND subject_type = ? AND subject_id = ?`,
		mountID, subjectType, subjectID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MountAccessList(mountID string) ([]*MountAccess, error) {
	if _, err := s.MountByID(mountID); err != nil {
		return nil, err
	}
	rows, err := s.db.Query(`SELECT ma.mount_id, ma.subject_type, ma.subject_id,
		COALESCE(u.username, g.name, ''), ma.access
		FROM mount_access ma
		LEFT JOIN users u ON ma.subject_type = 'user' AND u.id = ma.subject_id
		LEFT JOIN groups g ON ma.subject_type = 'group' AND g.id = ma.subject_id
		WHERE ma.mount_id = ?
		ORDER BY ma.subject_type, 4 COLLATE NOCASE LIMIT ?`, mountID, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*MountAccess{}
	for rows.Next() {
		var a MountAccess
		if err := rows.Scan(&a.MountID, &a.SubjectType, &a.SubjectID,
			&a.SubjectName, &a.Access); err != nil {
			return nil, err
		}
		out = append(out, &a)
	}
	return out, rows.Err()
}

func (s *Store) MountsForUser(userID string) ([]*Mount, error) {
	rows, err := s.db.Query(`SELECT m.id, m.name, m.root_path, m.read_only, m.created_at,
		MAX(CASE ma.access WHEN 'write' THEN 2 ELSE 1 END)
		FROM mounts m
		JOIN mount_access ma ON ma.mount_id = m.id
		WHERE (ma.subject_type = 'user' AND ma.subject_id = ?)
		   OR (ma.subject_type = 'group' AND ma.subject_id IN
		         (SELECT group_id FROM group_members WHERE user_id = ?))
		GROUP BY m.id
		ORDER BY m.name COLLATE NOCASE LIMIT ?`, userID, userID, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*Mount{}
	for rows.Next() {
		var m Mount
		var readOnly, level int
		if err := rows.Scan(&m.ID, &m.Name, &m.RootPath, &readOnly,
			&m.CreatedAt, &level); err != nil {
			return nil, err
		}
		m.ReadOnly = readOnly != 0
		m.Access = "read"
		if level >= 2 && !m.ReadOnly {
			m.Access = "write"
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (s *Store) MountAccessForUser(mountID, userID string) (string, error) {
	mounts, err := s.MountsForUser(userID)
	if err != nil {
		return "", err
	}
	for _, m := range mounts {
		if m.ID == mountID {
			return m.Access, nil
		}
	}
	return "", nil
}
