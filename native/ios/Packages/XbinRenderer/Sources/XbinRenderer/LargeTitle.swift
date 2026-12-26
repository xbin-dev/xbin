#if canImport(UIKit)
import SwiftUI
import UIKit

/// The large title of a screen that is first seen by going back to it: a tile
/// opened at a place inside it (a link, a notification, New chat from a card)
/// has its list under that place, never shown. The bar over it is small while
/// it comes, and stays so over a list that is at its top until a finger pulls
/// it down: the list then has no name. Once, as the screen is first shown, its
/// title is brought out; after that the bar remembers by itself.
struct LargeTitleOut: UIViewRepresentable {
    func makeUIView(context: Context) -> Probe { Probe() }
    func updateUIView(_ v: Probe, context: Context) {}

    final class Probe: UIView {
        private var done = false
        private var tries = 0

        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
            isHidden = true
        }

        @available(*, unavailable) required init?(coder: NSCoder) { fatalError("not from a nib") }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            guard window != nil, !done else { return }
            tries = 0
            DispatchQueue.main.async { [weak self] in self?.attempt() }
        }

        /// (the list is laid out a moment after the screen is; one that slides in is waited for)
        private func attempt() {
            guard !done, window != nil else { return }
            if let screen = TabScrolls.Probe.screen(over: self), let nav = screen.navigationController,
               nav.topViewController === screen, nav.transitionCoordinator == nil, let list = TabScrolls.Probe.scroller(in: screen.view) {
                done = true
                let tucked = nav.navigationBar.frame.height < 80 // (a large title's bar is about 100)
                guard tucked, list.contentOffset.y <= -list.adjustedContentInset.top + 1 else { return }
                TabScrolls.Probe.pullOut(list, nav)
                navTrace("large title out, bar \(nav.navigationBar.frame.height)")
                return
            }
            tries += 1
            guard tries < 40 else { return }
            DispatchQueue.main.asyncAfter(deadline: .now() + 0.05) { [weak self] in self?.attempt() }
        }
    }
}
#endif
