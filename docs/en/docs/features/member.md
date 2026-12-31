# Member Center

**English** | [中文](../../zh/docs/feature.md)

> This article is excerpted from the feature manual of the `dragzer/system` docs site; in-site links starting with `/` (such as `/plugin/communication`) refer to <https://github.com/dragzer/system/tree/main/docs/developer>.

The Member Center is a built-in **example C-end membership plugin** (plugin ID `member`). It demonstrates the complete pattern for "platform-global member accounts + tenant membership relations + levels + points/growth ledger + cross-plugin event integration".

- **Plugin metadata**: `Meta{ ID: "member", Version: "0.1.0", NoUninstall: true, DependsOn: ["system"], Order: 200 }`
- **Key trait**: `NoUninstall: true` — the plugin can be disabled (keeping data), but **can never be uninstalled** (no uninstall button in the UI, and API calls are rejected, so its 4 tables are never dropped).
- **Default state**: disabled at factory settings (`enabled = false`); enable it manually at `/platform/plugins`.

## 1. Two-layer membership model

| Layer | Table | Description |
| --- | --- | --- |
| Platform member account (global) | `member_user` | A natural person / C-end customer's unique membership account on the platform (mobile, email, nickname, password, enabled state, etc., **not belonging to a single tenant**), conceptually corresponding to the global `sys_user` |
| Tenant membership relation (tenant-scoped) | `member_tenant_member` | Records that a platform member has joined a tenant (brand/shop), with `level_id`, `points`, `growth`, enabled state in that tenant, isolated by `tenant_id` RLS |

This "global identity + tenant relation" two-layer structure is isomorphic to system users (`sys_user` + `sys_tenant_member`): one customer can have independent points, growth and membership level under each tenant.

### Platform members and third-party identities

When managing `member_user`, the `member` plugin also handles third-party login bindings and mobile format/uniqueness checks:

- Mobiles are strictly validated by country code using `github.com/nyaruka/phonenumbers` on the backend and `libphonenumber-js` on the frontend. Numbers without a country code default to mainland China (`CN`, `1[3-9]\d{9}`); international numbers must include a `+` or `00` country prefix (e.g. `+14155552671`). Invalid numbers return `40001` (`errors.mobile_invalid`). Values are normalized before writing: mainland numbers become bare 11-digit values (compatible with existing rows and the unique index), and all other numbers become E.164. Platform users, SMS delivery and member accounts share the same rule. Legacy accounts without a mobile may still leave the field empty on profile updates, but any supplied number must satisfy the rule.
- If a mobile number is taken by another member, `40904` (`errors.member.mobile_taken`) is returned; if an email is taken, `40910` (`errors.member.email_taken`).
- Removing or unbinding a member's last login method is blocked (`40909`, `errors.member.last_login_method`) to prevent the member from being locked out permanently.
- Unbinding a specific social binding uses `DELETE /api/member/accounts/:id/social-bindings/:bindingId` (platform super-admin only; audited as `member.account` / `unbind_oauth`).

## 2. Membership levels (`member_level`)

| Field | Description |
| --- | --- |
| `code` | Level code, unique within a tenant (conflict error `40905` `level_code_exists`) |
| `name` | Level name |
| `min_growth` | Minimum growth required for promotion (`>= 0`); active levels within a tenant have a **unique index** on `min_growth` (duplicate reports `40906` `level_growth_exists`) |
| `points_rate` | Points multiplier (decimal string, e.g. `"1.50"`, default `"1.00"`; must be a valid positive number) |
| `discount_rate` | Discount rate (business field for storefronts and other consumers) |
| `is_default` | Whether this is the default level for new members; a partial unique index ensures **at most one default level per tenant** (concurrent conflict returns `40907` `default_level_conflict`) |
| `enabled` | Enabled state; a disabled level cannot be assigned to new members (`40004` `level_disabled`) |

**Default level protection**:

- When creating or adjusting levels, if the system has no default level yet, the business logic reports a missing default level (`40002` `default_level_missing`).
- A level cannot be "unset as default" without designating a new default (call the set-default endpoint to switch to another level); if a level is still referenced by members or protected by rules, delete/enable operations are constrained by `level_in_use` (`40902`), `ErrLevelDefaultConflict`, etc.

## 3. Points and growth

### 3.1 Manual adjustment

An administrator clicks Adjust in the member list, calling `POST /api/member/members/:id/adjust` (permission `member:user:adjust`, audit action `adjust`) with the following body:

```json
{
  "pointsDelta": 100,
  "growthDelta": 50,
  "remark": "活动补偿"
}
```

- Both `pointsDelta` and `growthDelta` are signed integers (positive to add, negative to deduct) and **cannot both be 0** (otherwise parameter error `40001` is returned).
- Deducting points when the balance is insufficient is rejected with `40903` (`errors.member.insufficient_points`).
- On success, returns `{ pointsAfter, growthAfter, levelIdAfter }`, writes a `member_ledger` entry, and publishes `member.points_changed` (payload includes `points_delta`, `growth_after`, etc.); if growth crosses a higher level threshold, the level changes accordingly and `member.level_changed` is published.

### 3.2 Automatic accumulation from store orders (event-driven)

The `member` plugin's `Start` method calls `NewService(ctx, ctx.DB).SubscribeEvents()` to subscribe to two external topics on the platform event bus (`platform/eventbus`):

| Subscribed topic | Expected payload fields | Member action |
| --- | --- | --- |
| `mall.order.paid` | `tenant_id`, `member_user_id`, `pay_amount_fen` (unit: **fen/cents**) | Computes and adds points and growth using tenant ratios and the level multiplier |
| `mall.order.refunded` | `tenant_id`, `member_user_id`, `refund_amount_fen` (unit: **fen/cents**) | Reverses/deducts the corresponding points based on the refund amount |

Calculation formula (`calcEarn`, `amountFen` is the paid amount in fen):

- Reads current tenant settings `member.pointsPerYuan` (points per yuan, default `"1"`) and `member.growthPerYuan` (growth per yuan, default `"1"`), overridable per tenant under "Tenant Settings → Member Settings", minimum `0`.
- `points = floor(amountFen × pointsPerYuan × levelPointsRate / 100)` (where `levelPointsRate` is the member level's `points_rate` multiplier).
- `growth = floor(amountFen × growthPerYuan / 100)` (growth is not multiplied by the points rate).
- Looks up the highest level satisfying `min_growth <= growth` based on accumulated growth (`GetHighestQualifiedMemberLevel`) and promotes/adjusts the level automatically.

:::info How does RLS work for cross-tenant background events?
`mall.order.paid` is published by another process (e.g. the mall service), so consumption does not run inside the HTTP `Tenant` middleware's request context. The `member` event handler **explicitly opens a transaction with RLS bypass (`ctxkey.WithRLSBypass`) and uses the `tenant_id` explicitly provided in the payload** inside that transaction. This is the standard pattern for background jobs/event subscribers handling multi-tenant data (see [Cross-plugin communication](/plugin/communication)).
:::

### 3.3 Ledger entries (`member_ledger`)

Every points/growth change (manual adjustment, order reward, refund clawback, signup bonus) writes a `member_ledger` record containing before/after values or deltas, change type/remark, operator, etc., queryable via `GET /api/member/members/:id/ledger` (reusing the `member:user:detail` permission code).

## 4. Menu placement

The plugin declares 4 menu nodes in `Meta.Menus`:

| code | Name | Type | Parent | route_path | Frontend component |
| --- | --- | --- | --- | --- | --- |
| `member` | Member Center | directory | `settings` | `/settings/member` | (none) |
| `member_list` | Tenant Members | page | `member` | `/member/list` | `/member/list` |
| `member_level` | Member Levels | page | `member` | `/member/level` | `/member/level` |
| `member_account` | Platform Members | page | `platform` | `/platform/members` | `/member/accounts` |

Note that "Platform Members" sits under the `platform` (Platform Administration) subtree: its endpoints are `Platform: true` and generate `member:account:*` buttons under `member_account`, **available only on the platform side and excluded from tenant plans**; "Tenant Members" and "Member Levels" are authorized within tenants via `member:user:*` / `member:level:*` buttons.

## 5. Endpoint inventory

### 5.1 Tenant member and level endpoints (permission-code protected)

| Function | Method | Path | Permission code | Menu |
| --- | --- | --- | --- | --- |
| Paginated member list | GET | `/api/member/members` | `member:user:query` | `member_list` |
| Member detail | GET | `/api/member/members/:id` | `member:user:detail` | `member_list` |
| Create tenant member | POST | `/api/member/members` | `member:user:create` | `member_list` |
| Update tenant member | PUT | `/api/member/members/:id` | `member:user:update` | `member_list` |
| Enable/disable tenant member | PUT | `/api/member/members/:id/enabled` | `member:user:status` | `member_list` |
| Remove tenant member | DELETE | `/api/member/members/:id` | `member:user:delete` | `member_list` |
| Adjust points/growth | POST | `/api/member/members/:id/adjust` | `member:user:adjust` | `member_list` (`AuditAction` `adjust`) |
| Query member ledger | GET | `/api/member/members/:id/ledger` | `member:user:detail` | `member_list` |
| Level list | GET | `/api/member/levels` | `member:level:query` | `member_level` |
| Create level | POST | `/api/member/levels` | `member:level:create` | `member_level` |
| Update level | PUT | `/api/member/levels/:id` | `member:level:update` | `member_level` |
| Enable/disable level | PUT | `/api/member/levels/:id/enabled` | `member:level:status` | `member_level` |
| Set as default level | PUT | `/api/member/levels/:id/default` | `member:level:default` | `member_level` |
| Delete level | DELETE | `/api/member/levels/:id` | `member:level:delete` | `member_level` |

### 5.2 Platform member account endpoints (`Platform: true`, buttons under `member_account`)

| Function | Method | Path | Permission | Audit action (module `member.account`) |
| --- | --- | --- | --- | --- |
| Paginated platform accounts | GET | `/api/member/accounts` | `member:account:query` | Not audited (GET) |
| Create platform member account | POST | `/api/member/accounts` | `member:account:create` | `create` |
| Platform member detail | GET | `/api/member/accounts/:id` | `member:account:detail` | Not audited (GET) |
| Update platform member profile | PUT | `/api/member/accounts/:id` | `member:account:update` | `update` |
| Change mobile number | PUT | `/api/member/accounts/:id/mobile` | `member:account:update` | `update` |
| Enable/disable platform member | PUT | `/api/member/accounts/:id/enabled` | `member:account:status` | `update` |
| Delete platform member account | DELETE | `/api/member/accounts/:id` | `member:account:delete` | `delete` |
| Unbind platform member social identity | DELETE | `/api/member/accounts/:id/social-bindings/:bindingId` | none (super-admin only) | `unbind_oauth` |

The edit drawer no longer shows social bindings; the list still displays read-only binding tags.

## 6. Domain events published by the member plugin

The plugin publishes the following events after its business actions; other plugins can subscribe via `eventbus` (e.g. to integrate a points mall or notifications):

- `member.user_created`: platform member account created
- `member.tenant_joined`: member joined a tenant
- `member.level_changed`: member level changed
- `member.points_changed`: member points/growth changed

## 7. Member plugin error code quick reference

| Business code | HTTP | Error i18n key / meaning |
| --- | --- | --- |
| 40001 | 400 | `errors.member.fields_invalid`: invalid fields (e.g. both points and growth adjusted by 0); `errors.mobile_invalid`: mobile is not a valid mainland China or international number |
| 40002 | 400 | `errors.member.default_level_missing`: no default level configured |
| 40003 | 400 | `errors.member.tenant_required`: missing tenant context |
| 40004 | 400 | `errors.member.level_disabled`: target level is disabled |
| 40401 | 404 | `errors.member.not_found`: member record not found |
| 40402 | 404 | `errors.member.level_not_found`: member level not found |
| 40901 | 409 | `errors.member.duplicate`: duplicate data |
| 40902 | 409 | `errors.member.level_in_use`: level is in use (shares the same numeric code as generic Protected; distinguished by message) |
| 40903 | 409 | `errors.member.insufficient_points`: insufficient points balance |
| 40904 | 409 | `errors.member.mobile_taken`: mobile number already taken |
| 40905 | 409 | `errors.member.level_code_exists`: duplicate level code |
| 40906 | 409 | `errors.member.level_growth_exists`: duplicate minimum growth threshold |
| 40907 | 409 | `errors.member.default_level_conflict`: default level conflict |
| 40908 | 409 | `errors.member.in_use`: resource in use |
| 40909 | 409 | `errors.member.last_login_method`: cannot remove the last login method |
| 40910 | 409 | `errors.member.email_taken`: email already taken |
| 50000 | 500 | `errors.member.failed`: internal processing failure |

Although `member_ledger`, `member_tenant_member`, `member_level` and `member_user` are listed in `Meta.DropTables`, `NoUninstall: true` blocks the uninstall path, so they are never dropped during normal operation. All tables have RLS enabled with `tenant_id` (except `member_user`, the global platform member table; see the plugin's `migrations/001_init.sql` for its structure).
