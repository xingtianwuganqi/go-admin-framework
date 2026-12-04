package integration

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xingtianwuganqi/go-admin-framework"
	auditmemory "github.com/xingtianwuganqi/go-admin-framework/audit/memory"
	"github.com/xingtianwuganqi/go-admin-framework/authn"
	"github.com/xingtianwuganqi/go-admin-framework/policy/static"
	"github.com/xingtianwuganqi/go-admin-framework/providers/gormprovider"
	"github.com/xingtianwuganqi/go-admin-framework/session/memory"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type user struct {
	ID        uint   `gorm:"primaryKey"`
	Email     string `gorm:"uniqueIndex;not null"`
	Status    string
	Age       int
	Active    bool
	Secret    string
	Note      *string
	CreatedAt time.Time
	Version   int
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

type fixture struct {
	t        *testing.T
	admin    *admin.Admin
	db       *gorm.DB
	sessions *memory.Store
	audit    *auditmemory.Sink
	server   *httptest.Server
	client   *http.Client
	origin   string
	action   *actionRecorder
}

type actionRecorder struct {
	mu    sync.Mutex
	calls int32
	last  admin.ActionInput
}

func (r *actionRecorder) handler(_ context.Context, in admin.ActionInput) (admin.ActionResult, error) {
	atomic.AddInt32(&r.calls, 1)
	r.mu.Lock()
	r.last = in
	r.mu.Unlock()
	if reason, _ := in.Values["reason"].(string); strings.TrimSpace(reason) == "" {
		return admin.ActionResult{}, admin.ErrValidation
	}
	return admin.ActionResult{Message: "Age reset request accepted."}, nil
}

func (r *actionRecorder) count() int { return int(atomic.LoadInt32(&r.calls)) }

type fixtureOptions struct {
	failAudit   bool
	failOutcome bool
	viewerOnly  bool
}

const (
	editorPassword = "editor-password-123"
	viewerPassword = "viewer-password-123"
)

func newFixture(t *testing.T, opts fixtureOptions) *fixture {
	t.Helper()
	name := fmt.Sprintf("file:int-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(name), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.AutoMigrate(&user{}); err != nil {
		t.Fatal(err)
	}
	editorHash, err := authn.HashPassword(editorPassword)
	if err != nil {
		t.Fatal(err)
	}
	viewerHash, err := authn.HashPassword(viewerPassword)
	if err != nil {
		t.Fatal(err)
	}
	authenticator, err := authn.NewStatic([]authn.Account{
		{ID: "editor-1", Username: "editor", DisplayName: "Ed Editor", PasswordHash: editorHash, Roles: []string{"editor"}},
		{ID: "viewer-1", Username: "viewer", DisplayName: "Vic Viewer", PasswordHash: viewerHash, Roles: []string{"viewer"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	perms := map[string][]string{
		"viewer": {"users:list", "users:read"},
		"editor": {"users:list", "users:read", "users:create", "users:update", "users:delete", "users:action:reset-age",
			"archived-users:list", "archived-users:read", "archived-users:create", "archived-users:update", "archived-users:delete"},
	}
	authorizer, err := static.New(perms)
	if err != nil {
		t.Fatal(err)
	}
	sessions := memory.New(memory.Options{MaxSessions: 100})
	var sink admin.AuditSink = auditmemory.New()
	var auditSink *auditmemory.Sink
	if m, ok := sink.(*auditmemory.Sink); ok {
		auditSink = m
	}
	if opts.failAudit {
		sink = failingSink{}
	}
	if opts.failOutcome {
		sink = &outcomeFailSink{inner: auditmemory.New()}
	}
	recorder := &actionRecorder{}
	cfg := admin.Config{
		Title: "Test Admin", BasePath: "/admin", PublicOrigin: "http://127.0.0.1:8080",
		Development: true, DefaultPageSize: 2, MaxPageSize: 20,
	}
	a, err := admin.New(cfg, admin.Dependencies{
		Authenticator: authenticator, Sessions: sessions, Authorizer: authorizer,
		Audit: sink, Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	p, err := gormprovider.New(db, gormprovider.Mapping{
		Model: &user{}, PrimaryKey: "ID", VersionField: "Version",
		Fields: map[string]string{
			"email": "Email", "status": "Status", "age": "Age", "active": "Active",
			"created_at": "CreatedAt", "note": "Note",
		},
		WritableOperations: []admin.Operation{admin.OpCreate, admin.OpUpdate, admin.OpDelete},
		AllowSoftDelete:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	usersFields := []admin.Field{
		{Name: "email", Label: "Email", Kind: admin.KindString, List: true, Detail: true, Create: true, Update: true, Searchable: true, Sortable: true, Filterable: true, Required: true, MaxLength: 120},
		{Name: "status", Label: "Status", Kind: admin.KindEnum, List: true, Detail: true, Create: true, Update: true, Filterable: true,
			Options: []admin.Option{{Value: "active", Label: "Active"}, {Value: "disabled", Label: "Disabled"}}},
		{Name: "age", Label: "Age", Kind: admin.KindInt, List: true, Detail: true, Create: true, Update: true, Sortable: true, Filterable: true},
		{Name: "active", Label: "Active", Kind: admin.KindBool, List: true, Detail: true, Create: true, Update: true, Filterable: true},
		{Name: "created_at", Label: "Created", Kind: admin.KindDatetime, List: true, Detail: true, Create: true, Sortable: true, Filterable: true},
		{Name: "note", Label: "Note", Kind: admin.KindString, Detail: true, Create: true, Update: true, Nullable: true, MaxLength: 100},
	}
	err = a.Register(admin.Resource{
		Name: "users", Label: "Users", Group: "Accounts", Description: "Synthetic admin users.",
		Provider:    p,
		Operations:  []admin.Operation{admin.OpList, admin.OpRead, admin.OpCreate, admin.OpUpdate, admin.OpDelete},
		Fields:      usersFields,
		DefaultSort: admin.Sort{Field: "created_at", Desc: true},
		Actions: []admin.Action{{
			Name: "reset-age", Label: "Reset age", ConfirmMessage: "This calls the host service. A reason is required.",
			Fields:  []admin.Field{{Name: "reason", Label: "Reason", Kind: admin.KindText, Required: true, MaxLength: 200}},
			Handler: recorder.handler,
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Register(admin.Resource{
		Name: "archived-users", Label: "Archived users", Group: "Accounts",
		Provider: p, Operations: []admin.Operation{admin.OpList, admin.OpRead},
		Fields: usersFields,
	}); err != nil {
		t.Fatal(err)
	}
	err = a.RegisterDashboard(admin.Dashboard{Cards: func(ctx context.Context, actor admin.Principal) ([]admin.StatCard, error) {
		return []admin.StatCard{{Label: "Users", Value: "3", Description: "Synthetic"}}, nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	handler, err := a.Handler()
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(handler)
	t.Cleanup(server.Close)
	jar, _ := cookiejar.New(nil)
	client := &http.Client{
		Jar: jar,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
	f := &fixture{t: t, admin: a, db: db, sessions: sessions, audit: auditSink, server: server, client: client, origin: cfg.PublicOrigin, action: recorder}
	f.seed()
	return f
}

func (f *fixture) seed() {
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	rows := []user{
		{Email: "alpha@example.com", Status: "active", Age: 30, Active: true, Secret: "TOP-SECRET-ALPHA", CreatedAt: now.Add(-2 * time.Hour)},
		{Email: "beta@example.com", Status: "disabled", Age: 20, Active: false, Secret: "TOP-SECRET-BETA", CreatedAt: now.Add(-time.Hour)},
		{Email: "gamma@example.com", Status: "active", Age: 40, Active: true, Secret: "TOP-SECRET-GAMMA", CreatedAt: now},
	}
	if err := f.db.Create(&rows).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) close() {}

func (f *fixture) login(username, password string) string {
	f.t.Helper()
	resp, body := f.request(http.MethodGet, "/admin/login", nil, false)
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("login page status %d", resp.StatusCode)
	}
	token := csrfFromHTML(f.t, body)
	form := url.Values{"username": {username}, "password": {password}, "_csrf": {token}}
	resp, body = f.request(http.MethodPost, "/admin/login", form, true)
	if resp.StatusCode != http.StatusSeeOther {
		f.t.Fatalf("login status %d: %s", resp.StatusCode, body)
	}
	return token
}

func (f *fixture) csrf() string {
	f.t.Helper()
	resp, body := f.request(http.MethodGet, "/admin/r/users", nil, false)
	if resp.StatusCode != http.StatusOK {
		f.t.Fatalf("csrf page status %d", resp.StatusCode)
	}
	return csrfFromHTML(f.t, body)
}

func (f *fixture) request(method, path string, form url.Values, origin bool) (*http.Response, string) {
	f.t.Helper()
	var body io.Reader
	if form != nil {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequest(method, f.server.URL+path, body)
	if err != nil {
		f.t.Fatal(err)
	}
	if form != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	if origin {
		req.Header.Set("Origin", f.origin)
	}
	resp, err := f.client.Do(req)
	if err != nil {
		f.t.Fatal(err)
	}
	data, err := io.ReadAll(resp.Body)
	resp.Body.Close()
	if err != nil {
		f.t.Fatal(err)
	}
	return resp, string(data)
}

func (f *fixture) get(path string) (*http.Response, string) {
	return f.request(http.MethodGet, path, nil, false)
}

func (f *fixture) post(path string, form url.Values) (*http.Response, string) {
	return f.request(http.MethodPost, path, form, true)
}

var csrfRe = regexp.MustCompile(`name="_csrf" value="([^"]+)"`)

func csrfFromHTML(t *testing.T, body string) string {
	t.Helper()
	m := csrfRe.FindStringSubmatch(body)
	if len(m) != 2 {
		t.Fatalf("csrf not found in body: %s", truncate(body, 500))
	}
	return m[1]
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}

type failingSink struct{}

func (failingSink) Append(context.Context, admin.AuditEvent) error { return errors.New("audit down") }

type outcomeFailSink struct {
	inner *auditmemory.Sink
}

func (s *outcomeFailSink) Append(ctx context.Context, event admin.AuditEvent) error {
	if event.Outcome == "success" {
		return errors.New("outcome sink down")
	}
	return s.inner.Append(ctx, event)
}

var _ admin.AuditSink = failingSink{}
