# Code generator gen-module

`cmd/gen-module` (the core logic is in the `backend/codegen` package) is the **multi-tenant CRUD scaffolding generator** that comes with dragz. Its design goal is not to replace programmers in writing all the code, but to correctly generate the most easily missed multi-tenant security forms at once: `tenant_id` columns, `FORCE ROW LEVEL SECURITY`, soft deletion, explicit tenant filtering, audit columns, and permission code button declarations.

> The original words of the `codegen` package comment: "The reason for making this generator is because the tenant boundary is exactly where handwritten modules are most likely to make mistakes: tables that miss `tenant_id`, queries that do not verify members, and migrations that do not add FORCE RLS."

## 1. Command line parameters

Entry file: `backend/cmd/gen-module/main.go`

```bash
cd backend

# Preview the files to be generated (without saving to disk)
go run ./cmd/gen-module -spec article.yaml -dry-run

# Write to the current backend directory
go run ./cmd/gen-module -spec article.yaml -root .
```

| parameters | Default value | Description |
| --- | --- | --- |
| `-spec` | (required) | The storage path of YAML or JSON specifications; when the suffix is `.json`, it will be parsed according to JSON/YAML |
| `-root` | `.` | Target `backend` root directory, generated files and search `migrations/` are relative to it |
| `-dry-run` | `false` | Only print `==>File path` and the full text of the file to standard output without modifying the disk. |

**Anti-overwrite guarantee**: `codegen.Write` checks whether the target file already exists before writing. **As long as any target file already exists, an overall error will be reported and writing will be refused** (`xxx already exists; remove it first`). The code you have manually changed will not be overwritten. The migration version number is the maximum existing `NNN_` prefix of the `migrations/` directory + 1 (empty directories start from `001`).

## 2. Full field description of specification document (Spec)

```yaml
# article.yaml
module: article            # Module name, lower_snake_case, determines the file name and default menuCode
table: cms_article         # Optional, table name, default equal to module,lower_snake_case
title: Article Management # Required, Chinese display name (used to generate comments/menu labels)
route: /api/cms/articles   # Required, API prefix, match ^/[a-z0-9/_-]+$
permission: cms:article    # Required, permission prefix, must be strictly two paragraphs ^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$
menuCode: cms_article      # Optional, the page menu code mounted by the button, the default is equal to module
fields:
  - name: title
    type: string           # string | text | int | bool | time | decimal | json
    label: Title
    required: true         # Reject null values when adding
    nullable: false        # true When SQL allows NULL, Go generates pointer types
    searchable: true       # string/text After the field is set to true, participate in the list keyword ILIKE fuzzy search
    maxLength: 200         # string VARCHAR length of type, default 255, maximum 4000
  - name: summary
    type: text
    label: Summary
    nullable: true
  - name: published_at
    type: time
    label: Release time
    nullable: true
  - name: price
    type: decimal
    label: price
    # The field structure has no defaultValue attribute, and the column default value can be manually filled in after the migration is generated. DEFAULT
```

### Field verification rules (`Spec.Normalize()`)

`Load` performs strict pre-checking before writing files, and any illegal configuration will be rejected (half of the errors will not be generated):

| rules | Details |
| --- | --- |
| `module` / `table` | Must match `^[a-z][a-z0-9_]*$` (lowercase alphanumeric underscore starting with letter) |
| `route` | Must match `^/[a-z0-9/_-]+$`, `/` at the end is automatically removed |
| `permission` | Regular `^[a-z][a-z0-9_]*:[a-z][a-z0-9_]*$`, **can only be two paragraphs** (such as `cms:article` is legal, `cms:blog:article` is illegal!) |
| `fields` | At least one field; field name `lower_snake_case` and cannot be repeated |
| Preserve column name conflicts | `id`, `tenant_id`, `created_at`, `updated_at`, `deleted_at` **Not allowed to be declared in fields**, automatically added by the generator |
| `nullable` + `required` | Both cannot be `true` at the same time |
| `maxLength` | `string` defaults to 255. If it exceeds `4000`, an error "too large for VARCHAR" will be reported; `label` defaults to the field name if it is empty. |

### Field type mapping table

| Spec `type` | PostgreSQL column types | Go field type (non-null) | Go field type (`nullable: true`) |
| --- | --- | --- | --- |
| `string` | `VARCHAR(maxLength)` | `string` | `*string` |
| `text` | `TEXT` | `string` | `*string` |
| `int` | `BIGINT` | `int64` | `*int64` |
| `bool` | `BOOLEAN` | `bool` | `*bool` |
| `time` | `TIMESTAMPTZ` | `time.Time` | `*time.Time` |
| `decimal` | `NUMERIC(18, 2)` | `float64` | `*float64` |
| `json` | `JSONB` | `json.RawMessage` | `*json.RawMessage` |

Note: `decimal` is mapped to `float64` in Go. If the business is extremely sensitive to the accuracy of the amount (calculation in cents), it is recommended to change this field to `int64` in "cents" after generation and use `BIGINT` in the database.

## 3. Detailed explanation of generated products

No matter how complex the spec is, only **3 files** are generated:

### 3.1 `migrations/%03d_<table>.sql`

- Automatically include `id`, business column, `tenant_id`, audit column (`created_at`, `updated_at`, `created_by`, `updated_by`), `deleted_at`;
- Automatically add RLS enablement and enforcement policies (`app_rls_bypass() OR tenant_id = app_current_tenant_id()`).

:::warning The generator is migrated from the "core migration directory"
`gen-module` writes SQL to `backend/migrations/` (core migration mechanism). If you want to generate code for a **stand-alone plugin**:
- It is recommended to use `-dry-run` to get the content first, or move the SQL **to** `plugins/<pluginID>/migrations/001_<table>.sql` after generation, and rename and register `Migrations()` according to the plugin migration specifications (use `embed` + lexicographic version for plugin migration, see [Plugin database migration](/plugin/migration) for the rules);
- Automatic DROP for plugin table uninstallation also relies on you registering the table name in `Meta.DropTables`, and the generator will not change `plugin.go` for you.
:::

### 3.2 `internal/store/<module>.go`

Generate a **native `database/sql` warehouse** (note: the generated code embeds SQL strings and does not use the sqlc file of `queries/*.sql`, although the sqlc style is mentioned in the package comments):

- Type: `<Type>` (read model), `<Type>Create` (insert parameters), `<Type>Update` (partial update parameters, all business fields are pointers, `nil` means no modification);
- Constructor: `New<Type>Repository(db *DB) *<Type>Repository`;
- method:
  - `List<Type>s(ctx, keyword, page, pageSize) ([]<Type>, int64, error)`: `pageSize` limiter 1–200 (fallback 20 when crossing the boundary), the keyword only does `ILIKE '%'||$1||'%'` for the `string`/`text` field of `searchable`, and the condition is `TRUE` when there is no search field; paging SQL is executed through `DBTX(ctx, r.db)` and explicitly includes `tenant_id = app_current_tenant_id() AND deleted_at IS NULL`.
  - `Get<Type>(ctx, id)`: If not found, return `ErrNotFound`.
  - `Create<Type>(ctx, input <Type>Create) (uint64, error)`: INSERT with `RETURNING id`, automatically writes `created_by`/`updated_by`.
  - `Update<Type>(ctx, id, input <Type>Update) error`: dynamic concatenation of non-nil fields + `updated_at = NOW()`, with `tenant_id` and `deleted_at IS NULL` conditions.
  - `Delete<Type>(ctx, id)`: **Soft DELETE** (`UPDATE ... SET deleted_at = NOW()`, not a physical DELETE).

### 3.3 `internal/httpapi/<module>.go`

Generate `func <Type>Routes() []plugin.Route`, including 5 protected routes (**There is no separate permission code for `:detail`, and the detailed interface also reuses `:query`**):

| method | path | Permission code | Default `MenuCode` |
| --- | --- | --- | --- |
| GET | `<route>` | `<permission>:query` | `<menuCode>` |
| GET | `<route>/:id` | `<permission>:query` | `<menuCode>` |
| POST | `<route>` | `<permission>:create` | `<menuCode>` |
| PUT | `<route>/:id` | `<permission>:update` | `<menuCode>` |
| DELETE | `<route>/:id` | `<permission>:delete` | `<menuCode>` |

- All 5 routes are explicitly marked with `MenuCode`, so that the button can be accurately placed under the menu of the target page.
- The Handler contains input verification (`required`, upper limit of length, etc.) and response encapsulation, and returns the paging `items`/`total`/`page`/`pageSize` structure.

## 4. 6 things you must do manually after generation

The generator only writes the above 3 files and does not modify any existing files, so you still need to wire them manually:

1. **Register Route**: Expand and merge the return value of `<Type>Routes()` into the `Routes()` (core) of `internal/httpapi/routes.go` or the slice of your plugin `Routes()`.
2. **Confirm that the page menu line exists**: The menu corresponding to `menuCode` (default `module`, such as `article`) must exist in `sys_menu` and be of non-button type, otherwise the button cannot be hung (if the core route is not parsed, an error will be reported directly, and the plugin will skip it). You can insert this menu in advance using bootstrap SQL/migration, or create it manually in menu management (note that `managed` is consistent with the code).
3. **Confirm the audit directory**: The permission code of the generated route is in the shape of `<permission>:query` (for example, `cms:article:query`). The automatically derived `AuditModule` takes the first two sections of the permission code, that is, `cms.article` (the colon is replaced by a period to connect the first two sections). This module encoding must be declared in `sys_audit_catalog`, otherwise the `kernel.Build` audit contract check will fail. If the module code is not in the directory, you need to supplement the directory record or explicitly specify an existing `AuditModule` in the generated `Routes()`.
4. **Update routing gold sample with OpenAPI**: `routes.golden` (append-only gold sample test) and `go run ./cmd/gen-api` update `backend/api/openapi/openapi.json`.
5. **Package and Role Authorization**: Add the new page menu to the package `sys_plan_menu` (if it is to be used by non-super-managed tenants), and check the button permissions in role management.
6. **Front-end page and component mapping**: `gen-module` **Front-end code is not generated**. You need to handwrite the React page and register the `page-map.tsx` mapping, `sys_menu.component` value and `zh.json`/`en.json` entry.

## 5. Self-test guarantee

`backend/codegen/generate_test.go` provides unit tests for the generator (run `go test ./codegen/...` to view them). When you modify `templates.go` or `spec.go`, it is recommended to first use `-dry-run` to check whether the generated SQL placeholder numbers correspond to the `args` sequence one-to-one.
