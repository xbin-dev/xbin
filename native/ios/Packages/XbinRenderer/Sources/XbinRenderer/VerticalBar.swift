#if canImport(UIKit)
import SwiftUI
import UIKit

// The iPhone Duo's vertical bar (D200). Open, the Duo's inner screen is
// wide and short; iOS 27.1 can draw the navigation bar's items in a bar
// down the screen's side (the system picks the edge, `verticalBarEdge`)
// instead of across its top, which frees the height for content.
//
// SDK, as the iOS 27.1 SDK (Xcode 27.1, 27A9269) declares it:
//   SwiftUI  ToolbarContent.axisBehavior(_: ToolbarItemAxisBehavior)
//            (.automatic · .horizontalOnly · .verticalPreferred)
//   UIKit    UITraitCollection.verticalBarEdge (.unspecified where the
//            system never places a vertical bar: other hardware, or a size
//            class or orientation without one) and
//            systemTraitsAffectingVerticalBarEdge
//
// Which builds have it: every build against the iOS 27.1 SDK or a later one,
// and no other — with no setting, flag or script involved. The gate is
//     #if canImport(SwiftUI, _version: 8.0.85)
// SwiftUI's module version (the -user-module-version its swiftinterface
// carries) is 8.0.84.x in the iOS 27.0 SDK (Xcode 27.0, 27A266a) and
// 8.0.85.x from the 27.1 SDK on (Xcode 27.1, 27A9269); the compiler reads it
// from the SDK the build uses, so the app, these packages, every script's
// xcodebuild and a Build in Xcode's own window agree (D275). An older SDK
// compiles none of it and keeps today's bars exactly. Each gated place in the
// app repeats that line (grep for it); `#available(iOS 27.1, *)` inside keeps
// the app running on iOS 27.0. The scripts confirm a build has it by the
// symbol `axisBehavior` in the binary (ci-lib.sh ci_duo_linked).

extension ToolbarContent {
    /// Items the person reaches all the time (the workspace switcher, Back,
    /// the tile's ⋯ and its toolbar): on a Duo they prefer the vertical bar
    /// at the screen's side; wherever there is no vertical bar they stay at
    /// the top as before.
    ///
    /// `hold`: how long the item stays in view when the bar runs out of
    /// room — the system folds what holds least into its overflow ⋯ first.
    /// A closed Duo's vertical bar has three places with the software
    /// keyboard up over a terminal, two over a composer (2026-11-30: it
    /// folded the workspace agent's button away with the panel's ⋯); the
    /// way back holds `.high`, the agent's button — always in view, D233 —
    /// `.highest`. `ToolbarItemVisibilityPriority` is in the iOS 27.0 SDK.
    @MainActor @ToolbarContentBuilder
    public func preferVerticalBar(hold: XbinBarHold = .normal) -> some ToolbarContent {
        if #available(iOS 27.0, *) {
            switch hold {
            case .normal: preferVerticalBarAxis()
            case .high: visibilityPriority(.high).preferVerticalBarAxis()
            case .highest: visibilityPriority(BarHoldPriority.highest).preferVerticalBarAxis()
            }
        } else {
            preferVerticalBarAxis()
        }
    }

    @ToolbarContentBuilder
    fileprivate func preferVerticalBarAxis() -> some ToolbarContent {
        #if canImport(SwiftUI, _version: 8.0.85) // the iOS 27.1 SDK or later (above)
        if #available(iOS 27.1, *) {
            axisBehavior(.verticalPreferred)
        } else {
            self
        }
        #else
        self
        #endif
    }
}

/// The agent's button's priority, made once. Made in each body, it is a new
/// priority every time, and in an app built with the iOS 27.2 SDK a tap on
/// Allow in a Needs you row did nothing — the row stayed (on an iPhone, not
/// only a Duo; XbinWorkspaceAgentRowsTests.test01 failed 3 of 3, and passed
/// with the priority made once or not set; an iOS 27.0 SDK build passed,
/// 2026-11-30).
@available(iOS 27.0, *)
@MainActor private enum BarHoldPriority {
    static let highest = ToolbarItemVisibilityPriority(higherThan: .high)
}

/// How long a bar item stays in view when its bar runs out of room
/// (``ToolbarContent/preferVerticalBar(hold:)``).
public enum XbinBarHold: Sendable {
    /// as the system decides
    case normal
    /// after the normal ones have gone into the ⋯ (the way back)
    case high
    /// the last to go (the workspace agent's button)
    case highest
}

extension View {
    /// Keeps `present` saying whether the system draws its vertical bar
    /// where this view is (an iPhone Duo — closed too: its outer screen has
    /// the bar at its side). Always false built with an SDK older than 27.1.
    public func trackVerticalBar(_ present: Binding<Bool>) -> some View {
        background {
            #if canImport(SwiftUI, _version: 8.0.85) // the iOS 27.1 SDK or later (above)
            if #available(iOS 27.1, *) {
                VerticalBarProbe(present: present).frame(width: 0, height: 0).accessibilityHidden(true)
            }
            #endif
        }
    }
}

#if canImport(SwiftUI, _version: 8.0.85) // the iOS 27.1 SDK or later (above)
/// Whether the system places a vertical bar where this view is (an iPhone
/// Duo, open or closed): reported on appearance and whenever the traits that
/// decide it change. The two-pane `split` arranges itself for the hinge only
/// there.
@available(iOS 27.1, *)
struct VerticalBarProbe: UIViewRepresentable {
    @Binding var present: Bool

    func makeUIView(context: Context) -> ProbeView {
        let v = ProbeView()
        v.isUserInteractionEnabled = false
        v.report = { p in if present != p { present = p } }
        return v
    }

    func updateUIView(_ v: ProbeView, context: Context) {
        v.report = { p in if present != p { present = p } }
    }

    final class ProbeView: UIView {
        var report: ((Bool) -> Void)?
        private var registered = false

        override func didMoveToWindow() {
            super.didMoveToWindow()
            if !registered, window != nil {
                registered = true
                registerForTraitChanges(UITraitCollection.systemTraitsAffectingVerticalBarEdge) { (v: ProbeView, _: UITraitCollection) in
                    v.send()
                }
            }
            send()
        }

        private func send() {
            let present = traitCollection.verticalBarEdge != .unspecified
            // Never during SwiftUI's update of the view that owns the state.
            DispatchQueue.main.async { [weak self] in self?.report?(present) }
        }
    }
}
#endif
#endif
