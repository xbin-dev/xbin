import Observation
import SwiftUI
import UIKit
import WebKit
import XbinCore
import XbinRenderer

/// A native tile's runtime (plans/native.md §7.2; native/spec/tree.md): a
/// hidden WKWebView loads the xbind-generated runtime document
/// `/c/<tile>/?native=1` through the workspace's scheme handler — the same
/// frame token, sandbox and `window.xbin` as the tile's web page — with the
/// app's caps and the saved state injected at document start. The runtime
/// posts JSON strings to the `xbn` handler; TreeStore applies them; the
/// renderer draws the tree and sends events back with callAsyncJavaScript.
/// A slow start never falls back to the web tile by itself (D348): the
/// tile's screen says "Still loading", why, and offers the web page for
/// this visit (``NativeTileLifecycle``); a network failure keeps what the
/// device has, with Retry. A module error, a bad patch, an unsupported
/// primitive, a second crash, an HTTP refusal fall back (§7.6).
///
/// The caps ask for the tile's widget too (D125): its `target:"widget"`
/// trees land in `store.widget`, drawn by a phone screen's card through
/// ``widgetModel`` and kept in the workspace's ``WidgetCache``. Runtimes
/// come from ``NativeRuntimePool``, which starts, parks and stops them.
@MainActor
@Observable
final class NativeTileRuntime: NSObject {
    let workspace: WorkspaceModel
    let tile: TileInfo
    let store: TreeStore
    let webView: WKWebView
    /// The widget tree as the renderer draws it (a card's view).
    let widgetModel: XbinTreeModel
    /// The card size the widget is drawn at (the runtime is told).
    private(set) var widgetSize: CardSize
    var lifecycle = NativeTileLifecycle()
    /// While loading: the code download's progress (packs, D349), for the
    /// stuck bar's "Downloading code: N of M files".
    var codeProgress: PackLibrary.Progress?
    /// The card's state the tile asked for (`cardState`, D350; nil: none).
    var widgetCardState: NativeCardState?
    /// The live mark the tile asked for (`meta({live})`, D350): `work`, `agent`, `needs`.
    var liveMark: String?
    /// The tile said it shows real data now (`ready()`, D350; once per
    /// runtime): a kept card gives way only then, for a tile that says it.
    var widgetReady = false
    /// The card's box (`xbin.native.card`).
    private(set) var cardBox: NativeCardBox
    var title: String?
    /// The tree's view is a `split` (an iPad's or an open Duo's columns, each with a bar of its own).
    var splitRoot = false
    var shareItems: [Any]?
    var tileDialog: TileDialog?
    /// Its terminal, canvas and attach hatches (TileHatches.swift).
    let hatches: TileHatches
    /// What the app does when its code asks (D420–D422: TileCalls.swift).
    let calls = TileCalls()

    @ObservationIgnored var onFallback: ((String) -> Void)?
    /// Stopped for good (its page unregistered, its handlers gone).
    @ObservationIgnored private(set) var stopped = false
    /// Its composers' mic (Dictation.swift); on only while the tile is before the person.
    @ObservationIgnored private(set) lazy var dictation = TileDictation(inFront: { [weak self] in self.map(TileFront.isOpen) ?? false })
    @ObservationIgnored private var caps: NativeCaps
    @ObservationIgnored private let widgets: WidgetCache
    @ObservationIgnored private var storeObservation: TreeStoreObservation?
    @ObservationIgnored private var widgetObservation: TreeStoreObservation?
    @ObservationIgnored private var watch: Task<Void, Never>?
    @ObservationIgnored private var widgetProbe: Task<Void, Never>?
    @ObservationIgnored private var widgetRemounts = 3
    @ObservationIgnored private var limits = SpawnLimits()
    @ObservationIgnored private(set) var visible: Bool?
    /// A deep link that arrived before the tile's first tree (D189): sent
    /// with `xbn.navigate` once the runtime is up.
    @ObservationIgnored private var pendingNavigate: String?
    /// This runtime is the person's workspace agent's (D233): its caps list
    /// the `agent` feature, so its view may ask the app's chrome to show
    /// something by id (``AgentBridge``) and hears what it was opened about.
    let isAgent: Bool
    /// The agent's container while it shows this runtime (AgentTileView):
    /// what answers the view's asks and draws its `request` and `session`
    /// nodes. Without one — the runtime isn't on screen as the agent — an
    /// ask shows nothing and those nodes stay inert placeholders.
    @ObservationIgnored var agentHost: AgentHost?
    /// What the chrome told the view before its first tree.
    @ObservationIgnored private var pendingAgentMessage: JSONValue?
    /// What the document was opened for (D348): a card (the tile's card
    /// entry first) or the whole tile.
    @ObservationIgnored private(set) var surface: RuntimeSurface
    /// The route its full view was opened at (`""`: the root) — the key of
    /// the tree the device keeps for it (WidgetCache.screen).
    @ObservationIgnored private(set) var route = ""
    @ObservationIgnored private var keeping: Task<Void, Never>?
    /// Opened whole before its card's document had loaded: `xbn.open()` then.
    @ObservationIgnored private var pendingOpen = false

    /// How long after the tile's first mount a runtime that sent no widget
    /// counts as one without (its cards then stay standard for a day).
    static let widgetGrace: Duration = .seconds(3)

    init(workspace: WorkspaceModel, tile: TileInfo, widgetSize: CardSize, widgets: WidgetCache, surface: RuntimeSurface = .full,
         box: NativeCardBox? = nil) {
        let cardBox = box ?? CardActionRunner.box(widgetSize)
        self.cardBox = cardBox
        self.workspace = workspace
        self.surface = surface
        self.tile = tile
        self.widgetSize = widgetSize
        self.widgets = widgets
        let saved = NativeStateFile.load(workspace: workspace.id, tile: tile.path)
        store = TreeStore(savedState: saved)
        // (Every TreeStore made with init(savedState:) has a widget store.)
        widgetModel = XbinTreeModel(store: store.widget ?? TreeStore())
        hatches = TileHatches(workspace: workspace, tile: tile)
        let config = WebTileController.configuration(for: workspace, bridge: false)
        // D350: the widget is drawn as a kit card in the card's box; the app keeps the tile's store, delivers
        // tile-changed and opens a card's `link` actions in the system browser (`action.link`, CardActionRunner)
        var caps = XbinVocabulary.caps(app: AppInfo.version, renderer: "ios", runsLinks: true).withCard(cardBox).withStoreAndChanged().withCalls()
        // The screen's width class until a screen shows the tile and says
        // (setWidth): a phone's is compact, an iPad's regular at full width.
        caps.width = UIDevice.current.userInterfaceIdiom == .phone ? .compact : .regular
        // Only the component xbind names as this person's agent — never a
        // tile that says so about itself.
        isAgent = workspace.agent.isHolder(tile.path)
        if isAgent { caps = caps.withAgent() }
        self.caps = caps
        Self.install(RuntimeScript.startScripts(caps: caps, state: saved, surface: surface), in: config.userContentController)
        config.preferences.inactiveSchedulingPolicy = .none
        webView = WKWebView(frame: CGRect(x: 0, y: 0, width: 1, height: 1), configuration: config)
        super.init()
        calls.attach(self)
        let ucc = webView.configuration.userContentController
        ucc.add(WeakScriptHandler(self), contentWorld: .page, name: "xbn")
        ucc.add(WeakScriptHandler(self), contentWorld: .page, name: TileBridge.handlerName)
        webView.navigationDelegate = self
        webView.isUserInteractionEnabled = false
        webView.alpha = 0.01
        #if DEBUG
        webView.isInspectable = true
        #endif
        webView.accessibilityElementsHidden = true
        workspace.schemeHandler.register(webView, tile: tile.path)
        storeObservation = store.observe { [weak self] event in
            MainActor.assumeIsolated { self?.handle(event) }
        }
        widgetObservation = store.widget?.observe { [weak self] event in
            MainActor.assumeIsolated { self?.handleWidget(event) }
        }
        widgetModel.send = { [weak self] call in self?.call(call) }
    }

    /// Loads the runtime document — with a deep link's `fragment`, which the
    /// tile reads from `location.hash` as it starts (D189).
    func start(fragment: String? = nil) {
        if let fragment { route = TileScheme.hash(fragment).replacingOccurrences(of: "#", with: "", options: .anchored) }
        guard let url = TileScheme.runtimeURL(workspace: workspace.id, tile: tile.path, fragment: fragment) else {
            fail(.loadFailed("bad tile path"))
            return
        }
        lifecycle.start(at: Date())
        webView.load(URLRequest(url: url))
        watchLoading()
    }

    /// While loading, follows the code download (the stuck bar's words);
    /// ends once the tile is live, unreachable or fell back.
    private func watchLoading() {
        watch?.cancel()
        watch = Task { [weak self] in
            while !Task.isCancelled {
                guard let self, self.lifecycle.isLoading else { break }
                let p = await self.workspace.packs.progress(of: self.tile.path)
                if p != self.codeProgress { self.codeProgress = p }
                try? await Task.sleep(for: .milliseconds(500))
            }
            if let self, self.codeProgress != nil { self.codeProgress = nil }
        }
    }

    /// Retry after the workspace couldn't be reached (the bar's button,
    /// the workspace reachable again): a new open.
    func retry() {
        guard !stopped, lifecycle.unreachable != nil else { return }
        reload()
    }

    /// Caps and state before any page script (tree.md §1), then the tile ↔
    /// app bridge for xbin.dialog in the runtime too — for the next load.
    private static func install(_ scripts: [String], in ucc: WKUserContentController) {
        ucc.removeAllUserScripts()
        for s in scripts {
            ucc.addUserScript(WKUserScript(source: s, injectionTime: .atDocumentStart, forMainFrameOnly: true, in: .page))
        }
    }

    /// The end (the pool evicted it, it failed, the workspace signed out).
    func stop() {
        guard !stopped else { return }
        calls.ended()
        stopped = true
        watch?.cancel()
        widgetProbe?.cancel()
        hatches.stopAll()
        workspace.schemeHandler.unregister(webView)
        let ucc = webView.configuration.userContentController
        ucc.removeScriptMessageHandler(forName: "xbn", contentWorld: .page)
        ucc.removeScriptMessageHandler(forName: TileBridge.handlerName, contentWorld: .page)
        webView.stopLoading()
    }

    /// Reloads the runtime (the Reload menu, live reload, a grant change),
    /// with the state the tile saved last — not the one this screen opened
    /// with, or the tile's next save would overwrite the newer one.
    func reload() {
        guard !stopped else { return }
        calls.ended()
        store.reset()
        widgetProbe?.cancel()
        widgetProbe = nil
        widgetRemounts = 3
        lifecycle = NativeTileLifecycle()
        codeProgress = nil
        hatches.reloadPages()
        Self.install(RuntimeScript.startScripts(caps: caps, state: store.savedState, surface: surface), in: webView.configuration.userContentController)
        start()
    }

    /// The person opened the tile whose card started this runtime: the
    /// tile's full entry now (`xbn.open()`, D348), and a reload from now on
    /// is the whole tile's.
    func openFull() {
        guard surface == .card, !stopped else { return }
        surface = .full
        Self.install(RuntimeScript.startScripts(caps: caps, state: store.savedState, surface: .full), in: webView.configuration.userContentController)
        if lifecycle.phase == .live || lifecycle.documentLoaded { call(.open) } else { pendingOpen = true }
    }

    /// The tile's backend said its data changed (`tile-changed`, D349):
    /// `xbin.native.on('changed')` hears it (D350) — in a runtime that drew
    /// its view, or only its card (a card's runtime mounts no view tree).
    func tileChanged(_ keys: [String]) {
        guard !stopped, lifecycle.phase == .live || store.widget?.isMounted == true else { return }
        call(.changed(keys: keys))
    }

    // MARK: App → runtime

    func call(_ c: RuntimeCall) {
        if case .event = c { calls.acted() }
        Task {
            do { _ = try await webView.callAsyncJavaScript(c.functionBody, arguments: [:], in: nil, contentWorld: .page) } catch {
                #if DEBUG
                NSLog("xbin-emit runtime %@ refused a call: %@", tile.path, String(describing: error))
                #endif
            }
            // Flush the render the event caused now, not on the throttled
            // hidden document's next animation frame.
            if case .event = c {
                _ = try? await webView.callAsyncJavaScript(RuntimeCall.frame.functionBody, arguments: [:], in: nil, contentWorld: .page)
            }
        }
    }

    /// A deep link into the running view (D189): `xbn.navigate` sets the
    /// document's hash and fires `hashchange`; before the first tree it
    /// waits for the runtime.
    func navigate(_ fragment: String) {
        guard !stopped else { return }
        #if DEBUG
        NSLog("xbin-nav runtime %@ navigate %@ live %@", tile.path, fragment, String(lifecycle.phase == .live))
        #endif
        route = TileScheme.hash(fragment).replacingOccurrences(of: "#", with: "", options: .anchored)
        if lifecycle.phase == .live { call(.navigate(fragment)) } else { pendingNavigate = fragment }
    }

    /// The chrome tells the agent's view something (`xbn.agent`: what it
    /// was opened about); before the first tree it waits for the runtime.
    func tellAgent(_ msg: JSONValue) {
        guard isAgent, !stopped else { return }
        if lifecycle.phase == .live { call(.agent(msg)) } else { pendingAgentMessage = msg }
    }

    func setVisible(_ on: Bool) {
        #if DEBUG
        NSLog("xbin-nav runtime %@ visible %@ (was %@)", tile.path, String(on), String(describing: visible))
        #endif
        guard visible != on, !stopped else { return }
        visible = on
        if !on { hatches.hush() } // (what it plays stops with its screen, D419)
        if !on { calls.left() }
        webView.configuration.preferences.inactiveSchedulingPolicy = on ? .none : .throttle
        call(.visibility(on ? .visible : .hidden))
    }

    /// The card showing the widget is `size` now: the runtime draws for it
    /// (and a reload starts with it).
    func setWidgetSize(_ size: CardSize, box: NativeCardBox? = nil) {
        let b = box ?? CardActionRunner.box(size)
        if size != widgetSize {
            widgetSize = size
            caps.widgetSize = size
            call(.widgetSize(size))
        }
        guard b != cardBox else { return }
        cardBox = b
        caps.card = b
        call(.card(b))
    }

    /// The screen showing the tile is `width` wide now (a size class): the
    /// runtime is told (`xbin.native.width`), and a reload starts with it.
    func setWidth(_ width: WidthClass) {
        guard width != caps.width, !stopped else { return }
        caps.width = width
        call(.width(width))
    }

    // MARK: Runtime → app

    private func handle(_ event: TreeStoreEvent) {
        switch event {
        case .tree:
            lifecycle.mounted()
            // The view alone, not the tree materialized; and not the root: a sheet that opened beside the split made it a
            // fragment, the bar took the tile's name again, and everything on the screen was built anew under the sheet —
            // the lists at their top, who wrote still writing (an iPad, 2026-12-26).
            let split = store.tree.viewEntry?.type == "split"
            if splitRoot != split { splitRoot = split }
            hatches.prune(store.tree)
            probeWidget()
            keepScreen()
            if let f = pendingNavigate {
                pendingNavigate = nil
                call(.navigate(f))
            }
            if let m = pendingAgentMessage {
                pendingAgentMessage = nil
                call(.agent(m))
            }
        case .meta:
            title = store.meta.title
            if liveMark != store.meta.live { liveMark = store.meta.live }
            workspace.tileMeta.set(tile.path, store.meta)
        case .ready:
            widgetReady = true
            widgets.noteReady(tile.path)
            keepWidget() // the tree it shows real data in: what the next kept card is
        case .cardState(let c):
            widgetCardState = c
        case .failed(let f):
            fail(.store(f))
        case .state(let v):
            NativeStateFile.save(v, workspace: workspace.id, tile: tile.path)
        case .call(let c):
            perform(c)
        default:
            break
        }
    }

    /// The widget tree changed: keep it for the card when the runtime
    /// isn't live; a patch that didn't apply asks for the whole tree again
    /// (a few times — a runtime that keeps sending bad widget trees gets
    /// the cached card).
    private func handleWidget(_ event: TreeStoreEvent) {
        guard let widget = store.widget else { return }
        switch event {
        case .tree:
            keepWidget()
        case .failed(let f):
            print("xbin native \(tile.path) widget: \(f)")
            guard widgetRemounts > 0 else { return }
            widgetRemounts -= 1
            call(.remount(.widget))
        default:
            break
        }
    }

    /// Keeps the card's tree for its next kept copy — for a tile that says
    /// `ready()`, only once this runtime has said it (D350): its renders
    /// before (a skeleton, a stale count) are never kept over a good copy,
    /// though the app was closed while they were on their way.
    private func keepWidget() {
        guard let widget = store.widget, let root = widget.tree.root else { return }
        guard store.isReady || !widgets.usesReady(tile.path) else { return }
        widgets.record(tile.path, root: root, version: widget.version ?? 1, size: widgetSize)
    }

    /// Keeps what the full view shows (D348: painted at once the next time
    /// the tile opens at this route, while its runtime starts) — a moment
    /// after it last changed, not on every patch. A card's runtime that never
    /// opened its full entry keeps nothing.
    private func keepScreen() {
        guard surface == .full, !isAgent else { return }
        keeping?.cancel()
        keeping = Task { [weak self] in
            try? await Task.sleep(for: .seconds(2))
            guard let self, !Task.isCancelled, !self.stopped, let root = self.store.tree.root else { return }
            self.widgets.recordScreen(self.tile.path, route: self.route, root: root, version: self.store.version ?? 1)
        }
    }

    /// After the tile's first mount: a runtime that sends no widget soon
    /// after is one without (cards stop starting it for a while).
    private func probeWidget() {
        guard widgetProbe == nil, store.widget?.isMounted == false else { return }
        widgetProbe = Task { [weak self] in
            try? await Task.sleep(for: Self.widgetGrace)
            guard let self, !Task.isCancelled, !self.stopped, self.store.widget?.isMounted == false else { return }
            self.widgets.noteNoWidget(self.tile.path)
        }
    }

    /// What a widget's controls may ask of the app: the clipboard and the
    /// tile's images — no terminals, canvases or attachments on a card.
    var widgetServices: XbinServices {
        let imageData: @MainActor (String) async throws -> Data = { [weak self] src in
            guard let self else { throw URLError(.cancelled) }
            let r = try await self.tileFile(src)
            guard r.isSuccess else { throw APIError(r) }
            return r.body
        }
        let copy: @MainActor (String) -> Void = { UIPasteboard.general.string = $0 }
        var s = XbinServices(copy: copy, imageData: imageData)
        s.haptic = { Haptics.play($0) }
        return s
    }

    /// `xbin.native.agent(msg)`: the view asks the chrome to show something
    /// by id. Only the person's agent may ask (any other tile is refused),
    /// only ids and a word are read (AgentBridge), and what is then shown
    /// comes from xbind — nothing here decides or approves anything.
    private func performAgent(_ c: BridgeCall) {
        switch decideAgent(c.agentMessage ?? .null) {
        case .refuse(let why):
            call(.resolve(id: c.id, value: .null, error: why))
        case let action:
            let shown = agentHost?.ask(action) ?? false
            call(.resolve(id: c.id, value: .bool(shown)))
        }
    }

    /// What a message of the view asks for — by the one rule (AgentBridge),
    /// against the component xbind names as this person's agent.
    private func decideAgent(_ msg: JSONValue) -> AgentBridge.Action {
        let holder = workspace.agent.holderPath
        return AgentBridge.decide(msg, tile: tile.path, holder: holder.isEmpty ? nil : holder)
    }

    #if DEBUG
    /// A Debug build's UI tests: `msg` as if this runtime's view had sent it
    /// with `xbin.native.agent` — through the same decision and the same
    /// host (`-XbinAgentDebugAsk`, AgentTileView). Whether anything was shown.
    @discardableResult
    func debugAgentAsk(_ msg: JSONValue) -> Bool {
        switch decideAgent(msg) {
        case .refuse: return false
        case let action: return agentHost?.ask(action) ?? false
        }
    }
    #endif

    private func perform(_ c: BridgeCall) {
        if calls.perform(c) { return }
        if c.what == BridgeCall.agentWhat { performAgent(c); return }
        if c.what == BridgeCall.storeWhat {
            // xbin.native.store (D350): the tile's own small store, kept by the app per workspace (and partition)
            switch workspace.tileStore.handle(c.args, scope: workspace.storeScope(tile.path, partitioned: tile.isPartitioned)) {
            case .success(let v): call(.resolve(id: c.id, value: v))
            case .failure(let e): call(.resolve(id: c.id, value: .null, error: e.message))
            }
            return
        }
        switch NativeCallAction.decide(c, canOpenLinks: tile.canOpenLinks) {
        case .copy(let text):
            UIPasteboard.general.string = text
            call(.resolve(id: c.id, value: true))
        case .open(let url):
            calls.open(c, url)
        case .share(let text, let url, let file):
            Task { await share(c.id, text: text, url: url, file: file) }
        case .refuse(let why):
            call(.resolve(id: c.id, value: .null, error: why))
        }
    }

    /// The share sheet; a tile file is downloaded with the tile's frame token.
    private func share(_ id: JSONValue, text: String?, url: URL?, file: String?) async {
        var items: [Any] = []
        if let text { items.append(text) }
        if let url { items.append(url) }
        if let file, let r = try? await tileFile(file), r.isSuccess {
            // its own name: the response's Content-Disposition (a zip is named
            // only there), else the reference's last segment (D208)
            let name = TileResource.dispositionName(r.header("Content-Disposition")) ?? TileResource.shareName(file)
            let dest = FileManager.default.temporaryDirectory.appendingPathComponent(name)
            if (try? r.body.write(to: dest)) != nil { items.append(dest) }
        }
        if items.isEmpty {
            call(.resolve(id: id, value: .null, error: "share: nothing could be shared"))
            return
        }
        shareItems = items
        call(.resolve(id: id, value: true))
    }

    /// A file of the tile, fetched with the tile's frame token (images,
    /// shared files) — never through the bridge (§7.5). Relative to its page,
    /// or its own `/c/<self>/…` or `/api/<self>/…` (TileResource); anything
    /// else is refused.
    func tileFile(_ ref: String) async throws -> APIResponse {
        guard let path = TileResource.assetPath(ref, tile: tile.path, known: workspace.catalog.tiles.map(\.path)) else {
            throw APIError(status: 403, message: "not a file of this tile")
        }
        let tokens = workspace.frameTokens
        let token = try await tokens.token(for: tile.path)
        let r = try await getFile(path, token: token)
        guard r.status == 401 else { return r }
        // The token died with the session behind it: renew it once.
        await tokens.invalidate(tile.path, token: token)
        return try await getFile(path, token: try await tokens.renew(tile.path))
    }

    private func getFile(_ path: String, token: String) async throws -> APIResponse {
        var headers = [TileScheme.frameTokenHeader: token, TileScheme.clientHeader: AppInfo.clientHeader]
        headers["Accept"] = "*/*"
        return try await workspace.transport.send(APIRequest("GET", path, headers: headers), to: workspace.origin)
    }

    /// What the renderer asks of the app: the clipboard, links (only with
    /// cap:open-links, ND11), tile images by frame token, and the escape
    /// hatches — terminal, canvas, attach (TileHatches).
    var services: XbinServices {
        // Typed locals: the closures inline in one call (one of them behind
        // a ternary) crashed the type checker's diagnostics on Xcode 27.
        var openLink: (@MainActor (URL) -> Void)?
        if tile.canOpenLinks { openLink = { url in TileCalls.openExternally(url) } }
        let imageData: @MainActor (String) async throws -> Data = { [weak self] src in
            guard let self else { throw URLError(.cancelled) }
            let r = try await self.tileFile(src)
            guard r.isSuccess else { throw APIError(r) }
            return r.body
        }
        let copy: @MainActor (String) -> Void = { UIPasteboard.general.string = $0 }
        var s = hatches.services(copy: copy, openLink: openLink, imageData: imageData)
        calls.fill(&s)
        s.openDocs = Docs.opener(workspace) // a tip's Learn more (D414): a page of xbin's docs, and nothing else
        // the mic of a composer that asks (`dictate`, D426): the app hears and shows, the tile gets the words accepted
        DictationRoom.shared.refreshAvailable()
        s.dictation = dictation
        s.pickContacts = { await TileContactPicker.pick($0) } // the system's own list: the tile gets who is chosen (D419)
        // `request` and `session` nodes are the app's to draw, from xbind's
        // reading of the id — and only in the agent's own container.
        if isAgent, let host = agentHost {
            s.trustedNode = host.node
            s.composerFocus = host.composerFocus // (the caret in its message box, when the app asks: D335)
            s.dictatesUnasked = true // (its composer has the mic without asking, D241)
            // whose its quick replies are
            s.suggestionsLabel = "Suggested by your agent: tap to edit, then send"
        }
        return s
    }

    private func fail(_ why: NativeTileLifecycle.Fallback) {
        guard !lifecycle.isFallback else { return }
        lifecycle.fail(why)
        fallBack()
    }

    private func fallBack() {
        watch?.cancel()
        let banner = lifecycle.fallback?.banner ?? "Showing the web page."
        if case .store(let f)? = lifecycle.fallback { print("xbin native \(tile.path): \(f)") }
        onFallback?(banner)
    }
}

extension NativeTileRuntime: WKNavigationDelegate, WKScriptMessageHandler {
    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
        guard message.frameInfo.isMainFrame else { return }
        if message.name == "xbn" {
            _ = store.receive(body: message.body)
            return
        }
        guard let s = message.body as? String, let req = TileBridge.parse(.string(s)) else { return }
        switch req {
        case .dialog(let id, let spec):
            if limits.admitDialog(id) { tileDialog = TileDialog(id: id, spec: spec) }
            else { reply(id, DialogSpec.result(button: nil, values: [:])) }
        default:
            // Windows and menus belong to web pages; a native UI uses screens.
            if case .window(let id, _) = req { reply(id, nil) }
        }
    }

    func reply(_ id: String, _ result: JSONValue?) {
        webView.evaluateJavaScript(TileBridge.replyScript(id: id, result: result), in: nil, in: .page) { _ in }
    }

    func resolveDialog(_ id: String, button: JSONValue?, values: [String: JSONValue]) {
        tileDialog = nil
        limits.dialogClosed(id)
        reply(id, DialogSpec.result(button: button, values: values))
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        lifecycle.loaded(at: Date())
        if pendingOpen {
            pendingOpen = false
            call(.open)
        }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
        loadFailed(error)
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
        loadFailed(error)
    }

    /// The runtime document didn't load: a network failure keeps what the
    /// device has, with Retry (D348) — the web page would fail the same way;
    /// anything else falls back. A navigation another load replaced
    /// (a reload, Retry) is no failure.
    private func loadFailed(_ error: any Error) {
        let ns = error as NSError
        if ns.domain == NSURLErrorDomain, ns.code == NSURLErrorCancelled { return }
        lifecycle.loadFailed(error.localizedDescription, network: NetworkFailure.isNetwork(error))
        if lifecycle.isFallback { fallBack() }
    }

    /// WebKit's process died: restarted once in an open (memory pressure
    /// takes hidden documents), the web page the second time.
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        guard !stopped else { return }
        calls.ended()
        if lifecycle.crashed() {
            store.reset()
            Self.install(RuntimeScript.startScripts(caps: caps, state: store.savedState, surface: surface),
                         in: webView.configuration.userContentController)
            start()
        } else {
            fallBack()
        }
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationResponse: WKNavigationResponse) async -> WKNavigationResponsePolicy {
        if let h = navigationResponse.response as? HTTPURLResponse, !(200..<300).contains(h.statusCode) {
            lifecycle.loadFailed("HTTP \(h.statusCode)", network: false)
            fallBack()
            return .cancel
        }
        return .allow
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        // The runtime document never navigates away.
        guard let u = navigationAction.request.url, u.scheme?.lowercased() == TileScheme.scheme,
              u.host?.lowercased() == workspace.id else { return .cancel }
        return .allow
    }
}

/// Whether a native tile's first screen took the tile's ⋯ into its own
/// (``XbinHostMenu``): the screen's bar then leaves its ⋯ out.
@MainActor @Observable
final class TileMenuPlace {
    var merged = false
}

/// The screen of a native tile: the renderer over the runtime's tree. The
/// runtime comes from ``NativeRuntimePool`` — warm when the tile's widget
/// ran it, kept warm after the screen goes — which parks its hidden
/// document in the window (so WebKit keeps its timers running).
struct NativeTileScreen: View {
    static func width(_ c: UserInterfaceSizeClass?) -> WidthClass? {
        switch c {
        case .compact: return .compact
        case .regular: return .regular
        default: return nil
        }
    }

    let workspace: WorkspaceModel
    let tile: TileInfo
    /// A deep link's fragment (`#c=42`): the runtime starts with it, or a
    /// running one navigates to it (D189).
    var fragment: String?
    let fallBack: (String) -> Void

    @Environment(WorkspaceNav.self) private var nav
    @Environment(\.horizontalSizeClass) private var sizeClass
    @Environment(\.panelActive) private var panelActive
    @State private var runtime: NativeTileRuntime?
    /// This screen's claim on the runtime (the pool pins it while held).
    @State private var claim: UUID?
    /// The deep link already handed to the runtime (D189): coming back from
    /// a page the tile pushed onto this stack doesn't open it again.
    @State private var handledFragment: String?
    /// Whether the tile's own first screen holds this screen's ⋯ items.
    @State private var tileMenu = TileMenuPlace()

    /// Opened at a place inside the tile (a link, a notification, a card's New chat), on a phone: that screen covers
    /// the tile's first one from the start. The first one's large title is then asked for while it is covered, and a
    /// bar that was small until then stays small over it once one goes back — a list with no name (the chat tile's,
    /// 2026-12-26). So the page stands large while the tile loads. Any other opening keeps the page's small title: a
    /// tile whose first screen is small would be left with the tall bar.
    private var opensInside: Bool { fragment?.isEmpty == false && sizeClass != .regular }

    /// What the tile's view last showed at this route (D348): painted at
    /// once while its runtime starts underneath — a still picture of what
    /// was in front (KeptScreen), a split's or nav's included.
    private var kept: WidgetStore.Snapshot? {
        let route = fragment.map { TileScheme.hash($0).replacingOccurrences(of: "#", with: "", options: .anchored) } ?? ""
        return NativeRuntimePool.shared.widgets(workspace).screen(tile.path, route: route)
    }

    /// On a regular width a live tree whose root is a split draws its columns' own titles and bars: the tile's name in
    /// the panel's bar would sit over them a second time. Any other tree (a screen, a stack) keeps the tile's name and
    /// plate in the bar (D369), as on a phone.
    private var ownsBar: Bool { sizeClass == .regular && runtime?.lifecycle.phase == .live && runtime?.splitRoot == true }

    /// The app's items for the tile: in the bar's ⋯, or at the end of the tile's first screen's ⋯ (XbinHostMenu).
    private var hostMenu: XbinHostMenu {
        let place = tileMenu
        let base: [XbinHostMenu.Item] = [
            .init("Reload", systemImage: "arrow.clockwise") { runtime?.reload() },
            .init("Open as web page", systemImage: "globe") {
                AppSettings.setForcesWeb(workspace.id, tile.path, true)
                fallBack("Showing the web page — the native view is off for this tile.")
            },
            // The tile's sessions screen (D132): its tabs and tools.
            .init("Sessions & tools", systemImage: "rectangle.stack") {
                workspace.open(.sessions(tile: tile.path, show: .first), in: nav)
            },
            .init("New session…", systemImage: "plus.rectangle.on.rectangle") {
                workspace.open(.sessions(tile: tile.path, show: .launcher), in: nav)
            },
        ]
        return XbinHostMenu(items: base, merged: { on in if place.merged != on { place.merged = on } })
    }

    /// The tile's inner screens (D348), its view at that route: in the app's own ⋯ only. A first screen with a ⋯ of its
    /// own gives the ways to the tile's screens there itself: the agent template's read Automations twice.
    private var innerScreens: [XbinHostMenu.Item] {
        let ws = workspace
        let path = tile.path
        let window = nav
        return tile.innerScreens.map { sc in
            let symbol = sc.icon.flatMap { XbinIcons.symbols[$0] } ?? "rectangle.portrait"
            return XbinHostMenu.Item(sc.title, systemImage: symbol) { ws.open(.tile(path, fragment: sc.route), in: window) }
        }
    }

    var body: some View {
        ZStack {
            if let rt = runtime {
                if rt.lifecycle.phase == .live {
                    // In the panel's NavigationStack: a collapsing split pushes
                    // onto it rather than nesting a stack (D189).
                    XbinTreeView(store: rt.store, send: { rt.call($0) }, services: rt.services,
                                 options: XbinRenderOptions(hostNavigation: true))
                        // the tile's first screen takes this screen's ⋯ into a ⋯ of its own, at any width
                        .environment(\.xbinHostMenu, hostMenu)
                        .environment(\.xbinEdgeBack, XbinInnerBack.installer)
                        .modifier(TileInFront())
                        .overlay(alignment: .bottom) { AttachStatusView(flow: rt.hatches.attach) }
                        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { rt.calls.pane = $0 }
                } else if let why = rt.lifecycle.unreachable {
                    // (D348) what the device kept, with Retry — never the web page, which would fail the same way
                    KeptScreen(snapshot: kept)
                        .overlay(alignment: .bottom) { UnreachableBar(message: why) { rt.retry() } }
                } else {
                    NativeLoadingView(workspace: workspace, runtime: rt, kept: kept) {
                        fallBack("")
                    }
                    .navigationBarTitleDisplayMode(opensInside ? .large : .inline)
                }
            }
        }
        .navigationTitle(Text(verbatim: runtime?.title ?? tile.title))
        .modifier(TileBarTitleIf(shown: !ownsBar, workspace: workspace, path: tile.path, title: runtime?.title ?? tile.title))
        .toolbar {
            // The tile's ⋯ — unless the tile's first screen has a ⋯ of its own and took these items into it: two
            // side by side, beside the way back, the switcher, the screen's own button and the workspace
            // agent's, left the bar no room and it dropped the screen's title (the agent template's list, 2026-12-01).
            // The same at any width: on a regular one (an open Duo, an iPad) the rendered split's columns draw
            // bars of their own, with the tile's title and its ⋯ over them a second set.
            if !(runtime?.lifecycle.phase == .live && tileMenu.merged) {
                ToolbarItem(placement: .primaryAction) {
                    Menu {
                        ForEach(hostMenu.items + innerScreens) { item in
                            Button(item.title, systemImage: item.systemImage) { item.action() }
                        }
                    } label: { Image(systemName: "ellipsis") }
                    .accessibilityLabel("More")
                }.preferVerticalBar()
            }
        }
        .onAppear {
            let pool = NativeRuntimePool.shared
            if let rt = runtime, !rt.stopped, claim != nil {
                if let w = Self.width(sizeClass) { rt.setWidth(w) }
                rt.setVisible(true) // back from under a window it pushed
                return
            }
            if let id = claim { pool.close(workspace, tile.path, screen: id) }
            let id = UUID()
            let link = NativeHostedStack.fragment(fragment, handled: handledFragment)
            handledFragment = fragment
            let rt = pool.open(workspace, tile, screen: id, fragment: link, fallBack: fallBack)
            rt.hatches.nav = nav // canvas islands push onto this window (Navigation.swift)
            if let w = Self.width(sizeClass) { rt.setWidth(w) }
            claim = id
            runtime = rt
        }
        .onDisappear {
            #if DEBUG
            NSLog("xbin-nav tile screen %@ disappears: surface %@ stacked %@", tile.path, String(describing: nav.surface), String(nav.stillStacked(window: nil)))
            #endif
            // Covered by a page its own tree pushed onto this stack (a
            // split's detail, D189): the window still shows this tile — it
            // stays live and visible. Covered by a window this tile pushed
            // (an island's xbin.window): it shows again on the pop, islands
            // and all — keep the claim. Gone: let the pool have it.
            if case .tile(let path, _, _)? = nav.surface, path == tile.path, !nav.stillStacked(window: nil) { return }
            if nav.stillStacked(window: nil) {
                runtime?.setVisible(false)
            } else if let id = claim {
                NativeRuntimePool.shared.close(workspace, tile.path, screen: id)
                claim = nil
            }
        }
        // Gone back from: the panel is kept for the way forward, its toast and its undos are not (D421).
        .onChange(of: panelActive) { _, on in if !on { runtime?.calls.left() } }
        // The panel's width class: the tile lays out for it (xbin.native.width).
        .onChange(of: sizeClass) { _, c in if let w = Self.width(c) { runtime?.setWidth(w) } }
        // Another deep link to the open tile (D189).
        .onChange(of: fragment) { _, f in
            if let link = NativeHostedStack.fragment(f, handled: handledFragment) { runtime?.navigate(link) }
            handledFragment = f
        }
        // Live reload (§7.7): the tile's source changed — remount.
        .task(id: tile.path) { await workspace.events.onReload(of: tile.path) { runtime?.reload() } }
        .sheet(item: Binding(get: { runtime?.tileDialog }, set: { if $0 == nil, let d = runtime?.tileDialog { runtime?.resolveDialog(d.id, button: nil, values: [:]) } })) { d in
            TileDialogSheet(from: tile.path, dialog: d) { b, v in runtime?.resolveDialog(d.id, button: b, values: v) }
                .presentationDetents([.medium, .large])
        }
        .sheet(isPresented: Binding(get: { runtime?.shareItems != nil }, set: { if !$0 { runtime?.shareItems = nil } })) {
            ShareSheet(items: runtime?.shareItems ?? [])
        }
    }
}


/// The tile's name in the panel's bar (``tileBarTitle``), unless a rendered tree's own bars carry the titles.
private struct TileBarTitleIf: ViewModifier {
    let shown: Bool
    let workspace: WorkspaceModel
    let path: String
    let title: String

    // One view either way: with a branch for each, the tile's whole screen was built anew as one became the other.
    func body(content: Content) -> some View {
        content
            .toolbar {
                if shown { ToolbarItem(placement: .principal) { TileBarTitle(workspace: workspace, path: path, title: title) } }
            }
            // the title stays the name Back says on what is pushed over this screen
            .toolbar(removing: shown ? nil : .title)
    }
}
