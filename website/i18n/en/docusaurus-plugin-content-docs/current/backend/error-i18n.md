# Error codes and internationalization

All backend interfaces (including public interfaces) uniformly return a JSON envelope structure, and error messages are translated in real time according to the requested language through `go-i18n`; error texts written to the database or logs use a "secondary localizable storage format" to ensure that users who change languages ​​can also see the copywriting in the corresponding language when reading historical records.

## 1. Unified response envelope

Defined position: `platform/httpx/httpx.go` (core `internal/httpapi/response.go` is just its thin alias wrapper, ensuring that the core interface and plugin interface output are always consistent).

```go
type Envelope struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}
```

- **Success**: `httpx.OK(w, r, data)` (`ok(w, r, data)` in core) → HTTP 200, `{"code":0,"message":"...","data":...}`. The `data` field is omitted by `omitempty` when `data == nil`.
- **Failed**: `httpx.Fail(w, r, httpStatus, bizCode, messageID, templateData...)` (`fail` in core).
  - The HTTP status code and the business code (`code` field) are set separately: for example, HTTP 400 corresponds to the business code 40001, HTTP 409 corresponds to the business code 40902, etc.
  - The `message` field passes the message ID (such as `"errors.notice_fields_invalid"`), and `Fail` internally calls `Localized(r, message, ...)` to translate it into the target language string through `Translator` in the request context.
  - `templateData` (optionally `map[string]any`) is passed to the go-i18n template variable (e.g. `{{.Remaining}}` or `{{.subject}}`).
- **Failure to carry additional data**: `httpx.FailData` / `failData` allows the `data` field to be accompanied by structured information (e.g. number of remaining attempts, conflicting field names).
- **Realm Error Mapping**: `httpx.FailHTTP` / `failHTTP` accepts a `apierrors.HTTPError{Status, Code, Message}` (converted from the underlying sentinel error by `internal/pkg/errors/mapper.go`'s `MapRBAC`, `MapUserSave`, etc. functions).
- **Decode request body**: `httpx.Decode(w, r, &req)` (`decode` in the core) returns `bool`. When it is `false`, the error response has been written, directly `return`.
- **Path parameters**: The routing parameters of go-zero are read through `pathvar.Vars(r)[key]` (`internal/httpapi/response.go` encapsulates `pathvarValue(r, "id")`).

## 2. Summary list of business error codes

The definition is concentrated on `backend/internal/pkg/errors/codes.go`, and a small number of business-specific codes (such as `40105`, `50300` multiplexing, `member` plugin private code) appear directly in the Handler.

| Business code | constant name | HTTP status | Trigger scenarios and front-end behaviors |
| --- | --- | --- | --- |
| `0` | `CodeOK` | 200 | success |
| `40000` | `CodeBadRequest` | 400 | The request format is illegal (non-field-level validation errors, such as JSON syntax errors, non-numeric IDs) |
| `40001` | `CodeValidation` | 400 | Field verification failed (required field is empty, length exceeds limit, enumeration value is illegal) |
| `40100` | `CodeUnauthorized` | 401 | Credentials are missing or unavailable (calling protected interface without login) |
| `40101` | `CodeInvalidLogin` | 401 | **Incorrect username or password** - deliberately separated from 40100/40110 to allow the frontend to distinguish between "wrong password" and "session expiration" |
| `40105` | (inline constant) | 401 | `errors.account_unavailable`: The account is found to be unavailable when logging in or refreshing (`auth.go` returns in multiple places) |
| `40110` | `CodeAccessExpired` | 401 | The Access Token has expired or the signature is invalid; the front-end Axios interceptor attempts to refresh silently after capturing it. |
| `40111` | `CodeNeedRelogin` | 401 | The session cannot be restored (the Refresh Token is also invalid or the family reuse is revoked) and you must log in again. |
| `40300` | `CodeForbidden` | 403 | Lack of permission code (Casbin `Enforce` does not pass) or interface override |
| `40301` | `CodeAccountDisabled` | 403 | Account is disabled or locked (credentials are correct but status is unavailable) |
| `40302` | `CodePasswordChangeRequired` | 403 | `must_change_password = true` forced password change interception; front-end setting `userInfo.mustChangePassword` password change box pops up and **no error toast** |
| `40320` | `CodeTenantForbidden` | 403 | The current session is not a member of the target tenant; the frontend tries to refresh the token/switch tenant, after the refresh is successful `window.location.reload()` |
| `40920` | `CodeTenantHostMismatch` | 409 | The tenant resolved by the request Host conflicts with the session tenant (`TenantHost` resolution) |
| `40401` | `CodeNotFound` | 404 | The target row does not exist, has been soft deleted, or does not belong to the current tenant ("does not exist" and "no permission to view" are not distinguished externally) |
| `40900` | (Quota/Common Violation) | 409 | General conflict state, **Quota exhausted `quota_exceeded` also uses 40900** (HTTP 409), which needs to be combined with message to distinguish |
| `40902` | `CodeConflict` | 409 | State conflicts (such as repeated submission of published announcements, transfers not allowed by the state machine) |
| `40903` | `CodeDuplicate` | 409 | Unique constraint conflict (user name, role code, menu code already exists, etc.) |
| `40904` | `CodeProtected` | 409 | Protected records cannot be modified/delete (built-in roles, system built-in dictionaries, etc.) |
| `42301` | `CodeLocked` | 423 | The resource is being locked by another operation (e.g. distributed/mutex occupied) |
| `42900` | `CodeRateLimited` | 429 | Trigger current limit, respond to the headband **`Retry-After`** (seconds), the frontend can prompt to try again later. |
| `50300` | (inline) | 503 | No available default mail gateway (`errors.mail_unconfigured`) or SMS gateway (`errors.sms_unconfigured`) is configured |
| `50300` | (readiness) | 503 | Readiness probe `/api/ready` Database or Redis ping failed |
| `50301` | `CodeFeatureDisabled` | 503 | Configuration level function is turned off (`CodeFeatureDisabled`) |
| `50000` | `CodeInternal` | 500 | Unhandled server-side internal error (note that `Tenant` transaction will roll back the entire transaction if it sees status >=500) |

The `member` plugin also has a set of plugin partial business codes for `40002`–`40004`, `40402`, `40901`–`40910`. For a complete comparison, see [Member Center](/features/member).

## 3. How the front-end Axios interceptor consumes these codes

(For detailed front-end implementation, see [Request layer and session synchronization](/frontend/request-auth))

1. As long as the HTTP status is `200` and `code === 0`, unpack directly and return `data`.
2. Enter the **refresh token retry branch** in the following situations (provided that the preference setting `enableRefreshToken` is turned on, the interface is not a public interface, and this request has not been retried `_retried`):
   - HTTP status `401` (such as `40110` Access Token expired);
   - Business code `40320` (the tenant has no rights, refresh the token first and try to restore the target tenant context).
   - After the refresh is successful, if the original error is `40320`, perform a full page refresh `window.location.reload()`.
3. Business code `40302`: Directly modify `userInfo.mustChangePassword = true` in the auth store to trigger a global forced password change pop-up window without popping up an error prompt**. If the user continues to adjust the interface before completing the password change, each request will be blocked by the backend `requirePasswordChanged` (only 5 whitelist interfaces are allowed, see [Authentication and session security](/architecture/auth-session)).
4. Others other than 0 `code`: Pop up `message` as an error message (use the text that has been translated by the backend), and press `Promise.reject` to hand it over to the caller for processing.

## 4. Backend internationalization mechanism (go-i18n)

### 4.1 Language pack files and loading

- File locations: `backend/internal/pkg/i18n/locale/zh.json` and `en.json`.
- The source language (`SourceLanguage`) is **`zh`** (Chinese); the message directory currently only has these two language pack files built in.
- Format: The standard JSON format of go-i18n v2 (with message ID as key, value can be a string or an object with `other`/`translation`), and supports `{{.Var}}` template placeholder. For example:
  ```json
  "errors.notice_targets_required": "Please select at least one recipient",
  "errors.login_locked_remaining": "Account locked, try again in {{.Minutes}} minutes"
  ```
- Language negotiation: `Localize` middleware puts `*i18n.Translator` into `ctxkey.Translator`; `Translator.Localizer(r)` uses the request header **`Accept-Language`** to match the language (`i18n.Lang(r)` will also parse the weight `q` value of `Accept-Language` and use `baseTag` to `zh-CN`, `zhCN`, `zhHans` are normalized to `zh`, `en-US` is normalized to `en`, and unsupported tags fall back to Chinese `zh`).
- Behavior when the search fails: `Translator.localize` **returns `messageID`** as is (without panic) when a translation error occurs or an empty string is returned.

### 4.2 Multilingualization of preset data (menus, dictionaries, etc.)

`languages.go` in `targetLanguages = ["en"]` defines a list of target languages other than the Chinese source language:

- Note: The default data (names of menus, roles, departments, etc.) are inlined in the business table text column in Chinese, and other languages are rendered through the front-end language pack or default translation mapping instead of creating a separate multi-language table.
- `baseTag` is also compatible with the normalization of the translation management page column name `zhCN` (hump case without hyphen) to `zh`. When adding a new target language, change `targetLanguages`. This single list can be recognized by `Lang` and `Resolve`.

### 4.3 "Delayed translation" of dropout error message: `StoredMessage`

Scenario: Texts such as the reason for login failure and the reason for plugin deactivation (`sys_plugin.last_error`) must be written into the database, but the language when writing the database may be different from the browser language of the administrator who reads the database later.

`internal/pkg/i18n/i18n.go` provides encoding/decoding functions:

- **Write**: `i18n.StoredMessage(messageID, templateData)` Encode the message ID and template parameters into prefixed strings:
  ```text
  i18n:{"id":"errors.member.not_found","data":{...}}
  ```
  The prefix constant is `storedPrefix = "i18n:"`.
- **Read**: `t.LocalizeStored(r, raw)` Check `i18n:` prefix when reading:
  - Parse the JSON and restore `id` and `data`. **If a string value in `data` itself is also a registered message ID** (such as the permission noun `perm.noun.user`), first translate this variable in the current reader language, and then substitute it into the outer template for rendering. In this way, combined sentences such as "Add {{.noun}}" can be spliced ​​naturally according to the reader's language.
  - If the value does not have a prefix (historical plain text or bare message ID), go to `t.T(r, raw)` as normal `messageID` to try to translate. If no entry is found, it will be returned as is.

## 5. i18n anti-leak check script (`check_fail_i18n.sh`)

Both CI and manual checks run `backend/scripts/check_fail_i18n.sh`. Its goal is: **Any message key handed to the frontend or dropped into the library must exist in both Chinese and English packages**, otherwise users will see the exposed `"errors.foo_bar"` string.

The script uses `grep` (`rg` is deliberately not used because not all development machines have ripgrep installed) to scan three types of references:

1. `"errors.*"` string literal passed to `fail()`/`failData()` in `internal/httpapi` and `internal/pkg/errors`;
2. The first parameter message ID of `StoredMessage("...")` in the entire `internal` and `platform`;
3. `"login_log.*"` reason key passed to `RecordLoginFailure` in `internal`.

After the scanned keys are sorted and deduplicated, they are compared with the key sets in `zh.json` and `en.json` respectively: any missing language will be listed and the script will exit with a non-zero code; if the scan result is empty (indicating that the scanning logic is invalid), an error will also be reported and exited.

**Operation suggestions for you**: When adding `fail(w, r, ..., "errors.xxx")` or `i18n.StoredMessage("errors.xxx", ...)`, be sure to edit the two files `locale/zh.json` and `locale/en.json` simultaneously, and then run `bash scripts/check_fail_i18n.sh` locally.
