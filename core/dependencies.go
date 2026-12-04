package core

import "log/slog"

// Dependencies are the host-provided services required by an Admin instance.
// Authentication, sessions, authorization and audit are mandatory.
type Dependencies struct {
	Authenticator Authenticator
	Sessions      SessionStore
	Authorizer    Authorizer
	Audit         AuditSink
	Logger        *slog.Logger
}
