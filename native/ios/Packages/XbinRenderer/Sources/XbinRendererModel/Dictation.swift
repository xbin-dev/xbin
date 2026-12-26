import Foundation

// The app's mic for a composer (D241; any tile's since D426): the person taps
// it, the app turns what is said into text on the device and shows it, and the
// tile is told the words when they are accepted. These are its rules; what
// hears is the app's (App/Tiles/Dictation.swift).

/// A composer that may be dictated into: which view's it is — a tile's
/// running view, by an id of the app's — and its key there.
public struct DictationSeat: Hashable, Sendable {
    public let view: UUID
    public let composer: String

    public init(view: UUID, composer: String) {
        self.view = view
        self.composer = composer
    }
}

/// What a composer shows of a dictation: the words so far, and whether the
/// mic is still on.
public struct DictationState: Sendable, Equatable {
    public var words: String
    public var hearing: Bool

    public init(words: String, hearing: Bool) {
        self.words = words
        self.hearing = hearing
    }
}

/// Who is heard. One listener in the whole app, begun by a tap and by nothing
/// else; what was heard is the seat's own, and leaves the app's hands only by
/// ``accept(_:)``.
///
/// - Another composer's tap, the app going to the background, a call coming
///   in: the mic goes off, and the words stay in their box to be accepted.
/// - The tile's screen goes, or its composer: the words go with it.
public struct DictationDesk: Sendable {
    /// One start: what comes from the mic of an earlier one is not heard.
    public struct Turn: Hashable, Sendable {
        let n: Int
    }

    private var sat: [DictationSeat: HeardWords] = [:]
    /// Whose mic is on, or about to be (the system asks for the permission).
    public private(set) var on: DictationSeat?
    private var turn = Turn(n: 0)

    public init() {}

    /// The person tapped the mic. Nil: not in front of them, so no.
    public mutating func tapped(_ seat: DictationSeat, inFront: Bool) -> Turn? {
        guard inFront else { return nil }
        hush()
        on = seat
        turn = Turn(n: turn.n + 1)
        return turn
    }

    /// Still wanted — asked again after each wait, before the mic is opened.
    public func wants(_ t: Turn) -> Bool { on != nil && t == turn }

    /// The mic is open: the box shows it.
    public mutating func began(_ t: Turn) {
        guard wants(t), let on else { return }
        sat[on] = HeardWords()
    }

    /// The recognizer's words of now; `ended`: it closed a phrase with them.
    public mutating func heard(_ text: String, ended: Bool, _ t: Turn) {
        guard wants(t), let on else { return }
        sat[on]?.partial(text, ended: ended)
    }

    /// The mic is off; what was heard stays in its box — nothing at all, and the box closes.
    public mutating func hush() {
        guard let seat = on else { return }
        on = nil
        if sat[seat]?.text.isEmpty != false { sat[seat] = nil }
    }

    /// The view's screen went.
    public mutating func left(_ view: UUID) {
        if on?.view == view { on = nil }
        sat = sat.filter { $0.key.view != view }
    }

    /// ✕, or the composer went.
    public mutating func drop(_ seat: DictationSeat) {
        if on == seat { on = nil }
        sat[seat] = nil
    }

    /// ✓: the words, once, for the draft of the composer they were said into.
    public mutating func accept(_ seat: DictationSeat) -> String {
        let words = sat[seat]?.text ?? ""
        drop(seat)
        return words
    }

    /// What a composer shows; nil: it isn't dictated into. A composer never sees another's.
    public func state(_ seat: DictationSeat) -> DictationState? {
        sat[seat].map { DictationState(words: $0.text, hearing: on == seat) }
    }
}

/// The words of one dictation out of a recognizer's reports. The system's
/// begins again after a pause: a report then holds the new phrase alone, and
/// taken as it comes the sentence before the pause is lost. Which of the two a
/// report is shows in the first one after a phrase's end: the whole again is
/// as long as what was said and begins the same.
public struct HeardWords: Sendable, Equatable {
    private var said = ""
    private var now = ""
    /// The next report is the first of a phrase.
    private var fresh = false
    private var whole = false

    public init() {}

    public var text: String { Dictated.joined(said, now) }

    public mutating func partial(_ t: String, ended: Bool) {
        if fresh, !t.isEmpty {
            fresh = false
            whole = t.count * 10 >= said.count * 8 && Self.first(t) == Self.first(said)
            if whole { said = "" }
        }
        if !t.isEmpty { now = t }
        if ended {
            (said, now) = (text, "")
            (fresh, whole) = (!said.isEmpty, false)
        }
    }

    private static func first(_ s: String) -> String {
        s.split(whereSeparator: \.isWhitespace).first.map { $0.lowercased().filter { $0.isLetter || $0.isNumber } } ?? ""
    }
}

public enum Dictated {
    /// `draft` with what was said after it.
    public static func joined(_ draft: String, _ heard: String) -> String {
        let h = heard.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !h.isEmpty else { return draft }
        guard let last = draft.last, !last.isWhitespace else { return draft + h }
        return draft + " " + h
    }

    /// How long it has been going: "0:07".
    public static func clock(_ start: Date?, now: Date) -> String {
        let s = max(0, Int(now.timeIntervalSince(start ?? now)))
        return "\(s / 60):" + (s % 60 < 10 ? "0" : "") + String(s % 60)
    }
}
