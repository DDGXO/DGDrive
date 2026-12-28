package store

import (
	"database/sql"
	"errors"
	"strings"
)

const (
	SessionIdleSeconds      = 7 * 24 * 3600
	SessionTTLSeconds       = 30 * 24 * 3600
	ShortSessionIdleSeconds = 24 * 3600
	ShortSessionTTLSeconds  = 7 * 24 * 3600
	MaxSessionsPerUser      = 10
)

type Session struct {
	TokenHash   string
	UserID      string
	CSRFHash    string
	ExpiresAt   int64
	CreatedAt   int64
	LastSeenAt  int64
	IdleSeconds int64
	Remember    bool
	MFAPending  bool
}

func (s *Store) CreateSession(tokenHash, userID, csrfHash string, expiresAt int64) error {
	return s.CreateSessionWithPolicy(tokenHash, userID, csrfHash, expiresAt,
		SessionIdleSeconds, true)
}

func (s *Store) CreateSessionWithPolicy(tokenHash, userID, csrfHash string,
	expiresAt, idleSeconds int64, remember bool) error {
	return s.createSession(tokenHash, userID, csrfHash, expiresAt, idleSeconds, remember, false)
}

func (s *Store) CreateMFAPendingSession(tokenHash, userID, csrfHash string,
	expiresAt, idleSeconds int64, remember bool) error {
	return s.createSession(tokenHash, userID, csrfHash, expiresAt, idleSeconds, remember, true)
}

func (s *Store) createSession(tokenHash, userID, csrfHash string,
	expiresAt, idleSeconds int64, remember, mfaPending bool) error {
	if idleSeconds <= 0 {
		idleSeconds = SessionIdleSeconds
	}
	rememberInt := 0
	if remember {
		rememberInt = 1
	}
	now := Now()
	return s.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ?
			AND (expires_at <= ? OR last_seen_at + idle_seconds < ?)`,
			userID, now, now); err != nil {
			return err
		}
		mfaInt := 0
		if mfaPending {
			mfaInt = 1
		}
		if _, err := tx.Exec(`INSERT INTO sessions
			(token_hash, user_id, csrf_token, expires_at, created_at, last_seen_at,
			 idle_seconds, remember, mfa_pending)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			tokenHash, userID, csrfHash, expiresAt, now, now,
			idleSeconds, rememberInt, mfaInt); err != nil {
			return err
		}
		_, err := tx.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash NOT IN
			(SELECT token_hash FROM sessions WHERE user_id = ?
			 ORDER BY created_at DESC, rowid DESC LIMIT ?)`,
			userID, userID, MaxSessionsPerUser)
		return err
	})
}

func (s *Store) SessionByHash(tokenHash string) (*Session, error) {
	var sess Session
	sess.TokenHash = tokenHash
	var remember, mfaPending int
	err := s.db.QueryRow(`SELECT user_id, csrf_token, expires_at, created_at, last_seen_at,
		idle_seconds, remember, mfa_pending
		FROM sessions WHERE token_hash = ?`, tokenHash).
		Scan(&sess.UserID, &sess.CSRFHash, &sess.ExpiresAt, &sess.CreatedAt, &sess.LastSeenAt,
			&sess.IdleSeconds, &remember, &mfaPending)
	sess.Remember = remember != 0
	sess.MFAPending = mfaPending != 0
	if sess.IdleSeconds <= 0 {
		sess.IdleSeconds = SessionIdleSeconds
	}
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s *Store) TouchSession(tokenHash string, now int64) error {
	_, err := s.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, now, tokenHash)
	return err
}

func (s *Store) DeleteSession(tokenHash string) error {
	_, err := s.db.Exec(`DELETE FROM sessions WHERE token_hash = ?`, tokenHash)
	return err
}

func (s *Store) DeleteUserSessions(userID string) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) DeleteUserSessionsExcept(userID, keepTokenHash string) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE user_id = ? AND token_hash != ?`,
		userID, keepTokenHash)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) PurgeExpiredSessions() error {
	now := Now()
	_, err := s.db.Exec(`DELETE FROM sessions
		WHERE expires_at <= ? OR last_seen_at + idle_seconds < ?`, now, now)
	return err
}

func (s *Store) UserDisabled(userID string) (bool, error) {
	var disabled int
	err := s.db.QueryRow(`SELECT disabled FROM users WHERE id = ?`, userID).Scan(&disabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, ErrNotFound
	}
	return disabled != 0, err
}

func (s *Store) SetUserDisabled(userID string, disabled bool) error {
	return s.Tx(func(tx *sql.Tx) error {
		if disabled {
			var isAdmin, alreadyDisabled int
			err := tx.QueryRow(`SELECT is_admin, disabled FROM users WHERE id = ?`,
				userID).Scan(&isAdmin, &alreadyDisabled)
			if errors.Is(err, sql.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return err
			}
			if isAdmin != 0 && alreadyDisabled == 0 {
				var activeAdmins int
				if err := tx.QueryRow(`SELECT COUNT(*) FROM users
					WHERE is_admin != 0 AND disabled = 0`).Scan(&activeAdmins); err != nil {
					return err
				}
				if activeAdmins <= 1 {
					return ErrLastAdmin
				}
			}
		}
		flag := 0
		if disabled {
			flag = 1
		}
		res, err := tx.Exec(`UPDATE users SET disabled = ? WHERE id = ?`, flag, userID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err != nil {
			return err
		} else if n == 0 {
			return ErrNotFound
		}
		if disabled {
			_, err = tx.Exec(`DELETE FROM sessions WHERE user_id = ?`, userID)
		}
		return err
	})
}

func (s *Store) SetUserPassword(userID, passwordHash string) error {
	res, err := s.db.Exec(`UPDATE users SET password_hash = ? WHERE id = ?`, passwordHash, userID)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil {
		return err
	} else if n == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateFirstAdmin(username, displayName, passwordHash string, quota int64) (*User, error) {
	u := &User{
		ID: NewID(), Username: strings.TrimSpace(username),
		DisplayName: strings.TrimSpace(displayName), PasswordHash: passwordHash,
		IsAdmin: true, QuotaBytes: quota, CreatedAt: Now(),
	}
	if u.DisplayName == "" {
		u.DisplayName = u.Username
	}
	err := s.Tx(func(tx *sql.Tx) error {
		var count int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users`).Scan(&count); err != nil {
			return err
		}
		if count > 0 {
			return ErrConflict
		}
		if _, err := tx.Exec(`INSERT INTO users (`+userCols+`) VALUES (?,?,?,?,?,?,?)`,
			u.ID, u.Username, u.DisplayName, u.PasswordHash, 1, u.QuotaBytes, u.CreatedAt); err != nil {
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

func (s *Store) ClearSessionMFAPending(tokenHash string) (bool, error) {
	res, err := s.db.Exec(`UPDATE sessions SET mfa_pending = 0
		WHERE token_hash = ? AND mfa_pending = 1 AND expires_at > ?`, tokenHash, Now())
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
