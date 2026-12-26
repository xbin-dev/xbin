#if canImport(UIKit)
import SwiftUI
import UIKit

// What a fold opens goes down from the line that was tapped, and that line
// stays under the finger, whatever the list thinks its place is. SwiftUI's
// scroll anchors alone don't hold it: a transcript opens at its end, and
// until a finger has scrolled it that is where the next update takes it back
// to, a quarter of a second after the fold (measured, iOS 27.2).

/// Keeps the tapped line where it stands on the screen, until a finger or a
/// jump moves the list.
@MainActor
final class FoldKeeper {
    private weak var scroll: UIScrollView?
    private weak var line: UIView?
    /// Where the line stands, from the top of the list's frame.
    private var place: CGFloat = 0
    private var watch: [NSKeyValueObservation] = []
    private var putting = false

    /// Returns how far down the list is, in its content.
    @discardableResult
    func hold(_ line: UIView?) -> CGFloat? {
        release()
        var v = line?.superview
        while let at = v, !(at is UIScrollView) { v = at.superview }
        guard let line, let s = v as? UIScrollView else { navTrace("fold: no list found"); return nil }
        scroll = s
        self.line = line
        place = top(of: line, in: s) - s.contentOffset.y
        watch = [
            s.observe(\.contentOffset) { [weak self] _, _ in MainActor.assumeIsolated { self?.put() } },
            s.observe(\.contentSize) { [weak self] _, _ in
                // (its rows are laid out in what follows)
                DispatchQueue.main.async { self?.put() }
            },
        ]
        return s.contentOffset.y + s.adjustedContentInset.top
    }

    func release() {
        watch = []
        scroll = nil
        line = nil
    }

    private func top(of line: UIView, in s: UIScrollView) -> CGFloat { line.convert(CGPoint.zero, to: s).y }

    private func put() {
        guard !putting, let s = scroll else { return }
        guard let line, line.window != nil, !s.isDecelerating else { navTrace("fold: let go of"); return release() }
        guard !s.isTracking else { return } // (a finger that moves the list lets go of it: TranscriptView)
        let inset = s.adjustedContentInset
        let end = max(-inset.top, s.contentSize.height + inset.bottom - s.bounds.height)
        // (sideways it never goes)
        let want = CGPoint(x: -inset.left, y: min(max(top(of: line, in: s) - place, -inset.top), end)), at = s.contentOffset
        guard abs(want.y - at.y) > 0.5 || abs(want.x - at.x) > 0.5 else { return }
        navTrace("fold: \(at) back to \(want)")
        putting = true
        s.contentOffset = want
        putting = false
    }
}

/// The view a tapped line is found by.
@MainActor
final class LineProbe {
    fileprivate(set) weak var view: UIView?
}

struct LineProbeView: UIViewRepresentable {
    let probe: LineProbe

    func makeUIView(context: Context) -> UIView {
        let v = UIView()
        v.isUserInteractionEnabled = false
        return v
    }

    func updateUIView(_ v: UIView, context: Context) { probe.view = v }
}
#endif
