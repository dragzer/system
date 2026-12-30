# Design specifications and master list

The database of dragz only supports **PostgreSQL** (local and K3s mirrors use `postgres:16-alpine`). The entire set of Schema consists of two parts:

1. **Core Baseline Migration**: `server/migrations/*.sql` (currently merged into `001_init.sql`), `Bootstrap()` when started by `admin-api` is executed in `schema_migration` ledger increments.
2. **Bootstrap Statements**: The named SQL marked by `-- name:` in `server/internal/store/sql/plugin.sql`. After being compiled into the binary, **every time idempotent replay is started**, it is responsible for building plugin/tenant/operator tables, completing menus, migrating historical permission tables, correcting sequence values, and checking foreign keys. The actual column additions and deletions are subject to the final execution results here.

In addition, each non-built-in plugin declares its own migration file through `plugin.Migrator` and records it in `sys_plugin_migration`; the four tables of the `member` plugin come from its own `migrations/001_init.sql`.

## 1. Naming and field specifications

| Normative items | Agreement | Example |
| --- | --- | --- |
| table name | The `sys_` prefix is for the core system tables; the plugin business tables use the `<plugin>_` prefix. | `sys_user`, `sys_config`, `member_ledger` |
| primary key | Business tables are unified `id BIGSERIAL PRIMARY KEY`; pure association tables commonly use joint primary keys; plugin ledgers use composite primary keys. | `sys_plugin` primary key `plugin_id`; `sys_plugin_migration` primary key `(plugin_id, version)` |
| Multi-tenant fields | The tenant isolation table must have `tenant_id BIGINT NOT NULL`; the global table **do not** add `tenant_id` | `sys_user`, `sys_menu`, `sys_config` None `tenant_id` |
| soft delete | The main business table uses `deleted_at TIMESTAMPTZ NULL`, and the query must include `deleted_at IS NULL` | `sys_role`, `sys_file`, `member_level` |
| audit column | Universal four columns `created_at`, `created_by`, `updated_at`, `updated_by`; the associated table can only have `created_at`/`created_by` | Association table `sys_role_menu` has only `tenant_id, role_id, menu_id` (and `created_at`) |
| boolean naming | `is_xxx` or adjective (`enabled`, `visible`, `managed`, `is_default`, `is_secret`) | `is_super_admin`, `is_system` |
| cipher text field | Credentials stored encrypted always end with `_encrypted` and the format is `enc:v1:...` | `client_secret_encrypted`, `password_encrypted` |
| Unique constraints and soft deletion | Soft deleted tables cannot use bare column unique constraints (otherwise the same code cannot be rebuilt after deletion), and partial unique indexes with `WHERE deleted_at IS NULL` should be used. | `(tenant_id, code)` partial unique index of `member_level` |

:::caution `schema/tables.sql` is a sqlc snapshot, not the only fact at runtime
`sqlc.yaml` in the warehouse root directory uses `server/schema` as the schema directory for sqlc generation. It contains history columns such as `sys_menu.scope`, while `NewPluginRepositoryAlterSysMenu14` running `Bootstrap()` executes `ALTER TABLE sys_menu DROP COLUMN IF EXISTS scope`. So **real column structure at runtime = `001_init.sql` + `plugin.sql` final execution result + plugin migration enabled**.
:::

## 2. Multi-tenancy and row-level security (RLS) specifications

Core rules:

- The table with RLS enabled executes `ALTER TABLE ... FORCE ROW LEVEL SECURITY` at the same time, and the table owner (`dragz_migrate`) cannot naturally bypass the policy.
- The policy uniform shape is `USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())`, and the write side `WITH CHECK` is the same.
- The business connection pool uses `dragz_app` (`NOSUPERUSER NOBYPASSRLS`). `app.current_tenant_id` (or `app_rls_bypass`) is set every time a request or transaction takes a connection from the connection pool, and the session variable is cleared when the connection is returned at the end of the transaction.
- `DataSource` If a super user or a role with `BYPASSRLS` is configured, `internal/app/context.go` will directly report an error during the startup phase and refuse to start, preventing RLS from being useless. If the platform role does not enable BYPASSRLS or the boot connection is bypassed, the startup log will print a `WARNING: database role ...` reminder.

### Three database identities

Created and authorized by `../build/deploy/config/postgres/postgres-init.sql` (`999_roles.sql` is executed last when the empty data directory is first initialized):

| role | Properties | Purpose | Corresponding YAML field |
| --- | --- | --- | --- |
| `dragz_app` | `NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE` | Business requests and queue consumption, all queries are subject to RLS constraints | `Database.DataSource` |
| `dragz_migrate` | `NOSUPERUSER NOBYPASSRLS` (has public table/view/function ownership) | `Bootstrap()` core migration, `plugin.sql` boot statement, plugin migration, seed repair | `Database.MigrateDataSource` (leave blank to return to `DataSource`) |
| `dragz_platform` | `BYPASSRLS` | The platform super management console can read across tenants, check members by tenant slug before logging in, and perform cross-tenant background tasks. | `Database.PlatformDataSource` |

`postgres-init.sql` is an idempotent script. You can manually execute `psql "$DSN" -f ../build/deploy/config/postgres/postgres-init.sql` on existing libraries to repair roles and authorizations; in the production environment, you must then execute `ALTER ROLE ... WITH PASSWORD` to change the development default password (`dragz_app`/`dragz_migrate`/`dragz_platform`) in the script.

### Force foreign key self-test

`Bootstrap()` will call `assertSchemaConstraints` every time it starts, which requires the following 11 cross-tenant/referential integrity foreign keys **must exist**. If they are missing, the startup will fail (to prevent foreign keys from being missed when rebuilding the database through historical baselines):

`fk_user_role_role_tenant`, `fk_user_position_position_tenant`, `fk_role_department_department_tenant`, `fk_dict_item_type`, `fk_file_reference_file_tenant`, `fk_notice_read_notice_tenant`, `fk_job_log_job`, `fk_subscription_tenant`, `fk_subscription_plan`, `fk_plan_menu_plan`, `fk_plan_menu_menu`.

## 3. Full table list (57 runtime tables)

There are **57 tables** in total during current operation: 52 `sys_*` tables, 1 `schema_migration` ledger, and 4 `member_*` plugin tables (`member_user` is the global member account table, and the other 3 have `tenant_id`).

### 3.1 Organization, account and permissions (13 photos)

| table name | Description | Tenant fields/RLS |
| --- | --- | --- |
| `sys_user` | Global login account (share the same natural person account across tenants), `username` is globally unique | None `tenant_id` |
| `sys_department` | Department tree, `ancestors` storage ancestor path, `code` department code | `tenant_id` |
| `sys_position` | Position, `code` + `name` | `tenant_id` |
| `sys_user_position` | User-position relationship, foreign key contains tenant composite constraints | `tenant_id` |
| `sys_user_role` | User-role association, foreign key contains tenant composite constraints | `tenant_id` |
| `sys_role` | Role, `data_scope` Data range (`SMALLINT`), `is_system` Built-in protection | `tenant_id` |
| `sys_role_department` | Role-department collection when customizing data range | `tenant_id` |
| `sys_menu` | Menu/catalog/button unified table (`type` distinction), including `plugin_id`, `method`, `path`, `managed` | None `tenant_id` |
| `sys_role_menu` | Role-menu authorization | `tenant_id` |
| `sys_platform_operator` | Platform operator whitelist (`user_id` primary key), migrated from `is_super_admin` etc. | None `tenant_id` |
| `sys_tenant` | Tenant principal (`code`, `slug` subdomain prefix), itself also enables RLS | Isolate with self `id` |
| `sys_tenant_member` | User’s membership in a certain tenant, department, `is_tenant_admin`, `enabled` | `tenant_id` |
| `sys_tenant_invite` | Tenant invitation (email, `role_ids BIGINT[]`, `position_ids BIGINT[]`, token hash, status) | `tenant_id` |

### 3.2 Dictionary, configuration and integration (18 photos)

| table name | Description | range |
| --- | --- | --- |
| `sys_dict_type` | Dictionary type (`code` unique, `display_type` display component type, `is_system`) | overall situation |
| `sys_dict_item` | Dictionary entries (`dict_type_id`, `label`, `value`, `color`, `sort`, `is_default`) | overall situation |
| `sys_config` | Platform parameter configuration (`config_group` + `config_key`, `value_type`, `is_secret`, `tenant_overridable`, `effect_mode`) | global definition |
| `sys_tenant_config` | Tenant override value for `tenant_overridable` parameter (`tenant_id` + `config_group` + `config_key`) | Tenant level |
| `sys_tenant_domain` | Tenant’s custom domain name and `verified_at`, `is_primary` | Tenant level |
| `sys_storage_config` | Object storage/local storage configuration, AK/SK encryption (`*_encrypted`) | Platform configuration |
| `sys_file` | File metadata, object key, `status` (normal/recycle bin/clean failed, etc.), `recycle_at`, `purge_after`, `quota_consumed` | Tenant level |
| `sys_file_reference` | The relationship between files referenced by business fields (prevention of accidental deletion determination) | Tenant level |
| `sys_mail_config` | SMTP configuration, `password_encrypted` encryption, `is_default`/`enabled` | Platform configuration |
| `sys_mail_template` / `sys_mail_template_content` | Email template master table and multi-language content (`subject`/`content`/`text_content`) | Platform configuration |
| `sys_mail_log` | Email sending record (recipient, title, body, status, error, template code/lang) | Tenant level (including RLS) |
| `sys_sms_config` | SMS channel configuration, AK/SK encryption, signature and template ID | Platform configuration |
| `sys_sms_template` / `sys_sms_template_content` | SMS templates and multi-language copywriting support mapping service provider `provider_template_id` | Platform configuration |
| `sys_social_provider` | Social Login/OAuth provider configuration (endpoint, `client_secret_encrypted`, `user_type`) | Platform configuration |
| `sys_social_user` | Social external identity and local `sys_user.id` binding relationship (including `union_id`, `profile_json`) | None `tenant_id` |

### 3.3 Messages, audits, tasks and plugins (11 photos)

| table name | Description | Home module |
| --- | --- | --- |
| `sys_notice` | Notification announcements and targeted messages (`notice_type` is `announcement`/`notification`, `target_type`, `target_ids`) | Notice plugin is used and the core table is built. |
| `sys_notice_read` | Announcement read receipt (composite primary key/unique relationship + `read_at`) | notice plugin usage |
| `sys_notification` | In-site notification center messages (`channel`, `biz_type`, `read_at`) | Message center |
| `sys_login_log` | Login log (method, success or failure, IP location, device, suspicious mark) | audit |
| `sys_operation_log` | Operation log (module/action/permission code/before and after JSON/time consumption/request ID) | audit |
| `sys_audit_catalog` | Audit directory (`kind` ∈ `module`/`action`, `code`, `label_zh`/`label_en`, composite primary key) | audit contract |
| `sys_social_bind_log` | Social binding/unbinding/login event auditing | audit |
| `sys_config_log` | Snapshot logs before and after configuration changes | audit |
| `sys_page_view` | Workbench page browsing buried point (PV/UV) | Dashboard |
| `sys_scheduled_job` / `sys_scheduled_job_log` | Scheduled task definition and execution log | scheduled tasks |
| `sys_plugin` / `sys_plugin_migration` | Plugin startup/stop/version/latest error status and plugin migration ledger | Plugin core |
| `schema_migration` | Core SQL migration ledger (`version` primary key, `checksum CHAR(64)`) | core migration |

### 3.4 Packages, subscriptions and quotas (8 photos)

`sys_plan` (package, with `version`), `sys_plan_version` (version snapshot `snapshot JSONB`), `sys_plan_entitlement` (stake key value), `sys_plan_menu` (package visible menu boundary), `sys_tenant_subscription` (subscription status, trial/grace period, `plan_snapshot`), `sys_usage_counter` (by period `period_key` Counting), `sys_tenant_quota` (limit limit and used amount), `sys_tenant_impersonation` (over-management substituting tenant session audit).

### 3.5 Member plugin table (4 pictures, `member`)

| table name | Description | Tenant fields |
| --- | --- | --- |
| `member_user` | Member account (nickname, mobile phone, email, gender, birthday, start and stop, registration time) | None (global account) |
| `member_level` | Member level (`min_growth`, points multiplier `points_rate`, discount `discount_rate`, benefits JSONB, default level) | `tenant_id` + RLS |
| `member_tenant_member` | Member’s growth value, points, source channels and levels of a certain tenant | `tenant_id` + RLS |
| `member_ledger` | Points/growth value change flow (change amount, balance after change, level snapshot) | `tenant_id` + RLS |

For detailed field dictionaries, see [Permissions and tenant table structure](/database/tables-core) and [Infrastructure and plugin table structure](/database/tables-infra); for the core and plugin migration mechanism, see [Database migration mechanism](/database/migration).
