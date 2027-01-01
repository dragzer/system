# Get started quickly with plugin development

This chapter uses the official scaffolding tool `dzb new-plugin` to generate an **independent plugin warehouse** skeleton named `demo` (demo plugin, ID length 4 digits conforms to the regular rules), with a tenant isolation table and front-end page; then assemble it into the staging tree through `dzb assemble` and verify the interface and menu.

> The following paths such as `server/plugins/demo/...` in this article refer to the **staging tree** after `dzb assemble` (the corresponding source code in the plugin warehouse is under `server/` and `admin/`).

## 1. Use `dzb new-plugin` to generate the skeleton

`dzb new-plugin` will generate an independent plugin warehouse directory (`manifest.json`, `server/plugin.go`, optional migration files, optional front-end pages and language fragments) at one time. It no longer writes the plugin into `plugins/all/all.go` in the core repository, but is inserted by `dzb assemble` during the assembly phase.

### Parameter description

| parameters | Default value | Description |
| --- | --- | --- |
| `-id` | (required) | Plugin ID, must match `^[a-z][a-z0-9]{2,15}$` (3–16 lowercase alphanumeric characters, starting with a letter, no underscores) |
| `-name` | Capitalized name derived from id | Plugin Chinese/English display name (e.g. `-name "Demo Plugin"`) |
| `-dir` | `./<id>` | Generated independent plugin warehouse directory |
| `-with-frontend` | `false` | Simultaneously generate front-end pages, `page-map.json` entries, and i18n fragments |
| `-with-migration` | `false` | Generate `migrations/001_init.sql` (with full RLS policy) and implement `Migrator` and `Meta.DropTables` in `plugin.go` |
| `-in-host` | `false` | Compatible with the old mode: directly write the scaffolding into `plugins/` of system checkout (requires cooperation with `-workspace`) |

### execute command

Run in any directory (`dzb` needs to be installed, the source is the `dragzer/build` warehouse):

```bash
dzb new-plugin -id demo -dir ./demo -name "Demo Plugin" -with-frontend -with-migration
```

After successful execution, the plugin warehouse directory will be generated and the next step prompt (create manifest, `server/plugin.go`, front-end page and migration) will be printed.

### Assemble into staging and run

```bash
# 1. Export the core system repository into a clean staging tree
dzb staging -system ../system -workspace ../staging -force

# 2. Assemble the plug-in source code into staging (copy into server/plugins/demo, front-end page, and apply patches)
dzb assemble -workspace ../staging -dir ./demo

# 3. Build and run the backend in staging (for local iteration use dev up --plugin demo from the repository-family workspace, or go run ./cmd/admin-api)
cd ../staging/server && go build ./... && go test ./plugins/all/...
```

:::warning Notes on not transmitting `-with-frontend`
`dzb new-plugin` Regardless of whether `-with-frontend` is passed, a default page menu will be generated in `Meta.Menus`: `Code = "<id>_page"`, `RoutePath = "/<id>"`, `Component = "/<id>/index"`.
If only `-with-migration` is added without `-with-frontend`, the `plugins/all` package test `TestPluginMenuComponentsMapped` will fail after assembly (because the menu is declared but the key cannot be found in the front-end `pageMap`)! **So as long as the default `Menus` declaration is retained, you must add `-with-frontend` or manually fill in the `page-map.json` / `page-map.tsx` entries** (If you only want to write a pure backend API plugin, you can clear the generated `Meta.Menus` to `nil`).
:::

## 2. What does scaffolding generate?

After execution, the plugin warehouse directory structure is as follows:

```text
demo/
├── manifest.json          # Distribute metadata independently (id: demo, version: 0.1.0, engineRange: ">=1.0.0 <2.0.0", ...)
├── server/
│   ├── plugin.go          # Plugin Implement Meta/Routes/Migrations, including pingHandler
│   └── migrations/
│       └── 001_init.sql   # demo_item Table: id, tenant_id, name, created_at + RLS + trigger
└── admin/
    ├── pages/demo/
    │   └── index.tsx      # Placeholder page (named export, subject to the generated file)
    ├── page-map.json      # '/demo/index' map entry
    └── locales/{zh,en}.json  # pages.demo Placeholder entry
```

`dzb assemble` Files automatically modified when writing staging:

- `server/plugins/all/all.go`: Add `"dragz-admin/server/plugins/demo"` to the `import` block, and insert `demo.Plugin{},` before `// scaffold:insert` in the slice.
- `admin/src/router/page-map.tsx` and `page-map.test.tsx`: Add `'/demo/index'`'s lazy loading mapping and test manifest items (written by `PatchPageMap`).
- `admin/src/locales/zh.json` and `en.json`: merge `pages.demo` entries.
- `server/internal/pkg/i18n/locale/zh.json` and `en.json`: write `plugin.demo.name` / `plugin.demo.desc` from the manifest's `name`/`nameEn` and `description`/`descriptionEn`.

**`// scaffold:insert` (two tabs indented `\t\t// scaffold:insert`)** in `all.go` is an automatically registered anchor point, **do not delete**. Manually modify `all.go` and then run `gofmt -w plugins/all/all.go` to ensure the format is regular (`PatchAllGo` relies on `import (\n ... \n)` block structure matching).

## 3. Understand the generated `plugin.go` and migration SQL

### 3.1 `Meta` Statement

The generated default value for `Meta` is:

- `ID: "demo"`, `Name: "Demo Plugin"`, `Version: "0.1.0"`
- `DependsOn: []string{"system"}` (depends on the core system plugin, guaranteed to be initialized after `system`)
- `Order: 100` (same level sorting weight)
- `Builtin: false` (allows deactivation and uninstallation on the interface)
- `Menus`: a page menu `<id>_page` (such as `demo_page`), routing `/<id>` (such as `/demo`), icon `lucide:box`, `Sort: 900`. **Note that `ParentCode` is empty by default** - that is, this is a menu hanging at the top of the sidebar! If you want to put it under "Tenant Center", just add `ParentCode: "settings"` to the menu.
- `DropTables: []string{"demo_item"}` (list of table names that are allowed to be DROPed during uninstallation, pure table names without schema and quotation marks).

### 3.2 Default routing and permission code (important!)

The scaffolding generates a test route by default:

```go
{
	Method:     http.MethodGet,
	Path:       "/api/demo/ping",
	Permission: "demo:ping",   // Note there are only two paragraphs!
	MenuCode:   "demo_page",
	MenuName:   "Connectivity Check",
	Handler:    pingHandler,
}
```

There are two points worth noting here (please adjust according to the specifications when you change the routing yourself):

1. **`Permission: "demo:ping"` has only two paragraphs**: For `GET` requests, it does not write audit by default (non-write methods do not trigger write audit checks), `parentOf` will hang the button under the `demo_page` menu because `MenuCode: "demo_page"` is explicitly passed.
2. **If you add a new POST/PUT/DELETE write route**: It is recommended that the permission code be named in three segments, such as `demo:item:create`, etc., and the **automatically derived `AuditModule`** will take the first two segments to get `demo.item` (or you explicitly specify `AuditModule`). If this module code does not exist in `sys_audit_catalog`, it must be declared in `Meta.AuditModules` (otherwise `kernel.Build` will report an audit contract error). If the action is a built-in action such as `create`/`update`/`delete`, use it directly; a custom action such as `adjust` must be declared in `Meta.AuditActions`.

### 3.3 Migrate SQL structure (`migrations/001_init.sql`)

The SQL generated by the scaffolding already comes with multi-tenant standard configuration:

```sql
CREATE TABLE IF NOT EXISTS demo_item (
  id BIGSERIAL PRIMARY KEY,
  tenant_id BIGINT NOT NULL,
  name TEXT NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE demo_item ENABLE ROW LEVEL SECURITY;
ALTER TABLE demo_item FORCE ROW LEVEL SECURITY;
DROP POLICY IF EXISTS tenant_isolation ON demo_item;
CREATE POLICY tenant_isolation ON demo_item
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
DROP TRIGGER IF EXISTS trg_fill_tenant_id ON demo_item;
CREATE TRIGGER trg_fill_tenant_id BEFORE INSERT ON demo_item
  FOR EACH ROW EXECUTE FUNCTION app_fill_tenant_id();
```

At the same time, remember to add soft delete `deleted_at`, audit columns and unique indexes to the business table (the initial SQL of the scaffolding is the minimum executable version, excluding `deleted_at` and `updated_at` - for formal business development suggestions, please refer to [Handwritten CRUD practice](/server/crud-tutorial) for completion).

## 4. Compile, start and enable the plugin

### Step 1: Compile Verification

```bash
cd server
gofmt -w plugins/demo plugin/all 2>/dev/null || gofmt -w ./plugins/demo ./plugins/all
go build ./...
cd ../admin && pnpm typecheck
```

### Step 2: Start the backend and frontend

Start `admin-api` normally with the frontend Vite (see [quick start](/guide/quick-start)). Log in to the platform super management account (default `admin`).

### Step 3: Install and enable in plugin management

Enter **Platform Management → Plugin Management** (`/platform/plugins`) on the left and find `Demo plugin` (`demo`) in the list:

- Initial state: **Not enabled** (`enabled = false` is synchronized to the `sys_plugin` directory table for the first time, so-called "dark when leaving the factory"). If `-with-migration` generates migrations, you can also see that the "number of migrations to be executed" is `1`.
- Click **Install** or **Enable**:
  - **Installation** only executes migration SQL, writes `installed_at` timestamp, **does not enable plugins** (menus and routing are still closed at this time);
  - **Enable** will automatically complete the migration first (if not installed), check whether the plugin in `dependsOn` is enabled (`system` is enabled by default, so it is satisfied), then perform the migration, synchronize the `Meta.Menus` menu, synchronize the permission code button on the route into `sys_menu`, synchronize `TenantSettings` into `sys_config`, and finally refresh the memory plugin snapshot to `enabled = true`.
- After enabling it, refresh the browser page (re-pull `/auth/menus` on the frontend), the `/demo` menu will appear in the sidebar (default is at the top level), click to enter and you will see the scaffolding placeholder page.
- Directly request `GET /api/demo/ping` (bring Access Token): The `demo:ping` permission button is synchronized with the enablement by default - if you use the super management test to directly return `{"pong":true,...}` with 200; if assigned to a normal role test, you need to first go to "Role Management" to check the permission for this button for the role (or remove the `Permission` field if you want it to be accessible after logging in).

## 5. Extend it to true CRUD

To allow the plugin to truly store data, it is recommended to organize the code according to the following structure (refer to the file division of the official `member` plugin):

```text
server/plugins/demo/
├── plugin.go        # Only put Meta, Routes, Migrations, and Start statements (route table list)
├── handlers.go      # All http.HandlerFunc: parameter parsing, verification, service/repo adjustment,httpx.OK/Fail
├── service.go       # Business rules, domain verification, event publishing
├── repo.go          # SQL Query encapsulation (use DBTX(ctx, ctx.DB) or sqlc, never implicitly submit BeginTx yourself)
├── migrations/
│   ├── 001_init.sql
│   └── 002_add_status.sql
├── manifest.json
└── locales Or front-end entry description (see below)
```

Business code sample fragment (writing routing processing function):

```go
func listItemsHandler(ctx *app.Context) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		// Get the connection: The request is in the Tenant intermediate transaction. ctx.DB cooperates with r.Context() to use DBTX to hit the transaction and RLS
		rows, err := DBTX(r.Context(), ctx.DB).QueryContext(r.Context(),
			`SELECT id, name FROM demo_item WHERE deleted_at IS NULL ORDER BY id DESC LIMIT 50`)
		if err != nil {
			httpx.Fail(w, r, http.StatusInternalServerError, 50000, "errors.internal")
			return
		}
		defer rows.Close()
		// ...
		httpx.OK(w, r, items)
	}
}
```

:::note Plugin write operation RLS reminder
If your SQL insert statement relies on the `tenant_id` default value, remember to build the `app_fill_tenant_id()` trigger in the migration (the scaffolding has been built); explicitly bringing `tenant_id = app_current_tenant_id()` to the query can prevent administrators from mixing data when debugging in special contexts.

The new SQL migration version number should be increased in lexicographic order (for example, there is already `001_init.sql`, the next one is `002_xxx.sql`, **Do not use non-fixed-length numbers with 10 in front of 2** - it is recommended to uniformly add zeros to three digits `001`, `002`...).
:::

## 6. Plugin deactivation, uninstallation and permission synchronization verification

After enabling it, it is recommended to verify the life cycle behavior yourself (this is the most frequently asked question in interviews and reviews):

1. **Disable plugin**: Go back to "Plugin Management" and click to deactivate (`demo` and non-`Builtin` plugins can be deactivated).
   - Requesting `GET /api/demo/ping` should return **404** immediately (exactly the same as the bytes returned by requesting a route that does not exist, even the unauthenticated status is 404);
   - The sidebar `/demo` menu disappears within 5 seconds (or immediately after refreshing the page);
   - **Database table `demo_item` and data remain intact**.
2. **Re-enable**: The menu and permission buttons are restored, and the data is still there. Note: `Meta.Menus` synchronizes the `name` and `sort` changed by the administrator (the declared value is used for the first insertion).
3. **Uninstall plugin**: `NoUninstall` of `demo` is `false` and `Builtin` is `false`, which **must be disabled first** before clicking "Uninstall".
   - Uninstalling will execute `DROP TABLE` in `Meta.DropTables` (`demo_item` is actually deleted!);
   - Also cleans up the plugin menu, `sys_plugin_migration` migration records, plugin-contributed tenant settings (`owner_plugin` rows with tenant override values), and `sys_plugin` directory records.

## 7. Development and debugging skills

- **Restart to take effect immediately after the routing/permissions are changed**: After changing `Routes()` or `Meta`, you need to restart `admin-api` (the routing tree in the memory is built by `kernel.Build` at startup, and does not support adding or deleting routing paths during runtime, only enabling the switch Gate). `RunStartup` will automatically synchronize menus and permission buttons when restarting.
- **Don’t forget to update the golden test**: The built-in core `routes.golden` is only for core routing; but the component mapping test of `plugins/all`, the front-end `page-map.test.tsx`, and the permission button ownership test you changed need to run green:
  ```bash
  cd server && go test ./plugins/all/... ./internal/kernel/... ./internal/menuperm/...
  cd ../admin && pnpm test
  ```
- **Want to deliver the plugin to another dragz project**: Directly execute `dzb pack -plugin-dir ./demo -o ../dist/demo.zip` to generate a standard delivery package. For details, see [Independent packaging and delivery](/plugin/package).
