# Front-end engineering overview

The management backend front-end is located at `frontend/admin`, and the package name is `dragz-admin-react`. It is a **React 19 + TypeScript 6 + Ant Design 6 + Vite 8** single-page application (SPA) that emphasizes multi-tenant workspace switching, back-end menu-driven routing, cross-tab session synchronization and plugin shell extensions.

## 1. Technology stack and version

| Category | Depend on | Version (`package.json`) |
| --- | --- | --- |
| view frame | `react` / `react-dom` | `^19.2.0` |
| Language and construction | `typescript` / `vite` / `@vitejs/plugin-react` | TS `~6.0.2` / Vite `^8.2.0` / plugin-react `^6.0.0` |
| Component library | `antd`, `@ant-design/icons` | `^6.6.1` / `^6.3.2` |
| routing | `react-router-dom` | `^7.18.5` |
| Status management | `zustand` (including `persist` middleware) | `^5.0.8` |
| request layer | `axios` | `^1.20.0` |
| internationalization | `i18next` / `react-i18next` | `^26.7.2` / `^17.1.13` |
| rich text | `@tiptap/react`, `@tiptap/starter-kit`, `@tiptap/extensions` / `dompurify` | `^3.35.x` / `^3.5.0` |
| table | Native AntD Table + self-developed package, `@tanstack/react-table` (`^8.21.3`), and `src/components/vxe-table` directory and `keepalive-for-react` (`5.0.11`) | See `src/components/vxe-table` |
| icon | `lucide-react` (with `IconPicker`, select `lucide:*` icon name) | `^0.544.0` |
| test | `vitest` (`^4` series), `@testing-library/react`, `@testing-library/jest-dom`, `jsdom` | See `package.json` |
| code inspection | **`oxlint`** (`^1.75.0`, **does not use ESLint and does not have Prettier**) | See `package.json` |

## 2. npm script

```bash
cd frontend/admin
pnpm install

pnpm dev             # Start the Vite development server (default 0.0.0.0:5279)
pnpm typecheck       # tsc -b --pretty false(Commit hooks and CI enforcement)
pnpm lint            # oxlint src(Lightweight and fast static checking)
pnpm check:i18n      # node scripts/check-i18n.mjs(Verify Chinese and English language package key alignment)
pnpm test            # vitest run
pnpm build           # tsc -b && vite build
pnpm build:prod      # tsc -b && vite build --mode production
```

Note: The `build` script comes with `tsc -b`. If the type check fails, the Vite build will not start at all.

## 3. Directory structure (`src/`)

| directory/file | Responsibilities |
| --- | --- |
| `main.tsx` / `App.tsx` | Application entrance, AntD ConfigProvider theme/internationalization configuration, React Router static route registration (login/registration/invitation/callback/403/404/500, etc.) + protected `/*` management shell route, global mount `ForcePasswordChangeModal` and `LoginExpiredModal` |
| `api/` | API encapsulation by field: `request.ts` (Axios instances and interceptors), `auth.ts` (authentication/personal information/OAuth), `system.ts` (core system resources CRUD), `lifecycle.ts` (life cycle processes such as invitation, registration, and binding change), `platform.ts` (tenant/package/plugin/scheduled task and other platform interfaces), `member.ts` (member center) |
| `router/` | Dynamic routing assistance `menu-utils.tsx` (menu tree flattening, path matching, fixed route identification) and component mapping table `page-map.tsx` |
| `layout/` | Management background shell `AdminLayout.tsx`, top bar widget `HeaderWidgets.tsx`, multi-tab KeepAlive renderer `CachedViews.tsx` |
| `pages/` | Page implementation, divided into directories according to business domain: `auth/`, `dashboard/`, `system/`, `member/`, `profile/`, `fallback/`, `platform/`, etc.; the plugin front-end page and exclusive components are placed in `src/pages/<plugin>/...` |
| `components/` | General business component library: `ResourceCrudPage.tsx`, `DataTablePage.tsx`, `FormDrawer.tsx`, `ResizableTable.tsx`, `RichTextEditor.tsx`, `FileUploadModal.tsx`, `AvatarCropModal.tsx`, etc. |
| `stores/` | Zustand status warehouse: `auth.ts` (authentication process orchestration), `access.ts` (token, permission code, menu, user information), `access` Permission determination, `plugins.ts` (enabled plugin list), `preferences.ts` (interface preferences), `locale.ts`, `tabs.ts` (multi-tab page), `lock-screen.ts`, `system-config.ts` (public system configuration cache) |
| `hooks/` | Business pre-checking and data hooks: `useMailConfigured`, `useSmsConfigured`, `useMailGuard`, `useDictionary`, `useDetailRecord`, `useMixedMenu`, `useTagOverflow` |
| `plugins/` | Plugin shell extension registry `registry.tsx` (`PluginUI` interface and activation filtering) |
| `locales/` | `zh.json` and `en.json` two front-end entry files (introduced by `src/i18n.ts` static packaging) |
| `utils/` | Cross-tab authentication synchronization `auth-sync.ts` (BroadcastChannel), plugin enabled state convergence `plugin-sync.ts`, etc. |
| `types/` | TypeScript type definition (including `Preferences` full type) |

## 4. Environment variables and development agent (`vite.config.ts`)

- `VITE_GLOB_API_URL`: Axios `baseURL` (default `'/api'`). During development, `'/api'` is generally maintained and is represented by the Vite dev server.
- `VITE_API_TARGET`: Optional, overrides the `/api` proxy target (default `http://127.0.0.1:5280`). `vite.config.ts` will automatically detect Windows native `localhost` and WSL distribution IPs to facilitate the mixed development mode of "front-end running on Windows and back-end running on WSL2"; the agent also enables WebSocket forwarding (`ws: true`).
- `VITE_APP_NAMESPACE` (default `dragz-admin`), `VITE_APP_VERSION` (default `1.0.0`), and `import.meta.env.MODE` together form the front-end local storage key prefix (see the next section).
- `VITE_APP_TITLE`: The default value for the app name `app.name` in preferences (default `'Zhixu Management Backend'`).

## 5. Local storage isolation and persistence strategy

`src/stores/storage.ts` uniformly provides key names with environment isolation for Zustand `persist`:

```text
<namespace>-<store>  =  ${VITE_APP_NAMESPACE || 'dragz-admin'}-${VITE_APP_VERSION || '1.0.0'}-${import.meta.env.MODE}-<store>
```

`clearAdminStorage()` will clean up all localStorage keys starting with this prefix. In this way, when the same browser runs development (`MODE=development`) and production preview/build products at the same time, the login cache and preference settings are not contaminated with each other.

Which state is persisted to localStorage and which is only in memory?

| Status | storage location | Reason |
| --- | --- | --- |
| Access Token | **Memory only** (`access` store `partialize` only persists `accessCodes`) | Prevent same-origin XSS scripts from stealing tokens directly from localStorage; `version: 2` migration will discard old persistent token fields |
| Refresh Token | **HttpOnly Cookie `ua_refresh_token`** (automatically carried by the browser, `withCredentials: true`), JS cannot read it | Prevent XSS from stealing refresh credentials |
| Permission code `accessCodes` | localStorage(`...-access`) | When the page is refreshed, the cache code is first used to render the skeleton, and then the `/auth/codes` refresh is pulled from the background. |
| Menu `menus`, user information `userInfo`, `tenantId` | **Memory only** (`/auth/menus` and `/auth/profile` are re-requested each time the page is refreshed) | The latest results from the server must be obtained after permission/menu changes or tenant switching. |
| Preferences `preferences` | localStorage(`...-preferences`, `version: 2`) | Interface preferences such as theme, layout, tab bar, refresh switch, etc. |
| Language `locale` | `locale` store | Synchronize with `i18n` instance, set `<html lang>` after switching |

## 6. Startup and authentication boot process

1. The browser goes to `/` → React Router and falls to the protected `/*` management route.
2. If there is no `accessToken` in the `access` store (for example, the page has just been refreshed), the application will first call `/api/auth/refresh` to restore the session (`withCredentials` automatically brings HttpOnly Cookie) - before refreshing, it will first request a shared memory token from the old open tab page through BroadcastChannel (timeout 200ms and then refresh itself), to avoid multiple tabs triggering strict rotation at the same time and causing families to kick each other.
3. After getting the token, pull the personal information `/api/auth/profile`, permission code `/api/auth/codes`, menu `/api/auth/menus`, and enabled plugin `/api/auth/plugins` in parallel.
4. If `userInfo.mustChangePassword` is true (or the backend returns `40302`), `ForcePasswordChangeModal` is forced to pop up and cannot be closed until the encryption is successfully changed.
5. After the menu and permission code are ready, the sidebar and `CachedViews` tab content are rendered; if the current URL is not in the menu tree and is not one of the four fixed application routes, a 403 or 404 bottom page is rendered.

## 7. Secondary development guide index

- routing/menu/`pageMap` Match details: [Routing and menu driven](/frontend/routing-menu)
- Axios interceptor, silent refresh, cross-tab synchronization and 404 plugin convergence: [Request layer and session synchronization](/frontend/request-auth)
- Use `ResourceCrudPage` to quickly build a list + drawer form page: [Common Components and CRUD Scaffolding](/frontend/components)
- Button permissions, multi-language key specifications (`nsSeparator: false` and other pitfalls): [Front-end permissions and internationalization](/frontend/permission-i18n)
- Disabled interaction conventions and preferences: [Disabled state specifications and preferences](/frontend/disabled-preferences)
- The plugin injects extensions into the top bar bell, list banner, and session life cycle: [Plugin front-end extension mechanism](/frontend/plugin-ui)
