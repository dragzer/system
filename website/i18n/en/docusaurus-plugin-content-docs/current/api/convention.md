# General specifications for interfaces

All HTTP interfaces in the dragz backend are provided by the `admin-api` process, which listens to the **5280** port by default. The business interfaces are uniformly prefixed with `/api` (Traefik in K3s forwards `/api/*` to `admin-api:5280`, and the remaining paths are forwarded to the front-end Nginx).

## 1. Response envelope

The backend response is uniformly output by `OK` / `Fail` / `FailData` of `platform/httpx`, and the structure definition (`Envelope`) is:

```json
{
  "code": 0,
  "message": "success",
  "data": {}
}
```

| Field | Type | Description |
| --- | --- | --- |
| `code` | integer | **`0` indicates success**; non-0 is a business error code (such as `40101`, `40320`), and the front-end Axios interceptor determines success or failure based on this |
| `message` | string | A readable message localized by `go-i18n` according to the request language; on failure, the frontend defaults to direct toast display |
| `data` | any type | Success payload; **field contains `omitempty`, `data` field will be omitted in successful response without data** (processed as `undefined` after deserialization) |

`data` when the paging query is successful is fixed to a four-field structure:

```json
{
  "items": [],
  "total": 0,
  "page": 1,
  "pageSize": 20
}
```

The request parameters use `page` (default `1`) and `pageSize` (default `20`). Boolean filter parameters (such as `enabled`, `socialBound`) receive `true`/`false` strings, and illegal values ​​will return `40001` class parameter errors instead of ignoring them.

### The relationship between HTTP status code and business code

- Success usually returns **HTTP 200** + `code: 0`.
- When it fails, the HTTP status code and business code are **not successful at the same time**: parameters/business errors are commonly used `400`/`409`, unauthenticated returns `401`, no permission/forced password change returns `403`, not ready or email/SMS is not configured returns `503`.
- The front-end `request.ts` performs silent refresh retries for two types of signals: HTTP `401` or business code **`40320`** (see [Request layer and session synchronization](/frontend/request-auth) for details). Therefore, third-party scripts cannot judge success based on HTTP 200 alone and must check `code === 0`.
- Individual failure scenarios use HTTP 200 + non-0 `code` or HTTP 4xx/5xx + non-0 `code`, whichever is implemented by each interface; the `code` field shall prevail.

## 2. Request headers, cookies and common parameters

| item | Description |
| --- | --- |
| `Authorization` | `Bearer <accessToken>`. Access Token default validity period is 900 seconds (`Auth.AccessExpire`) |
| `ua_refresh_token` Cookie | Refresh Token is stored in HttpOnly Cookie (name is configured by `Auth.RefreshCookieName`, default is `ua_refresh_token`), and is valid for 7 days by default; `POST /api/auth/refresh` and `logout` are read from Cookie and are also compatible with `refreshToken` in the request body. |
| `Accept-Language` | The backend `i18n.Localizer` parses this header to select the language (supports BCP-47 tags such as `zh`, `en`, etc.), and falls back to Chinese `zh` (`SourceLanguage = "zh"`) when there is no match. For example `Accept-Language: en-US,en;q=0.9` |
| `X-Request-ID` | The client can pass a printable ASCII string, and the server performs length cleaning (up to 64 characters, corresponding to `sys_operation_log.request_id VARCHAR(64)`) and writes back a header with the same name in the response header; if not passed, the server generates |
| `Content-Type` | The JSON interface is `application/json`; the file upload `POST /api/system/files/upload` and the avatar upload are `multipart/form-data` (see the corresponding Handler for the file form field names, and the file upload supports the `accessType` form value) |

### Request body size limit

- The go-zero REST top-level `MaxBytes` defaults to **8 MiB** (`8388608`). If it exceeds the limit, it will be directly rejected by the framework.
- File upload also superimposes the `max_file_size` and `allowed_extensions` verification of the storage configuration. The actual available upper limit can be queried through `GET /api/system/upload-limit`.

## 3. Interface authentication and guard dimensions

The `plugin.Route` declaration determines which guards the interface passes through (see [Request processing chain and transactions](/architecture/request-pipeline) for the complete execution chain):

| declare fields | Effect |
| --- | --- |
| `Public: true` | No login required (e.g. `/api/auth/login`, `/api/health`). It can be called even if you are not logged in; but the "just log in" interface will not declare `Public` nor `Permission` |
| There is neither `Public` nor `Permission`/`AnyOf` | **Log in to access** (such as personal information `GET /api/auth/profile`, my announcements `/api/system/my-notices`, `GET /api/system/dictionary-values/:code`) |
| `Permission: "xxx:yyy:zzz"` | You need to log in and have the specified permission code (the button permission code exists in `sys_menu` and is authorized to the role; super management bypasses the permission code check) |
| `AnyOf: []string{...}` | Just satisfy **any** permission code in the list (used for drop-down options, menu lists, and other interfaces shared by multiple scenes) |
| `Platform: true` | Platform identity guard: requires platform super management/platform operator identity. Ordinary tenant members will be rejected even if they have the same permission code. |

### Forced password change and tenant status

- When the user `must_change_password = true`, except for the whitelist (change password, log out, obtain basic information, etc.), other interfaces return **HTTP 403, business code `40302`**. When the frontend receives `40302`, it will set the user information to `mustChangePassword: true` and suppress the common error pop-up window, leading to forced change of the password page.
- Scenarios where you are logged in but need to select/switch tenants: If there is no `tenant_id` or the tenant member is disabled, the corresponding permission error will be returned; the frontend uses `POST /api/auth/switch-tenant` to change the token with the target `tenant_id`.

## 4. Current limiting and retry response headers

The current limiting middleware is based on Redis counting (`internal/httpapi/ratelimit.go`) and returns when the limit is exceeded:

- Business code **`42900`**, message ID is `errors.rate_limited`;
- Response header **`Retry-After`** (number of seconds indicating how long to wait before retrying).

Built-in named current limit:

| current limiter | Window quota | Which interfaces are used |
| --- | --- | --- |
| `loginRateLimit` | 10 (times/window) | Login, verification code, OAuth start/callback/exchange/bind and other authentication entrances |
| `sensitiveRateLimit` | 20 | Invitation inquiry/registration/acceptance of invitations and other sensitive link operations |
| Literal `RateLimit: 60` | 60 | Refresh token `/api/auth/refresh` |
| Literal `RateLimit: 5` | 5 | Self-service registration `/api/auth/register`, email template test and SMS template test |

## 5. WebSocket real-time push

`GET /api/ws` is declared as `Public: true`, because the browser's native WebSocket cannot customize the `Authorization` header, and the client passes the token through the **query parameter `?token=<accessToken>`** (`ws.go` reads `r.URL.Query().Get("token")`). During the handshake phase, the validity in the token is verified and the connection is established, which is used for real-time push such as announcement release and notification testing.

## 6. OpenAPI contracts and zero-drift constraints

- The machine-readable OpenAPI files are located in the repository **`api/openapi/openapi.json`** and are generated by the command:
  ```bash
  cd backend
  go run ./cmd/gen-api
  ```
- CI (`.github/workflows/ci.yml`) executes `gen-api` and then runs `git diff --exit-code -- api/openapi/openapi.json`. **As long as `Routes()` (path, method, permission, MenuCode, etc.) is changed but forgets to regenerate `openapi.json`, the pipeline fails immediately**. Be sure to regenerate and submit together before submitting.
- `Routes()` of each business plugin (such as `notice`, `member`) is also integrated into the system OpenAPI generation, without writing additional Swagger annotations.

## 7. Quick check of common business error codes

For the complete error code table and internationalization mechanism, see [Error codes and internationalization](/backend/error-i18n). Here are the most commonly used ones for joint debugging:

| Business code | HTTP | Meaning and front-end behavior |
| --- | --- | --- |
| `0` | 200 | success |
| `40001` | 400 | General parameter verification/illegal enumeration value error |
| `40101` | 401 | Incorrect username or password (`CodeInvalidLogin`) |
| `40105` | 401/403 | Account is unavailable (disabled, locked, or tenant member deactivated, `errors.account_unavailable`) |
| `40110` | 401 | Access Token expires (`CodeAccessExpired`) → Retry after silently refreshing the frontend |
| `40111` | 401 | Need to log in again (`CodeNeedRelogin`) → Login expired Modal pops up or jumps to the login page |
| `40302` | 403 | Forced change of password status interception |
| `40320` | 403 | Session/tenant permission invalidation signal → `window.location.reload()` after the frontend attempts to refresh |
| `42900` | 429 | Trigger interface current limiting, view `Retry-After` header |
| `50300` | 503 | The service is not ready (`/api/ready` failed) or email/SMS is not configured (`errors.mail_unconfigured`, etc.) |

Interface index: [Authentication and permission interface](/api/auth-rbac), [Configuration and integration interface](/api/config-system), [Operation and maintenance and platform interface](/api/ops-platform), [Business plugin interface](/api/plugins).
