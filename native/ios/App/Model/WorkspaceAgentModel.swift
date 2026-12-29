import Foundation
import Observation
import XbinCore
import XbinTerm

// A person's workspace agent in one workspace, as the app's own chrome
// holds it (D233; docs/workspace-agent.md §In the app): xbind's state of
// their delegation, the requests and change sets that wait, the standing
// approvals — read with the device's session, which xbind takes as the
// person's own, and kept current by the `delegate` events of the
// workspace's socket. No polling: an event names a list and that list is
// read again; a reconnect reads all of it.
//
// Every grant goes out from here (approve, deny, apply, takeBack, resume):
// a tile's credential — the agent's own native view included — is refused
// all of them by xbind, and never holds this session (TileSchemeHandler).
// What a sheet shows is always what xbind answers for an id, never
// anything a tile's tree said.

/// What an approval sheet reviews.
enum AgentReview: Hashable, Identifiable {
    case request(String)
    case changeset(String)
    /// Several tile calls that wait in the conversation on screen, as one approval (D372: AgentGroupSheet).
    case group([String])

    var id: String {
        switch self {
        case .request(let id): return "request:" + id
        case .changeset(let id): return "changeset:" + id
        case .group(let ids): return "group:" + (ids.first ?? "")
        }
    }
}

extension AgentNeed {
    /// The sheet its row opens: a change set's review, else a request's —
    /// a start tried again is its request's sheet too (D253).
    var review: AgentReview { kind == .changeset ? .changeset(id) : .request(id) }
}

/// One of the chrome's own panels.
enum AgentPanel: String, Identifiable {
    case approvals, activity, prefs, setup
    var id: String { rawValue }
}

/// What the agent was opened about: the tile or screen in front.
struct AgentContext: Equatable {
    var tile: String?
    var screen: String?
}

@MainActor
@Observable
final class WorkspaceAgentModel {
    @ObservationIgnored private weak var workspace: WorkspaceModel?

    /// `GET /delegate/state`; nil: not read, or an xbind without delegation.
    private(set) var state: DelegateState?
    private(set) var unreachable = false
    private(set) var llmConfigured: Bool?
    private(set) var llmHosted = false
    /// Pending requests, oldest first.
    private(set) var requests: [DelegateRequest] = []
    /// The requests the conversation on screen shows now (the agent's tree, read by the dock): the group's "here" (D372).
    @ObservationIgnored var groupHere: (@MainActor () -> Set<String>)?
    /// Starts that were approved and didn't open, which their person may try
    /// again (`GET /delegate/requests?failed=1`; D250 review L3, the app's
    /// since D253).
    private(set) var failed: [DelegateRequest] = []
    private(set) var changesets: [AdminChangeSet] = []
    private(set) var approvals: [StandingApproval] = []
    /// Requests and change sets the conversation's cards show, by id, as
    /// xbind read them last.
    private(set) var known: [String: DelegateRequest] = [:]
    /// The tiles its person took out of a start on several they haven't
    /// decided, by request: they stay out when its sheet is opened again.
    @ObservationIgnored var takenOut: [String: Set<String>] = [:]
    private(set) var knownSets: [String: AdminChangeSet] = [:]
    /// Ids a card asked for that xbind doesn't have (not the person's, or gone).
    private(set) var missing: Set<String> = []
    /// The tile agents the conversation's cards show.
    private(set) var sessionRows: [String: AgentSessionRow] = [:]
    /// Approvals the person set aside where the composer docks one (D302,
    /// "Not now"): shown as a quiet line from then on. Nothing is declined;
    /// kept while the app runs.
    private(set) var setAsideDocked: Set<String> = []
    /// What the conversation on screen has waiting while the agent's turn
    /// runs (D381), as its view says it — the docked approval holds its
    /// Review… meanwhile; Needs you only says so on those rows (its buttons
    /// stay live: xbind keeps no record of the turn, so the view's word
    /// never takes a way to an approval away). Empty when no turn runs.
    var heldHere: Set<String> = []
    /// The docked approvals shown held (D381), kept across the dock's view
    /// being drawn anew as its node changes: the one that comes alive arms
    /// from then (the 600 ms rule), whichever view draws it.
    @ObservationIgnored var dockHeld: Set<String> = []
    /// When each of them came alive (the turn ended).
    @ObservationIgnored var dockAlive: [String: Date] = [:]
    /// The docked approvals shown alive: never held again (D381) — a
    /// request is its turn's filing only before it is ever alive, so a view
    /// that says `busy` of it again (its "running" ahead of the person's
    /// next message, under load) holds nothing.
    @ObservationIgnored var dockRested: Set<String> = []
    /// The sealed component whose native view is the agent's conversation.
    private(set) var holder: TileInfo?
    private(set) var providerNames: [String: String] = [:]
    /// The conversation on screen, as its view says it (`xbin:agent-waits`'
    /// `run`, D355): the menu's Diagnose context opens on it (nil: none
    /// said — an older view, no conversation yet).
    var shownRun: Int?
    /// The context debugger the view or the menu asked for (D355).
    var trace: TraceOpen?
    /// The person's own saved sign-ins (metadata only: `GET /agent/signins`)
    /// — what a follow-up's chips name a sign-in its session carries by, a
    /// start's tick names, and a signed-out session's card offers (read once
    /// a sheet or a row needs one).
    private(set) var savedSignIns: [SavedSignIn] = []
    @ObservationIgnored private var signInNamesRead = false

    /// A read was answered `403 {refusal: "no-agent"}` (docs/protocol/
    /// delegation.md §The switches): until the state is read again — a
    /// `delegate` state event, a refresh — nothing of the agent is asked for.
    private(set) var refusedNoAgent = false
    @ObservationIgnored private var watchedSessions: Set<String> = []
    /// The watched sessions' rows read again once for a burst — a change during the read reads once more (ReadCoalescer).
    @ObservationIgnored private lazy var sessionReads = ReadCoalescer(wait: { try? await Task.sleep(nanoseconds: 200_000_000) }) { [weak self] in await self?.readSessions() }
    @ObservationIgnored private var loading: Task<Void, Never>?

    init(workspace: WorkspaceModel) {
        self.workspace = workspace
    }

    // MARK: What the chrome shows

    var dock: DelegationWords.Dock {
        // xbind refused a call as "no-agent": whatever the state said, this
        // person has none (nothing is shown, nothing more is read)
        if refusedNoAgent { return .hidden }
        return DelegationWords.dock(state: state, llmConfigured: llmConfigured, admin: workspace?.whoami?.admin ?? false,
                                    unreachable: unreachable && state != nil)
    }

    /// xbind can't be reached now, and there is a conversation loaded to
    /// keep showing (its cards' Review… wait for the connection).
    var offlineWithConversation: Bool { dock == .offline && holder != nil }

    /// What waits for the person because of their agent: its requests, its
    /// proposals, and the tile agents it started that wait for them.
    var count: Int { needs.count + waitingSessions.count }

    var needs: [AgentNeed] { AgentNeed.rows(requests: requests, changesets: changesets, failed: failed, takes: takes) }

    /// What this workspace's xbind takes of an approve beyond v0.3.84's
    /// (`GET /delegate/state` `takes`, D253): what the sheets and rows send
    /// it, and what they decline (``StartWords/olderRefusal``).
    var takes: Set<String> { state?.takes ?? [] }

    /// This workspace's xbind takes a denial's words for the agent (D269:
    /// `takes` lists `deny-note`): only then does the app offer "Ask for
    /// changes…" — an older one reads a deny's body strictly.
    var takesNote: Bool { takes.contains(StartWords.denyNote) }

    /// Tile agents the agent started that wait for the person — a
    /// permission, a question, or their sign-in (D267).
    var waitingSessions: [TermDirectoryEntry] { (workspace?.sessions ?? []).filter { $0.startedByAgent && $0.needsYou } }

    /// The rows of the sessions the agent started that wait for their
    /// person's sign-in (D267; the web's batch, its words): only they can.
    var signinRows: [BatchRow] {
        (workspace?.sessions ?? []).filter(\.waitsForSignin).map {
            StartWords.signinRow(id: $0.id, tile: $0.cwd, provider: $0.provider, at: $0.lastActive ?? $0.created)
        }
    }

    /// Tile agents it started, live.
    var tileAgents: [TermDirectoryEntry] { (workspace?.sessions ?? []).filter(\.startedByAgent) }

    /// There is an agent to have approvals, a log and preferences: the bar's ⋯.
    var usable: Bool { dock == .page || dock == .paused || dock == .soon || offlineWithConversation }

    var chip: DelegationWords.Chip { DelegationWords.chip(dock, count: count) }

    /// Home's row under the agent's name, its facts each their own.
    var homeStatus: [String] {
        DelegationWords.homeStatus(dock, tileAgents: tileAgents.count, working: tileAgents.filter(\.isAgentBusy).count, count: count)
    }

    /// The component that is the person's agent ("" none): the only tile
    /// whose native view may ask the chrome anything (AgentBridge).
    var holderPath: String { state?.agent ?? "" }

    /// Whether `path` is the person's agent (a link to it opens the agent,
    /// never a tile screen).
    func isHolder(_ path: String) -> Bool { !path.isEmpty && path == holderPath }

    func tileName(_ path: String) -> String {
        if let t = workspace?.catalog[path] { return t.title }
        return DelegationWords.lastOf(path)
    }

    func harnessName(_ id: String) -> String { providerNames[id] ?? "" }

    /// "Not now" on the approval docked at the composer (D302): it decides
    /// nothing — the request still waits, in its quiet line.
    func setAside(_ id: String) { setAsideDocked.insert(id) }
    func isSetAside(_ id: String) -> Bool { setAsideDocked.contains(id) }

    /// A saved sign-in's name from the person's own list ("" unknown, or none).
    func signInName(_ id: String) -> String { id.isEmpty ? "" : savedSignIns.first { $0.id == id }?.name ?? "" }

    /// "refused 2 days ago: sign in again" for a saved sign-in its coding
    /// agent refused ("" for any other) — said wherever the app names one (D267).
    func signInRefused(_ id: String) -> String { id.isEmpty ? "" : savedSignIns.first { $0.id == id }?.refusedWords() ?? "" }

    /// Reads the person's saved sign-ins once (again after a refresh) when
    /// `ids` names one not known yet.
    func readSignInNames(for ids: [String]) async {
        guard ids.contains(where: { id in !id.isEmpty && !savedSignIns.contains { $0.id == id } }), !signInNamesRead else { return }
        signInNamesRead = true
        if let j = await get(DelegateRoute.signins) { savedSignIns = SavedSignIns.list(j) }
    }

    /// The person's saved sign-ins with what a session of theirs on `tile`
    /// would get (`here`): read now, for a signed-out session's card (D267).
    func signins(tile: String) async -> JSONValue? {
        let j = await get(DelegateRoute.signins(tile: tile))
        if let j { savedSignIns = SavedSignIns.list(j) }
        return j
    }

    /// What the person's live session `session` may switch to (`switch`,
    /// D361), asked on its own: any refusal or failure is nil — no menu.
    func signins(session: String) async -> JSONValue? {
        await get(DelegateRoute.signins(session: session))
    }

    // MARK: Reading

    /// Reads everything again (a first load, a reconnect, "Check again").
    func refresh() async {
        if let t = loading { await t.value; return }
        let t = Task { await self.readAll() }
        loading = t
        await t.value
        loading = nil
    }

    private func readAll() async {
        signInNamesRead = false
        await readState()
        // No agent for this person (or none on this xbind): nothing is shown,
        // and nothing more is read — not its component, not its lists.
        guard state != nil, dock != .hidden else {
            requests = []; failed = []; changesets = []; approvals = []; holder = nil
            known = [:]; knownSets = [:]; sessionRows = [:]
            return
        }
        if let j = await get(DelegateRoute.llm) {
            llmConfigured = j["configured"]?.boolValue
            llmHosted = j["host"]?.boolValue ?? false
        }
        await withTaskGroup(of: Void.self) { g in
            g.addTask { await self.readRequests() }
            g.addTask { await self.readChangesets() }
            g.addTask { await self.readApprovals() }
            g.addTask { await self.readHolder() }
        }
        if !watchedSessions.isEmpty { await readSessions() }
    }

    /// 404: an xbind without delegation; 403: none for this caller —
    /// nothing to show either way. A failure to reach xbind keeps what was
    /// read (the chrome says "can't reach").
    func readState() async {
        do {
            let r = try await send(DelegateRoute.state)
            unreachable = false
            refusedNoAgent = false
            state = r.isSuccess ? DelegateState(json: try? r.json()) : nil
        } catch {
            unreachable = true
        }
    }

    private func readRequests() async {
        // the starts that failed and may be tried again come with them (an xbind before D250 ignores the query)
        guard let j = await get(DelegateRoute.requestsAndFailed) else { return }
        (requests, failed) = DelegateRequest.split(j)
        for r in requests + failed { known[r.id] = r }
        // a card of a request that no longer waits shows what came of it
        for id in known.keys where known[id]?.isPending == true && !requests.contains(where: { $0.id == id }) {
            _ = await request(id)
        }
    }

    private func readChangesets() async {
        guard let j = await get(DelegateRoute.changesets) else { return }
        changesets = AdminChangeSet.list(j)
        for c in changesets { knownSets[c.id] = c }
    }

    func readApprovals() async {
        guard let j = await get(DelegateRoute.approvals) else { return }
        approvals = StandingApproval.list(j)
    }

    /// The agent's own row: sealed rows are listed only when asked for, and
    /// the app asks only here — its catalog, Home and search never see one.
    private func readHolder() async {
        let path = holderPath
        guard !path.isEmpty else { holder = nil; return }
        if holder?.path == path { return }
        guard let j = await get(DelegateRoute.sealedComponents) else { return }
        holder = Catalog(json: j)[path]
        if providerNames.isEmpty, let p = await get(DelegateRoute.providers) {
            for row in p.arrayValue ?? [] {
                if let id = row["id"]?.stringValue, let name = row["name"]?.stringValue { providerNames[id] = name }
            }
        }
    }

    /// One request as xbind reads it now — the only thing a sheet or a card
    /// is drawn from. nil: not the person's, or gone.
    @discardableResult
    func request(_ id: String) async -> DelegateRequest? {
        guard let r = try? await send(DelegateRoute.request(id)) else { return known[id] }
        guard r.isSuccess, let req = DelegateRequest(json: try? r.json()) else {
            if r.status == 404 || r.status == 403 { missing.insert(id); known[id] = nil }
            return nil
        }
        missing.remove(id)
        known[id] = req
        return req
    }

    /// A start on several tiles as it would be on these of them, or why it
    /// can't be read so (xbind's words).
    func request(_ id: String, tiles: [String]) async -> (request: DelegateRequest?, why: String) {
        guard let r = try? await send(DelegateRoute.request(id, tiles: tiles)) else { return (nil, "It couldn't be read again: xbin can't be reached") }
        let j = try? r.json()
        guard r.isSuccess, let req = DelegateRequest(json: j) else { return (nil, j?["error"]?.stringValue ?? "It couldn't be read again") }
        return (SeveralWords.drawn(req, for: tiles), "")
    }

    @discardableResult
    func changeset(_ id: String) async -> AdminChangeSet? {
        guard let r = try? await send(DelegateRoute.changeset(id)) else { return knownSets[id] }
        guard r.isSuccess, let set = AdminChangeSet(json: try? r.json()) else {
            if r.status == 404 || r.status == 403 { missing.insert(id); knownSets[id] = nil }
            return nil
        }
        missing.remove(id)
        knownSets[id] = set
        return set
    }

    /// A `session` card shows `id`: its row is read (and again when a
    /// `term` event says a session changed).
    func watchSession(_ id: String) {
        guard watchedSessions.insert(id).inserted else { return }
        sessionsChanged()
    }

    /// A session of the person's changed: the cards' rows are read again,
    /// once for a burst.
    func sessionsChanged() {
        guard !watchedSessions.isEmpty else { return }
        sessionReads.schedule()
    }

    private func readSessions() async {
        guard let j = await get(DelegateRoute.agentSessions(ids: watchedSessions.sorted())) else { return }
        var rows: [String: AgentSessionRow] = [:]
        for row in AgentSessionRow.list(j) { rows[row.id] = row }
        sessionRows = rows
    }

    /// A `delegate` event: the count rides on the state, so every op reads
    /// it again, then the list it names.
    func handle(_ e: DelegateEvent) {
        Task {
            await readState()
            // (a person without an agent: the state is all that is read)
            guard dock != .hidden else {
                if !requests.isEmpty || !changesets.isEmpty || holder != nil { await readAll() }
                return
            }
            switch e.op {
            case "request":
                await readRequests()
                if !e.id.isEmpty, known[e.id] != nil { await request(e.id) }
            case "approval": await readApprovals()
            case "changeset":
                await readChangesets()
                if !e.id.isEmpty, knownSets[e.id] != nil { await changeset(e.id) }
            case "state":
                if holder == nil { await readHolder() }
            default: break
            }
        }
    }

    // MARK: What only the person's own session may send

    func approve(_ r: DelegateRequest, choice: GrantChoice.ID, duration: String, onScreen: String? = nil) async -> DelegateOutcome {
        let out = await decide(DelegateRoute.approve(r.id, DelegationWords.approveBody(r, choice: choice, duration: duration, onScreen: onScreen)))
        await afterDecision(r.id, standing: choice != .once)
        return out
    }

    /// Approves `id` with a sheet's or a row's own body — a start's pick, a
    /// continue, a message, a call, a page, a tool, each with how much of
    /// its text was on screen (``StartWords/sheetBody``, built for what this
    /// xbind takes; D253, D266). `standing`: it gives a standing approval.
    func approve(id: String, body: JSONValue, standing: Bool = false, reread: Bool = true) async -> DelegateOutcome {
        let out = await decideBody(body) { DelegateRoute.approve(id, $0) }
        if reread { await afterDecision(id, standing: standing) }
        return out
    }

    /// Try again: a start that failed for a reason not its agent's is a
    /// ticket again, with the picks the sheet shows (`POST …/retry`).
    func retry(id: String, body: JSONValue) async -> DelegateOutcome {
        let out = await decideBody(body) { DelegateRoute.retry(id, $0) }
        await afterDecision(id, standing: false)
        return out
    }

    /// Deny — with `note`, "Deny and tell my agent" (D269): the person's own
    /// words, sent only where this xbind takes them (the chrome offers the
    /// field only then: ``takesNote``). `reread`: read the lists again after
    /// (a group decision reads them once, at its end).
    func deny(_ r: DelegateRequest, note: String = "", reread: Bool = true) async -> DelegateOutcome {
        let out = await decide(DelegateRoute.deny(r.id, note: takesNote ? note : ""))
        if reread { await afterDecision(r.id, standing: false) }
        return out
    }

    /// After a group decision (D269): the state and the lists, once.
    func afterGroup() async {
        await readState()
        await readRequests()
        await readChangesets()
    }

    private func afterDecision(_ id: String, standing: Bool) async {
        await readState()
        await readRequests()
        await request(id)
        if standing { await readApprovals() }
    }

    func takeBack(_ a: StandingApproval) async -> String? {
        let out = await decide(DelegateRoute.takeBack(a.id))
        await readApprovals()
        await readState()
        await readRequests() // (a take-back may answer {voided: […]}: those requests are expired now, D372)
        if case .failed(let why) = out { return why }
        return nil
    }

    /// Approves the ticked items of a change set; xbind asks for a recent
    /// sign-in first when it has none (`.stepUp`).
    ///
    /// `signin`: the start lines whose sign-in goes in (D268: Apply accepts
    /// each line the review warned names it, unless started without), and
    /// `seen` what each showed — said only to an xbind that takes it
    /// (`plan-seen`). `confirm`: each chosen line that disables or deletes
    /// a tile, its tile's path as its person confirmed it (D353).
    func apply(_ set: AdminChangeSet, items: [Int], password: String = "", signin: [Int] = [], seen: [Int: String] = [:], confirm: [Int: String] = [:]) async -> DelegateOutcome {
        let out = await decide(DelegateRoute.apply(set.id, items: items, password: password, signin: signin,
                                                   seen: takes.contains(StartWords.planSeen) ? seen : nil, confirm: confirm), sentPassword: !password.isEmpty)
        await readState()
        await readChangesets()
        return out
    }

    /// Reject — with `note`, "Reject and tell my agent" on the person's own
    /// proposal (D269; never another person's request to an admin).
    func reject(_ set: AdminChangeSet, note: String = "", reread: Bool = true) async -> DelegateOutcome {
        let out = await decide(DelegateRoute.reject(set.id, note: takesNote && set.from.isEmpty ? note : ""))
        if reread {
            await readState()
            await readChangesets()
        }
        return out
    }

    /// A NEW change set that undoes what was applied — to review like any
    /// other; nothing is undone by this.
    func undo(_ set: AdminChangeSet) async -> DelegateOutcome {
        let out = await decide(DelegateRoute.undo(set.id))
        await readState()
        await readChangesets()
        return out
    }

    /// Sends the lines of a plan that need an admin to the workspace's
    /// admins, as a request from the person — their own tap.
    func ask(_ set: AdminChangeSet) async -> DelegateOutcome {
        let out = await decide(DelegateRoute.ask(set.id))
        await readChangesets()
        return out
    }

    /// Pause at once (the safe direction), or resume — the person's own tap.
    func setPaused(_ paused: Bool) async -> String? {
        let out = await decide(DelegateRoute.setPaused(paused))
        if case .done(let j) = out, let s = DelegateState(json: j) { state = s } else { await readState() }
        if case .failed(let why) = out { return why }
        if case .gone(let why) = out { return why }
        return nil
    }

    func setAdminChanges(_ on: Bool) async -> String? {
        let out = await decide(DelegateRoute.setAdminChanges(on))
        if case .done(let j) = out, let s = DelegateState(json: j) { state = s } else { await readState() }
        if case .failed(let why) = out { return why }
        return nil
    }

    /// One of the web and MCP settings (D239; ``NetPref/id``). xbind refuses
    /// one its workspace policy has off (409, in its words).
    func setNet(_ id: String, _ on: Bool) async -> String? {
        guard let req = DelegateRoute.setNet(id, on) else { return nil }
        let out = await decide(req)
        if case .done(let j) = out, let s = DelegateState(json: j) { state = s } else { await readState() }
        switch out {
        case .done: return nil
        case .failed(let why), .gone(let why), .stopped(_, let why), .changed(_, let why): return why
        case .stepUp, .unseen: return "That couldn't be saved."
        }
    }

    func audit(before: Date? = nil) async -> [AuditRow]? {
        guard let j = await get(DelegateRoute.audit(before: before)) else { return nil }
        return AuditRow.list(j)
    }

    func prefs() async -> JSONValue? { await get(DelegateRoute.prefs) }
    func providers() async -> JSONValue? { await get(DelegateRoute.providers) }

    func setPrefs(_ patch: JSONValue) async -> JSONValue? {
        guard let r = try? await send(DelegateRoute.setPrefs(patch)), r.isSuccess else { return nil }
        return try? r.json()
    }

    // MARK: From a notification (D241; App/Push/AgentNotifications.swift)

    /// One request as xbind reads it now, and whether xbind could be reached
    /// at all — a notification's action decides nothing on a read that
    /// didn't happen (nil with reachable: 404 or 403).
    func readForNotice(_ id: String) async -> (request: DelegateRequest?, reachable: Bool) {
        guard let r = try? await send(DelegateRoute.request(id)) else {
            unreachable = true
            return (nil, false)
        }
        unreachable = false
        guard r.isSuccess else { return (nil, r.status == 404 || r.status == 403) }
        let req = DelegateRequest(json: try? r.json())
        if let req { known[req.id] = req }
        return (req, true)
    }

    func readSetForNotice(_ id: String) async -> (set: AdminChangeSet?, reachable: Bool) {
        guard let r = try? await send(DelegateRoute.changeset(id)) else {
            unreachable = true
            return (nil, false)
        }
        unreachable = false
        guard r.isSuccess else { return (nil, r.status == 404 || r.status == 403) }
        return (AdminChangeSet(json: try? r.json()), true)
    }

    /// Sends a decision a notification's action made (``DelegateRoute``'s
    /// `…FromNotification`), and reads what changed, as the sheet does.
    func decideForNotice(_ req: APIRequest, id: String?) async -> DelegateOutcome {
        let out = await decide(req)
        await readState()
        await readRequests()
        await readChangesets()
        if let id { await request(id) }
        return out
    }

    /// A Reply from a notification: the person's text, as their message, to
    /// one of their agent's conversations — nil when it went, else why not
    /// (never a decision: this route takes a message and nothing else).
    func message(conversation: String, text: String) async -> String? {
        if holderPath.isEmpty { await readState() }
        let holder = holderPath
        guard !holder.isEmpty, AgentRoute.isConversation(conversation) else { return "Your agent isn't available here." }
        let path = "/api/" + holder.split(separator: "/").map { URLComponent.encode(String($0)) }.joined(separator: "/")
            + "/runs/\(conversation)/message"
        do {
            let r = try await send(.json("POST", path, ["text": .string(text)]))
            unreachable = false
            if r.isSuccess { return nil }
            return (try? r.json())?["error"]?.stringValue ?? APIError.statusText(r.status)
        } catch {
            unreachable = true
            return ""
        }
    }

    // MARK: The agent's own record of its cards (D325; XbinCore AgentPageCards.swift)

    /// The agent's backend's row for a card, by xbind's id: what came of a
    /// request (an end's which ended, which were kept) and when its person
    /// dismissed a plan's failure mark — added to a card drawn from xbind's
    /// own reading, never in its place.
    private(set) var pageCards: [String: PageCard] = [:]
    @ObservationIgnored private var pageSessions: [PageSession]?
    @ObservationIgnored private var pageRead: Set<Int> = []
    /// Ids looked for and not found: not looked for again until a fresh read.
    @ObservationIgnored private var pageMissed: Set<String> = []

    /// The agent's row for xbind's `ref`, filed by the conversation whose
    /// handle xbind recorded (`handle`) — looked for there first, then in the
    /// others (``PageCards/lookOrder``), once; `fresh`: read again (what came
    /// of it may be newer, or it was filed since).
    @discardableResult
    func pageCard(ref: String, handle: String, fresh: Bool = false) async -> PageCard? {
        let holder = holderPath
        guard !holder.isEmpty, DelegateID.isRequest(ref) else { return nil }
        if let c = pageCards[ref] {
            if fresh { await readPageCards(holder, c.conversation) }
            return pageCards[ref]
        }
        if !fresh, pageMissed.contains(ref) { return nil }
        if pageSessions == nil || fresh {
            guard let list = PageRoute.sessions(holder: holder), let j = await get(list) else { return nil }
            pageSessions = PageCards.sessions(j)
        }
        for conv in PageCards.lookOrder(pageSessions ?? [], handle: handle) where fresh || !pageRead.contains(conv) {
            await readPageCards(holder, conv)
            if let c = pageCards[ref] { pageMissed.remove(ref); return c }
        }
        pageMissed.insert(ref)
        return nil
    }

    private func readPageCards(_ holder: String, _ conversation: Int) async {
        guard let req = PageRoute.cards(holder: holder, conversation: conversation), let j = await get(req) else { return }
        pageRead.insert(conversation)
        for c in PageCards.cards(j, conversation: conversation) where pageCards[c.ref] != c { pageCards[c.ref] = c }
        for a in PageCards.agents(j, conversation: conversation) where pageAgents[a.session] != a { pageAgents[a.session] = a }
    }

    /// The agent's record of the tile agents it started, by xbind's session
    /// id — read with its conversations' cards (D321: one it ended itself).
    private(set) var pageAgents: [String: PageAgent] = [:]
    @ObservationIgnored private var pageAgentMissed: Set<String> = []

    /// The record of tile agent `session`, which xbind's directory says ended:
    /// whether the workspace agent ended it — from the cards read already,
    /// else looked for once in its conversations (no handle to go by).
    @discardableResult
    func pageAgent(session: String) async -> PageAgent? {
        if let a = pageAgents[session], a.status == "ended" { return a }
        let holder = holderPath
        guard !holder.isEmpty, !pageAgentMissed.contains(session) else { return pageAgents[session] }
        pageAgentMissed.insert(session)
        if pageSessions == nil {
            guard let list = PageRoute.sessions(holder: holder), let j = await get(list) else { return nil }
            pageSessions = PageCards.sessions(j)
        }
        // (a conversation read already is read again: the end is newer than that read)
        for conv in PageCards.lookOrder(pageSessions ?? [], handle: "") {
            await readPageCards(holder, conv)
            if let a = pageAgents[session], a.status == "ended" { return a }
        }
        return pageAgents[session]
    }

    /// The record of tile agent `session` read again — its failures and what
    /// resolved them (D334), which move as it fails and is sent on: the
    /// conversation that holds it, where a read found it, else looked for
    /// once in its conversations (``pageAgent(session:)``).
    @discardableResult
    func pageAgentFresh(session: String) async -> PageAgent? {
        let holder = holderPath
        guard !holder.isEmpty else { return nil }
        if let a = pageAgents[session], a.conversation > 0 {
            await readPageCards(holder, a.conversation)
            return pageAgents[session]
        }
        return await pageAgent(session: session)
    }

    /// The person's Dismiss of a decided card's failure mark (D318): kept by
    /// the agent's backend, so the card is quiet on every device — the agent
    /// isn't told, and xbind's records stay as they were. nil: done; else why
    /// not, in the backend's words (the web page's fallback when it says none).
    func dismiss(_ card: PageCard) async -> String? {
        guard let req = PageRoute.dismiss(holder: holderPath, card) else { return "It could not be dismissed." }
        do {
            let r = try await send(req)
            unreachable = false
            let j = try? r.json()
            guard r.isSuccess else { return j?["error"]?.stringValue ?? "It could not be dismissed." }
            var c = card
            c.dismissedMs = j?["dismissedMs"]?.intValue ?? Int64(Date().timeIntervalSince1970 * 1000)
            pageCards[card.ref] = c
            return nil
        } catch {
            unreachable = true
            return "It could not be dismissed: xbin can't be reached."
        }
    }

    /// What the workspace agent's card shows of this workspace (D241,
    /// AgentLiveActivity's `picture`): an agent that may act, paused, what
    /// waits, the tile agents it started that are working — counts only.
    var cardCounts: (has: Bool, paused: Bool, pending: Int, agents: Int) {
        let d = dock
        let has = (d == .page || d == .paused || d == .offline) && state?.agent.isEmpty == false && state?.held.isEmpty != false
        return (has, state?.paused ?? false, count, tileAgents.filter(\.isAgentBusy).count)
    }

    /// `make(body)` sent once: what it says was decided for this xbind
    /// beforehand (its `takes`) — never sent again stripped after a refusal.
    private func decideBody(_ body: JSONValue, _ make: (JSONValue) -> APIRequest) async -> DelegateOutcome {
        await decide(make(body))
    }

    private func decide(_ req: APIRequest, sentPassword: Bool = false) async -> DelegateOutcome {
        do {
            return DelegateOutcome.read(try await send(req), sentPassword: sentPassword)
        } catch {
            unreachable = true
            return .failed("xbin can't be reached")
        }
    }

    private func get(_ req: APIRequest) async -> JSONValue? {
        guard let r = try? await send(req) else { return nil }
        guard r.isSuccess else {
            if r.status == 403, (try? r.json())?["refusal"]?.stringValue == "no-agent" { refusedNoAgent = true }
            return nil
        }
        return try? r.json()
    }

    /// One request of the chrome's own, with the device's session — or, in a
    /// Debug build's `-XbinAgentDemo`, answered from canned xbind JSON with
    /// no network at all (AgentDemo.swift).
    private func send(_ req: APIRequest) async throws -> APIResponse {
        #if DEBUG
        if let demo = AgentDemo.shared, let canned = try demo.answer(req) { return canned }
        #endif
        guard let auth = workspace?.auth else { throw URLError(.userAuthenticationRequired) }
        return try await auth.send(req)
    }
}
