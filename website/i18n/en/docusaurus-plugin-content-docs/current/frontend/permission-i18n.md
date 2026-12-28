# Front-end permissions and internationalization

The front-end permissions are responsible for the "visible and clickable" user experience convergence (menu tree rendering, button display and hiding), and the real security line of defense lies in the back-end Guard. Internationalization is based on i18next static packaging resources, and uses the backend `Accept-Language` header to achieve synchronous switching between the front and back ends.

## 1. Permission code control (`access` store)

Source code: `src/stores/access.ts`.

### 1.1 `access` store structure

Holds in memory:

- `accessToken: string | null`: JWT Access Token (memory only);
- `accessCodes: string[]`: The collection of button permission codes owned by the current user returned by the backend `GET /api/auth/codes`;
- `userInfo: AdminUserInfo | null`: personal data (including `isSuperAdmin`, `mustChangePassword`, etc.);
- `menus: MenuRoute[]`: The menu tree returned by the backend `GET /api/auth/menus`;
- `tenantId: number | null`: Currently activated workspace (tenant) ID.

### 1.2 Button permission judgment `hasAccessByCodes`

```ts
export function hasAccessByCodes(codes: string[]) {
  const { accessCodes, userInfo } = useAccessStore.getState();
  if (userInfo?.isSuperAdmin) return true;
  return codes.some((code) => accessCodes.includes(code));
}
```

**Three iron laws**:

1. **Super tube short circuit**: `true` is returned unconditionally when `userInfo.isSuperAdmin === true`.
2. **No wildcard `*`**: The comment in the code clearly states "the API never issues one, so a stray `*` in a role's grant list cannot silently unlock the whole console". Even if a `'*'` is mixed into the authorization list without super-management, any permission will not be granted - one of the codes in `codes` must be exactly equal to `accessCodes`.
3. **Only when passing multiple array codes, it is an "OR" relationship**: `hasAccessByCodes(['system:user:update', 'system:user:grant'])` means having any one of them. This corresponds to the backend `AnyOf` semantics; if you want to express "having both A and B" you need to write `hasAccessByCodes(['A']) && hasAccessByCodes(['B'])` yourself or encapsulate `hasEveryCode`.

### 1.3 Use in page components

`hasAccessByCodes` is a normal function that directly reads the current store snapshot (not a React Hook). This brings up a React rendering detail:

- Directly call `hasAccessByCodes(['...'])` in a normal component. If the permission code is updated after asynchronous pull, the component needs to subscribe to the state of `useAccessStore` to trigger re-rendering (for example, the component already has `const userInfo = useAccessStore(s => s.userInfo)`, or `const accessCodes = useAccessStore(s => s.accessCodes)` and then judge `hasAccessByCodes(...)` / judge `accessCodes` directly based on the subscription).
- Built-in general components such as `ResourceCrudPage` have subscribed to the permission store internally. Passing in `createCode` / `deleteCode` can automatically respond to permission changes.

Permissions at the routing level are guaranteed by two things:
- **Menu Visibility**: The sidebar only renders the tree returned by `/auth/menus`, and the menu server that is not super-managed and has no permissions will not deliver it at all.
- **Input URL directly**: `CachedViews` is searched through `findMenu(menus, pathname)` on non-fixed routes. If the menu cannot be found, `ForbiddenPage` (403) is rendered; among the four fixed application routes, only `/operations/job-logs` uses `hasAccessByCodes` to check `system:job-log:query` (for details, see [Routing and menu driven](/frontend/routing-menu)).

## 2. International architecture (i18next)

Source code: `src/i18n.ts` and `src/locales/zh.json`, `src/locales/en.json`.

### 2.1 Initial configuration (several key anti-default value settings)

```ts
const resources = {
  'zh-CN': { translation: zh },
  'en-US': { translation: en },
};

void i18n.use(initReactI18next).init({
  resources,
  lng: 'zh-CN',
  fallbackLng: 'zh-CN',
  interpolation: { escapeValue: false },
  nsSeparator: false,   // Key! Namespace separators must be turned off
  initAsync: false,     // Key! Synchronous initialization
});
```

| Configuration | Why is it set up like this? |
| --- | --- |
| The key of `resources` uses `'zh-CN'` and `'en-US'` | Consistent with the `locale` field and request header `Accept-Language` of the front-end `useLocaleStore` (the back-end normalizes `baseTag` to `zh`/`en` by itself) |
| `fallbackLng: 'zh-CN'` | If the English package contains missing words or the user's browser language is a value other than `en-US`, it will fall back to Chinese. |
| **`nsSeparator: false`** | **Extremely important**: The project puts preset labels such as permission codes into the i18n key (for example, `perm.system:user:create` contains colon `:`). i18next treats the colon as the "namespace separator" by default, and will split the key into `ns = perm.system` to check the namespace, causing translation failure. After turning off `nsSeparator`, colons become ordinary characters. At the same time, do not use colons in keys for accidental mixing other than multi-segment separators - use the complete key when searching for entries. |
| `initAsync: false` | The entry JSON is statically packaged into the bundle through import, and the synchronous initialization allows you to directly see Chinese instead of the `pages.dashboard.title` original key when the first screen is rendered (the unit test does not require the `await` asynchronous initialization) |
| `interpolation.escapeValue: false` | React itself already prevents XSS escaping. If it is handed over to i18next and then escaped, it will cause the HTML entities to be repeatedly encoded. |

### 2.2 `<html lang>` synchronization and screen reading barrier-free

`src/i18n.ts` listens to the `languageChanged` event and executes `syncDocumentLanguage`:

- `'zh-CN'` → `<html lang="zh-CN">`
- `'en-US'` → `<html lang="en">` (the `DOCUMENT_LANG` mapping table narrows the regional label to the pure language label `en`)

The comment explains the reason: screen readers, spell checkers, and the browser's automatic translation heuristic read the `lang` attribute on the DOM instead of the i18next internal state. After switching to English, if `<html lang>` is still `zh-CN`, the screen reader will use Chinese pinyin to read the English word.

### 2.3 Using `t` in components

Standard writing:

```tsx
import { useTranslation } from 'react-i18next';

export function SomePanel() {
  const { t } = useTranslation();
  return <span>{t('system.content.myMessages')}</span>;
}
```

Because `useTranslation()` in the component subscribes to the i18n instance, the component automatically re-renders after switching languages. When translation is required in non-React files (such as `utils/`, constant functions), directly call `import i18n from '@/i18n'` to `i18n.t('key')` (such as `request.ts`’s error message `i18n.t('requestFailed')`). However, it should be noted that ordinary functions in non-reactive contexts only get the translation at the moment of calling.

### 2.4 Linkage cleaning when language switching

Switching the interface language is not only changing `i18n.changeLanguage(...)`, the complete linkage of the project also includes:

1. Update `locale` of `useLocaleStore` (subsequent request header `Accept-Language` changes accordingly);
2. Call `dropPendingGetDedupes()` to clear the GET deduplication cache in transit (to prevent getting old language responses, see [request layer](/frontend/request-auth));
3. Trigger `refreshPluginSession()` (that is, the function in `plugins/registry.tsx`, which traverses the currently enabled plugins and calls their respective `onLocaleChange?.()`) to recalculate the multi-language copy cached within the plugin;
4. Trigger page re-pull menu/dictionary tags or update the title of an open multi-tab page using `menuTitlesByPath`.

## 3. Default label key (menu, dictionary, permission button name)

The names of menus and buttons in the database (`sys_menu.name`) are Chinese text. In order to make the sidebar buttons and menus in the English interface also display in English:

- The frontend maintains `perm.*` (permission/button) and menu-related default keys in `zh.json` / `en.json` (the aforementioned `nsSeparator: false` is precisely to accommodate this type of key);
- The default label translation logic prioritizes mapping to i18n keys such as `perm.<code>` by menu code/permission code; if a customized or newly created menu cannot find the preset entry, the `name` text in the database will be displayed as it is.

## 4. `pnpm check:i18n` entry alignment check

Run `cd frontend/admin && pnpm check:i18n` to execute `scripts/check-i18n.mjs`, check whether the key sets of `src/locales/zh.json` and `src/locales/en.json` are consistent (and check the code reference integrity, see this script for specific rules).

**Habits before submitting code**: Whenever you write `t('crm.customer.title')` in a component, immediately add this key to both `zh.json` and `en.json` **same-level paths** on both sides (JSON is nested hierarchically, do not write flat and dotted fake hierarchical keys, otherwise `t` will not find the nested path when parsing it), and then run `pnpm check:i18n` for verification. CI's `Frontend (admin)` job will force this step.
