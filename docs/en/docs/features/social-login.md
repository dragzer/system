# Social login and binding

Provider declarations, install-time vendor selection and plugin migrations now live in the [`dragzer/social`](https://github.com/dragzer/social) plugin; the `system` host retains the OAuth2/OIDC login, binding/unbinding, audit, configuration page and `/api/system/auth-providers/catalog` capabilities.

Full feature, vendor list, login flow and security design: [Social login and binding (dragzer/social)](https://github.com/dragzer/social/blob/main/docs/en/docs/feature.md).

## Host and plugin boundary

- `dragzer/social`: declares 11 providers through `plugin.AuthProviderContributor`, in three account-type tiers: dual surface `both` for apple, github, gitlab, google, wechat; admin-only `admin` for dingtalk, feishu, wecom; member-only `member` for wechat_mini, wechat_mp, douyin. Install-time selections are stored in `sys_config` under `social.enabledProviders`.
- `dragzer/system`: `platform/oauth` security primitives and vendor defaults, `sys_social_provider` table, catalog API, configuration page and login/binding endpoints. `user_type` is `admin`, `member` or `both`: admin queries match `IN ('admin','both')`, member queries match `IN ('member','both')`; `sys_social_user` binding rows still record only the concrete surface.
- `dragzer/social` `server/migrations/001_init.sql`: adds `plugin_id`, its index and uniqueness guard to `sys_social_provider`, adopts legacy rows, and seeds `social.enabledProviders`; `002_dual_surface_providers.sql` moves existing dual-surface vendors' `user_type` from `admin` to `both`.
- Core migration `002_social_provider_dual_surface.sql`: widens `sys_social_provider_user_type_check` to allow `both` and recreates the `sys_social_user_check_provider_type` trigger to accept `p.user_type = 'both'`.
