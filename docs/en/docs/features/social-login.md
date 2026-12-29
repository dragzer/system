# Social login and binding

Provider declarations, install-time vendor selection and plugin migrations now live in the [`dragzer/social`](https://github.com/dragzer/social) plugin; the `system` host retains the OAuth2/OIDC login, binding/unbinding, audit, configuration page and `/api/system/auth-providers/catalog` capabilities.

Full feature, vendor list, login flow and security design: [Social login and binding (dragzer/social)](https://github.com/dragzer/social/blob/main/docs/en/docs/feature.md).

## Host and plugin boundary

- `dragzer/social`: declares 8 admin providers (apple, dingtalk, feishu, github, gitlab, google, wechat, wecom) and 3 member providers (wechat_mini, wechat_mp, douyin) through `plugin.AuthProviderContributor`; install-time selections are stored in `sys_config` under `social.enabledProviders`.
- `dragzer/system`: `platform/oauth` security primitives and vendor defaults, `sys_social_provider` table, catalog API, configuration page and login/binding endpoints.
- `dragzer/social` `server/migrations/001_init.sql`: adds `plugin_id`, its index and uniqueness guard to `sys_social_provider`, adopts legacy rows, and seeds `social.enabledProviders`.
