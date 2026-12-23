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
/// idle before each step and a repeating animation never does
/// (-XbinLiveMarks keeps it moving there, for the test that looks at it).
///
/// Core Animation moves it, not SwiftUI (D402): a `withAnimation(…
/// repeatForever …)` from `onAppear` also takes along whatever else is laid
/// out in that update — in a navigation bar the icon, the name and the mark
/// slid back and forth for as long as the line ran.
public struct LiveLine: View {
    let color: Color
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    public init(color: Color) { self.color = color }

    /// The marks are drawn still (the UI tests).
    public static var held: Bool {
        #if DEBUG
        return UserDefaults.standard.bool(forKey: "XbinUITesting") && !UserDefaults.standard.bool(forKey: "XbinLiveMarks")
        #else
        return false
        #endif
    }

    public var body: some View {
        Group {
            if reduceMotion || Self.held {
                Rectangle().fill(color.opacity(0.6))
            } else {
                TravellingLine(color: UIColor(color))
            }
        }
        .frame(height: 2)
        .allowsHitTesting(false)
        .accessibilityHidden(true)
    }
}

private struct TravellingLine: UIViewRepresentable {
    let color: UIColor

    func makeUIView(context: Context) -> TravellingLineView { TravellingLineView() }

    func updateUIView(_ v: TravellingLineView, context: Context) { v.color = color }
}

/// A layer that crosses the view for good. Its phase is the clock's, so every
/// line moves together and one laid out again goes on where it was.
final class TravellingLineView: UIView {
    static let period: CFTimeInterval = 2.2
    private let segment = CALayer()
    private var ranFor: CGFloat = 0

    var color: UIColor = .clear { didSet { paint() } }

    override init(frame: CGRect) {
        super.init(frame: frame)
        clipsToBounds = true
        isUserInteractionEnabled = false
        layer.addSublayer(segment)
        registerForTraitChanges([UITraitUserInterfaceStyle.self]) { (v: TravellingLineView, _: UITraitCollection) in v.paint() }
    }

    @available(*, unavailable) required init?(coder: NSCoder) { fatalError("not from a nib") }

    private func paint() {
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        segment.backgroundColor = color.resolvedColor(with: traitCollection).cgColor
        CATransaction.commit()
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        run()
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        run()
    }

    private func run() {
        let w = bounds.width
        guard window != nil, w > 0 else {
            segment.removeAllAnimations()
            ranFor = 0
            return
        }
        guard w != ranFor else { return }
        ranFor = w
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        segment.bounds = CGRect(x: 0, y: 0, width: w * 0.3, height: bounds.height)
        segment.position = CGPoint(x: -w * 0.15, y: bounds.midY)
        CATransaction.commit()
        let a = CABasicAnimation(keyPath: "position.x")
        a.fromValue = -w * 0.15
        a.toValue = w * 1.15
        a.duration = Self.period
        a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        a.repeatCount = .infinity
        a.isRemovedOnCompletion = false // (it goes on after the background)
        a.beginTime = (segment.convertTime(CACurrentMediaTime(), from: nil) / Self.period).rounded(.down) * Self.period
        segment.add(a, forKey: "travel")
    }
}
#endif
