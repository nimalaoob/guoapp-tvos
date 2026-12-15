# 两个 Bug 的问题分析报告（2026-12-15）

本报告先于代码修改提交。所有结论都来自**真实红果站源实测**（本地跑 Go 核心探针，
`go1.27.5`，直接调上游 App 接口），不是推断。

---

## Bug 1：搜索输入框光标和遥控器操作异常

### 1.1 对应源代码文件

| 文件 | 角色 |
|---|---|
| `tvos/GuoAppTV/GuoAppTV/Views/NativeSearchContainer.swift` | 73 行，`UIViewControllerRepresentable` 包 `UISearchContainerViewController` |
| `tvos/GuoAppTV/GuoAppTV/Views/SearchView.swift` | 172 行，`NavigationStack` + 结果网格 |
| `tvos/GuoAppTV/GuoAppTV/Views/SearchModel.swift` | 130 行，防抖搜索 + 联想词 |

### 1.2 当前实现逻辑

搜索页是「UIKit 系统搜索框 + SwiftUI 结果视图」的混合体：

1. `NativeSearchContainer.makeUIViewController` 建 `UISearchController`，把
   `UIHostingController(rootView: results())` 设为 `searchResultsController`。
2. `updateSearchResults(for:)` 只读 `searchBar.text` 传给 `SearchModel`，**从不回写搜索框**
   （注释里写明：回写会打断 iPhone 中文输入的组字）。
3. `updateUIViewController` 每次 SwiftUI 刷新都执行
   `resultsController?.rootView = results()`。

### 1.3 发现的具体问题

**问题 A（决定性）：每次 SwiftUI 刷新都替换整个结果视图的根，连带重建 tvOS 焦点树。**

```swift
func updateUIViewController(_ container: UISearchContainerViewController, context: Context) {
    context.coordinator.resultsController?.rootView = results()   // ← 每次都整体换根
    context.coordinator.apply(suggestions: suggestions)
}
```

`results()` 是 `@ViewBuilder` 闭包，返回的 `SearchResultsView` 里
`@ObservedObject var model` —— 也就是说**这个视图本来就会自己收到更新**。
外层再在每次 `updateUIViewController` 里整体换根，等于让 SwiftUI 在系统键盘下方
反复重建焦点树。

触发链正好对应用户描述：

- 输入 `a` → `model.query` 变 → `SearchModel` `@Published` 发通知 → `SearchView`
  重建 → `updateUIViewController` → `rootView` 整体替换 → 焦点树重建。
- 输入第二个 `a` → 再来一遍。
- 结果区每次刷新（骨架 → 结果、变暗 → 替换）也各触发一次。
- tvOS 26 上焦点因此被卡在键盘初始的 `a` 键上：**键盘看得见、按方向键不动**。

用户「退出应用重新进入仍然存在」也解释得通：这不是一次性状态污染，
是**每次输入都会重新制造**的结构性问题。Issue
[lukaschan/guoapp-tvos#6](https://github.com/lukaschan/guoapp-tvos/issues/6)
（「搜索界面移动不了」，2026-12-14 open）是同一现象。

**问题 B：标签页被复用后没有恢复第一响应者。**

`UISearchContainerViewController` 在标签切换、应用挂起再回来后，可能回来时
没有有效的 first responder —— 键盘画在屏上但不接收焦点。缺少一个
「变成可见且不在编辑时，重新认领焦点」的兜底。

**问题 C（次要，但会放大 A）：联想词写入时机。**

`apply(suggestions:)` 里 `searchController.searchSuggestions = ...`。联想词在
`liveSearch` 完成后才到，而每次结果刷新都会换根。联想词面板出现/消失本身也会
参与焦点竞争。当前没有约束「用户正在输入时不动联想词」，但它不是主因；
主因是 A。

### 1.4 根本原因

**在 `updateUIViewController` 里对 `UIHostingController.rootView` 做无条件的整体替换。**
SwiftUI 的 `UIViewControllerRepresentable` 在父视图任何状态变化时都会调
`updateUIViewController`；把「内容更新」也在这里做，就把「系统键盘的焦点宿主」
和「结果视图」绑进了同一次重建。

### 1.5 拟修改方案（最小范围）

1. `updateUIViewController` 里**不再替换 `rootView`**（结果视图自己持有
   `@ObservedObject model`，会自己更新）。只保留 `apply(suggestions:)`。
2. 新增 `FocusRestoringSearchContainerViewController: UISearchContainerViewController`，
   在 `viewDidAppear` 里「不在编辑且不是第一响应者」时重新
   `becomeFirstResponder()` + `setNeedsFocusUpdate()` / `updateFocusIfNeeded()`。
3. 联想词只在键盘不在编辑（或文字未变）时应用，避免输入过程中面板抖动抢焦点。

**不采用**上游 `ximory-com/guoapp-tvos` 分支 `fix/tvos-search-keyboard-focus`
的整套 `SwiftUI .searchable` 重写：那会把搜索框、联想词、结果区全部换成
系统实现，属于「重写搜索系统」，与本次「不做无关改版」的限制冲突。
该分支的两条有效经验（不换根、恢复第一响应者）已吸收进上面的方案。

### 1.6 可能影响的其他功能

- 搜索结果的实时刷新与「换关键词先变暗再替换」的表现应保持不变
  （`SearchResultsView` 自己观察 `model`）。
- 联想词功能保留，仅调整应用时机。
- iPhone 远程输入中文的组字不受影响（本来就不回写搜索框，改动也没有引入回写）。
- 搜索以外页面不受影响（只动搜索容器）。

---

## Bug 2：同一部剧的跨季关联不完整

### 2.1 对应源代码文件

| 文件 | 角色 |
|---|---|
| `tvos/GuoAppTV/GuoAppTV/Core/Logic/SeriesTitle.swift` | 标题 → `(base, part, unit)` 解析、`SeriesGrouping.group` 归组 |
| `tvos/GuoAppTV/GuoAppTV/Core/Logic/SeriesCache.swift` | 详情页查本系列（缓存 / 并发合并 / 三种结果） |
| `tvos/GuoAppTV/GuoAppTV/Core/SeriesLookup.swift` | 用核心 `catalog(query:)` 实现上面的搜索 |
| `tvos/GuoAppTV/GuoAppTV/Views/SeriesShelf.swift` | 详情页「本系列」横向货架 |
| `upstream/native/core/provider_hongguo_search_seasons.go` | 核心侧补季逻辑 `completeHongguoSearchSeasons` |
| `upstream/native/core/provider_hongguo_detail.go` | 详情，**含 `related_album_id` 但未使用** |

### 2.2 当前实现逻辑

1. 搜索页拿到结果后，`SeriesGrouping.group` 按
   「站源 + 规范化剧名 + 单位（季/部）」分桶，**桶键来自剧名**。
2. 详情页 `SeriesLookup.outcome(of:)` 用**当前这部剧的标题解析出的 base** 去
   核心搜一次（`catalog(query: base)`），再对结果做同样的剧名归组。
3. 核心侧 `completeHongguoSearchSeasons` 会在搜索时按 `base + 第N季` 逐季补查，
   但同样以**剧名字符串相等**为判据（`hongguoSearchText(base) == series.key`）。

### 2.3 真实站源数据（关键证据）

搜「空间囤货！末世求生」实测（联想接口，`tab_type=29` 当前根本不存在，
只回 11/1/2 三个页签，所以结果实际来自联想）：

| 季 | `series_title` | 解析出的 base |
|---|---|---|
| 第 1 季 | `空间囤货！我有四合院末世求生` | （无后缀，按剧名算第 1 部） |
| 第 2 季 | `空间囤货！末世求生我有四合院第二季` | `空间囤货!末世求生我有四合院` |
| 第 3 季 | `空间囤货！末世求生我有四合院第三季` | `空间囤货!末世求生我有四合院` |
| 第 4 季 | `空间囤货！末世求生我有四合院第四季` | `空间囤货!末世求生我有四合院` |
| 第 5 季 | `空间囤货！末世求生第五季` | `空间囤货!末世求生` |

**第 1 季和第 5 季的 base 与第 2/3/4 季的 base 都不是同一个字符串。**
所以：

- 从第 5 季进详情 → base = `空间囤货!末世求生` → 只匹配到它自己 → 归不出系列。
- 从第 1 季进详情 → 标题无后缀 → 按剧名找 `空间囤货!我有四合院末世求生` → 匹配不到。
- 从第 2/3/4 季进详情 → base 一致 → 能归出 2/3/4 三季，但**缺第 1、5 季**。

这正是用户描述的「从第五季进入找不到第一至第四季」。

**决定性发现：详情接口有权威关联字段。**

```
POST /novel/player/video_detail/v1/  {"series_id": "..."}
→ data.video_data.related_album_id = 7699702143464262680   （五季完全相同）
→ data.video_data.is_multi_season  = true
→ data.video_data.season_index     = 1/3/5/7/9（不是季号，是内部序号，不能当季号用）
```

五个 `series_id` 各不相同，但 `related_album_id` 完全一致：

| 季 | `series_id` | `related_album_id` | `season_index` |
|---|---|---|---|
| 1 | 7697561772433099800 | 7699702143464262680 | 1 |
| 2 | 7704236550736858174 | 7699702143464262680 | 3 |
| 3 | 7706971416553344024 | 7699702143464262680 | 5 |
| 4 | 7711775649454623768 | 7699702143464262680 | 7 |
| 5 | 7717375373431819288 | 7699702143464262680 | 9 |

反面对照（证明它不会乱合并）：

- 《聚宝盆》（裸剧名）**没有** `related_album_id`、没有 `is_multi_season` → 单部剧。
- 《聚宝盆，穷途尽处是富贵》同样没有 → 与《聚宝盆》**不会被合并**（正确）。
- `聚宝仙盆之杂灵根才是真BOSS` 全家（第 2/3/5/8/10–18 季）共享
  `album=7619198149772446782`；
  `聚宝仙盆灵界篇` 与 `聚宝仙盆神界篇` 共享另一个
  `album=7652284790778891326`。两组名字很像，但 album 不同 → **不会被误合并**。
- 同一 album 内 `content_type` 全为 `1004`（真人剧），尚未见跨形态混合。

**《聚宝盆》为什么「正常」：** 它本来就是单部剧（无 album、无多季），
现在进详情不显示「本系列」是**正确**的。它的「正常」指的是**没有被错误归组到
「聚宝仙盆」系列里**。本方案必须保证这一点不被破坏。

### 2.4 数据源的硬限制（必须说清楚，不能假装能做到）

- **搜索接口不返回 `related_album_id`。** 只有 `video_detail` 才有。
  联想记录字段只有：`category_list / celebrities / create_time / episode_cnt /
  episode_right_text / hot_score_data / pay_type / series_cover / series_id /
  series_intro / series_status / series_title / vid_list`。
- **没有「按 album 列出全部季」的接口。** 实测
  `/novel/player/album_detail/v1/` 存在但参数不被接受（`101001`），
  `album_season / video_album_detail / multi_season` 全部 404；
  `video_detail` 响应里也**不含**兄弟季的 `series_id`
  （162 KB 响应里只有自己那一个）。
- `season_index` **不是季号**（1/3/5/7/9），不能直接拿来做排序或显示。

**结论：一次请求拿全系列是不可能的。** 只能「逐季按名字搜 + 用 album id 校验」，
这恰好也是数据源允许的最省做法。

### 2.5 根本原因

**归组判据只有「剧名规范化后相等」，而数据源里同一系列的剧名会漂移**
（第 1 季无后缀、第 5 季少了「我有四合院」）。剧名不是可靠键。

**真正的可靠键 `related_album_id` 就在详情接口里，但整个代码库从未读取它**
（`grep -rn "album" upstream/native/core/` 只命中一处 HTML class 名）。

同时「搜索只返回当前季」这一点也需要澄清：不是搜索漏了，是**判据错**。
第 2/3/4 季能被找到并归组，恰恰证明数据源是返回它们的。

### 2.6 拟修改方案（最小范围）

分两层，都不动播放/解密/推荐/缓存/下载：

**第一层（Swift，主改）：详情页用 `related_album_id` 校验收到的季。**

1. `Core/Logic` 新增纯逻辑：给定当前剧的 album id 与候选季列表，
   只保留 album 相同（或 album 未知但剧名一致）的候选，再按季号排序。
2. `SeriesCache` 的搜索回调改为「先按当前标题搜，再用解析出的 base 搜」，
   合并去重后交给上面的校验器。
3. 校验器区分三种结果，不允许伪造：
   - `.found(group)`：album 一致的季 ≥ 2；
   - `.single`：搜成功但确实只有一部；
   - `.failed`：搜索失败（保留现有「没查到 · 重试」）。
4. 当前季永远保留在 group 里（不允许因为 album 缺失把自己滤掉）。

**第二层（Go，仅在必要时）：把 `related_album_id` 透出到 Drama。**

`upstream/` 是 submodule，**不能直接改**（每次构建会被 `apply_fork_overlay.py`
还原）。若 Swift 侧拿不到 album id，则在 `fork/patches/models.go.patch` 与
`fork/patches/provider_hongguo.go.patch` 里加字段并赋值；这是 fork 覆盖层的
正常用法，不动 submodule 本身。

**取舍说明：** 先做第一层并实测「Swift 侧能否从现有 `detail` 响应拿到 album id」。
`Drama` 模型目前没有该字段，`CoreClient.detail` 也只映射固定字段
（见 `Models.swift` 的 `init(dict:)`）——所以**第二层大概率是必须的**，
但仍按「最小改动 + 可回退」推进。

**明确不做：**
- 不把归组改成「剧名包含关键词就合并」（会误合并《聚宝盆》与「聚宝仙盆」）。
- 不用 `season_index` 当季号。
- 不在数据源没返回时补造季。
- 不改 `SeriesShelf` 的 UI。

### 2.7 可能影响的其他功能

- 搜索页的系列卡片（「共 N 季」）沿用同一套归组，会一起变准；
  需要回归《聚宝盆》不合并、不同站源不合并。
- 「继续观看」的 `newestPartPerSeries` 复用 `group`，同样受益，但要注意
  它只依赖剧名归组；album 校验属于「额外证据」，不能让它把单部剧判成系列。
- 详情页「观看下一部」依赖 `series.parts` 顺序，季号排序必须稳定。
- 核心侧补季（`completeHongguoSearchSeasons`）不动，避免影响搜索耗时。

---

## 三、测试计划（先写测试，再改代码）

### 3.1 纯逻辑测试（可在任何平台跑，不联网）

`tvos/LogicTests/` 新增：

- 搜索输入：
  - 连续输入 `aa` 只产生一次防抖搜索；
  - 快速连续换关键词时，旧结果不得覆盖新关键词；
  - 退出再进入，`query` / 结果状态可预期。
- 跨季归组：
  - 《聚宝盆》单部剧不并入「聚宝仙盆」；
  - 空间囤货五季（用 2.3 的真实标题）按 album 归成 1–5 季且顺序正确；
  - 从第 5 季进入也能拿到 1–4 季；
  - album 缺失时退回剧名判据，且不会把不相干的季拉进来；
  - 不同站源不合并；
  - 数据源只返回部分季时，结果只含真实存在的季，不伪造。

这些测试**不依赖网络**，用真实抓到的标题做 fixture。

### 3.2 真实站源验证（本地跑 Go 探针）

- 搜「聚宝盆」「空间囤货！末世求生」「空间囤货！末世求生第五季」，
  核对每季的 `related_album_id` 与剧名，确认判据分离正确。
- 从第 1 季、第 5 季两个方向进入，检查拿到的季集合。

### 3.3 构建与真机

- 本地 `python scripts/apply_fork_overlay.py` + `go build ./...`。
- CI（GitHub Actions）编 `hongguojian` 与 `zhenguojian` 两版。
- 真实 Apple TV 仍需人工验证的项，见最终交付报告。

---

## 四、风险与边界

| 风险 | 处理 |
|---|---|
| 破坏《聚宝盆》正常显示 | 它是单部剧（无 album / 无多季），album 校验会明确判为 `.single`；有专门回归测试 |
| 误合并「聚宝盆」与「聚宝仙盆」 | 两者 album 不同；有真数据对照测试 |
| 改到 submodule | 只通过 `fork/patches` 与 `fork/core` 覆盖层 |
| 拖慢详情页 | album 校验只用已有搜索结果，不新增网络请求；必要时只对 `.multi_season` 的剧启用 |
| 伪造缺失季 | 新增三态结果，区分「数据源没返回」与「匹配失败」 |
