import Foundation
import XbinCore

// The rules of `field` rev 3 and `tokenfield` (D419) that draw nothing. The
// reference renderer has the same (web/xb/field-rules.js);
// native/spec/field-vectors.json holds both.

// MARK: - Asked once

/// A prop that asks for something whenever it changes — `focus` (the caret,
/// the keyboard up), a screen's `searchFocus`: the first value counts, "" or
/// none asks nothing, a value that isn't the one seen last does.
public struct FocusToken: Sendable, Equatable {
    /// The value seen last.
    public private(set) var seen = ""

    public init() {}

    /// Whether `token`, the prop's value now, asks (and takes note of it).
    public mutating func asks(_ token: String?) -> Bool {
        let t = token ?? ""
        defer { seen = t }
        return !t.isEmpty && t != seen
    }
}

/// What the app remembers of a node whatever becomes of its view: a list
/// that scrolls a field away and back makes a new view, which must not take
/// the caret again, nor put a snippet in twice.
public struct NodeMemory: Sendable {
    /// `focus` (a field, a tokenfield, a composer), `searchFocus` (a screen).
    public var focus = FocusToken()
    /// The `insert` last seen: its id. Nil: none looked at yet.
    var inserted: String?

    public init() {}

    /// The text to put in at the caret: `insert {id, text}` with an id that
    /// changed. One that is there when the node is first drawn counts as done.
    public mutating func insert(_ v: JSONValue?) -> String? {
        let id = Props.text(v?["id"]) ?? ""
        defer { inserted = id }
        guard let before = inserted, id != before, !id.isEmpty, let text = Props.text(v?["text"]), !text.isEmpty else { return nil }
        return text
    }
}

/// Where `focus` puts the caret (`caret`).
public enum TextCaret: String, Sendable {
    case start, end, all

    public init(_ s: String?) { self = TextCaret(rawValue: s ?? "") ?? .end }

    /// The selection in a text of `length` UTF-16 units.
    public func range(in length: Int) -> Range<Int> {
        switch self {
        case .start: return 0..<0
        case .end: return length..<length
        case .all: return 0..<length
        }
    }
}

/// How far a scroll view goes so a caret is in sight above the keyboard.
public enum CaretScroll {
    /// The offset (in the scroll view's content, down) that shows
    /// `caret` between `top` and `bottom`, the seen part at offset `now`,
    /// with `margin` of air; nil: it is in sight already.
    public static func offset(caret: ClosedRange<Double>, top: Double, bottom: Double, now: Double, margin: Double) -> Double? {
        guard bottom > top else { return nil }
        let air = min(margin, max(0, (bottom - top - (caret.upperBound - caret.lowerBound)) / 2))
        if caret.upperBound + air > bottom { return now + (caret.upperBound + air - bottom) }
        if caret.lowerBound - air < top { return now - (top - (caret.lowerBound - air)) }
        return nil
    }
}

// MARK: - The limit

/// `max`: a person's characters (an emoji is one).
public enum TextLimit {
    /// A text after what was put into it was cut to the limit, and the caret
    /// (UTF-16) where the cut is.
    public struct Cut: Sendable, Equatable {
        public let text: String
        public let caret: Int
    }

    /// `after`, the text now, with what was put into `before` cut so that at
    /// most `max` characters stay; nil: it fits. A text that was over the
    /// limit already (the tile's) may only get shorter.
    public static func cut(before: String, after: String, max: Int?) -> Cut? {
        guard let max, max > 0, after.utf16.count > max else { return nil }
        let b = Array(after)
        guard b.count > max else { return nil }
        let a = Array(before)
        var p = 0, q = 0
        while p < a.count, p < b.count, a[p] == b[p] { p += 1 }
        while q < a.count - p, q < b.count - p, a[a.count - 1 - q] == b[b.count - 1 - q] { q += 1 }
        let allow = max - p - q
        if allow < 0 {
            return b.count <= a.count ? nil : Cut(text: before, caret: String(b[..<p]).utf16.count)
        }
        let head = String(b[..<(p + allow)])
        return Cut(text: head + String(b[(b.count - q)...]), caret: head.utf16.count)
    }

    /// The count under a field, from four fifths of the limit on.
    public struct Counter: Sendable, Equatable {
        public let count: Int
        public let max: Int
        /// Nothing more goes in.
        public var full: Bool { count >= max }
        public var text: String { "\(count)/\(max)" }
        /// For VoiceOver.
        public var spoken: String { full ? "\(count) of \(max) characters, the limit" : "\(count) of \(max) characters" }
        /// Said when a paste was cut.
        public static func cut(_ max: Int) -> String { "Too long: cut at \(max) characters" }
    }

    public static func counter(_ text: String, max: Int?) -> Counter? {
        guard let max, max > 0, text.utf16.count * 5 >= max * 4 else { return nil }
        let n = text.count
        return n * 5 >= max * 4 ? Counter(count: n, max: max) : nil
    }

    /// The `max` of a field's props.
    public static func max(_ p: Props) -> Int? { p.number("max").flatMap { $0 >= 1 && $0 < 1e9 ? Int($0) : nil } }
}

// MARK: - Lines

/// How tall a `multiline` field is: `minLines` (3) at least, `maxLines` (8)
/// at most, past which it scrolls inside itself; 0: it grows with its text.
public struct FieldLines: Sendable, Equatable {
    public var low: Int
    /// Nil: grows.
    public var high: Int?

    public init(low: Int, high: Int?) {
        self.low = low
        self.high = high
    }

    public init(_ p: Props) {
        let least = p.number("minLines").map { min(200, max(1, Int($0))) }
        let most = p.number("maxLines").map { min(1000, max(0, Int($0))) }
        high = most == 0 ? nil : max(most ?? 8, 1)
        low = least ?? min(3, high ?? 3)
        if let h = high, h < low { high = least != nil && most == nil ? low : h; low = min(low, high ?? low) }
    }
}

// MARK: - Dates and colours

extension FieldValue {
    /// `2026-12-25T14:30` (or with a space, or seconds) → that moment on a
    /// clock without a zone (UTC); nil when it isn't one.
    public static func datetime(_ s: String) -> Date? {
        let p = s.split(whereSeparator: { $0 == "T" || $0 == " " }).map(String.init)
        guard p.count == 2, let d = day(p[0]), let t = clock(p[1]) else { return nil }
        return d.addingTimeInterval(t.timeIntervalSince1970)
    }

    public static func datetimeString(_ d: Date) -> String { dateString(d) + "T" + timeString(d) }

    /// The value of `kind` as a moment; nil when it is none.
    public static func moment(_ s: String, kind: String) -> Date? {
        let s = s.trimmingCharacters(in: .whitespacesAndNewlines)
        switch kind {
        case "time": return clock(s)
        case "datetime": return datetime(s)
        default: return day(s)
        }
    }

    public static func string(_ d: Date, kind: String) -> String {
        switch kind {
        case "time": return timeString(d)
        case "datetime": return datetimeString(d)
        default: return dateString(d)
        }
    }

    /// `from` and `to` as moments; bounds that aren't moments, or stand the
    /// wrong way round, bind nothing.
    public static func bounds(from: String?, to: String?, kind: String) -> (low: Date?, high: Date?) {
        let low = from.flatMap { moment($0, kind: kind) }, high = to.flatMap { moment($0, kind: kind) }
        if let low, let high, low > high { return (nil, nil) }
        return (low, high)
    }

    public static func within(_ d: Date, _ b: (low: Date?, high: Date?)) -> Date {
        if let low = b.low, d < low { return low }
        if let high = b.high, d > high { return high }
        return d
    }

    /// What an empty date starts from when the person sets one: now on their
    /// own clock, the next five minutes.
    public static func start(_ now: Date, kind: String, zone: TimeZone = .current) -> Date {
        let local = now.addingTimeInterval(TimeInterval(zone.secondsFromGMT(for: now)))
        switch kind {
        case "date": return calendar.startOfDay(for: local)
        default:
            let t = Date(timeIntervalSince1970: (local.timeIntervalSince1970 / 300).rounded(.up) * 300)
            return kind == "time" ? clock(timeString(t)) ?? t : t
        }
    }

    /// A real day (`2026-02-30` is none).
    private static func day(_ s: String) -> Date? {
        guard s.utf8.count == 10, let d = date(s), dateString(d) == s else { return nil }
        return d
    }

    private static func clock(_ s: String) -> Date? {
        guard s.utf8.count >= 5, Array(s.utf8)[2] == 0x3A else { return nil }
        return time(s)
    }
}

/// A colour as data (`field kind="color"`): `#1f3dff`.
public struct FieldColor: Sendable, Equatable {
    public var red: Double, green: Double, blue: Double

    /// The components, held to 0…1 (a wide-gamut pick comes back outside).
    public init(red: Double, green: Double, blue: Double) {
        let one = { (x: Double) in x.isFinite ? min(1, max(0, x)) : 0 }
        self.red = one(red)
        self.green = one(green)
        self.blue = one(blue)
    }

    /// `#1F3DFF`, or `#abc`; nil when it is neither.
    public init?(_ s: String) {
        var hex = s.trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard hex.hasPrefix("#") else { return nil }
        hex.removeFirst()
        if hex.count == 3 { hex = hex.map { "\($0)\($0)" }.joined() }
        guard hex.utf8.count == 6, hex.utf8.allSatisfy({ (0x30...0x39).contains($0) || (0x61...0x66).contains($0) }),
              let n = UInt32(hex, radix: 16) else { return nil }
        self.init(red: Double(n >> 16) / 255, green: Double((n >> 8) & 0xFF) / 255, blue: Double(n & 0xFF) / 255)
    }

    public var hex: String {
        func two(_ x: Double) -> String { let n = Int((x * 255).rounded()); return (n < 16 ? "0" : "") + String(n, radix: 16) }
        return "#" + two(red) + two(green) + two(blue)
    }
}

// MARK: - Suggestions

/// An entry of a field's or a tokenfield's `suggestions`.
public struct FieldSuggestion: Sendable, Hashable, Identifiable {
    public var id: Int
    public var value: String
    public var label: String
    public var detail: String?
    public var icon: String?
    public var person: FieldPerson?

    /// At most this many are drawn: the list gets shorter as one types.
    public static let most = 8

    public static func list(_ p: Props) -> [FieldSuggestion] {
        p.objects("suggestions").prefix(most).enumerated().compactMap { i, o in
            guard let value = Props.text(o["value"]) ?? Props.text(o["label"]) else { return nil }
            let detail = Props.text(o["detail"]), icon = Props.text(o["icon"])
            return FieldSuggestion(id: i, value: value, label: Props.text(o["label"]) ?? value, detail: detail?.isEmpty == false ? detail : nil,
                                   icon: icon?.isEmpty == false ? icon : nil, person: FieldPerson(o["avatar"]))
        }
    }
}

/// Whose a token or a suggestion is (`avatar {name, src, tone}`).
public struct FieldPerson: Sendable, Hashable {
    public var name: String
    public var src: String
    public var tone: XbinTone?

    public init?(_ v: JSONValue?) {
        guard case .object(let o)? = v else { return nil }
        name = Props.text(o["name"]) ?? ""
        src = Props.text(o["src"]) ?? ""
        tone = XbinTone(Props.text(o["tone"]))
    }
}
