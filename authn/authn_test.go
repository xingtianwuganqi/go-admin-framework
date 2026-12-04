package authn

import (
	"context"
	"strings"
	"testing"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

func TestBcryptAndArgon2Verification(t *testing.T) {
	bcryptHash, err := HashPassword("correct-horse-battery")
	if err != nil {
		t.Fatal(err)
	}
	ok, err := VerifyPassword(bcryptHash, "correct-horse-battery")
	if err != nil || !ok {
		t.Fatalf("bcrypt verify: %v %v", ok, err)
	}
	ok, err = VerifyPassword(bcryptHash, "wrong")
	if err != nil || ok {
		t.Fatalf("bcrypt wrong: %v %v", ok, err)
	}
	argon, err := HashArgon2id("another-strong-password")
	if err != nil {
		t.Fatal(err)
	}
	ok, err = VerifyPassword(argon, "another-strong-password")
	if err != nil || !ok {
		t.Fatalf("argon verify: %v %v", ok, err)
	}
	ok, err = VerifyPassword(argon, "wrong")
	if err != nil || ok {
		t.Fatalf("argon wrong: %v %v", ok, err)
	}
	if _, err := HashPassword("short"); err == nil {
		t.Fatal("short password accepted")
	}
	if _, err := VerifyPassword("$2a$xx", "x"); err == nil {
		t.Fatal("malformed bcrypt accepted")
	}
	if _, err := VerifyPassword("plain", "x"); err == nil {
		t.Fatal("plaintext hash accepted")
	}
}

func TestStaticAuthenticator(t *testing.T) {
	hash, err := HashPassword("editor-password")
	if err != nil {
		t.Fatal(err)
	}
	s, err := NewStatic([]Account{
		{ID: "u1", Username: "Editor", DisplayName: "E", PasswordHash: hash, Roles: []string{"editor"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.Authenticate(context.Background(), "editor", "editor-password")
	if err != nil || p.ID != "u1" || p.Roles[0] != "editor" {
		t.Fatalf("auth: %#v %v", p, err)
	}
	if _, err := s.Authenticate(context.Background(), "editor", "nope"); err != core.ErrForbidden {
		t.Fatalf("wrong password: %v", err)
	}
	if _, err := s.Authenticate(context.Background(), "missing", "nope"); err != core.ErrForbidden {
		t.Fatalf("unknown user: %v", err)
	}
	p, err = s.Resolve(context.Background(), "u1")
	if err != nil || p.DisplayName != "E" {
		t.Fatalf("resolve: %#v %v", p, err)
	}
	if _, err := s.Resolve(context.Background(), "missing"); err == nil {
		t.Fatal("unknown resolve accepted")
	}
	if _, err := NewStatic([]Account{{ID: "u", Username: "u", PasswordHash: "plain"}}); err == nil {
		t.Fatal("plaintext hash accepted at setup")
	}
	if _, err := NewStatic([]Account{{ID: "u", Username: "u", PasswordHash: hash}, {ID: "u2", Username: "U", PasswordHash: hash}}); err == nil {
		t.Fatal("duplicate case-insensitive username accepted")
	}
	if _, err := NewStatic(nil); err == nil {
		t.Fatal("empty accounts accepted")
	}
	if !strings.HasPrefix(hash, "$2") {
		t.Fatal("unexpected hash format")
	}
}
