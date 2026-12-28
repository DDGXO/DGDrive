package store

import (
	"database/sql"
	"strconv"
)

type Policy struct {
	MinPasswordLength int   `json:"minPasswordLength"`
	AllowPublicLinks  bool  `json:"allowPublicLinks"`
	MaxLinkExpiryDays int   `json:"maxLinkExpiryDays"`
	RequireTOTP       bool  `json:"requireTotp"`
	DefaultQuotaBytes int64 `json:"defaultQuotaBytes"`
}

const DefaultQuotaBytes int64 = 15 << 30

var defaultPolicySettings = map[string]string{
	"min_password_length":  "8",
	"allow_public_links":   "1",
	"max_link_expiry_days": "0",
	"require_totp":         "0",
	"default_quota_bytes":  strconv.FormatInt(DefaultQuotaBytes, 10),
}

func defaultPolicy() Policy {
	return Policy{
		MinPasswordLength: 8,
		AllowPublicLinks:  true,
		MaxLinkExpiryDays: 0,
		RequireTOTP:       false,
		DefaultQuotaBytes: DefaultQuotaBytes,
	}
}

func ValidatePolicy(p Policy) error {
	if p.MinPasswordLength < 8 || p.MinPasswordLength > 72 {
		return ErrInvalidInput
	}
	if p.MaxLinkExpiryDays < 0 || p.MaxLinkExpiryDays > 3650 {
		return ErrInvalidInput
	}
	if p.DefaultQuotaBytes < 0 {
		return ErrInvalidInput
	}
	return nil
}

func (s *Store) GetPolicy() (Policy, error) {
	p := defaultPolicy()
	rows, err := s.db.Query(`SELECT key, value FROM app_settings`)
	if err != nil {
		return p, err
	}
	defer rows.Close()
	for rows.Next() {
		var key, value string
		if err := rows.Scan(&key, &value); err != nil {
			return p, err
		}
		switch key {
		case "min_password_length":
			if n, err := strconv.Atoi(value); err == nil && n >= 8 && n <= 72 {
				p.MinPasswordLength = n
			}
		case "allow_public_links":
			p.AllowPublicLinks = value == "1"
		case "max_link_expiry_days":
			if n, err := strconv.Atoi(value); err == nil && n >= 0 && n <= 3650 {
				p.MaxLinkExpiryDays = n
			}
		case "require_totp":
			p.RequireTOTP = value == "1"
		case "default_quota_bytes":
			if n, err := strconv.ParseInt(value, 10, 64); err == nil && n >= 0 {
				p.DefaultQuotaBytes = n
			}
		}
	}
	return p, rows.Err()
}

func boolSetting(b bool) string {
	if b {
		return "1"
	}
	return "0"
}

func (s *Store) SetPolicy(p Policy) error {
	if err := ValidatePolicy(p); err != nil {
		return err
	}
	values := map[string]string{
		"min_password_length":  strconv.Itoa(p.MinPasswordLength),
		"allow_public_links":   boolSetting(p.AllowPublicLinks),
		"max_link_expiry_days": strconv.Itoa(p.MaxLinkExpiryDays),
		"require_totp":         boolSetting(p.RequireTOTP),
		"default_quota_bytes":  strconv.FormatInt(p.DefaultQuotaBytes, 10),
	}
	return s.Tx(func(tx *sql.Tx) error {
		for key, value := range values {
			if _, err := tx.Exec(`INSERT INTO app_settings (key, value) VALUES (?,?)
				ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
				key, value); err != nil {
				return err
			}
		}
		return nil
	})
}
