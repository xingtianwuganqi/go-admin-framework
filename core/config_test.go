package core

import (
	"testing"
	"time"
)

func TestConfigNormalizeDefaults(t *testing.T) {
	c, err := (Config{BasePath: "/admin", PublicOrigin: "https://example.com"}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if c.Title != "Admin" || c.CookieName == "" || !c.SecureCookie {
		t.Fatalf("unexpected defaults: %#v", c)
	}
	if c.SessionIdle != 30*time.Minute || c.SessionAbsolute != 8*time.Hour {
		t.Fatalf("bad session defaults: %#v", c)
	}
	if c.DefaultPageSize != 20 || c.MaxPageSize != 100 {
		t.Fatalf("bad page defaults: %#v", c)
	}
	if c.QueryTimeout != 10*time.Second || c.MaxBodyBytes != 64<<10 {
		t.Fatalf("bad limits: %#v", c)
	}
	if c.LoginAttemptsPerAccount != 5 || c.LoginAttemptsPerIP != 20 || c.LoginRateWindow != time.Minute {
		t.Fatalf("bad login defaults: %#v", c)
	}
}

func TestConfigValidation(t *testing.T) {
	cases := []Config{
		{PublicOrigin: "https://example.com"},
		{BasePath: "admin", PublicOrigin: "https://example.com"},
		{BasePath: "/admin/", PublicOrigin: "https://example.com"},
		{BasePath: "/admin", PublicOrigin: "http://example.com"},
		{BasePath: "/admin", PublicOrigin: "https://example.com/path"},
		{BasePath: "/admin", PublicOrigin: "https://example.com//"},
		{BasePath: "/admin", PublicOrigin: "https://user:pass@example.com"},
		{BasePath: "/admin", PublicOrigin: "ftp://example.com"},
		{BasePath: "/admin", PublicOrigin: "https://example.com", CookieName: "bad name"},
		{BasePath: "/admin", PublicOrigin: "https://example.com", SessionIdle: time.Second},
		{BasePath: "/admin", PublicOrigin: "https://example.com", SessionIdle: 2 * time.Hour, SessionAbsolute: time.Hour},
		{BasePath: "/admin", PublicOrigin: "https://example.com", DefaultPageSize: 200, MaxPageSize: 100},
		{BasePath: "/admin", PublicOrigin: "https://example.com", QueryTimeout: time.Millisecond},
		{BasePath: "/admin", PublicOrigin: "https://example.com", MaxBodyBytes: 1},
		{BasePath: "/admin", PublicOrigin: "http://localhost:8080"},
	}
	for i, c := range cases {
		if _, err := c.Normalize(); err == nil {
			t.Fatalf("case %d should fail: %#v", i, c)
		}
	}
}

func TestConfigDevelopmentLoopback(t *testing.T) {
	c, err := (Config{BasePath: "/admin", PublicOrigin: "http://127.0.0.1:8080", Development: true}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if c.SecureCookie {
		t.Fatal("development loopback must not force secure cookies")
	}
	c, err = (Config{BasePath: "/admin", PublicOrigin: "https://example.com/"}).Normalize()
	if err != nil || c.PublicOrigin != "https://example.com" {
		t.Fatalf("trailing slash normalization: %q %v", c.PublicOrigin, err)
	}
	c, err = (Config{BasePath: "/admin", PublicOrigin: "https://example.com:443"}).Normalize()
	if err != nil || c.PublicOrigin != "https://example.com" {
		t.Fatalf("default port normalization: %q %v", c.PublicOrigin, err)
	}
	c, err = (Config{BasePath: "/internal/admin", PublicOrigin: "https://example.com:8443"}).Normalize()
	if err != nil {
		t.Fatal(err)
	}
	if c.CookieName == "" || c.BasePath != "/internal/admin" {
		t.Fatalf("unexpected: %#v", c)
	}
}

func TestConfigDoesNotMutateInputOnError(t *testing.T) {
	in := Config{BasePath: "bad", PublicOrigin: "https://example.com"}
	_, err := in.Normalize()
	if err == nil {
		t.Fatal("expected error")
	}
	if in.BasePath != "bad" {
		t.Fatal("input mutated")
	}
}
