import Observation
import SwiftUI
import UIKit
import XbinCore
import XbinRenderer

/// What the agent's container gives the runtime it shows (D233): the
/// answers to the view's asks (`xbin.native.agent`), and the views of the
/// two nodes the app draws itself.
@MainActor
struct AgentHost {
    /// Shows what `action` names; false when there was nothing to show.
    var ask: (AgentBridge.Action) -> Bool
    /// A `request` or `session` node, drawn from xbind's own reading.
    var node: @MainActor (XbinTrustedNode) -> AnyView
    /// The caret in the view's message box, when the app asks (D335).
    var composerFocus: XbinComposerFocus?
}

/// The agent's runtime while its container shows: opened when the
/// conversation first appears, kept — with its host — while the agent's own
/// tree pushes screens over the conversation, closed when the container
/// goes (AgentPane).
@MainActor
@Observable
final class AgentRuntimeBox {
    private(set) var runtime: NativeTileRuntime?
    /// Why the native view can't be shown (the runtime fell back).
    private(set) var failed: String?
    /// The caret in the conversation's message box, asked by the docked
    /// approval's "Or tell your agent what to do instead…" (D335).
    let composerFocus = XbinComposerFocus()
    @ObservationIgnored private var claim: UUID?
    @ObservationIgnored private weak var workspace: WorkspaceModel?
    @ObservationIgnored private var tile = ""

    /// The runtime of `tile`, claimed for this container (once: a second
    /// call for the same tile only refreshes the host).
    func open(_ workspace: WorkspaceModel, _ tile: TileInfo, compact: Bool, nav: WorkspaceNav, host: AgentHost) {
        if let rt = runtime, !rt.stopped, claim != nil, self.tile == tile.path {
            rt.agentHost = host
            rt.setVisible(true)
            return
        }
        close()
        failed = nil
        let id = UUID()
        let rt = NativeRuntimePool.shared.open(workspace, tile, screen: id, fragment: nil) { [weak self] banner in self?.failed = banner }
        rt.hatches.nav = nav
        rt.setWidth(compact ? .compact : .regular)
        rt.agentHost = host
        rt.setVisible(true)
        claim = id
        runtime = rt
        self.workspace = workspace
        self.tile = tile.path
    }

    /// The view is on screen: the menu may ask it for a view of its own.
    var live: Bool { failed == nil && runtime?.lifecycle.phase == .live }

    /// The app's menu asks the view for its notebook, or for what it can do (D412).
    func show(_ view: AgentBridge.PageView) { runtime?.tellAgent(AgentBridge.show(view)) }

    /// The container went: the view's asks answer nothing and its trusted
    /// nodes are inert again; the pool keeps the runtime warm.
    func close() {
        runtime?.agentHost = nil
        if let id = claim, let workspace { NativeRuntimePool.shared.close(workspace, tile, screen: id) }
        claim = nil
        runtime = nil
    }
}

/// The workspace agent's conversation: the sealed component's native view,
/// drawn by the renderer like any native tile's, in the agent's container.
/// The runtime is the tile's own — its frame token, its sandbox; it never
/// holds the person's session — and it can ask this chrome only to show
/// something by id. When the view can't be drawn (an older template, a
/// failure), the container says so: the page's own web view would need the
/// dock around it.
struct AgentTileView: View {
    let workspace: WorkspaceModel
    let tile: TileInfo
    let box: AgentRuntimeBox
    /// The container is narrow (a sheet, a column): the view lays out compact.
    var compact: Bool
    /// The conversation opened something behind the sheet.
    var opened: () -> Void

    @Environment(SceneModel.self) private var scene
    @Environment(WorkspaceNav.self) private var nav

    var body: some View {
        ZStack {
            if let failed = box.failed {
                AgentStateView(title: "The conversation can't be shown here",
                               text: "\(failed) Approvals, what your agent did and your preferences still work from the menu.",
                               more: "", retry: { reopen() })
                    .navigationTitle("Workspace agent")
            } else if let rt = box.runtime, rt.lifecycle.phase == .live {
                XbinTreeView(store: rt.store, send: { rt.call($0) }, services: rt.services,
                             options: XbinRenderOptions(hostNavigation: true))
                    .modifier(AttachPickers(picker: rt.hatches.attach.picker))
                    .overlay(alignment: .bottom) { AttachStatusView(flow: rt.hatches.attach) }
                    .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { rt.calls.pane = $0 }
                    .environment(\.horizontalSizeClass, compact ? .compact : .regular)
            } else {
                ProgressView().controlSize(.large).navigationTitle("Workspace agent")
            }
        }
        .onAppear(perform: open)
        // Opened again, perhaps about another tile — or about none: the view is told.
        .onChange(of: scene.agentOpened) { _, _ in tellContext() }
        // The router named a conversation (D241): the view goes there.
        .onChange(of: scene.agentAddress) { _, _ in goToAddress() }
        // Live reload: the component's code is the release's, and a new
        // release reloads its pages.
        .task(id: tile.path) { await workspace.events.onReload(of: tile.path) { box.runtime?.reload() } }
        #if DEBUG
        .task { await debugAsk() }
        #endif
    }

    #if DEBUG
    /// `-XbinAgentDebugAsk prefs|approvals|needs|draft` (UI tests): once the
    /// view is live, a message as if the view had sent it — what the chrome
    /// does with an ask is then seen without a model writing the card that
    /// makes one. `draft`: a new session of apps/note's own agent with a
    /// draft the view suggests.
    private func debugAsk() async {
        guard let what = UserDefaults.standard.string(forKey: "XbinAgentDebugAsk"), !what.isEmpty else { return }
        for _ in 0..<300 {
            if box.runtime?.lifecycle.phase == .live { break }
            try? await Task.sleep(nanoseconds: 100_000_000)
        }
        try? await Task.sleep(nanoseconds: 1_000_000_000)
        let msg: JSONValue = what == "draft"
            ? ["type": .string(AgentBridge.openSessionType), "session": "new", "tile": "apps/note",
               "draft": "Rename the note’s heading to “Shopping”.\r\nKeep the rest as it is.\u{202E}"]
            : ["type": .string(AgentBridge.openViewType), "view": .string(what)]
        let shown = box.runtime?.debugAgentAsk(msg) ?? false
        NSLog("xbin-agent debug ask %@ shown %@", what, String(shown))
    }
    #endif

    private func open() {
        let fresh = box.runtime == nil
        box.open(workspace, tile, compact: compact, nav: nav, host: host)
        if fresh { tellContext() }
        goToAddress()
    }

    /// An address the router asked for (`s=<conversation>`): once, then forgotten.
    private func goToAddress() {
        guard let a = scene.agentAddress, let rt = box.runtime else { return }
        scene.agentAddress = nil
        rt.navigate(a)
    }

    private func reopen() {
        box.close()
        open()
    }

    /// What the agent was opened about: the tile or screen in front, as
    /// `xbin:agent-context` — an offer, the composer's chip. Opened about
    /// nothing (from Home), the view is told that too: a chip of an earlier
    /// opening is not offered again.
    private func tellContext() {
        let c = scene.agentContext
        box.runtime?.tellAgent(AgentBridge.context(tile: c?.tile, screen: c?.screen))
    }

    private var host: AgentHost {
        let workspace = workspace, scene = scene, nav = nav, opened = opened, box = box
        let ask: (AgentBridge.Action) -> Bool = { action in
            switch action {
            case .openRequest(let id):
                AgentKeyboard.dismiss()
                scene.review(.request(id))
                return true
            case .openChangeset(let id):
                AgentKeyboard.dismiss()
                scene.review(.changeset(id))
                return true
            case .openSession(let session, let tile, let draft):
                guard workspace.tile(tile) != nil else { return false }
                if session == "new" {
                    // A new session of the tile's own agent: the draft — text
                    // the agent's view suggests, labelled so there — waits,
                    // unsent, in the composer of the one the person picks.
                    if let draft, !draft.isEmpty { workspace.setPendingDraft(draft, tile: tile) }
                    // the view asked: nothing is created until the person taps Start or Send
                    workspace.markOpenedByAgentView(tile: tile)
                    workspace.open(.agent(cwd: tile, session: nil), in: nav)
                } else {
                    workspace.open(.agent(cwd: tile, session: session), in: nav)
                }
                opened()
                return true
            case .openView(let v):
                switch v {
                case .approvals, .needs: scene.agentPanel = .approvals // (one panel: D412)
                case .activity: scene.agentPanel = .activity
                }
                return true
            case .shown(let run):
                // the conversation on screen: the menu's Diagnose context opens on it (D355)
                workspace.agent.shownRun = run
                return true
            case .trace(let open):
                // the context debugger, which only shows (D355): the pane presents it
                guard TraceFeature.served(workspace.whoami) else { return false }
                AgentKeyboard.dismiss()
                workspace.agent.trace = open
                return true
            case .refuse:
                return false
            }
        }
        let node: @MainActor (XbinTrustedNode) -> AnyView = { n in
            switch n {
            case .request(let id, let kind, let muted):
                // (muted: it sits in a summarised turn — quiet once decided, D324)
                return AnyView(AgentRequestCard(workspace: workspace, id: id, isChangeSet: kind == "changeset", muted: muted).environment(scene))
            case .requestDockedBelow(let id, let kind):
                // its card in the transcript while it is docked: a quiet line, no Review… of its own (D302)
                return AnyView(AgentRequestCard(workspace: workspace, id: id, isChangeSet: kind == "changeset", dockedBelow: true)
                    .environment(scene))
            case .dockedRequest(let id, let kind, let more, let busy):
                // where the input is (D302): Review… opens the same sheet; nothing approves here. "Or tell your agent
                // what to do instead…" sets it aside, puts the caret in the message box and tells the view: the
                // message the person sends next takes the place of what waits (D335); Review… again disarms that
                let tell: @MainActor (Bool) -> Void = { instead in
                    box.runtime?.tellAgent(instead ? AgentBridge.docked(expanded: false, focus: true, instead: true) : AgentBridge.docked(expanded: true))
                    if instead { box.composerFocus.request() }
                }
                // the requests the conversation on screen shows: the agent's tree's request nodes (D372's group)
                let here: @MainActor () -> Set<String> = { AgentTileHere.ids(box.runtime?.store.tree.root) }
                return AnyView(AgentRequestDock(workspace: workspace, id: id, isChangeSet: kind == "changeset", more: more, busy: busy,
                                                onInstead: { tell(true) }, onReview: { tell(false) }, here: here)
                    .environment(scene))
            case .session(let id, let tile, let muted):
                return AnyView(AgentSessionCard(workspace: workspace, id: id, tileHint: tile, muted: muted, opened: opened)
                    .environment(scene).environment(nav))
            }
        }
        return AgentHost(ask: ask, node: node, composerFocus: box.composerFocus)
    }
}

/// The ids of the requests the workspace agent's tree shows (its `request` nodes, docked or in the transcript): the
/// conversation on screen's, for the group (D372).
@MainActor
enum AgentTileHere {
    static func ids(_ root: Node?) -> Set<String> {
        var out: Set<String> = []
        func walk(_ n: Node, _ depth: Int) {
            guard depth < 64 else { return }
            if n.type == "request", let id = n.props["id"]?.stringValue, !id.isEmpty { out.insert(id) }
            for c in n.children { walk(c, depth + 1) }
        }
        if let root { walk(root, 0) }
        return out
    }
}
