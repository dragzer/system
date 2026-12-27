# K3s 生产环境部署（迁至 build 仓库）

k3s 的清单、配置模板、部署脚本与说明文档已整体迁到 [dragzer/build](https://github.com/dragzer/build) 仓库的 `deploy/k3s/` 目录：

| 文件 | 说明 |
| --- | --- |
| `deploy/k3s/README.md` / `README_CN.md` | 集群准备、部署步骤与排障 |
| `deploy/k3s/namespace.yaml` / `admin-api.yaml` / `admin-web.yaml` / `jobs-runner.yaml` | 工作负载清单 |
| `deploy/k3s/ingress.yaml` / `tls.yaml` | 入口与 TLS |
| `deploy/k3s/external-db.yaml.tpl` / `deploy/compose/docker-compose.prod-infra.yml` | 使用宿主机外部 PostgreSQL/Redis 的方案 |
| `deploy/k3s/config/{admin-api,jobs-runner}.yaml` | 集群内配置模板 |
| `deploy/k3s/build-and-push.sh` / `deploy.sh` / `deploy-app.sh` / `scripts/bootstrap-server.sh` | 构建推送与部署脚本 |

生产发布以 `dragzer/build` 的 `release.lock.json` 与 `release.json` 为准，镜像与部署包由 `dragzer-build` 生成（见 `dragzer/build/docs/deploy.md` 与 `docs/release.md`）。

与核心仓库相关的约定不变：

- 数据库仍由 `deploy/db/postgres-init.sql` 创建 `dragz_app` / `dragz_migrate` / `dragz_platform` 三个身份并授权；应用连接串的 `Database.DataSource` 必须使用 `dragz_app`（无 `BYPASSRLS`），否则行级隔离不生效。
- 线上必须关闭开发便利项：`AllowDevSecrets: false`、`CookieSecure: true`、非默认密钥、`DB_BIND_IP` 仅绑定内网地址；细节见 `dragzer/build/docs/secrets.md`。
- 核心迁移位于 `backend/migrations/`（`001` 基线 + 后续 `NNN_*.sql`）；插件自有迁移随插件包下发，由 `admin-api` 启动时以 `dragz_migrate` 身份执行。
