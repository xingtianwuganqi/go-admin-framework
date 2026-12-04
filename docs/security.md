# Security and deployment

This document describes what the implementation enforces and what remains the host's responsibility. Security claims in the README are backed by tests in `internal/security`, `session/memory`, `internal/web` integration tests, `tests/integration`, and the browser e2e suite.

## Identity

- Administrators are separate from application end users. The host implements `admin.Authenticator`; do not reuse end-user access tokens, Apple identity, or unverified JWT claims as admin identity.
- `Authenticate` is called only from the login form; `Resolve` is called on **every** request so disabled accounts or role changes take effect immediately.
- There are no default users, passwords, or superuser bypasses.
- The demo binaries require `ADMIN_PASSWORD_HASH` generated with bcrypt or Argon2id. Password values, hashes and submitted credentials are never logged.

## Sessions

- Login creates 32 random bytes from `crypto/rand`, base64url-encoded.
- Stores receive only the hex SHA-256 token hash.
- The previous session is deleted on login (fixation defense). Logout revokes the current session.
- Cookie: `HttpOnly`, `SameSite=Lax`, `Path=<BasePath>`, no `Domain`, `Secure` whenever the public origin is HTTPS.
- Idle expiry defaults to 30 minutes; absolute expiry defaults to 8 hours and is never extended by `Touch`.
- Missing/expired/revoked sessions are treated as unauthenticated. Store failures fail closed.
- The included `session/memory` store is bounded, concurrent-safe and intended for one instance. Production hosts should provide a shared/persistent store with the same contract.

## Login protection

- Login POST requires an origin check and a signed pre-auth CSRF token stored in an `HttpOnly` cookie. The token rotates after failures and is cleared on success.
- Rate limiting is per normalized account + direct client IP and per IP, defaulting to 5/min/account and 20/min/IP. Attempts include failures and successes.
- `X-Forwarded-For` is intentionally ignored. If a trusted reverse proxy is used, make rate-limit keys and logging use the proxy's verified client address; do not trust arbitrary headers.
- Unknown accounts perform a dummy bcrypt comparison to reduce timing differences. The error message is identical for unknown users and wrong passwords.

## Authorization

- Every route checks the session, operation/action and record ID before data access.
- Record-level routes authorize **before** loading the record, so existence is not leaked by 403/404 differences for unauthorized users.
- Menu/button visibility is UX only; direct requests are always checked.
- Default deny for unknown roles and permissions. The `policy/static` adapter maps explicit permission strings:
  - `resource:list`, `resource:read`, `resource:create`, `resource:update`, `resource:delete`
  - `resource:action:<action-name>`
- The generic GORM provider assumes trusted, global back-office access. For tenant/row scoping, implement a scoped provider and guarantee scope in List, Count and every mutation.

## CSRF and Origin

- All POSTs (including login) require an Origin header equal to `PublicOrigin`. If Origin is absent, Referer is required; if both are absent the request is rejected.
- Authenticated POSTs compare `_csrf` or `X-CSRF-Token` to the session token with constant-time comparison.
- Login CSRF tokens are HMAC-signed by a per-instance random key.
- GET requests never mutate state.
- Cross-origin CORS is not enabled.

## Output safety

- All dynamic values are rendered through templ, which HTML-escapes text.
- No `templ.Raw`, user HTML, inline event handlers or `style` attributes are used.
- URLs are built from registered paths and `url.PathEscape` record IDs; checks reject `.`/`..`, encoded slashes and NUL in path segments.
- Redirects are restricted to paths under `BasePath`.
- Enum badges use a fixed class mapping; database values never become CSS classes.
- CSP: `default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`.
- `X-Frame-Options: DENY`, `X-Content-Type-Options: nosniff`, `Referrer-Policy: same-origin`, `Cross-Origin-Opener-Policy: same-origin`.
- HTML responses are `Cache-Control: no-store`; HTMX history caching is disabled. Assets are content-hashed and immutable.
- The host should add HSTS at the TLS terminator.

## SQL and mass assignment

- Query/form parsers accept only registered fields and reject unknown/duplicate keys.
- Search and filters are values bound to placeholders; identifiers come from trusted schema metadata.
- `LIKE` wildcards are escaped with a fixed `!` escape character.
- Ordering uses `clause.OrderByColumn`, never string concatenation.
- GORM selects explicit columns; no `SELECT *`, no automatic preloads, no `Unscoped`, no hard delete.
- Unique violations map to 409; database error details are not returned.

## Audit

- `AuditSink` is mandatory. Record intent **before** a mutation; if intent cannot be written, the mutation is not executed.
- Events include request ID, actor, resource, record ID, operation/action, outcome, stable error code, sanitized reason and changed field **names** (never values).
- Login success/failure, logout, denied access, mutation intent/outcome and action outcomes are audited.
- If the outcome write fails after a committed mutation: the response says the operation may have completed and asks the operator to verify; the framework does not retry.
- Do not store secrets, tokens, passwords, prompts, AI payloads, or financial values in `Reason`.
- The generic sink/provider cannot provide atomic exactly-once audit with business transactions. Critical hosts should write business audit/ledger events in the same DB transaction with a unique idempotency key.
- Admin has no CRUD route over audit storage.

## Denial of service

- Form bodies are limited (default 64 KiB → 413).
- Search 128 characters, filter values 512, page ≤10000, page size ≤MaxPageSize.
- Query timeout defaults to 10s.
- Login, session, action-token and flash stores are bounded.
- `ReadHeaderTimeout`, `ReadTimeout`, `WriteTimeout` and `IdleTimeout` should be set by the host (the demos do).
- No HTML rendering of unbounded user payloads.

## Deployment checklist

- [ ] HTTPS at the proxy; `PublicOrigin` is the exact external HTTPS origin.
- [ ] `Development` is false; secure cookies are on.
- [ ] Admin identity store and roles are separate from mobile/end-user identity.
- [ ] Authorizer starts from deny and uses least privilege.
- [ ] AuditSink is append-only, access-controlled and monitored.
- [ ] Production SessionStore is shared/persistent and has expiry cleanup.
- [ ] Database account has minimum privileges; no DDL from the admin.
- [ ] Writes only on resources that explicitly need them; version column enabled for updates.
- [ ] Soft delete verified for the model; no financial tables are writable through the generic provider.
- [ ] Network/VPN restrictions are additional, not a replacement for auth.
- [ ] CSP verified in a real browser; no inline scripts/styles added later.
- [ ] Rate-limit keys use a trusted client IP when behind a proxy.
- [ ] Logs do not contain credentials, cookies, tokens, secrets or field values.
- [ ] Backups/restore and incident runbooks cover admin actions.

## Known limitations

- The memory session/rate-limit/action/flash stores are per-process.
- Login CSRF signing keys are per-process; multiple replicas need sticky sessions or a host-level shared implementation.
- PostgreSQL and row-level scoping are not part of v0.1.
- Browser e2e covers Chrome; test your supported browsers and proxy setup.
