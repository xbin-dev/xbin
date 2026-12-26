#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// `tabs style="bar"` that is a tile's whole view, in the app's own stack
// (XbinRenderOptions.hostNavigation). There is one navigation bar, the app's,
// and nothing a screen inside a TabView says of a bar reaches it: a stack of
// the tab's own drew neither a title nor a button (a chat's Move was nowhere,
// 2026-12-25). So the bar of the screen in front is said beside the TabView,
// what a tab's `nav` pushes goes onto the app's stack, over the tabs, and a
// bottom toolbar stands above the tab bar.

/// What the tab in front and the bar said for it tell each other.
@MainActor @Observable
final class TabsBar {
    /// The search of the screen in front is open.
    var searching = false
    /// The screens over the tabs that were left (``TabPushes``).
    var left = LeftScreens()
    /// How often a tab's list was made (``TabScrolls`` looks for it again).
    var lists = 0
}

private struct TabsBarKey: EnvironmentKey {
    static let defaultValue: TabsBar? = nil
}

extension EnvironmentValues {
    /// In a tab of the tile's bar of tabs, on the app's stack.
    var xbinTabsBar: TabsBar? {
        get { self[TabsBarKey.self] }
        set { self[TabsBarKey.self] = newValue }
    }
}

/// The search field of a list in a tab: the list's first row, so it stands
/// under the title and goes by with the rows. The system's own there would
/// lie at the screen's foot, where the tabs are; a tap opens that one, over
/// the keyboard, with its filters and suggestions.
struct TabSearchRow: View {
    let screen: XbinNode
    @Environment(\.xbinTabsBar) private var bar
    @ScaledMetric(relativeTo: .body) private var height: CGFloat = 38

    var body: some View {
        let words = Props.text(screen.value("search")) ?? ""
        let hint = SearchProps(screen).placeholder ?? "Search"
        Button { bar?.searching = true } label: {
            HStack(spacing: 6) {
                Image(systemName: XbinIcons.UI.search).accessibilityHidden(true)
                Text(verbatim: words.isEmpty ? hint : words)
                    .foregroundStyle(words.isEmpty ? XbinColor.muted : XbinColor.text)
                    .lineLimit(1)
                Spacer(minLength: 0)
            }
            .foregroundStyle(XbinColor.muted)
            .padding(.horizontal, 12)
            .frame(minHeight: height)
            .background(XbinColor.fill, in: Capsule())
            .contentShape(Rectangle().inset(by: -3))
        }
        .buttonStyle(.plain)
        .accessibilityIdentifier("tab-search")
        .listRowInsets(EdgeInsets(top: 4, leading: 16, bottom: 8, trailing: 16))
        .listRowSeparator(.hidden)
        .listRowBackground(Color.clear)
        .selectionDisabled()
    }
}

/// The search of a screen in a tab. A list's opens from its first row on a
/// phone (``TabSearchRow``), another screen's, and an iPad's, from the bar.
struct TabSearch: ViewModifier {
    let screen: XbinNode
    let bar: TabsBar
    @Environment(\.horizontalSizeClass) private var width
    @Environment(\.xbin) private var cx

    func body(content: Content) -> some View {
        if screen.value("search") == nil {
            content
        } else if width == .regular || !TabsState.searchesInList(screen) {
            content.modifier(SearchModifier(node: screen)).modifier(InBar())
        } else if bar.searching {
            content.modifier(SearchModifier(node: screen, opens: true, ended: { [bar] in bar.searching = false })).modifier(InBar())
                .background { SearchOpener() }
        } else {
            content.onChange(of: SearchProps(screen).focus, initial: true) { _, now in
                if cx?.takesFocus == true, screen.memory.focus.take(now) { bar.searching = true }
            }
        }
    }

    /// The system's field, a button of the bar until it is open: at the
    /// screen's foot it stood under the tabs.
    private struct InBar: ViewModifier {
        func body(content: Content) -> some View {
            content.searchToolbarBehavior(.minimize)
                .toolbar { DefaultToolbarItem(kind: .search, placement: .topBarTrailing) }
        }
    }
}

/// Opens the system's search field once the bar has it, the caret in it.
/// SwiftUI is told that the search is presented, and makes its controller,
/// but whether it then opened it was luck: one run in six of the app it did
/// not (a tap, the tabs gone, no field: 2026-12-26), and in the hosted tests'
/// window it never did, `isPresented` set from the first drawing or later. So
/// the controller is made active here, at each frame from the first on which
/// the bar has it, until it is and its field is being written in.
private struct SearchOpener: UIViewRepresentable {
    func makeUIView(context: Context) -> Opener { Opener() }
    func updateUIView(_ v: Opener, context: Context) {}
    static func dismantleUIView(_ v: Opener, coordinator: ()) { v.done() }

    final class Opener: UIView {
        private var frames: CADisplayLink?
        private var seen = 0

        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
        }

        @available(*, unavailable) required init?(coder: NSCoder) { fatalError("not from a nib") }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            done()
            guard window != nil else { return }
            seen = 0
            let link = CADisplayLink(target: self, selector: #selector(step))
            link.add(to: .main, forMode: .common)
            frames = link
        }

        func done() {
            frames?.invalidate()
            frames = nil
        }

        @objc private func step() {
            seen += 1
            guard seen < 300 else { navTrace("search: the bar never had its field"); return done() } // (nothing to open: a screen that went)
            guard let c = TabScrolls.Probe.screen(over: self)?.navigationItem.searchController else { return }
            let field = c.searchBar.searchTextField
            if !c.isActive {
                c.isActive = true
            } else if field.window != nil, !field.isFirstResponder {
                field.becomeFirstResponder()
            } else if field.isFirstResponder {
                navTrace("search: open at frame \(seen)")
                done()
            }
        }
    }
}

/// A tab's content there: its screen, or its `nav`'s first (the next: ``TabPushes``).
struct HostedTabPane: View {
    let tab: XbinNode
    let bar: TabsBar
    /// The tab in front.
    let current: Bool

    var body: some View {
        content.background { TabScrolls(current: current, shows: TabsState.screen(tab)?.key ?? "", lists: bar.lists, bar: bar) }
            .environment(\.xbinTabsBar, bar)
            .toolbarVisibility(bar.searching ? .hidden : .automatic, for: .tabBar)
    }

    @ViewBuilder
    private var content: some View {
        if let screen = TabsState.screen(tab) {
            let over = TabsState.stack(tab).map { current && bar.left.shown(of: $0.children) > 1 } ?? false
            LiveNode(key: screen.key) { NodeView(node: $0).environment(\.xbinNav, XbinNavFlags(inNavigation: true, covered: over, inTab: true)) }
        } else {
            TabPane(tab: tab)
        }
    }
}

/// What the `nav` of the tab in front has over its first screen, pushed onto
/// the app's stack from beside the TabView — not from inside a tab: a TabView
/// builds what is in its tabs as it needs it, and once it is covered it may
/// let go of it. A sheet that opened over a pushed screen took the tab's
/// content with it, SwiftUI then unset the push, the tile heard Back and
/// dropped the screen and the sheet's form, and a blank screen was left
/// (Edit on an automation opened by its link, 2026-12-26). The tree's sheets
/// are presented from the screen in front, as a collapsed split's are.
struct TabPushes: ViewModifier {
    /// On the app's stack (elsewhere each tab has a stack of its own).
    let hosted: Bool
    /// The `nav` in front (nil: that tab has none).
    let nav: XbinNode?
    let bar: TabsBar
    let topSheets: Bool
    @Environment(\.xbin) private var cx
    @Environment(\.xbinImages) private var images
    @Environment(\.xbinCompact) private var compact

    func body(content: Content) -> some View {
        if hosted { pushes(content) } else { content.modifier(SplitSheets(owner: topSheets, active: true)) }
    }

    private func pushes(_ content: Content) -> some View {
        let screens = nav?.children ?? []
        let keys = screens.map(\.key)
        let shown = bar.left.shown(of: screens)
        let n = nav
        let context = cx
        let tabs = bar
        let leave: @MainActor (Int) -> Void = { depth in
            navTrace("tabs \(n?.key ?? "") pop to \(depth) of \(keys.count)")
            guard let n, depth < shown else { return }
            tabs.left.leave(to: depth, of: screens)
            context?.emit(n, "pop", ["depth": .int(Int64(depth))])
        }
        let over = mainBinding(get: { shown > 1 }, set: { (open: Bool) in if !open, shown > 1 { leave(1) } })
        let carried = CarriedXbinEnvironment(cx: cx, images: images, compact: compact)
        return content
            .modifier(SplitSheets(owner: topSheets, active: shown <= 1))
            .navigationDestination(isPresented: over) {
                if shown > 1 {
                    HostedNavLevel(screens: Array(keys.prefix(shown)), index: 1, carried: carried, topSheets: topSheets, pop: leave)
                        .modifier(carried)
                        .modifier(PushedChrome())
                }
            }
    }
}

/// The bar of the screen in front, said for it beside the TabView: a view of
/// its own by screen, so the tabs keep theirs as the bar changes.
struct TabScreenBar: View {
    let tabs: XbinNode
    let bar: TabsBar

    var body: some View {
        if let screen = TabsState(tabs).current.flatMap(TabsState.screen) {
            Color.clear.modifier(ScreenBar(node: screen, tabs: bar)).id(screen.id)
                .onChange(of: screen.id) { bar.searching = false }
        }
    }
}

/// Tells the app's navigation bar which list scrolls under it: the tab's in
/// front. The bar looks for one in the screen it is over, and that is the
/// TabView — without this a large title stood still as the rows went by.
struct TabScrolls: UIViewRepresentable {
    let current: Bool
    /// What the tab shows: another list is looked for when it changes.
    let shows: String
    /// …and when a list was made anew: a plain one in place of the grouped one the grey rows stood in is another
    /// list, and the bar went on following the one that was gone — with no title over the new one (2026-12-26).
    let lists: Int
    let bar: TabsBar

    func makeUIView(context: Context) -> Probe { Probe() }

    func updateUIView(_ v: Probe, context: Context) {
        v.current = current
        v.bar = bar
        v.shows = shows
        v.look()
    }

    final class Probe: UIView {
        var current = false
        /// (the hosted tests open the tab's search by it, as its row does)
        weak var bar: TabsBar?
        var shows = ""
        private var tries = 0
        /// A list was found since the last ``look()``.
        private var found = false
        /// The list the bar was last told of.
        private weak var told: UIScrollView?

        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
            isHidden = true
        }

        @available(*, unavailable) required init?(coder: NSCoder) { fatalError("not from a nib") }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            look()
        }

        /// (what the tab says of the bar is taken in the same update as this: after it)
        func look() {
            guard current else { told = nil; return }
            tries = 0
            found = false
            DispatchQueue.main.async { [weak self] in self?.attempt() }
        }

        /// (the list is laid out a moment after the tab is; and one that takes
        /// another's place comes while that one still leaves: the first found
        /// is not the last word, or the title went with the list that left —
        /// a filter of the agent's chats, 2026-12-26. Looking on is for the
        /// screen in front: laying out the bar while another is pushed over it
        /// moved what that one had scrolled to)
        private func attempt() {
            guard current, window != nil else { return }
            if let list = list(), Self.inHand(list) { // (looked at again once it is let go of: this doesn't count as a try)
                DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { [weak self] in self?.attempt() }
                return
            }
            if let list = list(), let top = Self.screen(over: self), let nav = top.navigationController {
                if !found || nav.topViewController === top, told !== list || top.contentScrollView(for: .top) !== list { follow(list, top, nav) }
                found = true
            }
            tries += 1
            guard tries < 20 else { return }
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { [weak self] in self?.attempt() }
        }

        /// The bar follows `list`. One at its top is under all of the bar: the
        /// large title is out, which the bar only does by itself when a finger
        /// pulls the list down.
        private func follow(_ list: UIScrollView, _ top: UIViewController, _ nav: UINavigationController) {
            told = list
            let atTop = list.contentOffset.y <= -list.adjustedContentInset.top + 1
            navTrace("tabs: \(shows) scrolls the bar, at \(list.contentOffset.y) of \(list.adjustedContentInset.top), top \(atTop)")
            top.setContentScrollView(list, for: .top)
            guard atTop else { return }
            Self.pullOut(list, nav)
            navTrace("tabs: \(shows) now at \(list.contentOffset.y) of \(list.adjustedContentInset.top), bar \(nav.navigationBar.frame.height)")
        }

        /// A finger is on `list`, or it still goes on from one: nothing else moves it then. The title brought out in the
        /// moment a finger came down took the swipe, left the list where it was, and the next tap went nowhere — one
        /// tap in some hundreds (2026-12-26).
        static func inHand(_ list: UIScrollView) -> Bool { list.isTracking || list.isDragging || list.isDecelerating }

        /// Brings the large title out over a list that is at its top, and that nobody holds.
        static func pullOut(_ list: UIScrollView, _ nav: UINavigationController) {
            guard !inHand(list) else { return }
            list.contentOffset.y -= 200 // (more than the bar can grow by)
            nav.view.setNeedsLayout()
            nav.view.layoutIfNeeded()
            list.contentOffset.y = -list.adjustedContentInset.top
        }

        /// The first list of the tab this stands in.
        private func list() -> UIScrollView? {
            var v = superview
            while let at = v, !(at.next is UITabBarController) {
                if let found = Self.scroller(in: at) { return found }
                if at.next is UIViewController { return nil } // (the tab's own, and nothing in it scrolls)
                v = at.superview
            }
            return nil
        }

        static func scroller(in view: UIView) -> UIScrollView? {
            if let s = view as? UIScrollView, !(s is UITextView), s.bounds.height > 120 { return s }
            for sub in view.subviews { if let s = scroller(in: sub) { return s } }
            return nil
        }

        /// The screen of the app's stack that `view` is in.
        static func screen(over view: UIView) -> UIViewController? {
            var r: UIResponder? = view
            var screen: UIViewController?
            while let at = r {
                if at is UINavigationController { return screen }
                if let c = at as? UIViewController { screen = c }
                r = at.next
            }
            return nil
        }
    }
}

/// A `toolbar place="bottom"` of a screen in a tab: its items spread out above
/// the tab bar, each on glass as the system's own bar has them, words bare.
struct TabBottomBar: View {
    let items: [XbinNode]

    var body: some View {
        HStack(spacing: 0) {
            ForEach(Array(items.enumerated()), id: \.element.id) { i, item in
                if i > 0 { Spacer(minLength: 8) }
                if item.type == "text" {
                    BarWords(node: item)
                } else {
                    NodeView(node: item).fixedSize()
                        .padding(.horizontal, 12)
                        .frame(minWidth: 44, minHeight: 44)
                        .glassEffect(.regular.interactive(), in: Capsule())
                }
            }
        }
        .environment(\.xbinPlacement, .toolbar)
        .frame(maxWidth: .infinity)
        .padding(.horizontal, 20)
        .padding(.bottom, 8)
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge) // (as the bars)
    }
}
#endif
