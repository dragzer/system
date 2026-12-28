# Unified Platform Service Architecture Design (v1)

**English** | [中文](../../../zh/server/docs/PLATFORM_SERVICE.md)

> First-version decision: service configuration is managed centrally by the platform; tenants cannot choose providers or enter API keys, and all tenants share platform services. Usage is accounted per tenant, quotas are limited by plan, and costs are consolidated at the platform level. BYOS (bring your own service) is reserved at the interface layer only, with no implementation.

## 1. Overall architecture

```
Tenant business code (plugins / core modules)
        │  depends only on Scene, never on a provider
        ▼
ServiceHub (internal/servicehub) — single choke point
  1. Resolve(tenantID, scene)        scene → platform-configured provider instance (primary/backup by priority)
  2. QuotaCheck(tenantID, scene)     reads sys_usage_counter, returns dedicated error on excess
  3. RateLimit(tenantID, scene)      in-process token bucket preventing one tenant from exhausting a shared key
  4. Driver.Do(...)                  invokes the concrete driver
  5. Meter(...)                      writes sys_usage_record + upserts sys_usage_counter
        ▼
Driver implementations (reuse existing packages)
  OSS    → internal/filestore.Provider (existing interface unchanged)
  SMS    → smsDriver in hub (Alibaba Cloud / Tencent Cloud)
  Mail   → mailDriver in hub (SMTP)
  AI     → aiDriver in hub (OpenAI-compatible protocol)
  Pay    → payDriver in hub (platform collection scenarios only)
```

Key constraints:

- **Business code only writes Scene string constants** (e.g. `oss.attachment`, `sms.verification_code`) and never knows about providers.
- **The Resolver signature includes `tenantID` from day one**. v1 ignores tenant differences and only reads platform config; when BYOS is enabled later, add a "tenant override → platform fallback" step inside Resolver with zero changes to callers.
- **Metering, quota checks and rate limiting all happen inside the Hub**; business code must not instrument them, otherwise BYOS expansion will miss metering.
- **Platform config changes take effect hot**: the Hub holds a versioned cache; saving in the admin UI increments the version to trigger a reload without restarting.

## 2. Data model (core baseline `001_system_init.sql`)

### 2.1 Platform tables (no `tenant_id`, no tenant RLS)

```sql
-- Provider driver catalog (s3 / aliyun-sms / smtp / openai / wechat-pay ...)
CREATE TABLE IF NOT EXISTS sys_service_provider (
  id BIGSERIAL,
  code VARCHAR(64) NOT NULL,
  driver_type VARCHAR(64) NOT NULL,
  name VARCHAR(128) NOT NULL,
  remark VARCHAR(500) NOT NULL DEFAULT '',
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (id),
  UNIQUE (code)
);

-- Scene instances: a scene can have multiple rows (priority order = primary/backup failover)
CREATE TABLE IF NOT EXISTS sys_platform_service (
  id BIGSERIAL,
  scene VARCHAR(128) NOT NULL,          -- oss.attachment / sms.verification_code / mail.transactional / ai.chat / pay.platform
  provider_id BIGINT NOT NULL REFERENCES sys_service_provider (id),
  config JSONB NOT NULL DEFAULT '{}',   -- non-sensitive config (endpoint, bucket, region, from, etc.)
  secret_enc TEXT NOT NULL DEFAULT '',  -- SecretBox encrypted (enc:v1: prefix), AccessKey/SecretKey/AppKey
  priority INT NOT NULL DEFAULT 100,    -- lower number = primary; on health/call failure, fail over to next row
  enabled BOOLEAN NOT NULL DEFAULT TRUE,
  last_health_at TIMESTAMPTZ NULL,
  last_health_ok BOOLEAN NULL,
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (id),
  UNIQUE (scene, provider_id)
);
CREATE INDEX IF NOT EXISTS idx_platform_service_scene
  ON sys_platform_service (scene, priority) WHERE enabled;
```

Tenant RLS is not enabled on platform tables (no `tenant_id`). Access boundaries are enforced in two layers: tenant-side HTTP APIs expose no routes for these tables; at the SQL layer these tables appear only in `dragz_migrate` / `dragz_platform` and platform-side queries of the application role.

### 2.2 Usage tables (with `tenant_id`, standard RLS)

```sql
CREATE TABLE IF NOT EXISTS sys_usage_record (
  id BIGSERIAL,
  tenant_id BIGINT NOT NULL,
  scene VARCHAR(128) NOT NULL,
  provider_id BIGINT NOT NULL,
  quantity BIGINT NOT NULL DEFAULT 1,   -- call count / bytes / tokens, distinguished by unit
  unit VARCHAR(16) NOT NULL DEFAULT 'call',
  cost NUMERIC(12,6) NOT NULL DEFAULT 0,-- platform-side cost (provider unit price × usage) for cost analysis
  ref_type VARCHAR(64) NOT NULL DEFAULT '',
  ref_id VARCHAR(64) NOT NULL DEFAULT '',
  created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (id)
);
CREATE INDEX IF NOT EXISTS idx_usage_record_tenant
  ON sys_usage_record (tenant_id, scene, created_at DESC);
-- + trg_fill_tenant_id / ENABLE & FORCE RLS / tenant_isolation policy (follow 013 pattern)

-- Daily aggregation, rolled up by jobs-runner from sys_usage_record; also serves as counter reconciliation baseline
CREATE TABLE IF NOT EXISTS sys_usage_daily (
  tenant_id BIGINT NOT NULL,
  day DATE NOT NULL,
  scene VARCHAR(128) NOT NULL,
  quantity BIGINT NOT NULL DEFAULT 0,
  cost NUMERIC(12,6) NOT NULL DEFAULT 0,
  updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
  PRIMARY KEY (tenant_id, day, scene)
);
```

### 2.3 Reuse existing tables, create no new ones

| Existing table | Purpose |
| --- | --- |
| `sys_plan_entitlement` | Plan quota definitions, with `entitlement_key` convention `service.<scene>.<period>`, e.g. `service.oss.attachment.monthly_bytes` |
| `sys_usage_counter` | Real-time counter for quota checks: `(tenant_id, quota_key=service.<scene>, period_key=202611)`; Hub uses `INSERT ... ON CONFLICT DO UPDATE SET used_value = used_value + $n RETURNING used_value` to increment and read back in one step |
| `sys_tenant_subscription` | Determines the tenant's current plan to fetch entitlement limits |

Note: if `sys_usage_record` / `sys_usage_daily` create indexes synchronously in `bootstrapStatements`, raw `ON CONFLICT (col...)` clauses must match the unique index exactly, avoiding startup error 42P10 (following an existing lesson).

## 3. Go layer design (`internal/servicehub`)

```go
type Scene string

const (
    SceneOSSAttachment  Scene = "oss.attachment"
    SceneSMSVerifyCode  Scene = "sms.verification_code"
    SceneMailTrans      Scene = "mail.transactional"
    SceneAIChat         Scene = "ai.chat"
    ScenePayPlatform    Scene = "pay.platform"
)

// Driver contract: one minimal interface per service type; OSS directly reuses filestore.Provider
type SMSDriver interface {
    Send(ctx context.Context, to, templateID string, params map[string]string) error
}
type MailDriver interface {
    Send(ctx context.Context, m Mail) error
}
type AIDriver interface {
    Chat(ctx context.Context, req AIRequest) (AIResponse, error)
}
type PayDriver interface { // v1 platform collection only
    CreateOrder(ctx context.Context, o PayOrder) (PayResult, error)
}

type Hub struct { /* resolver cache + limiter + meter */ }

// Entry points: in v1 tenantID is used only for metering and quotas, not resolution
func (h *Hub) SMS(tenantID int64) SMSDriver
func (h *Hub) Mail(tenantID int64) MailDriver
func (h *Hub) AI(tenantID int64) AIDriver
func (h *Hub) OSS(tenantID int64) filestore.Provider // wraps the existing Provider with metering/quotas
```

Example call chain (SMS verification code):

```go
err := h.SMS(tenantID).Send(ctx, phone, tplLogin, map[string]string{"code": code})
// Inside Hub: resolve (primary/backup) → rate limit → driver send → meter write → return
```

- **Quota check**: `period_key` follows the scene period (count-based monthly `202611`, byte-based monthly, AI tokens monthly). After incrementing, if `used_value > limit`, roll back this increment and return `ErrQuotaExceeded`, mapped by the HTTP layer to `429 + code: SERVICE_QUOTA_EXCEEDED` so callers can render an upgrade prompt.
- **Rate limiting**: in-process token bucket `map[tenantID+scene]*ratelimit.Bucket`; v1 is a safety net only (e.g. 5 QPS per tenant for SMS), not distributed rate limiting.
- **Primary/backup failover**: Resolve picks the first row by priority; when driver `Test()`/call fails and `last_health_ok=false`, it is marked so the next Resolve skips it and raises an alert.
- **Secrets**: `secret_enc` uses the existing `internal/security.SecretBox`, with the master key from startup config; admin APIs never return plaintext secrets.

## 4. APIs and menus

**Platform admin side** (new route group `/api/platform/services`, platform admins only):

- Provider catalog CRUD + scene instance CRUD (config form rendered by `driver_type`)
- "Test connection" button → calls driver `Test()`, writes `last_health_*`
- Usage/cost queries (read `sys_usage_daily`)

**Tenant side**:

- No "Service Configuration" menu appears

Menu seeds are written in the core baseline `001_system_init.sql` (platform-side secondary menu "Platform Administration → Service Configuration": Storage/SMS/Mail/AI/Payment/Auth; nothing new on the tenant side).

## 5. Payment boundary (explicitly out of scope in v1)

- `pay.platform` (tenants purchasing plans) → platform merchant account, implemented normally.
- **Tenant business collection (`pay.tenant_business`) is not opened in v1**: having the platform account collect end-user funds on behalf of tenants crosses the "secondary clearing" regulatory red line, so no "platform unified collection" variant is built. The table structure already isolates via `scene`; the compliant path in the future is the service-provider / sub-merchant model (platform acts as service provider, tenants onboard their own merchant accounts), at which point a new scene and onboarding flow can be added without changing this design.

## 6. Implementation phases

| Phase | Scope | Acceptance |
| --- | --- | --- |
| P1 | platform service tables in `001_system_init.sql` + `internal/servicehub` skeleton + OSS scene migration (filestore config source switches from `sys_config` to `sys_platform_service`, legacy `sys_config` keys kept read-only for one version) | Uploads/downloads go through Hub, metering persists, admin can configure S3/local |
| P2 | SMS/Mail drivers + quota checks + rate limiting + platform CRUD/test UI + `SERVICE_QUOTA_EXCEEDED` error code | Over-quota tenants receive 429, callers display a prompt |
| P3 | jobs-runner daily aggregation job (`sys_usage_daily` + counter reconciliation fixes) + cost analysis page + AI/payment scene integration | Cost analysis can report by tenant/scene |

Reserved but not implemented: `sys_tenant_service` (tenant override table) + two-stage logic in Resolver that checks tenant first then platform — only interface comments mark the extension point.

## 7. Risk list

1. Shared key exhausted by a single tenant → Hub rate limiting + provider-side quota alerts as double protection.
2. Platform tables have no RLS, relying on "tenant APIs expose no routes" → when adding routes, never register servicehub admin endpoints in the tenant-authenticated group.
3. Metering writes to the DB on the request path → synchronous single-row upsert is acceptable in v1; at higher volume switch to async (buffered channel / separate queue) inside the Hub, transparent to callers.
4. Dual config sources for filestore during migration → keep read compatibility for one version and clean up in a later release, avoiding long-term dual tracks.
