# Resources, fields, queries and actions

## Registration

```go
err := a.Register(admin.Resource{
    Name: "users", Label: "Users", Group: "Accounts",
    Description: "Optional description shown above the list.",
    Provider: p,
    Operations: []admin.Operation{admin.OpList, admin.OpRead},
    Fields: []admin.Field{ /* explicit whitelist */ },
    Actions: []admin.Action{ /* optional */ },
    DefaultSort: admin.Sort{Field: "created_at", Desc: true},
})
```

Rules enforced at registration (fail fast, no panic):

- `Name` is lowercase kebab-case, 1–64 chars, unique, and cannot be `login`, `logout`, `assets`, `dashboard`.
- At least `list` or `read` must be enabled. `update`, `delete` and actions require `read`.
- Operations must be supported by `Provider.Capabilities()`.
- Every field must be mapped by a provider implementing `core.FieldValidator` (the GORM provider does).
- `Fields`, `Operations`, `Options` and `Actions` are deep-copied. Mutating the caller's slices afterwards has no effect.
- Action names are lowercase kebab-case and handlers are required.
- Invalid configurations return errors; the host should abort startup.

`Handler()` freezes the registry. Later registrations fail with `registry.ErrFrozen`; repeated `Handler()` calls return the same handler.

## Fields

| Kind | Form control | Notes |
|---|---|---|
| `string` | text input | `MaxLength` in runes |
| `text` | textarea | newlines preserved in detail view |
| `int` | number | parsed as int64, no floats |
| `decimal` | text input | validated decimal string; avoid float models |
| `bool` | select Yes/No | explicit `true`/`false`; unsubmitted is not inferred |
| `enum` | select | `Options` required, values unique |
| `datetime` | `datetime-local` | canonical UTC; RFC3339 accepted by API/filter |
| `uuid` | text input | canonical UUID validation; normalized to lowercase |

Visibility flags are independent and default to false:

- `List` — table column.
- `Detail` — detail page.
- `Create` — create form.
- `Update` — edit form. **Update requires Detail** so hidden secrets are never read back into a form.
- `Searchable`, `Sortable`, `Filterable` require `List`.
- `Required` and `Nullable` cannot both be true.
- Field names are ASCII snake_case; `id`, `_csrf`, `_version`, `_intent` are reserved.

The record ID is separate (`Record.ID`), always used for routing, and never editable.

## Routes

All paths are relative to `BasePath`.

| Method | Path | Authorization |
|---|---|---|
| GET | `/` | authenticated dashboard |
| GET/POST | `/login` | public, CSRF/Origin protected |
| POST | `/logout` | authenticated + CSRF |
| GET | `/assets/*` | public embedded allowlist |
| GET | `/r/{resource}` | `list` |
| GET | `/r/{resource}/new` | `create` |
| POST | `/r/{resource}` | `create` |
| GET | `/r/{resource}/records/{id}` | `read` (checked before loading the record) |
| GET | `/r/{resource}/records/{id}/edit` | `update` + `read` |
| POST | `/r/{resource}/records/{id}` | `update` + `read` |
| POST | `/r/{resource}/records/{id}/delete` | `delete` + `read` |
| GET/POST | `/r/{resource}/records/{id}/actions/{action}` | `action` + `read` |

Status mapping: 400 invalid query/form, 401 unauthenticated, 403 CSRF/authorization, 404 unknown resource/record, 405 method, 409 conflict, 413 oversized body, 415 wrong content type, 422 validation, 429 login rate limit, 500 internal, 503 unavailable (audit/session store), 504 timeout.

## List query protocol

GET parameters:

| Parameter | Meaning |
|---|---|
| `page` | 1..10000; default 1 |
| `size` | 1..`MaxPageSize`; default `DefaultPageSize` |
| `q` | search, max 128 characters, only `Searchable` fields |
| `sort` | logical field name; only `Sortable` |
| `dir` | `asc` or `desc` (requires `sort`) |
| `f.<field>.<op>` | filters, only `Filterable` fields |

Operators: `eq` (all kinds), `contains` (string/text), `gte`/`lte` (int/decimal/datetime). Empty filter values are treated as “any” and omitted. Repeated scalar parameters and unknown parameters are rejected with 400.

The core builds `ListQuery.SelectFields`, `SearchFields`, filters and sort from the registry. The browser cannot choose columns.

Pagination always adds the primary key as a stable tie-breaker. Page numbers beyond the result set render an empty state without rewriting the URL.

## Forms

- Content type must be `application/x-www-form-urlencoded`; max body 64 KiB.
- Only registered fields plus `_csrf`, `_version`, `_intent` are accepted.
- Repeated fields and unknown fields are rejected with 400.
- Nullable fields can be cleared with `_null.<field>=1`; empty non-string input is treated as omitted. In the GORM provider, nullable fields must map to pointer Go fields so SQL NULL is preserved.
- `Required` is enforced for create/action and for submitted update fields.
- `_version` is required by providers configured with a version column; stale values produce 409.
- Successful non-HTMX POST returns `303` to the canonical detail/list. HTMX returns `200` with `HX-Redirect`.
- Validation (422) and conflict (409) responses render the form fragment with submitted values preserved; `admin.js` enables HTMX swapping only for 422/409.

## Custom actions

```go
admin.Action{
    Name: "grant-credits", Label: "Grant credits",
    ConfirmMessage: "Calls the host wallet service. A reason is required.",
    Fields: []admin.Field{{Name: "credits", Label: "Credits", Kind: admin.KindInt, Required: true},
                          {Name: "reason", Label: "Reason", Kind: admin.KindText, Required: true}},
    Handler: func(ctx context.Context, in admin.ActionInput) (admin.ActionResult, error) {
        // Re-check business state and actor authority inside the host service (TOCTOU).
        // in.Actor.ID, in.RecordID, in.Values, in.IdempotencyKey
        return admin.ActionResult{Message: "Grant recorded."}, nil
    },
}
```

- GET renders a confirmation form and issues a one-time server-side intent token bound to actor + resource + record + action, expiring after 15 minutes.
- POST consumes the token. Replaying the same token returns 409 and **does not call the handler**.
- Reopening the action issues a new token.
- The framework performs authorization before loading the record, then calls the handler with a timeout.
- Hosts must enforce their own idempotency (for example a unique constraint on `IdempotencyKey`) for safety-critical operations. The framework’s token prevents accidental double submission in the admin UI but is not a distributed transaction.
- Actions are synchronous; batch/async execution is not part of v0.1.

## Errors from providers

Providers return sentinel errors so the core can map them safely:

| Error | HTTP | Meaning |
|---|---|---|
| `ErrNotFound` | 404 | record missing (also malformed IDs) |
| `ErrForbidden` | 403 | provider-level policy rejection |
| `ErrConflict` | 409 | unique constraint / stale version |
| `ErrUnsupported` | 400 | operation not available |
| `ErrUnavailable` | 503 | dependency unavailable |
| `core.NewValidationError(map[string]string{...})` | 422 | field-level messages |
| other | 500 | generic; never displayed |

Database error text is logged server-side and never rendered. See [custom-provider.md](custom-provider.md).
