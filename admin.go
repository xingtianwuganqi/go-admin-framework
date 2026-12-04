// Package admin is an embedded, server-rendered administration SDK for Go
// applications. It renders resources registered by the host, reuses the host's
// HTTP server and database connections, and defaults to deny for every
// operation.
package admin

import (
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"sync"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"github.com/xingtianwuganqi/go-admin-framework/internal/registry"
	"github.com/xingtianwuganqi/go-admin-framework/internal/web"
	"github.com/xingtianwuganqi/go-admin-framework/ui/assets"
)

type (
	Config          = core.Config
	Dependencies    = core.Dependencies
	Operation       = core.Operation
	FieldKind       = core.FieldKind
	Field           = core.Field
	Option          = core.Option
	Resource        = core.Resource
	Sort            = core.Sort
	Record          = core.Record
	ListQuery       = core.ListQuery
	Filter          = core.Filter
	ListResult      = core.ListResult
	Mutation        = core.Mutation
	DataProvider    = core.DataProvider
	FieldValidator  = core.FieldValidator
	Principal       = core.Principal
	Authenticator   = core.Authenticator
	Session         = core.Session
	SessionStore    = core.SessionStore
	AccessRequest   = core.AccessRequest
	Authorizer      = core.Authorizer
	Action          = core.Action
	ActionInput     = core.ActionInput
	ActionHandler   = core.ActionHandler
	ActionResult    = core.ActionResult
	AuditEvent      = core.AuditEvent
	AuditSink       = core.AuditSink
	Dashboard       = core.Dashboard
	StatCard        = core.StatCard
	ValidationError = core.ValidationError
)

// Operations.
const (
	OpList   = core.OpList
	OpRead   = core.OpRead
	OpCreate = core.OpCreate
	OpUpdate = core.OpUpdate
	OpDelete = core.OpDelete
	OpAction = core.OpAction
)

// Field kinds.
const (
	KindString   = core.KindString
	KindText     = core.KindText
	KindInt      = core.KindInt
	KindDecimal  = core.KindDecimal
	KindBool     = core.KindBool
	KindEnum     = core.KindEnum
	KindDatetime = core.KindDatetime
	KindUUID     = core.KindUUID
)

// Provider error contract.
var (
	ErrNotFound    = core.ErrNotFound
	ErrForbidden   = core.ErrForbidden
	ErrConflict    = core.ErrConflict
	ErrUnsupported = core.ErrUnsupported
	ErrUnavailable = core.ErrUnavailable
	ErrValidation  = core.ErrValidation
)

// NewValidationError builds a field-level validation error.
func NewValidationError(fields map[string]string) error { return core.NewValidationError(fields) }

// FieldErrors returns field messages carried by a provider error.
func FieldErrors(err error) map[string]string { return core.FieldErrors(err) }

// Admin is a configured admin instance. Register resources, then call Handler.
type Admin struct {
	cfg  core.Config
	deps core.Dependencies
	reg  *registry.Registry

	mu      sync.Mutex
	handler http.Handler
	err     error
	built   bool
}

// New validates configuration and required dependencies. There is no default
// administrator and no way to disable authentication or authorization.
func New(cfg Config, deps Dependencies) (*Admin, error) {
	normalized, err := cfg.Normalize()
	if err != nil {
		return nil, err
	}
	if deps.Authenticator == nil {
		return nil, errors.New("admin: Authenticator is required")
	}
	if deps.Sessions == nil {
		return nil, errors.New("admin: SessionStore is required")
	}
	if deps.Authorizer == nil {
		return nil, errors.New("admin: Authorizer is required")
	}
	if deps.Audit == nil {
		return nil, errors.New("admin: AuditSink is required")
	}
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	return &Admin{cfg: normalized, deps: deps, reg: registry.New()}, nil
}

// Config returns the effective configuration.
func (a *Admin) Config() Config { return a.cfg }

// Register adds a resource. It fails after Handler has frozen the registry.
func (a *Admin) Register(r Resource) error {
	if a == nil {
		return errors.New("admin: nil receiver")
	}
	if err := a.reg.Register(r); err != nil {
		return fmt.Errorf("admin: register: %w", err)
	}
	return nil
}

// RegisterDashboard installs the optional read-only dashboard.
func (a *Admin) RegisterDashboard(d Dashboard) error {
	if a == nil {
		return errors.New("admin: nil receiver")
	}
	if err := a.reg.RegisterDashboard(d); err != nil {
		return fmt.Errorf("admin: register dashboard: %w", err)
	}
	return nil
}

// Handler returns the complete handler for the configured base path. Repeated
// calls return the same handler; the registry is frozen on first call.
func (a *Admin) Handler() (http.Handler, error) {
	if a == nil {
		return nil, errors.New("admin: nil receiver")
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.built {
		return a.handler, a.err
	}
	a.built = true
	a.reg.Freeze()
	srv, err := web.New(web.Options{
		Config:   a.cfg,
		Registry: a.reg,
		Deps:     a.deps,
		Assets:   assets.FS(),
	})
	if err != nil {
		a.err = fmt.Errorf("admin: build handler: %w", err)
		return nil, a.err
	}
	a.handler = srv
	return a.handler, nil
}
