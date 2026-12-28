package auth

import (
	"strings"
	"testing"
	"time"
)

func TestTOTPRFCVectors(t *testing.T) {
	secret := "GEZDGNBVGY3TQOJQGEZDGNBVGY3TQOJQ"
	vectors := []struct {
		unix int64
		code string
	}{
		{59, "287082"},
		{1111111109, "081804"},
		{1111111111, "050471"},
		{1234567890, "005924"},
		{2000000000, "279037"},
		{20000000000, "353130"},
	}
	for _, v := range vectors {
		got, err := TOTPCode(secret, time.Unix(v.unix, 0))
		if err != nil {
			t.Fatal(err)
		}
		if got != v.code {
			t.Errorf("TOTPCode(t=%d) = %s, want %s", v.unix, got, v.code)
		}
	}
}

func TestVerifyTOTPWindowAndReplay(t *testing.T) {
	secret, err := GenerateTOTPSecret()
	if err != nil {
		t.Fatal(err)
	}
	if len(secret) != 32 {
		t.Fatalf("secret length = %d, want 32 base32 chars", len(secret))
	}
	now := time.Unix(1_700_000_100, 0)
	code, err := TOTPCode(secret, now)
	if err != nil {
		t.Fatal(err)
	}
	step, ok := VerifyTOTP(secret, code, now, -1)
	if !ok || step != TOTPStep(now) {
		t.Fatalf("verify = step %d ok %v", step, ok)
	}

	if _, ok := VerifyTOTP(secret, code, now, step); ok {
		t.Fatal("replay accepted")
	}
	if _, ok := VerifyTOTP(secret, code, now.Add(30*time.Second), step); ok {
		t.Fatal("replay in next step accepted")
	}

	next, err := TOTPCode(secret, now.Add(30*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := VerifyTOTP(secret, next, now, step); !ok {
		t.Fatal("next-step code rejected inside window")
	}

	far, err := TOTPCode(secret, now.Add(90*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if far != code && far != next {
		if _, ok := VerifyTOTP(secret, far, now, -1); ok {
			t.Fatal("code two steps out accepted")
		}
	}

	for _, bad := range []string{"", "12345", "1234567", "abcdef", "12 34"} {
		if _, ok := VerifyTOTP(secret, bad, now, -1); ok {
			t.Fatalf("malformed code %q accepted", bad)
		}
	}
}

func TestOTPAuthURLAndBackupCodes(t *testing.T) {
	url := OTPAuthURL("DGXO Drive", "andi@example", "ABC234")
	for _, want := range []string{"otpauth://totp/", "secret=ABC234",
		"issuer=DGXO+Drive", "algorithm=SHA1", "digits=6", "period=30"} {
		if !strings.Contains(url, want) {
			t.Errorf("OTPAuthURL %q missing %q", url, want)
		}
	}
	codes, err := GenerateBackupCodes()
	if err != nil {
		t.Fatal(err)
	}
	if len(codes) != BackupCodeCount {
		t.Fatalf("backup codes = %d, want %d", len(codes), BackupCodeCount)
	}
	seen := map[string]bool{}
	for _, c := range codes {
		if seen[c] {
			t.Fatalf("duplicate backup code %q", c)
		}
		seen[c] = true
		if len(c) != 9 || c[4] != '-' {
			t.Fatalf("backup code %q not in xxxx-xxxx form", c)
		}

		if HashBackupCode(c) != HashBackupCode(strings.ToUpper(
			strings.ReplaceAll(c, "-", ""))) {
			t.Fatalf("hash not normalization-insensitive for %q", c)
		}
	}
}
