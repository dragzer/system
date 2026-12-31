# OAuth2 授权服务

**知序**以 OAuth2 授权服务器的形式向接入方开放单点登录（SSO）与受限资源访问：内置 `client_id = 'default'` 的客户端决定全站令牌有效期，外部客户端通过授权码模式换取与内部登录**同一套 JWT + `sys_refresh_token` 哈希账本**的令牌。客户端在「平台管理 → 配置管理 → 登录配置」中维护，属于平台专属配置，租户不可覆盖；在线令牌在「在线用户 → 令牌列表」中查看与撤销。

会话签发、严格轮换令牌族、`token_version` 失效与 WebSocket 踢下线等基础机制见 [认证与会话安全](/architecture/auth-session)；本页只描述 OAuth2 客户端、授权码与令牌授权层。

## 1. 职责边界

| 组件 | 角色 | 持久化 | 与既有能力的关系 |
| --- | --- | --- | --- |
| `sys_oauth2_client` | 本系统作为**授权服务器**，给接入方发令牌 | 独立配置表 | 内置 `default` 客户端接管 `/api/auth/login` 的 access / refresh 有效期 |
| `sys_oauth2_code` | 一次性授权码（5 分钟 TTL） | 独立短命表 | 与 `client_id`、`user_id`、`redirect_uri`、`scopes` 绑定 |
| `sys_refresh_token` | 统一刷新令牌账本 | 扩展 `client_id`、`scopes` 两列 | 保留令牌族、严格轮换与租户绑定，不新建第二套令牌表 |
| `sys_social_provider` | 本系统作为**客户端**对接第三方社交厂商 | 独立配置表 | 见 [社交登录与绑定](/features/social-login)，与 OAuth2 授权服务不共用表 |

:::warning 与社交配置的区别
`sys_oauth2_client` 描述「别人来登录本系统」（本系统发令牌），`sys_social_provider` 描述「本系统去登录别人」（微信、Google 等外部身份）。两者都使用 `ctx.Secrets.Encrypt` 加密密钥与 `platform/oauth` 的安全原语，但数据模型与生命周期完全独立。
:::

## 2. 客户端配置

### 2.1 `sys_oauth2_client`

```sql
CREATE TABLE public.sys_oauth2_client (
  id                             bigserial PRIMARY KEY,
  client_id                      varchar(64) NOT NULL UNIQUE,
  secret                         text NOT NULL,           -- ctx.Secrets.Encrypt 加密，编辑原文回显
  logo                           varchar(512) NOT NULL DEFAULT '',
  description                    varchar(512) NOT NULL DEFAULT '',
  status                         boolean NOT NULL DEFAULT true,
  user_type                      varchar(16) NOT NULL DEFAULT 'both'
                                 CHECK (user_type IN ('admin','member','both')),
  authorized_grant_types         text NOT NULL,           -- 逗号分隔
  redirect_uris                  text NOT NULL DEFAULT '',-- 逗号分隔，逐个精确匹配
  scopes                         text NOT NULL DEFAULT 'user_info',
  auto_approve_scopes            text NOT NULL DEFAULT '',
  authorities                    text NOT NULL DEFAULT '',-- 客户端凭证模式下的权限约束
  access_token_validity_seconds  integer NOT NULL DEFAULT 900,
  refresh_token_validity_seconds integer NOT NULL DEFAULT 604800,
  additional_information         jsonb NOT NULL DEFAULT '{}'::jsonb,
  builtin                        boolean NOT NULL DEFAULT false,
  created_at                     timestamptz NOT NULL DEFAULT now(),
  updated_at                     timestamptz NOT NULL DEFAULT now(),
  deleted_at                     timestamptz
);
```

- **内置 `default` 客户端**：`builtin = true`，`authorized_grant_types = 'authorization_code,refresh_token'`，`scopes = 'user_info'`，`access_token_validity_seconds` 默认 `900`（与现有 `AccessExpire` 一致），`refresh_token_validity_seconds` 默认 `604800`。内部登录、注册、社交登录、刷新与切换租户均通过 `issueInternalSession` / `issueOAuth2Pair` 走 OAuth2 签发通道，与授权码换票共用同一函数与 `sys_refresh_token` 账本；修改该客户端即可调整全站登录时效，YAML 中的 `AccessExpire` / `RefreshExpire` 仅作为首次种子与兜底值。
- **`builtin` 保护**：`default` 不可删除、不可停用、不可重复新建；存在未过期令牌的客户端不可删除。
- **`user_type`**：沿用 `admin` / `member` / `both` 口径，`admin` 客户端签发的令牌仅允许管理端使用，`member` 客户端对应会员端。
- **授权类型白名单**：允许 `authorization_code`、`refresh_token`、`client_credentials`；不接受 `password`（接入方不应接触明文密码）与 `implicit`（令牌暴露在重定向 URL 中）。
- **有效期边界**：access `60`–`86400` 秒，refresh `300`–`7776000` 秒，后端按 `configValueErrorKey` 的校验风格拒绝越界值。
- **密钥**：`secret` 加密存储，列表读取时 `decryptForEdit` 原文回显，与社交配置、存储配置口径一致。

### 2.2 授权码与账本扩展

```sql
CREATE TABLE public.sys_oauth2_code (
  code           varchar(128) PRIMARY KEY,   -- 高熵随机值，仅存 SHA-256 哈希
  client_id      varchar(64) NOT NULL REFERENCES sys_oauth2_client(client_id),
  user_id        bigint NOT NULL,
  user_type      varchar(16) NOT NULL,
  redirect_uri   text NOT NULL,              -- 换票时要求与授权时完全相等
  scopes         text NOT NULL,
  state          varchar(256) NOT NULL DEFAULT '',
  expires_at     timestamptz NOT NULL,       -- now() + 300s
  consumed_at    timestamptz,
  created_at     timestamptz NOT NULL DEFAULT now()
);
CREATE INDEX idx_oauth2_code_user ON public.sys_oauth2_code (user_id, expires_at);

ALTER TABLE public.sys_refresh_token
  ADD COLUMN client_id varchar(64) NOT NULL DEFAULT 'default',
  ADD COLUMN scopes    text NOT NULL DEFAULT '';
CREATE INDEX idx_refresh_token_client ON public.sys_refresh_token (client_id);
```

`sys_refresh_token.login_method` 已有（默认 `password`），内部登录写入 `password` / `signup` / `oauth:<provider>`，OAuth2 授权码与刷新写入 `oauth2:<grant_type>`；`tenant_id` 仍绑定会话所属租户。

## 3. 授权流程

### 3.1 授权码模式

1. 接入方把浏览器导向 `GET /api/oauth2/authorize?response_type=code&client_id=<id>&redirect_uri=<uri>&scope=user_info&state=<opaque>`。
   - 先校验客户端存在且启用、授权类型包含 `authorization_code`、`redirect_uri` 落在 `redirect_uris` 白名单内、`scope` 不超过客户端 `scopes`（客户端 `scopes` 留空表示不限制，未传 `scope` 时默认申请 `user_info`）；任何一项失败直接返回 400，不做重定向。
   - 校验通过后 302 至 SPA 授权确认页 `/oauth2/authorize?<原始参数>`；未登录的浏览器在该页跳转 `/auth/login?redirect=<授权页原始地址>`，登录后回到授权页。
   - 携带有效 Bearer 令牌且请求 scope 全部包含在 `auto_approve_scopes` 中的调用可直接 302 回 `redirect_uri?code=<code>&state=<state>`。
2. 确认页展示客户端标识、重定向目标与申请的 scope，用户提交「同意授权 / 拒绝」；`POST /api/oauth2/authorize` 复用 `auto_approve_scopes` 判定，同意后写入 `sys_oauth2_code`（TTL 300 秒、一次性消费）并返回 `{ "redirect": "..." }` 由前端跳转。
3. 接入方后端调用 `POST /api/oauth2/token`，`grant_type=authorization_code` 并携带 `code`、`redirect_uri` 与客户端身份（HTTP Basic 或表单 `client_id` / `client_secret`）。服务端校验客户端密钥、`redirect_uri` 与授权码记录**完全相等**、code 未消费未过期，标记 `consumed_at` 后签发 JWT + `sys_refresh_token`（写入 `client_id` 与 `scopes`）。
4. 接入方带 `Authorization: Bearer <access_token>` 调用 `GET /api/oauth2/user-info`，按访问令牌 `sid` 对应的 `sys_refresh_token.scopes` 校验 `user_info`（用户令牌不写 `scp` claim），返回当前用户基础资料。

### 3.2 刷新、撤销与内部登录统一

| 场景 | 行为 |
| --- | --- |
| 内部登录 `/api/auth/login` | 通过 `issueInternalSession` 走 OAuth2 签发通道，写 `client_id = 'default'`、`scopes = 'user_info'` 与对应 `login_method`，与 SSO 落在同一账本；注册、社交登录、刷新、切换租户同样复用该通道 |
| `/api/auth/refresh` | 只轮换 `default` 客户端的会话；绑定其他 OAuth2 客户端的 refresh 令牌必须经 `/api/oauth2/token` 的客户端认证刷新 |
| `grant_type=refresh_token` | 走现有严格轮换令牌族逻辑，沿用对应客户端的 `refresh_token_validity_seconds`；重放旧令牌撤销整条会话链 |
| `grant_type=client_credentials` | 机器间调用，校验客户端密钥后签发 `user_id = 0` 的受限令牌，仅允许 `authorities` 覆盖的开放接口 |
| `DELETE /api/oauth2/token` | 撤销当前 refresh 会话、递增 `sys_user.token_version` 并断开 WebSocket，立即失效 |

「在线用户 → 令牌列表」列出 `sys_refresh_token` 中 `revoked_at IS NULL AND expires_at > now()` 的会话（客户端、scopes、登录方式、设备、IP、过期时间）；批量撤销复用 `revokeSessionsBatchHandler` 与 WS `KickUser`，与在线会话管理是同一条撤销链路。

## 4. 配置管理与权限

- 页面入口：平台管理 → 配置管理 → 登录配置（`/platform/config?tab=login`），隐藏页面菜单节点 `system_config_login`（`visible = FALSE`，组件 `/system/config/index`）。
- 页面内容：页面标题为「登录配置」，仅保留 OAuth2 应用（客户端）管理一项平铺展示，与其他配置 tab 样式一致；密码/验证码策略归属「网站配置」，令牌查看与撤销合并至「在线用户 → 令牌列表」。
- 客户端管理接口要求 `Platform: true`；客户端配置跨租户共用，对应芋道 `@TenantIgnore` 的语义；会话与令牌撤销归属在线用户权限体系。

| 权限码 | 用途 |
| --- | --- |
| `system:config:login:oauth2-client:query` | 查询客户端列表 |
| `system:config:login:oauth2-client:create` | 新增客户端 |
| `system:config:login:oauth2-client:update` | 修改客户端 |
| `system:config:login:oauth2-client:status` | 启停客户端（`builtin` 拒绝） |
| `system:config:login:oauth2-client:delete` | 删除客户端（存在有效令牌时拒绝） |

## 5. 接口清单

### 5.1 平台管理端

| 操作 | 方法 | 路径 |
| --- | --- | --- |
| 客户端列表 | GET | `/api/system/oauth2-clients` |
| 新增客户端 | POST | `/api/system/oauth2-clients` |
| 修改客户端 | PUT | `/api/system/oauth2-clients/:id` |
| 启停客户端 | PUT | `/api/system/oauth2-clients/:id/enabled` |
| 删除客户端 | DELETE | `/api/system/oauth2-clients/:id` |

### 5.2 开放授权端

| 操作 | 方法 | 路径 | 说明 |
| --- | --- | --- | --- |
| 授权页 | GET | `/api/oauth2/authorize` | 校验参数后 302 至 SPA 确认页 `/oauth2/authorize`，支持 `auto_approve_scopes` 直发码 |
| 授权确认 | POST | `/api/oauth2/authorize` | Bearer Token 登录态，返回 `{ "redirect": "..." }`，复用 `execute` 审计动作 |
| 换取/刷新令牌 | POST | `/api/oauth2/token` | Public，限速 10/分钟，复用 `login` 审计动作 |
| 获取用户信息 | GET | `/api/oauth2/user-info` | Bearer Token，按 `sid` 对应会话的 `scope` 校验 `user_info` |
| 撤销令牌 | DELETE | `/api/oauth2/token` | Bearer Token，登出当前令牌，复用 `logout` 审计动作 |

开放授权端均为 Public 路由，审计字段仅作路由元数据；真正写入操作日志的是平台管理端与内部登录链路。

## 6. 安全约束

1. `redirect_uris` 白名单逐个**精确匹配**，禁止通配符与开放重定向；换票时的 `redirect_uri` 必须与授权码记录完全相等，多一个斜杠即拒绝。
2. 授权码一次性消费 + 300 秒 TTL，与 `client_id` / `user_id` / `redirect_uri` / `scopes` 强绑定，防止码被替换或重放。
3. `scope` 不得越权，`auto_approve_scopes` 必须是 `scopes` 的子集；`user_info` 之外的敏感 scope 需显式授权确认。
4. `client_credentials` 必须校验客户端密钥，令牌 `user_id = 0` 且受 `authorities` 约束，不得访问用户态接口。
5. `default` 客户端不可删除或停用；客户端变更后清缓存（若引入）并写审计变更前后快照。
6. 客户端配置为平台专属，`sys_refresh_token.tenant_id` 仍保持会话租户绑定，不受跨租户客户端配置影响。

:::tip 为什么不引入芋道的 OAuth2 令牌表
全站鉴权目前基于 JWT 验签 + `token_version` 实时校验，撤销通过 refresh 账本与会话踢下线完成。复用这套账本即可获得「改客户端即改全站时效」与「在线令牌列表即在线会话管理」的能力，无需把 `Authenticate` 中间件改为逐请求查 `oauth2_access_token` 表/Redis。
:::

## 7. 实现与验证要点

- 核心迁移 `003_oauth2_client.sql` 建 `sys_oauth2_client`、`sys_oauth2_code` 与 `default` 种子，并给 `sys_refresh_token` 增列；`001_init.sql` 基线 checksum 保持不变。
- `sys_menu` 与权限按钮种子需与 `routes.golden`、`menuperm_test.go` 的 buttons golden 同步；中英文文案补齐至 `admin/src/locales/{zh,en}.json` 与 `server/internal/pkg/i18n/locale/{zh,en}.json`。
- 关键验证项：内部登录与 OAuth2 令牌共用同一账本（`client_id = 'default'`、`scopes = 'user_info'`）、授权码换票与 `redirect_uri` 精确匹配、授权码一次性消费与过期、refresh 严格轮换、`/api/auth/refresh` 拒绝非 `default` 客户端令牌、`/api/oauth2/user-info` 按会话 `scopes` 校验、令牌撤销后 `token_version` 使旧 JWT 立即失效、`default` 客户端保护与密钥原文回显。

更多接口路径见 [接口文档：认证与权限](/api/auth-rbac)；会话与令牌轮换细节见 [认证与会话安全](/architecture/auth-session)；第三方社交登录见 [社交登录与绑定](/features/social-login)。
