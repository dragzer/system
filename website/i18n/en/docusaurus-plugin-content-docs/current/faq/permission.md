# Login permissions and plugin issues

This article summarizes login failures, permissions not taking effect, menus not displayed, tenant isolation exceptions, and plugin activation/uninstallation errors.

## 1. Login failure, 401 and infinite refresh loop

### The account password is correct but 40101 / 40105 is returned.

| Business code | meaning | Troubleshooting and resolution |
| --- | --- | --- |
| `40101` | Wrong username or password | Confirm which library is currently connected: The default library of Docker Compose is `dragz_admin` (seed `admin / Dragz123`), and `admin-api.local.yaml` is connected to `dragz_clean_local` by default; if the two libraries are mixed, the account will naturally not exist |
| `40105` | Account unavailable (`errors.account_unavailable`) | Check whether `sys_user.enabled` is false and whether `locked_until` is in the future (continuously entering incorrect passwords triggers a temporary lock, which can wait until the lock expires or the administrator resets/unlocks it in the background) |
| Request full 403 after `must_change_password: true` in the login response | After the password was reset by the administrator, it was marked as mandatory password change. | You can only change the password by adjusting `POST /api/auth/change-password` first; log in again after changing it (at this time, the business code `40302` is normal interception, and the frontend has made a special jump) |

### Token expiration and automatic refresh related error codes

| Business code | frontend behavior | When will it get stuck abnormally? |
| --- | --- | --- |
| `40110` (Access Token expired) | The frontend automatically adjusts `/api/auth/refresh` to refresh and retry the original request (request object mark `_retried` to prevent an infinite loop) | If the browser disables third-party/same-site cookies, or the HTTPS site is configured as `CookieSecure: true` but accessed using HTTP, the `ua_refresh_token` cookie is not written at all → the refresh fails and the login is skipped. Check the Cookie Panel and `Auth.CookieSecure` |
| `40111` (need to log in again) | Trigger login expiration event (default `page` mode jumps to the login page; `'modal'` pop-up window can be configured), deduplication within 2 seconds window | Under multiple tabs, BroadcastChannel `dragz-admin:auth` will request the latest token from the companion tab within the 200ms timeout window; if the old tab session is globally revoked (password change/number blocked), you must log in again |
| `40320` | After the refresh is successful, the frontend executes `window.location.reload()` to re-pull the permission context. | If `40320` continues to return after refreshing, check whether the current account has been deactivated as a member or has been removed from the role under the current tenant. |

### Social login (OAuth) callback failed

- **Prompt that private network addresses or HTTP endpoints are not allowed**: When producing `AllowDevSecrets: false`, the OAuth endpoint must be the public network `https://`, and is not allowed to point to the private network IP; it is only allowed to debug `AllowDevSecrets: true` locally.
- **After the callback, it prompts that `state` is invalid or expired**: OAuth `state` (including PKCE verifier) ​​is stored in the short-term cache/session. Callback after stopping on the authorization page for a long time or cross-browser window callback will be invalid. Just click the login button again to initiate.
- **Callback domain name `redirect_uri` does not match**: The callback address registered in the background of the third-party platform must be exactly the same as `sys_social_provider.callback_url` (including `https`, port and path `/api/auth/oauth/:id/callback`).
- **No permissions after logging in**: Social login is only one of the authentication methods. If a new social identity logs in for the first time without binding an existing account, the account permissions it obtains still depend on the tenant and role assignment.

## 2. Permission codes and buttons do not take effect

### The menu can be seen, but the buttons are missing or the interface reports no permissions.

The button permission of dragz is the `type='button'` row in the menu table. If it is not hard-coded and hidden on the frontend, everything will be fine:

1. Interface side: The route declares `Permission: "xxx:yyy:zzz"`. The backend will verify the current user permission code set for each request (except for super management). The front-end hidden button cannot bypass interface authentication.
2. The front-end button shows and hides using `hasAccessByCodes` to check the current permission code array (note: it does not support the wildcard `'*'`**. Super management also means that the back-end directly issues the full permission code or the corresponding permission. The front-end does not rely on `'*'` matching).
3. You have just checked the button permissions for the role but the page does not respond: re-enter the page or refresh and ensure that `GET /api/auth/codes` returns the latest permission code; when the plugin has just been installed/uninstalled and caused an interface 404, the frontend has a 2-second throttling `plugin-sync` automatic synchronization mechanism, but changing authorization for ordinary roles usually requires re-pulling user permission data.

### Permission code names containing colons cause front-end translation/display exceptions

The front-end i18next is configured with `nsSeparator: false` (because the permission key such as `perm.system:user:create` itself contains `:`). When adding a permission key yourself, follow the `resource:object:action` three-stage formula, complete the translation under the `perm` namespace of `src/locales/zh.json` / `en.json`, and run `pnpm check:i18n` verification.

### The difference between `AnyOf` and `Platform`

- The non-`Platform` interface only checks the permission code: grant the menu/button permissions to the role and save `sys_role_menu`.
- For interfaces marked with **`Platform: true`** (such as user management `/api/system/users`, package management `/api/platform/plans`, member platform account `/api/member/accounts`), even if the tenant administrator role is manually filled with the same permission code, the backend platform identity guard will still reject it. **Do not open platform menus to ordinary tenant roles** - In fact, Boot SQL has moved the platform management menus (`system_user`, `system_menu`, `system_dict`, etc.) to the `platform` directory and removed their packages and non-supermanagement role authorizations.

## 3. The menu does not display, routing 404 or the click menu is blank

### The menu does not appear: check item by item according to the checklist

The sidebar menu must meet all of the following conditions at the same time (all are indispensable):

1. `sys_menu.enabled = TRUE` and `deleted_at IS NULL` (Note: `visible` only controls whether to display, `enabled=FALSE` is directly unavailable; `visible=FALSE` is a "hidden menu but directly accessible", such as the 7 configuration page Tab submenu and execution log).
2. The current user has this menu authorization in `sys_role_menu`, or has the status of super administrator/platform operator.
3. Menu type is not `button` (`type` is `directory` or `page`).
4. **Tenant package boundary (`sys_plan_menu`) allows**: The role authorization interface in non-super-managed tenants only displays menus within the package range. Menus not included in the super-managed/package will be filtered by the package boundary even if the role is granted (see [RBAC and data permissions](/architecture/rbac-datascope) for details).
5. There is a visible submenu under the directory node (`directory`): Empty directory folders will not appear in the sidebar.
6. The plugin menu to which the plugin menu belongs is `enabled = TRUE` in `sys_plugin`, and the plugin has been written to the menu synchronously through startup.

### When I click into the sidebar, I get a white screen or 404, but the backend menu returns.

Description `sys_menu.component` cannot find the corresponding value in the key mapping table of front-end `src/router/page-map.tsx`!

- The front-end dynamic route maps the `component` string of the back-end menu to the real React component, which must be statically declared in `page-map.tsx` in advance (e.g. `'/system/user/index'`, `'/system/plugin/index'`, `'/system/menu/index'`). It does not support arbitrary runtime string dynamic imports.
- Check whether the `component` string returned by the backend is exactly the same as the key in `page-map.tsx` (including leading slashes).
- The current built-in core fixed routing (`/analytics`, `/profile`, `/messages/mine`, `/operations/job-logs`) is processed by the fixed application routing mechanism of `CachedViews.tsx` (`isFixedAppRoute` of `menu-utils.tsx`), and does not use the ordinary `sys_menu` table driver; among them, `/operations/job-logs` is additionally guarded by permission codes such as `system:job-log:query`.

## 4. Data permissions and multi-tenancy "data is missing"

### List can only see partial data (fewer rows than expected)

1. **RLS Tenant Isolation**: Business queries automatically append `tenant_id = app_current_tenant_id()`. Confirm that `tenant_id` in your request context is the tenant you expect (`tenant_id` in JWT determines the context; adjust `POST /api/auth/switch-tenant` and then see if the request carries the newly issued Access Token).
2. **Role data range `data_scope`**: When the role `data_scope` is not "all data", the department/member/position query will be filtered by the user's department or `sys_role_department` custom department set (the department will also bring `ancestors` subtree logic). Check the "Data Permissions" settings of the role to which the member belongs.
3. **`enabled = false`**: When a member is deactivated at `sys_tenant_member.enabled` or `sys_role.enabled`, the tenant identity/role becomes invalid immediately.

### After changing tenants, it prompts that there is no permission or the session is kicked.

- `POST /api/auth/switch-tenant` requires that the target tenant exists for you in `sys_tenant_member` and `enabled = true`, while also `sys_tenant.enabled = true`.
- If the target tenant is in a special grace/deactivation state after the package expires, the subscription status guard may restrict some write operations or login access, check `sys_tenant_subscription.status` and `grace_ends_at`.

## 5. Plugin activation, deactivation and uninstallation issues

### When enabling the plugin, "Permissions do not belong to the menu" or dependency errors are reported.

- **Dependency not enabled**: If `member` declares `DependsOn: ["system"]`, it cannot be enabled when the dependent plugin is not enabled (although `system` is a built-in plugin, the dependency between third-party plugins is the same). First enable upstream plugins in order of dependency topology.
- **Dependency graph circular**: `kernel.Build` / Plugin Center will detect `DependsOn` circular dependency and reject it.
- **Routing permissions cannot be found for `MenuCode` menu**:
  - The button corresponding to the plugin route `Permission` needs to be hung under the page menu pointed to by `MenuCode`. Please make sure that the plugin `Meta.Menus` declares `Code` in the `page` menu consistent with this `MenuCode`, and that the route `MenuCode` is not written incorrectly.
  - If the page row in `sys_menu` is manually deleted after plugin migration (soft deletion of `deleted_at` is not found! Because the index query filters `deleted_at IS NULL`), re-enable the plugin to allow the menu to be rebuilt simultaneously, or restore the accidentally deleted row `deleted_at` to NULL.
- **Menu component mapping test failed**: `TestPluginMenuComponentsMapped` (`plugins/all/pages_test.go`) requires that all plugin-declared menus `Component` have mappings in the host front-end `page-map.tsx`. If the plugin does not have a front-end or does not merge `page-map` through the assembly tool, the test will fail directly; if it is a purely back-end plugin without pages, leave `Meta.Menus` blank (only providing a menuless interface/task), or complete the front-end page and `page-map` entries.

### The plugin is enabled, but the scheduled task or WebSocket is not running.

- The plugin `Start` is only pulled up when "the plugin is in the `enabled = true` state"; if the service does not restart just after the management page is enabled, check whether the plugin `Start` reports an error and writes it to `sys_plugin.last_error`.
- There are two trigger points for the scheduled release of `notice`: Cron task `notice.publish_due` (which relies on the `jobs-runner` process to be online and can consume the `platform` queue) and the 30-second scheduler in the plugin (which requires `ctx.WS != nil` when pushing WebSocket). If `jobs-runner` is not started and the announcement relies on minute-level queue triggering, check the `jobs-runner` container/process health status.

### Will uninstalling the plugin delete tables/data?

- `NoUninstall: true` plugins (such as `member`) calling the uninstall interface will be directly rejected.
- Normal plugin uninstallation mainly deactivates and cleans the hosting menu/button and authorization relationship. It will not automatically execute `DROP TABLE` to clear business data; unless the plugin explicitly declares the uninstall clearing list (`DropTables`). `DropTables` of `notice` is empty, and the announcement core table will not be deleted due to uninstallation.
- Uninstalling at the source code level (completely removing a plugin from the binary) and uninstalling at runtime are two different things: source code removal must simultaneously remove plugin registration code, menu residue cleaning and `page-map` mapping, otherwise an unresolved error will be reported when starting synchronization (see [Independent packaging and delivery](/plugin/package)).

## 6. Login status is not synchronized across tabs

The frontend uses `BroadcastChannel('dragz-admin:auth')` to synchronize between multiple tabs from the same source:
- `setAccessToken` will broadcast new tokens; `adoptAccessToken` (passive adoption when refreshing the interface return packet) will not broadcast repeatedly to avoid broadcast storms.
- The newly opened tab will send `token-request` when it finds that there is no local token, and the old tab will reply `token-reply` within **200ms** (`PEER_TOKEN_TIMEOUT_MS`).
- If a tab clicks to log out, broadcasting `logout` will cause other tabs to log out as well. If you open multiple domain name portals (`localhost:5279` and `127.0.0.1:5279`), they are from different sources, and localStorage and BroadcastChannel are not shared with each other. There will be a phenomenon where one is logged in and the other is not - just use the same domain name to access them.
