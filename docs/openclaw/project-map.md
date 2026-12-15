# 项目结构说明（OpenClaw 接管用）

> 本文件由 OpenClaw 在接管阶段生成，用于长期开发时快速定位「改哪里、别碰哪里」。
> 生成时间：2026-12-15，对应 commit `26a936f`、VERSION `2.66`。

## 1. 这是什么

Apple TV（tvOS 16+）原生应用：**SwiftUI 界面 + Go 核心 + MPVKit(libmpv) 播放**。
两个版本共用一套代码，只在编译期由 Go 的 `-X buildAllSources` 区分：

| 版本 | slug | 站源 | 显示名 |
| --- | --- | --- | --- |
| 火龙果短剧 | `hongguojian` | 仅红果 | 火龙果短剧 |
| 真果鉴 | `zhenguojian` | 全部站源 | 真果鉴 |

- 本仓是 `lukaschan/guoapp-tvos` 的 fork，`nimalaoob/guoapp-tvos` 只做个人使用与持续开发。
- 上游 Go 核心来自 `Xanerix/guoapp` 的 **git submodule**：`upstream/`，核心在 `upstream/native/`。
- 只共享 **Go 核心 + `DuanjuRequest` JSON 协议**，UI 是独立的。

## 2. 目录职责

| 路径 | 职责 | 改它的风险 |
| --- | --- | --- |
| `tvos/GuoAppTV/GuoAppTV/` | SwiftUI 应用本体（72 个 .swift，约 9100 行） | 中：UI/播放逻辑都在这里，改前先看 `Core/Logic` 是否已有可测逻辑 |
| `tvos/GuoAppTV/GuoAppTV/Core/` | 与 Go 核心的桥、客户端、模型、缓存 | 高：`CoreRoute` 的播放串行 / 读并发 4 条通道是性能关键 |
| `tvos/GuoAppTV/GuoAppTV/Core/Logic/` | 纯 Foundation 逻辑（32 个文件） | 低：**优先往这里放可测逻辑** |
| `tvos/LogicTests/` | SwiftPM 纯逻辑单元测试（32 个文件，约 1800 行） | 低 |
| `tvos/Package.swift` | 把 `Core/Logic` 单独编成 `GuoAppLogic` 跑 `swift test` | 低 |
| `tvos/GuoAppTV/GuoAppTV.xcodeproj` | Xcode 工程（唯一的 `MARKETING_VERSION` 兜底值） | 高：工程文件手改容易坏，版本号优先改 `VERSION` |
| `tvos/GuoAppTV/GuoAppTV/Info.plist` | 显示名/版本都走构建设置变量 | 中 |
| `upstream/` | 上游 submodule | **禁改**：`apply_fork_overlay.py` 每次构建都会还原 |
| `fork/core/*.go` | 本仓新增的核心文件（红果多车道、播放救援等，20 个） | 高：属于取流/解密链路 |
| `fork/bridge/*.go` | 新增 FFI 入口（`DuanjuReviveStream`，1 个） | 中 |
| `fork/patches/*.patch` | 对上游既有文件的补丁（14 个） | 高：上游改同处即打不上，构建直接失败 |
| `scripts/build_tvos.py` | 构建总入口：合 overlay → 编 Go archive → xcframework → xcodebuild → 打 IPA | 高 |
| `scripts/apply_fork_overlay.py` | 幂等合入 overlay（先还原、再拷贝、再打补丁） | 中 |
| `scripts/app_build.py` | `BuildVariant`：slug / 显示名 / linker flags | 低 |
| `scripts/deploy_tvos.py` | 本机签名 + `devicectl` 装机（需要 Mac） | 低 |
| `.github/workflows/build.yml` | CI：prepare → checks → tvos(矩阵两版) → release | 高 |
| `.github/workflows/sync-upstream.yml` | 定时同步上游 + 自动升 VERSION + 触发构建 | **高：默认应保持禁用**（见 §6） |
| `VERSION` | 版本号唯一来源 | 中：升版本 = 发新版 |
| `CHANGELOG.md` | 每版一节，release job 会抓 `## <VERSION>` 整节写成 Release 说明 | 中：标题必须等于 VERSION |

## 3. 关键链路

### 3.1 构建（CI 与本地同一条命令）

```
python3 scripts/build_tvos.py            # 火龙果短剧
python3 scripts/build_tvos.py --all-sources  # 真果鉴
```

内部顺序：

1. `apply_fork_overlay.py`：把 `upstream/` 还原到指针版本 → 删旧 fork 文件 → 拷 `fork/core|bridge/*.go` → 按文件名排序打 `fork/patches/*.patch`。
   **补丁打不上立刻退出**，不允许带半合入核心继续构建。
2. Go 核心：`GOOS=ios GOARCH=arm64` + **tvOS SDK 的 clang**（CGO），`-buildmode=c-archive`，
   `-ldflags` 里带 `-X duanjuapp/native/core.buildAllSources=...`（站源范围在编译期定死）。
3. `xcodebuild -create-xcframework` 合成 `tvos/DuanjuCore/DuanjuCore.xcframework`，
   并把 `DuanjuCore.h` 拷到 Swift 工程目录（bridging header 按引号包含规则找它）。
4. `xcodebuild archive|build`：`CODE_SIGNING_ALLOWED=NO`，`MARKETING_VERSION=<VERSION>`，
   `GUOAPP_DISPLAY_NAME`、`GUOAPP_CORE_REVISION` 由构建设置写进 Info.plist。
5. 校验：可执行文件存在且是 arm64、没有 `embedded.mobileprovision`、`codesign` 报 not signed、
   `nm -gU` 能查到 `_DuanjuRequest`/`_DuanjuFree`、IPA 内 `CFBundleExecutable` 可解析、zip 完整。
6. 产物：`dist/tvos/{hongguojian|zhenguojian}-<VERSION>-tvos-unsigned.ipa`（约 26.7 MB）。

**版本三处一致性**：`VERSION`（权威）、`project.pbxproj` 的 `MARKETING_VERSION`（兜底）、
`CHANGELOG.md` 的 `## <VERSION>`（Release 说明）。构建只认 `VERSION`，但另外两处漂了会让
「直接用 Xcode 打开时显示旧版本」「Release 说明抓不到」。

> 2026-12-15 实测：`VERSION=2.66`，`pbxproj=2.55`（未漂到同一值；构建不受影响，属待补的小账）。

### 3.2 运行期与核心通信

- 协议：一行 JSON，请求 `{action, ...}`，响应 `{ok, data, error, code}`。
- 两条通道（`Core/Logic/CoreRoute.swift` + `Core/Client.swift`）：
  - **播放类串行**：核心会取消进行中的播放请求，不能并发；
  - **读类并发 4**：封面/片库/详情/搜索/推荐/弹幕；搜索、联想词带 `session + sequence`，新的取消旧的。
- 核心调用是**阻塞**的（最长 60s），绝不能放主线程。
- 播放用 MPVKit（libmpv）而非 AVPlayer：红果是 CENC 加密，密钥要直传 demuxer 选项。
  MPVKit 版本由 `Package.resolved` 钉死 `1.1.0-n9.0.2`，构建带
  `-onlyUsePackageVersionsFromResolvedFile`，不一致直接报错。

### 3.3 播放/取流（改造禁区）

`fork/core/hongguo_*.go` 是红果多车道取流：`playback_v5`（pc 平台优先）、`lv`、`gd`、`pure`、
`playback_fallback`、`current_sign`、`native_media`；`tvos_stream_revive.go` 是「播放服务挂了就地复活」。
**这些属于解密/取流逻辑，改动必须先征得用户同意**，并且只在 Mac/CI 上能验证，本地 Linux 无法跑通。

## 4. CI 现状

`build.yml`：

- 触发：**只有 `workflow_dispatch`**（没有 push/tag 触发）。
- `prepare`：只允许 `refs/heads/main`；读 `VERSION` 拼 tag `tvos-v<version>`；**tag 已存在就直接失败**
  （这就是「没升版本不许重发」的闸门）。
- `checks`：`go test -race ./...`，**`continue-on-error: true`**（不阻塞出包）。
- `tvos`：`macos-latest` 矩阵两版，`timeout-minutes: 60`；实测 Xcode **26.6** / AppleTVOS26.5 SDK，
  每版 2.7~3.1 分钟。
- `release`：`contents: write`，下载 artifact 合并，抓 `CHANGELOG.md` 里 `## <VERSION>` 一节当前言，
  `gh release create tvos-v<version> --target <sha>`，资产是两个未签名 IPA。
- 顶层 `permissions: contents: write` 是**故意的**：只在 job 级声明 write 时签发的令牌仍是只读，`gh release create` 会 403。

`sync-upstream.yml`（**在 fork 上建议保持禁用**）：

- 每两天 03:17 UTC 把 submodule 拉到上游 main 最新；
- 有更新就**自动 +1 VERSION、写 CHANGELOG、改 pbxproj，直接 push main**，然后 `gh workflow run build.yml`。
- 风险：上游当前领先 334 个提交，`fork/patches` 已经打不上（见 §6），这个工作流一旦启用就会
  在 main 上留下构建不出来的版本并自动发版。

## 5. 验证手段（本机 Linux 能做什么）

| 能做的 | 怎么做 |
| --- | --- |
| overlay 能否合入 | `python3 scripts/apply_fork_overlay.py`（幂等，跑完 `upstream/` 是 modified 状态，属正常） |
| 构建脚本语法 | `python3 -m py_compile scripts/*.py` |
| Go 核心单测 | 需要本机 Go 1.24.1+（当前**未安装**）+ 先合 overlay，然后 `cd upstream/native && go test ./...` |
| 远端是否真有提交 | `git ls-remote` / GitHub API |
| **不能做的** | Xcode/tvOS 构建、`swift test`、真机验证 → 只能靠 GitHub Actions |

## 6. 已知风险与待办

1. **fork 上 Actions 未注册**（已在 2026-12-15 解决）：clone 后 `GET /repos/.../actions/workflows`
   返回 `total_count: 0`，`workflow_dispatch` 403。**向 main 推一次提交后自动注册**，
   现在两个工作流都是 `active`。同上游的其它 fork（ZhelinCheng、Pupildan）本来就正常，
   说明这是 fork 的首次确认闸，不是账号级关闭。
2. **token 权限差一格**：当前 token 的 Actions 是 **Read-only**，即使工作流注册好，也**不能**
   `workflow_dispatch`（也读不到 `/actions/permissions`）。需要补 **Actions: Read and write**。
   `Workflows: Read and write` 已验证可用（能推送改过的 `build.yml`）。
3. **overlay 落后上游**：`fa7d948`（2026-12-08）→ 上游 `86241ca`，落后 334 个提交；
   实测在 `86241ca` 上 `app_categories.go.patch` 打不上。**升 submodule 前必须先重排补丁**，
   否则构建必失败。
4. **`sync-upstream.yml` 会自动改代码并直推 main**：2026-12-15 已把 `schedule` 注释掉（只留手动触发），
   因为上游领先 334 个提交且补丁打不上，启用定时会在 main 上连续产出坏版本并自动发版。
   **补丁重排 + 构建通过前不要恢复**。
5. **`swift test` 不在 CI 里**：`tvos/LogicTests` 的 32 个纯逻辑测试目前没有任何自动执行入口。
6. **版本三处漂移**：`VERSION=2.66` vs `pbxproj=2.55`。
7. **release 用 `gh release create`，tag 由 gh 自动建**；若要改「push 即构建」，必须把
   「构建」和「发版」拆开，否则每个不带版本号的提交都会让 prepare 失败。
