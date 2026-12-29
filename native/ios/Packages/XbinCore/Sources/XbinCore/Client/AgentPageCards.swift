import Foundation

// The workspace agent's own record of what it asked for: its page's cards
// (the sealed backend's `GET /ws/sessions/{id}/cards`,
// builtin-templates/agent/API.md §Workspace mode), which the app reads with
// the person's session beside xbind's own reading (D325). Two things there
// are the backend's alone and the web page draws them on a card: what came
// of a request (`result` — an end of the person's sessions says which ended,
// which were kept, which were gone or working, D321) and when the person
// dismissed a plan's failure mark (`dismissedMs`, D318 — the person's own
// Dismiss, `POST /ws/sessions/{id}/requests/{rid}/dismiss`). Neither decides
// anything: a card is drawn from xbind's request or change set as ever, and
// these are added to it.
//
// The view names a card by xbind's id alone (a `request` node), so the
// backend's row is found by that id (`ref`): first in the conversation whose
// current handle is the one xbind recorded on the request (`session`; a
// session owns one handle, made again after a day unused), then in the
// others, a bounded number of reads.
//
// The words are a port of the template's ws/words.js (planLines and the
// Dismiss of requestCard), held to it by the vectors
// native/tools/delegation-words.mjs --end-words makes (`page` in end-words.json;
// AgentPageCardsTests).

/// One of the agent's conversations as its backend lists them (`GET
/// /ws/sessions`): its id — the conversation's — and xbind's handle for it.
public struct PageSession: Sendable, Equatable {
    public var id: Int
    public var handle: String
    public var archived: Bool

    public init(id: Int, handle: String, archived: Bool = false) {
        self.id = id
        self.handle = handle
        self.archived = archived
    }
}

/// One request row of a conversation's cards, as the backend answers it.
public struct PageCard: Sendable, Equatable {
    /// The backend's own id for the row (`{rid}` of its routes).
    public var id: Int
    /// The conversation the row is in (`{id}` of its routes).
    public var conversation: Int
    public var kind: String
    /// xbind's request or change set id.
    public var ref: String
    public var state: String
    /// What came of it, in the backend's words ("" nothing yet).
    public var result: String
    /// When its person dismissed the card (ms; 0: never).
    public var dismissedMs: Int64
    /// A plan's templates as xbind listed them when it was proposed —
    /// template id → its title (its lines' `templateName`, D337): what the
    /// rows name a template by. Words only; nothing is decided by them.
    public var templates: [String: String]

    public init(id: Int, conversation: Int, kind: String = "", ref: String = "", state: String = "", result: String = "", dismissedMs: Int64 = 0,
                templates: [String: String] = [:]) {
        self.id = id
        self.conversation = conversation
        self.kind = kind
        self.ref = ref
        self.state = state
        self.result = result
        self.dismissedMs = dismissedMs
        self.templates = templates
    }
}

/// A tile agent the workspace agent started, as its record keeps it (the
/// cards' `agents`): only what xbind's directory doesn't say — that the
/// agent ended it itself, and when (D321); its failed turns and what
/// resolved each (D334).
public struct PageAgent: Sendable, Equatable {
    /// xbind's session id.
    public var session: String
    public var status: String
    /// "agent": the workspace agent ended it (session_end); "" else.
    public var endedBy: String
    public var endedMs: Int64
    /// The backend's own id for the row (the update lines name it: "tile agent #3").
    public var id: Int64
    /// The conversation whose cards hold it (0: not known).
    public var conversation: Int
    /// Its failures, newest first (none for a row from before them).
    public var failures: [PageFailure]

    public init(session: String, status: String = "", endedBy: String = "", endedMs: Int64 = 0, id: Int64 = 0, conversation: Int = 0, failures: [PageFailure] = []) {
        self.session = session
        self.status = status
        self.endedBy = endedBy
        self.endedMs = endedMs
        self.id = id
        self.conversation = conversation
        self.failures = failures
    }
}

/// One failed turn of a tile agent, as its record keeps it (the cards'
/// `agents[].failures`, D334): when, the error as read then, the update that
/// told the conversation of it, and when and how a later turn resolved it.
public struct PageFailure: Sendable, Equatable, Identifiable {
    public var id: Int64
    public var turn: Int
    public var atMs: Int64
    public var error: String
    public var msgId: Int64
    /// 0 while it stands.
    public var resolvedMs: Int64
    /// preset | message | person | resume | "" (resolved, who not known).
    public var resolvedBy: String

    public init(id: Int64, turn: Int = 0, atMs: Int64 = 0, error: String = "", msgId: Int64 = 0, resolvedMs: Int64 = 0, resolvedBy: String = "") {
        self.id = id
        self.turn = turn
        self.atMs = atMs
        self.error = error
        self.msgId = msgId
        self.resolvedMs = resolvedMs
        self.resolvedBy = resolvedBy
    }

    public init(json f: JSONValue) {
        self.init(id: f["id"]?.intValue ?? 0, turn: Int(f["turn"]?.intValue ?? 0), atMs: f["atMs"]?.intValue ?? 0, error: f["error"]?.stringValue ?? "",
                  msgId: f["msgId"]?.intValue ?? 0, resolvedMs: f["resolvedMs"]?.intValue ?? 0, resolvedBy: f["resolvedBy"]?.stringValue ?? "")
    }
}

public enum PageCards {
    /// The most conversations one lookup reads the cards of.
    public static let maxReads = 24

    /// `GET /ws/sessions`'s sessions.
    public static func sessions(_ json: JSONValue?) -> [PageSession] {
        (json?["sessions"]?.arrayValue ?? []).compactMap { s in
            guard let id = s["id"]?.intValue, id > 0 else { return nil }
            let archived = (s["archivedAt"]?.intValue ?? 0) > 0 || !(s["archivedAt"]?.stringValue ?? "").isEmpty
            return PageSession(id: Int(id), handle: s["handle"]?.stringValue ?? "", archived: archived)
        }
    }

    /// `GET /ws/sessions/{id}/cards`'s request rows that name an xbind id.
    public static func cards(_ json: JSONValue?, conversation: Int) -> [PageCard] {
        (json?["requests"]?.arrayValue ?? []).compactMap { q in
            guard let id = q["id"]?.intValue, id > 0, let ref = q["ref"]?.stringValue, !ref.isEmpty else { return nil }
            var templates: [String: String] = [:]
            for l in q["lines"]?.arrayValue ?? [] {
                if let id = l["args"]?["template"]?.stringValue, let name = l["templateName"]?.stringValue, !id.isEmpty, !name.isEmpty { templates[id] = name }
            }
            return PageCard(id: Int(id), conversation: conversation, kind: q["kind"]?.stringValue ?? "", ref: ref,
                            state: q["state"]?.stringValue ?? "", result: q["result"]?.stringValue ?? "",
                            dismissedMs: q["dismissedMs"]?.intValue ?? 0, templates: templates)
        }
    }

    /// `GET /ws/sessions/{id}/cards`'s tile agents that have a session —
    /// of conversation `conversation` (0: not said).
    public static func agents(_ json: JSONValue?, conversation: Int = 0) -> [PageAgent] {
        (json?["agents"]?.arrayValue ?? []).compactMap { a in
            guard let s = a["session"]?.stringValue, !s.isEmpty else { return nil }
            return PageAgent(session: s, status: a["status"]?.stringValue ?? "", endedBy: a["endedBy"]?.stringValue ?? "", endedMs: a["endedMs"]?.intValue ?? 0,
                             id: a["id"]?.intValue ?? 0, conversation: conversation, failures: (a["failures"]?.arrayValue ?? []).map(PageFailure.init(json:)))
        }
    }

    /// The conversations to read for a card xbind recorded `handle` on: the
    /// one whose handle it is, then the open ones, then the archived ones —
    /// each once, at most ``maxReads``.
    public static func lookOrder(_ sessions: [PageSession], handle: String) -> [Int] {
        let mine = sessions.filter { !handle.isEmpty && $0.handle == handle }
        let rest = sessions.filter { handle.isEmpty || $0.handle != handle }
        var seen = Set<Int>(), out: [Int] = []
        for s in mine + rest.filter({ !$0.archived }) + rest.filter(\.archived) where seen.insert(s.id).inserted { out.append(s.id) }
        return Array(out.prefix(maxReads))
    }
}

/// The backend's routes the app reads and sends, under the holder's API —
/// nil for a holder path that isn't one.
public enum PageRoute {
    static func base(_ holder: String) -> String? {
        let parts = holder.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        guard !parts.isEmpty, parts.allSatisfy({ !$0.isEmpty && $0 != "." && $0 != ".." && $0.range(of: "^[A-Za-z0-9._-]{1,128}$", options: .regularExpression) != nil })
        else { return nil }
        return "/api/" + parts.joined(separator: "/")
    }

    public static func sessions(holder: String) -> APIRequest? { base(holder).map { APIRequest("GET", "\($0)/ws/sessions") } }
    public static func cards(holder: String, conversation: Int) -> APIRequest? {
        guard conversation > 0 else { return nil }
        return base(holder).map { APIRequest("GET", "\($0)/ws/sessions/\(conversation)/cards") }
    }
    /// The person's Dismiss of a decided card that kept a failure mark (D318).
    public static func dismiss(holder: String, _ card: PageCard) -> APIRequest? {
        guard card.conversation > 0, card.id > 0 else { return nil }
        return base(holder).map { .json("POST", "\($0)/ws/sessions/\(card.conversation)/requests/\(card.id)/dismiss", .object([:])) }
    }
}

/// What a decided plan's card says of its lines and its failure mark (the
/// template's ws/words.js planLines and requestCard).
public enum PageWords {
    public static let dismiss = "Dismiss"
    public static let dismissed = "Dismissed"
    /// A decided plan's line whose provider the person changed on xbin's review (D280).
    public static let picked = "changed by your person"
    /// Under a plan's card that kept a failure mark.
    public static let todo = "The lines after it were skipped: open it to see why"

    /// One line of a decided plan, as its card lists it.
    public struct Line: Sendable, Equatable, Identifiable {
        public var n: Int
        /// xbind's sentence for the line.
        public var text: String
        public var result: String
        /// An icon of the vocabulary, a tone ("", ok, warn, bad) and the outcome's word.
        public var glyph: String
        public var tone: String
        public var word: String
        /// ``PageWords/picked`` for a line whose provider the person changed, "" else.
        public var picked: String
        /// xbind's words for why it wasn't applied ("" none).
        public var note: String
        /// It failed, went stale or was skipped: the card's failure mark.
        public var open: Bool
        public var id: Int { n }
    }

    private static let lineWord: [String: (String, String, String)] = [
        "applied": ("check", "ok", "applied"), "rejected": ("xmark", "", "left out"), "failed": ("error", "bad", "failed"),
        "stale": ("error", "bad", "not applied: it changed after you saw it"), "skipped": ("xmark", "warn", "skipped"), "asked": ("clock", "", "sent to an admin"),
        "lapsed": ("clock", "", "lapsed, never applied"), "cancelled": ("xmark", "", "cancelled, never applied"),
    ]

    /// Lines in the backend's shape (`{n, kind, line, result, error,
    /// needsAdmin, blocked, waits, picked}`) as the card lists them.
    public static func planLines(_ lines: [JSONValue]) -> [Line] {
        lines.map { l in
            let result = l["result"]?.stringValue ?? ""
            let (glyph, tone, word): (String, String, String)
            if result == "waiting" {
                let w = l["waits"]?.stringValue ?? ""
                (glyph, tone, word) = ("clock", "warn", "waits for \(w.isEmpty ? "its tile" : w)")
            } else if let x = lineWord[result] {
                (glyph, tone, word) = x
            } else if StartWords.truthy(l["needsAdmin"]) {
                (glyph, tone, word) = ("lock", "warn", "needs an admin")
            } else if StartWords.truthy(l["blocked"]) || result == "blocked" {
                (glyph, tone, word) = ("lock", "warn", "can’t be applied")
            } else {
                (glyph, tone, word) = ("xmark", "", result.isEmpty ? "not applied" : result)
            }
            let line = l["line"]?.stringValue ?? "", kind = l["kind"]?.stringValue ?? ""
            return Line(n: Int(l["n"]?.intValue ?? 0), text: line.isEmpty ? kind : line, result: result, glyph: glyph, tone: tone, word: word,
                        picked: StartWords.truthy(l["picked"]) ? picked : "",
                        note: ["failed", "stale", "lapsed", "cancelled"].contains(result) ? l["error"]?.stringValue ?? "" : "",
                        open: ["failed", "stale", "skipped"].contains(result))
        }
    }

    /// A change set's items in the backend's shape, as it keeps a decided
    /// plan's lines (ws_tools_plan.go wsPlanLines): the card is drawn from
    /// xbind's own reading of the set, in the same words — with the parts a
    /// row is drawn from (D337): the args a row draws, a start's coding agent
    /// and mode, a waiting line's role and held sentence, and a template's
    /// title from `templates` (the agent's record, ``PageCard/templates``).
    public static func lines(of c: AdminChangeSet, templates: [String: String] = [:]) -> [JSONValue] {
        c.items.map { it in
            var o: [String: JSONValue] = ["n": .int(Int64(it.n)), "kind": .string(it.kind), "line": .string(it.line)]
            if !it.result.isEmpty { o["result"] = .string(it.result) }
            if !it.error.isEmpty { o["error"] = .string(it.error) }
            if it.needsAdmin { o["needsAdmin"] = true }
            if !it.blocked.isEmpty { o["blocked"] = true }
            if it.picked { o["picked"] = true }
            if !it.waitOn.isEmpty || !it.waitTile.isEmpty {
                // (as the backend's wsWaitsFor says it: a slot wait, D279; a both-ends wait, D336)
                switch it.waitOn {
                case "slot": o["waits"] = .string("\(it.waitComponent) to declare its \(it.waitSlot) slot")
                case "both": o["waits"] = .string("\(it.waitComponent) to declare its \(it.waitSlot) slot and \(it.waitTile) to provide \(it.waitService)")
                default: o["waits"] = .string("\(it.waitTile) to provide \(it.waitService)")
                }
                if !it.waitRole.isEmpty { o["role"] = .string(it.waitRole) }
                if !it.waitHeld.isEmpty { o["held"] = .string(it.waitHeld) }
            }
            if let a = rowArgs(it.args) {
                o["args"] = a
                if it.kind == "tile.create", let id = a["template"]?.stringValue, let name = templates[id], !name.isEmpty { o["templateName"] = .string(name) }
            }
            if it.kind == "agent.start", let st = it.start, !(st["provider"]?.stringValue ?? "").isEmpty || !(st["providerName"]?.stringValue ?? "").isEmpty {
                var s: [String: JSONValue] = [:]
                for k in ["provider", "providerName", "mode", "model"] { if let v = st[k]?.stringValue, !v.isEmpty { s[k] = .string(v) } }
                if let asks = st["asks"]?.boolValue { s["asks"] = .bool(asks) }
                let on = SeveralWords.tiles(start: st)
                if !on.isEmpty { s["tiles"] = .array(on.map { .string($0.tile) }) }
                o["start"] = .object(s)
            }
            return .object(o)
        }
    }

    /// The arguments of a line its row draws (the backend's wsLineArgKeys):
    /// a string up to 200 bytes, a flag, a list of up to 32 such strings — a
    /// longer one left out, never cut. nil: none of them.
    static let rowArgKeys = ["template", "path", "owner", "tile", "harness", "mode", "component", "slot", "provider", "providers", "host", "zone", "listen", "add"]
    static func rowArgs(_ args: JSONValue?) -> JSONValue? {
        guard let a = args?.objectValue else { return nil }
        var out: [String: JSONValue] = [:]
        let short: (JSONValue) -> String? = { v in v.stringValue.flatMap { $0.utf8.count <= 200 ? $0 : nil } }
        for k in rowArgKeys {
            guard let v = a[k] else { continue }
            if let s = short(v) {
                out[k] = .string(s)
            } else if let b = v.boolValue {
                out[k] = .bool(b)
            } else if let list = v.arrayValue, list.count <= 32 {
                let ok = list.compactMap(short)
                if ok.count == list.count { out[k] = .array(ok.map { .string($0) }) }
            }
        }
        return out.isEmpty ? nil : .object(out)
    }

    /// A decided plan's card: its lines; with a line failed, stale or
    /// skipped, the failure mark (tone bad, the error glyph, ``todo``) and
    /// Dismiss — until its person dismissed it (`dismissedMs`): then the
    /// quiet record, every line's outcome still there, "Dismissed" and the time.
    public struct PlanCard: Sendable, Equatable {
        public var lines: [Line]
        /// The same lines as the rows of its table (D337).
        public var rows: [Row] = []
        public var glyph: String
        public var tone: String
        public var todo: String
        public var dismiss: Bool
        public var dismissed: String
        public var dismissedAt: String
    }

    /// A tile agent its workspace agent ended itself (session_end, D321), as
    /// the page's card says it: a quiet glyph and "ended by your agent at
    /// 14:02" — nil for any other (xbind's own words stand).
    public static func endedByAgent(_ a: PageAgent, zone: TimeZone = .current) -> (glyph: String, word: String, tone: String)? {
        guard a.status == "ended", a.endedBy == "agent" else { return nil }
        let at = a.endedMs > 0 ? " at \(DelegationWords.clock(Date(timeIntervalSince1970: Double(a.endedMs) / 1000), zone: zone))" : ""
        return ("minus", "ended by your agent\(at)", "")
    }

    public static func planCard(lines raw: [JSONValue], dismissedMs: Int64, zone: TimeZone = .current) -> PlanCard {
        let lines = planLines(raw)
        let rows = rows(raw)
        let open = lines.contains(where: \.open)
        if open, dismissedMs > 0 {
            let at = DelegationWords.clock(Date(timeIntervalSince1970: Double(dismissedMs) / 1000), zone: zone)
            return PlanCard(lines: lines, rows: rows, glyph: "shield", tone: "", todo: "", dismiss: false, dismissed: dismissed, dismissedAt: at)
        }
        if open { return PlanCard(lines: lines, rows: rows, glyph: "error", tone: "bad", todo: todo, dismiss: true, dismissed: "", dismissedAt: "") }
        return PlanCard(lines: lines, rows: rows, glyph: "shield", tone: "", todo: "", dismiss: false, dismissed: "", dismissedAt: "")
    }
}
