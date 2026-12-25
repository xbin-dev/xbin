#if canImport(UIKit)
import SwiftUI
import UIKit
#if canImport(UIKit.UIGestureRecognizerSubclass)
import UIKit.UIGestureRecognizerSubclass // a recognizer's state, set by itself
#endif
import XbinCore
import XbinRendererModel

// What scrolls sideways (D419): a list's filter chips, a `stack` with
// `scroll`, a `pager` — from edge to edge of the screen where the screen's
// margin is all there is beside them.

/// A line that scrolls sideways where it doesn't fit, its content starting at
/// the margin and running over it (``EnvironmentValues/xbinBleed``) — or over
/// a list row's or a card's own inset.
struct SidewaysScroll<Content: View>: View {
    @ViewBuilder let content: Content
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinBleed) private var bleed

    var body: some View {
        let margin = placement == .list || placement == .card ? 16 : bleed
        ScrollView(.horizontal, showsIndicators: false) { content }
            .contentMargins(.horizontal, margin, for: .scrollContent)
            .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
            // (a list's row is given no inset: SidewaysRow)
            .padding(.horizontal, placement == .list ? 0 : -margin)
    }
}

/// In a list's card: no inset of the row's own at its sides, so the line runs
/// to the card's edges.
struct SidewaysRow: ViewModifier {
    @Environment(\.xbinPlacement) private var placement

    func body(content: Content) -> some View {
        if placement == .list {
            content.listRowInsets(EdgeInsets(top: 6, leading: 0, bottom: 6, trailing: 0))
        } else {
            content
        }
    }
}

/// A line of a list or form screen with no card round it: a list's filters
/// above its rows, a pager, a stack that scrolls sideways.
struct BareLine: View {
    let node: XbinNode
    /// The margin iOS gives a list's cards.
    static let margin: CGFloat = 16

    static func takes(_ n: XbinNode) -> Bool {
        switch n.type {
        case "pager": return true
        case "picker": return n.props.string("style") == "chips"
        case "stack": return n.props.string("axis") == "h" && n.props.bool("scroll")
        default: return false
        }
    }

    var body: some View {
        Section {
            NodeView(node: node)
                .environment(\.xbinPlacement, .free)
                .environment(\.xbinBleed, Self.margin)
                .listRowInsets(EdgeInsets(top: 0, leading: Self.margin, bottom: 0, trailing: Self.margin))
                .listRowBackground(Color.clear)
                .listRowSeparator(.hidden)
        }
        .listSectionMargins(.horizontal, 0)
        .listSectionSpacing(.compact)
    }
}

/// The screen's filters as the first line of the list that is its body.
struct ListLead: View {
    @Environment(\.xbinListLead) private var lead

    var body: some View {
        if let lead { BareLine(node: lead).environment(\.xbinListLead, nil) }
    }
}

/// `stack axis="h" scroll`: its children side by side at their own size; one
/// wider than most of the screen is held to that, so it can be read (and the
/// next one seen).
struct SidewaysStack<Content: View>: View {
    let spacing: CGFloat
    let align: VerticalAlignment
    @ViewBuilder let content: Content
    @State private var most: CGFloat = 320

    var body: some View {
        SidewaysLayout(spacing: spacing, align: align, most: most) { content }
            .background {
                // the width the scroll view shows, read off its container
                Color.clear.containerRelativeFrame(.horizontal) { w, _ in w }
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { w in if w > 0 { most = w * 0.85 } }
                    .accessibilityHidden(true)
            }
    }
}

private struct SidewaysLayout: Layout {
    let spacing: CGFloat
    let align: VerticalAlignment
    let most: CGFloat

    private func size(_ s: LayoutSubview) -> CGSize {
        let own = s.sizeThatFits(.unspecified)
        return own.width <= most ? own : s.sizeThatFits(ProposedViewSize(width: most, height: nil))
    }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let sizes = subviews.map(size)
        return CGSize(width: sizes.reduce(0) { $0 + $1.width } + spacing * CGFloat(max(0, sizes.count - 1)), height: sizes.map(\.height).max() ?? 0)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        var x = bounds.minX
        for s in subviews {
            let own = size(s)
            let free = bounds.height - own.height
            let y = bounds.minY + (align == .top ? 0 : align == .bottom ? free : free / 2)
            s.place(at: CGPoint(x: x, y: y), anchor: .topLeading, proposal: ProposedViewSize(own))
            x += own.width + spacing
        }
    }
}

// MARK: - What scrolls sideways inside a page

/// Keeps a pager's page where it is while a finger moves something inside it
/// that scrolls sideways itself — a wide table, code, a row of cards, a map:
/// the pager's own drag waits for a recognizer that lets go at once anywhere
/// else, and there only when the finger lifts. A view of no size in the
/// pager's content; it finds the pager's scroll view above it.
struct SidewaysGuard: UIViewRepresentable {
    func makeUIView(context: Context) -> Finder { Finder() }
    func updateUIView(_ view: Finder, context: Context) {}

    final class Finder: UIView {
        private weak var guarded: UIScrollView?
        private let gate = Gate(target: nil, action: nil)

        override func didMoveToWindow() {
            super.didMoveToWindow()
            guard window != nil else { return }
            var v = superview
            while let x = v, !(x is UIScrollView) { v = x.superview }
            guard let scroll = v as? UIScrollView, scroll !== guarded else { return }
            gate.view?.removeGestureRecognizer(gate)
            guarded = scroll
            gate.cancelsTouchesInView = false
            gate.delaysTouchesBegan = false
            gate.delaysTouchesEnded = false
            scroll.addGestureRecognizer(gate)
            scroll.panGestureRecognizer.require(toFail: gate)
        }
    }

    /// Stays undecided while a touch that began on something that scrolls
    /// sideways is down, and fails at once anywhere else.
    final class Gate: UIGestureRecognizer {
        override func touchesBegan(_ touches: Set<UITouch>, with event: UIEvent) {
            super.touchesBegan(touches, with: event)
            if !touches.contains(where: { onSideways($0.view) }) { state = .failed }
        }

        override func touchesEnded(_ touches: Set<UITouch>, with event: UIEvent) {
            super.touchesEnded(touches, with: event)
            state = .failed
        }

        override func touchesCancelled(_ touches: Set<UITouch>, with event: UIEvent) {
            super.touchesCancelled(touches, with: event)
            state = .failed
        }

        /// Between the touched view and the pager: a scroll view with more
        /// than fits at its sides, or a view that says it moves sideways (a map).
        private func onSideways(_ touched: UIView?) -> Bool {
            var v = touched
            while let x = v, x !== view {
                if let s = x as? UIScrollView, s.isScrollEnabled, s.contentSize.width > s.bounds.width + 1 { return true }
                let name = NSStringFromClass(Swift.type(of: x))
                if x is XbinSidewaysView || name.hasPrefix("MK") || name.hasPrefix("_MK") { return true }
                v = x.superview
            }
            return false
        }
    }
}

extension UIScrollView {
    /// How far it can still go to either side.
    var sidewaysRoom: SidewaysRoom {
        SidewaysRoom(offset: contentOffset.x, content: contentSize.width, width: bounds.width,
                     before: adjustedContentInset.left, after: adjustedContentInset.right)
    }
}

/// A UIKit view of the app's that is dragged sideways itself (a map): a pager
/// keeps its page under it.
public protocol XbinSidewaysView: UIView {}
#endif
