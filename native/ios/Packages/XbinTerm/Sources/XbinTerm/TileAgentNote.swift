import Foundation

// A tile says that a coding agent is working on it (D301): the web's
// <bx-frame> strip (web/frame-agent-note.js) and the app's tile screen say
// the same thing by the same rules. The person's own coding-agent sessions
// on the tile — `GET /api/xbin/term/sessions?cwd=<tile>&compact=1`, kind
// "agent" — patched in place by `term` op `status` events; one state a
// session, the most urgent shown. Everything here is the rule and its
// bookkeeping; the app's model fetches and the strip draws.

/// What the note says of one session (``TileAgentNote/state(status:pending:questions:needsSignin:worked:)``).
public enum AgentNoteState: String, Sendable, CaseIterable {
    /// `needsSignin`: "needs you to sign in", **Sign in**.
    case signin
    /// `waiting_permission`, or a permission or question unanswered: "needs your answer", **Answer**.
    case answer
    /// `error` after it worked: "failed", **Open** — until dismissed.
    case error
    /// `running | starting | cancelling`: "is working on this tile", **Open**.
    case working
    /// `idle` after it worked: "finished", **Open** — for a minute, or until opened or dismissed.
    case finished

    /// The order across sessions: needs you, failed, working, finished.
    public var rank: Int {
        switch self {
        case .signin, .answer: return 4
        case .error: return 3
        case .working: return 2
        case .finished: return 1
        }
    }

    /// It waits for the person (the warning tone; the button is the act).
    public var needsYou: Bool { self == .signin || self == .answer }

    /// The words — the web's, word for word.
    public var words: AgentNoteWords {
        switch self {
        case .working: return AgentNoteWords(word: "is working on this tile", short: "working", button: "Open", verb: "Open", tone: .work)
        case .answer: return AgentNoteWords(word: "needs your answer", short: "needs you", button: "Answer", verb: "Answer", tone: .warn)
        case .signin: return AgentNoteWords(word: "needs you to sign in", short: "sign in", button: "Sign in", verb: "Sign in to", tone: .warn)
        case .error: return AgentNoteWords(word: "failed", short: "failed", button: "Open", verb: "Open", tone: .danger)
        case .finished: return AgentNoteWords(word: "finished", short: "finished", button: "Open", verb: "Open", tone: .ok)
        }
    }
}

/// How the note says a state.
public struct AgentNoteWords: Sendable, Equatable {
    public enum Tone: String, Sendable { case work, warn, danger, ok }

    /// After the name: "is working on this tile".
    public var word: String
    /// The same where there is little room: "working".
    public var short: String
    /// The button: "Open", "Answer", "Sign in".
    public var button: String
    /// The button's spoken verb, before the name: "Sign in to Claude Code on …".
    public var verb: String
    public var tone: Tone
}

public enum TileAgentNote {
    /// Said of a session the person's workspace agent started (origin "agent").
    public static let originWords = "started by your workspace agent"
    /// "finished" leaves by itself after this long.
    public static let finishedFor: TimeInterval = 60
    /// The last line is asked for again at most this often, while a session
    /// works and its tile is seen.
    public static let pollEvery: TimeInterval = 4

    static let busy: Set<String> = ["running", "starting", "cancelling"]
    /// A turn ran: what makes a later idle "finished" (starting alone doesn't count).
    static let ran: Set<String> = ["running", "cancelling", "waiting_permission"]

    /// The tile's sessions, compact, with the ones that have it among their other tiles: `GET` this.
    public static func listPath(tile: String) -> String { TermDirectory.listPath(cwd: tile, several: true) + "&compact=1" }

    /// THE rule (D301), the first that holds. `worked`: since the session
    /// was first seen (or last acknowledged) it was running, cancelling or
    /// waiting for permission, had a request pending, or its turn moved.
    public static func state(status: String, pending: Int, questions: Int, needsSignin: Bool, worked: Bool) -> AgentNoteState? {
        if status == "exited" { return nil }
        if needsSignin { return .signin }
        if status == "waiting_permission" || pending + questions > 0 { return .answer }
        if busy.contains(status) { return .working }
        if status == "error", worked { return .error }
        if status == "idle", worked { return .finished }
        return nil
    }

    /// The rule for a row of the full session list, which keeps no history:
    /// whether it works or waits right now (the badges on Home and the cards).
    public static func state(of e: TermDirectoryEntry) -> AgentNoteState? {
        guard e.kind == .agent else { return nil }
        return state(status: e.status, pending: e.pending, questions: e.questions, needsSignin: e.needsSignin, worked: false)
    }

    /// The coding agent's name: the catalog's, else its id, else "A coding agent".
    public static func name(provider: String, catalog: [String: String]) -> String {
        if let n = catalog[provider], !n.isEmpty { return n }
        return provider.isEmpty ? "A coding agent" : provider
    }

    /// One row of the compact listing (docs/protocol/agents.md `?compact=1`).
    public struct Row: Sendable, Equatable {
        public var id: String
        public var kind: String
        public var provider: String
        public var origin: String
        public var status: String
        public var pending: Int
        public var questions: Int
        public var needsSignin: Bool
        /// nil: the row doesn't say (kept as it was).
        public var turn: Int?
        /// nil: the row doesn't say (another's listing; kept as it was).
        public var last: String?
        /// A sub-agent (D345): the session that started it ("" none).
        public var parent: String = ""
        /// The tiles it is on.
        public var on = SessionTiles("")

        public init(id: String, kind: String = "agent", provider: String = "", origin: String = "", status: String = "",
                    pending: Int = 0, questions: Int = 0, needsSignin: Bool = false, turn: Int? = nil, last: String? = nil) {
            self.id = id; self.kind = kind; self.provider = provider; self.origin = origin; self.status = status
            self.pending = pending; self.questions = questions; self.needsSignin = needsSignin; self.turn = turn; self.last = last
        }
    }

    /// Decodes the compact listing; rows without an id are skipped, wrong
    /// types read as absent. nil: not a list (a failed read — nothing changes).
    public static func decode(_ data: Data) -> [Row]? {
        guard let rows = try? JSONDecoder().decode([Lenient].self, from: data) else { return nil }
        return rows.compactMap(\.row)
    }

    struct Lenient: Decodable {
        var row: Row?
        enum K: String, CodingKey { case id, kind, provider, origin, status, pending, questions, needsSignin, turn, last, parent, cwd, tiles }
        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: K.self)
            func s(_ k: K) -> String? { (try? c.decodeIfPresent(String.self, forKey: k)) ?? nil }
            func i(_ k: K) -> Int? { (try? c.decodeIfPresent(Int.self, forKey: k)) ?? nil }
            guard let id = s(.id), !id.isEmpty else { row = nil; return }
            row = Row(id: id, kind: s(.kind) ?? "", provider: s(.provider) ?? "", origin: s(.origin) ?? "", status: s(.status) ?? "",
                      pending: i(.pending) ?? 0, questions: i(.questions) ?? 0,
                      needsSignin: ((try? c.decodeIfPresent(Bool.self, forKey: .needsSignin)) ?? nil) == true,
                      turn: i(.turn), last: s(.last))
            row?.parent = s(.parent) ?? ""
            row?.on = SessionTiles(s(.cwd) ?? "", ((try? c.decodeIfPresent([String].self, forKey: .tiles)) ?? nil) ?? [])
        }
    }

    /// A `term` `status` event's summary.
    public struct Summary: Sendable, Equatable {
        public var status: String
        public var pending: Int
        public var questions: Int
        public var needsSignin: Bool
        /// nil: the event doesn't say (kept as it was).
        public var turn: Int?

        public init(status: String?, pending: Int?, questions: Int?, needsSignin: Bool?, turn: Int?) {
            self.status = status ?? ""
            self.pending = max(0, pending ?? 0)
            self.questions = max(0, questions ?? 0)
            self.needsSignin = needsSignin == true
            self.turn = turn
        }
    }
}

/// One tile's note: its person's agent sessions as the note knows them, and
/// what it says. A value; the app's model owns one per tile, feeds it the
/// listing and the events, and asks it what to show. Times are the caller's.
public struct TileAgentNoteStore: Sendable, Equatable {
    public struct Session: Sendable, Equatable, Identifiable {
        public var id: String
        public var provider = ""
        public var origin = ""
        public var last = ""
        public var status = ""
        public var pending = 0
        public var questions = 0
        public var needsSignin = false
        public var turn = 0
        /// The tiles it is on (its screen is its first one's).
        public internal(set) var on = SessionTiles("")
        /// The turn count when it was first seen or last acknowledged.
        var ackTurn = 0
        /// Seen running, cancelling, waiting, or with a request pending since then.
        var seenBusy = false
        public internal(set) var state: AgentNoteState?
        /// The state the person dismissed (it shows again in a new one).
        public internal(set) var hidden: AgentNoteState?
        var finishedAt: Date?
        /// When a status event last patched it: a listing asked before then doesn't overwrite it.
        var at: Date?

        public var startedByAgent: Bool { origin == "agent" }
        var worked: Bool { seenBusy || turn > ackTurn }
        var showing: Bool { state != nil && hidden != state }

        mutating func patch(status s: String, pending p: Int, questions q: Int, needsSignin n: Bool, turn t: Int?) {
            status = s
            pending = max(0, p)
            questions = max(0, q)
            needsSignin = n
            if let t { turn = t }
            if TileAgentNote.ran.contains(status) || pending + questions > 0 { seenBusy = true }
        }

        var ruled: AgentNoteState? {
            TileAgentNote.state(status: status, pending: pending, questions: questions, needsSignin: needsSignin, worked: worked)
        }

        /// The person has seen it finish: it says nothing until a new turn.
        mutating func ack() {
            ackTurn = turn
            seenBusy = false
            state = ruled
            hidden = nil
        }
    }

    /// What the note shows: the most urgent session and how many have something to say.
    public struct Shown: Sendable, Equatable {
        public var session: Session
        public var count: Int
        public var state: AgentNoteState { session.state ?? .working }
        /// The state in words: at work on several tiles, that it isn't this one alone.
        public var words: AgentNoteWords {
            var w = state.words
            if state == .working, session.on.several {
                w.word = session.on.worksWords
                w.short = "working on \(session.on.countWords)" // (a phone's strip has no room for the other)
            }
            return w
        }
    }

    /// The sessions, in the order first listed.
    public private(set) var sessions: [Session] = []
    /// Statuses for ids no listing had yet, with when they came.
    private var early: [String: Early] = [:]
    /// Ids a listing should have known and didn't: another person's (an admin hears everyone's).
    private var notMine: Set<String> = []

    struct Early: Sendable, Equatable {
        var summary: TileAgentNote.Summary
        var at: Date
    }

    public init() {}

    public var isEmpty: Bool { sessions.isEmpty }

    /// The listing came back; `asked`: when it was asked for. A session's
    /// status that arrived after that keeps its word; a status that came
    /// before its session was listed is applied now, if newer.
    public mutating func apply(listing rows: [TileAgentNote.Row], asked: Date, now: Date) {
        var listed = Set<String>()
        for r in rows where r.kind == "agent" {
            listed.insert(r.id)
            var i = sessions.firstIndex { $0.id == r.id }
            if i == nil {
                let t = r.turn ?? 0
                sessions.append(Session(id: r.id, turn: t, ackTurn: t))
                i = sessions.count - 1
            }
            guard let i else { continue }
            sessions[i].provider = r.provider
            sessions[i].origin = r.origin
            sessions[i].on = r.on
            if let last = r.last { sessions[i].last = last }
            if !((sessions[i].at ?? .distantPast) > asked) {
                sessions[i].patch(status: r.status, pending: r.pending, questions: r.questions, needsSignin: r.needsSignin, turn: r.turn)
            }
            if let e = early.removeValue(forKey: r.id), e.at > asked {
                let s = e.summary
                sessions[i].patch(status: s.status, pending: s.pending, questions: s.questions, needsSignin: s.needsSignin, turn: s.turn)
                sessions[i].at = e.at
            }
        }
        sessions.removeAll { !listed.contains($0.id) }
        for (id, e) in early where e.at < asked {
            early[id] = nil
            notMine.insert(id)
        }
        changed(now: now)
    }

    /// A `term` `status` event for `id`. True: worth a listing (its last
    /// line, or a session not listed here yet); false: not this person's.
    @discardableResult
    public mutating func status(_ id: String, _ s: TileAgentNote.Summary, at: Date) -> Bool {
        if let i = sessions.firstIndex(where: { $0.id == id }) {
            sessions[i].at = at
            sessions[i].patch(status: s.status, pending: s.pending, questions: s.questions, needsSignin: s.needsSignin, turn: s.turn)
            changed(now: at)
            return true
        }
        guard !id.isEmpty, !notMine.contains(id) else { return false }
        early[id] = Early(summary: s, at: at)
        return true
    }

    /// Each session's state from the rule; a new state shows again, whatever was dismissed before.
    mutating func changed(now: Date) {
        for i in sessions.indices {
            let st = sessions[i].ruled
            guard st != sessions[i].state else { continue }
            sessions[i].state = st
            sessions[i].hidden = nil
            if st == .finished { sessions[i].finishedAt = now }
        }
    }

    /// × on the note: hidden in its current state.
    public mutating func dismiss(_ id: String) {
        guard let i = sessions.firstIndex(where: { $0.id == id }) else { return }
        sessions[i].hidden = sessions[i].state
    }

    /// The person opened it (its button): a finished one has been seen.
    public mutating func opened(_ id: String, now: Date) {
        guard let i = sessions.firstIndex(where: { $0.id == id }) else { return }
        if sessions[i].state == .finished { sessions[i].ack() }
        changed(now: now)
    }

    /// Sessions an agent screen shows right now: a finished one there is seen.
    public mutating func seen(_ ids: Set<String>, now: Date) {
        var any = false
        for i in sessions.indices where ids.contains(sessions[i].id) && sessions[i].state == .finished {
            sessions[i].ack()
            any = true
        }
        if any { changed(now: now) }
    }

    /// "finished" leaves after ``TileAgentNote/finishedFor``.
    public mutating func expire(now: Date) {
        var any = false
        for i in sessions.indices where sessions[i].state == .finished {
            if let at = sessions[i].finishedAt, at.addingTimeInterval(TileAgentNote.finishedFor) <= now {
                sessions[i].ack()
                any = true
            }
        }
        if any { changed(now: now) }
    }

    /// When the next shown "finished" leaves (nil: none).
    public var nextExpiry: Date? {
        sessions.filter { $0.state == .finished && $0.hidden != .finished }
            .compactMap { $0.finishedAt?.addingTimeInterval(TileAgentNote.finishedFor) }.min()
    }

    /// A session works and the note shows it: its last line is worth asking for.
    public var polls: Bool { sessions.contains { $0.state == .working && $0.hidden != .working } }

    /// What the note shows, but for sessions an agent screen shows (it says it there).
    public func shown(except showing: Set<String> = []) -> Shown? {
        var list = sessions.filter { $0.showing && !showing.contains($0.id) }
        guard !list.isEmpty else { return nil }
        list = list.enumerated().sorted { a, b in
            let (ra, rb) = (a.element.state?.rank ?? 0, b.element.state?.rank ?? 0)
            return ra != rb ? ra > rb : a.offset < b.offset // the listing's order within a state
        }.map(\.element)
        return Shown(session: list[0], count: list.count)
    }
}
