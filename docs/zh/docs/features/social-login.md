# 社交登录与绑定

第三方登录厂商的声明、启用时厂商勾选与插件迁移已移至社交登录插件 [`dragzer/social`](https://github.com/dragzer/social)；宿主 `system` 保留 OAuth2/OIDC 登录、绑定/解绑、审计、配置页与 `/api/system/auth-providers/catalog` 等核心能力。

完整功能、厂商清单、登录流程与安全设计见插件文档：[社交登录与绑定（dragzer/social）](https://github.com/dragzer/social/blob/main/docs/zh/docs/feature.md)。

## 宿主与插件边界

- `dragzer/social`：`plugin.AuthProviderContributor` 声明的 11 个 provider，按适用账号分三档：双端 `both` 为 apple、github、gitlab、google、wechat；仅管理后台 `admin` 为 dingtalk、feishu、wecom；仅会员端 `member` 为 wechat_mini、wechat_mp、douyin；启用时勾选写入 `sys_config` 的 `social.enabledProviders`。
- `dragzer/system`：`platform/oauth` 安全原语与厂商默认端点、`sys_social_provider` 表、catalog 接口、社交配置页与登录/绑定接口。`user_type` 取 `admin`、`member` 或 `both`：管理端查询匹配 `IN ('admin','both')`，会员端匹配 `IN ('member','both')`；`sys_social_user` 绑定行仍只记录具体端。社交配置新增时按勾选的适用账号保存，后端只校验该值不超过所选厂商在目录中声明的能力（双端厂商可收窄为单端，编辑时锁定）。
- `dragzer/social` 的 `server/migrations/001_init.sql`：为 `sys_social_provider` 补 `plugin_id` 列、索引与唯一约束并认领历史行，同时种子化 `social.enabledProviders`；`002_dual_surface_providers.sql` 把存量双端厂商的 `user_type` 从 `admin` 更新为 `both`。
- 核心迁移 `002_social_provider_dual_surface.sql`：放宽 `sys_social_provider_user_type_check` 允许 `both`，并重建 `sys_social_user_check_provider_type` 触发器接受 `p.user_type = 'both'`。
