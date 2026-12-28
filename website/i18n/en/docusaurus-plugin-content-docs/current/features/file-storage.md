# Files and Storage

The file module is responsible for file upload, metadata management, reference tracking and quota deduction within the tenant; the bottom layer supports two Providers: **local disk (`local`)** and **S3 compatible object storage (`s3`)** (`minio-go/v7` driver, so MinIO, Tencent Cloud COS, and AWS S3 can all be connected).

## 1. Storage configuration (platform over-management)

- **Page entrance**: Platform management → Configuration management → Storage configuration tab page (`/platform/config?tab=storage`, button permissions are hung under the hidden menu `system_config_storage`)
- **Data Sheet**: `sys_storage_config`
- **Configure entity interface**: all with `Platform: true`

### 1.1 Storage parameter description (`filestore.Config`)

| Field | Applicable type | Description |
| --- | --- | --- |
| `Type` | All | `"local"` or `"s3"`, other values return `unsupported storage type` |
| `BasePath` | `local` required | Local root directory; Provider will convert it to an absolute path and perform **directory traversal protection** (reject `..` keys that escape the root directory) |
| `Endpoint` | `s3` required | Object storage endpoint (such as `http://minio:9000` or COS domain name; scheme will be automatically removed internally and host will be used) |
| `Bucket` | `s3` required | Bucket name |
| `Region` | `s3` | Region |
| `AccessKey` / `SecretKey` | `s3` | Access credentials, sensitive field encryption/desensitization processing |
| `BasePath` (object prefix) | Universal | Prefix directory for object key |
| `UseHTTPS` | `s3` | Whether to use HTTPS connection (`Secure`) |
| `PathStyle` | `s3` | `true` forces the path style `endpoint/bucket/key` (**MinIO must be set to true**); `false` uses DNS/virtual host style (used by Tencent Cloud COS and AWS S3) |

### 1.2 Default configuration and start-stop constraints

- Storage configuration supports setting to **default** (`default`) and testing connectivity (`test`). Unlike the default of 0 for mail allowed, the system maintains the default storage availability constraints; the upload size limit (`GET /api/system/upload-limit` in MiB) is taken from the default storage configuration.
- The storage metadata in the file record distinguishes `storage_bytes` quota consumption; the tenant storage quota is recorded in the package benefit `sys_plan_entitlement`.

### 1.3 Storage interface list

| Operation | method | path | Permission code (both include `Platform: true`) |
| --- | --- | --- | --- |
| Storage configuration list | GET | `/api/system/storage-configs` | `system:config:storage` |
| Add storage configuration | POST | `/api/system/storage-configs` | `system:config:storage:create` |
| Modify storage configuration | PUT | `/api/system/storage-configs/:id` | `system:config:storage:update` |
| Start and stop storage configuration | PUT | `/api/system/storage-configs/:id/enabled` | `system:config:storage:status` |
| Set as default | PUT | `/api/system/storage-configs/:id/default` | `system:config:storage:default` |
| Delete configuration | DELETE | `/api/system/storage-configs/:id` | `system:config:storage:delete` |
| Connectivity test | POST | `/api/system/storage-configs/:id/test` | `system:config:storage:test` (audit action `execute`) |

Probe files with the `_storage-test/` prefix will be written during testing; the remaining test files are cleaned regularly by the scheduled task **`cleanup.storage_test_files`** (default `retentionHours` seed is 1 hour, code default is 24, maximum 168 hours), see [Complete solution to scheduled tasks](/backend/jobs).

## 2. File management and reference mechanism

- **Menu**: Tenant Center → File Management (code: `system_file`, `route_path = /settings/files`, component `/system/file/index`)
- **Data table**: `sys_file` (file metadata), `sys_file_reference` (association table of which business object the file is referenced by)

### 2.1 Business rules

1. **Upload method**: Support browser `multipart/form-data` direct upload (`POST /api/system/files/upload`) and submit remote URL to be pulled and uploaded by the server (`POST /api/system/files/upload-url`).
2. **Public content reading (`/content`)**: `GET /api/system/files/:id/content` is the `Public: true` route, used for scenes such as avatars, rich text illustrations, etc. that require direct rendering of URLs. **Note that it is public and sensitive files should not rely on this address for privacy protection**; for controlled downloads, please use `GET /api/system/files/:id/download` (requires `system:file:download` permission).
3. **Independent channel for avatar upload**: To modify the avatar in the personal center, go to `POST /api/auth/avatar` (just log in, no `system:file:upload` permission is required), so that ordinary members will not be blocked by the file upload button permissions when modifying the avatar.
4. **Reference counting and deletion security**: Business records (such as rich text cover, attachment binding) can add references through `POST /api/system/files/:id/references`, and remove references through `DELETE /api/system/file-references/:id`. Reference relationships protect files from accidental deletion when deleting files.
5. **Quota**: The upload will be verified and deducted from the tenant storage quota, and a quota error will be returned when the limit is exceeded; cleaning failed uploads (`cleanup.failed_uploads`) and orphan files (`cleanup.orphan_files`, executed according to the upper limit of `graceDays` 7 days, `recycleDays` 30 days and `maxFiles`) are processed by jobs-runner.

### 2.2 File interface list

| Operation | method | path | Permission requirements |
| --- | --- | --- | --- |
| File paging list | GET | `/api/system/files` | `system:file:query` |
| Document details | GET | `/api/system/files/:id` | `system:file:detail` |
| Form upload file | POST | `/api/system/files/upload` | `system:file:upload` |
| URL pull upload | POST | `/api/system/files/upload-url` | `system:file:upload-url` |
| Rename | PUT | `/api/system/files/:id/name` | `system:file:rename` (audit action `update`) |
| Download file | GET | `/api/system/files/:id/download` | `system:file:download` |
| Delete files | DELETE | `/api/system/files/:id` | `system:file:delete` |
| Add citation | POST | `/api/system/files/:id/references` | `system:file:reference` |
| Remove reference | DELETE | `/api/system/file-references/:id` | `system:file:delete-reference` |
| Public content access | GET | `/api/system/files/:id/content` | Public |

## 3. Clean up orphan files and recycle bin parameters

Configuration parameter structure of `cleanup.orphan_files` task:

- `maxFiles`: The maximum number of files processed at a time, the code limit is `5000`, and the seed default is `1000`.
- `graceDays`: The number of grace days after the file is placed on the market (default `7` days), to prevent files that have just been uploaded and have not been bound to business references from being misjudged as orphans.
- `recycleDays`: The number of days for recycling retention (default `30` days). After this period, physical cleaning will be performed.

These cleaners enter Asynq's `platform` queue and are consumed and executed by `jobs-runner`.
