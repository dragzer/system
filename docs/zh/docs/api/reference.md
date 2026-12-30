---
title: 接口参考（OpenAPI）
---

import ApiReference from '@site/src/components/ApiReference';

# 接口参考（OpenAPI）

本页基于各 edition 装配后的路由表生成的 OpenAPI 3.0 规范渲染接口清单，默认显示 **full** edition（核心 `system` + `notice` + `member`），可切换到 **standard**（`system` + `notice`）或 **core**（仅核心 `system`）。规范原文可点击右上角下载。

- 核心仓库的路由零漂移检查：`cd server && go run ./cmd/gen-api`（只覆盖纯核心树，产物为 `server/api/openapi/openapi.json`）。
- 装配后的 edition 全量规范由 `dragzer/build` 的 `website/openapi/<edition>.json` 守护（更新流程见该仓库 `docs/golden-sop.md`），发布时随 release 产物一同上传。
- 本页读取 `dragzer/build/website/openapi/<edition>.json`，构建前由 `build/website/scripts/sync-assets.mjs` 拷贝到 `static/openapi/`。

各接口的分组业务说明见同栏目下的接口文档页（如 [认证与权限接口](/api/auth-rbac)、[业务插件接口](/api/plugins)）。

<ApiReference />

<ApiReference />
