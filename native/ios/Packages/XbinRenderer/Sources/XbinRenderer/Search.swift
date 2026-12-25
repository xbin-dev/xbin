#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `search` present (even "") → a search field; `search {value}` reports it.
/// Rev 2: the return key (or a suggestion) reports `submit {value}`; `scopes`
/// show under the field while searching (`scope {value}`); `suggestions`
/// list under it while it has focus. Rev 4 (D419): `searchPlaceholder` its
/// words while empty, `searchTokens` the filters already in it — one deleted
/// is gone at once and reported by `remove-token` — and `searchFocus` opens
/// it with the keyboard up, at each new value (``FocusToken``).
struct SearchModifier: ViewModifier {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @State private var opened = false
    @State private var asked = FocusToken()
    @State private var deleted = SearchTokens()
    @FocusState private var focused: Bool

    func body(content: Content) -> some View {
        if node.value("search") != nil {
            let text = mainBinding(
                get: { Props.text(node.value("search")) ?? "" },
                set: { cx?.emit(node, "search", ["value": .string($0)]) }
            )
            let search = SearchProps(node)
            let context = cx
            let n = node
            let submit = { (value: String) in
                if Props.text(n.value("search")) != value { context?.emit(n, "search", ["value": .string(value)]) }
                if n.listens(to: "submit") { context?.emit(n, "submit", ["value": .string(value)]) }
            }
            let scope = mainBinding(
                get: { SearchProps(n).scope ?? "" },
                set: { v in if v != SearchProps(n).scope { context?.emit(n, "scope", ["value": .string(v)]) } }
            )
            let tokens = mainBinding(
                get: { deleted.shown(SearchProps(n).tokens) },
                set: { left in
                    guard n.listens(to: "remove-token") else { return } // (none to answer: it stays)
                    for id in deleted.removed(from: SearchProps(n).tokens, left: left) {
                        context?.emit(n, "remove-token", ["id": .string(id)])
                    }
                }
            )
            content
                .searchable(text: text, tokens: tokens, isPresented: $opened,
                            prompt: search.placeholder.map { Text(verbatim: $0) }) { token in
                    if let symbol = XbinIcons.symbol(token.icon) {
                        Label(token.label, systemImage: symbol)
                    } else {
                        Text(verbatim: token.label)
                    }
                }
                .searchFocused($focused)
                .onSubmit(of: .search) { submit(Props.text(n.value("search")) ?? "") }
                .modifier(SearchScopesModifier(scopes: search.scopes, selection: scope))
                .searchSuggestions {
                    ForEach(search.suggestions) { s in
                        Button { submit(s.value) } label: {
                            Label(s.label, systemImage: XbinIcons.symbol(s.icon) ?? XbinIcons.UI.search)
                        }
                        .foregroundStyle(XbinColor.text)
                    }
                }
                .onAppear { ask(search.focus) }
                .onChange(of: search.focus) { _, now in ask(now) }
        } else {
            content
        }
    }

    private func ask(_ value: String?) {
        guard asked.take(value) else { return }
        opened = true
        focused = true
    }
}

/// The search field's scopes, when there are any.
private struct SearchScopesModifier: ViewModifier {
    let scopes: [SearchProps.Option]
    let selection: Binding<String>

    func body(content: Content) -> some View {
        if scopes.isEmpty {
            content
        } else {
            content.searchScopes(selection) {
                ForEach(scopes) { Text(verbatim: $0.label).tag($0.value) }
            }
        }
    }
}
#endif
