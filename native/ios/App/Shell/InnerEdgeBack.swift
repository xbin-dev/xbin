#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinRenderer

/// The left-edge swipe for a screen the renderer stacks itself — a split
/// column's `nav` (``ColumnNav``), which is no `UINavigationController`: the
/// system's own edge swipe over a `NavigationSplitView` reveals its sidebar
/// (the agent template's list), and the app's panel swipe would close the
/// whole panel. This one pops the column's top screen instead, and tells the
/// app's pan (``XbinInnerBack/canPop(in:at:)``) to leave the swipe alone.
enum XbinInnerBack {
    /// Whether a column screen that can pop is under `point` (window coordinates).
    @MainActor static func canPop(in window: UIWindow, at point: CGPoint) -> Bool {
        Registry.shared.views.contains { v in
            v.window === window && v.armed && v.bounds.contains(v.convert(point, from: window))
        }
    }

    @MainActor final class Registry {
        static let shared = Registry()
        private var boxes: [Weak] = []
        struct Weak { weak var view: EdgeView? }
        var views: [EdgeView] { boxes.compactMap(\.view) }
        func add(_ v: EdgeView) { boxes = boxes.filter { $0.view != nil } + [Weak(view: v)] }
    }

    /// Whether `g` is a sidebar-style edge pan of a split view controller's — one the pop swipe goes before.
    @MainActor static func isSplitEdge(_ g: UIGestureRecognizer) -> Bool {
        guard g is UIScreenEdgePanGestureRecognizer else { return false }
        var r: UIResponder? = g.view
        while let cur = r {
            if cur is UIViewController, String(describing: type(of: cur)).contains("SplitViewController") { return true }
            r = cur.next
        }
        return false
    }

    final class EdgeView: UIView {
        var pop: @MainActor () -> Void = {}
        var armed = false
        private let pan = UIScreenEdgePanGestureRecognizer(target: nil, action: nil)
        // (UIView has a gestureRecognizerShouldBegin of its own: the recognizer's delegate is a separate object.)
        private lazy var rules = Rules(self)

        override init(frame: CGRect) {
            super.init(frame: frame)
            isUserInteractionEnabled = false
            pan.edges = .left
            pan.delegate = rules
            pan.addTarget(self, action: #selector(panned(_:)))
            Registry.shared.add(self)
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

        fileprivate func shouldBegin(_ g: UIGestureRecognizer) -> Bool {
            guard armed, let window else { return false }
            return bounds.contains(convert(g.location(in: window), from: window))
        }

        final class Rules: NSObject, UIGestureRecognizerDelegate {
            weak var view: EdgeView?
            init(_ view: EdgeView) { self.view = view }

            func gestureRecognizerShouldBegin(_ g: UIGestureRecognizer) -> Bool { view?.shouldBegin(g) ?? false }

            /// The split's sidebar swipe waits for this one to fail.
            func gestureRecognizer(_ g: UIGestureRecognizer, shouldBeRequiredToFailBy other: UIGestureRecognizer) -> Bool {
                XbinInnerBack.isSplitEdge(other)
            }
        }
    }

    struct Representable: UIViewRepresentable {
        let armed: Bool
        let pop: @MainActor () -> Void
        func makeUIView(context: Context) -> EdgeView { EdgeView() }
        func updateUIView(_ v: EdgeView, context: Context) { v.armed = armed; v.pop = pop }
    }
}

extension XbinInnerBack {
    /// What the renderer's column nav lays behind a screen (`xbinEdgeBack`).
    static var installer: XbinEdgeBack {
        XbinEdgeBack { armed, pop in AnyView(Representable(armed: armed, pop: pop).accessibilityHidden(true)) }
    }
}
#endif
