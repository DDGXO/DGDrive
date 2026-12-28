package store

import (
	"database/sql"
	"errors"
	"strings"
)

func (s *Store) migrate() error {
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}

	if _, err := s.addColumnIfMissing("users", "disabled", "INTEGER NOT NULL DEFAULT 0"); err != nil {
		return err
	}
	added, err := s.addColumnIfMissing("sessions", "last_seen_at", "INTEGER NOT NULL DEFAULT 0")
	if err != nil {
		return err
	}
	if added {
		if _, err := s.db.Exec(`DELETE FROM sessions`); err != nil {
			return err
		}
	}

	for _, col := range []struct{ table, name, decl string }{
		{"nodes", "allow_editor_share", "INTEGER NOT NULL DEFAULT 1"},
		{"nodes", "restrict_download", "INTEGER NOT NULL DEFAULT 0"},
		{"shares", "restrict_download", "INTEGER NOT NULL DEFAULT 0"},
		{"sessions", "idle_seconds", "INTEGER NOT NULL DEFAULT 604800"},
		{"sessions", "remember", "INTEGER NOT NULL DEFAULT 1"},
		{"sessions", "mfa_pending", "INTEGER NOT NULL DEFAULT 0"},
	} {
		if _, err := s.addColumnIfMissing(col.table, col.name, col.decl); err != nil {
			return err
		}
	}

	for key, value := range defaultPolicySettings {
		if _, err := s.db.Exec(`INSERT OR IGNORE INTO app_settings (key, value) VALUES (?, ?)`,
			key, value); err != nil {
			return err
		}
	}
	if err := s.rebuildLegacyShares(); err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE sessions SET last_seen_at = created_at WHERE last_seen_at = 0`); err != nil {
		return err
	}
	if _, err := s.db.Exec(`UPDATE sessions SET idle_seconds = ?
		WHERE idle_seconds IS NULL OR idle_seconds <= 0`, SessionIdleSeconds); err != nil {
		return err
	}
	for _, stmt := range []string{
		`CREATE INDEX IF NOT EXISTS sessions_last_seen ON sessions(last_seen_at)`,
		`CREATE INDEX IF NOT EXISTS shares_node ON shares(node_id)`,
		`CREATE INDEX IF NOT EXISTS public_links_node ON public_links(node_id)`,
		`CREATE INDEX IF NOT EXISTS comments_node ON comments(node_id, created_at)`,
	} {
		if _, err := s.db.Exec(stmt); err != nil {
			return err
		}
	}
	return nil
}

func (s *Store) rebuildLegacyShares() error {
	var tableSQL sql.NullString
	err := s.db.QueryRow(`SELECT sql FROM sqlite_master
		WHERE type = 'table' AND name = 'shares'`).Scan(&tableSQL)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !strings.Contains(tableSQL.String, "'read'") {
		return nil
	}

	if _, err := s.db.Exec(`PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer s.db.Exec(`PRAGMA foreign_keys = ON`)
	err = s.Tx(func(tx *sql.Tx) error {
		stmts := []string{
			`DROP TABLE IF EXISTS shares_new`,
			`CREATE TABLE shares_new (
			  id TEXT PRIMARY KEY,
			  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
			  grantee_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
			  permission TEXT NOT NULL CHECK (permission IN ('viewer','commenter','editor')),
			  created_by TEXT NOT NULL,
			  created_at INTEGER NOT NULL,
			  restrict_download INTEGER NOT NULL DEFAULT 0,
			  UNIQUE(node_id, grantee_id)
			)`,
			`INSERT INTO shares_new
			   (id, node_id, grantee_id, permission, created_by, created_at, restrict_download)
			 SELECT id, node_id, grantee_id,
			   CASE permission WHEN 'read' THEN 'viewer'
			                   WHEN 'write' THEN 'editor'
			                   ELSE permission END,
			   created_by, created_at, restrict_download
			 FROM shares`,
			`DROP TABLE shares`,
			`ALTER TABLE shares_new RENAME TO shares`,
			`CREATE INDEX shares_grantee ON shares(grantee_id)`,
			`CREATE INDEX shares_node ON shares(node_id)`,
		}
		for _, stmt := range stmts {
			if _, err := tx.Exec(stmt); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	rows, err := s.db.Query(`PRAGMA foreign_key_check`)
	if err != nil {
		return err
	}
	defer rows.Close()
	if rows.Next() {
		return errors.New("foreign key check failed after shares migration")
	}
	return rows.Err()
}

func (s *Store) addColumnIfMissing(table, column, decl string) (bool, error) {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	found := false
	for rows.Next() {
		var cid int
		var name, typ string
		var notNull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &typ, &notNull, &dflt, &pk); err != nil {
			rows.Close()
			return false, err
		}
		if name == column {
			found = true
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if found {
		return false, nil
	}
	_, err = s.db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + column + ` ` + decl)
	return err == nil, err
}
