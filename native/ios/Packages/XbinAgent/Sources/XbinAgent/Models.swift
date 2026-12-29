import Foundation

// The agent-session REST models (docs/protocol.md §/api/xbin: agent/providers,
// term/sessions, agent/history). Each keeps the JSON it was read from
// (`json`) — Codable round-trips exactly and a field a newer xbind adds is
// never lost — and exposes the typed fields a screen binds to. Reading is
// lenient: a missing or mistyped field reads as its zero value.

/// One coding agent the daemon runs (`GET /agent/providers`).
public struct AgentProvider: JSONBacked, Sendable, Hashable, Identifiable {
    public let json: JSONValue
    public let id: String
    public let name: String
    /// Modes in display order; `explicit` ones are never defaults (bypass, full access).
    public let modes: [SessionMode]
    public let defaultMode: String
    /// The shell command that signs the CLI in (run in a terminal sharing the agent's $HOME).
    public let login: String
    /// What a new session of it runs, as people read it (D339; "" unknown,
    /// or an xbind before it).
    public let version: String
    /// The person doesn't want it offered (D340: `agent/prefs`
    /// `harnesses.<id>.hidden`) — a launcher leaves it out; a start that
    /// names it still works. An xbind before D340 never says so.
    public let hidden: Bool
    /// Why it can't start on the tile asked about (`?cwd=&all=1`; "" none)
    /// — and, read without a tile, why xbin Agent can't start for the
    /// person (D342: no model connected for them).
    public let unavailable: String
    /// The one row a start that names no coding agent opens on (D342:
    /// `default` — the person's saved default where it can start, else xbin
    /// Agent where it can, else the first that can and isn't hidden). xbind
    /// decides it; a launcher takes it.
    public let isDefault: Bool
    /// It has no sign-in of any kind: it runs on the workspace's LLM
    /// connector alone (xbin Agent, D342).
    public let connectorOnly: Bool
    /// Its program is xbind's own (xbin Agent, D342): its version is xbind's.
    public let hostProgram: Bool

    public init?(json: JSONValue) {
        guard let id = json["id"]?.string, !id.isEmpty else { return nil }
        self.json = json
        self.id = id
        name = json["name"]?.string ?? id
        modes = json["modes"]?.list(SessionMode.self) ?? []
        defaultMode = json["defaultMode"]?.string ?? ""
        login = json["login"]?.string ?? ""
        version = json["version"]?.string ?? ""
        hidden = json["hidden"]?.bool ?? false
        unavailable = json["unavailable"]?.string ?? ""
        isDefault = json["default"]?.bool ?? false
        connectorOnly = json["connectorOnly"]?.bool ?? false
        hostProgram = json["hostProgram"]?.bool ?? false
    }

    /// It can start where it was asked about.
    public var available: Bool { unavailable.isEmpty }
}

/// What a person's agent preferences say a new session starts with
/// (`GET /agent/prefs`, docs/protocol/agents.md §Agent preferences): the
/// coding agent they made the default, and per agent its mode, model and
/// settings. A client applies these itself when it opens a session
/// (`POST /term/sessions {mode, model, options}`); xbind never does.
public struct AgentStartPrefs: Sendable, Hashable {
    public struct Harness: Sendable, Hashable {
        public var mode: String
        public var model: String
        public var options: [String: String]
        public var hidden: Bool

        public init(mode: String = "", model: String = "", options: [String: String] = [:], hidden: Bool = false) {
            self.mode = mode
            self.model = model
            self.options = options
            self.hidden = hidden
        }
    }

    /// The default coding agent ("" none).
    public var harness: String
    public var harnesses: [String: Harness]

    public init(harness: String = "", harnesses: [String: Harness] = [:]) {
        self.harness = harness
        self.harnesses = harnesses
    }

    /// The preferences as xbind answered them; anything else reads as none.
    public init(json: JSONValue?) {
        harness = json?["harness"]?.string ?? ""
        var hs: [String: Harness] = [:]
        for (id, h) in json?["harnesses"]?.object ?? JSONObject() {
            var opts: [String: String] = [:]
            for (k, v) in h["options"]?.object ?? JSONObject() { if let s = v.string, !s.isEmpty { opts[k] = s } }
            hs[id] = Harness(mode: h["mode"]?.string ?? "", model: h["model"]?.string ?? "", options: opts, hidden: h["hidden"]?.bool ?? false)
        }
        harnesses = hs
    }

    /// What a new session of `provider` starts with (web/agent-prefs.js
    /// `startWith`): the saved mode only while the provider still lists it
    /// and it isn't an explicit (bypass) one — never a default — the saved
    /// model, the saved settings.
    public func startWith(_ provider: AgentProvider) -> (mode: String?, model: String?, options: [String: String]) {
        guard let h = harnesses[provider.id] else { return (nil, nil, [:]) }
        var mode: String?
        if !h.mode.isEmpty, provider.modes.isEmpty || provider.modes.contains(where: { $0.id == h.mode && !$0.explicit }) { mode = h.mode }
        return (mode, h.model.isEmpty ? nil : h.model, h.options)
    }
}

/// What a launcher offers (D340, D342): the coding agents that can start
/// there and the person hasn't hidden, the one xbind marks `default` first
/// (the one a start that names none opens on — never decided here); the
/// hidden ones are named on a line of their own that leads to Settings →
/// Coding agents, so none is unreachable; the ones that can't start are
/// listed with xbind's reason (`notOffered`), never offered. A running
/// session, or a past one resumed, is unaffected.
public enum AgentOffer {
    /// The row a start that names no coding agent opens on: the one xbind
    /// marks `default`. An xbind before D342 marks none: then the person's
    /// saved default where it is offered, else the first offered — the
    /// pick the app made before. nil when nothing can start.
    public static func defaultRow(_ providers: [AgentProvider], savedDefault: String = "") -> AgentProvider? {
        if let d = providers.first(where: \.isDefault) { return d }
        let shown = providers.filter { $0.available && !$0.hidden }
        return shown.first { $0.id == savedDefault && !savedDefault.isEmpty } ?? shown.first
    }

    /// The coding agents a launcher offers, the default first.
    public static func offered(_ providers: [AgentProvider], savedDefault: String = "") -> [AgentProvider] {
        let shown = providers.filter { $0.available && !$0.hidden }
        guard let d = defaultRow(providers, savedDefault: savedDefault), let i = shown.firstIndex(where: { $0.id == d.id }), i > 0 else { return shown }
        var out = shown
        out.insert(out.remove(at: i), at: 0)
        return out
    }

    /// The names of the ones the person hid (that could start), in the catalog's order.
    public static func hiddenNames(_ providers: [AgentProvider]) -> [String] { providers.filter { $0.hidden && $0.available }.map(\.name) }

    /// The ones that can't start there, each with xbind's reason (`?all=1`;
    /// xbin Agent's without a tile): said, never offered.
    public static func notOffered(_ providers: [AgentProvider]) -> [AgentProvider] { providers.filter { !$0.available } }

    /// A launcher's line for one that can't start: "xbin Agent isn't offered
    /// here: no language model is connected for you." (the web's words).
    public static func notOfferedLine(_ p: AgentProvider) -> String {
        let why = p.unavailable.trimmingCharacters(in: .whitespacesAndNewlines)
        return "\(p.name) isn\u{2019}t offered here: \(why)"
    }

    /// The request that starts a session of `provider` on `cwd` as the
    /// person's preferences say (a resumed session keeps its own: none of
    /// them applies).
    /// `tiles`: all its tiles, where it has several (``CreateAgentSession/tiles``).
    public static func create(cwd: String, tiles: [String]? = nil, provider: AgentProvider, prefs: AgentStartPrefs?, vm: Bool? = nil,
                              resume: String? = nil) -> CreateAgentSession {
        guard resume == nil, let s = prefs?.startWith(provider) else {
            return CreateAgentSession(cwd: cwd, tiles: tiles, provider: provider.id, vm: vm, resume: resume)
        }
        return CreateAgentSession(cwd: cwd, tiles: tiles, provider: provider.id, mode: s.mode, model: s.model, options: s.options, vm: vm)
    }
}

/// A permission mode: a provider's (`/agent/providers`) or the agent's own
/// (`status.modes`, ACP SessionMode).
public struct SessionMode: JSONBacked, Sendable, Hashable, Identifiable {
    public let json: JSONValue
    public let id: String
    public let name: String
    public let description: String?
    /// Never a default; must be asked for by name (bypass permissions, full access).
    public let explicit: Bool

    public init?(json: JSONValue) {
        guard let id = json["id"]?.string, !id.isEmpty else { return nil }
        self.json = json
        self.id = id
        name = json["name"]?.string ?? id
        description = json["description"]?.string
        explicit = json["explicit"]?.bool ?? false
    }
}

/// A network scope the caller may pick for a sandbox (SessionInfo.scopes).
public struct SessionScope: JSONBacked, Sendable, Hashable, Identifiable {
    public let json: JSONValue
    public let id: String
    public let label: String
    public let desc: String

    public init?(json: JSONValue) {
        guard let id = json["id"]?.string else { return nil }
        self.json = json
        self.id = id
        label = json["label"]?.string ?? id
        desc = json["desc"]?.string ?? ""
    }
}

/// A terminal session's directory row (`GET /term/sessions`, the create's
/// answer, `session` in `GET /term/sessions/<id>`). Shells and agents share it.
public struct SessionInfo: JSONBacked, Sendable, Hashable, Identifiable {
    public let json: JSONValue
    public let id: String
    /// The tile it runs on — the first of them, when it has several.
    public let cwd: String
    /// All its tiles, the first first, only when it has several.
    public let tiles: [String]
    public let net: String
    public let label: String
    public let scopes: [SessionScope]
    public let gpu: String
    public let api: Bool
    public let name: String
    public let created: String
    public let lastActive: String
    public let clients: Int
    public let envHeld: Bool
    /// "shell" | "agent".
    public let kind: String
    public let vm: Bool
    public let provider: String
    public let mode: String
    public let model: String
    /// The agent's status (agent sessions only).
    public let status: SessionStatus?
    /// Unanswered permission requests.
    public let pending: Int
    /// The session's home (D255): "own", "fresh" (the tile's fresh home —
    /// "copy", D245's word, reads as fresh), or "" (an xbind before it).
    public let home: String
    /// "agent": the person's workspace agent started it ("" their own).
    public let origin: String
    /// A sub-agent (D345): the session that started it (xbin Agent's, for
    /// the same person, through the door's agent_spawn); "" otherwise.
    public let parent: String
    /// A scheduled job's run (D346): the job's id ("" none).
    public let job: String
    /// It waits for its person's sign-in (D267: started by their agent, its
    /// coding agent signed out) — its brief held until they sign in.
    public let needsSignin: Bool
    /// What waits for its turn's end (nil: nothing).
    public let restart: RestartWait?
    /// The sessions it goes on from, the newest first.
    public let was: [String]

    public init?(json: JSONValue) {
        guard let id = json["id"]?.string, !id.isEmpty else { return nil }
        self.json = json
        self.id = id
        cwd = json["cwd"]?.string ?? ""
        tiles = tileList(json["tiles"])
        net = json["net"]?.string ?? ""
        label = json["label"]?.string ?? ""
        scopes = json["scopes"]?.list(SessionScope.self) ?? []
        gpu = json["gpu"]?.string ?? ""
        api = json["api"]?.bool ?? false
        name = json["name"]?.string ?? ""
        created = json["created"]?.string ?? ""
        lastActive = json["lastActive"]?.string ?? ""
        clients = json["clients"]?.int ?? 0
        envHeld = json["envHeld"]?.bool ?? false
        kind = json["kind"]?.string ?? "shell"
        vm = json["vm"]?.bool ?? false
        provider = json["provider"]?.string ?? ""
        mode = json["mode"]?.string ?? ""
        model = json["model"]?.string ?? ""
        status = json["status"]?.string.map(SessionStatus.init(rawValue:))
        self.pending = json["pending"]?.int ?? 0
        let h = json["home"]?["mode"]?.string ?? ""
        home = h == "copy" ? "fresh" : h
        origin = json["origin"]?.string ?? ""
        parent = json["parent"]?.string ?? ""
        job = json["job"]?.string ?? ""
        needsSignin = json["needsSignin"]?.bool ?? false
        restart = RestartWait(json: json["restart"])
        was = tileList(json["was"])
    }

    /// Started by the person's workspace agent, and waiting for their sign-in.
    public var waitsForSignin: Bool { origin == "agent" && needsSignin }

    public var isAgent: Bool { kind == "agent" }
    /// On the tile's fresh home: a login made here is written there.
    public var homeIsFresh: Bool { home == "fresh" }
    public var createdDate: Date? { parseTime(created) }
    public var lastActiveDate: Date? { parseTime(lastActive) }
}

/// A request the agent waits on, as `GET /term/sessions/<id>` lists it
/// (`permissions`): no rule or meta — `request` derives the rule the way the
/// daemon does.
public struct PendingPermission: JSONBacked, Sendable, Hashable, Identifiable {
    public let json: JSONValue
    public let pid: String
    public let toolCall: ToolCallRef
    public let options: [PermissionOption]
    public var id: String { pid }

    public init?(json: JSONValue) {
        guard let pid = json["pid"]?.string, !pid.isEmpty else { return nil }
        self.json = json
        self.pid = pid
        toolCall = json["toolCall"].flatMap(ToolCallRef.init(json:)) ?? ToolCallRef(id: "")
        options = json["options"]?.list(PermissionOption.self) ?? []
    }

    /// The same request as a permission.request event would carry it.
    public var request: PermissionRequest {
        PermissionRequest(pid: pid, toolCall: toolCall, options: options,
                          rule: PermissionRule(kind: toolCall.kind, title: toolCall.title, scoped: toolCall.ruleScopable), meta: nil)
    }
}

/// `GET /term/sessions/<id>` → {session, permissions}.
public struct SessionSnapshot: JSONBacked, Sendable, Hashable {
    public let json: JSONValue
    public let session: SessionInfo
    public let permissions: [PendingPermission]

    public init?(json: JSONValue) {
        guard let s = json["session"].flatMap(SessionInfo.init(json:)) else { return nil }
        self.json = json
        session = s
        permissions = json["permissions"]?.list(PendingPermission.self) ?? []
    }
}

/// `GET /term/sessions/<id>/events?since=` → {events, next, truncated}; with
/// `?limit=`/`?before=` (D130) a page → {events, hasOlder, nextBefore,
/// truncated, next, last, state}. An xbind that does not page ignores those
/// parameters and answers the whole replay: `hasOlder` is then nil.
public struct EventsPage: JSONBacked, Sendable, Hashable {
    public let json: JSONValue
    public let events: [AgentEvent]
    /// The newest seq in the answer (the tail page's: the follow cursor).
    public let next: UInt64
    /// The cursor predated the oldest kept event: earlier events were
    /// dropped (a page: the oldest page, of a ring that dropped some).
    public let truncated: Bool
    /// Why (D371; docs/protocol/agents.md §The kept log): `ring`, `cap`,
    /// `reader` or `disk`; "" from an xbind before the kept log (read as ring).
    public let truncatedBy: String
    /// A page: the log holds events before it. nil: not a page (an xbind
    /// that does not page, or a `?since=` read).
    public let hasOlder: Bool?
    /// A page: `before=` for the page before it (its first seq; 0 when none).
    public let nextBefore: UInt64
    /// A page: the log's newest seq.
    public let last: UInt64
    /// A page: what a fold holds before its first event.
    public let state: PageState?

    public init?(json: JSONValue) { self.init(json: json, session: "") }

    /// `session`: whose log it is, for the pictures its events name (`past`: read from history).
    init?(json: JSONValue, session: String, past: Bool = false) {
        guard json.object != nil else { return nil }
        self.json = json
        let list = json["events"]?.list(AgentEvent.self) ?? []
        events = session.isEmpty ? list : list.map { $0.named(session: session, past: past) }
        next = json["next"]?.uint64 ?? events.last?.seq ?? 0
        truncated = json["truncated"]?.bool ?? false
        truncatedBy = json["truncatedBy"]?.string ?? ""
        hasOlder = json["hasOlder"]?.bool
        nextBefore = json["nextBefore"]?.uint64 ?? 0
        last = json["last"]?.uint64 ?? next
        state = hasOlder == nil ? nil : PageState(json: json["state"])
    }

    /// The server paged (an older xbind answers everything instead).
    public var isPage: Bool { hasOlder != nil }
}

/// A page's state header (docs/protocol.md → Pages): the status digest,
/// the last turn's usage and number before the page's first event, and on
/// a live session's tail page the requests waiting now.
public struct PageState: Sendable, Hashable {
    /// A status event's data: fold it first, as a status event.
    public var status: JSONValue?
    public var usage: JSONValue?
    /// The last turn number ended before the page.
    public var turn: Int
    /// The permission requests (pids) and questions (eids) waiting now.
    public var permissions: [String]
    public var elicitations: [String]
    /// The messages held for the turn's end now (D197; nil: none said —
    /// an older xbind, or nothing held).
    public var queue: [QueuedMessage]?
    /// The restart that waits for the turn's end now (nil: none).
    public var restart: RestartWait?

    public init(status: JSONValue? = nil, usage: JSONValue? = nil, turn: Int = 0, permissions: [String] = [], elicitations: [String] = [],
                queue: [QueuedMessage]? = nil, restart: RestartWait? = nil) {
        self.status = status
        self.usage = usage
        self.turn = turn
        self.permissions = permissions
        self.elicitations = elicitations
        self.queue = queue
        self.restart = restart
    }

    public init(json: JSONValue?) {
        let s = json?["status"]
        status = (s?.object != nil) ? s : nil
        let u = json?["usage"]
        usage = (u?.object != nil) ? u : nil
        turn = json?["turn"]?.int ?? 0
        permissions = (json?["permissions"]?.array ?? []).compactMap { $0["pid"]?.string ?? $0["pid"]?.compactString }
        elicitations = (json?["elicitations"]?.array ?? []).compactMap { $0["eid"]?.string ?? $0["eid"]?.compactString }
        queue = json?["queue"]?.array != nil ? QueuedMessage.list(json?["queue"]) : nil
        restart = RestartWait(json: json?["restart"])
    }
}

/// A past agent session (`GET /agent/history`, `meta` of its transcript).
public struct HistoryEntry: JSONBacked, Sendable, Hashable, Identifiable {
    public let json: JSONValue
    public let id: String
    public let cwd: String
    /// All the tiles it had, the first first, only when it had several: a resume opens it on them again.
    public let tiles: [String]
    public let provider: String
    public let mode: String
    public let name: String
    public let created: String
    public let ended: String
    public let turns: Int
    /// The first prompt, one line.
    public let preview: String
    public let acpSessionId: String
    /// The agent can reopen it: `POST /term/sessions {resume: id}`.
    public let loadable: Bool
    /// Why a resume would find nothing now, in xbind's words (D271): the
    /// coding agent reopens a conversation from its own copy in the home the
    /// session ran on, and a session gets another home now (a new encrypted
    /// one, a tile not trusted now). xbind refuses such a resume (409); ""
    /// where it would find it.
    public let resumeGone: String
    /// "agent": the person's workspace agent started it ("" their own).
    public let origin: String
    /// A sub-agent's (D345): the session that started it ("" none).
    public let parent: String
    /// A scheduled job's run (D346): the job's id ("" none) — listed under its job, not in Recent sessions.
    public let job: String

    public init?(json: JSONValue) {
        guard let id = json["id"]?.string, !id.isEmpty else { return nil }
        self.json = json
        self.id = id
        origin = json["origin"]?.string ?? ""
        parent = json["parent"]?.string ?? ""
        job = json["job"]?.string ?? ""
        cwd = json["cwd"]?.string ?? ""
        tiles = tileList(json["tiles"])
        provider = json["provider"]?.string ?? ""
        mode = json["mode"]?.string ?? ""
        name = json["name"]?.string ?? ""
        created = json["created"]?.string ?? ""
        ended = json["ended"]?.string ?? ""
        turns = json["turns"]?.int ?? 0
        preview = json["preview"]?.string ?? ""
        acpSessionId = json["acpSessionId"]?.string ?? ""
        loadable = json["loadable"]?.bool ?? false
        resumeGone = json["resumeGone"]?.string ?? ""
    }

    /// The app offers to resume it: its agent can reopen it, and xbind
    /// doesn't say the copy it would reopen is gone (D271).
    public var resumable: Bool { loadable && resumeGone.isEmpty }

    public var createdDate: Date? { parseTime(created) }
    public var endedDate: Date? { parseTime(ended) }
}

/// `GET /agent/history/<id>/events` → {meta, events}: a past session's
/// transcript in the live event shape, read-only.
public struct HistoryTranscript: JSONBacked, Sendable, Hashable {
    public let json: JSONValue
    public let meta: HistoryEntry
    public let events: [AgentEvent]
    /// The answer as a page (`{meta, …page}` with `?limit=`/`?before=`).
    public let page: EventsPage

    public init?(json: JSONValue) { self.init(json: json, session: "") }

    init?(json: JSONValue, session: String) {
        guard let m = json["meta"].flatMap(HistoryEntry.init(json:)), let p = EventsPage(json: json, session: session, past: true) else { return nil }
        self.json = json
        meta = m
        page = p
        events = p.events
    }
}

/// `POST /term/sessions/<id>/prompt` → {ok, turn}.
public struct PromptAccepted: Sendable, Hashable {
    public let turn: Int
    public init(turn: Int) { self.turn = turn }
}

/// `POST …/queue` (D197) → what became of the message: it started a turn
/// (`prompted`, `turn`), the running turn took it (`steered`), or it is
/// held for the turn's end (`queued`, `id`).
public struct QueueAccepted: Sendable, Hashable {
    public enum Outcome: String, Sendable { case prompted, steered, queued }
    public let outcome: Outcome?
    public let turn: Int
    public let id: String

    public init(outcome: Outcome?, turn: Int = 0, id: String = "") {
        self.outcome = outcome
        self.turn = turn
        self.id = id
    }

    init(json v: JSONValue) {
        outcome = v["outcome"]?.string.flatMap(Outcome.init(rawValue:))
        turn = v["turn"]?.int ?? 0
        id = v["id"]?.string ?? v["id"]?.compactString ?? ""
    }
}

/// `POST /term/sessions/<id>/restart` → {session, resumed}, or `{session,
/// waits: true}`: xbind keeps it for the turn's end, the session runs on.
public struct RestartResult: Sendable, Hashable {
    public let session: SessionInfo
    /// The agent reopened the conversation (session/load); false: a fresh one.
    public let resumed: Bool
    public let waits: Bool
}

// MARK: - Requests

/// `POST /term/sessions` for an agent: everything optional but cwd and provider.
public struct CreateAgentSession: Sendable, Hashable {
    public var cwd: String
    /// All its tiles, `cwd`'s among them, when it has several (nil: that one
    /// alone). A resume without them takes the ones the session had.
    public var tiles: [String]?
    public var provider: String
    public var mode: String?
    public var model: String?
    public var options: [String: String]
    /// Sandbox pickers: network scope ("internet", "none", "host", "set:<name>" …).
    public var net: String?
    /// false: a code-only sandbox (no terminal token).
    public var api: Bool?
    public var gpu: String?
    public var vm: Bool?
    public var name: String?
    /// A past session id (`HistoryEntry.id`) to reopen.
    public var resume: String?

    public init(cwd: String, tiles: [String]? = nil, provider: String, mode: String? = nil, model: String? = nil, options: [String: String] = [:],
                net: String? = nil, api: Bool? = nil, gpu: String? = nil, vm: Bool? = nil, name: String? = nil, resume: String? = nil)
    {
        self.cwd = cwd
        self.tiles = tiles
        self.provider = provider
        self.mode = mode
        self.model = model
        self.options = options
        self.net = net
        self.api = api
        self.gpu = gpu
        self.vm = vm
        self.name = name
        self.resume = resume
    }

    public var body: JSONValue {
        var o = JSONObject([("cwd", .string(cwd)), ("kind", "agent"), ("provider", .string(provider))])
        if let tiles, tiles.count > 1 { o["tiles"] = .array(tiles.map { .string($0) }) }
        if let mode, !mode.isEmpty { o["mode"] = .string(mode) }
        if let model, !model.isEmpty { o["model"] = .string(model) }
        if !options.isEmpty {
            o["options"] = .object(JSONObject(options.keys.sorted().map { ($0, .string(options[$0]!)) }))
        }
        if let net, !net.isEmpty { o["net"] = .string(net) }
        if let api { o["api"] = .bool(api) }
        if let gpu, !gpu.isEmpty { o["gpu"] = .string(gpu) }
        if let vm { o["vm"] = .bool(vm) }
        if let name, !name.isEmpty { o["name"] = .string(String(name.prefix(64))) }
        if let resume, !resume.isEmpty { o["resume"] = .string(resume) }
        return .object(o)
    }
}

/// `POST /term/sessions/<id>/restart`: other sandbox pickers (nil = keep),
/// and the saved sign-in its person chose for this session on its own card
/// (`signin`, D267 — the person's own tap only: xbind refuses it from
/// anyone else, 403, and where the rule keeps it out, 409 with why).
public struct RestartOptions: Sendable, Hashable {
    public var net: String?
    public var api: Bool?
    public var gpu: String?
    public var vm: Bool?
    /// What THIS session runs on next, its person's own choice: a saved
    /// sign-in's id (D267's card), or — the sign-in menu's switch (D361,
    /// XbinCore `SigninSwitch.Option.use`) — "home" (the CLI's own login in
    /// the home it mounts) or "connector" (the workspace's models), sent as
    /// they are. An xbind before D361 answers those two 404, the session
    /// running; it offers no menu either (no `switch`).
    public var signin: String?
    /// All the tiles it has from here on (nil: the ones it has).
    public var tiles: [String]?
    /// Not before the turn that runs has ended (`when: "idle"`), which xbind
    /// sees to. One that doesn't list ``waitsFeature`` restarts at once.
    public var whenIdle = false
    /// The deployment it is on, where that isn't the default (`?deployment=`).
    public var deployment = ""
    /// Its person was asked which home it gets: an answer missing after all
    /// is a refusal (``AgentAPIError/needsHome``), the session running on.
    public var homeAsk = false

    /// `GET /whoami`'s word that xbind keeps a restart for the turn's end.
    public static let waitsFeature = "restart-waits/1"

    public init(net: String? = nil, api: Bool? = nil, gpu: String? = nil, vm: Bool? = nil, signin: String? = nil, tiles: [String]? = nil,
                whenIdle: Bool = false, homeAsk: Bool = false) {
        self.tiles = tiles
        self.whenIdle = whenIdle
        self.homeAsk = homeAsk
        self.net = net
        self.api = api
        self.gpu = gpu
        self.vm = vm
        self.signin = signin
    }

    public var body: JSONValue {
        var o = JSONObject()
        if let net { o["net"] = .string(net) }
        if let api { o["api"] = .bool(api) }
        if let gpu { o["gpu"] = .string(gpu) }
        if let vm { o["vm"] = .bool(vm) }
        if let signin, !signin.isEmpty { o["signin"] = .string(signin) }
        if let tiles { o["tiles"] = .array(tiles.map { .string($0) }) }
        if whenIdle { o["when"] = "idle" }
        if homeAsk { o["home"] = "ask" }
        return .object(o)
    }
}

/// How a permission is answered: one of the agent's options, or a decision
/// (an option kind — the daemon picks that kind's first option).
public enum PermissionAnswer: Sendable, Hashable {
    case option(String)
    case decision(PermissionOptionKind)

    public var body: JSONValue {
        switch self {
        case .option(let id): return ["optionId": .string(id)]
        case .decision(let k): return ["decision": .string(k.rawValue)]
        }
    }
}

/// An answer to a question (elicitation): accept with the form's values,
/// decline (skip) or cancel.
public enum QuestionAction: String, Sendable, Hashable {
    case accept, decline, cancel
}

/// A row's `tiles`: xbind's list, its order kept.
func tileList(_ v: JSONValue?) -> [String] { (v?.array ?? []).compactMap(\.string).filter { !$0.isEmpty } }

func parseTime(_ s: String) -> Date? {
    guard !s.isEmpty else { return nil }
    return try? Date(s, strategy: .iso8601)
}
