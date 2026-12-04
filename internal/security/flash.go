package security

import (
	"sync"
	"time"
)

// Flash is a short-lived server-side message referenced by an opaque id in a
// redirect URL. Message content is escaped at render time.
type Flash struct {
	Kind    string
	Message string
}

type flashEntry struct {
	flash Flash
	exp   time.Time
}

// FlashStore holds bounded, short-lived redirect messages.
type FlashStore struct {
	mu       sync.Mutex
	entries  map[string]flashEntry
	ttl      time.Duration
	capacity int
	now      func() time.Time
}

// NewFlashStore creates a flash store.
func NewFlashStore(ttl time.Duration, capacity int) *FlashStore {
	if ttl <= 0 {
		ttl = 5 * time.Minute
	}
	if capacity <= 0 {
		capacity = 1000
	}
	return &FlashStore{
		entries:  make(map[string]flashEntry),
		ttl:      ttl,
		capacity: capacity,
		now:      time.Now,
	}
}

// Put stores a message and returns its opaque id.
func (s *FlashStore) Put(f Flash) (string, error) {
	id, err := NewToken()
	if err != nil {
		return "", err
	}
	if runes := []rune(f.Message); len(runes) > 500 {
		f.Message = string(runes[:500])
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	if len(s.entries) >= s.capacity {
		for key, e := range s.entries {
			if !now.Before(e.exp) {
				delete(s.entries, key)
			}
		}
		if len(s.entries) >= s.capacity {
			var oldestKey string
			var oldest time.Time
			first := true
			for key, e := range s.entries {
				if first || e.exp.Before(oldest) {
					oldestKey, oldest, first = key, e.exp, false
				}
			}
			delete(s.entries, oldestKey)
		}
	}
	s.entries[id] = flashEntry{flash: f, exp: now.Add(s.ttl)}
	return id, nil
}

// Take returns and removes a message.
func (s *FlashStore) Take(id string) (Flash, bool) {
	if id == "" {
		return Flash{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	e, ok := s.entries[id]
	if !ok {
		return Flash{}, false
	}
	delete(s.entries, id)
	if !s.now().Before(e.exp) {
		return Flash{}, false
	}
	return e.flash, true
}
