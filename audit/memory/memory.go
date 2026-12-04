// Package memory provides an in-memory AuditSink for tests and demos.
package memory

import (
	"context"
	"sync"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

// Sink records audit events in order.
type Sink struct {
	mu     sync.Mutex
	events []core.AuditEvent
}

// New creates an empty sink.
func New() *Sink { return &Sink{} }

// Append implements core.AuditSink.
func (s *Sink) Append(_ context.Context, event core.AuditEvent) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	cp := event
	cp.ChangedFields = append([]string(nil), event.ChangedFields...)
	s.events = append(s.events, cp)
	return nil
}

// Events returns a copy of recorded events.
func (s *Sink) Events() []core.AuditEvent {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]core.AuditEvent, len(s.events))
	copy(out, s.events)
	return out
}

// Reset clears recorded events.
func (s *Sink) Reset() {
	s.mu.Lock()
	s.events = nil
	s.mu.Unlock()
}
