import Foundation

// The app's own `/ws/events` socket (plans/native.md §7.7, §13; docs/protocol.md
// "`/ws/events` — event stream"): one per workspace shown in a foreground
// window, authenticated with the workspace session as a bearer — a human
// principal, so it is the app's alone (never handed to tile code, never
// injected into a web view; §2 invariant 1). What arrives:
//
// - `reload` for a component → the open native runtime or web page of the
//   most specific open tile covering it reloads (live reload, §7.7), and the
//   catalog is read again (`rereadsCatalog`): it is also the event of a tile
//   switched off or on, deleted or restored. One that went out while the
//   socket was closed — a phone closes it each time it goes to the background —
//   comes when it opens again: every reload has a mark, and the socket comes
//   back with the last it was given (`reloads=`, docs/protocol/events.md
//   §Missed reloads);
// - `session` (the caller's agent sessions, D74/D97): not asked for — a
//   conversation on screen reads its own stream, and the others' words and
//   pictures would only take a phone's line (D416). An xbind that knows no
//   `skip=` sends them: that session's feed takes them;
// - `term` → the session directory: `status` carries the session's summary
//   inline (the Needs-you inbox), `open`/`close`/`rename` mean re-list;
// - `branding` → re-read the workspace's title and icon;
// - `native` → the workspace's native-runtime switch changed: re-read whoami
//   (`native.runtime`), so an admin turning native views off reaches every
//   open app at once (plans/native.md §23);
// - `deployments` (D127, D131) → a tile's sessions screen keeps its live
//   reload and deployments state current (D132), and `pr` its PRs tool;
// - `hold` (D344) → a tile held while a coding agent works on it: the
//   "Reload held" chip where the app shows the tile's state by its agent;
// - `partitions` with op `mode` (D181) → a tile's partition mode or switch
//   request changed: re-read the catalog (the rows' marker, a paused
//   tile's page instead of its native view);
// - `notifications` (D347) → the person's notification inbox changed: its
//   counts inline, a sweep from the app's cursor for the rows it names
//   (InboxModel).
//
// This file is the pure half: parsing frames, picking the reload target and
// the reconnect policy. The socket (URLSessionWebSocketTask) is app code.

/// One `/ws/events` frame the app acts on.
public enum AppEvent: Sendable, Equatable {
    /// A component's source changed — or its lifecycle did: xbind sends this
    /// one event for a tile switched off or on (`POST /lifecycle`), deleted
    /// or restored, or moved between partitions, as well as for a save.
    case reload(component: String)
    /// Build progress of a component with a backend (`build-start`,
    /// `backend-starting` once built and spawned (D196), `build-error` with
    /// the compiler's text, `build-ok`).
    case build(component: String, phase: BuildPhase, text: String)
    /// The grant table changed (`component` when the event names one).
    case grants(component: String?)
    /// The workspace's title or icon changed (D76).
    case branding
    /// The workspace's native-runtime switch changed (an admin's `PUT
    /// /api/xbin/native-runtime`): re-read whoami's `native.runtime`.
    case nativeSwitch
    /// A terminal or agent session of the caller changed (D73).
    case term(TermEvent)
    /// An agent session event (D74). `frame` is the whole frame's text, for
    /// XbinAgent's `SessionHubEvent(json:)`.
    case session(id: String, component: String, frame: String)
    /// A tile reported its condition (`status`).
    case tileStatus(component: String, level: String, message: String, transient: Bool = false)
    /// One of the user's pref buckets changed (`prefs`, D125): the bucket
    /// (`root` for the shell's), the key, and the writer the request named
    /// (`X-Prefs-Writer`; "" when none) — a client skips its own.
    case prefs(component: String, key: String, writer: String)
    /// A tile's live reload or deployments changed (`deployments`, D127):
    /// the tile's path and the event's op and facts.
    case deployments(DeploymentsEvent)
    /// A change proposal to a tile opened, got a comment or was decided
    /// (`pr`, D48): the target tile's path, the proposal's number.
    case pr(component: String, n: Int)
    /// A tile's hold moved (`hold`, D344): a coding agent works on it and
    /// its saves wait, or the count of changed files, or a build now.
    case hold(component: String, hold: TileHold)
    /// A scheduled job of the person's changed or went (`agent-jobs`, D346;
    /// only its owner gets it).
    case agentJobs(AgentJobsEvent)
    /// Partitioned tiles (`partitions`, D181): the tile and the event's
    /// `data.op` — `mode` (its partition mode or a switch request changed:
    /// its `/components` row's `partition` did too), `consent-needed`,
    /// `consent`, `state`, `notice` (the person's own).
    case partitions(component: String, op: String)
    /// The person's delegation changed (`delegate`, D233): a request
    /// appeared or was decided, a standing approval, a change set, the
    /// state — refetch the list `op` names.
    case delegate(DelegateEvent)
    /// A tile's own code said its data changed (`tile-changed`, D349; `POST
    /// /tile-changed`): the keys, in the tile's words (none: anything may
    /// have), the person's partition or a deployment it came from. A kept
    /// card is stale; a live runtime hears it.
    case tileChanged(component: String, keys: [String], partition: String?, deployment: String?)
    /// The person's notification inbox changed (`notifications`, D347; only
    /// their own sockets get it): the rows it names, the counts, their seq.
    case notifications(InboxEvent)
    /// What a coding agent of the person's said of its account and plan
    /// usage changed (`agent-usage`, D360; only their own sockets get it):
    /// one snapshot, replacing the row with its key.
    case agentUsage(AgentUsage)
    /// Anything else (`bus`, `pr`, future types): ignored by the app.
    case other(type: String)

    public enum BuildPhase: String, Sendable { case start, starting, error, ok }

    /// Parses one text frame; nil for anything that isn't a JSON object
    /// with a `type`.
    public static func parse(_ text: String) -> AppEvent? { read(text)?.event }

    /// The event of a frame, and the mark it gives (a reload's, or the one the
    /// socket begins with): the last one is what a reopened socket comes back with.
    public static func read(_ text: String) -> (event: AppEvent, mark: String?)? {
        guard let j = try? JSONValue(parsing: text), let type = j["type"]?.stringValue else { return nil }
        return (of(j, type, text), j["mark"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 })
    }

    private static func of(_ j: JSONValue, _ type: String, _ text: String) -> AppEvent {
        let component = j["component"]?.stringValue ?? ""
        switch type {
        case "reload":
            return component.isEmpty ? .other(type: type) : .reload(component: component)
        case "build-start", "backend-starting", "build-error", "build-ok":
            let phase: BuildPhase = type == "build-start" ? .start : type == "backend-starting" ? .starting : type == "build-ok" ? .ok : .error
            return .build(component: component, phase: phase, text: j["text"]?.stringValue ?? "")
        case "grants":
            return .grants(component: component.isEmpty ? nil : component)
        case "branding":
            return .branding
        case "native":
            return .nativeSwitch
        case "term":
            guard let d = j["data"], let t = TermEvent(component: component, data: d) else { return .other(type: type) }
            return .term(t)
        case "session":
            let d = j["data"]
            let topic = j["topic"]?.stringValue ?? ""
            var id = d?["id"]?.stringValue ?? ""
            if id.isEmpty, topic.hasPrefix("session.") { id = String(topic.dropFirst("session.".count)) }
            guard !id.isEmpty else { return .other(type: type) }
            return .session(id: id, component: component, frame: text)
        case "prefs":
            let d = j["data"]
            return .prefs(component: component, key: d?["key"]?.stringValue ?? "", writer: d?["writer"]?.stringValue ?? "")
        case "deployments":
            guard !component.isEmpty, let d = j["data"], let op = d["op"]?.stringValue else { return .other(type: type) }
            return .deployments(DeploymentsEvent(component: component, op: op, data: d))
        case "agent-jobs":
            guard let e = AgentJobsEvent(json: j["data"], component: component) else { return .other(type: type) }
            return .agentJobs(e)
        case "hold":
            guard !component.isEmpty else { return .other(type: type) }
            return .hold(component: component, hold: TileHold(json: j["data"]))
        case "pr":
            guard !component.isEmpty else { return .other(type: type) }
            return .pr(component: component, n: Int(j["data"]?["n"]?.intValue ?? 0))
        case "partitions":
            guard let op = j["data"]?["op"]?.stringValue, !op.isEmpty else { return .other(type: type) }
            return .partitions(component: component, op: op)
        case "tile-changed":
            guard !component.isEmpty else { return .other(type: type) }
            let d = j["data"]
            let keys = (d?["keys"]?.arrayValue ?? []).compactMap(\.stringValue)
            return .tileChanged(component: component, keys: Array(keys.prefix(32)), partition: d?["partition"]?.stringValue ?? j["partition"]?.stringValue,
                                deployment: d?["deployment"]?.stringValue)
        case "delegate":
            guard let op = j["data"]?["op"]?.stringValue, !op.isEmpty else { return .other(type: type) }
            return .delegate(DelegateEvent(op: op, id: j["data"]?["id"]?.stringValue ?? ""))
        case "notifications":
            guard let e = InboxEvent(json: j["data"]) else { return .other(type: type) }
            return .notifications(e)
        case "agent-usage":
            guard let d = j["data"], let u = AgentUsage(json: d) else { return .other(type: type) }
            return .agentUsage(u)
        case "status":
            let d = j["data"]
            return .tileStatus(component: component, level: d?["level"]?.stringValue ?? "",
                               message: d?["message"]?.stringValue ?? "", transient: d?["transient"]?.boolValue ?? false)
        default:
            return .other(type: type)
        }
    }
}

/// A `term` event: `{op, id, user}` plus, for `status`, the agent session's
/// summary (`status`, `pending`, `questions`, `turn`).
public struct TermEvent: Sendable, Equatable {
    public enum Op: String, Sendable { case open, close, rename, status }

    public var component: String
    public var op: Op
    public var id: String
    public var user: String
    /// `status` only: starting | idle | running | waiting_permission |
    /// cancelling | error | exited.
    public var status: String?
    /// `status` only: unanswered permission requests.
    public var pending: Int?
    /// `status` only: unanswered questions (elicitations).
    public var questions: Int?
    /// `status` only: prompts taken so far.
    public var turn: Int?
    /// `status` only: the session waits for its person's sign-in (D267;
    /// xbind's `needsSignin` — every summary says it, absent is false).
    public var needsSignin: Bool?
    /// All the session's tiles, only when it has several; `component` is the first.
    public var tiles: [String] = []

    public init(component: String, op: Op, id: String, user: String = "", status: String? = nil,
                pending: Int? = nil, questions: Int? = nil, turn: Int? = nil, needsSignin: Bool? = nil) {
        self.component = component
        self.op = op
        self.id = id
        self.user = user
        self.status = status
        self.pending = pending
        self.questions = questions
        self.turn = turn
        self.needsSignin = needsSignin
    }

    /// nil for an unknown op or no id (ignored, as the web ignores them).
    init?(component: String, data: JSONValue) {
        guard let raw = data["op"]?.stringValue, let op = Op(rawValue: raw),
              let id = data["id"]?.stringValue, !id.isEmpty else { return nil }
        self.init(component: component, op: op, id: id, user: data["user"]?.stringValue ?? "")
        tiles = (data["tiles"]?.arrayValue ?? []).compactMap(\.stringValue)
        if op == .status {
            status = data["status"]?.stringValue
            pending = data["pending"]?.intValue.map { Int($0) }
            questions = data["questions"]?.intValue.map { Int($0) }
            turn = data["turn"]?.intValue.map { Int($0) }
            needsSignin = data["needsSignin"]?.boolValue == true
        }
    }

    /// Whether the session is on `tile`: its first, or any other.
    public func isOn(_ tile: String) -> Bool { component == tile || tiles.contains(tile) }

    /// True when the directory must be re-read (the row itself changed or
    /// went away); a `status` carries its own row data.
    public var needsRelist: Bool { op != .status }

    /// Whether this is a session of the user `userID`. xbind sends each
    /// user's term events to that user — and to every admin, so an admin's
    /// socket also carries other users' (D97). `user` is the session's home
    /// key (internal/term/homes.go); an event without one is taken as ours.
    public func isFor(userID: String) -> Bool {
        user.isEmpty || user == Self.homeKey(userID: userID)
    }

    /// internal/term/homes.go `sanitizeHomeKey`: every character outside
    /// `[A-Za-z0-9._-]` becomes `_`; empty or dots only is `owner`.
    public static func homeKey(userID: String) -> String {
        var out = ""
        for u in userID.unicodeScalars {
            switch u {
            case "a"..."z", "A"..."Z", "0"..."9", "-", "_", ".": out.unicodeScalars.append(u)
            default: out.append("_")
            }
        }
        return out.allSatisfy({ $0 == "." }) ? "owner" : out
    }
}

/// Live-reload targeting, as the web shell does it (web/events-socket.js
/// `isReloadTarget`): a change in `component` reloads the most specific open
/// tile that covers it — the tile itself or its nearest open ancestor — so a
/// change inside `apps/calendar/widgets/x` reloads only `apps/calendar/widgets`
/// when both it and `apps/calendar` are open.
public enum ReloadTargets {
    /// True when a change in `component` is inside `tile`.
    public static func covers(_ tile: String, _ component: String) -> Bool {
        let t = trim(tile), c = trim(component)
        guard !t.isEmpty else { return false }
        return c == t || c.hasPrefix(t + "/")
    }

    /// The open tile a change in `component` reloads, or nil.
    public static func target(for component: String, open: some Sequence<String>) -> String? {
        var best: String?
        for t in open where covers(t, component) {
            if best == nil || trim(t).count > trim(best!).count { best = t }
        }
        return best
    }

    static func trim(_ s: String) -> String {
        var s = Substring(s)
        while s.hasPrefix("/") { s = s.dropFirst() }
        while s.hasSuffix("/") { s = s.dropLast() }
        return String(s)
    }
}

/// The `/ws/events` URL path. The app authenticates with
/// `Authorization: Bearer <session>` on the upgrade (no `?frame=`: that is
/// for tiles).
public enum EventsRoute {
    public static let path = "/ws/events"

    /// The types the app has no use for, and pictures by reference in case
    /// one of them comes all the same (docs/protocol/events.md).
    public static let query = "skip=session&images=ref"

    /// `ws(s)://host[:port]/ws/events?…`; `mark`: the last the workspace gave
    /// ("" the first time), for the reloads missed since.
    public static func url(on origin: ServerOrigin, mark: String = "") -> URL? {
        URL(string: origin.webSocketOrigin + path + "?" + query + "&reloads=" + URLComponent.encode(mark))
    }
}

/// When the events socket connects, reconnects and gives up. A value type
/// driven by the socket's owner: every input returns what to do next.
///
/// - It runs only while ``wanted`` (a foreground window shows the
///   workspace); going to the background closes it and cancels any retry.
/// - A drop or a network error reconnects after a backoff: 0.5 s doubling
///   to 15 s (the bundled web clients' numbers), reset once a socket opens.
/// - A 401 on the upgrade means the session died: re-sign once, then
///   connect; a second 401 in a row waits for the next foreground.
/// - A 403 or 404 stops until the next foreground (not allowed; an xbind
///   without the route).
public struct EventSocketPolicy: Sendable, Equatable {
    public enum Close: Sendable, Equatable {
        /// An open socket closed (the server evicted a slow consumer, a
        /// proxy cut it, the network changed).
        case dropped
        /// The upgrade was answered with this HTTP status.
        case refused(status: Int)
        /// No connection (DNS, TCP, TLS, offline).
        case unreachable
    }

    public enum Action: Sendable, Equatable {
        /// Open a socket now.
        case connect
        /// Open a socket after this many seconds.
        case retry(after: Double)
        /// Get a fresh session (re-sign), then ``connect``.
        case reauthenticate
        /// Close the socket, schedule nothing.
        case disconnect
        /// Nothing to do (already in that state).
        case none
    }

    public static let initialBackoff = 0.5
    public static let maxBackoff = 15.0

    public private(set) var wanted = false
    public private(set) var connected = false
    public private(set) var connecting = false
    /// The next retry's delay (before jitter).
    public private(set) var backoff = EventSocketPolicy.initialBackoff
    /// A socket has opened before in this policy's life (a reopen means
    /// events may have been missed: re-list, catch up).
    public private(set) var everOpened = false
    /// Stopped until the next ``setWanted(_:)`` (403/404, a second 401).
    public private(set) var parked = false
    private var reauthed = false

    public init() {}

    /// A foreground window shows the workspace (true), or none does / the
    /// app went to the background (false).
    public mutating func setWanted(_ on: Bool) -> Action {
        if on == wanted { return on && !connected && !connecting && parked ? unpark() : .none }
        wanted = on
        if !on {
            connected = false
            connecting = false
            return .disconnect
        }
        return unpark()
    }

    private mutating func unpark() -> Action {
        parked = false
        reauthed = false
        backoff = Self.initialBackoff
        connecting = true
        return .connect
    }

    /// The retry timer fired (or a re-sign finished).
    public mutating func retryDue() -> Action {
        guard wanted, !connected, !connecting, !parked else { return .none }
        connecting = true
        return .connect
    }

    /// The way to the workspace is back (its app tunnel came up again,
    /// D211): a socket that is wanted but closed — waiting out a backoff,
    /// or parked after a re-sign that failed (a dead tunnel fails it too) —
    /// connects now, its backoff reset. An open or opening one is left be.
    public mutating func nudge() -> Action {
        guard wanted, !connected, !connecting else { return .none }
        return unpark()
    }

    /// The socket opened. Returns true when events may have been missed
    /// since an earlier socket (re-list the sessions, catch feeds up).
    public mutating func opened() -> Bool {
        let missed = everOpened
        connected = true
        connecting = false
        everOpened = true
        backoff = Self.initialBackoff
        reauthed = false
        return missed
    }

    /// The socket closed or never opened. `jitter` scales the delay (tests
    /// pass 1; the app a random 0.8…1.2).
    public mutating func closed(_ why: Close, jitter: Double = 1) -> Action {
        connected = false
        connecting = false
        guard wanted else { return .none }
        switch why {
        case .refused(let status) where status == 401:
            if reauthed { parked = true; return .none }
            reauthed = true
            return .reauthenticate
        case .refused(let status) where status == 403 || status == 404:
            parked = true
            return .none
        default:
            let d = backoff * jitter
            backoff = min(backoff * 2, Self.maxBackoff)
            return .retry(after: d)
        }
    }

    /// No session to connect with — the re-sign after a 401 failed, or
    /// there was none to start with (the user must act): park until the
    /// next foreground.
    public mutating func reauthFailed() -> Action {
        connected = false
        connecting = false
        parked = true
        return .none
    }
}

/// A `deployments` event (docs/protocol.md §Tile deployments): `op` is
/// record | deploy | work-tree | branch | reload | build | data | status |
/// notify; the facts the app reads ride along.
public struct DeploymentsEvent: Sendable, Equatable {
    /// The tile's path (never a qualified ref).
    public var component: String
    public var op: String
    /// The deployment it names ("" for the tile, or the primary).
    public var deployment: String
    /// op work-tree: files changed since the checkpoint live reload was
    /// paused at.
    public var changed: Int?
    /// op branch (D131): the target's assigned branch, the work tree's, the
    /// deployment assigned the work tree's branch, and whether live reload
    /// paused.
    public var assigned: String
    public var workTree: String
    public var related: String
    public var paused: Bool
    /// op deploy: the result and the checkpoint.
    public var result: String
    public var checkpoint: String

    public init(component: String, op: String, deployment: String = "", changed: Int? = nil, assigned: String = "", workTree: String = "",
                related: String = "", paused: Bool = false, result: String = "", checkpoint: String = "") {
        self.component = component; self.op = op; self.deployment = deployment; self.changed = changed; self.assigned = assigned
        self.workTree = workTree; self.related = related; self.paused = paused; self.result = result; self.checkpoint = checkpoint
    }

    init(component: String, op: String, data d: JSONValue) {
        self.init(component: component, op: op, deployment: d["deployment"]?.stringValue ?? "",
                  changed: d["changed"]?.intValue.map { Int($0) }, assigned: d["assigned"]?.stringValue ?? "",
                  workTree: d["workTree"]?.stringValue ?? "", related: d["related"]?.stringValue ?? "",
                  paused: d["paused"]?.boolValue == true, result: d["result"]?.stringValue ?? "",
                  checkpoint: d["checkpoint"]?.stringValue ?? "")
    }
}

extension AppEvent {
    /// Whether the app re-reads its catalog (`GET /api/xbin/components`) for
    /// this event, once for a burst: a `reload` — the one event xbind sends
    /// when a tile is switched off or on, deleted or restored, or moved
    /// between partitions, whose row's state changed with it (a save sends
    /// it too: the list then reads the same, and nothing is redrawn) — and a
    /// partition mode change (D181). Without it a tile switched off from the
    /// web or the API kept its live card on a phone's screen until the app
    /// next came to the foreground (the complete UI suite, 2026-12-21).
    public var rereadsCatalog: Bool {
        switch self {
        case .reload: return true
        case .partitions(_, let op): return op == "mode"
        default: return false
        }
    }
}
