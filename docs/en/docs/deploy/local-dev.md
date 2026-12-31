# Local source code development and deployment

For local source code development, it is recommended to adopt the method of "**PostgreSQL + Redis running Docker, Go service and Vite running host source code**": change the Go code and recompile and restart in seconds, change the front-end code and hot update Vite, while retaining the real RLS and queue environment.

## 1. Environmental dependence

| Depend on | Version requirements | Description |
| --- | --- | --- |
| Docker Engine + Docker Compose v2 | Latest stable version | Provides `postgres:16-alpine` and `redis:7.4-alpine` |
| Go | Consistent with `server/go.mod` declared version | Running `admin-api`, `jobs-runner` and code generation tools |
| Node.js | Node 22 (consistent with CI and meets Vite 8 requirements) | Front-end build and development server |
| pnpm | 12(`corepack enable pnpm`) | Front-end package management |

## 2. Method 1: Full script startup (Linux/WSL2 recommended)

### 2.1 Only build the infrastructure and run the source code in Go

```bash
# Start postgres + redis (using ../build/deploy/compose/compose.yaml)
dzb local up infra

# After waiting for the script to prompt infrastructure is up, start the Go processes in two terminals:
cd server
go run ./cmd/admin-api -f etc/admin-api.local.yaml

# Third terminal: Start task consumer (optional, must be started when scheduled tasks/asynchronous tasks are involved)
cd server
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml

# Fourth terminal: Start the front-end Vite development server
cd admin
pnpm install
pnpm dev
```

`infra.sh --stop` stops the infrastructure container.

### 2.2 Background daemon process mode (automatically compile binary to `.runlogs`)

The warehouse provides background process management scripts based on PID files and `.runlogs/` directories, eliminating the need to open multiple terminals:

```bash
# Start/restart the Go service (both are restarted by default; admin-api or jobs-runner can also be specified)
# If the process is managed by systemd (active or enabled), the script will automatically redirect systemctl to restart instead of starting a new process.
dzb local up
dzb local up admin-api

# Start/restart the front-end Vite development server
dzb local up admin-web
```

Features:
- The binary output is fixed to the warehouse root directory `.runlogs/admin-api` and `.runlogs/jobs-runner`, and the configuration is fixed to read `server/etc/admin-api.local.yaml` and `jobs-runner` corresponding to the local configuration.
- `server.sh` supports automatically installing the specified `GO_VERSION` to `~/.local/share/dragz` when `GO_BIN` is not set or cannot find Go; `admin.sh` similarly supports `NODE_BIN`/`NODE_VERSION` to automatically boot Node.
- Support for the `VITE_API_TARGET` environment variable to specify the front-end `/api` proxy target.

### 2.3 Windows native process auxiliary script (with WSL2 backend)

A common combination on Windows development machines is "Docker/WSL2 running the database and Go, Windows running Vite and accessing it through the browser":

- The front-end runs `dzb local up admin-web` or `dzb local up admin-web` directly under Windows PowerShell, or `pnpm dev` under `admin`.
- The front-end `vite.config.ts`'s `resolveApiTarget()` specifically handles Windows:
  1. Prioritize the use of environment variable `VITE_API_TARGET`;
  2. Fixed `http://127.0.0.1:5280` when running Vitest (to avoid blocking tests with concurrent worker probes);
  3. Under Windows, detect `http://127.0.0.1:5280` → `http://localhost:5280` in sequence (compatible with WSL localhost forwarding only publishing to IPv6 `::1`) → execute `wsl hostname -I` to get the WSL intranet IP to detect `5280`;
  4. If none of them work, fall back to `http://127.0.0.1:5280`.
- The probe function request `/api/health` (400ms timeout) verifies that it is an HTTP service rather than a port occupation, so it will only be selected when the target port is actually running the API.

## 3. Configuration file and three database connection strings

The host source code runs using the local configuration under `server/etc/`:

| File | Purpose | Default connection target |
| --- | --- | --- |
| `admin-api.local.yaml` | Native direct `go run` API service | Database `dragz_clean_local` (`127.0.0.1:5432`) |
| `jobs-runner.local.yaml` | The scheduler/Worker of `go run` directly on this machine | Database `dragz_clean_local` |
| `admin-api.yaml` / `jobs-runner.yaml` | Basic default configuration template | According to the default value in the file |
| `admin-api.docker.yaml` / `jobs-runner.docker.yaml` | Configuration within the container network (host is `postgres`) | Database `dragz_admin` |

:::caution Note that `local.yaml` is inconsistent with the Compose initialization library name!
`POSTGRES_DB` in `../build/deploy/compose/compose.yaml` is **`dragz_admin`**, and the DSN in `admin-api.local.yaml` points to **`dragz_clean_local`** by default! When directly using `infra.sh` to start the container and then `go run -f etc/admin-api.local.yaml`, you need:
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
5. Want to reset the database to a completely clean state (WSL2/Linux): `dzb local down infra `dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra``dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra` docker volume rm dragz-verify_postgres-data dragz-verify_redis-data `dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra``dzb local down infra && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dzb local up infra` dzb local up infra`.
