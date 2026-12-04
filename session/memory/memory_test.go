package memory

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

func TestStoreLifecycle(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New(Options{MaxSessions: 2, Now: func() time.Time { return now }})
	ctx := context.Background()
	sess := core.Session{UserID: "u", CSRFToken: "c", CreatedAt: now, LastSeenAt: now, ExpiresAt: now.Add(time.Hour)}
	if err := s.Create(ctx, "hash", sess); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, "hash", sess); err == nil {
		t.Fatal("duplicate accepted")
	}
	got, err := s.Get(ctx, "hash")
	if err != nil || got.UserID != "u" {
		t.Fatalf("get: %#v %v", got, err)
	}
	now = now.Add(10 * time.Minute)
	if err := s.Touch(ctx, "hash", now); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Get(ctx, "hash")
	if !got.LastSeenAt.Equal(now) || !got.ExpiresAt.Equal(sess.ExpiresAt) {
		t.Fatal("touch changed absolute expiry")
	}
	if err := s.Delete(ctx, "hash"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(ctx, "hash"); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	if err := s.Touch(ctx, "hash", now); !errors.Is(err, core.ErrNotFound) {
		t.Fatal("touch resurrected a deleted session")
	}
}

func TestStoreExpiryAndCapacity(t *testing.T) {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := New(Options{MaxSessions: 2, Now: func() time.Time { return now }})
	ctx := context.Background()
	mk := func(name string, lastSeen time.Time, exp time.Time) {
		if err := s.Create(ctx, name, core.Session{UserID: name, LastSeenAt: lastSeen, ExpiresAt: exp}); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	mk("a", now.Add(-2*time.Minute), now.Add(time.Hour))
	mk("b", now.Add(-time.Minute), now.Add(time.Hour))
	mk("c", now, now.Add(time.Hour)) // evicts oldest
	if s.Len() != 2 {
		t.Fatalf("capacity not enforced: %d", s.Len())
	}
	if _, err := s.Get(ctx, "a"); !errors.Is(err, core.ErrNotFound) {
		t.Fatal("oldest entry was not evicted")
	}
	now = now.Add(2 * time.Hour)
	if _, err := s.Get(ctx, "b"); !errors.Is(err, core.ErrNotFound) {
		t.Fatal("expired session returned")
	}
	if err := s.Create(ctx, "d", core.Session{UserID: "d", ExpiresAt: now.Add(-time.Minute)}); err == nil {
		t.Fatal("already-expired session accepted")
	}
}
