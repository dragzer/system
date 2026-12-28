# Request layer and session synchronization

Front-end network requests are uniformly routed to `src/api/request.ts`. It encapsulates unified response envelope unpacking, silent refresh token (solo + cross-tab collaboration), forced password change interception, concurrent GET deduplication, error prompt deduplication, and 404 plugin status automatic convergence.

## 1. Two Axios instances

`request.ts` exports two independent Axios instances (no mixing of interceptors):

```ts
const baseURL = import.meta.env.VITE_GLOB_API_URL || '/api';

export const rawClient = axios.create({ baseURL, timeout: 30_000, withCredentials: true });
export const requestClient = axios.create({ baseURL, timeout: 30_000, withCredentials: true });
```

| Example | Features | Typical uses |
| --- | --- | --- |
| `rawClient` | **Without business response unpacking and retry interceptor**, return the original Axios Response | The refresh token interface (`/auth/refresh`) itself - if the refresh interface also uses `requestClient`, once 401 is returned, the refresh will be triggered recursively, leading to an infinite loop. |
| `requestClient` | With complete request header injection, response unpacking, 401/40320 silent retry, 404 hook, error toast logic | All business APIs (called through `apiGet`/`apiPost`, etc. below) |

All requests default to `timeout: 30_000` (30 seconds) and `withCredentials: true` (automatically carry `ua_refresh_token` HttpOnly Cookie).

## 2. Convenient request methods and return types

For business code, please use these four wrapper functions instead of `requestClient.get` directly:

| function | signature | return value |
| --- | --- | --- |
| `apiGet<T>` | `apiGet<T>(url, config?)` | Directly resolve **unpacked business `data`** (type `T`), and comes with **concurrent GET deduplication** |
| `apiPost<T>` | `apiPost<T>(url, data?, config?)` | Directly resolve business `data` (`Promise<T>`) |
| `apiPut<T>` | `apiPut<T>(url, data?, config?)` | Directly resolve business `data` |
| `apiDelete<T>` | `apiDelete<T>(url, config?)` | Directly resolve business `data` |

Because `return envelope.data as never` is executed in the interceptor, the `response` that the caller gets is already the `data` body in the back-end envelope (for example, the paging list is directly `{ items, total, page, pageSize }`), so do not write `res.data.items` again.

Special case: when `config?.responseType === 'blob'` (file download, etc.), `apiGet` returns the original `requestClient.get(...)` Promise (the response interceptor releases `blob` as is, without parsing the JSON envelope).

## 3. What header does the request interceptor inject?

The `requestClient` request interceptor executes on every request:

- If `useAccessStore.getState().accessToken` exists: set `Authorization: Bearer <token>`.
- Set `Accept-Language: <useLocaleStore.getState().locale>` (value is `'zh-CN'` or `'en-US'`, backend `go-i18n` parsing normalizes to `zh` or `en`).

## 4. Response interceptor: success and business failure branches

### 4.1 Success branch (HTTP 2xx)

Read `response.data` as `ApiEnvelope` (`{ code, message, data }`):

- `envelope.code === 0` (`isSuccess`): Directly `return envelope.data`.
- `envelope.code !== 0` (HTTP 200 but service failure): Take out `message` and adjust `showErrorOnce(text)` to play an error toast (unless `config.silent` is true), then `Promise.reject(new Error(text))`.

### 4.2 Silent refresh retry (HTTP error branch)

Core trigger condition `shouldRefreshSession` (**retry only when all are met**):

1. `original` request configuration exists, and **`!original._retried`** (only retry once to prevent infinite loop);
2. The URL is **not** a public authentication endpoint (`isPublicAuthEndpoint(original.url)` is false - 401 of login, refresh, OAuth login and other interfaces such as incorrect password `40101` must not be refreshed);
3. Preference **`preferences.app.enableRefreshToken`** is `true` (on by default);
4. Meet any of the following conditions:
   - The HTTP status code is **`401`** (such as `40110` Access Token expired);
   - Or the response business code is **`40320`** (`CODE_TENANT_FORBIDDEN`, for example, a tenant is removed from a tenant or the tenant identity changes during the session).

Retry execution steps:

1. Tag `original._retried = true`.
2. If there is currently another request being refreshed (`isRefreshing === true`): hang the current request into `refreshTokenQueue` and wait for the refresh result. After getting the new token:
   - If the original business code is `40320`: execute `window.location.reload()` directly (because the tenant context has changed, the menu and permissions need to be re-pulled across the entire page);
   - Otherwise, replace the `Authorization: Bearer <newToken>` header and re-call `requestClient.request(original)` to resend the original request.
3. If it is the first request that needs to be refreshed:
   - Set `isRefreshing = true`, call `refreshAccessToken()`, and after completion, `isRefreshing = false` and `flushRefreshQueue(token)` wake up all queued requests.
   - If the refresh fails (returns to `null`): Prompt an error and reject the original error (at this time, the login failure logic has been triggered internally in `refreshAccessToken`).
   - If the refresh is successful: also distinguish between `40320` (`window.location.reload()`) and ordinary 401 (change head and re-issue).

### 4.3 What does `refreshAccessToken()` do internally?

1. Call `acquireAccessToken(fetcher)` (from `utils/auth-sync.ts`) to perform cross-tab collaborative refresh - **avoid calling `/auth/refresh` on multiple tabs at the same time** (the backend Refresh Token is strictly rotated, and the reuse of the same `family_id` will trigger family revocation and log the user out). If this tab is a follower, it will get the token broadcast from other tabs (`acquired.fromPeer` is true, adjust `adoptAccessToken` to write into the memory and not broadcast again); otherwise, adjust `rawClient.post('/auth/refresh')` yourself and use `setAccessToken` to write and broadcast.
2. If the refresh interface also fails (for example, the Refresh Cookie expires or is revoked):
   - Read `preferences.app.loginExpiredMode`:
     - `'modal'`: **Retain the current session and page status without clearing**, and an inline re-login pop-up window (`LoginExpiredModal`) will pop up from the interface to allow the user to successfully log in again on the current page;
     - `'page'` (default): Call `useAccessStore.getState().clear()` immediately to clear the session.
   - Dispatches a login failure event (see Section 7), returning `null`.

## 5. Other error handling (non-retry branch)

When the request fails and does not enter the above refresh retry:

- **404 Automatic convergence plugin status**: If `status === 404` and the URL is not a public authentication interface, call `notFoundHandler?.(original.url)`. This hook is registered by `registerPluginSync` of `src/utils/plugin-sync.ts`: it will take **2 seconds throttling (`SYNC_THROTTLE_MS = 2_000`)** to request `GET /auth/plugins` to pull the latest enabled plugin list; **only when the enabled plugin ID list has really changed** will the injected `accessLoader` be called to reload the entire set of permissions/menu data. In this way, after the administrator enables the plugin in another window, the currently opened old page can automatically refresh the menu by clicking the menu to get 404, without the need for manual F5. If the plugin list has not changed (normal business 404), the menu will not be pulled repeatedly.
- **`40302` forced password change**: If the business code is `code === CODE_PASSWORD_CHANGE_REQUIRED`, set `access.userInfo.mustChangePassword` to `true` (if it is not true yet, adjust `setUserInfo` to update the store), thereby popping up the global password change window; **Deliberately not popping up the error toast** (the password change instructions are placed in the pop-up window, so as not to interrupt the user). Even if the administrator has just reset the user's password in the background (this tab is the old profile), the user will be immediately pulled back to the password change process the next time he operates the interface.
- **General error message**: Calling `showErrorOnce(text)`. It has an internal `recentErrorKeys` cache (the same text is only played once in a short period of time, `message.error` uses the fixed key `req-err:${text}` to remove duplicates), which prevents 5 identical red boxes from popping up on the screen when 5 concurrent requests for a page fail at the same time. You can turn off the error toast for a single request by uploading `{ silent: true }` (type `ApiRequestConfig`) in the request configuration, leaving it to the page for processing. There is also a silent exemption for specific 401 of the public authentication interface (`shouldSilentPublicAuthError`, to avoid repeated errors from common toasts and form prompts for failed logins).

## 6. Concurrent GET request deduplication (`pendingGetRequests`)

`apiGet` computes a request key before initiating:

```ts
// getRequestKey: Stable serialization after key sorting of params
`${url}?${stableStringify(config?.params)}`
```

If there is already an in-transit Promise request with the exact same URL + params in Map `pendingGetRequests`, the same Promise reuse result will be returned directly (without repeated HTTP requests). Delete from Map after request `finally` is completed.

:::warning Why do I need to adjust `dropPendingGetDedupes()` to switch languages?
The deduplication key does not contain `Accept-Language` (the language is in the header). If there is a list GET request still in progress when the language is switched, the request initiated in the new language will reuse the in-transit Promise of the old language, causing the page to get Chinese data but hang on the English interface. Therefore, the language switching process will call the exported `dropPendingGetDedupes()` to clear the deduplication table and force a request with a new language header to be initiated (old requests that are already in transit will still be completed and their own callbacks will be written, but new requests will not reuse it).
:::

## 7. Cross-tab session synchronization (`utils/auth-sync.ts`)

Because Access Token **does not exist in localStorage** (`persist` of the `access` store is configured with `partialize` to only store `accessCodes`, and `version: 2` migration discards the tokens saved in the old version), there is no token in the memory when opening a new tab page. If each new tab page calls `/auth/refresh` independently, strict Refresh Token rotation + family reuse detection will kick the session of another tab page offline.

The solution is to use the browser's native **BroadcastChannel**:

- **Channel name**: fixed constant `'dragz-admin:auth'` (`CHANNEL_NAME`), each tab under the same source can automatically communicate with each other.
- **Message Type**:
  - `{ type: 'token', token }`: When a certain tab page `setAccessToken` (login, self-refresh is successful), it broadcasts the new token to all other tab pages. Other tab pages write `accessToken` into their own memory after receiving it (it will not be broadcast repeatedly to avoid infinite loop ping-pong).
  - `{ type: 'token-request', id }` / `{ type: 'token-reply', id, token }`: The newly opened tab initiates a query, and the surviving old tab replies with the token in its own memory. The new tab page can wait up to **`PEER_TOKEN_TIMEOUT_MS = 200` milliseconds** - if the token is received within 200ms, it will be used directly (without adjusting `/auth/refresh`). If no one responds after the timeout, adjust `/auth/refresh` by yourself.
  - `{ type: 'logout' }`: When any tab page calls `useAccessStore.clear()` (log out or the session is completely invalid), it broadcasts the exit message. After receiving it, other tab pages will clear the session and jump back to login.
  - `{ type: 'access-changed' }`: Broadcast when the server-side permission code, menu or plugin activation status changes, notifying other tabs to refresh the permission cache synchronously.

`acquireAccessToken` ensures that at most one of multiple tab pages** actually requests `/auth/refresh`** at the same time, thus completely solving the problem of multiple tabs kicking each other.

## 8. Login failure event

When the refresh fails and the global UI needs to be notified, `request.ts`'s `dispatchLoginExpiredOnce()` will:

1. Check the anti-shake flag `loginExpiredDispatched` (if it has been triggered and is within the **2000ms** cooling window, ignore it directly to prevent 5 invalid pop-up windows from stacking after multiple concurrent requests fail);
2. Set flag and set `setTimeout` which resets after 2 seconds;
3. Distributed on `window`:
   ```ts
   new CustomEvent('admin:login-expired', { detail: preferences.app.loginExpiredMode })
   ```
   Components that listen to this event (such as `LoginExpiredModal` / routing guard) decide whether to display an inline re-login pop-up window or jump to the login page based on `detail` (`'modal'` or `'page'`).

## 9. Common API module conventions (`src/api/`)

- **`auth.ts`**: `loginApi` (or corresponding function), `logoutApi` (note that the logout backend route is Public, which is convenient for expiring tokens and logging out to clear cookies), `getProfileApi`, `getCodesApi`, `getMenusApi`, `changePasswordApi`, OAuth related interfaces, etc. Public authentication endpoints are excluded from 401 silent retries via `isPublicAuthEndpoint`.
- **`system.ts`**: Standard resource CRUD convention:
  - `GET /path` (paging parameter `{ page, pageSize, ... }`)
  - `POST /path`
  - `PUT /path/:id`
  - `PUT /path/:id/enabled` (request body `{ enabled }`)
  - `PUT /path/:id/visible` (request body `{ visible }`)
  - `DELETE /path/:id`
  - Note: `updateResourceStatusApi` is a reserved compatible alias. It is recommended that the new code directly use the enabled state dedicated method. A generic `ResourceRecord` type is also defined within the file for use by CRUD components.

The custom backend interface path always starts with `/` (relative to `baseURL` `/api`, so for example, when accessing `/api/auth/menus`, pass `' /auth/menus'` by removing the spaces, which is `'/auth/menus'`, and do not pass the entire path with `/api`, which will become `/api/api/...`).
