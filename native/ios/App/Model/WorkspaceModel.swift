import Foundation
import Observation
import WebKit
import XbinAgent
import XbinCore
import XbinTerm

/// One workspace: its session, catalog, events socket and web storage —
/// what its windows share (each window navigates it on its own:
/// WorkspaceNav, Navigation.swift).
@MainActor
@Observable
final class WorkspaceModel: Identifiable {
    let id: String
    private(set) var record: WorkspaceRecord
    let auth: WorkspaceAuth
    let frameTokens: FrameTokenCache
    /// How this workspace's requests reach its xbind (D204): its server, or
    /// its tunnel's loopback forwarder. Everything for this workspace goes
    /// through it; ``origin`` stays the workspace's public identity.
    let transport: any WorkspaceTransport
    /// The same object as `transport`: what an upgrade to the tunnel moves.
    @ObservationIgnored private let switchable: SwitchableTransport

    var whoami: Whoami?
    var catalog = Catalog(tiles: [])
    var layout = PersonalLayout()
    var shared = SharedScreens()
    /// Home: the screens by section (HomeModel, D125).
    var home = HomeModel()
    /// "All tiles": the web sidebar's tree (NavigatorModel, D128).
    var navigator = NavigatorModel()
    /// How this user arranged screens on their phone (the `mobile-screens`
    /// pref, per user, next to `layout`).
    var mobile = MobileScreens()
    /// What tiles report about themselves (the cards' status dots).
    var statuses = TileStatuses()
    /// Tiles whose backend is being built or is starting now (D196): the
    /// card says so until build-ok or build-error.
    var building: [String: AppEvent.BuildPhase] = [:]
    /// The person's light/dark choice in this workspace (the shell's
    /// Settings → Theme, D185): the windows showing it follow it, or the
    /// phone's appearance when it is `.system`.
    var appearance = AppearancePref.system
    /// Which of xbind's own pages this workspace serves (D181), as far as
    /// its feature list said; absent = not asked yet.
    private(set) var pages: [XbindPage: XbindPageAvailability] = [:]
    /// Where a page opens next (the mobile page: `#<screen>`, D348).
    @ObservationIgnored private var pageFragments: [XbindPage: String] = [:]
    /// Home has loaded once (screens can say "gone" rather than "loading") —
    /// from the device's snapshot or the network (D348).
    var homeLoaded = false
    /// The catalog came (from the snapshot or the network): a tile it
    /// doesn't list is unknown, not yet to come (``surfaceWhenKnown(for:)``).
    var catalogLoaded = false
    /// The last refresh couldn't reach the workspace: Home and the screens
    /// say "Offline" and keep showing what they have (D348).
    var offline = false
    /// When the snapshot Home was painted from was taken (nil: none).
    var paintedAt: Date?
    /// A refresh has started since launch: what a snapshot painted is read
    /// again once at least (``needsFirstRefresh``).
    @ObservationIgnored private(set) var refreshedOnce = false
    /// Nothing read from the network yet this launch (whoami may come from
    /// the device's snapshot, D348).
    var needsFirstRefresh: Bool { whoami == nil || !refreshedOnce }
    /// The answers Home is built from, as they came: what the snapshot keeps.
    @ObservationIgnored var raw = HomeRaw()
    /// The workspace's packs of native code on the device (D349).
    @ObservationIgnored private(set) lazy var packs: PackLibrary = makePacks()
    /// When each screen's packs were last preloaded (D348).
    @ObservationIgnored var preloadedAt: [String: Date] = [:]
    /// The tiles' own small stores (`xbin.native.store`, D350): per
    /// workspace, beside its packs, out of backups; removed with them.
    @ObservationIgnored private(set) lazy var tileStore = NativeTileStore(
        backend: FileStoreBackend(directory: WorkspaceCacheDir.tileStore(id)))
    var sessions: [TermDirectoryEntry] = [] {
        didSet { if sessions != oldValue { tileSessions = TermDirectory.byTile(sessions) } }
    }
    /// What runs on each tile, counted (the rows' and cards' badges, D128):
    /// follows `sessions`, which the `term` events keep live.
    private(set) var tileSessions: [String: TileSessions] = [:]
    /// The coding agents' names as the catalog says them (`GET
    /// /agent/providers`), for a tile's agent note (D301): the well-known
    /// ones until it answered.
    private(set) var codingAgentNames: [String: String] = StartWords.providerNames
    /// Counts the person's changes to their coding-agent preferences made in
    /// this app (Settings → Coding agents, D340): an open launcher reads
    /// what it offers again when it moves.
    var codingAgentsChanged = 0
    var loading = false
    var lastError: String?
    /// Signing in failed in a way the user must act on (re-enroll, SSO, …).
    var signInProblem: SignInError?
    var lastActivity: Date?

    /// What native tiles say about themselves (icon, badge): the navigator
    /// and the switcher show it.
    let tileMeta: TileMetaStore

    @ObservationIgnored private var dataStoreCache: WKWebsiteDataStore?
    @ObservationIgnored private var chromeStoreCache: WKWebsiteDataStore?
    /// The first message of an agent session a build chooser started: the
    /// agent screen sends it once attached (and keeps it as a draft if it
    /// can't).
    @ObservationIgnored private var pendingPrompts: [String: String] = [:]
    @ObservationIgnored private var pendingDrafts: [String: String] = [:]
    /// Tiles whose launcher the workspace agent's view opened (D233): their
    /// screen starts nothing by itself — not even the one coding agent there
    /// is — until the person taps Start or Send.
    @ObservationIgnored private var agentViewOpens: Set<String> = []
    @ObservationIgnored private(set) lazy var schemeHandler = TileSchemeHandler(workspace: self)
    @ObservationIgnored private var observer: UUID?
    /// The app's `/ws/events` socket for this workspace (live reload, agent
    /// sessions, the Needs-you inbox); AppModel opens it while a foreground
    /// window shows the workspace.
    @ObservationIgnored private(set) lazy var events: WorkspaceEvents = makeEvents()
    @ObservationIgnored private var relist: Task<Void, Never>?
    /// Each tile's agent note (D301), made when a tile's screen first showed it.
    @ObservationIgnored private var agentNotes: [String: TileAgentNoteModel] = [:]
    @ObservationIgnored private var askedNames = false
    @ObservationIgnored private var recatalog: Task<Void, Never>?
    /// The person's workspace agent here (D233): its state, what waits, and
    /// everything that grants.
    @ObservationIgnored private(set) lazy var agent = WorkspaceAgentModel(workspace: self)
    /// The person's coding agents' plan usage and accounts (D360; AgentUsageModel.swift).
    @ObservationIgnored private(set) lazy var usage = AgentUsageModel(workspace: self)
    /// The person's notification inbox here (D347; InboxModel): only where
    /// xbind lists `inbox/1`.
    @ObservationIgnored private(set) lazy var inbox = InboxModel(workspace: self)
    /// When "reachable again" goes out (``reachableAgain(_:)``, D213).
    @ObservationIgnored private var reachable = ReachableGate()

    init(record: WorkspaceRecord, transport: (any WorkspaceTransport)? = nil, keys: any DeviceKeyStore = EnclaveKeyStore(),
         sessions: any SessionStore = KeychainSessionStore()) {
        // A tunnelled record goes through its tunnel (D204), with the keys of
        // its Keychain item (KeychainTunnelVault.reconcile gave a record an
        // older app saved its `tunnel` back); one whose item is gone (a
        // restore onto another phone) goes direct.
        var record = record
        let secrets = transport == nil && record.tunnel != nil ? KeychainTunnelVault.read(record.id) : nil
        if transport == nil, record.tunnel != nil, secrets == nil { record.tunnel = nil }
        let chosen = transport ?? Self.transport(for: record, secrets: secrets)
        // The forwarder's port, kept from now on (pages keep their origin).
        if let t = chosen as? TunnelTransport, record.tunnel != nil, record.tunnel?.port != t.address.port {
            record.tunnel?.port = t.address.port
        }
        id = record.id
        self.record = record
        let switchable = SwitchableTransport(chosen)
        self.switchable = switchable
        let transport: any WorkspaceTransport = switchable
        self.transport = transport
        let auth = WorkspaceAuth(record: record, transport: transport, keys: keys, sessions: sessions,
                                 clientHeader: AppInfo.clientHeader)
        self.auth = auth
        tileMeta = TileMetaStore(workspace: record.id)
        frameTokens = FrameTokenCache { component in
            let j = try await auth.json(APIRequest("GET", FrameTokenRoute.path(component: component)))
            guard let t = FrameTokenRoute.token(from: j) else { throw APIError(status: 500, message: "no frame token") }
            return t
        }
        // Home paints at once from what the device kept (D348); refresh() reads it again underneath.
        restoreSnapshot()
    }

    /// The transport a record gets when none is given: its tunnel when it
    /// has one (D204), else its server.
    static func transport(for record: WorkspaceRecord, secrets: TunnelSecrets?) -> any WorkspaceTransport {
        #if DEBUG
        if UnreachableTransport.on { return UnreachableTransport(publicOrigin: record.server) }
        #endif
        return TunnelManager.shared.transport(for: record, secrets: secrets) ?? DirectTransport(origin: record.server)
    }

    /// Whether requests go through the workspace's tunnel.
    var isTunnelled: Bool { switchable.current is TunnelTransport }

    /// The tunnel's state (`.direct` without one).
    var tunnelStatus: TunnelStatus { TunnelManager.shared.status(of: id) }

    var title: String { record.displayTitle }
    /// The workspace's public origin: its identity — what Settings, the
    /// switcher, Handoff and "Sign in again" show and what links name. Not
    /// necessarily where requests go (``transportOrigin``).
    var origin: ServerOrigin { record.server }
    /// Where this workspace's requests go now (D204): ``origin`` on a direct
    /// connection, the tunnel's `http://127.0.0.1:<port>` otherwise.
    var transportOrigin: ServerOrigin { transport.origin }
    var userLabel: String { record.user.name ?? record.user.id }
    var canResign: Bool { record.deviceId != nil }

    /// Per-workspace web storage (§4): tiles of different workspaces never
    /// share cookies, local storage or caches.
    var dataStore: WKWebsiteDataStore {
        if let d = dataStoreCache { return d }
        let d: WKWebsiteDataStore
        if let uuid = UUID(uuidString: id) { d = WKWebsiteDataStore(forIdentifier: uuid) } else { d = .nonPersistent() }
        dataStoreCache = d
        return d
    }

    /// Where chrome tiles keep the cookie session their web ticket opens
    /// (§6.3): a store of its own, never the tiles' — a tile page must not
    /// sit next to the user's session.
    var chromeDataStore: WKWebsiteDataStore {
        if let d = chromeStoreCache { return d }
        let d: WKWebsiteDataStore
        if let uuid = Self.chromeStoreID(id) { d = WKWebsiteDataStore(forIdentifier: uuid) } else { d = .nonPersistent() }
        chromeStoreCache = d
        return d
    }

    /// The chrome store's id: the workspace's, its last byte flipped.
    static func chromeStoreID(_ workspace: String) -> UUID? {
        guard var u = UUID(uuidString: workspace)?.uuid else { return nil }
        u.15 ^= 0xFF
        return UUID(uuid: u)
    }

    func update(record r: WorkspaceRecord) {
        let wasTunnelled = record.tunnel != nil
        record = r
        Task { await auth.update(record: r) }
        AppModel.shared.save()
        // Upgraded to the workspace's tunnel (D204 §9, upgradeToTunnelIfDue):
        // every request from now on goes through it.
        if !wasTunnelled, r.tunnel != nil, !isTunnelled, let s = KeychainTunnelVault.read(id),
           let t = TunnelManager.shared.transport(for: r, secrets: s) {
            switchable.switchTo(t)
        }
    }

    var agents: AgentClient { AgentClient(transport: AgentSessionTransport(auth: auth, transport: transport)) }

    // MARK: Loading

    /// Signs in if needed, then loads whoami, the catalog, screens, the
    /// user's layout and the branding. Errors land in `lastError` /
    /// `signInProblem`; what loaded stays.
    func refresh() async {
        refreshedOnce = true
        loading = true
        defer { loading = false }
        do {
            let whoJSON = try await auth.json(APIRequest("GET", "/api/xbin/whoami"))
            let who = Whoami(json: whoJSON)
            whoami = who
            raw.whoami = whoJSON
            offline = false
            signInProblem = nil
            lastError = nil
            if !who.userID.isEmpty, who.userID != record.user.id || (who.name != record.user.name && !who.name.isEmpty) {
                var r = await auth.record
                r.user = WorkspaceUser(id: who.userID, name: who.name.isEmpty ? r.user.name : who.name)
                update(record: r)
            }
            async let comps = auth.json(APIRequest("GET", "/api/xbin/components"))
            async let scr = auth.json(APIRequest("GET", "/api/xbin/screens"))
            async let mob = auth.send(APIRequest("GET", MobileScreens.path))
            async let report = auth.json(APIRequest("GET", TileStatuses.path))
            async let theme = auth.send(APIRequest("GET", AppearancePref.path))
            let compsJSON = try await comps
            let fresh = Catalog(json: compsJSON)
            forgetTilesGone(from: catalog, to: fresh)
            catalog = fresh
            raw.components = compsJSON
            catalogLoaded = true
            let scrJSON = try? await scr
            shared = SharedScreens(json: scrJSON)
            raw.screens = scrJSON
            let layoutJSON = await loadLayout()
            layout = PersonalLayout(json: layoutJSON)
            raw.layout = layoutJSON
            if let r = try? await mob {
                let legacy = r.status == 200 ? try? r.json() : nil
                mobile = MobileScreens(json: legacy)
                raw.legacy = legacy
            }
            if let r = try? await report {
                statuses = TileStatuses(json: r)
                raw.report = r
            }
            if let r = try? await theme, r.status == 200 || r.status == 404 {
                appearance = AppearancePref(json: r.status == 200 ? try? r.json() : nil)
            }
            rebuildHome()
            saveSnapshot()
            await refreshBranding()
            await refreshSessions()
            await probePartitionsPage()
            await agent.refresh()
            await upgradeToTunnelIfDue()
            lastActivity = Date()
        } catch let e as SignInError {
            signInProblem = e
            lastError = e.description
        } catch {
            lastError = describe(error)
            offline = NetworkFailure.isNetwork(error)
        }
    }

    /// Re-reads the `layout` or `mobile-screens` pref and rebuilds Home.
    func reloadScreens(key: String) async {
        if key == MobileScreens.key {
            guard let r = try? await auth.send(APIRequest("GET", MobileScreens.path)), r.status == 200 || r.status == 404 else { return }
            raw.legacy = r.status == 200 ? try? r.json() : nil
            mobile = MobileScreens(json: raw.legacy)
            rebuildHome()
            saveSnapshot()
        } else {
            layoutChanged(await loadLayout())
        }
    }

    /// Re-reads the person's theme (a `prefs` event said it changed).
    func reloadAppearance() async {
        guard let r = try? await auth.send(APIRequest("GET", AppearancePref.path)), r.status == 200 || r.status == 404 else { return }
        appearance = AppearancePref(json: r.status == 200 ? try? r.json() : nil)
    }

    func rebuildHome() {
        home = HomeModel(catalog: catalog, layout: layout, shared: shared, whoami: whoami)
        // All tiles: the web sidebar's tree of tiles — its web screens are the web's, not the app's (D348)
        var tilesOnly = layout
        tilesOnly.screens = []
        var sharedTiles = shared
        sharedTiles.org = []
        navigator = NavigatorModel(catalog: catalog, layout: tilesOnly, shared: sharedTiles, whoami: whoami)
        homeLoaded = true
    }

    /// The shell's `layout` pref, as stored. It lives in the `root` bucket
    /// (the shell is `/c/root/`), which the app's session reads without a
    /// frame token; builds before D125 read `shell`'s (a frame token for
    /// shell), so a layout only there is still found.
    private func loadLayout() async -> XbinCore.JSONValue? {
        if let r = try? await auth.send(LayoutPref.get(LayoutPref.path, writer: AppSettings.installID)) { // (the writer, as on its writes: D363)
            if r.status == 200 { return try? r.json() }
            if r.status != 404 { return nil }
        }
        guard let t = try? await frameTokens.token(for: LayoutPref.legacyComponent) else { return nil }
        let r = try? await transport.send(APIRequest("GET", LayoutPref.path,
                                                     headers: [TileScheme.frameTokenHeader: t,
                                                               TileScheme.clientHeader: AppInfo.clientHeader]), to: origin)
        guard let r, r.status == 200 else { return nil }
        return try? r.json()
    }

    // MARK: Screens (D125, D348: the app's own mobile screens — MobileScreensModel.swift)

    /// The tiles a mobile screen shows, in its cards' order (where "back"
    /// goes from a tile).
    func tilesOnPhone(_ s: ScreenInfo) -> [String] { s.tiles }

    /// Creates a tile (`POST /api/xbin/create`) and, for a personal screen
    /// `onScreen`, places it on the screen's web layout too (org screens
    /// keep their draft/revision flow on the web; the phone arrangement is
    /// the caller's). Its path.
    func createTile(name: String, owner: String, onScreen: String?) async throws -> String {
        guard let req = TileCreate.request(name: name, owner: owner), let path = TileCreate.tilePath(name: name) else {
            throw APIError(status: 400, message: "Enter a name with letters or digits.")
        }
        _ = try await auth.call(req)
        if let comps = try? await auth.json(APIRequest("GET", "/api/xbin/components")) {
            catalog = Catalog(json: comps)
            raw.components = comps
        }
        // (a web screen of the person's only: a mobile screen places its new card itself, MobileScreenEditor)
        if let id = onScreen, let s = home.screen(id), s.kind == .personal, !s.isMobile,
           let r = try? await auth.send(LayoutPref.get(LayoutPref.path, writer: AppSettings.installID)), r.status == 200,
           let next = LayoutPref.adding(tile: path, toScreen: id, in: try? r.json()) {
            if (try? await auth.call(LayoutPref.put(LayoutPref.path, next, writer: AppSettings.installID))) != nil {
                layout = PersonalLayout(json: next)
            }
        }
        rebuildHome()
        return path
    }

    /// Words for the composer of a new agent session on `tile` (a draft
    /// handed over from the workspace agent's conversation, D233): kept
    /// until that tile's launcher takes them, never sent by this.
    func setPendingDraft(_ text: String, tile: String) { pendingDrafts[tile] = text.isEmpty ? nil : text }
    func takePendingDraft(_ tile: String) -> String? { pendingDrafts.removeValue(forKey: tile) }
    /// …and from that launcher to the session the person started there
    /// (its screen is a new one): by the session's id, still unsent.
    func setPendingDraft(_ text: String, session: String) { pendingDrafts["session:" + session] = text.isEmpty ? nil : text }
    func takePendingDraft(session: String) -> String? { pendingDrafts.removeValue(forKey: "session:" + session) }

    /// The workspace agent's view opened a new session of `tile` (its
    /// launcher): the screen that shows it creates nothing until the person
    /// taps (AgentLaunch). Taken once, by that screen.
    func markOpenedByAgentView(tile: String) { agentViewOpens.insert(tile) }
    func takeOpenedByAgentView(_ tile: String) -> Bool { agentViewOpens.remove(tile) != nil }

    func setPendingPrompt(_ text: String, session: String) { pendingPrompts[session] = text }
    func takePendingPrompt(_ session: String) -> String? { pendingPrompts.removeValue(forKey: session) }

    func refreshBranding() async {
        guard let j = try? await auth.json(APIRequest("GET", "/api/xbin/branding")) else { return }
        var r = record
        r.branding = BrandingCache(response: j, fetchedAt: Date())
        if r.branding != record.branding { update(record: r) }
    }

    func refreshSessions() async {
        guard let r = try? await auth.call(APIRequest("GET", TermDirectory.listPath())) else { return }
        sessions = TermDirectory.decode(r.body)
    }

    /// Agent sessions waiting on this user (the Needs-you inbox).
    var needsYou: [TermDirectoryEntry] { sessions.filter(\.needsYou) }

    /// The note a tile's screen shows about the coding agents on it (D301):
    /// one per tile, kept while the app runs.
    func agentNote(for tile: String) -> TileAgentNoteModel {
        if let n = agentNotes[tile] { return n }
        let n = TileAgentNoteModel(tile: tile, workspace: self)
        agentNotes[tile] = n
        return n
    }

    /// Reads the coding agents' names once (a note has a session to name).
    func askCodingAgentNames() {
        guard !askedNames else { return }
        askedNames = true
        Task { [weak self] in
            guard let list = try? await self?.agents.providers() else { self?.askedNames = false; return }
            guard let self else { return }
            var names = self.codingAgentNames
            for p in list { names[p.id] = p.name }
            self.codingAgentNames = names
        }
    }

    /// Everything that waits for the person here: those sessions, and what
    /// their workspace agent asked — approvals and proposed admin changes
    /// (D233). The inbox lists them; the badges count them.
    var needsYouCount: Int { needsYou.count + agent.needs.count }

    // MARK: Live events

    private func makeEvents() -> WorkspaceEvents {
        let client = AppInfo.clientHeader
        let transport = self.transport
        let e = WorkspaceEvents(auth: auth, endpoint: { try await transport.ready() }, makeSocket: { url, bearer, signal in
            URLSessionEventSocket(url: url, bearer: bearer, clientHeader: client, configuration: transport.socketConfiguration(),
                                  signal: signal)
        })
        e.userID = { [weak self] in self?.whoami?.userID ?? self?.record.user.id ?? "" }
        e.onTerm = { [weak self] t in self?.apply(t) }
        e.onReachable = { [weak self] in self?.reachableAgain("its events socket is back after a failure") }
        let tokens = frameTokens
        e.onCodeChange = { tile in await tokens.invalidate(tile) }
        e.onEvent = { [weak self] ev in
            // a tile switched off or on, deleted or restored, moved between partitions (its `reload`), a partition
            // mode change: the catalog is read again, once for a burst — a phone's screen draws the tile's card from it
            if ev.rereadsCatalog { self?.scheduleCatalog() }
            switch ev {
            case .tileStatus(let tile, let level, let message, let transient):
                self?.statuses.apply(tile: tile, level: level, message: message, transient: transient)
            case .build(let tile, let phase, _):
                self?.building[tile] = phase == .start || phase == .starting ? phase : nil
            case .prefs(let component, let key, let writer):
                // The person chose another theme (the web shell's settings):
                // the windows showing this workspace follow.
                if AppearancePref.concerns(component: component, key: key) {
                    Task { await self?.reloadAppearance() }
                    return
                }
                // Another client (the web shell, another phone) changed the
                // layout or the phone arrangement: Home and the screens follow.
                guard LayoutPref.concernsHome(component: component, key: key, writer: writer, me: AppSettings.installID) else { return }
                Task { await self?.reloadScreens(key: key) }
            case .delegate(let d):
                // The person's delegation changed (D233): the agent's chrome
                // reads again what the event names.
                self?.agent.handle(d)
            case .partitions(let tile, let op) where op == "mode" || op == "state":
                // A tile's partition mode or switch request changed (D181):
                // its row's marker, and whether it is paused, did too — and
                // what the device kept of it was another partition's (D348).
                self?.forgetDeviceData(tile) // (a `mode`'s catalog re-read: AppEvent.rereadsCatalog, above)
            case .tileChanged(let tile, let keys, _, _):
                // The tile's own code said its data changed (D349): a live
                // runtime hears it, a kept card on screen is refreshed.
                if let self { NativeRuntimePool.shared.tileChanged(self, tile, keys: keys) }
            case .notifications(let n):
                // The person's inbox moved (D347): its counts, a sweep, the phone follows.
                self?.inbox.handle(n)
            case .agentUsage(let u):
                // what a coding agent of theirs said of its account and plan usage (D360): Settings and the agent header follow
                self?.usage.hear(u)
            default:
                break
            }
        }
        e.onBranding = { [weak self] in Task { await self?.refreshBranding() } }
        e.onNativeSwitch = { [weak self] in Task { await self?.refreshWhoami() } }
        // A gap may have hidden a `native` too: re-read whoami with the list.
        e.onResync = { [weak self] in
            self?.scheduleRelist()
            // …and what a tile's agent note says (D301): events sent while the socket was down are lost
            if let notes = self?.agentNotes.values { for n in notes { n.refresh() } }
            Task { await self?.refreshWhoami() }
            // …and a request, a decision or a pause (D233)
            Task { await self?.agent.refresh() }
            // …and a partition mode change (D181) — only where a row
            // carries `partition`: an older xbind's catalog isn't re-read.
            if self?.catalog.tiles.contains(where: { $0.partition != nil }) == true { self?.scheduleCatalog() }
            // …and the inbox's rows changed meanwhile (D347).
            self?.inbox.scheduleSweep()
            // …and a usage snapshot said meanwhile (D360), where something reads it
            if self?.usage.loaded == true { Task { await self?.usage.load() } }
            // …and a layout or arrangement written meanwhile (a `prefs`).
            Task {
                await self?.reloadScreens(key: "layout")
                await self?.reloadScreens(key: MobileScreens.key)
            }
        }
        return e
    }

    /// Re-reads whoami alone — the workspace's native-runtime switch changed
    /// (`native` on the events socket, plans/native.md §23). Tile screens
    /// pick their surface from it (surfaceKind), so an open native view
    /// falls back to its web page at once, and new tiles open as pages.
    /// A failed read keeps what was known.
    func refreshWhoami() async {
        guard let j = try? await auth.json(APIRequest("GET", "/api/xbin/whoami")) else { return }
        let who = Whoami(json: j)
        guard !who.userID.isEmpty else { return }
        whoami = who
    }

    /// A `term` event: a status summary updates its row in place (the
    /// Needs-you inbox follows it live), anything else re-lists.
    func apply(_ t: TermEvent) {
        agent.sessionsChanged() // a tile agent's card in the agent's conversation follows it
        agentNotes[t.component]?.handle(t) // the tile's agent note, while a strip shows it (D301)
        // (a summary says whether the session waits for its person's sign-in, D267: the inbox, the badges and the
        // workspace agent's card follow it)
        guard t.op == .status,
              let updated = TermDirectory.apply(statusOf: t.id, status: t.status, pending: t.pending, questions: t.questions,
                                                needsSignin: t.needsSignin, to: sessions) else {
            scheduleRelist()
            return
        }
        let before = sessions.first { $0.id == t.id }
        let after = before?.applying(status: t.status, pending: t.pending, questions: t.questions, needsSignin: t.needsSignin)
        sessions = updated
        // A tap for the person watching that session.
        guard AppModel.shared.isShowingAgent(workspace: id, session: t.id) else { return }
        switch TermDirectory.change(from: before, to: after) {
        case .settled?: Haptics.settle()
        case .needsYou?: Haptics.needsYou()
        case .failed?: Haptics.failed()
        case nil: break
        }
    }

    /// Re-reads the catalog once for a burst of changes (`partitions` mode
    /// events, D181), then Home and whether the partitions page is linked.
    func scheduleCatalog() {
        guard recatalog == nil else { return }
        recatalog = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 250_000_000)
            await self?.reloadCatalog()
            self?.recatalog = nil
        }
    }

    private func reloadCatalog() async {
        guard let j = try? await auth.json(APIRequest("GET", "/api/xbin/components")) else { return }
        let next = Catalog(json: j)
        guard next != catalog else { return }
        forgetTilesGone(from: catalog, to: next)
        catalog = next
        raw.components = j
        rebuildHome()
        saveSnapshot()
        await probePartitionsPage()
    }

    /// Re-reads the session directory once for a burst of changes.
    func scheduleRelist() {
        guard relist == nil else { return }
        relist = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 250_000_000)
            await self?.refreshSessions()
            self?.relist = nil
        }
    }

    /// Signs in now (the user tapped "sign in"), surfacing the problem.
    func signIn() async {
        do {
            _ = try await auth.signIn()
            signInProblem = nil
            await refresh()
        } catch let e as SignInError {
            signInProblem = e
        } catch {
            lastError = describe(error)
        }
    }

    // MARK: Navigation
    //
    // Navigation is per window (WorkspaceNav, Navigation.swift): a screen
    // acts on its own window's — `@Environment(WorkspaceNav.self)` — never
    // on "the focused window", so a page in a background window can't push
    // onto, or navigate, the window in front.

    /// Opens `s` full screen in a window's navigation, over the screen it
    /// sits on — the one shown when it's there — or Home: where back goes.
    func open(_ s: Surface, in nav: WorkspaceNav) {
        let screen = WorkspaceNav.screen(for: s, current: nav.screenID) { path, current in
            self.home.screenID(containing: path, preferring: current, tiles: self.tilesOnPhone)
        }
        nav.open(s, on: screen)
        lastActivity = Date()
    }

    /// Restores a window's place (a launch, a new window's value).
    func restore(_ t: WindowTarget, in nav: WorkspaceNav) {
        nav.restore(screen: t.screen, surface: t.surface)
    }

    func open(link: DeepLink, in nav: WorkspaceNav) {
        switch link {
        case .tile(_, let tile, let fragment): open(.tile(tile, fragment: fragment), in: nav)
        case .terminal(_, let session):
            open(.terminal(cwd: sessions.first { $0.id == session }?.cwd ?? "", session: session), in: nav)
        case .agent(_, let session): open(.agent(cwd: nil, session: session), in: nav)
        case .agentJob(_, let id):
            // a scheduled job's push (D346): the job, in its tile's Scheduled tool
            Task {
                if let r = try? await auth.send(AgentJobRoute.get(id)), r.isSuccess, let j = AgentJob(json: try? r.json()) {
                    open(.sessions(tile: j.tile, show: .scheduled(id)), in: nav)
                } else {
                    nav.goHome()
                }
            }
        case .page(_, let page): openPage(page, in: nav)
        default: nav.goHome()
        }
    }

    // MARK: xbind's pages (D181)

    /// Opens one of xbind's own pages in `nav` — in a web view of its own,
    /// signed in (XbindPageScreen) — once the workspace says it serves it.
    /// One that doesn't (an older xbind) or can't say now opens the
    /// workspace, as an app that doesn't know the link does.
    func openPage(_ page: XbindPage, fragment: String? = nil, in nav: WorkspaceNav) {
        setPageFragment(page, fragment)
        Task {
            if await availability(of: page) == .served {
                open(.page(page), in: nav)
            } else {
                nav.goHome()
            }
        }
    }

    /// Where `page`'s next web ticket lands (its `#fragment`): the debugger's
    /// cover sets it before its page loads (AgentDiagnose.swift).
    func setPageFragment(_ page: XbindPage, _ fragment: String?) { pageFragments[page] = fragment }

    /// Whether the workspace serves `page`: asked once it said so (a
    /// feature xbind lists doesn't go away), asked again otherwise.
    func availability(of page: XbindPage) async -> XbindPageAvailability {
        if pages[page] == .served { return .served }
        let r = try? await auth.send(page.featuresRequest)
        let a = XbindPageAvailability.from(r, page: page)
        pages[page] = a
        return a
    }

    /// Asks for the partitions page's feature where the settings entry
    /// could show (a person who sees a partitioned tile): an older xbind,
    /// whose rows never carry `partition`, is never asked.
    func probePartitionsPage() async {
        guard pages[.partitions] != .served, PartitionsEntry.worthProbing(catalog: catalog, whoami: whoami) else { return }
        _ = await availability(of: .partitions)
    }

    /// Settings links "Your partitions" (I13): the page served, a person,
    /// a partitioned tile in sight.
    var showsPartitionsEntry: Bool {
        PartitionsEntry.shown(availability: pages[.partitions] ?? .unknown, catalog: catalog, whoami: whoami)
    }

    /// Where a page's web view goes: its one-shot web ticket, redeemed in
    /// that view (the chrome store, D125) — or why it can't open. Never
    /// the plain page (XbindPageTicket).
    func pageDestination(_ page: XbindPage) async -> XbindPageTicket.Outcome {
        do {
            let fragment = pageFragments[page]
            let r = try await auth.send(WebTicket.request(next: page.next(fragment: fragment)))
            // The view opens it where requests go (a tunnel's forwarder, D204):
            // a ticket xbind built on the signed origin moves there.
            let at = try await transport.ready()
            return XbindPageTicket.outcome(r, origin: at, signedOrigin: record.signedOrigin, page: page, fragment: fragment)
        } catch {
            return .failed(describe(error))
        }
    }

    func tile(_ path: String) -> TileInfo? { catalog[path] }

    /// How `tile` opens: native only when the tile has a native UI, this
    /// xbind serves runtimes and hasn't turned them off
    /// (`whoami.native.runtime` ≥ 1), and neither the user nor the remote
    /// kill switch did (AppModel.runtimeGate).
    func surfaceKind(for tile: TileInfo) -> TileSurface {
        TileSurface.pick(tile, serverRuntime: whoami?.nativeRuntime, forceWeb: AppSettings.forcesWeb(id, tile.path),
                         runtimeOff: AppModel.shared.runtimeGate != nil)
    }

    /// Why native views are off in this workspace (nil: they're on).
    var runtimeGate: NativeRuntimeGate? {
        AppModel.shared.runtimeGate ?? NativeRuntimeGate.workspace(nativeRuntime: whoami?.nativeRuntime, loaded: whoami != nil)
    }

    // MARK: Chrome tiles

    /// Where a chrome tile's web view goes first (§6.3): a one-shot ticket
    /// for this device's session (`POST /api/xbin/web-ticket`, D100),
    /// redeemed inside that web view — the workspace shows "Continue as
    /// <name>", one tap gives the view its own cookie session — or the
    /// plain page on an xbind without the route or for a session that
    /// can't have one (WebHandoff.swift).
    func chromeURL(path: String) async -> URL? {
        let r = try? await auth.send(WebTicket.request(next: path))
        // Where the view goes is where requests go (a tunnel's forwarder,
        // D204); a ticket on the signed origin moves there (WebTicket).
        let at = (try? await transport.ready()) ?? transportOrigin
        return WebTicket.destination(r, origin: at, signedOrigin: record.signedOrigin, next: path)?.url
    }

    func describe(_ error: any Error) -> String {
        if let e = error as? APIError { return e.description }
        if let e = error as? SignInError { return e.description }
        if let e = error as? URLError { return e.localizedDescription }
        return String(describing: error)
    }

    // MARK: The tunnel (D204)

    /// The tunnel came up and answered (after a background, a drop, a
    /// network change — D211): what is open recovers in place. The events
    /// socket connects now (not at the end of its backoff), the workspace is
    /// reachable again (``reachableAgain(_:)``), and the tunnel's config is
    /// read again.
    func tunnelCameUp() {
        events.nudge()
        reachableAgain("its tunnel came up")
        Task { await refreshTunnel() }
    }

    /// The way to the workspace works again after it had failed — its
    /// tunnel came up, or its events socket opened after a drop, whatever
    /// the transport (D213): open pages hear it (WebTileController: a page
    /// whose load failed loads again, the others get `online`). At once,
    /// then at most once per quiet spell (ReachableGate).
    func reachableAgain(_ why: String) {
        switch reachable.signal(at: Date()) {
        case .now:
            postReachable(why)
        case .after(let s):
            Task { [weak self] in
                try? await Task.sleep(nanoseconds: UInt64(s * 1e9))
                guard let self else { return }
                self.reachable.fired(at: Date())
                self.postReachable(why)
            }
        case .none:
            break
        }
    }

    private func postReachable(_ why: String) {
        tunnelLog("reachable again: \(why)", workspace: id)
        NotificationCenter.default.post(name: .xbinWorkspaceReachable, object: id)
    }

    /// After each connect: the ticket, relay and token as the workspace has
    /// them now (`GET /api/xbin/app-tunnel/client`, over the tunnel), kept
    /// in the Keychain item and the record — how a relay rotation or a new
    /// ticket reaches the device.
    func refreshTunnel() async {
        guard var s = KeychainTunnelVault.read(id), let j = try? await auth.json(APIRequest("GET", TunnelClientConfig.path)),
              let c = try? TunnelClientConfig(json: j) else { return }
        s.apply(c)
        await KeychainTunnelVault().save(s, workspace: id)
        TunnelManager.shared.secretsChanged(id, s)
        var r = record
        let info = s.info(port: r.tunnel?.port)
        if r.tunnel != info {
            r.tunnel = info
            update(record: r)
        }
    }

    /// The forwarder listens on `port`: the record keeps it, so pages keep
    /// their origin across launches.
    func tunnelPortChanged(_ port: Int) {
        guard var t = record.tunnel, t.port != port else { return }
        t.port = port
        var r = record
        r.tunnel = t
        update(record: r)
    }

    // MARK: Teardown

    /// Forgets everything local about this workspace (the server keeps the
    /// device until it is removed there, or removes it now if reachable).
    func forget(removeDevice: Bool) async {
        if removeDevice, let dev = record.deviceId {
            _ = try? await auth.send(APIRequest("DELETE", "\(AppAuthRoute.devices)/\(URLComponent.encode(dev))"))
        }
        await auth.signOut()
        await EnclaveKeyStore().deleteKey(workspace: id)
        await TunnelManager.shared.forget(id)
        await KeychainTunnelVault().delete(workspace: id)
        if let chrome = Self.chromeStoreID(id) {
            chromeStoreCache = nil
            _ = WKWebsiteDataStore(forIdentifier: chrome) // (as below: WebKit must have seen it)
            try? await WKWebsiteDataStore.remove(forIdentifier: chrome)
        }
        if let uuid = UUID(uuidString: id) {
            dataStoreCache = nil
            // WebKit crashes (SIGSEGV, iOS 27 simulator) removing a data
            // store it hasn't seen in this process — a workspace whose web
            // tiles weren't opened since launch. Naming it first sets WebKit
            // up for it; the object goes at once, so it isn't "in use".
            _ = WKWebsiteDataStore(forIdentifier: uuid)
            try? await WKWebsiteDataStore.remove(forIdentifier: uuid)
        }
        NativeStateFile.removeAll(workspace: id)
        NativeRuntimePool.shared.forget(workspace: id)
        tileMeta.removeAll()
        TileIconCache.shared.forget(id) // its tiles' plates (D369)
        clearDeviceCache()
    }
}

extension Notification.Name {
    /// The way to a workspace works again after it had failed — its tunnel
    /// came up, or its events socket opened after a drop (D213; posted by
    /// ``WorkspaceModel/reachableAgain(_:)``); `object` is the workspace's
    /// id. Open pages that failed load again, the others hear `online`.
    static let xbinWorkspaceReachable = Notification.Name("dev.xbin.workspace.reachable")
}
