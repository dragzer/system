# Departments and positions

Department (`sys_department`) and position (`sys_position`) are the basic data of the organizational structure within the tenant. In addition to being used for administrative organization display, the department tree also directly serves **role data permissions** (DataScope `2`/`3`/`4`) and member attribution.

- **Menu**: Department management is located in the "Tenant Center" (`/settings/departments`), and position management is located in the "Tenant Center" (`/settings/positions`)
- **Multi-tenant isolation**: Both tables have `tenant_id` and PostgreSQL RLS forced isolation is enabled. The current tenant is automatically restricted when requesting reading and writing within the `Tenant` transaction.

## 1. Department management

### 1.1 Data structure and constraints

| Field | Description |
| --- | --- |
| `parent_id` | Parent department ID, top level is `0` |
| `name` | Department name |
| `code` | Department code (within tenant) |
| `leader_user_id` / person in charge | Responsible person (taken from this tenant member candidate list) |
| `sort` | Sort by peers |
| `enabled` | Enabled state, will not participate in normal business drop-down selection after deactivated |
| `tenant_id` | The tenant it belongs to is filled in by the `app_fill_tenant_id()` trigger. It is forbidden to set the parent across tenants. |

Key constraints:

- **Parent Same Tenant Verification**: When modifying a department or moving a node, the backend will verify that the department pointed to by `parent_id` belongs to the current tenant (there is also a `uk_department_tenant_id (tenant_id, id)` composite unique index on the database to support referential integrity). Prevent hanging to other tenant nodes by constructing `parent_id`.
- **Anti-loop hooking**: You cannot move departments to yourself or your descendant nodes.
- **Delete Protection**: When there are sub-departments or there are still associated references, the deletion operation is restricted; deletion is a soft deletion.

### 1.2 Interface list

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Department list (tree) | GET | `/api/system/departments` | `system:department:query` |
| Add new department | POST | `/api/system/departments` | `system:department:create` |
| Modify department | PUT | `/api/system/departments/:id` | `system:department:update` |
| start/stop department | PUT | `/api/system/departments/:id/enabled` | `system:department:status` |
| Delete department | DELETE | `/api/system/departments/:id` | `system:department:delete` |

Cross-page drop-down option: `GET /api/system/options/departments` supports `AnyOf` multi-code access (any one of `system:department:query`, `system:role:query`, `system:role:update`, `system:role:grant`, `system:role:grants`, `system:member:query`, `system:member:invite`, `system:member:update`). The role authorization pop-up window calls it when selecting a department for data permissions or selecting a department for member management without accidentally hitting the "button not declared" problem.

## 2. Position management

Positions are lightweight job labels that are decoupled from departments (a member can hold the position of "front-end engineer" in department A).

| Field | Description |
| --- | --- |
| `name` | Job title, such as "Product Manager" |
| `code` | Position code |
| `sort` | sort value |
| `enabled` | Enabled status |
| `remark` | Remarks |

Positions and users are connected through the many-to-many association table **`sys_user_position`** (one member can have multiple positions). The position ID collection submitted when modifying members will be synchronized to this table.

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Job list | GET | `/api/system/positions` | `system:position:query` |
| New positions | POST | `/api/system/positions` | `system:position:create` |
| Modify position | PUT | `/api/system/positions/:id` | `system:position:update` |
| Start and stop positions | PUT | `/api/system/positions/:id/enabled` | `system:position:status` |
| Delete position | DELETE | `/api/system/positions/:id` | `system:position:delete` |

Cross-page drop-down option: `GET /api/system/options/positions` allows access by any permission of `system:position:query`, `system:member:query`, `system:member:invite`, `system:member:update`.

## 3. Linkage in other modules

- **Role Management**: When `data_scope = 4` (customized department), the selected department is written to `sys_role_department`; when `data_scope = 2`/`3` is running, the department subtree is dynamically calculated according to the department to which the user belongs.
- **Member Management**: Adjusting the department and position of a member is completed in the "Tenant User" editing pop-up window. For the interface, see [Members and invitations](/features/member-invite).
- **Announcement Audience**: When the `notice` plugin selects announcement recipients by department, the department tree data is reused internally; the announcement page does not need to open an additional user management interface to the announcement administrator (see `/api/system/notice-targets` dedicated to `notice`).
