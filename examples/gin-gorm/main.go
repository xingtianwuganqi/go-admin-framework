// Command gin-gorm demonstrates Gin + GORM with writable resources, optimistic
// concurrency, soft delete and a host-service action.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/xingtianwuganqi/go-admin-framework"
	"github.com/xingtianwuganqi/go-admin-framework/adapters/ginadapter"
	auditslog "github.com/xingtianwuganqi/go-admin-framework/audit/slog"
	"github.com/xingtianwuganqi/go-admin-framework/authn"
	"github.com/xingtianwuganqi/go-admin-framework/policy/static"
	"github.com/xingtianwuganqi/go-admin-framework/providers/gormprovider"
	"github.com/xingtianwuganqi/go-admin-framework/session/memory"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type User struct {
	ID        uint   `gorm:"primaryKey"`
	Email     string `gorm:"uniqueIndex;not null"`
	Name      string `gorm:"not null"`
	Status    string `gorm:"index"`
	Plan      string
	Verified  bool
	CreatedAt time.Time `gorm:"index"`
	Version   int
	DeletedAt gorm.DeletedAt `gorm:"index"`
}

type ActionLog struct {
	ID        uint   `gorm:"primaryKey"`
	Key       string `gorm:"uniqueIndex;size:128;not null"`
	UserID    uint
	ActorID   string
	Reason    string
	CreatedAt time.Time
}

type userService struct {
	db *gorm.DB
}

func (s *userService) VerifyUser(ctx context.Context, id uint, actorID, reason, key string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" || len(reason) > 500 {
		return admin.ErrValidation
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var prior ActionLog
		if err := tx.Where("key = ?", key).First(&prior).Error; err == nil {
			return nil // already processed
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var u User
		if err := tx.First(&u, id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return admin.ErrNotFound
			}
			return err
		}
		if u.Verified {
			return admin.ErrConflict
		}
		if err := tx.Create(&ActionLog{Key: key, UserID: id, ActorID: actorID, Reason: reason, CreatedAt: time.Now().UTC()}).Error; err != nil {
			return admin.ErrConflict
		}
		return tx.Model(&User{}).Where("id = ? AND verified = ?", id, false).
			Updates(map[string]any{"verified": true, "version": gorm.Expr("version + 1")}).Error
	})
}

func verifyAction(service *userService) admin.ActionHandler {
	return func(ctx context.Context, in admin.ActionInput) (admin.ActionResult, error) {
		reason, _ := in.Values["reason"].(string)
		id, err := strconv.ParseUint(in.RecordID, 10, 64)
		if err != nil {
			return admin.ActionResult{}, admin.ErrNotFound
		}
		if err := service.VerifyUser(ctx, uint(id), in.Actor.ID, reason, in.IdempotencyKey); err != nil {
			return admin.ActionResult{}, err
		}
		return admin.ActionResult{Message: "User verified through the host service."}, nil
	}
}

func main() {
	hashPassword := flag.String("hash", "", "print a bcrypt hash for the given password and exit")
	flag.Parse()
	if *hashPassword != "" {
		hash, err := authn.HashPassword(*hashPassword)
		if err != nil {
			fmt.Fprintln(os.Stderr, "hash:", err)
			os.Exit(1)
		}
		fmt.Println(hash)
		return
	}
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	passwordHash := os.Getenv("ADMIN_PASSWORD_HASH")
	if passwordHash == "" {
		fmt.Fprintln(os.Stderr, `ADMIN_PASSWORD_HASH is required. Generate one with:
  go run ./examples/gin-gorm -hash 'choose-a-strong-password'
then run:
  ADMIN_PASSWORD_HASH='$2a$...' go run ./examples/gin-gorm`)
		os.Exit(2)
	}
	dbPath := envOr("ADMIN_DB_PATH", "demo-gin-gorm.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
	if err != nil {
		logger.Error("open database", "error", err)
		os.Exit(1)
	}
	if err := db.AutoMigrate(&User{}, &ActionLog{}); err != nil { // host owns migrations
		logger.Error("migrate", "error", err)
		os.Exit(1)
	}
	seed(db)
	service := &userService{db: db}

	username := envOr("ADMIN_USERNAME", "admin")
	roles := strings.Split(envOr("ADMIN_ROLES", "admin"), ",")
	auth, err := authn.NewStatic([]authn.Account{{
		ID: "demo-admin", Username: username, DisplayName: "Demo Admin",
		PasswordHash: passwordHash, Roles: roles,
	}})
	if err != nil {
		logger.Error("configure authenticator", "error", err)
		os.Exit(1)
	}
	policy, err := static.New(map[string][]string{
		"admin": {
			"users:list", "users:read", "users:create", "users:update", "users:delete",
			"users:action:verify-user",
		},
		"viewer": {"users:list", "users:read"},
	})
	if err != nil {
		logger.Error("configure policy", "error", err)
		os.Exit(1)
	}

	provider, err := gormprovider.New(db, gormprovider.Mapping{
		Model: &User{}, PrimaryKey: "ID", VersionField: "Version",
		Fields: map[string]string{
			"email": "Email", "name": "Name", "status": "Status",
			"plan": "Plan", "verified": "Verified", "created_at": "CreatedAt",
		},
		WritableOperations: []admin.Operation{admin.OpCreate, admin.OpUpdate, admin.OpDelete},
		AllowSoftDelete:    true,
	})
	if err != nil {
		logger.Error("configure provider", "error", err)
		os.Exit(1)
	}
	origin := envOr("ADMIN_PUBLIC_ORIGIN", "http://127.0.0.1:8081")
	addr := envOr("ADMIN_ADDR", "127.0.0.1:8081")
	a, err := admin.New(admin.Config{
		Title: "Account Console", BasePath: "/admin", PublicOrigin: origin,
		Development: strings.HasPrefix(origin, "http://"), DefaultPageSize: 20, MaxPageSize: 100,
	}, admin.Dependencies{
		Authenticator: auth, Sessions: memory.New(memory.Options{MaxSessions: 5000}),
		Authorizer: policy, Audit: auditslog.New(logger), Logger: logger,
	})
	if err != nil {
		logger.Error("configure admin", "error", err)
		os.Exit(1)
	}
	if err := a.Register(admin.Resource{
		Name: "users", Label: "Users", Group: "Accounts",
		Description: "Synthetic host users. Writes use a version column; deletes are soft.",
		Provider:    provider,
		Operations:  []admin.Operation{admin.OpList, admin.OpRead, admin.OpCreate, admin.OpUpdate, admin.OpDelete},
		Fields: []admin.Field{
			{Name: "email", Label: "Email", Kind: admin.KindString, List: true, Detail: true, Create: true, Update: true, Searchable: true, Sortable: true, Filterable: true, Required: true, MaxLength: 160},
			{Name: "name", Label: "Name", Kind: admin.KindString, List: true, Detail: true, Create: true, Update: true, Searchable: true, Sortable: true, Required: true, MaxLength: 120},
			{Name: "status", Label: "Status", Kind: admin.KindEnum, List: true, Detail: true, Create: true, Update: true, Filterable: true,
				Options: []admin.Option{{Value: "active", Label: "Active"}, {Value: "disabled", Label: "Disabled"}, {Value: "pending", Label: "Pending"}}},
			{Name: "plan", Label: "Plan", Kind: admin.KindEnum, List: true, Detail: true, Create: true, Update: true, Filterable: true,
				Options: []admin.Option{{Value: "free", Label: "Free"}, {Value: "pro", Label: "Pro"}, {Value: "team", Label: "Team"}}},
			{Name: "verified", Label: "Verified", Kind: admin.KindBool, List: true, Detail: true, Create: true, Update: true, Filterable: true},
			{Name: "created_at", Label: "Created", Kind: admin.KindDatetime, List: true, Detail: true, Create: true, Sortable: true},
		},
		DefaultSort: admin.Sort{Field: "created_at", Desc: true},
		Actions: []admin.Action{{
			Name: "verify-user", Label: "Verify user",
			ConfirmMessage: "This calls the host user service inside a database transaction and writes an action log.",
			Fields:         []admin.Field{{Name: "reason", Label: "Reason", Kind: admin.KindText, Required: true, MaxLength: 500}},
			Handler:        verifyAction(service),
		}},
	}); err != nil {
		logger.Error("register resource", "error", err)
		os.Exit(1)
	}
	if err := a.RegisterDashboard(admin.Dashboard{Cards: func(ctx context.Context, actor admin.Principal) ([]admin.StatCard, error) {
		ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		var total, verified, disabled int64
		if err := db.WithContext(ctx).Model(&User{}).Count(&total).Error; err != nil {
			return nil, err
		}
		if err := db.WithContext(ctx).Model(&User{}).Where("verified = ?", true).Count(&verified).Error; err != nil {
			return nil, err
		}
		if err := db.WithContext(ctx).Model(&User{}).Where("status = ?", "disabled").Count(&disabled).Error; err != nil {
			return nil, err
		}
		return []admin.StatCard{
			{Label: "Users", Value: strconv.FormatInt(total, 10), Description: "Soft-deleted excluded"},
			{Label: "Verified", Value: strconv.FormatInt(verified, 10)},
			{Label: "Disabled", Value: strconv.FormatInt(disabled, 10)},
		}, nil
	}}); err != nil {
		logger.Error("register dashboard", "error", err)
		os.Exit(1)
	}

	gin.SetMode(gin.ReleaseMode)
	gin.DefaultWriter = io.Discard
	router := gin.New()
	router.Use(gin.Recovery())
	router.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok\n") })
	if err := ginadapter.Mount(router, a); err != nil {
		logger.Error("mount admin", "error", err)
		os.Exit(1)
	}
	server := &http.Server{
		Addr: addr, Handler: router,
		ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second,
		WriteTimeout: 30 * time.Second, IdleTimeout: 60 * time.Second,
	}
	go func() {
		logger.Info("demo listening", "url", origin+"/admin/", "addr", addr, "database", dbPath)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			logger.Error("serve", "error", err)
			os.Exit(1)
		}
	}()
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		logger.Error("shutdown", "error", err)
	}
}

func seed(db *gorm.DB) {
	var count int64
	if err := db.Model(&User{}).Count(&count).Error; err != nil || count > 0 {
		return
	}
	names := []string{"Ada Lovelace", "Grace Hopper", "Alan Turing", "Katherine Johnson", "Linus Torvalds", "Margaret Hamilton", "Dennis Ritchie", "Barbara Liskov", "Ken Thompson", "Radia Perlman"}
	statuses := []string{"active", "active", "pending", "disabled"}
	plans := []string{"free", "pro", "team"}
	now := time.Now().UTC()
	for i := 0; i < 24; i++ {
		db.Create(&User{
			Email:     fmt.Sprintf("user%02d@example.com", i+1),
			Name:      names[i%len(names)],
			Status:    statuses[i%len(statuses)],
			Plan:      plans[i%len(plans)],
			Verified:  i%3 != 0,
			CreatedAt: now.Add(-time.Duration(i*7) * time.Hour),
		})
	}
}

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
