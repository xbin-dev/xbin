#if canImport(UIKit)
import SwiftUI
import UIKit

/// The left-edge swipe for a screen the renderer stacks itself — a split
/// column's `nav` (``ColumnNav``), which is no `UINavigationController`: the
/// system's own edge swipe over a `NavigationSplitView` reveals its sidebar
/// (the agent template's list), and the app's panel swipe would close the
/// whole panel. This one pops the column's top screen instead, and tells the
/// app's pan (``XbinInnerBack/canPop(in:at:)``) to leave the swipe alone.
public enum XbinInnerBack {
    /// Whether a column screen that can pop is under `point` (window coordinates).
    @MainActor public static func canPop(in window: UIWindow, at point: CGPoint) -> Bool {
        Registry.shared.views.allObjects.contains { v in
            v.window === window && v.armed && v.convert(v.bounds, to: window).contains(point)
        }
    }

    @MainActor final class Registry {
        static let shared = Registry()
        let views = NSHashTable<EdgeView>.weakObjects()
    }

    /// Whether `g` is a sidebar-style edge pan of a split view controller's — one the pop swipe goes before.
    public static func isSplitEdge(_ g: UIGestureRecognizer) -> Bool {
        guard g is UIScreenEdgePanGestureRecognizer else { return false }
        var r: UIResponder? = g.view
        while let cur = r {
            if cur is UISplitViewController { return true }
            r = cur.next
        }
        return false
    }

    final class EdgeView: UIView, UIGestureRecognizerDelegate {
        var pop: () -> Void = {}
        var armed = false
        private let pan = UIScreenEdgePanGestureRecognizer(target: nil, action: nil)

        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
            pan.edges = .left
            pan.delegate = self
            pan.addTarget(self, action: #selector(panned(_:)))
            MainActor.assumeIsolated { Registry.shared.views.add(self) }
        }

        required init?(coder: NSCoder) { fatalError("init(coder:) has not been implemented") }

        override func didMoveToWindow() {
            super.didMoveToWindow()
            pan.view?.removeGestureRecognizer(pan)
            window?.addGestureRecognizer(pan)
        }

        @objc private func panned(_ r: UIScreenEdgePanGestureRecognizer) {
            guard r.state == .ended, let window else { return }
            if r.translation(in: window).x > 60 || r.velocity(in: window).x > 500 { pop() }
        }

        func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard armed, let window else { return false }
            return convert(bounds, to: window).contains(g.location(in: window))
        }

        /// The split's sidebar swipe waits for this one to fail.
        func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool {
            XbinInnerBack.isSplitEdge(other)
        }
    }

    struct Modifier: ViewModifier {
        let armed: Bool
        let pop: () -> Void
        func body(content: Content) -> some View {
            content.background(Representable(armed: armed, pop: pop).accessibilityHidden(true))
        }
    }

    struct Representable: UIViewRepresentable {
        let armed: Bool
        let pop: () -> Void
        func makeUIView(context: Context) -> EdgeView { EdgeView() }
        func updateUIView(_ v: EdgeView, context: Context) { v.armed = armed; v.pop = pop }
    }
}

extension View {
    /// The left-edge swipe pops this column screen (``XbinInnerBack``) while `armed`.
    func innerEdgeBack(armed: Bool, pop: @escaping () -> Void) -> some View {
        modifier(XbinInnerBack.Modifier(armed: armed, pop: pop))
    }
}
#endif
