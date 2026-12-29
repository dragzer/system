# Member Center

The member center is the **C-side membership system example plugin** (plugin ID `member`, installed by `full` edition of `dragzer/build`) in the independent plugin warehouse `dragzer/member`, which demonstrates the complete writing method of "platform global membership + intra-tenant membership relationship + level + points/growth value ledger + cross-plugin event linkage".

- **Plugin Metadata**: `Meta{ ID: "member", Version: "0.1.0", NoUninstall: true, DependsOn: ["system"], Order: 200 }`
- **Core Features**: `NoUninstall: true` - Can be deactivated (data retained), but **never allowed to be uninstalled** (UI does not show an uninstall button and API calls are rejected, so its 4 tables will not be DROPed).
- **Default state**: Not enabled at the factory (`enabled = false`), need to be manually enabled at `/platform/plugins`.

## 1. Two-tier membership model

| Hierarchy | table | Description |
| --- | --- | --- |
| Platform member account (global) | `member_user` | A natural person/C client's unique member account on the platform (mobile phone number, email, nickname, password, start/stop status, etc., **not owned by a single tenant**), conceptually corresponding to the global `sys_user` |
| Tenant membership (within tenant) | `member_tenant_member` | A platform member joins a tenant (brand/store), records the tenant's level `level_id`, points `points`, growth value `growth`, start and stop status, etc., and is isolated by `tenant_id` RLS |

This "global identity + tenant relationship" double-layer structure is completely isomorphic to system users (`sys_user` + `sys_tenant_member`): a customer can have independent points, growth values ​​and membership levels under different tenants.

### Platform membership and third-party identity

`member` plugin management `member_user` will also process third-party login binding records and mobile phone number/email uniqueness verification:

- If the mobile phone number is occupied by other members, `40904` (`errors.member.mobile_taken`) will be returned, and if the email address is occupied, `40910` (`errors.member.email_taken`) will be returned.
- The last login method for removing or unbinding accounts will be blocked (`40909`, `errors.member.last_login_method`) to prevent members from being unable to log in forever.
- To unbind the specified social binding, use `DELETE /api/member/accounts/:id/social-bindings/:bindingId` (exclusive for platform super management, audit `member.account` / `unbind_oauth`).

## 2. Member level (`member_level`)

| Field | Description |
| --- | --- |
| `code` | Level encoding, duplication is not allowed within the same tenant (conflict error `40905` `level_code_exists`) |
| `name` | Level name |
| `min_growth` | The minimum growth value required for upgrade (`>= 0`); the survival level `min_growth` in the same tenant has a **unique index** (duplicate report `40906` `level_growth_exists`) |
| `points_rate` | Integration multiplier (a decimal in the form of a string, such as `"1.50"`, default `"1.00"`, the check must be a positive/legal value) |
| `discount_rate` | Discount rate (business field, read by businesses such as the mall) |
| `is_default` | Whether the default level is for new members; the database partial unique index guarantees **at most one default level for each tenant** (concurrency conflicts return `40907` `default_level_conflict`) |
| `enabled` | Activated status; after deactivating a certain level, new members cannot fall into that level (`40004` `level_disabled`) |

**Default level protection**:

- If the system does not have a default level when creating or adjusting a level, the relevant business will prompt that the default level is missing (`40002` `default_level_missing`).
- You cannot directly "cancel the default" of a level without specifying a new default (you need to call the set as default interface to switch to another level); if the level is still referenced by members or protected by rules, deletion/start-up and stop are subject to `level_in_use` (`40902`), `ErrLevelDefaultConflict` and other rules.

## 3. Points and Growth Value

### 3.1 Manual adjustment

The administrator clicks Adjustment in the member list, calls `POST /api/member/members/:id/adjust` (authority `member:user:adjust`, audit action `adjust`), request body field:

```json
{
  "pointsDelta": 100,
  "growthDelta": 50,
  "remark": "Activity compensation"
}
```

- `pointsDelta` and `growthDelta` are both signed integers (positive numbers increase, negative numbers subtract), and ** cannot be 0** at the same time (otherwise the parameter error `40001` will be returned).
- If the balance is insufficient when deducting points, it will be rejected and `40903` (`errors.member.insufficient_points`) will be returned.
- After success, return `{ pointsAfter, growthAfter, levelIdAfter }`, write `member_ledger` flow, and publish event `member.points_changed` (payload includes `points_delta`, `growth_after`, etc.); if the growth value crosses a higher level threshold, the level changes accordingly and `member.level_changed` is released.

### 3.2 Automatic accumulation of mall orders (event-driven)

The `Start` method of the `member` plugin calls `NewService(ctx, ctx.DB).SubscribeEvents()`, subscribing to two external topics on the platform event bus (`platform/eventbus`):

| Subscribe to topic | Expected payload field | Member action |
| --- | --- | --- |
| `mall.order.paid` | `tenant_id`, `member_user_id`, `pay_amount_fen` (unit: **min**) | Calculate and increase points and growth value based on tenant ratio and level multiplier |
| `mall.order.refunded` | `tenant_id`, `member_user_id`, `refund_amount_fen` (unit: **min**) | Refund/deduct corresponding points according to the refund amount |

Calculation formula (`calcEarn`, `amountFen` is the score of the payment amount):

- Read the current tenant settings `member.pointsPerYuan` (points per dollar, default `"1"`) and `member.growthPerYuan` (growth value per dollar, default `"1"`), which can be overridden by tenant in "Tenant Settings → Member Settings", the minimum value is `0`.
- `points = floor(amountFen × pointsPerYuan × levelPointsRate / 100)` (where `levelPointsRate` is the `points_rate` points multiplier for this membership level).
- `growth = floor(amountFen × growthPerYuan / 100)` (the growth value is not multiplied by the integral multiplier).
- Find the highest level (`GetHighestQualifiedMemberLevel`) that meets `min_growth <= growth` and automatically upgrade/adjust it according to the accumulated growth value.

:::info How are cross-tenant background events handled with RLS?
The `mall.order.paid` event is published by other processes (such as the mall service) and is not in the request context of the HTTP `Tenant` middleware when consumed. The event handling function of `member` explicitly starts the transaction with RLS bypass (`ctxkey.WithRLSBypass`), and uses `tenant_id`** explicitly given in the payload to perform the operation within the transaction. This is the standard way of writing background tasks/event subscriptions to process multi-tenant data (see [Cross-plugin communication](/plugin/communication) for details).
:::

### 3.3 Ledger flow (`member_ledger`)

Each change in points/growth value (manual adjustment, order reward, refund deduction, initial membership gift) will be written into a `member_ledger` record, including the values ​​or increments before and after the change, change type/notes, operator, etc., and can be queried through `GET /api/member/members/:id/ledger` (reusing the `member:user:detail` permission code).

## 4. Menu location

The plugin declares 4 menu nodes at `Meta.Menus`:

| code | Name | Type | parent | route_path | front-end component |
| --- | --- | --- | --- | --- | --- |
| `member` | Member Center | directory | `settings` | `/settings/member` | (none) |
| `member_list` | Tenant Member | page | `member` | `/member/list` | `/member/list` |
| `member_level` | Membership level | page | `member` | `/member/level` | `/member/level` |
| `member_account` | Platform member | page | `platform` | `/platform/members` | `/member/accounts` |

Note that "Platform Member" sits under the `platform` (Platform Management) subtree: its endpoints are `Platform: true` and generate `member:account:*` buttons under `member_account`, **available only on the platform side and excluded from tenant plans**; "Tenant Members" and "Member Levels" are authorized within tenants via `member:user:*` / `member:level:*` buttons.

## 5. Interface list

### 5.1 Tenant membership and level interface (protected by permission code)

| Function | method | path | Permission code | Mount menu |
| --- | --- | --- | --- | --- |
| Member paginated list | GET | `/api/member/members` | `member:user:query` | `member_list` |
| Member details | GET | `/api/member/members/:id` | `member:user:detail` | `member_list` |
| Add new tenant member | POST | `/api/member/members` | `member:user:create` | `member_list` |
| Modify tenant membership | PUT | `/api/member/members/:id` | `member:user:update` | `member_list` |
| Start and stop tenant membership | PUT | `/api/member/members/:id/enabled` | `member:user:status` | `member_list` |
| Move out tenant membership | DELETE | `/api/member/members/:id` | `member:user:delete` | `member_list` |
| Adjust points/growth value | POST | `/api/member/members/:id/adjust` | `member:user:adjust` | `member_list` (AuditAction `adjust`) |
| Check membership flow | GET | `/api/member/members/:id/ledger` | `member:user:detail` | `member_list` |
| Tier list | GET | `/api/member/levels` | `member:level:query` | `member_level` |
| Add new level | POST | `/api/member/levels` | `member:level:create` | `member_level` |
| Modify level | PUT | `/api/member/levels/:id` | `member:level:update` | `member_level` |
| Start/stop level | PUT | `/api/member/levels/:id/enabled` | `member:level:status` | `member_level` |
| Set as default level | PUT | `/api/member/levels/:id/default` | `member:level:default` | `member_level` |
| delete level | DELETE | `/api/member/levels/:id` | `member:level:delete` | `member_level` |

### 5.2 Platform member account interface (`Platform: true`, buttons under `member_account`)

| Function | method | path | Permission | Audit actions (module `member.account`) |
| --- | --- | --- | --- | --- |
| Platform account paging list | GET | `/api/member/accounts` | `member:account:query` | Not audited (GET) |
| Create a platform membership account | POST | `/api/member/accounts` | `member:account:create` | `create` |
| Platform membership details | GET | `/api/member/accounts/:id` | `member:account:detail` | Not audited (GET) |
| Modify platform member information | PUT | `/api/member/accounts/:id` | `member:account:update` | `update` |
| Modify mobile phone number | PUT | `/api/member/accounts/:id/mobile` | `member:account:update` | `update` |
| Start and stop platform membership | PUT | `/api/member/accounts/:id/enabled` | `member:account:status` | `update` |
| Delete platform member account | DELETE | `/api/member/accounts/:id` | `member:account:delete` | `delete` |
| Unbinding the social identity of platform members | DELETE | `/api/member/accounts/:id/social-bindings/:bindingId` | none (super-admin only) | `unbind_oauth` |

The edit drawer no longer shows social bindings; the list still displays read-only binding tags.

## 6. Domain events published by member plugins

The plugin will publish the following events after its own business action. Other plugins can subscribe through `eventbus` (such as opening the points mall and message notification):

- `member.user_created`: Creation of platform member account
- `member.tenant_joined`: Member joins a tenant
- `member.level_changed`: Member level changes
- `member.points_changed`: Member points/growth value changes

## 7. Member plugin special error code quick check

| Business code | HTTP | Error i18n Key / Meaning |
| --- | --- | --- |
| 40001 | 400 | `errors.member.fields_invalid`: The field is illegal (for example, the points and growth values are adjusted to 0 at the same time) |
| 40002 | 400 | `errors.member.default_level_missing`: No default level set |
| 40003 | 400 | `errors.member.tenant_required`: Missing tenant context |
| 40004 | 400 | `errors.member.level_disabled`: Target level disabled |
| 40401 | 404 | `errors.member.not_found`: Member record does not exist |
| 40402 | 404 | `errors.member.level_not_found`: Member level does not exist |
| 40901 | 409 | `errors.member.duplicate`: Duplicate data |
| 40902 | 409 | `errors.member.level_in_use`: The level has been used (note the same code value as the general Protected, distinguished by message) |
| 40903 | 409 | `errors.member.insufficient_points`: Insufficient points balance |
| 40904 | 409 | `errors.member.mobile_taken`: The mobile phone number has been occupied |
| 40905 | 409 | `errors.member.level_code_exists`: Duplicate level encoding |
| 40906 | 409 | `errors.member.level_growth_exists`: Duplicate minimum growth value threshold |
| 40907 | 409 | `errors.member.default_level_conflict`: Default level conflict |
| 40908 | 409 | `errors.member.in_use`: The resource is occupied |
| 40909 | 409 | `errors.member.last_login_method`: Cannot remove the last login method |
| 40910 | 409 | `errors.member.email_taken`: The mailbox has been occupied |
| 50000 | 500 | `errors.member.failed`: Internal processing failed |

Although the four tables `member_ledger`, `member_tenant_member`, `member_level`, and `member_user` are listed in `Meta.DropTables`, because `NoUninstall: true` blocks the uninstall path, they will not be DROPed under normal operations. All tables are RLS enabled with `tenant_id` (except `member_user` - it is a global platform membership table, see plugin `migrations/001_init.sql` for structure details).
