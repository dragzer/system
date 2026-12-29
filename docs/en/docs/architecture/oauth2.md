# OAuth2 authorization service

dragz acts as an **OAuth2 authorization server** to provide single sign-on (SSO) and scoped resource access to integrating applications. The built-in `client_id = 'default'` client governs token validity for the whole platform, while external clients exchange authorization codes for tokens issued from the **same JWT + `sys_refresh_token` hash ledger** as internal logins. Clients and active tokens are managed under **Platform Management → Configuration → Login Configuration** and are platform-only settings that tenants cannot override.

Token issuance, strict refresh-token rotation, `token_version` invalidation, and WebSocket kick-out are described in [Authentication and session security](/architecture/auth-session). This page covers only the OAuth2 client, authorization code, and token grant layer.

## 1. Responsibilities and boundaries

| Component | Role | Persistence | Relationship to existing capabilities |
| --- | --- | --- | --- |
| `sys_oauth2_client` | dragz as **authorization server**, issuing tokens to integrating apps | Dedicated config table | Built-in `default` client governs access/refresh validity for `/api/auth/login` |
| `sys_oauth2_code` | One-time authorization code (5-minute TTL) | Dedicated short-lived table | Bound to `client_id`, `user_id`, `redirect_uri`, and `scopes` |
| `sys_refresh_token` | Unified refresh-token ledger | Adds `client_id` and `scopes` columns | Keeps token families, strict rotation, and tenant binding; no second token table |
| `sys_social_provider` | dragz as **client** of third-party social vendors | Dedicated config table | See [Social login and binding](/features/social-login); independent of OAuth2 authorization |

:::warning Difference from social configuration
`sys_oauth2_client` describes "others logging into dragz" (dragz issues tokens), while `sys_social_provider` describes "dragz logging into others" (WeChat, Google, etc.). Both encrypt secrets via `ctx.Secrets.Encrypt` and reuse `platform/oauth` security primitives, but their data models and lifecycles are completely separate.
:::

## 2. Client configuration

### 2.1 `sys_oauth2_client`

```sql
CREATE TABLE public.sys_oauth2_client (
  id                             bigserial PRIMARY KEY,
  client_id                      varchar(64) NOT NULL UNIQUE,
  secret                         text NOT NULL,           -- encrypted by ctx.Secrets.Encrypt, echoed back on edit
  name                           varchar(128) NOT NULL,
  logo                           varchar(512) NOT NULL DEFAULT '',
  description                    varchar(512) NOT NULL DEFAULT '',
  status                         boolean NOT NULL DEFAULT true,
  user_type                      varchar(16) NOT NULL DEFAULT 'both'
                                 CHECK (user_type IN ('admin','member','both')),
  authorized_grant_types         text NOT NULL,           -- comma-separated
  redirect_uris                  text NOT NULL DEFAULT '',-- comma-separated, exact match
  scopes                         text NOT NULL DEFAULT 'user_info',
  auto_approve_scopes            text NOT NULL DEFAULT '',
  authorities                    text NOT NULL DEFAULT '',-- authority constraint for client_credentials
  access_token_validity_seconds  integer NOT NULL DEFAULT 900,
  refresh_token_validity_seconds integer NOT NULL DEFAULT 2592000,
  additional_information         jsonb NOT NULL DEFAULT '{}'::jsonb,
  builtin                        boolean NOT NULL DEFAULT false,
  created_at                     timestamptz NOT NULL DEFAULT now(),
  updated_at                     timestamptz NOT NULL DEFAULT now(),
  deleted_at                     timestamptz
);
```

- **Built-in `default` client**: `builtin = true`, `authorized_grant_types = 'authorization_code,refresh_token'`, `scopes = 'user_info'`, `access_token_validity_seconds = 900` (matching `AccessExpire`), `refresh_token_validity_seconds = 2592000`. Both `/api/auth/login` and authorization-code exchange read this client's validity when issuing tokens, so editing it changes platform-wide login lifetime; YAML `AccessExpire` / `RefreshExpire` serve only as the initial seed and fallback.
- **`builtin` protection**: `default` cannot be deleted, disabled, or duplicated; a client with unexpired tokens cannot be deleted.
- **`user_type`**: uses the `admin` / `member` / `both` convention; `admin` clients issue tokens for the management console and `member` clients for the member portal.
- **Allowed grant types**: `authorization_code`, `refresh_token`, and `client_credentials`. `password` (would expose plaintext credentials to integrating apps) and `implicit` (leaks tokens in redirect URLs) are rejected.
- **Validity bounds**: access `60`–`86400` seconds, refresh `300`–`7776000` seconds, validated with the same style as `configValueErrorKey`.
- **Secret**: stored encrypted and echoed back in plaintext on edit via `decryptForEdit`, consistent with social and storage configurations.

### 2.2 Authorization codes and ledger extension

```sql
CREATE TABLE public.sys_oauth2_code (
  code           varchar(128) PRIMARY KEY,   -- high-entropy random value, stored as SHA-256 hash only
  client_id      varchar(64) NOT NULL REFERENCES sys_oauth2_client(client_id),
  user_id        bigint NOT NULL,
  user_type      varchar(16) NOT NULL,
  redirect_uri   text NOT NULL,              -- must equal the value used on exchange
  scopes         text NOT NULL,
  state          varchar(256) NOT NULL DEFAULT '',
  expires_at     timestamptz NOT NULL,       -- now() + 300s
  consumed_at    timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_oauth2_code_user ON public.sys_oauth2_code (user_id, expires_at);

ALTER TABLE public.sys_refresh_token
  ADD COLUMN client_id varchar(64) NOT NULL DEFAULT 'default',
  ADD COLUMN scopes    text NOT NULL DEFAULT '';
CREATE INDEX idx_refresh_token_client ON public.sys_refresh_token (client_id);
```

`sys_refresh_token.login_method` already exists (default `password`) and is set to `oauth2:<grant_type>` for OAuth2 issuance; `tenant_id` continues to bind the session to its tenant.

## 3. Authorization flows

### 3.1 Authorization code

1. The integrating app directs the browser to `GET /api/oauth2/authorize?response_type=code&client_id=<id>&redirect_uri=<uri>&scope=user_info&state=<opaque>`.
   - Validate that the client exists and is enabled, `authorization_code` is granted, `redirect_uri` is listed in `redirect_uris`, and `scope` does not exceed client `scopes`; any failure returns 400 without redirecting.
   - Unauthenticated requests first redirect to `/auth/login?redirect=<original authorize URL>` and return to the authorize page after login.
2. The consent page shows the app name, logo, and requested scopes; the user approves or denies. If every requested scope is in `auto_approve_scopes`, consent is skipped.
3. On approval, insert a row in `sys_oauth2_code` (TTL 300 seconds, one-time use) and redirect to `redirect_uri?code=<code>&state=<state>`.
4. The integrating app's backend calls `POST /api/oauth2/token` with `grant_type=authorization_code`, `code`, `redirect_uri`, and client credentials (HTTP Basic or form `client_id` / `client_secret`). The server verifies the secret, exact `redirect_uri` equality with the code record, and that the code is unconsumed and unexpired; it then marks `consumed_at` and issues a JWT + `sys_refresh_token` carrying `client_id` and `scopes`.
5. The app calls `GET /api/oauth2/user-info` with `Authorization: Bearer <access_token>`; the endpoint requires `scope` to include `user_info` and returns basic user details.

### 3.2 Refresh, revocation, and unified internal login

| Scenario | Behavior |
| --- | --- |
| Internal login `/api/auth/login` | Issues the same JWT + `sys_refresh_token` (`client_id = 'default'`) using the `default` client's validity, sharing the same ledger as SSO |
| `grant_type=refresh_token` | Uses the existing strict-rotation token family and the client's `refresh_token_validity_seconds`; replaying an old token revokes the whole family |
| `grant_type=client_credentials` | Machine-to-machine calls; after secret verification, issues a restricted token with `user_id = 0` limited to `authorities` |
| `DELETE /api/oauth2/token` | Revokes the current refresh session, increments `sys_user.token_version`, and disconnects WebSocket sessions immediately |

**Login Configuration → Token Management** lists rows in `sys_refresh_token` where `revoked_at IS NULL AND expires_at > now()` (user, client, scopes, user type, device, expiry). Deleting a row reuses `revokeSessionHandler` and WS `KickUser`, sharing the exact revocation path as online session management.

## 4. Configuration and permissions

- Entry: Platform Management → Configuration → Login Configuration (`/platform/config?tab=login`), backed by hidden page menu `system_config_login` (`visible = FALSE`, component `/system/config/index`).
- Sub-sections: **OAuth2 Clients** for client CRUD; **Login Methods & Policies** for `security.*`, `password.reset.mode`, and the social-login master switch; **Token Management** for session listing and revocation.
- All management and token endpoints require `Platform: true`; client configuration is shared across tenants (equivalent to yudao's `@TenantIgnore`).

| Permission | Purpose |
| --- | --- |
| `system:config:login:oauth2-client:query` | List clients |
| `system:config:login:oauth2-client:create` | Create client |
| `system:config:login:oauth2-client:update` | Update client |
| `system:config:login:oauth2-client:status` | Enable/disable client (`builtin` rejected) |
| `system:config:login:oauth2-client:delete` | Delete client (rejected while unexpired tokens exist) |
| `system:config:login:token:query` | List unexpired tokens |
| `system:config:login:token:delete` | Revoke token and kick out session |

## 5. Endpoint reference

### 5.1 Platform management

| Operation | Method | Path |
| --- | --- | --- |
| List clients | GET | `/api/system/oauth2-clients` |
| Create client | POST | `/api/system/oauth2-clients` |
| Update client | PUT | `/api/system/oauth2-clients/:id` |
| Enable/disable client | PUT | `/api/system/oauth2-clients/:id/enabled` |
| Delete client | DELETE | `/api/system/oauth2-clients/:id` |
| List tokens | GET | `/api/system/oauth2-tokens` |
| Revoke token | DELETE | `/api/system/oauth2-tokens/:id` |

### 5.2 Public authorization endpoints

| Operation | Method | Path | Notes |
| --- | --- | --- | --- |
| Authorization page | GET | `/api/oauth2/authorize` | Redirects to login when unauthenticated; honors `auto_approve_scopes` |
| Consent submission | POST | `/api/oauth2/authorize` | Authenticated; audited as `approve_oauth2` |
| Exchange / refresh token | POST | `/api/oauth2/token` | Public, rate-limited to 10/min |
| User info | GET | `/api/oauth2/user-info` | Bearer token + `scope = user_info` |
| Revoke token | DELETE | `/api/oauth2/token` | Bearer token, logs out the current token |

## 6. Security constraints

1. `redirect_uris` are matched **exactly** one by one; wildcards and open redirects are prohibited, and the `redirect_uri` used on exchange must equal the one recorded with the code (even an extra trailing slash is rejected).
2. Authorization codes are one-time, expire after 300 seconds, and are bound to `client_id` / `user_id` / `redirect_uri` / `scopes` to prevent substitution or replay.
3. `scope` cannot exceed the client's grant; `auto_approve_scopes` must be a subset of `scopes`; sensitive scopes beyond `user_info` require explicit consent.
4. `client_credentials` requires client secret verification, issues a token with `user_id = 0` constrained by `authorities`, and must never access user-scoped endpoints.
5. The `default` client cannot be deleted or disabled; client changes clear caches (if introduced) and record before/after audit snapshots.
6. Client configuration and token management are platform-only, while `sys_refresh_token.tenant_id` remains bound to the session's tenant.

:::tip Why not introduce yudao's OAuth2 token tables
Platform authentication currently verifies JWT signatures plus live `token_version` checks, with revocation handled through the refresh ledger and session kick-out. Reusing this ledger delivers both "edit client to change platform-wide validity" and "token management equals online session management" without rewriting `Authenticate` to query `oauth2_access_token` in the database or Redis on every request.
:::

## 7. Implementation and verification notes

- Core migration `003_oauth2_client.sql` creates `sys_oauth2_client` and `sys_oauth2_code`, seeds the `default` client, and adds the two columns to `sys_refresh_token`; the `001_init.sql` baseline checksum stays unchanged.
- `sys_menu` and permission button seeds must stay in sync with `routes.golden` and `menuperm_test.go` buttons golden; zh/en copy goes into `admin/src/locales/{zh,en}.json` and `server/internal/pkg/i18n/locale/{zh,en}.json`.
- Key verification scenarios: code exchange and exact `redirect_uri` matching, one-time consumption and expiry, strict refresh rotation, immediate JWT invalidation via `token_version` after revocation, `default` client protection, and plaintext secret echo on edit.

For more interface paths, see [Interface Documentation: Authentication and Permissions](/api/auth-rbac); for session and token rotation details, see [Authentication and session security](/architecture/auth-session); for third-party social login, see [Social login and binding](/features/social-login).
