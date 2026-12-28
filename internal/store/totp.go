package store

import (
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"database/sql"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"dgxodrive/internal/auth"
)

const totpPendingTTLSeconds = 600

func (s *Store) totpKey() ([]byte, error) {
	if s.dataDir == "" {
		return nil, errors.New("store has no data directory")
	}
	path := filepath.Join(s.dataDir, "totp.key")
	key, err := os.ReadFile(path)
	if err == nil {
		if len(key) != 32 {
			return nil, errors.New("totp.key has wrong length")
		}
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, err
		}
		return key, nil
	}
	if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	key = make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {

		return s.totpKey()
	}
	if err != nil {
		return nil, err
	}
	if _, err := f.Write(key); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return key, nil
}

func (s *Store) encryptSecret(plain string) ([]byte, error) {
	key, err := s.totpKey()
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := io.ReadFull(rand.Reader, nonce); err != nil {
		return nil, err
	}
	return gcm.Seal(nonce, nonce, []byte(plain), nil), nil
}

func (s *Store) decryptSecret(enc []byte) (string, error) {
	key, err := s.totpKey()
	if err != nil {
		return "", err
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return "", err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return "", err
	}
	if len(enc) < gcm.NonceSize() {
		return "", errors.New("totp secret ciphertext too short")
	}
	plain, err := gcm.Open(nil, enc[:gcm.NonceSize()], enc[gcm.NonceSize():], nil)
	if err != nil {
		return "", err
	}
	return string(plain), nil
}

type totpRow struct {
	secretEnc  []byte
	pendingEnc []byte
	pendingExp sql.NullInt64
	enabledAt  sql.NullInt64
	lastStep   int64
}

func totpRowTx(tx *sql.Tx, userID string) (*totpRow, error) {
	var r totpRow
	err := tx.QueryRow(`SELECT secret_enc, pending_secret_enc,
		pending_expires_at, enabled_at, last_step
		FROM user_totp WHERE user_id = ?`, userID).
		Scan(&r.secretEnc, &r.pendingEnc, &r.pendingExp, &r.enabledAt, &r.lastStep)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) TOTPEnabled(userID string) (bool, error) {
	var enabled sql.NullInt64
	err := s.db.QueryRow(`SELECT enabled_at FROM user_totp WHERE user_id = ?`,
		userID).Scan(&enabled)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return enabled.Valid, nil
}

func (s *Store) BeginTOTPEnrollment(userID string) (string, error) {
	secret, err := auth.GenerateTOTPSecret()
	if err != nil {
		return "", err
	}
	enc, err := s.encryptSecret(secret)
	if err != nil {
		return "", err
	}
	err = s.Tx(func(tx *sql.Tx) error {
		var exists int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM users WHERE id = ?`,
			userID).Scan(&exists); err != nil {
			return err
		}
		if exists == 0 {
			return ErrNotFound
		}
		row, err := totpRowTx(tx, userID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return err
		}
		if row != nil && row.enabledAt.Valid {
			return ErrConflict
		}
		_, err = tx.Exec(`INSERT INTO user_totp
			(user_id, pending_secret_enc, pending_expires_at, last_step)
			VALUES (?,?,?,-1)
			ON CONFLICT(user_id) DO UPDATE SET
			  pending_secret_enc = excluded.pending_secret_enc,
			  pending_expires_at = excluded.pending_expires_at`,
			userID, enc, Now()+totpPendingTTLSeconds)
		return err
	})
	if err != nil {
		return "", err
	}
	return secret, nil
}

func (s *Store) ConfirmTOTP(userID, code string) ([]string, error) {
	var backup []string
	err := s.Tx(func(tx *sql.Tx) error {
		row, err := totpRowTx(tx, userID)
		if err != nil {
			return err
		}
		if row.enabledAt.Valid || len(row.pendingEnc) == 0 {
			return ErrConflict
		}
		if !row.pendingExp.Valid || row.pendingExp.Int64 <= Now() {
			return ErrInvalidInput
		}
		secret, err := s.decryptSecret(row.pendingEnc)
		if err != nil {
			return err
		}
		step, ok := auth.VerifyTOTP(secret, code, time.Now(), -1)
		if !ok {
			return ErrInvalidInput
		}
		codes, err := auth.GenerateBackupCodes()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`UPDATE user_totp SET
			secret_enc = pending_secret_enc, pending_secret_enc = NULL,
			pending_expires_at = NULL, enabled_at = ?, last_step = ?
			WHERE user_id = ?`, Now(), step, userID); err != nil {
			return err
		}
		if _, err := tx.Exec(`DELETE FROM totp_backup_codes WHERE user_id = ?`,
			userID); err != nil {
			return err
		}
		for _, c := range codes {
			if _, err := tx.Exec(`INSERT INTO totp_backup_codes
				(user_id, code_hash) VALUES (?,?)`,
				userID, auth.HashBackupCode(c)); err != nil {
				return err
			}
		}
		backup = codes
		return nil
	})
	if err != nil {
		return nil, err
	}
	return backup, nil
}

func (s *Store) VerifyTOTP(userID, code string) (bool, error) {
	code = strings.TrimSpace(code)
	verified := false
	err := s.Tx(func(tx *sql.Tx) error {
		row, err := totpRowTx(tx, userID)
		if errors.Is(err, ErrNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		if !row.enabledAt.Valid || len(row.secretEnc) == 0 {
			return nil
		}
		secret, err := s.decryptSecret(row.secretEnc)
		if err != nil {
			return err
		}
		if step, ok := auth.VerifyTOTP(secret, code, time.Now(), row.lastStep); ok {
			res, err := tx.Exec(`UPDATE user_totp SET last_step = ?
				WHERE user_id = ? AND last_step < ?`, step, userID, step)
			if err != nil {
				return err
			}
			if n, err := res.RowsAffected(); err == nil && n == 1 {
				verified = true
			}
			return nil
		}
		res, err := tx.Exec(`UPDATE totp_backup_codes SET used_at = ?
			WHERE user_id = ? AND code_hash = ? AND used_at IS NULL`,
			Now(), userID, auth.HashBackupCode(code))
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil && n == 1 {
			verified = true
		}
		return nil
	})
	return verified, err
}

func (s *Store) BackupCodesRemaining(userID string) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM totp_backup_codes
		WHERE user_id = ? AND used_at IS NULL`, userID).Scan(&n)
	return n, err
}

func (s *Store) DisableTOTP(userID string) error {
	return s.Tx(func(tx *sql.Tx) error {
		if _, err := tx.Exec(`DELETE FROM totp_backup_codes WHERE user_id = ?`,
			userID); err != nil {
			return err
		}
		res, err := tx.Exec(`DELETE FROM user_totp WHERE user_id = ?`, userID)
		if err != nil {
			return err
		}
		if n, err := res.RowsAffected(); err == nil && n == 0 {
			return ErrNotFound
		}
		return nil
	})
}

func (s *Store) ResetTOTP(userID string) error {
	err := s.DisableTOTP(userID)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}
