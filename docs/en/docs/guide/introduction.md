# Project introduction

`dragz` is a plugin, multi-tenant enterprise backend base, with the backend based on Go + go-zero + PostgreSQL and the frontend based on React 19 + Ant Design 6. Its goal is not to fill up business modules, but to provide a starting point with clear boundaries, strict permissions, and suitable for secondary development.

:::tip One sentence summary
**Go version plugin multi-tenant base**: Use compile-time plugins to organize business modules, use PostgreSQL row-level security (RLS) to strictly isolate tenants at the database layer, and use "permission codes as menu buttons" to unify front-end and back-end authorization.
:::

## design concept

Compared with common Java/Go backend scaffolding, dragz has several distinct design trade-offs:

1. **Database multi-tenant security**: Do not regard `WHERE tenant_id = ?` as the only line of defense. All tenant tables enable `FORCE ROW LEVEL SECURITY`, the application running role does not have `BYPASSRLS` permissions, and SQL that misses write conditions cannot read data from other tenants.
2. **Single permission model**: There is no independent interface permission table, and there is no second authorization tree. The line `type = 'button'` in `sys_menu` is the permission code, which is automatically synchronized by the routing declaration at startup.
3. **Plugins are declarations rather than commands**: Plugins only declare the routes, menus, migrations, audit directories and tenant settings they contribute, and the kernel is responsible for topology sorting, conflict checking and mounting. Plugins are not allowed to import each other.
4. **Compile-time assembly, runtime start-stop**: Do not introduce Go `plugin` dynamic library or deployment complexity caused by hot reloading. The source code is compiled into a binary, and is enabled/disabled through switch control during runtime. After disabling, the API returns 404, which is consistent with "path does not exist" byte by byte.
5. **Only supports PostgreSQL 16**: Deliberately not compatible with multiple database dialects. `$1` placeholders, RLS policies, partial unique indexes, and Advisory Lock are all part of the core mechanism, resulting in a more solid implementation.

## Features at a glance

| field | Ability |
| --- | --- |
| Identity authentication | Account password + BCrypt, JWT Access Token + HttpOnly Refresh Cookie rotation, token family reuse protection, login lock, graphic verification code (slider/click/rotate), forced password change at first login, multi-device session management |
| Permission system | RBAC (role-menu/button), Casbin four-tuple memory model, cross-replica permission cache epoch synchronization, five data permission ranges, super administrator pass-through |
| Multi-tenant SaaS | Shared library RLS isolation, three-database role connection, subdomain name/custom domain name resolution tenant, tenant members and invitations, package and version snapshots, package menu boundaries, seat/storage quotas, super management simulation to enter the tenant, tenant-level parameter coverage |
| Organization permissions | Platform user management, role and authorization tree, menu management, department tree, position management, tenant members and invitation records |
| Notifications and Messages | Notification announcements (draft, scheduled release, withdrawal window, audience selection), in-site message center, WebSocket real-time push (cross-copy Redis Pub/Sub), top message bell and ticker |
| Files and Storage | Local disk and S3 compatible storage (MinIO / COS / AWS), multi-storage configuration and connectivity testing, upload limits, file reference tracking, recycling and orphan file cleanup, storage quotas |
| Email and SMS | Multiple SMTP accounts (supports 0 default accounts), code definition + multi-language email templates covered by database, HTML disinfection, email logs; Alibaba Cloud/Tencent Cloud/custom HTTP SMS gateway and scenario templates |
| social login | WeChat, WeChat Enterprise, DingTalk, Feishu, GitHub, GitLab, Google, Apple (support form_post), OIDC; `admin` and `member` account system isolation; personal center binding/unbinding and auditing |
| Member Center | Platform member account (`member_user`), tenant membership, membership level, points/growth value flow, order payment/refund event-driven point deduction |
| Operation and maintenance management | Online session forced offline, login log (IP address/UA resolution), operation log (module and action directory, post-submission dropout, before and after snapshots), social binding log, scheduled tasks (Cron `L` extension, Leader election, whitelist processor), Prometheus indicators |

## technology stack

### backend

| components | Version/Selection | Purpose |
| --- | --- | --- |
| Go | `1.26.0` (`backend/go.mod`) | development language |
| go-zero | `v1.10.3` | Use `rest` HTTP service, `conf` configuration loading, `logx` logs, `core/stores/redis`; **Does not use goctl code generation** |
| PostgreSQL / pgx | PG 16 · `pgx/v5 v5.10.0` | The only database engine, `database/sql` + stdlib driver |
| sqlc | `v2` configuration | Generate type-safe `internal/store/sqlc` from `queries/*.sql` |
| Casbin | `casbin/v3 v3.11.0` | Memory Enforcer, Quad `(role, tenant, code, access)` |
| JWT | `golang-jwt/jwt/v5` | Access Token issuance and verification |
| Asynq + robfig/cron | `asynq v0.25.1` · `cron v3.0.1` | Asynchronous task queue and five-stage Cron analysis (including month-end `L` extension) |
| go-i18n | `v2.6.0` | Backend message key internationalization (Chinese and English bilingual) |
| go-captcha | `v2.0.5` | Slider, click, rotate verification code |
| minio-go | `v7` | S3 compatible object storage client |
| gorilla/websocket | Latest compatible version | WebSocket real-time push Hub |

:::note About indicator collection
The project does not introduce Prometheus SDK, `internal/metrics` directly outputs Prometheus Text Exposition format text, with zero additional dependencies and low overhead.
:::

### frontend

| components | Version/Selection | Purpose |
| --- | --- | --- |
| React / TypeScript | `19.2` / `~6.0.2` | UI framework and strict type checking (`tsc -b`) |
| Ant Design | `^6.6.1` | UI component library (there is also a self-encapsulated table component `components/vxe-table`) |
| Vite | `^8.2.0` | Build tools and development server (port 5279) |
| React Router | `^7.18.5` | Static routing + backend menu-driven dynamic page mapping |
| Zustand | `^5.0.8` | State management (access, preferences, tabs, locale, plugins, etc.) |
| Axios | `^1.20.0` | HTTP request, automatic refresh token queue, concurrent GET deduplication |
| i18next / react-i18next | `^26` / `^17` | Front-end internationalization (`zh.json`/`en.json`) |
| Tiptap + DOMPurify | `^3.35` / `^3.5` | Rich text editor (announcements, templates) and HTML security cleaning |
| Vitest + Testing Library | `^4` | Unit testing and component testing (jsdom environment) |
| oxlint | `^1.75` | Lightweight Lint access control (without using ESLint/Prettier) |

## Interface preview

| Login page | workbench |
| --- | --- |
| ![Login page](/screenshots/01-login.png) | ![workbench](/screenshots/02-dashboard.png) |

| User management | Menu management |
| --- | --- |
| ![User management](/screenshots/03-users.png) | ![Menu management](/screenshots/04-menu.png) |

| Plugin management | scheduled tasks |
| --- | --- |
| ![Plugin management](/screenshots/05-plugins.png) | ![scheduled tasks](/screenshots/06-jobs.png) |

## Known Boundaries and Deliberate Limitations

- **Single database engine**: `Database.Driver` only accepts `postgres` or `postgresql`, other values ​​will directly report an error.
- **Open registration is hard closed by default**: `internal/httpapi/lifecycle.go` in `openRegistration = false` to prevent unconfigured deployments from being registered in batches.
- **Multiple copies have a maximum validity window of 5 seconds**: Plugin activation status and permission policies are converged between copies through scheduled polling (default 5 seconds), and do not rely on Redis subscriptions for switch broadcast (real-time message push still uses Redis Pub/Sub).
- **Uninstall without reverse migration**: Migration only adds but does not change. The uninstall dependent plugin explicitly declares the tables it owns in `Meta.DropTables`.
- **Platform console is only visible to super administrators**: `requirePlatform` in the code checks for `user.IsSuperAdmin`; the `sys_platform_operator` table from earlier versions has been removed from the boot upgrade statement.

## Warehouses and licenses

- Open source address: <https://github.com/dragzer/system>
- License: [MIT License](https://github.com/dragzer/system/blob/main/LICENSE)

## Next step

- Want to get the system running first → [quick start](/guide/quick-start)
- Want to see the complete features → [Function list and menu map](/guide/feature-list)
- Want to understand why it is designed this way → [Overall architecture](/architecture/overview)
