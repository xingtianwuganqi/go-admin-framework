# Changelog

All notable changes are documented here. The project is pre-1.0; minor versions may contain breaking changes.

## [Unreleased] — v0.1.0 MVP

### Added

- **P1 Core & Mount**
  - Public `admin` contracts (`Config`, `Dependencies`, `Resource`, `Field`, `DataProvider`, auth, audit, actions, dashboard).
  - Frozen, deep-copied resource registry with fail-fast validation and provider capability intersection.
  - `net/http` router with full-prefix mounting, 404/405, encoded-path hardening and request IDs.
  - Gin adapter with prefix mount, host middleware preservation, conflict detection and 405 forwarding.
  - Embedded templ layout, navigation, responsive sidebar, login/error pages.
  - Content-hashed embedded CSS/JS/HTMX assets.
- **P2 Security**
  - `Authenticator` contract, bcrypt/Argon2id demo helper, static role→permission policy.
  - Bounded memory `SessionStore`, opaque tokens, hash-only storage, idle/absolute expiry, rotation and revocation.
  - Signed login CSRF, session CSRF, strict Origin/Referer checks, login rate limiting.
  - Security headers/CSP/no-store, request IDs, safe error pages.
  - Audit contract with slog/memory sinks, intent fail-closed and outcome-failure warning.
- **P3 Read engine**
  - Typed query parser with whitelisted search/sort/filters/pagination.
  - GORM provider with trusted mapping, explicit column projection, SQLite and MySQL 8 tests.
  - Escaped `LIKE`, stable tie-breaker ordering, count+list, context/timeouts.
  - List/detail views with search, filters, sorting, pagination, HTMX fragments.
  - Read-only `nethttp` example with a custom provider.
- **P4 Mutations**
  - Typed form parser: whitelist, duplicates, null markers, required/typed/length validation.
  - Create/update/soft delete with explicit zero/false values, versioned concurrency (409), unique conflicts.
  - PRG redirects, HTMX `HX-Redirect`, 422/409 form fragments, flash messages.
  - Audit intent/outcome on mutations; no hard delete.
  - Writable Gin+GORM example with versioning, soft delete and dashboard.
- **P5 Actions & UI**
  - One-time action intent tokens bound to actor/resource/record/action with expiry and replay rejection.
  - Confirmation pages, required reasons, host-service calls, audit reason sanitization.
  - Read-only dashboard cards with timeout and partial availability, permission-filtered resource links.
  - Accessibility-focused forms/labels/errors, focus restoration, keyboard drawer, reduced motion.
  - Browser e2e with Chrome: login, HTMX partial swap and URL push, no-JS fallback, CSP/console error check, screenshots.

### Documentation

- English and Chinese READMEs, quick start, resources/queries/actions, custom providers, security, testing.
- Clausentry integration design (P6 not implemented).
- MIT license, NOTICE, security policy, contribution guide, CI workflow.

### Known limitations

- Memory session/rate-limit/action/flash stores are single-process.
- PostgreSQL and row-level scoping are roadmap items.
- P6 Clausentry fixtures and P7 release review are not included.
- MySQL 8 is tested; other MySQL versions are not guaranteed.
