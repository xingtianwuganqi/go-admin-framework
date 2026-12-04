# Quick start

## Requirements

- Go 1.24 or newer.
- No Node/templ CLI/database server is required to build or consume the module. Generated templates and compiled assets are committed.
- Node 22+ is only needed when changing `ui/assets/src/app.css` or `*.templ`.

## Run the standard-library demo

The demo uses a custom in-memory `DataProvider`; it does not import Gin or GORM.

```bash
# 1. Generate a bcrypt hash. There is no built-in/default password.
go run ./examples/nethttp -hash 'choose-a-strong-password'
# $2a$12$...

# 2. Run (paste the hash from step 1).
ADMIN_PASSWORD_HASH='$2a$12$...' go run ./examples/nethttp

# 3. Open exactly this origin (it is the CSRF origin too):
#    http://127.0.0.1:8080/admin/
```

Optional environment variables:

| Variable | Default | Purpose |
|---|---|---|
| `ADMIN_USERNAME` | `admin` | Demo administrator username |
| `ADMIN_ROLES` | `support-viewer` | Comma-separated roles |
| `ADMIN_PUBLIC_ORIGIN` | `http://127.0.0.1:8080` | Canonical origin used for CSRF checks |
| `ADMIN_ADDR` | `127.0.0.1:8080` | Listen address |

## Run the Gin + GORM demo

```bash
go run ./examples/gin-gorm -hash 'choose-a-strong-password'
ADMIN_PASSWORD_HASH='$2a$12$...' go run ./examples/gin-gorm
# http://127.0.0.1:8081/admin/
```

| Variable | Default | Purpose |
|---|---|---|
| `ADMIN_USERNAME` | `admin` | Demo username |
| `ADMIN_ROLES` | `admin` | `admin` or `viewer` |
| `ADMIN_PUBLIC_ORIGIN` | `http://127.0.0.1:8081` | CSRF origin |
| `ADMIN_ADDR` | `127.0.0.1:8081` | Listen address |
| `ADMIN_DB_PATH` | `demo-gin-gorm.db` | SQLite file; synthetic users are seeded when empty |

The demo enables create/update/soft-delete with a version column and a `verify-user` action that calls a host service inside a transaction. The host owns `AutoMigrate` (demo only).

## Production integration outline

1. Implement `admin.Authenticator` against your **administrator** identity store (do not reuse end-user JWT/Apple identity).
2. Provide a shared/persistent `admin.SessionStore`. The included memory store is single-instance only.
3. Implement or configure `admin.Authorizer`; start from `policy/static` and explicit permissions such as `users:list`.
4. Provide an append-only `admin.AuditSink`.
5. Create a `gormprovider.Provider` with a fixed model and explicit field map.
6. Register resources with only the operations you need. Start read-only.
7. Build the handler once at startup and mount `BasePath` and `BasePath + "/"`.
8. Set `PublicOrigin` to the externally visible HTTPS origin and terminate TLS at the host/proxy.

```go
cfg := admin.Config{
    Title:         "Operations",
    BasePath:      "/admin",
    PublicOrigin:  "https://api.example.com",
    SecureCookie:  true,
    SessionIdle:   30 * time.Minute,
    SessionAbsolute: 8 * time.Hour,
}
```

`New` rejects missing authenticator/session/authorizer/audit dependencies and insecure production origins. `Handler` freezes the registry; late `Register` calls fail.

## Checking the embed works without toolchains

```bash
git clone <repo>
cd go-admin-framework
GOTOOLCHAIN=local go build ./...
go test ./...
```

No npm or templ installation is involved: `ui/**/*_templ.go` and `ui/assets/dist/*` are in the repository.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| Login POST returns 403 | Browser origin differs from `PublicOrigin`. Open the exact origin configured (scheme, host, port). |
| Cookie not sent | HTTPS requires `Secure`; plain HTTP is only allowed in `Development` on loopback. Do not mix `localhost` and `127.0.0.1`. |
| 429 on login | Rate limiter (default 5/min/account, 20/min/IP). Wait or adjust `LoginAttemptsPerAccount`, `LoginAttemptsPerIP`, `LoginRateWindow`. |
| 405 on `/admin` routes through Gin | Mount through `ginadapter.Mount`; do not strip the prefix or register a conflicting route under `/admin/`. |
| 409 on edit | The record version changed. Reload the edit page; do not retry the stale submission. |
| Empty CSS / broken styles | Rebuild with `npm ci && npm run assets`, or use the committed `ui/assets/dist/app.css`. |
| Static file 404 | Assets are served only under `<BasePath>/assets/`; directory listing is disabled. |
