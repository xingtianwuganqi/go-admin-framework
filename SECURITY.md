# Security policy

## Supported versions

| Version | Supported |
|---|---|
| 0.1.x | Yes (pre-release) |
| < 0.1 | No |

v0.1 is a pre-release MVP. Security fixes may require breaking changes while the project is pre-1.0.

## Reporting a vulnerability

Do **not** open a public issue for a vulnerability.

Use GitHub's private **Security → Advisories → Report a vulnerability** flow for this repository. Include:

- affected version/commit,
- a minimal reproduction or proof of concept,
- required configuration (database, proxy, role, browser),
- impact and whether credentials/data are exposed,
- any suggested fix or mitigation.

If the repository does not yet have private advisories enabled, contact the maintainer through the private channel published in the repository profile. Do not disclose details publicly before a fix is available.

We aim to acknowledge within 3 business days and provide a remediation plan within 10 business days. Timelines may vary for pre-release code.

## Scope

In scope:

- authentication/session/CSRF/origin bypass,
- authorization/IDOR,
- SQL injection or identifier injection in adapters/query parsing,
- mass assignment or secret-field leakage in HTML/logs/audit,
- stored/reflected XSS, CSP bypass assumptions,
- path traversal, open redirect, cache leakage,
- audit bypass or fail-open behavior,
- hard delete exposure, tenant scope escape in a provider.

Out of scope:

- deployment without TLS,
- sharing one memory session store across replicas,
- trusting `X-Forwarded-For` when the host has not configured a trusted proxy,
- misconfigured host authorizers,
- missing network restrictions where authentication is still enforced,
- rate limiting as a sole defense against distributed attacks.

## Security design

See [docs/security.md](docs/security.md) for the full control matrix. Key guarantees:

- No default credentials; authentication/authorization/audit dependencies are required.
- Default deny; every route and action is checked server-side.
- CSRF and Origin checks on every POST; login rotates sessions.
- Explicit field whitelists; unknown/duplicate fields are rejected.
- Parameter binding and trusted identifiers only; literal `LIKE` escaping.
- templ escaping; no user HTML; CSP without unsafe-inline/eval.
- Audit intent is fail-closed; outcome failure warns and never retries.
- Soft delete only; no generic hard delete.

## Safe harbor

We support good-faith security research that:

- uses only accounts/data you own or synthetic fixtures,
- avoids privacy violations, service disruption and data destruction,
- gives us reasonable time to remediate before disclosure.

Do not test against production Clausentry or any third-party system without written authorization.
