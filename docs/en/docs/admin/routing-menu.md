# Routing and menu driven

The front-end uses the routing model of "**static authentication/error page routing + back-end dynamic menu tree + component mapping table (`pageMap`)**". The URL accessed by the browser is determined by `sys_menu.route_path`, and which React component the page renders is determined by `sys_menu.component`'s precise table lookup in `pageMap` - the database does not store the module file path code, only the trusted mapping key.

## 1. Static routing (`App.tsx`)

The hard-coded routes in `src/App.tsx` are divided into two categories:

### Public or semi-public fixed routing

| path | Page/Purpose |
| --- | --- |
| `/auth/login` | Login page (`LoginFormPanel` password form + social login icon + graphic verification code) |
| `/auth/register` | Self-service registration page (backend `registerHandler` is currently hard closed, see [Members and invitations](/features/member-invite)) |
| `/auth/invite/:token` | Invitation landing page (public preview, supports login acceptance or login-free registration acceptance) |
| `/auth/no-workspace` | Boot page when logging in without any available tenant memberships |
| `/auth/oauth-callback` | Social login results page (`OAuthExchangeCard`, handles exchange code/binding guide) |
| `/403`, `/404`, `/500` | Permission denied, page does not exist, server error page |
| `/offline`, `/coming-soon` | Offline page, placeholder page |
| `/__preferences-preview`, `/__resizable-table`, `/__vxe/base`, `/__vxe/group-header` | **Only the component debugging preview route registered under `import.meta.env.DEV`** is not included in the production build. |

### Protected wildcard routing

The remaining paths all enter the protected `/*` branch, hosted by `AdminLayout`, and internally `CachedViews.tsx` decides which page to render based on the current path. In addition, `App.tsx` globally mounts `ForcePasswordChangeModal` (encryption change interception) and `LoginExpiredModal` (login failure processing).

## 2. Menu data sources and types

After logging in/refreshing the session, the front-end requests **`GET /api/auth/menus`** to obtain `MenuRoute[]` (tree structure), and stores it in the `menus` field of `useAccessStore` (**not persisted to localStorage**, only stored in memory).

The key correspondence between `sys_menu` and front-end `MenuRoute`:

| backend fields | Front-end usage |
| --- | --- |
| `name` / `code` | Menu title source (default tag key or original Chinese name) and business identification |
| `type` | `directory` (group directory, rendering submenu, does not correspond to page components) or `page` (leaf page, mount button permission). The `button` type does not appear in the navigation tree of `/auth/menus` |
| `routePath` (`sys_menu.route_path`) | Browser routing path, such as `/settings/departments`; query is allowed, such as `/platform/config?tab=mail` |
| `component` | **Exact key** of `pageMap`, such as `/system/user/index` |
| `redirect` | Directory default redirection subpath (such as `/operations` → `/operations/online-users`) |
| `icon` | Icon identifier (such as `lucide:users`), mapped by the sidebar icon renderer to the Lucide icon component |
| `visible` | The sidebar is not rendered when `false`, but the menu tree search and button authorization are still valid. |
| `enabled` | Not distributed or visible after deactivation |

:::note Menu title and language switching
The Chinese name of the menu is stored in the database by default (`name`); the frontend has `perm.*` / menu i18n entry mapping for the built-in menu/permission button. `menuTitlesByPath` and `resolveRouteTabTitle` in `router/menu-utils.tsx` are responsible for re-translating the opened multi-tab page title into the current language when switching languages. For paths not in the accessible menu tree, `fallbackRouteTitle` returns `t('pages.fallback.forbiddenTitle')` (to prevent dead tab titles from degenerating into meaningless generic strings).
:::

## 3. `pageMap` component mapping mechanism

File: `src/router/page-map.tsx`.

### 3.1 Structure example

```tsx
const named = <T extends object, K extends keyof T>(
  loader: () => Promise<T>,
  name: K,
): LazyPage =>
  lazy(async () => {
    const module = await loader();
    const Component = module[name] as unknown as ComponentType | undefined;
    if (!Component) {
      throw new Error(`page-map: missing named export "${String(name)}" in lazy-loaded page module`);
    }
    return { default: Component };
  });

export const pageMap: Record<string, LazyPage> = {
  '/system/user/index': named(() => import('@/pages/system/users'), 'UserPage'),
  '/system/notice/index': named(() => import('@/pages/system/notice'), 'NoticePage'),
  '/member/list': named(() => import('@/pages/member/list'), 'MemberListPage'),
  '/member/accounts': named(() => import('@/pages/member/accounts'), 'MemberAccountsPage'),
  '/profile/index': named(() => import('@/pages/profile/ProfilePage'), 'ProfilePage'),
  // ...
};
```

Key points:

1. **You must use named export**: The `named()` wrapper takes the export value according to the string `name` after loading the module. If the component file only writes `export default ...` but not the corresponding `export function XxxPage`, `page-map: missing named export "..."` will be thrown at runtime. The page file needs to be written in the form `export function UserPage() { ... }`.
2. **Lazy loading**: All pages are `React.lazy` dynamic imports. When building, Vite automatically unpacks by page, and wraps them in `CachedViews` with `<Suspense>` to display loading with transition animation.
3. **Exact string matching**: `menu.component` must be **exactly consistent** with key (case sensitive, leading `/` must be included, no extra spaces).
4. **Golden sample test bottom line**: `src/router/page-map.test.tsx` and `TestPluginMenuComponentsMapped` of `plugins/all/pages_test.go` on the Go side will check that the `Component` declared by the plugin is mapped in `pageMap`; the development environment can also use tests or tool scripts to confirm that all backend menus have corresponding entries for `component`. When the mapping cannot be found, the front-end rendering `UnknownComponentPage` clearly reports an error message without a blank screen.

### 3.2 Complete steps to add a new page

1. Create new `src/pages/crm/CustomerPage.tsx` and use **Named Export** `export function CustomerPage() { ... }`.
2. Add a line to `pageMap`:
   ```tsx
   '/crm/customer/index': named(() => import('@/pages/crm/CustomerPage'), 'CustomerPage'),
   ```
3. Create (or modify) a `type = 'page'` menu in `sys_menu`, fill in `/crm/customer` for `route_path`, and fill in `/crm/customer/index` for `component` (pure path string with leading and trailing spaces removed).
4. Make sure that the menu is in the current tenant's package (`sys_plan_menu`) and that the menu permissions assigned to the current role include it (the supermanager automatically owns all unrestricted menus).

## 4. Fixed App Routes

Some high-frequency entrances do not want to rely heavily on the fact that there must be a visible menu row in `sys_menu` (the administrator can hide or delete the sidebar menu). The front-end provides **4 fixed routes to bypass the menu tree** through `isFixedAppRoute` and `componentFor` (`src/layout/CachedViews.tsx`):

```ts
// menu-utils.tsx
export function isFixedAppRoute(pathname: string): boolean {
  return pathname === '/analytics'
    || pathname === '/profile'
    || pathname === '/messages/mine'
    || pathname === '/operations/job-logs';
}
```

| path | `CachedViews` is fixedly mapped to | Access permission logic (`isDeniedFixedRoute`) |
| --- | --- | --- |
| `/analytics` | `pageMap['/dashboard/analytics/index']` (workbench) | Accessible to all logged-in users - the code comment clearly states that "The workbench is the default homepage for each login account, and can be entered even if there is no workbench menu row in the role authorization tree." |
| `/profile` | `pageMap['/profile/index']` (Personal Center) | Just log in |
| `/messages/mine` | `pageMap['/system/message/index']` (my message) | Just log in (even if my message is not in the sidebar, it can still be opened by clicking on the bell at the top) |
| `/operations/job-logs` | `pageMap['/system/job/log/index']` (task execution log) | **Requires passing `isDeniedFixedRoute` permission check**: Must hold `system:job-log:query` or one of the old codes `system:job:logs` / `system:job:manage`, otherwise `<ForbiddenPage>` will be rendered |

**Why fixed routing requires special attention to permissions**: The first three pages all call the "just log in" back-end interface, so there is no risk in letting go of the fixed routing; while `/operations/job-logs` calls `Platform: true` and requires the back-end interface of `system:job-log:query`, so `CachedViews` also adds a permission code judgment on the frontend to avoid a bunch of 403 error prompts when accessing without super management. Boot SQL will delete the old `personal`, `profile`, `change_password`, `system_my_message` menu lines, but the Personal Center and My Messages can still be opened normally based on the fixed mapping here.

## 5. Multi-tab caching and component uninstallation

`CachedViews.tsx` uses `<KeepAlive>` from `keepalive-for-react`:

- The default cached page component status when switching tabs (the form is still there after half-filling it out and then switching back) is controlled by the preference setting `tabbar.keepAlive` (default `true`).
- The key of the tab cache is composed of `tab.path` and `refreshKey`: data will not be stringed when switching tabs or manually "refreshing the current page"; the component internally reads the current menu meta information (breadcrumbs, title, icon) through `findMenu(menus, pathname)`.
- When the role permissions are revoked, the menu disappears from `menus` and it is not a fixed route, `componentFor` returns `undefined` or permission interception hits, rendering `ForbiddenPage`; when the path does not exist at all, `NotFoundPage` is rendered.
- `dropPendingGetDedupes()` is called when the language is switched (to prevent the reuse of in-transit GET requests in the old language), and the component is re-rendered due to `useTranslation()`.

## 6. Correction of `/plugin` path and history README

If you have seen the old README or third-party notes before, please note that the following outdated statements do not apply to this project:

- Old documents often say "The menu interface is `/auth/routes`" - actually it is **`GET /api/auth/menus`**; the permission code is **`GET /api/auth/codes`**.
- Old documents often say "menu `component` saves the relative path of `views/xxx`" - this project saves the mapping key starting with `/`, corresponding to the object attribute name of `pageMap`, without the `views/` prefix or `.tsx` suffix. For example, the exact mapping of the plugin management page is `'/system/plugin/index': named(() => import('@/pages/system/plugins'), 'PluginPage')`, and the mapping of the menu management page is `'/system/menu/index': named(() => import('@/pages/system/menus'), 'MenuPage')`. The complete 30 mapping keys can be directly viewed in `src/router/page-map.tsx`.
