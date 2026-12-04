package validate

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework/core"
)

func testFields() []core.Field {
	return []core.Field{
		{Name: "name", Kind: core.KindString, List: true, Searchable: true, Sortable: true, Filterable: true, Required: true, MaxLength: 10},
		{Name: "count", Kind: core.KindInt, List: true, Sortable: true, Filterable: true},
		{Name: "amount", Kind: core.KindDecimal, List: true, Filterable: true},
		{Name: "enabled", Kind: core.KindBool, List: true, Filterable: true},
		{Name: "state", Kind: core.KindEnum, List: true, Filterable: true, Options: []core.Option{{Value: "active"}, {Value: "disabled"}}},
		{Name: "at", Kind: core.KindDatetime, List: true, Sortable: true, Filterable: true},
		{Name: "uid", Kind: core.KindUUID, List: true},
		{Name: "optional", Kind: core.KindString},
	}
}

func TestParseListDefaultsAndBounds(t *testing.T) {
	p, err := ParseList(url.Values{}, testFields(), core.Sort{Field: "name", Desc: true}, 20, 100)
	if err != nil {
		t.Fatal(err)
	}
	if p.Page != 1 || p.Size != 20 || !p.Sort.Desc || p.Sort.Field != "name" {
		t.Fatalf("unexpected defaults: %#v", p)
	}
	for _, raw := range []string{"page=0", "page=-1", "page=10001", "page=abc", "size=0", "size=101", "size=1.5"} {
		v, _ := url.ParseQuery(raw)
		if _, err := ParseList(v, testFields(), core.Sort{}, 20, 100); err == nil {
			t.Fatalf("%s should fail", raw)
		}
	}
	p, err = ParseList(url.Values{"page": {"3"}, "size": {"5"}}, testFields(), core.Sort{}, 20, 100)
	if err != nil || p.Page != 3 || p.Size != 5 {
		t.Fatalf("paging: %#v %v", p, err)
	}
}

func TestParseListSearchAndSort(t *testing.T) {
	if _, err := ParseList(url.Values{"q": {strings.Repeat("a", 129)}}, testFields(), core.Sort{}, 20, 100); err == nil {
		t.Fatal("long search should fail")
	}
	p, err := ParseList(url.Values{"q": {"  hello  "}}, testFields(), core.Sort{}, 20, 100)
	if err != nil || p.Search != "hello" {
		t.Fatalf("search: %#v %v", p, err)
	}
	for _, raw := range []string{"sort=name&dir=sideways", "sort=unknown", "sort=optional", "dir=asc", "sort=name&sort=count"} {
		v, _ := url.ParseQuery(raw)
		if _, err := ParseList(v, testFields(), core.Sort{}, 20, 100); err == nil {
			t.Fatalf("%s should fail", raw)
		}
	}
	p, err = ParseList(url.Values{"sort": {"count"}, "dir": {"desc"}}, testFields(), core.Sort{}, 20, 100)
	if err != nil || !p.Sort.Desc || p.Sort.Field != "count" {
		t.Fatalf("sort: %#v %v", p, err)
	}
}

func TestParseListFilters(t *testing.T) {
	v := url.Values{
		"f.name.contains": {"a%"},
		"f.count.gte":     {"10"},
		"f.amount.lte":    {"9.99"},
		"f.enabled.eq":    {"true"},
		"f.state.eq":      {"active"},
		"f.at.gte":        {"2026-01-02T03:04:05Z"},
	}
	p, err := ParseList(v, testFields(), core.Sort{}, 20, 100)
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Filters) != 6 {
		t.Fatalf("filters: %#v", p.Filters)
	}
	empty, err := ParseList(url.Values{"f.state.eq": {""}, "f.count.eq": {""}}, testFields(), core.Sort{}, 20, 100)
	if err != nil || len(empty.Filters) != 0 {
		t.Fatalf("empty filters should be ignored: %#v %v", empty, err)
	}
	for _, f := range p.Filters {
		switch f.Field {
		case "count":
			if f.Value != int64(10) {
				t.Fatalf("count type: %T %v", f.Value, f.Value)
			}
		case "enabled":
			if f.Value != true {
				t.Fatal("bool filter")
			}
		case "at":
			if _, ok := f.Value.(time.Time); !ok {
				t.Fatalf("datetime type: %T", f.Value)
			}
		}
	}
	for _, raw := range []string{
		"f.unknown.eq=1", "f.name.gte=1", "f.count.contains=1",
		"f.enabled.eq=yes", "f.state.eq=other", "f.count.eq=1.2", "f.at.eq=not-a-date",
		"f.name.eq=a&f.name.eq=b", "f.bad", "f.name.eq=1&f.name.eq=2", "unexpected=1",
	} {
		v, _ := url.ParseQuery(raw)
		if _, err := ParseList(v, testFields(), core.Sort{}, 20, 100); err == nil {
			t.Fatalf("%s should fail", raw)
		}
	}
}

func TestParseValue(t *testing.T) {
	fields := map[string]core.Field{}
	for _, f := range testFields() {
		fields[f.Name] = f
	}
	ok := []struct {
		field string
		raw   string
		want  any
	}{
		{"name", "abc", "abc"},
		{"count", "-12", int64(-12)},
		{"amount", "0.001", "0.001"},
		{"enabled", "false", false},
		{"state", "disabled", "disabled"},
		{"uid", "550E8400-E29B-41D4-A716-446655440000", "550e8400-e29b-41d4-a716-446655440000"},
	}
	for _, tc := range ok {
		got, err := ParseValue(fields[tc.field], tc.raw)
		if err != nil || got != tc.want {
			t.Fatalf("%s %s: %#v %v", tc.field, tc.raw, got, err)
		}
	}
	tm, err := ParseValue(fields["at"], "2026-01-02T03:04")
	if err != nil || !tm.(time.Time).Equal(time.Date(2026, 1, 2, 3, 4, 0, 0, time.UTC)) {
		t.Fatalf("datetime: %v %v", tm, err)
	}
	bad := []struct{ field, raw string }{
		{"name", strings.Repeat("x", 11)}, {"count", "1.5"}, {"amount", "1e5"},
		{"amount", "01.0"}, {"enabled", "yes"}, {"state", "x"},
		{"at", "yesterday"}, {"uid", "not-a-uuid"},
	}
	for _, tc := range bad {
		if _, err := ParseValue(fields[tc.field], tc.raw); err == nil {
			t.Fatalf("%s=%s should fail", tc.field, tc.raw)
		}
	}
}

func TestParseFormModesAndWhitelist(t *testing.T) {
	fields := []core.Field{
		{Name: "name", Kind: core.KindString, Create: true, Update: true, Required: true, MaxLength: 5},
		{Name: "count", Kind: core.KindInt, Create: true, Update: true},
		{Name: "enabled", Kind: core.KindBool, Create: true, Update: true},
		{Name: "amount", Kind: core.KindDecimal, Create: true, Update: true, Nullable: true},
		{Name: "at", Kind: core.KindDatetime, Create: true, Update: true},
	}
	res, err := ParseForm(url.Values{"name": {"ok"}, "count": {"0"}, "enabled": {"false"}}, fields, ModeCreate)
	if err != nil || len(res.Errors) != 0 {
		t.Fatalf("create: %#v %v", res, err)
	}
	if res.Values["count"] != int64(0) || res.Values["enabled"] != false {
		t.Fatalf("zero values lost: %#v", res.Values)
	}
	if _, err := ParseForm(url.Values{"unknown": {"x"}}, fields, ModeCreate); err == nil {
		t.Fatal("unknown field accepted")
	}
	if _, err := ParseForm(url.Values{"name": {"a", "b"}}, fields, ModeCreate); err == nil {
		t.Fatal("repeated values accepted")
	}
	// Update only validates submitted fields.
	res, err = ParseForm(url.Values{"name": {""}}, fields, ModeUpdate)
	if err != nil || res.Errors["name"] == "" {
		t.Fatalf("update required empty: %#v %v", res, err)
	}
	res, err = ParseForm(url.Values{}, fields, ModeUpdate)
	if err != nil || len(res.Errors) != 0 || len(res.Values) != 0 {
		t.Fatalf("update empty: %#v %v", res, err)
	}
	// Create requires fields.
	res, err = ParseForm(url.Values{}, fields, ModeCreate)
	if err != nil || res.Errors["name"] == "" {
		t.Fatalf("create required: %#v %v", res, err)
	}
	// Null marker semantics.
	res, err = ParseForm(url.Values{"amount": {"1.0"}, "_null.amount": {"1"}}, fields, ModeCreate)
	if err == nil {
		t.Fatal("null plus value accepted")
	}
	res, err = ParseForm(url.Values{"_null.amount": {"1"}, "name": {"x"}}, fields, ModeCreate)
	if err != nil || !res.Nulls["amount"] || res.Values["amount"] != nil {
		t.Fatalf("null marker: %#v %v", res, err)
	}
	res, err = ParseForm(url.Values{"_null.name": {"1"}}, fields, ModeCreate)
	if err == nil {
		t.Fatal("null on non-nullable field accepted")
	}
	// Invalid typed value is a field error, not a panic.
	res, err = ParseForm(url.Values{"name": {"x"}, "count": {"nope"}, "enabled": {"maybe"}}, fields, ModeCreate)
	if err != nil || res.Errors["count"] == "" || res.Errors["enabled"] == "" {
		t.Fatalf("typed errors: %#v %v", res, err)
	}
	if res.Raw["count"] != "nope" {
		t.Fatal("raw values not preserved")
	}
}

func FuzzParseList(f *testing.F) {
	f.Add("page=1&size=20&q=x&sort=name&dir=desc&f.name.eq=a")
	f.Add("page=99999999999999999999&f.count.gte=-1")
	f.Fuzz(func(t *testing.T, raw string) {
		v, err := url.ParseQuery(raw)
		if err != nil {
			return
		}
		_, _ = ParseList(v, testFields(), core.Sort{}, 20, 100)
	})
}

func FuzzParseForm(f *testing.F) {
	f.Add("name=a&count=1&enabled=true")
	f.Add("_null.amount=1&name=x")
	f.Fuzz(func(t *testing.T, raw string) {
		v, err := url.ParseQuery(raw)
		if err != nil {
			return
		}
		fields := []core.Field{
			{Name: "name", Kind: core.KindString, Create: true, Update: true, Required: true},
			{Name: "count", Kind: core.KindInt, Create: true, Update: true},
			{Name: "enabled", Kind: core.KindBool, Create: true, Update: true},
			{Name: "amount", Kind: core.KindDecimal, Create: true, Update: true, Nullable: true},
		}
		_, _ = ParseForm(v, fields, ModeCreate)
	})
}
