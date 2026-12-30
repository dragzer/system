# Configuration center

The configuration of dragz is divided into four layers. Understanding the relationship between these four layers is important for operation and maintenance and secondary development:

1. **Process static configuration (YAML file)**: `server/etc/admin-api.yaml` and `jobs-runner.yaml` support environment variable overrides through `conf.UseEnv()`. Control launch-level parameters such as listening ports, database DSNs, JWT keys, Asynq time zones (see [Complete solution to configuration files](/guide/env-config)).
2. **Global parameter configuration (`sys_config`)**: The business parameters in the database are maintained by Super Management in "Configuration Management", and some keys are allowed to be overwritten by tenants.
3. **Tenant parameter override (`sys_tenant_config`)**: The tenant administrator sets the value of this tenant for the `tenant_overridable = true` key in "Tenant Settings". Delete the override to restore the global value.
4. **Integrated configuration entity table**: Email SMTP (`sys_mail_config`), storage (`sys_storage_config`), SMS (`sys_sms_config`), and social login (`sys_social_provider`) each have independent tables and dedicated CRUD interfaces, and do not use the common `sys_config` key value.

## 1. Page structure and menu mounting

The "Configuration Management" menu (`system_config`) is located under **Platform Management** (`route_path = /platform/config`, component `/system/config/index`). Inside the page, 7 tabs are switched through the URL query parameter `?tab=...`. Each tab corresponds to a hidden page menu node of `visible = FALSE`, which is used to mount the button permissions of the tab:

| tab page | `?tab=` value | Menu code (button parent node) | Corresponding permission prefix |
| --- | --- | --- | --- |
| Website configuration | `website` | `system_config_website` | `system:config:query` / `update` |
| Email configuration | `mail` | `system_config_mail` | `system:config:mail:*` |
| Email template | `mail-template` | `system_config_mail_template` | `system:mail-template:*` |
| Storage configuration | `storage` | `system_config_storage` | `system:config:storage:*` |
| SMS configuration | `sms` | `system_config_sms` | `system:config:sms:*` |
| SMS template | `sms-template` | `system_config_sms_template` | `system:sms-template:*` |
| social configuration | `social` | `system_config_oauth` | `system:config:auth-provider*` |

:::tip Why does the menu path contain `/platform/config?tab=website` but there is no conflict?
When the browser path contains query, the front-end `findMenu` and `componentFor` will first use the `split('?')[0]` normalized path to find the component, and then press the menu tree to select the state display; the interface permissions are determined by `Platform: true` and the permission code on the back-end routing, and the two are decoupled. See [Menu management](/features/menu) for details.
:::

## 2. General parameter configuration (`sys_config`)

### 2.1 Field meaning

| Field | Description |
| --- | --- |
| `config_group` | Grouping: `basic` (Basic), `security` (Security), `internal` (Internal Migration Marker), `notice`, `member`, etc. |
| `config_key` | unique configuration key |
| `value_type` | Value type: `string`/`number`/`boolean`/`json` |
| `config_value` | current global value |
| `default_value` | Default value (used when resetting or rolling back) |
| `is_secret` | Sensitive mark; the public reading interface (`listPublicConfigsHandler`) will automatically mask and desensitize to prevent the key from being leaked |
| `is_readonly` | Read-only tags; internal tags such as `migration.039.admin_without_department` cannot be modified through the normal configuration interface |
| `effect_mode` | Effective method, seed data is `immediate` (effective immediately) |
| `tenant_overridable` | **Whether tenants are allowed to override this key in "Tenant Settings"**, core switch |
| `owner_plugin` | Plugin ID (`TenantSettings` contributed by the plugin will mark this) |
| `plugin_meta` | JSONB, which stores metadata such as group titles, numerical upper and lower limits (`Min`/`Max`), and multi-language names synchronized by the plugin. |

### 2.2 Built-in configuration keys and tenant override whitelist

The core configuration keys for baseline seed writing are as follows:

| `config_key` | Group | Default value | `tenant_overridable` | function |
| --- | --- | --- | --- | --- |
| `system.dateTimeFormat` | basic | `YYYY-MM-DD HH:mm:ss` | ✅ Yes | Date time format |
| `system.companyName` | basic | `''` | ✅ Yes | Company name/Platform brand name |
| `system.companySiteLink` | basic | `''` | ✅ Yes | Company site link |
| `system.copyright` | basic | `''` | ✅ Yes | Copyright copy |
| `system.icp` | basic | `''` | ✅ Yes | ICP registration number |
| `system.icpLink` | basic | `''` | ✅ Yes | Registration jump link |
| `security.login.maxAttempts` | security | `5` | ❌ No | Login failure lockout threshold (Platform security policy) |
| `security.login.lockMinutes` | security | `30` | ❌ No | Lock duration (minutes) |
| `security.password.minLength` | security | `8` | ❌ No | Minimum password length |
| `security.captcha.type` | security | `0` | ❌ No | Verification code type: `0` close, `1` slider, `2` click, `3` rotate |
| `security.captcha.ttlMinutes` | security | `5` | ❌ No | Login captcha validity in minutes (range 1-60; hidden when verification is off) |
| `security.inviteTtlHours` | security | `72` | ❌ No (forced shutdown) | Invitation link validity period (hours) |

The plugin also contributes overridable keys via `Meta.TenantSettings` when enabled, for example:

- `notice.revokeWindowMinutes` (`notice` plugin declaration, default `5` minutes, range `0`–`525600`, `0` means unlimited cancellation time limit)
- `member.pointsPerYuan` and `member.growthPerYuan` (`member` plugin declaration, default `"1"`, `Min: 0`)

Starting the boot SQL will explicitly clear the tenant override permissions and existing override rows of `security.inviteTtlHours` and `mail.invite.baseUrl` - security and global email domain policies do not allow tenants to make private changes.

## 3. Interface list

### 3.1 Platform parameter interface (`Platform: true` required)

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Query parameter configuration | GET | `/api/system/configs` | `system:config:query` |
| Modify a single parameter | PUT | `/api/system/configs/:key` | `system:config:update` |

### 3.2 Interface that can be read after logging in (without permission code)

| interface | Purpose |
| --- | --- |
| `GET /api/system/configs/public` | The front-end UI configures the store to pull public parameters such as date format and copyright when it starts; the sensitive value (`is_secret`) is masked by the back-end store for all login page rendering. |
| `GET /api/system/upload-limit` | Read the upper limit of upload size (unit MiB) in the default storage configuration, and the upload pop-up window is used to prompt and do front-end pre-checking |

### 3.3 Tenant coverage interface (`Tenant Settings` page, path `/settings/tenant-config`)

The menu code is `system_tenant_config` and the component is `/system/tenant-config/index`. The page automatically displays all "`tenant_overridable = true` global keys + keys currently enabled for plugin contribution" grouped by `Group`.

| Operation | method | path | Permission code | Description |
| --- | --- | --- | --- | --- |
| Query can cover configuration | GET | `/api/system/tenant-configs` | `system:tenantConfig:query` | Returns global value, current tenant coverage value and valid value |
| Set override value | PUT | `/api/system/tenant-configs/:key` | `system:tenantConfig:update` | If the `tenant_overridable` of the key is false or the value exceeds Min/Max, it will be rejected. |
| Restore default (remove override) | DELETE | `/api/system/tenant-configs/:key` | `system:tenantConfig:reset` | Delete row `sys_tenant_config` and fall back to global `config_value` |

## 4. Synchronization and life cycle of plugin configuration

For keys declared by plugin `Meta.TenantSettings` (see `TenantSetting` structure):

- **Namespace**: `Key` must be prefixed with `<pluginID>.` (for example, `demo.maxInvoices`) to prevent key collisions with the core or other plugins. Existing keys in the core can also be claimed by the plugins to which they belong, retaining existing tenant coverage values.
- **Synchronization timing**: The startup process (`SyncTenantSettings`, only executed for **enabled** plugins), installation, and activation of plugins will all be synchronized.
- **Show and Hide**: When the plugin is enabled, it is displayed under the corresponding group of "Tenant Settings"; after the plugin is **disabled**, the group configuration is automatically hidden, but the existing `sys_tenant_config` override value in the database is retained and will be displayed again after re-enabling it.
- **Uninstall**: These `owner_plugin` configuration lines and tenant override records will be cleaned up when uninstalling the plugin.
- **Reading, writing and auditing**: Both reading and writing verify `ValueType` and `Min`/`Max` numerical boundaries (double verification of front and Backends).
