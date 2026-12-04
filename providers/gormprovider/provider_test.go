package gormprovider

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xingtianwuganqi/go-admin-framework/core"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

type compositeModel struct {
	A string `gorm:"primaryKey"`
	B string `gorm:"primaryKey"`
}

type testUser struct {
	ID        uint   `gorm:"primaryKey"`
	Email     string `gorm:"type:varchar(255);uniqueIndex;not null"`
	Status    string
	Age       int
	Active    bool
	Balance   string
	Secret    string
	Note      *string
	CreatedAt time.Time
	Version   int
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	name := fmt.Sprintf("file:test-%d?mode=memory&cache=shared", time.Now().UnixNano())
	db, err := gorm.Open(sqlite.Open(name), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if err := db.AutoMigrate(&testUser{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return db
}

func newTestProvider(t *testing.T) (*Provider, *gorm.DB) {
	t.Helper()
	db := newTestDB(t)
	p, err := New(db, Mapping{
		Model:        &testUser{},
		PrimaryKey:   "ID",
		VersionField: "Version",
		Fields: map[string]string{
			"email": "Email", "status": "Status", "age": "Age",
			"active": "Active", "balance": "Balance", "created_at": "CreatedAt", "note": "Note",
		},
		WritableOperations: []core.Operation{core.OpCreate, core.OpUpdate, core.OpDelete},
		AllowSoftDelete:    true,
	})
	if err != nil {
		t.Fatalf("provider: %v", err)
	}
	return p, db
}

func TestCreateGetProjectionAndZeroValues(t *testing.T) {
	p, db := newTestProvider(t)
	ctx := context.Background()
	created, err := p.Create(ctx, core.Mutation{Values: map[string]any{
		"email": "a@example.com", "status": "active", "age": int64(0),
		"active": false, "balance": "0", "created_at": time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
		"note": nil,
	}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.ID == "" {
		t.Fatal("expected id")
	}
	got, err := p.Get(ctx, created.ID, []string{"email", "age", "active", "balance"})
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Values["email"] != "a@example.com" || got.Values["active"] != false {
		t.Fatalf("unexpected values: %#v", got.Values)
	}
	if _, ok := got.Values["status"]; ok {
		t.Fatal("projection leaked a non-requested field")
	}
	if _, ok := got.Values["note"]; ok {
		t.Fatal("projection leaked a non-requested nullable field")
	}
	var stored testUser
	if err := db.First(&stored, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Age != 0 || stored.Active || stored.Balance != "0" {
		t.Fatalf("zero values were not preserved: %#v", stored)
	}
	if stored.Note != nil {
		t.Fatalf("nullable field should be NULL, got %q", *stored.Note)
	}
	// A nullable pointer field can be set and then cleared.
	note := "hello"
	if _, err := p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"note": note}, Version: created.Version}); err != nil {
		t.Fatalf("set nullable: %v", err)
	}
	got, err = p.Get(ctx, created.ID, []string{"note"})
	if err != nil || got.Values["note"] != "hello" {
		t.Fatalf("nullable set: %#v %v", got, err)
	}
	if _, err := p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"note": nil}, Version: "1"}); err != nil {
		t.Fatalf("clear nullable: %v", err)
	}
	got, err = p.Get(ctx, created.ID, []string{"note"})
	if err != nil || got.Values["note"] != nil {
		t.Fatalf("nullable clear: %#v %v", got, err)
	}
}

func TestListSearchSortFilterAndTotal(t *testing.T) {
	p, _ := newTestProvider(t)
	ctx := context.Background()
	for i, email := range []string{"alpha@example.com", "a%b@example.com", "axb@example.com", "beta@example.com"} {
		_, err := p.Create(ctx, core.Mutation{Values: map[string]any{
			"email": email, "status": "active", "age": int64(20 + i), "active": true, "balance": "1",
		}})
		if err != nil {
			t.Fatalf("create %d: %v", i, err)
		}
	}
	res, err := p.List(ctx, core.ListQuery{
		Page: 1, PageSize: 2, SelectFields: []string{"email", "age"},
		SearchFields: []string{"email"}, Search: "%", Sort: core.Sort{Field: "age", Desc: true},
	})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if res.Total != 1 {
		t.Fatalf("expected literal %% search to match 1 row, got %d", res.Total)
	}
	if len(res.Rows) != 1 || res.Rows[0].Values["email"] != "a%b@example.com" {
		t.Fatalf("unexpected rows: %#v", res.Rows)
	}
	res, err = p.List(ctx, core.ListQuery{
		Page: 1, PageSize: 2, SelectFields: []string{"email", "age"},
		Sort:    core.Sort{Field: "age", Desc: true},
		Filters: []core.Filter{{Field: "age", Operator: "gte", Value: int64(21)}},
	})
	if err != nil {
		t.Fatalf("filter list: %v", err)
	}
	if res.Total != 3 {
		t.Fatalf("expected 3 filtered rows, got %d", res.Total)
	}
	if len(res.Rows) != 2 || formatScalar(res.Rows[0].Values["age"]) != "23" {
		t.Fatalf("unexpected first page: %#v", res.Rows)
	}
	// Stable pagination with primary key tie-breaker.
	all, err := p.List(ctx, core.ListQuery{Page: 1, PageSize: 100, SelectFields: []string{"email", "age"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Rows) != 4 {
		t.Fatalf("expected 4 rows, got %d", len(all.Rows))
	}
	for i := 1; i < len(all.Rows); i++ {
		if all.Rows[i-1].ID == all.Rows[i].ID {
			t.Fatal("duplicate ids")
		}
	}
}

func TestUpdateVersionConflictAndNoOp(t *testing.T) {
	p, db := newTestProvider(t)
	ctx := context.Background()
	created, err := p.Create(ctx, core.Mutation{Values: map[string]any{
		"email": "u@example.com", "status": "active", "age": int64(30), "active": true, "balance": "1",
	}})
	if err != nil {
		t.Fatal(err)
	}
	if created.Version != "0" {
		t.Fatalf("expected version 0, got %q", created.Version)
	}
	updated, err := p.Update(ctx, created.ID, core.Mutation{
		Values: map[string]any{"status": "disabled"}, Version: created.Version,
		ReturnFields: []string{"status"},
	})
	if err != nil {
		t.Fatalf("update: %v", err)
	}
	if updated.Values["status"] != "disabled" || updated.Version != "1" {
		t.Fatalf("unexpected update result: %#v", updated)
	}
	_, err = p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"active": false}, Version: "0"})
	if !errors.Is(err, core.ErrConflict) {
		t.Fatalf("expected conflict, got %v", err)
	}
	// MySQL reports 0 affected rows for a no-op; SQLite reports 1, both must succeed.
	if _, err := p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"status": "disabled"}, Version: "1"}); err != nil {
		t.Fatalf("no-op update: %v", err)
	}
	var stored testUser
	if err := db.First(&stored, created.ID).Error; err != nil {
		t.Fatal(err)
	}
	if stored.Status != "disabled" {
		t.Fatalf("unexpected stored status %q", stored.Status)
	}
}

func TestUniqueConflict(t *testing.T) {
	p, _ := newTestProvider(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		_, err := p.Create(ctx, core.Mutation{Values: map[string]any{"email": "dup@example.com", "status": "active"}})
		if i == 0 && err != nil {
			t.Fatal(err)
		}
		if i == 1 && !errors.Is(err, core.ErrConflict) {
			t.Fatalf("expected conflict, got %v", err)
		}
	}
}

func TestSoftDelete(t *testing.T) {
	p, db := newTestProvider(t)
	ctx := context.Background()
	created, err := p.Create(ctx, core.Mutation{Values: map[string]any{"email": "del@example.com"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.Delete(ctx, created.ID, created.Version); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := p.Get(ctx, created.ID, []string{"email"}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected not found, got %v", err)
	}
	var count int64
	if err := db.Unscoped().Model(&testUser{}).Where("id = ?", created.ID).Count(&count).Error; err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("expected soft-deleted row to remain, count=%d", count)
	}
}

func TestMappingValidation(t *testing.T) {
	db := newTestDB(t)
	if _, err := New(db, Mapping{Model: &compositeModel{}, Fields: map[string]string{"a": "A"}}); err == nil {
		t.Fatal("composite primary key accepted")
	}
	cases := []struct {
		name string
		m    Mapping
	}{
		{"unknown field", Mapping{Model: &testUser{}, Fields: map[string]string{"nope": "Nope"}}},
		{"primary key mapped", Mapping{Model: &testUser{}, Fields: map[string]string{"id": "ID"}}},
		{"secret not mapped", Mapping{Model: &testUser{}, Fields: map[string]string{"ok": "Email"}, WritableOperations: []core.Operation{core.OpCreate}, VersionField: "Email"}},
		{"hard delete", Mapping{Model: &testUser{}, Fields: map[string]string{"x": "Email"}, WritableOperations: []core.Operation{core.OpDelete}}},
		{"no fields", Mapping{Model: &testUser{}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := New(db, tc.m); err == nil {
				t.Fatal("expected error")
			}
		})
	}
	if _, err := New(db, Mapping{Model: &testUser{}, PrimaryKey: "Wrong", Fields: map[string]string{"x": "Email"}}); err == nil {
		t.Fatal("expected primary key mismatch error")
	}
}

func TestKindValidationAndContext(t *testing.T) {
	p, _ := newTestProvider(t)
	if err := p.ValidateFields([]core.Field{{Name: "age", Kind: core.KindString}}); err == nil {
		t.Fatal("expected kind mismatch")
	}
	if err := p.ValidateFields([]core.Field{{Name: "age", Kind: core.KindInt}}); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
	if err := p.ValidateFields([]core.Field{{Name: "note", Kind: core.KindString, Nullable: true}}); err != nil {
		t.Fatalf("nullable pointer: %v", err)
	}
	if err := p.ValidateFields([]core.Field{{Name: "email", Kind: core.KindString, Nullable: true}}); err == nil {
		t.Fatal("nullable non-pointer mapping should fail")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := p.List(ctx, core.ListQuery{Page: 1, PageSize: 10}); !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context cancellation, got %v", err)
	}
	if _, err := p.Get(context.Background(), "not-an-int", []string{"email"}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected not found for malformed id, got %v", err)
	}
	if _, err := p.Get(context.Background(), strings.Repeat("1", 129), []string{"email"}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("expected not found for oversized id, got %v", err)
	}
}
