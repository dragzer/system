# Plugin contract reference

This article is a complete reference manual for all structure fields and life cycle API behaviors of the backend plugins `Meta`, `Menu`, `TenantSetting`, `AuditEntry`, `Route`, `Migration`. All field definitions are subject to the `server/internal/plugin/plugin.go` and `platform/plugincenter` source codes.

## 1. Detailed explanation of `plugin.Meta` field

| Field | Type | Defaults/Constraints | Detailed description |
| --- | --- | --- | --- |
| `ID` | `string` | **Required**, regular `^[a-z][a-z0-9]{2,15}$` | The unique identifier of the plugin is also used as the directory name, tenant setting key prefix, audit ownership and value of `sys_menu.plugin_id`. Kernel `Build` rejects duplicate IDs |
| `Name` | `string` | It is recommended to fill in | Chinese display name (fallback for the plugin center list); the English name comes from `manifest.json` `nameEn`, which `dzb assemble` writes to `plugin.<id>.name` and is selected per request language |
| `Version` | `string` | It is recommended to follow semver | The plugin declaration version number is displayed in the plugin center; the runtime compatibility check uses `manifest.json` and `engineRange` (when the independent package is assembled) |
| `Description` | `string` | Optional | Chinese description (fallback); the English description comes from `manifest.json` `descriptionEn`, which `dzb assemble` writes to `plugin.<id>.desc` |
| `DependsOn` | `[]string` | Default `nil` | List of dependent plugin IDs. **The kernel will verify that the dependency ID actually exists (rejecting unknown dep), there are no cyclic dependencies (Kahn topological sorting detection loop), and the dependency topology is initialized before this plugin**; when enabled, the dependent plugin is required to be enabled; when a plugin that depends on an unenabled plugin is enabled, non-`Builtin` plugins will be automatically disabled and `last_error` will be recorded |
| `Order` | `int` | Default `0` | **Second-level tie-breaking weight** for topological sibling sorting (first by `DependsOn` topological level, then by `Order` ascending order at the same level, and then by `ID` lexicographic order to ensure certainty). `Order` only determines the initialization sequence and does not express business dependencies. |
| `Menus` | `[]Menu` | Optional | The sidebar menu/directory node declared by the plugin, the platform is responsible for writing `sys_menu` and assigning the auto-increment `id` |
| `DropTables` | `[]string` | Optional | List of table names for physical DROP when uninstalling. It must be a **pure identifier** (a simple table name in the `^[a-z_][a-z0-9_]*$` style, **the schema prefix `public.xxx`, double quotes, backtick marks or semicolons are prohibited**). All DDL is verified before execution. Uninstallation is directly refused if there are illegal characters. If the table has been deleted in the database, it is usually processed with `IF EXISTS`. |
| `AuditModules` | `[]AuditEntry` | Optional | Contributed operation log module code and Chinese and English labels, kernel `Build` verifies the encoding format and uniqueness and checks for conflicts, and starts synchronization to `sys_audit_catalog` |
| `AuditActions` | `[]AuditEntry` | Optional | Contributed operation log action codes and Chinese and English labels, the rules are the same as above |
| `TenantSettings` | `[]TenantSetting` | Optional | The "tenant overridable settings" contributed by the plugin are displayed in "Tenant Center → Tenant Settings" |
| `Builtin` | `bool` | Default `false` | Built-in core plugin tags. `Builtin: true` **cannot be deactivated or uninstalled**. Failure to start migration or enable will directly cause the entire process to fail to start (non-built-in plugins will be automatically disabled and `last_error` will be remembered and the process is allowed to start). Only used by `system` |
| `NoUninstall` | `bool` | Default `false` | Can be deactivated (tables and data preserved), but uninstallation is prohibited. The `member` plugin uses this to protect its member asset table from being DROPed. Note that deactivation itself is not restricted by `NoUninstall` |

## 2. `plugin.Menu` field and synchronization semantics

```go
type Menu struct {
	Code       string // sys_menu.code, the unique key for the entire table business (including core menu)
	ParentCode string // Code of the parent menu; an empty string indicates the top-level menu
	Type       string // "page"(empty string defaults to page) or "directory"
	Name       string // First insert name written to sys_menu.name
	RoutePath  string // Front-end routing path (directory can give grouping paths)
	Component  string // pageMap key in , such as "/member/list";leave directory blank
	Redirect   string // Directory default redirect path (optional)
	Icon       string // Icon name, such as "lucide:contact"
	Sort       int    // Sort number when first inserted
}
```

### Precise rules for menu synchronization (key points to understand)

1. **The platform has the ID, and the statement only gives business keys**: The plugin never specifies `sys_menu.id`, and the platform automatically checks the parent menu ID through `ParentCode` and writes `parent_id` and `plugin_id = Meta.ID`.
2. **Why put declaration instead of migration**: Migration has a checksum freeze - once the migration is written, the menu `name` is misspelled or `id` crashes and it is permanently solidified; while the declarative menu will be realigned **every time it is started and every time the plugin is enabled**, and the configuration can be repaired by changing the declaration in the code.
3. **Fields changed by the administrator are not overwritten**: `Name` and `Sort` are only used when **first inserted**; later, the administrator changes the name, adjusts the order in the menu management, and the plugin restarts and synchronizes** will not overwrite** the administrator's hard work. Structural ownership (`plugin_id`, parent-child ownership, routing and component alignment) is maintained synchronously by the platform.
4. **Uniqueness and Conflicts**: `Code` must not conflict with other surviving lines in the entire `sys_menu` (including the core menu). If the `Code` declared by the plugin is already occupied by another plugin or manual menu, the synchronization will **loudly report an error failure** and will never be silently skipped or preempted.
5. **Component mapping hard check**: Warehouse test `TestPluginMenuComponentsMapped` (`server/plugins/all/pages_test.go`) will scan all non-empty `Component` in each plugin `Meta.Menus` in `all.All()`, requiring the front-end `page-map.tsx` text to contain the string key. Missing writing `page-map` will directly fail the test.
6. **Performance when disabled and enabled**: When the plugin is disabled, the menu to which it belongs is hidden/cropped and no longer appears in the sidebar and `/auth/menus`; when it is re-enabled, the menu structure is restored as declared. When uninstalling a plugin, delete the menu and corresponding authorization association belonging to the plugin.

## 3. Detailed explanation of `plugin.Route` field

```go
type Route struct {
	Method          string
	Path            string
	Public          bool
	Permission      string
	Platform        bool
	AnyOf           []string
	Audit           *bool
	AuditPermission string
	AuditModule     string
	AuditAction     string
	MenuCode        string
	MenuName        string
	RateLimit       int
	Handler         func(ctx *app.Context) http.HandlerFunc
}
```

| Field | Default behavior | Description |
| --- | --- | --- |
| `Method` / `Path` | Required | Such as `http.MethodPost` and `"/api/demo/orders/:id/pay"`; the kernel rejects any duplicate `Method+Path` (routing conflict) between plugins |
| `Public` | `false` (protected) | When it is `true`, the authentication, tenant transaction and permission guard are skipped, and only `Localize → HostTenant → Gate → RateLimit → Handler` is used. The protected chain is `Localize → HostTenant → Gate → Authenticate → Tenant → RateLimit → Audit → Guard → Handler` |
| `Permission` | `""` | A single permission code; when empty and without `AnyOf`, it means **login to access** (protected, but does not block specific permission codes, suitable for scenarios such as personal centers) |
| `AnyOf` | `nil` | Array of permission codes, if any one of them is met, the permission will be released. Participate in permission button synchronization and cross-plugin duplicate code checking with `Permission`’s code |
| `Platform` | `false` | Restrict access to only platform super-management (`is_super_admin` and enabled), and automatically enable RLS bypass. Does not generate a separate button and can be used superimposed with `Permission` |
| `Audit` | `nil` (default audit non-public writing method) | When `nil` is not Public and not GET/HEAD/OPTIONS, the operation log is automatically written; explicit `Audit: &falseBool` can turn off the audit of a specific route (you need to use an auxiliary function to get the pointer, Go cannot directly get the address from the `boolPtr` literal, you can use `func boolPtr(b bool) *bool` in the package) |
| `AuditPermission` | Empty → fall back to `Permission` and then fall back to `AnyOf[0]` | The permission code field value recorded in the audit row (used when multiple permissions share a Handler or you want to archive audit sources in a unified manner) |
| `AuditModule` | Empty → Get the first two segments of the permission code (connected by dots) | Must exist in `sys_audit_catalog` (synchronized from seed, core or `Meta.AuditModules` declaration), the kernel starts to verify non-null validity |
| `AuditAction` | Empty → Take the last section of the permission code, and then degrade to the HTTP method | Must exist in the `sys_audit_catalog` action directory; for non-standard action names, please use `AuditAction` to specify common actions (such as `update`, `execute`) and add `Meta.AuditActions` |
| `MenuCode` | Empty → Remove the last paragraph according to the permission code, replace `-` with `_`, and find the longest matching menu step by step | **Plugins are strongly recommended to be filled in explicitly** because the plugin menu code is often inconsistent with the permission code prefix (for example, permission `member:user:query` matches `MenuCode: "member_list"`) |
| `MenuName` | Empty → Generate Chinese name from permission code according to built-in vocabulary list | Generate the Chinese display name of the button (such as "Adjust Member Points"). Note that `nameperm.Name` is only written when creating/resurrecting or specific logic. Subsequent name changes by the administrator will not be frequently overwritten. |
| `RateLimit` | `0` → Anonymous by default 120 / 600 logins per minute | Request budget limit per minute. Set a positive integer to override the default value, such as `RateLimit: 5` to limit the test sending interface |
| `Handler` | Required | Signature `func(ctx *app.Context) http.HandlerFunc`: Receive the shared context and return the standard handler. `ctx.DB`, `ctx.Redis`, `ctx.Bus`, etc. can be safely read in the closure. |

### Kernel `kernel.Build` intercepts errors for you during startup

- The plugin ID is illegal or repeated; the dependency does not exist or is in a loop;
- Two identical `Method + Path` routes;
- Cross-plugin permission code conflicts (conflict scenarios where the same permission code is repeatedly defined in different business routes/different plugins - `Permission`/`AnyOf` unified inspection);
- Audit directory declaration conflict (inconsistent with the same code declared by `sys_audit_catalog` or another plugin);
- The route for non-public non-GET/HEAD/OPTIONS and `Audit != false` is missing a legal audit module/action statement.

## 4. `plugin.AuditEntry` format constraints

```go
type AuditEntry struct {
	Code string // Module code: lowercase dot format (such as member.user, demo.order); action code: lowercase underline format (such as adjust, publish_batch)
	ZH   string // Chinese display name (used for operation log filtering drop-down)
	EN   string // English display name
}
```

- `Code` is globally unique and cannot conflict or be redefined with the code declared in the core directory or other plugins; once it is stored in `sys_audit_catalog` and referenced in the operation log, it cannot be renamed and defined (the history log needs to remain readable).
- When the plugin `Routes()` declares a custom `AuditModule: "demo.order"`, it must be written to `{Code: "demo.order", ZH: "Demo Orders", EN: "Demo Orders"}` in `Meta.AuditModules` at the same time - `SyncAuditCatalog` will first write it into `sys_audit_catalog` when starting to satisfy the CHECK constraints of the table.

## 5. Detailed explanation of `plugin.TenantSetting` field

```go
type TenantSetting struct {
	Key          string
	Group        string // Group code, empty default equals to plugin ID
	GroupZH       string // Group Chinese title, empty fallback to Meta.Name
	GroupEN       string // Group English title
	NameZH       string // Setting item Chinese name
	NameEN       string // English name of setting item
	RemarkZH     string // Chinese description
	RemarkEN     string // English instructions
	ValueType    string // "string" / "number" / "boolean" / "json"
	DefaultValue string // Default value (stored in string form sys_config.config_value)
	Required     bool   // Is it required (no blank allowed)
	Min          *float64 // Minimum value of numeric type (including bounds, only for ValueType = number)
	Max          *float64 // Maximum value of numeric type (including bounds, only for ValueType = number)
}
```

Rules:

- **`Key` must start with `"<pluginID>."`**: For example, the key of the `member` plugin is called `"member.pointsPerYuan"` (legal), but cannot be called `"pointsPerYuan"` (missing prefix) or `"system.xxx"` (grabbing the core namespace). If the existing key in the core is claimed by the plugin (claimed by the owner), the existing tenant override value will be retained and not cleared.
- `Min` / `Max` is effective in both back-end API verification and front-end form verification (inclusive closed range).
- Synchronization and life cycle: Synchronize into `sys_config` during startup (only for enabled plugins) and installation/activation (`tenant_overridable = true`, `owner_plugin = <plugin ID>`, `plugin_meta` save metadata); hide on the tenant settings page during plugin deactivation; clean up the tenant overlay line when uninstalling the plugin.

## 6. Life cycle API behavior comparison table

The plugin center interface is located at `/api/system/plugins` (all `Platform: true`, exclusive to SuperTube):

| interface | Permission code | Backend logic points | border restrictions |
| --- | --- | --- | --- |
| View plugin list `GET /api/system/plugins` | `system:plugin:query` | Return to the list of registered plugins during compilation + `sys_plugin` status + `installed_at` + number of migrations to be executed (`PendingAll` one-time query statistics) + `last_error` | — |
| Install `POST /api/system/plugins/:id/install` | `system:plugin:install` | Execute migration + write `installed_at` (`Install` method), **without enabling plugins** | If installed, it is idempotent; if the migration fails, an error will be reported and the file will be rolled back. |
| Start and stop `PUT /api/system/plugins/:id/enabled` | `system:plugin:manage` | Request body `{"enabled": true/false}`. Enable: Install before installing → Check that all dependent plugins are enabled → Migrate → Sync menu/button/tenant settings → Update snapshot. Disabled: Mark disabled, crop menu, snapshot propagates copies within 5 seconds | `Builtin` plugin deactivation request is directly rejected; when a plugin is enabled, its `DependsOn` will fail if it has unenabled dependencies. |
| Uninstall `DELETE /api/system/plugins/:id` | `system:plugin:uninstall` | Execute `DropTables` DDL to delete tables → delete plugin menus and role/package associations → delete `sys_plugin_migration` migration accounting and `sys_plugin` records → clean up `owner_plugin` settings and tenant coverage → synchronize memory snapshots | Must be in **Disabled** state; `Builtin` denies; `NoUninstall` denies; `DropTables` contains non-plain identifiers denies. The security boundaries of table structure DDL and cleanup transactions are subject to `plugincenter/service.go` implementation. |

Operation lock: `plugincenter` internally has a **60 second** startup lock for the startup process and a **10 second** mutex lock for the enable/disable switching operation to prevent concurrent clicks or multiple administrators from operating the same plugin at the same time, causing migration reentry.

## 7. `app.Context` fields available for plugins

When writing Handler, Runner or event subscription, you get the common fields on `ctx *app.Context`:

| Field | Type/Description | Usage scenarios |
| --- | --- | --- |
| `ctx.DB` | Running business library connection (role `dragz_app`, NOBYPASSRLS) | Most tenant business reads and writes, used with `store.DBTX(r.Context(), ctx.DB)` |
| `ctx.SchemaDB` | Migration/Owner Connection (Role `dragz_migrate`) | Plugin migration, DDL repair (do not use ordinary business SQL!) |
| `ctx.PlatformDB` | Platform Bypass Connection (role `dragz_platform`, BYPASSRLS) | Platform cross-tenant aggregation (use with caution, do not use ordinary Handler) |
| `ctx.Plugins` | `pluginstate.Runtime` | Query whether the plugin is currently enabled (`notice` background cycle relies on it to achieve deactivation and no work) |
| `ctx.Bus` | `*eventbus.Bus` | In-process cross-plugin publishing/subscribing events (see [Cross-plugin communication](/plugin/communication)) |
| `ctx.WS` | WebSocket Hub (can be nil) | Push real-time messages (`notice` determines `ctx.WS != nil` before starting the pusher) |
| `ctx.Defer(fn)` | Register process exit cleanup callback | The stop function returned by `Runner.Start` is registered here. |
