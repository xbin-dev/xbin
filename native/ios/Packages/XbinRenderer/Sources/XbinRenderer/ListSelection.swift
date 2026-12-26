#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// The SwiftUI `List` behind a list screen and a scroll screen that is one
// `list` (D419, list rev 3): its look, the rows picked in it, the rows
// dragged in it, and the changes that move. What decides is XbinListRows and
// ListMotion (XbinRendererModel/Lists.swift, tested on Linux).

private struct ListNodeKey: EnvironmentKey {
    static let defaultValue: XbinNode? = nil
}

extension EnvironmentValues {
    /// The `list` a row stands in (of a section of it too): its rows ask it
    /// whether they are being picked, and drop themselves in it.
    var xbinList: XbinNode? {
        get { self[ListNodeKey.self] }
        set { self[ListNodeKey.self] = newValue }
    }
}

/// How a screen's `List` looks (`list style`).
enum ListLook: Equatable {
    case plain, grouped, inset

    @MainActor
    init(_ list: XbinNode?) {
        switch list?.props.string("style") ?? "" {
        case "plain": self = .plain
        case "grouped": self = .grouped
        default: self = .inset
        }
    }
}

/// The body of a `screen style="list"`: one `List` of everything in it. A
/// `list` among it that is `plain` makes it plain — edge to edge, the
/// sections' headers staying at the top —, whatever stands beside it a row of
/// the same; else it is the inset grouped one.
struct ListScreenBody: View {
    let layout: ScreenLayout
    /// The screen whose search is the list's first row (in a tab, ``TabSearchRow``).
    var search: XbinNode?

    var body: some View {
        let list = layout.body.first { $0.type == "list" }
        TileList(list: list, roots: layout.body, look: ListLook(list) == .plain ? .plain : .inset) {
            if let search { TabSearchRow(screen: search) }
            ForEach(layout.body) { n in
                if n === list {
                    NodeView(node: n)
                } else if BareLine.takes(n) { // a line of filters, a pager: no card round it
                    BareLine(node: n).selectionDisabled()
                } else {
                    NodeView(node: n).selectionDisabled()
                }
            }
        }
    }
}

/// A `List` of a tile's rows. `list`: the node its rows are picked, dragged
/// and scrolled as (nil: a screen of sections alone). `roots`: the nodes whose
/// rows come and go in it.
struct TileList<Rows: View>: View {
    let list: XbinNode?
    let roots: [XbinNode]
    let look: ListLook
    @ViewBuilder let rows: () -> Rows
    @Environment(\.xbin) private var cx
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let picking = list.map(XbinListRows.isPicking) ?? false
        let motion: Animation? = reduceMotion ? nil : .default
        Group {
            if let list, XbinListRows.offersPicking(list) {
                List(selection: picks(list)) { rows() }
                    .environment(\.editMode, editing(list))
            } else {
                List { rows() }
            }
        }
        .modifier(ListLookModifier(look: look))
        .animation(motion, value: ListMotion.tick(roots))
        .animation(motion, value: picking)
        .modifier(ListScrollModifier(list: list))
        .modifier(ListLeastHeight(dense: list?.props.string("density") == "compact"))
        .environment(\.xbinPlacement, .list)
    }

    /// The picked rows by wire key. The List writes them while the person
    /// picks (a tap, a drag down the circles, two fingers down the rows) —
    /// not as it leaves the mode, when it empties them of itself.
    private func picks(_ list: XbinNode) -> Binding<Set<String>> {
        let context = cx
        return mainBinding(get: { XbinListRows.isPicking(list) ? XbinListRows.picked(list) : [] }, set: { now in
            guard XbinListRows.isPicking(list) else { return }
            ListPick.set(list, now, cx: context)
        })
    }

    /// The mode the tile owns: two fingers drawn down the rows start it only
    /// where the tile binds `selecting`.
    private func editing(_ list: XbinNode) -> Binding<EditMode>? {
        let context = cx
        return mainBinding(get: { XbinListRows.isPicking(list) ? .active : .inactive }, set: { mode in
            let on = mode.isEditing
            guard list.binds("selecting") || list.listens(to: "selecting"), on != XbinListRows.isPicking(list) else { return }
            context?.emit(list, "selecting", ["value": .bool(on)])
        })
    }
}

private struct ListLookModifier: ViewModifier {
    let look: ListLook
    @Environment(\.xbinTabsBar) private var tabs

    /// (each look is a list of its own: the tab's bar is told as it comes)
    func body(content: Content) -> some View {
        switch look {
        case .plain: content.listStyle(.plain).listSectionSpacing(0).onAppear(perform: made) // (its headers part its sections; the system's gap over each cost a row)
        case .grouped: content.listStyle(.grouped).concreteBackground().onAppear(perform: made)
        case .inset: content.listStyle(.insetGrouped).concreteBackground().onAppear(perform: made)
        }
    }

    private func made() { tabs?.lists += 1 }
}

/// Picking rows of a list.
@MainActor
enum ListPick {
    /// `rows` are the picked rows now: `select {keys}` when that is a change.
    static func set(_ list: XbinNode, _ rows: Set<String>, cx: XbinRenderContext?) {
        let keys = XbinListRows.keys(list, picking: rows)
        guard Set(keys) != XbinListRows.picked(list) else { return }
        cx?.emit(list, "select", ["keys": .array(keys.map(JSONValue.string))])
        cx?.services.haptic?(.selection)
    }

    /// A row's own tap (VoiceOver's, or a list outside a `List`).
    static func toggle(_ row: XbinNode, in list: XbinNode, cx: XbinRenderContext?) {
        set(list, XbinListRows.picked(list).symmetricDifference([row.key]), cx: cx)
    }
}

/// A picked row stands on the grey an iPhone gives it. An iPad fills it with
/// the accent, and what a row is drawn in — black and grey words, its dot,
/// chips in their tones — can't be read on that.
private struct PickedPlate: ViewModifier {
    /// nil: not a row that can be picked, its background is its own.
    let picked: Bool?

    func body(content: Content) -> some View {
        if let picked {
            content
                .listRowBackground(picked ? Color(uiColor: .systemGray4) : nil)
                .environment(\.backgroundProminence, .standard)
        } else {
            content
        }
    }
}

/// The rows of a list or of one of its sections, in a `List`: each picked by
/// its key, dragged where the list has `reorder`.
struct ListGroupRows: View {
    let nodes: [XbinNode]
    /// The section they are of.
    var group: XbinNode?
    @Environment(\.xbin) private var cx
    @Environment(\.xbinList) private var list

    var body: some View {
        if let list {
            let reorder = XbinListRows.canReorder(list, group)
            let context = cx
            let kids = nodes
            let offers = XbinListRows.offersPicking(list)
            let picked = XbinListRows.isPicking(list) ? XbinListRows.picked(list) : []
            let alone = nodes.count == 1
            ForEach(nodes) { n in
                if n.type == "section" {
                    NodeView(node: n)
                } else {
                    NodeView(node: n)
                        .environment(\.xbinRowAlone, alone)
                        .modifier(PickedPlate(picked: offers && n.type == "row" ? picked.contains(n.key) : nil))
                        .modifier(ListRowRule(type: n.type))
                        .tag(n.key)
                        .selectionDisabled(n.type != "row")
                        .moveDisabled(!reorder || n.type != "row")
                }
            }
            .onMove(perform: reorder ? { from, to in
                MainActor.assumeIsolated {
                    guard let at = from.first, let drop = XbinListRows.drop(kids, from: at, to: to) else { return }
                    context?.model.move(drop, in: list)
                }
            } : nil)
        } else {
            ForEach(nodes) { NodeView(node: $0) }
        }
    }
}

/// The hairline under what isn't a row of words. SwiftUI starts it at the
/// first text inside, wherever that stands — a meter's figures at its end, a
/// day in the middle: here at the edge, and none round what draws its own or
/// stands alone.
struct ListRowRule: ViewModifier {
    let type: String

    @ViewBuilder func body(content: Content) -> some View {
        switch type {
        case "separator": content.listRowSeparator(.hidden)
        case "meter", "kv", "grid", "chart", "diff", "code", "progress", "skeleton":
            content.alignmentGuide(.listRowSeparatorLeading) { $0[.leading] }
        default: content
        }
    }
}

/// A list's children as rows of the enclosing `List`, and the `more` trigger
/// at the end. Where rows can be dragged and stand beside sections, each run of
/// them is a group of its own: a row moves within it.
struct ListRows: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        ListLead().selectionDisabled() // (a line of filters above them, Sideways.swift)
        Group {
            if XbinListRows.canReorder(node) && node.children.contains(where: { $0.type == "section" }) {
                ForEach(ListRuns.runs(node.children).map(Run.init)) { run in
                    switch run.run {
                    case .rows(let rows): ListGroupRows(nodes: rows)
                    case .section(let s): NodeView(node: s)
                    }
                }
            } else {
                ListGroupRows(nodes: node.children)
            }
            if node.listens(to: "more") {
                Color.clear
                    .frame(height: 1)
                    .listRowSeparator(.hidden)
                    .listRowBackground(Color.clear)
                    .selectionDisabled()
                    .onAppear { cx?.emit(node, "more") }
            }
        }
        .environment(\.xbinList, node)
    }

    private struct Run: Identifiable {
        let run: ListRuns.Run
        let id: ObjectIdentifier

        init(_ run: ListRuns.Run) {
            self.run = run
            switch run {
            case .rows(let rows): id = rows[0].id
            case .section(let s): id = s.id
            }
        }
    }
}

/// A row's place in a list with `density="compact"`: less room above and
/// below, a tap still 44 pt.
struct ListRowDensity: ViewModifier {
    let list: XbinNode?
    /// Nothing to tap, swipe or press on it: as high as its words, unless it is a section by itself.
    var still = false
    @Environment(\.xbinRowAlone) private var alone

    func body(content: Content) -> some View {
        if let list, list.props.string("density") == "compact" {
            content.frame(minHeight: (still && !alone ? XbinRowMetrics.denseStillHeight : XbinRowMetrics.minHeight) - 2 * XbinRowMetrics.densePadding).listRowInsets(.vertical, XbinRowMetrics.densePadding)
        } else {
            content
        }
    }
}

/// A `List` holds every row to a tap's height unless told otherwise; a compact
/// one has rows that take none (ListRowDensity keeps 44 pt for the rest).
struct ListLeastHeight: ViewModifier {
    let dense: Bool

    func body(content: Content) -> some View {
        if dense { content.environment(\.defaultMinListRowHeight, XbinRowMetrics.denseStillHeight) } else { content }
    }
}

/// VoiceOver's Move up and Move down for a row of a list with `reorder`.
struct RowMoveActions: ViewModifier {
    let node: XbinNode
    let list: XbinNode?
    let cx: XbinRenderContext?

    func body(content: Content) -> some View {
        if let list, let group = XbinListRows.groups(list).first(where: { g in g.children.contains { $0 === node } }), XbinListRows.canReorder(list, group) {
            content.accessibilityActions {
                if let up = XbinListRows.step(group.children, node, up: true) {
                    Button("Move up") { cx?.model.move(up, in: list) }
                }
                if let down = XbinListRows.step(group.children, node, up: false) {
                    Button("Move down") { cx?.model.move(down, in: list) }
                }
            }
        } else {
            content
        }
    }
}
#endif
