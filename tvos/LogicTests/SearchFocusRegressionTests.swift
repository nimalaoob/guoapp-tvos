import Foundation
import Testing

/// Bug 1 的回归守卫：搜索容器**不得**在 `updateUIViewController` 里替换结果视图的 rootView。
///
/// 这是那个 bug 的真正根因，而它属于 UIKit 焦点行为，在无头环境里跑不出来（要真实
/// Siri Remote）。所以这里退一步，用源码判据守住根因本身：只要有人把
/// `resultsController.rootView = ...` 写回 `updateUIViewController`，这个测试立刻失败。
///
/// 为什么不测行为：`UIViewControllerRepresentable.updateUIViewController` 是否被调用、
/// 以及系统键盘的焦点树怎么重建，都只在真实 tvOS 运行时可见；模拟器里也复现不了遥控器
/// 那种「离不开初始字母」的表现。用源码判据至少能保证这次修好的写法不会被无意改回去。
struct SearchFocusRegressionTests {
    /// 仓库根下的搜索容器源码。用 #filePath 推路径，避免依赖 `swift test` 的工作目录。
    private static var containerSource: String {
        get throws {
            let testFile = URL(fileURLWithPath: #filePath)      // tvos/LogicTests/SearchFocusRegressionTests.swift
            let packageRoot = testFile.deletingLastPathComponent().deletingLastPathComponent()
            let source = packageRoot
                .appendingPathComponent("GuoAppTV/GuoAppTV/Views/NativeSearchContainer.swift")
            return try String(contentsOf: source, encoding: .utf8)
        }
    }

    /// 取出 `updateUIViewController` 的函数体（按大括号配对，遇到注释里的括号不会误判）。
    private static func updateBody(_ source: String) -> String? {
        guard let start = source.range(of: "func updateUIViewController(") else { return nil }
        guard let open = source[start.upperBound...].firstIndex(of: "{") else { return nil }
        var depth = 0
        var index = open
        while index < source.endIndex {
            let char = source[index]
            if char == "{" { depth += 1 }
            if char == "}" {
                depth -= 1
                if depth == 0 { return String(source[source.index(after: open)..<index]) }
            }
            index = source.index(after: index)
        }
        return nil
    }

    /// 去掉整行注释。函数体里的说明文字本来就会提到 rootView（解释为什么不能这么写），
    /// 不剥掉的话测试会把「正确代码」判成 bug。
    private static func stripComments(_ body: String) -> String {
        body
            .split(separator: "\n", omittingEmptySubsequences: false)
            .map { line -> Substring in
                guard let range = line.range(of: "//") else { return line }
                return line[line.startIndex..<range.lowerBound]
            }
            .joined(separator: "\n")
    }

    @Test func updateDoesNotRebuildResultsRootView() throws {
        let body = try #require(Self.updateBody(try Self.containerSource), "找不到 updateUIViewController")
        let code = Self.stripComments(body)
        #expect(
            !code.contains("rootView"),
            "updateUIViewController 里又出现了 rootView 赋值：SwiftUI 每次状态变化都会调它，"
                + "等于在系统键盘下方反复重建焦点树，会让遥控器无法移动光标/删字。"
                + "结果视图持有 @ObservedObject model，本来就自己收更新，只建一次即可。"
        )
    }

    /// 结果视图必须在 makeUIViewController 里建好（否则不更新就永远没有内容）。
    @Test func resultsViewStillBuiltOnce() throws {
        let source = try Self.containerSource
        #expect(source.contains("UIHostingController(rootView: results())"))
    }

    /// 焦点恢复只允许在「重新可见且键盘没有第一响应者」时认领，不能无条件抢焦点，
    /// 否则会打断正在组字的输入（中文拼音输入时尤其明显）。
    @Test func focusRestoreIsGuarded() throws {
        let source = try Self.containerSource
        #expect(source.contains("!searchBar.isFirstResponder"))
        #expect(source.contains("viewDidAppear"))
    }
}
