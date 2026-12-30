# Business plugin interface

`notice` (Notices and Announcements) and `member` (Member Center) are independent plugin warehouses (`dragzer/notice`, `dragzer/member`) and are not compiled with the core host `dragzer/system`. `dragzer/build` assembles the plugins into the staging tree by edition and compiles them together into the `admin-api` binary (`standard` includes `notice`, `full` includes both); the interface is declared by the `Routes()` of the respective plugin package, and takes effect with the `enabled` status of the plugin in the database.

:::info Interface performance when the plugin is disabled
After the plugin is deactivated, its route guard and life cycle are processed according to the deactivation policy of the kernel and the plugin center (`enabled = false` is persisted in `sys_plugin`); the front-end menu will hide the corresponding entry during the next synchronization, and if a 404 is encountered during page loading, the throttling plugin status synchronization will be triggered (see [Request layer and session synchronization](/admin/request-auth)). After restarting the service, only plugins with `enabled = true` and satisfied dependencies will automatically be `Start()`.
:::

## 1. `notice` plugin interface (15 items)

The routing of `notice` is divided into two groups: the management-side announcement interface (with permission code, belonging to the menu `MenuCode: "system_notice"`) and the user-side "My Message/Notification Center" interface (**just log in**, without permission code, so no button permission is generated).

### 1.1 Announcement management (attribution menu `system_notice`)

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/notices` | `system:notice:query` | Query announcement/notification list by page (filter by type, status, title keyword) |
| GET | `/api/system/notice-targets` | `system:notice:targets` | Query targeted sending to optional targets (users, departments, role candidates) |
| GET | `/api/system/notices/:id` | `system:notice:detail` | Announcement details (including rich text body and target configuration) |
| POST | `/api/system/notices` | `system:notice:manage` | Create a new announcement (draft or post directly) |
| PUT | `/api/system/notices/:id` | `system:notice:update` | Modify announcement content/scheduled release time/target |
| POST | `/api/system/notices/:id/publish` | `system:notice:publish` | Make an announcement immediately |
| POST | `/api/system/notices/:id/revoke` | `system:notice:revoke` | Withdraw the published announcement (subject to the configuration of the withdrawable window `revokeWindowMinutes`, the default is 5 minutes, `0` is unlimited) |
| DELETE | `/api/system/notices/:id` | `system:notice:delete` | Delete announcement (soft delete) |
| POST | `/api/system/notifications/test` | `system:notification:test` | Send test notification (verify WebSocket real-time push and message center link) |

### 1.2 My Announcement and Message Center (just log in)

| method | path | Description |
| --- | --- | --- |
| GET | `/api/system/my-notices` | List of announcements/notifications visible to the currently logged in user (press `target_type`/`target_ids` to match the current user and his department and role) |
| GET | `/api/system/my-notices/:id` | View the details of an announcement (check the reception range) |
| POST | `/api/system/my-notices/:id/read` | Mark an announcement as read (write `sys_notice_read`) |
| GET | `/api/system/my-notifications` | Current user’s message center notification list (`sys_notification`) |
| POST | `/api/system/my-notifications/read-all` | Mark all notifications of the current user as read with one click |
| POST | `/api/system/my-notifications/:id/read` | Mark a notification as read |

### Key business constraints

- `notice_type` normalization rule:
  - `notification` (directed notification): `targetType` supports `user` / `department` / `role`, `targetIds` is not empty and the Repository verification provided by the `notice` plugin is legal within the current tenant.
  - `announcement` (normal announcement, compatible with old value `notice` or empty string): Force `targetType = "all"`, `targetIDs = []`.
- The rich text body can be up to **1 MiB** (`1 << 20` bytes), and the title can be up to **255 characters**.
- Scheduled release of every minute task `notice.publish_due` (Cron `* * * * *`, falling into `sys_scheduled_job` and `plugin_id = 'notice'`) declared by the `notice` plugin through `Jobber` scan expiration announcement execution; there is also a 30-second interval scheduler in the plugin `Start` (push real-time notification when `ctx.WS != nil`), both of which will check whether the plugin is enabled.

For detailed function description and configuration items, please see [Announcements and news](/features/notice).

## 2. `member` plugin interface (22 items)

`member` plugin `Meta` sets `NoUninstall: true`, `DependsOn: ["system"]`, `Order: 200`. Its 22 routes are divided into two categories: **In-tenant member operation** (14 routes, with permission code) and **Platform member account management** (8 routes, `Platform: true` and **without permission code**).

### 2.1 Tenant membership and level (14 items, protected by permission code)

| method | path | Permission code | MenuCode | Description |
| --- | --- | --- | --- | --- |
| GET | `/api/member/members` | `member:user:query` | `member_list` | Query the current tenant’s membership files in pages (associated levels, growth values, points) |
| GET | `/api/member/members/:id` | `member:user:detail` | `member_list` | Check membership details |
| GET | `/api/member/members/:id/ledger` | `member:user:detail` | `member_list` | Query the member's points/growth value change flow (reuse the `detail` permission code) |
| POST | `/api/member/members` | `member:user:create` | `member_list` | Create a member under the current tenant (associate or create new `member_user`) |
| PUT | `/api/member/members/:id` | `member:user:update` | `member_list` | Modify member nickname, remarks and other information |
| PUT | `/api/member/members/:id/enabled` | `member:user:status` | `member_list` | Enable/deactivate membership under current tenant |
| DELETE | `/api/member/members/:id` | `member:user:delete` | `member_list` | Remove the membership relationship under the current tenant (or soft delete, according to business layer rules) |
| POST | `/api/member/members/:id/adjust` | `member:user:adjust` | `member_list` | Manually adjust points/growth values and record turnover (authorization code generation `adjust` action) |
| GET | `/api/member/levels` | `member:level:query` | `member_level` | Tier list |
| POST | `/api/member/levels` | `member:level:create` | `member_level` | Create new level |
| PUT | `/api/member/levels/:id` | `member:level:update` | `member_level` | Modify level thresholds, multiples, discounts, and benefits |
| PUT | `/api/member/levels/:id/enabled` | `member:level:status` | `member_level` | Start/stop level |
| PUT | `/api/member/levels/:id/default` | `member:level:default` | `member_level` | Set as default level |
| DELETE | `/api/member/levels/:id` | `member:level:delete` | `member_level` | delete level |

Manually adjust the request body (`adjustMemberRequest`):

```json
{
  "pointsDelta": 100,
  "growthDelta": 50,
  "remark": "Activity compensation"
}
```

`pointsDelta` and `growthDelta` cannot be 0 at the same time; after the growth value changes, the level is recalculated according to the current level threshold. The level list and member menu mounting locations are:
- Directory `member` (`/settings/member`, parent directory `settings` is the "Tenant Center")
  - `member_list` (`/member/list`, component `/member/list`)
  - `member_level` (`/member/level`, component `/member/level`)
- `member_account` (`/platform/members`, component `/member/accounts`, parent directory `platform`, which is "Platform Management")

### 2.2 Platform member account management (8 items, `Platform: true`)

These interfaces are intended for platform operators to manage the global `member_user` account and declare `Platform: true`. Seven of them carry `member:account:*` permissions under the `member_account` (Platform Members) page and generate matching `button` rows (mirroring `system:user:*` for platform users). The platform subtree is excluded from tenant plans, so ordinary tenant administrators cannot access them even with `member:*` permissions.

| method | path | Permission | Description |
| --- | --- | --- | --- |
| GET | `/api/member/accounts` | `member:account:query` | Query global member accounts by page on the platform |
| POST | `/api/member/accounts` | `member:account:create` | Create a member account directly on the platform |
| GET | `/api/member/accounts/:id` | `member:account:detail` | Query member account details (including summary of each tenant’s membership status) |
| PUT | `/api/member/accounts/:id` | `member:account:update` | Modify global member information (nickname, mobile, email, etc.) |
| PUT | `/api/member/accounts/:id/mobile` | `member:account:update` | Modify member-bound mobile number (reuses update permission; verifies uniqueness) |
| PUT | `/api/member/accounts/:id/enabled` | `member:account:status` | Enable/disable member global account |
| DELETE | `/api/member/accounts/:id` | `member:account:delete` | Delete/cancel global member account (according to reference protection rules) |
| DELETE | `/api/member/accounts/:id/social-bindings/:bindingId` | none (super-admin only) | Unbind social login bindings (kept for API compatibility; no button since the edit drawer no longer shows social bindings) |

### Member scoring formula and special error code

The formula for calculating the points and growth value obtained by consumption (called in the consumption context, using `recover`/error swallowing in the plugin to ensure that the main transaction is not blocked, and cross-tenant writes are processed in explicit RLS bypass transactions):

```text
points  = floor(amountFen * pointsPerYuan * levelPointsRate / 100)
growth  = floor(amountFen * growthPerYuan  / 100)
```

- `amountFen`: consumption amount (points); `levelPointsRate` is the level point multiplier percentage (for example, `100` means 1 times, `120` means 1.2 times).

`member` dedicated service error code:

| error code | logo/scene | Description |
| --- | --- | --- |
| `40001`–`40004` | Parameter verification class | The adjustment amount is all 0, required fields are missing, paging or numerical parameters are illegal, etc. |
| `40401` / `40402` | Resource does not exist | Membership (or tenant membership) does not exist / level does not exist |
| `40901` | generic conflict | Status conflict or duplicate creation |
| `40902` | `level_in_use` | The level has been used by the member and cannot be deleted. |
| `40903` | `insufficient_points` | Insufficient points after deduction (negative deductions are not allowed) |
| `40904` | `mobile_taken` | The mobile phone number has been occupied by another member |
| `40905` | `level_code_exists` | Lower level `code` with the same tenant Duplicate |
| `40906` | `level_growth_exists` | `min_growth` threshold is duplicated under the same tenant |
| `40907` | `default_level_conflict` | Default level uniqueness conflict |
| `40908` | `in_use` | Resources are occupied by references |
| `40909` | `last_login_method` | What is unbound is the last available login method (such as a social account without a password) |
| `40910` | `email_taken` | The email address has been occupied by another member |
| `50000` | Internal error | Unexpected server-side exception (specific message via i18n) |

See [Member Center](/features/member) for complete feature description.

## 3. How to appear here when you add a new plugin interface?

1. Declare `Method`, `Path` (starting with `/api/`), `Permission`, `MenuCode`, `AuditModule`/`AuditAction` in `Routes() []plugin.Route` of the plugin package.
2. If you want an entrance to appear in the front-end sidebar: declare page `Menu` in `Meta.Menus` (`Code` corresponds to route `MenuCode`, `Component` points to the directory key under front-end `src/pages/`), and provide page components in front-end `src/pages/...`; the plugin's `page-map.json` and language pack fragments will be merged by `dzb assemble` during the build period staging host.
3. Auditing of write operations of custom modules: Declare the module/action code and Chinese and English names in `Meta.AuditModules` (and `Meta.AuditActions` if necessary), otherwise the audit contract check at startup will report an error.
4. `api/openapi/openapi.json` in the core warehouse only covers pure core routes: when the core route changes, run `cd server && go run ./cmd/gen-api` to update it and synchronize `routes.golden` / `buttons.golden`; the routes/buttons of the business plugins are guarded by the edition OpenAPI baselines (`website/openapi/*.json`) of `dragzer/build`. After the plugin warehouse is changed, it is updated according to the golden SOP of the build warehouse.
