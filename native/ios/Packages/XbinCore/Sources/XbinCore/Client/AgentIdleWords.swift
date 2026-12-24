import Foundation

/// The workspace agent's "Summarise a conversation after it has rested"
/// preference (D327): after how long at rest it folds a conversation's
/// older turns into the summary it works from — `idleCompact` of the
/// person's agent preferences (GET/PUT /api/xbin/agent/prefs; absent: six
/// hours). Its words, choices and rules are a port of web/agent-prefs.js
/// (`IDLE`, `idleMs`, `idleSpan`, `idleChoice`, `idlePatch`), held to it by
/// `Resources/idle-words.json` (`node native/tools/idle-words.mjs`;
/// `make js-test` fails while that is stale, `swift test` while this
/// differs). Same words, same choices, same order on the web and here.
public enum AgentIdleWords {
    public static let title = "Summarise a conversation after it has rested"
    /// On demand, beside its name.
    public static let tip = "Your agent then works from a summary of the older turns; they stay readable, dimmed. It happens when you next open or message the conversation."

    public struct Option: Sendable, Equatable, Identifiable {
        public let value: String
        public let name: String
        /// A value set through the API that is none of the choices.
        public let custom: Bool
        public var id: String { value }

        public init(value: String, name: String, custom: Bool = false) {
            self.value = value
            self.name = name
            self.custom = custom
        }
    }

    /// In this order, everywhere.
    public static let choices: [Option] = [
        Option(value: "1h", name: "1 hour"),
        Option(value: "6h", name: "6 hours (default)"),
        Option(value: "1d", name: "1 day"),
        Option(value: "7d", name: "1 week"),
        Option(value: "off", name: "Never"),
    ]

    /// What an absent preference means.
    public static let unset = "6h"

    public static func custom(_ span: String) -> String { "\(span) (set through the API)" }

    private static let minute: Int64 = 60_000, hour: Int64 = 3_600_000, day: Int64 = 86_400_000
    private static let units: [(String, Double)] = [("ns", 1e-6), ("us", 1e-3), ("µs", 1e-3), ("ms", 1), ("s", 1000), ("m", 60_000), ("h", 3_600_000)]

    /// What the engine reads `v` as (its parseIdleAfter: "6h", "90m",
    /// "1h30m", "2d", "1.5d"; "off", "0" or "never" → 0), in milliseconds;
    /// nil for what it wouldn't take, and for "" (unset).
    public static func ms(_ v: String?) -> Int64? {
        var s = (v ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        if s.hasPrefix("+") { s.removeFirst() }
        if s == "off" || s == "0" || s == "never" { return 0 }
        guard !s.isEmpty else { return nil }
        var total: Double
        if s.hasSuffix("d"), s.dropLast().allSatisfy({ $0.isASCII && ($0.isNumber || $0 == ".") }), !s.dropLast().isEmpty {
            guard let n = Double(String(s.dropLast())), n.isFinite else { return nil }
            total = n * Double(day)
        } else {
            total = 0
            var rest = Substring(s)
            while !rest.isEmpty {
                let num = rest.prefix { $0.isASCII && ($0.isNumber || $0 == ".") }
                guard !num.isEmpty else { return nil }
                rest = rest.dropFirst(num.count)
                guard let unit = units.first(where: { rest.hasPrefix($0.0) }) else { return nil }
                rest = rest.dropFirst(unit.0.count)
                guard wellFormed(num), let n = Double(String(num)) else { return nil }
                total += n * unit.1
            }
        }
        guard total >= Double(minute), total <= Double(366 * day) else { return nil }
        return Int64(total.rounded())
    }

    /// A number as Go's duration and JavaScript's Number both read it:
    /// digits with at most one point, or a point and digits.
    private static func wellFormed(_ n: Substring) -> Bool {
        let parts = n.split(separator: ".", omittingEmptySubsequences: false)
        switch parts.count {
        case 1: return !parts[0].isEmpty
        case 2: return !parts[0].isEmpty || !parts[1].isEmpty
        default: return false
        }
    }

    /// A duration in words: whole days, else whole hours, else minutes.
    public static func span(_ ms: Int64) -> String {
        func say(_ n: Int64, _ w: String) -> String { "\(n) \(w)\(n == 1 ? "" : "s")" }
        if ms % day == 0 { return say(ms / day, "day") }
        if ms % hour == 0 { return say(ms / hour, "hour") }
        return say(Int64((Double(ms) / Double(minute)).rounded()), "minute")
    }

    /// The control: the value shown, its options, and whether a value of the
    /// API's own is one of them.
    public struct Choice: Sendable, Equatable {
        public let value: String
        public let options: [Option]
        public let custom: Bool
    }

    /// The control for `prefs` (the agent preferences as xbind answers
    /// them). Absent: "6 hours (default)"; a value of the same length as a
    /// choice is that choice ("24h": 1 day); any other is one more option,
    /// in its place by length — "90 minutes — set through the API" — kept
    /// until the person picks another.
    public static func choice(_ prefs: JSONValue?) -> Choice {
        let raw = (prefs?["idleCompact"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        var options = choices
        guard !raw.isEmpty else { return Choice(value: unset, options: options, custom: false) }
        let length = ms(raw)
        if let length, let same = options.first(where: { ms($0.value) == length }) {
            return Choice(value: same.value, options: options, custom: false)
        }
        let mine = Option(value: raw, name: custom(length.map(span) ?? raw), custom: true)
        var at = options.count - 1
        if let length, let i = options.firstIndex(where: { $0.value != "off" && (ms($0.value) ?? 0) > length }) { at = i }
        options.insert(mine, at: at)
        return Choice(value: raw, options: options, custom: true)
    }

    /// The merge patch that saves a pick, or nil when it changes nothing
    /// (or isn't one of the control's options).
    public static func patch(_ prefs: JSONValue?, _ value: String) -> JSONValue? {
        let c = choice(prefs)
        guard value != c.value, c.options.contains(where: { $0.value == value }) else { return nil }
        return .object(["idleCompact": .string(value)])
    }
}
