# Function list and menu map

This article lists all the built-in functional modules of dragz, the corresponding menu coding (`sys_menu.code`), front-end routing and component mapping, so that you can compare them during "menu management", role authorization and code retrieval.

## 1. Function module matrix

| business domain | Main functions | core data table | Provider |
| --- | --- | --- | --- |
| workbench | Core indicator cards, trends and statistics, page PV/UV buried points (`POST /api/analytics/page-view`) | `sys_page_view` etc. | system core |
| Platform users | Global account addition, deletion, modification, check, start and stop, password reset, forced offline, social unbinding, and view of tenants | `sys_user` | system core (platform super management) |
| Roles and permissions | Role CRUD, menu/button authorization tree, five data permissions, built-in role protection | `sys_role`, `sys_role_menu`, `sys_role_department` | system core |
| Menu resources | Directory/page/button maintenance, visibility (`visible`) and start/stop (`enabled`), icons, external links | `sys_menu` | system core |
| Departments and positions | Department tree (parent same tenant verification, person in charge), position CRUD and user many-to-many association | `sys_department`, `sys_position`, `sys_user_position` | system core |
| Tenant member | Member list, role/department adjustment, member removal, seat quota occupation | `sys_tenant_member` | system core |
| Member invitation | Initiate invitation (email sending guard), generate invitation link, query candidate members, revoke invitation, public preview and registration acceptance | `sys_tenant_invite` | system core |
| Tenant operations | Tenant CRUD, subscription package changes, status start and stop, simulated login, invitation of initial administrator | `sys_tenant`, `sys_tenant_subscription` | system core (platform super management) |
| Package management | Package CRUD, version increment and snapshot (`sys_plan_version`), package menu boundaries, quota rights | `sys_plan`, `sys_plan_menu`, `sys_plan_entitlement` | system core (platform super management) |
| Domain name and entrance | Tenant `slug` subdomain name, custom domain name binding/verification/set as primary domain name, Host → tenant resolution | `sys_tenant_domain`, `TenantHost` configuration | system core |
| Dictionary management | Dictionary type and dictionary item CRUD, display type, color and sorting, value obtained by code after logging in | `sys_dict_type`, `sys_dict_item` | system core |
| Configuration center | Parameter configuration, tenant coverage parameters, email/storage/SMS/social configuration, parameter change log | `sys_config`, `sys_tenant_config`, `sys_config_log`, etc. | system core |
| Notices and Announcements | Announcement CRUD, publish/scheduled publish/withdraw (can configure the withdrawal time limit), audience selection, my announcement | `sys_notice`, `sys_notice_read` | `notice` plugin (disabled by default) |
| Site news | Top bell, message center (my notification), all read/single read, test push, WebSocket real-time arrival | `sys_notification` | `notice` Plugin + Core WS Hub |
| Files and Storage | File upload (form/URL pull), rename, download, delete, file reference binding, public content reading, quota deduction | `sys_file`, `sys_file_reference` | system core |
| Mail center | SMTP account configuration (only default, allow 0 default), email template coverage/preview/test, email sending log | `sys_mail_config`, `sys_mail_template*`, `sys_mail_log` | system core |
| SMS center | Alibaba Cloud/Tencent Cloud/custom gateway, default mutual exclusion (0 default allowed), scenario template coverage/preview/test | `sys_sms_config`, `sys_sms_template*` | system core |
| social login | 8 manufacturers adaptation, account type isolation, single activation of each type, OAuth login/binding/unbinding, connectivity test | `sys_social_provider`, `sys_social_user`, `sys_social_bind_log` | system core |
| Member Center | Platform membership (global account), tenant membership, membership level, default level, points/growth value adjustment and flow, order event monitoring | `member_user`, `member_tenant_member`, `member_level`, `member_ledger` | `member` plugin (disabled by default) |
| online session | Aggregate sessions by account, view user tokens, revoke single/batch/per user, and kick offline with immediate effect | `sys_refresh_token` | system core |
| Log audit | Login log, operation log (module/action filtering, before and after snapshots), social binding log | `sys_login_log`, `sys_operation_log`, `sys_social_bind_log` | system core |
| scheduled tasks | Task CRUD, start and stop, cron preview, manual execution, running status and queue backlog, execution log | `sys_scheduled_job`, `sys_scheduled_job_log` | system core + `jobs-runner` |
| Plugin Center | View compile-time plugins, number of pending migrations, installation, activation/deactivation, and uninstallation (only non-built-in and uninstallation allowed) | `sys_plugin`, `sys_plugin_migration` | system core + `plugincenter` |
| Personal Center | Basic information, avatar cropping and uploading, changing password, changing email/mobile phone number (verification code), social binding, preference settings | `sys_user`, `sys_social_user` | system core (just log in) |

## 2. Sidebar menu map

The following menus are from the baseline migration `migrations/001_system_init.sql`, bootstrap SQL `internal/store/sql/plugin.sql`, and plugin `Meta.Menus` declarations. Administrators can rename, adjust sorting, or modify the parent, so the following table is the default structure of a new database after running the startup process.

:::warning The baseline menu will be significantly rearranged by guided SQL
The early menu position in `001_system_init.sql` is not the final sidebar structure. `plugin.sql` at startup will perform the following convergence (subject to the source code):

- `settings` The directory was renamed **Tenant Center** (not "System Management").
- The `organization` (organization permissions) directory was **soft deleted** and its submenus were moved away.
- `system_menu` (menu management), `system_dict` (dictionary management), `system_config` (configuration management), `system_plugin` (plugin management), `system_user` (user management), `system_job` (scheduled tasks) are all migrated to **`platform` (platform management)** and removed from the tenant package (`sys_plan_menu`) and the authorization of the non-supervisory role (`sys_role_menu`).
- History menus `messages`, `files`, `file_assets`, `tools`, `security`, `ops`, `my_messages`, `system_file_recycle`, `system_storage`, `system_token`, `system_error_log`, `system_webhook` will be deleted by boot SQL.
:::

### Top-level and first-level directories

| menu | Type | code | route_path | Attribution/Remarks |
| --- | --- | --- | --- | --- |
| workbench | page | `dashboard` | `/analytics` | top menu |
| Tenant Center | directory | `settings` | `/settings` | Renamed from "System Management", for tenant administrators |
| Operation and maintenance audit | directory | `operations` | `/operations` | Default redirect to `/operations/online-users` |
| Platform management | directory | `platform` | `/platform` | Super management exclusive subtree, redirected to `/platform/tenants` by default; entry into the package is prohibited |

### Page menu details (final default ownership)

| Menu name | code | route_path | front-end component | final parent/remarks |
| --- | --- | --- | --- | --- |
| workbench | `dashboard` | `/analytics` | `/dashboard/analytics/index` | Top |
| User management | `system_user` | `/platform/users` | `/system/user/index` | Platform management (global account) |
| Menu management | `system_menu` | `/platform/menus` | `/system/menu/index` | Platform management |
| Dictionary management | `system_dict` | `/platform/dictionaries` | `/system/dict/index` | Platform management |
| Configuration management | `system_config` | `/platform/config` | `/system/config/index` | Platform management |
| Plugin management | `system_plugin` | `/platform/plugins` | `/system/plugin/index` | Platform management, sort=78 |
| Tenant management | `platform_tenants` | `/platform/tenants` | `/platform/tenants/index` | Platform management |
| Package management | `platform_plans` | `/platform/plans` | `/platform/plans/index` | Platform management |
| scheduled tasks | `system_job` | `/platform/jobs` | `/system/job/index` | Platform management, sort=79 |
| execution log | `system_job_log` | `/platform/job-logs` | `/system/job/log/index` | Platform management, `visible=FALSE` (not displayed in the sidebar by default) |
| Department management | `system_department` | `/settings/departments` | `/system/department/index` | Tenant Center (settings) |
| Position management | `system_position` | `/settings/positions` | `/system/position/index` | Tenant Center (settings) |
| role management | `system_role` | `/settings/roles` | `/system/role/index` | Tenant Center (settings) |
| Tenant user | `system_member` | `/settings/members` | `/system/member/index` | Tenant center (settings), established by bootstrap SQL |
| Tenant settings | `system_tenant_config` | `/settings/tenant-config` | `/system/tenant-config/index` | Tenant center (settings), only showing `tenant_overridable` or plugin contributions |
| File management | `system_file` | `/settings/files` | `/system/file/index` | Tenant Center (settings) |
| Notices and Announcements | `system_notice` | `/settings/notices` | `/system/notice/index` | Tenant center (settings), declared by the `notice` plugin; the menu is hidden/removed when the plugin is not enabled |
| Invitation record | `system_invite` | `/operations/invites` | `/system/invite/index` | Operations audit |
| Mail log | `system_mail_log` | `/operations/mail-logs` | `/system/mail-log/index` | Operations audit |
| Online users | `system_online` | `/operations/online-users` | `/system/security/online-user` | Operations audit |
| Login log | `system_login_log` | `/operations/login-logs` | `/system/log/login` | Operations audit |
| Operation log | `system_operation_log` | `/operations/operation-logs` | `/system/log/operation` | Operations audit |

:::note About the binding log page (`system_oauth_audit`)
Front-end `page-map.tsx` has registered component `/system/log/oauth` (`OAuthAuditPage`), and interface `GET /api/system/logs/oauth` (authority `system:oauth-audit:query`) also declares `MenuCode: "system_oauth_audit"` and `MenuName: "Query binding log"`, but currently neither `001_system_init.sql` nor `plugin.sql` has inserted the page menu line of `code = 'system_oauth_audit'`**. Since the core plugin routing cannot find the parent menu, it will cause a startup error. A new database needs to manually add the menu (or adjust the code). For specific SQL, see [Startup and database issues](/faq/startup).
:::

### 7 tab submenus for configuration management

The "Configuration Management" page (`/system/config/index`) supports locating sub-tags through `?tab=`. The system will create the following 7 submenu nodes (`type = 'page'`, **`visible` of the 7 nodes are all `FALSE`**, that is, they will not be displayed in the sidebar, and are specifically used to undertake the button permission grouping of the corresponding tab page):

| submenu | code | route_path |
| --- | --- | --- |
| Website configuration | `system_config_website` | `/platform/config?tab=website` |
| Email configuration | `system_config_mail` | `/platform/config?tab=mail` |
| Email template | `system_config_mail_template` | `/platform/config?tab=mail-template` |
| Storage configuration | `system_config_storage` | `/platform/config?tab=storage` |
| SMS configuration | `system_config_sms` | `/platform/config?tab=sms` |
| SMS template | `system_config_sms_template` | `/platform/config?tab=sms-template` |
| social configuration | `system_config_oauth` | `/platform/config?tab=oauth` |

:::note Why can the submenu route with `/platform/config` be accessed?
The menu's `route_path` and interface permissions are two sets of mechanisms: the menu path determines the front-end browser address and selected state; when accessing data, the front-end calls `/api/system/configs` and other interfaces, and the interface itself has `Platform: true` and permission code guards. See [Menu management](/features/menu) for details.
:::

### Menu declared by the plugin

| plugin | code | Type | route_path | component | parent |
| --- | --- | --- | --- | --- | --- |
| notice | `system_notice` | page | `/settings/notices` | `/system/notice/index` | `settings` |
| member | `member` | directory | `/settings/member` | None | `settings` |
| member | `member_list` | page | `/member/list` | `/member/list` | `member` |
| member | `member_level` | page | `/member/level` | `/member/level` | `member` |
| member | `member_account` | page | `/platform/members` | `/member/accounts` | `platform` (the platform exceeds the pipe tree and does not enter the tenant package) |

## 3. Fixed frontend routing not in sidebar

The following routes are statically registered in the front-end `src/App.tsx` and do not depend on `sys_menu`:

| path | Page | Access conditions |
| --- | --- | --- |
| `/auth/login` | Login page | Not logged in guest |
| `/auth/register` | Self-service tenant registration page | Not logged in guest (interface rejected when backend `openRegistration` is closed) |
| `/auth/invite/:token` | Invitation landing page (check the inviter/tenant, log in or register to accept) | Publicly readable preview |
| `/auth/no-workspace` | No tenant workspace available prompt page | Jump when there is no membership after logging in |
| `/auth/oauth-callback` | Social login callback result confirmation page (processing/success/failure three states) | public |
| `/403`, `/404`, `/500` | No permission, page does not exist, server error page | public |
| `/offline`, `/coming-soon` | Offline bottom page, stay tuned page | public |
The following 4 paths are not in the `App.tsx` static declaration, but are used by `isFixedAppRoute` of the front-end `CachedViews.tsx` **bypassing the menu tree to directly render fixed components** (the guide SQL has deleted the corresponding `personal`/`profile`/`my_messages` menu lines):

| path | Fixed mapping components | access control |
| --- | --- | --- |
| `/analytics` | `/dashboard/analytics/index` (workbench) | Just log in and you can access the workbench menu even if the character has not checked it. |
| `/profile` | `/profile/index` (`ProfilePage` personal center) | Just log in |
| `/messages/mine` | `/system/message/index` (`MyMessagesPage` my message) | Just log in and jump from the bell at the top |
| `/operations/job-logs` | `/system/job/log/index` (execution log) | `system:job-log:query` is required (compatible with old codes `system:job:logs` and `system:job:manage`), otherwise it will render 403 |

There are also component preview routes registered only under `import.meta.env.DEV`: `/__preferences-preview`, `/__resizable-table`, `/__vxe/base`, `/__vxe/group-header`, and the production build does not include the entry.
