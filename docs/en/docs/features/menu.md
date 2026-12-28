# Menu management

Menu management maintains the navigation tree and permission button resource table (`sys_menu`) of the entire system. `sys_menu` is a table that simultaneously accommodates three faces: directory, page, and button (distinguished by `type`). The `code` of the permission button is the permission code used for back-end authentication.

- **Menu**: Platform Management → Menu Management (code: `system_menu`, `route_path = /platform/menus`, component `/system/menu/index`)
- **Visible range**: The addition, modification, start/stop, show/hide, and deletion of menus are all marked with `Platform: true`, which belongs to the platform's super management capabilities; tenant administrators can only **read** the menu tree within the allowed range of the package in the role authorization pop-up window.

## 1. Three node types

| `type` | meaning | Key fields | Whether to participate in interface authentication |
| --- | --- | --- | --- |
| `directory` | Table of Contents (Sidebar Grouping) | `name`, `route_path` (such as `/settings`), `redirect`, `icon`, `sort` | No |
| `page` | Page menu | `name`, `route_path`, `component` (key of `pageMap`), `redirect`, `icon` | No direct authentication, but button permission to mount the parent node |
| `button` | Button/Authority Point | `code` (i.e. permission code), `name`, `method`, `path` | **Yes**, Casbin’s `obj` is the `code` of this line |

:::info `method` / `path` fields on routed interfaces are informational
For the synchronously generated button row, `sys_menu.method` and `sys_menu.path` record its corresponding HTTP method and backend routing path (used for list display and audit tags), but **permission verification only looks at the permission code string itself**. When the same permission code is configured on multiple routes, the front-end route guard and Casbin recognize both `code`.
:::

## 2. The difference between `enabled` and `visible`

This is the most confusing pair of switches for newbies:

- **`enabled = false` (disabled)**: This menu resource is invalid. For directories/pages, they will not appear in the delivered accessible menu tree (`GET /api/auth/menus`); for plugin menus, they will be processed in conjunction when the plugin is deactivated. Deactivating the button affects the authorization tree check.
- **`visible = false` (hidden)**: The function itself is available normally, but it is not displayed in the left menu bar**. The routing address can still be accessed directly (as long as the role has the corresponding permissions), and the button permissions are still hung under the page node as usual.

A typical application is to guide SQL to automatically create 7 configuration page submenus (`system_config_website`, `system_config_mail`, etc.). Their `visible` are all `FALSE`. Their function is to respectively inherit the button permission codes of the 7 configuration Tabs without polluting the sidebar.

## 3. Routing table hosting and manual menu (`managed` field)

| Source | `managed` | `plugin_id` | Who can change |
| --- | --- | --- | --- |
| Buttons generated synchronously by code routing | `TRUE` | The plugin ID (the core is `system`) | Start synchronization with `code`, `method`, `path`, and parent nodes; the administrator can change the name, sorting, and status |
| The administrator can create a new one manually in the menu management | `FALSE` | empty string | Fully maintained by administrators, starting a sync will **never** soft delete it just because it's not in the routing table |
| Menu declared by plugin `Meta.Menus` | All plugins | Plugin ID | `name`/`sort` declared for the first time; subsequent name changes/sequencing by the administrator will not be overwritten, but the attribution and routing structures are managed synchronously by the plugin |

**Encoding rules for manually creating menus**: `validateMenu` will verify the encoding and scope; if the code is not explicitly specified, it can be deduced by `store.MenuCodeFromRoutePath(routePath, name)` based on the routing path. The page type must provide legal `route_path` (error codes such as `errors.menu_code_scope_missing` in `rbac.go` will be returned when verification fails).

## 4. Interface list

| Operation | method | path | Permission requirements | Description |
| --- | --- | --- | --- | --- |
| Menu resource list/tree | GET | `/api/system/menus` | `AnyOf: system:menu:query` or `system:role:query` | The super manager gets the full amount; the ordinary role management caller gets the subtree constrained by the package boundary. |
| New menu | POST | `/api/system/menus` | `Platform` + `system:menu:manage` | After new creation `managed = FALSE` |
| Modify menu | PUT | `/api/system/menus/:id` | `Platform` + `system:menu:update` |  |
| Start/stop menu | PUT | `/api/system/menus/:id/enabled` | `Platform` + `system:menu:status` | Request body `{ "enabled": true/false }` |
| Show and hide menu | PUT | `/api/system/menus/:id/visible` | `Platform` + `system:menu:visible` | Request body `{ "visible": true/false }` |
| delete menu | DELETE | `/api/system/menus/:id` | `Platform` + `system:menu:delete` | Soft deletion (`deleted_at`); subject to hierarchical constraints when there are child nodes |

:::warning Do not manually create a new button with the same name as an existing permission code
`sys_menu.code` has a unique constraint (`uk_menu_code`) on the surviving row. If you manually create a button with the same permission code as the route, starting the synchronization `Revive` for a line less than `managed=TRUE` and then executing `Insert` will trigger a conflict and return `ErrMenuCodeTaken`, causing the startup to fail. Please use independent coding for manual buttons and use them correctly through `AnyOf` or role authorization.
:::

## 5. How to consume the menu on the frontend

1. After logging in, the front-end requests `GET /api/auth/menus` to get the tree menu visible to the current user (`enabled` and filtered by role and package).
2. Exactly match the component via `pageMap[menu.component]` (the `component` field starts with `/`, such as `/system/user/index`, and must be exactly the same as the key in `frontend/admin/src/router/page-map.tsx`).
3. When the component cannot be matched, the `UnknownComponentPage` bottom page is rendered instead of a white screen.
4. Filter out `visible = false` nodes when rendering the sidebar.

See [Routing and menu driven](/frontend/routing-menu) for the detailed mechanism.
