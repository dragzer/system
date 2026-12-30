# Docker Compose 部署（统一在 build 仓库）

本仓库只保留宿主源码与文档。本地开发基础设施（postgres + redis）、开发 CLI、业务镜像构建、Compose 全栈编排、k3s 清单与发行产物统一位于 [dragzer/build](https://github.com/dragzer/build) 的 `deploy/`。

## 归属速查

| 内容 | 位置 |
| --- | --- |
| 本地开发 CLI（infra / server / admin / plugin-run） | `dragzer/build/deploy/dev-cli/` |
| 本地开发 GUI | `dragzer/build/deploy/dev-gui/`（`build/bin/dev-gui.exe`） |
| 本地开发基础设施（postgres + redis） | `dragzer/build/deploy/compose/compose.yaml` |
| RLS 角色与授权 SQL | `dragzer/build/deploy/config/postgres/postgres-init.sql` |
| 镜像 Dockerfile | `dragzer/build/deploy/docker/` |
| 部署脚本（deploy.sh / migrate.sh / backup.sh 等） | `dragzer/build/deploy/scripts/` |
| k3s 清单与脚本 | `dragzer/build/deploy/k8s/` |
| 装配、校验、打包、发行 | `dzb` CLI（见 `dragzer/build/README.md` 与 `docs/deploy.md`） |

本地源码开发见 [本地源码开发部署](/deploy/local-dev)，或直接运行 `dev-gui`。

## 数据库初始化约定

`build/deploy/compose/compose.yaml` 把 `config/postgres/postgres-init.sql` 挂载为 `/docker-entrypoint-initdb.d/10-roles.sql`，仅在数据卷为空的第一次启动执行，创建 `dragz_app` / `dragz_migrate` / `dragz_platform` 三个角色并把 `public` schema 交给 `dragz_migrate`。`deploy/scripts/migrate.sh` 会对已有库幂等重跑该脚本并用 `deploy/.env` 重设角色密码。

## 生产部署

正式部署（Compose 全栈、K3s、监控告警、上线加固）请阅读 `dragzer/build` 的部署文档：

- `dragzer/build/docs/deploy.md`
- `dragzer/build/docs/release.md`
- `dragzer/build/docs/secrets.md`
