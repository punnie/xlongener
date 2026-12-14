// Package longener turns URLs into very long URLs.
package longener

import (
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
)

// KeyLength is the length of every longened key: one character per bit of a
// SHA-256 digest.
const KeyLength = sha256.Size * 8

// MaxURLLength is the longest URL that will be accepted.
const MaxURLLength = 8192

// ErrInvalidURL is returned for input that is not an acceptable http(s) URL.
var ErrInvalidURL = errors.New("invalid URL")

// Store is the persistence the Service needs.
type Store interface {
	Get(key string) (string, bool)
	Put(key, value string) error
}

// Service longens URLs and resolves longened keys.
type Service struct {
	store Store
}

// New returns a Service backed by store.
func New(store Store) *Service {
	return &Service{store: store}
}

// Longen validates raw, stores it, and returns its key. The key is a pure
// function of the normalised URL, so longening the same URL twice yields the
// same key.
func (s *Service) Longen(raw string) (string, error) {
	u, err := Normalize(raw)
	if err != nil {
		return "", err
	}
	key := Transform(u)
	if err := s.store.Put(key, u); err != nil {
		return "", fmt.Errorf("storing URL: %w", err)
	}
	return key, nil
}

// Resolve returns the URL stored under key.
func (s *Service) Resolve(key string) (string, bool) {
	if !IsKey(key) {
		return "", false
	}
	return s.store.Get(key)
}

// Normalize trims raw, defaults it to http:// when it has no scheme, and
// checks that it is a well-formed http or https URL with a host.
func Normalize(raw string) (string, error) {
	s := strings.TrimSpace(raw)
	if s == "" {
		return "", fmt.Errorf("%w: empty", ErrInvalidURL)
	}
	if len(s) > MaxURLLength {
		return "", fmt.Errorf("%w: longer than %d bytes", ErrInvalidURL, MaxURLLength)
	}
	if !strings.Contains(s, "://") {
		s = "http://" + s
	}

	u, err := url.Parse(s)
	if err != nil {
		return "", fmt.Errorf("%w: %v", ErrInvalidURL, err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("%w: scheme must be http or https", ErrInvalidURL)
	}
	if u.Host == "" {
		return "", fmt.Errorf("%w: missing host", ErrInvalidURL)
	}
	if strings.ContainsFunc(s, func(r rune) bool { return r < 0x20 || r == 0x7f }) {
		return "", fmt.Errorf("%w: contains control characters", ErrInvalidURL)
	}
	return s, nil
}

// Transform maps message to its key: the bits of its SHA-256 digest, least
// significant bit of each byte first, written as 'x' (0) and 'X' (1).
func Transform(message string) string {
	sum := sha256.Sum256([]byte(message))
	var b [KeyLength]byte
	for i := range b {
		if sum[i/8]>>(i%8)&1 == 0 {
			b[i] = 'x'
		} else {
			b[i] = 'X'
		}
	}
	return string(b[:])
}

// IsKey reports whether key has the shape of a longened key.
func IsKey(key string) bool {
	if len(key) != KeyLength {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] != 'x' && key[i] != 'X' {
			return false
		}
	}
	return true
}
