package core

import (
	"context"
	"time"
)

// AuditEvent is deliberately value-free: it records intent and field names,
// never submitted values, secrets, tokens or payloads.
type AuditEvent struct {
	Time          time.Time
	RequestID     string
	ActorID       string
	Resource      string
	RecordID      string
	Operation     Operation
	Action        string
	Outcome       string
	ErrorCode     string
	Reason        string
	ChangedFields []string
}

// AuditSink appends security-relevant events. Hosts should provide an
// append-only sink with access controls suited to their environment.
type AuditSink interface {
	Append(ctx context.Context, event AuditEvent) error
}
