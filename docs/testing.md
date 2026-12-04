# Testing

## Commands

```bash
go test ./...                    # unit + integration; browser e2e skips without Chrome
go test -race ./...
go vet ./...
go build ./examples/...

make test-mysql ADMIN_MYSQL_DSN='root@tcp(127.0.0.1:3306)/admin_test?parseTime=true&loc=UTC&charset=utf8mb4'
make test-e2e                    # Chrome/Chromium
make verify                      # format, vet, tests, race, build, generated diff
```

Fuzz targets:

```bash
go test ./internal/validate -fuzz=FuzzParseList -fuzztime=10s
go test ./internal/validate -fuzz=FuzzParseForm -fuzztime=10s
```

## Inventory

| Area | Tests |
|---|---|
| Config | defaults, insecure origin rejection, loopback development, immutable errors |
| Registry | deep copy, freeze, duplicate/rejected resources, provider capability intersection, ordering, concurrent reads |
| Validation | page/size/search/sort/filter bounds, operators, typed values, unknown/duplicate fields, null marker, create/update/action semantics, fuzz |
| Security | signed login tokens, constant-time compare, Origin/Referer, client IP, rate-limit windows/capacity, one-time action tokens, flash bounds |
| Sessions | lifecycle, absolute expiry, touch, eviction, capacity, revoked-session resurrection |
| Policy | explicit allow, default deny, action permission keys, invalid config |
| Authn | bcrypt/Argon2id verification, unknown users, resolve, duplicate accounts, weak setup rejection |
| GORM/SQLite | create/get projection, zero values, search escape, filters+count, stable ordering, unique conflict, soft delete, version conflict, mapping validation, context cancellation |
| GORM/MySQL | literal `%` search, filters, versioned update, stale conflict, no-op update, unique conflict, soft delete |
| Web integration | login/CSRF/Origin, session rotation/revocation/expiry, rate limit, headers, read authorization, direct-route denial, injection payloads, query validation, HTMX fragments, create/update/delete, 422/409/413/415, XSS escaping, actions/idempotency/audit, audit fail-closed/outcome failure, assets, traversal, 405 |
| Gin adapter | prefix mount, host middleware, host JSON routes unaffected, 405 forwarding, conflicts |
| Browser e2e | Chrome login, HTMX partial swap + URL push, no-JS form submission, CSP/console error check, screenshots |

## MySQL 8

The provider test is skipped unless `ADMIN_MYSQL_DSN` is set. It drops and recreates its own table in the target database; never point it at production.

Local ephemeral server example (macOS):

```bash
mkdir -p /tmp/admin-mysql/data
/usr/local/mysql/bin/mysqld --initialize-insecure --datadir=/tmp/admin-mysql/data --user="$(whoami)"
/usr/local/mysql/bin/mysqld --datadir=/tmp/admin-mysql/data --port=3307 \
  --bind-address=127.0.0.1 --socket=/tmp/admin-mysql/mysql.sock \
  --pid-file=/tmp/admin-mysql/mysqld.pid --log-error=/tmp/admin-mysql/error.log \
  --mysqlx=0 --skip-log-bin &
/usr/local/mysql/bin/mysql --protocol=tcp -h127.0.0.1 -P3307 -uroot \
  -e 'CREATE DATABASE IF NOT EXISTS admin_test CHARACTER SET utf8mb4;'

ADMIN_MYSQL_DSN='root@tcp(127.0.0.1:3307)/admin_test?parseTime=true&loc=UTC&charset=utf8mb4' \
  make test-mysql
```

CI uses a MySQL 8 service container; SQLite tests do not replace MySQL semantics.

## Browser e2e

`tests/e2e` starts an in-process admin server, launches Chrome through chromedp, and:

- logs in with a generated hash;
- verifies HTMX loaded from embedded assets;
- submits a search that must swap `#admin-content` without a full reload and update the URL;
- opens a detail page;
- fails on browser console errors (including CSP violations);
- repeats login/search in a context with JavaScript disabled;
- captures screenshots; set `E2E_SCREENSHOTS=1` to rewrite `docs/screenshots/` (disabled by default so tests do not dirty the working tree).

Chrome/Chromium is detected from `CHROME_PATH` or common macOS/Linux paths. Without a browser the test is skipped rather than failing. No network access is required.

## CI

`.github/workflows/ci.yml` runs on Linux with Go 1.24:

1. `npm ci` + asset build and diff check.
2. templ generate and diff check.
3. `gofmt` check, `go vet`, tests, race.
4. build all examples.
5. MySQL service + `make test-mysql`.
6. Chrome setup + browser e2e (best effort if the runner provides Chrome).
7. `govulncheck` (non-blocking, advisory).

Generated Go templates, compiled CSS, HTMX and admin JS are committed, so a clean clone with only Go can build and test the module.
