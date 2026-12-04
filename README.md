# Go Admin Framework

**An embedded, server-rendered admin SDK for existing Go applications.** Register explicit resources, mount `/admin`, and reuse the host's HTTP server, database pool and business services. No Node, SPA, CDN or separate deployment is required at runtime.

[![Go](https://img.shields.io/badge/Go-1.24+-00ADD8)](https://go.dev/) [![License](https://img.shields.io/badge/license-MIT-blue)](LICENSE)

![Admin list screen](docs/screenshots/e2e-list.jpg)

## Why

Ops teams need to inspect users, subscriptions, transactions and AI usage without exposing a database console or building a bespoke React back office for every service. Go Admin Framework is deliberately narrow:

- **Go native / embedded** — `go get`, register resources, mount a handler.
- **Explicit and safe** — every field and operation is opt-in; authentication, authorization and audit are mandatory dependencies.
- **Server-rendered** — templ components, HTMX progressive enhancement and precompiled Tailwind CSS. Forms work with JavaScript disabled.
- **Single binary** — generated templates, CSS, JS and icons are embedded with `embed.FS`.
- **Host-owned services** — custom actions call your service layer. The admin never owns migrations, transactions or business rules.
- **No ORM/router lock-in in the core** — `net/http` and an explicit `DataProvider` contract. Gin and GORM adapters ship first.

**Not in scope:** generic REST generation, SQL console, SPA, file uploads, rich-text editing, dynamic plugins, batch financial mutations, multi-tenant isolation, or a metrics platform. The admin can run on an internal network but network location is not authentication.

## Status

P1–P5 of the MVP plan are implemented:

| Phase | Delivered |
|---|---|
| P1 Core & Mount | Config, public contracts, frozen registry, `net/http` routing, Gin adapter, embedded assets, responsive layout |
| P2 Security | Authenticator contract, memory sessions, static policy, CSRF, login origin checks, rate limiting, audit, security headers |
| P3 Read Engine | Typed fields, GORM mapping, list/get, search/filter/sort/pagination, table/detail views, SQLite + MySQL 8 tests |
| P4 Mutations | Typed forms, create/update/soft delete, validation, optimistic concurrency, PRG, HTMX, audit |
| P5 Actions & UI | One-time action confirmations, idempotency contract, dashboard, a11y-focused markup, browser e2e (with and without JS) |

P6 (Clausentry fixture) and P7 (release polish) are not included in this repository state.

## Quick start

Requirements: Go 1.24+. No Node, templ CLI, database server or external account is needed to build the module or run the standard-library example.

```bash
git clone https://github.com/xingtianwuganqi/go-admin-framework
cd go-admin-framework
go build ./...

# Create a demo administrator hash. There is no default password.
go run ./examples/nethttp -hash 'choose-a-strong-password'

ADMIN_PASSWORD_HASH='$2a$...' go run ./examples/nethttp
# open http://127.0.0.1:8080/admin/
```

The Gin + GORM demo includes writable resources, optimistic concurrency, soft delete and a host-service action:

```bash
go run ./examples/gin-gorm -hash 'choose-a-strong-password'
ADMIN_PASSWORD_HASH='$2a$...' go run ./examples/gin-gorm
# open http://127.0.0.1:8081/admin/
```

See [docs/quickstart.md](docs/quickstart.md) for environment variables and troubleshooting.

## Integration sketch

```go
a, err := admin.New(admin.Config{
    Title:        "My Admin",
    BasePath:     "/admin",
    PublicOrigin: "https://api.example.com",
    SecureCookie: true,
}, admin.Dependencies{
    Authenticator: hostAuth,
    Sessions:      sessionStore,
    Authorizer:    policy,
    Audit:         auditSink,
    Logger:        logger,
})
if err != nil {
    return err
}

p, err := gormprovider.New(db, gormprovider.Mapping{
    Model:      &User{},
    PrimaryKey: "ID",
    Fields: map[string]string{
        "email": "Email", "status": "Status", "created_at": "CreatedAt",
    },
})
if err != nil {
    return err
}

err = a.Register(admin.Resource{
    Name: "users", Label: "Users", Group: "Accounts",
    Provider:   p,
    Operations: []admin.Operation{admin.OpList, admin.OpRead},
    Fields: []admin.Field{
        {Name: "email", Label: "Email", Kind: admin.KindString, List: true, Detail: true, Searchable: true},
        {Name: "status", Label: "Status", Kind: admin.KindEnum, List: true, Detail: true, Filterable: true,
            Options: []admin.Option{{Value: "active", Label: "Active"}, {Value: "disabled", Label: "Disabled"}}},
        {Name: "created_at", Label: "Created", Kind: admin.KindDatetime, List: true, Detail: true, Sortable: true},
    },
    DefaultSort: admin.Sort{Field: "created_at", Desc: true},
})
if err != nil {
    return err
}

handler, err := a.Handler() // freezes the registry
if err != nil {
    return err
}
mux.Handle("/admin", handler)
mux.Handle("/admin/", handler)
```

With Gin:

```go
if err := ginadapter.Mount(router, a); err != nil {
    return err
}
```

The handler expects the **full request path** (`/admin/...`). Do not `StripPrefix`. The Gin adapter forwards all methods so the core can return proper `405` responses without registering global `NoRoute` handlers.

## Architecture

```mermaid
flowchart TD
    B[Browser] --> H[Host HTTP server]
    H --> API[Business API]
    H --> A[Admin Handler]
    A --> M[Session · CSRF · Origin · Rate limit]
    M --> R[Frozen Resource Registry]
    R --> C[CRUD / Action Coordinator]
    C --> P[DataProvider]
    P --> G[GORM adapter]
    G --> DB[(Host database)]
    C --> S[Host business services]
    C --> U[templ + HTMX]
    M --> L[AuditSink]
    C --> L
```

- The registry stores deep copies and freezes on first `Handler()` call.
- The HTTP layer parses and projects; providers never receive table/column names from requests.
- Core imports only `net/http` and standard-library packages. Gin and GORM live in adapters.
- Templates never query data and never render user HTML.

More detail: [docs/resource.md](docs/resource.md), [docs/custom-provider.md](docs/custom-provider.md), [docs/security.md](docs/security.md).

## Security model

- **No default accounts or passwords.** The host supplies an `Authenticator`.
- **Default deny.** A static role→permission `Authorizer` is included; unknown roles and permissions are denied.
- **CSRF + Origin** on every POST, including login. Login uses a signed pre-authentication token; the session token rotates on login.
- **Sessions** are opaque 32-byte tokens; only SHA-256 hashes are stored. Idle (30m) and absolute (8h) expiry, secure cookie flags, revocation on logout.
- **Explicit fields only.** Unknown fields, duplicate fields, non-editable fields and mass assignment are rejected.
- **SQL safety.** Parameter binding, whitelisted identifiers, escaped `LIKE`, and `clause.OrderByColumn`; no `SELECT *`, no preloads, no raw SQL from requests.
- **No user HTML.** templ escapes all dynamic text and no handler uses `templ.Raw`.
- **Audit fail-closed.** Mutation intent is appended before the write. Audit outcome failures warn that the operation may have completed; mutations are never silently retried.
- **Headers.** CSP without `unsafe-inline`/`unsafe-eval`, `frame-ancestors 'none'`, `X-Frame-Options: DENY`, `nosniff`, `no-store` for HTML, long-lived immutable assets.
- **Bounded inputs.** 64 KiB form limit, 128-character search, 100-row page cap, 10s query timeout, bounded sessions/rate-limit/flash/action-token stores.

Read [SECURITY.md](SECURITY.md) and [docs/security.md](docs/security.md) before production use.

## Database support

| Database | Status | Notes |
|---|---|---|
| SQLite | Tested in unit/integration/CI | Pure-Go `github.com/glebarez/sqlite`; demos and tests |
| MySQL 8 | Tested locally against MySQL 8.0.42 and in CI | `gorm.io/driver/mysql`; run `make test-mysql ADMIN_MYSQL_DSN=...` |
| PostgreSQL | Not supported in v0.1 | Roadmap; adapter contract is ready |

### Concurrency and deletes

- Set `Mapping.VersionField` to get optimistic concurrency (`WHERE id AND version`, `version + 1`) and `409 Conflict` on stale edits.
- Without a version field, updates are **last-write-wins**. Do not use that mode for financial or safety-critical state.
- Deletes are **soft only** and require `AllowSoftDelete` plus a `gorm.DeletedAt` field. Hard delete is not exposed.
- The generic provider is for trusted, global back-office access. It does **not** provide tenant/row-level isolation; implement a scoped custom provider for that.

## Toolchain

| Component | Version |
|---|---|
| Go | 1.24.2 (minimum 1.24) |
| templ | v0.3.1001 |
| HTMX | 2.0.8 (vendored, BSD-2-Clause) |
| Tailwind CSS | 4.3.5 (build-time only; compiled output committed) |
| Gin | v1.10.0 |
| GORM | v1.25.12 |
| GORM MySQL driver | v1.5.7 |
| SQLite driver | github.com/glebarez/sqlite v1.11.0 |

`*_templ.go`, `ui/assets/dist/app.css`, HTMX and `admin.js` are committed. A consumer only needs `go build`.

## Development

```bash
make generate   # templ CLI pinned to v0.3.1001
make assets     # npm ci && Tailwind build (Node is dev-only)
make test
make race
make test-e2e   # requires Chrome/Chromium; skips automatically when absent
make verify
```

MySQL test:

```bash
ADMIN_MYSQL_DSN='root@tcp(127.0.0.1:3306)/admin_test?parseTime=true&loc=UTC&charset=utf8mb4' make test-mysql
```

CI regenerates templates and CSS and fails on diff, so generated artifacts cannot drift.

## Documentation

- [Quick start](docs/quickstart.md)
- [Resources, fields, queries and actions](docs/resource.md)
- [Custom data providers](docs/custom-provider.md)
- [Security and deployment](docs/security.md)
- [Testing](docs/testing.md)
- [Clausentry integration notes](docs/integration-clausentry.md)
- [中文快速入门](README.zh-CN.md)

## Contributing and license

Issues and pull requests are welcome; see [CONTRIBUTING.md](CONTRIBUTING.md). Report vulnerabilities privately through [SECURITY.md](SECURITY.md), not in public issues.

MIT licensed. Third-party licenses are summarized in [NOTICE](NOTICE).
