# Configuration and integration interface

This article organizes parameter configuration, dictionary, storage and file, email, SMS, and social provider configuration related interfaces. Except for dictionary value/public configuration/status query, most configuration management interfaces have **`Platform: true`** and **`MenuCode`** pointing to the hidden Tab submenu of the configuration page (such as `system_config_website`).

## 1. Parameter configuration

| method | path | Permission code/platform restriction | MenuCode | Description |
| --- | --- | --- | --- | --- |
| GET | `/api/system/configs` | `system:config:query` / Platform | `system_config_website` | Query the configuration grouping list by `?group=` (such as `website`, `auth`, etc.); sensitive value desensitization returns |
| PUT | `/api/system/configs/:key` | `system:config:update` / Platform | `system_config_website` | Update the configuration value of the specified key; write JSON before and after the `sys_config_log` record; pass empty/mask in the `is_secret` field to indicate that the original ciphertext will not be changed. |
| GET | `/api/system/configs/public` | **Just log in** | — | Obtain the available public configuration of the frontend (public items such as website name, theme display parameters, etc.) |
| GET | `/api/system/tenant-configs` | `system:tenantConfig:query` (no platform restrictions) | `system_tenant_config` | Query the configuration items covered by the current tenant |
| PUT | `/api/system/tenant-configs/:key` | `system:tenantConfig:update` | `system_tenant_config` | Write/update the current tenant's override value (only allowed for configurations of `tenant_overridable = true`) |
| DELETE | `/api/system/tenant-configs/:key` | `system:tenantConfig:reset` | `system_tenant_config` | Delete the coverage record of the current tenant and restore the platform default value |

:::note Pay attention to the case of the permission code
The middle section of `system:tenantConfig:query`, `system:tenantConfig:update`, and `system:tenantConfig:reset` is a camel **`tenantConfig`** (not `tenant-config`). When customizing role authorization, the source code string shall prevail.
:::

## 2. Dictionary management

Both dictionary type and dictionary item writing operations require `Platform: true`, and the writing interface additionally provides `AnyOf` compatible history `manage` permission code:

| method | path | Permission requirements (with AnyOf alternative) | platform | Description |
| --- | --- | --- | --- | --- |
| GET | `/api/system/dictionaries` | `system:dict:query` | Yes | Dictionary type list (supports `keyword`, `enabled` filtering) |
| POST | `/api/system/dictionaries` | `system:dict:create` or `system:dict:manage` | Yes | Create a new dictionary type |
| PUT | `/api/system/dictionaries/:id` | `system:dict:update` or `system:dict:manage` | Yes | Modify dictionary type (`name`, `displayType`, `enabled`, etc.) |
| DELETE | `/api/system/dictionaries/:id` | `system:dict:delete` or `system:dict:manage` | Yes | Delete the dictionary type (`is_system` built into the system or limited when the business is occupied) |
| GET | `/api/system/dictionaries/:id/items` | `system:dict:item:query` | Yes | Query a list of dictionary items of a specified type |
| POST | `/api/system/dictionaries/:id/items` | `system:dict:item:create` or `system:dict:manage` | Yes | New dictionary entries (`label`, `value`, `color`, `sort`, `isDefault`) |
| PUT | `/api/system/dictionary-items/:id` | `system:dict:item:update` or `system:dict:manage` | Yes | Modify the dictionary entry (note that the path does not contain `/dictionaries`) |
| DELETE | `/api/system/dictionary-items/:id` | `system:dict:item:delete` or `system:dict:manage` | Yes | Delete dictionary entry (same as above, path is `/api/system/dictionary-items/:id`) |
| GET | `/api/system/dictionary-values/:code` | **Just log in** | No | Get enabled dictionary items by dictionary type `code` (such as `user_sex`), business form drop-down common interface |

## 3. Storage configuration and files

### 3.1 Storage configuration (all `Platform: true`)

| method | path | Permission code | MenuCode |
| --- | --- | --- | --- |
| GET | `/api/system/storage-configs` | `system:config:storage` | `system_config_storage` |
| POST | `/api/system/storage-configs` | `system:config:storage:create` | `system_config_storage` |
| PUT | `/api/system/storage-configs/:id` | `system:config:storage:update` | `system_config_storage` |
| PUT | `/api/system/storage-configs/:id/enabled` | `system:config:storage:status` | `system_config_storage` |
| PUT | `/api/system/storage-configs/:id/default` | `system:config:storage:default` | `system_config_storage` |
| DELETE | `/api/system/storage-configs/:id` | `system:config:storage:delete` | `system_config_storage` |
| POST | `/api/system/storage-configs/:id/test` | `system:config:storage:test` | `system_config_storage` |

`POST .../:id/test` will write test objects in the bucket/directory to verify connectivity and permissions, corresponding to the background cleanup task `cleanup.storage_test_files`, which regularly cleans the `_storage-test/` prefix test files.

### 3.2 Documents and references

| method | path | Permissions/Guards | Permission code | Description |
| --- | --- | --- | --- | --- |
| GET | `/api/system/files` | Permissions within the tenant | `system:file:query` | File paging list (supports status such as recycle bin filtering; `inline` parameter affects response inline processing) |
| GET | `/api/system/files/:id` | Permissions within the tenant | `system:file:detail` | File metadata details |
| GET | `/api/system/files/:id/content` | **Public** | — | Read the contents of public files (`access_type` can be accessed directly when it is public; private files can be downloaded) |
| GET | `/api/system/files/:id/download` | Permissions within the tenant | `system:file:download` | Download files (verify tenant and access rights, record file flow or redirect) |
| POST | `/api/system/files/upload` | Permissions within the tenant | `system:file:upload` | multipart upload (form field includes file and optional `accessType`), subject to storage quota and extension whitelist |
| POST | `/api/system/files/upload-url` | Permissions within the tenant | `system:file:upload-url` | Obtain the pre-signed/direct upload address (object storage direct transfer scenario) |
| PUT | `/api/system/files/:id/name` | Permissions within the tenant | `system:file:rename` | Modify the displayed file name (do not change `object_key`) |
| DELETE | `/api/system/files/:id` | Permissions within the tenant | `system:file:delete` | Delete/move to recycle bin (check `sys_file_reference` business reference) |
| POST | `/api/system/files/:id/references` | Permissions within the tenant | `system:file:reference` | Register business references for documents (`businessType`, `businessId`, `fieldName`) |
| DELETE | `/api/system/file-references/:id` | Permissions within the tenant | `system:file:delete-reference` | Remove file reference records |
| GET | `/api/system/upload-limit` | **Just log in** | — | Query the currently effective maximum number of upload bytes and allowed extensions for pre-verification of the front-end upload component. |

## 4. Email configuration, templates and logs

### 4.1 Email channels (all `Platform: true`)

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/mail-configs` | `system:config:mail` | SMTP configuration list (`password_encrypted` does not return clear text) |
| POST | `/api/system/mail-configs` | `system:config:mail:create` | Added SMTP configuration |
| PUT | `/api/system/mail-configs/:id` | `system:config:mail:update` | Modify SMTP configuration |
| PUT | `/api/system/mail-configs/:id/enabled` | `system:config:mail:status` | enable/disable |
| PUT | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | Set as default sending channel |
| DELETE | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | Cancel the default sending configuration mark |
| DELETE | `/api/system/mail-configs/:id` | `system:config:mail:delete` | Delete configuration (limited when bound by default template/business) |

The `MenuCode` of the above email channel interfaces are all `system_config_mail`.

### 4.2 Email template (all `Platform: true`, MenuCode `system_config_mail_template`)

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/mail-templates` | `system:mail-template:query` | Template list |
| GET | `/api/system/mail-templates/:code/content` | `system:mail-template:content` | Get template content (supports `?lang=` specified language) |
| PUT | `/api/system/mail-templates/:code/content` | `system:mail-template:update` | Update specified language content (`subject`, `content`, `textContent`) |
| PUT | `/api/system/mail-templates/:code/enabled` | `system:mail-template:status` | Start and stop template |
| POST | `/api/system/mail-templates/:code/reset` | `system:mail-template:reset` | Restore built-in default template content |
| POST | `/api/system/mail-templates/:code/preview` | `system:mail-template:preview` | Render preview HTML/text with sample variables |
| POST | `/api/system/mail-templates/:code/test` | `system:mail-template:test` | Send a test email to the specified recipient; **Limit `RateLimit: 5`** |

### 4.3 Email log and availability status

| method | path | Permission requirements | Description |
| --- | --- | --- | --- |
| GET | `/api/system/mail-logs` | `system:mail-log:query` (`MenuCode: system_mail_log`) | Query email sending logs in pages (platform callers can query all tenants) |
| GET | `/api/system/mail-status` | **Just log in** | Check whether available email channels are currently configured (invitation and other pages will prompt you to configure SMTP first) |

## 5. SMS configuration and templates

### 5.1 SMS channel (all `Platform: true`, MenuCode `system_config_sms`)

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/sms-configs` | `system:config:sms` | SMS channel list (AK/SK encryption without return) |
| POST | `/api/system/sms-configs` | `system:config:sms:create` | Add SMS configuration |
| PUT | `/api/system/sms-configs/:id` | `system:config:sms:update` | Modify SMS configuration |
| PUT | `/api/system/sms-configs/:id/enabled` | `system:config:sms:status` | enable/disable |
| PUT | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | Set as default channel |
| DELETE | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | Cancel default channel |
| DELETE | `/api/system/sms-configs/:id` | `system:config:sms:delete` | Delete channel |

### 5.2 SMS template (all `Platform: true`, MenuCode `system_config_sms_template`)

| method | path | Permission code |
| --- | --- | --- |
| GET | `/api/system/sms-templates` | `system:sms-template:query` |
| GET | `/api/system/sms-templates/:code/content` | `system:sms-template:content` |
| PUT | `/api/system/sms-templates/:code/content` | `system:sms-template:update` |
| PUT | `/api/system/sms-templates/:code/enabled` | `system:sms-template:status` |
| POST | `/api/system/sms-templates/:code/reset` | `system:sms-template:reset` |
| POST | `/api/system/sms-templates/:code/preview` | `system:sms-template:preview` |
| POST | `/api/system/sms-templates/:code/test` | `system:sms-template:test` (current limiting `RateLimit: 5`) |

`GET /api/system/sms-status` is the **just log in** interface, which returns whether the SMS channel has been configured and available, and is used for pre-checking of SMS login or mobile phone verification code related interfaces.

## 6. Social login provider management

Management side `auth-providers` All `Platform: true`, `MenuCode` are unified into `system_config_oauth`:

| method | path | Permission code | Description |
| --- | --- | --- | --- |
| GET | `/api/system/auth-providers` | `system:config:auth-provider` | Social/OAuth provider list |
| POST | `/api/system/auth-providers` | `system:config:auth-provider:create` | New provider (`client_secret` encrypted storage) |
| PUT | `/api/system/auth-providers/:id` | `system:config:auth-provider:update` | Modify provider endpoints, `clientId`, `scopes`, `userType`, etc. |
| PUT | `/api/system/auth-providers/:id/enabled` | `system:config:auth-provider:status` | Enable/disable provider |
| DELETE | `/api/system/auth-providers/:id` | `system:config:auth-provider:delete` | Delete the provider (see the corresponding business rules for inventory binding processing) |
| POST | `/api/system/auth-providers/:id/test` | `system:config:auth-provider:update` | Detect endpoint connectivity/configuration validity (support `?check=` specified check steps; non-development mode rejects private network/HTTP insecurity detection) |

In addition, `GET /api/auth/social-providers` is the **login** interface (used in the personal center "My Social Binding" to display the list of providers that can be bound), while `GET /api/auth/providers` is the **public** interface (login page button list). For business and callback process details, see [Social login and binding](/features/social-login).
