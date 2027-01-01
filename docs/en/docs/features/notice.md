# Announcements and news

Notification announcements (`notice` plugin) and site messages (shared core WebSocket Hub) provide the system with notification capabilities for tenants. It contains two levels of concepts:

- **Notice**: It exists in the `sys_notice` table and is written, published, regularly published or withdrawn by the administrator; the client has a "My Notice" list and a reading status record (`sys_notice_read`).
- **Inbox Notification/My Message (Inbox Notification)**: It is stored in the `sys_notification` table and appears in the top bell drop-down and "My Message" center (`/messages/mine`). It supports unread, single read, all read and WebSocket real-time push.

## 1. Prerequisites for starting and stopping the plugin

`notice` is a plugin for `Order = 100` and `DependsOn = ["system"]`, which is **not enabled by default** (dark when shipped from the factory).

1. Log in with the platform super manager and enter "Platform Management → Plugin Management" (`/platform/plugins`).
2. Find `notice` and click "Install/Activate". The activation process runs the plugin's single migration (`server/migrations/001_init.sql` of `dragzer/notice`), creates the three notice/inbox tables and their menu, job and config seeds, claims `plugin_id` for the legacy menu `system_notice` and the scheduled job `notice.publish_due`, and synchronizes menu and button permissions.
3. After enabling, "Notification Announcement" (`/settings/notices`, component `/system/notice/index`) appears under "Tenant Center" in the sidebar.
4. **The effect of deactivating the plugin**: All `/api/system/notices`, `/api/system/my-notifications` and other `notice` plugin routes return **404** (consistent with the routing not existing byte level), the menu is removed from the sidebar; the background expiration announcement push loop stops delivery (the loop ticks every 30 seconds and checks the plugin enabled snapshot), but **all published table data are retained**.

:::note Why aren't notice's three tables DROPed on uninstall?
`sys_notice`, `sys_notice_read`, `sys_notification` are created by `server/migrations/001_init.sql` in `dragzer/notice` and owned by the plugin. The core baseline `001_init.sql` keeps only the `dragz_*` guard functions so core infrastructure such as WebSocket degrades to no-ops when the plugin is absent. Therefore:
- `server/migrations/001_init.sql` idempotently creates the three tables with their indexes, constraints, RLS policies and triggers, seeds `notice.revokeWindowMinutes`, the `system_notice` menu and its role grant, and the `notice.publish_due` job, and ensures the `sys_scheduled_job.plugin_id` column and index exist; legacy rows with `plugin_id = ''` are adopted with `UPDATE`.
- `Meta.DropTables` of `notice` is **intentionally empty**, and uninstalling the plugin will never DROP these tables or destroy historical data (this is different from the description in the old README, the source code shall prevail).
:::

## 2. Announcement type, audience and field rules

### 2.1 Announcement type (`noticeType`)

`normalizeNoticeType` only accepts two canonical values (`announcement` and the alias `notice` will be normalized to `announcement`):

| type value | meaning | Audience rules |
| --- | --- | --- |
| `announcement` | Announcement (widely advertised to everyone) | **Forced broadcast to all members**: `targetType` is fixedly set to `"all"`, `targetIDs` is cleared to `[]` |
| `notification` | Targeted notifications | Supports specifying the receiving object, the default `targetType` is `"all"` |

### 2.2 Audience type (`targetType`) and verification

Only perform strict audience verification when `noticeType == "notification"` and `targetType != "all"`:

- Legal values: `"user"` (by user ID), `"department"` (by department ID), `"role"` (by role ID).
- `targetIDs` must be a legal JSON non-empty array, such as `[1,2,3]`, whose elements are integers greater than 0; empty arrays, `null`, and illegal JSON return `400 / 40001` (`errors.notice_targets_required`).
- The backend uses the Repository that comes with the `notice` plugin to verify that each target actually exists and is valid in the current tenant - preventing the front-end selector from being bypassed and directly calling the API to save the invalid audience (failure returns `errors.notice_targets_invalid`).
- Illegal `targetType` returns `errors.notice_scope_invalid`; illegal `noticeType` returns field verification failure.

### 2.3 Text and length restrictions

- Title `title` is not empty and cannot exceed **255** characters.
- The rich text body `content` is not empty, and the server hard limit is **`maxRichTextContentBytes = 1 MiB` (1,048,576 bytes)**. The front-end rich text editor (Tiptap + DOMPurify sanitization) also has its own input constraints, but calling the API directly is also protected by this 1 MiB hard limit.
- Provides a dedicated interface for audience selector `GET /api/system/notice-targets`: only returns ID and tag, and hangs it under `system:notice:targets` permission, so that the announcement administrator can select recipients without having sensitive interface permissions such as "User Management" and "Department Management".

### 2.4 Undo time limit configuration

`notice.revokeWindowMinutes` controls the window period for withdrawal after the announcement is issued:

- The default value is `5` minutes, the allowed range is `0` to `525600` (minutes per year), `0` means **unlimited**.
- Starting from the release time, calling the withdrawal interface after timeout will be rejected.
- It belongs to the `tenant_overridable = true` configuration. The tenant administrator can modify the window period of this tenant in "Tenant Center → Tenant Settings"; the synchronization is hosted by `Meta.TenantSettings` of the `notice` plugin, and is displayed/hidden as the plugin starts and stops.

## 3. Scheduled publishing and background tasks

- Announcements can be saved as drafts and scheduled for publication, or published directly.
- There are two execution paths for automatic release upon expiration:
  1. **In-plugin Dispatcher**: `notice` plugin `Start` starts a 30-second cycle at `ctx.WS != nil` and delivers according to the enabled state.
  2. **Clocked tasks declared by the plugin**: The `notice` plugin implements `Jobber` declaration processor `notice.publish_due` (named "Automatic Release Expiration Announcement", Cron `* * * * *`); when the plugin is enabled, the task seed is written to `sys_scheduled_job` (`plugin_id = 'notice'`), and is executed by `jobs-runner` after filtering by `plugin_id` and the compiled processor - `sys_plugin` is also checked before execution. Check whether `notice` is enabled and `sys_notice` table exists. If not enabled, skip.

This ensures that even if WebSocket is not enabled or restarted, expiration announcements can be stably published through the minute-level scheduler.

## 4. Interface list

### 4.1 Management end announcement interface (mounted under the `system_notice` page)

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Announcement paginated list | GET | `/api/system/notices` | `system:notice:query` |
| Audience drop-down candidates | GET | `/api/system/notice-targets` | `system:notice:targets` |
| Announcement details | GET | `/api/system/notices/:id` | `system:notice:detail` |
| New announcement | POST | `/api/system/notices` | `system:notice:manage` |
| Modification notice | PUT | `/api/system/notices/:id` | `system:notice:update` |
| Make an announcement | POST | `/api/system/notices/:id/publish` | `system:notice:publish` (audit action `publish`) |
| Withdraw announcement | POST | `/api/system/notices/:id/revoke` | `system:notice:revoke` (audit action `revoke`) |
| Delete announcement | DELETE | `/api/system/notices/:id` | `system:notice:delete` |
| Send notification within test site | POST | `/api/system/notifications/test` | `system:notification:test` (button name "Send test notification", audit module `system.notice` / action `execute`) |

### 4.2 User interface (just log in, no permission code required)

After the plugin is enabled, any logged in user can access the following interfaces:

| Function | method | path |
| --- | --- | --- |
| My announcement list | GET | `/api/system/my-notices` |
| My announcement details | GET | `/api/system/my-notices/:id` |
| Mark announcement as read | POST | `/api/system/my-notices/:id/read` |
| My site message list | GET | `/api/system/my-notifications` |
| All marked as read | POST | `/api/system/my-notifications/read-all` |
| Single mark as read | POST | `/api/system/my-notifications/:id/read` |

### 4.3 WebSocket real-time channel (provided by core base)

- Connection address: `GET /api/ws?token=<AccessToken>` (the route is declared as `Public: true`, because the browser WebSocket handshake cannot customize the `Authorization` header, and `wsHandler` parses and verifies the `?token=` parameters by itself).
- WebSocket Hub belongs to the core shared transport layer (`ctx.WS`) and will not disappear when the `notice` plugin is uninstalled; the plugin front-end plugin `notification` determines whether to mount bells and connect sessions based on the enable list of `GET /api/auth/plugins`.
- `onSessionStart` / `onSessionStop` of the frontend `PluginUI` automatically establishes or closes sessions when the plugin is enabled/disabled, see [Plugin front-end extension mechanism](/admin/plugin-ui) for details.

## 5. Data sheet

| table | Belong | Description |
| --- | --- | --- |
| `sys_notice` | `notice` plugin (`server/migrations/001_init.sql`) | Announcement main table (title, type, body, audience JSON, priority, release/withdrawal status and time) |
| `sys_notice_read` | `notice` plugin (`server/migrations/001_init.sql`) | User read receipt |
| `sys_notification` | `notice` plugin (`server/migrations/001_init.sql`) | User site message inbox records (read marks, etc.) |
