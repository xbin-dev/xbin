#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

// The workspace's live marks (D313; in the app D324): one look for "work is
// going on for this" and one for "this waits for you", the same wherever the
// app shows such a thing — a native tile's `card` or `toolcard` with `live`,
// the app's own request and tile-agent cards, the request docked above the
// composer. The web's are theme.css's `.bx-working` (`.agent`) and
// `.bx-needs-you`; these draw the same: a 2-point line that keeps moving
// along the top edge, or a 2-point warning rule down the leading edge on the
// warning's tint. A mark goes beside the words that name the state, never
// instead of them — it is hidden from VoiceOver, which reads the words.

/// A live mark: `work` — work goes on for it (the accent); `agent` — a coding
/// agent works on it (the agents' colour, as the tile's agent strip);
/// `needs` — it waits for the person.
public enum LiveMark: String, Sendable {
    case work, agent, needs
}

public extension View {
    /// Wears `mark` (nil: none). `work` and `agent` lay a 2-point line along
    /// the view's top edge that keeps moving (still, at 60 %, under Reduce
    /// Motion); `needs` lays a 2-point warning rule down its leading edge and
    /// the warning's tint behind it. A view that paints its own fill reads
    /// ``EnvironmentValues/xbinLiveMark`` and takes the tint as that fill
    /// (the renderer's cards do), so the tint shows on a card too.
    func liveMark(_ mark: LiveMark?) -> some View {
        modifier(LiveMarkModifier(mark: mark))
    }
}

private struct LiveMarkKey: EnvironmentKey {
    static let defaultValue: LiveMark? = nil
}

extension EnvironmentValues {
    /// The live mark the view inside ``View/liveMark(_:)`` wears: one that
    /// paints its own fill paints the warning's tint for `needs`.
    public var xbinLiveMark: LiveMark? {
        get { self[LiveMarkKey.self] }
        set { self[LiveMarkKey.self] = newValue }
    }
}

extension LiveMark {
    /// A `live` prop's value (``XbinLive``) as a mark.
    init?(prop: String?) {
        guard let prop, let m = LiveMark(rawValue: prop) else { return nil }
        self = m
    }

    /// The fill a card wearing this mark paints: the warning's tint while it
    /// waits for the person, else `fill`.
    static func fill(_ mark: LiveMark?, else fill: Color) -> Color {
        mark == .needs ? XbinColor.warnBackground : fill
    }
}

struct LiveMarkModifier: ViewModifier {
    let mark: LiveMark?

    func body(content: Content) -> some View {
        switch mark {
        case .work?, .agent?:
            content
                .environment(\.xbinLiveMark, mark)
                .overlay(alignment: .top) { LiveLine(color: mark == .agent ? XbinColor.partAgent : XbinColor.accent) }
        case .needs?:
            content
                .environment(\.xbinLiveMark, mark)
                .background(XbinColor.warnBackground)
                .overlay(alignment: .leading) {
                    Rectangle().fill(XbinColor.warn).frame(width: 2).accessibilityHidden(true)
                }
        case nil:
            content
        }
    }
}

/// The line along a view's top edge: a segment a third of the width that
/// travels across it and starts again (the web's 2.2 s ease-in-out), clipped
/// to the view. Still and whole at 60 % under Reduce Motion — and under the
/// UI tests (Debug's -XbinUITesting), where XCUITest waits for the app to
/// idle before each step and a repeating animation never does.
struct LiveLine: View {
    let color: Color
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @State private var going = false

    static var held: Bool {
        #if DEBUG
        return UserDefaults.standard.bool(forKey: "XbinUITesting")
        #else
        return false
        #endif
    }

    var body: some View {
        GeometryReader { g in
            if reduceMotion || Self.held {
                Rectangle().fill(color.opacity(0.6)).frame(width: g.size.width, height: 2)
            } else {
                Rectangle().fill(color)
                    .frame(width: g.size.width * 0.3, height: 2)
                    .offset(x: going ? g.size.width : -g.size.width * 0.3)
                    .onAppear {
                        withAnimation(.easeInOut(duration: 2.2).repeatForever(autoreverses: false)) { going = true }
                    }
            }
        }
        .frame(height: 2)
        .clipped()
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}
#endif
