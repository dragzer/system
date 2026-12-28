# Permissions and tenant table structure

This article lists the **final runtime column structure** of accounts, RBAC, menus, department positions, tenant members, and package subscription related tables (corrected by the final additions and deletions of `plugin.sql` boot boot).

Unless otherwise specified, the general timestamp column is `TIMESTAMPTZ`, and `created_at` defaults to `NOW()`; the soft delete field `deleted_at` can be empty, and business queries must filter `deleted_at IS NULL`.

## 1. Users and Organizations

### `sys_user` (26 columns, global table, no `tenant_id`)

| Field | Type | Description |
| --- | --- | --- |
| `id` | `BIGSERIAL` | primary key |
| `username` | `VARCHAR(64)` | Login name, globally unique (soft delete table uses partial unique index) |
| `password_hash` | `VARCHAR(255)` | bcrypt password hash |
| `password_usable` | `BOOLEAN` | Whether there is a usable password (pure social binding account can be false) |
| `nickname` | `VARCHAR(128)` | Nickname |
| `email` / `mobile` | `VARCHAR(255)` / `VARCHAR(32)` | Email and mobile phone number |
| `avatar_file_id` | `BIGINT` | Avatar file ID (associated with `sys_file.id`) |
| `gender` | `SMALLINT` | Gender value: `0` confidential/unknown, `1` male, `2` female |
| `birthday` | `DATE` | birthday |
| `bio` | `VARCHAR(500)` | Profile |
| `enabled` | `BOOLEAN` | Whether to enable |
| `is_super_admin` | `BOOLEAN` | Super administrator mark (full permissions at the application layer) |
| `must_change_password` | `BOOLEAN` | Forced password change next time you log in |
| `password_changed_at` | `TIMESTAMPTZ` | Last password change time |
| `last_login_at` / `last_login_ip` | `TIMESTAMPTZ` / `VARCHAR(64)` | Last login time and IP |
| `failed_login_count` | `INT` | Number of consecutive failed login attempts |
| `locked_until` | `TIMESTAMPTZ` | Account lock expiration time |
| `token_version` | `BIGINT` | Token version number, incremented when changing/kicking out to invalidate the old JWT |
| `remark` | `VARCHAR(500)` | Remarks |
| `created_at` / `created_by` / `updated_at` / `updated_by` / `deleted_at` | — | Universal auditing and soft deletion of columns |

### `sys_department` (15 columns)

`id`, `tenant_id`, `parent_id`, `ancestors VARCHAR(1000)` (comma separated ancestor IDs chain, for subtree matching), `code VARCHAR(64)`, `name VARCHAR(128)`, `remark VARCHAR(500)`, `leader_user_id BIGINT`, `sort INT`, `enabled BOOLEAN`, `created_at`, `created_by`, `updated_at`, `updated_by`, `deleted_at`. Enable RLS.

### `sys_position` (12 columns)

`id`, `tenant_id`, `code VARCHAR(64)`, `name VARCHAR(128)`, `sort INT`, `enabled BOOLEAN`, `remark VARCHAR(500)`, four audit columns, `deleted_at`. Enable RLS.

## 2. RBAC and menus

### `sys_role` (14 columns)

| Field | Type | Description |
| --- | --- | --- |
| `id` / `tenant_id` | `BIGSERIAL` / `BIGINT` | The primary key and the tenant to which it belongs (the role is an object within the tenant) |
| `code` / `name` | `VARCHAR(64)` / `VARCHAR(128)` | Role code and name |
| `data_scope` | `SMALLINT` | Data scope (all, this department and sub-departments, this department, only the person, custom departments) |
| `sort` / `enabled` / `is_system` | `INT` / `BOOLEAN` / `BOOLEAN` | Sorting, start and stop, built-in protection (built-in role restriction deletion/recoding) |
| `remark` | `VARCHAR(500)` | Remarks |
| Audit column + `deleted_at` | — | `created_at, created_by, updated_at, updated_by, deleted_at` |

### association table

| table name | Column | Description |
| --- | --- | --- |
| `sys_user_role` | `tenant_id`, `user_id`, `role_id`, `created_at`, `created_by` | User role association; there is composite tenant foreign key `fk_user_role_role_tenant` |
| `sys_user_position` | `tenant_id`, `user_id`, `position_id`, `created_at`, `created_by` | User position association; `fk_user_position_position_tenant` |
| `sys_role_department` | `tenant_id`, `role_id`, `department_id` | `data_scope` is the department collection when customizing departments; `fk_role_department_department_tenant` |
| `sys_role_menu` | `tenant_id`, `role_id`, `menu_id` | Role menu authorization (button permissions are also carried by the menu line of `type='button'`) |

### `sys_menu` (runtime final column)

`plugin.sql` adds `method` and `path` based on `001_system_init.sql`, and deletes the historical columns `is_sensitive`, `external_url`, `affix_tab`, `keep_alive`, `permission`, and `scope`. The final column when running is as follows:

| Field | Type | Description |
| --- | --- | --- |
| `id` | `BIGSERIAL` | primary key |
| `parent_id` | `BIGINT` | Parent menu ID, root node is `0` |
| `type` | `VARCHAR(16)` | Type: `directory` (directory), `page` (page menu), `button` (button/interface authority point) |
| `name` | `VARCHAR(128)` | display name |
| `code` | `VARCHAR(128)` | Unique code (plugin route `MenuCode` is associated with this column; button permission code corresponds to row `code`) |
| `route_path` | `VARCHAR(255)` | Front-end routing path, can include query (such as `/platform/config?tab=website`) |
| `component` | `VARCHAR(255)` | Front-end component identification (key corresponding to `page-map.tsx`, such as `/system/user/index`) |
| `redirect` | `VARCHAR(255)` | Directory redirect address |
| `icon` | `VARCHAR(128)` | Icon (such as `lucide:users`) |
| `sort` | `INT` | sort value |
| `enabled` | `BOOLEAN` | Whether to enable it (it will be inaccessible and will not participate in authorization after being disabled) |
| `visible` | `BOOLEAN` | Whether to display in the sidebar (`FALSE` can be accessed through direct URL or in-page Tab) |
| `plugin_id` | `VARCHAR(16)` | The ID of the plugin to which it belongs (the core built-in lines are mostly `'system'` or empty) |
| `method` / `path` | `VARCHAR(16)` / `VARCHAR(255)` | HTTP method and interface path used by the API permission line (legacy/interface binding fields) |
| `managed` | `BOOLEAN` | Whether it is hosted by the plugin (can be automatically cleaned when the plugin is uninstalled/menu synchronized) |
| `created_at` / `created_by` / `updated_at` / `updated_by` / `deleted_at` | — | Auditing and Soft-Deleting Columns |

`sys_menu` itself has no `tenant_id`: it defines the global menu and button dictionary. What a tenant can see is determined by "package menu boundary (`sys_plan_menu`) ∩ tenant role authorization (`sys_role_menu`)", and the menu granted on the tenant side cannot exceed the package boundary.

## 3. Platform operators and tenant members

### `sys_platform_operator`

Platform operator whitelist (created by `NewPluginRepositoryCreateSysPlatformOperator` of `plugin.sql`):

| Field | Type | Description |
| --- | --- | --- |
| `user_id` | `BIGINT` | Primary key, association `sys_user.id` |
| `granted_by` | `BIGINT` | Authorizer user ID (default 0) |
| `note` | `VARCHAR(255)` | Source remarks (such as `migrated from sys_user.is_super_admin`) |
| `created_at` | `TIMESTAMPTZ` | Grant time |

This table automatically migrates the existing `sys_user.is_super_admin = true` account and the old `sys_tenant_member.is_platform_operator` record during boot to ensure that the platform console permissions are not lost after the old library is upgraded.

### `sys_tenant` (11 columns)

`id`, `code VARCHAR(64)`, `name VARCHAR(128)`, `slug VARCHAR(64)` (for `{slug}.BaseDomain` subdomain identification), `enabled BOOLEAN`, `remark VARCHAR(500)`, `created_at`, `created_by`, `updated_at`, `updated_by`, `deleted_at`.

### `sys_tenant_member` (10 columns)

| Field | Description |
| --- | --- |
| `tenant_id` / `user_id` | Jointly identifies membership within a tenant (the same `user_id` can join multiple tenants) |
| `department_id` | The member's main department within this tenant (optional) |
| `is_tenant_admin` | Whether it is a tenant administrator (the highest authority within the tenant, not equivalent to platform super management) |
| `enabled` | Whether the member is enabled in this tenant (disabling only affects the current tenant) |
| `last_used_at` | The time of the last switch to this tenant |
| `created_at` / `created_by` / `updated_at` / `updated_by` | audit column |

### `sys_tenant_invite` (19 columns)

| Field | Type/Description |
| --- | --- |
| `id` / `tenant_id` | Primary key and target tenant |
| `email` / `invited_user_id` | Invited email address and associated user ID |
| `role_ids` / `position_ids` | `BIGINT[]` array, write roles/positions in batches when accepting invitations |
| `department_id` | target department |
| `is_tenant_admin` | Invite as tenant administrator |
| `token_hash` | Invitation token SHA-256 hash (clear text token only appears when creating/resending emails) |
| `status` | Invitation status (pending, accepted, revoked, expired, etc.) |
| `invited_by` / `accepted_by` / `expires_at` / `accepted_at` / `revoked_at` | Inviters, recipients and key time points |
| `created_at` / `created_by` / `updated_at` / `updated_by` | audit column |

When the invitation expires, the background task/scan logic will set the expired unprocessed record as expired; when accepting the invitation, `sys_tenant_member`, `sys_user_role`, and position association will be written in the transaction and the status will be advanced to accepted.

## 4. Domain name and proxy audit

- **`sys_tenant_domain` (9 columns)**: `id`, `tenant_id`, `host`, `verified_at`, `is_primary`, `created_at`, `created_by`, `updated_at`, `updated_by`. `Host` resolution only recognizes domain names of `verified_at IS NOT NULL`; domain names in `localhost`, pure IP and `TenantHost.PlatformHosts` are always processed as platform Host.
- **`sys_tenant_impersonation` (column 10)**: `id`, `tenant_id`, `actor_user_id` (platform supermanagement that initiated the substitution), `target_user_id` (target member), `reason`, `started_at`, `expires_at`, `ended_at`, `created_at`, `created_by`. This table is written when the platform super-manager assigns the tenant, and `ended_at` is reset after the assignment is revoked or expires.

## 5. Packages and Subscriptions

| table name | core column | Description |
| --- | --- | --- |
| `sys_plan` | `id, code, name, remark, enabled, sort, version` + audit column | Package definition, `version` increments each time it is modified |
| `sys_plan_version` | `id, plan_id, version, snapshot JSONB, created_by, created_at` | Package historical version snapshot |
| `sys_plan_entitlement` | `id, plan_id, entitlement_key, entitlement_value` + audit column | Function/Quota rights key value (such as upper limit of user number, function switch) |
| `sys_plan_menu` | `plan_id, menu_id, created_at, created_by` | The set of menu IDs that can be used by the package (controls the upper limit of tenant menus) |
| `sys_tenant_subscription` | `id, tenant_id, plan_id, status, started_at, ended_at, trial_ends_at, grace_ends_at, plan_version_id, plan_snapshot JSONB` + audit column | Tenant subscription instance, `plan_snapshot` at the time of subscription is saved redundantly, subsequent modifications to the package will not affect the existing subscription explanation |
| `sys_tenant_quota` | `tenant_id, quota_key, limit_value, used_value, updated_at, updated_by` | Long-term quota (such as the number of seats `seats`); the guide statement will correct `seats`’s `used_value` to the actual number of members |
| `sys_usage_counter` | `tenant_id, quota_key, period_key, used_value, updated_at, updated_by` | Counted by billing period/natural cycle (such as monthly SMS volume) |

## 6. Session association when switching tenants

After logging in, calling `POST /api/auth/switch-tenant` to switch tenants will re-issue the token with `tenant_id` based on the current user's valid membership in `sys_tenant_member`; `sys_refresh_token` records both `tenant_id` and `family_id` (token family). When the refresh token is replayed or logged out, the entire refresh token string will be revoked by family.

For the multi-tenant isolation principle related to the table structure, see [Multi-tenant and SaaS architecture](/architecture/multi-tenant), and for RBAC authentication details, see [RBAC and data permissions](/architecture/rbac-datascope).
