# Infrastructure and plugin table structure

This article lists the dictionary, parameter configuration, file storage, email SMS, social login, announcement notification, log audit, scheduled tasks, plugin kernel and table structure of the `member` plugin.

## 1. Dictionary and parameter configuration

### `sys_dict_type` (12 columns) vs. `sys_dict_item` (15 columns)

| table | Field | Description |
| --- | --- | --- |
| `sys_dict_type` | `id`, `code VARCHAR(128)`, `name`, `display_type VARCHAR(32)`, `enabled`, `is_system`, `remark`, `created_at, created_by, updated_at, updated_by, deleted_at` | `code` is the business reference key (such as `user_sex`); `display_type` tells the frontend which control to use by default, such as `select`, `segmented`, etc. |
| `sys_dict_item` | `id`, `dict_type_id`, `label`, `value`, `color`, `css_class`, `sort`, `enabled`, `is_default`, `remark` + Audit soft delete column | The foreign key `fk_dict_item_type` points to the type; `value` in the same dictionary remains unique in the valid data (guide SQL will merge historical duplicate types and clean up duplicate values) |

Both dictionary types and dictionary items are **global tables** (no `tenant_id`). The frontend pulls dropdown items by type code via `GET /api/system/dictionary-values/:code`.

### `sys_config` (18 columns) vs. `sys_tenant_config` (7 columns)

`sys_config` field:

- `id`, `config_group VARCHAR(64)`, `config_key VARCHAR(128)`, `name`: grouping and key; `:key` interface parameters are actually transferred according to the "grouping.key" or storage key convention. When modified, the backend `config` Handler parses shall prevail.
- `value_type VARCHAR(32)`: Value type (string, number, Boolean, JSON, etc.), according to which the frontend renders the input box/switch.
- `config_value TEXT`/`default_value TEXT`: current value vs. default value.
- `is_secret BOOLEAN`: Sensitive configuration, the interface returns the desensitization value, and the updated time and space value/mask indicates that the original ciphertext will not be modified.
- `is_readonly BOOLEAN`: Read-only configuration (usually tied to system initialization or deployment).
- `tenant_overridable BOOLEAN`: Whether to allow tenant overrides in `sys_tenant_config`. The parameters declared `TenantSetting` in the plugin route will be opened according to this rule.
- `owner_plugin VARCHAR(32)` / `plugin_meta JSONB`: Configure attribution plugin and plugin custom metadata.
- `effect_mode VARCHAR(32)`: Validation method (effective immediately or requires restart/refresh to take effect).
- `remark` + four audit columns. No `deleted_at`, delete by DELETE or guide SQL cleanup.

`sys_tenant_config`: `id, tenant_id, config_group, config_key, config_value TEXT, updated_at, updated_by` enables RLS and carries tenant-level override values; `DELETE /api/system/tenant-configs/:key` deletes the override row to restore the platform default value.

`sys_config_log` (9 columns) records each configuration change: `id, tenant_id, config_type, config_key, operator_id, before_json JSONB, after_json JSONB, created_at, created_by`.

## 2. Storage and files

### `sys_storage_config` (22 columns)

`id`, `name`, `storage_type VARCHAR(32)`, `endpoint`, `bucket`, `region`, `access_key_encrypted TEXT`, `secret_key_encrypted TEXT`, `base_path`, QZ TK9QZ, `use_https`, `private_access`, `max_file_size BIGINT`, `allowed_extensions TEXT` (comma separated extension whitelist), `is_default`, `path_style BOOLEAN` (S3 path style vs virtual host style), `enabled` + four audit columns vs `deleted_at`.

### `sys_file` (22 columns)

| Field | Description |
| --- | --- |
| `id` / `tenant_id` | Primary keys and tenants (RLS enabled) |
| `storage_id` | Storage configuration ID to use when uploading |
| `original_name` / `object_key` / `extension` / `mime_type` | Original file name, storage object key, extension, MIME |
| `size` / `sha256 CHAR(64)` | Byte size and content summary |
| `access_type VARCHAR(16)` | Access level (public/private), public files are allowed to be read by `/api/system/files/:id/content` |
| `status VARCHAR(32)` | Lifecycle status (normal, recycle bin, etc.) |
| `quota_consumed BOOLEAN` | Whether it has been included in the tenant’s storage quota (to prevent repeated deductions) |
| `uploader_id` / `uploaded_at` | Uploader and upload time |
| `recycle_at` / `purge_after` / `purge_error` | Time to enter the recycle bin, time to allow complete cleaning and last cleaning error message |
| Audit column + `deleted_at` | soft delete |

### `sys_file_reference` (8 columns)

`id, tenant_id, file_id, business_type VARCHAR(64), business_id VARCHAR(128), field_name VARCHAR(64), created_by, created_at`. Write the reference line when the file is referenced by rich text, announcements or business forms; check the reference count before deleting the file (`fk_file_reference_file_tenant` compound foreign key ensures that the reference and the file have the same tenant) to avoid accidental deletion of pictures in the business.

## 3. Email and SMS

| table | Key columns and descriptions |
| --- | --- |
| `sys_mail_config` (16 columns) | `smtp_host, smtp_port INT, encryption VARCHAR(16)` (such as `ssl`/`tls`/`none`), `username, password_encrypted TEXT`, `sender_name, sender_email`, `is_default, enabled` + audit soft delete column |
| `sys_mail_template` (7 columns) | `id, code VARCHAR(100), category VARCHAR(32), enabled` + `created_at, updated_at, updated_by` |
| `sys_mail_template_content` (8 columns) | `id, template_id, lang VARCHAR(16), subject, content, text_content` + `updated_at, updated_by` (HTML and plain text double text) |
| `sys_mail_log` (14 columns) | `tenant_id, mail_config_id, mail_config_name, source VARCHAR(32), recipient, subject, content, status VARCHAR(16), error, sent_at, template_code, template_lang, created_at` (RLS enabled) |
| `sys_sms_config` (17 columns) | `provider VARCHAR(32), access_key_encrypted, secret_key_encrypted, sign_name, template_id, app_id, region, endpoint, is_default, enabled` + Audit soft deletion |
| `sys_sms_template` (8 columns) / `sys_sms_template_content` (6 columns) | The main template table contains `provider_template_id VARCHAR(128)` mapping cloud vendor template number; the content table stores `content` as `lang` |

When no available email/SMS channels are configured, the relevant sending interface returns HTTP 503 and business code `50300` (`errors.mail_unconfigured` / `errors.sms_unconfigured`).

## 4. Social login and binding

### `sys_social_provider` (20 columns)

`id, provider_type VARCHAR(32), name, remark, client_id, client_secret_encrypted, authorization_url, token_url, user_info_url, agent_id VARCHAR(64), callback_url, scopes VARCHAR(1000), enabled, sort, user_type VARCHAR(16)` + Audit soft deletion.

:::tip Historical changes to single enabled constraints
The repository user has not yet committed changes to merge `002_social_provider_one_enabled.sql` into `001_system_init.sql`. Since `001` has already recorded the SHA-256 checksum in `schema_migration` of the old library, **modifying `001` will cause the old library to report a checksum mismatch at startup**; at the same time, each `provider_type` can only have one enabled configuration constraint, which must be guaranteed by new number migration between the new library and the upgraded library. See [Database migration mechanism](/database/migration) for details.
:::

### `sys_social_user` (12 columns) vs. `sys_social_bind_log` (18 columns)

- `sys_social_user`: `id, user_id, provider_id, external_user_id, external_username, external_email, profile_json JSONB, bound_at, last_login_at, user_type, union_id, avatar_url`. It is a global binding (`user_id` points to global `sys_user`), there is no `tenant_id`.
- `sys_social_bind_log`: Records `event` (login/bind/unbind, etc.), provider snapshot (`provider_id/type/name`), `user_id/username`, `external_user_id`, `success`, `failure_reason`, IP territory and device, `user_type`.

## 5. Announcements, site messages and dashboards

- **`sys_notice` (20 columns)**: `title VARCHAR(255)`, `notice_type VARCHAR(32)` (`announcement` announcement / `notification` targeted notification), `priority`, `content TEXT` (rich text limit 1 MiB), `target_type` (`all`/`user`/`department`/`role`), `target_ids JSONB`, `status` (draft/scheduled for release/released/withdrawn), `is_pinned`, `publish_at` (scheduled release time), `notified_at` (WebSocket Broadcast completion time, to prevent repeated push), `published_by`, `revoked_at`, `revoked_by` + audit soft deletion column.
- **`sys_notice_read` (4 columns)**: `tenant_id, notice_id, user_id, read_at`, compound unique constraint to prevent repeated reading.
- **`sys_notification` (11 columns)**: `id, tenant_id, user_id, channel VARCHAR(32), title, content, biz_type, biz_id, read_at, created_at, created_by` (personal message center, filter unread/read by `user_id`).
- **`sys_page_view` (7 columns)**: `id, tenant_id, user_id, path, ip, user_agent, created_at`. When the front-end page is entered, `POST /api/analytics/page-view` (explicit `Audit: false`, no operation log is written) is called to write, and the workbench aggregates PV/UV.

## 6. Audit log and audit directory

### `sys_audit_catalog` (5 columns, composite primary key)

```sql
PRIMARY KEY (kind, code)
```

- `kind VARCHAR(8)`: Can only be `'module'` or `'action'` (CHECK constraint).
- `code VARCHAR(64)`: module encoding (such as `system.user`, `auth.session`) or action encoding (such as `create`, `update`, `login`).
- `label_zh` / `label_en`: Chinese and English display names (the drop-down filter items on the operation log page come from `GET /api/system/logs/operation/options`).
- `owner_plugin VARCHAR(16)`: declares its plugin ID, the core is the system attribute value.

When `sys_operation_log` is inserted, it will be verified that `module` and `action` exist in the directory, so before adding custom `AuditModule`/`AuditAction`, the directory must be registered through the plugin `Meta.AuditModules`/`Meta.AuditActions` or SQL migration.

### Three types of log tables

| table | key column |
| --- | --- |
| `sys_operation_log` (24 columns) | `tenant_id, user_id, username, module, action, permission, method, path, target_type, target_id, target_name, request_id, ip, user_agent, success, status_code, duration_ms, before_json JSONB, after_json JSONB, error_code, error_message, created_at, created_by` |
| `sys_login_log` (16 columns) | `tenant_id, user_id, username, login_method, success, failure_reason, ip, location, user_agent, device_type, os, browser, is_suspicious, created_at` |
| `sys_config_log` (9 columns) | See section 1 above |

`sys_login_log` and `sys_operation_log` both enable RLS, and viewing logs across tenants requires platform identity.

## 7. Scheduled tasks and plugin ledger

### `sys_scheduled_job` (15 columns) vs. `sys_scheduled_job_log` (11 columns)

`sys_scheduled_job`: `name`, `handler VARCHAR(128)` (must be in the `AllowedHandlers` 7-item whitelist of `internal/jobs/handlers.go`), `cron_expression` (five-stage Cron, supports `L` month-end expansion), `payload JSONB` (parameters passed to Handler, such as `retentionDays`), `timeout_seconds INT`, `max_retries INT`, `enabled`, `last_run_at`, `next_run_at` + audit soft delete column. **None `tenant_id`**: All built-in tasks are executed in the `platform` queue, cross-tenant platform scope. Task list CRUD interface requires `Platform: true` and `system:job:*` permissions.

`sys_scheduled_job_log`: `id, job_id, trigger_type VARCHAR(32)` (manual/scheduled), `started_at, finished_at, success, attempt, output TEXT, error_message TEXT, created_at, created_by`. Foreign key `fk_job_log_job` associates tasks.

### `sys_plugin` and `sys_plugin_migration`

| table | Column | Description |
| --- | --- | --- |
| `sys_plugin` | `plugin_id VARCHAR(16) PK, name, version, description, is_builtin, enabled, last_error TEXT, enabled_at, installed_at, created_at, updated_at` | Start and stop status when the plugin is running; `enabled` is the basis for whether to automatically start the plugin after restarting |
| `sys_plugin_migration` | `plugin_id, version, name, checksum VARCHAR(64), applied_at`, primary key `(plugin_id, version)` | Logging the plugin migration engine's committed version with a SHA-256 checksum |

### `schema_migration`

Core migration ledger: `version VARCHAR(128) PRIMARY KEY` (`.sql` removed from the file name), `checksum CHAR(64) NOT NULL` (file SHA-256 hexadecimal), `applied_at TIMESTAMPTZ NOT NULL DEFAULT NOW()`.

## 8. `member` plugin table (including RLS)

- **`member_user` (16 columns, global account)**: `id, nickname, avatar_file_id, mobile, email, gender SMALLINT, birthday DATE, enabled, registered_at, last_login_at, remark` + audit soft delete column (without `tenant_id`).
- **`member_level` (16 columns)**: `tenant_id, code VARCHAR(32), name, min_growth BIGINT, discount_rate NUMERIC(5,2), points_rate NUMERIC(5,2), benefits JSONB, is_default, enabled, remark` + audit soft delete column. Partially unique indexes guarantee that `(tenant_id, code)` is not duplicated, `(tenant_id, min_growth)` is not duplicated, and each tenant has at most one effective level of `is_default = TRUE`.
- **`member_tenant_member` (16 columns)**: `tenant_id` and `member_user_id` jointly identify members under a certain tenant, `level_id`, `growth BIGINT`, `points BIGINT`, `source`, `source_channel`, `enabled`, `joined_at`, `last_active_at`, `remark` + Audit soft delete column. Note that when sqlc generates a Go structure, columns such as `points`/`growth` are overridden to `int64` at the column level (see [Data access layer and sqlc](/backend/store-sqlc)).
- **`member_ledger` (13 columns)**: `id, tenant_id, member_user_id, biz_type VARCHAR(24), biz_no VARCHAR(64), points_delta, growth_delta, points_after, growth_after, level_id_after, remark, operator_id, created_at` (no `updated_at`/`deleted_at`, the running water will only increase but not change).
