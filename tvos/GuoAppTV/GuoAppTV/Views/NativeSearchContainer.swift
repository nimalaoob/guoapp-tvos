import SwiftUI
import UIKit

/// tvOS 原生搜索界面（UIKit 的 UISearchController + UISearchContainerViewController）：
/// 顶部搜索框与键盘，下方是 SwiftUI 的结果视图，联想词显示在键盘旁。
///
/// 不用 SwiftUI 的 `.searchable`：它会把绑定的文字回写进搜索框，用 iPhone 输入中文时
/// 回写会打断输入法的组字（拼音候选消失、字母重复成「ww」）。这里只读搜索框、从不回写
///（唯一的写入是用户选了联想词）。组字在 iPhone 上进行，电视端只收到上屏的文字。
struct NativeSearchContainer<Results: View>: UIViewControllerRepresentable {
    let model: SearchModel
    let suggestions: [String]
    let prompt: String
    @ViewBuilder let results: () -> Results

    func makeCoordinator() -> Coordinator {
        Coordinator(model: model)
    }

    func makeUIViewController(context: Context) -> UISearchContainerViewController {
        let resultsController = UIHostingController(rootView: results())
        resultsController.view.backgroundColor = .clear
        let searchController = UISearchController(searchResultsController: resultsController)
        searchController.searchResultsUpdater = context.coordinator
        searchController.obscuresBackgroundDuringPresentation = false
        searchController.searchBar.placeholder = prompt
        searchController.searchBar.autocorrectionType = .no
        searchController.searchBar.spellCheckingType = .no
        searchController.searchBar.autocapitalizationType = .none
        context.coordinator.searchController = searchController
        context.coordinator.resultsController = resultsController
        let container = FocusRestoringSearchContainerViewController(searchController: searchController)
        container.view.backgroundColor = UIColor(TVTheme.background)
        return container
    }

    func updateUIViewController(_ container: UISearchContainerViewController, context: Context) {
        // 不要在这里替换 resultsController.rootView。
        //
        // SwiftUI 在父视图任何状态变化时都会调 updateUIViewController。搜索结果视图持有的是
        // @ObservedObject model，本来就会自己收到更新；再在这里整体换根，等于让 SwiftUI 在
        // tvOS 系统键盘下方反复重建整棵焦点树。实测表现为：输入一两个字母后，Siri Remote
        // 无法离开键盘上初始的那个字母，删字、选字、移动光标全部失效（再进应用仍复现，
        // 因为每次输入都会重新制造）。所以结果视图只建一次，整页生命周期内保持不变。
        context.coordinator.apply(suggestions: suggestions)
    }

    @MainActor
    final class Coordinator: NSObject, UISearchResultsUpdating {
        let model: SearchModel
        weak var searchController: UISearchController?
        var resultsController: UIHostingController<Results>?
        private var appliedSuggestions: [String] = []

        init(model: SearchModel) {
            self.model = model
        }

        func updateSearchResults(for searchController: UISearchController) {
            // 只读，不回写搜索框。
            model.update(text: searchController.searchBar.text ?? "")
        }

        /// 选了键盘旁的联想词：填进搜索框并搜索（这时没有在组字，写入是安全的）。
        func updateSearchResults(for searchController: UISearchController, selecting searchSuggestion: any UISearchSuggestion) {
            let text = searchSuggestion.localizedSuggestion ?? ""
            searchController.searchBar.text = text
            model.update(text: text)
        }

        func apply(suggestions: [String]) {
            guard suggestions != appliedSuggestions, let searchController else { return }
            appliedSuggestions = suggestions
            searchController.searchSuggestions = suggestions.prefix(8).map {
                UISearchSuggestionItem(localizedSuggestion: $0)
            }
        }
    }
}

/// tvOS 的系统键盘由 UISearchContainerViewController 托管。标签页被复用（切页、应用挂起再回来）
/// 时，容器可能回来却没有有效的第一响应者：键盘画在屏上，但遥控器按任何方向都不动。
/// 这里只在「重新可见且键盘没有第一响应者」时认领一次焦点，不干预正在进行的输入。
final class FocusRestoringSearchContainerViewController: UISearchContainerViewController {
    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        restoreTextFocusIfNeeded()
    }

    private func restoreTextFocusIfNeeded() {
        // 搜索框已经是第一响应者说明焦点健康，什么都不做（避免打断正在组字的输入）。
        let searchBar = searchController.searchBar
        guard view.window != nil, !searchBar.isFirstResponder else { return }
        _ = searchBar.becomeFirstResponder()
        setNeedsFocusUpdate()
        updateFocusIfNeeded()
    }
}
