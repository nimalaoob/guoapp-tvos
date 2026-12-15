# 发布与日常开发 Runbook

> 面向 OpenClaw 自己：每次改完代码后照这张表走，避免漏步骤。
> 事实基础：`build.yml` 只有 `workflow_dispatch`，`prepare` 会拒绝已存在的 tag。

## A. 日常修改（不发版）

1. `git -C /home/ctadmin/.openclaw/workspace/guoapp-tvos status` —— 确认工作区干净，没有用户未提交的改动。
2. 改代码：
   - 能放进 `tvos/GuoAppTV/GuoAppTV/Core/Logic/` 的纯逻辑就放那里，并在 `tvos/LogicTests/` 补测试。
   - 要动 Go 核心时**先问用户**；动 `upstream/` 内部文件一律禁止（会被 overlay 还原）。
3. 本地能跑的最低验证：
   - `python3 -m py_compile scripts/*.py`
   - 改过 `fork/` 的话：`python3 scripts/apply_fork_overlay.py`（必须成功；跑完 `upstream/` 是 modified 属正常，提交前用
     `git -C upstream checkout -- . && git -C upstream clean -fd` 还原）
4. 提交信息用中文，格式对齐现有历史：`fix: …` / `feat: …` / `docs: …`，发版提交要带「版本升至 x.yz」。
5. `git push origin main`（禁止 `--force`）。

## B. 发一个版本

1. **升版本三处**（必须一起改，否则显示名/Release 说明会漂）：
   - `VERSION`（权威，构建脚本只读它）
   - `tvos/GuoAppTV/GuoAppTV.xcodeproj/project.pbxproj` 里**两处** `MARKETING_VERSION`
   - `CHANGELOG.md` 新增 `## <新版本>` 整节（release job 用 awk 抓这一节当 Release 说明）
2. 提交：`git commit -m "…，版本升至 x.yz"` 并 push main。
3. 触发构建（二选一）：
   - API：`POST /repos/nimalaoob/guoapp-tvos/actions/workflows/build.yml/dispatches`，body `{"ref":"main"}`
     —— **需要 token 有 Actions: Read and write**；
   - 网页：Actions → Build tvOS packages → Run workflow（只能选 main）。
4. 等 4~6 分钟；`GET /repos/.../actions/runs/{id}/jobs` 看各 job 时长（正常：prepare 0.2 / checks 0.6 / 两版 2.7~3.1 / release 0.2 分钟）。
5. 验收 Release：`GET /repos/.../releases/tags/tvos-v<version>`，确认资产是
   `hongguojian-<version>-tvos-unsigned.ipa` 与 `zhenguojian-<version>-tvos-unsigned.ipa`，各约 26.7 MB。

## C. 构建失败时

1. 取日志：`GET /repos/.../actions/runs/{id}/logs`（zip；本机没有 `unzip`，用 `python3 -c "import zipfile;zipfile.ZipFile(...).extractall()"`）。
2. 常见失败点，按顺序排查：
   - `补丁打不上：xxx.patch` → 上游改了同处，需要重排 `fork/patches/xxx.patch`（**这属于核心改动，先报用户**）。
   - `VERSION 为空` / `版本 x 已发布过` → 忘了升 `VERSION`，或想重发同一版本（tag 已存在，需升版本）。
   - `只能从 main 分支手动发布` → 从别的分支触发了。
   - SPM 解析失败 / `Package.resolved` 不一致 → MPVKit 版本问题，不要擅自升级依赖。
   - xcodebuild 签名相关 → 本流程是 `CODE_SIGNING_ALLOWED=NO`，签名报错说明工程配置被改动。
3. 修复后重新推送并再触发；**同一问题最多自动试两轮**，之后停下来报原因。
4. 失败版本的提交**不要**回退/重写历史；用新提交修正。

## D. 同步上游核心（高风险，必须用户同意）

1. 先在临时位置验证 overlay：把 `upstream` checkout 到目标 commit，跑 `apply_fork_overlay.py`。
2. 补丁全部打得上 → 更新 submodule 指针、升 `VERSION`、写 CHANGELOG、push、触发构建。
3. 打不上 → 逐个重排 `fork/patches/*.patch`（改上下文行，不改语义），重跑第 1 步。
4. 只有连续两次构建成功（两版 IPA 都出）才恢复 `sync-upstream.yml` 的 `schedule`。

## E. 什么时候必须停下来问用户

删大量文件、改 `fork/core` 的取流/解密、改 `upstream` 指针、改 Bundle Identifier、
改签名配置、改架构、覆盖用户未提交的改动、强推/改历史、以及任何「自动修复试了两轮还失败」的情况。
