# Multi-tenant and SaaS architecture

dragz's multi-tenancy adopts **shared database + shared data table + `tenant_id` row-level isolation** mode. Unlike many backends that only splice `tenant_id` at the application layer, dragz sinks the last line of defense to **PostgreSQL Row Level Security (RLS)**.

![Multi-tenant RLS isolation](/diagrams-en/tenant-rls.svg)

## 1. Why database RLS instead of just writing WHERE

There is a classic risk in the application layer `WHERE tenant_id = ?`: as long as the developer omits to write a condition in a new SQL, a correlated subquery or a reconstruction, cross-tenant data leakage will occur.

RLS turns this risk into deterministic behavior at the database kernel level:

1. Each tenant business table executes:

```sql
ALTER TABLE <table> ENABLE ROW LEVEL SECURITY;
ALTER TABLE <table> FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON <table>
  USING (app_rls_bypass() OR tenant_id = app_current_tenant_id())
  WITH CHECK (app_rls_bypass() OR tenant_id = app_current_tenant_id());
```

2. The `FORCE` keyword is crucial: it makes the owner of the table subject to RLS. When there is no `FORCE`, `dragz_migrate` as the table owner can bypass the policy even without `BYPASSRLS`.
3. The role `dragz_app` used when the application is running is `NOSUPERUSER NOBYPASSRLS` - PostgreSQL's superuser inherently bypasses RLS, so production startup specifically checks for `DataSource`. The connection role cannot be superuser or `BYPASSRLS`.
4. Session variables are set in **transaction local** through `set_config('app.tenant_id', ..., true)` (`SET LOCAL` semantics), and automatically expire after the transaction is submitted, eliminating connection pool serial numbers.

## 2. Database functions and triggers that RLS depends on

Defined in `migrations/001_init.sql`:

### `app_current_tenant_id()`

Read `current_setting('app.tenant_id', true)`. When it is an empty string or NULL, `NULL` is returned; otherwise, it is converted to `BIGINT`. The result of `tenant_id = NULL` in the RLS policy is `UNKNOWN` (that is, it does not match), so in a transaction where the tenant is not set, the non-bypass query cannot find any tenant rows.

### `app_rls_bypass()`

Read `current_setting('app.rls_bypass', true)`, returning `true` only if the value is `'on'`, `'true'`, `'1'` (ignoring case).

:::warning `app.rls_bypass` is not equal to role BYPASSRLS
`app.rls_bypass` is a custom conditional branch in the SQL policy, which is written by the application based on context (`ctxkey.RLSBypassFrom(ctx)`) when starting a transaction. Only trusted server-side code (platform repositories, background tasks) should set this. The application role itself still does not have database-level `BYPASSRLS` permissions, but the policy allows `app_rls_bypass() = true` to pass, so the code that sets this context must be strictly reviewed.
:::

### `app_fill_tenant_id()` (BEFORE INSERT trigger)

When the business code INSERTs the tenant table, there is usually no need to manually pass `tenant_id`:

- If `NEW.tenant_id IS NULL OR NEW.tenant_id = 0`: Get the current session tenant from `app_current_tenant_id()` and fill in `NEW.tenant_id`;
- If there is no valid tenant in the session, exception `app.tenant_id is not set; refusing to guess a tenant for <table>` (SQLSTATE `23502`, corresponding to not-null violation) is thrown, **refuse to guess a default tenant** (code comments indicate that the early practice of default tenant=1 has been abandoned);
- If non-zero `tenant_id` is explicitly passed, the trigger retains this value and the `WITH CHECK` policy of RLS intercepts "writing `tenant_id` that does not belong to the current session tenant".

In addition, the baseline SQL also includes triggers such as `app_guard_deleted_user_membership` (which prohibits linking membership to soft-deleted global accounts), department parents must be verified with the tenant, and `app_touch_updated_at` to automatically refresh `updated_at` triggers.

## 3. Three database identities (Connection Identity)

`app.Context` holds three `*store.DB` at the same time:

| Context field | Database role (default named) | Role attributes | Purpose | who can use |
| --- | --- | --- | --- | --- |
| `ctx.DB` | `dragz_app` | `LOGIN NOSUPERUSER NOBYPASSRLS NOCREATEDB NOCREATEROLE` | All HTTP business requests, transaction execution of protected interfaces | All business Handlers and warehouse default handles |
| `ctx.SchemaDB` | `dragz_migrate` | `NOBYPASSRLS` + public schema and table ownership (DDL permissions) | Core/plugin migration, DDL fixes, initial seeds, empty repository boot admin | Only the assembly layer and migration code are started. Direct use of HTTP Handler is prohibited. |
| `ctx.PlatformDB` | `dragz_platform` | `NOSUPERUSER BYPASSRLS` | The platform super management console can read and write across tenants, query which tenants the user belongs to before logging in, and perform cross-tenant backend relay | Platform warehousing and backend services |

Configure DSN correspondence:

- `Database.DataSource` → `ctx.DB` (can also be used as the fallback default value for the other two, simplified for local development only);
- `Database.MigrateDataSource` → `ctx.SchemaDB`;
- `Database.PlatformDataSource` → `ctx.PlatformDB`.

### What did `../build/deploy/config/postgres/postgres-init.sql` do?

The library built for the Postgres image (`../build/deploy/docker/`) naturally has three roles:

1. Use `DO $$ ... $$` idempotently to create the three missing roles (if they already exist, the password will not be overwritten to facilitate the persistence of password changes);
2. Use `ALTER ROLE` **to force reassertion of character attributes** (for example, to prevent someone from manually adding `BYPASSRLS` to `dragz_app` to leave a backdoor);
3. Transfer the ownership of all tables, views, and materialized views under the public schema to `dragz_migrate`, and the function ownership is also transferred;
   - Deliberately **not using `REASSIGN OWNED`**: because if the cluster initialization superuser is not `postgres`, `REASSIGN OWNED` will try to move the `pg_catalog` system objects it owns and report an error, so it only operates on objects in the `public` namespace in `pg_class` / `pg_proc`;
4. After transferring the sequence with the table, grant `dragz_app` and `dragz_platform` `SELECT, INSERT, UPDATE, DELETE` of all tables and `USAGE, SELECT` of the sequence;
5. Set `ALTER DEFAULT PRIVILEGES FOR ROLE dragz_migrate`: Ensure that tables and sequences created by `dragz_migrate` are **automatically** authorized to the two running roles in the future, without the need for manual GRANT for each new table.

## 4. Host → Tenant resolution and tenant context consistency

### Parsing rules (`TenantHost` middleware + `internal/httpapi/tenant_host.go`)

How an HTTP request to `Host` determines the current tenant:

1. If the Host is `localhost`, `127.0.0.1`, `TenantHost.PlatformHosts` in the configuration, or any **pure IP address**: it belongs to the "Platform Host" and is not forced to bind the tenant (the user can switch multiple tenants to which he belongs after logging in).
2. If `TenantHost.BaseDomain` (such as `localhost` or `example.com`) is configured, `acme` in a subdomain name of the form `acme.example.com` will be treated as `sys_tenant.slug` to match enabled and not deleted tenants.
3. Verified custom domain names (precise hosts with non-empty `verified_at` in the `sys_tenant_domain` table) can also be resolved to the corresponding tenant.
4. The parsing result is placed in `HostTenantID` of context. The login page can obtain the tenant name and appearance corresponding to the current Host through the public interface `GET /api/auth/tenant-context` to implement a "tenant-specific login page".

### Host and Token Consistency Guard

If the request carries both the tenant domain name (`HostTenantID != 0`) and a tenant's Access Token (`tenantID != 0`), but the two are not equal, the `Tenant` middleware directly returns:

- HTTP 409, business code **`40920`** (`CodeTenantHostMismatch`).

This prevents users from causing context confusion when calling the interface with the Token issued by the `beta` tenant under the `acme.example.com` domain name.

## 5. Separate global accounts from tenant members

| concept | table | Description |
| --- | --- | --- |
| Global account | `sys_user` | A person only needs a login account (username is globally unique), a set of passwords and global personal information, and can join multiple tenants |
| Tenant membership | `sys_tenant_member` | The same `user_id` can have different departments, different role sets, `is_tenant_admin` tags, and start and stop status under different `tenant_id`; `last_used_at` records the recently entered tenants |
| Tenant Administrator | `sys_tenant_member.is_tenant_admin` (in conjunction with tenant administrator role initialization) | Responsible for the members, roles, and settings within the tenant; but cannot enter the platform management console (platform interface requirement `IsSuperAdmin`) |

After the user logs in, if there is only one available membership, he usually automatically enters the tenant; if there are multiple switchable workspaces, the frontend provides a tenant switching entrance call `/api/auth/switch-tenant`. If there is no membership relationship, it will jump to the `/auth/no-workspace` prompt page.

## 6. Packages, subscriptions, quotas and metering

### Package and version snapshots (to prevent "post-fall reckoning")

- `sys_plan` saves the current directory of the package (name, sorting, `version` version number, start and stop status);
- Each time the package benefits or menu boundaries are modified, `version` is incremented, and the current set of benefits and menus is written to `sys_plan_version.snapshot` (JSONB snapshot);
- Write `sys_tenant_subscription` when tenant purchases/allocates package: records `plan_id`, `plan_version_id`, `plan_snapshot` (full snapshot JSON), subscription status (`trial` / `active` / `overdue` / `cancelled`), `started_at`, `ended_at`, `trial_ends_at`, `grace_ends_at`;
- **When reading rights and quotas, `plan_snapshot` / `plan_version_id` on the subscription is read, not the current real-time configuration of the package**. In this way, if a certain package is modified or the price is increased after the operation, the existing tenants that have been sold will not passively change the purchased interests. Version history can be queried through `/api/platform/plans/:id/versions`.

### Set menu border

`sys_plan_menu` records the set of menu IDs allowed by the package:

- The authorization tree and tenant-visible menu of the role editing page are trimmed by the package range at the SQL layer;
- `internal/store/sql/plan_menu_bound.sql` handles this constraint specifically;
- The directory subtree coded as `platform` is **not allowed to join the package** (rejected by the validator) to ensure that the platform super management exclusive page will not be mixed into the tenant package.

### Quotas and Measurements

| table | Field | function |
| --- | --- | --- |
| `sys_tenant_quota` | `quota_key`, `limit_value`, `used_value` | Real-time resource quota: such as `seats` (number of member seats), `storage_bytes` (number of storage bytes). `limit_value` is 0 usually means that the limit is not enabled or unlimited (determined by specific warehousing logic) |
| `sys_usage_counter` | `quota_key`, `period_key`, `used_value` | Periodic usage counting (accumulated by period key, suitable for periodic statistics such as the number of API calls) |
| `sys_plan_entitlement` | `entitlement_key`, `entitlement_value` | Package benefit key-value pair: such as `quota.seats = 100` or `quota.storage_bytes = ...` |

Actual execution point:

- **Seat Quota**: The `seats` quota is verified/occupied when inviting members or accepting invitations, and is released after members are removed; the seed free package defaults to `quota.seats = 100`.
- **Storage Quota**: Uploading files (form upload or URL pull upload) calls `ConsumeQuotaIfConfigured` to reserve the number of bytes before writing to object storage; if the limit is exceeded, HTTP 409 and `errors.quota_exceeded` (code value `40900`) are returned. If the upload fails midway, `ReleaseQuota` will be used to return the reserved amount; the file record uses the `quota_consumed` Boolean column to mark whether the quota has actually been deducted for this file to avoid excessive quota refunds when deleting historical files that have not been deducted.
- Quota is deducted atomically `UPDATE ... WHERE` within a transaction, with RLS or explicit `tenant_id` to prevent oversold.

## 7. Tenant life cycle entry summary

| Ability | Entry/implementation | Current default state |
| --- | --- | --- |
| Building tenants in the super management backend | `POST /api/platform/tenants`: Must pass `code`, `name`, `planId` (required, random selection of packages is prohibited), `expiresAt` (required expiration time), `adminEmail` (required, used to send initial administrator invitation to the designated email address to prevent the account from being impersonated by others) | Opened to super management |
| Self-service registration and activation | `POST /api/auth/register`: Create tenant, root department, administrator role, initial subscription and quota in a single transaction | **Hard coded off** (`const openRegistration = false` of `lifecycle.go`), need to change the code version to turn it on; the current limit is 5 times per minute |
| Domain name binding and verification | Configure `slug` in the platform tenant details, add a custom domain name, and trigger verification (`verify`) | Opened to super management |
| Deactivate tenant | The platform tenant status starts and stops; after it is disabled, members cannot enter the workspace normally. | Opened to super management |
| Tenant settings override | Only keys that override `sys_config.tenant_overridable = true` are allowed, plus keys contributed by the enabled plugin `Meta.TenantSettings`; priority: Tenant override value > Platform configuration value > Default value | Open |

## 8. How to verify that RLS really takes effect

The project provides one-click acceptance scripts and dedicated integration tests:

```bash
# Execute under Linux / WSL2: start a one-time PG container + three roles + full migration, and run isolation tests with ordinary application roles
bash server/scripts/verify-rls.sh
# Or execute it in the backend directory make verify-rls

# If you manually run integration tests on an existing test library, you need to explicitly set the DSN (otherwise the relevant tests will be automatically skipped)
cd server
DRAGZ_VERIFY_DSN='postgres://dragz_app:...?sslmode=disable' \
DRAGZ_VERIFY_PLATFORM_DSN='postgres://dragz_platform:...?sslmode=disable' \
  go test ./internal/store -run 'TenantRLS'
```

If you connect to the database as a super user in the unit test, RLS will be silently bypassed, so CI uses `postgres:16-alpine` service with three-role testing to cover security isolation.
