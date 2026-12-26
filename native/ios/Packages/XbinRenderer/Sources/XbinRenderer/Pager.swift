#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `pager` (D419): its children side by side, one in front, turned with a
/// swipe. Only the page in front and its neighbours are built, however many
/// there are; the others hold their place. `selected` is controlled: a swipe
/// that came to rest on another page reports `change {key}`, and the tile's
/// new value turns the page. As tall as the page in front, or its `height`
/// (a picture takes the box, anything else scrolls in it), or — alone in a
/// scroll screen (`fills`) — the rest of the screen, each page scrolling
/// itself. Marks under it say where one is, and are what VoiceOver turns the
/// pages with ("2 of 5", adjustable). What scrolls sideways inside a page
/// keeps its swipes (``SidewaysGuard``).
struct PagerNodeView: View {
    let node: XbinNode
    var fills = false
    /// Nothing stands at the screen's foot: the pages run on under its edge.
    var under = false
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinBleed) private var bleed
    @Environment(\.accessibilityReduceMotion) private var still
    /// The page the scroll view has in front, by wire key.
    @State private var at: String?
    /// The pages' own heights, by wire key.
    @State private var heights: [String: CGFloat] = [:]
    @State private var place = PagerPlace()

    init(node: XbinNode, fills: Bool = false, under: Bool = false) {
        self.node = node
        self.fills = fills
        self.under = under
        let s = PagerState(node)
        _at = State(initialValue: s.pages.isEmpty ? nil : s.pages[s.front].key)
    }

    var body: some View {
        let s = PagerState(node)
        if !s.pages.isEmpty {
            let front = s.pages[s.front]
            Group {
                if fills {
                    // Between the bars, not under them: a bar minds one scroll
                    // view, and here each page is one. A hairline says where
                    // a page goes on past an edge.
                    VStack(spacing: 0) {
                        GeometryReader { geo in
                            let runsOn = under && s.marks == .none
                            track(s, box: nil, foot: runsOn ? geo.safeAreaInsets.bottom : 0)
                                .ignoresSafeArea(.container, edges: runsOn ? .bottom : [])
                        }
                        marks(s).padding(.bottom, s.marks == .none ? 0 : 4)
                    }
                    // (a point below the bar: touching it, the scroll view went on under it, and a page that is a list was
                    // inset for the bar a second time and ended below the screen — a week began 140 pt down, 2026-12-26)
                    .padding(.top, 1)
                } else {
                    VStack(spacing: 0) {
                        track(s, box: s.height.map { CGFloat($0) }, foot: nil)
                            .frame(height: s.height.map { CGFloat($0) } ?? heights[front.key] ?? 60)
                        marks(s)
                    }
                    .padding(.horizontal, placement == .list ? 0 : -margin)
                }
            }
            .modifier(SidewaysRow())
            .onChange(of: front.key) { _, now in turn(to: now) }
        }
    }

    /// The room at a page's sides: the screen's margin, or a card's.
    private var margin: CGFloat { fills || placement == .list || placement == .card ? 16 : bleed }

    private func track(_ s: PagerState, box: CGFloat?, foot: CGFloat?) -> some View {
        ScrollViewReader { proxy in
            pages(s, box: box, foot: foot)
                .onScrollGeometryChange(for: PagerPlace.Spot.self) { g in
                    PagerPlace.Spot(x: g.contentOffset.x, width: g.containerSize.width, content: g.contentSize.width)
                } action: { _, now in
                    place.spot = now
                    keep(proxy)
                }
                .onScrollPhaseChange { _, phase in
                    place.resting = phase == .idle
                    if phase == .interacting { place.turned = true }
                    if phase == .idle {
                        settle()
                        keep(proxy)
                    }
                }
                // (once the pages it came with, or others, are laid out)
                .onChange(of: s.pages.map(\.key), initial: true) { Task { @MainActor in keep(proxy) } }
        }
    }

    private func pages(_ s: PagerState, box: CGFloat?, foot: CGFloat?) -> some View {
        let gap = s.cards ? CGFloat(Pager.gap) : 0
        return ScrollView(.horizontal, showsIndicators: false) {
            LazyHStack(alignment: .top, spacing: gap) {
                ForEach(Array(s.pages.enumerated()), id: \.element.key) { i, page in
                    PagerPage(page: page, built: Pager.isBuilt(i, front: s.front), side: s.cards ? 0 : margin, box: box, foot: foot) {
                        heights[page.key] = $0
                    }
                    .containerRelativeFrame(.horizontal) { w, _ in s.cards ? max(1, w - CGFloat(Pager.peek)) : w }
                    // (from the top, whatever a taller neighbour wants)
                    .frame(minHeight: 0, maxHeight: .infinity, alignment: .top)
                    .accessibilityHidden(i != s.front)
                    .environment(\.xbinOffstage, i != s.front)
                }
            }
            .scrollTargetLayout()
            .background { SidewaysGuard().frame(width: 0, height: 0).accessibilityHidden(true) }
        }
        .scrollEdgeEffectHidden(true, for: .all) // (each page draws its own edges)
        .contentMargins(.horizontal, s.cards ? margin : 0, for: .scrollContent)
        .scrollTargetBehavior(.viewAligned(limitBehavior: .alwaysByOne))
        .scrollPosition(id: $at, anchor: .center)
    }

    @ViewBuilder private func marks(_ s: PagerState) -> some View {
        if s.pages.count > 1 {
            PagerMarks(count: s.pages.count, front: s.front, marks: s.marks) { by in
                let i = s.front + by
                if s.pages.indices.contains(i) { report(s.pages[i]) }
            }
        }
    }

    /// The tile's page (or the marks'): the scroll view goes there — a page
    /// far off at once, not past all the ones between.
    private func turn(to key: String) {
        place.turned = false
        guard at != key else { return }
        let keys = node.children.map(\.key)
        let far = abs((keys.firstIndex(of: key) ?? 0) - (at.flatMap { keys.firstIndex(of: $0) } ?? 0)) > 1
        if still || far {
            at = key
        } else {
            place.resting = false // (from now, not from the scroll view's first word of it: `keep` would cut it short)
            withAnimation(.snappy) { at = key }
        }
    }

    /// A swipe came to rest.
    private func settle() {
        let s = PagerState(node)
        guard let at, let page = s.pages.first(where: { $0.key == at }), page !== s.pages[s.front] else {
            place.turned = false
            return
        }
        report(page)
    }

    /// Nothing but a finger turns a page away from the tile's: a pager that
    /// came in the place of another view opened on its first page, its
    /// `scrollPosition` naming the second (the calendar's week showed the one
    /// before, and a swipe led to this one, 2026-12-26).
    private func keep(_ proxy: ScrollViewProxy) {
        let s = PagerState(node)
        guard place.resting, !place.turned, !s.pages.isEmpty else { return }
        let shows = Pager.page(at: place.spot.x, width: place.spot.width, content: place.spot.content,
                               count: s.pages.count, gap: s.cards ? Pager.gap : 0)
        guard shows != s.front else { return }
        let key = s.pages[s.front].key
        navTrace("pager \(node.key) shows \(shows.map(String.init) ?? "nothing yet") of \(s.pages.count), the tile's is \(s.front)")
        if at != key { at = key }
        proxy.scrollTo(key, anchor: .center)
    }

    private func report(_ page: XbinNode) { cx?.emit(node, "change", PagerState.change(node, to: page)) }
}

/// Where a pager stands and who put it there. Written as it moves, drawn from
/// by nothing.
@MainActor
private final class PagerPlace {
    struct Spot: Equatable { var x = 0.0, width = 0.0, content = 0.0 }
    var spot = Spot()
    /// Nothing moves it.
    var resting = true
    /// By a finger, and the tile has not said its own page since.
    var turned = false
}

/// One page: its node while it is near the front, else nothing.
private struct PagerPage: View {
    let page: XbinNode
    let built: Bool
    let side: CGFloat
    /// The pager's `height`.
    let box: CGFloat?
    /// In a pager that fills the screen: the room kept at a page's end (the
    /// screen's foot, where the page runs on under it).
    let foot: CGFloat?
    let measured: (CGFloat) -> Void
    /// Whether the page goes on past its top and its bottom edge.
    @State private var past = [false, false]

    var body: some View {
        if !built {
            Color.clear
        } else if let foot {
            if page.type == "list" {
                // a list a page (a day, a week): the screen's own kind of list, edge to edge, its rows swiped
                ListNodeView(node: page, asScreenBody: true)
                    .contentMargins(.bottom, foot, for: .scrollContent)
                    .background { PageMargins().accessibilityHidden(true) }
            } else if PagerState.scrollsItself(page) {
                content.padding(.bottom, foot)
            } else {
                ScrollView {
                    page(bleed: side).padding(.top, 8).padding(.bottom, 16).padding(.horizontal, side)
                }
                .contentMargins(.bottom, foot)
                .onScrollGeometryChange(for: [Bool].self) { g in
                    [g.contentOffset.y > 1, foot == 0 && g.contentOffset.y + g.containerSize.height < g.contentSize.height - 1]
                } action: { _, now in past = now }
                .overlay(alignment: .top) { edge(past[0]) }
                .overlay(alignment: .bottom) { edge(past[1]) }
            }
        } else if box != nil {
            if PagerState.fillsBox(page) || PagerState.scrollsItself(page) {
                page(bleed: side).padding(.horizontal, side).frame(maxHeight: .infinity)
            } else {
                ScrollView { page(bleed: side).padding(.horizontal, side) }.scrollBounceBehavior(.basedOnSize)
            }
        } else {
            page(bleed: side).padding(.horizontal, side)
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { measured($0) }
        }
    }

    private func edge(_ on: Bool) -> some View {
        Rectangle().fill(XbinColor.border).frame(height: 0.5).opacity(on ? 1 : 0).accessibilityHidden(true)
    }

    private var content: some View { page(bleed: 0) }

    /// `bleed`: how far what runs to the edges (a patch, a line that scrolls sideways) may go past the page's sides.
    private func page(bleed: CGFloat) -> some View {
        NodeView(node: page)
            .frame(maxWidth: .infinity, alignment: .leading)
            .environment(\.xbinPlacement, .free)
            .environment(\.xbinBleed, bleed)
    }
}

/// The margins of the lists that are a pager's pages: the screen's own, as a
/// list that is all of a screen has them. UIKit hands them down to what lies
/// at the edge, and in a row of pages that is the first one's left side: the
/// rows of every other stood 8 pt from the screen's edge (2026-12-26).
private struct PageMargins: UIViewRepresentable {
    func makeUIView(context: Context) -> Finder { Finder() }
    func updateUIView(_ view: Finder, context: Context) {}

    final class Finder: UIView {
        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
        }

        @available(*, unavailable) required init?(coder: NSCoder) { fatalError("not from a nib") }

        /// (laid out with the list it lies behind, and once more when that is surely there)
        override func layoutSubviews() {
            super.layoutSubviews()
            hand()
        }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            DispatchQueue.main.async { [weak self] in self?.hand() }
        }

        private func hand() {
            guard window != nil, let screen = TabScrolls.Probe.screen(over: self)?.view else { return }
            var v = superview
            while let x = v, !(x is UIScrollView) { v = x.superview }
            guard let pager = v else { return }
            let side = max(16, screen.layoutMargins.left - screen.safeAreaInsets.left)
            for list in Self.lists(in: pager) where Self.sides(of: list) != [side, side] {
                list.preservesSuperviewLayoutMargins = false
                list.layoutMargins = UIEdgeInsets(top: 8, left: side, bottom: 8, right: side)
            }
        }

        /// (the safe area is added to what is set)
        private static func sides(of list: UIScrollView) -> [CGFloat] {
            [list.layoutMargins.left - list.safeAreaInsets.left, list.layoutMargins.right - list.safeAreaInsets.right]
        }

        /// The lists of the pages, not what scrolls in them.
        private static func lists(in view: UIView) -> [UIScrollView] {
            view.subviews.flatMap { sub -> [UIScrollView] in (sub as? UIScrollView).map { [$0] } ?? lists(in: sub) }
        }
    }
}

/// Where one is: a small plate for each page, the one in front longer and in
/// the accent; past ten "3 of 40"; or nothing to see. A tap at either half
/// turns that way. Always there for VoiceOver, which reads "Page, 2 of 5"
/// and turns the pages with a swipe up or down.
private struct PagerMarks: View {
    let count: Int
    let front: Int
    let marks: PagerState.Marks
    let turn: (Int) -> Void
    @State private var width: CGFloat = 0

    var body: some View {
        Group {
            switch marks {
            case .dots:
                HStack(spacing: 6) {
                    ForEach(0..<count, id: \.self) { i in
                        RoundedRectangle.xbinPlate
                            .fill(i == front ? XbinColor.accent : XbinColor.muted.opacity(0.45))
                            .frame(width: i == front ? 18 : 6, height: 6)
                    }
                }
                .animation(.snappy, value: front)
            case .count:
                Text(verbatim: Pager.words(front, of: count)).font(.footnote).monospacedDigit().foregroundStyle(XbinColor.muted)
            case .none:
                Color.clear
            }
        }
        .frame(maxWidth: .infinity)
        .frame(minHeight: marks == .none ? 1 : 28)
        .frame(maxHeight: marks == .none ? 1 : nil)
        .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { width = $0 }
        .contentShape(Rectangle().inset(by: marks == .none ? 0 : -8)) // 44 pt to a finger
        .gesture(SpatialTapGesture().onEnded { if marks != .none { turn($0.location.x < width / 2 ? -1 : 1) } })
        .accessibilityElement(children: .ignore)
        .accessibilityLabel("Page")
        .accessibilityValue(Pager.words(front, of: count))
        .accessibilityAdjustableAction { direction in
            switch direction {
            case .increment: turn(1)
            case .decrement: turn(-1)
            @unknown default: break
            }
        }
        .accessibilityIdentifier("pager-marks")
    }
}
#endif
