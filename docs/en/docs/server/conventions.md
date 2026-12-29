# Back-end development specifications

This chapter summarizes the hierarchical boundaries, directory responsibilities, coding standards, and mandatory checks that must be followed when writing code in the dragz backend. These rules are not verbal agreements and are mostly enforced by the `scripts/check-*.sh`, `kernel.Build` and CI pipelines.

## 1. The iron law of three levels of dependence

The dependency direction is strictly one-way: **`plugins/` → `platform/` → `kernel/`** (In addition, business code can use the shared basic package under `internal/`, but must comply with the following exception constraints).

Rules enforced by `server/scripts/check-imports.sh` (based on `go list -f '{{.ImportPath}}|{{join .Imports " "}}'`):

| rules | Description | only exception |
| --- | --- | --- |
| Plugins do not import each other | `plugins/foo` cannot import `plugins/bar` | **`plugins/all`** is the globally unique assembly point, allowing import of all plugins |
| The plugin does not touch `internal/httpapi` | Non-`system` plugins prohibit importing core HTTP internal packages | **`plugins/system`** Re-export `httpapi.Routes()` is allowed during the P0 transition period |
| The platform and kernel do not recognize the plugin | `platform/...` and `internal/kernel/...` prohibit import `plugins/...` | None |
| test isolation | Script checks for `.Imports` instead of `.TestImports` | The test file (`_test.go`) allows import `plugins` for gold sample comparison |

**For cross-plugin collaboration, please use `platform/eventbus` (event bus) or the shared infrastructure exposed through `app.Context`**. Do not directly import the internal functions of another plugin to save trouble. See [Cross-plugin communication](/plugin/communication) for details.

### Directory Responsibilities Quick Check

| Directory | role | What can be put in |
| --- | --- | --- |
| `internal/kernel` | Routing and plugin assembly kernel | Topological sorting, routing conflicts/permission conflicts/audit contract verification, assembly of two middleware chains |
| `internal/plugin` | Plugin contract definition | `Plugin`, `Meta`, `Route`, `Migrator`, `Runner` and other purely declarative interfaces and structures, without framework calling logic |
| `platform/` | Plugin-independent reusable platform capabilities | `httpx` (response packet and error mapping), `migrate` (migration engine), `plugincenter` (life cycle service), `eventbus`, `mailer` |
| `plugins/<id>` | Independent business plugin | `plugin.go` (Meta/Routes/Migrations/Start), `handlers.go`, `service.go`, `repo.go`, `migrations/`, `manifest.json` |
| `internal/httpapi` | Core HTTP handler (P0 legacy home) | Login authentication, RBAC, configuration, files, platform tenants and other core handlers; new independent services **write plugins first**, do not continue to pile new services here |
| `internal/store` | data access layer | Repository, sqlc generated code `sqlc/`, native SQL warehouse, transaction encapsulation `Tx` |
| `internal/app` | runtime context | `app.Context` (shared handles for DB, SchemaDB, PlatformDB, Redis, Auth, Plugins, WS, Defer, etc.) |
| `cmd/` | Process and tool portal | `admin-api`, `jobs-runner`, `gen-api`, `gen-module` (plugin scaffolding/packaging/assembly has been moved to the `dzb` CLI of `dragzer/build`. For cross-warehouse commands, see the documentation station plugin chapter) |

## 2. go-zero usage boundaries

The project uses go-zero `v1.10.3`, but only a very thin layer is used:

| what was used | Useless/useless |
| --- | --- |
| `rest` Routing and HTTP Server (`rest.WithNotFoundHandler`) | **Do not use `goctl`** Generate API scaffolding |
| `conf` loads YAML and enables `conf.UseEnv()` environment variable coverage | Do not use go-zero's built-in `rest.RestConf`'s authentication/timeout to intercept the whole family bucket (the custom middleware chain is in `kernel/router.go`) |
| `logx` structured log | Do not use go-zero `sqlx` (use `database/sql` + pgx driver + sqlc) |
| `core/stores/redis` as Redis configuration and client abstraction |  |

Therefore, when adding a new interface, you do not need to write a `.api` file, but declare a `plugin.Route` (see [Handwritten CRUD practice](/server/crud-tutorial)).

## 3. Routing declaration specifications

All routes are `plugin.Route` structure literals:

```go
{
    Method:     http.MethodPut,
    Path:       "/api/demo/orders/:id/status",
    Permission: "demo:order:status", // or AnyOf: []string{...}
    Handler:    updateOrderStatusHandler,
}
```

Hard rules that must be followed (violation of any one will result in a failed launch or CI failure):

1. **Path format**: with `/api` prefix; parameters use go-zero style `:id` (read through `pathvar.Vars(r)[key]` or `pathvarValue(r, "id")` of `internal/httpapi` in the Handler, do not write wildcards other than `:param`). `kernel.Build` rejects two routes with the same `Method + Path` (even if they belong to different plugins).
2. **Permission code naming**: format `<module>:<resource>:<action>`, such as `demo:order:create`. Cross-plugin permission codes do not allow repeated declarations (`Permission` and `AnyOf` are checked together). The resource part uses **hyphen `-`**, and the menu code uses **underscore `_`** (for example, the permission `system:login-log:query` corresponds to the menu `system_login_log`).
3. **Public and protected boundary**: `Public: true` is only used for interfaces that do not require login state (login, callback, health check, public file content). Public routes still pass Gate and RateLimit, and the default behavior of `Audit` is subject to the `kernel.Build` audit contract.
4. **Non-public write interfaces must have legal audit classifications**: For non-`Public`, non-`GET/HEAD/OPTIONS` routes, if `Audit` is not `false`, legal `AuditModule` and `AuditAction` must be parsed, and both must exist in `sys_audit_catalog` (or in the declaration of the plugin `Meta.AuditModules` / `Meta.AuditActions`). Instructions for derivation:
   - `AuditModule` is empty → take the first two segments of the permission code (`demo:order:create` → `demo.order`); therefore `demo.order` must be declared in the audit directory!
   - `AuditAction` is empty → get the last section of the permission code (`create` → the seed action `create` is already in the directory; if it is customized such as `adjust`, it must be declared).
   - If it is a word that does not meet the common actions such as batch/rename/query export, etc., explicitly set `AuditAction` or `MenuName`.
5. **`MenuCode` must point to a real page menu**: The button generated by `Permission`/`AnyOf` must be linked to a non-button menu node. Priority is given to explicitly writing `MenuCode` (for example, when the plugin page menu code is inconsistent with the permission prefix). If the core plugin (Builtin) cannot parse the belonging menu, `plugincenter` will **directly report an error and refuse to start**; ordinary plugins will skip the buttons of the uninstalled menu and rerun the synchronization when the plugin is enabled.
6. **`Platform: true` and `Permission` can be declared at the same time**: Platform manages "Super Management Identity" (no button is generated), Permission manages "Permission Code Button" (generates button for menu tree check). For interfaces that are only available in super management and do not require button authorization (such as the `member` platform account interface), just write `Platform: true` and no redundant buttons will be generated.
7. **The shared drop-down interface uses `AnyOf` and is placed at the end**: The options interface shared by multiple pages uses `AnyOf` to list the button permission codes of all caller pages, and appends it to the **end** of the `Routes()` slice to ensure that the first statement of `method`/`path` that already has buttons is not moved. `internal/kernel/testdata/routes.golden` has an append-only golden test guard routing registry.

## 4. OpenAPI document synchronization (zero-drift mandatory)

The repository maintains a manual/script synchronization of the OpenAPI specification file `server/api/openapi/openapi.json`. There is a hard gate in CI:

```bash
cd server
go run ./cmd/gen-api
git diff --exit-code -- api/openapi/openapi.json
```

- `cmd/gen-api` will regenerate `api/openapi/openapi.json` based on the compile-time routing registry.
- If you add, delete or modify the Method/Path/permission description of the route, but forget to regenerate and submit `openapi.json`, **CI will directly report an error** (prompt `openapi.json is inconsistent with routing registry`).
- Therefore, every time after changing the route, `go run ./cmd/gen-api` can be executed locally and submitted together. For general interface specifications, see [General specifications for interfaces](/api/convention).

## 5. Database access and transaction specifications

1. **PostgreSQL only**: Driver is pgx v5 (via `database/sql` interface), MySQL/SQLite is not supported. The SQL placeholder uses `$1, $2...`.
2. **The first principle of writing SQL is to bring `tenant_id`**: Tenant business tables must have `tenant_id BIGINT NOT NULL`, enabled and `FORCE ROW LEVEL SECURITY`, list/details/update/delete SQL explicit or rely on RLS with tenant predicates. Soft delete table queries must carry `deleted_at IS NULL`.
3. **Repository does not open implicit transactions with its own `BeginTx`**: uniformly use `DBTX(ctx, fallback)` or `sqlcstore.New(...)` with session DBTX (internally adjust `ctxkey.TxFrom(ctx)` to find transactions that have been opened by the `Tenant` middleware). When there is no transaction context, the query falls directly into the connection pool. Under FORCE RLS, the data cannot be found and fails to be closed (fail-closed), instead of bypassing RLS.
4. **Cross-tenant/platform-level background operations explicitly apply for bypass**: Migration, platform super-management cross-tenant query, and global cleanup tasks must explicitly use `ctxkey.WithRLSBypass(ctx, true)` + `ctx.SchemaDB` / `ctx.PlatformDB` to start the transaction. You cannot save the effort and switch the request to the BYPASSRLS role by default.
5. **Don’t confuse the two migration systems**:
   - Core baseline migration: `server/migrations/NNN_snake_name.sql` (strictly three-digit prefix and unique, `scripts/check-migrations.sh` check; the file name is fixed, the content checksum falls into the `schema_migration` table, **The executed migration file is strictly prohibited from modifying the existing historical file corresponding to the checksum** - for new fields, please write a new migration file or process it according to the current warehouse baseline merge specification).
   - Plugin migration: `plugins/<id>/migrations/<version>_<name>.sql`, embedded through `go:embed` and back to `[]plugin.Migration` in `Migrations()`. The version number is compared in lexicographic order of strings. **It is strictly prohibited to include the `$1` placeholder** (the engine uses the pgx simple protocol to execute multiple SQLs at one time). The applied file's checksum is also verified and cannot be tampered with. See [Plugin database migration](/plugin/migration) for details.

## 6. Naming and coding style

- The Go code follows `gofmt` (CI fails directly for `gofmt -l .` non-empty) and `go vet ./...` with zero warnings.
- The package name is a short lowercase word, the table name and column name are `lower_snake_case`, the Go field is `CamelCase` and the `json:"lowerCamel"` tag is written explicitly (response fields are unified in small camel case JSON).
- The interface parameter request body uses `platform/httpx.Decode(w, r, &req)` (core `httpapi` uses `decode` thin packaging internally); the response is unified `httpx.OK` / `httpx.Fail` (core internal `ok`/`fail`). **It is forbidden to handwrite `json.NewEncoder(w).Encode(...)` to output non-standard structures**.
- Error messages always use i18n message ID (such as `"errors.notice_fields_invalid"`), and must exist in both `internal/pkg/i18n/locale/zh.json` and `en.json`. `scripts/check_fail_i18n.sh` will scan and compare. See [Error codes and internationalization](/server/error-i18n) for details.

## 7. Pre-submit self-check command

```bash
cd server
gofmt -w .
go vet ./...
go build ./...
go test ./...
bash scripts/check-imports.sh
bash scripts/check-migrations.sh
bash scripts/check_fail_i18n.sh
go run ./cmd/gen-api && git diff --exit-code -- api/openapi/openapi.json
cd ../admin && pnpm run check:i18n
```

`TestLocaleCoverage` in `go test ./...` (`internal/menuperm/locale_test.go`) requires
`menu.<code>` / `perm.<code>` English labels for every seeded menu and
route-declared permission button, and `pnpm run check:i18n` rejects empty or
Chinese preset labels. Ship new menus or permission codes together with their
English labels.

A complete description of the local pre-commit checks and CI matrix can be found at [Testing and Quality Access Control](/server/quality).
