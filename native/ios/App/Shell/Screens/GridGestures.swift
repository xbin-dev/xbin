import SwiftUI
import UIKit

/// A press, then a drag — on a mobile screen's card in edit mode (D348): its
/// bar reorders, its corner resizes. UIKit's long press (it reports the
/// finger's moves once recognized), with the scroll view around it held
/// still while it runs: SwiftUI's own gestures there lost the drag to the
/// screen's scroll view (2026-12-16, the first simulator runs). `changed`
/// hears the finger's travel since the press; `ended` the last one, or nil
/// when the touch was cancelled.
struct PressDrag: UIViewRepresentable {
    var minimumDuration: TimeInterval = 0.2
    let changed: (CGSize) -> Void
    let ended: (CGSize?) -> Void

    func makeUIView(context: Context) -> PressDragView { PressDragView(self) }
    func updateUIView(_ uiView: PressDragView, context: Context) { uiView.config = self }

    final class PressDragView: UIView {
        var config: PressDrag
        private var start: CGPoint = .zero
        private weak var scroll: UIScrollView?

        init(_ config: PressDrag) {
            self.config = config
            super.init(frame: .zero)
            backgroundColor = .clear
            let r = UILongPressGestureRecognizer(target: self, action: #selector(pressed(_:)))
            r.minimumPressDuration = config.minimumDuration
            r.allowableMovement = 12
            addGestureRecognizer(r)
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        @objc private func pressed(_ r: UILongPressGestureRecognizer) {
            let p = r.location(in: nil)
            let travel = CGSize(width: p.x - start.x, height: p.y - start.y)
            switch r.state {
            case .began:
                start = p
                scroll = enclosingScroll()
                scroll?.isScrollEnabled = false
                config.changed(.zero)
            case .changed:
                config.changed(travel)
            case .ended:
                scroll?.isScrollEnabled = true
                config.ended(travel)
            case .cancelled, .failed:
                scroll?.isScrollEnabled = true
                config.ended(nil)
            default:
                break
            }
        }

        private func enclosingScroll() -> UIScrollView? {
            var v = superview
            while let cur = v {
                if let s = cur as? UIScrollView { return s }
                v = cur.superview
            }
            return nil
        }
    }
}
