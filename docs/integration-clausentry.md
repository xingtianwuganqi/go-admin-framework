# Clausentry integration notes

Status: **design note only.** P6 is not implemented in this repository state. There are no Clausentry tables, fixtures, credentials or production hooks in the code.

Clausentry is a thin gateway with mobile-driven Agent loops. Its existing MVP deliberately excludes a web back office; this framework is an optional, read-only-first increment.

## Proposed resources

| Resource | Source | Whitelist (example) | Operations |
|---|---|---|---|
| Users | users | public_id, status, created_at | list/read |
| Subscriptions | subscriptions | user_id, product_id, environment, status, expires_at, auto_renew | list/read |
| IAP Transactions | iap_transactions | user_id, environment, transaction_id, state, purchased_at, expires_at | list/read |
| IAP Notifications | iap_notifications | type, subtype, status, attempts, next_retry_at | list/read |
| Wallets | wallets | user_id, available, frozen, version, blocked | list/read |
| Credit Grants | credit_grants | source_type, total, available, frozen, consumed, expired, revoked, expires_at, status | list/read |
| Credit Ledger | credit_ledger | wallet_id, event_type, individual delta fields, created_at | list/read |
| AI Requests | ai_requests | request_id, user_id, model_id, status, usage_status, per-counter token fields, cost_micros, charged_credits, duration_ms, error_code, created_at | list/read |
| AI Models | ai_models | public_model_id, provider_id, enabled | list/read |
| Reconciliation Cases | reconciliation_cases | request_id, reason_code, state, attempts, next_retry_at, resolution_code | list/read |

### Never expose

- `user_sessions.refresh_hash`
- Apple receipt/token/signature payloads
- secret references (`config_ref`), upstream API keys
- prompts, AI responses, tool arguments, client documents, conversation records
- BYOK keys
- contract texts or raw payment data

Only necessary metadata is registered. Do not add AI content persistence for the admin.

## Roles

- `support-viewer` — user/subscription/request metadata.
- `billing-viewer` — payments and ledger, read-only.
- `ops-operator` — reconciliation retry.
- `billing-operator` — controlled credit grants.

These are host-managed administrator roles, not end-user roles. Static permission examples:

```text
users:list users:read
wallets:list wallets:read
reconciliation-cases:action:retry
wallets:action:grant-credits
```

## Controlled actions

| Action | Target | Host rules |
|---|---|---|
| `grant-credits` | Wallet | positive integer within limit, required reason, idempotency key; wallet service writes grant + ledger in one transaction; lock ordering follows the host |
| `block-wallet` | Wallet | required reason; host risk service decides; admin never updates `blocked` directly |
| `retry-reconciliation` | Case | only valid states; invoke existing scheduler; no direct AI/payment request |
| `recheck-subscription` | Subscription | query the approved Apple service with environment checks; never fabricate entitlement |

For P6, implement mocks only: an in-memory or SQLite fixture that proves the read-only projections, rejects sensitive fields, and simulates grant/retry through a service interface. Do not write real financial tables.

Action handlers must re-check the record state (TOCTOU) and actor authority in the host service. An idempotency key should be unique in the host DB; a repeated key with different input must conflict. Failures must never report success.

## Deployment

- Put registration in `clausentry-server/internal/adminpanel/`.
- `cmd/server/main.go` mounts it only when `ADMIN_ENABLED=true`; default false.
- Separate dev/prod cookie names, sessions, database and config.
- Terminate TLS and reverse proxy `/admin/` to the same Go service; optionally require VPN.
- Preserve `/health` and `/v1` routes and JSON formats.
- Never commit database credentials or administrator hashes.
- Validate on an isolated dev database with synthetic data; production enablement requires human approval.

## Dashboard

Aggregates should come from a host service: registered users, active subscriptions, 24h AI requests, failure rate, usage by model, pending reconciliation. Show currency/units explicitly, separate credits from money, separate environments, use UTC. Missing data shows “unavailable”, not 0. Avoid full-table counts on every request; use indexes/caching/rollups.
