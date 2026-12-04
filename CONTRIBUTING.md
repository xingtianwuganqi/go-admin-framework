# Contributing

Thanks for helping improve Go Admin Framework.

## Before you start

- Read `Go_Admin_Framework_MVP.md` (design baseline) and `docs/security.md`.
- Keep the core free of Gin/GORM imports.
- Default operations and fields to **off**; never add implicit exposure.
- Do not add default credentials, auto-migration, hard delete, SPA frameworks or CDN assets.
- Public API changes require docs and example updates.

## Setup

```bash
go build ./...
npm ci            # only for asset changes
make generate     # templ v0.3.1001
make test
make race
```

The committed generated files are required for consumers: `**/*_templ.go`, `ui/assets/dist/app.css`, `ui/assets/dist/*.js`. Do not edit them by hand except for static JS; regenerate templates and CSS.

## Making a change

1. Create a focused branch and describe the security impact.
2. Add or update tests (unit, integration, provider, browser as appropriate).
3. Run:
   ```bash
   make fmt-check vet test race test-e2e build verify-generated
   make test-mysql ADMIN_MYSQL_DSN='...'
   ```
4. Update docs/CHANGELOG when contracts or behavior change.
5. Include the commands and real results in the pull request. Do not claim unrun tests passed.

## Security-sensitive changes

Changes to authentication, sessions, CSRF/origin, authorization, query/form parsing, provider SQL, audit, CSP or redirects require:

- explicit tests for the denial path and the error mapping,
- a short threat-model note in the PR,
- maintainer review before merge.

## Style

- `gofmt`; idiomatic Go; small interfaces.
- Comments explain *why*, not restate code.
- No TODO placeholders in main flows.
- Errors are wrapped with `%w` and mapped to stable sentinel errors.
- Logs never contain credentials, cookies, tokens, field values, prompts or secrets.
- Templates never query data and never use `templ.Raw`.

## Dependencies

Pin exact versions. Update `go.mod`/`go.sum`, `package-lock.json`, and the toolchain table in the README together. CI verifies generated output and dependency licenses. Do not add runtime Node/CDN dependencies.

## Reporting

Security issues: see [SECURITY.md](SECURITY.md), not public issues.
