# Custom data providers

A `DataProvider` binds a resource to a data source. Providers execute already-normalized access; they never decide which HTTP fields are visible and never receive SQL, table or column names from requests.

```go
type DataProvider interface {
    Capabilities() []admin.Operation
    List(ctx context.Context, q admin.ListQuery) (admin.ListResult, error)
    Get(ctx context.Context, id string, selectFields []string) (admin.Record, error)
    Create(ctx context.Context, m admin.Mutation) (admin.Record, error)
    Update(ctx context.Context, id string, m admin.Mutation) (admin.Record, error)
    Delete(ctx context.Context, id, version string) error
}
```

## Responsibilities

1. **Concurrent safety.** The same provider serves concurrent requests. Do not mutate shared query builders, maps or records.
2. **Respect context.** Return `context.Canceled` / `context.DeadlineExceeded` unchanged; the web layer maps them to 408/504.
3. **Projection.** `SelectFields`, `SearchFields` and `ReturnFields` come from the registry. Return only requested values. The core projects again before rendering, but providers should not fetch secrets unnecessarily.
4. **IDs.** `Record.ID` is a stable logical string; convert to integer/UUID internally. Reject IDs longer than 128 bytes and malformed IDs as `admin.ErrNotFound`.
5. **No raw request data.** Never accept table names, column names, JOINs or SQL from `ListQuery`/`Mutation`.
6. **Preserve zero values.** `false`, `0` and `""` are real values. A missing key means “not submitted”.
7. **Error contract.** Wrap sentinels so `errors.Is` works. Use `admin.NewValidationError(map[string]string{...})` for field errors. Other errors are logged and shown as generic 500.
8. **Capabilities.** `Capabilities()` should list only operations the provider really supports. Registry registration takes the intersection with the resource's enabled operations.
9. **Versioning.** If supported, treat `Mutation.Version` as opaque. Return `admin.ErrConflict` when the conditional update/delete affects no row but the record exists.
10. **Scope.** For tenant/row-level isolation, force the scope inside every List/Count/Get/Create/Update/Delete call. Do not rely on UI filters.

## Cluster-wide constraints

- List and Count do not form a consistent snapshot; concurrent changes are allowed.
- Do not return an error page with stack traces or database messages.
- Do not start long transactions around generic business writes; the host service owns transaction boundaries.

## Example skeleton

```go
type provider struct { db *sql.DB }

func (p *provider) Capabilities() []admin.Operation {
    return []admin.Operation{admin.OpList, admin.OpRead}
}

func (p *provider) List(ctx context.Context, q admin.ListQuery) (admin.ListResult, error) {
    if err := ctx.Err(); err != nil { return admin.ListResult{}, err }
    // Build a query only from q.SelectFields/q.Sort/q.Filters.
    // Bind every value as a placeholder. Return only selected fields.
    return admin.ListResult{Rows: rows, Total: total}, nil
}

func (p *provider) Get(ctx context.Context, id string, fields []string) (admin.Record, error) {
    // malformed id -> admin.ErrNotFound
}

func (p *provider) Create(context.Context, admin.Mutation) (admin.Record, error) {
    return admin.Record{}, admin.ErrUnsupported
}
func (p *provider) Update(context.Context, string, admin.Mutation) (admin.Record, error) {
    return admin.Record{}, admin.ErrUnsupported
}
func (p *provider) Delete(context.Context, string, string) error { return admin.ErrUnsupported }
```

## Field validation hook

If a provider can detect type mismatches, implement:

```go
type FieldValidator interface {
    ValidateFields(fields []admin.Field) error
}
```

The registry calls it during `Register`. The GORM provider uses it to reject a logical `int` mapped to a string column, etc.

## Slices for provider errors

```go
var (
    ErrNotFound    = admin.ErrNotFound
    ErrForbidden   = admin.ErrForbidden
    ErrConflict    = admin.ErrConflict
    ErrUnsupported = admin.ErrUnsupported
    ErrUnavailable = admin.ErrUnavailable
)
```

## GORM provider specifics

`gormprovider.New(db, Mapping)`:

- `Model` must be a pointer to a struct.
- `PrimaryKey` and `Fields` use **Go struct field names**; never SQL.
- Rejects associations, serializers, pointers, auto-increment business fields, unknown fields and unsafe identifiers.
- `VersionField` must be an integer column. Updates use `WHERE id AND version` and increment atomically.
- Nullable logical fields must map to pointer Go fields (`*string`, `*int`, `*bool`, `*time.Time`). This preserves the difference between an empty string/zero and SQL NULL. Registration rejects nullable fields mapped to non-pointer fields.
- Decimal fields cannot map to `float32`/`float64`; use a decimal string or integer minor units.
- `WritableOperations` explicitly enables create/update/delete. List/read are always available.
- `AllowSoftDelete` requires `gorm.DeletedAt`; hard delete is never exposed.
- Selects explicit columns, no `SELECT *`, no `Preload`.
- `LIKE` patterns escape `!`, `%` and `_` and use `ESCAPE '!'`, portable across SQLite and MySQL.
- MySQL `0 affected rows` no-op updates are distinguished from version conflicts.

Without `VersionField`, updates are last-write-wins. Document that in the host project and avoid it for financial or safety-critical state.
