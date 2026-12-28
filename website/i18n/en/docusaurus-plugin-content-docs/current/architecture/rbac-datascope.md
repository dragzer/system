# RBAC and data permissions

The permission system of dragz can be condensed into one sentence: **The menu button is the permission code, the role check button, Casbin determines the code in the memory, and the data permissions filter rows by role union. **

![RBAC model](/diagrams-en/rbac-model.svg)

## 1. Data model and relationship

| table | function | key column |
| --- | --- | --- |
| `sys_user` | Global login account (unique username across tenants) | `username`, `is_super_admin`, `enabled`, `token_version`, `deleted_at` |
| `sys_tenant_member` | The user's membership within a tenant | `tenant_id`, `user_id`, `department_id`, `is_tenant_admin`, `enabled` |
| `sys_user_role` | Roles owned by the user (with `tenant_id`) | `tenant_id`, `user_id`, `role_id` |
| `sys_role` | Role definition (isolated by tenant) | `code`, `name`, `data_scope` (0~4), `is_system`, `enabled` |
| `sys_menu` | The only carrier of menu tree and permission button | `type` (`directory`/`page`/`button`), `code`, `route_path`, `component`, `plugin_id`, `managed`, `scope` |
| `sys_role_menu` | Menu/button row ID to which role was granted | `tenant_id`, `role_id`, `menu_id` |
| `sys_role_department` | The selected department set when `data_scope = 4` (custom department) | `tenant_id`, `role_id`, `department_id` |

### Comparison with yudao menu model

If you're familiar with Tao Dao or Ruo Yi, it's easy to get started, but there are a few key differences:

| point of comparison | dragz | Common traditional RBAC (Ruoyi/Tao Dao style) |
| --- | --- | --- |
| Where to store button permissions | The row of `type = 'button'` in `sys_menu`, and the column of `code` are the permission codes. | Independent `sys_menu` button type + `perms` field (similar idea) |
| Who created the button | **Mainly declared by the backend routing `Permission` automatic synchronization** (`managed = true`) | The administrator manually adds buttons one by one on the menu page |
| Whether the interface permissions are stored in a separate table | **No**, there is no `sys_api` permission table; `method`/`path` are just reference columns on the button | Some frameworks create additional interface permission tables for URL interception |
| Whether authorization distinguishes tenant domains | Yes, Casbin policy has `dom = tenantID`, roles and user-role relationships have `tenant_id` | Dependent on SaaS implementation |

## 2. Permission code naming and declaration

### Naming convention

- Recommended format: `<module>:<resource>:<action>`, such as `system:user:create`, `system:role:grant`, `member:user:adjust`.
- Platform domain permissions often start with `platform:...`, such as `platform:tenant:query`, `platform:plan:update`.
- Common suffixes for actions: `query` (query/list/details), `create`, `update`, `delete`, `status` (start and stop), `manage` (comprehensive management), `grant` / `grants` (authorization).

### Route declaration method

Three guard granularities are declared through `plugin.Route` in the plugin `Routes()`:

1. **`Permission: "code"`**: A single permission code is required; leaving it blank means **just log in** (such as modifying data in the personal center and taking values in the dictionary by code).
2. **`AnyOf: []string{"codeA", "codeB"}`**: Just meet any of the permission codes. A typical scenario is a cross-page drop-down option interface:
   - `GET /api/system/options/roles` also allows access by `system:role:query` or holders of member management-related permissions - because the member editing pop-up window requires a role drop-down, and the operator may not have the query button on the "Role Management" page.
   - Menu list `GET /api/system/menus` allows `system:menu:query` or `system:role:query` so that tenant administrators have access to the menu tree within the package boundaries when editing the role authorization tree.
3. **`Public: true`**: No login required (login, verification codes, health checks, OAuth callbacks, etc.), skipping the entire Guard.

## 3. Automatic synchronization mechanism of permission buttons

When starting (`RunStartup`), `syncPermissionMenus` will synchronize the route declaration of the enabled plugin to `sys_menu`:

1. **Button attribution page**: Priority is given to `MenuCode` (`sys_menu.code`) explicitly specified on the route; if left blank, it is deduced from the permission code prefix (see `internal/menuperm`). Typical scenarios for explicitly specifying `MenuCode`:
   - The buttons of the notification and announcement plugin are all hung under `system_notice`, even if the audit module or permission prefix is different (for example, `system:notification:test` is also linked to the notification and announcement page through `MenuCode: "system_notice"`, and `MenuName: "Send Test Notification"` is specified);
   - The permission code of the platform tenant interface is `platform:tenant:query`. Use `MenuCode: "platform_tenants"` to access the "Tenant Management" page.
2. **Button name**: `MenuName` is used first; when it is empty, the Chinese label is deduced from the last action of the permission code through `internal/menuperm`. After the first creation, the name changed by the administrator in the menu management will not be overwritten by subsequent synchronization.
3. **`managed` mark**: The automatically synchronized button row `managed = true`. Such rows are hosted by the routing table - administrators can only rename, adjust sorting/visibility, etc. Deleting or altering their core endpoint bindings will be corrected or retired on the next sync. `managed = false`'s manual buttons are completely maintained by the administrator.
4. **`method` / `path` column**: Record the interface method path associated with the button, mainly used for display and information reference, **Real back-end interception is judged according to the permission code**. There is an important convention in the source code (see the note at the bottom of `routes.go`): the drop-down option route (`/options/...`) shared by multiple pages must be appended ** after all the exclusive routes ** declared, because `menuperm` uses the route declared for the first time with a certain permission code as the method/path of the button, and adding it later will not change the associated interface of the existing button to `/options/...`.
5. **Processing when the plugin is deactivated**: The permission button of the deactivated plugin will not be hard deleted, but when querying the role authorization menu tree and calculating user permissions, it will be filtered according to the plugin enabled status; when uninstalling the plugin, the plugin menu and buttons will be completely cleaned.

## 4. Casbin quad memory model

The project's use of Casbin is very lightweight (`internal/pkg/casbinx/enforcer.go`):

```ini
[request_definition]
r = sub, dom, obj, act

[policy_definition]
p = sub, dom, obj, act

[policy_effect]
e = some(where (p.eft == allow))

[matchers]
m = r.sub == p.sub && r.dom == p.dom && r.obj == p.obj && r.act == p.act
```

- `sub` = role ID string; `dom` = tenant ID string; `obj` = permission code string; `act` = fixed `"access"`.
- **Do not use database adapter**: `memoryAdapter`'s Load/Save is all empty implementation, and AutoSave is turned off. The strategy is completely replaced in memory by the database query results (`ReplacePolicies` first `ClearPolicy` and then batch `AddPolicies`). This way Casbin will never write unexpected rules to the database.

### A complete authentication process

1. The request arrives at `requireAnyPermission`: first confirm that the user exists and is `enabled`.
2. If `user.IsSuperAdmin == true`: **Direct release** (super management does not require any role or permission code).
3. Non-supervisory call `ctx.PermissionAllowed(ctx, userID, false, permission)`:
   - First check the Redis short-term cache (prefix `cache:perm:user:`, short TTL, used to speed up the judgment result);
   - If the cache misses, query the user's role ID list of all **enabled states** under the current `tenantID` (`UserRoleIDs`);
   - Call `enforcer.AllowAny(roleIDs, tenantID, code)` for each character; any hit passes and is written back to the cache.
4. All candidate codes are missed and HTTP 403 + business code `40300` is returned.

### Permission consistency across replicas (Epoch broadcast)

If you only refresh the Casbin process after changing permissions locally, the memory Enforcers of other copies will always stay on the old rules. dragz is solved using a version stamp in Redis (`internal/app/authorization.go`):

- `cache:perm:epoch`: Each time `ReloadAuthorization` is called (authorization change, package menu adjustment, AfterCommit hook after plugin startup and shutdown), the current nanosecond timestamp is written to the Redis Key, and this copy `authzEpoch` is updated at the same time and the Enforcer is rebuilt.
- The background coroutine of each copy checks the epoch in Redis every **5 seconds** (`DefaultWatchInterval`): if it finds that the epoch is newer than the one recorded by itself (and is not the one that was just written), it silently executes `reloadPolicies` to rebuild the memory Enforcer and update the locally recorded epoch (no more writing back to Redis to avoid triggering ping-pong reloads between copies).
- In addition, the user role list query itself also has a cache. When changes are made, the relevant cache keys will be cleared to ensure that permission convergence is completed within a watch cycle.

## 5. Data permissions (DataScope)

Function permissions (whether you can click buttons) are determined by Casbin, and data permissions (which rows can be seen) are determined by `sys_role.data_scope`. The encoding is defined in `internal/store/rbac.go`:

| numerical value | constant | meaning |
| --- | --- | --- |
| `0` | `DataScopeAll` | All data |
| `1` | `DataScopeSelf` | Only personal data |
| `2` | `DataScopeDept` | Department data + personal data |
| `3` | `DataScopeDeptAndChildren` | Data of this department and all subordinate departments + personal data |
| `4` | `DataScopeCustom` | Customize the data of the specified department (read `sys_role_department`) |

### Multi-role union algorithm (`ResolveUserDataScope`)

- The user is a super administrator → directly short-circuit `{All: true}`.
- Iterate through the `data_scope` of all **enabled** roles of the user:
  - When `ALL(0)` is encountered, full permissions will be returned immediately;
  - `SELF(1)`: Set `scope.SelfUserID` to yourself;
  - `DEPT(2)`: Not only set `SelfUserID` as yourself, but also add the department ID to the allowed set (source code comments specifically explain: **This department must include the holder himself**, otherwise when members have not filled in the department or the department is deactivated, they will not even be able to see their own details page);
  - `DEPT_AND_CHILDREN(3)`: Use `ListDepartmentAndChildrenIDs` to recursively find out all the sub-departments of this department and add them to the collection, including the person;
  - `CUSTOM(4)`: Find out the department ID configured for this role from `sys_role_department` and add it to the collection.
- If the user **does not have any characters**: return `SELF` (you can only see yourself), and it will never become the default full amount.
- Determine whether the target user is visible (`DataScopeAllowsUser`): `scope.All` or `targetUserID == scope.SelfUserID` passes; otherwise, check whether the target user's department is in the `DepartmentIDs` set.

:::note Where do data permissions take effect?
Data permissions are implemented by the repository layer explicitly applying the `DataScope` filter (in conjunction with SQL queries) when executing member/user related queries; it is not part of the PostgreSQL RLS policy. RLS is responsible for the isolation between tenants, and DataScope is responsible for the visibility range between different departments/personnel within the same tenant.
:::

## 6. Authorization boundaries and safety guardrails

There are several protections built into the source code to prevent administrators from locking themselves out by misoperation (there is a corresponding `*_guard_test.go`):

1. **Package menu boundary**: The role authorization tree of non-super administrators is constrained by the menu range (`sys_plan_menu` / `plan_menu_bound`) bound to the current tenant package, and cannot grant page permissions outside the package; the platform management subtree (`platform`) will never enter the tenant package.
2. **Available scope of role assignment**: When assigning roles without super management, you can only assign roles that you have the authority to grant (to prevent low-privilege users from giving themselves super management roles through member management), see `role_assignable_test.go` and `grant_authority_test.go`.
3. **Last Administrator Protection**: Disabling or deleting the last member/account with administrative rights will be denied (`guard_last_admin_test.go`).
4. **Built-in role protection**: `is_system = true`’s system built-in roles (such as `super_admin` in the seed) are not allowed to be deleted, and the core attributes are protected (return to `CodeProtected` / `40904`).
5. **Permission tree echo does not cross the boundary**: Obtaining role authorization `GET /api/system/roles/:id/grants` and saving authorization will verify the authorization range of the current operator.
