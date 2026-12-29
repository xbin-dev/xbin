import Foundation

// The session directory (D73; docs/protocol.md `GET /api/xbin/term/sessions`):
// the caller's live sessions, shells and agents, oldest first. The browser
// keeps no session ids of its own and neither does the app — the terminal's
// sessions sheet and the Needs-you inbox read this list.

/// What waits for the person on a session's row (D345): the session
/// itself, or a sub-agent of it.
public enum NestedNeeds: Sendable, Equatable {
    case selfNeeds, child
}

/// One live session of the caller.
public struct TermDirectoryEntry: Equatable, Sendable, Identifiable {
    public enum Kind: String, Sendable { case shell, agent }

    public var id: String
    /// The tile (component path) the session runs on — the first, when it has several (``on``).
    public var cwd: String
    /// xbind's list of its tiles, only when it has several.
    public var tiles: [String] = []
    public var net: String
    public var label: String
    public var scopes: [TermScope]
    public var gpu: String
    public var api: Bool
    /// The user's name for the tab ("" = none).
    public var name: String
    public var created: Date?
    public var lastActive: Date?
    /// Sockets attached right now (another device, another tab).
    public var clients: Int
    public var envHeld: Bool
    public var kind: Kind
    public var vm: Bool
    /// Agent sessions: provider id, mode, model, status
    /// (`starting | idle | running | waiting_permission | cancelling | error
    /// | exited`), unanswered permission requests and unanswered questions
    /// (elicitations, internal/term/sessions.go `questions`).
    public var provider: String
    public var mode: String
    public var model: String
    public var status: String
    public var pending: Int
    public var questions: Int
    /// The deployment the session's API calls reach (D127p): a
    /// non-primary deployment's name, "" for the primary (and on an xbind
    /// without tile deployments).
    public var deployment: String
    /// Set by xbind only: "signin" for the web Agent tab's guided sign-in
    /// shell (``TermDirectory/signinPurpose``), "" for every other session.
    public var purpose: String
    /// Who started it: "agent" for a tile agent the person's workspace agent
    /// started for them (docs/protocol/delegation.md), "" for their own.
    public var origin: String
    /// Which home the session mounts, fixed at its start (D255): "own" —
    /// the person's real home — or "fresh": on a tile whose source they have
    /// not trusted, a home of its own for that tile, nothing of the real one
    /// ("copy", D245's copy-on-write view, reads as "fresh": it became that
    /// home). "" on an xbind that doesn't say.
    public var home: String
    /// xbind's `needsSignin` (D267): a session the person's workspace agent
    /// started whose coding agent says it is signed out — it waits for its
    /// person to sign in, its brief held until they do. Only they can.
    public var needsSignin: Bool
    /// A sub-agent (D345): the session that started it (xbin Agent's, for
    /// the same person); "" otherwise. Lists nest it under that session.
    public var parent: String = ""
    /// A scheduled job's run (D346): the job's id ("" none).
    public var job: String = ""
    /// The sessions it goes on from, the newest first (docs/protocol/agents.md
    /// §A session opened again): what showed one of them shows this one.
    public var was: [String] = []

    public init(id: String, cwd: String, net: String = "", label: String = "", scopes: [TermScope] = [], gpu: String = "none",
                api: Bool = true, name: String = "", created: Date? = nil, lastActive: Date? = nil, clients: Int = 0,
                envHeld: Bool = false, kind: Kind = .shell, vm: Bool = false, provider: String = "", mode: String = "",
                model: String = "", status: String = "", pending: Int = 0, questions: Int = 0, deployment: String = "",
                purpose: String = "", origin: String = "", home: String = "", needsSignin: Bool = false) {
        self.id = id; self.cwd = cwd; self.net = net; self.label = label; self.scopes = scopes; self.gpu = gpu
        self.api = api; self.name = name; self.created = created; self.lastActive = lastActive; self.clients = clients
        self.envHeld = envHeld; self.kind = kind; self.vm = vm; self.provider = provider; self.mode = mode
        self.model = model; self.status = status; self.pending = pending; self.questions = questions
        self.deployment = deployment; self.purpose = purpose; self.origin = origin; self.home = home
        self.needsSignin = needsSignin
    }

    /// The tiles it is on.
    public var on: SessionTiles { SessionTiles(cwd, tiles) }

    /// It is session `id`, or the one that was opened again as.
    public func stands(for id: String) -> Bool { !id.isEmpty && (self.id == id || was.contains(id)) }

    /// It waits for its person's sign-in (D267): started by their agent, and
    /// its coding agent says it is signed out — only they can sign it in.
    public var waitsForSignin: Bool { startedByAgent && needsSignin }

    /// The session's home is the tile's fresh home (``SessionHomeWords``).
    public var homeIsFresh: Bool { home == "fresh" }

    /// The row's second line as its facts, an element each: how many tiles
    /// it is on where it has several, the status and, on a tile's fresh home,
    /// that — a session with the person's own home says nothing more.
    public var statusFacts: [String] {
        (on.several ? [on.countWords] : []) + [statusText] + (homeIsFresh ? [SessionHomeWords.freshShort] : [])
    }

    /// The same line where only plain text fits (a menu's row), as a
    /// sentence: "idle, home: fresh here".
    public var statusLine: String { statusFacts.filter { !$0.isEmpty }.joined(separator: ", ") }

    /// Started by the person's workspace agent.
    public var startedByAgent: Bool { kind == .agent && origin == "agent" }

    /// What the sheet shows: the user's name, else "orders and 5 more" on
    /// several tiles, else "shell"/the provider.
    public var title: String {
        if !name.isEmpty { return name }
        if on.several { return on.name }
        return kind == .agent ? (provider.isEmpty ? "agent" : provider) : "shell"
    }

    /// An agent session waiting on the user (a permission request or a
    /// question). A question alone counts: its session reports
    /// `waiting_permission` too, but a summary can arrive before the status
    /// catches up, and an older xbind may report the question only.
    /// A session the workspace agent started that waits for its person's
    /// sign-in counts too (D267): it waits on them, and only them.
    public var needsYou: Bool {
        kind == .agent && (pending > 0 || questions > 0 || status == "waiting_permission" || waitsForSignin)
    }
    public var isAgentBusy: Bool { kind == .agent && (status == "running" || status == "starting") }

    /// What the inbox says it waits for.
    public var waitingFor: String {
        var parts: [String] = []
        if pending > 0 { parts.append(pending == 1 ? "1 permission" : "\(pending) permissions") }
        if questions > 0 { parts.append(questions == 1 ? "1 question" : "\(questions) questions") }
        if parts.isEmpty, waitsForSignin { return "needs you to sign in" }
        return parts.isEmpty ? (needsYou ? "waiting for you" : "") : "waiting: " + parts.joined(separator: ", ")
    }

    /// A few words on where the session is, for a list of a tile's
    /// sessions (the long-press menu): an agent's turn state or what it
    /// waits for; a shell's whether a screen shows it right now.
    public var statusText: String {
        guard kind == .agent else { return clients > 0 ? "open" : "running" }
        if needsYou { return waitingFor }
        switch status {
        case "running": return "working"
        case "starting": return "starting"
        case "cancelling": return "stopping"
        case "error": return "error"
        case "exited": return "ended"
        case "idle", "": return "idle"
        default: return status
        }
    }

    /// This row with a `/ws/events` `term` `status` summary applied (the
    /// fields it carries; nil = unchanged). The session is an agent.
    /// `needsSignin`: the summary's (every status xbind sends says it —
    /// absent is false; nil: an older caller's, unchanged).
    public func applying(status: String?, pending: Int?, questions: Int?, needsSignin: Bool? = nil) -> TermDirectoryEntry {
        var e = self
        e.kind = .agent
        if let status { e.status = status }
        if let pending { e.pending = max(0, pending) }
        if let questions { e.questions = max(0, questions) }
        if let needsSignin { e.needsSignin = needsSignin }
        return e
    }
}

/// One tile's live sessions, counted (``TermDirectory/byTile(_:)``).
public struct TileSessions: Equatable, Sendable {
    public var shells = 0
    public var agents = 0
    /// Agent sessions waiting on the user.
    public var needsYou = 0
    /// Agent sessions working — running, starting or cancelling, and not
    /// waiting for the person (the D301 rule's "working": TileAgentNote).
    public var busy = 0

    public init(shells: Int = 0, agents: Int = 0, needsYou: Int = 0, busy: Int = 0) {
        self.shells = shells
        self.agents = agents
        self.needsYou = needsYou
        self.busy = busy
    }

    public var total: Int { shells + agents }
    public var isEmpty: Bool { total == 0 }

    /// For VoiceOver: "2 terminals, 1 agent, waiting for you", "1 agent, 1 working".
    public var spoken: String {
        var parts: [String] = []
        if shells > 0 { parts.append(shells == 1 ? "1 terminal" : "\(shells) terminals") }
        if agents > 0 { parts.append(agents == 1 ? "1 agent" : "\(agents) agents") }
        if needsYou > 0 { parts.append("waiting for you") }
        if busy > 0 { parts.append("\(busy) working") }
        return parts.joined(separator: ", ")
    }
}

/// See ``TermDirectory/change(from:to:)``.
public enum TermSessionChange: Sendable, Equatable {
    case settled
    case needsYou
    case failed
}

public enum TermDirectory {
    /// `GET` → the list (`?cwd=` one tile; `several`: with the sessions that
    /// have it among their other tiles).
    public static func listPath(cwd: String? = nil, several: Bool = false) -> String {
        guard let cwd, !cwd.isEmpty else { return "/api/xbin/term/sessions" }
        return "/api/xbin/term/sessions?cwd=\(encodeComponent(cwd))" + (several ? "&several=1" : "")
    }

    /// `PATCH {name}` renames (empty clears); `DELETE` ends the session.
    public static func sessionPath(_ id: String) -> String { "/api/xbin/term/sessions/\(encodeComponent(id))" }

    /// The body of a rename.
    public static func renameBody(_ name: String) -> Data {
        let clean = String(name.trimmingCharacters(in: .whitespacesAndNewlines).prefix(80))
        return (try? JSONEncoder().encode(["name": clean])) ?? Data("{\"name\":\"\"}".utf8)
    }

    /// The purpose xbind gives the web Agent tab's guided sign-in shell
    /// (D178, docs/protocol.md): a CLI's login running for that tab, never
    /// a session of the person's — no tab, no badge, no inbox row. Set by
    /// the server only (a name is anyone's to give, so it says nothing).
    public static let signinPurpose = "signin"

    /// Decodes the list; rows without an id are skipped, as are guided
    /// sign-ins' shells (``signinPurpose``); unknown fields ignored.
    public static func decode(_ data: Data) -> [TermDirectoryEntry] {
        guard let rows = try? JSONDecoder().decode([Lenient].self, from: data) else { return [] }
        return rows.compactMap(\.entry).filter { !($0.kind == .shell && $0.purpose == signinPurpose) }
    }

    /// One row, every field optional and type-tolerant.
    struct Lenient: Decodable {
        var entry: TermDirectoryEntry?

        enum K: String, CodingKey {
            case id, cwd, net, label, scopes, gpu, api, name, created, lastActive, clients, envHeld, kind, vm
            case provider, mode, model, status, pending, questions, deployment, purpose, origin, home, needsSignin, parent, job, tiles, was
        }

        /// `home: {mode, …}` — only the mode is read here.
        struct Home: Decodable { var mode: String? }

        init(from decoder: any Decoder) throws {
            let c = try decoder.container(keyedBy: K.self)
            func s(_ k: K) -> String { ((try? c.decodeIfPresent(String.self, forKey: k)) ?? nil) ?? "" }
            func b(_ k: K) -> Bool? { (try? c.decodeIfPresent(Bool.self, forKey: k)) ?? nil }
            func i(_ k: K) -> Int { ((try? c.decodeIfPresent(Int.self, forKey: k)) ?? nil) ?? 0 }
            let id = s(.id)
            guard !id.isEmpty else { entry = nil; return }
            let scopes = ((try? c.decodeIfPresent([TermScope?].self, forKey: .scopes)) ?? nil)?.compactMap { $0 } ?? []
            entry = TermDirectoryEntry(
                id: id, cwd: s(.cwd), net: s(.net), label: s(.label), scopes: scopes,
                gpu: s(.gpu).isEmpty ? "none" : s(.gpu), api: b(.api) ?? true, name: s(.name),
                created: TermDirectory.date(s(.created)), lastActive: TermDirectory.date(s(.lastActive)),
                clients: i(.clients), envHeld: b(.envHeld) ?? false,
                kind: TermDirectoryEntry.Kind(rawValue: s(.kind)) ?? .shell, vm: b(.vm) ?? false,
                provider: s(.provider), mode: s(.mode), model: s(.model), status: s(.status), pending: i(.pending),
                questions: i(.questions), deployment: s(.deployment), purpose: s(.purpose), origin: s(.origin),
                home: (((try? c.decodeIfPresent(Home.self, forKey: .home)) ?? nil)?.mode).flatMap { SessionHomeWords.known($0) } ?? "",
                needsSignin: b(.needsSignin) ?? false)
            entry?.parent = s(.parent)
            entry?.job = s(.job)
            entry?.tiles = ((try? c.decodeIfPresent([String].self, forKey: .tiles)) ?? nil) ?? []
            entry?.was = ((try? c.decodeIfPresent([String].self, forKey: .was)) ?? nil) ?? []
        }
    }

    static func date(_ s: String) -> Date? {
        guard !s.isEmpty else { return nil }
        let f = ISO8601DateFormatter()
        if let d = f.date(from: s) { return d }
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.date(from: s)
    }

    /// A `term` `status` event applied to the list: the row updated in
    /// place (a status names an agent session and carries its summary), or
    /// nil when the id isn't listed (re-list: the directory is behind).
    /// No status removes a row, as in the web shell: `error` isn't final (a
    /// failed prompt — signed out, an API error — leaves the session alive
    /// and listed, and nothing else follows), and a session that ends sends
    /// `close`, which re-lists.
    public static func apply(statusOf id: String, status: String?, pending: Int?, questions: Int?, needsSignin: Bool? = nil,
                             to entries: [TermDirectoryEntry]) -> [TermDirectoryEntry]? {
        guard let i = entries.firstIndex(where: { $0.id == id }) else { return nil }
        var out = entries
        out[i] = out[i].applying(status: status, pending: pending, questions: questions, needsSignin: needsSignin)
        return out
    }

    /// What a status change means to the person looking at the session
    /// (the shell's haptics): a turn settled, it started waiting on them,
    /// or it failed. nil = nothing worth a tap.
    public static func change(from old: TermDirectoryEntry?, to new: TermDirectoryEntry?) -> TermSessionChange? {
        guard let old, let new, old.kind == .agent || new.kind == .agent else { return nil }
        if new.status == "error", old.status != "error" { return .failed }
        if !old.needsYou, new.needsYou { return .needsYou }
        let busy: Set<String> = ["running", "waiting_permission", "cancelling"]
        if busy.contains(old.status), new.status == "idle" { return .settled }
        return nil
    }

    /// The shell sessions of one tile, most recently active first (the
    /// sheet's order), then agents — a sub-agent (D345) right after the
    /// session that started it (``nested(_:)``). One on several tiles is in
    /// each one's list.
    public static func forTile(_ entries: [TermDirectoryEntry], cwd: String) -> [TermDirectoryEntry] {
        nested(entries.filter { $0.on.has(cwd) }.sorted { a, b in
            if a.kind != b.kind { return a.kind == .shell }
            return (a.lastActive ?? .distantPast) > (b.lastActive ?? .distantPast)
        })
    }

    /// The rows in their order, each sub-agent (D345) moved right after its
    /// parent and its siblings (in their order); one whose parent isn't
    /// listed stays where it is.
    public static func nested(_ rows: [TermDirectoryEntry]) -> [TermDirectoryEntry] {
        let ids = Set(rows.map(\.id))
        let children = Dictionary(grouping: rows.filter { !$0.parent.isEmpty && ids.contains($0.parent) && $0.parent != $0.id }, by: \.parent)
        var out: [TermDirectoryEntry] = []
        var placed = Set<String>()
        func put(_ r: TermDirectoryEntry) {
            guard placed.insert(r.id).inserted else { return }
            out.append(r)
            for c in children[r.id] ?? [] { put(c) }
        }
        for r in rows where r.parent.isEmpty || !ids.contains(r.parent) || r.parent == r.id { put(r) }
        for r in rows { put(r) } // (a loop of parents: each still listed once)
        return out
    }

    /// What a session's row says waits for the person (D345, the web's
    /// tabNeeds): `.selfNeeds` when it waits for them, `.child` when a
    /// sub-agent of it does, nil otherwise.
    public static func needs(_ id: String, in entries: [TermDirectoryEntry]) -> NestedNeeds? {
        guard let e = entries.first(where: { $0.id == id }) else { return nil }
        if e.needsYou { return .selfNeeds }
        return entries.contains { $0.parent == id && $0.needsYou } ? .child : nil
    }

    /// What runs on each tile (component path → its sessions, counted):
    /// the badge Home's rows and a screen's cards show (D128), kept live
    /// with the list (`term` events). A session on several tiles is on each
    /// one's badge; what counts across tiles counts sessions (``waiting(on:_:)``).
    public static func byTile(_ entries: [TermDirectoryEntry]) -> [String: TileSessions] {
        var out: [String: TileSessions] = [:]
        for e in entries {
            for tile in e.on.all {
                var s = out[tile] ?? TileSessions()
                if e.kind == .agent {
                    s.agents += 1
                    if e.needsYou { s.needsYou += 1 }
                    if TileAgentNote.state(of: e) == .working { s.busy += 1 }
                } else {
                    s.shells += 1
                }
                out[tile] = s
            }
        }
        return out
    }

    /// How many of `tiles` (a screen's) have a session that waits for the
    /// person: a session on several of them counts once, at the first of its
    /// tiles that is there.
    public static func waiting(on tiles: [String], _ entries: [TermDirectoryEntry]) -> Int {
        let here = Set(tiles)
        return Set(entries.filter(\.needsYou).compactMap { e in e.on.all.first { here.contains($0) } }).count
    }

    static func encodeComponent(_ s: String) -> String {
        var allowed = CharacterSet(charactersIn: "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789")
        allowed.insert(charactersIn: "-_.!~*'()")
        return s.addingPercentEncoding(withAllowedCharacters: allowed) ?? s
    }
}

/// The network picker's choices on a tile (D54/D65): what the session frame
/// says this caller may pick, the current one marked. A change restarts the
/// session (`TermSession.restart`), so the sheet asks first, as the web does.
public struct TermNetChoice: Equatable, Sendable, Identifiable {
    public var id: String
    public var label: String
    public var desc: String
    public var current: Bool

    public static func choices(_ info: TermSessionInfo?) -> [TermNetChoice] {
        guard let info else { return [] }
        return info.scopes.map { TermNetChoice(id: $0.id, label: $0.label, desc: $0.desc, current: $0.id == info.net) }
    }
}

/// The VM toggle (D89/D90): offered when the environment says a VM can run;
/// its reason otherwise. `net=host` can't run in a VM.
public struct TermVMChoice: Equatable, Sendable {
    public var available: Bool
    public var on: Bool
    /// Why it's unavailable, or the emulation note.
    public var note: String

    public init(env: TermEnvState?, session: TermSessionInfo?) {
        let vm = env?.vm
        available = vm?.available ?? false
        on = session?.vm ?? false
        if let vm, !vm.available { note = vm.reason.isEmpty ? "No VM sandbox on this server." : vm.reason }
        else if let vm, vm.emulated { note = vm.note.isEmpty ? "Emulated (no KVM): slower." : vm.note }
        else { note = "" }
        if session?.net == "host" { available = false; if note.isEmpty { note = "A VM can't use the host network." } }
    }
}

/// The words for which home a session mounts (D255, docs/agent-signins.md
/// "Your home on a tile that isn't only yours"). On a tile whose source a
/// person has not trusted, their sessions have a fresh home: one of its
/// own for that tile, nothing of their real home. Whether to trust a tile
/// is decided on the web, where xbin shows whose tile it is and who can
/// change it: the app says so and never asks.
public enum SessionHomeWords {
    /// A session with the person's real home.
    public static let own = "home: yours"
    /// A session on the tile's fresh home — the full line.
    public static let fresh = "home: fresh here (nothing of your home is visible to this tile)"
    /// The same, for a row's second line.
    public static let freshShort = "home: fresh here"
    /// Under a session on a fresh home: what it means, in one sentence.
    public static let freshMeans = "Nothing from your home is visible to this tile"
    /// Where the question is answered.
    public static let trustOnWeb = "To have your real home on this tile, trust this tile — xbin asks on the web, in the tile's window. Trusting means two things: your saved sign-in is used here, and this tile's code can read and change your home."

    /// The line for a mode ("" for one this build doesn't know).
    public static func line(_ mode: String) -> String {
        switch mode {
        case "own": return own
        case "fresh": return fresh
        default: return ""
        }
    }

    /// `mode` when it is one this build knows ("copy" — what D245 said — as
    /// "fresh"), else nil.
    public static func known(_ mode: String) -> String? {
        switch mode {
        case "own", "fresh": return mode
        case "copy": return "fresh"
        default: return nil
        }
    }
}
