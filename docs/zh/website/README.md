# 知序 文档中心

[English](../../en/website/README.md) | **中文**

`dragzer/build/website/` 是**知序**官方文档站的 Docusaurus 3 外壳；中文正文位于 `dragzer/system/docs/zh/docs/`，英文正文位于 `dragzer/system/docs/en/docs/`，界面截图位于 `dragzer/system/images/en/`（英文）与 `images/cn/`（中文），各 edition 的 OpenAPI 规范位于 `build/website/openapi/`。构建时要求 `build/` 与 `system/` 两个仓库检出为同级目录（工作区与 CI 均采用该布局），由 `../../system/...` 相对路径读取正文与截图。

## 特点

- **原生编写**：66 篇中文正文直接维护在 `dragzer/system/docs/zh/docs/` 各栏目目录下（`docusaurus.config.ts` 通过 `path: '../../system/docs/zh/docs'` 读取），英文译文位于 `docs/en/docs/`，由 `scripts/sync-i18n-docs.mjs` 同步到 Docusaurus 的 `i18n/en/` 目录；不搬运、不同步仓库其它位置的 README 或零散说明。
- **中文优先**：默认语言为简体中文（`zh-Hans` / `zh-CN`），路由不带语言前缀（如 `/build/guide/introduction`）；英文版位于 `/build/en/` 前缀下，可通过右上角语言切换器访问。
- **独立分栏侧边栏**：顶部导航与 10 个独立侧边栏分别在 `docusaurus.config.ts` 与 `sidebars.ts` 中显式维护，每个栏目只显示自己的侧边栏。
- **本地全文搜索**：内置 `@easyops-cn/docusaurus-search-local`（支持中文分词、无需外部搜索服务），快捷键 `Ctrl/Cmd + K`。
- **定制门户首页**：`src/pages/index.tsx`（路由 `/`），正文页的 Markdown 链接 `/guide/...` 与静态资源 `/diagrams/...`、`/diagrams-en/...`、`/images/en/...`、`/images/cn/...` 路径均直接对应站点根路径。
- **静态资源与接口参考**：中英文界面截图分别来自 `system/images/cn/` 与 `system/images/en/`，构建前由 `scripts/sync-assets.mjs` 清洁拷贝到 `static/images/` 下同名目录（已 gitignore）；`openapi/{core,standard,full}.json` 同步到 `static/openapi/`（已 gitignore），供 [接口参考](/api/reference) 页面的 edition 切换与下载使用；矢量架构图由 `node scripts/generate-diagrams.mjs`（中文）与 `node scripts/generate-diagrams.mjs --lang=en`（英文）生成到 `static/diagrams/` 与 `static/diagrams-en/`。

## 本地运行

```bash
cd build/website   # 与 ../system 同级检出
pnpm install
pnpm dev           # 开发服务器 http://localhost:5270（仅中文 locale，支持热更新）
pnpm dev:en        # 英文单语言开发服务器 http://localhost:5271
pnpm build         # 构建到 build/，并执行死链与锚点检查（onBrokenLinks: 'throw'）
pnpm preview       # 预览构建产物 http://localhost:4178
pnpm build:i18n    # 同时构建中英文到 build-i18n/
pnpm preview:pages # 双语子路径预览 http://127.0.0.1:5270/build/
```

> Docusaurus 开发服务器一次只加载一个 locale，因此 `pnpm dev` 下 `/en/` 会 404；需要验证右上角语言切换时，请使用 `pnpm build` + `pnpm preview:pages`。

## GitHub Pages 部署

站点以 `dragzer/build` 的项目站形式部署在 `https://dragzer.github.io/build/`（`url: 'https://dragzer.github.io'`、`baseUrl: '/build/'`），仓库 Settings → Pages 的 Source 为 GitHub Actions。推送到 `main` 或手动触发 `.github/workflows/docs.yml` 时，`docs` job 同时检出 `build/` 与 `system/`，构建并上传 `build/website/build/`，`deploy-pages` job 发布；PR 仅构建不部署；可通过仓库变量 `vars.DRAGZ_SYSTEM_REPO` 覆盖 `docs` job 检出的宿主仓地址（默认 `dragzer/system`）。本地验证子路径产物：`pnpm build && pnpm preview:pages`，访问 `http://127.0.0.1:5270/build/`。

## 新增文档

1. 在对应栏目目录（`guide/`、`features/`、`architecture/`、`server/`、`admin/`、`plugin/`、`database/`、`api/`、`deploy/`、`faq/`）下新建 `.md` 文件（首行 `# 标题` 即页面标题）。
2. 在 `sidebars.ts` 对应栏目的 `items` 中补充 `doc('栏目/文件名', '显示标题')`；新栏目还需在 `docusaurus.config.ts` 的 `navbar.items` 中登记。
3. 运行 `pnpm build`，确认没有死链、锚点或 MDX 语法错误。
