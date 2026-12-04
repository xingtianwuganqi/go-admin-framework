// Command nethttp demonstrates the framework with the standard library only.
// It mounts a read-only custom DataProvider and has no Gin/GORM dependency.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/xingtianwuganqi/go-admin-framework"
	auditslog "github.com/xingtianwuganqi/go-admin-framework/audit/slog"
	"github.com/xingtianwuganqi/go-admin-framework/authn"
	"github.com/xingtianwuganqi/go-admin-framework/policy/static"
	"github.com/xingtianwuganqi/go-admin-framework/session/memory"
)

type ticket struct {
	ID        int
	Subject   string
	Status    string
	Priority  int
	CreatedAt time.Time
}

type ticketProvider struct {
	mu      sync.RWMutex
	records []ticket
}

func (p *ticketProvider) Capabilities() []admin.Operation {
	return []admin.Operation{admin.OpList, admin.OpRead}
}

func (p *ticketProvider) List(ctx context.Context, q admin.ListQuery) (admin.ListResult, error) {
	if err := ctx.Err(); err != nil {
		return admin.ListResult{}, err
	}
	p.mu.RLock()
	rows := append([]ticket(nil), p.records...)
	p.mu.RUnlock()

	filtered := rows[:0]
	for _, row := range rows {
		match := true
		if q.Search != "" {
			haystack := ""
			for _, name := range q.SearchFields {
				switch name {
				case "subject":
					haystack += row.Subject + " "
				}
			}
			match = strings.Contains(strings.ToLower(haystack), strings.ToLower(q.Search))
		}
		for _, f := range q.Filters {
			switch f.Field {
			case "status":
				match = match && fmt.Sprint(f.Value) == row.Status
			case "priority":
				n, _ := f.Value.(int64)
				switch f.Operator {
				case "gte":
					match = match && int64(row.Priority) >= n
				case "lte":
					match = match && int64(row.Priority) <= n
				}
			}
		}
		if match {
			filtered = append(filtered, row)
		}
	}
	sort.SliceStable(filtered, func(i, j int) bool {
		a, b := filtered[i], filtered[j]
		switch q.Sort.Field {
		case "subject":
			if a.Subject != b.Subject {
				if q.Sort.Desc {
					return a.Subject > b.Subject
				}
				return a.Subject < b.Subject
			}
		case "priority":
			if a.Priority != b.Priority {
				if q.Sort.Desc {
					return a.Priority > b.Priority
				}
				return a.Priority < b.Priority
			}
		default:
			if !a.CreatedAt.Equal(b.CreatedAt) {
				if q.Sort.Desc {
					return a.CreatedAt.After(b.CreatedAt)
				}
				return a.CreatedAt.Before(b.CreatedAt)
			}
		}
		return a.ID < b.ID
	})
	total := int64(len(filtered))
	start := (q.Page - 1) * q.PageSize
	if start > len(filtered) {
		start = len(filtered)
	}
	end := start + q.PageSize
	if end > len(filtered) {
		end = len(filtered)
	}
	out := make([]admin.Record, 0, end-start)
	selected := make(map[string]bool, len(q.SelectFields))
	for _, name := range q.SelectFields {
		selected[name] = true
	}
	for _, row := range filtered[start:end] {
		values := map[string]any{}
		if selected["subject"] {
			values["subject"] = row.Subject
		}
		if selected["status"] {
			values["status"] = row.Status
		}
		if selected["priority"] {
			values["priority"] = int64(row.Priority)
		}
		if selected["created_at"] {
			values["created_at"] = row.CreatedAt
		}
		out = append(out, admin.Record{ID: strconv.Itoa(row.ID), Values: values})
	}
	return admin.ListResult{Rows: out, Total: total}, nil
}

func (p *ticketProvider) Get(ctx context.Context, id string, fields []string) (admin.Record, error) {
	if err := ctx.Err(); err != nil {
		return admin.Record{}, err
	}
	want, err := strconv.Atoi(id)
	if err != nil {
		return admin.Record{}, admin.ErrNotFound
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	selected := make(map[string]bool, len(fields))
	for _, name := range fields {
		selected[name] = true
	}
	for _, row := range p.records {
		if row.ID != want {
			continue
		}
		values := map[string]any{}
		if selected["subject"] {
			values["subject"] = row.Subject
		}
		if selected["status"] {
			values["status"] = row.Status
		}
		if selected["priority"] {
			values["priority"] = int64(row.Priority)
		}
		if selected["created_at"] {
			values["created_at"] = row.CreatedAt
		}
		return admin.Record{ID: id, Values: values}, nil
	}
	return admin.Record{}, admin.ErrNotFound
}

func (p *ticketProvider) Create(context.Context, admin.Mutation) (admin.Record, error) {
	return admin.Record{}, admin.ErrUnsupported
}
func (p *ticketProvider) Update(context.Context, string, admin.Mutation) (admin.Record, error) {
	return admin.Record{}, admin.ErrUnsupported
}
func (p *ticketProvider) Delete(context.Context, string, string) error { return admin.ErrUnsupported }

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
  go run ./examples/nethttp -hash 'choose-a-strong-password'
then run:
  ADMIN_PASSWORD_HASH='$2a$...' go run ./examples/nethttp`)
		os.Exit(2)
	}
	username := envOr("ADMIN_USERNAME", "admin")
	role := envOr("ADMIN_ROLES", "support-viewer")
	auth, err := authn.NewStatic([]authn.Account{{
		ID: "demo-admin", Username: username, DisplayName: "Demo Admin",
		PasswordHash: passwordHash, Roles: strings.Split(role, ","),
	}})
	if err != nil {
		logger.Error("configure authenticator", "error", err)
		os.Exit(1)
	}
	policy, err := static.New(map[string][]string{
		"support-viewer":   {"tickets:list", "tickets:read"},
		"support-operator": {"tickets:list", "tickets:read", "tickets:create", "tickets:update"},
	})
	if err != nil {
		logger.Error("configure policy", "error", err)
		os.Exit(1)
	}

	provider := &ticketProvider{records: []ticket{
		{ID: 1, Subject: "Cannot export invoice", Status: "open", Priority: 2, CreatedAt: time.Date(2026, 11, 20, 9, 30, 0, 0, time.UTC)},
		{ID: 2, Subject: "Subscription renewal question", Status: "pending", Priority: 1, CreatedAt: time.Date(2026, 11, 22, 14, 0, 0, 0, time.UTC)},
		{ID: 3, Subject: "Webhook retries exhausted", Status: "resolved", Priority: 3, CreatedAt: time.Date(2026, 11, 24, 8, 15, 0, 0, time.UTC)},
	}}

	origin := envOr("ADMIN_PUBLIC_ORIGIN", "http://127.0.0.1:8080")
	addr := envOr("ADMIN_ADDR", "127.0.0.1:8080")
	development := strings.HasPrefix(origin, "http://")
	a, err := admin.New(admin.Config{
		Title: "Support Console", BasePath: "/admin", PublicOrigin: origin,
		Development: development, DefaultPageSize: 20, MaxPageSize: 100,
	}, admin.Dependencies{
		Authenticator: auth, Sessions: memory.New(memory.Options{MaxSessions: 1000}),
		Authorizer: policy, Audit: auditslog.New(logger), Logger: logger,
	})
	if err != nil {
		logger.Error("configure admin", "error", err)
		os.Exit(1)
	}
	if err := a.Register(admin.Resource{
		Name: "tickets", Label: "Tickets", Group: "Support",
		Description: "Read-only synthetic support tickets.",
		Provider:    provider,
		Operations:  []admin.Operation{admin.OpList, admin.OpRead},
		Fields: []admin.Field{
			{Name: "subject", Label: "Subject", Kind: admin.KindString, List: true, Detail: true, Searchable: true, Sortable: true, MaxLength: 200},
			{Name: "status", Label: "Status", Kind: admin.KindEnum, List: true, Detail: true, Filterable: true,
				Options: []admin.Option{{Value: "open", Label: "Open"}, {Value: "pending", Label: "Pending"}, {Value: "resolved", Label: "Resolved"}}},
			{Name: "priority", Label: "Priority", Kind: admin.KindInt, List: true, Detail: true, Sortable: true, Filterable: true},
			{Name: "created_at", Label: "Created", Kind: admin.KindDatetime, List: true, Detail: true, Sortable: true},
		},
		DefaultSort: admin.Sort{Field: "created_at", Desc: true},
	}); err != nil {
		logger.Error("register resource", "error", err)
		os.Exit(1)
	}
	if err := a.RegisterDashboard(admin.Dashboard{Cards: func(ctx context.Context, actor admin.Principal) ([]admin.StatCard, error) {
		provider.mu.RLock()
		defer provider.mu.RUnlock()
		open := 0
		for _, t := range provider.records {
			if t.Status != "resolved" {
				open++
			}
		}
		return []admin.StatCard{
			{Label: "Tickets", Value: strconv.Itoa(len(provider.records)), Description: "Synthetic records"},
			{Label: "Unresolved", Value: strconv.Itoa(open), Description: "Open or pending"},
		}, nil
	}}); err != nil {
		logger.Error("register dashboard", "error", err)
		os.Exit(1)
	}
	handler, err := a.Handler()
	if err != nil {
		logger.Error("build handler", "error", err)
		os.Exit(1)
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.Handle("/admin", handler)
	mux.Handle("/admin/", handler)

	server := &http.Server{
		Addr:              addr,
		Handler:           mux,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       15 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	go func() {
		logger.Info("demo listening", "url", origin+"/admin/", "addr", addr)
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

func envOr(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
