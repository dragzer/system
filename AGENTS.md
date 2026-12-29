# AI 协作约定

## Git 提交：按功能分批

所有 AI 代理在本项目提交代码时，必须按功能分批创建 Git 提交：

- 一次提交只包含一个独立且自洽的功能、修复或重构主题；不同主题必须拆成多个提交。
- 每个提交单独 checkout 后应能编译、通过代码生成与测试，不依赖后续提交补齐。
- 按改动目的与依赖分组（同一功能的代码、SQL、生成物、配置、文档与测试放同一批），不按文件类型、时间或目录机械切分。
- 使用精确路径提交（`git add -- <paths>`、`git commit --only -- <paths>`），禁止 `git add -A` / `git add .` / `git commit -a` 一把梭；不得把无关或并行进行中的改动混入。
- 每批提交后用 `git show --stat --oneline HEAD` 核对文件范围，并在关键批次后运行构建、生成与测试。
- 提交信息采用 Conventional Commits（`feat` / `fix` / `refactor` / `docs` / `chore` / `test` + 可选 `(scope)` + 简短描述）。
- 默认仅本地提交，不主动 push；禁止用 `--amend` 合并不同功能，禁止 `--no-verify` 跳过钩子。

WorkBuddy 技能镜像：用户级 `~/.workbuddy/skills/functional-batch-commit/SKILL.md`，工作区根 `.workbuddy/skills/functional-batch-commit/SKILL.md`。
