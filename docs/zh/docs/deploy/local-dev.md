# 本地源码开发部署

本地源码开发推荐采用「**PostgreSQL + Redis 跑 Docker，Go 服务与 Vite 跑宿主机源码**」的方式：改 Go 代码重新编译秒级重启，改前端代码 Vite 热更新，同时保留真实 RLS 与队列环境。

## 1. 环境依赖

| 依赖 | 版本要求 | 说明 |
| --- | --- | --- |
| Docker Engine + Docker Compose v2 | 最新稳定版 | 提供 `postgres:16-alpine` 与 `redis:7.4-alpine` |
| Go | 与 `server/go.mod` 声明版本一致 | 运行 `admin-api`、`jobs-runner` 与代码生成工具 |
| Node.js | Node 22（与 CI 一致，满足 Vite 8 要求） | 前端构建与开发服务器 |
| pnpm | 12（`corepack enable pnpm`） | 前端包管理 |

## 2. 方式一：`dev` CLI 一键启动（推荐）

本地开发编排由 `dragzer/build` 的独立 `dev` CLI 提供（构建自 `cmd/dev`，运行时在 `internal/dev/`）；在仓库家族工作区（`build` 与 `system` 同级检出）执行：

```bash
cd ../build
go build -o bin/dev ./cmd/dev      # 首次构建（Windows 为 bin\dev.exe）

./bin/dev up all                   # 首次：postgres + redis + 迁移 + 渲染配置 + 全部服务
./bin/dev up                       # 日常：启动 admin-api / jobs-runner / admin-web（不碰 infra）
./bin/dev up infra                 # 只起 postgres/redis 并执行迁移
./bin/dev up admin-api             # 只起单个服务
./bin/dev status                   # 查看基础设施与服务状态
./bin/dev logs -f admin-api        # 跟踪日志（日志落在 build/.dev/logs/）
```

说明：

- Go 服务由 air 热重载（`.go` / `.sql` 改动 3–5 秒重编译重启），前端由 Vite 热更新；`admin-api` 端口 5280、`jobs-runner` 5890、Vite 5279 并把 `/api` 代理到 5280。
- 插件装配为 zero-copy：默认装载全部已发现插件（`system` 始终包含），可用 `--plugin id[,id]`（可重复或逗号分隔）只装载指定插件；`--plugin` 不持久化。
- 停止：`dev down` 只停服务（infra 保持运行），`dev down all` 连基础设施一起停（数据卷保留）；数据管理用 `dev pg|redis backup|import|reset`（破坏性操作需 `--yes`）。
- Windows 上服务与热重载原生运行，postgres/redis 容器自动选择 docker 后端（Docker Desktop 命名管道或 WSL 中的 docker 引擎），`dev docker` 查看或切换。
- 前提：docker 可用，且 `go`、`air`、`node`、`pnpm` 在 PATH 中（`air` 可通过 `go install github.com/air-verse/air@v1.61.7` 安装）。

### 2.1 手动运行 Go 进程（只起基础设施，Go 跑源码）

```bash
# 启动 postgres + redis 并执行迁移（使用 ../build/deploy/compose/compose.yaml）
cd ../build && ./bin/dev up infra

# 等待基础设施就绪后，在两个终端分别启动 Go 进程：
cd server
go run ./cmd/admin-api -f etc/admin-api.local.yaml

# 第三个终端：启动任务消费者（可选，涉及定时任务/异步任务时必启）
cd server
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml

# 第四个终端：启动前端 Vite 开发服务器
cd admin
pnpm install
pnpm dev
```

### 2.2 后台守护方式（`dev up` 托管编译、重启与日志）

```bash
cd ../build
./bin/dev up                       # 编译并启动 admin-api / jobs-runner / admin-web（含健康检查）
./bin/dev up admin-api             # 只重启单个服务
./bin/dev up admin-web             # 只启动前端 Vite 开发服务器
./bin/dev logs -f                  # 跟踪全部服务日志
```

特点：

- 编译产物与服务日志统一落在 `build/.dev/`（日志在 `.dev/logs/`，host 配置渲染到 `system/server/.dev-local/`）。
- 支持 `VITE_API_TARGET` 环境变量指定前端 `/api` 代理目标。

### 2.3 Windows 开发说明

Windows 开发机上服务与热重载原生运行，postgres/redis 由 `dev` 自动选择 docker 后端（Docker Desktop 命名管道优先，其次 WSL 中的 docker 引擎；`dev docker host|wsl|auto` 可持久化覆盖）：

- 前端可直接在 Windows 运行 `dev up admin-web`，或在 `admin` 下 `pnpm dev`。
- 前端 `vite.config.ts` 的 `resolveApiTarget()` 对 Windows 做了专门处理：
  1. 优先使用环境变量 `VITE_API_TARGET`；
  2. Vitest 运行时固定 `http://127.0.0.1:5280`（避免并发 worker 探测阻塞测试）；
  3. Windows 下依次探测 `http://127.0.0.1:5280` → `http://localhost:5280`（兼容 WSL localhost 转发只发布到 IPv6 `::1` 的情况）→ 执行 `wsl hostname -I` 取 WSL 内网 IP 探测 `5280`；
  4. 都不通时回退 `http://127.0.0.1:5280`。
- 探测函数请求 `/api/health`（400ms 超时）验证是 HTTP 服务而非端口占用，所以只有当目标端口真正跑着 API 时才会选中。
- 切换 docker 后端前后镜像与数据卷不共享，可先 `dev pg backup` / `dev redis backup`，切换后 `import`。

### 2.4 `dev` 命令参考

`dev help` 可查看简版用法；Windows 下可执行文件为 `bin\dev.exe`。所有子命令一览：

| 命令 | 作用 |
| --- | --- |
| `dev` | 在终端进入交互面板（TUI：`↑↓` 选择、`s` 启动、`x` 停止、`r` 重启、`o` 打开前端、`enter` 刷新、`q` 退出）；非终端下输出状态 |
| `dev up [targets...]` | 启动基础设施或服务（目标见下表） |
| `dev down [targets...]` | 停止基础设施或服务（目标见下表） |
| `dev status [--json]` | 显示 postgres/redis 与 admin-api、jobs-runner、admin-web 的运行状态、端口、PID 与插件列表；`--json` 输出机器可读结果 |
| `dev logs [targets...] [-f] [--tail N]` | 查看日志；target 默认 `admin-api jobs-runner admin-web`，也可指定 `pg`（`postgres`）或 `redis`；`-f`/`--follow` 持续跟踪，`--tail N` 取最后 N 行（默认 50） |
| `dev docker [host\|wsl\|auto] [-probe]` | 查看 docker 后端及可达性；传入 `host`/`wsl`/`auto` 会持久化到 `.dev/app.conf`，`-probe` 强制重新探测并刷新缓存 |
| `dev pg <op> [--out FILE] [--yes]` | 管理 postgres：`install`、`init`、`start`、`restart`、`stop`、`status`、`migrate [--status]`、`backup`、`import FILE`、`reset` |
| `dev redis <op> [--out FILE] [--yes]` | 管理 redis：`install`、`init`、`start`、`restart`、`stop`、`status`、`backup`、`import FILE`、`reset` |
| `dev help` | 输出命令用法 |

`dev up` 目标：

| 目标 | 行为 |
| --- | --- |
| 不传 | 只启动全部服务（admin-api / jobs-runner / admin-web），不碰 infra；postgres 未运行或 host 配置未渲染时会立即报错并提示先执行 `dev up infra` 或 `dev up all` |
| `all` | infra（postgres + redis）+ 迁移 + 启用插件 + 渲染 host 配置 + 全部服务 |
| `infra` | 只启动 postgres/redis，并执行迁移、启用插件与配置渲染 |
| `pg` / `redis` | 只确保对应的基础设施容器运行 |
| `admin-api` / `jobs-runner` / `admin-web` | 只重新生成装配树并启动指定服务 |

`dev up` 参数：

- `--plugin ID[,ID...]`：可重复或逗号分隔，只装载指定插件；默认装载全部已发现插件（`system` 始终包含）；不持久化。
- `--no-migrate`：跳过核心与插件迁移。
- `--foreground`：启动后持续输出全部服务日志。

`dev down` 目标：

| 目标 | 行为 |
| --- | --- |
| 不传 | 只停止全部服务，infra 保持运行 |
| `all` | 服务与 postgres/redis 一起停（数据卷保留） |
| `infra` | 先停服务，再停 postgres/redis，并清理 `system/server/.dev-local/` 下渲染的配置 |
| `pg` / `redis` | 只停止对应容器 |
| `admin-api` / `jobs-runner` / `admin-web` | 只停止指定服务 |

`pg` / `redis` 操作说明：

- `backup [--out FILE]`：默认备份到 `build/.dev/backups/pg/`（pg 为 `<库名>-<时间戳>.dump`，redis 为 `redis-<时间戳>.rdb`）。
- `import FILE [--yes]`：用备份覆盖当前数据；`reset [--yes]`：pg 会删除并重建数据库后重跑全量迁移，redis 会执行 `FLUSHALL`。`import`、`reset` 等破坏性操作在非交互环境必须带 `--yes`，否则拒绝执行。
- `migrate --status`：只查看已应用/待执行迁移，不执行迁移。

常用组合：

```bash
dev up all --plugin member,notice   # 只装载 system + member + notice 启动整套
dev down admin-web                  # 只停前端
dev pg backup --out backups/pg.dump # 备份数据库到指定文件
dev pg reset --yes                  # 清库并重跑全量迁移
dev redis reset --yes               # 清空 redis 数据
dev logs -f admin-api jobs-runner   # 同时跟踪后端与任务消费者日志
dev docker -probe                   # 重新探测 Windows docker 后端
```

## 3. 配置文件与三个数据库连接串

宿主机源码运行使用 `server/etc/` 下的本地配置：

| 文件 | 用途 | 默认连接目标 |
| --- | --- | --- |
| `admin-api.local.yaml` | 本机直接 `go run` 的 API 服务 | 数据库 `dragz_clean_local`（`127.0.0.1:5432`） |
| `jobs-runner.local.yaml` | 本机直接 `go run` 的调度器/Worker | 数据库 `dragz_clean_local` |
| `admin-api.yaml` / `jobs-runner.yaml` | 基础默认配置模板 | 按文件内默认值 |
| `admin-api.docker.yaml` / `jobs-runner.docker.yaml` | 容器网络内配置（host 为 `postgres`） | 数据库 `dragz_admin` |

:::caution 注意 `local.yaml` 与 Compose 初始化库名不一致！
`../build/deploy/compose/compose.yaml` 里 `POSTGRES_DB` 是 **`dragz_admin`**，而 `admin-api.local.yaml` 里的 DSN 默认指向 **`dragz_clean_local`**！直接用 `dev up infra` 起容器再 `go run -f etc/admin-api.local.yaml` 时，需要：
1. 在 `postgres` 容器里手动 `CREATE DATABASE dragz_clean_local` 并执行 `../build/deploy/config/postgres/postgres-init.sql` 对该库授权，或
2. 把 `etc/admin-api.local.yaml`（不提交个人修改，或复制一份个人 yaml）里的 DSN 数据库名改为 `dragz_admin`，并确保本机 5432 连的是这套容器而不是另一个本地原生 Postgres。
:::

三个连接串的角色（Docker 初始化脚本 `999_roles.sql` 已建好）：

| 配置项 | 本地 Docker 连接串示例 | 角色权限 |
| --- | --- | --- |
| `Database.DataSource` | `postgres://dragz_app:dragz_app@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_app`（无 BYPASSRLS，RLS 生效） |
| `Database.MigrateDataSource` | `postgres://dragz_migrate:dragz_migrate@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_migrate`（表所有者，负责建表迁移） |
| `Database.PlatformDataSource` | `postgres://dragz_platform:dragz_platform@127.0.0.1:5432/dragz_admin?sslmode=disable` | `dragz_platform`（`BYPASSRLS`，跨租户平台读） |

如果数据卷是在引入 `postgres-init.sql` **之前**创建的老卷，里面只有 `dragz_admin` 超级用户，必须手工补建三个角色（initdb 不会重跑）：

```bash
docker compose --project-directory ../build/deploy -f ../build/deploy/compose/compose.yaml \
  exec -T postgres psql -U dragz_admin -d dragz_admin < ../build/deploy/config/postgres/postgres-init.sql
```

若超级用户密码不是默认的，把命令里的用户名替换为实际 `POSTGRES_USER`。

## 4. Vite 开发服务器细节

`admin/vite.config.ts` 关键配置：

- `server.host: '0.0.0.0'`，**端口 `5279`**，`allowedHosts: true`。
- `/api` 代理：`changeOrigin: true`、`ws: true`（支持 `/api/ws` WebSocket 代理到后端），目标由 `resolveApiTarget()` 决定。
- 常用命令（在 `admin` 下）：

```bash
pnpm install            # 安装依赖
pnpm dev                # 启动开发服务器 http://localhost:5279
pnpm build              # tsc -b && vite build（开发产物）
pnpm build:prod         # tsc -b && vite build --mode production（生产构建，生产部署用这条）
pnpm typecheck          # 仅 TS 类型检查
pnpm lint               # oxlint src
pnpm check:i18n         # 检查中英文语言包 key 对齐
pnpm test               # vitest run
```

## 5. 本地调试常见检查项

启动顺序建议：**PostgreSQL/Redis 健康 → `admin-api`（负责核心迁移、引导 SQL、菜单同步、插件自动拉起）→ `jobs-runner`（复用同一套库表与 Redis）→ 前端**。

1. 访问 <http://127.0.0.1:5280/api/ready>，返回 `code: 0` 表示数据库与 Redis 都就绪。
2. 如果浏览器登录后一直 401 或登录接口跨域异常：开发环境走 Vite `/api` 同源代理（前端请求 `VITE_GLOB_API_URL=/api`），不要在前端绕过代理直接写死后端 IP 导致 Cookie `SameSite` 或跨域问题。
3. 如果启动报 `schema migration ... was edited after it was applied`：你本地修改了已入库的核心迁移文件，恢复该文件并把改动写成新编号文件，或删除本地数据卷重新初始化（见 [数据库迁移机制](/database/migration)）。
4. 如果启动报 `system:oauth-audit:query` 找不到归属菜单：全新库缺少 `system_oauth_audit` 菜单行，按 [启动与数据库问题](/faq/startup) 中的 SQL 补一行即可。
5. 想重置数据库到完全干净状态：执行 `dev pg reset --yes`（重建库并重新执行全量迁移），或 `dev down all && docker volume rm dragz-verify_postgres-data dragz-verify_redis-data && dev up all`。