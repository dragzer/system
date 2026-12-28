# role management

Role management is responsible for allocating permissions within the tenant: checking menus and buttons for roles, and setting data permission ranges (DataScope). Role and permission data is stored under the tenant dimension (`sys_role` with `tenant_id` and RLS enabled).

- **Menu**: Tenant Center → Role Management (code: `system_role`, `route_path = /settings/roles`, component `/system/role/index`)
- **Backend source code**: `backend/internal/httpapi/rbac.go`, `internal/store/rbac.go`, `internal/menuperm`

## 1. Core Rules

### 1.1 Role encoding and built-in protection

| Field | Description |
| --- | --- |
| `name` | Role display name, such as "Operations Specialist" |
| `code` | Role code, unique within the same tenant (unique index `uk_role_code (tenant_id, code)`) |
| `data_scope` | Data permission range, value `0`–`4`, see below |
| `enabled` | After deactivation, users will no longer obtain permissions through this role (both the authentication and authorization trees filter the deactivated role) |
| `is_system` / built-in marker | Built-in roles (such as `super_admin`) are protected: deletion, deactivation or unauthorized modification of codes will be rejected (return business code `40904 Protected`) |
| `sort` / `remark` | Sorting and notes |

### 1.2 Authorization boundaries: A role cannot grant permissions that it does not have.

The system enforces two anti-violation rules:

1. **Package Menu Boundary (`sys_plan_menu`)**: The role authorization tree can only be selected from the menu set included in the current tenant subscription package. Even if an administrator manually constructs a `menuIds` submission, menus outside of `sys_plan_menu` will be filtered or rejected. The `platform` (Platform Management) subtree is explicitly excluded from the package by bootstrap SQL.
2. **Authorizer scope (authority guard)**: When a non-supervisory user assigns a role to a user or saves role authorization, the backend verifies its own permissions/role scope to prevent privilege escalation by modifying the role or adding itself to a high-authority role.
3. **Last-admin protection**: If an operation will remove or deactivate a role, causing the target member to lose the last effective management role, the backend will reject the operation to prevent tenants from locking themselves out.

### 1.3 Authorization preservation and immediate effect

Save role authorization (`PUT /api/system/roles/:id/grants`) overwriting `sys_role_menu` with data permission scope in a transaction, after submission:

- Trigger permission cache cleaning (cache keys such as Redis `cache:perm:user:*` are invalid);
- Increment Redis `cache:perm:epoch`, other API replicas detect epoch changes and rebuild the Casbin memory policy within a watch period of up to **5 seconds** without restarting the service.

## 2. Five types of data permissions (DataScope)

| value | Constant meaning | included data range |
| --- | --- | --- |
| `0` | ALL (all data permissions) | All data under the current tenant (no longer narrowed by department/creator) |
| `1` | SELF (personal data only) | Only data created by or attributed to the current user; **The bottom line when there is no valid role is also SELF** |
| `2` | DEPT (department data) | Contains data of **person + department** |
| `3` | DEPT_AND_CHILDREN (this department and below) | Contains the data of **myself + this department + recursive subordinate departments** (note that it also includes the person) |
| `4` | CUSTOM (custom department) | Contains the person + the set of departments checked in the role-department relationship table `sys_role_department` |

**Multiple role union rules**: When a user has multiple roles, his data permissions are the **union** (not the intersection) of each role scope. For example, role A is SELF and role B is CUSTOM (check the finance department). After merging, you can see personal data and finance department data.

## 3. Permission code and button synchronization mechanism

The permission code (such as `system:user:create`) is `code` for row `type = 'button'` in the `sys_menu` table. The button is not written by the SQL seed, but is automatically synchronized by `SyncPermissionMenus` according to the compile-time routing table every time `admin-api` starts:

- **Unique source**: `Permission` (single code) and `AnyOf` (any code array) in the routing statement will be collected as buttons.
- **Official page (`parent_id`)**: Route `MenuCode` first; if not specified, it is deduced according to the permission code segment - remove the last action code, replace the hyphen with an underscore, and then find the longest matching menu `code` step by step. For example, `system:login-log:query` deduces `system_login_log`, `system:dict:item:create` successively tries `system_dict_item` (which does not exist) and then falls to `system_dict`.
- **Deterministic**: When a permission code is referenced by multiple routes (such as a shared drop-down option interface), only **one** button is generated, and `method`/`path` takes the **first declared** route. Therefore the shared options interface is always appended to the end of `routes.go`.
- **Button name**: `MenuName` is used first when it is not empty; otherwise it is automatically generated according to the built-in action vocabulary (`create`→Add, `update`→Modify, `query`→Query, `status`→Status, etc.).
- **Inherited authorization (`GrantFrom`)**: If a fine-grained permission code is split from an old shared permission code (`splitGrantSources` table declaration), the `sys_role_menu` and `sys_plan_menu` authorizations of the source button will be automatically copied when the button row is inserted for the first time to avoid the old role suddenly losing permissions. Subsequent manual withdrawal of permissions will not be restored after restarting.
- **Delete and Resurrection**: The `managed = TRUE` button that is no longer declared in the routing table will be **soft deleted** (the `sys_role_menu` line will be left unchanged). After the routing is restored, the soft deleted line will be resurrected and the original authorization will be retained; the `managed = FALSE` button manually created by the administrator will not be automatically cleared.

Button names, sorting, start and stop are allowed to be modified by administrators in menu management; `code`, `method`, `path`, `parent_id` are owned by startup synchronization.

## 4. Interface list

| Operation | method | path | Permission code | Description |
| --- | --- | --- | --- | --- |
| role list | GET | `/api/system/roles` | `system:role:query` | Support paging/filtering |
| Add new role | POST | `/api/system/roles` | `system:role:create` |  |
| Modify role | PUT | `/api/system/roles/:id` | `system:role:update` | Including name, data permissions, etc. |
| Start and stop roles | PUT | `/api/system/roles/:id/enabled` | `system:role:status` |  |
| Delete role | DELETE | `/api/system/roles/:id` | `system:role:delete` | Subject to built-in role protection and member association verification |
| View role authorization | GET | `/api/system/roles/:id/grants` | `system:role:grants` | Return `menuIds`, `dataScope`, etc. |
| Save role authorization | PUT | `/api/system/roles/:id/grants` | `system:role:grant` | Save the menu/button and data range, and refresh the permission cache after the transaction is submitted. |
| Role drop-down options | GET | `/api/system/options/roles` | `AnyOf` multi-code sharing | For member management and other pages to drop down to select roles (see the table below for description) |

Shared drop-down interface description: `/api/system/options/departments`, `positions`, `roles` and `/api/tenant/options/members` use `AnyOf` to allow button access to multiple related pages, so that users of "Member Management" can get the role drop-down list in the role assignment pop-up window even if they do not have query permissions on the "Role Management" page.

## 5. Related reading

- Permissions model, Casbin quads, and cache convergence details: [RBAC and data permissions](/architecture/rbac-datascope)
- Frontend button visibility and `hasAccessByCodes`: [Front-end permissions and internationalization](/frontend/permission-i18n)
