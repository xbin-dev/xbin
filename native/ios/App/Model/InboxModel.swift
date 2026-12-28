import Foundation
import Observation
import WebKit
import XbinCore

/// The person's notification inbox in one workspace (D347, D438;
/// docs/protocol/notifications.md): the live rows as xbind last said them
/// (XbinCore's InboxMirror, read with the device's session), kept current by
/// the sweep — on every activation, on background refresh, and whenever the
/// `notifications` event says the inbox moved past what the app holds —
/// history on demand, the person's preferences, and their acts: open, read,
/// dismiss, restore, a cap. Only where the workspace lists `inbox/1`
/// (`GET /whoami` or `GET /devices/push`): against an older xbind nothing
/// here is asked and the app is what it was. With `inbox/2` a row that isn't
/// quiet stands here until it is done or put away on the phone (``stands``).
///
/// What a sweep does to the phone — the alerts of what ended taken back, the
/// badge — and what putting an alert away does is App/Push/
/// InboxNotifications.swift.
@MainActor
@Observable
final class InboxModel {
    @ObservationIgnored private unowned let workspace: WorkspaceModel
    private(set) var mirror = InboxMirror()
    /// History rows read so far (dismissed, resolved, expired), newest first.
    private(set) var history: [InboxRow] = []
    private(set) var historyCursor = ""
    private(set) var historyLoaded = false
    var prefs: InboxPrefs?
    /// What the last change or read couldn't do, in words ("" none).
    var problem = ""
    /// This app's own presses of tiles' buttons (D423), by row: under way,
    /// or what one was refused for.
    private(set) var acts: [String: InboxActsLook.Here] = [:]
    /// The features `GET /devices/push` listed (PushManager reads them
    /// there; nil: not read).
    var pushFeatures: [String]?
    /// whoami was read again to learn what the workspace has (``learn()``).
    @ObservationIgnored private var asked = false
    /// The last count kept for the badge, until the inbox was read.
    @ObservationIgnored private lazy var lastCount = AgentNoticeStore.counts(group: AppInfo.sharedKeychainGroup)[workspace.id] ?? 0
    @ObservationIgnored private var sweeping = false
    @ObservationIgnored private var again = false
    @ObservationIgnored private var scheduled: Task<Void, Never>?

    init(workspace: WorkspaceModel) {
        self.workspace = workspace
    }

    private func lists(_ f: ([String]) -> Bool) -> Bool { f(pushFeatures ?? []) || f(workspace.whoami?.features ?? []) }

    /// The workspace has the inbox (`inbox/1`).
    var enabled: Bool { lists(InboxRoute.supported) }

    /// Something says what the workspace has.
    var known: Bool { workspace.whoami != nil || pushFeatures != nil }

    /// Its phones have a state of their own (`inbox/2`): a row that isn't
    /// quiet stands until it is done or put away here. nil: not known yet.
    var stands: Bool? { lists(InboxRoute.perSurface) ? true : known ? false : nil }

    /// ``stands``, asked of the workspace when it isn't known, or is only
    /// from the device's snapshot (nil: it can't be reached).
    func learn() async -> Bool? {
        if stands == true { return true }
        if !asked {
            guard let j = try? await workspace.auth.json(APIRequest("GET", PushAPI.registrations)) else { return nil }
            pushFeatures = PushAPI.features(j)
            asked = true
        }
        return stands
    }

    /// The live rows, newest first.
    var live: [InboxRow] { mirror.live }

    /// What Needs you lists for this workspace, as the inbox's rows name it.
    var needs: Set<InboxNeed> {
        var s = Set(workspace.needsYou.map { InboxNeed.session($0.id) })
        for n in workspace.agent.needs {
            switch n.kind {
            case .request: s.insert(.request(n.id))
            case .changeset: s.insert(.changeset(n.id))
            case .retry: s.insert(.other("retry:" + n.id))
            }
        }
        return s
    }

    /// The rows the inbox section shows (not those Needs you lists above it).
    var shown: [InboxRow] { InboxList.shown(live, needs: needs) }

    /// What Needs you's list holds of this workspace that waits or stands:
    /// its own things and the inbox's rows, each thing once — a request whose
    /// alert the person put away is there still; the last count until the
    /// inbox was read.
    var listed: Int {
        guard enabled else { return workspace.needsYouCount }
        guard mirror.loaded else { return Swift.max(lastCount, workspace.needsYouCount) }
        return InboxBadge.count(rows: mirror.rows.values, needs: needs, stands: false)
    }

    /// This workspace's part of the app's badge, once the inbox was read: the
    /// phones' own count (InboxBadge) — with an xbind before `inbox/2` what
    /// the list holds.
    var badge: Int {
        guard stands == true else { return listed }
        // (a session its person must sign in has no row: Needs you alone says it)
        let rowless = Set(workspace.needsYou.filter(\.waitsForSignin).map { InboxNeed.other("signin:" + $0.id) })
        return InboxBadge.count(rows: mirror.rows.values, needs: needs.union(rowless), stands: true)
    }

    // MARK: Reading

    /// Reads what changed since the app's cursor — the whole list the first
    /// time (and after a sweep's `reset`, which lists every live row) — until
    /// xbind says nothing more follows. Returns when it began (nil: no
    /// inbox, or it failed): delivered notifications older than that whose
    /// row isn't live were handled elsewhere.
    @discardableResult
    func sweep() async -> Date? {
        guard enabled else { return nil }
        if sweeping { again = true; return nil }
        sweeping = true
        defer { sweeping = false }
        var began: Date?
        repeat {
            again = false
            let start = Date()
            if await (mirror.loaded ? readChanges() : readAll()) { began = start } else { return nil }
        } while again
        hidePutAway()
        return began
    }

    /// What was put away here and isn't told yet stays away, whatever the
    /// list says of it; one sent again since is another notification.
    private func hidePutAway() {
        let app = workspace.id
        guard let untold = PhoneAlerts.shared.with({ $0.untold(app) }), !untold.isEmpty else { return }
        let again = mirror.putAway(untold)
        if !again.isEmpty { PhoneAlerts.shared.with { $0.forget(app, rows: again) } }
    }

    private func readAll() async -> Bool {
        var items: [InboxRow] = []
        var cursor = ""
        var first: InboxPage?
        for _ in 0..<4 { // 300 live rows at most: one page of 500 holds them
            guard let j = try? await workspace.auth.json(InboxRoute.list(view: "inbox", cursor: cursor, limit: 500)),
                  let page = InboxPage(json: j) else { return false }
            if first == nil { first = page }
            items += page.items
            cursor = page.cursor
            if cursor.isEmpty { break }
        }
        guard let first else { return false }
        mirror.apply(list: items, counts: first.counts, seq: first.seq)
        return true
    }

    private func readChanges() async -> Bool {
        for _ in 0..<10 {
            guard let j = try? await workspace.auth.json(InboxRoute.sweep(since: mirror.seq)),
                  let s = InboxSweep(json: j) else { return false }
            mirror.apply(sweep: s)
            if !s.more { return true }
        }
        // (more than 5,000 changes: the next sweep goes on from here; until it is through, nothing is taken back)
        return false
    }

    /// The `notifications` event: the counts, and a sweep when it says more
    /// than the app holds (soon, once for a burst).
    func handle(_ e: InboxEvent) {
        guard enabled else { return }
        mirror.apply(counts: e.counts, seq: e.seq)
        if e.seq > mirror.seq || e.more || e.op == "prefs" { scheduleSweep(prefs: e.op == "prefs") }
    }

    /// A sweep shortly (the events socket reconnected, an event): then the
    /// phone follows it.
    func scheduleSweep(prefs reread: Bool = false) {
        guard enabled else { return }
        if reread, prefs != nil { Task { await loadPrefs() } }
        guard scheduled == nil else { return }
        scheduled = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 250_000_000)
            guard let self else { return }
            self.scheduled = nil
            await InboxNotifications.shared.sweep(self.workspace)
        }
    }

    // MARK: Acting

    private func opened(_ ids: [String]) { mirror.open(ids, stands: stands == true, at: Int64(Date().timeIntervalSince1970)) }

    /// The person opened the row (a notification's tap, a row here): a quiet
    /// one is read, everywhere; any other stands on, drawn as seen.
    func markOpened(_ id: String) async {
        // (no `inbox/1` check: a notification carries a row id only from an xbind with the inbox — and a cold
        // start from its tap comes before whoami is read)
        guard PushPayload.isRowID(id) else { return }
        opened([id])
        if let j = try? await workspace.auth.json(InboxRoute.readOne(id)), let c = InboxRoute.counts(of: j) {
            mirror.apply(counts: c.counts, seq: c.seq)
            if let row = j["row"].flatMap(InboxRow.init(json:)) { mirror.put(row) }
        }
        await InboxNotifications.shared.sweep(workspace)
    }

    /// A tile's button pressed (D423), on the phone's notification or on the
    /// row here: one request, `limit` seconds for its answer; with none, the
    /// inbox read once more says whether xbind got it all the same.
    @discardableResult
    func act(_ a: NoticeAct, limit: Double = 30, reread: Double = 10) async -> NoticeActOutcome {
        guard !a.isEmpty else { return .failed("Nothing was written.") }
        acts[a.row] = .init(count: a.count, busy: a.action.id)
        let auth = workspace.auth
        let out: NoticeActOutcome
        if let r = try? await withDeadline(limit, "a notification's button", { try await auth.send(a.request) }) {
            let json = try? r.json()
            out = NoticeActOutcome.of(a, status: r.status, json: json)
            if let row = json?["row"].flatMap(InboxRow.init(json:)) { mirror.put(row) }
            if let c = InboxRoute.counts(of: json) { mirror.apply(counts: c.counts, seq: c.seq) }
        } else if await auth.waitsToBeOpened {
            out = .failed("Open \(workspace.title) to sign in: its session on this device has ended.")
        } else {
            let read = try? await withDeadline(reread, "the inbox after it", { await self.sweep() })
            out = .unanswered(a, reread: read != nil, row: mirror.rows[a.row], workspace: workspace.title)
        }
        if case .failed(let why) = out { acts[a.row] = .init(count: a.count, why: why) } else { acts[a.row] = nil }
        return out
    }

    enum Change: String { case read, dismiss, restore }

    /// Rows put away on this phone, gone from here before xbind knows (row →
    /// the send that was seen).
    func putAway(_ rows: [String: Int]) { mirror.putAway(rows) }

    /// Tells xbind what was put away on this phone; what it took is not said
    /// again, and what it couldn't be told is kept for the next time.
    func tell(_ rows: [String: Int]) async {
        let app = workspace.id
        var left = rows
        while !left.isEmpty {
            let ids = left.keys.sorted().prefix(InboxRoute.maxIDs)
            let some = left.filter { ids.contains($0.key) }
            let auth = workspace.auth
            guard let r = try? await withDeadline(10, "putting notifications away", { try await auth.send(InboxRoute.dismiss(.seen(some))) }) else { return }
            // (refused for good — not this person's, no such route — is not asked again)
            guard r.isSuccess || (400..<500).contains(r.status) && r.status != 401 && r.status != 429 else { return }
            PhoneAlerts.shared.with { $0.told(app, some) }
            if r.isSuccess, let c = InboxRoute.counts(of: try? r.json()) { mirror.apply(counts: c.counts, seq: c.seq) }
            left = left.filter { some[$0.key] == nil }
        }
    }

    /// Dismiss, in the list: put away on the person's phones; the web's
    /// pop-up stays. Kept and told later without a connection. (An xbind with
    /// `inbox/1` alone: dismissed everywhere, as before.)
    func dismiss(_ ids: [String]) async {
        guard enabled, !ids.isEmpty else { return }
        guard stands == true else { return await change(.dismiss, .ids(ids)) }
        problem = ""
        let rows = Dictionary(ids.map { ($0, mirror.rows[$0]?.count ?? 0) }) { $1 }
        mirror.putAway(rows)
        await InboxNotifications.shared.putAwayHere(rows, in: workspace)
        await InboxNotifications.shared.sweep(workspace)
        if historyLoaded { await loadHistory() }
    }

    /// Read, dismiss or restore what `sel` names: drawn at once, xbind's
    /// word after.
    func change(_ op: Change, _ sel: InboxSelector) async {
        guard enabled else { return }
        problem = ""
        if case .ids(let ids) = sel {
            let app = workspace.id
            switch op {
            case .read: opened(ids)
            case .dismiss: mirror.putAway(Dictionary(ids.map { ($0, 0) }) { $1 })
            case .restore: PhoneAlerts.shared.with { $0.forget(app, rows: ids) }
            }
        }
        let req: APIRequest
        switch op {
        case .read: req = InboxRoute.read(sel)
        case .dismiss: req = InboxRoute.dismiss(sel)
        case .restore: req = InboxRoute.restore(sel)
        }
        do {
            let j = try await workspace.auth.json(req)
            if let c = InboxRoute.counts(of: j) { mirror.apply(counts: c.counts, seq: c.seq) }
        } catch {
            problem = workspace.describe(error)
        }
        if op == .restore || (historyLoaded && op == .dismiss) { await loadHistory() }
        await InboxNotifications.shared.sweep(workspace)
    }

    /// History, newest first: the first page, or the next with `more`.
    func loadHistory(more: Bool = false) async {
        guard enabled else { return }
        let cursor = more ? historyCursor : ""
        guard let j = try? await workspace.auth.json(InboxRoute.list(view: "history", cursor: cursor, limit: 100)),
              let page = InboxPage(json: j) else {
            problem = "History couldn't be read."
            return
        }
        let rows = page.items.filter { !$0.isLive }
        history = more ? history + rows.filter { r in !history.contains { $0.id == r.id } } : rows
        historyCursor = page.cursor
        historyLoaded = true
    }

    func loadPrefs() async {
        guard enabled else { return }
        guard let j = try? await workspace.auth.json(InboxRoute.prefs), let p = InboxPrefs(json: j) else {
            problem = "Your notification settings couldn't be read."
            return
        }
        prefs = p
    }

    /// How quiet notifications come to the person's phones.
    func setPhoneQuiet(_ v: String) async {
        guard let p = prefs else { return }
        await save(p.setting(phoneQuiet: v), was: p)
    }

    /// A source's cap (`all` lifts one — a muted tile's way back). xbind
    /// keeps the push plane's muted tiles in step (protocol page §A muted
    /// tile is a tile capped quiet).
    func setCap(_ source: String, _ cap: String) async {
        guard let p = prefs else { return }
        await save(p.setting(source, cap: cap), was: p)
    }

    private func save(_ next: InboxPrefs, was p: InboxPrefs) async {
        guard enabled else { return }
        problem = ""
        prefs = next
        do {
            let j = try await workspace.auth.json(InboxRoute.setPrefs(next))
            if let saved = InboxPrefs(json: j) { prefs = saved }
        } catch {
            prefs = p
            problem = workspace.describe(error)
        }
    }

    /// The window opened a place (RootView → AppModel.visited): the rows
    /// about exactly that place are opened — the person is looking at what
    /// they said; it ends the quiet ones.
    func visited(_ s: Surface) {
        guard enabled, mirror.loaded else { return }
        Task {
            // (the place it was opened at: a native view takes a moment to move to a link's place)
            let shown = await InboxPlaces.shown(s, in: workspace, live: false)
            let ids = InboxPresence.toRead(shown, in: mirror.rows.values, stands: stands == true)
            guard !ids.isEmpty else { return }
            await change(.read, .ids(ids))
        }
    }

    /// The place a link names is shown by a screen the windows' places don't
    /// say (the workspace agent's conversation, xbind's partitions page): as
    /// ``visited(_:)``.
    func seen(link: String) {
        Task {
            if !mirror.loaded { await sweep() }
            guard enabled else { return }
            let ids = InboxPresence.toRead(link: link, in: mirror.rows.values, stands: stands == true)
            guard !ids.isEmpty else { return }
            await change(.read, .ids(ids))
        }
    }

    /// The person is looking at a place a window of theirs shows (the app
    /// in front): the rows about it are opened — what arrived there while
    /// they were away, and what arrives while they look (its banner was held
    /// back) —, each once: one that isn't quiet stands on. The web's chrome
    /// does the same for its places.
    func readWhereShown() async {
        guard enabled, mirror.loaded else { return }
        var ids: [String] = []
        for s in AppModel.shared.liveScenes where s.isForeground && s.selectedID == workspace.id {
            guard let surface = s.existingNav(workspace.id)?.surface else { continue }
            ids += InboxPresence.toRead(await InboxPlaces.shown(surface, in: workspace), in: mirror.rows.values, stands: stands == true)
        }
        guard !ids.isEmpty else { return }
        await change(.read, .ids(Array(Set(ids))))
    }
}

/// Where a window is, as the inbox's rules read it (XbinCore InboxShown).
@MainActor
enum InboxPlaces {
    /// A surface's place: a native tile view's live hash (the agent
    /// template keeps it at its place, `c=102`), else the fragment it was
    /// opened at; the agent session; the scheduled job its sessions screen
    /// shows; xbind's page. `live` false: the place it was opened at.
    static func shown(_ s: Surface, in w: WorkspaceModel, live: Bool = true) async -> InboxShown {
        switch s {
        case .tile(let path, _, let fragment):
            var hash = fragment
            if live, let rt = NativeRuntimePool.shared.runtime(w, path),
               let h = try? await rt.webView.callAsyncJavaScript("return location.hash", arguments: [:], in: nil, contentWorld: .page) as? String {
                hash = h
            }
            return InboxShown(tile: path, hash: hash)
        case .agent(_, let session?): return InboxShown(session: session)
        case .terminal(_, let session?): return InboxShown(terminal: session)
        case .sessions(_, .scheduled(let job?)): return InboxShown(job: job)
        case .page(let p): return InboxShown(page: p)
        // a terminal, a tile's sessions screen, the build chooser: not the tile's own place
        case .agent, .terminal, .sessions, .build: return InboxShown()
        }
    }
}

extension AppModel {
    /// Whether a foreground window shows exactly the place `link` names in
    /// workspace `app` — then a notification about it needs no banner
    /// (push.md §4 step 5): the same conversation, session, job or page —
    /// a tile-wide notification at its tile — never merely the same tile.
    func isAt(app: String?, link: String) async -> Bool {
        guard let app, isActive, let w = workspace(app) else { return false }
        var place = InboxPlace(link: link)
        // an xbind without the inbox: as before, the tile alone (the feature gate: the app is what it was)
        if !w.inbox.enabled, case .tile(let t, _) = place { place = .tile(t, fragment: "") }
        for s in liveScenes where s.isForeground && s.selectedID == app {
            guard let surface = s.existingNav(app)?.surface else { continue }
            if InboxPresence.isAt(place, await InboxPlaces.shown(surface, in: w)) { return true }
        }
        return false
    }
}
