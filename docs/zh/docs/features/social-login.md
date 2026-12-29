# 社交登录与绑定

第三方登录厂商的声明、安装时厂商勾选与插件迁移已移至社交登录插件 [`dragzer/social`](https://github.com/dragzer/social)；宿主 `system` 保留 OAuth2/OIDC 登录、绑定/解绑、审计、配置页与 `/api/system/auth-providers/catalog` 等核心能力。

完整功能、厂商清单、登录流程与安全设计见插件文档：[社交登录与绑定（dragzer/social）](https://github.com/dragzer/social/blob/main/docs/zh/docs/feature.md)。

## 宿主与插件边界

- `dragzer/social`：`plugin.AuthProviderContributor` 声明的 8 个后台 provider（apple、dingtalk、feishu、github、gitlab、google、wechat、wecom）与 3 个会员端 provider（wechat_mini、wechat_mp、douyin）；安装时勾选写入 `sys_config` 的 `social.enabledProviders`。
- `dragzer/system`：`platform/oauth` 安全原语与厂商默认端点、`sys_social_provider` 表、catalog 接口、社交配置页与登录/绑定接口。
- `dragzer/social` 的 `server/migrations/001_init.sql`：为 `sys_social_provider` 补 `plugin_id` 列、索引与唯一约束并认领历史行，同时种子化 `social.enabledProviders`。
