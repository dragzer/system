# Independent packaging and delivery

dragz supports distributing plugins as independent deliverables (a Git repository on any host, or a zip file) to other projects. The receiver executes a `dzb assemble` command in the staging root directory after assembly, and the plugin source code can be integrated into the project and automatically patched, and finally compiled into a standard dragz binary.

This mechanism is implemented by the `internal/pluginpkg` package in the `dragzer/build` warehouse (contract constants are in `schemas/engine.json` / `schemas/plugin-manifest.schema.json`, synchronized with the core warehouse `server/contracts/`), and the command line entrances are `dzb pack` and `dzb assemble`.

## 1. Version and host compatibility contract

### 1.1 engine version (core `server/contracts/engine.json` / build `schemas/engine.json`)

- **`EngineVersion = "1.0.0"`**: The current host plugin engine version (packaging/assembly/manifest `engineRange` compares it with the host). The comment states: When breaking the `Plugin` / `Meta` / `Route` / `app.Context` / `eventbus` contract, the major version number should be increased.
- **`DefaultEngineRange = ">=1.0.0 <2.0.0"`**: The default compatible engine range of the new manifest, accepting any `1.x` host.

### 1.2 `manifest.json` full field reference

| Field | JSON type | Required | Verification rules (`Manifest.Validate()`) |
| --- | --- | --- | --- |
| `id` | string | **Yes** | Satisfies `^[a-z][a-z0-9]{2,15}$`; and `dzb pack` verifies that it is exactly the same as the command line `-id` |
| `name` | string | **Yes** | Chinese display name, non-empty after trimming (used by the Chinese plugin center and as the `Meta.Name` fallback) |
| `nameEn` | string | **Yes** | English display name, non-empty after trimming; `dzb assemble` writes it to the host `plugin.<id>.name` |
| `version` | string | **Yes** | Legal **semver** version (`validateSemver`), such as `"0.1.0"`, `"1.2.0"` |
| `description` | string | **Yes** | Chinese description, non-empty after trimming |
| `descriptionEn` | string | **Yes** | English description, non-empty after trimming; `dzb assemble` writes it to the host `plugin.<id>.desc` |
| `dependsOn` | `[]string` | No | Relying on the plugin ID list, each element must be a legal plugin ID (regular as above) |
| `dependsOnRepos` | `map[string]string` | No | The key is the dependent plugin ID, which must also appear in the `dependsOn` list; the value is a repository address on any Git host (GitHub `owner/repo` shorthand, `host/owner/repo`, or a full HTTPS/SSH URL, optionally with `@ref` and `#subdir`, such as `"https://gitlab.com/acme/plugins/notice#plugins/notice"`). Used by `-with-deps` to automatically pull dependencies |
| `goRequires` | `[]string` | No | Third-party Go dependency, each format is `"module@version"` (such as `"github.com/google/uuid@v1.6.0"`): the module path matches `^[A-Za-z0-9][A-Za-z0-9._~/-]*$`, the version must be legal semver; modules in the list cannot be declared repeatedly |
| `npmDependencies` | `map[string]string` | No | Front-end npm package dependency, the key is the legal npm package name (supports `@scope/pkg`), the value is the non-empty legal version range (cannot wrap, cannot start with `-`) |
| `engineRange` | string | Yes (can leave empty string) | Space-separated version constraint expressions, such as `">=1.0.0 <2.0.0"`; empty strings are treated as default ranges. **The current host `EngineVersion` must meet this range, otherwise `Validate` will directly reject it** |
| `components` | `[]string` | **Yes (at least 1)** | Admin backend page component path list: Each element must start with `/` and **cannot contain `..`** (for example, `["/demo/index"]`) |
| `builtin` | bool | No (default false) | **`true` direct error** (`builtin plugins are not delivered as packages`) - built-in core plugins are not allowed to be distributed as independent packages |

:::tip Bilingual plugin name and description
`name` / `description` are Chinese and `nameEn` / `descriptionEn` are English; all four are required. `dzb validate` rejects a manifest missing any of them. `dzb assemble` writes them into the host `server/internal/pkg/i18n/locale/{zh,en}.json` as `plugin.<id>.name` and `plugin.<id>.desc`, so the plugin center list and install dialog render in the request language. `dzb new-plugin` accepts `-name` / `-name-en` / `-description` / `-description-en` and derives the English fields from the id when omitted.
:::

### 1.3 Delivery package directory structure

The top-level directory name is in fixed format (`manifest.PackageDirName()`): **`plugin-<id>-v<version>`**, for example `plugin-demo-v0.1.0/`.

```text
plugin-demo-v0.1.0/
├── manifest.json                 # Package metadata (required)
├── server/                      # Backend plug-in source code (required directory): corresponding to the host server/plugins/<id>/ content
│   ├── plugin.go
│   ├── handlers.go
│   └── migrations/001_init.sql
└── admin/
    ├── pages/                    # Front-end page directory collection (subpath deduced by manifest.Components)
    │   └── demo/                 # Corresponds to component /demo/index (remove the last /index)
    │       ├── index.tsx
    │       └── plugin-ui.tsx     # Optional: Shell extension entry (PluginUI is exported by default)
    ├── locales/                  # Optional: entry fragment
    │   ├── en.json               # Contains only { "pages": { "demo": { ... } } }
    │   └── zh.json
    └── page-map.json             # Optional: Mapping records automatically generated when packaging [{ "component": "...", "module": "...", "export": "..." }]
```

:::danger Files that are strictly prohibited in the package (`validatePackageTree` hard interception)
If the following files appear anywhere after the delivery package is decompressed, `dzb assemble` will directly report an error and refuse to install (`... is not allowed in a plugin package`):

- `go.mod`, `go.sum`, `go.work`, `go.work.sum` (to prevent plugins from becoming independent Go modules - dependencies must be declared in `goRequires` of `manifest.json`, and `go.mod` is controlled by the host)
- `package.json`, `package-lock.json`, `pnpm-lock.yaml`, `yarn.lock` (Similarly, npm dependencies must be declared in `npmDependencies` and controlled by the host `package.json`)

It's okay if you write a README documentation for the plugin, but don't put `package.json` or the lock files left over from local debugging into the package!
:::

## 2. Use `dzb pack` packaging

Command: `dzb pack -plugin-dir <plugin repository directory>`. It packages an independent plugin repository into a delivery zip (or outputs a copy of the repository layout); `-from-host` is an option compatible with the old process for extracting plugins from the staging tree that has been merged into the host.

```bash
# Method 1: Output zip from the independent plug-in repository (default file name ./plugin-<id>-v<ver>.zip)
dzb pack -plugin-dir ./demo -o dist/plugin-demo-v0.1.0.zip

# Method 2: Output the uncompressed "Git repository directory layout" (manifest.json in the root directory)
dzb pack -plugin-dir ./demo -dir dist/repo-demo

# Compatible with old processes: package the assembled plugins from the host/staging tree
dzb pack -from-host -workspace ../staging -id demo -o dist/plugin-demo-v0.1.0.zip
```

| parameters | Description |
| --- | --- |
| `-plugin-dir` | Independent plugin warehouse directory (main usage; root directory contains `manifest.json`) |
| `-from-host` / `-workspace` / `-id` | Compatible with old processes: extracted from the host/staging tree (`-id` required) |
| `-o` | Output zip file path; if empty, the default is to write to the current working directory `./plugin-<id>-v<ver>.zip` |
| `-dir` | Output the unpacked warehouse layout directory; **mutually exclusive with `-o`** |

### What does the packaging process do?

1. Read `manifest.json` in the root directory of `-plugin-dir` and verify (engine version, ID regularity, component list, etc.) to force it to be consistent with `-id` (if passed in).
2. Write `server/`, `admin/pages/`, `admin/locales/`, `admin/page-map.json` and other files into the package according to a fixed layout (reject `go.mod`/`package.json`, etc.).
3. `-from-host` extracts `pages.<id>` chunks from host `zh.json`/`en.json` and scans host `page-map.tsx` to generate `admin/page-map.json`.
4. Output the zip or directory and prompt the recipient on how to install it in the terminal.

## 3. Use `dzb assemble` to install the plugin package

Command: `dzb assemble -workspace <staging root directory> ...` (`-workspace` should point to the staging tree created by `dzb staging`; when passing `-system`, staging will be exported first if the workspace does not exist).

### 3.1 Full parameter solution

| parameters | Description |
| --- | --- |
| `-workspace` | Assembly target (staging/host root directory, including `server/`); by default, search upwards for the current system checkout |
| `-system` / `-system-ref` | Directly specify system checkout (and optional git ref) to create staging first if `-workspace` does not exist |
| `-dir` | Local plugin warehouse directory (choose one of three `-zip`/`-repo`) |
| `-zip` | Local delivery zip path (mutually exclusive with `-dir`/`-repo`, must choose one of the three) |
| `-repo` | Repository address on any Git host (full HTTPS/SSH URL, `host/owner/repo`, or GitHub `owner/repo` shorthand, optionally with `@ref`), which requires the repository root or the subdirectory specified by `-subdir` to contain the standard package layout (`manifest.json` + `server/` + `admin/`) |
| `-ref` | Only works with `-repo`: branch, tag or commit hash (the archive zip of the default branch of the warehouse is pulled by default) |
| `-subdir` | Specify the subdirectory containing `manifest.json` in the specified package (or zip) (used for monorepo; anti-directory traversal check `cleanSubdir`) |
| `-token` | Access token for private repositories (default reads `$DZB_TOKEN`, `$GITHUB_TOKEN`, `$GH_TOKEN` in sequence; auth scheme is selected per host) |
| `-force` | **Overwrite installation**: If the host `server/plugins/<id>` already exists, or the target front-end page directory already exists, if `-force` is not added, an error will be reported and exited directly; if `-force` is added, `os.RemoveAll` will delete the old plugin directory and then copy the new source code (please note that local unpackaged changes in the old directory will be deleted!) |
| `-sync-deps` | Automatically install dependencies declared in the manifest but missing from host `go.mod`/`package.json` (execute `go get` and `npm install`) |
| `-with-deps` | According to manifest `dependsOnRepos` **recursively download and assemble missing dependent plugins** (built-in loop detection `visiting` map prevents infinite recursion) |

### 3.2 Common command examples

```bash
# 0. First prepare a clean staging tree (export system checkout to workspace)
dzb staging -system ../system -workspace ../staging -force

# 1. Install from local plugin repository
dzb assemble -workspace ../staging -dir ./demo

# 2. Install from a public repository on any Git host by specifying tag
dzb assemble -workspace ../staging -repo https://gitlab.com/acme/plugins/dragz-plugin-demo -ref v1.0.0

# 3. Private repository + automatic installation of missing dependency plugins + automatic synchronization of Go/npm dependencies
DZB_TOKEN=tok_xxx dzb assemble -workspace ../staging \
  -repo https://gitee.com/acme/dragz-plugin-crm -ref v0.2.0 \
  -with-deps -sync-deps

# 4. Overwrite and update the installed plug-in source code
dzb assemble -workspace ../staging -zip dist/plugin-demo-v0.2.0.zip -force
```

### 3.3 Assembly execution sequence (understand it to troubleshoot)

`dzb assemble` (`internal/pluginpkg/assemble.go` of `dragzer/build`) is executed strictly in the following order:

1. **Pull and decompress**: `-repo` mode downloads the repository archive zip to a temporary directory through `DownloadRepoArchive`. GitHub, GitLab, public Gitee, Gitea and Codeberg use their native archive endpoints; other self-hosted Git servers (and authenticated Gitee repositories) use a shallow `git` fetch. It then decompresses and locates `manifest.json` (the zip has a single top-level directory, which the extraction logic detects automatically, or uses `-subdir`).
2. **Verify manifest and package tree**: `LoadManifest` (including engineRange check) + `validatePackageTree` (reject go.mod/package.json, etc.).
3. **Loop dependency and directory conflict pre-check**: Check the `visiting` recursive stack to prevent loops; if the host `plugins/<id>` already exists and `-force` is not passed, an error will be reported and exit immediately (**Note: No files have been changed at this time**).
4. **Resolve dependency plugin (`dependsOn` + `dependsOnRepos`)**:
   - If the plugin host declared in `dependsOn` does not exist yet: it will be automatically pulled recursively only when `-with-deps` is turned on and `dependsOnRepos` is configured with the corresponding warehouse address; otherwise, an error will be reported in advance to avoid failure in `go build` after copying the code.
5. **Verify Go and npm dependencies**:
   - `goRequires`: Compare the existing module versions in `server/go.mod`. If dependencies are missing and `-sync-deps` is not enabled, an error message will be displayed to execute `cd server && go get module@version`; if `-sync-deps` is enabled, `go get` will be executed automatically.
   - `npmDependencies`: `dependencies` + `devDependencies` compared to `admin/package.json`. If the package is missing and `-sync-deps` is not opened, an error message `cd admin && npm install ...` will be reported; if `-sync-deps` is opened, the missing package will be written to the dependencies of `package.json` and **`npm install`** will be executed under `admin`.

   :::warning `-sync-deps` Pitfalls of using npm instead of pnpm
   The host front-end uses **pnpm** daily to manage dependencies (`pnpm-lock.yaml`). `-sync-deps` is internally hard-coded to execute **`npm install`**! In pnpm projects this generates redundant `package-lock.json` and may change the node_modules layout.
   It is recommended that in the pnpm host: **Run without `-sync-deps`** (let it report which npm packages are missing), then execute `pnpm add <package name>` on `admin` to install the dependencies, and then re-execute `dzb assemble` (without `-sync-deps`, it will pass the check). Go's `go get` has no similar conflicts, you can safely use `-sync-deps` or manual `go get`.
   :::
6. **Copy source code**: If `-force` first delete the old plugin directory → copy `server/` to `server/plugins/<id>` and rewrite `manifest.json` → calculate `pageRel` for each `manifest.Components` and copy it from `admin/pages/<pageRel>` to the host `src/pages/<pageRel>` (also check whether the target directory exists with `-force`). Note** If it is found that a front-end `pageRel` directory is missing or already exists without adding `-force`, the previous back-end directory has been copied in** - the assembly is not a cross-directory file system transaction. After failure, just correct `-force` and rerun it (all patch functions are idempotent).
7. **Merge entries**: Merge `admin/locales/en.json` and `pages.<id>` of `zh.json` to host `src/locales/`.
8. **Code patch (executed when `SkipPatch` defaults to false)**:
   - `PatchAllGo`: Modify `server/plugins/all/all.go` (add `"dragz-admin/server/plugins/<id>"` to the import block, insert `<id>.Plugin{},` before `\t\t// scaffold:insert`);
   - `PatchPageMap`: Insert `page-map.tsx` (anchor `"  '/profile/index':"`) and `page-map.test.tsx` (`const backendComponents` array) using `loadPageMapEntries` (prioritize the entries recorded in `admin/page-map.json` but deduplicated in the package, and then use the default export name `exportNameFromID(id)` to generate `PageMapEntry` for the items that are not covered in `manifest.Components`);
   - `PatchPluginUI`: Check whether there is `plugin-ui.tsx` under each `pageRel`, and if so, register it into `src/plugins/registry.tsx`.

### 3.4 Finishing must-do list after assembly

`dzb assemble` only does file copying and string patching. After completion, it must be executed in the **staging workspace** (the root directory pointed to by `-workspace`):

```bash
# 1. Backend formatting + dependency sorting (if go get is added manually) + compilation and testing
cd server
gofmt -w plugins/all/all.go plugins/<id>
go build ./...
go test ./plugins/all/... ./internal/menuperm/...

# 2. Front-end type checking and entry alignment
cd ../admin
pnpm check:i18n
pnpm typecheck

# 3. Check that all menu Components have named exports
pnpm exec vitest run src/router/page-map.test.tsx
```

After passing the check, recompile and deploy the `admin-api` / `jobs-runner` / front-end image (production is done by `dzb` to build the image and release package based on the same staging workspace), and then go to "Platform Management → Plugin Management" to enable the plugin (the runtime activation process is exactly the same as other business plugins).

## 4. The difference between uninstallation (uninstallation) and runtime uninstallation

Please distinguish between two levels of "uninstallation":

1. **Uninstall during runtime (click "Uninstall" on the plugin management interface)**: Only DROP the plugin business table, clean up `sys_plugin` records/menu/migration accounting/tenant settings, **will not delete the plugin Go source code and front-end files that have been merged in the host code file**. Therefore, the plugins that were uninstalled during runtime are still in the plugin list the next time you restart (they are not enabled and can be reinstalled), but the data has been cleared.
2. **Source code level removal (completely remove a plugin from the deliverable)**: Do not delete the patch manually in the host repository; the correct approach is to modify edition/lock (or directly use `dzb staging` to rebuild a new staging workspace and only assemble the required plugin) so that the plugin no longer appears in the assembly tree. If you really need to manually remove it from a staging tree, delete the `server/plugins/<id>` and corresponding front-end `src/pages/...` directories, and remove the corresponding import and array items from `plugins/all/all.go`, `page-map.tsx`, `page-map.test.tsx`, and `registry.tsx`; after deletion, run `go build ./...` and `pnpm typecheck` to confirm that there are no residual references. The `dragzer/system` core repository itself no longer contains the `member` / `notice` source code.
