# Security, encryption and flow limiting

This chapter summarizes the implementation location and parameter details of various back-end security mechanisms: sensitive configuration encryption (SecretBox), strong verification of production keys, HTTP security response headers, interface current limiting, login verification codes and brute force locking, password policies, and forced encryption. See also [Authentication and session security](/architecture/auth-session) for the session and JWT/Refresh Token rotation mechanism.

## 1. Sensitive configuration encryption: `SecretBox`

Source code: `server/internal/security/secretbox.go`.

`client_secret` for third-party social login, `AccessKey/SecretKey` for storage configuration, email SMTP password, SMS gateway key, etc. ** cannot be stored in plain text** and are uniformly encrypted using `SecretBox`.

### 1.1 Algorithm and key requirements

- **Algorithm**: AES-256-GCM (authenticated encryption with random 96-bit nonce, `crypto/aes` + `cipher.NewGCM`).
- **Master Key Source**: Configuration file `Security.ConfigMasterKey` (`config.go` field).
- **Format requirements**: Must be a **Base64 encoded and decoded string of exactly 32 bytes**. When not satisfied, `NewSecretBox` returns error (`config master key must decode to exactly 32 bytes`) and the process fails to start.
- **Generate new key command**:
  ```bash
  openssl rand -base64 32
  ```

### 1.2 Ciphertext format and compatible behavior

- Encrypted output format: `"enc:v1:" + base64.RawStdEncoding(nonce + ciphertext)`.
  - The `enc:v1:` prefix is ​​used to identify the key/algorithm version and distinguish historical unencrypted plaintext lines.
  - An empty string remains an empty string `""` after encryption (to facilitate processing of unfilled optional key fields).
- `Decrypt` strictly rejects ciphertext without `enc:v1:` prefix (returns `secret value has an unsupported format`), and checks whether the decoded length is greater than the nonce length (anti-truncation).

:::warning Consequences of replacing `ConfigMasterKey`
All existing `enc:v1:` data is encrypted with the old master key. Directly changing the master key will result in an error or decryption failure when reading the third-party Secret. Before replacing the master key, you must first decrypt the old value and re-encrypt the write library with the new key (and synchronize the rotation configuration, do not let two processes share the same field with different master keys for a long time).
:::

## 2. Strong verification of production environment configuration (`Config.Validate()`)

`Validate()` in `internal/config/config.go` is executed early in boot. Forced check when `AllowDevSecrets: false` (must be set to false for production deployments):

| Check items | Rejection conditions |
| --- | --- |
| Database driven | `Database.Driver` is not `postgres` or `postgresql` |
| JWT Access Key | `Auth.AccessSecret` is the default development value, too short (requires **>= 32 characters**) or empty |
| Configure master key | `Security.ConfigMasterKey` is the default value of the example (such as `MDEyMzQ1...` in the example) |
| Initial administrator password | `Bootstrap.AdminPassword` is equal to the development default password `Admin12345!` |

In addition, the running database role must satisfy RLS constraints: if the role corresponding to `dataSource` is the superuser or `BYPASSRLS` role, it will be rejected in the production status check (`SELECT current_user, rolsuper, rolbypassrls FROM pg_roles WHERE rolname = current_user` assertion is used in the test). For the complete three-tier database role division, see [Multi-tenant and SaaS architecture](/architecture/multi-tenant).

## 3. HTTP security response header and gateway link

### 3.1 Security response header

The outermost `securityHeaders` middleware (at the same level as `Metrics.Middleware`, before route matching) adds: to every response (including 404/401):

- `X-Content-Type-Options: nosniff`
- `X-Frame-Options: SAMEORIGIN`
- `Referrer-Policy: strict-origin-when-cross-origin`

### 3.2 Request chain security sequence

Security execution sequence of protected routing (`kernel/router.go`):

```text
Localize → HostTenant → Gate → Authenticate → Tenant → RateLimit → Audit → Guard → Handler
```

Key points of security semantics:

1. `Gate` **Except `Authenticate`**: When the plugin is not enabled, it will directly return 404 (output by `api.NotFoundHandler`). Anonymous visitors and users with expired tokens will see "Interface does not exist" and cannot detect whether a plugin is compiled/enabled.
2. `RateLimit` is after `Authenticate` and `Tenant` ** and before `Audit` **: In this way, the current limit key can bring the real `userID` and `tenantID`, and at the same time ** the current-limited requests will not exhaust the operation audit log **.
3. `Guard` internal nesting sequence: `requirePasswordChanged` (outermost) → `requirePlatform` (if `Platform: true`) → permission code check (`Permission` or `AnyOf`).

## 4. Interface current limit (RateLimit)

Source code: `server/internal/httpapi/ratelimit.go`.

### 4.1 Algorithm and downgrade strategy

- **Algorithm**: Fixed window (60 seconds). Use a Redis Lua script to execute `INCR` + `PEXPIRE` atomically (setting the window expiration time on the first count).
- **Redis fault downgrade**: When Redis is unavailable, it falls back to the **in-process memory counter** (guaranteeing that it would rather downgrade the current limit than make the entire site unavailable due to Redis jitter; multiple copies are counted independently).
- **Current limiting identification key**: Authentication requests are counted according to `METHOD path|u:<uid>|t:<tid>`, anonymous requests are counted according to `METHOD path|ip:<ip>` dimension - different logged-in users on the same interface do not compete for quotas from each other, and anonymous credential stuffing is intercepted according to IP.
- **Response after triggering**: HTTP `429`, business code `42900` (`CodeRateLimited`), message key `"errors.rate_limited"`, and write the response header **`Retry-After`** (remaining window seconds, string integer).

### 4.2 Routing-level budget (times/minute)

| Route type | Quota per minute |
| --- | --- |
| Default anonymous interface (`RateLimit` not specified) | `120` times |
| Default logged in interface (`RateLimit` not specified) | `600` times |
| `loginRateLimit` (login, graphic verification code acquisition, OAuth start/callback/exchange/bind, etc.) | **`10` times/minute** |
| `sensitiveRateLimit` (invitation preview, invitation acceptance, invitation registration) | **`20` times/minute** |
| `POST /api/auth/refresh` (explicit `RateLimit: 60`) | `60` times/minute |
| `POST /api/auth/register` (self-service registration, explicit `RateLimit: 5`) | `5` times/minute |
| Email template test sending, SMS template test sending (explicit `RateLimit: 5`) | `5` times/minute |

Setting `RateLimit: N` (`N > 0`) to `plugin.Route` can override the default budget of this type of interface.

## 5. Graphic verification code (Captcha)

Source code: `internal/httpapi/captcha.go`, based on `github.com/mojocn/go-captcha/v2` (`v2.0.5`).

- Controlled by database configuration key **`security.captcha.type`** (stored in `sys_config`):
  - `0`: Turn off verification code (default seed value)
  - `1`: Slider Puzzle Verification
  - `2`: Text click verification
  - `3`: Rotated picture angle verification
- Public interface:
  - `GET /api/auth/captcha`: Generate verification code questions (speed limit `loginRateLimit = 10`).
  - `GET /api/auth/login-challenge`: Returns the current login challenge parameters (informs the frontend whether a verification code is currently required and its type).
- Captcha validity is controlled by `security.captcha.ttlMinutes` (default **5 minutes**, range 1-60 minutes; hidden in Website Configuration when verification is off).
- After passing the verification, write the Redis key **`login:captcha:<id>`**, with the configured TTL (default **300 seconds** / 5 minutes), **one-time consumption** (delete immediately after login verification, cannot use the same captcha token to retry infinitely).

## 6. Login Lockout

Source code: `internal/httpapi/login_lockout.go`.

- The threshold parameters come from `sys_config` (can be modified according to permissions in "Configuration Management → Website Configuration"):
  - `security.login.maxAttempts`: Lock after a number of consecutive failures, the seed defaults to **`5`**
  - `security.login.lockMinutes`: Lock duration minutes, seed default **`30`**
- The implementation is based on a Redis counter: `login:fail-count:` key TTL is **1800 seconds** (30 minutes). After the login failure reaches the threshold, it enters the locked state. During this period, even if the password is correct, login is refused and the remaining lock time is prompted; after successful login, the failure count is cleared.
- `sys_login_log` (including IP, geographical location, UA, device information, failure reason) will be written for each successful or failed login, and suspicious behavior will be marked with `is_suspicious`.

## 7. Password security and password change

- **Storage**: The password uses bcrypt hash (the corresponding `Dragz123` hash is also used to store the seed user when generating it). The password hash field is not returned by any user query interface.
- **Minimum length**: `security.password.minLength` (default `8`, configured in `sys_config`).
- **Forced password change (`must_change_password`)**: The backend `Guard` and the outermost layer `requirePasswordChanged` check the `must_change_password` flag read from the database every time (it does not rely on the old statement in JWT, so after the administrator changes the password in the background and requires the user to change the password, the next request will be intercepted immediately, without re-signing the token).
- **Password modification/verification audit**: Change the password and mark it as `auth.password` / `change_password`; verify the password interface `/api/auth/verify-password` and mark it as `auth.password` / `execute` (used to confirm the password twice before sensitive operations).
- **Contact information change**: To change the email/mobile phone number, you must first send the verification code through `/api/auth/contact/send-code`, and then adjust `PUT /api/auth/email` or `PUT /api/auth/mobile`, with anti-violation guard (`contact_guard_test.go` verification).

## 8. OAuth security details

Anti-replay and anti-CSRF measures for the entire social login interface (see [Social login and binding](/features/social-login) for details):

- PKCE `S256` Challenge + original verifier verification;
- OIDC `nonce` verification to prevent id_token replay;
- `state` is UUID, use `subtle.ConstantTimeCompare` constant time comparison;
- Parameters are stored in both encrypted HttpOnly Cookie and Redis (TTL 600s), taking into account ordinary 302 GET callbacks and Apple `form_post` POST callbacks;
- The authorization code/binding certificate is exchanged for Token using **Redis one-time exchange code** (deleted after reading), and external identity and JWT are streaked without going through the front-end URL query.
