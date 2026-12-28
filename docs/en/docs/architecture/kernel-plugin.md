# Kernel and plugin runtime

The kernel consists of two parts: `internal/kernel` (stateless assembly: verification, topology sorting, routing table construction) and `platform/plugincenter` (stateful runtime: database directory, migration execution, menu/permission synchronization, runtime switches and snapshots).

![Plugin life cycle](/diagrams-en/plugin-lifecycle.svg)

## 1. Registration and compile-time switch

All plugins are centrally registered at `backend/plugins/all/all.go`:

```go
func All() []plugin.Plugin {
	return []plugin.Plugin{
		system.Plugin{},
		// scaffold:insert
	}
}
```

`// scaffold:insert` is the anchor point of the assembly tool:

- The core warehouse (system) only registers the built-in `system` plugin; business plugins (`member`, `notice`, etc.) come from their respective independent warehouses.
- The build/assembly phase is overridden by `dzb assemble` in the staging tree of `dragzer/build` repository `plugins/all/all.go`: add the plugin package in the import block and insert `<id>.Plugin{},` above this line.
- **Do not delete this line of comments**, otherwise subsequent automated tools will not be able to find the insertion location.

The kernel itself (`internal/kernel`) is plugin-agnostic: any test that returns a slice from `all.All()` can be passed directly to `kernel.Build` for validation, without the need for a database or Redis.

## 2. `kernel.Build` Verification before starting

`Build` of `internal/kernel/registry.go` completes static verification before any database connection. Any failure will cause `admin-api` to report an error and exit directly (`logx.Must`) when starting up, blocking the problem in the CI or testing stage, instead of waiting for the operator to click the button to discover it.

| Check item | failure condition | Design reasons |
| --- | --- | --- |
| Plugin ID legality | Does not match `^[a-z][a-z0-9]{2,15}$` | The ID is also used as a directory name, table prefix, configuration namespace, and log label |
| Plugin ID uniqueness | Both plugins declare the same `Meta.ID` | Avoid directory and route ownership ambiguity |
| dependency integrity | `Meta.DependsOn` points to the plugin ID that is not compiled into the binary | Compiling into `all.go` should be able to resolve dependencies |
| Dependence on topological sorting | There is a circular dependency (Kahn algorithm has no candidate nodes) | Ensure that migration, menu synchronization and initialization are executed in order of dependencies |
| Topological sibling sorting | Sort ascending by `(Meta.Order, Meta.ID)` | The dependency sorting result of the same layer is determined and is not affected by the randomness of map traversal (system order defaults to 0, notice order 100, member order 200) |
| Routing deduplication | Both plugins declare the same `METHOD + PATH` | Prevent later-registered routes from silently overwriting first-registered routes |
| The permission code is unique | The same permission code is declared by different plugins (including `AnyOf`) | The button uses `code` as the unique key in `sys_menu`. Duplication across plugins will lead to authorization cross-bordering; it is legal for multiple routes in the same plugin to share one permission code. |
| Audit directory merge | Plugin `AuditModules` / `AuditActions` conflicts with the core or other plugins, and the encoding format is illegal | `module`/`action` in the operation log has CHECK constraints and cannot write undefined values. |
| Audit contract verification | Non-public, non-GET/HEAD/OPTIONS, and the route of `Audit: false` is not set, and the derived module or action is not in the merged audit directory | Ensure that the audit log of each write operation has a clear classification label; forgetting to declare the audit classification will be directly exposed at startup |

The global uniqueness of the menu `code` (cross-plugins, no conflict with the core menu) and the existence/loop-free check of `ParentCode` are completed in the subsequent `plugincenter.New` (`menuperm.OrderMenus` + `menuOwner` map), which also **fails at startup**.

## 3. Detailed explanation of `RunStartup` startup process

`api.RegisterRoutes` calls `plugincenter.Service.RunStartup(ctx)` to complete database side initialization. The entire startup phase holds a startup lock with a timeout of 60 seconds (to prevent multiple copies from trampling on each other during cold start, migration, and migration at the same time).

The execution sequence is as follows:

1. **Get startup mutex** (timeout 60s), `defer` released.
2. **`repo.Bootstrap(ctx)`**: Execute core migration (`schema_migration` ledger-driven `migrations/*.sql`) and bootstrap DDL/repair statements in `internal/store/sql/plugin.sql` (complete post-baseline evolved fields, indexes, menus and package seeds, clean up obsolete tables such as `sys_platform_operator`).
3. **`repo.Seed(ctx)`**: Ensure that the default tenant (id=1, code=`default`), built-in free package (`free`), default tenant administrator role and initial authorization exist.
4. **`SyncCatalog`**: Write all compile-time plugins in `all.All()` into the `sys_plugin` directory table.
   - When the newly compiled plugin is inserted, it will be **`enabled = false` (dark when shipped from the factory)**.
   - Existing plugins update their name, version, description, and built-in tags, but **retain the original `enabled` status**.
5. **`SyncAuditCatalog`**: Synchronize the core + plugin merged audit module/action directory to the `sys_audit_catalog` table for database CHECK constraints and front-end filtering.
6. **First time `reload`**: Load plugin snapshot into memory.
7. **`SyncTenantSettings`**: Only for currently enabled plugins, the parameters declared by `Meta.TenantSettings` are synchronized to `sys_config` (with `owner_plugin` upper and lower bounds for ownership and verification). Parameters of unenabled plugins do not pollute the tenant settings page.
8. **Plugin-by-plugin inspection and migration** (in topological order, only the plugins of `enabled = true` are traversed):
   - **Dependency Check**: If any plugin in `DependsOn` is deactivated, write the error message `last_error` to the localized storage. If the current plugin is `Builtin`, an error will be reported directly to terminate the startup; for ordinary plugins, it will be automatically disabled and logged.
   - **Migration Check**: A plugin that implements `Migrator` to execute unapplied SQL files via `platform/migrate`. If the migration fails: the built-in plugin directly reports an error and terminates the startup; the ordinary plugin records `last_error` and **automatically deactivates itself** (rolls back the memory snapshot) to avoid serving external services with a half-broken schema.
   - If the migration is successful, the plugin's `last_error` will be cleared.
9. **`syncPluginMenus`**: Process the menu declared by each plugin `Meta.Menus` (assign ID, parse `ParentCode`, bind `plugin_id`, mount to existing page).
10. **`syncPermissionMenus`**: Project the routing permissions of enabled plugin contributions to the button row of `sys_menu` (must be after menu synchronization, because the button needs to be hung below the page row).
11. **Final `reload`**: Refresh the memory snapshot so that the above synchronization is immediately visible to the current process.

:::tip Why should the menu be synchronized after migration?
Historical versions of the plugin once inserted menus into the migration SQL. Running migration first and then performing declarative menu synchronization can ensure that the page created by the plugin already exists, and the mount point can be found when synchronizing the permission button.
:::

## 4. Four life cycle operations during runtime

The plugin management page calls `/api/system/plugins/...` to trigger the following operations (the timeout for the HTTP request to wait for the lock is 10 seconds to avoid clicking the button and getting stuck for too long):

| Operation | Preconditions | perform action | Impact on the system |
| --- | --- | --- | --- |
| **Installation** `Install` | Compiled in binary, installation has not been completed (`installed_at` is empty) | Execute pending migration, stamp `installed_at` and `sys_plugin_migration` ledgers, synchronize statement menu | **Only install but not enable**: The interface continues with 404 and the menu is not displayed. |
| **Enable** `Enable` | Compiled; if `installed_at` is empty, it will be installed automatically first; all dependent plugins must be enabled (if not satisfied, it will be rejected and an error will be reported) | Run migration, synchronize tenant settings, mount menu and buttons, set `enabled = true`, update snapshot, clean `last_error` | It can be accessed in the next round of requests; other copies will be detected through Watch in 5 seconds at the latest. |
| **Deactivated** `Disable` | Not `Builtin`; and no other **enabled** plugins depend on it (or are handled according to the dependency policy) | Only convert `enabled` to `false` and update the snapshot | **Do not DROP any tables**; menu is immediately trimmed from SQL query; new request to Gate is 404; notice's expiration deliverer checks `Enabled` on next tick and skips |
| **Uninstall** `Uninstall` | Not `Builtin` and not `NoUninstall`; **must be disabled** | In one transaction, `DROP TABLE` (only the common identifier table name declared by `Meta.DropTables`), deletes the plugin menu, cleans the plugin audit directory ownership, deletes `sys_plugin_migration` records and `sys_plugin` rows; at the same time cleans up the configuration and tenant coverage values corresponding to `Meta.TenantSettings` | The plugin returns to the "never installed" state; a complete installation migration is required when re-enabling it. |

### The difference between `Builtin` and `NoUninstall`

- `Builtin: true` (currently only `system`): Can neither be deactivated nor uninstalled. `Enabled()` always returns `true` for built-in plugins.
- `NoUninstall: true` (currently only `member`): **can be deactivated** (retaining all membership, points, and level data), but **can never be uninstalled or deleted** to protect user asset data from being accidentally deleted.
- `notice`: Common business plugin, which can be deactivated or uninstalled. But its `DropTables` **deliberately left blank**, because its three tables (`sys_notice`, `sys_notice_read`, `sys_notification`) are created by the core baseline migration, and the plugin migration does not rebuild them; if the table is deleted during uninstallation, the user's historical site messages and announcement reading records will be permanently lost, and the core dashboard/invitation process relies on these tables. The code adds `dragz_*` table existence guard to these core paths, so that it can be downgraded to no-op when the plugin table is missing abnormally.

## 5. Memory snapshot and multi-copy convergence

`Service` internally uses `atomic.Pointer[snapshot]` to save immutable snapshots:

```go
type snapshot struct {
    enabled map[string]bool
    builtin map[string]bool
}
```

- Routing Gate reads snapshots using **pure memory atomic reads**, with no locks, no database checks, and minimal QPS overhead.
- Each copy starts a Watch coroutine with a period of `plugincenter.DefaultWatchInterval = 5 * time.Second`, periodically rereads the `sys_plugin` table and replaces the snapshot atomically.
- Therefore: disable the plugin on replica A, this replica will 404 immediately, and other replicas will synchronize 404 after about 5 seconds at the latest.
- If you want to shorten the convergence time, you can reduce `DefaultWatchInterval`, but the code comments point out that the author deliberately does not introduce Redis Pub/Sub for switch broadcast - the polling of a small table is more reliable than the reconnection/loss message logic.

## 6. Runner extension point (resident background work)

In addition to implementing `Plugin` (`Meta()` + `Routes()`), the plugin can also choose to implement two optional interfaces:

- `plugin.Migrator`: `Migrations() []Migration` - provides migration script;
- `plugin.Runner`: `Start(ctx *app.Context) func()` - Called once after `RunStartup` is complete and the snapshot is ready.

Rules for `Start` (written in interface comments):

1. **Absolutely not blocking**, the stop function should be returned immediately after starting the goroutine.
2. At this time, `ctx.Plugins` is already available. The plugin should check whether the plugin is enabled every time it works to ensure that the actual action can be stopped without restarting after being "disabled" during operation (this is what the 30-second expiration deliverer of the notice plugin does).
3. The returned `stop` function (can be `nil`) will be collected by `app.Context.Defer` and executed in reverse order when the process closes `ctx.Close()`.
