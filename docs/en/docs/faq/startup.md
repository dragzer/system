# Startup and database issues

This article focuses on the root causes and solutions for `admin-api` / `jobs-runner` startup failures, database migration errors, RLS permission issues, and container startup exceptions.

## 1. The binding log menu `system_oauth_audit` is missing, causing startup failure.

### phenomenon

Start `admin-api` on a **new database**. After the core table and boot SQL are run, the process exits with an error in the menu/permission synchronization phase. The log contains similar content:

```text
permission "system:oauth-audit:query" of built-in plugin "system" has no owning menu
```

### Root cause (source code verification)

- `server/internal/httpapi/routes.go` declares route `GET /api/system/logs/oauth` with `Permission: "system:oauth-audit:query"`, `MenuCode: "system_oauth_audit"`, `MenuName: "Query binding log"`.
- The front-end `page-map.tsx` has also registered the corresponding component: `'/system/log/oauth'` → `OAuthAuditPage` (`src/pages/system/oauth-audit`).
- But neither `001_init.sql` nor `plugin.sql` has `code = 'system_oauth_audit'`'s menu row inserted. When the permission synchronizer (`menuperm.Build`) parses `MenuCode`, it cannot find the corresponding item of `MenuCodeIndex` and classifies it into `unresolved`; `syncPermissionMenus` of `plugincenter` adopts a fail-closed policy for unresolved permissions of **built-in plugins** and directly returns an error and refuses to start.
- Databases that have repaired this menu seed, or have manually added this menu line later will not be affected; it will not be affected until the first startup after a new environment or rebuilding the volume.

### Solution

The current source code has replanted the menu line idempotently in the startup repair statement (`NewPluginRepositoryInsertSysMenuOAuthAudit` of `plugin.sql`), and no manual processing is required when a new database is started.

For databases that are still using old versions of binaries, you can use a connection with write permissions (such as `psql` to connect to the corresponding library) to execute the following **idempotent** SQL (placed under the `Operation and Maintenance Audit` directory `code = 'operations'`):

```sql
INSERT INTO sys_menu
  (parent_id, type, name, code, route_path, component, redirect, icon, sort, enabled, visible, plugin_id)
SELECT p.id, 'page', 'OAuth audit log', 'system_oauth_audit', '/operations/oauth-audit', '/system/log/oauth',
       '', 'lucide:history', 56, TRUE, TRUE, ''
FROM sys_menu p
WHERE p.code = 'operations' AND p.deleted_at IS NULL
  AND NOT EXISTS (
    SELECT 1 FROM sys_menu WHERE code = 'system_oauth_audit' AND deleted_at IS NULL
  );
```

Restart `admin-api` after execution to pass the permission ownership check:

- After logging in to the super-manager (`is_super_admin`), the "Binding Log" entry will appear under "Operation and Maintenance Audit" in the sidebar; the page component key `'/system/log/oauth'` has been mapped in `page-map.tsx` and can be opened directly.
- If you want the menu not to appear in the sidebar, change `visible` in the above SQL to `FALSE` (or execute `UPDATE sys_menu SET visible = FALSE WHERE code = 'system_oauth_audit';` directly), and then access it through the direct path `/operations/oauth-audit`; whether to display it only affects the menu tree display, and **does not affect** the `MenuCode` attribution resolution (the `menuperm` index contains invisible menus).
- When a non-supervisory role needs to view this page, check the "Binding Log" menu and the corresponding query button permissions for the role in "Role Management".

## 2. Start reporting `schema migration ... was edited after it was applied`

### root cause

The `schema_migration` ledger records the **SHA-256** checksum (`core_migrate.go`) of each core SQL file application. If you modify `server/migrations/NNN_*.sql` that has already been executed (for example, merge subsequent patches into `001_init.sql`), the current file hash is inconsistent with the ledger at startup, and the kernel refuses to continue startup to prevent historical data drift.

### solve

- **Formal practice (production/sharing environment)**: Restore the original file to the original byte content, write the new DDL/data changes into a **new number** file (such as `003_xxx.sql`), and the naming conforms to `NNN_snake_name.sql` and the three-digit prefix is ​​not repeated.
- **Purely local one-time development library**: When it is confirmed that the data can be discarded, execute `dzb local down infra `dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra``dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra` docker volume rm dragz-verify_postgres-data dragz-verify_redis-data `dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra``dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra` dzb local up infra` to clear the data volume and then re-initialize the new library by Docker.

Plugin migration report `migration checksum mismatch: plugin=...` Same reason: Do not change the applied plugin migration SQL, add a `plugin.Migration` file with a larger version number. See [Database migration mechanism](/database/migration) for details.

## 3. `SQLSTATE 42501` (no permission to create/modify tables) or lack of foreign keys is reported at startup

### Phenomenon and root cause

- Error `permission denied for schema public (SQLSTATE 42501)`: `dragz_app` was used for the runtime connection, and `MigrateDataSource` was left blank and fell back to `DataSource`. `dragz_app` is designed with least privileges and does not have CREATE/DDL permissions on the public schema.
- Error `bootstrap plugin schema: missing foreign keys [...]`: The 11 mandatory cross-tenant foreign keys (`requiredConstraints`) of `plugin.sql` are missing. This is usually caused by manually rebuilding a table with external tools (`DROP`/`CREATE` also deleted the foreign keys) or importing the library with an incomplete script.

### solve

1. Correctly fill in `Database.MigrateDataSource` (the connection string with the user name `dragz_migrate`), and let the structure change take the schema owner's identity:
   ```yaml
   Database:
     DataSource: postgres://dragz_app:...@127.0.0.1:5432/dragz_admin?sslmode=disable
     MigrateDataSource: postgres://dragz_migrate:...@127.0.0.1:5432/dragz_admin?sslmode=disable
     PlatformDataSource: postgres://dragz_platform:...@127.0.0.1:5432/dragz_admin?sslmode=disable
   ```
2. If the database role does not exist yet (old volume upgrade), use the initialization super user to execute `../build/deploy/config/postgres/postgres-init.sql` to create the role, transfer table ownership and authorize (remember to change the default password after production execution). See [Permissions and tenant table structure](/database/tables-core) for details.

## 4. Start reporting `database application role ... is a superuser or has BYPASSRLS`

`internal/app/context.go` will actively query `pg_roles` to check `rolsuper` / `rolbypassrls` of the corresponding role of `DataSource`: as long as it is true, it will refuse to start and report:

```text
database application role "..." is a superuser or has BYPASSRLS; use a separate non-bypass role for Database.DataSource
```

**Reason**: `FORCE ROW LEVEL SECURITY` is completely invalid for the super user and `BYPASSRLS` roles. Using them to run business requests is equivalent to running naked for all tenants.

**Solution**: Change `DataSource` to `dragz_app` (or the `NOSUPERUSER NOBYPASSRLS` role you created yourself); `dragz_admin` (the account automatically created by Docker `POSTGRES_USER`) is only used for operation and maintenance management and cannot be used by the application `DataSource`.

## 5. The new empty database `schema_migration` is stamped by baseline and the SQL is not executed.

If you use `pg_restore` to import an empty shell schema or partial table (already containing `sys_user`), but `schema_migration` is empty, `applyCoreMigrations` will judge that "the old database already has core tables" and go to the **baseline** branch: only write the migration file into the ledger without replaying the SQL. Subsequent failures may occur due to missing columns or missing foreign keys.

**Processing**: First fill in the missing columns/indexes/foreign keys through new number incremental SQL, or rebuild the empty database if the environment allows it (let `001_init.sql` be completely executed from the beginning).

## 6. Startup error related to configuration key

| Error reporting performance | Reason | Process |
| --- | --- | --- |
| Deny development of default key / secret too short | `AllowDevSecrets: false` when `Auth.AccessSecret` is less than 32 characters long, or is still the development default | Use `openssl rand -base64 48` to generate a new key and fill it in |
| `ConfigMasterKey` illegal/wrong length | base64 decoded is not exactly **32 bytes** | Generate with `openssl rand -base64 32` |
| Decryption failed after startup (SMTP password, social `client_secret`, storage AK/SK cannot be read) | `CONFIG_MASTER_KEY` has been replaced, or the keys `admin-api` and `jobs-runner` are inconsistent. | Unify the keys of the two processes; after changing the keys, you need to re-save these encryption configuration items in the management background. |
| `Bootstrap` administrator related | `sys_user` is not empty but the seed password expectation does not match, etc. | The seed only takes effect when the table is empty or under explicit boot logic. Directly log in to an existing account or check `sys_user` in the library. |

See [Complete solution to configuration files](/guide/env-config) for complete configuration field descriptions.

## 7. Docker/Compose one-click deployment fails to start

### `up.sh` reports Linux only / permission or command does not exist

- The script only supports **Linux/WSL2** and does not support Git Bash. In WSL2, confirm that the path is within the Linux file system (such as `~/code/dragz`) rather than `/mnt/c/...` (cross-file system performance is poor and permission bits are prone to problems).
- Confirm that Docker Compose v2 (available for `docker compose version`) has been installed and the current user is in the `docker` group or can adjust docker without sudo.

### Port occupied (5432/6379/5280/5279)

When developing locally, copy a copy of `../build/deploy/compose/compose.yaml`, change the host port, and start it with `docker compose -f <copy> up -d`. Do not directly change the compose file in the warehouse; see [Docker Compose full stack deployment](/deploy/docker) for the production port coverage method.

### `admin-api` container is always unhealthy or `up.sh` waits for `/api/health` to time out.

Check the container log to locate the specific failure stage:

```bash
# Local development (host process)
tail -n 100 .runlogs/admin-api.host.log
tail -n 100 .runlogs/jobs-runner.host.log
# Container deployment (deployment stack of dragzer/build)
docker logs --tail=100 dragz-admin-api-1
```

Common reasons in order:
1. `postgres` health check failed → `admin-api` has no available database at all; first confirm that `dzb local up infra` has pulled up postgres (`docker compose --project-directory ../build/deploy -f ../build/deploy/compose/compose.yaml ps`).
2. The brand new library triggers the `system_oauth_audit` unattributed error in item 1 of this article.
3. The `001_init` checksum on the old volume was altered (item 2).
4. `jobs-runner` or API `DATABASE` is connected to the host `127.0.0.1`: `127.0.0.1` in the container is the container itself, and the container configuration must use the service name `postgres` (refer to `server/etc/admin-api.docker.yaml`).

## 8. The page can be opened but the interface is 404/502, or the Vite proxy cannot be connected.

- First use `curl --noproxy '*' -s http://127.0.0.1:5280/api/health` to bypass the system proxy and directly test the backend (when Windows/macOS is configured with HTTP_PROXY, the local loopback request will sometimes be intercepted by the proxy, resulting in a false timeout).
- The front-end development server (port **5279**) proxy target is determined by `vite.config.ts`'s `resolveApiTarget()`; if the backend runs on another machine or the port is changed, explicitly set:
  ```bash
  VITE_API_TARGET=http://127.0.0.1:25280 pnpm dev
  ```
- After changing the `vite.config.ts` or proxy target, you need to **restart `pnpm dev`**, Vite will not hot reload the proxy configuration.
