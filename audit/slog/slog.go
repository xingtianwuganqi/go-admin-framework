// Package slog provides JSON audit output for demos and simple deployments.
// Production hosts should use an append-only, access-controlled sink.
package slog

import (
	"context"
	"log/slog"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

// Sink writes audit events to a slog.Logger with no field values.
type Sink struct {
	Logger *slog.Logger
}

// New creates a sink using the given logger.
func New(logger *slog.Logger) *Sink {
	if logger == nil {
		logger = slog.Default()
	}
	return &Sink{Logger: logger}
}

// Append implements core.AuditSink.
func (s *Sink) Append(_ context.Context, e core.AuditEvent) error {
	if s == nil || s.Logger == nil {
		return nil
	}
	attrs := []any{
		"event", "admin_audit",
		"request_id", e.RequestID,
		"actor_id", e.ActorID,
		"resource", e.Resource,
		"record_id", e.RecordID,
		"operation", string(e.Operation),
		"action", e.Action,
		"outcome", e.Outcome,
		"error_code", e.ErrorCode,
	}
	if e.Reason != "" {
		attrs = append(attrs, "reason", e.Reason)
	}
	if len(e.ChangedFields) > 0 {
		attrs = append(attrs, "changed_fields", e.ChangedFields)
	}
	s.Logger.Info("admin audit", attrs...)
	return nil
}
