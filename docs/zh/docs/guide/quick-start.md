# 快速开始

本章带你在 **10 分钟内**把 **知序**跑起来。本仓库提供**本地开发**的两种运行方式（生产全栈镜像与部署见 [Docker Compose 部署](/deploy/docker)，其资产位于 `dragzer/build` 仓库）：

- **方式一（推荐体验）**：`dev up all` 一条命令启动本地基础设施容器、执行迁移，并在宿主机编译启动后端（air）与前端（Vite）；之后日常用 `dev up`。
- **方式二（最贴近二次开发）**：Docker 只跑 PostgreSQL + Redis，后端用 `go run`、前端用 Vite 跑在宿主机上，改代码即时生效。

## 1. 环境要求

| 场景 | 环境要求 |
| --- | --- |
| 本地基础设施（PostgreSQL + Redis） | Docker Engine + Compose v2；Windows 上 `dev` 会自动选择 Docker Desktop 命名管道或 WSL 中的 Docker 引擎（见 `dev docker`） |
| 本地源码开发（后端） | 上述基础设施环境 + Go 工具链（`go.mod` 声明 `go 1.26.0`）+ `air` |
| 本地源码开发（前端） | Node.js（满足 Vite 8 要求）+ `pnpm`；Windows 原生运行 Vite 可用 `dev up admin-web` |

:::warning Windows 用户必读
`dev` 需要 Docker，且 go/node/pnpm/air 在 PATH 中。Windows 上服务与热重载原生运行，postgres/redis 容器自动选择 docker 后端（Docker Desktop 命名管道或 WSL 中的 docker 引擎，可用 `dev docker` 查看或切换）。
:::

## 2. 方式一：`dev` 一键启动

在仓库根目录执行：

```bash
# 首次：拉起 postgres/redis + 执行迁移 + 渲染配置 + 启动全部服务
dev up all

# 日常：只启动服务（admin-api / jobs-runner / admin-web；不碰 infra）
dev up

# 只启动单个服务（如前端 Vite 开发服务器 5279）
dev up admin-web
```

启动后验证状态与日志：

```bash
dev status               # 查看基础设施与服务状态
curl --noproxy '*' -s http://127.0.0.1:5280/api/ready
dev logs -f admin-api                       # 后端日志（位于 .dev/logs/）
```

停止与重置：

```bash
dev down                         # 只停全部服务，infra 保持运行
dev down all                     # 服务与 infra 一起停（保留数据卷）
# 清库重建：重置数据库并重新执行全量迁移
dev pg reset --yes
```

### 启动后的访问地址

| 服务 | 默认地址 | 说明 |
| --- | --- | --- |
| 管理后台 | <http://127.0.0.1:5279> | Vite 开发服务器托管 SPA，并代理 `/api` 到 `127.0.0.1:5280` |
| API 存活探针 | <http://127.0.0.1:5280/api/health> | 进程存活即返回 `{"code":0,"message":"...","data":{"status":"ok"}}` |
| API 就绪探针 | <http://127.0.0.1:5280/api/ready> | 额外检查 PostgreSQL 与 Redis 连通性 |
| Prometheus 指标 | <http://127.0.0.1:5280/api/metrics> | 需在配置中打开 `Metrics.Enabled: true`，否则返回 404 |

### 默认账号

- 用户名：`admin`
- 初始密码：`Dragz123`（对应 `etc/admin-api.yaml` 中的 `Bootstrap.AdminPassword`，密码哈希由基线迁移写入）
- **开发模式（`AllowDevSecrets=true`）**：启动时保留 `Dragz123` 并清除 `must_change_password`，可直接登录使用，不会弹出改密窗口。
- **生产模式（`AllowDevSecrets=false`）**：启动时把公开的 `Dragz123` 轮换为配置的强密码并置 `must_change_password=true`；后端会让除改密和基础引导接口外的所有请求返回业务码 `40302`，前端自动弹出改密窗口。

:::note 初始密码只对全新数据库生效
密码哈希由迁移种子写入数据库。如果数据库已经初始化过，`Bootstrap.AdminPassword` 不会覆盖现有用户的密码。生产环境务必在首次登录后立即修改。
:::

## 3. 方式二：本地源码开发（手动运行进程）

这种方式适合边改边调：后端用 `go run` 自己启停，前端由 Vite 热更新（也可改用 `dev up` 与 `dev up admin-web` 管理进程）。

### 第一步：只启动 PostgreSQL 和 Redis

```bash
dev up infra
```

基础设施由 `../build/deploy/compose/compose.yaml` 定义，数据卷在停止后保留。

### 第二步：启动后端服务

打开两个终端（建议在 WSL2 / Linux 中）：

```bash
cd server

# 终端 1：HTTP API 服务（端口 5280），负责数据库迁移、菜单同步、插件启动
go run ./cmd/admin-api -f etc/admin-api.local.yaml

# 终端 2：定时任务调度与消费进程（可选，但启动后台账、定时公告等依赖它）
go run ./cmd/jobs-runner -f etc/jobs-runner.local.yaml
```

:::info 启动顺序有要求
`jobs-runner` 必须在 `admin-api` 之后启动，因为插件表迁移由 `admin-api` 的启动流程负责执行。另外，`admin-api` 与 `jobs-runner` 的 `Asynq.Location`（Cron 时区）配置必须保持一致。
:::

### 第三步：启动前端开发服务器

```bash
cd admin
pnpm install
pnpm dev
```

- Vite 监听 `0.0.0.0:5279`，访问 <http://127.0.0.1:5279>。
- `/api`（含 WebSocket）默认代理到 `http://127.0.0.1:5280`。
- Windows 上如果后端跑在 WSL 里且 `127.0.0.1` 不通，`vite.config.ts` 会自动探测 `localhost` 和 WSL 容器 IP；也可以显式指定：

```bash
# 临时指向其它后端（不要写进 vite.config.ts 提交）
VITE_API_TARGET=http://192.168.1.100:5280 pnpm dev
```

## 4. 首次登录后建议做的事

1. **修改初始管理员密码**（强制改密窗口会直接引导完成）。
2. **检查插件中心**：进入左侧顶级菜单「平台管理 → 插件管理」（菜单编码 `system_plugin`，路由 `/platform/plugins`，仅平台超管可见）。
   - `system`（系统核心）：`Builtin = true`，默认启用且不可停用。
   - 业务插件（`member` / `notice` 等）不再随核心仓库编译：它们由 `dragzer/build` 的对应 edition 装配进二进制，运行期未装配的插件不会出现在插件中心。
3. **配置基础集成**：在「配置管理」中按需配置存储（未配置对象存储前可使用 `local` 本地存储）、邮件 SMTP 和短信网关；未配置默认邮件/短信网关时，相关验证码与测试按钮会显示禁用态和引导提示。
4. **启用指标（可选）**：本地配置文件 `server/etc/admin-api.yaml` 和 `jobs-runner.yaml` 默认只给 `jobs-runner` 开了 `Metrics.Enabled: true`，如需 API 请求指标请为 `admin-api` 也加上：

```yaml
Metrics:
  Enabled: true
```

## 5. 端口冲突处理

本机 5432 / 6379 已被占用时，不要直接改仓库里的 compose 文件，可复制一份本地 override 并在命令里显式指定（或临时停掉占用端口的进程）：

```bash
cp ../build/deploy/compose/compose.yaml /tmp/dev-infra.local.yml
# 修改 /tmp/dev-infra.local.yml 里的 ports 后：
docker compose -f /tmp/dev-infra.local.yml up -d
```

宿主机 Go 服务的端口（5280）与前端端口（5279）分别由 `server/etc/*.local.yaml` 与 `admin/vite.config.ts` 决定。生产环境的端口覆盖方式见 [Docker Compose 部署](/deploy/docker)。

## 6. 一键验证脚本是否健康

```bash
# API 存活与就绪
curl --noproxy '*' -s http://127.0.0.1:5280/api/health
curl --noproxy '*' -s http://127.0.0.1:5280/api/ready

# 登录获取 accessToken（默认账号首次改密前其它接口会被 40302 拦截）
curl --noproxy '*' -s -X POST http://127.0.0.1:5280/api/auth/login \
  -H 'Content-Type: application/json' \
  -d '{"username":"admin","password":"Dragz123"}'
```

如果请求卡死或连接被拒，优先看 [常见问题：启动与数据库](/faq/startup)。

## 下一步

- [功能清单与菜单地图](/guide/feature-list)
- [配置文件全解](/guide/env-config)
- [本地源码开发部署细节](/deploy/local-dev)
