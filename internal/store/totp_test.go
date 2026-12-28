package store_test

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"dgxodrive/internal/auth"
	"dgxodrive/internal/store"
)

func TestTOTPEnrollmentLifecycle(t *testing.T) {
	st, dir := openTestStore(t)
	user := makeUser(t, st, "andi")

	if enabled, err := st.TOTPEnabled(user.ID); err != nil || enabled {
		t.Fatalf("initial TOTPEnabled = %v err=%v", enabled, err)
	}
	secret, err := st.BeginTOTPEnrollment(user.ID)
	if err != nil {
		t.Fatal(err)
	}
	if secret == "" {
		t.Fatal("empty pending secret")
	}

	info, err := os.Stat(filepath.Join(dir, "totp.key"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("totp.key mode = %o, want 600", info.Mode().Perm())
	}

	live := map[string]bool{}
	for _, offset := range []time.Duration{-30, 0, 30} {
		c, err := auth.TOTPCode(secret, time.Now().Add(offset*time.Second))
		if err != nil {
			t.Fatal(err)
		}
		live[c] = true
	}
	wrong := "000000"
	for live[wrong] {
		wrong = "1" + wrong[1:]
	}
	if _, err := st.ConfirmTOTP(user.ID, wrong); err == nil {
		t.Fatal("wrong code confirmed enrollment")
	}
	code, err := auth.TOTPCode(secret, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	backup, err := st.ConfirmTOTP(user.ID, code)
	if err != nil {
		t.Fatal(err)
	}
	if len(backup) != auth.BackupCodeCount {
		t.Fatalf("backup codes = %d, want %d", len(backup), auth.BackupCodeCount)
	}
	if enabled, _ := st.TOTPEnabled(user.ID); !enabled {
		t.Fatal("TOTP not enabled after confirm")
	}

	if ok, err := st.VerifyTOTP(user.ID, code); err != nil || ok {
		t.Fatalf("replay verify = %v err=%v, want rejected", ok, err)
	}

	var enc []byte
	if err := st.DB().QueryRow(`SELECT secret_enc FROM user_totp WHERE user_id = ?`,
		user.ID).Scan(&enc); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(enc), secret) {
		t.Fatal("secret stored in plaintext")
	}

	if _, err := st.BeginTOTPEnrollment(user.ID); !errors.Is(err, store.ErrConflict) {
		t.Fatalf("re-enroll err = %v, want ErrConflict", err)
	}

	if ok, err := st.VerifyTOTP(user.ID,
		strings.ToUpper(strings.ReplaceAll(backup[0], "-", ""))); err != nil || !ok {
		t.Fatalf("backup verify = %v err=%v", ok, err)
	}
	if ok, _ := st.VerifyTOTP(user.ID, backup[0]); ok {
		t.Fatal("backup code reused")
	}
	if n, err := st.BackupCodesRemaining(user.ID); err != nil ||
		n != auth.BackupCodeCount-1 {
		t.Fatalf("remaining = %d err=%v", n, err)
	}

	if err := st.DisableTOTP(user.ID); err != nil {
		t.Fatal(err)
	}
	if enabled, _ := st.TOTPEnabled(user.ID); enabled {
		t.Fatal("still enabled after disable")
	}
	if ok, _ := st.VerifyTOTP(user.ID, backup[1]); ok {
		t.Fatal("backup code verified after disable")
	}
	if err := st.DisableTOTP(user.ID); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("second disable err = %v, want ErrNotFound", err)
	}
	if err := st.ResetTOTP(user.ID); err != nil {
		t.Fatalf("idempotent reset: %v", err)
	}

	if _, err := st.BeginTOTPEnrollment(user.ID); err != nil {
		t.Fatal(err)
	}
}
