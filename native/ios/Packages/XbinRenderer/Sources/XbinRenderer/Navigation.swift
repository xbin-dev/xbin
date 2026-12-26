#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// Navigation diagnostics in Debug builds (the UI tests read them from the
/// simulator's log: `log show --predicate 'eventMessage CONTAINS "xbin-nav"'`).
@inline(__always) func navTrace(_ s: @autoclosure () -> String) {
    #if DEBUG
    NSLog("xbin-nav %@", s())
    #endif
}

/// `nav`: a `NavigationStack(path:)` over its screens (the first is the
/// root). Going back hides the top screen at once and reports
/// `pop {depth}` — the screens that remain — and the tile then drops it.
///
/// One that is the tile's whole view in the app's own stack pushes onto that
/// stack (``HostedNav``), as a collapsed split's detail and a bar of tabs do.
/// A stack of its own in there told the app's what to draw for a pushed key
/// from the screen the push covers: a tap into the pushed screen's search, and
/// SwiftUI had no destination for it any more — its yellow triangle stood in
/// the place of the LLM gateway's models (2026-12-26).
struct NavView: View {
    let node: XbinNode
    /// This nav presents the tree's top-level sheets (``SplitSheets``).
    @Environment(\.xbinSplitSheets) private var topSheets
    @Environment(\.xbin) private var cx
    @Environment(\.xbinNav) private var nav
    @Environment(\.xbinImages) private var images
    @Environment(\.xbinCompact) private var compact
    @State private var popped = 0

    var body: some View {
        if cx?.options.still == true {
            // a kept copy: its top screen, as a picture (XbinRenderOptions.still)
            if let top = node.children.last {
                NodeView(node: top).environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: false, inSheet: nav.inSheet))
            }
        } else if cx?.options.hostNavigation == true, !nav.inNavigation, !nav.inSheet {
            HostedNav(node: node, carried: CarriedXbinEnvironment(cx: cx, images: images, compact: compact), topSheets: topSheets, root: true)
                .environment(\.xbinSplitSheets, false)
                // (its first screen's drawers cover all of it, as in a stack of its own)
                .modifier(DrawersModifier(drawers: FragmentLayout.drawers(ofScreens: Array(node.children.prefix(1)))))
        } else {
            stack.environment(\.xbinSplitSheets, false).modifier(SplitSheets(owner: topSheets, active: true))
        }
    }

    @ViewBuilder private var stack: some View {
        let screens = node.children
        let keys = screens.map(\.key)
        let path = mainBinding(
            get: { NavStack.path(keys, popped: popped) },
            set: { new in
                navTrace("nav \(node.key) path set \(new.count) of \(keys.count) popped \(popped)")
                guard let r = NavStack.pop(screens: keys.count, popped: popped, newPathCount: new.count) else { return }
                popped = r.popped
                cx?.emit(node, "pop", ["depth": .int(Int64(r.depth))])
            }
        )
        let inSheet = nav.inSheet
        let shown = NavStack.path(keys, popped: popped)
        NavigationStack(path: path) {
            Group {
                if let first = screens.first { NodeView(node: first) }
            }
            .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: false, inSheet: inSheet, drawersHosted: true,
                                                 covered: !shown.isEmpty))
            .navigationDestination(for: String.self) { key in
                if let screen = cx?.model.node(key) {
                    // the host's bar items, as a hosted nav's screens have
                    // them: its pushed screen takes the panel's bar (a lone
                    // Back, apps/stack 2026-11-30); a sheet's bar is its own
                    // The tree's environment carried to the pushed screen: a stack nested in the app's own
                    // (a workspace agent's sheet, a panel) presents it on the outer one, whose environment
                    // has no tree — its buttons and fields then had no context and did nothing (the
                    // workspace agent's Why? Ask, 2026-12-18; CarriedXbinEnvironment's own story).
                    NodeView(node: screen)
                        .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: true, inSheet: inSheet, drawersHosted: true,
                                                             covered: shown.last != key))
                        .modifier(PushedChrome(active: !inSheet))
                        .modifier(CarriedXbinEnvironment(cx: cx, images: images, compact: compact))
                }
            }
        }
        // The screens' drawers cover the whole stack, bar included.
        .modifier(DrawersModifier(drawers: FragmentLayout.drawers(ofScreens: screens)))
        .onChange(of: keys) { popped = 0 }
    }
}

/// `split`: list/detail. Two columns when the width is regular and
/// `prefer` isn't `single` (``SplitLayout``): `NavigationSplitView` (its
/// column visibility the rev-2 `columns`), or — on an open iPhone Duo, where
/// the system draws its vertical bar (D200) — the Duo's `ArrangementView`,
/// in every build against the iOS 27.1 SDK or later (VerticalBar.swift; an
/// iPad keeps the columns). A rev-3 split with `halves` (D208) gives
/// each column half the width: the sidebar measured to half the split, or
/// the Duo's two panes. Otherwise a rev-2 split (one
/// with `detail`) collapses to a `NavigationStack` — the list, with the
/// detail pushed over it while `detail` is true, Back reporting `close`;
/// a rev-1 split is stacked, like the reference renderer (§15).
struct SplitView: View {
    let node: XbinNode
    @Environment(\.horizontalSizeClass) private var width
    @Environment(\.xbinNav) private var nav
    @Environment(\.xbin) private var cx
    /// This split presents the tree's top-level sheets (``SplitSheets``).
    @Environment(\.xbinSplitSheets) private var topSheets
    /// An open Duo: the system's vertical bar is here (``VerticalBarProbe``).
    @State private var verticalBar = false

    var body: some View {
        let layout = SplitLayout(node, regularWidth: width == .regular)
        let onAppStack = layout == .collapsed && CollapsedSplit.onAppStack(cx, inSheet: nav.inSheet)
        // A split collapsed onto the app's stack presents them from the
        // screen in front; any other, over itself.
        layouts(layout)
            .environment(\.xbinSplitSheets, false)
            .modifier(SplitSheets(owner: topSheets, active: !onAppStack))
            .background { probe }
    }

    /// Reports an open Duo into ``verticalBar`` (nothing built with an SDK older than 27.1).
    @ViewBuilder private var probe: some View {
        #if canImport(SwiftUI, _version: 8.0.85) // the iOS 27.1 SDK or later (VerticalBar.swift)
        if #available(iOS 27.1, *) {
            VerticalBarProbe(present: $verticalBar).frame(width: 0, height: 0).accessibilityHidden(true)
        }
        #endif
    }

    /// Two columns: a list beside the detail, or (`halves`, rev 3, D208)
    /// half the split's measured width each — the bar between them dragged
    /// to any other ratio (D213).
    @ViewBuilder private func columns(_ kids: [XbinNode], flags: XbinNavFlags) -> some View {
        if SplitLayout.halves(node) {
            GeometryReader { geo in
                ColumnsSplit(node: node, primary: kids[0], secondary: kids[1], flags: flags,
                             halves: SplitLayout.halvesWidths(Double(geo.size.width)),
                             halvesDetail: SplitLayout.halvesDetailWidths(Double(geo.size.width)))
            }
        } else {
            ColumnsSplit(node: node, primary: kids[0], secondary: kids[1], flags: flags)
        }
    }

    @ViewBuilder private func layouts(_ layout: SplitLayout) -> some View {
        let kids = node.children
        let flags = XbinNavFlags(inNavigation: true, pushed: false, inSheet: nav.inSheet)
        let _ = navTrace("split \(node.key) layout \(layout) width \(String(describing: width)) detail \(SplitState(node).detail)\(cx?.options.still == true ? " still" : "")")
        if cx?.options.still == true, layout != .stacked {
            // a kept copy, as a picture (XbinRenderOptions.still): what was in front, no stack or columns of its own
            if layout == .columns {
                HStack(spacing: 0) {
                    NodeView(node: kids[0]).frame(width: 320)
                    Rectangle().fill(XbinColor.border).frame(width: 1)
                    NodeView(node: kids[1]).frame(maxWidth: .infinity)
                }
                .environment(\.xbinNav, flags)
            } else {
                NodeView(node: SplitState(node).detail ? kids[1] : kids[0]).environment(\.xbinNav, flags)
            }
        } else if layout == .columns {
            #if canImport(SwiftUI, _version: 8.0.85) // the iOS 27.1 SDK or later (VerticalBar.swift)
            if #available(iOS 27.1, *), verticalBar {
                // halves (rev 3) too: the arrangement puts one pane each
                // side of the hinge
                DuoSplit(primary: kids[0], secondary: kids[1], flags: flags)
            } else {
                columns(kids, flags: flags)
            }
            #else
            columns(kids, flags: flags)
            #endif
        } else if layout == .collapsed {
            CollapsedSplit(node: node, primary: kids[0], secondary: kids[1], inSheet: nav.inSheet, topSheets: topSheets)
        } else {
            VStack(spacing: 0) {
                ForEach(Array(kids.enumerated()), id: \.element.id) { i, kid in
                    if i > 0 { Divider() }
                    NodeView(node: kid).frame(maxHeight: .infinity)
                }
            }
        }
    }
}

/// Two columns with `NavigationSplitView`. A split that binds `columns`
/// (rev 2) controls the column visibility: `detail` hides the list behind
/// the bar's sidebar button, `all` shows both; the user's toggle reports
/// `columns {value}`.
private struct ColumnsSplit: View {
    let node: XbinNode
    let primary: XbinNode
    let secondary: XbinNode
    let flags: XbinNavFlags
    @Environment(\.xbin) private var cx
    @Environment(\.scenePhase) private var phase
    @Environment(\.xbinHostMenu) private var hostMenu
    /// A halves split's leading column (rev 3, ``SplitView``): half, and
    /// how far the bar drags (D213); nil: a list column.
    var halves: SplitLayout.ColumnWidths? = nil
    /// …and its second column's: the rest, each side keeping 280 (D213).
    var halvesDetail: SplitLayout.ColumnWidths? = nil
    /// Until when a change to both columns is SwiftUI's own, not the
    /// person's: as the split appears, and as the app comes back to the
    /// front, it shows the list again — a link opened from outside brought
    /// back a list the person had hidden (2026-10-07).
    @State private var settling = SettleClock()

    var body: some View {
        if node.binds("columns") {
            let n = node
            let context = cx
            let clock = settling
            let visibility = mainBinding(
                get: { () -> NavigationSplitViewVisibility in
                    switch SplitState(n).columns {
                    case .detail: return .detailOnly
                    // `auto` as an unbound split shows it: both columns
                    // (a bound .automatic hid the list on an iPad).
                    case .all, .auto: return .all
                    }
                },
                set: { v in
                    let c: SplitState.Columns = v == .detailOnly ? .detail : .all
                    if c == .all, SplitState(n).columns == .detail, clock.settling {
                        navTrace("split \(n.key) keeps the list hidden (SwiftUI showed it as it appeared)")
                        return
                    }
                    if c != SplitState(n).columns { context?.emit(n, "columns", ["value": .string(c.rawValue)]) }
                }
            )
            NavigationSplitView(columnVisibility: visibility) {
                sidebar
            } detail: {
                detail
            }
            .navigationSplitViewStyle(.balanced)
            .onAppear { settling.start() }
            .onChange(of: phase) { _, p in if p == .active { settling.start() } }
        } else if halves != nil {
            // halves (rev 3) that don't bind `columns`: both halves show —
            // unbound, an iPad in portrait opened on the detail alone, the
            // conversation behind the sidebar button (2026-10-30)
            NavigationSplitView(columnVisibility: $halvesShown) {
                sidebar
            } detail: {
                detail
            }
            .navigationSplitViewStyle(.balanced)
        } else {
            NavigationSplitView {
                sidebar
            } detail: {
                detail
            }
            .navigationSplitViewStyle(.balanced)
        }
    }

    /// An unbound halves split's column visibility: both, until the person
    /// hides one.
    @State private var halvesShown: NavigationSplitViewVisibility = .all

    /// The list, 280–400 pt wide (the reference renderer's clamp); half the
    /// split for `halves` (rev 3), the bar between the two dragged by the
    /// person to any ratio that leaves each side 280 (iPadOS 26 resizes a
    /// split's columns; D213).
    @ViewBuilder private var sidebar: some View {
        if let w = halves {
            NodeView(node: primary).environment(\.xbinNav, flags)
                .navigationSplitViewColumnWidth(min: CGFloat(w.min), ideal: CGFloat(w.ideal), max: CGFloat(w.max))
        } else {
            NodeView(node: primary).environment(\.xbinNav, flags)
                .navigationSplitViewColumnWidth(min: 280, ideal: 360, max: 400)
        }
    }

    /// A halves split's detail takes its width range too (iOS 26 passes it
    /// to UIKit's secondary column; without it the system's own minimum
    /// held the document at 448 pt on an iPad in portrait — D213).
    @ViewBuilder private var detail: some View {
        if let w = halvesDetail {
            detailContent
                .environment(\.xbinHostMenu, detailHostMenu)
                .navigationSplitViewColumnWidth(min: CGFloat(w.min), ideal: CGFloat(w.ideal), max: CGFloat(w.max))
        } else {
            detailContent.environment(\.xbinHostMenu, detailHostMenu)
        }
    }

    /// The host's items go into one ⋯: the list's, while it shows and has
    /// one; else the detail's (both said Reload and the rest, 2026-12-24).
    private var detailHostMenu: XbinHostMenu? {
        let hidden = node.binds("columns") && SplitState(node).columns == .detail
        return !hidden && ToolbarGroups.hasMenu(column: primary) ? nil : hostMenu
    }

    /// The detail. A `nav` there, in the app's own stack
    /// (``XbinRenderOptions/hostNavigation``), shows its top screen with a
    /// Back of its own (``ColumnNav``): a NavigationStack in a split's
    /// column inside the app's NavigationStack pushed nowhere — a pushed
    /// screen's title went to the app's bar and the column kept showing the
    /// one under it, covered (an iPad, 2026-10-07).
    @ViewBuilder private var detailContent: some View {
        if secondary.type == "nav", cx?.options.hostNavigation == true {
            ColumnNav(node: secondary)
        } else {
            NodeView(node: secondary).environment(\.xbinNav, flags)
        }
    }
}

/// A short window after the split appears or the app comes to the front.
@MainActor
private final class SettleClock {
    private var until = Date.distantPast
    func start() { until = Date().addingTimeInterval(1.5) }
    var settling: Bool { Date() < until }
}

/// A `nav` in a split's detail column inside the app's stack: its top
/// screen, with a Back that reports `pop {depth}` (the screens that remain,
/// as NavView reports it) while there is one under it.
private struct ColumnNav: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinEdgeBack) private var edgeBack

    var body: some View {
        let screens = node.children
        if let top = screens.last {
            let depth = screens.count
            let under = depth > 1 ? screens[depth - 2] : nil
            let n = node
            let context = cx
            NodeView(node: top)
                .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: depth > 1, drawersHosted: false))
                .id(top.key)
                .background {
                    // the host's left-edge swipe for this screen (XbinEdgeBack)
                    edgeBack?.install(under != nil) { context?.emit(n, "pop", ["depth": .int(Int64(depth - 1))]) }
                }
                .toolbar {
                    if let under {
                        ToolbarItem(placement: .topBarLeading) {
                            Button {
                                context?.emit(n, "pop", ["depth": .int(Int64(depth - 1))])
                            } label: {
                                Label(ColumnNav.backTitle(under), systemImage: "chevron.backward")
                                    .labelStyle(.titleAndIcon)
                            }
                            .accessibilityIdentifier("BackButton")
                        }.preferVerticalBar()
                    }
                }
        }
    }

    /// The screen under's title when short, else "Back" (the system's rule).
    static func backTitle(_ screen: XbinNode) -> String {
        let t = screen.props.string("title") ?? ""
        return !t.isEmpty && t.count <= 14 ? t : "Back"
    }
}

/// A rev-2 split on a compact width: a navigation stack whose root is the
/// list; while `detail` is true the detail is pushed over it. Back (the
/// button or the edge swipe) hides it at once and reports `close` (→
/// `detail: false`). In the app's own navigation stack
/// (``XbinRenderOptions/hostNavigation``) the list is that stack's page and
/// the detail is pushed onto it — one stack, one bar, the system's Back.
private struct CollapsedSplit: View {
    let node: XbinNode
    let primary: XbinNode
    let secondary: XbinNode
    let inSheet: Bool
    let topSheets: Bool
    @Environment(\.xbin) private var cx

    static func onAppStack(_ cx: XbinRenderContext?, inSheet: Bool) -> Bool {
        cx?.options.hostNavigation == true && !inSheet
    }

    var body: some View {
        if Self.onAppStack(cx, inSheet: inSheet) {
            HostedCollapsedSplit(node: node, primary: primary, secondary: secondary, topSheets: topSheets)
        } else {
            OwnStackSplit(node: node, primary: primary, secondary: secondary, inSheet: inSheet)
        }
    }
}

/// A collapsed split on the app's stack: the detail is a destination of it.
private struct HostedCollapsedSplit: View {
    let node: XbinNode
    let primary: XbinNode
    let secondary: XbinNode
    let topSheets: Bool
    @Environment(\.xbin) private var cx
    @Environment(\.xbinImages) private var images
    @Environment(\.xbinCompact) private var compact

    var body: some View {
        let n = node
        let context = cx
        let shown = mainBinding(
            get: { SplitState(n).detail },
            set: { open in
                navTrace("split \(n.key) hosted set \(open) shown \(SplitState(n).detail)")
                if !open, SplitState(n).detail { context?.emit(n, "close") }
            }
        )
        let sheets = topSheets
        NodeView(node: primary)
            .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: false, inSheet: false, drawersHosted: false,
                                                 covered: SplitState(n).detail))
            .modifier(SplitSheets(owner: sheets, active: !SplitState(n).detail))
            .navigationDestination(isPresented: shown) {
                // A destination of the app's stack takes its environment
                // from that stack, not from here: without the tree's own
                // (its context, images) the pushed detail
                // drew but sent nothing — typing into its composer went
                // nowhere, a card had no Open (2026-10-07). And it is read
                // by key when drawn (LiveNode), as a destination keeps the
                // content it was pushed with.
                let carried = CarriedXbinEnvironment(cx: cx, images: images, compact: compact)
                LiveNode(key: secondary.key) { detail in
                    if detail.type == "nav" {
                        HostedNav(node: detail, carried: carried, topSheets: sheets)
                    } else {
                        NodeView(node: detail)
                            .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: true, inSheet: false, drawersHosted: false))
                            .modifier(SplitSheets(owner: sheets, active: true))
                    }
                }
                .modifier(carried)
                .modifier(PushedChrome())
            }
    }
}

/// A `nav` in the detail of a split collapsed onto the app's stack (the
/// agent template's: the list beside a stack of a conversation and what is
/// pushed over it, D190): its screens are destinations of that same stack,
/// one over the other. A NavigationStack of its own there would sit inside
/// a destination of the app's — SwiftUI pops such a destination as soon as
/// it is pushed (the agent's conversation closed the moment it opened on an
/// iPhone, 2026-10-07). Back from a screen of it reports `pop {depth}` (the
/// screens that remain) as NavView does; Back from its first one is the
/// split's `close`. (A `nav` in a tab of the tile's bar of tabs: ``TabPushes``.)
///
/// `root`: the tile's whole view (``NavView``): its first screen is the page
/// of the app's stack, not one pushed on it.
private struct HostedNav: View {
    let node: XbinNode
    let carried: CarriedXbinEnvironment
    let topSheets: Bool
    var root = false
    @Environment(\.xbin) private var cx
    @State private var left = LeftScreens()

    var body: some View {
        let keys = node.children.map(\.key)
        let shown = left.shown(of: keys)
        let n = node
        let context = cx
        if !keys.isEmpty {
            HostedNavLevel(screens: Array(keys.prefix(shown)), index: 0, carried: carried, topSheets: topSheets, root: root) { depth in
                navTrace("nav \(n.key) hosted pop to \(depth) of \(keys.count)")
                guard depth < shown else { return }
                left.leave(to: depth, of: keys)
                context?.emit(n, "pop", ["depth": .int(Int64(depth))])
            }
        }
    }
}

/// The screens of a hosted `nav` the user left, counted against the stack
/// they left them from: once the tile's stack is another (it dropped them, or
/// moved on), none are hidden. An `onChange(of:)` reset missed the tile's
/// drop now and then, and Back from an automation's run showed the
/// Automations list under the automation it came from (2026-10-07).
struct LeftScreens {
    private var count = 0
    private var of: [String] = []

    /// How many of `keys` show: the first always does.
    func shown(of keys: [String]) -> Int { max(1, keys.count - (of == keys ? count : 0)) }

    mutating func leave(to depth: Int, of keys: [String]) {
        count = keys.count - depth
        of = keys
    }
}

/// One screen of a ``HostedNav``, the next one pushed over it — screens by
/// key, read from the model when drawn (``LiveNode``).
struct HostedNavLevel: View {
    let screens: [String]
    let index: Int
    let carried: CarriedXbinEnvironment
    let topSheets: Bool
    var root = false
    let pop: @MainActor (Int) -> Void

    var body: some View {
        let next = index + 1
        let count = screens.count
        let leave = pop
        let over = mainBinding(get: { next < count }, set: { (open: Bool) in if !open, next < count { leave(next) } })
        LiveNode(key: screens[index]) { screen in
            NodeView(node: screen)
                .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: !(root && index == 0), inSheet: false, drawersHosted: root && index == 0,
                                                     covered: next < count))
        }
        .modifier(SplitSheets(owner: topSheets, active: next >= count))
        .navigationDestination(isPresented: over) {
            if next < count {
                HostedNavLevel(screens: screens, index: next, carried: carried, topSheets: topSheets, pop: pop).modifier(carried)
                    .modifier(PushedChrome())
            }
        }
    }
}

/// The tree's environment, carried into a destination of the app's stack
/// (which takes the stack's environment, not the tree's) — with a
/// confirmation host of its own: the tree's is presented from the tree's
/// root, which a destination covers, so a button's `confirm` on a pushed
/// screen showed nothing — Close tab, Delete, Cancel task did nothing on an
/// iPhone — and its dialog popped up later over the list, once Back
/// uncovered the root (2026-10-08).
struct CarriedXbinEnvironment: ViewModifier {
    let cx: XbinRenderContext?
    let images: XbinImages?
    let compact: CardSize?

    func body(content: Content) -> some View {
        content
            .environment(\.xbin, cx)
            .environment(\.xbinImages, images)
            .environment(\.xbinCompact, compact)
            .modifier(ConfirmHostModifier())
    }
}

/// The tree's top-level sheets (``TopLevelView``: the sheets beside a
/// `split` or a bar of tabs that is all the tree draws), presented from here
/// while `active` and `owner` (the split, or the tabs, present them). What
/// pushes onto the app's stack presents them from the screen in front — the
/// list, or the top screen pushed over it — never from one it covers, as a confirmation
/// isn't (``CarriedXbinEnvironment``). Read from the model when drawn: a
/// destination keeps the content it was pushed with, and sheets come and go.
struct SplitSheets: ViewModifier {
    let owner: Bool
    let active: Bool

    func body(content: Content) -> some View {
        content.background {
            if active && owner { TopLevelSheets() }
        }
    }
}

/// The bottom sheets of the tree's top level, as the model has it now.
private struct TopLevelSheets: View {
    @Environment(\.xbin) private var cx

    var body: some View {
        let _ = cx?.model.revision
        if let root = cx?.model.root, root.type == "fragment" {
            // (what is in the sheet presents none of these: a `nav` in it took that over with the rest of the environment,
            // and opened the sheet again in the sheet, and in that one, 2026-12-26)
            ForEach(FragmentLayout(root.children).sheets) { SheetView(node: $0) }.environment(\.xbinSplitSheets, false)
        }
    }
}

/// The node of `key` as the model has it now: read when drawn, and drawn
/// again on each tree update (the model's revision), so content a
/// navigation destination holds never shows a node a remount replaced.
struct LiveNode<Content: View>: View {
    let key: String
    @ViewBuilder let content: (XbinNode) -> Content
    @Environment(\.xbin) private var cx

    var body: some View {
        let _ = cx?.model.revision
        if let node = cx?.model.node(key) { content(node) }
    }
}

/// A collapsed split with a navigation stack of its own.
private struct OwnStackSplit: View {
    let node: XbinNode
    let primary: XbinNode
    let secondary: XbinNode
    let inSheet: Bool
    @Environment(\.xbin) private var cx

    var body: some View {
        let n = node
        let context = cx
        let path = mainBinding(
            get: { SplitState(n).detail ? [SplitPath.detail] : [] },
            set: { (new: [SplitPath]) in
                if new.isEmpty, SplitState(n).detail { context?.emit(n, "close") }
            }
        )
        NavigationStack(path: path) {
            NodeView(node: primary)
                .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: false, inSheet: inSheet, drawersHosted: true,
                                                     covered: SplitState(n).detail))
                .navigationDestination(for: SplitPath.self) { _ in
                    NodeView(node: secondary)
                        .environment(\.xbinNav, XbinNavFlags(inNavigation: true, pushed: true, inSheet: inSheet, drawersHosted: true))
                }
        }
        .modifier(DrawersModifier(drawers: FragmentLayout.drawers(ofScreens: [primary, secondary])))
    }
}

/// The one destination of a collapsed split.
private enum SplitPath: Hashable { case detail }

#if canImport(SwiftUI, _version: 8.0.85) // the iOS 27.1 SDK or later (VerticalBar.swift)
/// Two panes on an open iPhone Duo (iOS 27.1): the system's arrangement of
/// a primary and a secondary pane, which keeps them off the hinge —
/// `ArrangementView(primary:secondary:)` as the 27.1 SDK declares it
/// (SwiftUICore). Used only where the system draws its vertical bar. Where
/// the system lets the person resize the panes, each keeps
/// ``SplitLayout/halvesSideMin``, as an iPad's halves do (D213; the 27.1
/// SDK has no Duo simulator to try it on: built, not run).
@available(iOS 27.1, *)
private struct DuoSplit: View {
    let primary: XbinNode
    let secondary: XbinNode
    let flags: XbinNavFlags
    @Environment(\.xbinHostMenu) private var hostMenu

    var body: some View {
        let side = CGFloat(SplitLayout.halvesSideMin)
        ArrangementView {
            NavigationStack { NodeView(node: primary) }
                .environment(\.xbinNav, flags)
                .splitArrangementLayoutSize(minWidth: side)
        } secondary: {
            NavigationStack { NodeView(node: secondary) }
                .environment(\.xbinNav, flags)
                .environment(\.xbinHostMenu, ToolbarGroups.hasMenu(column: primary) ? nil : hostMenu) // (in one ⋯ of the two)
                .splitArrangementLayoutSize(minWidth: side)
        }
    }
}
#endif

/// `tabs`: a segmented control over the selected tab's content, or (style
/// `bar`) a `TabView`. `selected` is controlled (`change {key}`); only the
/// selected tab is materialized by the runtime.
struct TabsView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinNav) private var nav
    /// These tabs present the tree's top-level sheets (``SplitSheets``).
    @Environment(\.xbinSplitSheets) private var topSheets
    @State private var bar = TabsBar()

    var body: some View {
        let state = TabsState(node)
        let selection = mainBinding(
            get: { TabsState(node).selected },
            set: { key in
                if key != TabsState(node).selected { cx?.emit(node, "change", ["key": .string(key)]) }
            }
        )
        if TabsState.isBar(node) {
            let hosted = cx?.options.hostNavigation == true && !nav.inNavigation && !nav.inSheet
            TabView(selection: selection) {
                ForEach(state.tabs) { tab in
                    Group {
                        if hosted { HostedTabPane(tab: tab, bar: bar, current: TabsState.key(tab) == state.selected) } else { TabPane(tab: tab) }
                    }
                        .environment(\.xbinInTabBar, true)
                        .tabItem {
                            Label(TabsState.title(tab), systemImage: XbinIcons.symbol(tab.props.string("icon")) ?? "circle")
                        }
                        .tag(TabsState.key(tab))
                        .badge(tab.props.nonEmpty("badge").map { Text(verbatim: $0) })
                }
            }
            .environment(\.xbinSplitSheets, false)
            .background { if hosted { TabScreenBar(tabs: node, bar: bar) } }
            .modifier(TabPushes(hosted: hosted, nav: TabsState.stack(state.current), bar: bar, topSheets: topSheets))
        } else {
            let picker = Picker(selection: selection) {
                ForEach(state.tabs) { tab in
                    Text(verbatim: TabsState.title(tab) + (tab.props.nonEmpty("badge").map { " \($0)" } ?? ""))
                        .tag(TabsState.key(tab))
                }
            } label: {
                Text("Tabs")
            }
            .pickerStyle(.segmented)
            .labelsHidden()
            if placement == .list {
                Section {
                    picker
                        .listRowBackground(Color.clear)
                        .listRowInsets(EdgeInsets())
                }
                if let current = state.current { ForEach(current.children) { NodeView(node: $0) } }
            } else {
                VStack(alignment: .leading, spacing: 12) {
                    picker
                    if let current = state.current { ForEach(current.children) { NodeView(node: $0) } }
                }
            }
        }
    }
}

/// A bar tab's content: its one child, several in a scroll view, or a
/// spinner while the runtime materializes it.
struct TabPane: View {
    let tab: XbinNode

    var body: some View {
        if tab.children.count == 1 {
            NodeView(node: tab.children[0])
        } else if tab.children.isEmpty {
            ProgressView().frame(maxWidth: .infinity, maxHeight: .infinity)
        } else {
            ScrollView {
                VStack(alignment: .leading, spacing: 12) { ForEach(tab.children) { NodeView(node: $0) } }.padding(16)
            }
            .safeAreaPadding(.bottom, 16)
            .background(XbinColor.background)
        }
    }
}
#endif
