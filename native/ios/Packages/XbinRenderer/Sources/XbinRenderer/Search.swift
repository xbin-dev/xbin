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
    var place = SearchPlace.bar
    /// It is open as soon as it is there, and says when it is closed (a tab's, ``TabSearch``).
    var opens = false
    var ended: (@MainActor () -> Void)?
    @Environment(\.xbin) private var cx
    @State private var opened = false
    @State private var deleted = SearchTokens()
    /// A suggestion was just submitted: SwiftUI submits the search once more, right after its button.
    @State private var chose = false
    @FocusState private var focused: Bool

    func body(content: Content) -> some View {
        if node.value("search") != nil {
            let text = mainBinding(
                get: { Props.text(node.value("search")) ?? "" },
                set: { v in
                    // (SwiftUI sets the words it has when a token goes too: no news, and a list would load again)
                    if v != Props.text(node.value("search")) ?? "" { cx?.emit(node, "search", ["value": .string(v)]) }
                }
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
                .searchable(text: text, tokens: tokens, isPresented: $opened, placement: placement,
                            prompt: search.placeholder.map { Text(verbatim: $0) }) { token in
                    if let symbol = XbinIcons.symbol(token.icon) {
                        Label(token.label, systemImage: symbol)
                    } else {
                        Text(verbatim: token.label)
                    }
                }
                .searchFocused($focused)
                .onSubmit(of: .search) { if !chose { submit(Props.text(n.value("search")) ?? "") } }
                .modifier(SearchScopesModifier(scopes: search.scopes, selection: scope))
                .searchSuggestions {
                    ForEach(search.suggestions) { s in
                        Button {
                            chose = true
                            submit(s.value)
                            Task { @MainActor in chose = false }
                        } label: {
                            Label(s.label, systemImage: XbinIcons.symbol(s.icon) ?? XbinIcons.UI.search)
                        }
                        .foregroundStyle(XbinColor.text)
                    }
                }
                .onAppear {
                    ask(search.focus)
                    guard opens else { return }
                    navTrace("search of \(n.key) opens")
                    // (once the bar has its button: an iPad's took no note of a search that was open before it was there)
                    Task { @MainActor in
                        try? await Task.sleep(for: .milliseconds(60))
                        opened = true
                        focused = true
                    }
                }
                .onChange(of: opened) { _, now in
                    navTrace("search of \(n.key) open \(now)")
                    if !now { ended?() }
                }
                .onChange(of: search.focus) { _, now in ask(now) }
        } else {
            content
        }
    }

    private var placement: SearchFieldPlacement {
        switch place {
        case .bar: return .automatic
        case .title(let always): return .navigationBarDrawer(displayMode: always ? .always : .automatic)
        }
    }

    private func ask(_ value: String?) {
        guard cx?.takesFocus == true, node.memory.focus.take(value) else { return }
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
