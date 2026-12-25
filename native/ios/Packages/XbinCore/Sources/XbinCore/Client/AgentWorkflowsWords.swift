import Foundation

/// The person's settings for workflows (D411, D418): whether xbin Agent, in a tile
/// and as their workspace agent, may write a script that runs many agents
/// of its own — `workflows` of the person's agent preferences (GET/PUT
/// /api/xbin/agent/prefs), "on" | "off", on unless they turned it off — and
/// past how many tokens one is marked as large, and past how many it starts
/// no more agents (`workflowTokens`: {warn, max}).
///
/// A port of web/workflow-words.js, held to it by
/// `Resources/workflow-words.json` (`node native/tools/workflow-words.mjs`;
/// `make js-test` fails while that is stale, `swift test` while this
/// differs).
public enum AgentWorkflowsWords {
    public static let name = "Let xbin Agent run workflows"
    public static let about = "Up to 200 agents a workflow"
    /// What a workflow is, on demand (the web's tip).
    public static let tip = "For a large task it writes a script that runs many agents, 8 at a time. Your workspace agent follows this too."
    public static let unit = "tokens"
    /// What is said of a figure that can't be saved.
    public static let range = "From 1,000 to 1,000,000,000 tokens"

    /// The two figures for the tokens of one workflow.
    public enum Tokens: String, CaseIterable, Sendable {
        case warn, max
        public var name: String { self == .warn ? "Warn past" : "Stop past" }
        /// What holds while nothing is set.
        public var none: String { self == .warn ? "3,000,000" : "no limit" }
        public var tip: String {
            self == .warn ? "A workflow that spends more is marked as large and goes on. Output and uncached input count."
                : "A workflow that spends more starts no more agents. Those at work finish."
        }
    }

    /// The xbind knows the switch: its answer has the key. One that doesn't
    /// say it has no such switch, and the app shows none.
    public static func known(_ prefs: JSONValue?) -> Bool { prefs?["workflows"] != nil }

    /// Whether the switch is on: only "off" (and false) is off.
    public static func on(_ prefs: JSONValue?) -> Bool {
        switch prefs?["workflows"] {
        case .string("off")?, .bool(false)?: return false
        default: return true
        }
    }

    /// The merge patch that saves the switch, or nil when it changes
    /// nothing: off is kept as "off", on as never set (null).
    public static func patch(_ prefs: JSONValue?, on next: Bool) -> JSONValue? {
        guard next != on(prefs) else { return nil }
        return .object(["workflows": next ? .null : .string("off")])
    }

    // MARK: a workflow's tokens (D418)

    /// What the person set, as its field shows it: "5,000,000", "" for nothing.
    public static func set(_ prefs: JSONValue?, _ key: Tokens) -> String {
        guard let n = prefs?["workflowTokens"]?[key.rawValue]?.intValue, n > 0 else { return "" }
        return grouped(n)
    }

    /// A field's text as a number of tokens: "5000000", "5,000,000", "5M",
    /// "500k"; 0 for an empty one (nothing set), nil for what is none or is
    /// out of range.
    public static func read(_ text: String) -> Int64? {
        var t = text.filter { !$0.isWhitespace && $0 != "," && $0 != "_" }.lowercased()
        if t.isEmpty { return text.allSatisfy(\.isWhitespace) ? 0 : nil }
        let zeros = t.hasSuffix("m") ? 6 : t.hasSuffix("k") ? 3 : 0
        if zeros > 0 { t.removeLast() }
        let parts = t.split(separator: ".", omittingEmptySubsequences: false)
        func digits(_ s: Substring, _ most: Int) -> Bool { (1...most).contains(s.count) && s.allSatisfy { $0.isASCII && $0.isNumber } }
        guard let whole = parts.first, digits(whole, 12), parts.count == 1 || (parts.count == 2 && zeros > 0 && digits(parts[1], 3)) else { return nil }
        let part = parts.count == 2 ? String(parts[1]) : ""
        guard let n = Int64(whole + part + String(repeating: "0", count: zeros - part.count)), (1000...1_000_000_000).contains(n) else { return nil }
        return n
    }

    /// The merge patch that saves n (0: never set), or nil when it changes nothing.
    public static func patch(_ prefs: JSONValue?, _ key: Tokens, _ n: Int64) -> JSONValue? {
        guard set(prefs, key) != (n > 0 ? grouped(n) : "") else { return nil }
        return .object(["workflowTokens": .object([key.rawValue: n > 0 ? .int(n) : .null])])
    }

    private static func grouped(_ n: Int64) -> String {
        var out = ""
        for (i, c) in String(n).reversed().enumerated() {
            if i > 0, i % 3 == 0 { out.append(",") }
            out.append(c)
        }
        return String(out.reversed())
    }
}
