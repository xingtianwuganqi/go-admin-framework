package ginadapter

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/xingtianwuganqi/go-admin-framework"
	"github.com/xingtianwuganqi/go-admin-framework/audit/memory"
	"github.com/xingtianwuganqi/go-admin-framework/authn"
	"github.com/xingtianwuganqi/go-admin-framework/policy/static"
	sessionmemory "github.com/xingtianwuganqi/go-admin-framework/session/memory"
)

type stubProvider struct{}

func (stubProvider) Capabilities() []admin.Operation {
	return []admin.Operation{admin.OpList, admin.OpRead}
}
func (stubProvider) List(context.Context, admin.ListQuery) (admin.ListResult, error) {
	return admin.ListResult{}, nil
}
func (stubProvider) Get(context.Context, string, []string) (admin.Record, error) {
	return admin.Record{}, admin.ErrNotFound
}
func (stubProvider) Create(context.Context, admin.Mutation) (admin.Record, error) {
	return admin.Record{}, admin.ErrUnsupported
}
func (stubProvider) Update(context.Context, string, admin.Mutation) (admin.Record, error) {
	return admin.Record{}, admin.ErrUnsupported
}
func (stubProvider) Delete(context.Context, string, string) error { return admin.ErrUnsupported }

func newAdmin(t *testing.T) *admin.Admin {
	t.Helper()
	hash, err := authn.HashPassword("test-password-123")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := authn.NewStatic([]authn.Account{{ID: "a", Username: "admin", PasswordHash: hash, Roles: []string{"viewer"}}})
	if err != nil {
		t.Fatal(err)
	}
	pol, err := static.New(map[string][]string{"viewer": {"items:list", "items:read"}})
	if err != nil {
		t.Fatal(err)
	}
	a, err := admin.New(admin.Config{
		BasePath: "/admin", PublicOrigin: "http://127.0.0.1:8080", Development: true,
	}, admin.Dependencies{
		Authenticator: auth, Sessions: sessionmemory.New(sessionmemory.Options{}),
		Authorizer: pol, Audit: memory.New(), Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Register(admin.Resource{
		Name: "items", Label: "Items", Provider: stubProvider{},
		Operations: []admin.Operation{admin.OpList, admin.OpRead},
		Fields:     []admin.Field{{Name: "name", Kind: admin.KindString, List: true, Detail: true}},
	}); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestMountPreservesHostRoutesAndMiddleware(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(func(c *gin.Context) {
		c.Header("X-Host-Middleware", "yes")
		c.Next()
	})
	r.GET("/health", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	r.GET("/v1/items", func(c *gin.Context) { c.JSON(http.StatusOK, gin.H{"items": 1}) })
	if err := Mount(r, newAdmin(t)); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(r)
	defer srv.Close()
	client := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

	resp, err := client.Get(srv.URL + "/health")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.Header.Get("X-Host-Middleware") != "yes" {
		t.Fatalf("host route affected: %d", resp.StatusCode)
	}
	resp, err = client.Get(srv.URL + "/v1/items")
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(body), `"items":1`) {
		t.Fatalf("host JSON route affected: %d %s", resp.StatusCode, body)
	}
	resp, err = client.Get(srv.URL + "/admin/")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/admin/login" {
		t.Fatalf("admin prefix: %d %q", resp.StatusCode, resp.Header.Get("Location"))
	}
	if resp.Header.Get("X-Host-Middleware") != "yes" {
		t.Fatal("host middleware did not run for admin route")
	}
	// Unsupported method reaches core and becomes 405 rather than Gin's 404.
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/admin/r/items", nil)
	resp, err = client.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("method: %d", resp.StatusCode)
	}
}

func TestMountConflicts(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/admin/health", func(c *gin.Context) {})
	if err := Mount(r, newAdmin(t)); err == nil {
		t.Fatal("expected prefix conflict error")
	}
	r2 := gin.New()
	r2.GET("/admin", func(c *gin.Context) {})
	if err := Mount(r2, newAdmin(t)); err == nil {
		t.Fatal("expected exact route conflict error")
	}
	if err := Mount(nil, newAdmin(t)); err == nil {
		t.Fatal("nil engine accepted")
	}
	if err := Mount(r, nil); err == nil {
		t.Fatal("nil admin accepted")
	}
}
