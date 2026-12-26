#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `screen`: a `List` (style list), a `Form` (form) or a `ScrollView`
/// (scroll, the default) with a navigation title; its `toolbar`s go to the
/// bar (trailing, leading) or a bottom toolbar by `place`, a composer, a
/// `dock` or bar tabs dock at the bottom, sheets present over it. Outside a
/// navigation container it brings its own `NavigationStack`.
struct ScreenView: View {
    let node: XbinNode
    @Environment(\.xbinNav) private var nav

    var body: some View {
        if nav.inNavigation {
            ScreenContent(node: node)
        } else {
            // Its drawers go over the whole stack, bar included.
            NavigationStack {
                ScreenContent(node: node)
            }
            .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: false, inSheet: nav.inSheet, drawersHosted: true))
            .modifier(DrawersModifier(drawers: ScreenLayout(node).drawers))
        }
    }
}

private struct ScreenContent: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinNav) private var nav
    /// How much room there is, for a dock (Chat/Dock.swift).
    @State private var space = DockSpace()

    var body: some View {
        let layout = ScreenLayout(node)
        let foot = nav.inTab ? layout.bottomToolbar?.children ?? [] : []
        // (the rows' fade: as under a bar with words, ScreenLayout.fadesUnderBar; a tab's bar is not the system's)
        bar(ScreenBody(node: node, layout: layout)
            .scrollEdgeEffectStyle(!nav.inTab && layout.fadesUnderBar ? .hard : layout.floats ? .soft : .automatic, for: .bottom)
            .modifier(RefreshModifier(node: node)))
            .safeAreaInset(edge: .bottom, spacing: 0) {
                if !layout.docked.isEmpty || !foot.isEmpty { DockedStack(layout: layout, foot: foot, screen: space) }
            }
            .animation(.snappy(duration: 0.3), value: layout.docked.map(\.key)) // (a dock comes and goes with the rows' end)
            // (as tall as it is given, however much stands at its foot: else what doesn't fit made the room it was measured by)
            .frame(minHeight: layout.floats ? 0 : nil, maxHeight: layout.floats ? .infinity : nil, alignment: .bottom)
            .onGeometryChange(for: DockSpace.self) { g in
                DockSpace(full: g.size.height + g.safeAreaInsets.top + g.safeAreaInsets.bottom, free: g.size.height,
                          foot: g.safeAreaInsets.bottom > 0 && g.safeAreaInsets.bottom < 60)
            } action: { space = $0 }
            // Drawers the container doesn't draw (a split's column) go over
            // the content.
            .modifier(SheetsModifier(sheets: layout.sheets, drawers: nav.drawersHosted ? [] : layout.drawers))
            .onAppear { if node.listens(to: "appear") { cx?.emit(node, "appear") } }
    }

    /// Its bar — said for it where it stands in a tab (``TabScreenBar``).
    @ViewBuilder private func bar(_ content: some View) -> some View {
        if nav.inTab { content } else { content.modifier(ScreenBar(node: node)) }
    }
}

/// What a screen says of the navigation bar it is under: its title, its
/// buttons, its search field, whether it takes the host's ⋯.
struct ScreenBar: ViewModifier {
    let node: XbinNode
    /// Said beside the bar of tabs the screen stands in (BarTabs.swift):
    /// the bottom toolbar is the screen's own to draw, and the tabs have the
    /// foot, where its search would be (``TabSearch``).
    var tabs: TabsBar?
    @Environment(\.xbin) private var cx
    @Environment(\.xbinNav) private var nav
    @Environment(\.xbinHostMenu) private var hostMenu

    func body(content: Content) -> some View {
        let layout = ScreenLayout(node)
        let p = node.props
        let inTab = tabs != nil
        let large = ScreenLayout.largeTitle(node, pushed: nav.pushed && !inTab, inSheet: nav.inSheet)
        // the host's ⋯ joins this screen's own (XbinHostMenu): the root of the host's stack only
        let host = nav.pushed || nav.inSheet ? nil : hostMenu
        let takes = host != nil && ToolbarGroups(layout.toolbar).menu != nil
        let place = SearchPlace(node, bottom: inTab ? nil : layout.bottomToolbar, docked: !inTab && !layout.docked.isEmpty)
        // said once: under the large title at the root (the bar has the tile's own name there, and said it again under
        // that), and in a title that is a control, which has it
        let subtitle = p.nonEmpty("subtitle")
        let once = subtitle != nil && large && !nav.pushed && !nav.inSheet
        content
            .navigationTitle(p.string("title") ?? "")
            .navigationSubtitle(once || node.listens(to: "title") ? "" : subtitle ?? "")
            .navigationBarTitleDisplayMode(large ? .large : .inline)
            .toolbar {
                if once, let subtitle {
                    ToolbarItem(placement: .largeSubtitle) {
                        Text(verbatim: subtitle).font(.subheadline).foregroundStyle(XbinColor.muted).lineLimit(1)
                            .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                ScreenToolbar(toolbar: layout.toolbar, leading: layout.leadingToolbar,
                              bottom: nav.covered || inTab ? nil : layout.bottomToolbar, search: node.value("search") != nil && place == .bar,
                              hostMenu: takes ? host : nil, still: cx?.options.still == true)
                if node.listens(to: "title") {
                    // rev 3: the title switches what the screen shows (its words stay the back button's)
                    ToolbarItem(placement: .principal) {
                        TitleSwitch(title: p.string("title") ?? "", subtitle: p.nonEmpty("subtitle")) { cx?.emit(node, "title") }
                            .disabled(cx?.options.still == true)
                    }
                }
            }
            .onAppear { host?.merged(takes) }
            .onChange(of: takes) { _, now in host?.merged(now) }
            .modifier(ScreenSearch(node: node, place: place, tabs: tabs))
    }
}

/// A screen's search: the system's field, or in a tab the tab's.
private struct ScreenSearch: ViewModifier {
    let node: XbinNode
    let place: SearchPlace
    let tabs: TabsBar?

    func body(content: Content) -> some View {
        if let tabs { content.modifier(TabSearch(screen: node, bar: tabs)) } else { content.modifier(SearchModifier(node: node, place: place)) }
    }
}

/// A screen's title that is a control (rev 3): its words, a chevron, a tap.
struct TitleSwitch: View {
    let title: String
    let subtitle: String?
    let tap: () -> Void

    var body: some View {
        Button(action: tap) {
            VStack(spacing: 0) {
                HStack(spacing: 4) {
                    Text(verbatim: title).font(.headline).foregroundStyle(XbinColor.text).lineLimit(1).truncationMode(.tail)
                    Image(systemName: "chevron.down").font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted).accessibilityHidden(true)
                }
                if let subtitle { Text(verbatim: subtitle).font(.caption).foregroundStyle(XbinColor.muted).lineLimit(1) }
            }
            .frame(minHeight: 44)
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityAddTraits(.isHeader)
        .accessibilityIdentifier("screen-title")
    }
}

/// The screen's body by style. In a bar tab its scrolling content keeps
/// clear of the floating tab bar: a little more room at its end, so the
/// last row scrolls fully out from under the bar's glass.
private struct ScreenBody: View {
    let node: XbinNode
    let layout: ScreenLayout
    @Environment(\.xbinInTabBar) private var inTabBar
    @Environment(\.horizontalSizeClass) private var width
    @Environment(\.xbinNav) private var nav

    var body: some View {
        // A drag down the list, form or transcript takes the keyboard with
        // it (#30): it can always be put away (and Hide keyboard is over it).
        titled.safeAreaPadding(.bottom, inTabBar ? 16 : 0)
            .scrollDismissesKeyboard(.interactively)
            .modifier(SheetFitMeasure(active: nav.inSheet && !nav.pushed))
    }

    /// (in a tab the list is followed for it, BarTabs.swift; where the screen is no one list there is nothing to pull)
    @ViewBuilder private var titled: some View {
        if !nav.inTab, !nav.inSheet, layout.scrollsAsOne, ScreenLayout.largeTitle(node, pushed: nav.pushed, inSheet: false) {
            styled.modifier(LargeTitleOut())
        } else {
            styled
        }
    }

    /// The rows of a list or form screen; a line of filters, a pager or a row
    /// that scrolls sideways lies between them with no card round it (D419).
    private var rows: some View {
        ForEach(layout.body) { n in
            if BareLine.takes(n) { BareLine(node: n) } else { NodeView(node: n) }
        }
    }

    @ViewBuilder
    private var styled: some View {
        switch layout.style {
        case .list:
            ListScreenBody(layout: layout, search: nav.inTab && width != .regular && TabsState.searchesInList(node) ? node : nil)
        case .form:
            Form { rows }
                .concreteBackground()
                .modifier(ListScrollModifier(list: layout.body.first { $0.type == "list" }))
                .environment(\.xbinPlacement, .list)
        case .scroll:
            if let empty = ScreenLayout.soleEmpty(node) {
                NodeView(node: empty)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background { XbinColor.background.ignoresSafeArea() }
                    .environment(\.xbinPlacement, .free)
            } else if let list = layout.soleList {
                ListNodeView(node: list, asScreenBody: true).environment(\.xbinListLead, layout.leadChips)
            } else if let pager = layout.fillPager {
                VStack(spacing: 0) {
                    if let chips = layout.leadChips {
                        NodeView(node: chips).padding(.horizontal, 16).padding(.vertical, 8)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .environment(\.xbinBleed, 16)
                    }
                    PagerNodeView(node: pager, fills: true, under: layout.bottomToolbar == nil && layout.docked.isEmpty && !inTabBar)
                }
                    .background(XbinColor.background)
                    .toolbarBackgroundVisibility(.hidden, for: .navigationBar) // (it is never under the bar: Pager.swift)
                    .environment(\.xbinPlacement, .free)
            } else if layout.isChat {
                // A transcript scrolls itself; the composer docks below it.
                // What sits around it draws edge to edge when it is a bar of
                // its own (a notice, the connection line, the composer); a
                // row of buttons or a lone one — a banner's offers (D233) —
                // gets the screen's gutter instead of running to its edges;
                // a row (the pinned task) lies as wide as the cards below it.
                VStack(spacing: 0) {
                    ForEach(layout.body) { n in
                        if n.type == "stack" || n.type == "button" {
                            NodeView(node: n).padding(.horizontal, 12).padding(.vertical, 6)
                                .frame(maxWidth: .infinity, alignment: .leading)
                        } else if n.type == "row" {
                            NodeView(node: n).padding(.horizontal, 16)
                        } else {
                            NodeView(node: n)
                        }
                    }
                }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(XbinColor.background)
                    .environment(\.xbinPlacement, .free)
            } else if let shell = layout.fillTerminal {
                // A terminal with the screen to itself: its tabs' line over
                // it, then the terminal to the edges, over the keyboard.
                VStack(spacing: 0) {
                    if let chips = layout.leadChips {
                        NodeView(node: chips).padding(.horizontal, 16).padding(.vertical, 8)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .environment(\.xbinBleed, 16)
                    }
                    NodeView(node: shell).frame(maxWidth: .infinity, maxHeight: .infinity)
                        .environment(\.xbinFills, true)
                        .id(shell.key)
                }
                .background(XbinColor.background)
                .environment(\.xbinPlacement, .free)
            } else if let island = layout.fillCanvas {
                // A canvas that fills (rev 2, D208): no scroll view around
                // it — the rest of the body above it, the island edge to
                // edge below, its own page scrolling and zooming.
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(layout.body) { n in
                        if n === island {
                            NodeView(node: n).frame(maxHeight: .infinity)
                        } else {
                            NodeView(node: n).padding(.horizontal, 16)
                        }
                    }
                }
                .padding(.top, layout.body.first === island ? 0 : 8)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .top)
                .background(XbinColor.background)
                .environment(\.xbinPlacement, .free)
            } else {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) { ForEach(layout.body) { NodeView(node: $0) } }
                        .padding(16)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .environment(\.xbinBleed, 16)
                }
                // (behind the bar over the keyboard too: the strip there was the window's white)
                .background { XbinColor.background.ignoresSafeArea() }
                .environment(\.xbinPlacement, .free)
            }
        }
    }
}

/// A screen's `toolbar` items at the trailing end of the bar, in two
/// groups (``ToolbarGroups``): what it shows — a picker's current choice,
/// badges, compact — then, apart, what it does (buttons, menus). One long
/// group of all of them crowded the title out (a chat's model picker,
/// tool count and new-chat button).
struct ScreenToolbar: ToolbarContent {
    let toolbar: XbinNode?
    /// `place="leading"` (rev 2): at the bar's leading end, after Back.
    var leading: XbinNode?
    /// `place="bottom"` (rev 2): a bottom toolbar, its items spread out.
    var bottom: XbinNode?
    /// The screen searches: on iOS 26+ the search field lives in the bottom
    /// bar, so a bottom toolbar keeps a place for it (else it is pushed out)
    /// — unless it stands under the title (``SearchPlace``).
    var search = false
    /// The host's ⋯, for the first menu among the actions (``XbinHostMenu``).
    var hostMenu: XbinHostMenu?
    /// A kept copy's (XbinRenderOptions.still): nothing in it acts yet, and in the bar it isn't pale as the rest is — a
    /// tap on + while the tile started was lost, and nothing said so (2026-12-26).
    var still = false

    var body: some ToolbarContent {
        if let leading, !leading.children.isEmpty {
            ToolbarItemGroup(placement: .topBarLeading) {
                ForEach(leading.children) { NodeView(node: $0).fixedSize() }
                    .environment(\.xbinPlacement, .toolbar).disabled(still)
            }.preferVerticalBar()
        }
        if let bottom, let words = BottomToolbar(bottom).words {
            BottomBarWithWords(bar: BottomToolbar(bottom), words: words, still: still)
            if search {
                ToolbarSpacer(.fixed, placement: .bottomBar)
                DefaultToolbarItem(kind: .search, placement: .bottomBar)
            }
        } else if let bottom, !bottom.children.isEmpty {
            ToolbarItemGroup(placement: .bottomBar) {
                ForEach(Array(bottom.children.enumerated()), id: \.element.id) { i, item in
                    if i > 0 { Spacer() }
                    NodeView(node: item).fixedSize()
                }
                .environment(\.xbinPlacement, .toolbar).disabled(still)
            }
            if search {
                ToolbarSpacer(.fixed, placement: .bottomBar)
                DefaultToolbarItem(kind: .search, placement: .bottomBar)
            }
        }
        let groups = ToolbarGroups(toolbar)
        if !groups.status.isEmpty {
            ToolbarItemGroup(placement: .topBarTrailing) {
                ForEach(groups.status) { item in
                    if item.type == "text" { BarWords(node: item) } else { NodeView(node: item).fixedSize() }
                }
                .environment(\.xbinPlacement, .toolbar).disabled(still)
            }.preferVerticalBar()
            if !groups.actions.isEmpty {
                ToolbarSpacer(.fixed, placement: .topBarTrailing)
            }
        }
        let firstMenu = groups.menu
        ToolbarItemGroup(placement: .topBarTrailing) {
            // At their ideal size: a bar item is otherwise measured short
            // and its label truncated ("d…" for a `draft` badge).
            ForEach(groups.others) { item in
                NodeView(node: item).fixedSize()
                    .environment(\.xbinHostMenuHere, item === firstMenu ? hostMenu : nil)
            }
            .environment(\.xbinPlacement, .toolbar).disabled(still)
        }.preferVerticalBar()
        if let prominent = groups.prominent {
            // rev 3 (D419): the one that stands out, on glass of its own
            ToolbarSpacer(.fixed, placement: .topBarTrailing)
            ToolbarItem(placement: .topBarTrailing) {
                NodeView(node: prominent).fixedSize()
                    .environment(\.xbinHostMenuHere, prominent === firstMenu ? hostMenu : nil)
                    .environment(\.xbinPlacement, .toolbar).disabled(still)
            }.preferVerticalBar()
        }
    }
}

/// A bottom toolbar with words in it (rev 3, D419): its buttons at the ends,
/// "Updated just now" between them, bare — not on the buttons' glass.
private struct BottomBarWithWords: ToolbarContent {
    let bar: BottomToolbar
    let words: XbinNode
    let still: Bool

    var body: some ToolbarContent {
        if !bar.before.isEmpty { group(bar.before) }
        ToolbarSpacer(.flexible, placement: .bottomBar)
        ToolbarItem(placement: .bottomBar) { BarWords(node: words) }.sharedBackgroundVisibility(.hidden)
        ToolbarSpacer(.flexible, placement: .bottomBar)
        if !bar.after.isEmpty { group(bar.after) }
    }

    @MainActor private func group(_ items: [XbinNode]) -> some ToolbarContent {
        ToolbarItemGroup(placement: .bottomBar) {
            ForEach(items) { item in
                if item.type == "text" { BarWords(node: item) } else { NodeView(node: item).fixedSize() }
            }
            .environment(\.xbinPlacement, .toolbar).disabled(still)
        }
    }
}

/// A `text` in a toolbar (rev 3): small and quiet, on two lines at most, as
/// large as a bar has room for.
struct BarWords: View {
    let node: XbinNode

    var body: some View {
        Text(verbatim: node.props.string("text") ?? "")
            .font(.footnote)
            .foregroundStyle(node.props.tone().map(XbinColor.tone) ?? XbinColor.muted)
            .monospacedDigit()
            .multilineTextAlignment(.center)
            .lineLimit(2)
            .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
            .frame(maxWidth: 200)
            .fixedSize(horizontal: true, vertical: false)
    }
}

/// `refreshable` + a `refresh` listener → pull to refresh. Rev 2: a screen
/// that binds `refreshing` keeps the spinner until the tile sets it false
/// (``RefreshCompletion``); without it the spinner ends after a moment.
private struct RefreshModifier: ViewModifier {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    func body(content: Content) -> some View {
        if node.props.bool("refreshable") && node.listens(to: "refresh") {
            let context = cx
            let n = node
            content.refreshable {
                await MainActor.run { context?.emit(n, "refresh") }
                guard await MainActor.run(body: { n.binds("refreshing") }) else {
                    // The tile answers with a patch whenever it likes; keep
                    // the spinner up briefly so the gesture reads as done.
                    try? await Task.sleep(for: RefreshCompletion.legacy)
                    return
                }
                let clock = ContinuousClock()
                let started = clock.now
                var phase = RefreshCompletion.Phase.waitingForStart
                while phase != .done, !Task.isCancelled {
                    try? await Task.sleep(for: RefreshCompletion.poll)
                    let on = await MainActor.run { n.value("refreshing")?.boolValue ?? false }
                    phase = RefreshCompletion.next(phase, refreshing: on, elapsed: clock.now - started)
                }
            }
        } else {
            content
        }
    }
}

/// A `list`'s rev-2 scrolling when its rows are the rows of an enclosing
/// `List` (a list or form screen, or a scroll screen whose body is the one
/// list): it opens at `anchor`, jumps to `scrollTo` when that changes, and
/// reports `edge` as the start or the end comes into or out of view.
struct ListScrollModifier: ViewModifier {
    let list: XbinNode?
    @Environment(\.xbin) private var cx
    @State private var edges = ScrollEdges()

    func body(content: Content) -> some View {
        if let list, list.binds("anchor") || list.binds("scrollTo") || list.listens(to: "edge") {
            let context = cx
            ScrollViewReader { proxy in
                content
                    .onAppear {
                        if let a = list.props.nonEmpty("anchor"), let row = ScrollKeys.child(of: list, key: a) {
                            proxy.scrollTo(row.id, anchor: .top)
                        }
                    }
                    .onChange(of: list.props.string("scrollTo") ?? "") { _, to in
                        switch ScrollTarget(to) {
                        case .start?: if let first = list.children.first { withAnimation { proxy.scrollTo(first.id, anchor: .top) } }
                        case .end?: if let last = list.children.last { withAnimation { proxy.scrollTo(last.id, anchor: .bottom) } }
                        case .key(let k)?: if let row = ScrollKeys.child(of: list, key: k) { withAnimation { proxy.scrollTo(row.id) } }
                        case nil: break
                        }
                    }
                    .onScrollGeometryChange(for: [Bool].self) { geo in
                        let at = ScrollEdges.at(offset: Double(geo.clearTop), viewport: Double(geo.containerSize.height),
                                                content: Double(geo.contentSize.height))
                        return [at.start, at.end]
                    } action: { _, at in
                        guard list.listens(to: "edge"), at.count == 2 else { return }
                        for e in edges.update(start: at[0], end: at[1]) {
                            context?.emit(list, "edge", ["edge": .string(e.edge), "at": .bool(e.at)])
                        }
                    }
            }
        } else {
            content
        }
    }
}
#endif
