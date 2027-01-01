# Monitoring alarms and online security

This article explains dragz’s built-in health probes, Prometheus indicators, task running status monitoring methods, and safety checklists before and after production goes online.

## 1. Probe endpoint integration with container orchestration

| endpoint | Certification | Check content | Applicable probe |
| --- | --- | --- | --- |
| `GET /api/health` | public | Process survival (fixed return `status: ok`) | Docker `HEALTHCHECK`, K8s `livenessProbe` |
| `GET /api/ready` | public | PostgreSQL `PingContext` + Redis `Ping()` (when `ctx.Cache != nil`); any failure returns HTTP 503 + `code: 50300` | K8s `readinessProbe` (`jobs-runner` is used) |
| `GET /healthz` | Public (Nginx) | The front-end Nginx directly returns `200 ok` (`access_log off`) | Front-end container/K8s probe |
| `GET /api/metrics` | Public, controlled by configuration switches | Prometheus text format indicator; returns **404** when `Metrics.Enabled: false` | Prometheus/VictoriaMetrics scraping |

### Probe configuration in each deployment form

- **Local Docker Compose**: `postgres` uses `pg_isready -U ... -d ...`, `redis` uses `redis-cli ping` (`redis-cli -a $REDIS_PASSWORD ping | grep PONG` for production), `admin-api` uses `wget -q -O - http://127.0.0.1:5280/api/health` in the container, `admin-web` uses `wget` to request `/healthz`.
- **K3s Checklist**:
  - `admin-api`: Readiness/liveness are both marked as `/api/health` (because `admin-api` startup itself strongly relies on migration completion, the process can monitor HTTP, which means the startup link has been completed).
  - `jobs-runner`: For readiness, `/api/ready` (queue consumers must be able to connect to Redis/PG before receiving traffic/determining liveness), and for liveness, `/api/health`.
  - All Pods are configured with `automountServiceAccountToken: false` to reduce unnecessary exposure of API credentials within the cluster.

## 2. Enable and configure Prometheus indicators

Turn on the switch in the YAML configuration (the process needs to be restarted after modification):

```yaml
Metrics:
  Enabled: true
```

Default behavior:
- `admin-api` needs to be explicitly enabled in the local example configuration; `jobs-runner` is enabled by default in the local/production configuration (`Metrics.Enabled: true` in K3s `config/jobs-runner.yaml`).
- K3s `jobs-runner.yaml` has declared fetch annotations in the Pod template:
  ```yaml
  prometheus.io/scrape: "true"
  prometheus.io/path: /api/metrics
  prometheus.io/port: "5890"
  ```
  If you use Prometheus Operator (ServiceMonitor) instead of annotation automatic discovery, you need to build your own ServiceMonitor to point to `jobs-runner:5890` and `admin-api:5280`.

:::warning `/api/metrics` is a public route, do not directly expose the public network
`/api/metrics` in `routes.go` is declared as `Public: true`, which adopts the same exposure model as `/api/health`: it is designed to only allow access to **intranet crawlers**. Since Ingress forwards all `path: /api` prefixes, public network users can theoretically access `https://yourdomain/api/metrics`. It is recommended for production to add Middleware to Traefik Ingress to deny public network access to `/api/metrics`, or block the path at the Nginx/border gateway layer (only the intranet segment is allowed).
:::

## 3. Indicator list and meaning

### 3.1 HTTP process indicators (`internal/metrics/metrics.go`, common to admin-api and jobs-runner probe ports)

| Indicator name | Type | Label/Description |
| --- | --- | --- |
| `dragz_http_requests_total` | counter | Total number of requests, labeled `method` (HTTP method), `route` (route template), `status` (HTTP status code string) |
| `dragz_http_request_duration_seconds_sum` / `_count` | summary | Accumulation and number of request times (can be calculated as average delay) |
| `dragz_http_requests_in_flight` | gauge | Number of requests currently being processed in transit |
| `dragz_process_start_time_seconds` | gauge | Unix timestamp of process start (can be used to calculate process uptime or detect restarts) |

### 3.2 Scheduled tasks and queue indicators (`internal/metrics/jobs.go` and `jobs/runner/server.go`, `jobs-runner:5890`)

| Indicator name | Type | Description |
| --- | --- | --- |
| `dragz_job_executions_total` | counter | Number of task executions, tags `handler`, `trigger` (scheduled/manual), `result` (success/failure) |
| `dragz_job_duration_seconds_sum` / `_count` | counter | Press `handler`/`trigger`/`result` to count the total time and number of tasks |
| `dragz_job_executions_in_flight` | gauge | The number of task attempts currently being executed |
| `dragz_job_scheduler_leader` | gauge | Whether the current instance is a Cron scheduling leader (`1` is yes, `0` is no). **The entire cluster should be exactly 1 at any time in multiple replicas** (except for a very short window when the master is being re-elected) |
| `dragz_job_scheduler_reconciles_total` / `dragz_job_scheduler_reconcile_failures_total` | counter | The total number of times the scheduler aligns database task definitions and the number of failures (continuous growth of failures indicates DB/Redis exceptions) |
| `dragz_job_overlap_skipped_total` | counter | The number of times the last round of tasks has not been completed yet and the current round of triggers has been skipped (to prevent overlapping queues); the continuous growth indicates that the Cron cycle is shorter than the task time |
| `dragz_job_scheduler_register_failures_total` | counter | The number of failures to register tasks to the asynq scheduler (such as illegal Cron expressions) |
| `dragz_asynq_queue_tasks` | gauge | Count the number of queue tasks by `queue` and `state` (`pending`, `active`, `scheduled`, `retry`, etc.); **Only expose the actual consumption queues such as `platform`** |
| `dragz_asynq_queue_latency_seconds` | gauge | Delay seconds of the oldest pending task in each queue (core indicator of task backlog) |
| `dragz_asynq_queue_scrape_error` | gauge | `1` indicates that fetching asynq queue statistics itself failed (such as Redis disconnection) |

Note: The queue names of all built-in tasks are `platform` (`QueueFor` of `internal/jobs/handlers.go` always returns `platform`). `Asynq.Queues` in K3s `jobs-runner.yaml` is also configured with `platform: 10`, so don’t just focus on the `default` queue for dashboards and alarms.

## 4. Recommended alarm rules (PromQL example)

The following expressions can be configured directly to Prometheus Alertmanager / Grafana alerts:

| Alarm | Example PromQL / Conditions | meaning and disposition |
| --- | --- | --- |
| Readiness probe failed | `up{job="dragz"} == 0` or continuous crawling of `/api/ready` non-200 for more than 2 minutes | Instance downtime, DB or Redis connection exception |
| High 5xx ratio | `sum(rate(dragz_http_requests_total{status=~"5.."}[5m])) / sum(rate(dragz_http_requests_total[5m])) > 0.05` | Lasts 5 minutes 5xx ratio exceeds 5% |
| Increasing task failures | `increase(dragz_job_executions_total{result!="success"}[10m]) > 10` | Check `sys_scheduled_job_log.error_message` with specific `handler` |
| The queue is seriously backlogged | `max(dragz_asynq_queue_latency_seconds{queue="platform"}) > 300` lasts 5 minutes | The oldest task queued for more than 5 minutes: insufficient worker concurrency, slow Redis, or an infinite loop of a task |
| Queue fetch failed | `dragz_asynq_queue_scrape_error == 1` lasts 3 minutes | Unable to connect to Redis, the task may be completely stopped. |
| No scheduling leader | `sum(dragz_job_scheduler_leader) == 0` lasts 3 minutes (multi-copy environment) | All `jobs-runner` are not elected leaders, and Cron is no longer triggered; check Redis connectivity |
| Too many task retries/restarts | `time() - max(dragz_process_start_time_seconds) < 120` triggers frequently | Process crashes and restarts repeatedly (OOM or panic) |

> Note: The complete set of tags for HTTP indicators is fixed to `{method, route, status}` (see the `labels()` function of `metrics.go`), and `method="GET"` or specific `route` can be added as needed to narrow the range.

## 5. Log and business audit monitoring

### 5.1 Log location

- Both Go service configurations are `Log.Mode: console` and `Encoding: plain` (go-zero standard log output is to stdout/stderr):
  - Local development (managed by the `dev` CLI): `build/.dev/logs/admin-api.log` and `jobs-runner.log`; follow with `dev logs -f admin-api`.
  - Docker/K3s: Managed by the deployment stack of `dragzer/build`, `docker logs dragz-admin-api-1` or `kubectl -n dragz-prod logs -f deploy/admin-api`.
  - K3s: `sudo k3s kubectl -n dragz-prod logs -f deploy/admin-api`. The host compose database/Redis has been configured with `max-size: 20m, max-file: 5` log rolling to prevent the disk from becoming full.
- During the startup phase, focus on **`WARNING: database role ... is SUPERUSER/BYPASSRLS`** in the output: seeing it means that your `DataSource` has the wrong identity (the application startup self-check will reject superuser/BYPASSRLS in `context.go`, but `plugin.sql` bootstraps the connection through `MigrateDataSource`. If the migrated role brings BYPASSRLS, this warning will be displayed to remind you to check role separation).

### 5.2 In-database audit (operation and maintenance security audit data source)

| table | Monitoring concerns |
| --- | --- |
| `sys_operation_log` | Sensitive permission changes (`role.grant`, `user.reset-password`), high failure rate, exception `ip`; `request_id` and response header `X-Request-ID` can be connected in series for a single request |
| `sys_login_log` | `is_suspicious = true`, `success = false` centralized outbreak (credential stuffing/brute force cracking), remote `location` login |
| `sys_plugin` | `last_error` non-null indicates that an error was reported when the plugin was enabled/run last time. You should pay attention to it on the plugin management page or SQL inspection. |
| `sys_tenant_impersonation` | The operation of over-managing tenants requires auditing whether `reason`, `started_at`, and `expires_at` have expired and not been closed (`ended_at IS NULL` and `expires_at` have expired) |

## 6. Production safety checklist

Check each item before going online (some mandatory checks have been built into the code and scripts, but manual confirmation is still required):

### 6.1 Configuration and keys

- [ ] `AllowDevSecrets: false` (both `admin-api` and `jobs-runner` must be `false`). When `false`, the backend will refuse to develop the default JWT key, the default `ConfigMasterKey`, weak Bootstrap ciphers, and limit HTTP clear text OAuth endpoints and private network SSRF detection.
- [ ] `Auth.AccessSecret` is a high-strength random string of at least 32 characters; `Security.ConfigMasterKey` is a base64-encoded 32-byte random value, and **`admin-api` and `jobs-runner` are exactly the same**.
- [ ] Do not replace `CONFIG_MASTER_KEY` individually between running multiple instances: after replacement, all old ciphertexts (social `client_secret`, storage AK/SK, SMTP password, SMS AK/SK) cannot be decrypted. If rotation is really necessary, the machine must be stopped and the credentials must be re-entered one by one in the background.
- [ ] `Auth.CookieSecure: true` (HTTPS production must be turned on, otherwise HttpOnly Refresh Cookie will be transmitted with plaintext HTTP), `CookieDomain` matches the actual visited domain name.

### 6.2 Database and RLS

- [ ] `Database.DataSource` with `dragz_app` (`NOSUPERUSER NOBYPASSRLS`) - The code startup self-test finds that superuser or BYPASSRLS will directly refuse to start (`context.go`).
- [ ] `Database.MigrateDataSource` uses `dragz_migrate`, `Database.PlatformDataSource` uses `dragz_platform` (BYPASSRLS is limited to cross-tenant platform logic and must not be used for business DSN).
- [ ] All passwords in `.env.prod` of the `dragzer/build` deployment stack have been changed from the default values ​​(`deploy-app.sh` will be hard intercepted), and the password after `ALTER ROLE` in the database is consistent with `.env.prod`.
- [ ] PostgreSQL 5432 and Redis 6379 are only bound to the intranet IP (`DB_BIND_IP`), and the public network security group is only open to 80/443 (and SSH 22 from restricted sources).

### 6.3 Transmission, anti-generation and front-end security headers

- [ ] Enable HTTPS and configure a valid TLS certificate (cert-manager `dragz-tls` status is `Ready=True`); force HTTP to jump to HTTPS.
- [ ] Nginx has configured security response headers (warehouse `nginx.admin.conf` / `nginx.admin.prod.conf` is built-in): `X-Content-Type-Options: nosniff`, `X-Frame-Options: DENY`, `Referrer-Policy`, `Permissions-Policy`, `Content-Security-Policy` (the production version also contains `Strict-Transport-Security: max-age=31536000; includeSubDomains`).
  - These security headers are deliberately added only to the `location /` SPA shell and not to the API proxy response to prevent `X-Frame-Options: DENY` from interfering with the same-origin PDF preview iframe.
- [ ] WebSocket `/api/ws` has correctly forwarded the `Upgrade`/`Connection` header and **closed access_log** (because the URL query contains `?token=`, writing to the access log will leak the token; the warehouse Nginx configuration has set `access_log off` for `location = /api/ws`). If there is a layer of cloud load balancing or an outer layer of Nginx in front, the outer layer must also confirm that `/api/ws` does not record the complete query.
- [ ] The front-end upload limit `client_max_body_size` (`20m` in Nginx) is not less than the upper limit of business expectations, and the back-end `MaxBytes` is matched with the storage `max_file_size`.
- [ ] Close or restrict public network access to `/api/metrics`.

### 6.4 Finalization of first online launch

- [ ] Immediately change the initial administrator password (SQL seed `admin`, the initial password is `Dragz123`), and create independent accounts + roles for operators according to the principle of least privilege, and do not share super management.
- [ ] In "Plugin Management", confirm that core dependent plugins and required plugins such as `notice` are enabled, without `lastError`; the menu tree has been initialized as expected (`Tenant Center`, `Platform Management`, `Operation and Maintenance Audit`).
- [ ] Configure the official sending channel in "Email Management"/"SMS Management" and do a template test sending (if not configured, the invitation email and password retrieval process will fail due to `50300`).
