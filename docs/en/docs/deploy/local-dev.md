# Local source code development and deployment

For local source code development, it is recommended to adopt the method of "**PostgreSQL + Redis running Docker, Go service and Vite running host source code**": change the Go code and recompile and restart in seconds, change the front-end code and hot update Vite, while retaining the real RLS and queue environment.

## 1. Environmental dependence

| Depend on | Version requirements | Description |
| --- | --- | --- |
| Docker Engine + Docker Compose v2 | Latest stable version | Provides `postgres:16-alpine` and `redis:7.4-alpine` |
| Go | Consistent with `server/go.mod` declared version | Running `admin-api`, `jobs-runner` and code generation tools |
| Node.js | Node 22 (consistent with CI and meets Vite 8 requirements) | Front-end build and development server |
| pnpm | 12(`corepack enable pnpm`) | Front-end package management |

## 2. Method 1: one command with the `dev` CLI (recommended)

Local development orchestration is provided by the standalone `dev` CLI in `dragzer/build` (built from `cmd/dev`, runtime in `internal/dev/`). From the repository-family workspace (with `build` and `system` checked out side by side):

```bash
cd ../build
go build -o bin/dev ./cmd/dev      # first build (bin\dev.exe on Windows)

./bin/dev up all                   # first run: postgres + redis + migrations + rendered configs + all services
./bin/dev up                       # daily: start admin-api / jobs-runner / admin-web (infra untouched)
./bin/dev up infra                 # only start postgres/redis and run migrations
./bin/dev up admin-api             # start a single service
./bin/dev status                   # infrastructure and service state
./bin/dev logs -f admin-api        # follow logs (written under build/.dev/logs/)
```

Notes:

- Go services hot reload through air (`.go` / `.sql` edits rebuild and restart in 3–5 seconds) and the frontend hot reloads through Vite; `admin-api` listens on 5280, `jobs-runner` on 5890, Vite on 5279 and proxies `/api` to 5280.
- Plugin assembly is zero-copy: by default every discovered plugin is loaded (`system` is always included); pass `--plugin id[,id]` (repeatable or comma-separated) to load only specific plugins. `--plugin` is not persisted.
- Stopping: `dev down` stops services only (infra stays up), `dev down all` also stops infra (data volumes kept); manage data with `dev pg|redis backup|import|reset` (destructive operations require `--yes`).
- On Windows services and hot reload run natively while the postgres/redis containers use an automatically selected docker backend (Docker Desktop named pipe or the docker engine inside WSL); `dev docker` shows or switches it.
- Prerequisites: docker available and `go`, `air`, `node`, `pnpm` on PATH (`air` can be installed with `go install github.com/air-verse/air@v1.61.7`).

### 2.1 Run the Go processes manually (infra only, Go from source)

```bash
# Start postgres + redis and run migrations (using ../build/deploy/compose/compose.yaml)
cd ../build && ./bin/dev up infra

# Once the infrastructure is ready, start the Go processes in two terminals:
cd server
go run ./cmd/admin-api -f etc/admin-api.local.yaml

# Third terminal: start the task consumer (optional, required for scheduled/async tasks)
cd server
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml

# Fourth terminal: start the frontend Vite development server
cd admin
pnpm install
pnpm dev
```

### 2.2 Background daemon mode (`dev up` manages builds, restarts and logs)

```bash
cd ../build
./bin/dev up                       # build and start admin-api / jobs-runner / admin-web (with health checks)
./bin/dev up admin-api             # restart a single service
./bin/dev up admin-web             # start only the frontend Vite development server
./bin/dev logs -f                  # follow all service logs
```

Features:

- Build artifacts and logs live under `build/.dev/` (logs in `.dev/logs/`, rendered host configs in `system/server/.dev-local/`).
- `VITE_API_TARGET` is supported to override the frontend `/api` proxy target.

### 2.3 Windows development notes

On Windows services and hot reload run natively, while postgres/redis use a docker backend selected automatically by `dev` (Docker Desktop named pipe first, then the docker engine inside WSL; persist an override with `dev docker host|wsl|auto`):

- The frontend can run `dev up admin-web` directly on Windows, or `pnpm dev` under `admin`.
- The frontend `vite.config.ts`'s `resolveApiTarget()` specifically handles Windows:
  1. Prioritize the use of environment variable `VITE_API_TARGET`;
  2. Fixed `http://127.0.0.1:5280` when running Vitest (to avoid blocking tests with concurrent worker probes);
  3. Under Windows, detect `http://127.0.0.1:5280` → `http://localhost:5280` in sequence (compatible with WSL localhost forwarding only publishing to IPv6 `::1`) → execute `wsl hostname -I` to get the WSL intranet IP to detect `5280`;
  4. If none of them work, fall back to `http://127.0.0.1:5280`.
- The probe function requests `/api/health` (400ms timeout) to verify that it is an HTTP service rather than a port occupation, so it is only selected when the target port actually runs the API.
- Images and data volumes are not shared across docker backends; run `dev pg backup` / `dev redis backup` before switching and `import` afterwards.

### 2.4 `dev` command reference

`dev help` prints a short usage summary; on Windows the executable is `bin\dev.exe`. Every subcommand:

| Command | Purpose |
| --- | --- |
| `dev` | Opens the interactive panel in a terminal (TUI: `↑↓` select, `s` start, `x` stop, `r` restart, `o` open frontend, `enter` refresh, `q` quit); prints status when stdout is not a terminal |
| `dev up [targets...]` | Start infrastructure or services (targets below) |
| `dev down [targets...]` | Stop infrastructure or services (targets below) |
| `dev status [--json]` | Show postgres/redis and admin-api, jobs-runner, admin-web state, ports, PIDs and the plugin list; `--json` prints machine-readable output |
| `dev logs [targets...] [-f] [--tail N]` | Show logs; targets default to `admin-api jobs-runner admin-web`, and may include `pg` (`postgres`) or `redis`; `-f`/`--follow` keeps streaming, `--tail N` takes the last N lines (default 50) |
| `dev docker [host\|wsl\|auto] [-probe]` | Show the docker backend and reachability; passing `host`/`wsl`/`auto` persists it to `.dev/app.conf`, `-probe` re-detects and refreshes the cache |
| `dev pg <op> [--out FILE] [--yes]` | Manage postgres: `install`, `init`, `start`, `restart`, `stop`, `status`, `migrate [--status]`, `backup`, `import FILE`, `reset` |
| `dev redis <op> [--out FILE] [--yes]` | Manage redis: `install`, `init`, `start`, `restart`, `stop`, `status`, `backup`, `import FILE`, `reset` |
| `dev help` | Print command usage |

`dev up` targets:

| Target | Behavior |
| --- | --- |
| none | Start all services only (admin-api / jobs-runner / admin-web) without touching infra; fails fast with a hint to run `dev up infra` or `dev up all` when postgres is down or host configs were never rendered |
| `all` | infra (postgres + redis) + migrations + plugin enablement + rendered host configs + all services |
| `infra` | Start postgres/redis only and run migrations, plugin enablement and config rendering |
| `pg` / `redis` | Ensure just that infrastructure container is running |
| `admin-api` / `jobs-runner` / `admin-web` | Regenerate the assembly tree and start that single service |

`dev up` flags:

- `--plugin ID[,ID...]`: repeatable or comma-separated; loads only the named plugins. By default every discovered plugin is loaded (`system` is always included); the flag is not persisted.
- `--no-migrate`: skip core and plugin migrations.
- `--foreground`: keep streaming all service logs after startup.

`dev down` targets:

| Target | Behavior |
| --- | --- |
| none | Stop all services only; infra stays up |
| `all` | Stop services and postgres/redis together (data volumes kept) |
| `infra` | Stop services first, then postgres/redis, and remove the rendered configs under `system/server/.dev-local/` |
| `pg` / `redis` | Stop just that container |
| `admin-api` / `jobs-runner` / `admin-web` | Stop just that service |

`pg` / `redis` notes:

- `backup [--out FILE]`: writes to `build/.dev/backups/pg/` by default (`<database>-<timestamp>.dump` for pg, `redis-<timestamp>.rdb` for redis).
- `import FILE [--yes]`: overwrites the current data; `reset [--yes]`: pg drops and recreates the database then re-runs all migrations, redis runs `FLUSHALL`. Destructive operations require `--yes` in non-interactive environments.
- `migrate --status`: only lists applied/pending migrations without applying them.

Common combinations:

```bash
dev up all --plugin member,notice   # load only system + member + notice and start the full stack
dev down admin-web                  # stop only the frontend
dev pg backup --out backups/pg.dump # back up the database to a specific file
dev pg reset --yes                  # drop the database and re-run all migrations
dev redis reset --yes               # flush redis data
dev logs -f admin-api jobs-runner   # follow backend and job consumer logs together
dev docker -probe                   # re-detect the Windows docker backend
```

## 3. Configuration file and three database connection strings

The host source code runs using the local configuration under `server/etc/`:

| File | Purpose | Default connection target |
| --- | --- | --- |
| `admin-api.local.yaml` | Native direct `go run` API service | Database `dragz_clean_local` (`127.0.0.1:5432`) |
| `jobs-runner.local.yaml` | The scheduler/Worker of `go run` directly on this machine | Database `dragz_clean_local` |
| `admin-api.yaml` / `jobs-runner.yaml` | Basic default configuration template | According to the default value in the file |
| `admin-api.docker.yaml` / `jobs-runner.docker.yaml` | Configuration within the container network (host is `postgres`) | Database `dragz_admin` |

:::caution Note that `local.yaml` is inconsistent with the Compose initialization library name!
`POSTGRES_DB` in `../build/deploy/compose/compose.yaml` is **`dragz_admin`**, and the DSN in `admin-api.local.yaml` points to **`dragz_clean_local`** by default! When directly using `dev up infra` to start the container and then `go run -f etc/admin-api.local.yaml`, you need:
1. Manually run `CREATE DATABASE dragz_clean_local` in the `postgres` container and execute `../build/deploy/config/postgres/postgres-init.sql` to authorize the library, or
2. Change the name of the DSN database in `etc/admin-api.local.yaml` (do not submit personal modifications, or copy a personal yaml) to `dragz_admin`, and ensure that the local machine 5432 is connected to this container and not another local native Postgres.
:::

The roles of three connection strings (Docker initialization script `999_roles.sql` has been created):

| Configuration items | Local Docker connection string example | Role permissions |
| --- | --- | --- |
| `Database.DataSource` | `postgres://dragz_app:dragz_app@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_app` (without BYPASSRLS, RLS is in effect) |
| `Database.MigrateDataSource` | `postgres://dragz_migrate:dragz_migrate@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_migrate` (table owner, responsible for table creation and migration) |
| `Database.PlatformDataSource` | `postgres://dragz_platform:dragz_platform@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_platform` (`BYPASSRLS`, read across tenant platforms) |

If the data volume is an old volume created before `postgres-init.sql` was introduced, and there is only the `dragz_admin` super user in it, three roles must be created manually (initdb will not be rerun):

```bash
docker compose --project-directory ../build/deploy -f ../build/deploy/compose/compose.yaml \
  exec -T postgres psql -U dragz_admin -d dragz_admin < ../build/deploy/config/postgres/postgres-init.sql
```

If the superuser password is not the default, replace the username in the command with the actual `POSTGRES_USER`.

## 4. Vite development server details

`admin/vite.config.ts` key configuration:

- `server.host: '0.0.0.0'`, **Port `5279`**, `allowedHosts: true`.
- `/api` proxies: `changeOrigin: true`, `ws: true` (supports `/api/ws` WebSocket proxy to backend), the target is determined by `resolveApiTarget()`.
- Commonly used commands (under `admin`):

```bash
pnpm install            # Install dependencies
pnpm dev                # Start the development server http://localhost:5279
pnpm build              # tsc -b && vite build(development build)
pnpm build:prod         # tsc -b && vite build --mode production(for production build and deployment)
pnpm typecheck          # TS type checking only
pnpm lint               # oxlint src
pnpm check:i18n         # Check the key alignment of Chinese and English language packs
pnpm test               # vitest run
```

## 5. Common check items for local debugging

Recommended startup sequence: **PostgreSQL/Redis health → `admin-api` (responsible for core migration, boot SQL, menu synchronization, plugin automatic pull-up) → `jobs-runner` (reusing the same set of database tables and Redis) → frontend**.

1. Access <http://127.0.0.1:5280/api/ready> and return `code: 0` indicating that the database and Redis are ready.
2. If the browser keeps getting 401 or cross-domain exceptions on the login interface after logging in: use the Vite `/api` same-origin proxy for the development environment (front-end request `VITE_GLOB_API_URL=/api`). Do not bypass the proxy on the frontend and write the backend IP directly, causing Cookie `SameSite` or cross-domain problems.
3. If `schema migration ... was edited after it was applied` is reported at startup: You have locally modified the core migration file that has been stored in the database, restore the file and write the changes into a new numbered file, or delete the local data volume and reinitialize it (see [Database migration mechanism](/database/migration)).
4. If the startup message `system:oauth-audit:query` cannot find the belonging menu: the new library is missing the `system_oauth_audit` menu line, just press the SQL in [Startup and database issues](/faq/startup) to fill in a line.
5. Want to reset the database to a completely clean state: run `dev pg reset --yes` (drop, recreate and re-run all migrations), or `dev down all && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dev up all`.
