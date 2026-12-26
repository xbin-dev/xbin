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
    var upright = false

    func makeUIView(context: Context) -> TravellingLineView {
        let v = TravellingLineView()
        v.upright = upright
        return v
    }

    func updateUIView(_ v: TravellingLineView, context: Context) { v.color = color }
}

/// The live mark where there is no frame to put it on — before a row (`row`
/// `live`), a line of work (`steps`, a toolcard's `line`; D425): the card's
/// line and rule stood upright in the margin before the words. `work` and
/// `agent` keep something moving along it, `needs` is the warning rule,
/// still. VoiceOver reads it: a row may say the state further on.
struct MarginMark: View {
    let mark: LiveMark
    /// It stands beside words that say it (a line of work): not read out.
    var silent = false
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ScaledMetric(relativeTo: .body) private var height: CGFloat = 16

    static let width: CGFloat = 3

    private var color: Color {
        switch mark {
        case .work: return XbinColor.accent
        case .agent: return XbinColor.partAgent
        case .needs: return XbinColor.warn
        }
    }

    var body: some View {
        Group {
            if mark == .needs {
                Rectangle().fill(color)
            } else if reduceMotion || LiveLine.held {
                Rectangle().fill(color.opacity(0.6))
            } else {
                TravellingLine(color: UIColor(color), upright: true).background(color.opacity(0.28))
            }
        }
        .frame(width: Self.width, height: height)
        .allowsHitTesting(false)
        .accessibilityElement()
        .accessibilityLabel(Text(verbatim: StepsRules.spoken(live: mark.rawValue) ?? ""))
        .accessibilityHidden(silent)
        .accessibilitySortPriority(1)
    }
}

/// A layer that crosses the view for good. Its phase is the clock's, so every
/// line moves together and one laid out again goes on where it was.
final class TravellingLineView: UIView {
    static let period: CFTimeInterval = 2.2
    private let segment = CALayer()
    private var ranFor: CGFloat = 0
    /// Down the view instead of across it (``MarginMark``); set before it is laid out.
    var upright = false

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
        let w = upright ? bounds.height : bounds.width
        guard window != nil, w > 0 else {
            segment.removeAllAnimations()
            ranFor = 0
            return
        }
        guard w != ranFor else { return }
        ranFor = w
        CATransaction.begin()
        CATransaction.setDisableActions(true)
        let part: CGFloat = upright ? 0.45 : 0.3 // (of 16 points a third would be a dot)
        segment.bounds = upright ? CGRect(x: 0, y: 0, width: bounds.width, height: w * part) : CGRect(x: 0, y: 0, width: w * part, height: bounds.height)
        segment.position = upright ? CGPoint(x: bounds.midX, y: -w * part / 2) : CGPoint(x: -w * part / 2, y: bounds.midY)
        CATransaction.commit()
        let a = CABasicAnimation(keyPath: upright ? "position.y" : "position.x")
        a.fromValue = -w * part / 2
        a.toValue = w * (1 + part / 2)
        a.duration = Self.period
        a.timingFunction = CAMediaTimingFunction(name: .easeInEaseOut)
        a.repeatCount = .infinity
        a.isRemovedOnCompletion = false // (it goes on after the background)
        a.beginTime = (segment.convertTime(CACurrentMediaTime(), from: nil) / Self.period).rounded(.down) * Self.period
        segment.add(a, forKey: "travel")
    }
}
#endif
