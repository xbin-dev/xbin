import Foundation

/// D334's words the app shows: the workspace agent's Preferences switch
/// *Let my agent send its tile agents on after a failure* (`nudge` of the
/// person's agent preferences, GET/PUT /api/xbin/agent/prefs; absent: on),
/// a tile agent's failures on its card with their marks — **Resolved** with
/// when and how, **Not resolved** while one stands — and the person's log's
/// sentence for a preset its agent sent.
///
/// A port of web/agent-prefs.js (`NUDGE`, `nudgeOn`, `nudgePatch`), the
/// template's ws/words.js (`failureMark`, `failureLines`, `RESOLVED_BY`,
/// `updateMarks`, `updateMark`) and web/agent-chrome-words.js (`did` of a
/// preset's row), held to them by `Resources/nudge-words.json` (`node
/// native/tools/nudge-words.mjs`; `make js-test` fails while that is stale,
/// `swift test` while this differs).
public enum AgentNudgeWords {
    // MARK: The Preferences switch

    public static let title = "Tile agents after a failure"
    public static let label = "Let my agent send its tile agents on after a failure"
    public static let line = "With xbin’s own words, never its own: continue after an error that passed, or say where it stands. At most twice in a row; if the error comes back, it tells you."

    /// Whether the switch is on: absent (never set) and true are on.
    public static func on(_ prefs: JSONValue?) -> Bool {
        if case .bool(false)? = prefs?["nudge"] { return false }
        return true
    }

    /// The merge patch that saves the switch, or nil when it changes
    /// nothing: off is kept as false, on as never set (null).
    public static func patch(_ prefs: JSONValue?, on next: Bool) -> JSONValue? {
        guard next != on(prefs) else { return nil }
        return .object(["nudge": next ? .null : .bool(false)])
    }

    // MARK: A tile agent's failures

    /// How a failure was resolved, in the mark's words (a record's `resolvedBy`).
    public static let resolvedBy: [String: String] = [
        "preset": "sent on by your agent with xbin’s words",
        "message": "sent on by your agent’s message",
        "person": "sent on by you",
        "resume": "continued in a new session",
    ]
    /// The card lists the failures that stand and those resolved within a
    /// day, newest first, at most three.
    public static let recentMs: Int64 = 24 * 3600 * 1000
    public static let maxLines = 3

    public struct Mark: Sendable, Equatable {
        public var resolved: Bool
        public var word: String
        /// ok | bad
        public var tone: String
        /// When it was resolved ("" while it stands).
        public var at: String
        /// How ("" while it stands, or when its backend couldn't tell who).
        public var how: String
    }

    public struct Line: Sendable, Equatable, Identifiable {
        public var id: Int64
        /// When it failed.
        public var when: String
        /// The error as it was read then.
        public var error: String
        public var mark: Mark
    }

    /// The mark a failure record wears: "Resolved" in the ok tone with the
    /// time and how, or "Not resolved" in the bad tone while it stands.
    public static func mark(_ f: PageFailure, zone: TimeZone = .current) -> Mark {
        guard f.resolvedMs > 0 else { return Mark(resolved: false, word: "Not resolved", tone: "bad", at: "", how: "") }
        return Mark(resolved: true, word: "Resolved", tone: "ok", at: clock(f.resolvedMs, zone), how: resolvedBy[f.resolvedBy] ?? "")
    }

    /// The lines a tile agent's card shows under its state, newest first: a
    /// card whose state is "failed" says its newest failure itself, which
    /// then has no line while it stands; a row from before the records has
    /// none.
    public static func lines(_ a: PageAgent, now: Date = Date(), zone: TimeZone = .current) -> [Line] {
        let nowMs = Int64((now.timeIntervalSince1970 * 1000).rounded())
        var out: [Line] = []
        for (i, f) in a.failures.enumerated() {
            if out.count >= maxLines { break }
            if f.resolvedMs == 0, i == 0, a.status == "failed" { continue }
            if f.resolvedMs > 0, nowMs - f.resolvedMs > recentMs { continue }
            out.append(Line(id: f.id, when: clock(f.atMs, zone), error: f.error, mark: mark(f, zone: zone)))
        }
        return out
    }

    /// The marks of the updates that told the conversation of a failure, by
    /// the update's message id: the line about tile agent `agent` carries it.
    public static func updateMarks(_ agents: [(id: Int64, failures: [PageFailure])], zone: TimeZone = .current) -> [Int64: [(agent: Int64, mark: Mark)]] {
        var out: [Int64: [(agent: Int64, mark: Mark)]] = [:]
        for a in agents {
            for f in a.failures where f.msgId > 0 { out[f.msgId, default: []].append((a.id, mark(f, zone: zone))) }
        }
        return out
    }

    /// The one mark an update's folded line wears: one that stands first, else the first.
    public static func updateMark(_ marks: [(agent: Int64, mark: Mark)]) -> Mark? {
        marks.first(where: { !$0.mark.resolved })?.mark ?? marks.first?.mark
    }

    private static func clock(_ ms: Int64, _ zone: TimeZone) -> String {
        ms > 0 ? DelegationWords.clock(Date(timeIntervalSince1970: Double(ms) / 1000), zone: zone) : ""
    }

    // MARK: The person's log

    /// A preset's row (POST /api/xbin/delegate/term-sessions/<id>/nudge).
    public static func isNudge(_ path: String) -> Bool {
        let prefix = "/api/xbin/delegate/term-sessions/", suffix = "/nudge"
        guard path.hasPrefix(prefix), path.hasSuffix(suffix), path.count > prefix.count + suffix.count else { return false }
        return !path.dropFirst(prefix.count).dropLast(suffix.count).contains("/")
    }

    /// The log's sentence for a preset ("… in " and the tile after it).
    public static func did(_ preset: String) -> String { "Sent a tile agent on with xbin’s \(preset.isEmpty ? "preset" : preset) words in " }
    public static let didDetail = "without asking you: none of your agent’s own words went"
}
