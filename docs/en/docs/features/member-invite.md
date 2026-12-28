# Members and invitations

In dragz, "account" and "tenant member" are two concepts: `sys_user` is the globally unique login account, and `sys_tenant_member` is the relationship record of "an account joins a tenant" (carrying the member's role, department, position, and status in the tenant). Invitation (`sys_tenant_invite`) is one of the ways for new accounts or existing accounts to join the current tenant.

## 1. Tenant member management

- **Menu**: Tenant Center → Tenant User (code: `system_member`, `route_path = /settings/members`, component `/system/member/index`)
- **Interface prefix**: `/api/tenant/members` (note not `/api/system/users`)

| Operation | method | path | Permission code | Description |
| --- | --- | --- | --- | --- |
| Member list | GET | `/api/tenant/members` | `system:member:query` | Query current tenant members and support filtering by nickname/account and other conditions |
| Adjust members | PUT | `/api/tenant/members/:id` | `system:member:update` | Adjust role collections, departments, positions, activation status, etc. |
| Remove members | DELETE | `/api/tenant/members/:id` | `system:member:delete` | Terminate the account's membership relationship with this tenant (without deleting the global account) |
| Invite candidate inquiries | GET | `/api/tenant/invite-candidates` | `system:member:invite` | Find inviteable accounts that have not yet joined this tenant |

### business constraints

1. **Seat quota**: Member joining will consume the seat quota of the current package (`quota.seats`, the default free version is `100`). When the quota is exceeded, HTTP `409` and service code `40900` (`quota_exceeded`) are returned, see [Multi-tenant and SaaS architecture](/architecture/multi-tenant).
2. **Anti-authority assignment of roles**: When assigning roles to members, they are also subject to role authorization boundaries and package menu boundaries; the removal of the last administrator will be protectively intercepted.
3. **Remove ≠ Delete account**: Removing a member from a tenant only deletes or invalidates the `sys_tenant_member` relationship line. The `sys_user` global account still exists, and you can still log in through other tenants, or accept new invitations to rejoin.

## 2. The whole process of member invitation

### 2.1 Division of roles and menus

The "Initiate Invitation" permission button is hung under the "Tenant User" page (`system_member`); the "Invitation List and Cancellation" is hung under the independent page "Invitation Record" (code `system_invite`, `route_path = /operations/invites`, component `/system/invite/index`) under the operation and maintenance audit.

The purpose of this split is to enable only a certain administrator to have the "Invite New Members" and "View Members" permissions, without allowing him to check the invitation history audit records of all tenants.

| Operation | method | path | Permission code | Mount menu (`MenuCode`) |
| --- | --- | --- | --- | --- |
| Invitation record list | GET | `/api/tenant/invites` | `system:invite:query` | `system_invite` |
| Initiate invitation | POST | `/api/tenant/invites` | `system:member:invite:create` | `system_member` (audit action `invite`) |
| Revoke/delete invitation | DELETE | `/api/tenant/invites/:id` | `system:invite:delete` | `system_invite` (the audit module is still `system.member`) |

### 2.2 Invitation link and public landing page

The invitation does not require the recipient to have an account. The complete process is as follows:

1. The administrator clicks the invitation on the "Tenant User" page and fills in the target email address and other information. If an available default SMTP gateway is configured, the system sends an invitation email with template code `tenant_member_invite`; even if the email gateway is unavailable, you can directly copy the generated invitation link and send it to the other party (when the email is not configured, the relevant sending controls are disabled in front or the link method is used).
2. The system generates an invitation record containing random `token`, and the validity period is controlled by the configuration item **`security.inviteTtlHours`** (default `72` hours). Note that the configuration `tenant_overridable = FALSE` is a platform-level security parameter. Tenants cannot adjust the validity period by themselves in "Tenant Settings".
3. The invitee opens the front-end static public route **`/auth/invite/:token`**:
   - The page calls the public interface `GET /api/auth/invites/:token` to preview the invitation information (tenant name, inviter, validity period, etc.). The preview interface speed limit is `sensitiveRateLimit = 20 times/minute`.
   - **Already have an account**: After logging in, click Accept, the frontend calls the protected interface `POST /api/auth/invites/:token/accept` (speed limit 20/minute), and the back end writes the current login account into the membership relationship.
   - **No account**: Go directly to `POST /api/auth/invites/:token/register` (public interface, speed limit 20/minute) on the landing page, and complete "register global account + accept invitation to join tenant" in one step. This path bypasses the self-service registration switch because it comes with valid invitation credentials.
4. Reuse of an invitation after it has expired, been revoked or has been accepted will be rejected. Both `security.inviteTtlHours` and `mail.invite.baseUrl` are explicitly set to `tenant_overridable = FALSE` at startup and the existing tenant override values ​​are cleared to prevent tenants from bypassing the platform's unified security/email domain name policy.

## 3. Restrictions on self-service registration

The front-end has a static page `/auth/register`, and the back-end also has public routes `GET /api/auth/signup-status` and `POST /api/auth/register` (speed limit `5 times/minute`), but please note:

- `registerHandler` internally **hard-codes open registration** (the comment clearly states: the code needs to be changed to enable open registration when deployment requires open registration).
- Therefore, under the default code, visitors who visit `/auth/register` will see an unopened prompt and the submission will fail.
- To create a new tenant in platform super management, you should use the "Platform Management → Tenant Management" background to create it (see [Tenant and package operations](/features/tenant-plan)).

## 4. Related tables

| table | function |
| --- | --- |
| `sys_tenant_member` | Tenant-member relationship (roles are bound through association tables) |
| `sys_tenant_invite` | Invitation credentials (token, email, inviter, expiration time, status) |
| `sys_user_position` | Many-to-many relationship between members and positions |
