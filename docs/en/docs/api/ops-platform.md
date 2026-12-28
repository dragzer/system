# Operation and maintenance and platform interface

This article covers probes and indicators, online sessions, audit logs, scheduled tasks, plugin management, workbench statistics and platform tenant/package operation interfaces.

## 1. Health check and Prometheus indicators (public)

| method | path | Description |
| --- | --- | --- |
| GET | `/api/health` | Liveness probe (liveness): `{"code":0,"data":{"status":"ok"}}` is returned when the process is alive, and external dependencies are not checked. |
| GET | `/api/ready` | Readiness probe (readiness): additional Ping PostgreSQL (`ctx.DB`) and Redis (`ctx.Cache`, if not nil); any failure returns **HTTP 503 + business code `50300`**; success returns `{"status":"ready"}` |
| GET | `/api/metrics` | Prometheus text format indicator; **Only provided when `Metrics.Enabled: true` is configured, otherwise 404 will be returned** |

For a detailed list of indicators and alarm suggestions, see [Monitoring alarms and online security](/deploy/monitor).

## 2. Online session management

The `MenuCode` of the session management interface are all `system_online` (no `Platform: true`, subject to permission code and data range constraints):

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/sessions` | `system:session:manage` | Online session/refresh token family list (device, IP, last use time, expiration time) |
| POST | `/api/system/sessions/revoke-batch` | `system:session:revoke-batch` | Kick out specified session ID sets in batches |
| POST | `/api/system/sessions/by-user/:id/revoke` | `system:session:revoke-user` | Kick out all online sessions of the specified user |
| POST | `/api/system/sessions/:id/revoke` | `system:session:revoke` | Kick out a single session (tags correspond to `sys_refresh_token.revoked_at` and `revoke_reason`) |

## 3. Audit log query

| method | path | Permission code | MenuCode | Description |
| --- | --- | --- | --- | --- |
| GET | `/api/system/logs/login` | `system:login-log:query` | — | Login log (filtered by IP, location, device type, OS, browser, suspicious tags, failure reasons, etc.) |
| GET | `/api/system/logs/operation` | `system:operation-log:query` | — | Operation log paging list (filtered by module, action, operator, time range, success or failure) |
| GET | `/api/system/logs/operation/options` | `system:operation-log:options` | — | Operation log filter item drop-down data (Chinese and English labels from the `module` and `action` directories in `sys_audit_catalog`) |
| GET | `/api/system/logs/oauth` | `system:oauth-audit:query` | `system_oauth_audit` | Social binding/unbinding/social login audit log (data source `sys_social_bind_log`) |

:::caution New database startup with `system_oauth_audit` menu line
The current version `routes.go` declares `MenuCode: "system_oauth_audit"` for `GET /api/system/logs/oauth`, but the SQL seed does not insert the page menu row for that `code`. When the new library is started, `syncPermissionMenus` will report an error: `permission "system:oauth-audit:query" of built-in plugin "system" has no owning menu` because the built-in route cannot find the home menu. For repair SQL and instructions, see [FAQ: Startup and Database](/faq/startup).
:::

## 4. Scheduled tasks and execution logs

All with `Platform: true` (platform-level tasks, not isolated by ordinary tenants):

| method | path | Permission code | MenuCode | Description |
| --- | --- | --- | --- | --- |
| GET | `/api/system/jobs` | `system:job:manage` | — | Scheduled task list (`sys_scheduled_job`) |
| GET | `/api/system/jobs/status` | `system:job:runtime` | — | Scheduler running status (queue, leader status and other runtime information) |
| POST | `/api/system/jobs` | `system:job:create` | — | Create a new task (`handler` must be in the 7 `AllowedHandlers` whitelist, Cron is five-stage) |
| PUT | `/api/system/jobs/:id` | `system:job:update` | — | Modify Cron, payload, timeout/retry or start and stop |
| DELETE | `/api/system/jobs/:id` | `system:job:delete` | — | Soft delete task |
| POST | `/api/system/jobs/:id/run` | `system:job:run` | — | Immediately manually trigger a task to join the queue (`trigger_type` is recorded as manual trigger) |
| GET | `/api/system/jobs/:id/logs` | `system:job-log:query` | `system_job_log` | Specify task execution log paging (`/platform/job-logs` page reading) |

## 5. Plugin management

All with `Platform: true`, `MenuCode` associated with `system_plugin` ("Plugin Management" menu, path `/platform/plugins`):

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/plugins` | `system:plugin:query` | Plugin list: Returns `Meta` summary, current `enabled` status, `isBuiltin`, `lastError`, version and **number of migrations to be executed**, etc. |
| PUT | `/api/system/plugins/:id/enabled` | `system:plugin:manage` | Enable or disable plugins (enable time-to-run migration, synchronize menus and buttons, register routing guards, and finally start the `Start` life cycle) |
| POST | `/api/system/plugins/:id/install` | `system:plugin:install` | Install/register plugins (for initial registration or reinstallation of plugins whose source code has been compiled and assembled) |
| DELETE | `/api/system/plugins/:id` | `system:plugin:uninstall` | Uninstall the plugin (`NoUninstall: true`’s plugin such as `member` refuses to be uninstalled; clean up the hosting menu and permissions) |

When the activation fails, the error message will be written to `sys_plugin.last_error`, and the specific failure reason can be seen through the response `message` (such as migration failure, dependent plugins not enabled, permission code not belonging to the menu, etc.).

## 6. Workbench and access points

| method | path | Permissions/Audit | Description |
| --- | --- | --- | --- |
| GET | `/api/dashboard` | **Just log in** | Workbench summary data (card and chart data such as number of users/members, announcements, PV/UV trends, etc.) |
| POST | `/api/analytics/page-view` | **Just log in**, explicit `Audit: false` | The SPA page enters the hidden point and writes `sys_page_view`; it is called frequently and the operation audit log is deliberately closed. |

## 7. Platform tenants, packages and domain name operations

All platform operation interfaces are `Platform: true` and `MenuCode` bound to `platform_tenants` (tenant management) or `platform_plans` (package management):

### 7.1 Tenant management (MenuCode `platform_tenants`)

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/platform/tenants` | `platform:tenant:query` | Paging/searching tenant list (including summary of subscription status, number of members, etc.) |
| POST | `/api/platform/tenants` | `platform:tenant:create` | Open new tenants on the platform side (assign packages, create initial members/administrators) |
| PUT | `/api/platform/tenants/:id` | `platform:tenant:info` | Modify basic information such as tenant name, remarks, etc. |
| PUT | `/api/platform/tenants/:id/enabled` | `platform:tenant:update` | Enable/deactivate an entire tenant (tenant members cannot access as that tenant after deactivation) |
| PUT | `/api/platform/tenants/:id/slug` | `platform:tenant:slug` | Modify the tenant subdomain prefix `slug` |
| PUT | `/api/platform/tenants/:id/subscription` | `platform:tenant:subscription` | Adjust tenant package subscription (package, trial/expiration time, status, etc.) and write a subscription snapshot |
| POST | `/api/platform/tenants/:id/impersonate` | `platform:tenant:manage` | Log in as a designated tenant member (write `sys_tenant_impersonation` audit record, there is `expires_at`) |
| POST | `/api/platform/impersonations/:id/revoke` | `platform:tenant:revoke-impersonation` | End an assignment session early |
| GET | `/api/platform/tenants/:id/domains` | `platform:tenant:domains` | Tenant custom domain name list |
| POST | `/api/platform/tenants/:id/domains` | `platform:tenant:add-domain` | Add custom domain name |
| POST | `/api/platform/tenants/:id/domains/:domainId/verify` | `platform:tenant:verify-domain` | Verify domain name ownership/DNS resolution and write `verified_at` |
| DELETE | `/api/platform/tenants/:id/domains/:domainId` | `platform:tenant:remove-domain` | Delete custom domain name |

### 7.2 Package management (MenuCode `platform_plans`)

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/platform/plans` | `platform:plan:query` | Package list (supports `keyword` search, with menu boundaries and benefit summary) |
| POST | `/api/platform/plans` | `platform:plan:create` | Create a new package (coding, name, menu collection, equity key value) |
| PUT | `/api/platform/plans/:id` | `platform:plan:update` | Modify the package and increment `version`, generate `sys_plan_version` snapshot |
| PUT | `/api/platform/plans/:id/enabled` | `platform:plan:status` | Enable/deactivate plans (deactivation usually does not affect the inventory snapshot of subscribed tenants, but is no longer available for new subscriptions) |
| GET | `/api/platform/plans/:id/versions` | `platform:plan:query` | Query the package historical version snapshot list |

For how the tenant plan restricts the role grant menu, see [Tenant and package operations](/features/tenant-plan).
