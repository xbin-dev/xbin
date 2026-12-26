import Foundation
import XbinCore

/// How a `screen` splits its children (the reference renderer's rules,
/// web/xb/render-structure.js): its `toolbar`s go to the navigation bar's
/// trailing end, its leading end or a bottom toolbar by `place` (rev 2); a
/// `composer`, a `dock` (D425), a bar-style `tabs` and a `request` with
/// `dock` (rev 2, D302) dock at the bottom, in order; `sheet`s present
/// over it — bottom sheets modally, drawers (`edge="leading"`) as an
/// overlay; the rest is the body.
@MainActor
public struct ScreenLayout {
    public enum Style: String, Sendable { case list, form, scroll }

    public let style: Style
    /// The trailing toolbar (`place` absent or `trailing`; the first such).
    public let toolbar: XbinNode?
    /// `toolbar place="leading"`: items at the bar's leading end.
    public let leadingToolbar: XbinNode?
    /// `toolbar place="bottom"`: a bottom toolbar.
    public let bottomToolbar: XbinNode?
    public let docked: [XbinNode]
    /// Bottom sheets (presented modally).
    public let sheets: [XbinNode]
    /// Drawers: sheets from the leading edge (an overlay over the screen).
    public let drawers: [XbinNode]
    public let body: [XbinNode]

    public init(_ screen: XbinNode) {
        style = Style(rawValue: screen.props.string("style") ?? "") ?? .scroll
        let all = screen.children
        toolbar = all.first { $0.type == "toolbar" && ToolbarPlace($0) == .trailing }
        leadingToolbar = all.first { $0.type == "toolbar" && ToolbarPlace($0) == .leading }
        bottomToolbar = all.first { $0.type == "toolbar" && ToolbarPlace($0) == .bottom }
        let dock = all.filter { $0.type == "composer" || $0.type == "dock" || ($0.type == "tabs" && $0.props.string("style") == "bar") || Self.docksRequest($0) }
        docked = dock
        sheets = all.filter { $0.type == "sheet" && !SheetProps.isDrawer($0) }
        drawers = all.filter(SheetProps.isDrawer)
        body = all.filter { n in n.type != "toolbar" && n.type != "sheet" && !dock.contains { $0 === n } }
    }

    /// A `request` with `dock` (rev 2, D302): the approval that waits docks
    /// above the composer, where the input is, in the screen's order.
    public static func docksRequest(_ n: XbinNode) -> Bool { n.type == "request" && n.props.bool("dock") }

    /// What is docked floats over the screen's end — a `dock`, a composer's
    /// box — and the rows run on under it; else it stands on the bar's
    /// material, edge to edge.
    public var floats: Bool { docked.contains(where: Self.floats) }
    public static func floats(_ n: XbinNode) -> Bool { n.type == "dock" || (n.type == "composer" && n.props.string("style") == "box") }

    /// A list or form screen: the body is a grouped `List`/`Form`.
    public var isGrouped: Bool { style != .scroll }

    /// The body holds a transcript: it scrolls itself (no outer scroll view),
    /// and the composer docks below it.
    public var isChat: Bool { body.contains { $0.type == "transcript" } }

    /// A scroll screen whose whole body is one `list`: that list becomes the
    /// screen's (lazy, full-bleed) body instead of a card in a scroll view —
    /// also under a row of filter chips (``leadChips``), which then scroll
    /// away with its rows.
    public var soleList: XbinNode? {
        guard style == .scroll, let last = body.last, last.type == "list" else { return nil }
        return body.count == 1 || (body.count == 2 && leadChips != nil) ? last : nil
    }

    /// A scroll screen that holds nothing but what says so ("No letter open"
    /// beside a list, "No longer there"): it stands in the middle of the
    /// screen, not at the head of a page. One that is pulled to refresh
    /// scrolls, and keeps it at its head.
    public static func soleEmpty(_ screen: XbinNode) -> XbinNode? {
        let layout = ScreenLayout(screen)
        guard layout.style == .scroll, layout.body.count == 1, !screen.props.bool("refreshable") else { return nil }
        return layout.body.first { $0.type == "empty" }
    }

    /// A list's filters (`picker style="chips"`, rev 4, D419) as the first
    /// thing in the body: a line above the rows with no card round it.
    public var leadChips: XbinNode? {
        guard let first = body.first, first.type == "picker", first.props.string("style") == "chips" else { return nil }
        return first
    }

    /// A scroll screen that is one `pager` with no `height` (D419): the pager
    /// takes the screen, each page scrolling itself (one letter after another)
    /// — also under a line of `chips` (its days), which then stays.
    public var fillPager: XbinNode? {
        guard style == .scroll, let last = body.last, last.type == "pager", last.props.string("height") == nil else { return nil }
        return body.count == 1 || (body.count == 2 && leadChips != nil) ? last : nil
    }

    /// A scroll screen's `canvas` that fills (canvas rev 2, D208): the
    /// screen no longer scrolls — its other children sit above the island
    /// at their own height, and the island takes the rest (its own page
    /// scrolls and zooms: a document reader). Not on a chat screen.
    public var fillCanvas: XbinNode? {
        guard style == .scroll, !isChat else { return nil }
        return body.first { $0.type == "canvas" && CanvasProps($0).fill }
    }

    /// A scroll screen's `terminal` with nothing beside it but a line of
    /// `chips` over it (its tabs): it takes the screen and is typed into
    /// where it is (else it is a box that shows, opened large to type).
    public var fillTerminal: XbinNode? {
        guard style == .scroll, !isChat, let last = body.last, last.type == "terminal" else { return nil }
        return body.count == 1 || (body.count == 2 && leadChips != nil) ? last : nil
    }

    /// Rows scroll under a bottom toolbar of buttons alone: they fade out
    /// there, or each button's glass lies on a row's avatar and words. With
    /// words in the bar the system does it by itself; a pager's pages draw
    /// their own edges, and what is docked has the rows end above it.
    public var fadesUnderBar: Bool {
        guard let bottomToolbar, !bottomToolbar.children.isEmpty, BottomToolbar(bottomToolbar).words == nil else { return false }
        return fillPager == nil && !isChat && docked.isEmpty
    }

    /// Whether the screen's body is one thing that scrolls from under its bar:
    /// a list, a form, a page — not a chat, a pager, a terminal or a canvas,
    /// which stand below it.
    public var scrollsAsOne: Bool {
        style != .scroll || (!isChat && fillPager == nil && fillTerminal == nil && fillCanvas == nil)
    }

    /// Whether the title shows large: `large` when given; else large on a
    /// stack's root list/form screen, inline when pushed, in a sheet, or on a
    /// scroll screen.
    public static func largeTitle(_ screen: XbinNode, pushed: Bool, inSheet: Bool) -> Bool {
        if let l = screen.props.optionalBool("large") { return l }
        let style = Style(rawValue: screen.props.string("style") ?? "") ?? .scroll
        return !pushed && !inSheet && style != .scroll
    }
}

/// A `list`'s children in runs: consecutive non-section children share one
/// group; each `section` is its own (the reference renderer's grouping).
@MainActor
public enum ListRuns {
    public enum Run {
        case rows([XbinNode])
        case section(XbinNode)
    }

    public static func runs(_ children: [XbinNode]) -> [Run] {
        var out: [Run] = []
        for c in children {
            if c.type == "section" {
                out.append(.section(c))
            } else if case .rows(let rs)? = out.last {
                out[out.count - 1] = .rows(rs + [c])
            } else {
                out.append(.rows([c]))
            }
        }
        return out
    }
}

/// A `fragment`'s (or the root's) children: sheets present over the rest
/// (bottom sheets modally, drawers as an overlay).
@MainActor
public struct FragmentLayout {
    public let content: [XbinNode]
    /// Bottom sheets.
    public let sheets: [XbinNode]
    /// Sheets from the leading edge.
    public let drawers: [XbinNode]

    public init(_ children: [XbinNode]) {
        content = children.filter { $0.type != "sheet" }
        sheets = children.filter { $0.type == "sheet" && !SheetProps.isDrawer($0) }
        drawers = children.filter(SheetProps.isDrawer)
    }

    /// The drawers of a `nav`'s screens: the navigation container draws
    /// them over itself (bar included), so a screen's drawer covers the
    /// whole stack like the reference renderer's.
    public static func drawers(ofScreens screens: [XbinNode]) -> [XbinNode] {
        screens.flatMap { $0.children.filter(SheetProps.isDrawer) }
    }
}

/// Where a `toolbar`'s items go (rev 2 `place`): the bar's trailing end (the
/// default, and for an unknown value), its leading end, or a bottom toolbar.
public enum ToolbarPlace: String, Sendable, CaseIterable {
    case trailing, leading, bottom

    @MainActor
    public init(_ toolbar: XbinNode) {
        self = ToolbarPlace(rawValue: toolbar.props.string("place") ?? "") ?? .trailing
    }
}

/// `sheet` props with the reference renderer's defaults: open unless
/// `open` is false; detents from a string or a list, `large` by default;
/// from the bottom edge unless `edge` is `leading` (a drawer: no detents).
/// Rev 2: the `full` detent covers the screen (a full-screen cover, no
/// swipe to dismiss); a `sheet` among its children presents over it. Rev 3
/// (D419): the `fit` detent is as tall as what it holds, at most `large`;
/// `hold` keeps it up when the person swipes it down, and reports `attempt`.
@MainActor
public struct SheetProps {
    public enum Detent: String, Sendable, CaseIterable { case medium, large, full, fit }
    public enum Edge: String, Sendable, CaseIterable { case bottom, leading }

    public let isOpen: Bool
    /// Where it comes from; an unknown value reads as `bottom`.
    public let edge: Edge
    public let title: String?
    public let detents: [Detent]
    /// The body is one `screen` or `nav`: it brings its own bar.
    public let isWhole: Bool
    public let toolbar: XbinNode?
    public let body: [XbinNode]
    /// Sheets presented over this one (rev 2).
    public let nested: [XbinNode]
    /// There is something unsaved (rev 3): closing it by hand is the tile's to answer.
    public let holds: Bool

    public init(_ sheet: XbinNode) {
        isOpen = sheet.value("open")?.boolValue ?? true
        holds = sheet.props.bool("hold")
        edge = Edge(rawValue: sheet.props.string("edge") ?? "") ?? .bottom
        title = sheet.props.nonEmpty("title")
        var ds: [Detent] = []
        switch sheet.props["detents"] {
        case .string(let s)?: ds = [Detent(rawValue: s)].compactMap { $0 }
        case .array(let a)?: ds = a.compactMap { Detent(rawValue: $0.stringValue ?? "") }
        default: break
        }
        detents = ds.isEmpty ? [.large] : ds
        let tb = sheet.children.first { $0.type == "toolbar" }
        toolbar = tb
        body = sheet.children.filter { $0 !== tb && $0.type != "sheet" }
        nested = sheet.children.filter { $0.type == "sheet" }
        isWhole = body.count == 1 && (body[0].type == "screen" || body[0].type == "nav")
    }

    /// A full-screen cover (`full` among the detents): no grabber, no swipe
    /// to dismiss — the sheet's own buttons close it.
    public var isFull: Bool { detents.contains(.full) }

    /// As tall as what it holds (rev 3), among its detents.
    public var fits: Bool { !isFull && detents.contains(.fit) }

    /// What the person closing it by hand reports — the ×, a swipe, a tap
    /// outside: `dismiss`, or `attempt` where it holds.
    public var closing: String { holds ? "attempt" : "dismiss" }

    /// A drawer: slides in from the leading edge over the view.
    public var isDrawer: Bool { edge == .leading }

    /// Whether `node` is a `sheet` with `edge="leading"`.
    public static func isDrawer(_ node: XbinNode) -> Bool {
        node.type == "sheet" && node.props.string("edge") == Edge.leading.rawValue
    }
}

/// A drawer's geometry and gestures (the reference renderer's
/// `.sheet.edge-leading`: 86 % of the width, at most 400 points).
public enum DrawerMetrics {
    /// The drawer's width in a container `width` points wide.
    public static func width(container width: Double) -> Double {
        max(0, min(width * 0.86, 400))
    }

    /// The backdrop's opacity while the drawer is dragged `offset` points
    /// towards the leading edge (0: fully open).
    public static func scrim(offset: Double, width: Double) -> Double {
        guard width > 0 else { return 0 }
        return 0.28 * max(0, min(1, 1 - offset / width))
    }

    /// How far a drag has moved the drawer towards the leading edge, from
    /// the drag's horizontal translation in the view's own (layout
    /// direction–relative) coordinates: negative is towards the leading
    /// edge. Never past fully open.
    public static func offset(translation: Double) -> Double {
        max(0, -translation)
    }

    /// Whether letting go closes the drawer: dragged past a third of its
    /// width, or flung towards the leading edge (the predicted end is past
    /// half of it).
    public static func dismisses(offset: Double, predicted: Double, width: Double) -> Bool {
        offset > width / 3 || predicted > width / 2
    }
}

/// How a `split` lays out its two children (plans/native.md §15).
public enum SplitLayout: Sendable, Equatable {
    /// Side by side: `NavigationSplitView` (or `ArrangementView` on an
    /// iPhone Duo SDK, iOS 27.1).
    case columns
    /// One above the other (compact width, `prefer="single"`, or not two
    /// children) — a rev-1 split, which has no `detail` state.
    case stacked
    /// Rev 2, a split with `detail` (even false) where it doesn't show two
    /// columns: a navigation stack of the list, with the detail pushed over
    /// it while `detail` is true (Back reports `close`).
    case collapsed

    /// Rev 3 (D208): a split whose two columns share a regular width
    /// equally (`halves`) — a document beside its conversation. Compact, it
    /// collapses or stacks as any other.
    @MainActor
    public static func halves(_ split: XbinNode) -> Bool { split.props.bool("halves") }

    /// The width of a halves split's leading column in a split `width`
    /// points wide: half of it, as long as the other keeps ``halvesDetailMin``
    /// — else the rest, never under the list column's 280. An iPad in
    /// portrait (834 pt) laid a half-width sidebar OVER the detail instead
    /// of beside it (`NavigationSplitView` tiles only while the detail keeps
    /// its own minimum; 360 | 474 tiled, 417 | 417 didn't), so there the
    /// conversation gets 354 and the document 480.
    public static func halfWidth(_ width: Double) -> Double {
        max(280, min((width / 2).rounded(.down), width - halvesDetailMin))
    }

    /// What the second column of a halves split keeps at least.
    public static let halvesDetailMin = 480.0

    /// A halves split's leading column in a split `width` points wide: it
    /// starts at ``halfWidth(_:)``, and the person drags the bar between
    /// the two to any ratio that leaves each side ``halvesSideMin`` (D213).
    public static func halvesWidths(_ width: Double) -> ColumnWidths {
        let ideal = halfWidth(width)
        return ColumnWidths(min: Swift.min(halvesSideMin, ideal), ideal: ideal, max: Swift.max(ideal, width - halvesSideMin))
    }

    /// What either side of a halves split keeps at least, dragged.
    public static let halvesSideMin = 280.0

    /// A halves split's second column in a split `width` points wide: the
    /// rest of ``halvesWidths(_:)``. Given to the column itself: on its own,
    /// the system kept it at a minimum of its own (448 pt on an 11-inch iPad
    /// in portrait, where the bar dragged only 32 pt toward it; 2026-11-01).
    public static func halvesDetailWidths(_ width: Double) -> ColumnWidths {
        let lead = halvesWidths(width)
        let ideal = width - lead.ideal
        return ColumnWidths(min: Swift.min(halvesSideMin, ideal), ideal: ideal, max: Swift.max(ideal, width - lead.min))
    }

    /// A column's width: where it starts, and how far it may be dragged.
    public struct ColumnWidths: Sendable, Equatable {
        public var min: Double
        public var ideal: Double
        public var max: Double
    }

    public init(children: Int, regularWidth: Bool, prefer: String?, collapses: Bool = false) {
        if children >= 2 && regularWidth && prefer != "single" { self = .columns }
        else if children >= 2 && collapses { self = .collapsed }
        else { self = .stacked }
    }

    /// A split node's layout at a width.
    @MainActor
    public init(_ split: XbinNode, regularWidth: Bool) {
        self.init(children: split.children.count, regularWidth: regularWidth, prefer: split.props.string("prefer"),
                  collapses: split.binds("detail"))
    }
}

/// A rev-2 `split`'s controlled state: whether the detail is open (compact)
/// and which columns show (regular).
@MainActor
public struct SplitState {
    public enum Columns: String, Sendable, CaseIterable { case auto, all, detail }

    public let detail: Bool
    public let columns: Columns

    public init(_ split: XbinNode) {
        detail = split.value("detail")?.boolValue ?? false
        columns = Columns(rawValue: Props.text(split.value("columns")) ?? "") ?? .auto
    }
}

/// A screen's `toolbar` items for the navigation bar: what it shows (a
/// picker's current choice, badges) grouped apart from what it does
/// (buttons, menus), so the bar reads as two small groups instead of one
/// dense one.
@MainActor
public struct ToolbarGroups {
    /// Pickers, badges and (rev 3) words, in order.
    public let status: [XbinNode]
    /// Buttons and menus, in order.
    public let actions: [XbinNode]

    public init(_ toolbar: XbinNode?) {
        let items = toolbar?.children ?? []
        status = items.filter { Self.shows.contains($0.type) }
        actions = items.filter { !Self.shows.contains($0.type) }
    }

    private static let shows: Set<String> = ["picker", "badge", "text"]

    /// The one that stands out (`style="filled"`, rev 3), apart from the
    /// others at the end of the bar.
    public var prominent: XbinNode? { actions.last { ($0.type == "button" || $0.type == "menu") && $0.props.string("style") == "filled" } }

    /// The actions beside it.
    public var others: [XbinNode] { prominent.map { p in actions.filter { $0 !== p } } ?? actions }

    /// The ⋯ the host's items go into (XbinHostMenu): the first menu that
    /// opens on a tap — not one whose tap is a button's (rev 3: Send, held:
    /// Send later), nor one that says by its glyph or its look what it is for
    /// (New held Reload under Schedule and Watcher, 2026-12-26).
    public var menu: XbinNode? {
        actions.first { m in
            m.type == "menu" && !m.listens(to: "tap") && m !== prominent
                && [nil, XbinIcons.UI.more].contains(XbinIcons.symbols[m.props.string("icon") ?? ""])
        }
    }

    /// Whether the screen a split's column `node` starts on has a ⋯ of its
    /// own: the host's items then go into that one (XbinHostMenu).
    @MainActor
    public static func hasMenu(column node: XbinNode) -> Bool {
        guard let screen = node.type == "nav" ? node.children.first : node, screen.type == "screen" else { return false }
        return ToolbarGroups(ScreenLayout(screen).toolbar).menu != nil
    }
}

/// A bottom toolbar's items round its words (toolbar rev 3, D419): a mail
/// list's "Updated just now" stands between its buttons with no plate of
/// its own. The first `text` is the words; another stays among the items.
@MainActor
public struct BottomToolbar {
    public let before: [XbinNode]
    public let words: XbinNode?
    public let after: [XbinNode]

    public init(_ toolbar: XbinNode?) {
        let items = toolbar?.children ?? []
        guard let i = items.firstIndex(where: { $0.type == "text" }) else {
            before = items
            words = nil
            after = []
            return
        }
        before = Array(items[..<i])
        words = items[i]
        after = Array(items[(i + 1)...])
    }
}

/// `tabs` state: the tabs in order and the selected key (the shown
/// `selected`, else the first tab's key).
@MainActor
public struct TabsState {
    public let tabs: [XbinNode]
    public let selected: String

    public init(_ tabs: XbinNode) {
        let list = tabs.children.filter { $0.type == "tab" }
        self.tabs = list
        let first = list.first?.props.string("key") ?? ""
        let sel = Props.text(tabs.value("selected")) ?? first
        selected = list.contains { $0.props.string("key") == sel } ? sel : first
    }

    /// `style="bar"`: the system's bar of tabs, not a segmented control.
    public static func isBar(_ node: XbinNode) -> Bool { node.type == "tabs" && node.props.string("style") == "bar" }

    /// The search of a list screen in a tab is the list's first row; another
    /// screen's is a button of the bar.
    public static func searchesInList(_ screen: XbinNode) -> Bool {
        screen.value("search") != nil && screen.props.string("style") == "list"
    }

    public var current: XbinNode? { tabs.first { $0.props.string("key") == selected } }

    /// The screen a tab stands on: its one child, or its `nav`'s first (nil:
    /// something else, or not built yet).
    public static func screen(_ tab: XbinNode) -> XbinNode? {
        guard tab.children.count == 1 else { return nil }
        let child = tab.children[0].type == "nav" ? tab.children[0].children.first : tab.children[0]
        return child?.type == "screen" ? child : nil
    }

    /// The `nav` a tab stands on (nil: none, or not built yet).
    public static func stack(_ tab: XbinNode?) -> XbinNode? {
        guard let tab, screen(tab) != nil, tab.children[0].type == "nav" else { return nil }
        return tab.children[0]
    }

    public static func key(_ tab: XbinNode) -> String { tab.props.string("key") ?? "" }

    public static func title(_ tab: XbinNode) -> String {
        tab.props.nonEmpty("title") ?? tab.props.string("key") ?? ""
    }
}

/// A `canvas`'s props (rev 2, D208: `fill`, `zoom`): its height in points
/// (the `height` token, 160 by default; ignored when it fills), whether it
/// takes the rest of its screen, and the page zoom (0.5 to 3, 1 by default).
/// Rev 3 (D419): `fit` (its page's height; `fill` wins) and `images`.
@MainActor
public struct CanvasProps {
    public let fill: Bool
    public let fit: Bool
    /// `images="web"`, which only `html` has.
    public let pictures: Bool
    public let zoom: Double
    public let height: Double

    public init(_ canvas: XbinNode) {
        let p = canvas.props
        fill = p.bool("fill")
        fit = p.bool("fit") && !p.bool("fill")
        pictures = p.string("images") == "web" && p.string("html") != nil
        zoom = CanvasDocument.zoom(p.number("zoom"))
        height = XbinHeight(p.string("height"))?.points ?? 160
    }
}

/// The children of a sheet that fits them (`detents="fit"`, D419) in runs:
/// rows that follow each other share one card, anything else stands alone.
@MainActor
public enum FittedRuns {
    public static func runs(_ nodes: [XbinNode]) -> [[XbinNode]] {
        var out: [[XbinNode]] = []
        for n in nodes {
            if n.type == "row", out.last?.last?.type == "row" { out[out.count - 1].append(n) } else { out.append([n]) }
        }
        return out
    }
}
