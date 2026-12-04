package security

import (
	"sync"
	"time"
)

// ActionClaim binds a one-time action confirmation token to its exact scope.
type ActionClaim struct {
	ActorID  string
	Resource string
	RecordID string
	Action   string
}

type actionEntry struct {
	claim ActionClaim
	used  bool
	exp   time.Time
}

// ActionTokens issues and consumes one-time action intent tokens. Consuming a
// token twice never re-runs the action.
type ActionTokens struct {
	mu       sync.Mutex
	tokens   map[string]*actionEntry
	ttl      time.Duration
	capacity int
	now      func() time.Time
	ops      uint64
}

// NewActionTokens creates a bounded token store.
func NewActionTokens(ttl time.Duration, capacity int) *ActionTokens {
	if ttl <= 0 {
		ttl = 15 * time.Minute
	}
	if capacity <= 0 {
		capacity = 10000
	}
	return &ActionTokens{
		tokens:   make(map[string]*actionEntry),
		ttl:      ttl,
		capacity: capacity,
		now:      time.Now,
	}
}

// SetClock is used by tests.
func (s *ActionTokens) SetClock(now func() time.Time) {
	s.mu.Lock()
	s.now = now
	s.mu.Unlock()
}

// Issue creates a token for the exact claim.
func (s *ActionTokens) Issue(claim ActionClaim) (string, error) {
	token, err := NewToken()
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	s.ops++
	if s.ops%256 == 0 {
		s.cleanup(now)
	}
	if len(s.tokens) >= s.capacity {
		s.cleanup(now)
		if len(s.tokens) >= s.capacity {
			s.evictOldest()
		}
	}
	s.tokens[token] = &actionEntry{claim: claim, exp: now.Add(s.ttl)}
	return token, nil
}

// Consume checks the claim and marks the token used. It returns valid=false
// for unknown/expired/mismatched tokens and used=true when the exact token was
// already consumed. A used token must never execute the handler again.
func (s *ActionTokens) Consume(token string, claim ActionClaim) (used bool, valid bool) {
	if token == "" {
		return false, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	e, ok := s.tokens[token]
	if !ok || !now.Before(e.exp) {
		delete(s.tokens, token)
		return false, false
	}
	if !e.claim.equal(claim) {
		return false, false
	}
	if e.used {
		return true, true
	}
	e.used = true
	return false, true
}

func (c ActionClaim) equal(other ActionClaim) bool {
	return ConstantTimeEqual(c.ActorID, other.ActorID) &&
		ConstantTimeEqual(c.Resource, other.Resource) &&
		ConstantTimeEqual(c.RecordID, other.RecordID) &&
		ConstantTimeEqual(c.Action, other.Action)
}

func (s *ActionTokens) cleanup(now time.Time) {
	for token, e := range s.tokens {
		if !now.Before(e.exp) {
			delete(s.tokens, token)
		}
	}
}

func (s *ActionTokens) evictOldest() {
	var oldest string
	var oldestExp time.Time
	first := true
	for token, e := range s.tokens {
		if first || e.exp.Before(oldestExp) {
			oldest, oldestExp, first = token, e.exp, false
		}
	}
	if oldest != "" {
		delete(s.tokens, oldest)
	}
}
