// Package security provides low-level security primitives used by the web
// layer: token generation, CSRF signing, origin checks and bounded in-memory
// stores.
package security

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
)

// Tokens signs pre-authentication CSRF tokens with a per-instance random key.
type Tokens struct {
	secret []byte
}

// NewTokens creates a signing key from crypto/rand.
func NewTokens() (*Tokens, error) {
	secret := make([]byte, 32)
	if _, err := rand.Read(secret); err != nil {
		return nil, fmt.Errorf("security: generate token key: %w", err)
	}
	return &Tokens{secret: secret}, nil
}

// NewToken returns 32 random bytes encoded with base64url (no padding).
func NewToken() (string, error) {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", fmt.Errorf("security: generate token: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(buf), nil
}

// Sign returns token plus an HMAC-SHA256 signature.
func (t *Tokens) Sign(token string) string {
	mac := hmac.New(sha256.New, t.secret)
	mac.Write([]byte(token))
	return token + "." + hex.EncodeToString(mac.Sum(nil))
}

// Verify checks a signed token and returns the raw token.
func (t *Tokens) Verify(signed string) (string, bool) {
	token, sig, ok := strings.Cut(signed, ".")
	if !ok || token == "" || sig == "" {
		return "", false
	}
	want := t.Sign(token)
	if !ConstantTimeEqual(signed, want) {
		return "", false
	}
	return token, true
}

// ConstantTimeEqual compares two strings without leaking length-independent
// timing information.
func ConstantTimeEqual(a, b string) bool {
	return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// HashToken returns the hex SHA-256 hash stored by session stores.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// CheckOrigin enforces a strict same-origin POST request. Origin is preferred;
// when absent, Referer is required. Both missing is rejected.
func CheckOrigin(r *http.Request, expectedOrigin string) error {
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		return nil
	}
	got := strings.TrimSpace(r.Header.Get("Origin"))
	if got == "" {
		ref := strings.TrimSpace(r.Header.Get("Referer"))
		if ref == "" {
			return errors.New("origin and referer are missing")
		}
		u, err := url.Parse(ref)
		if err != nil || u.Scheme == "" || u.Host == "" {
			return errors.New("invalid referer")
		}
		got = strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	} else {
		if got == "null" {
			return errors.New("null origin")
		}
		u, err := url.Parse(got)
		if err != nil || u.Scheme == "" || u.Host == "" || u.User != nil || u.Path != "" {
			return errors.New("invalid origin")
		}
		got = strings.ToLower(u.Scheme) + "://" + strings.ToLower(u.Host)
	}
	if !ConstantTimeEqual(got, strings.ToLower(expectedOrigin)) {
		return errors.New("origin mismatch")
	}
	return nil
}

// ClientIP returns the direct peer address. Proxy headers are intentionally
// ignored; hosts must terminate connections at a trusted proxy if needed.
func ClientIP(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		if r.RemoteAddr != "" {
			return r.RemoteAddr
		}
		return "unknown"
	}
	return host
}
