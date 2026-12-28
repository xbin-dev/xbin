import Foundation
import Observation
import XbinCore

/// A place the user was, across workspaces (the switcher's recents).
struct Recent: Codable, Hashable, Identifiable {
    var workspace: String
    var surface: Surface
    var title: String
    var at: Date
    var id: String { "\(workspace)|\(surface.title)|\(title)" }
}

/// What the add-workspace sheet opens on (Onboarding.swift).
enum AddRequest: Equatable, Identifiable {
    /// The Log in level (the switcher's "Add a workspace").
    case blank
    /// An `xbin://enroll` link (scanned or opened from outside).
    case enroll(server: ServerOrigin, code: String)
    /// A pairing link through the workspace's tunnel (D204).
    case tunnelEnroll(TunnelLink)
    /// "Sign in again" on a workspace whose device can't sign in any more:
    /// Log in, on its address; the new sign-in replaces that record.
    case signInAgain(workspace: String, server: ServerOrigin)
    /// "Pair again" on a workspace that accepts the app only over its
    /// tunnel (D204): Log in, to scan a pairing code; the new pairing
    /// replaces that record.
    case pairAgain(workspace: String)

    var id: String {
        switch self {
        case .blank: return "blank"
        case .enroll(let s, let c): return "\(s.origin)|\(c)"
        case .tunnelEnroll(let l): return "tunnel|\(l.server.origin)|\(l.code)"
        case .signInAgain(let w, _): return "again|\(w)"
        case .pairAgain(let w): return "pair|\(w)"
        }
    }
}

/// The app: its workspaces (several; fast switching, §4), the windows that
/// show them, deep links, the lock, the native-runtime switches.
///
/// Each window has its own selection and navigation (SceneModel); what the
/// workspaces share — sessions, catalogs, the events sockets — lives here
/// and in WorkspaceModel. A screen navigates its own window only
/// (`@Environment(WorkspaceNav.self)`); what arrives from outside every
/// window — a notification tap, an `xbin://` link — goes to the focused
/// one: the one the user last touched (``focusedScene``).
@MainActor
@Observable
final class AppModel {
    static let shared = AppModel()

    private(set) var workspaces: [WorkspaceModel] = []
    var recents: [Recent] = []
    /// "Require Face ID when opening the app": true until unlocked.
    var locked = AppSettings.appLock
    /// Why native tile UIs are off app-wide (Settings, the remote switch);
    /// nil = on. A workspace can still turn them off for itself.
    private(set) var runtimeGate: NativeRuntimeGate?
    /// The app is in the foreground (some window active).
    private(set) var isActive = false
    /// Coming to the front, the app's lock included: a second "active" meanwhile is the lock's own prompt going away.
    @ObservationIgnored private var arriving = false
    @ObservationIgnored private var away = true
    @ObservationIgnored private var unlocking: Task<Bool, Never>?
    /// Which workspace may ask for Face ID or Touch ID, and one prompt at a time (D408).
    nonisolated static let signInGate = SignInGate()
    /// The workspace a new window starts on (the last one picked anywhere;
    /// kept in workspaces.json).
    private(set) var lastSelectedID: String?
    /// The last run ended in the foreground (a crash, a watchdog kill) and
    /// the remote switch hasn't been read since: windows restore to their
    /// workspace, not straight into a tile (WindowTarget.restoring, §23).
    private(set) var cautiousRestore = ForegroundMark(UserDefaults.standard).lastRunEndedInForeground

    /// A link that arrived before its workspace was ready.
    @ObservationIgnored private var pendingLink: DeepLink?
    /// Records that couldn't be read by this app version (kept on save).
    @ObservationIgnored private var unreadable: [JSONValue] = []
    @ObservationIgnored private var scenes: [WeakScene] = []
    @ObservationIgnored private weak var focused: SceneModel?
    /// The remote switch's fetch in flight (one at a time).
    @ObservationIgnored private var remoteFetch: Task<Void, Never>?
    @ObservationIgnored private let foregroundMark = ForegroundMark(UserDefaults.standard)

    private struct WeakScene { weak var scene: SceneModel? }

    private init() {
        // The iroh runtime (D204), before any workspace picks its transport.
        TunnelManager.shared.installRuntime()
        let leftovers = WorkspaceListFile.freshLeftovers()
        let list = WorkspaceListFile.load()
        unreadable = list.unreadable
        // Tunnels (D204): a record an older app saved gets its tunnel back
        // from the Keychain; keys of workspaces that are gone are swept (not
        // in a Debug fresh start, whose list is empty on purpose; not when
        // the saved list couldn't be read — its workspaces may all be there;
        // never those of records this version can't read).
        let unread = Set(unreadable.compactMap { $0["id"]?.stringValue?.lowercased() })
        let records = WorkspaceListFile.isFreshStart ? list.workspaces
            : KeychainTunnelVault.reconcile(list.workspaces, sweep: WorkspaceListFile.readCleanly, keeping: unread)
        workspaces = records.map { WorkspaceModel(record: $0) }
        lastSelectedID = list.selected ?? workspaces.first?.id
        if !WorkspaceListFile.isFreshStart, let d = UserDefaults.standard.data(forKey: "recents"),
           let r = try? JSONDecoder().decode([Recent].self, from: d) { recents = r }
        runtimeGate = RemoteConfig.gate()
        forget(freshLeftovers: leftovers)
    }

    /// Debug builds' fresh start (the UI tests' onboarding): the workspaces
    /// the previous fresh start added are forgotten as Remove does it —
    /// their devices revoked, keys, sessions and web data deleted — not just
    /// dropped from the list, so the next test starts clean.
    private func forget(freshLeftovers old: [WorkspaceRecord]) {
        guard WorkspaceListFile.isFreshStart, !old.isEmpty else { return }
        cleaningUp = true
        Task {
            for r in old { await WorkspaceModel(record: r).forget(removeDevice: true) }
            cleaningUp = false
        }
    }

    /// A fresh start is still forgetting the last one's workspaces (the
    /// Welcome says so to the UI tests: `xbin-fresh-cleanup`).
    private(set) var cleaningUp = false

    func workspace(_ id: String) -> WorkspaceModel? { workspaces.first { $0.id == id } }

    func save() {
        var list = WorkspaceList(workspaces: workspaces.map(\.record), selected: lastSelectedID)
        list.unreadable = unreadable
        WorkspaceListFile.save(list)
    }

    // MARK: Windows

    /// A window appeared (its root view). True when it took a link that was
    /// waiting for a window (it shows that, not its restored place).
    @discardableResult
    func register(_ scene: SceneModel) -> Bool {
        // Its UI is about to mount (at launch, before the scene is active):
        // a crash from here on is a crash in the foreground.
        foregroundMark.enteredForeground()
        scenes.removeAll { $0.scene == nil || $0.scene === scene }
        scenes.append(WeakScene(scene: scene))
        if focused == nil { focused = scene }
        guard let link = pendingLink, let w = resolve(link) else { return false }
        pendingLink = nil
        scene.select(w.id)
        // a cold start from a notification on the agent: its router (D241); on a deleted tile: its screen (D353)
        switch link {
        case .workspaceAgent, .deletedTiles: scene.open(link: link)
        default: w.open(link: link, in: scene.nav(for: w))
        }
        return true
    }

    /// The user is in this window now (it became key or active).
    func focus(_ scene: SceneModel) {
        focused = scene
        if let id = scene.selectedID { lastSelectedID = id }
        followOpen()
    }

    /// Live windows, most recently focused first.
    var liveScenes: [SceneModel] {
        let all = scenes.compactMap(\.scene)
        guard let f = focused, all.contains(where: { $0 === f }) else { return all }
        return [f] + all.filter { $0 !== f }
    }

    /// The window the user last touched (nil before any appeared).
    var focusedScene: SceneModel? { liveScenes.first }

    /// A window picked a workspace.
    func selectedInScene(_ id: String) {
        lastSelectedID = id
        save()
        updateSockets()
    }

    /// Scene phase or selection changed: exactly the workspaces a foreground
    /// window shows keep an events socket (plans/native.md §7.7).
    func updateSockets() {
        followOpen()
        let shown = Set(liveScenes.filter(\.isForeground).compactMap(\.selectedID))
        for w in workspaces { w.events.setWanted(isActive && shown.contains(w.id)) }
    }

    /// The workspace open in front of the person: the one in the window they
    /// use, with the app active and past its lock. It alone signs in by
    /// itself (``signInGate``, D408).
    var openWorkspace: String? {
        guard isActive, !locked else { return nil }
        return liveScenes.first(where: \.isForeground)?.selectedID
    }

    /// Tells the gate which workspace is open. One just opened may ask, also
    /// after a prompt turned down before, and what waited for its session
    /// goes on: a refresh that ended without one, its live updates.
    private func followOpen() {
        let open = openWorkspace, gate = Self.signInGate
        guard open != gate.openWorkspace else { return }
        gate.setOpen(open)
        guard let open, let w = workspace(open) else { return }
        gate.release(open)
        w.events.nudge()
        if w.refreshStatus.failed { Task { await w.refresh(.front) } }
    }

    /// A window shows `w`: its first refresh — once the app is active and
    /// past its lock, which starts it for every window's workspace
    /// (``becameActive()``). A window appears a moment before that, when no
    /// workspace may sign in yet.
    func firstRefresh(_ w: WorkspaceModel) {
        guard isActive, w.needsFirstRefresh else { return }
        Task { await w.refresh(.launch) }
    }

    // MARK: Adding and removing

    /// Adopts a freshly signed-in workspace and shows it in `scene`. With
    /// `replacing` (a workspace's "Sign in again"), the new record takes
    /// that workspace's place — in the list, in every window, in recents —
    /// instead of joining as a second one; the old record's key, session
    /// and web storage go, and so does its device on the server when the
    /// same account signed in again.
    func add(_ record: WorkspaceRecord, session: SessionCredential, in scene: SceneModel?, replacing: String? = nil) async {
        let w = WorkspaceModel(record: record)
        await w.auth.adopt(session)
        if let oldID = replacing, let old = workspace(oldID), let at = workspaces.firstIndex(where: { $0.id == oldID }) {
            old.events.setWanted(false)
            workspaces[at] = w
            for i in recents.indices where recents[i].workspace == oldID { recents[i].workspace = w.id }
            for s in liveScenes where s.selectedID == oldID { s.forget(oldID); s.select(w.id) }
            saveRecents()
            let staleDevice = old.record.user.id == record.user.id ? old.record.deviceId : nil
            Task {
                await PushManager.shared.workspaceRemoved(old)
                await old.forget(removeDevice: false)
                if let dev = staleDevice, dev != record.deviceId {
                    _ = try? await w.auth.send(APIRequest("DELETE", "\(AppAuthRoute.devices)/\(URLComponent.encode(dev))"))
                }
            }
        } else {
            workspaces.append(w)
        }
        lastSelectedID = w.id
        scene?.addRequest = nil
        scene?.select(w.id)
        save()
        await w.refresh()
        PushManager.shared.workspaceAdded(w)
        if let link = pendingLink, let target = resolve(link) {
            pendingLink = nil
            let s = scene ?? focusedScene
            s?.select(target.id)
            if let s { target.open(link: link, in: s.nav(for: target)) }
        }
    }

    func remove(_ id: String, removeDevice: Bool) async {
        guard let w = workspace(id) else { return }
        w.events.setWanted(false)
        await PushManager.shared.workspaceRemoved(w)
        await w.forget(removeDevice: removeDevice)
        workspaces.removeAll { $0.id == id }
        recents.removeAll { $0.workspace == id }
        for s in liveScenes { s.forget(id) }
        if lastSelectedID == id { lastSelectedID = workspaces.first?.id }
        save()
        saveRecents()
        updateSockets()
    }

    /// Reorders the switcher (List's onMove offsets).
    func move(from: IndexSet, to: Int) {
        let moving = from.map { workspaces[$0] }
        var rest = workspaces.enumerated().filter { !from.contains($0.offset) }.map(\.element)
        let at = to - from.filter { $0 < to }.count
        rest.insert(contentsOf: moving, at: max(0, min(at, rest.count)))
        workspaces = rest
        save()
    }

    // MARK: Links

    func resolve(_ link: DeepLink) -> WorkspaceModel? {
        guard let ref = link.workspace else { return nil }
        return workspaces.first { $0.record.matches(linkWorkspace: ref) }
    }

    /// Keeps a link until its workspace exists (added, or a window appears).
    func holdLink(_ link: DeepLink) { pendingLink = link }

    /// `xbin://…` from outside a window (a notification, a widget).
    func open(url: URL) {
        guard let link = try? DeepLink(url: url) else { return }
        open(link: link)
    }

    /// A link from outside a window: the focused window follows it.
    func open(link: DeepLink) {
        if let s = focusedScene { s.open(link: link) } else { pendingLink = link }
    }

    /// Whether a foreground window shows agent session `session` of `workspace`.
    func isShowingAgent(workspace: String, session: String) -> Bool {
        guard isActive else { return false }
        return liveScenes.contains { s in
            guard s.isForeground, s.selectedID == workspace, case .agent(_, let sid)? = s.existingNav(workspace)?.surface else {
                return false
            }
            return sid == session
        }
    }

    // MARK: Recents

    func visited(_ w: WorkspaceModel, _ s: Surface, title: String) {
        w.inbox.visited(s) // the rows about exactly this place are opened (D347)
        recents.removeAll { $0.workspace == w.id && $0.surface == s }
        recents.insert(Recent(workspace: w.id, surface: s, title: title, at: Date()), at: 0)
        if recents.count > 20 { recents.removeLast(recents.count - 20) }
        saveRecents()
    }

    private func saveRecents() {
        guard !WorkspaceListFile.isFreshStart else { return }
        if let d = try? JSONEncoder().encode(recents) { UserDefaults.standard.set(d, forKey: "recents") }
    }

    // MARK: Lifecycle

    /// The app came to the foreground (scene phase active — called before
    /// the app lock or anything else awaits): the remote switch is re-read
    /// when due, first and beside everything else, so a workspace's slow
    /// network or a native tile that crashes as it mounts can't keep it from
    /// landing (§23); and the crash mark is set.
    func enteredForeground() {
        refreshRemoteSwitch()
        foregroundMark.enteredForeground()
    }

    /// All the app does on scene phase active. Here, not in XbinApp: the UI
    /// tests' stand-in for the system's prompt (FakePrompt.swift) makes the
    /// scene active too, and must do the very same.
    func sceneActive() {
        enteredForeground()
        // the permission read again; Apple asked for a token once it is allowed (D394)
        Task { await PushManager.shared.cameToFront() }
        Task { await activated() }
    }

    /// Scene phase active. Only coming from the background (or the launch)
    /// is coming to the front: iOS says "active" too when something of its own
    /// that lay over the app goes away — Control Centre, an alert, and the
    /// Face ID or Touch ID prompt itself, which so started every workspace's
    /// refresh again, and with it the next prompt (D408).
    func activated() async {
        away = false
        guard !isActive, !arriving else { updateSockets(); return }
        arriving = true
        await unlock()
        arriving = false
        guard !away else { return } // (left again from the lock)
        await becameActive()
    }

    /// Foreground, past the lock: refresh what's visible, keep push
    /// registrations right, reopen the events sockets.
    private func becameActive() async {
        Self.signInGate.release(nil) // back in the app: each may ask once more, when it is the one open
        isActive = true
        let shown = Set(liveScenes.compactMap(\.selectedID))
        // The tunnels of the workspaces on screen come up first (D204).
        TunnelManager.shared.becameActive(prewarm: shown)
        for w in workspaces { w.refresher.setActive(true) }
        updateSockets()
        // side by side (D395): one slow workspace doesn't hold the others back
        let refreshes = workspaces.map { w in
            Task { @MainActor in
                if shown.contains(w.id) { await w.refresh(.front) } else { await w.refreshSessions() }
            }
        }
        for t in refreshes { await t.value }
        await PushManager.shared.maintainAll()
        Task { await InboxNotifications.shared.compare() } // what the person put away while the app slept (D438)
        // the workspace agent (D241): notifications whose thing no longer
        // waits go, the badge and each workspace's card follow what is read
        let agents = workspaces.map { w in
            Task { @MainActor in
                await w.agent.refresh()
                await AgentNotifications.shared.sweep(w)
                await InboxNotifications.shared.sweep(w) // the inbox: what was put away, what ended (D347)
                AgentLiveActivity.shared.observe(w)
            }
        }
        for t in agents { await t.value }
        AgentNotifications.shared.updateBadge()
    }

    /// Fetches the remote switch when it is due — at once after a run that
    /// ended in the foreground — off the activation's path; the gate follows
    /// the moment it lands. At launch too (the app delegate), before any
    /// window restores.
    func refreshRemoteSwitch() {
        guard remoteFetch == nil else { return }
        let unclean = cautiousRestore
        remoteFetch = Task { [weak self] in
            let changed = await RemoteConfig.refreshIfDue(afterUncleanExit: unclean)
            guard let self else { return }
            self.remoteFetch = nil
            if changed { self.runtimeGate = RemoteConfig.gate() }
            self.cautiousRestore = false
        }
    }

    /// Background: the sockets close (reopened, and caught up, on return).
    func enteredBackground() {
        away = true
        isActive = false
        AgentNotifications.shared.scheduleRefresh() // the badge stays honest (D241)
        AgentNotifications.shared.updateBadge()
        foregroundMark.enteredBackground()
        for w in workspaces { w.refresher.setActive(false) } // no retry in the background (D395)
        updateSockets()
        // No tunnel lives in the background (D204, iroh #4289).
        TunnelManager.shared.enteredBackground()
    }

    /// Settings changed the user's native-views switch.
    func runtimeSwitchChanged() { runtimeGate = RemoteConfig.gate() }

    /// The app's lock, one prompt however many ask.
    func unlock() async {
        guard locked else { return }
        if let t = unlocking { _ = await t.value; return }
        let t = Task { await AppLock.unlock(reason: "Unlock xbin") }
        unlocking = t
        let ok = await t.value
        unlocking = nil
        if ok {
            locked = false
            followOpen()
        }
    }

    /// Needs-you counts across workspaces (the switcher and the inbox).
    var needsYouCount: Int { workspaces.reduce(0) { $0 + $1.needsYouCount } }
}
