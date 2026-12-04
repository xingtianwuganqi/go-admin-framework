package core

import (
	"context"
	"time"
)

// Principal is the authenticated administrator. Roles are resolved on every
// request so role/account changes take effect immediately.
type Principal struct {
	ID          string
	DisplayName string
	Roles       []string
}

// Authenticator is supplied by the host application. Admin identities are
// independent from application end-user identities.
type Authenticator interface {
	Authenticate(ctx context.Context, username, password string) (Principal, error)
	Resolve(ctx context.Context, id string) (Principal, error)
}

// Session is the server-side session state. CSRFToken is generated at login.
type Session struct {
	UserID     string
	CSRFToken  string
	CreatedAt  time.Time
	LastSeenAt time.Time
	ExpiresAt  time.Time // absolute expiry
}

// SessionStore persists sessions by SHA-256 token hash. Implementations must
// be safe for concurrent use and must never resurrect deleted sessions.
type SessionStore interface {
	Create(ctx context.Context, tokenHash string, s Session) error
	Get(ctx context.Context, tokenHash string) (Session, error)
	Touch(ctx context.Context, tokenHash string, now time.Time) error
	Delete(ctx context.Context, tokenHash string) error
}

// AccessRequest is evaluated by the Authorizer for every protected route.
type AccessRequest struct {
	Resource  string
	Operation Operation
	Action    string
	RecordID  string // empty for list/create
}

// Authorizer decides access. Default deny is expected for unknown roles and
// permissions; the framework performs no superuser bypass.
type Authorizer interface {
	Allowed(ctx context.Context, actor Principal, req AccessRequest) (bool, error)
}
