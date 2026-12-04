package gormprovider

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework/core"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// TestMySQLProviderIntegration is skipped unless ADMIN_MYSQL_DSN points at a
// disposable MySQL 8 database. CI supplies one through make test-mysql.
func TestMySQLProviderIntegration(t *testing.T) {
	dsn := os.Getenv("ADMIN_MYSQL_DSN")
	if dsn == "" {
		t.Skip("ADMIN_MYSQL_DSN is not set")
	}
	db, err := gorm.Open(mysql.Open(dsn), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		t.Fatalf("mysql: %v", err)
	}
	if err := db.Migrator().DropTable(&testUser{}); err != nil {
		t.Fatalf("drop: %v", err)
	}
	t.Cleanup(func() { _ = db.Migrator().DropTable(&testUser{}) })
	if err := db.AutoMigrate(&testUser{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	p, err := New(db, Mapping{
		Model:        &testUser{},
		PrimaryKey:   "ID",
		VersionField: "Version",
		Fields: map[string]string{
			"email": "Email", "status": "Status", "age": "Age",
			"active": "Active", "balance": "Balance", "created_at": "CreatedAt",
		},
		WritableOperations: []core.Operation{core.OpCreate, core.OpUpdate, core.OpDelete},
		AllowSoftDelete:    true,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	created, err := p.Create(ctx, core.Mutation{Values: map[string]any{
		"email": "mysql@example.com", "status": "active", "age": int64(0),
		"active": false, "balance": "0.00", "created_at": time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC),
	}})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if created.Version != "0" {
		t.Fatalf("version=%q", created.Version)
	}
	// Literal wildcard search must be escaped, not interpreted as a predicate.
	if _, err := p.Create(ctx, core.Mutation{Values: map[string]any{"email": "a%b@example.com", "status": "active", "balance": "1", "age": int64(5)}}); err != nil {
		t.Fatal(err)
	}
	res, err := p.List(ctx, core.ListQuery{
		Page: 1, PageSize: 10, SelectFields: []string{"email"},
		SearchFields: []string{"email"}, Search: "%",
	})
	if err != nil || res.Total != 1 {
		t.Fatalf("search escape: total=%d err=%v", res.Total, err)
	}
	// Filter + count.
	res, err = p.List(ctx, core.ListQuery{
		Page: 1, PageSize: 10, SelectFields: []string{"email"},
		Filters: []core.Filter{{Field: "age", Operator: "gte", Value: int64(0)}},
	})
	if err != nil || res.Total != 2 {
		t.Fatalf("filter: total=%d err=%v", res.Total, err)
	}
	// Versioned update and stale conflict.
	updated, err := p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"status": "disabled"}, Version: "0"})
	if err != nil || updated.Version != "1" {
		t.Fatalf("update: %#v %v", updated, err)
	}
	if _, err := p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"status": "active"}, Version: "0"}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("stale update: %v", err)
	}
	// MySQL reports zero affected rows for a no-op update; it must not be a conflict.
	noop, err := p.Update(ctx, created.ID, core.Mutation{Values: map[string]any{"status": "disabled"}, Version: "1"})
	if err != nil {
		t.Fatalf("no-op update: %v", err)
	}
	if noop.Version != "2" {
		t.Fatalf("no-op update version=%q", noop.Version)
	}
	// Unique constraint mapping.
	if _, err := p.Create(ctx, core.Mutation{Values: map[string]any{"email": "mysql@example.com"}}); !errors.Is(err, core.ErrConflict) {
		t.Fatalf("duplicate: %v", err)
	}
	// Soft delete.
	if err := p.Delete(ctx, created.ID, "2"); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := p.Get(ctx, created.ID, []string{"email"}); !errors.Is(err, core.ErrNotFound) {
		t.Fatalf("deleted get: %v", err)
	}
	var n int64
	if err := db.Unscoped().Model(&testUser{}).Where("id = ?", created.ID).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	if n != 1 {
		t.Fatalf("expected soft delete, count=%d", n)
	}
}
