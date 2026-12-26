import Foundation
import XbinCore

/// Line breaking for a wrapping horizontal `stack` (`wrap`): the SwiftUI
/// `Layout` asks this where each subview goes. Pure arithmetic, so it is
/// tested on Linux.
public enum FlowLayoutMath {
    public struct Placement: Sendable, Equatable {
        /// Top-leading origin of each item, in order.
        public var origins: [(x: Double, y: Double)]
        /// The size the whole flow takes.
        public var width: Double
        public var height: Double

        public static func == (a: Placement, b: Placement) -> Bool {
            a.width == b.width && a.height == b.height && a.origins.count == b.origins.count
                && zip(a.origins, b.origins).allSatisfy { $0.x == $1.x && $0.y == $1.y }
        }
    }

    /// Places `sizes` (width, height) left to right, starting a new line
    /// when the next item would pass `maxWidth` (an item wider than the
    /// line gets a line of its own). Items on a line are vertically
    /// centred. `maxWidth` nil: one line.
    public static func place(_ sizes: [(w: Double, h: Double)], maxWidth: Double?, spacing: Double,
                             lineSpacing: Double) -> Placement {
        var origins: [(x: Double, y: Double)] = []
        var lines: [[Int]] = [[]]
        var x = 0.0
        let limit = maxWidth ?? .infinity
        for (i, s) in sizes.enumerated() {
            if !lines[lines.count - 1].isEmpty, x + spacing + s.w > limit {
                lines.append([])
                x = 0
            }
            if !lines[lines.count - 1].isEmpty { x += spacing }
            lines[lines.count - 1].append(i)
            x += s.w
        }
        origins = Array(repeating: (0, 0), count: sizes.count)
        var y = 0.0
        var width = 0.0
        for (li, line) in lines.enumerated() where !line.isEmpty {
            let h = line.map { sizes[$0].h }.max() ?? 0
            var cx = 0.0
            for (j, i) in line.enumerated() {
                if j > 0 { cx += spacing }
                origins[i] = (cx, y + (h - sizes[i].h) / 2)
                cx += sizes[i].w
            }
            width = max(width, cx)
            y += h
            if li < lines.count - 1 { y += lineSpacing }
        }
        return Placement(origins: origins, width: width, height: y)
    }
}

/// A row of facts side by side (the app's `FactsRow`; the web kit's
/// `.bx-facts`, docs/frontend-kit.md "No middle dot between facts"): two
/// facts are two elements with a gap between them, never one string with a
/// separator glyph. A fact that doesn't fit the line moves to the next one
/// whole; one wider than a line has the line to itself and ends in an
/// ellipsis. To VoiceOver the row is one sentence, its facts joined by
/// commas.
public enum FactsWords {
    /// The gap between two facts on a line, in points: the kit's spacing
    /// token the web's row uses (3 × its 4 px grid).
    public static let gap = XbinGap.m.points
    /// The space between two lines when facts wrap.
    public static let lineSpacing = 2.0

    /// The facts shown: an empty one is left out.
    public static func shown(_ facts: [String]) -> [String] {
        facts.filter { !$0.trimmingCharacters(in: .whitespaces).isEmpty }
    }

    /// The row as one sentence for a screen reader (and any place only
    /// plain text fits): "ana, 3 min ago".
    public static func sentence(_ facts: [String]) -> String {
        shown(facts).joined(separator: ", ")
    }

    /// The width each fact is offered: its own (`ideal`, on one line), or
    /// `maxWidth` for one wider than a line (it truncates there).
    public static func held(_ ideal: [(w: Double, h: Double)], maxWidth: Double?) -> [(w: Double, h: Double)] {
        ideal.map { s in (w: maxWidth.map { min(s.w, max(0, $0)) } ?? s.w, h: s.h) }
    }

    /// Where facts of these sizes go, the size each takes (a held fact's as
    /// it measures truncated: as a Text reports it, never wider than what it
    /// draws, so a row beside other views takes no more than it shows).
    public static func flow(_ sizes: [(w: Double, h: Double)], maxWidth: Double?) -> FlowLayoutMath.Placement {
        FlowLayoutMath.place(sizes, maxWidth: maxWidth, spacing: gap, lineSpacing: lineSpacing)
    }

    /// Where each fact goes: `ideal` are the facts' own sizes on one line;
    /// a fact wider than `maxWidth` is held to it (it truncates). Returns
    /// the sizes each fact is given and the placement.
    public static func place(_ ideal: [(w: Double, h: Double)], maxWidth: Double?) -> (sizes: [(w: Double, h: Double)], placement: FlowLayoutMath.Placement) {
        let sizes = held(ideal, maxWidth: maxWidth)
        return (sizes, flow(sizes, maxWidth: maxWidth))
    }
}

/// A `nav`'s stack as SwiftUI's `NavigationStack(path:)` sees it: the
/// screens after the root that are still shown. The user popping hides
/// screens at once (renderer state) and reports `pop {depth}` — the number
/// of screens that remain — and the tile then drops them from the tree.
public enum NavStack {
    /// The pushed screen keys shown: `screens` minus the root, minus the
    /// last `popped` ones the user already left.
    public static func path(_ screens: [String], popped: Int) -> [String] {
        guard screens.count > 1 else { return [] }
        let depth = max(1, screens.count - max(0, popped))
        return Array(screens[1..<depth])
    }

    /// The user left screens: from path length `old` to `new`. Returns the
    /// new popped count and the `pop` depth to report (nil: nothing left).
    public static func pop(screens: Int, popped: Int, newPathCount: Int) -> (popped: Int, depth: Int)? {
        let shown = max(1, screens - popped)
        let remaining = newPathCount + 1
        guard remaining < shown else { return nil }
        return (screens - remaining, remaining)
    }
}

/// The screens of a `nav` on the app's stack that the person went back from,
/// while the tile still has them: counted against the stack they were left
/// from, none once it is another (the tile dropped them, or moved on). An
/// `onChange(of:)` reset missed the tile's drop now and then, and Back from an
/// automation's run showed the Automations list under the automation it came
/// from (2026-10-07). Another stack is told by its last screen being another
/// node, not by the keys alone: what is pushed next, or the same row opened
/// again, comes under the key of the screen that was left, and nothing opened
/// (the bridge's Connection after a conversation, 2026-12-26).
@MainActor
public struct LeftScreens {
    private var count = 0
    private var keys: [String] = []
    private weak var top: XbinNode?

    public init() {}

    /// How many of `screens` show: the first always does.
    public func shown(of screens: [XbinNode]) -> Int {
        guard let top, screens.last === top, screens.map(\.key) == keys else { return max(1, screens.count) }
        return max(1, screens.count - count)
    }

    public mutating func leave(to depth: Int, of screens: [XbinNode]) {
        count = screens.count - depth
        keys = screens.map(\.key)
        top = screens.last
    }
}

/// The text values of `field kind=date|time` (the web's input values:
/// `YYYY-MM-DD`, `HH:MM`) ↔ dates for a native picker, in a fixed calendar
/// and time zone so the value never shifts.
public enum FieldValue {
    static var calendar: Calendar {
        var c = Calendar(identifier: .gregorian)
        c.timeZone = TimeZone(identifier: "UTC")!
        return c
    }

    /// `2026-09-21` → that day (00:00 UTC); nil when not a date.
    public static func date(_ s: String) -> Date? {
        let p = s.split(separator: "-").compactMap { Int($0) }
        guard p.count == 3, (1...12).contains(p[1]), (1...31).contains(p[2]) else { return nil }
        return calendar.date(from: DateComponents(year: p[0], month: p[1], day: p[2]))
    }

    /// A day → `YYYY-MM-DD`.
    public static func dateString(_ d: Date) -> String {
        let c = calendar.dateComponents([.year, .month, .day], from: d)
        return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
    }

    /// `02:30` (or `02:30:15`) → 1970-01-01 02:30 UTC; nil when not a time.
    public static func time(_ s: String) -> Date? {
        let p = s.split(separator: ":").compactMap { Int($0) }
        guard p.count >= 2, (0...23).contains(p[0]), (0...59).contains(p[1]) else { return nil }
        return calendar.date(from: DateComponents(year: 1970, month: 1, day: 1, hour: p[0], minute: p[1]))
    }

    /// A time → `HH:MM`.
    public static func timeString(_ d: Date) -> String {
        let c = calendar.dateComponents([.hour, .minute], from: d)
        return String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
    }

    /// The UTC calendar the pickers must use (so what they show is the
    /// value's own wall-clock day/time).
    public static var pickerTimeZone: TimeZone { TimeZone(identifier: "UTC")! }
    public static var pickerCalendar: Calendar { calendar }
}
