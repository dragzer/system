# SMS management

The SMS module provides multi-gateway SMS channel configuration and SMS scenario template management, which can be used in scenarios such as mobile phone verification codes and changing mobile phone numbers.

- **Configuration Portal**: Platform Management → Configuration Management → "SMS Configuration" tab (`/platform/config?tab=sms`) and "SMS Template" tab (`?tab=sms-template`)
- **Data sheet**: `sys_sms_config`, `sys_sms_template` and template content coverage table
- **Underlying package**: `backend/internal/sms` (Provider adapter) and `backend/internal/smstemplate` (template directory)

## 1. SMS gateway configuration (`sys_sms_config`)

### 1.1 Three Provider Types

Code `settings.go` check `req.Provider` can only be one of the following three:

| Provider | Description | Unique required fields/configurations |
| --- | --- | --- |
| `aliyun` | Alibaba Cloud SMS | AccessKeyId, AccessKeySecret, SignName (signature), region, etc.; call Alibaba Cloud API through signature `sms/aliyun.go` |
| `tencent` | Tencent Cloud SMS | In addition to the regular key and signature, `AppID` (`SmsSdkAppId`) is **required** (`strings.TrimSpace(req.AppID) == ""` refuses to save), and the adapter reports `missing SmsSdkAppId (app_id)` when the AppID is missing. |
| `custom` | Custom HTTP gateway | Customize gateway request address, signature/authentication parameters, etc. |

### 1.2 Default and enabled rules

Consistent with the mail module:

- Supports multiple gateway configurations, with up to one default gateway (`is_default`, the database has a unique partial index `uk_sms_config_default`) at the same time.
- **Allow 0 Default**: Supports explicit de-default gateway (`DELETE /api/system/sms-configs/:id/default`), will not force promotion of an alternative.
- All configuration management interfaces carry `Platform: true`, password/SecretKey and other sensitive fields for encrypted storage.

### 1.3 Configure interface list

| Operation | method | path | Permission code (both include `Platform`) | Mount menu |
| --- | --- | --- | --- | --- |
| SMS gateway list | GET | `/api/system/sms-configs` | `system:config:sms` | `system_config_sms` |
| Add new gateway | POST | `/api/system/sms-configs` | `system:config:sms:create` | `system_config_sms` |
| Modify gateway | PUT | `/api/system/sms-configs/:id` | `system:config:sms:update` | `system_config_sms` |
| Start and stop gateway | PUT | `/api/system/sms-configs/:id/enabled` | `system:config:sms:status` | `system_config_sms` |
| Set as default | PUT | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | `system_config_sms` |
| cancel default | DELETE | `/api/system/sms-configs/:id/default` | `system:config:sms:default` | `system_config_sms` |
| Delete gateway | DELETE | `/api/system/sms-configs/:id` | `system:config:sms:delete` | `system_config_sms` |

## 2. SMS scenario template (code directory + database coverage)

The `smstemplate` package has built-in **4** business scenario template codes:

| constant name | Template Code | Purpose |
| --- | --- | --- |
| `CodeUserRegister` | `user_register_code` | Mobile phone number registration/login verification code |
| `CodePasswordReset` | `password_reset_code` | Password reset verification code |
| `CodeEmailChange` | `email_change_code` | Verification scenario verification code |
| `CodeMobileChange` | `mobile_change_code` | Special verification code for changing mobile phone number |

Templates have the same support as email templates: view definition lists, read current content by encoding, save overwritten content (automatically remove leading and trailing spaces, verify template encoding and variables), enable/disable, reset back to code defaults, preview and test sending.

Note: Alibaba/Tencent adapter will return error `no provider template id configured` when the template lacks the third-party template ID corresponding to the cloud vendor - that is, the Chinese copy edited on the platform will not automatically create a template in the Alibaba Cloud/Tencent Cloud backend. **You must first apply for a template in the cloud vendor console and fill in the template ID in the configuration/template content**.

### Template interface list (both include `Platform: true`, mounted on `system_config_sms_template`)

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Template list | GET | `/api/system/sms-templates` | `system:sms-template:query` |
| Read template content | GET | `/api/system/sms-templates/:code/content` | `system:sms-template:content` |
| Save coverage | PUT | `/api/system/sms-templates/:code/content` | `system:sms-template:update` (audit module `system.sms_template`) |
| enable/disable | PUT | `/api/system/sms-templates/:code/enabled` | `system:sms-template:status` |
| reset default | POST | `/api/system/sms-templates/:code/reset` | `system:sms-template:reset` |
| Preview | POST | `/api/system/sms-templates/:code/preview` | `system:sms-template:preview` |
| Test sending | POST | `/api/system/sms-templates/:code/test` | `system:sms-template:test` (independent current limiting `5 times/minute`) |

## 3. Interface with front-end disabled state linkage

- `GET /api/system/sms-status`: **Log in to access**, return whether there is an available default SMS gateway.
- The personal center "Change mobile phone number" will check `sms-status` when the page is loaded: when there is no default gateway, the mobile phone number modification and code sending buttons are directly disabled, giving the user a clear unconfigured prompt; the server Handler also performs mandatory verification (`sms_contact_test.go`, `contact_guard_test.go` coverage).

## 4. Common troubleshooting list

| phenomenon | Investigation direction |
| --- | --- |
| Send prompt that the default gateway cannot be found | Are there records of `enabled = true` and `is_default = true` in "SMS Configuration"? Adjust `GET /api/system/sms-status` verification |
| Tencent Cloud News `missing SmsSdkAppId` | The `AppID` field of Tencent Cloud Gateway is missing |
| Alibaba Cloud News `no provider template id configured` | The cloud template code corresponding to `aliyun` in the template content is empty. You need to apply for the template in the Alibaba Cloud SMS console and fill it in. |
| Template test button is disabled | Check whether there is an available default gateway, or check whether the current account has `system:sms-template:test` button permissions |
