package admin

import (
	"context"
	"net/http"
	"testing"

	"github.com/xingtianwuganqi/go-admin-framework/audit/memory"
	"github.com/xingtianwuganqi/go-admin-framework/authn"
	"github.com/xingtianwuganqi/go-admin-framework/policy/static"
	sessionmemory "github.com/xingtianwuganqi/go-admin-framework/session/memory"
)

type testProvider struct{}

func (testProvider) Capabilities() []Operation { return []Operation{OpList, OpRead} }
func (testProvider) List(context.Context, ListQuery) (ListResult, error) {
	return ListResult{}, nil
}
func (testProvider) Get(context.Context, string, []string) (Record, error) {
	return Record{}, ErrNotFound
}
func (testProvider) Create(context.Context, Mutation) (Record, error) {
	return Record{}, ErrUnsupported
}
func (testProvider) Update(context.Context, string, Mutation) (Record, error) {
	return Record{}, ErrUnsupported
}
func (testProvider) Delete(context.Context, string, string) error { return ErrUnsupported }

func testDeps(t *testing.T) Dependencies {
	t.Helper()
	hash, err := authn.HashPassword("password-12345")
	if err != nil {
		t.Fatal(err)
	}
	auth, err := authn.NewStatic([]authn.Account{{ID: "a", Username: "a", PasswordHash: hash, Roles: []string{"r"}}})
	if err != nil {
		t.Fatal(err)
	}
	pol, err := static.New(map[string][]string{"r": {"items:list"}})
	if err != nil {
		t.Fatal(err)
	}
	return Dependencies{
		Authenticator: auth, Sessions: sessionmemory.New(sessionmemory.Options{}),
		Authorizer: pol, Audit: memory.New(),
	}
}

func testConfig() Config {
	return Config{BasePath: "/admin", PublicOrigin: "http://127.0.0.1:8080", Development: true}
}

func testResource() Resource {
	return Resource{
		Name: "items", Label: "Items", Provider: testProvider{},
		Operations: []Operation{OpList, OpRead},
		Fields:     []Field{{Name: "name", Kind: KindString, List: true, Detail: true}},
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{BasePath: "bad", PublicOrigin: "https://example.com"}, testDeps(t)); err == nil {
		t.Fatal("invalid config accepted")
	}
	cases := []func(*Dependencies){
		func(d *Dependencies) { d.Authenticator = nil },
		func(d *Dependencies) { d.Sessions = nil },
		func(d *Dependencies) { d.Authorizer = nil },
		func(d *Dependencies) { d.Audit = nil },
	}
	for i, mutate := range cases {
		d := testDeps(t)
		mutate(&d)
		if _, err := New(testConfig(), d); err == nil {
			t.Fatalf("case %d: missing dependency accepted", i)
		}
	}
	a, err := New(testConfig(), testDeps(t))
	if err != nil {
		t.Fatal(err)
	}
	if a.Config().Title != "Admin" || a.Config().BasePath != "/admin" {
		t.Fatalf("config: %#v", a.Config())
	}
}

func TestRegisterFreezeAndHandler(t *testing.T) {
	a, err := New(testConfig(), testDeps(t))
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Register(testResource()); err != nil {
		t.Fatal(err)
	}
	if err := a.Register(testResource()); err == nil {
		t.Fatal("duplicate resource accepted")
	}
	if err := a.RegisterDashboard(Dashboard{Cards: func(context.Context, Principal) ([]StatCard, error) { return nil, nil }}); err != nil {
		t.Fatal(err)
	}
	h1, err := a.Handler()
	if err != nil {
		t.Fatal(err)
	}
	h2, err := a.Handler()
	if err != nil || h1 != h2 {
		t.Fatal("Handler should be stable")
	}
	if _, ok := h1.(http.Handler); !ok {
		t.Fatal("not a handler")
	}
	if err := a.Register(testResource()); err == nil {
		t.Fatal("registration after freeze accepted")
	}
	if _, err := (*Admin)(nil).Handler(); err == nil {
		t.Fatal("nil receiver accepted")
	}
}
