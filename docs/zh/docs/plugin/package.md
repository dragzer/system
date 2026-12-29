# 独立打包与交付

**知序**支持把插件作为**独立交付物**（任意 Git 站点的独立仓库或 zip 文件）分发给其它项目。接收方在装配后的 staging 根目录执行一条 `dzb assemble` 命令，就能把插件源码合入工程并自动打补丁，最后编译成一个标准的 **知序**二进制。

这套机制由 `dragzer/build` 仓库的 `internal/pluginpkg` 包实现（契约常量在 `schemas/engine.json` / `schemas/plugin-manifest.schema.json`，与核心仓库 `server/contracts/` 保持同步），命令行入口为 `dzb pack` 和 `dzb assemble`。

## 1. 版本与宿主兼容性契约

### 1.1 引擎版本（核心 `server/contracts/engine.json` / build `schemas/engine.json`）

- **`EngineVersion = "1.0.0"`**：当前宿主插件引擎版本（打包/组装/manifest `engineRange` 都拿它和宿主比对）。注释规定：当破坏 `Plugin` / `Meta` / `Route` / `app.Context` / `eventbus` 契约时，应提升主版本号（major）。
- **`DefaultEngineRange = ">=1.0.0 <2.0.0"`**：新 manifest 默认的兼容引擎范围，接受任何 `1.x` 宿主。

### 1.2 `manifest.json` 全字段参考

| 字段 | JSON 类型 | 必填 | 校验规则（`Manifest.Validate()`） |
| --- | --- | --- | --- |
| `id` | string | **是** | 满足 `^[a-z][a-z0-9]{2,15}$`；且 `dzb pack` 校验它与命令行 `-id` 完全一致 |
| `name` | string | **是** | 中文显示名称，去空格后非空（插件中心中文界面与 `Meta.Name` 兜底） |
| `nameEn` | string | **是** | 英文显示名称，去空格后非空；`dzb assemble` 写入宿主 `plugin.<id>.name` |
| `version` | string | **是** | 合法 **semver** 版本（`validateSemver`），如 `"0.1.0"`、`"1.2.0"` |
| `description` | string | **是** | 中文说明，去空格后非空 |
| `descriptionEn` | string | **是** | 英文说明，去空格后非空；`dzb assemble` 写入宿主 `plugin.<id>.desc` |
| `dependsOn` | `[]string` | 否 | 依赖插件 ID 列表，每个元素都必须是合法插件 ID（正则同上） |
| `dependsOnRepos` | `map[string]string` | 否 | 键是依赖插件 ID，**必须同时出现在 `dependsOn` 列表中**；值是任意 Git 站点的仓库地址（GitHub `owner/repo` 简写、`host/owner/repo` 或完整 HTTPS/SSH URL，可带 `@ref` 与 `#subdir` 指定引用与子目录，如 `"https://gitlab.com/acme/plugins/notice#plugins/notice"`）。供 `-with-deps` 自动拉依赖用 |
| `goRequires` | `[]string` | 否 | 第三方 Go 依赖，每条格式 `"module@version"`（如 `"github.com/google/uuid@v1.6.0"`）：模块路径匹配 `^[A-Za-z0-9][A-Za-z0-9._~/-]*$`，版本必须合法 semver；列表内模块不可重复声明 |
| `npmDependencies` | `map[string]string` | 否 | 前端 npm 包依赖，键为合法 npm 包名（支持 `@scope/pkg`），值为非空合法版本范围（不能换行、不能 `-` 开头） |
| `engineRange` | string | 是（可留空字符串） | 空格分隔的版本约束表达式，如 `">=1.0.0 <2.0.0"`；空字符串按默认范围处理。**当前宿主 `EngineVersion` 必须满足该范围，否则 `Validate` 直接拒绝** |
| `components` | `[]string` | **是（至少 1 个）** | 管理后台页面组件路径列表：每个元素必须以 `/` 开头且**不能包含 `..`**（例如 `["/demo/index"]`） |
| `builtin` | bool | 否（默认 false） | **`true` 直接报错**（`builtin plugins are not delivered as packages`）——内置核心插件不允许作为独立包分发 |

:::tip 插件名称与说明的中英文
`name` / `description` 为中文，`nameEn` / `descriptionEn` 为英文，四项均为必填。`dzb validate` 会拒绝缺失任一字段的 manifest；`dzb assemble` 装配时会把它们写入宿主 `server/internal/pkg/i18n/locale/{zh,en}.json` 的 `plugin.<id>.name` 与 `plugin.<id>.desc`，插件中心列表与安装弹窗按请求语言显示。`dzb new-plugin` 支持 `-name` / `-name-en` / `-description` / `-description-en`，未传英文时按 id 自动生成。
:::

### 1.3 交付包目录结构

顶层目录名为固定格式（`manifest.PackageDirName()`）：**`plugin-<id>-v<version>`**，例如 `plugin-demo-v0.1.0/`。

```text
plugin-demo-v0.1.0/
├── manifest.json                 # 包元数据（必填）
├── server/                      # 后端插件源码（必填目录）：对应宿主 server/plugins/<id>/ 内容
│   ├── plugin.go
│   ├── handlers.go
│   └── migrations/001_init.sql
└── admin/
    ├── pages/                    # 前端页面目录集合（按 manifest.Components 推导子路径）
    │   └── demo/                 # 对应 component /demo/index（去掉末尾 /index）
    │       ├── index.tsx
    │       └── plugin-ui.tsx     # 可选：壳层扩展入口（默认导出 PluginUI）
    ├── locales/                  # 可选：词条片段
    │   ├── en.json               # 仅含 { "pages": { "demo": { ... } } }
    │   └── zh.json
    └── page-map.json             # 可选：打包时自动生成的映射记录 [{ "component": "...", "module": "...", "export": "..." }]
```

:::danger 包内严禁出现的文件（`validatePackageTree` 硬拦截）
以下文件如果出现在交付包解压后的任意位置，`dzb assemble` 会直接报错拒绝安装（`... is not allowed in a plugin package`）：

- `go.mod`、`go.sum`、`go.work`、`go.work.sum`（防止把插件变成独立 Go module——依赖必须声明在 `manifest.json` 的 `goRequires` 中，由宿主统一控制 `go.mod`）
- `package.json`、`package-lock.json`、`pnpm-lock.yaml`、`yarn.lock`（同理，npm 依赖必须声明在 `npmDependencies`，由宿主控制 `package.json`）

如果你给插件写 README 说明文档是可以的，但不要放 `package.json` 或本地调试残留的 lock 文件进包！
:::

## 2. 使用 `dzb pack` 打包

命令：`dzb pack -plugin-dir <插件仓库目录>`。它把**独立的插件仓库**打包成交付 zip（或输出一份仓库布局副本）；`-from-host` 是兼容旧流程的选项，用于从已经合入宿主的 staging 树中抽取插件。

```bash
# 方式一：从独立插件仓库输出 zip（默认文件名 ./plugin-<id>-v<ver>.zip）
dzb pack -plugin-dir ./demo -o dist/plugin-demo-v0.1.0.zip

# 方式二：输出未压缩的「Git 仓库目录布局」（manifest.json 在根目录）
dzb pack -plugin-dir ./demo -dir dist/repo-demo

# 兼容旧流程：从宿主/staging 树里已组装的插件打包
dzb pack -from-host -workspace ../staging -id demo -o dist/plugin-demo-v0.1.0.zip
```

| 参数 | 说明 |
| --- | --- |
| `-plugin-dir` | 独立插件仓库目录（主用法；根目录含 `manifest.json`） |
| `-from-host` / `-workspace` / `-id` | 兼容旧流程：从宿主/staging 树中抽取（`-id` 必填） |
| `-o` | 输出 zip 文件路径；为空默认写到当前工作目录 `./plugin-<id>-v<ver>.zip` |
| `-dir` | 输出解包后的仓库布局目录；**与 `-o` 互斥** |

### 打包过程做了什么

1. 读取 `-plugin-dir` 根目录的 `manifest.json` 并校验（引擎版本、ID 正则、组件列表等），强制与 `-id`（若传入）一致。
2. 把 `server/`、`admin/pages/`、`admin/locales/`、`admin/page-map.json` 等文件按固定布局写入包内（拒绝夹带 `go.mod`/`package.json` 等）。
3. `-from-host` 时从宿主 `zh.json`/`en.json` 提取 `pages.<id>` 块，并扫描宿主 `page-map.tsx` 生成 `admin/page-map.json`。
4. 输出 zip 或目录，并在终端提示接收方如何安装。

## 3. 使用 `dzb assemble` 安装插件包

命令：`dzb assemble -workspace <staging 根目录> ...`（`-workspace` 应指向已由 `dzb staging` 创建的 staging 树；传 `-system` 时会在 workspace 不存在时先导出 staging）。

### 3.1 参数全解

| 参数 | 说明 |
| --- | --- |
| `-workspace` | 装配目标（staging/宿主根目录，含 `server/`）；默认向上查找当前所在的 system checkout |
| `-system` / `-system-ref` | 直接指定 system checkout（及可选 git ref）在 `-workspace` 不存在时先创建 staging |
| `-dir` | 本地插件仓库目录（与 `-zip`/`-repo` 三选一） |
| `-zip` | 本地交付 zip 路径（与 `-dir`/`-repo` **互斥**，必须三选一） |
| `-repo` | 任意 Git 站点的仓库地址（完整 HTTPS/SSH URL、`host/owner/repo` 或 GitHub `owner/repo` 简写，可带 `@ref`），要求仓库根目录或 `-subdir` 指定子目录下包含标准包布局（`manifest.json` + `server/` + `admin/`） |
| `-ref` | 仅配合 `-repo`：分支、tag 或 commit hash（默认拉取仓库默认分支的归档 zip） |
| `-subdir` | 指定包内（或 zip 内）包含 `manifest.json` 的子目录（用于 monorepo；防目录穿越检查 `cleanSubdir`） |
| `-token` | 私有仓库访问令牌（默认依次读环境变量 `$DZB_TOKEN`、`$GITHUB_TOKEN`、`$GH_TOKEN`；按主机自动选择鉴权方式） |
| `-force` | **覆盖安装**：如果宿主 `server/plugins/<id>` 已存在，或目标前端页面目录已存在，不加 `-force` 会直接报错退出；加了 `-force` 会 `os.RemoveAll` 删除旧插件目录后重新拷贝新源码（请留意旧目录里的本地未打包改动会被删除！） |
| `-sync-deps` | 自动安装 manifest 中声明但宿主 `go.mod`/`package.json` 缺失的依赖（执行 `go get` 和 `npm install`） |
| `-with-deps` | 根据 manifest 的 `dependsOnRepos` **递归下载并组装缺失的依赖插件**（内置环检测 `visiting` map 防无限递归） |

### 3.2 常用命令示例

```bash
# 0. 先准备干净的 staging 树（把 system checkout 导出到 workspace）
dzb staging -system ../system -workspace ../staging -force

# 1. 从本地插件仓库安装
dzb assemble -workspace ../staging -dir ./demo

# 2. 从任意 Git 站点的公开仓库指定 tag 安装
dzb assemble -workspace ../staging -repo https://gitlab.com/acme/plugins/dragz-plugin-demo -ref v1.0.0

# 3. 私有仓库 + 自动装缺失依赖插件 + 自动同步 Go/npm 依赖
DZB_TOKEN=tok_xxx dzb assemble -workspace ../staging \
  -repo https://gitee.com/acme/dragz-plugin-crm -ref v0.2.0 \
  -with-deps -sync-deps

# 4. 覆盖更新已安装插件源码
dzb assemble -workspace ../staging -zip dist/plugin-demo-v0.2.0.zip -force
```

### 3.3 组装的执行顺序（了解它才能排错）

`dzb assemble`（`dragzer/build` 的 `internal/pluginpkg/assemble.go`）严格按下面顺序执行：

1. **拉取与解压**：`-repo` 模式通过 `DownloadRepoArchive` 下载仓库归档 zip 到临时目录；GitHub / GitLab / Gitee（公开）/ Gitea / Codeberg 使用各自原生归档地址，其它自建 Git 服务（以及带 token 的 Gitee）使用 `git` 浅拉取后打包。解压并定位 `manifest.json`（zip 顶层有一层仓库目录，解压逻辑会自动识别顶层或 `-subdir`）。
2. **校验 manifest 与包树**：`LoadManifest`（含 engineRange 检查）+ `validatePackageTree`（拒绝 go.mod/package.json 等）。
3. **环依赖与目录冲突预检**：检查 `visiting` 递归栈防环；若宿主 `plugins/<id>` 已存在且未传 `-force` 立即报错退出（**注意：此时还没改任何文件**）。
4. **解析依赖插件（`dependsOn` + `dependsOnRepos`）**：
   - 若 `dependsOn` 里声明的插件宿主还没有：只有当 `-with-deps` 开启且 `dependsOnRepos` 配了对应仓库地址时才会自动递归拉取；否则提前报错给出提示，避免拷贝完代码才在 `go build` 时失败。
5. **校验 Go 与 npm 依赖**：
   - `goRequires`：对比 `server/go.mod` 中已有的模块版本。缺依赖且未开 `-sync-deps` 时报错提示执行 `cd server && go get module@version`；开了 `-sync-deps` 则自动执行 `go get`。
   - `npmDependencies`：对比 `admin/package.json` 的 `dependencies` + `devDependencies`。缺包且未开 `-sync-deps` 时报错提示 `cd admin && npm install ...`；开 `-sync-deps` 会把缺失包写入 `package.json` 的 dependencies 并在 `admin` 下执行 **`npm install`**。

   :::warning `-sync-deps` 使用 npm 而非 pnpm 的坑
   宿主前端日常用 **pnpm** 管理依赖（`pnpm-lock.yaml`）。`-sync-deps` 在内部硬编码执行的是 **`npm install`**！在 pnpm 项目中这会生成多余的 `package-lock.json` 并可能改变 node_modules 布局。
   建议在 pnpm 宿主中：**不带 `-sync-deps` 运行**（让它报出缺失了哪几个 npm 包），然后自己在 `admin` 执行 `pnpm add <包名>` 安装好依赖，再重新执行 `dzb assemble`（不带 `-sync-deps` 就会通过检查）。Go 的 `go get` 没有类似冲突，可以放心用 `-sync-deps` 或手动 `go get`。
   :::
6. **拷贝源码**：若 `-force` 先删除旧插件目录 → 拷入 `server/` 到 `server/plugins/<id>` 并重写 `manifest.json` → 对每个 `manifest.Components` 计算 `pageRel` 从 `admin/pages/<pageRel>` 拷贝到宿主 `src/pages/<pageRel>`（同样检查目标目录存在与否与 `-force`）。注意**此时若发现某个前端 `pageRel` 目录缺失或已存在未加 `-force`，前面的后端目录已经拷进去了**——组装不是跨目录文件系统事务，失败后修正 `-force` 重跑一次即可（所有补丁函数都是幂等的）。
7. **合并词条**：合并 `admin/locales/en.json` 与 `zh.json` 的 `pages.<id>` 到宿主 `src/locales/`。
8. **代码补丁（`SkipPatch` 默认 false 时执行）**：
   - `PatchAllGo`：修改 `server/plugins/all/all.go`（import 块加 `"dragz-admin/server/plugins/<id>"`，在 `\t\t// scaffold:insert` 前插入 `<id>.Plugin{},`）；
   - `PatchPageMap`：用 `loadPageMapEntries`（优先 `admin/page-map.json` 中记录但包内去重的条目，再为 `manifest.Components` 里未被覆盖的项用默认导出名 `exportNameFromID(id)` 补生成 `PageMapEntry`）插入 `page-map.tsx`（锚点 `"  '/profile/index':"`）和 `page-map.test.tsx`（`const backendComponents` 数组）；
   - `PatchPluginUI`：检查各 `pageRel` 下是否有 `plugin-ui.tsx`，有则注册进 `src/plugins/registry.tsx`。

### 3.4 组装之后的收尾必做清单

`dzb assemble` 只是做了文件复制和字符串补丁，完成后务必在 **staging 工作区**（`-workspace` 指向的根目录）里执行：

```bash
# 1. 后端格式化 + 依赖整理（若手工加过 go get）+ 编译与测试
cd server
gofmt -w plugins/all/all.go plugins/<id>
go build ./...
go test ./plugins/all/... ./internal/menuperm/...

# 2. 前端类型检查与词条对齐
cd ../admin
pnpm check:i18n
pnpm typecheck

# 3. 检查全部菜单的 Component 都有具名导出
pnpm exec vitest run src/router/page-map.test.tsx
```

检查通过后，重新编译并部署 `admin-api` / `jobs-runner` / 前端镜像（生产由 `dzb` 基于同一 staging 工作区构建镜像与发布包），然后到「平台管理 → 插件管理」启用插件（运行期启用流程与其他业务插件完全相同）。

## 4. 卸载（解除合入）与运行期卸载的区别

请区分两个层面的「卸载」：

1. **运行期卸载（插件管理界面点「卸载」）**：只 DROP 插件业务表、清理 `sys_plugin` 记录/菜单/迁移记账/租户设置，**不会删除宿主机代码文件里已经合入的插件 Go 源码和前端文件**。所以被运行期卸载的插件下次重启仍在插件列表里（处于未启用状态，可以重新安装），只是数据被清空了。
2. **源码级移除（从交付物中彻底移除一个插件）**：不要在宿主仓库里手工删补丁；正确做法是修改 edition / lock（或直接用 `dzb staging` 重建一个新的 staging 工作区，只装配需要的插件），让装配树里不再出现该插件。若确需手工从某个 staging 树移除，则删除 `server/plugins/<id>`、对应前端 `src/pages/...` 目录，并从 `plugins/all/all.go`、`page-map.tsx`、`page-map.test.tsx`、`registry.tsx` 中移除对应 import 和数组项；删完后跑 `go build ./...` 和 `pnpm typecheck` 确认无残留引用。`dragzer/system` 核心仓库本身不再包含 `member` / `notice` 源码。
