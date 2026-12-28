# Overall architecture

dragz adopts the architecture of **front-end and back-end separation + dual back-end processes + compile-time plugin kernel**. All HTTP capabilities run in the `admin-api` process, and time-consuming and periodic background maintenance tasks are performed by the independent `jobs-runner` process. The two collaborate through PostgreSQL and Redis (Asynq).

![Overall architecture diagram](/diagrams-en/overview-arch.svg)

## 1. Process topology and division of responsibilities

| components | Responsibilities | Not responsible for anything |
| --- | --- | --- |
| `admin-web` (Nginx) | Hosted front-end build product `dist/`, SPA route fallback, reverse proxy `/api` and `/api/ws`, and complete CSP / `frame-ancestors` security header delivery | Does not handle business logic and does not directly connect to the database |
| `admin-api`(Go) | Core and plugin database migration, seed and menu/permission synchronization, HTTP API, JWT authentication and RBAC, RLS transaction opening, WebSocket Hub, Asynq task enqueue | **Does not execute scheduled tasks** (`internal/jobs/service.go` clearly comments: the API process only joins the queue and queries the status) |
| `jobs-runner`(Go) | Cron scheduled scheduling, Redis Leader election to prevent repeated triggering of multiple copies, Asynq consumption, task execution logging, exposure probes and task indicators | **No table structure migration**, must be started after `admin-api` initialization is completed |
| PostgreSQL 16 | Unique persistent storage, RLS row-level isolation, trigger maintenance `tenant_id` and `updated_at`, Advisory Lock (migration and Leader coordination) | — |
| Redis 7.4 | Current limiting fixed window, permission cache and policy epoch, OAuth state backup, verification code answer, WebSocket cross-copy Pub/Sub, Asynq queue | Not as the only persistence layer for business data |

### Why API and task execution need to be split into two processes

1. **Release and expansion decoupling**: API copies can be expanded horizontally according to the number of concurrent requests; task executors can be expanded according to the queue backlog, and Leader election ensures that only one scheduler triggers Cron at the same time.
2. **Fault isolation and graceful shutdown**: `jobs-runner` is configured with `ShutdownTimeoutSeconds` (default 60s). K8s rolling update can leave sufficient finishing time for cleaning tasks in progress without stalling user HTTP requests.
3. **Security Boundary**: The business HTTP Handler only runs within `admin-api`, and the `BYPASSRLS` cross-tenant transactions and object storage credential decryption required for background cleanup tasks only occur inside the task process (`runPlatformScope` for `internal/jobs/handlers.go`).

## 2. Code layering and the iron law of dependency

The code level follows strict one-way dependencies:

```text
plugins/  ──▶  platform/  ──▶  internal/kernel/
   │                                ▲
   └──────────  internal/app Basic contract  ──┘
```

More specifically, three iron laws can be extracted from the codes of `scripts/check-imports.sh` and `internal/kernel`:

### Iron Rule 1: Three layers of one-way dependency, plugins do not reference each other

- `plugins/<id>` cannot import another `plugins/<other>`. The only exceptions are `plugins/all` (which is the only assembly point) and plugins that import their own subpackages.
- `plugins/<id>` (with the exception of the `system` transition) cannot import `internal/httpapi`. When the plugin Handler needs to respond to the envelope, `platform/httpx` is used.
- `platform/*` and `internal/kernel/*` do not allow import `plugins/*` - the kernel is not aware of the existence of any specific plugin.
- Cross-plugin collaboration takes `app.Context.Bus` (`platform/eventbus`) or platform interface.

### Rule 2: The permission code is the menu button

- `Permission: "system:user:create"` in the routing declaration is synchronized to `type = 'button'` and `code = 'system:user:create'` in `sys_menu` at startup.
- Role authorization only maintains `sys_role_menu` (which menu/button IDs are checked) and `sys_role_department` (custom data permission department).
- The Casbin memory strategy is derived from the association of "role → menu button code" and is judged by the `(roleID, tenantID, code, "access")` quadruple.

### Iron rule three: plugin deactivation means 404

- The kernel routing gate (Gate) is placed outside the **authentication middleware**.
- When a request hits a route with a disabled plugin, 404 is returned before JWT validation.
- `cmd/admin-api/main.go` via `rest.WithNotFoundHandler(api.NotFoundHandler(appContext))` Guaranteed: **Unregistered Path** returns the same JSON 404 envelope as **Plugin Disabled**. An anonymous attacker cannot detect which business modules are hidden in the system by comparing 401 and 404.
- The front-end menu is cropped by `plugin_id` when SQL query `/api/auth/menus`, and the page and button for deactivating the plugin disappear simultaneously; the front-end `plugin-sync` logic will also actively refresh the plugin enablement status when receiving a non-public interface 404.

## 3. Go-zero usage boundaries

Although the project is based on go-zero, it is different from the typical `goctl api go -api ...` project:

| go-zero capability | Whether to use | Description |
| --- | --- | --- |
| `rest.RestConf` / `rest.MustNewServer` | Yes | Provide HTTP Server and graceful shutdown life cycle |
| `server.AddRoutes([]rest.Route{...})` | Yes | The kernel directly maps the plugin `plugin.Route` to `rest.Route` registration, and the path parameter syntax is go-zero's `:id` |
| `core/conf` + `conf.UseEnv()` | Yes | YAML configuration parsing and environment variable coverage |
| `core/logx` | Yes | Structured log, routing processing chain injects `plugin` field through `logx.ContextWithFields` |
| `core/stores/redis` | Yes | Unified Redis client (current limiting, caching, verification code, etc.) |
| goctl `.api` file and code generation | **No** | The routing contract is declared by `internal/plugin.Route` and `openapi.json` is generated from the registry by `cmd/gen-api` |

This usage puts routing metadata (`Permission`, `Audit`, `RateLimit`, `Platform`) and Handler in the same Go structure declaration, avoiding the problem of `.api` files being out of sync with handwritten permission annotations.

## 4. Two main links: request and background task

### HTTP request link (simplified)

```text
Browser Axios (baseURL = /api)
   → Nginx reverse proxy (or Vite dev proxy)
   → go-zero rest.Server
   → Metrics + securityHeaders(All responses add headers such as nosniff / SAMEORIGIN)
   → Localize → HostTenant → Gate
   → [public route] RateLimit → Handler
   → [Protected routing] Authenticate → Tenant (opens transaction + RLS) → RateLimit → Audit → Guard → Handler
   → Handler Internal logic / store → DBTX(ctx) reuses the current request transaction
   → Tenant Middleware decides Commit or Rollback → AfterCommit hook (permission cache reload, etc.)
```

For detailed middleware sequence, see [Request processing chain and transactions](/architecture/request-pipeline).

### Background task link

```text
"Manual execution" / Cron fires
   → admin-api enqueues Asynq tasks (manual) or jobs-runner Leader registers PeriodicTask (scheduled)
   → Redis Asynq platform Queue
   → jobs-runner Asynq Server consumption
   → HandlerAllowed(handler) Whitelist verification (prohibits the execution of any function name)
   → Executor.ExecuteOnce: Write to sys_scheduled_job_log (start time)
   → Executes SQL under timeout context and BYPASSRLS platform transaction
   → Update finished_at / success / output (truncated to 64KiB) / error_message (truncated to 4000 characters)
```

See [Complete solution to scheduled tasks](/backend/jobs) for details.

## 5. Startup sequence panorama

`admin-api` startup is not simply listening to the port, the sequence is very critical (`api/register.go`):

1. `config.Config.Validate()` Verify driver and key.
2. `app.NewContext` opens three database connections (merged or independent according to DSN configuration), connects to Redis, initializes SecretBox / TokenManager / Mail / SMS / Task Enqueuing Client / Translator / Memory Casbin / WS Hub; if `sys_user` is empty, create a boot administrator.
3. `kernel.Build(all.All())` builds the registry: verification of plugin ID, dependency topology sorting, routing deduplication, permission ownership deduplication, audit directory merging and audit contract verification (any failure will directly panic and exit).
4. `plugincenter.New` and `RunStartup`: After obtaining PostgreSQL Advisory Lock, perform core migration, bootstrap SQL, seed, audit directory synchronization, plugin directory synchronization, migration of enabled plugins, menu synchronization, permission button synchronization, and finally refresh the plugin enablement status memory snapshot.
5. The plugin `Start(ctx)` that implements the `plugin.Runner` interface is called in sequence (such as notice's expiration deliverer), and the returned stop function is registered to `ctx.Defer`.
6. Start the background coroutine: 5-second plugin snapshot watch, 5-second permission epoch watch.
7. `ctx.ReloadAuthorization(startupCtx)` loads the full Casbin policy from the database (it has not started receiving traffic yet).
8. `kernel.Register` hangs all routes and Hooks on go-zero Server, and `server.Start()` starts external services.

After understanding this sequence, many phenomena can be easily explained: **Why is the newly compiled plugin not migrated? ** Because it is disabled by default in the database, startup only runs migrations for enabled plugins; ** Why might the report not exist if `jobs-runner` is started first? ** Because the table is created in `RunStartup` of `admin-api`.
