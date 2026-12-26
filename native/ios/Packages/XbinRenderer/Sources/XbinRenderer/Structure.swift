#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// Structure primitives (plans/native.md §8.1) that aren't navigation:
// fragment, section, stack, list, disclosure, and a toolbar outside a screen.

/// `fragment`: no visual of its own — its children in place, sheets
/// presented over them and drawers laid over them.
struct FragmentView: View {
    let node: XbinNode
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let layout = FragmentLayout(node.children)
        let sheets = SheetsModifier(sheets: layout.sheets, drawers: layout.drawers)
        if placement == .list || placement == .chat || placement == .toolcard {
            // Inside a list or transcript every child is its own row.
            ForEach(node.children) { NodeView(node: $0) }
        } else if layout.content.count == 1 {
            NodeView(node: layout.content[0]).modifier(sheets)
        } else {
            VStack(spacing: 0) { ForEach(layout.content) { NodeView(node: $0) } }
                .modifier(sheets)
        }
    }
}

/// Presents bottom `sheets` over the content (or draws them inline for
/// snapshots, ``XbinRenderOptions/inlineSheets``) and lays `drawers` over
/// it (``DrawerLayer``, the same in both).
///
/// The content keeps its identity whether or not a sheet is open: the
/// sheets come and go inside a background (an overlay), never by choosing
/// between two ways of wrapping the content — wrapped one way with no sheet
/// and another with one, everything under it was a new view each time a
/// sheet opened or closed (a screen's scroll position, what was typed; a
/// split's pushed detail, ``TopLevelView``).
struct SheetsModifier: ViewModifier {
    let sheets: [XbinNode]
    var drawers: [XbinNode] = []
    @Environment(\.xbin) private var cx

    func body(content: Content) -> some View {
        let inline = cx?.options.inlineSheets == true
        content
            .background {
                if !inline { ForEach(sheets) { SheetView(node: $0) } }
            }
            .overlay(alignment: .bottom) {
                if inline { ForEach(sheets) { SheetView(node: $0) } }
            }
            .modifier(DrawersModifier(drawers: drawers))
    }
}

/// Lays `drawers` over the content (each covers it while open) — in an
/// overlay that is there with none, so the content keeps its identity as
/// drawers come and go (``SheetsModifier``).
struct DrawersModifier: ViewModifier {
    let drawers: [XbinNode]

    func body(content: Content) -> some View {
        content.overlay {
            ForEach(drawers) { DrawerLayer(node: $0) }
        }
    }
}

/// `section`: a `Section` of a list/form screen, or a titled card group on a
/// scroll screen. `collapsible` sections fold with a tap on the header.
struct SectionView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let p = node.props
        let collapsible = p.bool("collapsible")
        let collapsed = collapsible && (node.value("collapsed")?.boolValue ?? false)
        let footer = collapsed ? nil : p.nonEmpty("footer")
        if placement == .list {
            let titled = collapsible || p.has("tip") || ["title", "badge", "more"].contains { p.nonEmpty($0) != nil }
            Group {
                if titled {
                    Section { rows(collapsed) } header: { SectionHeader(node: node, collapsible: collapsible, collapsed: collapsed) } footer: { foot(footer) }
                } else {
                    // (a header with nothing in it is a header's height of nothing)
                    Section { rows(collapsed) } footer: { foot(footer) }
                }
            }
            .listSectionSeparator(footer == nil ? .automatic : .hidden, edges: .bottom)
            .modifier(SectionIndex(letter: p.nonEmpty("index")))
        } else {
            VStack(alignment: .leading, spacing: 6) {
                SectionHeader(node: node, collapsible: collapsible, collapsed: collapsed)
                    .font(.footnote)
                    .foregroundStyle(XbinColor.muted)
                    .padding(.horizontal, 16)
                if !collapsed && !node.children.isEmpty { CardGroup(nodes: node.children) }
                if let footer {
                    Text(verbatim: footer)
                        .font(.footnote)
                        .foregroundStyle(XbinColor.muted)
                        .padding(.horizontal, 16)
                }
            }
        }
    }
}

extension SectionView {
    @ViewBuilder
    private func rows(_ collapsed: Bool) -> some View {
        if !collapsed { ListGroupRows(nodes: node.children, group: node) }
    }

    /// (a plain list draws one as a row, in the text's size and ink, a line under it)
    @ViewBuilder
    private func foot(_ words: String?) -> some View {
        if let words { Text(verbatim: words).font(.footnote).foregroundStyle(XbinColor.muted).listRowSeparator(.hidden) }
    }
}

/// A section's entry in the strip along a long list's edge (rev 3 `index`):
/// the system's own, which shows once a section of the list has one.
private struct SectionIndex: ViewModifier {
    let letter: String?

    func body(content: Content) -> some View {
        if let letter { content.sectionIndexLabel(Text(verbatim: letter)) } else { content }
    }
}

/// A section's title, badge and fold chevron, and (rev 3) its own button at
/// the end (`more`).
private struct SectionHeader: View {
    let node: XbinNode
    let collapsible: Bool
    let collapsed: Bool
    @Environment(\.xbin) private var cx

    var body: some View {
        let p = node.props
        let row = HStack(spacing: 6) {
            if let t = p.nonEmpty("title") { Text(verbatim: t) }
            if !collapsible { NodeTip(node: node, label: p.string("title") ?? "") }
            if let b = p.nonEmpty("badge") { Pill(text: b, tone: nil, small: true) }
            Spacer(minLength: 0)
            if collapsible {
                Image(systemName: collapsed ? XbinIcons.UI.chevronForward : XbinIcons.UI.chevronDown)
                    .font(.caption.weight(.semibold))
            }
        }
        if collapsible {
            HStack(spacing: 6) {
                Button {
                    cx?.emit(node, "toggle", ["collapsed": .bool(!collapsed)])
                } label: {
                    row.contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityAddTraits(.isHeader)
                NodeTip(node: node, label: p.string("title") ?? "")
                more
            }
        } else if p.nonEmpty("more") != nil {
            HStack(spacing: 6) {
                row.accessibilityAddTraits(.isHeader)
                more
            }
        } else {
            row.accessibilityAddTraits(.isHeader)
        }
    }

    @ViewBuilder
    private var more: some View {
        if let words = node.props.nonEmpty("more") {
            Button(words) { cx?.emit(node, "more") }
                .buttonStyle(.borderless)
                .font(.footnote.weight(.semibold))
                .textCase(nil)
                .tint(XbinColor.tint)
        }
    }
}

/// Cells in one rounded card with inset separators — a section or a run of
/// rows outside a `List`.
struct CardGroup: View {
    let nodes: [XbinNode]

    var body: some View {
        VStack(spacing: 0) {
            ForEach(Array(nodes.enumerated()), id: \.element.id) { i, n in
                if i > 0, n.type != "separator", nodes[i - 1].type != "separator" { Divider().padding(.leading, 16) }
                NodeView(node: n)
                    .padding(.horizontal, 16)
                    .padding(.vertical, 11)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }
        }
        .background(XbinColor.surface, in: RoundedRectangle.xbinPlate)
        .environment(\.xbinPlacement, .card)
    }
}

/// `stack`: `VStack`/`HStack` with a gap token, or a wrapping flow.
struct StackView: View {
    let node: XbinNode
    @Environment(\.xbinCompact) private var compact

    var body: some View {
        let p = node.props
        let horizontal = p.string("axis") == "h"
        let gap = CGFloat(XbinGap(p.string("gap"))?.points ?? XbinGap.standard(horizontal: horizontal))
        let align = p.string("align")
        Group {
            if horizontal && p.bool("scroll") {
                // rev 2 (D419): its children keep their size, sideways past the edge
                SidewaysScroll {
                    SidewaysStack(spacing: gap, align: Self.vertical(align)) { ForEach(node.children) { NodeView(node: $0) } }
                }
                .environment(\.xbinInHStack, true)
            } else if horizontal && p.bool("wrap") {
                FlowLayout(spacing: gap) { ForEach(node.children) { NodeView(node: $0) } }
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .environment(\.xbinInHStack, true)
            } else if horizontal {
                // On a widget's card a chart is the line's filler: the rest
                // is laid out first, the chart gets what's left (a spark's
                // worth at least).
                HStack(alignment: Self.vertical(align), spacing: gap) {
                    ForEach(node.children) { c in
                        if compact != nil && c.type == "chart" {
                            NodeView(node: c).frame(minWidth: 64).layoutPriority(-1)
                        } else {
                            NodeView(node: c)
                        }
                    }
                }
                .environment(\.xbinInHStack, true)
                .environment(\.xbinBleed, 0)
            } else {
                VStack(alignment: Self.horizontal(align), spacing: gap) { ForEach(node.children) { NodeView(node: $0) } }
                    .frame(maxWidth: .infinity, alignment: Self.frame(align))
                    .environment(\.xbinInHStack, false)
            }
        }
        .environment(\.xbinPlacement, .free)
    }

    static func vertical(_ a: String?) -> VerticalAlignment {
        switch a ?? "" {
        case "start": return .top
        case "end": return .bottom
        default: return .center
        }
    }

    static func horizontal(_ a: String?) -> HorizontalAlignment {
        switch a ?? "" {
        case "center": return .center
        case "end": return .trailing
        default: return .leading
        }
    }

    static func frame(_ a: String?) -> Alignment {
        switch a ?? "" {
        case "center": return .center
        case "end": return .trailing
        default: return .leading
        }
    }
}

/// A wrapping horizontal layout (`stack wrap`); the line breaking is
/// ``FlowLayoutMath`` (tested on Linux). It takes the width offered, or
/// with `hug` only its widest line's: a message's files, whose bubble
/// hugs them as it hugs its text (an image alone in a full-width bubble).
struct FlowLayout: Layout {
    var spacing: CGFloat
    var hug = false

    private func place(_ proposalWidth: CGFloat?, _ subviews: Subviews) -> ([CGSize], FlowLayoutMath.Placement) {
        let sizes = subviews.map { $0.sizeThatFits(.unspecified) }
        let width = proposalWidth.flatMap { $0.isFinite ? Double($0) : nil }
        let p = FlowLayoutMath.place(sizes.map { (Double($0.width), Double($0.height)) }, maxWidth: width,
                                     spacing: Double(spacing), lineSpacing: Double(spacing))
        return (sizes, p)
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let (_, p) = place(proposal.width, subviews)
        let offered = proposal.width.flatMap { $0.isFinite ? $0 : nil }
        let w = offered.map { hug ? min($0, CGFloat(p.width)) : $0 } ?? CGFloat(p.width)
        return CGSize(width: w, height: CGFloat(p.height))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        let (sizes, p) = place(bounds.width, subviews)
        for (i, s) in subviews.enumerated() {
            let o = p.origins[i]
            s.place(at: CGPoint(x: bounds.minX + CGFloat(o.x), y: bounds.minY + CGFloat(o.y)),
                    anchor: .topLeading, proposal: ProposedViewSize(sizes[i]))
        }
    }
}

/// `list`: inside a list screen its rows join the screen's `List`; as the
/// whole body of a scroll screen it is the screen's lazy `List`; elsewhere
/// (a stack on a scroll screen) its rows are card groups.
struct ListNodeView: View {
    let node: XbinNode
    var asScreenBody = false
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        if placement == .list {
            ListRows(node: node)
        } else if asScreenBody {
            TileList(list: node, roots: [node], look: ListLook(node)) { ListRows(node: node) }
        } else {
            VStack(alignment: .leading, spacing: 16) {
                ForEach(Array(ListRuns.runs(node.children).enumerated()), id: \.offset) { _, run in
                    switch run {
                    case .rows(let rows): CardGroup(nodes: rows)
                    case .section(let s): SectionView(node: s)
                    }
                }
                if node.listens(to: "more") {
                    Color.clear.frame(height: 1).onAppear { cx?.emit(node, "more") }
                }
            }
            .environment(\.xbinList, node)
        }
    }
}

/// `disclosure`: a `DisclosureGroup`; `open` is controlled.
struct DisclosureNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let open = mainBinding(
            get: { node.value("open")?.boolValue ?? false },
            set: { cx?.emit(node, "toggle", ["open": .bool($0)]) }
        )
        DisclosureGroup(isExpanded: open) {
            ForEach(node.children) { NodeView(node: $0) }
        } label: {
            WrappingText(text: node.props.string("title") ?? "")
        }
    }
}

/// A `toolbar` outside a screen or sheet (a child-rule violation the
/// runtime reported): its items in a row.
struct ToolbarInline: View {
    let node: XbinNode

    var body: some View {
        HStack(spacing: 12) { ForEach(node.children) { NodeView(node: $0) } }
            .environment(\.xbinPlacement, .toolbar)
    }
}
#endif
