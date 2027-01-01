# dragz（知序）

[![CI](https://github.com/dragzer/system/actions/workflows/ci.yml/badge.svg)](https://github.com/dragzer/system/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](../../LICENSE)

**English** | [中文](../zh/README.md)

A plugin-based admin foundation: **Go + go-zero + PostgreSQL + React**. Business features plug in at compile time, and the codebase is organised around plugin boundaries as a starting point for secondary development.

- Backend: go-zero rest, pgx + sqlc, Casbin (3-tuple), asynq (scheduled jobs), go-i18n
- Frontend: React 19 + TypeScript + Ant Design + Vite + zustand
- Data: PostgreSQL 16 (only engine) + Redis 7.4 (cache / queue)

## Screenshots

| Sign in | Dashboard |
| --- | --- |
| ![Sign in](../../images/en/01-login.png) | ![Dashboard](../../images/en/02-dashboard.png) |

| Users | Menus |
| --- | --- |
| ![Users](../../images/en/03-users.png) | ![Menus](../../images/en/04-menu.png) |

| Plugin management | Scheduled jobs |
| --- | --- |
| ![Plugins](../../images/en/05-plugins.png) | ![Scheduled jobs](../../images/en/06-jobs.png) |

## Layout

```
server/
  api/                route registration and OpenAPI entry
  cmd/                admin-api (HTTP), jobs-runner (scheduler/worker), gen-api
  internal/
    app/              runtime Context (dependency wiring + auth helpers)
    httpapi/          HTTP layer: routes, handlers, middleware chain
      logic/          orchestration layer (handlers never depend on store directly)
    kernel/           route table assembly, plugin registry, route baseline
    menuperm/         permission code → menu button mapping as pure functions (stdlib only)
    plugin/           plugin contract (Meta / Route / Plugin)
    pluginstate/      boundary package for plugin enabled state (stdlib only)
    store/            data access (SQL lives in queries/, sqlc output in store/sqlc)
    security/         tokens, key encryption, private key parsing
    jobs/             scheduled job contract and runner
    pkg/              error mapping, i18n, ctx keys, casbin wrapper
  platform/           platform capabilities (migrate engine, plugincenter)
  plugins/            business plugins (system is core)
  queries/            sqlc SQL sources
  schema/             table snapshot aligned with migrations
  migrations/         bootstrap scripts that run only on an empty database
  docs/               official documentation pages (zh-CN, per section; site shell lives in dragzer/build/website/)
  etc/                config samples
admin/       admin frontend
images/               single source of truth for documentation screenshots (en/ English UI, cn/ Chinese UI; admin shots flat)
```

## Quick start

Requires Docker Engine + Compose plus Go, Node.js, pnpm and `air` on PATH. On Windows services and hot reload run natively, while the postgres/redis containers use an automatically selected docker backend (Docker Desktop named pipe or the docker engine inside WSL).

```bash
dev up all                     # first run: postgres + redis + migrations + build and start all services
dev up                         # daily: start admin-api / jobs-runner / admin-web only
dev up admin-web               # start only the admin-ui Vite dev server (5279)
dev down all                   # stop services and postgres/redis (data volumes kept)
```

After startup:

- Admin: <http://127.0.0.1:5279>
- Health: <http://127.0.0.1:5280/api/health>
- Metrics (Prometheus text): <http://127.0.0.1:5280/api/metrics>, after turning on `Metrics.Enabled`
- Default account `admin` / `Dragz123` (development mode `AllowDevSecrets=true` logs in directly without a forced password change; production still forces a change to a configured strong password)

Production images, Compose stacks, k3s manifests, release artifacts and the local dev orchestration are maintained in the [dragzer/build](https://github.com/dragzer/build) repository (the `dev` CLI for development, the `dzb` CLI for assembly/packaging, runtime in `internal/dev`); this repository keeps only host sources and documentation.

## Local development (backend outside containers)

```bash
dev up infra                               # start postgres + redis and run migrations

cd server
go run ./cmd/admin-api -f etc/admin-api.local.yaml
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml   # only when scheduled jobs are needed

cd admin
pnpm install
pnpm dev                                 # 5279, /api proxied to 127.0.0.1:5280
```

## Quality gate

All of these must be green before committing:

```bash
cd server
go build ./... && go vet ./... && go test ./...
gofmt -l .                               # must be empty; CI fails otherwise
bash scripts/check-imports.sh            # three-layer dependency direction
bash scripts/check-migrations.sh         # unique NNN_ migration prefixes
bash scripts/check_fail_i18n.sh          # message keys aligned across zh/en
go run ./cmd/gen-api                     # regenerate openapi.json when routes change

cd ../admin
pnpm typecheck && pnpm lint && pnpm check:i18n && pnpm test && pnpm build
```

Machines with `make` can run `make verify` (the backend group above).

**A commit is only allowed after tests pass.** The repository currently ships **no**
pre-commit hook (there is no `.githooks` directory), so run the checks above
yourself before committing: backend gofmt / go vet / go test in full, plus
frontend typecheck / lint / check:i18n / test / build. CI enforces the full gate
on every push/PR, including the real-PostgreSQL RLS isolation check and the
OpenAPI zero-drift check.

## Architecture rules

1. **Three layers, one direction**: `plugins/ → platform/ → kernel/`. Plugins never import each other; they communicate only through eventbus / platform interfaces, and kernel and platform know no concrete plugin. `scripts/check-imports.sh` enforces this.
2. **A permission code is a menu button**: every permission code is a `sys_menu` row with `type='button'`, stored in the `code` column. There is no separate API permission table and no second grant tree. The route table is the single source of truth; buttons are synced at startup.
3. **A disabled plugin is a 404**: the route gate sits *outside* authentication, so an anonymous caller gets a response byte-identical to "path does not exist". Menus are pruned per plugin in SQL, so a disabled plugin loses its codes and pages together.

## SaaS capabilities (multi-tenancy)

Shared database, row-level isolation on `tenant_id`, enforced by PostgreSQL RLS (`app_current_tenant_id()` plus
`ENABLE/FORCE ROW LEVEL SECURITY`). The platform side reads across tenants on a separate identity (`BYPASSRLS`);
`app.Context` holds the three connection identities apart.

- **Self-service signup**: hard-disabled in code (`openRegistration = false` in `lifecycle.go`), so an unconfigured deployment exposes no open registration. When enabled in a release, `POST /api/auth/register` creates the tenant, root department, administrator role, trial subscription and plan quotas in one transaction.
- **Invitations and members**: the invite token is only stored as SHA-256 and the link is shown once; accepting checks the mailbox and consumes a seat, and accepting twice is idempotent. Accounts and memberships are separate: `sys_user` is global, `sys_tenant_member` is the in-tenant identity.
- **Plan snapshots**: `sys_plan.version` + `sys_plan_version.snapshot`, with `plan_snapshot` written onto the subscription. Editing the catalogue later does not retroactively change what a subscriber bought.
- **Quotas and metering**: `sys_tenant_quota` / `sys_usage_counter`. Storage is metered in bytes, API calls per day; exceeding them answers 409 / 429 respectively.
- **Platform scheduled jobs**: `sys_scheduled_job` / `sys_scheduled_job_log` are a shared catalog (no `tenant_id`); maintenance handlers that touch tenant tables run with RLS bypass across all tenants.
- **Code generation**: `go run ./cmd/gen-module` emits migrations and stores that already carry `tenant_id`, the fill trigger and FORCE RLS — a new module is tenant-safe by default.

Platform staff are modelled separately (`sys_platform_operator`) rather than as a flag on a membership row: leaving a
tenant is not the same as losing platform access.

## Plugin model (30 seconds)

- Registration is **compile time**: `plugins/all/all.go` is the only switch; scaffold a standalone plugin with `dzb new-plugin -id ...` (see [dragzer/build](https://github.com/dragzer/build)). There is no hot loading.
- Cross-plugin talk goes through `platform/eventbus` (`app.Context.Bus`) or platform interfaces — never plugin-to-plugin imports.
- New plugins **ship dark**: compiled in with `enabled = false`, migrations do not run, and nothing takes effect until an administrator enables it in System Settings → Plugin Center.
- Disabling only flips the flag — **no table is dropped** — and re-enabling is instant and lossless.
- Only uninstall deletes data, and only for a plugin that is already **disabled**: one transaction drops the tables declared in `Meta.DropTables`, deletes the plugin's menus and migration bookkeeping, and the plugin is back to "never installed".
- A plugin's menus are declared in `Meta.Menus` and keyed by `code`; the platform assigns the id, so a plugin never writes one. Migrations live in `plugins/<id>/migrations/NNN_*.sql` (append-only, checksum-verified).

Writing a plugin: [server/docs/PLUGIN.md](server/docs/PLUGIN.md).

### Official plugin repositories

The core host lives in this repository (`dragzer/system`); business plugins are hosted separately and assembled on demand:

| Repository | Plugin | Assemble into a staging tree |
|------|------|------|
| [dragzer/member](https://github.com/dragzer/member) | `member` membership center | `dzb assemble -workspace <staging> -repo dragzer/member -ref <sha>` |
| [dragzer/notice](https://github.com/dragzer/notice) | `notice` notices & notifications | `dzb assemble -workspace <staging> -repo dragzer/notice -ref <sha>` |
| [dragzer/social](https://github.com/dragzer/social) | `social` social login | `dzb assemble -workspace <staging> -repo dragzer/social -ref <sha>` |

Prepare `<staging>` first with `dzb staging -system . -workspace <staging> -force`; the build CLI comes from [dragzer/build](https://github.com/dragzer/build) releases.

Each plugin repository ships its own docs (`docs/`) and CI; local development runs from the repository-family workspace (`system`, `build` and the plugin checkout side by side) through the `build` repository's `dev` CLI: `dev up --plugin <plugin-id>` (zero-copy devgen; without `--plugin` every discovered plugin is loaded and `system` is always included).

## Documentation index

Every document exists in two languages: the plain filename is English, the `_CN.md` sibling is Chinese, and the line under each title switches between them.

| Doc | Contents |
|------|----------|
| [website/README_CN.md](../zh/website/README.md) | **Official docs site** (Docusaurus, Chinese, 65 guide pages + home; site shell in `dragzer/build/website/`): guides, features, architecture, server/admin, plugin dev, database, API reference, deployment and FAQ; run `cd build/website && pnpm install && pnpm dev` |
| [server/docs/CONVENTIONS.md](server/docs/CONVENTIONS.md) | Layering, errors and i18n, sqlc, authorization, permission buttons, plugins, bootstrap DDL and migrations |
| [server/docs/PLUGIN.md](server/docs/PLUGIN.md) | Plugin development guide: layout, contract, migrations, menus, permissions, self-check list |
| [server/docs/COMPONENTS.md](server/docs/COMPONENTS.md) | Components and dependency inventory |
| [server/docs/NORMS_GAP.md](server/docs/NORMS_GAP.md) | Settled norms and the multi-database playbook |
| [admin/README.md](admin/README.md) | Frontend guide: menu-driven routing, permission codes, request layer, CRUD scaffolding, testing |
| [deploy/local-dev.md](../zh/docs/deploy/local-dev.md) | Local development setup, port conflicts, and deployment notes (Chinese; English to follow) |

## Known limitations

- **Multi-replica convergence can lag up to 5 seconds**: every replica keeps its own plugin-state snapshot. `admin-api` runs a 5-second watcher after startup that re-reads `sys_plugin`, so a toggle on replica A reaches replica B within one interval at worst (no restart required). Redis subscription was not used: go-zero's redis client exposes no subscriber, and polling a table of a dozen rows is cheaper than one more connection plus reconnect / dropped-message handling. For faster convergence, lower `plugincenter.DefaultWatchInterval`.
- **Single database engine**: PostgreSQL only. `Database.Driver` accepts `postgres`/`postgresql` and is validated at startup. Another engine needs a new store implementation (the `$1` placeholders in sqlc queries, `pqtype` and advisory locks are PG-specific); the business layer does not change. Extension steps: [NORMS_GAP.md](server/docs/NORMS_GAP.md).
- **Uninstall does not run down-migrations**: migrations are append-only, there are no `down` files. Uninstall relies on the plugin declaring its tables in `Meta.DropTables`; a missing declaration raises no error and leaves orphan tables behind (the self-check list covers this).

## License

[MIT](../../LICENSE) © 2026 tianjinli
