import Observation
import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer
import XbinTerm

/// The tools of a tile's sessions screen (D132). In the app "tools" means
/// these panels — never an agent's tools.
enum SessionsTool: String, CaseIterable, Identifiable {
    case deployments, code, logs, prs, scheduled
    var id: String { rawValue }

    var title: String {
        switch self {
        case .deployments: return "Live reload & deployments"
        case .code: return "Code"
        case .logs: return "Logs"
        case .prs: return "PRs"
        case .scheduled: return "Scheduled"
        }
    }

    var chip: String {
        switch self {
        case .deployments: return "Deployments"
        case .code: return "Code"
        case .logs: return "Logs"
        case .prs: return "PRs"
        case .scheduled: return "Scheduled"
        }
    }

    var symbol: String {
        switch self {
        case .deployments: return "arrow.up.to.line.compact"
        case .code: return "curlybraces"
        case .logs: return "list.bullet.rectangle"
        case .prs: return "arrow.left.arrow.right"
        case .scheduled: return "clock"
        }
    }

    /// Built in this version of the app.
    var available: Bool { true }
}

/// The sessions screen's own words.
enum SessionsWords {
    /// On a tab whose session, or a sub-agent of it, waits for the person (D345).
    static let needsYou = "needs you"
}

/// A session whose tab is in another tile's sessions screen.
struct TermSurface {
    let tile: String
    let session: String
    var surface: Surface { .sessions(tile: tile, show: .session(session)) }
}

/// What the sessions screen shows under its tab strip.
enum SessionsPane: Equatable {
    case launcher
    case tab(String)
    case tool(SessionsTool)
}

/// A tile's sessions screen (D132): its tabs, the launcher, the tools, and
/// the requests behind them. XbinTerm's SessionTabs keeps the tabs in step
/// with the session directory; TileLauncher says what the launcher shows.
@MainActor
@Observable
final class TileWorkspaceModel: SessionTabHost {
    let workspace: WorkspaceModel
    let tile: String
    private(set) var tabs = SessionTabs()
    var pane: SessionsPane = .launcher
    /// Tabs shown at least once: their views stay mounted (a hidden pane
    /// keeps its socket, its scrollback, its transcript).
    private(set) var mounted: Set<String> = []
    /// Each view's own title (a shell's OSC title, an agent's), by tab.
    private(set) var titles: [String: String] = [:]
    private(set) var providers: [AgentProvider] = []
    /// What the person's new sessions start with (`GET /agent/prefs`).
    private(set) var startPrefs: AgentStartPrefs?
    private(set) var history: [HistoryEntry] = []
    private(set) var env: TermEnvState?
    private(set) var vmPref = false
    var starting = false
    var problem: String?
    /// The deployments state and its live updates (the Deployments tool,
    /// the launcher's banner); nil state on an xbind without them.
    let deploy: DeploymentsModel
    /// The Code, Logs and PRs tools (their state lives as long as the screen).
    let code: CodeToolModel
    let logs: LogsToolModel
    let prs: ProposalsModel
    /// Its saves held while a coding agent works on it (D344): the bar under the tabs.
    let hold: TileHoldModel
    /// The person's scheduled jobs on the tile (D346): the Scheduled tool.
    let jobs: AgentJobsModel
    /// A job the Scheduled tool opens once it shows (a push's `agent-jobs/<id>`).
    private(set) var openJob: String?
    /// The tab last in front: its session's target is the Dev API tag.
    private(set) var lastTab: String?
    /// "Diagnose context" asked from a tab's or a recent session's menu (D355).
    var diagnose: TraceOpen?
    /// The tiles added to this one: every start here has them too.
    let more: TilePickModel
    /// The home question, before a start on several tiles.
    let home = TilesHomeModel()

    @ObservationIgnored private var links: [String: SessionTabLink] = [:]
    /// A new shell's options, until its tab learns its session.
    @ObservationIgnored private(set) var newShells: [String: TermNewSession] = [:]
    @ObservationIgnored private var focus: SessionsFocus
    /// The tabs whose view starts a session in the old one's place.
    @ObservationIgnored private var startsAnother: Set<String> = []
    /// The tile's sessions in the last listing.
    @ObservationIgnored private var listed: Set<String> = []

    init(workspace: WorkspaceModel, tile: String, focus: SessionsFocus) {
        self.workspace = workspace
        self.tile = tile
        self.focus = focus
        deploy = DeploymentsModel(workspace: workspace, tile: tile)
        code = CodeToolModel(workspace: workspace, tile: tile)
        logs = LogsToolModel(workspace: workspace, tile: tile)
        prs = ProposalsModel(workspace: workspace, tile: tile)
        hold = TileHoldModel(tile: tile, workspace: workspace)
        jobs = AgentJobsModel(workspace: workspace, tile: tile)
        more = TilePickModel(workspace: workspace, first: tile)
        tabs.sync(workspace.sessions, cwd: tile)
        apply(focus)
    }

    // MARK: Loading

    func load() async {
        await workspace.refreshSessions()
        sync()
        // The listing may name the session asked for, or the tile's first,
        // only now — unless the user moved on meanwhile.
        switch focus {
        case .session: apply(focus)
        case .first: if pane == .launcher { apply(focus) }
        case .launcher, .deployments, .prs, .scheduled: break
        }
        // an agent's conversation in front: its last page first, on a slow link (D416)
        if case .tab(let k) = pane, tabs.tab(k)?.kind == .agent { await link(k).untilOpened() }
        // what may start here, the rest with why not, the default marked (D229, D342)
        async let p: [AgentProvider] = (try? await workspace.agents.providers(cwd: tile, all: true)) ?? []
        async let h: [HistoryEntry] = (try? await workspace.agents.history(cwd: tile, several: true)) ?? []
        async let e: TermEnvState? = loadEnv()
        async let v: Bool = loadVMPref()
        async let d: Void = deploy.load()
        async let r: Void = prs.load()
        async let sp: AgentStartPrefs? = workspace.agents.prefs()
        async let hl: Void = hold.load()
        async let mt: Void = more.load()
        (providers, history, env, vmPref, _, _) = await (p, h, e, v, d, r)
        startPrefs = await sp
        await hl
        await mt
    }

    /// The offer again (a change in Settings → Coding agents, D340, or in
    /// the tiles: each has to allow it): the providers, with what the person
    /// hid, and their preferences.
    func reloadOffer() async {
        async let p: [AgentProvider]? = try? await workspace.agents.providers(cwd: tile, tiles: on.wire, all: true)
        async let sp: AgentStartPrefs? = workspace.agents.prefs()
        if let list = await p { providers = list }
        startPrefs = await sp
    }

    private func loadEnv() async -> TermEnvState? {
        guard let r = try? await workspace.auth.call(APIRequest("GET", TermPaths.env(cwd: tile))) else { return nil }
        return try? JSONDecoder().decode(TermEnvState.self, from: r.body)
    }

    private var vmPrefPath: String { "/api/xbin/prefs/" + URLComponent.encode(TileLauncher.vmPrefKey(tile)) }

    private func loadVMPref() async -> Bool {
        guard let r = try? await workspace.auth.send(APIRequest("GET", vmPrefPath)), r.isSuccess else { return false }
        return (try? r.json())?.boolValue == true
    }

    /// The launcher's VM switch: the per-user, per-tile choice the web's
    /// launcher and title bar share (`termvm:<tile>`).
    func setVM(_ on: Bool) {
        vmPref = on
        let path = vmPrefPath
        let auth = workspace.auth
        Task {
            _ = try? await auth.send(on ? APIRequest("PUT", path, headers: ["Content-Type": "application/json"], body: Data("true".utf8))
                                        : APIRequest("DELETE", path))
        }
    }

    /// A listing of the caller's sessions arrived (the `term` events keep
    /// the workspace's directory live).
    func sync() {
        guard startsAnother.isEmpty else { return } // (read again once the tab has its new session)
        let live = Set(workspace.sessions.filter { $0.on.has(tile) }.map(\.id))
        let gone = !listed.subtracting(live).isEmpty
        listed = live
        tabs.sync(workspace.sessions, cwd: tile)
        if case .tab(let k) = pane, tabs.tab(k) == nil { pane = tabs.tabs.first.map { .tab($0.key) } ?? .launcher }
        // A session that ended here or elsewhere: an agent's is history now.
        if gone { Task { history = (try? await workspace.agents.history(cwd: tile, several: true)) ?? history } }
    }

    private func apply(_ f: SessionsFocus) {
        switch f {
        case .first:
            if let t = tabs.tabs.first { select(t.key) } else { pane = .launcher }
        case .launcher:
            pane = .launcher
        case .deployments:
            pane = .tool(.deployments)
        case .prs:
            pane = .tool(.prs)
        case .scheduled(let id):
            openJob = id
            pane = .tool(.scheduled)
        case .session(let id):
            let row = workspace.sessions.first { $0.id == id }
            // (one of another tile that has this one too: its row is on the launcher)
            if let row, row.cwd != tile { if row.on.has(tile) { pane = .launcher }; return }
            select(tabs.open(session: id, kind: row?.kind == .agent ? .agent : .shell, provider: row?.provider ?? "",
                             name: row?.name ?? ""))
        }
    }

    /// A deployment's log (the Deployments tool's Logs link).
    func showLogs(deployment: String) {
        logs.deployment = deployment == deploy.state?.primary ? "" : deployment
        pane = .tool(.logs)
    }

    /// The tile's deployments, primary first ([] without any).
    var deploymentNames: [String] {
        guard let s = deploy.state, s.record else { return [] }
        return DeployView.rows(s).map(\.name)
    }

    /// Another way in to the same screen (the long press, New session…).
    func show(_ f: SessionsFocus) {
        focus = f
        apply(f)
    }

    // MARK: Tabs

    func select(_ key: String) {
        mounted.insert(key)
        pane = .tab(key)
        lastTab = key
    }

    /// What the last tab's session calls (deploy-state.js `sessionTarget`:
    /// "primary", a deployment, "off"): the Deployments tool's Dev API tag.
    var devAPITarget: String? {
        guard let k = lastTab, let id = tabs.tab(k)?.session, let e = workspace.sessions.first(where: { $0.id == id }) else { return nil }
        return DeployView.sessionTarget(api: e.api, deployment: e.deployment)
    }

    /// The tab after or before the one in front (a swipe on the strip).
    func step(_ by: Int) {
        guard case .tab(let k) = pane else {
            // From the launcher or a tool: onto the first tab, or the last.
            if let t = by > 0 ? tabs.tabs.first : tabs.tabs.last { select(t.key) }
            return
        }
        if let next = tabs.neighbour(of: k, step: by) { select(next) }
    }

    func link(_ key: String) -> SessionTabLink {
        if let l = links[key] { return l }
        let l = SessionTabLink(key: key, host: self)
        links[key] = l
        return l
    }

    func tab(_ key: String, showsSession id: String) {
        tabs.bind(key, session: id)
        newShells[key] = nil
    }

    func tab(_ key: String, startsAnother on: Bool) {
        if on { startsAnother.insert(key) } else if startsAnother.remove(key) != nil { sync() }
    }

    func tab(_ key: String, title: String) {
        if titles[key] != title { titles[key] = title }
    }

    /// Another session of the tile in front (a sub-agent's card, D345): its
    /// tab, opened here when it has none.
    func showSession(_ id: String) -> Bool {
        guard let row = workspace.sessions.first(where: { $0.id == id }), row.cwd == tile else { return false }
        select(tabs.open(session: id, kind: row.kind == .agent ? .agent : .shell, provider: row.provider, name: row.name))
        return true
    }

    /// What a tab says waits for the person (D345): its session, or a sub-agent of it.
    func needs(_ t: SessionTab) -> NestedNeeds? { tabs.needs(t.key, workspace.sessions) }

    func label(_ t: SessionTab) -> String {
        t.label { id in self.providers.first { $0.id == id }?.name }
    }

    /// The bar's title: the tab in front's own title, else what shows.
    var title: String {
        switch pane {
        case .launcher: return "New session"
        case .tool(let t): return t.chip
        case .tab(let k):
            guard let t = tabs.tab(k) else { return TileInfo.humanize(tile) }
            let own = titles[k] ?? ""
            return own.isEmpty ? label(t) : own
        }
    }

    // MARK: Starting

    var wantVM: Bool { TileLauncher.wantVM(pref: vmPref, status: env?.vm) }

    /// What a start here is on: this tile and the ones added.
    var on: SessionTiles { more.pick.tiles }

    /// The coding agents the person hid (D340): left out of the launcher's
    /// boxes, named on its line to Settings.
    var hiddenNames: [String] { AgentOffer.hiddenNames(providers) }

    var launcher: TileLauncher {
        // what the launcher offers: the ones the person didn't hide, their default first
        // (the row xbind marks default first, D342; the ones that can't start here said with xbind's reason)
        TileLauncher(tile: tile, others: on.others, providers: AgentOffer.offered(providers, savedDefault: startPrefs?.harness ?? "").map { ($0.id, $0.name) },
                     // (a scheduled job's runs are listed under their job, not here: D346)
                     history: history.filter { ($0.cwd.isEmpty || SessionTiles($0.cwd, $0.tiles).has(tile)) && $0.job.isEmpty }.map {
                         TileLauncher.Past(id: $0.id, provider: $0.provider, name: $0.name, preview: $0.preview, turns: $0.turns,
                                           ended: $0.ended, loadable: $0.loadable, parent: $0.parent, on: SessionTiles($0.cwd, $0.tiles))
                     },
                     vmStatus: env?.vm, vmPref: vmPref, target: deploy.launcherInfo?.subtitle ?? "",
                     notOffered: AgentOffer.notOffered(providers).map(AgentOffer.notOfferedLine),
                     names: Dictionary(providers.map { ($0.id, $0.name) }, uniquingKeysWith: { a, _ in a }))
    }

    /// Bash: a tab whose terminal opens the session.
    func startShell() async {
        let on = on
        guard !starting, await home.settle(workspace, on) else { return }
        let key = tabs.newShell(vm: wantVM)
        newShells[key] = TermNewSession(cwd: tile, vm: wantVM, tiles: on.wire ?? [])
        select(key)
        started()
    }

    /// An agent: created first, as the web's launcher eager-creates it, so
    /// its pickers load before the first prompt. `resume`: a past session,
    /// opened on the tiles it had, whatever is added here; one that started
    /// in another tile has its tab there, where `elsewhere` shows it.
    func startAgent(provider: String, resume: TileLauncher.Recent? = nil, elsewhere: (TermSurface) -> Void = { _ in }) async {
        let on = resume.map { $0.on.first.isEmpty ? SessionTiles(tile) : $0.on } ?? on
        guard !starting else { return }
        starting = true
        problem = nil
        defer { starting = false }
        guard await home.settle(workspace, on) else { return }
        do {
            // the person's saved mode, model and settings for it (D229; never on a resume, never a bypass mode);
            // (a resume names no tiles: xbind takes the ones the session had, and says which are gone)
            let tiles = resume == nil ? on.wire : nil
            let req = providers.first { $0.id == provider }.map {
                AgentOffer.create(cwd: on.first, tiles: tiles, provider: $0, prefs: startPrefs, vm: wantVM ? true : nil, resume: resume?.id)
            } ?? CreateAgentSession(cwd: on.first, tiles: tiles, provider: provider, vm: wantVM ? true : nil, resume: resume?.id)
            let info = try await workspace.agents.create(req)
            if !info.cwd.isEmpty, info.cwd != tile {
                await workspace.refreshSessions() // (that screen makes its tab from the directory's row: an agent's, not a shell's)
                return elsewhere(TermSurface(tile: info.cwd, session: info.id))
            }
            Task { await workspace.refreshSessions() }
            select(tabs.open(session: info.id, kind: .agent, provider: provider))
            if resume == nil { started() }
        } catch let e as AgentAPIError {
            problem = e.description
        } catch {
            problem = workspace.describe(error)
        }
    }

    /// A start went with the tiles added here: the next is this tile's own again ("Last time" has them).
    private func started() {
        guard on.several else { return }
        for t in more.pick.picked { more.pick.drop(t) }
        Task { await reloadOffer(); await more.load() }
    }

    /// A running session without a tab here (closed on this screen).
    func reopen(_ e: TermDirectoryEntry) {
        select(tabs.open(session: e.id, kind: e.kind == .agent ? .agent : .shell, provider: e.provider, name: e.name))
    }

    // MARK: A tab's menu

    func rename(_ key: String, to name: String) async {
        guard let id = tabs.tab(key)?.session else { return }
        _ = try? await workspace.auth.send(APIRequest("PATCH", TermDirectory.sessionPath(id),
                                                      headers: ["Content-Type": "application/json"],
                                                      body: TermDirectory.renameBody(name)))
        await workspace.refreshSessions()
    }

    /// Ends the tab's session; the tab stays, ended, until closed.
    func end(_ key: String) async {
        guard let id = tabs.tab(key)?.session else { return }
        _ = try? await workspace.auth.send(APIRequest("DELETE", TermDirectory.sessionPath(id)))
        tabs.end(key)
        await workspace.refreshSessions()
    }

    /// Closes the tab here; a live session keeps running (the launcher
    /// lists it under Running here).
    func close(_ key: String) {
        let next = tabs.close(key)
        mounted.remove(key)
        links[key] = nil
        startsAnother.remove(key)
        titles[key] = nil
        newShells[key] = nil
        if pane == .tab(key) {
            if let next { select(next) } else { pane = .launcher }
        }
    }

    var running: [TermDirectoryEntry] { tabs.running(workspace.sessions, cwd: tile) }
}

/// A tile's sessions and tools (D132): the web terminal window's
/// counterpart, native. A strip of tabs — the tile's shells and agents
/// together, as the web window's pane tabs show them — with `+` (the launcher)
/// and the tools menu (live reload and deployments; code, logs and PRs
/// to come). Tabs host the terminal and agent screens and stay mounted
/// while hidden; tap a tab or swipe the strip to switch; a tab's long
/// press renames, ends or closes it.
struct TileWorkspaceScreen: View {
    let workspace: WorkspaceModel
    let tile: String
    let focus: SessionsFocus

    @State private var model: TileWorkspaceModel?
    @Environment(WorkspaceNav.self) private var nav
    @Environment(\.panelActive) private var panelActive

    var body: some View {
        Group {
            if let m = model {
                TileWorkspaceBody(model: m, panelActive: panelActive)
            } else {
                ProgressView()
            }
        }
        .navigationBarTitleDisplayMode(.inline)
        .onAppear {
            if model == nil {
                let m = TileWorkspaceModel(workspace: workspace, tile: tile, focus: focus)
                model = m
                Task { await m.load() }
            }
        }
        .onChange(of: focus) { _, f in model?.show(f) }
        .onChange(of: workspace.sessions) { _, _ in model?.sync() }
        // The tile's `deployments` and `pr` events keep its tools live.
        .task(id: model == nil) {
            guard let m = model else { return }
            await withTaskGroup(of: Void.self) { g in
                g.addTask { await m.deploy.follow() }
                g.addTask { await m.prs.follow() }
                g.addTask { await m.hold.follow() }
            }
        }
    }
}

private struct TileWorkspaceBody: View {
    @Bindable var model: TileWorkspaceModel
    let panelActive: Bool

    @Environment(WorkspaceNav.self) private var nav
    @State private var renaming: String?
    @State private var newName = ""

    var body: some View {
        VStack(spacing: 0) {
            SessionStrip(model: model, renaming: $renaming, newName: $newName)
            Divider()
            // the tile's saves wait for a coding agent's turn (D344): the web window's status bar chip
            TileHoldBar(model: model.hold)
            ZStack {
                ForEach(model.tabs.tabs.filter { model.mounted.contains($0.key) }) { t in
                    let front = model.pane == .tab(t.key)
                    tabView(t)
                        .environment(\.sessionTab, model.link(t.key))
                        .environment(\.panelActive, panelActive && front)
                        .opacity(front ? 1 : 0)
                        .allowsHitTesting(front)
                        .accessibilityHidden(!front)
                        .zIndex(front ? 1 : 0)
                }
                switch model.pane {
                case .launcher:
                    SessionLauncherView(model: model)
                        .background(XbinColor.background)
                        .zIndex(2)
                case .tool(let t):
                    toolView(t)
                        .background(XbinColor.background)
                        .zIndex(2)
                case .tab:
                    EmptyView()
                }
            }
            .frame(maxWidth: .infinity, maxHeight: .infinity)
        }
        .navigationTitle(Text(verbatim: model.title))
        .modifier(DeploymentsAlerts(model: model.deploy))
        .diagnoseCover($model.diagnose, workspace: model.workspace)
        .alert("Rename session", isPresented: Binding(get: { renaming != nil }, set: { if !$0 { renaming = nil } })) {
            TextField("Name", text: $newName)
            Button("Cancel", role: .cancel) { renaming = nil }
            Button("Save") {
                if let k = renaming { Task { await model.rename(k, to: newName) } }
                renaming = nil
            }
        }
    }

    @ViewBuilder private func tabView(_ t: SessionTab) -> some View {
        switch t.kind {
        case .shell:
            TerminalScreen(workspace: model.workspace, cwd: model.tile, sessionID: t.session, newSession: model.newShells[t.key])
        case .agent:
            AgentScreen(workspace: model.workspace, cwd: model.tile, sessionID: t.session)
        }
    }

    @ViewBuilder private func toolView(_ t: SessionsTool) -> some View {
        switch t {
        case .deployments:
            DeploymentsToolView(model: model.deploy, sessions: model)
        case .code:
            CodeToolView(model: model.code)
        case .logs:
            LogsToolView(model: model.logs, deployments: model.deploymentNames)
        case .prs:
            ProposalsToolView(model: model.prs)
        case .scheduled:
            TileScheduledView(model: model.jobs, openJob: model.openJob)
        }
    }
}

/// The tab strip: the tile's sessions, then an open tool, then `+`. A tap
/// switches, a horizontal swipe steps to the next or previous tab, a long
/// press offers Rename, End session and Close.
private struct SessionStrip: View {
    let model: TileWorkspaceModel
    @Binding var renaming: String?
    @Binding var newName: String

    var body: some View {
        HStack(spacing: 6) {
            ScrollViewReader { proxy in
                ScrollView(.horizontal, showsIndicators: false) {
                    HStack(spacing: 6) {
                        ForEach(model.tabs.tabs) { t in chip(t).id(t.key) }
                        if case .tool(let tool) = model.pane { toolChip(tool) }
                    }
                    .padding(.horizontal, 10)
                    .padding(.vertical, 6)
                }
                .onChange(of: model.pane) { _, p in
                    if case .tab(let k) = p { withAnimation { proxy.scrollTo(k) } }
                }
            }
            // The tools, as the web window's layout switcher sits in its
            // title bar: beside the tabs, not in the navigation bar (whose
            // room is the tab's own title and items).
            Menu {
                Section("Tools") {
                    ForEach(SessionsTool.allCases) { t in
                        Button {
                            model.pane = .tool(t)
                        } label: {
                            Label(t.title, systemImage: t.symbol)
                            if t == .prs, model.prs.openCount > 0 { Text(verbatim: "\(model.prs.openCount) open") }
                        }
                    }
                }
            } label: {
                stripButton("wrench.and.screwdriver", on: { if case .tool = model.pane { return true } else { return false } }())
                    .overlay(alignment: .topTrailing) {
                        // Open proposals, as the web window's ⇄ counts them.
                        if model.prs.openCount > 0 {
                            Text(verbatim: "\(model.prs.openCount)").font(.caption2.bold().monospacedDigit())
                                .padding(.horizontal, 4).padding(.vertical, 1)
                                .background(XbinColor.accent, in: .xbinPlate).foregroundStyle(XbinColor.onAccent)
                                .offset(x: 4, y: -4)
                        }
                    }
            }
            .accessibilityLabel("Tools")
            .accessibilityIdentifier("sessions-tools")
            Button {
                model.pane = .launcher
            } label: {
                stripButton("plus", on: model.pane == .launcher)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("New session")
            .accessibilityIdentifier("sessions-plus")
            .padding(.trailing, 10)
        }
        .background(XbinColor.surface)
        .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.border).frame(height: 1) }
        .simultaneousGesture(DragGesture(minimumDistance: 30).onEnded { v in
            let dx = v.translation.width
            guard abs(dx) > 80, abs(v.translation.height) < 40 else { return }
            withAnimation(.snappy) { model.step(dx < 0 ? 1 : -1) }
        })
    }

    private func stripButton(_ symbol: String, on: Bool) -> some View {
        Image(systemName: symbol).font(.subheadline.weight(.semibold))
            .frame(width: 34, height: 30)
            .background(on ? XbinColor.selection : XbinColor.fill, in: .xbinPlate)
            .foregroundStyle(on ? XbinColor.text : XbinColor.muted)
    }

    private func chip(_ t: SessionTab) -> some View {
        let front = model.pane == .tab(t.key)
        let label = model.label(t)
        let sub = !t.parent.isEmpty
        let needs = model.needs(t)
        return Button {
            model.select(t.key)
        } label: {
            // A tab says what it is with its part tab (green a terminal,
            // magenta an agent session, product-ui 3); the one in front sits
            // on the selection colour with the accent's rule under it. A
            // sub-agent's (D345) leads with ↳ after its parent's; what waits
            // for the person — it, or a sub-agent of it — says "needs you".
            HStack(spacing: 5) {
                if sub { Text(verbatim: "↳").font(.caption).foregroundStyle(XbinColor.muted).accessibilityHidden(true) }
                Image(systemName: XbinGlyphs.symbol(t.kind == .shell ? "terminal" : "agent")).font(.caption.weight(.semibold))
                Text(verbatim: label).font(.subheadline.weight(front ? .semibold : .regular)).lineLimit(1)
                if t.vm { Text("VM").font(.caption2.bold()).foregroundStyle(XbinColor.muted) }
                if needs != nil { Text(verbatim: SessionsWords.needsYou).font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.warn) }
            }
            .padding(.horizontal, 11).padding(.top, 8).padding(.bottom, 6)
            .background(front ? XbinColor.selection : XbinColor.fill, in: .xbinPlate)
            .xbinPartTab(t.kind == .shell ? .terminal : .agent)
            .overlay(alignment: .bottom) { if front { Rectangle().fill(XbinColor.accent).frame(height: 2) } }
            .clipShape(.xbinPlate)
            .foregroundStyle(t.ended ? XbinColor.muted : XbinColor.text)
            .opacity(t.ended ? 0.6 : 1)
            .liveMark(needs != nil ? .needs : nil)
        }
        .buttonStyle(.plain)
        .contextMenu {
            if t.session != nil, !t.ended {
                Button("Rename…", systemImage: "pencil") { newName = t.name; renaming = t.key }
            }
            // an agent session's, live or past (a shell has none): the context debugger (D355)
            if t.kind == .agent, Diagnose.served(model.workspace), let target = TraceTarget.session(t.session, ended: t.ended) {
                DiagnoseMenuItem { model.diagnose = TraceOpen(target, title: label) }
            }
            if t.session != nil, !t.ended {
                Button("End session", systemImage: "stop.circle", role: .destructive) { Task { await model.end(t.key) } }
            }
            Button(t.ended || t.session == nil ? "Close" : "Close tab (keeps running)", systemImage: "xmark") { model.close(t.key) }
        }
        .accessibilityLabel(Text(verbatim: "\(label), \(t.kind == .shell ? "terminal" : "agent")\(sub ? ", a sub-agent" : "")\(t.ended ? ", ended" : "")\(needs != nil ? ", needs you" : "")"))
        .accessibilityAddTraits(front ? .isSelected : [])
        .accessibilityIdentifier("session-tab")
    }

    private func toolChip(_ tool: SessionsTool) -> some View {
        HStack(spacing: 5) {
            Image(systemName: tool.symbol).font(.caption.weight(.semibold))
            Text(verbatim: tool.chip).font(.subheadline.weight(.semibold))
            if tool == .prs, model.prs.openCount > 0 {
                Text(verbatim: "\(model.prs.openCount)").font(.caption.bold().monospacedDigit())
                    .padding(.horizontal, 5).padding(.vertical, 1)
                    .background(XbinColor.accent, in: .xbinPlate).foregroundStyle(XbinColor.onAccent)
                    .accessibilityLabel(Text("\(model.prs.openCount) open"))
            }
            Button {
                model.pane = model.tabs.tabs.first.map { .tab($0.key) } ?? .launcher
            } label: {
                Image(systemName: "xmark.circle.fill").foregroundStyle(.secondary)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Close \(tool.chip)")
        }
        .padding(.horizontal, 11).padding(.vertical, 6)
        .background(XbinColor.selection, in: .xbinPlate)
        .overlay(alignment: .bottom) { Rectangle().fill(XbinColor.accent).frame(height: 2) }
        .clipShape(.xbinPlate)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("tool-tab")
    }
}

/// The launcher (web/frame-launcher.js `launcher`): a box for Bash and one
/// per agent provider, the VM switch, the tile's sessions running without
/// a tab here, its recent agent sessions with Resume — and, where the tile
/// has deployments, live reload's banner and what a new session calls.
private struct SessionLauncherView: View {
    let model: TileWorkspaceModel
    @State private var adding = false
    @Environment(WorkspaceNav.self) private var nav

    var body: some View {
        let l = model.launcher
        let go: (TermSurface) -> Void = { model.workspace.open($0.surface, in: nav) }
        ScrollView {
            VStack(alignment: .leading, spacing: 16) {
                VStack(spacing: 8) {
                    // beside it where both fit, else under it
                    ViewThatFits(in: .horizontal) {
                        HStack(spacing: 12) { heading(l); addTiles }
                        VStack(spacing: 6) { heading(l); addTiles }
                    }
                    if model.on.several { PickedTilesView(model: model.more) { adding = true } }
                }
                .frame(maxWidth: .infinity, alignment: .center)
                if let b = model.deploy.launcherInfo?.banner {
                    DeployBannerView(banner: b, model: model.deploy)
                }
                if let vm = l.vm {
                    Toggle(isOn: Binding(get: { vm.on }, set: { model.setVM($0) })) {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: vm.title).font(.subheadline.weight(.semibold))
                            FactsRow(vm.facts).font(.caption).foregroundStyle(.secondary)
                        }
                    }
                    .padding(12)
                    .xbinCard()
                }
                LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                    ForEach(l.boxes) { box in
                        Button {
                            Task { if box.kind == .shell { await model.startShell() } else { await model.startAgent(provider: box.provider) } }
                        } label: {
                            // A box is a card with its part tab: green the
                            // terminal, magenta an agent (product-ui 3, 10).
                            VStack(alignment: .leading, spacing: 4) {
                                Image(systemName: XbinGlyphs.symbol(box.kind == .shell ? "terminal" : "agent"))
                                    .font(.title3).foregroundStyle(XbinColor.text)
                                Text(verbatim: box.title)
                                    .font(box.kind == .shell ? XbinFont.mono(.headline, bold: true) : .headline)
                                    .foregroundStyle(XbinColor.text).lineLimit(1)
                                FactsRow(box.facts).font(.caption).foregroundStyle(XbinColor.muted)
                            }
                            .frame(maxWidth: .infinity, minHeight: 84, alignment: .topLeading)
                            .padding(12)
                            .padding(.top, 3)
                            .xbinCard()
                            .xbinPartTab(box.kind == .shell ? .terminal : .agent)
                        }
                        .buttonStyle(.plain)
                        .disabled(model.starting)
                        .accessibilityIdentifier("launch:\(box.id)")
                    }
                }
                if l.loadingAgents, model.hiddenNames.isEmpty {
                    Text("loading agents…").font(.caption).foregroundStyle(.secondary)
                }
                // the coding agents the person hid (D340): named, and the way to the setting
                HiddenAgentsLine(names: model.hiddenNames, allHidden: l.loadingAgents)
                // the ones that can't start here, each with xbind's reason (D229; D342: xbin Agent without a model)
                ForEach(l.notOffered, id: \.self) { line in
                    Text(verbatim: line).font(.caption).foregroundStyle(XbinColor.muted)
                        .fixedSize(horizontal: false, vertical: true)
                        .accessibilityIdentifier("launcher-not-offered")
                }
                if let note = model.deploy.launcherInfo?.note {
                    Text(verbatim: note).font(.caption).foregroundStyle(.secondary)
                }
                if let p = model.problem {
                    // a start xbind refused, in its words (a limit says which, whose and what to do, D320): whole, selectable
                    Label { Text(verbatim: p).fixedSize(horizontal: false, vertical: true).textSelection(.enabled) } icon: {
                        Image(systemName: XbinGlyphs.symbol("error"))
                    }
                    .font(.footnote).foregroundStyle(XbinColor.danger)
                    .accessibilityIdentifier("launcher-problem")
                }
                if !model.running.isEmpty {
                    section("Running here") {
                        ForEach(model.running) { e in
                            Button {
                                if e.cwd == model.tile { model.reopen(e) } else { go(TermSurface(tile: e.cwd, session: e.id)) }
                            } label: {
                                row(title: e.title, facts: e.statusFacts, symbol: XbinGlyphs.symbol(e.kind == .shell ? "terminal" : "agent"))
                            }
                            .buttonStyle(.plain)
                            .accessibilityIdentifier("launcher-running:\(e.id)")
                        }
                    }
                }
                if !l.recent.isEmpty {
                    section("Recent sessions") {
                        ForEach(l.recent) { r in
                            HStack(spacing: 10) {
                                // a sub-agent's past session under the one that started it (D345)
                                if r.sub { Text(verbatim: "↳").foregroundStyle(XbinColor.muted).accessibilityHidden(true) }
                                row(title: r.title, facts: r.facts, symbol: "clock.arrow.circlepath")
                                if r.resumable {
                                    Button("Resume") { Task { await model.startAgent(provider: r.provider, resume: r, elsewhere: go) } }
                                        .buttonStyle(.bordered).tint(XbinColor.accent).controlSize(.small)
                                        .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
                                        .disabled(model.starting)
                                } else {
                                    Text("read-only").font(.caption).foregroundStyle(.secondary)
                                }
                            }
                            // its menu (the web launcher's recentItems): Diagnose context on the past session (D355)
                            .contextMenu {
                                if Diagnose.served(model.workspace), let target = TraceTarget.session(r.id, ended: true) {
                                    DiagnoseMenuItem { model.diagnose = TraceOpen(target, title: r.title) }
                                }
                            }
                        }
                    }
                }
            }
            .padding(16)
            .frame(maxWidth: 560)
            .frame(maxWidth: .infinity)
        }
        .overlay { if model.starting { ProgressView().controlSize(.large) } }
        .onChange(of: model.workspace.codingAgentsChanged) { _, _ in Task { await model.reloadOffer() } }
        .sheet(isPresented: $adding) { AddTilesSheet(model: model.more) }
        .sheet(isPresented: Binding(get: { model.home.asking }, set: { model.home.asking = $0 })) { TilesHomeSheet(model: model.home) }
        // each tile has a say in what may start
        .onChange(of: model.on) { _, _ in if !adding { Task { await model.reloadOffer() } } }
        .onChange(of: adding) { _, up in if !up { Task { await model.reloadOffer() } } }
    }

    private func heading(_ l: TileLauncher) -> some View {
        Text(verbatim: l.heading).font(.footnote.monospaced()).foregroundStyle(.secondary)
            .accessibilityIdentifier("launcher-heading")
    }

    private var addTiles: some View {
        Button { adding = true } label: {
            Label("Add tiles", systemImage: "plus").font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.accentText)
                .padding(.vertical, 4).contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .fixedSize()
        .accessibilityIdentifier("launcher-add-tiles")
    }

    private func section<C: View>(_ title: String, @ViewBuilder content: () -> C) -> some View {
        VStack(alignment: .leading, spacing: 6) {
            Text(title).font(.footnote.weight(.semibold)).foregroundStyle(.secondary)
            VStack(alignment: .leading, spacing: 8) { content() }
                .padding(12)
                .frame(maxWidth: .infinity, alignment: .leading)
                .xbinCard()
        }
    }

    /// A row: its title, and its facts under it, an element each.
    private func row(title: String, facts: [String], symbol: String) -> some View {
        HStack(spacing: 10) {
            Image(systemName: symbol).foregroundStyle(.secondary).frame(width: 20)
            VStack(alignment: .leading, spacing: 1) {
                Text(verbatim: title).font(.subheadline).lineLimit(1)
                FactsRow(facts).font(.caption).foregroundStyle(.secondary)
            }
            Spacer(minLength: 0)
        }
        .contentShape(Rectangle())
    }
}
