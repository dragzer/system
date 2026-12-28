# Disabled state specifications and preferences

This article talks about two things: first, how the front-end disables the button in advance and explains the reason when "preconditions are not met" (instead of waiting for the user to click and then report an error); second, how the system's rich interface preferences (`preferences` store) are stored and effective.

## 1. Disabled-first design specifications

### 1.1 Principle: When the preconditions are not met, invalid requests are not allowed to be triggered.

The backend is fool-proofed at the infrastructure level (for example, 50300 `errors.mail_unconfigured` is returned when a default email gateway is not configured), but if the user only relies on clicking a button and popping up an error message, the user experience will be very poor. Therefore, the dragz front-end has designed a matching **availability pre-check interface + custom Hook + Tooltip explanation mode:

| Pre-check interface (just log in, no administrative rights required) | Return content | Affected interface operations |
| --- | --- | --- |
| `GET /api/system/mail-status` | Whether there is a default SMTP account enabled | Personal Center "Send Email Verification Code", Member Management "Email Invitation", Email Template "Test Sending" |
| `GET /api/system/sms-status` | Is there an enabled default SMS gateway? | Personal Center "Change mobile phone number / send SMS verification code" |
| `GET /api/system/upload-limit` | Maximum upload size (MiB) for default storage configuration | The upload pop-up window prompts the maximum file size and directly intercepts over-limit files on the frontend (saving unnecessary traffic for large file uploads) |
| `GET /api/auth/plugins` | Enabled plugin ID list | Exclusive widgets for plugins such as notification bells at the top: When the plugin is not enabled or not included in the build, it will not be rendered directly, instead of rendering it and clicking on it to report a 404 |

### 1.2 Ready-made hooks

It can be used directly under `src/hooks/`:

- **`useMailConfigured(enabled?: boolean, refreshKey?: number)`** (`useMailConfigured.ts`):
  Pull the mail gateway availability status and return whether the default mail is configured and available. The second parameter `refreshKey` can be used to re-fetch when dependencies change (for example, you just saved the email configuration on the configuration page and switch back).
- **`useSmsConfigured`** (`useSmsConfigured.ts`):
  In the same way, check the SMS gateway availability.
- **`useMailGuard`** (`useMailGuard.tsx`):
  Encapsulated email operation guard - Provides unified interception/prompt behavior when the email is not configured for reuse by buttons such as invitations and template tests.
- Supporting test files: `useMailConfigured.test.tsx`, `useSmsConfigured.test.tsx`, `useMailGuard.test.tsx` provide unit test examples for this type of behavior.

### 1.3 Correct interaction posture for disabling buttons

Follow project conventions when writing buttons that are "disabled when conditions are not met":

1. **Disabled but interpretable**: Button `disabled={disabledCondition}`, outer package AntD `Tooltip` (disabled elements are swallowed by mouse events in some browsers, if necessary, wrap a layer of `<span>`) to prompt specific reasons, such as:
   - `The default email service is not configured, please contact the platform administrator to enable the default account in "Configuration Management → Email Configuration"`
   - `Missing system:member:invite permission` (The button is usually hidden directly when there is no permission, and is disabled and explained when the service is unavailable)
2. **Distinguish between "no permissions" and "preconditions not met"**:
   - **No permission**: The button is not rendered (not displayed when `hasAccessByCodes` returns false), or 403 is clearly displayed in fixed routing scenarios.
   - **Preconditions are not met** (such as SMTP is not configured, built-in rows cannot be deleted, and synchronized hosting rows cannot be modified): The button **is displayed but disabled**, and the reason is given when the mouse is hovered. Typical examples are `ResourceCrudPage`'s `deleteDisabled(record)` and `deleteDisabledReason(record)` Props - specifically used to disable deletion of lines such as "Start synchronized creation of menus/roles" and pop up the reason Tooltip.
3. **List rows cannot be checked**: When the table is deleted in batches, the built-in protected rows use `disabledRowCheckboxProps` / `isDisabledRow` (`src/utils/` table auxiliary function) to disable the row selection box and use `listRowClassName` to give the gray style.

## 2. Preferences (`stores/preferences.ts`)

Preferences correspond to the preference panel opened by the gear in the upper right corner of the user interface, which controls layout, appearance, tab bar, animation, multi-language and other behaviors.

### 2.1 Storage and persistence

- Store definition: `usePreferencesStore` (`create<PreferencesStore>()(persist(...))`).
- localStorage key name: `storageKey('preferences')`, that is, `${namespace}-${version}-${MODE}-preferences` (default prefix `dragz-admin-1.0.0-development` or production).
- Persistent version `version: 2`.
- The standard way to subscribe to a value in a component:
  ```tsx
  const preferences = usePreferencesStore((state) => state.preferences);
  // For example
  const enableRefresh = preferences.app.enableRefreshToken;
  ```

### 2.2 Main preferences and default values (`defaultPreferences`)

The core defaults for `defaultPreferences` are listed below (see the `Preferences` interface for `src/types/index.ts` and `src/stores/preferences.ts` for complete fields):

| Group | Field | Default value | Description |
| --- | --- | --- | --- |
| `app` | `name` | `import.meta.env.VITE_APP_TITLE \ | \ | 'Zhixu management background' | system title |
| `app` | `layout` | `'sidebar-nav'` | Overall layout mode (sidebar navigation) |
| `app` | `authPageLayout` | `'panel-center'` | Login/authentication page layout |
| `app` | `defaultHomePath` | `'/analytics'` | Default home page after logging in |
| `app` | `locale` | `'zh-CN'` | Default language (corresponding to two sets of resources `zh-CN` / `en-US`) |
| `app` | `timezone` | `'Asia/Shanghai'` | Display time zone on frontend |
| `app` | `loginExpiredMode` | `'page'` | Login failure mode: `'page'` (clear the session and jump to login) or `'modal'` (retain the page status pop-up inline re-login box, see [request layer](/frontend/request-auth)) |
| `app` | `enableRefreshToken` | `true` | Whether to allow 401 automatic refresh retries |
| `app` | `enablePreferences` | `true` | Whether to allow the preference panel to be opened |
| `app` | `enableCheckUpdates` | `true` | Check for new front-end version updates (`CheckUpdates` component) |
| `app` | `dynamicTitle` | `true` | Browser `document.title` follows the current page title changes |
| `app` | `contentCompact` / `contentCompactWidth` | `'wide'` / `1200` | Content area width mode |
| `app` | `watermark` / `watermarkContent` | `false` / `''` | Global watermark switch and content |
| `app` | `colorGrayMode` / `colorWeakMode` | `false` | Gray mode / color weak mode auxiliary filter |
| `app` | `compact` / `contentPadding` | `false` / `0` | Compact mode and content padding |
| `breadcrumb` | `enable` etc. | `enable: true` | Breadcrumb display switch, icon display |
| `copyright` | `companyName` etc. | `companyName: 'Zhixu Management Backend'` | Copyright information at the bottom (backend configurations such as `system.companyName` can also be overridden and displayed) |
| `footer` | `enable` | `false` | The copyright bar at the bottom is closed by default |
| `header` | `height` / `mode` | `50` / `'fixed'` | Top rail height and fixing methods |
| `navigation` | `accordion` / `split` | `true` / `true` | Menu accordion expansion, split navigation mode |
| `sidebar` | `width` / `collapseWidth` | `220` / `60` | Sidebar expanded and collapsed width |
| `sidebar` | `collapsed` / `expandOnHover` | `false` / `true` | Default folded state and hover expansion when folded |
| `tabbar` | `enable` / `height` | `true` / `38` | Multi-tab page bar switch and height |
| `tabbar` | `keepAlive` / `draggable` | `true` / `true` | Tab component KeepAlive caching and drag-and-drop sorting |
| `tabbar` | `maxCount` | `0` | Maximum number of open tags (`0` means unlimited number) |
| `transition` | `enable` / `name` | `true` / `'fade-slide'` | Page switching transition animation |

:::tip How preferences relate to multi-tenant brand configurations
Interface preferences (such as themes, layouts, animations) are stored locally in the browser and are "personal client preferences"; while company name, copyright, registration number (`system.companyName`, `system.copyright`, `system.icp`, etc.) support both **platform global values ​​and tenant override values** (`tenant_overridable = true`, see [Configuration center](/features/config)) in the database. The frontend pulls the public brand parameters through `GET /api/system/configs/public` (`system-config` store), which can be read by logging in, to cover the display copy of the footer/login page, without the need to supervise permissions.
:::

## 3. Lock screen and other client status

In addition to `preferences`, there are several independent client small state warehouses under `stores/`:

- `lock-screen.ts`: Interface lock screen status (lock screen password/unlock status, pure front-end security assistance, not equivalent to server session failure).
- `tabs.ts`: Multi-tab opening list, activated tags, cache refresh key management (cooperated with `preferences.tabbar`).
- `system-config.ts`: Cache the public system configuration (`configs/public`) and provide it for footer and login page display.
- `locale.ts`: Current interface language (synchronized with i18n instance).

When clearing all local caches, `clearAdminStorage()` exported by `storage.ts` will be used first (accurately deleted according to the namespace prefix of the current environment to avoid accidentally damaging other applications deployed under the same domain name).
