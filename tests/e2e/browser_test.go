package e2e

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/log"
	cdpruntime "github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/chromedp"
	"github.com/xingtianwuganqi/go-admin-framework"
	auditmemory "github.com/xingtianwuganqi/go-admin-framework/audit/memory"
	"github.com/xingtianwuganqi/go-admin-framework/authn"
	"github.com/xingtianwuganqi/go-admin-framework/policy/static"
	"github.com/xingtianwuganqi/go-admin-framework/session/memory"
)

const password = "e2e-password-123"

type item struct {
	ID     string
	Name   string
	Status string
}

type itemProvider struct{ rows []item }

func (p *itemProvider) Capabilities() []admin.Operation {
	return []admin.Operation{admin.OpList, admin.OpRead}
}
func (p *itemProvider) List(_ context.Context, q admin.ListQuery) (admin.ListResult, error) {
	rows := make([]item, 0, len(p.rows))
	for _, r := range p.rows {
		if q.Search == "" || strings.Contains(strings.ToLower(r.Name), strings.ToLower(q.Search)) {
			rows = append(rows, r)
		}
	}
	start := (q.Page - 1) * q.PageSize
	if start > len(rows) {
		start = len(rows)
	}
	end := start + q.PageSize
	if end > len(rows) {
		end = len(rows)
	}
	out := make([]admin.Record, 0, end-start)
	for _, r := range rows[start:end] {
		out = append(out, admin.Record{ID: r.ID, Values: map[string]any{"name": r.Name, "status": r.Status}})
	}
	return admin.ListResult{Rows: out, Total: int64(len(rows))}, nil
}
func (p *itemProvider) Get(_ context.Context, id string, _ []string) (admin.Record, error) {
	for _, r := range p.rows {
		if r.ID == id {
			return admin.Record{ID: r.ID, Values: map[string]any{"name": r.Name, "status": r.Status}}, nil
		}
	}
	return admin.Record{}, admin.ErrNotFound
}
func (p *itemProvider) Create(context.Context, admin.Mutation) (admin.Record, error) {
	return admin.Record{}, admin.ErrUnsupported
}
func (p *itemProvider) Update(context.Context, string, admin.Mutation) (admin.Record, error) {
	return admin.Record{}, admin.ErrUnsupported
}
func (p *itemProvider) Delete(context.Context, string, string) error { return admin.ErrUnsupported }

type collector struct {
	mu   sync.Mutex
	errs []string
}

func (c *collector) add(s string) {
	c.mu.Lock()
	c.errs = append(c.errs, s)
	c.mu.Unlock()
}
func (c *collector) strings() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.errs...)
}

func startServer(t *testing.T) (origin string, stop func()) {
	t.Helper()
	hash, err := authn.HashPassword(password)
	if err != nil {
		t.Fatal(err)
	}
	auth, err := authn.NewStatic([]authn.Account{{ID: "e2e", Username: "admin", DisplayName: "E2E Admin", PasswordHash: hash, Roles: []string{"viewer"}}})
	if err != nil {
		t.Fatal(err)
	}
	pol, err := static.New(map[string][]string{"viewer": {"items:list", "items:read"}})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	origin = "http://" + ln.Addr().String()
	a, err := admin.New(admin.Config{
		Title: "E2E Console", BasePath: "/admin", PublicOrigin: origin,
		Development: true, DefaultPageSize: 20, MaxPageSize: 100,
	}, admin.Dependencies{
		Authenticator: auth, Sessions: memory.New(memory.Options{}),
		Authorizer: pol, Audit: auditmemory.New(),
		Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	provider := &itemProvider{rows: []item{
		{ID: "1", Name: "alpha item", Status: "active"},
		{ID: "2", Name: "beta item", Status: "disabled"},
		{ID: "3", Name: "gamma item", Status: "active"},
	}}
	if err := a.Register(admin.Resource{
		Name: "items", Label: "Items", Group: "E2E", Provider: provider,
		Operations: []admin.Operation{admin.OpList, admin.OpRead},
		Fields: []admin.Field{
			{Name: "name", Label: "Name", Kind: admin.KindString, List: true, Detail: true, Searchable: true, Sortable: true},
			{Name: "status", Label: "Status", Kind: admin.KindEnum, List: true, Detail: true, Filterable: true,
				Options: []admin.Option{{Value: "active", Label: "Active"}, {Value: "disabled", Label: "Disabled"}}},
		},
	}); err != nil {
		t.Fatal(err)
	}
	if err := a.RegisterDashboard(admin.Dashboard{Cards: func(context.Context, admin.Principal) ([]admin.StatCard, error) {
		return []admin.StatCard{{Label: "Items", Value: "3", Description: "E2E fixture"}}, nil
	}}); err != nil {
		t.Fatal(err)
	}
	h, err := a.Handler()
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: h, ReadHeaderTimeout: 5 * time.Second}
	go func() { _ = srv.Serve(ln) }()
	return origin, func() { _ = srv.Close() }
}

func chromePath() string {
	candidates := []string{
		os.Getenv("CHROME_PATH"),
		"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
		"/usr/bin/google-chrome",
		"/usr/bin/chromium",
		"/usr/bin/chromium-browser",
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}

func newBrowser(t *testing.T, disableJS bool) (context.Context, context.CancelFunc) {
	t.Helper()
	path := chromePath()
	if path == "" {
		t.Skip("Chrome/Chromium not available for browser e2e")
	}
	opts := append([]chromedp.ExecAllocatorOption{}, chromedp.DefaultExecAllocatorOptions[:]...)
	opts = append(opts,
		chromedp.ExecPath(path),
		chromedp.Flag("no-sandbox", true),
		chromedp.Flag("disable-dev-shm-usage", true),
		chromedp.Flag("no-first-run", true),
	)
	if disableJS {
		opts = append(opts, chromedp.Flag("blink-settings", "scriptEnabled=false"))
	}
	allocCtx, cancelAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	ctx, cancelCtx := chromedp.NewContext(allocCtx)
	ctx, cancelTimeout := context.WithTimeout(ctx, 90*time.Second)
	if err := chromedp.Run(ctx); err != nil {
		cancelTimeout()
		cancelCtx()
		cancelAlloc()
		t.Fatalf("start browser: %v", err)
	}
	return ctx, func() {
		cancelTimeout()
		cancelCtx()
		cancelAlloc()
	}
}

func loginSteps(origin string) chromedp.Tasks {
	return chromedp.Tasks{
		chromedp.Navigate(origin + "/admin/login"),
		chromedp.WaitVisible("#username", chromedp.ByQuery),
		chromedp.SendKeys("#username", "admin", chromedp.ByQuery),
		chromedp.SendKeys("#password", password, chromedp.ByQuery),
		chromedp.Click("button[type=submit]", chromedp.ByQuery),
		chromedp.WaitVisible("a[href='/admin/r/items']", chromedp.ByQuery),
	}
}

func TestBrowserLoginHTMXAndCSP(t *testing.T) {
	origin, stop := startServer(t)
	defer stop()
	ctx, cancel := newBrowser(t, false)
	defer cancel()

	col := &collector{}
	chromedp.ListenTarget(ctx, func(ev interface{}) {
		switch e := ev.(type) {
		case *cdpruntime.EventConsoleAPICalled:
			if e.Type == "error" {
				parts := make([]string, 0, len(e.Args))
				for _, arg := range e.Args {
					parts = append(parts, string(arg.Value))
				}
				col.add("console: " + strings.Join(parts, " "))
			}
		case *log.EventEntryAdded:
			if e.Entry.Level == "error" {
				col.add("log: " + e.Entry.Text)
			}
		}
	})
	var htmxLoaded bool
	shotDir := filepath.Join("..", "..", "docs", "screenshots")
	_ = os.MkdirAll(shotDir, 0o755)
	var dashboardShot []byte
	err := chromedp.Run(ctx,
		chromedp.EmulateViewport(1440, 900),
		loginSteps(origin),
		chromedp.Evaluate(`typeof window.htmx !== "undefined"`, &htmxLoaded),
		chromedp.FullScreenshot(&dashboardShot, 90),
		chromedp.Navigate(origin+"/admin/r/items"),
		chromedp.WaitVisible("#q", chromedp.ByQuery),
		chromedp.Evaluate(`window.__e2eAlive = true`, nil),
		chromedp.SetValue("#q", "alpha", chromedp.ByQuery),
		chromedp.Click("form.toolbar button[type=submit]", chromedp.ByQuery),
		chromedp.WaitNotPresent("a[href='/admin/r/items/records/2']", chromedp.ByQuery),
	)
	if err != nil {
		t.Fatalf("browser run: %v", err)
	}
	if !htmxLoaded {
		t.Fatal("htmx did not load from the embedded asset")
	}
	var alive bool
	var listShot []byte
	var loc, listText string
	err = chromedp.Run(ctx,
		chromedp.Evaluate(`window.__e2eAlive === true`, &alive),
		chromedp.Location(&loc),
		chromedp.Text("#admin-content", &listText, chromedp.ByQuery),
		chromedp.FullScreenshot(&listShot, 90),
		chromedp.Click("a.row-link", chromedp.ByQuery),
		chromedp.WaitVisible(".detail-grid", chromedp.ByQuery),
	)
	if err != nil {
		t.Fatalf("browser detail: %v", err)
	}
	if !alive {
		t.Fatal("search caused a full page reload instead of an HTMX fragment swap")
	}
	if !strings.Contains(loc, "q=alpha") {
		t.Fatalf("HTMX did not update the URL: %s", loc)
	}
	if !strings.Contains(listText, "alpha item") || strings.Contains(listText, "beta item") {
		t.Fatalf("HTMX search result invalid: %s", listText)
	}
	if len(dashboardShot) == 0 || len(listShot) == 0 {
		t.Fatal("screenshots were not captured")
	}
	if os.Getenv("E2E_SCREENSHOTS") == "1" {
		if err := os.WriteFile(filepath.Join(shotDir, "e2e-dashboard.jpg"), dashboardShot, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(shotDir, "e2e-list.jpg"), listShot, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	time.Sleep(200 * time.Millisecond)
	if errs := col.strings(); len(errs) > 0 {
		t.Fatalf("browser console errors (possible CSP violations): %v", errs)
	}
}

func TestBrowserNoJavaScriptFallback(t *testing.T) {
	origin, stop := startServer(t)
	defer stop()
	ctx, cancel := newBrowser(t, true)
	defer cancel()

	var text string
	err := chromedp.Run(ctx,
		loginSteps(origin),
		chromedp.Navigate(origin+"/admin/r/items"),
		chromedp.WaitVisible("#q", chromedp.ByQuery),
		chromedp.SetValue("#q", "gamma", chromedp.ByQuery),
		chromedp.Click("form.toolbar button[type=submit]", chromedp.ByQuery),
		chromedp.WaitNotPresent("a[href='/admin/r/items/records/1']", chromedp.ByQuery),
		chromedp.Text("#admin-content", &text, chromedp.ByQuery),
	)
	if err != nil {
		t.Fatalf("no-js run: %v", err)
	}
	if !strings.Contains(text, "gamma item") || strings.Contains(text, "alpha item") {
		t.Fatalf("no-JS search failed: %s", text)
	}
}
