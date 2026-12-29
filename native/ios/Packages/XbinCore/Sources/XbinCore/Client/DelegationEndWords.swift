import Foundation

// An end of the person's sessions their workspace agent asks for (D321; the
// app's since D325; docs/protocol/delegation.md §The person's open
// sessions) — a port of the web chrome's /vendor/agent-end-words.js, held to
// it by the vectors native/tools/delegation-words.mjs --end-words makes
// (end-words.json; DelegationEndWordsTests).
//
// The rule the sheet keeps: every session xbind previews is a line of its
// own, every one ticked; the person may untick some; Allow sends exactly the
// ids still ticked (`end`) and says the sheet showed each one (`knows:
// ["end"]`) — xbind ends nothing for an approve that doesn't. Nothing ticked
// is nothing to allow: no body is made for it.

public enum EndWords {
    /// The approve's word that its sheet showed each session an end names,
    /// as a line the person could untick.
    public static let knowsEnd = "end"

    /// One session an end names, as the sheet draws it.
    public struct Row: Sendable, Equatable, Identifiable {
        public var id: String
        public var tile: String
        /// How many tiles more it has.
        public var more = 0
        /// Where it is, as its line says it.
        public var place: String { more > 0 ? "\(tile) and \(more) more" : tile }
        /// A name a person or a start gave it ("" none) — someone's words:
        /// drawn quoted and revealed.
        public var name: String
        /// Each a fact of its own: when it started, when it was last active,
        /// and for a coding agent whether it works or waits for you.
        public var parts: [String]
        /// "Terminal", or the coding agent's session ("Claude Code session").
        public var kind: String
        /// "opened by another agent", or "".
        public var by: String
    }

    /// The sessions an end's request names, as xbind previews them
    /// (`preview.end.sessions`), in its order (the web's endRows).
    public static func rows(_ r: DelegateRequest, zone: TimeZone = .current) -> [Row] {
        let list = r.preview["end"]?["sessions"]?.arrayValue ?? []
        return list.map { o in
            func at(_ v: JSONValue?) -> String { DelegateTime.date(v).map { DelegationWords.clock($0, zone: zone) } ?? "" }
            let agent = o["kind"]?.stringValue == "agent"
            var parts: [String] = []
            let started = at(o["started"]), last = at(o["lastIO"])
            if !started.isEmpty { parts.append("started \(started)") }
            if !last.isEmpty { parts.append(agent ? "last active \(last)" : "last input or output \(last)") }
            if agent { parts.append(StartWords.truthy(o["waits"]) ? "waits for you" : StartWords.truthy(o["working"]) ? "working" : "idle") }
            let provider = nonEmpty(o["providerName"]?.stringValue) ?? nonEmpty(o["provider"]?.stringValue) ?? "Coding agent"
            return Row(id: o["id"]?.stringValue ?? "", tile: o["tile"]?.stringValue ?? "", more: max(0, (o["tiles"]?.arrayValue?.count ?? 0) - 1), name: o["name"]?.stringValue ?? "", parts: parts,
                       kind: agent ? "\(provider) session" : "Terminal",
                       by: o["by"]?.stringValue == "another agent" ? "opened by another agent" : "")
        }
    }

    /// An end's request as a row of Needs you, a card's line (the web's endTitle).
    public static func title(_ r: DelegateRequest) -> String {
        let rows = rows(r)
        if rows.count == 1 {
            let t = DelegationWords.lastOf(rows[0].tile)
            let kind = rows[0].kind == "Terminal" ? "terminal" : rows[0].kind
            return rows[0].more > 0 ? "End your \(kind) on \(SeveralWords.count(rows[0].more + 1))" : "End your \(kind) in \(t.isEmpty ? "a tile" : t)"
        }
        return "End \(rows.count) of your sessions"
    }

    /// The sheet's heading: "Your agent wants to end **2 of your sessions**".
    public static func heading(_ r: DelegateRequest) -> ApprovalHeading {
        let n = rows(r).count
        return ApprovalHeading(before: "Your agent wants to end ", strong: n == 1 ? "one of your sessions" : "\(n) of your sessions", after: "")
    }

    /// Allow's words on an end's sheet, for the `n` sessions ticked.
    public static func label(_ n: Int) -> String { n == 1 ? "End 1 session" : "End \(n) sessions" }

    /// The sheet's fixed words.
    public static let group = "Sessions to end"
    public static let fact = "They stop for good, with their processes; transcripts stay in History"
    public static let none = "Tick a session, or deny the request"

    /// The ids still ticked, in the request's order: every session but the
    /// ones in `kept` (the person unticked them).
    public static func ticked(_ r: DelegateRequest, kept: Set<String>) -> [String] {
        rows(r).map(\.id).filter { !kept.contains($0) }
    }

    /// What the sheet's Allow sends: `{grant: "once", knows: ["end"], end:
    /// [the ids still ticked]}` — exactly those, never more than the request
    /// names, every one of them only while it is ticked. nil when nothing is
    /// ticked (no approval: the person denies instead) or `r` is no end.
    public static func approveBody(_ r: DelegateRequest, kept: Set<String>) -> JSONValue? {
        guard r.kind == .end else { return nil }
        let ids = ticked(r, kept: kept)
        guard !ids.isEmpty else { return nil }
        var o = DelegationWords.approveBody(r).objectValue ?? [:]
        o["end"] = .array(ids.map { .string($0) })
        return StartWords.sheetBody(r, pick: nil, onScreen: "", base: .object(o))
    }

    /// A decided end's sessions as its person left them (xbind's `ticked`:
    /// empty for every one) — the rest they kept.
    public static func keptOf(_ r: DelegateRequest) -> Set<String> {
        guard !r.ticked.isEmpty else { return [] }
        return Set(rows(r).map(\.id)).subtracting(r.ticked)
    }

    private static func nonEmpty(_ s: String?) -> String? { (s ?? "").isEmpty ? nil : s }
}
