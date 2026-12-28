package store

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

var ErrNotFound = errors.New("not found")
var ErrConflict = errors.New("conflict")

var ErrLastAdmin = errors.New("last active admin")

type Store struct {
	db      *sql.DB
	dataDir string
}

func NewID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b)
}

func Now() int64 { return time.Now().Unix() }

func Open(dataDir string) (*Store, error) {
	for _, sub := range []string{"", "blobs", "tmp"} {
		dir := filepath.Join(dataDir, sub)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
		if err := os.Chmod(dir, 0o700); err != nil {
			return nil, err
		}
	}
	dbPath := filepath.Join(dataDir, "drive.db")
	absDBPath, err := filepath.Abs(dbPath)
	if err != nil {
		return nil, err
	}

	if _, err := os.Stat(dbPath); err == nil {
		if err := os.Chmod(dbPath, 0o600); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	dsn := url.URL{
		Scheme: "file",
		Path:   absDBPath,
		RawQuery: url.Values{
			"_journal_mode": {"WAL"},
			"_busy_timeout": {"5000"},
			"_foreign_keys": {"on"},
			"_txlock":       {"immediate"},
		}.Encode(),
	}
	db, err := sql.Open("sqlite3", dsn.String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db, dataDir: dataDir}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Chmod(dbPath+suffix, 0o600); err != nil {
			if errors.Is(err, os.ErrNotExist) && suffix != "" {
				continue
			}
			db.Close()
			return nil, err
		}
	}
	return s, nil
}

func (s *Store) Close() error { return s.db.Close() }
func (s *Store) DB() *sql.DB  { return s.db }

func (s *Store) DataDir() string { return s.dataDir }

const schema = `
CREATE TABLE IF NOT EXISTS users (
  id TEXT PRIMARY KEY,
  username TEXT NOT NULL UNIQUE COLLATE NOCASE,
  display_name TEXT NOT NULL,
  password_hash TEXT NOT NULL,
  is_admin INTEGER NOT NULL DEFAULT 0,
  quota_bytes INTEGER NOT NULL DEFAULT 0,
  created_at INTEGER NOT NULL,
  disabled INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE IF NOT EXISTS blobs (
  id TEXT PRIMARY KEY,
  size INTEGER NOT NULL,
  sha256 TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS nodes (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL REFERENCES users(id),
  parent_id TEXT REFERENCES nodes(id),
  name TEXT NOT NULL,
  kind TEXT NOT NULL CHECK (kind IN ('file','folder')),
  blob_id TEXT REFERENCES blobs(id),
  size INTEGER NOT NULL DEFAULT 0,
  mime TEXT NOT NULL DEFAULT '',
  trashed_at INTEGER,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  allow_editor_share INTEGER NOT NULL DEFAULT 1,
  restrict_download INTEGER NOT NULL DEFAULT 0
);
CREATE UNIQUE INDEX IF NOT EXISTS nodes_active_name
  ON nodes(parent_id, name COLLATE NOCASE)
  WHERE trashed_at IS NULL AND parent_id IS NOT NULL;
CREATE INDEX IF NOT EXISTS nodes_parent ON nodes(parent_id, trashed_at);
CREATE INDEX IF NOT EXISTS nodes_owner ON nodes(owner_id, trashed_at);
CREATE TABLE IF NOT EXISTS shares (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  grantee_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  permission TEXT NOT NULL CHECK (permission IN ('viewer','commenter','editor')),
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  restrict_download INTEGER NOT NULL DEFAULT 0,
  UNIQUE(node_id, grantee_id)
);
CREATE INDEX IF NOT EXISTS shares_grantee ON shares(grantee_id);
CREATE INDEX IF NOT EXISTS shares_node ON shares(node_id);
CREATE TABLE IF NOT EXISTS sessions (
  token_hash TEXT PRIMARY KEY,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  csrf_token TEXT NOT NULL,
  expires_at INTEGER NOT NULL,
  created_at INTEGER NOT NULL,
  last_seen_at INTEGER NOT NULL DEFAULT 0,
  idle_seconds INTEGER NOT NULL DEFAULT 604800,
  remember INTEGER NOT NULL DEFAULT 1,
  mfa_pending INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX IF NOT EXISTS sessions_user ON sessions(user_id);
CREATE INDEX IF NOT EXISTS sessions_expires ON sessions(expires_at);
CREATE TABLE IF NOT EXISTS uploads (
  id TEXT PRIMARY KEY,
  owner_id TEXT NOT NULL,
  size INTEGER NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS public_links (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  token_hash TEXT NOT NULL UNIQUE,
  label TEXT NOT NULL DEFAULT '',
  permission TEXT NOT NULL CHECK (permission IN ('viewer','commenter','editor')),
  restrict_download INTEGER NOT NULL DEFAULT 0,
  expires_at INTEGER,
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS public_links_node ON public_links(node_id);
CREATE TABLE IF NOT EXISTS comments (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  author_id TEXT REFERENCES users(id) ON DELETE SET NULL,
  author_name TEXT NOT NULL,
  body TEXT NOT NULL,
  created_at INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS comments_node ON comments(node_id, created_at);
CREATE TABLE IF NOT EXISTS groups (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL COLLATE NOCASE UNIQUE,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS group_members (
  group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  PRIMARY KEY (group_id, user_id)
);
CREATE INDEX IF NOT EXISTS group_members_user ON group_members(user_id);
CREATE TABLE IF NOT EXISTS group_shares (
  id TEXT PRIMARY KEY,
  node_id TEXT NOT NULL REFERENCES nodes(id) ON DELETE CASCADE,
  group_id TEXT NOT NULL REFERENCES groups(id) ON DELETE CASCADE,
  permission TEXT NOT NULL CHECK (permission IN ('viewer','commenter','editor')),
  created_by TEXT NOT NULL,
  created_at INTEGER NOT NULL,
  restrict_download INTEGER NOT NULL DEFAULT 0,
  UNIQUE(node_id, group_id)
);
CREATE INDEX IF NOT EXISTS group_shares_group ON group_shares(group_id);
CREATE INDEX IF NOT EXISTS group_shares_node ON group_shares(node_id);
CREATE TABLE IF NOT EXISTS app_settings (
  key TEXT PRIMARY KEY,
  value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS user_totp (
  user_id TEXT PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
  secret_enc BLOB,
  pending_secret_enc BLOB,
  pending_expires_at INTEGER,
  enabled_at INTEGER,
  last_step INTEGER NOT NULL DEFAULT -1
);
CREATE TABLE IF NOT EXISTS totp_backup_codes (
  user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
  code_hash TEXT NOT NULL,
  used_at INTEGER,
  PRIMARY KEY (user_id, code_hash)
);
CREATE TABLE IF NOT EXISTS mounts (
  id TEXT PRIMARY KEY,
  name TEXT NOT NULL COLLATE NOCASE UNIQUE,
  root_path TEXT NOT NULL,
  read_only INTEGER NOT NULL DEFAULT 1,
  created_at INTEGER NOT NULL
);
CREATE TABLE IF NOT EXISTS mount_access (
  mount_id TEXT NOT NULL REFERENCES mounts(id) ON DELETE CASCADE,
  subject_type TEXT NOT NULL CHECK (subject_type IN ('user','group')),
  subject_id TEXT NOT NULL,
  access TEXT NOT NULL CHECK (access IN ('read','write')),
  PRIMARY KEY (mount_id, subject_type, subject_id)
);
CREATE INDEX IF NOT EXISTS mount_access_subject ON mount_access(subject_type, subject_id);
`

func (s *Store) Tx(fn func(tx *sql.Tx) error) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}
