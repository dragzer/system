# Overview of functional modules

The functionality of dragz consists of two parts: **core base (`system` plugin)** and **optional business plugins (`notice`, `member`, etc.)**. The core base provides organizational permissions, multi-tenant operations, system configuration, operation and maintenance auditing and scheduled tasks; business plugins are assembled into binaries by edition by `dragzer/build`, and routing and menus will be opened only after they are enabled in "Plugin Management".

## 1. Module panorama

| Group | Function | Description | Detailed documentation |
| --- | --- | --- | --- |
| Organization and Permissions | User management | Platform-level global account (`sys_user`) addition, deletion, modification, start and stop, password reset, forced offline, social unbundling | [User management](/features/user) |
| Organization and Permissions | role management | Intra-tenant roles, menu/button authorization tree, five data permissions, built-in role protection | [role management](/features/role) |
| Organization and Permissions | Menu management | Catalog/page/button resource maintenance, `enabled` and `visible` double switches, routing synchronization hosting tags | [Menu management](/features/menu) |
| Organization and Permissions | Departments and positions | Department tree (person in charge, start and stop), position dictionary maintenance, user multi-position association | [Departments and positions](/features/org) |
| Organization and Permissions | Members and invitations | Tenant member seats, invitation link/email invitation, public preview and login-free registration acceptance | [Members and invitations](/features/member-invite) |
| Multi-tenant operation | Tenants and packages | Tenant activation/start/stop/subscription change, package version snapshot, quota rights, custom domain name, simulated login | [Tenant and package operations](/features/tenant-plan) |
| System capabilities | Dictionary management | Dictionary type and dictionary items, display style (drop-down/radio selection/multi-selection, etc.), color label | [Dictionary management](/features/dictionary) |
| System capabilities | Configuration center | Four configuration tabs: global parameters, tenant coverage parameters, email/storage/sms/social | [Configuration center](/features/config) |
| System capabilities | Announcements and news | Announcement release/scheduled release/withdrawal, audience targeting, in-site notification box, WebSocket real-time push | [Announcements and news](/features/notice) |
| System capabilities | Files and Storage | Local upload/URL pull upload, reference counting, quota control, Local and S3 storage backend | [Files and Storage](/features/file-storage) |
| System capabilities | Email management | SMTP account pool (only default, no default allowed), built-in template override, sending log | [Email management](/features/mail) |
| System capabilities | SMS management | Alibaba Cloud/Tencent Cloud/custom gateway, scenario template coverage, connectivity test | [SMS management](/features/sms) |
| System capabilities | Social login and binding | 8 OAuth/OIDC vendors, PKCE protection, one-click login/account binding/unbinding, binding logs | [Social login and binding](/features/social-login) |
| Business plugin | Member Center | Platform member account, tenant membership relationship, level system, points/growth value and turnover, mall order linkage | [Member Center](/features/member) |
| Operation and maintenance audit | Online sessions and logs | Online sessions are kicked offline, login logs, operation logs (before and after snapshots), scheduled tasks and execution logs | [Operation and maintenance audit and session](/features/audit) |

## 2. Three main design lines that run through the overall situation

### 2.1 Boundaries between platform super management and tenant administrators

There is no separate "Platform Operator" table in the code (the history table `sys_platform_operator` has been deleted in the boot SQL). **The only criterion for platform identity is `sys_user.is_super_admin = true` and the account is enabled**. The backend `requirePlatform` middleware checks this flag and enables RLS bypass (`app.rls_bypass`).

Therefore, menus and interfaces are naturally divided into two categories:

- **Platform exclusive (`Platform: true`)**: global users, menu maintenance, dictionary maintenance, system configuration, storage/mail/SMS/social configuration, scheduled tasks, plugin center, tenant and package management, platform membership account. Most of the corresponding menus are hung under the `platform` (Platform Management) subtree, and **it is prohibited to join the tenant package**.
- **Intra-tenant functions**: departments, positions, roles, tenant users (members), member invitations, tenant settings, file management, notifications and announcements, member lists/levels. These interfaces isolate data by the current request's `tenant_id` and are bounded by the meal menu boundaries via `sys_plan_menu`.

### 2.2 Menu visibility and interface permissions are two sets of switches

| concept | storage location | function | Front-end performance |
| --- | --- | --- | --- |
| `enabled` (start and stop) | `sys_menu.enabled` | Are menu resources valid? | After deactivation, the dynamic routing tree will not be entered and the access path will fall into 404/403. |
| `visible` (shown and hidden) | `sys_menu.visible` | Whether to display in the sidebar | `visible=false` can still hold button permissions and can still be accessed via direct URL or fixed entrance |
| Permission code (button) | `code` of row `type='button'` in `sys_menu` | Casbin authentication object (obj) | The front-end button uses `accessCodes` to determine whether to show or disable |

For example, "Execution Log" `system_job_log` defaults to `visible = FALSE`, but the administrator can jump from the "Scheduled Tasks" page or open it through the fixed route `/operations/job-logs`; the 7 "Configuration Management" tab submenus are also all `visible = FALSE`, which are specifically used to mount their respective configuration permission buttons.

### 2.3 Disabled-first interaction

The system does not provide silent failure for functions with "not configured preconditions", but disables them in advance and explains the reasons. Typical example:

- The default SMTP account is not configured: Change the email address to send verification codes, email invitations, and email template test buttons are disabled before clicking, because the frontend will call the `GET /api/system/mail-status` and `GET /api/system/sms-status` pre-check availability that can be accessed after logging in.
- The plugin is not enabled: plugin widgets such as the top notification bell are filtered by `usePluginsStore` according to the enabled list returned by `GET /api/auth/plugins`, and the plugin UI is not rendered.

## 3. Quick check of factory default status

After the new database is started for the first time:

1. Default tenant: `id = 1, code = 'default', slug = 'default'`.
2. Default package: `free` (free version, `id = 1`, `quota.seats = 100`).
3. Default super management: `admin` / `Dragz123` (`must_change_password = true`, forced password change after first login).
4. Plugin status: `system` is enabled and cannot be turned off; `notice` and `member` **not enabled by default** (`sys_plugin.enabled = false`), need to be manually enabled in `/platform/plugins`.
5. Open registration: `POST /api/auth/register`'s processor is **hard-coded closed** self-registration (`signup-status` returns closed status), when a new tenant is needed, it is created by the supermanager in the platform management or registered by invitation. See [Tenant and package operations](/features/tenant-plan) for details.
