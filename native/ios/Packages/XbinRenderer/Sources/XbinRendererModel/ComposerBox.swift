import Foundation

// `composer style="box"` (rev 5, D426): one box over the transcript's end.
// What stands in it when, and where: the reference is web/xb/render-composer.js.

/// What the box shows of its two rows.
public enum ComposerBox {
    /// One line while nobody writes in it and nothing is written: the
    /// controls share the words' line. The caret in the box, a draft, or
    /// words being heard give the text lines of its own; the box grows as the
    /// keyboard comes, never at the first key.
    public static func oneLine(typing: Bool, draft: String, hearing: Bool) -> Bool {
        !typing && draft.isEmpty && !hearing
    }

    /// What the box's end holds. Stop stands before the last place, which is
    /// the mic's or Send's: neither moves as a draft begins while a turn runs.
    public struct End: Sendable, Equatable {
        public enum Last: Sendable, Equatable {
            case mic
            case send(ready: Bool)
        }

        public var stop: Bool
        /// Nil: a turn runs and nothing is written, so Stop alone.
        public var last: Last?

        public init(stop: Bool, last: Last?) {
            self.stop = stop
            self.last = last
        }
    }

    /// - `canStop`: the tile listens to `stop`; `mic`: the app can hear, and the composer asked.
    public static func end(draft: String, composing: Bool, busy: Bool, canStop: Bool, disabled: Bool, mic: Bool) -> End {
        let stop = busy && canStop
        if mic, !disabled, draft.isEmpty, !composing { return End(stop: stop, last: .mic) }
        let written = !draft.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty || composing
        if stop, !written { return End(stop: true, last: nil) }
        return End(stop: stop, last: .send(ready: written && !disabled))
    }
}

/// Where the parts of the box's one line stand: +, the words, the controls,
/// what the box ends with.
public struct ComposerLine: Sendable, Equatable {
    /// The words' place and the controls'.
    public var textX, textWidth, barX, barWidth: Double

    /// More controls than have room anywhere need this much of the line, or they stand under it.
    public static let leastBar = 88.0
    /// A placeholder may be cut to this much ("Or ask for som…") for the controls to be whole.
    public static let leastWords = 112.0

    /// - `width`: inside the box; `plus`, `end`: how wide those are (0: not there);
    ///   `placeholder`: its words on one line; `bar`: the controls at their own width (0: none), of which `least` must fit
    ///   where they are wider than a row of their own would be.
    /// Nil: they don't fit on one line (large text, many controls), and the
    /// controls have the row under the words. They are never cut on this line
    /// where they would be whole on that one: a model's name went mid-word
    /// for the sake of a long placeholder ("fak", 2026-12-26).
    public init?(width: Double, plus: Double, end: Double, placeholder: Double, bar: Double, least: Double = leastBar, gap: Double = 8) {
        let from = plus > 0 ? plus : gap
        let room = width - from - end
        textX = from
        guard bar > 0 else {
            (textWidth, barX, barWidth) = (max(0, room - gap), width - end, 0)
            return
        }
        let left = room - placeholder - gap
        if bar <= room {
            guard room - gap - min(placeholder, Self.leastWords * least / Self.leastBar) >= bar else { return nil }
            barWidth = bar
        } else {
            guard left >= least else { return nil }
            barWidth = left
        }
        barX = width - end - barWidth
        textWidth = barX - from - gap
    }
}

/// How tall a `dock` may be (D425): half of the screen, and no more than what
/// the keyboard and the composer leave, with a little of the transcript.
public enum DockRoom {
    /// Two lines of what is under it stay in sight.
    public static let transcript = 56.0
    /// Less than this shows nothing one could decide by.
    public static let least = 112.0
    /// A line that says what waits.
    public static let line = 44.0

    public enum Fit: Sendable, Equatable {
        case open(Double)
        /// It folds to a line.
        case line
        /// Not even that: it comes back with the keyboard gone.
        case away
    }

    /// - `full`: the whole screen, bars and keyboard included; `free`: between its bar and the keyboard (or its foot);
    ///   `composer`: how tall that is, the gap to it included.
    /// It gives way only while the keyboard is up (a phone on its side).
    public static func fit(full: Double, free: Double, composer: Double) -> Fit {
        let left = free - composer - transcript
        if left >= least { return .open(min(full / 2, left)) }
        guard free < full / 2 else { return .open(least) }
        return free - composer >= line ? .line : .away
    }
}

/// What a `dock` says of itself: read out as it comes, and the one line it
/// folds to where there is no room for more.
@MainActor
public struct DockWords {
    /// The first thing in it that has words, as a line.
    public let line: String
    public let spoken: String
    /// Changes when something else is asked.
    public let asks: String

    public init(_ dock: XbinNode) {
        let all = dock.children
        let named = all.compactMap { n in n.props.nonEmpty("title") ?? n.props.nonEmpty("text") }
        let ask = all.last(where: Self.waits)?.props.nonEmpty("title")
        line = ask ?? named.first ?? "Waits for you"
        spoken = dock.props.string("tone") == "warn" && ask != nil ? "Waits for you: \(line)" : line
        asks = ([dock.key] + all.map { "\($0.key) \($0.props.nonEmpty("title") ?? "")" }).joined(separator: "\n")
    }

    /// The child whose answers stay at the dock's foot: an approval or a
    /// question that isn't settled, and is the last thing in it. Were anything
    /// under it, its answers would stand below what they don't answer.
    public static func answered(_ dock: XbinNode) -> XbinNode? {
        guard let n = dock.children.last, waits(n) else { return nil }
        return n
    }

    static func waits(_ n: XbinNode) -> Bool {
        guard n.type == "approval" || n.type == "question" else { return false }
        switch n.props.raw["settled"] {
        case nil, .null?, .bool(false)?: return true
        default: return false
        }
    }
}
