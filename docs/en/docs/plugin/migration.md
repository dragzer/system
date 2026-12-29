# Plugin database migration

The database table changes of the plugin are managed by implementing the optional interface `Migrator` to provide SQL files, and the bottom layer is executed by the platform migration engine **`platform/migrate`**. It and core baseline migration (`server/migrations/`) are two sets of mechanisms with independent accounting and independent life cycles.

## 1. Comparison of two sets of migration mechanisms

| Comparative item | Core baseline migration | Plugin migration (this article) |
| --- | --- | --- |
| code location | `server/migrations/NNN_name.sql` | `server/plugins/<id>/migrations/<version>_<name>.sql` |
| Loading method | `migrations/embed.go` Embed | Plugin's own `//go:embed migrations/*.sql` embed |
| executor | `admin-api` core bootstrap process at startup | `platform/migrate.Engine`, triggered by `plugincenter` during the plugin installation/activation/startup process |
| version field | Three-digit prefix (`001`, etc., `check-migrations.sh` constraint) | `plugin.Migration.Version` string (**sorted lexicographically**), `Notice`/`member` uses `"001"`, `"002"` to pad three digits with zeros |
| accounting table | Core `schema_migration` table | **`sys_plugin_migration`** table (recorded by `(plugin_id, version)`, including checksum) |
| Can the delete table be unloaded? | Core baselines cannot be deleted | When uninstalling the plugin, press `Meta.DropTables` to delete the table and clear the migration accounting records |
| Plugin deactivation | Does not affect core tables | **No table deletion, no data rollback** (retain all tables and data for re-enabling) |

## 2. Declare the code template for the migration file

Official standard writing method (`notice`, `member` warehouses are exactly the same as `dzb new-plugin` scaffolding):

```go
import (
	"embed"
	"io/fs"
	"path"
	"strings"

	"dragz-admin/server/internal/plugin"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

func (Plugin) Migrations() []plugin.Migration {
	entries, err := fs.ReadDir(migrationFS, "migrations")
	if err != nil {
		panic("<pluginID>: read embedded migrations: " + err.Error())
	}
	migrations := make([]plugin.Migration, 0, len(entries))
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		base := strings.TrimSuffix(entry.Name(), ".sql")
		version, migName, found := strings.Cut(base, "_")
		if !found || version == "" {
			panic("<pluginID>: migration " + entry.Name() + " must be named <version>_<name>.sql")
		}
		body, err := migrationFS.ReadFile(path.Join("migrations", entry.Name()))
		if err != nil {
			panic("<pluginID>: read migration " + entry.Name() + ": " + err.Error())
		}
		migrations = append(migrations, plugin.Migration{
			Version: version, // For example "001"
			Name:    migName, // For example "init"
			SQL:     string(body),
		})
	}
	return migrations
}
```

`Engine.Run` will internally call `sortedFiles` and then perform a stable sort (`sort.SliceStable`) according to `Version` **string dictionary order**, so even if the return order of `fs.ReadDir` is different, the execution order is still determined.

**Iron Rule of Version Number Naming**: Because the sorting is based on string lexicographic order rather than numerical size comparison, **`"10"` will be ranked in front of `"2"`**! Therefore, the version number must be uniformly padded with zero digits (three digits `001`, `002`...`010`) to ensure that `Version` is unique and monotonically increasing within the plugin.

## 3. Hard rules for writing SQL

### 3.1 Disable `$1` binding placeholders and allow multiple statements at a time

The `plugin.Migration` annotation and the `ApplyMigration` implementation of `plugincenter` clearly stipulate that the migration SQL is executed without any binding parameters (pgx uses the simple protocol to execute the entire SQL text block at once), so:

- Multiple `CREATE TABLE`, `ALTER TABLE`, `INSERT`, `DO $$ ... $$` statements can be written in a `.sql` file;
- **Placeholders such as `$1` must not appear** (`$1` will be treated as a syntax/unreplaced parameter and an error will be reported);
- If you need to insert business seed parameters, write literals directly in SQL (remember to escape single quotes), or use `DO $$ DECLARE ... BEGIN ... END $$` PL/pgSQL block. For example, the migration of the `notice` plugin is to hard-code the menu code literal `'notice'` into `UPDATE` in pure SQL.

### 3.2 Migration only executes SQL, do not directly operate menu permissions

Menu rows are preferred to be declared with `Meta.Menus` instead of `INSERT INTO sys_menu` in migrations, for the following reasons:

- After the migration is executed once, it is locked by checksum, and subsequent changes to the menu structure cannot be made;
- The `Meta.Menus` declaration is realigned on every boot/enablement and the platform automatically assigns `id` and `plugin_id`.

The only exception is legacy menu ownership claims like `notice`:

- The `sys_notice` page menu was originally implanted as `plugin_id = ''` in the core baseline `001_system_init.sql` (and the baseline file cannot be changed);
- Plugin menu sync refused to take over a `plugin_id = ''` (belonging to the core) menu line;
- Therefore, `notice`'s `migrations/001_init.sql` only performs one idempotent update:
  ```sql
  UPDATE sys_menu SET plugin_id = 'notice', updated_at = NOW()
  WHERE code = 'system_notice' AND plugin_id = '' AND deleted_at IS NULL;
  ```
  At the same time, its `Start(ctx)` also performs the same update idempotently as a startup cover (run `ctx.SchemaDB` plus RLS bypass transaction to ensure that the menu id and all role/package authorizations remain intact).

### 3.3 Three-piece security package for multi-tenant tables

Any plugin table with tenant data must contain:

1. `tenant_id BIGINT NOT NULL` column;
2. `ALTER TABLE ... ENABLE ROW LEVEL SECURITY;` ** and ** `ALTER TABLE ... FORCE ROW LEVEL SECURITY;` (less than `FORCE`, the table owner will not be subject to policy constraints by default);
3. `CREATE POLICY` uses `app_rls_bypass() OR tenant_id = app_current_tenant_id()` as both `USING` and `WITH CHECK`;
4. It is recommended to add `BEFORE INSERT` trigger to call `app_fill_tenant_id()` and automatically fill the default `tenant_id` with session `app.tenant_id`.

These three auxiliary functions are installed into the database by core multi-tenant migration and can be called directly by plugin migration (**Do not redefine or overwrite them in your own migration**). For a more complete DDL template, see [Handwritten CRUD practice](/server/crud-tutorial).

## 4. Migration execution guarantee (`platform/migrate/engine.go`)

`Engine` is designed to be very streamlined (it only relies on one `Store` interface and does not import `internal/*` at all, so the `platform` layer remains free of business dependencies):

### 4.1 Four core guarantees

1. **Execution in `Version` dictionary order**: Unapplied versions are executed one by one in order.
2. **File skipping has been applied, but the checksum is verified**: Each time the `(version → checksum)` mapping in the database `sys_plugin_migration` is read; if the version already exists and the checksum is consistent, it will be skipped. If the checksum is inconsistent, a **`ErrChecksumMismatch`** error will be returned and the operation will be aborted:
   ```text
   migration checksum mismatch: plugin=demo version=001 (applied ab12..., current cd34...)
   ```
   **Never silently continue to run with errors** (to prevent the table structure in the code from bifurcating the actual table structure of the database).
3. **One file = one transaction (SQL + accounting row atomic commit)**: `Store.ApplyMigration` executes the entire SQL script in the same transaction and inserts `sys_plugin_migration` accounting rows. If the third file fails, the first two files have been successfully submitted and recorded, and the third file is completely rolled back (the half-dirty state of the table will not appear). Next time the plugin is enabled, the run can be resumed from the breakpoint of the failed third file.
4. **Stop the current batch if it fails**: Return an error to the upper layer `plugincenter`.

### 4.2 `Pending` and `PendingAll` (display of the number of migrations to be executed)

- `Engine.Pending(ctx, src)` Calculate how many migration files have not been applied for a single plugin (use this in the "Number to be migrated" list in the plugin center).
- `Engine.PendingAll(ctx, srcs)` finds out the applied version set of **all plugins** at one time and compares them one by one in the memory to avoid issuing a SQL query for each plugin (the source code comment is marked with the performance optimization number `AUDIT PLUGIN-CACHE-001`). This is why the N+1 query will not be triggered when the plugin list page lists the number of all plugins to be migrated.

## 5. Different consequences of runtime failure (important)

The same migration execution failure occurs at different life cycle entries, and the system reaction is completely different:

| Occurrence time | Impact on plugins | Impact on `admin-api` process |
| --- | --- | --- |
| **`RunStartup` automatic reconciliation has plugin migration enabled at startup** | For **non-`Builtin`** plugins: migration failure (or dependency is not enabled) will **automatically disable the plugin (`enabled = false`)**, and record the error text to `sys_plugin.last_error`, and then continue to start the remaining plugins | **The process starts normally**, and the whole site will not be unable to stand up because of a broken non-core plugin; all plugin routes will return 404. Super Management can see the failure reason in "Plugin Management" `last_error` |
| **`Builtin` plugin migration/initialization failed at startup** | — | **Start failed and exit** (the core base must be intact) |
| **The administrator manually clicks "Install" or "Enable"** | Errored migration files within the transaction are rolled back and the plugin remains uninstalled/unenabled (or an error state is logged) | The process continues to run, and the HTTP interface returns a specific failure error (HTTP error code + message) to the hypervisor. |

## 6. Correct posture for daily watch changes

### Scenario A: The plugin has not been released yet/no one has installed it, and it is found that 001 is missing a column

If you are sure that the plugin has never been applied to `001_init.sql` in any formal environment (for example, it was just written by yourself for local development, and you are willing to reset the local library or manually delete the accounting lines in the local library), you can directly change it to `001_init.sql`.

Otherwise (any environment has already executed it) **Do not change** `001_init.sql`! The correct approach is to create a new `002_add_xxx.sql`:

```sql
ALTER TABLE demo_item ADD COLUMN IF NOT EXISTS enabled BOOLEAN NOT NULL DEFAULT TRUE;
CREATE INDEX IF NOT EXISTS idx_demo_item_tenant_enabled ON demo_item (tenant_id, enabled) WHERE deleted_at IS NULL;
```

> Tip: The SQL statement itself should be written in the idempotent and reentrant form (`CREATE TABLE IF NOT EXISTS`, `ADD COLUMN IF NOT EXISTS`, `CREATE INDEX IF NOT EXISTS`, `DROP POLICY IF EXISTS` + `CREATE POLICY`) as much as possible. Even if the administrator encounters operation and maintenance operations such as manually adding accounting lines after deleting the database, it is safer.

### Scenario B: What should I do if I mistakenly modify an executed file and cause `ErrChecksumMismatch`?

Priority: **Restore the file contents to the original version** and move the new changes to the new `00N_xxx.sql`.

Emergency rescue (break-glass operation only when you are completely sure that the actual structure of the database is consistent with the manually modified SQL): Delete or modify the corresponding `(plugin_id, version)` accounting row in the database, and then restart/enable the plugin to let it recheck and execute (SQL must be idempotent, otherwise the report will already exist). This is a manual bypass protection and should be used with caution in production environments.

### Scenario C: Which tables will be deleted when uninstalling the plugin?

- Only table names explicitly listed in `Meta.DropTables` will be `DROP`;
- `DropTables` only writes ordinary table names (such as `"demo_item"`), and cannot write `public.demo_item` or add quotes - impure identifiers will be verified and rejected before any DDL is executed;
- For "plugin-owned tables whose history must survive uninstall" (such as `sys_notice`, `sys_notice_read`, `sys_notification` created by `notice`'s `001_init.sql`), `DropTables` ** remains an empty slice `[]string{}` (or is not set directly) **, and the table and historical data are retained when uninstalling;
- The records belonging to the plugin in the migration accounting table `sys_plugin_migration`, the plugin menu, the `sys_plugin` directory row, and the plugin tenant coverage configuration are all cleaned up by `plugincenter` during the uninstall process, and do not need to be written to `DropTables` (and **absolutely do not** write `sys_plugin_migration` and `sys_menu` into `DropTables`!).
