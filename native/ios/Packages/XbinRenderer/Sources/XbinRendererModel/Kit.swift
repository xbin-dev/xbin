import Foundation
import XbinCore

// The control kit (D350, docs/native.md §The control kit): what its
// primitives compute from their props — the same as web/xb/kit-format.js,
// both held to native/spec/kit-vectors.json (KitTests) — and the grid of
// the app's mobile screens a card is drawn in.

/// What the kit's primitives compute.
public enum XbinKit {
    /// A `time`'s `at`: ms since the epoch, or an ISO 8601 time; nil when
    /// it is neither.
    public static func date(_ at: JSONValue?) -> Date? {
        switch at {
        case .int(let i)?: return Date(timeIntervalSince1970: Double(i) / 1000)
        case .double(let d)? where d.isFinite: return Date(timeIntervalSince1970: d / 1000)
        case .string(let s)?:
            let t = s.trimmingCharacters(in: .whitespaces)
            guard !t.isEmpty else { return nil }
            for f in isoFormats {
                if let d = f.date(from: t) { return d }
            }
            return nil
        default: return nil
        }
    }

    nonisolated(unsafe) private static let isoFormats: [ISO8601DateFormatter] = {
        let a = ISO8601DateFormatter()
        a.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        let b = ISO8601DateFormatter()
        b.formatOptions = [.withInternetDateTime]
        let c = ISO8601DateFormatter()
        c.formatOptions = [.withFullDate]
        return [a, b, c]
    }()

    /// The words of a `time format="relative"` at `now`: "now" within 45 s,
    /// then whole minutes ("4 min ago", "in 4 min") below 45 min, hours
    /// below 22 h, days up to 6 — each rounded to the nearest — and nil from
    /// there on (the date is shown instead). The view redraws it as time
    /// passes (a TimelineView); the tile renders it once.
    public static func relativeWords(_ at: Date, now: Date) -> String? {
        let d = now.timeIntervalSince(at)
        let s = abs(d)
        func say(_ n: Int, _ unit: String) -> String { d < 0 ? "in \(n) \(unit)" : "\(n) \(unit) ago" }
        if s < 45 { return "now" }
        if s < 45 * 60 { return say(max(1, Int((s / 60).rounded(.toNearestOrAwayFromZero))), "min") }
        if s < 22 * 3600 { return say(max(1, Int((s / 3600).rounded(.toNearestOrAwayFromZero))), "h") }
        let days = max(1, Int((s / 86400).rounded(.toNearestOrAwayFromZero)))
        return days <= 6 ? say(days, "d") : nil
    }

    /// A moment's time of day on the kit's own clock (kit-format.js
    /// `clock`, kit-vectors.json `clock`), where a tile set `hour12`:
    /// true "9:05 AM", "12:30 PM", "12:00 AM" at midnight; false "09:05",
    /// "14:30", "00:00" — in `timeZone`. Without `hour12` a renderer formats
    /// the time as the reader's locale does (``timeText(_:format:hour12:now:locale:timeZone:fallback:)``).
    public static func clock(_ at: Date, hour12: Bool, timeZone: TimeZone = .current) -> String {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = timeZone
        let c = cal.dateComponents([.hour, .minute], from: at)
        let h = (c.hour ?? 0) % 24, m = c.minute ?? 0
        let mm = m < 10 ? "0\(m)" : "\(m)"
        if hour12 { return "\(h % 12 == 0 ? 12 : h % 12):\(mm) \(h < 12 ? "AM" : "PM")" }
        return "\(h < 10 ? "0\(h)" : "\(h)"):\(mm)"
    }

    /// The whole seconds to a moment (counted up to the next one, so 0 is
    /// the moment itself), or negative since it.
    static func timerSeconds(_ at: Date, now: Date) -> Int {
        // milliseconds first: a Date is seconds since 2001, and 5 s of it is 4.999999…
        let ms = ((at.timeIntervalSince1970 - now.timeIntervalSince1970) * 1000).rounded()
        guard abs(ms) < 1e15 else { return 0 }
        return Int((ms / 1000).rounded(.up))
    }

    /// `time format="timer"` (rev 3, D419): minutes and seconds to the
    /// moment, and from it on since it — "4:59", "0:07", hours before them
    /// from one on ("1:04:59"). kit-format.js `timerText`.
    public static func timerText(_ at: Date, now: Date) -> String {
        let a = abs(timerSeconds(at, now: now))
        let two = { (n: Int) in n < 10 ? "0\(n)" : "\(n)" }
        let h = a / 3600, m = a / 60 % 60
        return h > 0 ? "\(h):\(two(m)):\(two(a % 60))" : "\(m):\(two(a % 60))"
    }

    /// The same read out, with which way it runs: "4 minutes 59 seconds
    /// left", "1 hour 5 seconds ago", "now".
    public static func timerWords(_ at: Date, now: Date) -> String {
        let s = timerSeconds(at, now: now)
        let a = abs(s)
        let parts = [(a / 3600, "hour"), (a / 60 % 60, "minute"), (a % 60, "second")]
            .filter { $0.0 > 0 }.map { "\($0.0) \($0.1)\($0.0 == 1 ? "" : "s")" }
        return parts.isEmpty ? "now" : parts.joined(separator: " ") + (s > 0 ? " left" : " ago")
    }

    /// The last moment, at or before `now`, a timer's words changed: they
    /// change every second from there.
    public static func timerTick(_ at: Date, now: Date) -> Date {
        let past = now.timeIntervalSince(at)
        return at.addingTimeInterval(past.rounded(.down))
    }

    /// The one place in a button's label or a row's title where the app
    /// puts a moment it formats (`labelAt`, `titleAt`): "Hold {time}".
    public static let timeSlot = "{time}"

    /// `text` with its first `{time}` replaced by `time` (no slot: as it is).
    public static func fillTime(_ text: String, _ time: String) -> String {
        guard let r = text.range(of: timeSlot) else { return text }
        return text.replacingCharacters(in: r, with: time)
    }

    /// What a moment shows (`time`, a row's `detailAt`, a `{time}` slot, an
    /// agenda's line; kit-format.js `timeText`): relative words (the date
    /// past 6 days), else the locale's time, date or both — the time on the
    /// kit's own clock when `hour12` is set. `format` nil: `fallback`.
    public static func timeText(_ at: Date, format: String?, hour12: Bool? = nil, now: Date, locale: Locale,
                                timeZone: TimeZone = .current, fallback: String = "relative") -> String {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = timeZone
        let sameYear = cal.component(.year, from: at) == cal.component(.year, from: now)
        var date = sameYear ? Date.FormatStyle(date: .omitted, time: .omitted).month(.abbreviated).day()
            : Date.FormatStyle(date: .omitted, time: .omitted).month(.abbreviated).day().year()
        date.timeZone = timeZone
        var time = Date.FormatStyle(date: .omitted, time: .shortened)
        time.timeZone = timeZone
        let clockText = hour12.map { clock(at, hour12: $0, timeZone: timeZone) }
        switch format ?? fallback {
        case "timer": return timerText(at, now: now)
        case "time": return clockText ?? at.formatted(time.locale(locale))
        case "date": return at.formatted(date.locale(locale))
        case "datetime": return at.formatted(date.locale(locale)) + ", " + (clockText ?? at.formatted(time.locale(locale)))
        default: return relativeWords(at, now: now) ?? at.formatted(date.locale(locale))
        }
    }

    /// The calendar day `at` falls on in `calendar`'s zone (its start), a
    /// bare date ("2026-12-25") being that day in every zone.
    private static func day(_ at: JSONValue?, _ calendar: Calendar) -> Date? {
        if case .string(let s)? = at {
            let t = s.trimmingCharacters(in: .whitespaces)
            let p = t.split(separator: "-", omittingEmptySubsequences: false)
            if t.count == 10, p.count == 3, let y = Int(p[0]), let m = Int(p[1]), let d = Int(p[2]) {
                return calendar.date(from: DateComponents(year: y, month: m, day: d)).map { calendar.startOfDay(for: $0) }
            }
        }
        return date(at).map { calendar.startOfDay(for: $0) }
    }

    private static func gregorian(_ zone: TimeZone) -> Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = zone
        return c
    }

    /// A day as a `separator` says it (kit-format.js `dayText`,
    /// kit-vectors.json `day`): "Today", "Yesterday", the weekday two to six
    /// days back, else the date, with its year when that is not this one — by
    /// calendar days in the reader's zone. Nil for no moment.
    public static func dayText(_ at: JSONValue?, now: Date, locale: Locale, timeZone: TimeZone = .current) -> String? {
        let cal = gregorian(timeZone)
        guard let day = day(at, cal), let back = cal.dateComponents([.day], from: day, to: cal.startOfDay(for: now)).day else { return nil }
        if back == 0 { return "Today" }
        if back == 1 { return "Yesterday" }
        var style = Date.FormatStyle(date: .omitted, time: .omitted)
        if (2...6).contains(back) {
            style = style.weekday(.wide)
        } else {
            style = style.month(.abbreviated).day()
            if cal.component(.year, from: day) != cal.component(.year, from: now) { style = style.year() }
        }
        style.timeZone = timeZone
        return day.formatted(style.locale(locale))
    }

    /// When the reader's next day begins: a separator's words change then.
    public static func nextDay(after now: Date, timeZone: TimeZone = .current) -> Date {
        let cal = gregorian(timeZone)
        let noon = cal.date(byAdding: .hour, value: 36, to: cal.startOfDay(for: now)) ?? now.addingTimeInterval(86400)
        return cal.startOfDay(for: noon)
    }

    /// How long until a relative time's words may change.
    public static func refreshInterval(_ at: Date, now: Date) -> TimeInterval {
        let s = abs(now.timeIntervalSince(at))
        return s < 45 * 60 ? 15 : s < 22 * 3600 ? 60 : 600
    }

    /// An avatar's letters: the first of the first and the last word,
    /// upper-cased (one word: its first); "" for none.
    public static func initials(_ name: String?) -> String {
        let words = (name ?? "").split(whereSeparator: { $0.isWhitespace })
        guard let first = words.first?.first else { return "" }
        let last = words.count > 1 ? words.last?.first.map(String.init) ?? "" : ""
        return (String(first) + last).uppercased()
    }

    /// A meter's fill, 0…1 (`max` defaults to 1; a max ≤ 0 or no value: 0).
    public static func fraction(_ value: Double?, max: Double?) -> Double {
        let m = max.flatMap { $0.isFinite ? $0 : nil } ?? 1
        guard m > 0, let v = value, v.isFinite else { return 0 }
        return Swift.min(1, Swift.max(0, v / m))
    }

    /// A meter's ticks (rev 2): where on the bar, 0…1, and the words read out with the figure; one outside it is left out.
    public static func marks(_ v: JSONValue?, max: Double?) -> [(at: Double, label: String)] {
        (v?.arrayValue ?? []).compactMap { m in
            guard let at = m["at"]?.doubleValue, at > 0 else { return nil }
            let f = fraction(at, max: max)
            return f < 1 ? (f, m["label"]?.stringValue ?? "") : nil
        }
    }

    /// "62%" — a meter's default figure.
    public static func percent(_ f: Double) -> String { "\(Int((f * 100).rounded(.toNearestOrAwayFromZero)))%" }

    // a sum of steps without its binary noise (0.1 + 0.2 → 0.3)
    static func tidy(_ x: Double) -> Double { (x * 1e10).rounded(.toNearestOrAwayFromZero) / 1e10 }

    /// A stepper's value after − (`dir` < 0) or +: one step (default 1),
    /// inside min…max.
    public static func step(_ value: Double?, _ dir: Int, min: Double?, max: Double?, step: Double?) -> Double {
        let st = (step ?? 1) > 0 ? (step ?? 1) : 1
        var v = tidy((value ?? min ?? 0) + (dir < 0 ? -st : st))
        if let min { v = Swift.max(min, v) }
        if let max { v = Swift.min(max, v) }
        return v
    }

    /// Whether − (or +) can move a stepper's value.
    public static func canStep(_ value: Double?, _ dir: Int, min: Double?, max: Double?) -> Bool {
        let v = value ?? min ?? 0
        if dir < 0 { return min.map { v > $0 } ?? true }
        return max.map { v < $0 } ?? true
    }

    /// A slider's value: inside min…max (default 0…1), on a step from min
    /// when there is one.
    public static func snap(_ value: Double?, min: Double?, max: Double?, step: Double?) -> Double {
        let lo = min ?? 0, hi = Swift.max(max ?? 1, lo)
        var v = Swift.min(hi, Swift.max(lo, value ?? lo))
        if let st = step, st > 0 { v = Swift.min(hi, tidy(lo + ((v - lo) / st).rounded(.toNearestOrAwayFromZero) * st)) }
        return v
    }

    /// A number as JavaScript's `String(n)` writes the kit's values: "3",
    /// "0.3", "21.5".
    public static func number(_ x: Double) -> String {
        let t = tidy(x)
        if t.rounded() == t && abs(t) < 1e15 { return String(Int64(t)) }
        return "\(t)"
    }

    /// A value with its unit as the kit draws it: "21 °C" ("%" sticks: "40%").
    public static func figure(_ value: JSONValue?, unit: String?) -> String {
        let v: String
        switch value {
        case .int(let i)?: v = String(i)
        case .double(let d)?: v = number(d)
        case .string(let s)?: v = s
        case .bool(let b)?: v = b ? "true" : "false"
        default: v = ""
        }
        guard let unit, !unit.isEmpty else { return v }
        return unit == "%" ? "\(v)%" : "\(v) \(unit)"
    }
}

/// The grid of the app's mobile screens (D348, docs/native.md §The grid and
/// the card; web/xb/card-grid.js and kit-format.js `cardBox` draw the same):
/// columns cut from the screen's width — max(4, ⌊width ÷ 96⌋) down to an
/// even number, at most 12 — 8-point gaps and margins, 44-point rows, a
/// 28-point title bar over the body, whose content is inset 8. Larger text
/// grows a card by whole rows (``grownRows(_:textScale:)``).
public enum XbinCardGrid {
    public static let column: Double = 96
    public static let row: Double = 44
    public static let gap: Double = 8
    public static let margin: Double = 8
    public static let titleBar: Double = 28
    public static let inset: Double = 8
    public static let maxRows = 8
    /// The text scale of the largest size before the accessibility ones
    /// (xxxLarge: body 23 pt for 17), what the reference's `text=large` draws.
    public static let largeTextScale: Double = 23.0 / 17.0

    /// The reader's text scale from the body text's point size at their
    /// Dynamic Type setting (`UIFontMetrics(forTextStyle: .body)
    /// .scaledValue(for: 17)`), to a thousandth: 1 at the default (Large).
    public static func textScale(scaledBody: Double) -> Double {
        guard scaledBody.isFinite, scaledBody > 0 else { return 1 }
        return (scaledBody / 17 * 1000).rounded() / 1000
    }

    /// The columns of a screen `width` points wide.
    public static func columns(_ width: Double) -> Int {
        let n = Swift.max(4, Int((width / column).rounded(.down)))
        return Swift.min(12, Swift.max(4, n - n % 2))
    }

    /// One column's width.
    public static func columnWidth(_ width: Double) -> Double {
        let c = Double(columns(width))
        return (width - 2 * margin - (c - 1) * gap) / c
    }

    /// A card's height for `rows`.
    public static func height(rows: Int) -> Double {
        Double(rows) * row + Double(Swift.max(0, rows - 1)) * gap
    }

    /// The rows a card of `rows` takes when body text is `textScale` times
    /// its default size (Dynamic Type; UIFontMetrics' factor): its height
    /// grown with the text, rounded UP to whole rows (a point's slack), never fewer — a card
    /// grows by rows instead of clipping (kit-format.js `grownRows`).
    public static func grownRows(_ rows: Int, textScale scale: Double) -> Int {
        let r = Swift.max(1, rows)
        guard scale > 1 else { return r }
        return Swift.max(r, Int(((height(rows: r) * scale + gap - 1) / (row + gap)).rounded(.up)))
    }

    /// The box a card's tree is told (`xbin.native.card`) on a screen
    /// `width` points wide: `span` clamped to its columns (an `auto` card is
    /// the whole width, at most 8 rows tall), its content's size.
    ///
    /// With `textScale` (the reader's text size, ``textScale(scaledBody:)``;
    /// D350's second round) the box also carries it, and the box the card
    /// grows to at it — ``NativeCardBox/grownRows`` and its content's
    /// ``NativeCardBox/grownHeight`` — as kit-format.js `cardBox` does
    /// (kit-vectors.json `cards`). The app sends the box again
    /// (``RuntimeCall/card(_:)``) when the reader changes their text size.
    public static func box(span: Int, rows: NativeCardBox.Rows, screenWidth width: Double, textScale: Double? = nil) -> NativeCardBox {
        let cols = columns(width)
        let s: Int
        let r: Int
        switch rows {
        case .auto: s = cols; r = maxRows
        case .count(let n): s = Swift.min(Swift.max(1, span), cols); r = Swift.min(Swift.max(1, n), maxRows)
        }
        let w = Double(s) * columnWidth(width) + Double(s - 1) * gap
        var box = NativeCardBox(span: s, rows: rows, cols: cols, width: w - 2 * inset, height: height(rows: r) - titleBar - 2 * inset)
        if let t = textScale, t.isFinite, t > 0 {
            let scale = (t * 1000).rounded() / 1000
            let g = grownRows(r, textScale: scale)
            box.textScale = scale
            box.grownRows = g
            box.grownHeight = height(rows: g) - titleBar - 2 * inset
        }
        return box
    }

    /// The card's body (under its title bar): its content's box and the
    /// inset round it.
    public static func bodySize(_ box: NativeCardBox) -> (width: Double, height: Double) {
        ((box.width ?? 0) + 2 * inset, (box.height ?? 0) + 2 * inset)
    }
}

/// A row's metrics outside a list and a card group — on a card, a scroll
/// screen, in a stack (D350's second round): the list's row and the
/// reference's (render-structure.js `.row-main`, its compact rules), so a
/// card that fits its box in one renderer fits in the other — 44 pt for one
/// line, about 62 for a title and a subtitle at the default text size
/// (RowMetricsParityTests holds the reference's CSS to these).
public enum XbinRowMetrics {
    /// The least height: a tap target.
    public static let minHeight: Double = 44
    /// The space above and below its text.
    public static let freePadding: Double = 10

    /// …of a row in a list with `density="compact"`.
    public static let densePadding: Double = 5
    /// Beside the words of a button in a bar: its glass gives an icon its room, and words none.
    public static let barWords: Double = 8
    /// …and the least height of one there that takes no tap, swipe or press, beside others.
    public static let denseStillHeight: Double = 30

    /// A row's `titleLines` / `subtitleLines` (rev 3): 1 to 4, nil for none —
    /// two at least at the accessibility sizes (`large`), where one line holds
    /// two words.
    public static func lines(_ v: Double?, large: Bool = false) -> Int? {
        guard let v, v.isFinite else { return nil }
        return Swift.min(4, Swift.max(large ? 2 : 1, Int(v.rounded())))
    }
}

/// A small button's height (`size="s"`, D350): the system's small control,
/// 28 pt — the reference's `.z-s`, beside other things too.
public enum XbinButtonMetrics {
    public static let smallHeight: Double = 28
}
