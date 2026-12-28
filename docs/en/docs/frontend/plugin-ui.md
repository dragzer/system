# Plugin front-end extension mechanism

The front-end code of the plugin is divided into two parts:

1. **Page-level components**: Normally placed under `src/pages/<plugin>/`, `src/router/page-map.tsx` is associated with the `Component` declared by the backend `Meta.Menus` (the same mechanism as the core page, see [Routing and menu driven](/frontend/routing-menu)).
2. **Shell level extension**: If the plugin not only provides independent pages, but also wants to inject things into the background public shell - such as the bell notification component on the right side of the top bar, the drop-down action of clicking the bell, the emergency notification marquee banner at the top of the list page, establishing a WebSocket persistent connection after logging in and closing it when logging out - these are all declared through the **`PluginUI`** contract of `src/plugins/registry.tsx`, and there is no need to change it. The core source code logic** of `HeaderWidgets.tsx` and `AdminLayout.tsx`.

## 1. Core design: The shell only recognizes the slot, not the specific plugin.

The comment at the top of `src/plugins/registry.tsx` explains the core idea of this mechanism:

> The core shell only renders these slots without any plugin-specific hardcoding:
> - `HeaderWidgets` → `headerWidgets` / `widgetActions`
> - `ListPagePanel` → `listBanners`
> - `AdminLayout` → `onSessionStart` / `onSessionStop`

When the plugin is not in the build tree (clean host), its import and registration items do not exist, and the shell naturally renders nothing; when the plugin has been compiled into the front-end but is disabled by the server, `registry.tsx` uses the enabled plugin list cached in `usePluginsStore` to filter out its contributions - the 404 Gate on the back-end is the final security boundary, and the filtering on the front-end is responsible for "not letting disabled functions be exposed."

## 2. Full field description of `PluginUI` interface

Defined in `src/plugins/registry.tsx`:

```ts
export interface PluginUI {
  id: string; // Must exactly match the backend Meta.ID (e.g. 'notice')

  /** Top bar widget component, registered by core WidgetKey (for example 'notification' bell bit) */
  headerWidgets?: Partial<Record<WidgetKey, ComponentType>>;

  /** When the widget position is placed in the user's drop-down menu, the corresponding click action callback */
  widgetActions?: Partial<Record<WidgetKey, () => void>>;

  /** A list of banner components rendered above the search panel on the list page (such as an emergency announcement ticker) */
  listBanners?: ComponentType[];

  /** Called once after the login session is established, used to start the plug-in's own WebSocket or polling */
  onSessionStart?: () => void;

  /** Called when logging out or the token is lost (session ends), used to disconnect and clean up the timer */
  onSessionStop?: () => void;

  /** Called when the interface language is switched, so that the copy cached by the plug-in can be re-localized in the new language. */
  onLocaleChange?: () => void;
}
```

### 2.1 `WidgetKey` and plugin exclusive pendants

- `WidgetKey` is defined in `src/types` and represents the top column pendant position/slot identification (for example, `'notification'`).
- There is a clear list in the code:
  ```ts
  const pluginOwnedWidgetKeys: WidgetKey[] = ['notification'];
  ```
  Meaning: **`notification` (Notification Bell) The implementation of this slot belongs entirely to the plugin, and the core does not implement it**. Therefore, the judgment logic of `widgetAvailable(key)` is:
  - If `key` is not in `pluginOwnedWidgetKeys` (the core’s own slot): return `true`;
  - If it is a plugin exclusive slot (such as `notification`): `true` will be returned only when `headerWidgetFor(key)` finds the registered component in the currently enabled plugins (that is, the `notice` plugin is both compiled in and enabled on the server, and the top notification bell will appear).

## 3. Activation filtering and life cycle coordination

### 3.1 `activePluginUI()` filtering rules

The registry array `pluginUI` statically contains all compiled plugin UI declarations:

```ts
export const pluginUI: PluginUI[] = [
  noticePluginUI,   // Imported from @/pages/system/notice/plugin-ui
  // scaffold:insert
];
```

Pay attention to the **`// scaffold:insert`** comment at the end of the array: it is the anchor point of the assembly tool (explained in detail in Section 5 below). This anchor point is also maintained when adding plugins manually.

`activePluginUI()` reads the plugin ID array currently enabled on the server from `usePluginsStore.getState().enabled` each time, and filters out the items of `plugin.id` in the enabled list (and eliminates possible empty items). `usePluginsStore`'s list is populated by `GET /api/auth/plugins` at login, and updated at:

- When logging in again/refreshing the session to pull the permission package;
- When the plugin synchronization mechanism `syncPluginAccess()` detects a change in the enablement list (such as routing a 404 trigger or manually triggering synchronization);
- When the front-end cross-tab `access-changed` broadcast triggers a refresh.

### 3.2 Shell consumption function (exported, no need to change)

| Export function | return value | consumed by whom |
| --- | --- | --- |
| `headerWidgetFor(key)` | The first plugin-enabled component registered for this key (or `null`) | `HeaderWidgets.tsx` render top bar widget |
| `widgetActionFor(key)` | Corresponding click action callback (or `null`) | Widget menu item in user avatar drop-down menu |
| `widgetAvailable(key)` | Is the slot available? | Control the display and concealment of slot or occupancy switches |
| `listBanners()` | Array of all banner components contributed by enabled plugins (flattened in order of declaration) | `ListPagePanel.tsx` is rendered above the search panel on the list page |

### 3.3 Session life cycle synchronization (`syncPluginSession` and three wrapper functions)

Long connections (such as WebSocket) cannot continue to run idle "after the plugin is deactivated", nor can multiple connections be repeatedly established. `registry.tsx` internally maintains a `runningSessions = new Set<string>()` plugin ID that records the started session:

- `syncPluginSession()` (idempotent reconciliation, can be called repeatedly):
  - Traverse `pluginUI`, if a plugin is in `activePluginUI()` and not yet in `runningSessions` → call its `onSessionStart?.()` and add the ID to `runningSessions`;
  - If a plugin was previously in `runningSessions` but is no longer in the active list → remove it from the collection and call `onSessionStop?.()`.
- `startPluginSession()`: `syncPluginSession()` is called directly internally (called after successful login or list synchronization is enabled).
- `stopPluginSession()`: Clear `runningSessions` and call `onSessionStop?.()` of **all** registered plugins (called when logging out or the token is completely lost to ensure that long connections are completely disconnected).
- `refreshPluginSession()`: Traverse the currently activated plugins and call `plugin.onLocaleChange?.()` (called when the interface language is switched).

The call entrance is located in `AdminLayout` and the authentication process, so **plugin authors only need to implement callbacks and do not need to monitor routing or login status themselves**.

## 4. Practical combat: writing a shell pendant for the plugin

Suppose your plugin is called `crm` (`id: "crm"`), and you want to add a small customer message icon to the top bar, and synchronize unread data every minute during login:

1. Create `src/pages/crm/plugin-ui.tsx` in the plugin-specific directory (the `PluginUI` object is exported by default):

```tsx
import type { PluginUI } from '@/plugins/registry'; // If the type is circularly dependent, you can declare the homomorphic interface locally and use it later. as const satisfies
import { CRMBadge } from './components/CRMBadge';

let timer: ReturnType<typeof setInterval> | undefined;

const crmPluginUI: PluginUI = {
  id: 'crm',
  headerWidgets: {
    // Note: If you register a non-plugin exclusive key, you need to confirm that there is no slot conflict with the same name in the core;
    // 'notification' The slot can only be provided by one plug-in (headerWidgetFor takes the first matching item)
    notification: CRMBadge,
  },
  onSessionStart: () => {
    // Executed when logging in or when the plug-in is dynamically enabled: establish connection/pull once immediately
    void window.dispatchEvent(new CustomEvent('crm:session-start'));
    if (timer) clearInterval(timer);
    timer = setInterval(() => {
      // Only poll when there is a token, and the timer remembers to be cleaned up in onSessionStop
    }, 60_000);
  },
  onSessionStop: () => {
    if (timer) clearInterval(timer);
    timer = undefined;
  },
  onLocaleChange: () => {
    // Clean the plug-in's own dictionary cache, re-pull prompt copy, etc.
  },
};

export default crmPluginUI;
```

2. Register it in the `pluginUI` array of `src/plugins/registry.tsx` (put it on the line before `// scaffold:insert`, or let the assembly tool automatically patch it).

:::caution The top column `'notification'` slot is "single slot first come first served"
As can be seen from the implementation of `headerWidgetFor(key)` (the first non-empty component of `for ... return`), the same `WidgetKey` of `headerWidgets` will not render multiple plugin components side by side, but will take the first match. Therefore, do not seize the occupied main slot of `notification` unless necessary; if your plugin wants to place a custom independent button, first check whether `WidgetKey` has other available slots or place it in `widgetActions`/page banner, or implement your own combination of top bar components. For the main notification bell, it is more reasonable to reuse the `POST /api/system/notifications/test` and `sys_notification` systems of the system `notice` plugin than to start from scratch.
:::

## 5. Automatic linkage with back-end plugin switches and packaging tools

### 5.1 Double-ended consistent state source

The plugin front-end does not need (and should not) judge by itself whether the server plugin is enabled or not to write a set of interfaces. Unified reading `usePluginsStore`:

- `activePluginUI()` by `registry.tsx` has filtered all slots and sessions for you;
- If you need to determine whether the plugin is enabled for the business page component you wrote yourself, you can use `const enabled = usePluginsStore((s) => s.enabled.includes('member'))`.

### 5.2 `dzb assemble` automatic patching

In the "independent plugin package" development mode (see [Independent packaging and delivery](/plugin/package)):

- The plugin repository contains `frontend/pages/` (page code) and optional plugin front-end entry;
- When executing `dzb assemble` to integrate the plugin into the host frontend, if the plugin provides the `plugin-ui` default export file, the assembly tool will automatically insert the import and `pluginUI` array members in `src/plugins/registry.tsx` (using the `// scaffold:imports` and `// scaffold:insert` anchor points in the file), and patch `page-map.tsx`, `zh.json` / `en.json` at the same time.
- This is why you should not delete the `// scaffold:imports` and `// scaffold:insert` anchor comments when manually modifying `registry.tsx` - after deletion, the automatic assembly and uninstallation cleaning will not be able to find the insertion position.

## 6. Testing recommendations

After modifying `registry.tsx` or the plugin session logic, run the existing unit test:

```bash
cd frontend/admin
pnpm exec vitest run src/plugins/registry.test.ts
```

This test covers the behavior of `headerWidgetFor` / `listBanners` / `syncPluginSession` when the plugin is enabled/disabled switching, as well as boundary conditions such as correctly triggering `onSessionStop` cleanup after deactivation.
