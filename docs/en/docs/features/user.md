# User management

User management is oriented to the **platform-level global account** (`sys_user` table). `sys_user` itself **does not have a `tenant_id` column** - the same account can join multiple tenants through `sys_tenant_member`. Because of this, all user management interfaces carry `Platform: true` and can only be called by the platform super administrator (`is_super_admin`).

- **Menu**: Platform Management → User Management (code: `system_user`, `route_path = /platform/users`, component `/system/user/index`)
- **Backend source code**: `backend/internal/httpapi/user.go`, `routes.go`

:::tip Where is the personnel management within the tenant?
If you only want to manage "members in the current tenant" (add roles, transfer departments, move out of the tenant), please use the "Tenant Center → Tenant Users" page (`/settings/members`, interface prefix `/api/tenant/members`), see [Members and invitations](/features/member-invite). Do not grant global user management to common tenant roles.
:::

## 1. Core fields and rules

The main fields of `sys_user` are as follows (see [Permissions and tenant table structure](/database/tables-core) for complete fields):

| Field | Meaning and constraints |
| --- | --- |
| `username` | Globally unique login name |
| `password_hash` / `password_usable` | Password bcrypt hash and password available flag (social registration account may not have an available password initially), any interface will not return the hash |
| `nickname` / `avatar_file_id` | Nickname and avatar file ID (associated with `sys_file.id`) |
| `email` / `mobile` / `birthday` / `bio` | Contact information and personal information, a verification code is required to change the email/mobile phone number in the personal center |
| `gender` | `SMALLINT` numeric value, mapped with dictionary `user_sex` via front-end `GENDER_CODE_TO_NUMBER` (`unknown: 0`, `male: 1`, `female: 2`) |
| `is_super_admin` | Platform super management flag. Having it means you have full permissions and bypass permission code checking and RLS. |
| `enabled` | Account activation and deactivation; every time authentication is requested, the database will be checked and verified `enabled`. Disabling it will take effect immediately. |
| `must_change_password` | Flag for forced password change at next login; when it is `true`, all interfaces except the whitelist return `403 / 40302` |
| `token_version` | Token version number; after incrementing, all issued Access Tokens will become invalid immediately (JWT `tv` statement comparison) |
| `tenant_id` | **Does not exist in `sys_user`**, all tenants belong to `sys_tenant_member` |

## 2. Permissions and interface list

| Operation | method | path | Permission code | Description |
| --- | --- | --- | --- | --- |
| Query users by page | GET | `/api/system/users` | `system:user:query` | Supports viewing the global account list across tenants |
| User details | GET | `/api/system/users/:id` | `system:user:detail` | Return details and tenant information with roles such as administrators |
| Add new user | POST | `/api/system/users` | `system:user:create` | Create a global account |
| Modify user | PUT | `/api/system/users/:id` | `system:user:update` | Modify nickname, email, mobile phone and other information |
| Start and stop users | PUT | `/api/system/users/:id/enabled` | `system:user:status` | Request body `{ "enabled": true/false }`; if disabled, login and authentication cannot be performed |
| Delete user | DELETE | `/api/system/users/:id` | `system:user:delete` | **If the account still belongs to any tenant (membership exists), deletion will be refused**, and all tenants must be removed first |
| reset password | POST | `/api/system/users/:id/reset-password` | `system:user:reset-password` | The administrator resets the password, usually with the forced password change flag |
| Forced offline | POST | `/api/system/users/:id/logout` | `system:user:force-logout` | Revoke the user session and upgrade the token version to invalidate the Access Token |
| Unlink social accounts | DELETE | `/api/system/users/:id/social-bindings/:bindingId` | `system:user:social-unbind` | Delete the specified social binding record, the audit action is `unbind_oauth` |
| View tenants | GET | `/api/system/users/:id/tenants` | `system:user:tenants` | When you click the "Membership Number" column in the list, a pop-up window displays the tenants joined by the account. |

## 3. Common business rules

1. **Delete pre-verification**: `DeleteUser` will check whether the account still has unremoved membership in `sys_tenant_member`, and if so, refuse to delete it to avoid generating orphan member records.
2. **The difference between disabling and kicking offline**:
   - **Forced offline** (`logout`): End the current login session (Refresh Token becomes invalid, `token_version` increment makes Access Token invalid), and the account can still be logged in again.
   - **Disabled** (`enabled=false`): Not only is the current session invalid, subsequent logins and requests with valid JWT will be rejected (returning that the `40105` account is unavailable or the `40301` account is disabled).
3. **Social unbinding audit**: Super administrators use `system:user:social-unbind` when unbinding third-party identities in user details and write `unbind_oauth` in the audit directory; ordinary users unbind `DELETE /api/auth/identities/:id` in their personal center (see [Social login and binding](/features/social-login)).

## 4. Secondary development tips

- When adding user-related interfaces, whoever operates the `sys_user` global table should add `Platform: true` and set `MenuCode` (if you need to link to the user management page, it will be deduced from `system:user:*` to `system_user` by default).
- Do not directly add the `tenant_id` field to `sys_user`, otherwise it will destroy the "one account multi-tenant membership" model. Multi-tenant isolation should fall on `sys_tenant_member` or business tables.
