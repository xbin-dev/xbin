import Foundation
import XbinCore

// A `field`'s month in place (`calendar`), rev 4, without what draws it:
// the marks under its days and which month it shows. The reference renderer
// has the same (web/xb/field-rules.js); native/spec/field-vectors.json
// holds both.

/// What is on, on one day: one to three dots, and what VoiceOver says after
/// the day.
public struct DayMark: Sendable, Equatable {
    public static let most = 3

    public internal(set) var dots: [XbinTone]
    public internal(set) var words: String

    /// The marks of a field's `days` by day (`2026-12-26`); nil: it has none,
    /// and keeps no room for them. A day named twice has both; one that is no
    /// day, or with a count below one, has none.
    public static func all(_ p: Props) -> [String: DayMark]? {
        guard p.raw["days"]?.arrayValue != nil else { return nil }
        var out: [String: DayMark] = [:], counts: [String: Int] = [:], said: [String: [String]] = [:]
        for d in p.objects("days") {
            let count = Props(d).number("count").map { $0.isFinite ? Int(min($0, 1e9).rounded(.down)) : 0 } ?? 1
            guard count >= 1, let day = Props.text(d["day"]), FieldValue.moment(day, kind: "date") != nil else { continue }
            var mark = out[day] ?? DayMark(dots: [], words: "")
            let tone = XbinTone(Props.text(d["tone"])) ?? .accent
            mark.dots += Array(repeating: tone, count: min(count, most - mark.dots.count))
            out[day] = mark
            if let label = Props.text(d["label"]), !label.isEmpty { said[day, default: []].append(label) } else { counts[day, default: 0] += count }
        }
        for day in out.keys {
            out[day]?.words = ((said[day] ?? []) + (counts[day].map { [String($0)] } ?? [])).joined(separator: ", ")
        }
        return out
    }

    /// The days whose marks are others now.
    public static func changed(from old: [String: DayMark]?, to new: [String: DayMark]?) -> [String] {
        let (a, b) = (old ?? [:], new ?? [:])
        return Set(a.keys).union(b.keys).filter { a[$0] != b[$0] }.sorted()
    }
}

/// Which month a month in place shows (`2026-12`): the one asked for
/// (`month`: the tile's, or where the person turned to), else it stays — but
/// a value that has changed to a day in another month turns it there.
public struct CalendarMonth: Sendable, Equatable {
    public private(set) var month: String
    private var asked: String
    private var day: String

    /// `first`: a day of the month to begin with when there is neither.
    public init(asked: String, day: String, first: String) {
        self.asked = Self.valid(asked)
        self.day = day
        month = self.asked.isEmpty ? Self.of(day.isEmpty ? first : day) : self.asked
    }

    /// What the tile asks for and the value now. Returns whether the value
    /// turned it: the tile is to hear.
    public mutating func follow(asked: String, day: String) -> Bool {
        let asked = Self.valid(asked), before = month
        if !asked.isEmpty, asked != self.asked { month = asked } else if !day.isEmpty, day != self.day { month = Self.of(day) }
        (self.asked, self.day) = (asked, day)
        return month != before && month != asked
    }

    /// The person turned to `month`. False: it shows that one already (the
    /// view tells of every turn, the tile's too).
    public mutating func turned(to month: String) -> Bool {
        guard month != self.month, !Self.valid(month).isEmpty else { return false }
        (self.month, asked) = (month, month)
        return true
    }

    static func of(_ day: String) -> String { String(day.prefix(7)) }
    static func valid(_ month: String) -> String { FieldValue.moment(month + "-01", kind: "date") == nil ? "" : month }
}

extension FieldValue {
    /// The calendar a month is drawn with: the person's own zone (its "today"
    /// is theirs) and their first day of the week, in the value's reckoning.
    public static func monthCalendar(_ own: Calendar = .autoupdatingCurrent) -> Calendar {
        var c = Calendar(identifier: .gregorian)
        c.locale = own.locale
        c.timeZone = own.timeZone
        c.firstWeekday = own.firstWeekday
        return c
    }

    /// The days that can be chosen, as moments of `calendar`: from the start
    /// of the first to the end of the last.
    public static func days(_ b: (low: Date?, high: Date?), in calendar: Calendar) -> DateInterval {
        func day(_ d: Date) -> Date? { calendar.date(from: self.calendar.dateComponents([.year, .month, .day], from: d)) }
        let low = b.low.flatMap(day) ?? .distantPast
        let high = b.high.flatMap(day).flatMap { calendar.date(byAdding: .day, value: 1, to: $0)?.addingTimeInterval(-1) } ?? .distantFuture
        return DateInterval(start: low, end: max(low, high))
    }
}

// MARK: - Code

/// What `insert` puts in: at the caret, or round it.
public struct TextSnippet: Sendable, Equatable {
    public var text: String
    /// Rev 4: behind the caret, or behind what is selected.
    public var after: String

    public init(_ text: String, after: String = "") {
        self.text = text
        self.after = after
    }

    /// Put into `text` in place of what is selected; with an `after`, round it.
    public func put(into text: String, _ selection: Range<Int>) -> MarkdownEdit.Result {
        let u = Array(text.utf16)
        let a = min(selection.lowerBound, u.count), b = min(selection.upperBound, u.count)
        let kept = after.isEmpty ? [] : Array(u[a..<b])
        let head = a + self.text.utf16.count
        return .init(text: String(decoding: u[..<a] + Array(self.text.utf16) + kept + Array(after.utf16) + u[b...], as: UTF16.self),
                     selection: head..<(head + kept.count))
    }
}

/// A field for code (`mono`).
public enum CodeText {
    /// Return: the next line starts where this one does. Nil: an ordinary line break.
    public static func newline(in text: String, selection: Range<Int>) -> MarkdownEdit.Result? {
        let u = Array(text.utf16), at = min(selection.lowerBound, u.count)
        let start = u[..<at].lastIndex(of: 0x0A).map { $0 + 1 } ?? 0
        let lead = u[start..<at].prefix { $0 == 0x20 || $0 == 0x09 }
        return lead.isEmpty ? nil : TextSnippet("\n" + String(decoding: lead, as: UTF16.self)).put(into: text, selection)
    }
}
