# Database migration mechanism

dragz has **three sets of mutually independent and sequentially connected migration mechanisms**. Understanding their boundaries can avoid 90% of startup errors and "changed SQL does not take effect" problems:

1. **PostgreSQL first empty volume initialization**: `/docker-entrypoint-initdb.d/` directly executes `server/migrations/*.sql` in the order of file names, and then executes `999_roles.sql` (`deploy/db/postgres-init.sql`).
2. **Core Migrations**: When `admin-api` starts, `server/migrations/*.sql` is executed from `PluginRepository.Bootstrap()` → `applyCoreMigrations()`, and the `schema_migration` table is used for accounting.
3. **Bootstrap Statements**: Each time `Bootstrap()` has no transaction ledger after core migration, **idempotent replay** About hundreds of `-- name:` named SQLs in `plugin.sql`, and foreign key assertions and sequence calibrations are performed.
4. **Plugin Migrations**: The `[]plugin.Migration` declared by the plugin is executed by `platform/migrate.Engine` according to the plugin, and is accounted with `sys_plugin_migration`. This usually occurs when the plugin is enabled or started to pull up the plugin.

## 1. Complete execution sequence at startup

Exact steps for `Bootstrap()` (codes located at `server/internal/store/plugin.go` and `core_migrate.go`):

1. Enable `app.rls_bypass` on context and single connection (bootstrap cross-tenant structure repair).
2. Connect using **`MigrateDataSource`** (`ctx.SchemaDB`, the `dragz_migrate` role; fallback to `DataSource` when left blank). Directly using `dragz_app` to run the migration will report `SQLSTATE 42501` (`dragz_app` does not have CREATE permission on the public schema).
3. Execute `applyCoreMigrations` (see next section).
4. Execute `bootstrapStatements` sequentially (`plugin.sql` all named SQL). If any error is reported, the startup will be stopped immediately.
5. Execute `assertSchemaConstraints`: Check whether 11 key foreign keys exist. If they are missing, the startup will fail and the foreign key names will be listed.
6. `warnIfRLSBypassed`: Check whether the current connection role is `SUPERUSER`/`BYPASSRLS`, and if so, print an eye-catching WARNING (although the table owner is subject to FORCE RLS, the super user and `BYPASSRLS` roles are completely exempt from RLS).
7. `migrateLegacyAPIPermissions`: Migrate the early standalone API permissions table into menu buttons and delete the old table.
8. The subsequent application startup process continues to perform plugin synchronization, menu permission ownership check (`syncPermissionMenus`), seed role/administrator disclosure, and audit directory synchronization.

## 2. Core migration: `migrations/*.sql` and `schema_migration`

### 2.1 File naming rules

`server/migrations/embed.go` has **hard check** for filenames:

- Must match **`NNN_snake_name.sql`**: three digit prefix + underscore + name with only lowercase letters/numbers/underscores.
- The three-digit prefix is **globally unique**. Repeated prefixes (such as two `002_...`) will directly report an error in `migrations.List()`.
- `version` = Filename with `.sql` removed (e.g. `001_system_init`).
- `checksum` = **SHA-256 hexadecimal string** (64 bits) of the complete byte contents of the file.
- The files are sorted by `version` string lexicographic order.

### 2.2 Three branches of `applyCoreMigrations`

`core_migrate.go` will first create `schema_migration` (if it does not exist) every time it is started. After reading `version -> checksum`, there are three situations:

| scene | Judgment conditions | behavior |
| --- | --- | --- |
| Brand new empty library (not Docker initdb) | `schema_migration` is empty, and `sys_user` does not exist (`to_regclass('public.sys_user') IS NOT NULL` is false) | Execute all unrecorded SQL one by one in version order, and insert `(version, checksum)` after execution |
| The old library is connected to the ledger (Baseline) for the first time | `schema_migration` is empty, but `sys_user` **already exists** | **Does not execute SQL**, only writes `version, checksum` stamps of all current files to `schema_migration` in one transaction (prevents replay of historical database clearing/changing seed scripts) |
| Routine upgrade of existing ledgers | `schema_migration` is not empty | Skip the recorded version; execute SQL on the new unrecorded file and then insert it into the ledger |

### 2.3 Why “core migration must be idempotent” and “applied SQL files must not be modified”

The transaction model of core migration and plugin migration is **different**, which is clearly emphasized in the source code comments:

- The core migration file ** comes with `BEGIN/COMMIT`**, and the engine executes the file as it is through `conn.ExecContext`. ** After the execution is completed, a separate INSERT line is added to `schema_migration`**. If the process crashes between steps, a restart will re-execute this file - so each core migration file must be re-executable (`IF NOT EXISTS`, `ON CONFLICT DO NOTHING`, idempotent UPDATE, etc.).
- If a `version` is already in `schema_migration`, and the SHA-256 of the current binary file is inconsistent with the `checksum` in the ledger, an error will be reported immediately at startup:
  ```text
  schema migration 001_system_init was edited after it was applied (applied ..., current ...)
  ```
  **Never automatically repair or force overwrite**, because changing historical files will cause data drift in different environments.

### 2.4 A historical lesson from baseline consolidation: why `001_system_init.sql` must not change again

Historically, incremental migrations such as `002..013` and `002_social_provider_one_enabled` were folded into `001_system_init.sql` and the original files were deleted. The repository now keeps only one core migration file: `001_system_init.sql`. Plugin-owned schema and data-adoption migrations (for example the `notice` tables and claiming `plugin_id` for the `notice.publish_due` job) live in that plugin repository's `migrations/`; this baseline change moved `sys_notice` / `sys_notice_read` / `sys_notification` out of the core baseline, and `001_system_init.sql` will not be edited again.

- On a **fresh empty data volume**: PostgreSQL initdb or a fresh `applyCoreMigrations` runs only the current files, and everything works fine.
- On an old database that has recorded the checksum of an older `001_system_init`: once `001` is edited again, the new binary refuses to start because its SHA-256 changed.

The correct approach is to write the changes into a **newly numbered delta file** (for example, `003_social_provider_one_enabled.sql`), leaving the `001_system_init.sql` bytes unchanged. If `001` was indeed edited in place on a local development database and you only want to temporarily bypass it (only in development environments where local data can be lost), you can delete the database volume and rebuild:

```bash
bash deploy/dev/infra.sh --stop && docker volume rm dragz_postgres-data dragz_redis-data && bash deploy/dev/infra.sh   # Clear the data volume and then re-initialize it
```

In production or databases with existing data, it is prohibited to delete ledger lines to bypass the checksum check; if it is indeed a break-glass operation and maintenance operation, it must be backed up first and migrated with new numbers to make up for the differences.

## 3. How to correctly add a new core migration

Assume that the current maximum prefix in the repository is `001` (only `001_system_init.sql`):

1. Create a new `server/migrations/002_add_something.sql` (the number is based on the current maximum prefix + 1; existing prefixes cannot be reused).
2. SQL is written in idempotent form, for example:
   ```sql
   BEGIN;
   ALTER TABLE public.sys_config ADD COLUMN IF NOT EXISTS example_flag BOOLEAN NOT NULL DEFAULT FALSE;
   COMMIT;
   ```
3. There is no need to change `migrations/embed.go` (`//go:embed *.sql` is automatically packaged).
4. If the table structure is changed and you want the `sqlc` type to be synchronized, update `server/schema/tables.sql` synchronously and then run sqlc generation again.
5. Before submission, execute `bash scripts/check-migrations.sh` (migration naming and content specification check) and `go test ./migrations/...` (corresponding to `server/migrations/files_test.go`) under `server/`.

:::tip Do I still need to write `plugin.sql` after the table structure is changed?
`plugin.sql` is an idempotent boot layer that will be executed every time it is started. It is suitable for logic related to startup state convergence such as menu rename/move, dictionary seed completion, sequence correction, and migration of old permission tables. Pure table structure evolution should be placed in the number migration file. Both may do `ADD COLUMN IF NOT EXISTS`, but make sure `plugin.sql` does not overwrite the values ​​just changed by the new migration back to the old values.
:::

## 4. Plugin migration mechanism

The plugin returns `{Version, Name, SQL}` in `Migrations() []plugin.Migration` of the `plugin.Migrator` interface (the SQL file is embedded via `//go:embed migrations/*.sql`). `platform/migrate/engine.go` guarantees:

| Features | behavior |
| --- | --- |
| sort | Sort by `Version` string **lexicographic order** (so the version number must have a fixed number of digits, such as `001_init.sql` with `"001"`) |
| Accounting and primary keys | Write `sys_plugin_migration(plugin_id, version, name, checksum, applied_at)`, primary key `(plugin_id, version)` |
| Single file single transaction | **A file = a database transaction + a row of ledger records**, submitted atomically by `Store.ApplyMigration` |
| Failure recovery | If a file fails, it will stop, and the previously submitted files will be retained; the next time the plugin is enabled, it will continue from the failed file (continue running from the breakpoint) |
| Checksum lock | The applied file's `checksum` (SHA-256) is different from the currently embedded file → returns `ErrChecksumMismatch`, refuses to continue |
| Duplicate version | Two files `Version` in the same plugin `Migrations()` that are the same will be rejected by `sortedFiles`. |

**Do not use `$1` positional parameters** in plugin migration SQL (`migrate` uses `ExecContext` to execute the entire text script without binding parameters), and do not rely on the transaction context of a requesting user. Seed statements involving cross-tenant updates (such as updating `sys_config` or menus) are processed by RLS rules and executed by the `app.rls_bypass` context of the bootstrap statement if necessary.

### Estimating and unloading table clearing before activation

- When the management side `GET /api/system/plugins` returns the list, the service layer calculates the number of migrations to be executed for each plugin through `Engine.PendingAll` (querying all applied versions at once), allowing the administrator to see how many SQLs need to be run before enabling it.
- By default, plugin uninstallation (`DELETE /api/system/plugins/:id`) only clears the menu, role authorization and plugin status, and does not automatically delete business tables; only plugins that implement the corresponding uninstall table clearing contract (`DropTables` list) will delete the data table as declared. The `notice` plugin reuses the core table, and its `DropTables` is empty. Uninstalling it will not delete the announcement data.

## 5. Troubleshooting common migration errors

| error keyword | Reason | Process |
| --- | --- | --- |
| `was edited after it was applied` | Modified the executed `migrations/NNN_*.sql` | Restore the original file contents and write the new changes into a new file with the next number |
| `checksum mismatch: plugin=...` | Modified applied plugin migration SQL | Restore the original text of the plugin migration file; update the file with the new version number |
| `core migration prefix NNN is used by ...` | The first three digits of the two core migration files are the same. | Rename newer files to new unoccupied numbers |
| `SQLSTATE 42501` (permission denied for schema public) | Use `dragz_app` library for migration, or `MigrateDataSource` is not configured | Configure `MigrateDataSource` as `dragz_migrate` connection string |
| `missing foreign keys [...]` | The historical baseline rebuild library missed the composite foreign key in `plugin.sql`, or the table was rebuilt by an external tool | Back up first, then fill in the missing foreign keys according to the corresponding `ADD CONSTRAINT` statement in `plugin.sql` |
| `duplicate key value violates unique constraint "sys_x_pkey"` | SQL uses explicit `id` seed value but sequence is not advanced | Restart `admin-api` to have `NewPluginRepositoryExecPgClass3` automatically perform `setval` calibration on all serial columns |
