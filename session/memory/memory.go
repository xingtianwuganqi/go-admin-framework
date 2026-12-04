// Package memory provides a bounded in-memory SessionStore for tests, demos
// and single-instance deployments. It is not suitable for multi-replica use.
package memory

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

// Options configures a Store.
type Options struct {
	// MaxSessions bounds memory usage. Defaults to 10000.
	MaxSessions int
	// Now is injectable for tests.
	Now func() time.Time
}

// Store is a concurrency-safe in-memory SessionStore.
type Store struct {
	mu   sync.Mutex
	now  func() time.Time
	max  int
	data map[string]sessionEntry
	ops  uint64
}

type sessionEntry struct {
	session core.Session
}

// New creates an empty store.
func New(opts Options) *Store {
	if opts.MaxSessions <= 0 {
		opts.MaxSessions = 10000
	}
	if opts.Now == nil {
		opts.Now = time.Now
	}
	return &Store{now: opts.Now, max: opts.MaxSessions, data: make(map[string]sessionEntry)}
}

// Create stores a new session. Existing hashes must be unique.
func (s *Store) Create(_ context.Context, tokenHash string, sess core.Session) error {
	if tokenHash == "" {
		return errors.New("session: empty token hash")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.ops++
	if s.ops%256 == 0 {
		s.cleanup(now)
	}
	if _, exists := s.data[tokenHash]; exists {
		return errors.New("session: duplicate token")
	}
	if !now.Before(sess.ExpiresAt) {
		return errors.New("session: already expired")
	}
	if len(s.data) >= s.max {
		s.cleanup(now)
		if len(s.data) >= s.max {
			s.evictOldest()
		}
	}
	s.data[tokenHash] = sessionEntry{session: sess}
	return nil
}

// Get returns a copy of a live session.
func (s *Store) Get(_ context.Context, tokenHash string) (core.Session, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.data[tokenHash]
	if !ok {
		return core.Session{}, core.ErrNotFound
	}
	if !s.now().Before(e.session.ExpiresAt) {
		delete(s.data, tokenHash)
		return core.Session{}, core.ErrNotFound
	}
	return e.session, nil
}

// Touch updates LastSeenAt without extending the absolute expiry.
func (s *Store) Touch(_ context.Context, tokenHash string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.data[tokenHash]
	if !ok {
		return core.ErrNotFound
	}
	if !now.Before(e.session.ExpiresAt) {
		delete(s.data, tokenHash)
		return core.ErrNotFound
	}
	e.session.LastSeenAt = now
	s.data[tokenHash] = e
	return nil
}

// Delete revokes a session.
func (s *Store) Delete(_ context.Context, tokenHash string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.data, tokenHash)
	return nil
}

// Len returns the number of live sessions (test helper).
func (s *Store) Len() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.data)
}

func (s *Store) cleanup(now time.Time) {
	for key, e := range s.data {
		if !now.Before(e.session.ExpiresAt) {
			delete(s.data, key)
		}
	}
}

func (s *Store) evictOldest() {
	var oldestKey string
	var oldest time.Time
	first := true
	for key, e := range s.data {
		if first || e.session.LastSeenAt.Before(oldest) {
			oldestKey, oldest, first = key, e.session.LastSeenAt, false
		}
	}
	if oldestKey != "" {
		delete(s.data, oldestKey)
	}
}
