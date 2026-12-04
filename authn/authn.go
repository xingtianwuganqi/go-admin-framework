// Package authn contains reusable example authentication helpers. Hosts are
// expected to implement core.Authenticator against their own administrator
// store; this package proves the contract without shipping default passwords.
package authn

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"golang.org/x/crypto/argon2"
	"golang.org/x/crypto/bcrypt"
)

// Account is a synthetic administrator account.
type Account struct {
	ID           string
	Username     string
	DisplayName  string
	PasswordHash string
	Roles        []string
}

// Static is a fixed account authenticator for demos and tests.
type Static struct {
	byUsername map[string]Account
	byID       map[string]Account
	dummyHash  []byte
}

// dummyHash is a valid bcrypt hash used to keep failure timing roughly uniform
// when the username does not exist.
const dummyHash = "$2a$10$7EqJtq98hPqEX7fNZaFWoO5n0o3zM8bW7dF4VQYq2nYw0P7oH6J1K"

// NewStatic validates accounts and creates the authenticator.
func NewStatic(accounts []Account) (*Static, error) {
	if len(accounts) == 0 {
		return nil, errors.New("authn: at least one account is required")
	}
	s := &Static{byUsername: make(map[string]Account), byID: make(map[string]Account)}
	for _, a := range accounts {
		a.Username = strings.TrimSpace(a.Username)
		a.ID = strings.TrimSpace(a.ID)
		if a.Username == "" || a.ID == "" {
			return nil, errors.New("authn: account id and username are required")
		}
		key := strings.ToLower(a.Username)
		if _, dup := s.byUsername[key]; dup {
			return nil, fmt.Errorf("authn: duplicate username %q", a.Username)
		}
		if _, dup := s.byID[a.ID]; dup {
			return nil, fmt.Errorf("authn: duplicate account id %q", a.ID)
		}
		if !strings.HasPrefix(a.PasswordHash, "$2a$") && !strings.HasPrefix(a.PasswordHash, "$2b$") &&
			!strings.HasPrefix(a.PasswordHash, "$2y$") && !strings.HasPrefix(a.PasswordHash, "$argon2id$") {
			return nil, fmt.Errorf("authn: account %q needs a bcrypt or argon2id password hash", a.Username)
		}
		if a.DisplayName == "" {
			a.DisplayName = a.Username
		}
		a.Roles = append([]string(nil), a.Roles...)
		s.byUsername[key] = a
		s.byID[a.ID] = a
	}
	return s, nil
}

// Authenticate implements core.Authenticator.
func (s *Static) Authenticate(ctx context.Context, username, password string) (core.Principal, error) {
	if err := ctx.Err(); err != nil {
		return core.Principal{}, err
	}
	account, ok := s.byUsername[strings.ToLower(strings.TrimSpace(username))]
	if !ok {
		// Burn a comparable amount of time on unknown accounts.
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(password))
		return core.Principal{}, core.ErrForbidden
	}
	valid, err := VerifyPassword(account.PasswordHash, password)
	if err != nil || !valid {
		return core.Principal{}, core.ErrForbidden
	}
	return principal(account), nil
}

// Resolve implements core.Authenticator and is called on every request.
func (s *Static) Resolve(ctx context.Context, id string) (core.Principal, error) {
	if err := ctx.Err(); err != nil {
		return core.Principal{}, err
	}
	account, ok := s.byID[id]
	if !ok {
		return core.Principal{}, core.ErrNotFound
	}
	return principal(account), nil
}

func principal(a Account) core.Principal {
	return core.Principal{ID: a.ID, DisplayName: a.DisplayName, Roles: append([]string(nil), a.Roles...)}
}

// HashPassword creates a bcrypt hash for setup instructions and tests.
func HashPassword(password string) (string, error) {
	if len(password) < 10 {
		return "", errors.New("authn: password must be at least 10 characters")
	}
	h, err := bcrypt.GenerateFromPassword([]byte(password), 12)
	if err != nil {
		return "", err
	}
	return string(h), nil
}

// VerifyPassword verifies bcrypt or argon2id PHC hashes.
func VerifyPassword(encoded, password string) (bool, error) {
	switch {
	case strings.HasPrefix(encoded, "$2a$"), strings.HasPrefix(encoded, "$2b$"), strings.HasPrefix(encoded, "$2y$"):
		err := bcrypt.CompareHashAndPassword([]byte(encoded), []byte(password))
		if errors.Is(err, bcrypt.ErrMismatchedHashAndPassword) {
			return false, nil
		}
		if err != nil {
			return false, err
		}
		return true, nil
	case strings.HasPrefix(encoded, "$argon2id$"):
		return verifyArgon2id(encoded, password)
	default:
		return false, errors.New("authn: unsupported password hash")
	}
}

func verifyArgon2id(encoded, password string) (bool, error) {
	parts := strings.Split(encoded, "$")
	// "", argon2id, v=19, m=...,t=...,p=..., salt, hash
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false, errors.New("authn: malformed argon2id hash")
	}
	if parts[2] != "v=19" {
		return false, errors.New("authn: unsupported argon2 version")
	}
	var m uint32
	var t uint32
	var p uint8
	for _, kv := range strings.Split(parts[3], ",") {
		k, v, ok := strings.Cut(kv, "=")
		if !ok {
			return false, errors.New("authn: malformed argon2 parameters")
		}
		n, err := strconv.ParseUint(v, 10, 32)
		if err != nil {
			return false, errors.New("authn: malformed argon2 parameters")
		}
		switch k {
		case "m":
			m = uint32(n)
		case "t":
			t = uint32(n)
		case "p":
			p = uint8(n)
		default:
			return false, errors.New("authn: unknown argon2 parameter")
		}
	}
	if m < 8192 || t < 1 || p < 1 {
		return false, errors.New("authn: unsafe argon2 parameters")
	}
	salt, err := base64.RawStdEncoding.DecodeString(parts[4])
	if err != nil {
		return false, errors.New("authn: malformed argon2 salt")
	}
	want, err := base64.RawStdEncoding.DecodeString(parts[5])
	if err != nil {
		return false, errors.New("authn: malformed argon2 hash")
	}
	got := argon2.IDKey([]byte(password), salt, t, m, p, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1, nil
}

// HashArgon2id creates an argon2id PHC hash (parameters follow OWASP guidance).
func HashArgon2id(password string) (string, error) {
	if len(password) < 10 {
		return "", errors.New("authn: password must be at least 10 characters")
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return "", err
	}
	const (
		timeCost = 3
		memory   = 64 * 1024
		threads  = 2
		keyLen   = 32
	)
	sum := argon2.IDKey([]byte(password), salt, timeCost, memory, threads, keyLen)
	return fmt.Sprintf("$argon2id$v=19$m=%d,t=%d,p=%d$%s$%s", memory, timeCost, threads,
		base64.RawStdEncoding.EncodeToString(salt),
		base64.RawStdEncoding.EncodeToString(sum)), nil
}
