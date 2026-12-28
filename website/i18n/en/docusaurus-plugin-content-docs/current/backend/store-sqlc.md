# Data access layer and sqlc

dragz's data access layer consists of three parts:

1. **PostgreSQL 16**: The only database engine that relies heavily on **Row Level Security (RLS)** and session parameters `app.tenant_id` / `app.rls_bypass`.
2. **`database/sql` + pgx v5**: Unify the underlying driver interface (**does not use** go-zero's `sqlx`). The project has three independent database connection pool roles: `ctx.DB` (running limited role `dragz_app`), `ctx.SchemaDB` (migration/owner role `dragz_migrate`), `ctx.PlatformDB` (bypass role `dragz_platform`).
3. **sqlc v2**: Compile `backend/queries/*.sql` into type-safe Go code to `internal/store/sqlc` (package name `sqlcstore`). The Repository layer encapsulates transaction routing, error mapping and domain logic on top of it.

## 1. How to pass transaction context to query (core mechanism)

This is the most subtle and easily misunderstood aspect of the entire storage layer. Related documents: `backend/internal/store/session_dbtx.go`.

### 1.1 Why Repository is not bound to fixed connections when it is constructed

Repository usually executes `sqlcstore.New(...)` once during construction. If the underlying `*sql.DB` connection pool is directly tied to `Queries`, then even if the request enters a transaction opened by the `Tenant` middleware, the SQL issued by sqlc will still go to **another connection** in the connection pool, resulting in:

- Multi-step business writes are not in the same transaction (partial success cannot be rolled back);
- The connection where SQL is located does not have `set_config('app.tenant_id', ...)`, and the RLS policy cannot match the current tenant.

### 1.2 `ctxDBTX` and `DBTX(ctx, fallback)`

The project uses the `ctxDBTX` wrapper to defer the timing of "selecting a connection" to **every method call**:

- Each time `QueryContext` / `QueryRowContext` / `ExecContext` is called, first check `ctxkey.TxFrom(ctx)`:
  - If there is `Tenant` transaction in `ctx` (`Tenant` middleware BeginTx and then put into context through `ctxkey.WithTx`), all queries will go through this `tx` and automatically inherit the tenant ID set by `SET LOCAL` (`set_config(..., true)`);
  - If there is no transaction in `ctx`, it will be executed directly in the underlying connection pool (`ctxDBTX.pool`).
- Three helpers are at your disposal:

| function/type | Usage | scene |
| --- | --- | --- |
| `store.DBTX(ctx, fallback)` | Return `sqlcstore.DBTX`: If `ctx` has a transaction, return `*Tx`, otherwise wrap `fallback` (`*store.DB` or `*sql.DB`) into `ctxDBTX` | Handwritten native SQL warehouse or dynamic construction `Queries` |
| `store.Queries(ctx, fallback)` | Equivalent to `sqlcstore.New(DBTX(ctx, fallback))` | The most concise way to write every time you need to get sqlc `*Queries` according to the current ctx |
| `newSessionDBTX(db)` (private in package) | `ctxDBTX{pool: db.DB}` is bound during construction, and each method call automatically fetches the transaction from the incoming `ctx` | After the Repository initializes `q := sqlcstore.New(newSessionDBTX(db))` once, directly `r.q.Method(ctx, ...)` |

:::danger It intentionally doesn't automatically help you BeginTx
The `session_dbtx.go` comment clearly records a history: in the early days, there was an attempt to implicitly start a transaction when there was no transaction, and even used the `unsafe` patch `database/sql` internal state to guess when to Commit - this approach was later completely abandoned.

The current rule is: **`ctxDBTX` will never open a transaction by himself**. When there is no transaction context, the query is directly hit to the connection pool. Under FORCE RLS and non-supervisory role, it will fail-closed (fail-closed) because `tenant_id = app_current_tenant_id()` (return NULL) cannot match any rows, instead of leaking other tenant data.
:::

So:
- **HTTP Protected Request** (Non-Public): Transactions with `Tenant` middleware automatically (`Tenant` middleware is also responsible for committing/rolling back according to HTTP status code, >=500 or panic rolling back, and the rest committing, see [Request processing chain and transactions](/architecture/request-pipeline)).
- **Background tasks/event subscriptions/`Public: true` but need to check the database interface**: there is no automatic `Tenant` transaction, you need to **explicitly open the transaction** in the Repository or Service method and set the correct session variables (refer to the template in Section 4 below).

## 2. Detailed explanation of sqlc configuration (`backend/sqlc.yaml`)

```yaml
version: "2"
sql:
  - engine: postgresql
    schema: schema            # Parse DDL to derive table structure from schema directory
    queries: "queries/*.sql"  # SQL Query source files
    gen:
      go:
        package: sqlcstore
        out: internal/store/sqlc
        sql_package: "database/sql"
        emit_json_tags: true
        emit_empty_slices: true
        emit_pointers_for_null_types: false
        overrides: ...        # See type coverage table below
```

### 2.1 Type overrides

| Configuration | Mapping results | Reasons/Precautions |
| --- | --- | --- |
| `pg_catalog.int8` (non-empty default) | `uint64` | The primary key and ID of the whole project default to `uint64`; if the ordinary count/numeric column is int8, it will also be mapped to `uint64`. In the case of negative numbers, please note the following exceptions. |
| `pg_catalog.int8` (nullable) | `sql.NullInt64` | nullable bigint |
| `pg_catalog.int4` / `int2` | `int32` / `int16` | |
| `pg_catalog.bool` | `bool` | |
| `uuid` | `string` | |
| `pg_catalog.numeric` | `string` | To prevent the loss of amount/multiply floating point precision, use `strconv.ParseFloat` or decimal library to parse in Go (member's `points_rate` does this) |
| Column-level coverage: `member_ledger.points_delta`, `growth_delta`, `points_after`, `growth_after`, `member_tenant_member.points`, `growth`, `member_level.min_growth` | **`int64`** | The points/growth value has positive and negative increases and decreases (negative delta) and cannot be overwritten by global `int8 → uint64` into an unsigned integer. |
| Column level coverage: `sys_notice_read.read_at` | `sql.NullTime` | The scalar subquery may return NULL, sqlc misjudges it as NOT NULL from the column definition, and forces `NullTime` to be specified. |

**Inspiration for you**: When adding a `BIGINT` column of points/inventory increase and decrease type, if negative values ​​are allowed, you must check whether `sqlc.yaml` needs to be covered by `column` level `int64`. Otherwise, the generated Go code will be `uint64`, and negative increments will cause problems during compilation or conversion.

## 3. Write sqlc query and generate code

### 3.1 Add SQL files under `queries/`

For example `backend/queries/demo_order.sql`:

```sql
-- name: ListDemoOrders :many
SELECT id, tenant_id, order_no, status, created_at
FROM demo_order
WHERE deleted_at IS NULL
  AND tenant_id = app_current_tenant_id()
  AND ($1::text = '' OR order_no ILIKE '%' || $1 || '%')
ORDER BY id DESC
LIMIT $2 OFFSET $3;

-- name: GetDemoOrderByID :one
SELECT id, tenant_id, order_no, status, created_at
FROM demo_order
WHERE id = $1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL;

-- name: CreateDemoOrder :one
INSERT INTO demo_order (order_no, status, created_by, updated_by)
VALUES ($1, $2, $3, $3)
RETURNING id;

-- name: SoftDeleteDemoOrder :execrows
UPDATE demo_order
SET deleted_at = NOW(), updated_at = NOW(), updated_by = $2
WHERE id = $1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL;
```

Writing specifications:

- The query label is placed at the top of the file (sqlc supports the file-level `-- name: ... :exec` prefix), and the parameters use the `$1` position placeholder (or use `sqlc.arg(...)` / `sqlc.narg(...)` to name the parameters); when the type is unclear, use `($1::text = '' OR ...)` explicit cast to avoid errors when sqlc infers the parameter type.
- Explicitly write `deleted_at IS NULL` and `tenant_id = app_current_tenant_id()` double insurance: RLS is the bottom line, explicit SQL predicates allow you to not accidentally retrieve the entire table even if you temporarily run multiplexed queries in the `rls_bypass` session.
- The number of affected rows returned by the update is `:execrows` (the number of rows returned is `int64`, so when there are 0 rows, `sql.ErrNoRows` is returned to indicate that the resource does not exist or does not belong to the tenant), which is safer than `:exec`.

### 3.2 Run, generate and write Repository

```bash
cd backend
sqlc generate
```

Then write Repository in `internal/store/<domain>.go`:

```go
type DemoOrderRepository struct {
    db *DB
    q  *sqlcstore.Queries // If binding is used during construction, q is initialized using newSessionDBTX(db)
}

func NewDemoOrderRepository(db *DB) *DemoOrderRepository {
    return &DemoOrderRepository{
        db: db,
        q:  sqlcstore.New(newSessionDBTX(db)),
    }
}

func (r *DemoOrderRepository) List(ctx context.Context, keyword string, page, pageSize int) ([]sqlcstore.ListDemoOrdersRow, int64, error) {
    // Method 1: Use r.q.Method(ctx, ...) directly - newSessionDBTX is internally ctxDBTX, and it is automatically fetched from ctx every time it is called. tx
    // Method 2: Local construction sqlcstore.New(DBTX(ctx, r.db)).Method(ctx, ...)
    q := sqlcstore.New(DBTX(ctx, r.db))
    return q.ListDemoOrders(ctx, sqlcstore.ListDemoOrdersParams{ /* ... */ })
}
```

Note that the list method generated by sqlc will return an empty slice with `emit_empty_slices: true` when the result is empty; if the handwritten scanning loop must also be `make([]T, 0)`, let JSON be serialized into `[]` instead of `null` (the front-end table will easily report `.map is not a function` for `null`).

## 4. Open multi-tenant transactions outside of the request transaction

### 4.1 Platform background tasks: across all tenants

When cleanup tasks, scheduled scheduling, etc. need to process data across tenants, use `ctxkey.WithRLSBypass(ctx, true)` to enable transactions with bypass (example taken from `internal/jobs/handlers.go`'s `runPlatformScope`):

```go
err := func() error {
    tx, err := db.BeginTx(ctxkey.WithRLSBypass(ctx, true), nil)
    if err != nil {
        return err
    }
    defer func() { _ = tx.Rollback() }()
    if err := doCleanWork(ctx, tx); err != nil {
        return err
    }
    return tx.Commit()
}()
```

`store.DB.BeginTx` will internally recognize the `WithRLSBypass` mark on the context and execute `set_config('app.rls_bypass', 'on', true)` (corresponding to PostgreSQL's `SET LOCAL`, which will automatically expire at the end of the transaction and will not pollute the next borrower in the connection pool).

### 4.2 Event handler: only handle a specified tenant

The payload of a cross-plugin event (such as `mall.order.paid`) has a clear `tenant_id`. The standard approach is to use RLS bypass to open the transaction and explicitly pass in the `tenant_id` parameter in SQL (the order event processing of the `member` plugin uses this mode), while still verifying that the target record belongs to the `tenant_id`.

### 4.3 Nested transactions and Savepoint

Calling `tx.BeginTx(...)` again in a transaction that already has `*store.Tx` will not open a new connection to the database, but will create **`SAVEPOINT sp_<n>`**. Rolling back the inner transaction only rolls back to the savepoint, which facilitates independent rollback of sub-steps without destroying the entire outer business transaction.

## 5. Unique constraints and common SQLSTATE error handling

The backend converts pgx original errors (`Code` of `*pgconn.PgError`, such as `23505` unique conflicts, `23503` foreign key constraints) through the wrapper function of `internal/store` (such as `wrapDuplicate` → `ErrDuplicateEntry`) into domain errors, and then `MapRBAC` / `MapUserSave` / in `internal/pkg/errors/mapper.go` `MapDictionary` / `MapSettings` / `MapNotice` and other mappers map to standard `HTTPError` (HTTP status + business code + i18n message key).

Custom modules are recommended to maintain the same style: Repo returns semantic `ErrXxx` sentinel error, Handler branches with `errors.Is(err, store.ErrXxx)` and then calls `fail(w, r, ...)` or `httpx.FailHTTP(w, r, mapped)`. Do not return the original SQL error string directly to the frontend.
