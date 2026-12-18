import SwiftUI
import XbinCore
import XbinRenderer

/// A mobile screen's cards on the column grid (D348, ``MobileGrid``):
/// columns about 96 points wide — 4 on a phone, more in landscape and on
/// an iPad — rows of 44 points, 8-point margins and gaps, each card `span`
/// columns by `rows` rows, placed in order as CSS Grid places them (the
/// web's editor draws the same grid). A larger text size grows every card
/// by whole rows (D350's second round: the box its tile is told carries the
/// text scale and the rows it grew to); an `auto` card is as tall as its
/// content, up to 8 rows grown with the text. In edit
/// mode a card is dragged to reorder, its corner handle resizes it in grid
/// steps within its tile's range, its badge removes it; VoiceOver gets the
/// same as actions (and the list editor, ScreenListEditor).
struct ScreenGrid: View {
    let workspace: WorkspaceModel
    let cards: [MobileCard]
    let width: CGFloat
    /// Edit mode: the editor the grid changes.
    var editor: MobileScreenEditor?
    /// Opens a tile at a route (`""`: its root).
    let open: (_ path: String, _ route: String) -> Void
    /// Opens a tile's web page at a sub-path and fragment (a card's `web` action).
    var web: (_ path: String, _ sub: String, _ fragment: String?) -> Void = { _, _, _ in }
    /// The workspace's deleted-tile records the person may see (D351): a
    /// card whose tile is gone says when it was deleted and until when it
    /// can be restored.
    var deleted: [DeletedTileRecord] = []

    /// The reader's Dynamic Type setting: a change redraws the grid (and
    /// tells every card's tile its new box).
    @Environment(\.dynamicTypeSize) private var typeSize
    @State private var dragging: String?
    @State private var drag: CGSize = .zero
    @State private var resizing: String?
    @State private var stretch: CGSize = .zero
    /// Each `auto` card's content height as drawn (by path).
    @State private var measured: [String: CGFloat] = [:]

    /// Rows are 44 points at every text size: cards grow by whole rows.
    private var rowHeight: CGFloat { CGFloat(MobileGrid.rowHeight) }
    private var columns: Int { MobileGrid.columns(width: Double(width)) }
    /// The reader's text scale (1 at the default size; XbinCardGrid): body
    /// text's size at their setting over its default 17 points.
    private var textScale: Double { XbinCardGrid.textScale(scaledBody: Self.bodyPoints(typeSize)) }

    /// Body text's point size at a Dynamic Type size (the system's own
    /// table: 17 at the default, 23 at xxxLarge — the kit's `largeTextScale`
    /// — 53 at the largest accessibility size). Read from the table: on the
    /// simulator (iOS 27.2) UIFontMetrics with a trait collection made from
    /// the environment's size gave the default scale at xxxLarge, and
    /// @ScaledMetric 22.3 points (XbinWidgetTests test04).
    static func bodyPoints(_ size: DynamicTypeSize) -> Double {
        switch size {
        case .xSmall: return 14
        case .small: return 15
        case .medium: return 16
        case .large: return 17
        case .xLarge: return 19
        case .xxLarge: return 21
        case .xxxLarge: return 23
        case .accessibility1: return 28
        case .accessibility2: return 33
        case .accessibility3: return 40
        case .accessibility4: return 47
        case .accessibility5: return 53
        @unknown default: return 17
        }
    }

    var body: some View {
        let cols = columns
        let scale = textScale
        let sizes = cards.map { previewSize($0, columns: cols) }
        let placed = MobileGrid.place(sizes, columns: cols, autoRows: autoRows(sizes, scale: scale), textScale: scale)
        let frames = placed.map { MobileGrid.frame($0, columns: cols, width: Double(width), rowHeight: Double(rowHeight)) }
        let height = MobileGrid.height(rows: MobileGrid.rowCount(placed), rowHeight: Double(rowHeight))
        MobileGridLayout(frames: frames.map { CGRect(x: $0.x, y: $0.y, width: $0.width, height: $0.height) },
                         size: CGSize(width: width, height: CGFloat(height))) {
            ForEach(Array(cards.enumerated()), id: \.element.id) { i, c in
                card(c, size: sizes[i], frame: frames[i], all: frames, columns: cols)
            }
        }
        // (no identifier on the grid itself: one set on a container reaches every card in it, and each card has its own)
    }

    /// Each `auto` card's rows: its content as drawn, its title bar and
    /// inset, up to 8 rows grown with the text (the bound until measured).
    private func autoRows(_ sizes: [CardSpan], scale: Double) -> [Int: Int] {
        var out: [Int: Int] = [:]
        for (i, c) in cards.enumerated() where sizes[i].isAuto {
            if let h = measured[c.path] { out[i] = MobileGrid.autoRows(content: Double(h), textScale: scale) }
        }
        return out
    }

    /// The box a card's tree is told (`xbin.native.card`, D350): its span
    /// and rows as the person chose them, the screen's columns, its
    /// content's size in that box, and at the reader's text size the box it
    /// grows to (`textScale`, `grownRows`, `grownHeight` — what its frame
    /// is; an `auto` card's bound: 8 rows grown) — XbinCardGrid's rule, which
    /// the reference renderer and the web editor share.
    private func box(_ size: CardSpan) -> NativeCardBox {
        XbinCardGrid.box(span: size.span, rows: size.rows.map { .count($0) } ?? .auto, screenWidth: Double(width), textScale: textScale)
    }

    /// A card's size while it is being resized (the handle's steps), else its own.
    private func previewSize(_ c: MobileCard, columns: Int) -> CardSpan {
        let s = workspace.cardSize(c)
        guard resizing == c.path else { return MobileGrid.fitted(s, columns: columns) }
        let cw = MobileGrid.columnWidth(columns: columns, width: Double(width)) + MobileGrid.gap
        let dSpan = Int((Double(stretch.width) / cw).rounded())
        // (a step of the person's rows; at a large text size each shows grown)
        let dRows = Int((Double(stretch.height) / ((Double(rowHeight) + MobileGrid.gap) * max(1, textScale))).rounded())
        return MobileGrid.fitted(MobileGrid.resized(s, dSpan: dSpan, dRows: dRows, proposal: workspace.tile(c.path)?.mobile?.card,
                                                    columns: columns), columns: columns)
    }

    @ViewBuilder
    private func card(_ c: MobileCard, size: CardSpan, frame: (x: Double, y: Double, width: Double, height: Double),
                      all: [(x: Double, y: Double, width: Double, height: Double)], columns: Int) -> some View {
        let tile = workspace.tile(c.path) ?? TileInfo(path: c.path)
        let isDragged = dragging == c.path
        // the card's box (`xbin.native.card`, D350): its span and rows on this screen's columns, its content's size
        Group {
            let kind = MobileCardKind(path: c.path, catalog: workspace.catalog)
            if case .tile = kind {
                TileCard(tile: tile, box: box(size), workspace: workspace,
                         open: { route in open(c.path, route) }, web: { sub, f in web(c.path, sub, f) },
                         measured: { h in let h = h.rounded(.up); if measured[c.path] != h { measured[c.path] = h } })
            } else {
                // switched off, or gone (with its deleted record's dates where the person may see them): a static card that loads nothing (D348)
                StaticCard(title: tile.title, words: kind.words(deleted: DeletedTileRecord.held(deleted, path: c.path)) ?? "",
                           workspace: workspace, path: c.path)
            }
        }
            .allowsHitTesting(editor == nil)
            .xbinCard()
            .xbinPartTab(tile.path == "tiles/admin" ? .admin : nil)
            .overlay { if editor != nil { editChrome(c, size: size, tile: tile, columns: columns, frame: frame, all: all) } }
            .offset(x: isDragged ? drag.width : 0, y: isDragged ? drag.height : 0)
            .zIndex(isDragged || resizing == c.path ? 1 : 0)
            .scaleEffect(isDragged ? 1.03 : 1)
            .shadow(color: .black.opacity(isDragged ? 0.25 : 0), radius: 8)
            .modifier(CardMenu(on: editor == nil, workspace: workspace, tile: tile, open: openSurface))
            .accessibilityElement(children: .contain)
            .accessibilityLabel(Text(verbatim: CardTitleBar.title(workspace.tileMeta[tile.path], tile)))
            .accessibilityValue(Text(verbatim: editor == nil ? "" : CardSizeWords.words(size)))
            .modifier(EditActions(editor: editor, path: c.path, size: workspace.cardSize(c),
                                  proposal: tile.mobile?.card, columns: columns))
            .accessibilityIdentifier("card:\(c.path)")
    }

    /// A long press's menu opens a tile's surfaces (sessions, an inner screen).
    @Environment(WorkspaceNav.self) private var nav
    private func openSurface(_ s: Surface) { workspace.open(s, in: nav) }

    /// Edit mode's chrome on a card: its size in grid units; the title bar
    /// is the grip a drag reorders by (the rest of the screen still
    /// scrolls); the remove badge; the resize handle.
    @ViewBuilder
    private func editChrome(_ c: MobileCard, size: CardSpan, tile: TileInfo, columns: Int,
                            frame: (x: Double, y: Double, width: Double, height: Double),
                            all: [(x: Double, y: Double, width: Double, height: Double)]) -> some View {
        ZStack(alignment: .top) {
            Rectangle().fill(XbinColor.accent.opacity(0.06))
            Text(verbatim: "\(size.span) × \(size.rows.map { "\($0)" } ?? "auto")")
                .font(.caption.monospacedDigit().weight(.semibold))
                .padding(.horizontal, 6).padding(.vertical, 2)
                .background(XbinColor.surface, in: .xbinPlate)
                .frame(maxWidth: .infinity, maxHeight: .infinity)
                .accessibilityHidden(true)
            HStack {
                Spacer()
                Image(systemName: "line.3.horizontal").font(.caption.weight(.bold)).foregroundStyle(XbinColor.accent)
                    .padding(.trailing, 26)
            }
            .frame(height: MobileGrid.titleBar)
            .background(XbinColor.accent.opacity(0.10))
            .contentShape(Rectangle())
            .overlay { reorder(c, frame: frame, all: all) }
            // (an element of its own, labelled: a hidden one handed its identifier to the card, and a drag found the card's middle)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text("Move \(tile.title): press, then drag"))
            .accessibilityIdentifier("card-grip:\(c.path)")
        }
        .overlay(alignment: .topLeading) {
            Button { withAnimation(.snappy) { editor?.remove(c.path) } } label: {
                Image(systemName: "minus.circle.fill").symbolRenderingMode(.palette).foregroundStyle(.white, .red)
                    .font(.title3).background(Circle().fill(.white).padding(3))
            }
            .buttonStyle(.plain)
            .offset(x: -8, y: -8)
            .accessibilityLabel(Text("Remove \(tile.title)"))
            .accessibilityIdentifier("card-remove:\(c.path)")
        }
        .overlay(alignment: .bottomTrailing) {
            Image(systemName: "arrow.up.left.and.arrow.down.right")
                .font(.caption.weight(.bold))
                .foregroundStyle(XbinColor.onAccent)
                .frame(width: 26, height: 26)
                .background(XbinColor.accent, in: .xbinPlate)
                .padding(4)
                .contentShape(Rectangle())
                .overlay { resize(c, columns: columns) }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text("Resize \(tile.title): press, then drag"))
                .accessibilityIdentifier("card-resize:\(c.path)")
        }
    }

    /// Drag a card to another card's place: it takes that place, the rest
    /// move up or down. A press first, then the drag (PressDrag) — a swipe
    /// still scrolls the screen.
    private func reorder(_ c: MobileCard, frame: (x: Double, y: Double, width: Double, height: Double),
                         all: [(x: Double, y: Double, width: Double, height: Double)]) -> PressDrag {
        PressDrag(changed: { t in
            if dragging != c.path { dragging = c.path }
            drag = t
        }, ended: { t in
            if let t {
                let p = CGPoint(x: frame.x + frame.width / 2 + Double(t.width), y: frame.y + frame.height / 2 + Double(t.height))
                if let target = Self.target(p, frames: all) {
                    withAnimation(.snappy) { editor?.move(c.path, to: target) }
                }
            }
            dragging = nil
            drag = .zero
        })
    }

    /// The card under `p`, else the nearest by its centre.
    static func target(_ p: CGPoint, frames: [(x: Double, y: Double, width: Double, height: Double)]) -> Int? {
        if let i = frames.firstIndex(where: { p.x >= $0.x && p.x <= $0.x + $0.width && p.y >= $0.y && p.y <= $0.y + $0.height }) { return i }
        return frames.indices.min { a, b in
            let (fa, fb) = (frames[a], frames[b])
            let da = pow(fa.x + fa.width / 2 - p.x, 2) + pow(fa.y + fa.height / 2 - p.y, 2)
            let db = pow(fb.x + fb.width / 2 - p.x, 2) + pow(fb.y + fb.height / 2 - p.y, 2)
            return da < db
        }
    }

    /// The corner handle: columns and rows in grid steps, within the
    /// tile's range (a press, then the drag, as for reordering).
    private func resize(_ c: MobileCard, columns: Int) -> PressDrag {
        PressDrag(minimumDuration: 0.1, changed: { t in
            if resizing != c.path { resizing = c.path }
            stretch = t
        }, ended: { t in
            if t != nil {
                let next = previewSize(c, columns: columns)
                withAnimation(.snappy) { editor?.setSize(c.path, next) }
            }
            resizing = nil
            stretch = .zero
        })
    }
}

/// A card's long-press menu (TileMenu) — none at all in edit mode, where a
/// press starts a drag.
private struct CardMenu: ViewModifier {
    let on: Bool
    let workspace: WorkspaceModel
    let tile: TileInfo
    let open: (Surface) -> Void

    func body(content: Content) -> some View {
        if on {
            content.contextMenu { TileMenu(workspace: workspace, tile: tile, pick: open) }
        } else {
            content
        }
    }
}

/// Places a grid's cards where ``MobileGrid`` says, one frame each, in order.
struct MobileGridLayout: Layout {
    let frames: [CGRect]
    let size: CGSize

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize { size }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for i in subviews.indices where i < frames.count {
            let f = frames[i]
            subviews[i].place(at: CGPoint(x: bounds.minX + f.minX, y: bounds.minY + f.minY), anchor: .topLeading,
                              proposal: ProposedViewSize(width: f.width, height: f.height))
        }
    }
}

/// VoiceOver's way through edit mode: move a card, size it, remove it.
private struct EditActions: ViewModifier {
    let editor: MobileScreenEditor?
    let path: String
    let size: CardSpan
    let proposal: CardProposal?
    let columns: Int

    func body(content: Content) -> some View {
        if let editor {
            content
                .accessibilityAction(named: Text("Move earlier")) { editor.move(path, by: -1) }
                .accessibilityAction(named: Text("Move later")) { editor.move(path, by: 1) }
                .accessibilityAction(named: Text("Wider")) { editor.setSize(path, MobileGrid.resized(size, dSpan: 1, proposal: proposal, columns: columns)) }
                .accessibilityAction(named: Text("Narrower")) { editor.setSize(path, MobileGrid.resized(size, dSpan: -1, proposal: proposal, columns: columns)) }
                .accessibilityAction(named: Text("Taller")) { editor.setSize(path, MobileGrid.resized(size, dRows: 1, proposal: proposal, columns: columns)) }
                .accessibilityAction(named: Text("Shorter")) { editor.setSize(path, MobileGrid.resized(size, dRows: -1, proposal: proposal, columns: columns)) }
                .accessibilityAction(named: Text("Remove")) { editor.remove(path) }
        } else {
            content
        }
    }
}
