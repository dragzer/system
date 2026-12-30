# Docker Compose 部署（迁至 build 仓库）

本仓库只保留**本地开发基础设施**：`deploy/compose/docker-compose.dev-infra.yml`（仅 `postgres` + `redis`）与 `deploy/dev/*` 开发脚本（见 [本地源码开发部署](/deploy/local-dev)）。

业务镜像（`admin-api`、`jobs-runner`、`admin-web`、`postgres`）的构建、Compose 全栈编排、k3s 清单、发布产物与 `release.lock.json` / BOM 都在 [dragzer/build](https://github.com/dragzer/build) 仓库维护，由 `dzb` CLI 基于装配后的 staging 根目录完成。

## 归属速查

| 内容 | 现在的位置 |
| --- | --- |
| 镜像 Dockerfile | `dragzer/build` 的 `targets/{server/admin-api,server/jobs-runner,admin-web,postgres}` |
| 全栈 Compose（本地 / 生产基础设施） | `dragzer/build` 的 `deploy/local/compose/{docker-compose.yml,docker-compose.local.yml}` 与 `deploy/prod/compose/docker-compose.prod-infra.yml` |
| 部署脚本（`up.sh` / `ps.sh` / `logs.sh` / `down.sh` / `reset.sh`） | `dragzer/build` 的 `deploy/local/`（Windows `.bat` 统一调用 WSL bash） |
| k3s 清单与脚本 | `dragzer/build` 的 `deploy/prod/k3s/` |
| 装配、校验、打包、发行 | `dzb` CLI（见 `dragzer/build/README.md` 与 `docs/deploy.md`） |
| 本地开发基础设施（postgres + redis） | 本仓库 `deploy/compose/docker-compose.dev-infra.yml` |
| RLS 角色与授权 SQL | 本仓库 `deploy/db/postgres-init.sql` |

## 仍需了解的数据库初始化约定

本仓库的 `deploy/db/Dockerfile.postgres` 把 SQL 文件**烘焙进镜像**的 `/docker-entrypoint-initdb.d/`：

```dockerfile
COPY server/migrations/*.sql /docker-entrypoint-initdb.d/
COPY deploy/db/postgres-init.sql /docker-entrypoint-initdb.d/999_roles.sql
```

- 好处：不依赖 Docker Desktop 的宿主机目录 bind mount 文件共享（Windows 未共享路径或 CI runner 上也能直接起库）。
- `999_roles.sql` 刻意排在所有 `00N_*.sql` 迁移之后执行，保证它重设表/函数所有权给 `dragz_migrate`、授权 `dragz_app`/`dragz_platform` 时，所有迁移建的表都已存在。
- 镜像里的 SQL **只在数据卷为空的第一次启动执行一次**（initdb 机制），之后改 `server/migrations/` 不会自动作用于已存在的卷，而是由 `admin-api` 启动时的 `schema_migration` 台账增量补齐新编号迁移。插件迁移由 `admin-api` 启动时以 `dragz_migrate` 身份执行。

## 生产部署

正式部署（Compose 全栈、K3s、监控告警、上线加固）请直接阅读 `dragzer/build` 的部署文档：

- `dragzer/build/docs/deploy.md`（镜像构建、Compose 启动、k3s 流程、部署包）
- `dragzer/build/docs/release.md`（发布与 `release.lock.json` / BOM）
- `dragzer/build/docs/secrets.md`（生产密钥与强校验项）
