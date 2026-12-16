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
    /// grown with the text, rounded UP to whole rows, never fewer — a card
    /// grows by rows instead of clipping (kit-format.js `grownRows`).
    public static func grownRows(_ rows: Int, textScale scale: Double) -> Int {
        let r = Swift.max(1, rows)
        guard scale > 1 else { return r }
        return Swift.max(r, Int(((height(rows: r) * scale + gap) / (row + gap) - 1e-9).rounded(.up)))
    }

    /// The box a card's tree is told (`xbin.native.card`) on a screen
    /// `width` points wide: `span` clamped to its columns (an `auto` card is
    /// the whole width, at most 8 rows tall), its content's size.
    public static func box(span: Int, rows: NativeCardBox.Rows, screenWidth width: Double) -> NativeCardBox {
        let cols = columns(width)
        let s: Int
        let r: Int
        switch rows {
        case .auto: s = cols; r = maxRows
        case .count(let n): s = Swift.min(Swift.max(1, span), cols); r = Swift.min(Swift.max(1, n), maxRows)
        }
        let w = Double(s) * columnWidth(width) + Double(s - 1) * gap
        return NativeCardBox(span: s, rows: rows, cols: cols, width: w - 2 * inset, height: height(rows: r) - titleBar - 2 * inset)
    }

    /// The card's body (under its title bar): its content's box and the
    /// inset round it.
    public static func bodySize(_ box: NativeCardBox) -> (width: Double, height: Double) {
        ((box.width ?? 0) + 2 * inset, (box.height ?? 0) + 2 * inset)
    }
}
