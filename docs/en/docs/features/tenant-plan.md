# Tenant and package operations

Platform Super Management completes the SaaS operation closed loop under "Platform Management": Maintenance package (Plan) → Create tenant (Tenant) and bind subscription package → Allocate domain name/subdomain name entrance → Simulate login to troubleshoot problems from the perspective of the tenant if necessary.

All pages and interfaces in this chapter belong to the `Platform: true` platform console and cannot be accessed by ordinary tenant administrators.

## 1. Package management

- **Menu**: Platform management → Package management (code: `platform_plans`, `route_path = /platform/plans`, component `/platform/plans/index`)
- **Core table**: `sys_plan`, `sys_plan_menu`, `sys_plan_entitlement`, `sys_plan_version`

### 1.1 Core capabilities of the package

| Ability | Implementation method |
| --- | --- |
| menu border | Use `sys_plan_menu` to check the menu/button nodes included in the package; the `platform` subtree is forcibly prohibited from joining the package |
| Quota rights | Configure resource quota through `sys_plan_entitlement`, the core usage keys are `quota.seats` (number of seats) and `storage_bytes` (number of storage space bytes) |
| Versions and Snapshots | The package modification will increment the version and leave a `sys_plan_version` snapshot record; the tenant subscription table `sys_tenant_subscription` records `plan_version_id` and `plan_snapshot` JSON snapshots |
| Start and stop | `is_default` / `enabled` control availability; the system startup seed comes with the `free` package (`id = 1, code = 'free'`, default `quota.seats = 100`) |

:::tip Why do you need to save money to subscribe? `plan_snapshot`
When a tenant activates or changes a subscription, a snapshot of the current package benefits will be stored in `sys_tenant_subscription.plan_snapshot`. In this way, when the platform subsequently adjusts the package template, it will not silently change the semantics of the purchased rights of existing tenants; when viewing historical package definitions, you can directly check `GET /api/platform/plans/:id/versions` (the `platform:plan:query` permission code is reused and no new button is added).
:::

### 1.2 Interface list

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Package list | GET | `/api/platform/plans` | `platform:plan:query` |
| Add new package | POST | `/api/platform/plans` | `platform:plan:create` |
| Modify package | PUT | `/api/platform/plans/:id` | `platform:plan:update` |
| Start-stop package | PUT | `/api/platform/plans/:id/enabled` | `platform:plan:status` |
| Package historical version | GET | `/api/platform/plans/:id/versions` | `platform:plan:query` (multiplexed) |

## 2. Tenant management

- **Menu**: Platform Management → Tenant Management (code: `platform_tenants`, `route_path = /platform/tenants`, component `/platform/tenants/index`)
- **Core table**: `sys_tenant`, `sys_tenant_subscription`, `sys_tenant_domain`, `sys_tenant_impersonation`

### 2.1 Creation and operation rules

Required fields for the new tenant request (`createPlatformTenantRequest`) include:

| Field | Description |
| --- | --- |
| `code` | Tenant business code |
| `name` | Tenant name |
| `planId` | Subscription package ID |
| `expiresAt` | Subscription expiry time |
| `adminEmail` | Initial administrator email (used to invite the initial administrator or bind the initial administrator account) |

Operation instructions:

- **Start and stop tenant**: `enabled` After shutdown, the tenant members cannot conduct normal business in the context of this tenant.
- **Subscription Change**: Changing the package or adjusting the expiration time will update `sys_tenant_subscription` and the snapshot, and the menu boundary will change accordingly.
- **Tenant basic information**: The name and remarks (`PUT /api/platform/tenants/:id`) can be changed after over-management; `code` and `slug` have independent endpoint protection, among which `slug` is used for subdomain name entry.
- **Initial administrator invitation**: Invite the initial administrator through email after creating the tenant. The email function relies on the configured default SMTP gateway.

### 2.2 Domain name and subdomain name (`slug`)

Tenants have three ways to be accessed (parsed by the `HostTenant` middleware at the frontend of the request):

1. Primary domain name + path/Select workspace after login (default method).
2. Platform-assigned `slug` subdomain: `PUT /api/platform/tenants/:id/slug` settings (controlled by `TenantHost` configuration).
3. Custom domain name: bound to `sys_tenant_domain`, supports list query, addition, ownership verification (`verify`), and removal.

The public interface `GET /api/auth/tenant-context` allows the login page that is not logged in to read the tenant context (tenant name, logo and other display information) corresponding to the current Host. If the tenant of the current session of the browser is inconsistent with the tenant resolved by the Host and the rules do not allow it, HTTP `409` + business code `40920` (`TenantHostMismatch`) will be returned, and the frontend will coordinate to switch tenants or prompt accordingly. See [Multi-tenant and SaaS architecture](/architecture/multi-tenant) for details.

### 2.3 Impersonation and instant revocation

When over-management requires troubleshooting from the perspective of a tenant administrator, call `POST /api/platform/tenants/:id/impersonate`:

- Issue a JWT Access Token with the claim `imp` (ImpersonationID), and record this simulated login in the database `sys_tenant_impersonation`.
- **Every request is checked back to see if `sys_tenant_impersonation` is still valid**: After the super-management call `POST /api/platform/impersonations/:id/revoke` is revoked, the simulation session **immediately expires** without waiting for the token to expire.
- The audit log records actions `impersonate` and `revoke_impersonation` for simulated login and revocation respectively.

### 2.4 Interface summary

| Operation | method | path | Permission code |
| --- | --- | --- | --- |
| Tenant list | GET | `/api/platform/tenants` | `platform:tenant:query` |
| Create tenant | POST | `/api/platform/tenants` | `platform:tenant:create` |
| Modify name/remarks | PUT | `/api/platform/tenants/:id` | `platform:tenant:info` |
| Start and stop tenants | PUT | `/api/platform/tenants/:id/enabled` | `platform:tenant:update` |
| Adjust subscription | PUT | `/api/platform/tenants/:id/subscription` | `platform:tenant:subscription` |
| Set slug | PUT | `/api/platform/tenants/:id/slug` | `platform:tenant:slug` |
| Domain name list | GET | `/api/platform/tenants/:id/domains` | `platform:tenant:domains` |
| Add domain name | POST | `/api/platform/tenants/:id/domains` | `platform:tenant:add-domain` |
| Verify domain name | POST | `/api/platform/tenants/:id/domains/:domainId/verify` | `platform:tenant:verify-domain` |
| Delete domain name | DELETE | `/api/platform/tenants/:id/domains/:domainId` | `platform:tenant:remove-domain` |
| Simulated login | POST | `/api/platform/tenants/:id/impersonate` | `platform:tenant:manage` |
| Revoke simulated login | POST | `/api/platform/impersonations/:id/revoke` | `platform:tenant:revoke-impersonation` |

## 3. Error codes related to packages/quotas

| HTTP | Business code | scene |
| --- | --- | --- |
| 403 | `40320` | `TenantForbidden`: The current session does not have access to the target tenant; the frontend will try to refresh the token/switch tenant |
| 409 | `40920` | `TenantHostMismatch`: Access to Host conflicts with session tenant |
| 409 | `40900` | `quota_exceeded`: The seat or storage quota is exhausted (note that it is the same as other general conflict code values ​​40900, and needs to be combined with the message to distinguish) |
