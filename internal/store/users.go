package store

import (
	"database/sql"
	"errors"
	"strings"
	"unicode/utf8"
)

type User struct {
	ID           string `json:"id"`
	Username     string `json:"username"`
	DisplayName  string `json:"displayName"`
	PasswordHash string `json:"-"`
	IsAdmin      bool   `json:"isAdmin"`
	QuotaBytes   int64  `json:"quotaBytes"`
	CreatedAt    int64  `json:"createdAt"`
}

const userCols = `id, username, display_name, password_hash, is_admin, quota_bytes, created_at`

func scanUser(row interface{ Scan(...any) error }) (*User, error) {
	var u User
	var admin int
	err := row.Scan(&u.ID, &u.Username, &u.DisplayName, &u.PasswordHash, &admin, &u.QuotaBytes, &u.CreatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	u.IsAdmin = admin != 0
	return &u, nil
}

func (s *Store) CountUsers() (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&n)
	return n, err
}

func (s *Store) CreateUser(username, displayName, passwordHash string, isAdmin bool, quota int64) (*User, error) {
	u := &User{
		ID: NewID(), Username: strings.TrimSpace(username),
		DisplayName: strings.TrimSpace(displayName), PasswordHash: passwordHash,
		IsAdmin: isAdmin, QuotaBytes: quota, CreatedAt: Now(),
	}
	if u.DisplayName == "" {
		u.DisplayName = u.Username
	}
	admin := 0
	if isAdmin {
		admin = 1
	}
	err := s.Tx(func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
			return err
		}
		if count >= MaxUsers {
			return ErrTooManyUsers
		}
		if _, err := tx.Exec(`INSERT INTO users (`+userCols+`) VALUES (?,?,?,?,?,?,?)`,
			u.ID, u.Username, u.DisplayName, u.PasswordHash, admin, u.QuotaBytes, u.CreatedAt); err != nil {
			if strings.Contains(err.Error(), "UNIQUE") {
				return ErrConflict
			}
			return err
		}
		_, err := tx.Exec(`INSERT INTO nodes (id, owner_id, parent_id, name, kind, created_at, updated_at)
			VALUES (?, ?, NULL, '', 'folder', ?, ?)`, NewID(), u.ID, u.CreatedAt, u.CreatedAt)
		return err
	})
	if err != nil {
		return nil, err
	}
	return u, nil
}

func (s *Store) UserByID(id string) (*User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) UserByUsername(username string) (*User, error) {
	return scanUser(s.db.QueryRow(`SELECT `+userCols+` FROM users WHERE username = ? COLLATE NOCASE`, username))
}

func (s *Store) ListUsers() ([]*User, error) {
	rows, err := s.db.Query(`SELECT `+userCols+` FROM users
		ORDER BY username COLLATE NOCASE LIMIT ?`, MaxListNodes)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) SearchUsers(q, excludeID string) ([]*User, error) {
	return s.SearchUsersForShare(q, excludeID, "")
}

func (s *Store) SearchUsersForShare(q, excludeID, nodeID string) ([]*User, error) {
	if utf8.RuneCountInString(q) < 2 {
		return []*User{}, nil
	}
	pattern := escapeLike(q) + "%"
	rows, err := s.db.Query(`SELECT `+userCols+` FROM users
		WHERE id != ? AND disabled = 0
		  AND (username LIKE ? ESCAPE '\' OR display_name LIKE ? ESCAPE '\')
		  AND (? = '' OR id NOT IN (
		    SELECT owner_id FROM nodes WHERE id = ?
		    UNION SELECT grantee_id FROM shares WHERE node_id = ?))
		ORDER BY username COLLATE NOCASE LIMIT 10`,
		excludeID, pattern, pattern, nodeID, nodeID, nodeID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []*User{}
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) SetQuota(userID string, quota int64) error {
	if quota < 0 {
		return ErrInvalidInput
	}
	res, err := s.db.Exec(`UPDATE users SET quota_bytes = ? WHERE id = ?`, quota, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UsedBytes(userID string) (int64, error) {
	var used sql.NullInt64
	err := s.db.QueryRow(`SELECT SUM(size) FROM nodes WHERE owner_id = ? AND kind = 'file'`, userID).Scan(&used)
	return used.Int64, err
}

func usedBytesTx(tx *sql.Tx, userID string) (int64, error) {
	var used sql.NullInt64
	err := tx.QueryRow(`SELECT SUM(size) FROM nodes WHERE owner_id = ? AND kind = 'file'`, userID).Scan(&used)
	return used.Int64, err
}

func reservedBytesTx(tx *sql.Tx, userID string) (int64, error) {
	var reserved sql.NullInt64
	err := tx.QueryRow(`SELECT SUM(size) FROM uploads WHERE owner_id = ?`, userID).Scan(&reserved)
	return reserved.Int64, err
}
