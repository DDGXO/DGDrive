package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

const (
	MinPasswordBytes = 8
	MaxPasswordBytes = 72
)

func ValidPassword(password string) bool {
	return len(password) >= MinPasswordBytes && len(password) <= MaxPasswordBytes
}

func HashPassword(password string) (string, error) {
	if len(password) > MaxPasswordBytes {
		return "", errors.New("password too long")
	}
	b, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	return string(b), err
}

func CheckPassword(hash, password string) bool {
	if len(password) > MaxPasswordBytes {
		return false
	}
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

var (
	dummyOnce sync.Once
	dummyHash []byte
)

func CheckPasswordDummy(password string) {
	dummyOnce.Do(func() {
		dummyHash, _ = bcrypt.GenerateFromPassword([]byte("dgxo-drive-dummy-password"), 12)
	})
	if len(password) > MaxPasswordBytes {
		password = password[:MaxPasswordBytes]
	}
	_ = bcrypt.CompareHashAndPassword(dummyHash, []byte(password))
}

func NewToken() string {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		panic(err)
	}
	return base64.RawURLEncoding.EncodeToString(b)
}

func TokenHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

func EqualToken(a, b string) bool {
	ha := sha256.Sum256([]byte(a))
	hb := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(ha[:], hb[:]) == 1
}

func EqualTokenHash(rawToken, storedHash string) bool {
	if rawToken == "" || storedHash == "" {
		return false
	}
	return subtle.ConstantTimeCompare([]byte(TokenHash(rawToken)), []byte(storedHash)) == 1
}

type RateResult struct {
	Allowed    bool
	Limit      int
	Remaining  int
	RetryAfter time.Duration
	ResetAt    time.Time
}

type bucket struct {
	count   int
	resetAt time.Time
}

type Limiter struct {
	mu        sync.Mutex
	buckets   map[string]*bucket
	maxKeys   int
	lastPurge time.Time
}

func NewLimiter() *Limiter {
	return &Limiter{buckets: map[string]*bucket{}, maxKeys: 20000}
}

func (l *Limiter) Allow(key string, limit int, window time.Duration) RateResult {
	now := time.Now()
	if limit <= 0 || window <= 0 {
		return RateResult{Allowed: false, Limit: limit, RetryAfter: window, ResetAt: now.Add(window)}
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if now.Sub(l.lastPurge) > time.Minute {
		l.purgeLocked(now)
		l.lastPurge = now
	}
	b, ok := l.buckets[key]
	if !ok || !now.Before(b.resetAt) {
		if !ok && len(l.buckets) >= l.maxKeys {
			l.purgeLocked(now)
			if len(l.buckets) >= l.maxKeys {
				l.evictEarliestLocked()
			}
		}
		b = &bucket{resetAt: now.Add(window)}
		l.buckets[key] = b
	}
	if b.count >= limit {
		return RateResult{
			Allowed: false, Limit: limit, Remaining: 0,
			RetryAfter: time.Until(b.resetAt), ResetAt: b.resetAt,
		}
	}
	b.count++
	return RateResult{
		Allowed: true, Limit: limit, Remaining: limit - b.count, ResetAt: b.resetAt,
	}
}

func (l *Limiter) purgeLocked(now time.Time) {
	for key, b := range l.buckets {
		if !now.Before(b.resetAt) {
			delete(l.buckets, key)
		}
	}
}

func (l *Limiter) evictEarliestLocked() {
	var victim string
	var earliest time.Time
	for key, b := range l.buckets {
		if victim == "" || b.resetAt.Before(earliest) {
			victim, earliest = key, b.resetAt
		}
	}
	delete(l.buckets, victim)
}

func (l *Limiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.buckets, key)
}

func ValidUsername(u string) bool {
	if len(u) < 3 || len(u) > 32 {
		return false
	}
	for i, r := range u {
		ok := (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') ||
			(r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-'
		if !ok {
			return false
		}
		if i == 0 && (r == '.' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}

func ValidDisplayName(name string) bool {
	if !utf8.ValidString(name) {
		return false
	}
	name = strings.TrimSpace(name)
	if n := utf8.RuneCountInString(name); n < 1 || n > 80 {
		return false
	}
	for _, r := range name {
		if unicode.IsControl(r) {
			return false
		}
		switch {
		case r >= 0x202A && r <= 0x202E:
		case r >= 0x2066 && r <= 0x2069:
		case r == 0x200E || r == 0x200F || r == 0x061C:
		case r == 0xFEFF:
		default:
			continue
		}
		return false
	}
	return true
}

func ValidNodeName(name string) bool {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || len(name) > 255 {
		return false
	}
	return !strings.ContainsAny(name, "/\\\x00")
}
