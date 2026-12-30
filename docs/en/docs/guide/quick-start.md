# quick start

This chapter takes you up and running dragz in **10 minutes**. This warehouse provides two operating modes for **local development** (for production full-stack image and deployment, please see [Docker Compose full stack deployment](/deploy/docker), and its assets are located in the `dragzer/build` warehouse):

- **Method 1 (recommended experience)**: The `../build/deploy/dev-cli/` script starts the local infrastructure container, and compiles and starts the backend and frontend on the host.
- **Method 2 (closest to secondary development)**: Docker only runs PostgreSQL + Redis. The backend uses `go run` and the frontend uses Vite to run on the host. The code changes will take effect immediately.

## 1. Environmental requirements

| scene | Environmental requirements |
| --- | --- |
| Local infrastructure (PostgreSQL + Redis) | Docker Engine + Compose v2 + Bash on Linux; **Windows must execute within WSL2**, does not support running scripts in Git Bash, nor does it support macOS |
| Local source code development (backend) | The above infrastructure environment + Go toolchain (`go.mod` declares `go 1.26.0`); recommended also within Linux / WSL2 |
| Local source code development (front-end) | Node.js (meets Vite 8 requirements) + `pnpm`; running Vite natively on Windows can work with `../build/deploy/dev-cli/admin.bat` / `.ps1` |

:::warning A must-read for Windows users
`infra.sh` / `server.sh` / `admin.sh` under `../build/deploy/dev-cli/` **Only supports Linux / WSL2**. On Windows, please enter the WSL distribution version before executing; `.bat` / `.ps1` in the warehouse only covers the scenario of Windows natively starting/restarting the front-end Vite process.
:::

## 2. Method 1: Start the `../build/deploy/dev-cli/` script with one click

Execute in the warehouse root directory:

```bash
# Pull up local infrastructure container (postgres + redis only)
bash ../build/deploy/dev-cli/infra.sh

# Compile and start admin-api and jobs-runner (output to .runlogs/, including health check)
bash ../build/deploy/dev-cli/server.sh

# Start the front-end Vite development server (5279)
bash ../build/deploy/dev-cli/admin.sh
```

Verify status and logs after startup:

```bash
bash ../build/deploy/dev-cli/server.sh --help           # View backend script usage
curl --noproxy '*' -s http://127.0.0.1:5280/api/ready
tail -f .runlogs/admin-api.host.log         # Backend log
```

Stop and reset:

```bash
bash ../build/deploy/dev-cli/infra.sh --stop             # Stop infrastructure containers, retain data volumes
# Clear database and rebuild: stop and delete the data volume and then restart it
bash ../build/deploy/dev-cli/infra.sh --stop && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && bash ../build/deploy/dev-cli/infra.sh
```

### Access address after startup

| service | Default address | Description |
| --- | --- | --- |
| Management background | <http://127.0.0.1:5279> | The Vite development server hosts the SPA and proxies `/api` to `127.0.0.1:5280` |
| API survival probe | <http://127.0.0.1:5280/api/health> | If the process survives, it returns `{"code":0,"message":"...","data":{"status":"ok"}}` |
| API readiness probe | <http://127.0.0.1:5280/api/ready> | Additional checks for PostgreSQL and Redis connectivity |
| Prometheus metrics | <http://127.0.0.1:5280/api/metrics> | `Metrics.Enabled: true` needs to be turned on in the configuration, otherwise 404 will be returned |

### Default account

- Username: `admin`
- Initial password: `Dragz123` (corresponds to `Bootstrap.AdminPassword` in `etc/admin-api.yaml`, password hash is written by baseline migration)
- **Development mode (`AllowDevSecrets=true`)**: startup keeps `Dragz123` and clears `must_change_password`, so you can log in directly without the password-change dialog.
- **Production mode (`AllowDevSecrets=false`)**: startup rotates the public `Dragz123` to the configured strong password and sets `must_change_password=true`; the back-end then returns business code `40302` for all requests except password change and basic boot endpoints, and the front-end opens the password-change dialog.

:::note The initial password only takes effect for new databases
Password hashes are written to the database by the migration seed. If the database has already been initialized, `Bootstrap.AdminPassword` will not overwrite the existing user's password. The production environment must be modified immediately after logging in for the first time.
:::

## 3. Method 2: Local source code development (manually run the process)

This method is suitable for modification and adjustment: the backend is started and stopped by itself using `go run`, and the frontend is hot updated by Vite (`../build/deploy/dev-cli/server.sh` and `../build/deploy/dev-cli/admin.sh` can also be used to manage the process).

### Step 1: Start only PostgreSQL and Redis

```bash
bash ../build/deploy/dev-cli/infra.sh
```

The infrastructure is defined by `../build/deploy/compose/compose.yaml` and the data volumes are retained after stopping.

### Step 2: Start the backend service

Open two terminals (recommended in WSL2/Linux):

```bash
cd server

# Terminal 1: HTTP API service (port 5280), responsible for database migration, menu synchronization, and plugin startup
go run ./cmd/admin-api -f etc/admin-api.local.yaml

# Terminal 2: scheduled task scheduling and consumption process (optional, but starting the background account, scheduled announcements, etc. depends on it)
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml
```

:::info There are requirements for the startup sequence
`jobs-runner` must be started after `admin-api` because the plugin table migration is performed by the startup process of `admin-api`. In addition, the `Asynq.Location` (Cron time zone) configuration of `admin-api` and `jobs-runner` must be consistent.
:::

### Step 3: Start the front-end development server

```bash
cd admin
pnpm install
pnpm dev
```

- Vite listens on `0.0.0.0:5279` and accesses <http://127.0.0.1:5279>.
- `/api` (including WebSocket) defaults to `http://127.0.0.1:5280`.
- On Windows, if the backend runs in WSL and `127.0.0.1` is unavailable, `vite.config.ts` will automatically detect `localhost` and WSL container IP; it can also be specified explicitly:

```bash
# Temporarily point to other backends (do not write into vite.config.ts submission)
VITE_API_TARGET=http://192.168.1.100:5280 pnpm dev
```

## 4. Recommended things to do after logging in for the first time

1. **Change the initial administrator password** (the forced password change window will directly guide you to completion).
2. **Check the plugin center**: Enter the top menu on the left "Platform Management → Plugin Management" (menu code `system_plugin`, routing `/platform/plugins`, only platform super management is visible).
   - `system` (system core): `Builtin = true`, enabled by default and cannot be disabled.
   - Business plugins (`member` / `notice`, etc.) are no longer compiled with the core repository: they are assembled into binaries by the corresponding edition of `dragzer/build`, and unassembled plugins during runtime will not appear in the plugin center.
3. **Configuration Basic Integration**: Configure storage as needed in "Configuration Management" (`local` local storage can be used before object storage is configured), email SMTP and SMS gateway; when the default email/SMS gateway is not configured, the relevant verification code and test button will display a disabled state and a boot prompt.
4. **Enable indicators (optional)**: The local configuration files `server/etc/admin-api.yaml` and `jobs-runner.yaml` only enable `Metrics.Enabled: true` for `jobs-runner` by default. If you need API request indicators, please also add:

```yaml
Metrics:
  Enabled: true
```

## 5. Port conflict handling

When the local machine 5432 / 6379 is occupied, do not directly change the compose file in the warehouse. You can copy a local override and specify it explicitly in the command (or temporarily stop the process occupying the port):

```bash
cp ../build/deploy/compose/compose.yaml /tmp/dev-infra.local.yml
# After modifying the ports in /tmp/dev-infra.local.yml:
docker compose -f /tmp/dev-infra.local.yml up -d
```

The port (5280) and front-end port (5279) of the host Go service are determined by `server/etc/*.local.yaml` and `admin/vite.config.ts` respectively. For the port coverage method in the production environment, see [Docker Compose full stack deployment](/deploy/docker).

## 6. Verify whether the script is healthy with one click

```bash
# API alive and ready
curl --noproxy '*' -s http://127.0.0.1:5280/api/health
curl --noproxy '*' -s http://127.0.0.1:5280/api/ready

# Log in to obtain accessToken (other interfaces will be intercepted by 40302 before the default account password is changed for the first time)
curl --noproxy '*' -s -X POST http://127.0.0.1:5280/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"Dragz123"}'
```

If the request is stuck or the connection is refused, look to [FAQ: Startup and Database](/faq/startup) first.

## Next step

- [Function list and menu map](/guide/feature-list)
- [Complete solution to configuration files](/guide/env-config)
- [Local source code development and deployment details](/deploy/local-dev)
