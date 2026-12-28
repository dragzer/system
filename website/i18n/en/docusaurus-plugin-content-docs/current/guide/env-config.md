# Complete solution to configuration files

Both backend processes specify YAML configuration files through the `-f` parameter, and the loading logic is located at `backend/internal/config/config.go`:

```go
conf.MustLoad(*configFile, &c, conf.UseEnv())
```

- `config.Config` embeds go-zero's `rest.RestConf` (standard fields such as `Host`, `Port`, `Timeout`, `MaxBytes`, `Log` are directly available).
- With the addition of `conf.UseEnv()`, environment variables can override fields in YAML, which are heavily used in container and K3s deployments (e.g. K3s manifests to inject DSNs and keys). Nested fields are written in environment variables according to go-zero's field name mapping rules; the corresponding process needs to be restarted after modifying the configuration.

## 1. admin-api.yaml complete example and field description

Reference files: `backend/etc/admin-api.yaml` (local development) and `backend/etc/admin-api.docker.yaml` (container environment).

```yaml
Name: admin-api
Host: 0.0.0.0
Port: 5280
Timeout: 10000          # Request timeout (milliseconds)
MaxBytes: 8388608       # Maximum number of bytes in the request body (default 8 MiB, uploaded files are also subject to storage configuration limits)

# Local development only: Allows the use of development default keys built into the code. production must be set to false!
AllowDevSecrets: true

Database:
  Driver: postgres
  # Runtime App Connection: Production must be a non-superuser role with NOBYPASSRLS (dragz_app)
  DataSource: postgres://dragz_app:password@127.0.0.1:5432/dragz?sslmode=disable
  # Structure migration role (has table ownership, used for core/plugin migration and seed): Leave blank to fallback DataSource
  MigrateDataSource: postgres://dragz_migrate:password@127.0.0.1:5432/dragz?sslmode=disable
  # Cross-tenant platform connection (BYPASSRLS): Leave blank to fallback DataSource
  PlatformDataSource: postgres://dragz_platform:password@127.0.0.1:5432/dragz?sslmode=disable

Redis:
  Host: 127.0.0.1:6379
  Type: node
  # Pass: ""

Asynq:
  Concurrency: 10       # admin-api Mainly used as a client to join the team
  Queues:
    default: 3
  # Location: Asia/Shanghai

Auth:
  AccessSecret: development-only-replace-before-production-123456
  AccessExpire: 900           # Access Token Validity period (seconds), default 15 minutes
  RefreshExpire: 604800       # Refresh Token Validity period (seconds), default 7 days
  Issuer: dragz-admin
  RefreshCookieName: ua_refresh_token
  CookieSecure: false         # Production HTTPS environments must be set to true
  CookieDomain: ""            # Set it when you need to share cookies across subdomains, such as .example.com

# Optional: Resolve tenants by Host
# TenantHost:
#   BaseDomain: localhost           # Enable subdomain name resolution in the form of {slug}.localhost; leave it blank to match only verified custom domain names
#   PlatformHosts:                  # Never force a tenant's platform host (localhost, 127.0.0.1, and all pure IPs are always considered platform hosts)
#     - admin.example.com

Bootstrap:
  AdminUsername: admin
  AdminPassword: Dragz123     # Only used to create a bootstrap administrator if the user table is empty; must correspond to the SQL seed hash

Security:
  # base64 Must be exactly 32 bytes after encoding/decoding (AES-256-GCM master key)
  ConfigMasterKey: MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=

Metrics:
  Enabled: true               # Open /api/metrics (closed by default, access returns 404 when closed)
```

### Field grouping description

| Group | Key fields | Instructions and Notes |
| --- | --- | --- |
| Service basics | `Host` / `Port` / `Timeout` / `MaxBytes` | go-zero REST native configuration; `MaxBytes` exceeding the limit will be rejected by the HTTP layer (default 8 MiB) |
| `Database` | `Driver` | Only accept `postgres` or `postgresql` (case insensitive), other values will start reporting an error |
| `Database` | `DataSource` | Business running connections. In the production environment, if the role is a super user or has `BYPASSRLS`, the startup self-check will refuse to start. |
| `Database` | `MigrateDataSource` | The identity used by `ctx.SchemaDB` is only used for migration, seeding and bootstrapping administrator creation, and is not used by business handlers. |
| `Database` | `PlatformDataSource` | The identity used by `ctx.PlatformDB`, used for platform super management console, member query before login, and cross-tenant background tasks |
| `Auth` | `AccessSecret` | JWT HMAC signing key, production requires non-default value and length `>= 32` characters |
| `Auth` | `AccessExpire` / `RefreshExpire` | Units are **seconds** |
| `Auth` | `RefreshCookieName` / `CookieSecure` / `CookieDomain` | Refresh Token is placed in HttpOnly Cookie; cross-subdomain Cookie scenarios need to adjust the code or proxy in conjunction with the `SameSite` policy |
| `Bootstrap` | `AdminUsername` / `AdminPassword` | The administrator is only created when `sys_user` is empty; no more creation is done when the baseline SQL has been planted in `admin` |
| `Security` | `ConfigMasterKey` | Encrypt sensitive configurations in the database (social `client_secret`, storage AK/SK, SMTP passwords, SMS keys). **admin-api and jobs-runner must be consistent**. After replacement, all historical ciphertext cannot be decrypted. |
| `TenantHost` | `BaseDomain` / `PlatformHosts` | Turn off subdomain slug resolution when leaving `BaseDomain` blank, but the verified custom domain name in `sys_tenant_domain` can still be accurately matched |
| `Metrics` | `Enabled` | Enable in-process request count, latency summary, number of in-transit requests, and process startup time metrics |
| top level | `AllowDevSecrets` | Control two security behaviors at the same time: ① Skip default key rejection verification; ② Allow local `http://` OAuth endpoint and private network address detection. Production must be `false` |

## 2. jobs-runner.yaml field description

Reference document: `backend/etc/jobs-runner.yaml`.

```yaml
Name: jobs-runner
Host: 127.0.0.1           # Probes and indicators HTTP service listening address (changed to 0.0.0.0 in K3s)
Port: 8890
AllowDevSecrets: true

Database:
  Driver: postgres
  DataSource: postgres://dragz_app:password@127.0.0.1:5432/dragz?sslmode=disable
  PlatformDataSource: postgres://dragz_platform:password@127.0.0.1:5432/dragz?sslmode=disable

Redis:
  Host: 127.0.0.1:6379
  Type: node

Asynq:
  Concurrency: 10
  Queues:
    platform: 10          # Queue name -> Consumption weight; all built-in tasks enter the platform queue
  Location: Asia/Shanghai # Five-segment Cron parsing time zone; leave blank to use process local time zone time.Local
  ShutdownTimeoutSeconds: 60  # K8s The maximum number of seconds to wait for in-flight tasks to complete during a graceful shutdown

Metrics:
  Enabled: true           # jobs-runner Indicators enabled by default

Auth:
  AccessSecret: ...       # Verify configuration consistency, which must be the same as admin-api
  AccessExpire: 900
  RefreshExpire: 604800
  Issuer: dragz-admin
  RefreshCookieName: ua_refresh_token

Bootstrap:
  AdminUsername: admin
  AdminPassword: ...

Security:
  ConfigMasterKey: ...    # Must be completely consistent with admin-api (tasks such as cleaning up storage test files require decryption of AK/SK)
```

### jobs-runner special behavior

- **It does not do core/plugin DDL migration**: The code comments clearly state that `jobs-runner` must be started after `admin-api`, and the dependency table structure is in place.
- **Built-in HTTP endpoint** (listening to `Host:Port`):
  - `/api/health`: Process survival returns 200;
  - `/api/ready`: Check the running status, database Ping and Redis Ping, return `schedulerLeader` (whether the current leader) and `timezone` when 200;
  - `/api/metrics`: When `Metrics.Enabled = true`, output the task execution, scheduler Leader, skip overlap number and Asynq queue depth indicators, otherwise 404.

## 3. Production key verification rules

`Config.Validate()` is executed on startup (unless `AllowDevSecrets: true`):

1. `Database.Driver` can only be `postgres` / `postgresql` (no matter what the value of `AllowDevSecrets` is checked).
2. `Auth.AccessSecret` cannot be empty, cannot be equal to the built-in default value `development-only-replace-before-production-123456`, and must be at least 32 characters in length.
3. `Security.ConfigMasterKey` cannot be empty or equal to the development default `MDEyMzQ1Njc4OWFiY2RlZjAxMjM0NTY3ODlhYmNkZWY=`.
4. `Bootstrap.AdminPassword` cannot be equal to the default placeholder value `Admin12345!` in the code (note that it is two different constants from `Dragz123` in the local yaml).
5. Even if the key verification passes, `NewContext` will also check the role attribute of `Database.DataSource`: if it is `BYPASSRLS` or super user, it will refuse to start in production mode.

## 4. How to generate secure random keys

Execute in Linux/WSL2:

```bash
# JWT Signing key (>= 32 characters, 48 bytes random base64 recommended)
openssl rand -base64 48

# AES-256-GCM ConfigMasterKey(must decode to exactly 32 bytes)
openssl rand -base64 32

# Database password / Redis password
openssl rand -hex 24
```

:::danger Don't treat ConfigMasterKey as a normal configuration that can be rotated at will
All `enc:v1:` prefixed ciphertexts (SMTP passwords, social secrets, storage keys) in the database are encrypted with it. If it must be replaced, the old value needs to be decrypted and exported first, and then re-encrypted with the new key and stored in the database. Otherwise, `encrypted secret ...` or authentication failure will be reported. When packaging, deploying or upgrading K3s, also ensure that both processes (`admin-api` and `jobs-runner`) are updated simultaneously.
:::

## 5. Business runtime parameters (system configuration in the database)

In addition to YAML files, runtime parameters such as login policy, verification code type, minimum password length, invitation validity period, date format, announcement cancellation window, etc. are stored in the database `sys_config` and `sys_tenant_config` tables. After being modified in the background "Configuration Management" and "Tenant Settings", they will take effect immediately without restarting. See [Configuration center](/features/config) for details.
