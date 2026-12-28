# Email management

The email module is responsible for the platform SMTP sending account, the coverage, start and stop of built-in email templates, and the leaving of traces of sending results. It is linked with scenarios such as "email invitation", "replacement of email verification code", "retrieval of password" and other scenarios.

- **Configuration Portal**: Platform Management → Configuration Management → "Email Configuration" tab (`?tab=mail`) and "Email Template" tab (`?tab=mail-template`)
- **Email log page**: Operation and maintenance audit → Email log (code `system_mail_log`, `route_path = /operations/mail-logs`, component `/system/mail-log/index`)
- **Underlying packages**: `platform/mailer`, `backend/internal/mailtemplate`, `internal/httpapi/settings.go` and `mail_template.go`

## 1. SMTP account configuration (`sys_mail_config`)

The email configuration is a **materialized account table**, not just a few KVs:

| Features | Description |
| --- | --- |
| Multiple accounts coexist | Multiple SMTP accounts (different senders, service providers) can be configured. Fields include host, port, sending address, username, password (encrypted storage), whether TLS/SSL, etc. |
| only default + allow 0 default | There is at most one default configuration at the same time; **No default SMTP account is allowed** (explicitly canceling the default interface `DELETE /api/system/mail-configs/:id/default` will not promote other accounts and directly return to the 0 default state) |
| Enable and default independent | If the default account is deactivated or deleted, the email function will enter an unavailable state, and the front-end `mail-status` interface will detect and disable related operations. |
| Permissions All Platform | All `/api/system/mail-configs` management interfaces require super management identity |

### interface list

| Operation | method | path | Permission code (both include `Platform`) | Remarks |
| --- | --- | --- | --- | --- |
| SMTP list | GET | `/api/system/mail-configs` | `system:config:mail` | Hang under the `system_config_mail` menu |
| New SMTP | POST | `/api/system/mail-configs` | `system:config:mail:create` |  |
| Modify SMTP | PUT | `/api/system/mail-configs/:id` | `system:config:mail:update` |  |
| Start and stop SMTP | PUT | `/api/system/mail-configs/:id/enabled` | `system:config:mail:status` |  |
| Set as default | PUT | `/api/system/mail-configs/:id/default` | `system:config:mail:default` |  |
| cancel default | DELETE | `/api/system/mail-configs/:id/default` | `system:config:mail:default` | Allow 0 default, no automatic replacement |
| Remove SMTP | DELETE | `/api/system/mail-configs/:id` | `system:config:mail:delete` |  |

## 2. Built-in email templates and overlays

The email template adopts the **"code definition directory + database content coverage"** mode (`internal/mailtemplate`), rather than shoehorning the entire set of templates into `sys_mail_config`. In this way, the improvements brought to the default template by the version upgrade can be restored at any time through "reset", and at the same time, operators can customize the copy according to language and business style.

### 2.1 Four built-in template encodings

| Template encoding constants | Code value | trigger scene |
| --- | --- | --- |
| `CodeUserRegister` | `user_register_code` | Register verification code email |
| `CodePasswordReset` | `password_reset_code` | Password reset verification code email |
| `CodeEmailChange` | `email_change_code` | Personal center binding/verification email verification code email |
| `CodeTenantInvite` | `tenant_member_invite` | Tenant member invitation email |

Templates are stored and rendered according to language dimensions (`mailtemplate.NormalizeLang(lang)` normalized language tags), supporting template enable/disable switches, variable preview, test sending and resetting to code default content.

### 2.2 Template interface list (both include `Platform: true`, mounted on `system_config_mail_template`)

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Template list | GET | `/api/system/mail-templates` | `system:mail-template:query` |
| Read template content | GET | `/api/system/mail-templates/:code/content` | `system:mail-template:content` |
| Save template override | PUT | `/api/system/mail-templates/:code/content` | `system:mail-template:update` (audit module `system.mail_template`) |
| Enable/disable templates | PUT | `/api/system/mail-templates/:code/enabled` | `system:mail-template:status` |
| Restore code default | POST | `/api/system/mail-templates/:code/reset` | `system:mail-template:reset` (action `reset`) |
| Online preview rendering | POST | `/api/system/mail-templates/:code/preview` | `system:mail-template:preview` (action `execute`) |
| Send test email | POST | `/api/system/mail-templates/:code/test` | `system:mail-template:test` (independent current limiting `5 times/minute`) |

Special audit actions will be written for template modification, start and stop, reset, preview, and testing to facilitate tracking changes in marketing/system email copywriting.

## 3. Email logs and availability guards

### 3.1 Email sending log (`sys_mail_log`)

- Menu: "Operation and Maintenance Audit → Email Log" (`/operations/mail-logs`).
- Interface: `GET /api/system/mail-logs`, permission code `system:mail-log:query` (mounted on the `system_mail_log` page, visible in the tenant).
- The record content includes the recipient, source type (associated dictionary `mail_source`: `invite` invitation email / `verify` verification code email), template encoding and language (`TemplateCode` / `TemplateLang`), sending time and result status. Can be used to troubleshoot "why the invitation email was not received".

### 3.2 Availability pre-check (`GET /api/system/mail-status`)

This is a typical implementation of the front-end "disabled state specification":

- This interface can be accessed only after logging in (`system:config:mail` permission is not required), and returns whether there is currently an available SMTP account that is "enabled and set as default".
- The frontend calls in advance and disables buttons and displays guidance prompts (such as "Email service is not configured, please contact the administrator") in the following places:
  - "Change email address → Send verification code" button in the personal center;
  - Email invitation operation in "Member Management";
  - Email template test send button.
- The back-end corresponding Handler also has server-side guards (`mail_guard_test.go` coverage): even if the front-end is bypassed and a direct request is made, a clear error will still be returned when a default email gateway is not configured, and it will not panic or silently discard.

## 4. Secondary development: send a business email

If you need to send emails in your own module, don't `net/smtp.Dial` yourself, but reuse the platform's email capabilities:

1. Register new template definitions (Code, default multi-language title and body, variable placeholder descriptions) under the `internal/mailtemplate/registry.go` style - or encapsulate template definitions and `loadMailTemplate` logic in the same mode in a standalone plugin.
2. Use the client/sending interface provided by `platform/mailer` to pass in the currently parsed default SMTP configuration and the rendered body.
3. The caller should handle the "No default email account" error and map the error to a business-readable 4xx response (refer to the code-sending process for changing the mailbox in `contact.go`: `SentAt`, `TemplateCode`, `TemplateLang` writes to the log).
