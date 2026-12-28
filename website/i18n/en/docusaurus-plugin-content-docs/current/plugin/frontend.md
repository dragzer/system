# Plugin front-end access

The plugin front-end code is located under `frontend/admin/src/pages/<pageDir>/` in the warehouse and is integrated with the backend in three ways: **Menu `Component` → `pageMap` mapping**, **`pages.<id>` international namespace** and **`PluginUI` shell slot**. This article explains these three connections and the packaging tool's automatic processing rules for them.

## 1. Directory organization and `componentToPageDir` derivation rules

`Component` (such as `/member/list` or `/demo/index`) written when the plugin declares the menu determines which directory the packaging/assembly tool goes to to find the front-end code. The core function is `componentToPageDir` in the `dragzer/build` warehouse `internal/pluginpkg/locales.go`:

1. Remove `/` at the beginning and end of the string;
2. If the last segment happens to be `"index"` and the total number of segments is greater than 1, **remove the last segment `index`**;
3. The remaining part is the **subdirectory relative path** (`pageRel`) under `frontend/pages/` (in the delivery package) or `frontend/admin/src/pages/` (in the host).

| Menu `Component` Statement | `componentToPageDir` results (`pageRel`) | The source code location in the plugin package (copied during assembly) | Assembled into host location |
| --- | --- | --- | --- |
| `/member/list` | `member/list` | `frontend/pages/member/list/` (entire directory) | `src/pages/member/list/` |
| `/demo/index` | `demo` | `frontend/pages/demo/` | `src/pages/demo/` |
| `/member/accounts` | `member/accounts` | `frontend/pages/member/accounts/` | `src/pages/member/accounts/` |

:::warning This mapping method has two pitfalls that are easy to step on.
1. **Each `manifest.Components` item corresponds to a "directory" copy, not a single file copy**: `Assemble` is copied to the host `src/pages/<pageRel>` according to the `src = frontend/pages/<pageRel>` directory. If two menus declare `/foo/a/index` and `/foo/a/detail`, `pageRel` will become `foo/a` (the former removes the index) and `foo/a/detail` (the latter). If the directories overlap or the latter is not included in the package output, `package missing frontend page for ...` will be reported. Therefore, it is recommended that the Component of each page menu should use `<pluginID>/<page>/index` or `<pluginID>/<page>` and not nest directories with each other. For example, the three non-overlapping directory paths of `/member/list`, `/member/level`, and `/member/accounts` used by the `member` plugin are very clean (note that the corresponding directory of `/member/list` `member/list`, `member/list/index.tsx` are placed in this directory!).
2. **Assembly only traverses the `manifest.Components` copy directory**: If your page directory is not in `manifest.Components` (for example, it is only a directory for fixed routing), it will not be copied during assembly! The mapping of non-menu fixed pages should be declared through `frontend/page-map.json`, and ensure that its code is located in a copied `pageRel` directory (`member` and `notice` both package and copy the subsidiary components and subpages in the main `pageRel` directory).
:::

:::note Official `notice` plugin directory structure reference
Look at `notice` to understand how multi-component directories are placed:
- `pageMap` in `'/system/notice/index'` → module `system/notice`, export `NoticePage` (menu page `src/pages/system/notice/index.tsx`)
- `'/system/message/index'` in `pageMap` → module `system/notice/my-messages`, exports `MyMessagesPage` (`my-messages.tsx` file in the same directory! Its `pageRel` is `system/notice`, which is a subpath of the `system/notice` directory)
- Its shell pendant is at `src/pages/system/notice/plugin-ui.tsx`.

What this gives us is that it is safest to gather all the front-end files of the same plugin in the same `pageRel` root directory (for example, `src/pages/demo/` decentralizes the main page `index.tsx`, sub-page `detail.tsx`, pop-up component `components/...`, interface `api.ts`, plugin shell entrance `plugin-ui.tsx`) to avoid multiple Components mapping different `pageRel` Resulting in duplicate copy overwriting. If you must have multiple `pageRel`, make sure their directories do not overlap each other and each directory has its own page file.
:::

## 2. Page component writing specifications

### 2.1 Hard requirements for Named Export

The mapping lines in the host `pageMap` are all in the following form:

```tsx
'/demo/index': named(() => import('@/pages/demo'), 'DemoPage'),
```

The `named` helper function requires that the module must have a `export` named `'DemoPage'`:

```tsx
// src/pages/demo/index.tsx
export function DemoPage() {
  // ...
}
// It's okay if you add export default DemoPage, but you can't just export default!
```

### 2.2 `page-map.tsx` entry format (affects packaging identification)

`dragzer/build` warehouse `internal/pluginpkg/frontend.go` uses regular expressions to reversely extract the entries owned by the plugin from the host `page-map.tsx` (written into `page-map.json` when packaging; independent plugin warehouses usually maintain `frontend/page-map.json` directly):

```go
'([^']+)'\s*:\s*named\(\(\)\s*=>\s*import\('@/pages/([^']+)'\),\s*'([^']+)'\)
```

This means that if you want the packaging tool `dzb pack` to correctly recognize and record your `page-map` entries (especially non-`manifest.Components` affiliated routes), they must be written strictly in this single-line format:

- The key, import path, and export name** all use single quotes `'`** (double quotes `""` do not match the regular expression);
- Do not break the line in the middle and keep the fixed writing method of `named(() => import('...'), '...')`;
- The import path starts with `@/pages/<your pageRel or subdirectory>` (regularly press `module == dir || strings.HasPrefix(module, dir+"/")` to determine which plugin directory the entry belongs to).

Keep the single-line format when maintaining entries manually; if you use `dzb assemble` to automatically assemble, the format it generates itself is a single-line single quote format, which is fully compatible.

### 2.3 `backendComponents` list of `page-map.test.tsx`

There is a `const backendComponents` array in the front-end test file `src/router/page-map.test.tsx`, which lists the menu component keys expected to be found in `pageMap`. When `PatchPageMap` inserts a new mapping to `page-map.tsx`, it will also synchronously insert the corresponding string `'...'` into the array of `page-map.test.tsx` (the insertion position is before the anchor line `'/profile/index':` and matches the indentation format).

Several specific anchor points of `PatchPageMap` (retained when manually modifying the file):

- Insert anchor for `pageMap` entry: **String `"  '/profile/index':"`** (two spaces indent + `'/profile/index':`). New entries will be inserted before this line during assembly! If the line `'/profile/index'` is deleted or changed and the anchor point cannot be found, `dzb assemble` will report the error `page-map.tsx: cannot find insertion anchor "  '/profile/index':"`.
- If key (with single quotes `'component'`) already exists in `page-map.tsx`, `PatchPageMap` skips insertion (idempotent) and does not overwrite existing mappings.

## 3. International entry: `pages.<pluginID>` namespace convention

The plugin front-end entries** are all gathered in the `"<pluginID>"` sub-object** under the `"pages"` object of the language pack root node** (for example, `"pages": { "demo": { "title": "Demo Plugin" } }`), and the front-end is read with `t('pages.demo.title')`.

The packaging and assembly tools also only recognize this path, not the entire `zh.json`:

### 3.1 When packaging (`extractPageLocale`)

`dzb pack` extracts only from hosts `frontend/admin/src/locales/zh.json` and `en.json`:

```json
{
  "pages": {
    "demo": {
      "title": "Demo Plugin",
      "subtitle": "Plugin subtitle"
    }
  }
}
```

`frontend/locales/zh.json` and `frontend/locales/en.json` generated into the delivery package. If there is no key `demo` in the host language package `pages`, the extracted fragment will be empty `{"pages":{}}`.

### 3.2 During assembly (`mergePageLocale`)

`dzb assemble` reads `frontend/locales/{en,zh}.json` in the package (optional file, skip if not present):

- Parse the JSON object `pages.<pluginID>` from it;
- Merged into the `"pages": { ... }` object of the host `src/locales/{en,zh}.json` - **Does not overall format or rearrange the host's other language keys** (retains the order of the original sibling keys, only replaces or inserts the plugin's block);
- If `pages.<pluginID>` already exists, use bracket matching to find the entire range and replace it. If it does not exist, insert it after `"pages": {` (requires the host `"pages": {` string format to match, so **don't change the space format after the colon of the `"pages"` attribute in `src/locales/zh.json`**).

Page title usage when writing code: `const { t } = useTranslation(); ... t('pages.demo.title')`. Run `pnpm check:i18n` to ensure that the key sets under Chinese and English `pages.demo` are consistent.

## 4. The plugin calls the back-end interface and shared components

### 4.1 API request encapsulation

Put `api.ts` in the plugin page directory, and use `apiGet`/`apiPost`/`apiPut`/`apiDelete` that hosts `src/api/request.ts`:

```ts
import { apiGet, apiPost } from '@/api/request';

export interface DemoItem {
  id: number;
  name: string;
  enabled?: boolean;
}

export function fetchDemoItems(keyword = '') {
  return apiGet<{ items: DemoItem[]; total: number }>('/demo/items', { params: { keyword } });
}

export function createDemoItem(name: string) {
  return apiPost<{ id: number }>('/demo/items', { name });
}
```

- The URL starts with `/` without the `/api` prefix (`request.ts` defaults to `baseURL = '/api'`).
- Non-zero business codes or HTTP errors returned by the backend are uniformly processed by `request.ts` (401 automatic refresh, 40302 password change pop-up window, error toast). The page only needs to process successful data and necessary `silent: true` custom scenarios.
- The general list CRUD directly uses `ResourceCrudPage` (`import { ResourceCrudPage } from '@/components/ResourceCrudPage'`), and the button permissions pass the `Permission` code declared by the backend.

### 4.2 Button permissions and plugin activation status

- Button permissions: `hasAccessByCodes(['demo:item:create'])` (from `@/stores/access`) or `createCode`/`deleteCode` directly from `ResourceCrudPage`.
- Determine whether the plugin itself is enabled: `usePluginsStore((state) => state.enabled.includes('<pluginID>'))`.

## 5. Shell extension entrance: `plugin-ui.tsx`’s automatic discovery rules

If the plugin requires top bar widgets, banners, or post-login WebSocket session management (see [Plugin front-end extension mechanism](/frontend/plugin-ui)), place a file named **`plugin-ui.tsx`** at the root of the page directory and export by default objects that conform to the `PluginUI` interface:

```tsx
// The file location must be exactly: <pageRel corresponding to the host directory>/plugin-ui.tsx
// For example, the pageRel of /demo/index is "demo" → host path src/pages/demo/plugin-ui.tsx
import type { PluginUI } from '@/plugins/registry';

const demoPluginUI: PluginUI = {
  id: 'demo',
  listBanners: [], // your banner component etc.
  onSessionStart: () => { /* connect WebSocket */ },
  onSessionStop: () => { /* Close WebSocket */ },
};

export default demoPluginUI;
```

When assembling the plugin, `Assemble` checks for the existence of files on each `src/pages/<pageRel>/plugin-ui.tsx` path mapped by `manifest.Components`:

- exists → call `PatchPluginUI` to write to `src/plugins/registry.tsx`:
  - import: `import demoPluginUI from '@/pages/demo/plugin-ui';` (the variable name is fixed to `${id}PluginUI`), inserted **before** the `// scaffold:imports` mark;
  - Array member: `demoPluginUI,` inserted **before** the `// scaffold:insert` tag (variable type/location is consistent with the `${id}PluginUI` convention for the assembled plugin).
- Does not exist → skip.

`PatchPluginUI` is idempotent: as long as `registry.tsx` already contains `'<spec>'` (import path string), non-repeated insertion will be returned.

:::caution Never delete the two anchor points.
The two annotations `// scaffold:imports` and `// scaffold:insert` in `src/plugins/registry.tsx` are string constants that `PatchPluginUI` is forced to look for. If you delete the files when manually reconstructing them, then using `dzb assemble` to install the plugin with `plugin-ui.tsx` will directly exit with an error. It is also recommended to write with these two marks when registering a manual plugin.
:::

## 6. Comparison of division of labor between manual development and assembly tools

| what you do | Develop directly in the host repository | Use `dzb assemble` to merge into the independent package/repository after development |
| --- | --- | --- |
| Where to put the page file | Directly write `src/pages/<pageRel>/...` | Put `frontend/pages/<pageRel>/...` in the package, and the assembly will be automatically copied to `src/pages/<pageRel>/...` |
| `page-map.tsx` | Handwrite a line of `named(...)` and ensure the single quote format, and add the key to `backendComponents` of `page-map.test.tsx` | Assembly press `frontend/page-map.json` (priority) or `manifest.Components` to automatically adjust `PatchPageMap` to insert |
| Entry `pages.<id>` | Handwrite into the host `zh.json` / `en.json` | Written under `frontend/locales/zh.json` and `en.json` in the package, `pages.<id>` is automatically merged into the host language file |
| `plugin-ui.tsx` | Manually register import and array items in `src/plugins/registry.tsx` | As long as it is placed under a certain `pageRel` directory root, the assembly will automatically adjust the `PatchPluginUI` registration |
