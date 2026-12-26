#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinRendererModel

/// The large title over a screen that is at its top and that no finger has
/// scrolled. The bar over a tile is small while the tile loads. A list that
/// comes under it then has the title over it or not, as its first rows happen
/// to be laid out before the bar grows or after, and a bar that stayed small
/// over a list at its top stays so until a finger pulls the list down: Counter,
/// Inbox and GitHub opened without their names, the messaging bridge without
/// "Connected" (2026-12-26). So wherever that is what stands, the title is
/// brought out — a few times at most, and never again once the person scrolls:
/// from then on the bar is theirs.
struct LargeTitleOut: ViewModifier {
    @State private var title = LargeTitle()

    /// What the list says as it is laid out: whether it is at its top, and the room the bar takes over it.
    private struct Rest: Equatable { var atTop: Bool, bar: CGFloat }

    func body(content: Content) -> some View {
        content
            .onScrollGeometryChange(for: Rest.self) { g in
                Rest(atTop: g.contentOffset.y <= -g.contentInsets.top + 1, bar: g.contentInsets.top)
            } action: { _, now in if now.atTop { title.look() } }
            .onScrollPhaseChange { _, phase in if phase == .interacting { title.scrolled = true } }
            .background { Anchor(title: title).frame(width: 0, height: 0).accessibilityHidden(true) }
    }

    /// Where the screen's controller and its bar are found from.
    private struct Anchor: UIViewRepresentable {
        let title: LargeTitle

        func makeUIView(context: Context) -> Mark { Mark(title) }
        func updateUIView(_ v: Mark, context: Context) {}

        final class Mark: UIView {
            private let title: LargeTitle

            init(_ title: LargeTitle) {
                self.title = title
                super.init(frame: .zero)
                isUserInteractionEnabled = false
                isHidden = true
                title.view = self
            }

            @available(*, unavailable) required init?(coder: NSCoder) { fatalError("not from a nib") }

            override func didMoveToWindow() {
                super.didMoveToWindow()
                if window != nil { title.look() }
            }
        }
    }
}

@MainActor
private final class LargeTitle {
    weak var view: UIView?
    /// A finger scrolled the screen.
    var scrolled = false
    private var asked = false
    private var left = 3

    /// (after the layout that asks for it)
    func look() {
        guard !asked, !scrolled, left > 0 else { return }
        asked = true
        DispatchQueue.main.async { [weak self] in
            self?.asked = false
            self?.bringOut()
        }
    }

    private func bringOut() {
        guard !scrolled, left > 0, let view, view.window != nil,
              let screen = TabScrolls.Probe.screen(over: view), let nav = screen.navigationController, nav.topViewController === screen else { return }
        if let moving = nav.transitionCoordinator { // (it slides in: the bar is the system's until it is there)
            moving.animate(alongsideTransition: nil) { [weak self] _ in self?.look() }
            return
        }
        guard small(nav), view.traitCollection.verticalSizeClass != .compact, // (on its side a phone has no large titles)
              screen.navigationItem.searchController?.isActive != true,
              let list = TabScrolls.Probe.scroller(in: screen.view), !TabScrolls.Probe.inHand(list), list.contentOffset.y <= -list.adjustedContentInset.top + 1 else { return }
        left -= 1
        TabScrolls.Probe.pullOut(list, nav)
        if small(nav), screen.contentScrollView(for: .top) !== list { // (it goes by a list that is gone)
            screen.setContentScrollView(list, for: .top)
            TabScrolls.Probe.pullOut(list, nav)
        }
        navTrace("large title brought out: bar \(nav.navigationBar.frame.height), \(left) left")
    }

    /// A bar with its large title is about 100 pt tall, one without 54 —
    /// and a search field in it stands under either (a list beside a
    /// conversation on an iPad has its own there).
    private func small(_ nav: UINavigationController) -> Bool {
        let search = nav.topViewController?.navigationItem.searchController?.searchBar
        let field = search.map { $0.isDescendant(of: nav.navigationBar) ? $0.frame.height : 0 } ?? 0
        return nav.navigationBar.frame.height - field < 80
    }
}
#endif
