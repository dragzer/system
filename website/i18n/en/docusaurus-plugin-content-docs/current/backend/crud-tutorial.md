# Handwritten CRUD practice

This chapter describes step by step a "customer tag (`demo_tag`)" addition, deletion, modification and query interface that complies with the dragz architecture specification. Upon completion you will understand: the complete connection between migration SQL, Repository, Handler, routing declaration, audit directory, button permissions, OpenAPI and front-end mounts.

## 0. Where to put it: core extension or standalone plugin?

- If it is an independent business domain (CRM, mall, work order, etc.), it is recommended to make it into a plugin `plugins/crm` (the `plugin` prefix avoids dependence on the core `httpapi`), refer to [Get started quickly with plugin development](/plugin/quickstart).
- In order to show the core link, this chapter demonstrates adding a `demo_tag` small module (placed in `internal/httpapi/demo_tag.go`) in the `system` core domain. If written as a plugin, just replace `ok`/`fail`/`decode` with `httpx.OK`/`httpx.Fail`/`httpx.Decode` in the Handler. The logic is exactly the same.

## 1. Database migration (with RLS and audit columns)

The standard security form of the dragz tenant table includes:

- `id` auto-increment primary key, `tenant_id` non-empty tenant column;
- Business column + `created_at` / `updated_at` / `created_by` / `updated_by` audit column + `deleted_at` soft delete column;
- `ENABLE` + `FORCE ROW LEVEL SECURITY` and `app_rls_bypass()` strategies;
- `app_fill_tenant_id()` trigger (the current session `app.tenant_id` is populated by default, if even the session tenant is empty, an error will be reported and the guess will be rejected).

Create a new migration file in `backend/migrations/` that conforms to the rules of `NNN_snake_name.sql` (for example, `002_demo_tag.sql`, `scripts/check-migrations.sh` requires a three-digit prefix to be globally unique):

```sql
CREATE TABLE IF NOT EXISTS demo_tag (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  name VARCHAR(64) NOT NULL,
  color VARCHAR(32) NOT NULL DEFAULT '',
  sort INT NOT NULL DEFAULT 0,
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  created_by BIGINT NOT NULL DEFAULT 0,
  updated_by BIGINT NOT NULL DEFAULT 0,
  deleted_at TIMESTAMPTZ NULL
);

-- Unique names within a tenant under soft delete semantics: use partial unique indexes instead of table-level UNIQUE constraints
CREATE UNIQUE INDEX IF NOT EXISTS uk_demo_tag_tenant_name
  ON demo_tag (tenant_id, name) WHERE deleted_at IS NULL;

ALTER TABLE demo_tag ENABLE ROW LEVEL SECURITY;
ALTER TABLE demo_tag FORCE ROW LEVEL SECURITY;

DROP POLICY IF EXISTS demo_tag_tenant_policy ON demo_tag;
CREATE POLICY demo_tag_tenant_policy ON demo_tag
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());

CREATE TRIGGER demo_tag_fill_tenant_id
  BEFORE INSERT ON demo_tag
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();
```

:::warning Permissions and owner roles
The migration is performed as `MigrateDataSource` (`dragz_migrate` role). After creating the table, confirm that the running account `dragz_app` has the permission to add, delete, modify, and query tables and sequences (baseline initialization and `ALTER DEFAULT PRIVILEGES FOR ROLE dragz_migrate` have default authorization, if the role name has been changed, please check the grants).
:::

## 2. Audit directory statement

`module` and `action` of the operation log must exist in `sys_audit_catalog`, otherwise the CHECK constraint will be violated when inserting the log.

- If you choose `AuditModule` to match the existing module (such as hanging under the system general module), there is no need to add a new module;
- The module in this example uses `system.tag`, and the action reuse already includes `create`/`update`/`delete`. It is necessary to add a module directory record to `sys_audit_catalog` (`INSERT INTO sys_audit_catalog (kind, code, label_zh, label_en, owner_plugin) VALUES ('module','system.tag','Tag Management','Tag Management','') ON CONFLICT (kind, code) DO NOTHING;` can be executed in the migration SQL, and the primary key is `(kind, code)`).

`kernel.Build` will verify the audit contract of non-public non-GET routes when starting: the module/action must be in the directory, so if you miss this step, an error will be reported directly.

## 3. Write the data access layer (`internal/store/demo_tag.go`)

Two ways to choose from:
1. **sqlc (mainstream)**: Write SQL with `-- name: ... :one/:many/:exec` annotations in `backend/queries/demo_tag.sql`, run `sqlc generate` to generate `internal/store/sqlc` code, and call it through `sqlcstore.New(DBTX(ctx, r.db))` in the Repository. See [Data access layer and sqlc](/backend/store-sqlc) for details.
2. **Native `database/sql`** (method used by `gen-module`): Use `DBTX(ctx, r.db)` to get the executor.

The following uses method 2 to display the complete Repository:

```go
package store

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

type DemoTag struct {
	ID        uint64     `json:"id"`
	TenantID  uint64     `json:"-"` // Do not expose internal tenant IDs to the front end or return them on demand
	Name      string     `json:"name"`
	Color     string     `json:"color"`
	Sort      int        `json:"sort"`
	Enabled   bool       `json:"enabled"`
	CreatedAt time.Time  `json:"createdAt"`
	UpdatedAt time.Time  `json:"updatedAt"`
}

type DemoTagInput struct {
	Name    string `json:"name"`
	Color   string `json:"color"`
	Sort    int    `json:"sort"`
	Enabled *bool  `json:"enabled"`
}

type DemoTagRepository struct{ db *DB }

func NewDemoTagRepository(db *DB) *DemoTagRepository { return &DemoTagRepository{db: db} }

func (r *DemoTagRepository) List(ctx context.Context, keyword string, page, pageSize int) ([]DemoTag, int64, error) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 || pageSize > 200 {
		pageSize = 20
	}
	exec := DBTX(ctx, r.db)
	var total int64
	// Explicitly bring tenant_id = app_current_tenant_id() double insurance, filter by tenant even if the administrator is running in a bypass session
	where := `deleted_at IS NULL AND tenant_id = app_current_tenant_id()
	          AND ($1 = '' OR name ILIKE '%' || $1 || '%')`
	if err := exec.QueryRowContext(ctx, `SELECT COUNT(*) FROM demo_tag WHERE `+where, keyword).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := exec.QueryContext(ctx, `SELECT id, tenant_id, name, color, sort, enabled, created_at, updated_at
		FROM demo_tag WHERE `+where+` ORDER BY sort ASC, id DESC LIMIT $2 OFFSET $3`,
		keyword, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := make([]DemoTag, 0) // An empty list returns [] instead of null
	for rows.Next() {
		var t DemoTag
		if err := rows.Scan(&t.ID, &t.TenantID, &t.Name, &t.Color, &t.Sort, &t.Enabled, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, 0, err
		}
		items = append(items, t)
	}
	return items, total, rows.Err()
}

func (r *DemoTagRepository) Create(ctx context.Context, operatorID uint64, in DemoTagInput) (uint64, error) {
	enabled := true
	if in.Enabled != nil {
		enabled = *in.Enabled
	}
	var id uint64
	// created_by and updated_by initially take the current operator
	err := DBTX(ctx, r.db).QueryRowContext(ctx, `
		INSERT INTO demo_tag (name, color, sort, enabled, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, $5) RETURNING id`,
		in.Name, in.Color, in.Sort, enabled, operatorID).Scan(&id)
	return id, err
}

func (r *DemoTagRepository) Update(ctx context.Context, id, operatorID uint64, in DemoTagInput) error {
	res, err := DBTX(ctx, r.db).ExecContext(ctx, `
		UPDATE demo_tag SET name=$2, color=$3, sort=$4, enabled=COALESCE($5, enabled),
		  updated_at=NOW(), updated_by=$6
		WHERE id=$1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL`,
		id, in.Name, in.Color, in.Sort, in.Enabled, operatorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows // It will be treated as "does not exist or does not belong to the current tenant"
	}
	return nil
}

func (r *DemoTagRepository) Delete(ctx context.Context, id, operatorID uint64) error {
	res, err := DBTX(ctx, r.db).ExecContext(ctx, `
		UPDATE demo_tag SET deleted_at=NOW(), updated_at=NOW(), updated_by=$2
		WHERE id=$1 AND tenant_id = app_current_tenant_id() AND deleted_at IS NULL`,
		id, operatorID)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

var ErrDemoTagNotFound = errors.New("demo tag not found")
```

**Key point analysis**:

- `DBTX(ctx, r.db)` returns a packaging executor: if there is a `*Tx` transaction written by the `Tenant` middleware on `ctx` (`set_config('app.tenant_id', ...)` has been executed in it), SQL will be executed in the transaction; if there is no transaction context, it will fall back to the connection pool, and RLS will not be able to find other tenant data.
- **Soft deletion + partial unique index**: `uk_demo_tag_tenant_name` with `WHERE deleted_at IS NULL`, so the tag with the same name can be rebuilt after deletion; do not use bare `UNIQUE(name)` directly.
- **Paging parameter boundary**: `pageSize` must have an upper limit (200 in the example) to prevent external `pageSize=1000000` from exploding the memory.

## 4. Write Handler and routing declaration (`internal/httpapi/demo_tag.go`)

Handler signature is fixed to `func(ctx *app.Context) http.HandlerFunc`. The core package returns the result through a thin wrapper function of `response.go`:

- `ok(w, r, data)` → output `{"code":0,"message":"ok","data":...}` (HTTP 200)
- `fail(w, r, httpStatus, bizCode, i18nKey)` → Output localized error packet (internally translated by `httpx.Localized` according to the requested language `i18nKey`)
- `decode(w, r, &req)` → Automatically returns 400 if JSON parsing fails, directly `return` when returning `false`

```go
package httpapi

import (
	"database/sql"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/zeromicro/go-zero/rest/pathvar"

	"dragz-admin/backend/internal/app"
	"dragz-admin/backend/internal/plugin"
	"dragz-admin/backend/internal/store"
)

// demoTagAuditModule It needs to exist in sys_audit_catalog to avoid kernel startup audit contract check failure.
// If it is hung under the dictionary module, you can also use MenuCode directly and set AuditModule as a declared module.
func DemoTagRoutes() []plugin.Route {
	return []plugin.Route{
		{Method: http.MethodGet, Path: "/api/system/demo-tags", Permission: "system:tag:query", MenuCode: "system_dict", MenuName: "Query tags", AuditModule: "system.tag", Handler: listDemoTagsHandler},
		{Method: http.MethodPost, Path: "/api/system/demo-tags", Permission: "system:tag:create", MenuCode: "system_dict", MenuName: "Create tag", AuditModule: "system.tag", Handler: createDemoTagHandler},
		{Method: http.MethodPut, Path: "/api/system/demo-tags/:id", Permission: "system:tag:update", MenuCode: "system_dict", MenuName: "Update tag", AuditModule: "system.tag", Handler: updateDemoTagHandler},
		{Method: http.MethodDelete, Path: "/api/system/demo-tags/:id", Permission: "system:tag:delete", MenuCode: "system_dict", MenuName: "Delete tag", AuditModule: "system.tag", Handler: deleteDemoTagHandler},
	}
}
```

:::note Decoupling permission code actions and audit actions
The permission code is set to `system:tag:query/create/update/delete` above, and `AuditModule` explicitly writes `system.tag`. If you write `Permission` as `system:demo-tag:query`, the automatically derived parent menu candidate is `[system_demo_tag, system]`. Only if you explicitly specify `MenuCode: "system_dict"` (or the `system_demo_tag` page menu you built yourself) will it be stably linked to the target page. **Don't hang the permission button on the `system` directory just to save trouble** (Although the `system` menu code does not exist in the page menu, `parentOf` will directly become unresolved if it cannot be found).
:::

Specific Handler implementation example:

```go
func createDemoTagHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var req store.DemoTagInput
		if !decode(w, r, &req) {
			return
		}
		req.Name = strings.TrimSpace(req.Name)
		if req.Name == "" || len([]rune(req.Name)) > 64 {
			fail(w, r, http.StatusBadRequest, 40001, "errors.demo_tag_name_invalid")
			return
		}
		uid, _ := ctxkey.UserIDFrom(r.Context()) // Obtain users based on the actual ctxkey value function signature of the project ID
		repo := store.NewDemoTagRepository(ctx.DB)
		id, err := repo.Create(r.Context(), uid, req)
		if err != nil {
			if isUniqueViolation(err) { // Reuse the only conflict judgment in the store, or capture pgx 23505
				fail(w, r, http.StatusConflict, 40903, "errors.demo_tag_exists")
				return
			}
			fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		ok(w, r, map[string]any{"id": id})
	}
}
```

At the end of `Routes()` in `internal/httpapi/routes.go` (before the plugin routing synchronization area or according to the golden agreed position) append:

```go
// Note that the append position is consistent with the routes.golden append-only constraint
```

Then run the test to update or check `internal/kernel/testdata/routes.golden` (when the gold sample test provides the `-update` flag, only use: `go test ./internal/kernel -run TestRoutesGolden -update` for the corresponding test, the specific test name is based on the gold sample test function under `internal/kernel`), and execute `go run ./cmd/gen-api` to update `openapi.json`.

## 5. Place the button in the menu and make the character visible

1. If the button is hung under an existing page (such as `system_dict`), `SyncPermissionMenus` will automatically insert `system:tag:create` and other button rows in `sys_menu` when starting.
2. Log in with the platform super administrator → "Tenant Center → Role Management" → Check the newly added button permissions for the target role → Save.
3. If you want to appear in the sidebar as an independent page, you also need:
   - Add a `page` menu in "Platform Management → Menu Management" (`/platform/menus`) and fill in `route_path` (such as `/settings/demo-tags`) and `component` (such as `/system/demo-tag/index`);
   - Fill in the page menu code into the route `MenuCode`, so that the button hangs below it;
   - Add this menu to `sys_plan_menu` of the package in package management (otherwise, non-super-managed tenants will be filtered by package boundaries even if their roles are checked);
   - Check Authorization in role management.

## 6. Front-end page and API access

1. Write the request function in `frontend/admin/src/api/` (refer to the `GET/POST/PUT/DELETE` and `/enabled` specifications for `api/system.ts`, see [Front-end request layer](/frontend/request-auth)).
2. Write page components in `frontend/admin/src/pages/system/demo-tag/index.tsx`, export the page components and register them in `src/router/page-map.tsx`:
   ```tsx
   '/system/demo-tag/index': named(() => import('@/pages/system/demo-tag/index'), 'DemoTagPage'),
   ```
3. Use `hasAccessByCodes(['system:tag:create'])` to show or hide the button (superpipe is always true, no wildcard), or encapsulate it with components.
4. Complete the Chinese and English entries `zh.json` / `en.json` (the frontend has `pnpm check:i18n` to verify the Chinese and English key alignment).

## 7. Checklist for common rollover points

| phenomenon | root cause | Solution |
| --- | --- | --- |
| Start reporting `route conflict` | Duplicates existing `METHOD + Path` | Change the path or merge Handler using `AnyOf` |
| Audit contract error reported at startup | `AuditModule`/`AuditAction` is not in `sys_audit_catalog` | Migrate the inserted directory first, or change `AuditModule` to point to the existing module, or explicitly `Audit: false` (only pure queries/special write operations without auditing) |
| Start reporting `has no owning menu` | The button cannot deduce the existing parent menu code | Explicitly set the existing `MenuCode` and ensure that the menu SQL has built the row |
| The list always returns an empty array, no error is reported | The query is not run in the `Tenant` transaction, and 0 rows are matched under RLS; or the explicit SQL is hard-coded tenant error | Confirm that the route is not `Public: true` (the public route does not use Tenant transactions!) and execute it with `DBTX(ctx, r.db)` |
| Insert quote `null value in column "tenant_id"` | There is no `app_fill_tenant_id()` trigger and `tenant_id` is not transmitted, or the bypass transaction does not set `app.tenant_id` | Build triggers and RLS according to Section 1; bypass background tasks need to explicitly include `tenant_id` |
| CI reports `openapi.json` inconsistent | OpenAPI was not regenerated after changing the route | `cd backend && go run ./cmd/gen-api` |
