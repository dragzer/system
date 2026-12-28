# Operation and maintenance audit and session

The operation and maintenance audit module provides administrators with observability views of "who logged into the system", "who changed what data at what time", "who is currently online" and "how the scheduled tasks are running".

The menu is concentrated in the top-level directory on the left **Operation and Maintenance Audit** (`code = operations`, `route_path = /operations`, default redirection `/operations/online-users`); scheduled tasks are placed under **Platform Management** (`/platform/jobs`) due to the "Platform Level Scheduling" attribute.

## 1. Online session management (kick offline)

- **Menu**: Operation and maintenance audit → Online user (code `system_online`, `route_path = /operations/online-users`, component `/system/security/online-user`)
- **Data source**: Aggregation of refresh sessions that have not expired/revoked in the `sys_refresh_token` table (not a direct memory connection, because the back-end Access Token is a stateless JWT, and renewal and revocation are driven by the Refresh session).

### 1.1 Aggregation display and batch operation

`GET /api/system/sessions` **Returns one row** by account aggregation** (the default view is "who is online"). When passing in the `?userId=` query parameters, you can view **each token/session details** under the specified account name (device, IP, login time, latest active time, etc.).

| Operation | method | path | Permission code | Mount menu | Description |
| --- | --- | --- | --- | --- | --- |
| Online session list | GET | `/api/system/sessions` | `system:session:manage` | `system_online` | Aggregate by account; return the user token list with `?userId=` |
| Undo sessions in batches | POST | `/api/system/sessions/revoke-batch` | `system:session:revoke-batch` | `system_online` | Request body transfer session ID list; audit action `batch_delete` |
| Revoke a single session | POST | `/api/system/sessions/:id/revoke` | `system:session:revoke` | `system_online` | Button name "Cancel session", action `force_logout` |
| Force users to log off | POST | `/api/system/sessions/by-user/:id/revoke` | `system:session:revoke-user` | `system_online` | Button name "Force user offline", cancel all sessions of the user, action `force_logout` |

### 1.2 Why does being kicked offline take effect immediately?

Session revocation not only invalidates the `sys_refresh_token` row in the database (so that the other party can no longer renew it through `/api/auth/refresh`), but also combines with the `token_version` (token version number) mechanism to cause the user's existing Access Token to fail the verification on the next request. The backend `authentication` middleware** checks the database to check `user.Enabled` and `token_version`** for every request, so kicking/banning does not require waiting for the Access Token to expire naturally.

Self-protection: The session interface has self-guarding verification for scenarios such as "kicking one's current only session causing a background exception" (see `session_self_guard_test.go`).

## 2. Login log

- **Menu**: Operation and maintenance audit → Login log (code `system_login_log`, `route_path = /operations/login-logs`, component `/system/log/login`)
- **Interface**: `GET /api/system/logs/login`, permission code `system:login-log:query`
- **Datasheet**: `sys_login_log` (with `tenant_id` and RLS)

Record fields (`sys_login_log` table structure):

| Field | Description |
| --- | --- |
| `user_id` / `username` | User ID (may be empty if login fails) and submitted login name |
| `login_method` | Login method, default `password`, OAuth login record corresponding method |
| `success` / `failure_reason` | Whether it was successful and the reason for failure |
| `ip` / `location` | Client IP and geographical location (`internal/ipgeo` analysis) |
| `user_agent` / `device_type` / `os` / `browser` | User-Agent original text and parsed device, operating system, and browser information |
| `is_suspicious` | Whether it is a suspicious login mark (combined with rules such as failure frequency) |
| `tenant_id` / `created_at` | Tenant context and time when login occurs |

Boundary of responsibilities: All logins (password login + OAuth login success or failure) are recorded in the login log; binding/unbinding operations of social accounts are recorded in independent binding logs (`sys_social_bind_log`, interface `GET /api/system/logs/oauth`, permission code `system:oauth-audit:query`).

## 3. Operation log

- **Menu**: Operation and maintenance audit → Operation log (code `system_operation_log`, `route_path = /operations/operation-logs`, component `/system/log/operation`)
- **Data Sheet**: `sys_operation_log`

### 3.1 Interface list

| interface | method | path | Permission code |
| --- | --- | --- | --- |
| Operation log paging query | GET | `/api/system/logs/operation` | `system:operation-log:query` |
| Filter drop-down options (modules, action dictionary) | GET | `/api/system/logs/operation/options` | `system:operation-log:options` |

### 3.2 Fields and audit catalog (`sys_audit_catalog`)

`sys_operation_log` Main columns: `user_id`, `username`, `module`, `action`, `permission`, `method`, `path`, `target_type`, `target_id`, QZTK 10QZ, `request_id`, `ip`, `user_agent`, `success`, `status_code`, `duration_ms`, `before_json`, `after_json` (before and after snapshots JSONB), `error_code`.

The `module` and `action` drop-down options are not hard-coded in the frontend, but come from the database table **`sys_audit_catalog`**:

- `kind` in the table is `'module'` or `'action'`, and `code` and its Chinese and English names are stored (such as modules `auth.session` login session, `system.user` user management, `platform.tenant` tenant management; actions `create` new, `update` modified, `grant` grant permissions, `impersonate` Simulated login, etc.).
- The plugin declares its own audit dictionary through `Meta.AuditModules` and `Meta.AuditActions` (for example, `member` declares the `member.user`, `member.account`, `member.level` modules and `adjust` actions), and `SyncAuditCatalog` is synchronized into the table when starting.
- There are CHECK constraints on the `sys_operation_log` table to ensure that the written module/action exists in the directory. Therefore, **the write operation route declares that `AuditModule`/`AuditAction` that are not in the directory will report an error in the `kernel.Build` stage, and the startup will directly fail** - blocking the dirty data in the compilation and assembly period.

### 3.3 Which requests will write operation logs

- Default rules: Routes that are not `Public` and whose methods are not `GET`/`HEAD`/`OPTIONS` **default audit**; `Public: true` routes (such as login, logout, OAuth callbacks) can also record session audit logs by explicitly setting `AuditModule`.
- Explicitly skip: route declaration `Audit: boolPtr(false)` (for example, the high-frequency buried interface `POST /api/analytics/page-view` does not write operation logs).
- Audit field derivation: `AuditModule` takes the first two segments of the permission code when not specified (such as `system:user:create` → `system.user`); `AuditAction` takes the last segment of the permission code (`create`/`update`) when not specified. Special actions can be overridden with `AuditAction` on the route (such as renaming files specifying `AuditAction: "update"`, unbinding social specifying `"unbind_oauth"`).
- Transaction consistency: The operation log is written based on the real submission result after the business transaction is completed (`AuditFinalizer` + `statusWriter` tracking). There will be no false accounts where the business is rolled back but the operation log is written "successfully", and there will be no business transaction pollution due to audit writing to the database. See [Request processing chain and transactions](/architecture/request-pipeline) for details.

## 4. Scheduled tasks and execution logs

The scheduled task page is placed under platform management (`Platform: true`). For the complete task mechanism, Cron syntax and 7 built-in cleanup processors, see [Complete solution to scheduled tasks](/backend/jobs).

### 4.1 Page location

- **Scheduled tasks**: Platform management → Scheduled tasks (code `system_job`, `route_path = /platform/jobs`, component `/system/job/index`).
- **Execution log**:
  - There is a hidden menu row `system_job_log` (`/platform/job-logs`, `visible = FALSE`) in the menu table.
  - In addition, the frontend also registers the fixed route `/operations/job-logs`, which is mapped to the same component `/system/job/log/index` (historical path), and it checks the permission code `system:job-log:query` (also compatible with the old permission codes `system:job:logs`, `system:job:manage`).

### 4.2 Interface list

| Operation | method | path | Permission code (both include `Platform`) | Description |
| --- | --- | --- | --- | --- |
| task list | GET | `/api/system/jobs` | `system:job:manage` |  |
| Running status overview | GET | `/api/system/jobs/status` | `system:job:runtime` | View scheduler, queue backlog, and running status |
| Create new task | POST | `/api/system/jobs` | `system:job:create` |  |
| Modify task | PUT | `/api/system/jobs/:id` | `system:job:update` | Support start and stop, Cron modification |
| Delete task | DELETE | `/api/system/jobs/:id` | `system:job:delete` |  |
| Execute once immediately | POST | `/api/system/jobs/:id/run` | `system:job:run` | Manually trigger enqueue, actually executed in `jobs-runner` |
| Task execution log | GET | `/api/system/jobs/:id/logs` | `system:job-log:query` | Hang under `system_job_log`; you can also check the global task log |

## 5. Log retention and cleaning

Operation logs, login logs and token tables are automatically cleaned by scheduled tasks to avoid unlimited expansion (see [Complete solution to scheduled tasks](/backend/jobs) for details):

| task processor | seed retention period | Cleanup scope |
| --- | --- | --- |
| `cleanup.refresh_tokens` | `retentionDays: 7` | Expired/invalid Refresh Token records |
| `cleanup.audit_logs` | `retentionDays: 180` | Login logs and operation logs that have exceeded the retention period |

Seed tasks are enabled by default or configured on demand. The retention days (task parameter JSON) and Cron cycle can be adjusted in "Platform Management → Scheduled Tasks".
