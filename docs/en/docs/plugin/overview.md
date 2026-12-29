# Overview of plugin system

dragz adopts the plugin model of **registration during compilation + start and stop during runtime**. It draws on the module boundaries of traditional single application plugins and the life cycle management of SaaS plugin centers, but deliberately avoids the security and performance uncertainties caused by dynamically loading `.so` or remote scripts at runtime.

![Plugin life cycle](/diagrams-en/plugin-lifecycle.svg)

## 1. Core design philosophy: compile into binary, runtime switch

Summarize this plugin model in one sentence:

> The plugin distributes the source code in a delivery package (zip or GitHub repository); during the **build period**, it merges the host's `server/plugins/<id>` and the front-end page directory through `dzb assemble`, and then compiles **the same Go binary** and **the same front-end SPA package**. Runtime enablement/disablement is managed by `platform/plugincenter`, and there is no runtime hot-loading of binaries.

Why choose this model?

1. **Strong type compilation guarantee**: The plugin Handler directly calls the host's `app.Context`, `httpx`, and database driver. The Go compiler can find that the interface signature is incompatible during the build period, instead of `plugin.Open` reporting a symbol error after running online.
2. **RLS and audit contracts can be statically verified**: Kernel `kernel.Build` can enumerate all routes to check permission conflicts, menu ownership, and audit directory contracts when the process starts.
3. **Multi-copy safe convergence**: To start and stop during the running period, you only need to change the database `sys_plugin.enabled`. All `admin-api` copies automatically converge the routing 404 switch and menu tree through scheduled Watch database snapshots (default interval **5 seconds**), without restarting the container.

## 2. Relationship with the two dimensions of “independent package delivery”

There are two sources when developing the dragz plugin, and the final running form is exactly the same:

| Dimensions | Core built-in plugin (`system`) | Official business/third-party plugins (such as `member`, `notice`) |
| --- | --- | --- |
| Source code location | Located directly in this warehouse `server/plugins/system/` | Independent repository (`dragzer/member`, `dragzer/notice`, etc.) or independent zip package containing `manifest.json` + `server/` + `admin/` |
| Enter the main project mode | Developed directly in the core warehouse and registered at `server/plugins/all/all.go` | Before building, execute `dzb assemble -workspace <staging> -repo ...` or `-dir ...` / `-zip ...` in the staging tree. CLI copies `server/plugins/<id>` and front-end pages and automatically patches them. |
| `manifest.json` | The core does not need | The delivery contract (verification version, engineRange, dependencies, component list) will also be reflected in `Meta()` of `plugin.go` after integration; `manifest.json` will not be read during runtime to determine whether it can be started. |
| Start, stop and uninstall during runtime | Go `sys_plugin` table with `plugincenter` life cycle logic | exactly the same |

## 3. Three-layer contract interface

The backend contract is defined in `internal/plugin/plugin.go` (pure declaration, the plugin only declares and does not actively adjust the framework):

```go
// Minimum Contract: All plugins must implement
type Plugin interface {
	Meta() Meta
	Routes() []Route
}

// Optional capability: collection through type assertion, implemented on demand
type Migrator interface {
	Migrations() []Migration
}

type Runner interface {
	Start(ctx *app.Context) func()
}
```

### 3.1 Required implementation: `Plugin`

- `Meta() Meta`: declare ID, name, version, dependencies, menu, list of tables to be deleted when uninstalling, audit directory items, tenant setting items, whether it is built-in (`Builtin`), and whether uninstallation is prohibited (`NoUninstall`). See [Plugin contract reference](/plugin/contract) for details.
- `Routes() []Route`: Returns all HTTP routing statements of the plugin (method, path, permission code, whether it is public, whether it is Platform, current limit, audit, Handler factory function). These routes uniformly return 404 when the plugin is disabled.

### 3.2 Optional capabilities: `Migrator`

After `Migrations() []Migration` is implemented, when the plugin is enabled/installed, the migration engine `platform/migrate` will execute unapplied SQL files in `Version` lexicographic order, and record the version and SHA-256 checksum into `sys_plugin_migration` (migration and accounting are submitted in the same transaction). If the content of the applied file is modified and the checksum changes, `ErrChecksumMismatch` will be returned and failed to close. See [Plugin database migration](/plugin/migration) for details.

### 3.3 Optional capabilities: `Runner`

After implementing `Start(ctx *app.Context) func()`:

- It is called once after the plugin runtime initialization is completed (the `ctx.Plugins` snapshot is ready and the route is mounted);
- Suitable for: subscribing to the event bus (such as `member` subscribing to order events), starting a periodic deliverer (such as `notice`'s expiration announcement cycle), claiming historical legacy menu ownership (`adoptLegacyMenu` of `notice`);
- **`Start` itself must not block**: work that requires continuous looping must be run in the internal `go func()` or ticker goroutine;
- The returned `func()` is the **stop function**, and the framework will register to `app.Context.Defer` to be called when the process exits/cleans up; if `nil` is returned, it means that there are no resources that require additional stopping (for example, only the synchronous event bus is subscribed).
- Note: After `Start` is called once, the plugin is "disabled → reactivated"** and `Start` will not be called again**. Therefore, the background loop must check the activation status of the plugin in `ctx.Plugins` before working (the 30-second delivery loop of `notice` has a built-in activation status check, and it will automatically and silently skip when deactivated).

## 4. Plugin ID naming rules and menu ownership

- **ID Regular**: `^[a-z][a-z0-9]{2,15}$` (function `plugin.ValidID` is uniformly used for kernel, database and API verification).
  - The first character must be a lowercase letter `a-z`; subsequent characters can only be **lowercase letters or numbers**;
  - **Total length 3–16 bits**;
  - **No underscores, hyphens or capital letters**! For example, `crm` (3 digits are legal), `crm2` (valid), `my_shop` (with underscore, **illegal**), `crm-x` (with hyphen, **illegal**), `ab` (length 2, **illegal**).
- **Multiple identities of IDs**: The plugin ID is simultaneously the directory name (`server/plugins/<id>`), the recommended prefix for the database table (such as `<id>_...`), the tenant setting key namespace prefix (`<id>.xxx`), and the permission button ownership plugin ID (`sys_menu.plugin_id`).
- **Menu ownership**: `Meta.Menus` declares the menu, `ParentCode` points to the existing menu code (either core or plugin menu), `plugin_id` is automatically set as the plugin ID by the platform. The platform uses SQL to trim its menu when the plugin is disabled and restored when it is enabled; see [Plugin contract reference](/plugin/contract) for specific synchronization rules.

## 5. The boundary between plugins and core (Imports discipline)

`scripts/check-imports.sh` Hard requirements:

- Plugins cannot import other plugins (except the `plugins/all` assembly package);
- Except for `plugins/system` (a special case during the P0 transition period), plugins cannot import `internal/httpapi`;
- `platform` and `kernel` cannot import `plugins/*`.

Plugin standards can rely on packages (`allowedImportPrefixes` of the core warehouse `server/contracts/engine.json` lists the whitelist prefix, and `schemas/engine.json` of `dragzer/build` synchronizes with it):

- `dragz-admin/server/internal/plugin` (contract structure and interface)
- `dragz-admin/server/internal/app` (`app.Context` shared context)
- `dragz-admin/server/platform/eventbus` (cross-plugin event bus)
- `dragz-admin/server/platform/httpx`, `dragz-admin/server/platform/oauth` (third-party login provider contract and security primitives), `internal/store`, `internal/jobs`, `internal/pluginstate`, `internal/auditlog`, `internal/pkg/{ctxkey,errors}`, `server/migrations` and other host public packages

In addition, the actual development of plugins also **commonly uses** the platform's public capabilities and internal base packages (because they do not belong to `plugins/*` and refer to each other):

- `dragz-admin/server/platform/httpx` (`httpx.OK`, `httpx.Fail`, `httpx.Decode` and other unified response encapsulation - **must use it, do not write non-standard JSON to ResponseWriter yourself**)
- `dragz-admin/server/internal/store` (`DBTX`, shared Repository method, `*store.DB`, etc.)
- `dragz-admin/server/internal/pkg/ctxkey`, `errors`, `i18n` (context value, error mapping, delayed localization message)
- The standard library and the third-party libraries already in `go.mod` (additional third-party dependencies need to be declared in `goRequires` of `manifest.json`, see [Independent packaging and delivery](/plugin/package))

The `AllowedImportPrefixes` comment also clearly states that it is "documentation + assembly period guidance list", and the hard isolation is guaranteed by the review that `check-imports.sh` and the plugin do not import each other.

## 6. A quick overview of built-in and official plugins (the best material for understanding official templates)

| plugin | Directory | special attributes | declared capabilities | Which template did you study? |
| --- | --- | --- | --- | --- |
| `system` | `server/plugins/system` | `Builtin: true` (cannot be deactivated or uninstalled) | `Routes()` directly returns `httpapi.Routes()` (all core routes) | Understand how the core is integrated into the plugin framework for unified management |
| `notice` | `dragzer/notice` warehouse (falls into `server/plugins/notice` after assembly) | `DependsOn: ["system"]`, `Order: 100`, `Jobber` (`notice.publish_due`) | Announcement/inbox routing, `Meta.Menus` (claim `system_notice`), `TenantSettings` (revoke time limit), `Migrations` (claim menu SQL), `Runner.Start` (claim menu + 30s announcement loop) | Official demonstration of "How to strip core functions into pluggable plugins" |
| `member` | `dragzer/member` warehouse (falls into `server/plugins/member` after assembly) | `DependsOn: ["system"]`, `NoUninstall: true`, `Order: 200`, 4 real business tables | Member/level/platform membership routing (including `Platform: true` platform interface), 4 menus, 2 tenant settings, 3 audit modules + `adjust` audit action, `Migrations` (4 tables + index), `Runner.Start` (subscription order event) | A complete demonstration of "including own tables, platform side + tenant side two-tier model, and cross-plugin event linkage" |

The official business plugin has been moved out of this warehouse: it is recommended to read through `dragzer/member` and `server/plugin.go` in the `dragzer/notice` warehouse (`server/plugins/<id>/plugin.go` located in staging after assembly) before starting.

## 7. Next step

- If you want to run through the first plugin in 10 minutes: directly read [Get started quickly with plugin development](/plugin/quickstart) and use `dzb new-plugin` to generate scaffolding with one click.
- Deliver to others or reuse across multiple projects: Read [Independent packaging and delivery](/plugin/package) to learn about the entire process of `manifest.json`, `dzb pack`, and `dzb assemble`.
