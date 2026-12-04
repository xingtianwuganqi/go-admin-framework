package registry

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

type dummyProvider struct {
	caps   []core.Operation
	fields []core.Field
}

func (d *dummyProvider) Capabilities() []core.Operation { return d.caps }
func (d *dummyProvider) ValidateFields(fields []core.Field) error {
	d.fields = fields
	return nil
}
func (d *dummyProvider) List(context.Context, core.ListQuery) (core.ListResult, error) {
	return core.ListResult{}, nil
}
func (d *dummyProvider) Get(context.Context, string, []string) (core.Record, error) {
	return core.Record{}, nil
}
func (d *dummyProvider) Create(context.Context, core.Mutation) (core.Record, error) {
	return core.Record{}, nil
}
func (d *dummyProvider) Update(context.Context, string, core.Mutation) (core.Record, error) {
	return core.Record{}, nil
}
func (d *dummyProvider) Delete(context.Context, string, string) error { return nil }

func allCaps() []core.Operation {
	return []core.Operation{core.OpList, core.OpRead, core.OpCreate, core.OpUpdate, core.OpDelete}
}

func validResource() core.Resource {
	return core.Resource{
		Name: "users", Label: "Users", Group: "Accounts",
		Provider:   &dummyProvider{caps: allCaps()},
		Operations: []core.Operation{core.OpList, core.OpRead, core.OpCreate, core.OpUpdate, core.OpDelete},
		Fields: []core.Field{
			{Name: "email", Label: "Email", Kind: core.KindString, List: true, Detail: true, Create: true, Update: true, Searchable: true, Sortable: true, Filterable: true, Required: true},
			{Name: "status", Kind: core.KindEnum, List: true, Detail: true, Create: true, Update: true, Filterable: true,
				Options: []core.Option{{Value: "active", Label: "Active"}}},
		},
		DefaultSort: core.Sort{Field: "email"},
	}
}

func TestRegisterFreezeDeepCopyAndSort(t *testing.T) {
	r := New()
	res := validResource()
	if err := r.Register(res); err != nil {
		t.Fatal(err)
	}
	res.Fields[0].Label = "MUTATED"
	res.Fields[1].Options[0].Label = "MUTATED"
	d, ok := r.Lookup("users")
	if !ok {
		t.Fatal("lookup failed")
	}
	if d.Fields()[0].Label != "Email" || d.Fields()[1].Options[0].Label != "Active" {
		t.Fatal("registry did not deep copy input")
	}
	out := d.Fields()
	out[0].Label = "OTHER"
	out[1].Options[0].Label = "OTHER"
	if d.Fields()[0].Label != "Email" || d.Fields()[1].Options[0].Label != "Active" {
		t.Fatal("registry exposed internal storage")
	}
	if err := r.Register(validResource()); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected duplicate, got %v", err)
	}
	r.Freeze()
	if !r.Frozen() {
		t.Fatal("not frozen")
	}
	if err := r.Register(core.Resource{Name: "other"}); !errors.Is(err, ErrFrozen) {
		t.Fatalf("expected frozen, got %v", err)
	}
}

func TestListStableOrdering(t *testing.T) {
	r := New()
	for _, res := range []core.Resource{
		{Name: "zeta", Label: "Zeta", Group: "B", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "alpha", Label: "Alpha", Group: "B", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "beta", Label: "Beta", Group: "A", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}},
	} {
		if err := r.Register(res); err != nil {
			t.Fatal(err)
		}
	}
	list := r.List()
	if list[0].Name() != "beta" || list[1].Name() != "alpha" || list[2].Name() != "zeta" {
		t.Fatalf("unexpected order: %s %s %s", list[0].Name(), list[1].Name(), list[2].Name())
	}
}

func TestRegistrationValidation(t *testing.T) {
	cases := []core.Resource{
		{Name: "Bad Name", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "login", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "id", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "secret", Kind: core.KindString, Searchable: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true, Update: true}}, Operations: []core.Operation{core.OpList, core.OpRead, core.OpUpdate}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true, Required: true, Nullable: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindEnum, List: true}}, Operations: []core.Operation{core.OpList}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true, Options: []core.Option{{Value: "x"}}}}, Operations: []core.Operation{core.OpList}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpUpdate}},
		{Name: "users", Provider: &dummyProvider{caps: []core.Operation{core.OpList}}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true, Create: true}}, Operations: []core.Operation{core.OpList, core.OpCreate}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList}, DefaultSort: core.Sort{Field: "nope"}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList},
			Actions: []core.Action{{Name: "boom", Label: "Boom"}}},
		{Name: "users", Provider: &dummyProvider{caps: allCaps()}, Fields: []core.Field{{Name: "a", Kind: core.KindString, List: true}}, Operations: []core.Operation{core.OpList},
			Actions: []core.Action{{Name: "a", Handler: func(context.Context, core.ActionInput) (core.ActionResult, error) { return core.ActionResult{}, nil }}}},
	}
	for i, res := range cases {
		if err := New().Register(res); err == nil {
			t.Fatalf("case %d should fail", i)
		}
	}
}

func TestProviderFieldValidationAndDashboard(t *testing.T) {
	p := &dummyProvider{caps: allCaps()}
	r := New()
	res := validResource()
	res.Provider = p
	if err := r.Register(res); err != nil {
		t.Fatal(err)
	}
	if len(p.fields) != len(res.Fields) {
		t.Fatal("provider validator was not called with all fields")
	}
	if err := r.RegisterDashboard(core.Dashboard{Cards: func(context.Context, core.Principal) ([]core.StatCard, error) {
		return nil, nil
	}}); err != nil {
		t.Fatal(err)
	}
	if err := r.RegisterDashboard(core.Dashboard{Cards: func(context.Context, core.Principal) ([]core.StatCard, error) {
		return nil, nil
	}}); !errors.Is(err, ErrDuplicate) {
		t.Fatalf("expected duplicate dashboard, got %v", err)
	}
	if _, ok := r.Dashboard(); !ok {
		t.Fatal("dashboard missing")
	}
}

func TestConcurrentLookupAfterFreeze(t *testing.T) {
	r := New()
	if err := r.Register(validResource()); err != nil {
		t.Fatal(err)
	}
	r.Freeze()
	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			d, ok := r.Lookup("users")
			if !ok {
				t.Error("missing")
				return
			}
			_ = d.Fields()
			_ = r.List()
		}()
	}
	wg.Wait()
}
