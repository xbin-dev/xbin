import Foundation
import Observation
import UIKit
import WebKit
import XbinCore

/// A JavaScript `alert`/`confirm`/`prompt` waiting for the user.
struct JSDialog: Identifiable {
    enum Kind { case alert, confirm, prompt(defaultText: String) }
    let id = UUID()
    var kind: Kind
    var message: String
    var answer: (Bool, String?) -> Void
}

/// A tile's `xbin.dialog` waiting for the user.
struct TileDialog: Identifiable {
    let id: String
    var spec: DialogSpec
}

/// One tile page (plans/native.md §6): a WKWebView on the workspace's
/// scheme handler and data store, the bridge (§6.2) and the page's state
/// for the native chrome (§6.3).
@MainActor
@Observable
final class WebTileController: NSObject {
    let workspace: WorkspaceModel
    let tile: String
    let canOpenLinks: Bool
    /// Trusted chrome (§6.3): the page on the workspace's own origin, as
    /// the user — signed in by a web ticket redeemed in this view, with a
    /// cookie store of its own — never under a frame token.
    let chrome: Bool
    let webView: WKWebView

    var progress: Double = 0
    /// The page has its own history to go back in (the bar's page-back:
    /// the edge swipes are the panels').
    var canGoBack = false
    var isLoading = true
    var loadError: String?
    var pageTitle: String = ""
    /// The color WebKit draws behind the page (its html/body background,
    /// else the web view's white): the screen paints it behind the bars,
    /// so the page's own color runs up under the toolbar.
    var pageBackground: UIColor?
    var jsDialog: JSDialog?
    var tileDialog: TileDialog?
    var shareItems: [Any]?

    /// An island as tall as its page (canvas `fit`, rev 3).
    @ObservationIgnored private(set) var fit: PageFit?

    @ObservationIgnored private var limits = SpawnLimits()
    @ObservationIgnored private var observations: [NSKeyValueObservation] = []
    @ObservationIgnored private var backgroundedAt: Date?
    /// The workspace transport's generation this page was loaded at: when
    /// its address changed meanwhile (a tunnel lost its port, D204), the
    /// page reloads on the new one.
    @ObservationIgnored private var loadedGeneration = 0
    /// The page's last load failed (no connection, the connection lost —
    /// a tunnel that was down reads so too) or showed a gateway's error: it
    /// reloads when the workspace is reachable again (D211, D213).
    @ObservationIgnored private var failedLoad = false
    @ObservationIgnored private var downloads: [ObjectIdentifier: URL] = [:]
    @ObservationIgnored private let initialURL: URL?
    /// The navigation of the window this page is in — where its
    /// `xbin.window` pushes. The creator sets it from
    /// `@Environment(WorkspaceNav.self)`; nil (a page outside a window's
    /// navigation) answers `xbin.window` with null.
    @ObservationIgnored weak var nav: WorkspaceNav?

    convenience init(workspace: WorkspaceModel, tile: String, canOpenLinks: Bool, subpath: String = "", query: String? = nil,
                     fragment: String? = nil) {
        self.init(workspace: workspace, tile: tile, canOpenLinks: canOpenLinks,
                  url: TileScheme.pageURL(workspace: workspace.id, tile: tile, subpath: subpath, query: query, fragment: fragment))
    }

    /// A chrome tile's page (§6.3): `/c/<tile>/[sub]` on the workspace's
    /// origin, reached through a web ticket (WorkspaceModel.chromeURL).
    convenience init(chromeTile tile: TileInfo, workspace: WorkspaceModel, subpath: String = "") {
        let sub = WindowSpec.stripTraversal(subpath)
        var path = "/c/\(URLComponent.encodePath(tile.path))/"
        if !sub.isEmpty { path += URLComponent.encodePath(sub) + (subpath.hasSuffix("/") ? "/" : "") }
        self.init(workspace: workspace, tile: tile.path, canOpenLinks: true, url: nil, chromePath: path)
    }

    /// One of xbind's own pages (D181; XbindPageScreen): top level on the
    /// workspace's origin, as chrome is — the chrome store, no bridge —
    /// signed in by its one-shot web ticket or not shown at all (no plain
    /// page to sign in on, unlike a chrome tile on an older xbind).
    convenience init(page: XbindPage, workspace: WorkspaceModel) {
        self.init(workspace: workspace, tile: "", canOpenLinks: true, url: nil, page: page)
    }

    /// A page of xbin's docs (`/docs/<page>.md#<anchor>`, D414; DocsSheet): top level on the workspace's origin, signed
    /// in as a chrome tile is, no bridge.
    convenience init(docs href: String, workspace: WorkspaceModel) {
        self.init(workspace: workspace, tile: "", canOpenLinks: true, url: nil, chromePath: href)
    }

    @ObservationIgnored private var chromePath: String?
    @ObservationIgnored private(set) var page: XbindPage?

    /// A page of `tile` by its scheme URL. An `island` (a native tile's
    /// `canvas src`, TileHatches) sits inside a native screen: no pull to
    /// refresh. No page swipes back and forward anywhere: the edges are the
    /// window's panels' (PanelStack); a page with history gets a page-back
    /// item in the bar instead. `fit`: the island is as tall as its page,
    /// 100vh standing for that many points (PageFit).
    init(workspace: WorkspaceModel, tile: String, canOpenLinks: Bool, url: URL?, island: Bool = false, chromePath: String? = nil,
         page: XbindPage? = nil, fit: Double? = nil) {
        let chromeAt = chromePath ?? page?.path
        self.workspace = workspace
        self.tile = tile
        self.canOpenLinks = canOpenLinks
        chrome = chromeAt != nil
        self.chromePath = chromeAt
        self.page = page
        initialURL = url
        let config = Self.configuration(for: workspace, bridge: chromeAt == nil, chrome: chromeAt != nil, viewport: fit == nil)
        webView = island ? IslandWebView(frame: .zero, configuration: config) : WKWebView(frame: .zero, configuration: config)
        super.init()
        if let fit { self.fit = PageFit(webView, unit: fit, html: false) }
        if !chrome {
            webView.configuration.userContentController.add(WeakScriptHandler(self), contentWorld: .page, name: TileBridge.handlerName)
        }
        webView.navigationDelegate = self
        webView.uiDelegate = self
        webView.allowsBackForwardNavigationGestures = false
        webView.customUserAgent = nil
        #if DEBUG
        webView.isInspectable = true
        #endif
        if !island {
            let refresh = UIRefreshControl()
            refresh.addTarget(self, action: #selector(pulled(_:)), for: .valueChanged)
            webView.scrollView.refreshControl = refresh
        }
        if !chrome { workspace.schemeHandler.register(webView, tile: tile) }
        NotificationCenter.default.addObserver(self, selector: #selector(workspaceReachable(_:)), name: .xbinWorkspaceReachable, object: nil)
        observations = [
            webView.observe(\.estimatedProgress) { [weak self] wv, _ in
                MainActor.assumeIsolated { self?.progress = wv.estimatedProgress }
            },
            webView.observe(\.title) { [weak self] wv, _ in
                MainActor.assumeIsolated { self?.pageTitle = wv.title ?? "" }
            },
            webView.observe(\.underPageBackgroundColor) { [weak self] wv, _ in
                MainActor.assumeIsolated { self?.pageBackground = wv.underPageBackgroundColor }
            },
            webView.observe(\.canGoBack) { [weak self] _, _ in
                MainActor.assumeIsolated { self?.updateCanGoBack() }
            },
        ]
    }

    /// Whether the page can go back — not onto the used sign-in link a
    /// chrome page came through.
    private func updateCanGoBack() {
        let back = webView.backForwardList.backItem?.url
        canGoBack = webView.canGoBack && !(chrome && (back?.path.hasPrefix("/login") ?? false))
    }

    func goBack() { webView.goBack() }

    /// A configuration for this workspace: its data store (§4), its scheme
    /// handler (§6.1), and — for tile pages — the bridge script (§6.2) and
    /// the viewport a desktop-first page lacks (§6.3, XbinCore's
    /// TileViewport: the device's width, or the page's own width fitted to
    /// the screen; a page with a viewport of its own is left alone).
    /// (`viewport` false: an island's PageFit sees to that itself.)
    static func configuration(for ws: WorkspaceModel, bridge: Bool, chrome: Bool = false, viewport: Bool = true) -> WKWebViewConfiguration {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = chrome ? ws.chromeDataStore : ws.dataStore
        if !chrome { c.setURLSchemeHandler(ws.schemeHandler, forURLScheme: TileScheme.scheme) }
        c.allowsInlineMediaPlayback = true
        c.preferences.javaScriptCanOpenWindowsAutomatically = false
        c.defaultWebpagePreferences.preferredContentMode = .mobile
        let ucc = WKUserContentController()
        if bridge {
            ucc.addUserScript(WKUserScript(source: TileBridge.userScript, injectionTime: .atDocumentStart,
                                           forMainFrameOnly: true, in: .page))
        }
        if viewport, bridge || chrome {
            ucc.addUserScript(WKUserScript(source: TileViewport.userScript, injectionTime: .atDocumentStart,
                                           forMainFrameOnly: true, in: .world(name: TileViewport.contentWorld)))
        }
        c.userContentController = ucc
        return c
    }

    func load() {
        loadError = nil
        loadedGeneration = workspace.transport.generation
        if let page {
            Task {
                switch await workspace.pageDestination(page) {
                case .open(let u): webView.load(URLRequest(url: u))
                case .failed(let why): loadError = why
                }
            }
            return
        }
        if let chromePath {
            Task {
                guard let u = await workspace.chromeURL(path: chromePath) else { loadError = "Bad tile path"; return }
                webView.load(URLRequest(url: u))
            }
            return
        }
        guard let u = initialURL else { loadError = "Bad tile path"; return }
        webView.load(URLRequest(url: u))
    }

    func reload() {
        loadError = nil
        // One of xbind's pages reloads through a fresh ticket: its cookie
        // session may have ended, and a plain reload would then land on the
        // password form rather than the page.
        if webView.url == nil || page != nil { load() } else { webView.reload() }
    }

    @objc private func pulled(_ sender: UIRefreshControl) {
        reload()
        sender.endRefreshing()
    }

    /// Closed (the page unregistered, its bridge gone): `reopen` undoes it.
    @ObservationIgnored private(set) var closed = false

    func close() {
        guard !closed else { return }
        closed = true
        if !chrome {
            workspace.schemeHandler.unregister(webView)
            webView.configuration.userContentController.removeScriptMessageHandler(forName: TileBridge.handlerName, contentWorld: .page)
        }
        webView.stopLoading()
    }

    /// The screen is back after a `close` that wasn't its end: the page is
    /// registered and bridged again, and loads afresh.
    func reopen() {
        guard closed else { return }
        closed = false
        if !chrome {
            workspace.schemeHandler.register(webView, tile: tile)
            webView.configuration.userContentController.add(WeakScriptHandler(self), contentWorld: .page, name: TileBridge.handlerName)
        }
        load()
    }

    /// Scene phase: a page suspended longer than its frame token (15 min)
    /// reloads (its own WebSockets carry the page's token).
    func didEnterBackground() { backgroundedAt = Date() }

    func willEnterForeground() {
        let since = backgroundedAt
        backgroundedAt = nil
        let transport = workspace.transport
        Task {
            // The transport is ready first — a tunnel's forwarder comes back
            // (D204), and only then is it known whether it kept its port; a
            // direct connection is ready at once.
            _ = try? await transport.ready()
            if transport.generation != loadedGeneration {
                // The workspace's address moved: a chrome page opens afresh
                // there (a new ticket), a tile page reloads (its own
                // WebSockets were told the old address).
                if chrome { load() } else { reload() }
            } else if let t = since, Date().timeIntervalSince(t) > 14 * 60 {
                reload()
            }
        }
    }

    /// The workspace is reachable again after the way to it failed — its
    /// tunnel came up, or its events socket is back, whatever the transport
    /// (D211, D213): a page whose load failed meanwhile loads again; any
    /// other page hears `online` — its sockets may have gone with the
    /// network, and a page that listens (xbin-client's events) reconnects
    /// now rather than at the end of its backoff.
    @objc private func workspaceReachable(_ n: Notification) {
        guard (n.object as? String) == workspace.id, !closed else { return }
        if failedLoad || loadError != nil {
            tunnelLog("a page that failed loads again (\(chromePath ?? (tile.isEmpty ? "page" : tile)))", workspace: workspace.id)
            reload()
        } else {
            webView.evaluateJavaScript("window.dispatchEvent(new Event('online'))", in: nil, in: .page) { _ in }
        }
    }

    /// Where a top-level navigation to `url` may go on this workspace
    /// (D204): `url` itself on the address its requests go to, a URL on its
    /// public origin moved there, nil for anything else. On a direct
    /// connection that is `url` on the workspace's own origin.
    private func ownURL(_ url: URL) -> URL? {
        TileScheme.redirect(to: url, origin: workspace.transportOrigin, publicOrigin: workspace.origin)
    }

    // MARK: Bridge replies

    func reply(_ id: String, _ result: JSONValue?) {
        webView.evaluateJavaScript(TileBridge.replyScript(id: id, result: result), in: nil, in: .page) { _ in }
    }

    func resolveDialog(_ id: String, button: JSONValue?, values: [String: JSONValue]) {
        tileDialog = nil
        limits.dialogClosed(id)
        reply(id, DialogSpec.result(button: button, values: values))
    }

    /// A window this page opened was closed (popped, or it asked).
    func windowClosed(_ id: String) {
        if limits.windowClosed(id) { reply(id, nil) }
    }

    fileprivate func handle(_ request: TileBridge.Request) {
        switch request {
        case .dialog(let id, let spec):
            guard limits.admitDialog(id) else {
                reply(id, DialogSpec.result(button: nil, values: [:]))
                return
            }
            tileDialog = TileDialog(id: id, spec: spec)
        case .window(let id, let spec):
            // Its own window's navigation, never the focused window's.
            guard let nav, limits.admitWindow(id) else { reply(id, nil); return }
            let target = spec.target(from: tile)
            nav.push(PushedWindow(fromTile: tile, target: target, title: spec.displayTitle(from: tile), replyID: id))
            WindowReplies.shared.register(id) { [weak self] in self?.windowClosed(id) }
        case .windowClose(let id):
            nav?.close(replyID: id)
            windowClosed(id)
        case .contextMenu:
            break // iOS long-press already shows WebKit's own menu
        case .meta(let m):
            workspace.tileMeta.set(tile, m) // the page's title, icon and badge (xbin.meta, D194), bounded there
        }
    }
}

/// Who to tell when a pushed window goes away (by its request id).
@MainActor
final class WindowReplies {
    static let shared = WindowReplies()
    private var closers: [String: () -> Void] = [:]
    func register(_ id: String, _ f: @escaping () -> Void) { closers[id] = f }
    func closed(_ id: String) { closers.removeValue(forKey: id)?() }
}

// MARK: - WebKit delegates

extension WebTileController: WKNavigationDelegate, WKUIDelegate {
    func webView(_ webView: WKWebView, didStartProvisionalNavigation navigation: WKNavigation!) {
        isLoading = true
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        isLoading = false
        loadError = nil
        updateCanGoBack()
    }

    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) {
        isLoading = false
        if (error as NSError).code != NSURLErrorCancelled {
            loadError = error.localizedDescription
            failedLoad = true
        }
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) {
        isLoading = false
        if (error as NSError).code != NSURLErrorCancelled {
            loadError = error.localizedDescription
            failedLoad = true
        }
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        loadError = "The page stopped (its web process ended)."
    }

    /// Navigation stays on this workspace's scheme (a chrome page: on the
    /// workspace's own origin); a link elsewhere opens in the browser only
    /// with cap:open-links (ND11), as the browser sandbox allows.
    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let url = navigationAction.request.url else { return .cancel }
        // One of xbind's pages linking the workspace itself ("← workspace",
        // `/`): the app's own Home, not the web shell in this view.
        if page != nil, navigationAction.navigationType == .linkActivated,
           ownURL(url) != nil, url.path.isEmpty || url.path == "/" {
            nav?.goHome()
            return .cancel
        }
        if chrome, let to = ownURL(url) {
            if to == url { return .allow }
            // The workspace's public address, on a workspace reached through
            // its tunnel (D204): the same page on the tunnel's address.
            if navigationAction.targetFrame?.isMainFrame != false { webView.load(URLRequest(url: to)) }
            return .cancel
        }
        if url.scheme?.lowercased() == TileScheme.scheme {
            return !chrome && url.host?.lowercased() == workspace.id ? .allow : .cancel
        }
        if url.scheme == "about" || url.scheme == "blob" || url.scheme == "data" { return .allow }
        if navigationAction.targetFrame?.isMainFrame == false { return .allow } // iframes load what they load
        if canOpenLinks, navigationAction.navigationType == .linkActivated, ["http", "https", "mailto"].contains(url.scheme ?? "") {
            _ = await UIApplication.shared.open(url)
        }
        return .cancel
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationResponse: WKNavigationResponse) async -> WKNavigationResponsePolicy {
        if navigationResponse.isForMainFrame, let h = navigationResponse.response as? HTTPURLResponse {
            // A gateway error (a proxy before a restarting xbind, an
            // unreachable backend): loaded again when the workspace is
            // reachable again (D211, D213).
            failedLoad = [502, 503, 504].contains(h.statusCode)
        }
        if let h = navigationResponse.response as? HTTPURLResponse,
           (h.value(forHTTPHeaderField: "Content-Disposition") ?? "").lowercased().hasPrefix("attachment") {
            return .download
        }
        return navigationResponse.canShowMIMEType ? .allow : .download
    }

    func webView(_ webView: WKWebView, navigationResponse: WKNavigationResponse, didBecome download: WKDownload) {
        download.delegate = self
    }

    func webView(_ webView: WKWebView, navigationAction: WKNavigationAction, didBecome download: WKDownload) {
        download.delegate = self
    }

    /// `window.open` / `target=_blank`: the browser, only with cap:open-links.
    /// One of xbind's pages opens the workspace's own (its "how partitions
    /// work" docs link) in place, in this view — not in Safari.
    func webView(_ webView: WKWebView, createWebViewWith configuration: WKWebViewConfiguration,
                 for navigationAction: WKNavigationAction, windowFeatures: WKWindowFeatures) -> WKWebView? {
        if page != nil, let url = navigationAction.request.url, let to = ownURL(url) {
            webView.load(URLRequest(url: to))
            return nil
        }
        if canOpenLinks, let url = navigationAction.request.url, ["http", "https"].contains(url.scheme ?? "") {
            UIApplication.shared.open(url)
        }
        return nil
    }

    func webView(_ webView: WKWebView, runJavaScriptAlertPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo) async {
        await withCheckedContinuation { (c: CheckedContinuation<Void, Never>) in
            jsDialog = JSDialog(kind: .alert, message: message) { _, _ in c.resume() }
        }
    }

    func webView(_ webView: WKWebView, runJavaScriptConfirmPanelWithMessage message: String,
                 initiatedByFrame frame: WKFrameInfo) async -> Bool {
        await withCheckedContinuation { (c: CheckedContinuation<Bool, Never>) in
            jsDialog = JSDialog(kind: .confirm, message: message) { ok, _ in c.resume(returning: ok) }
        }
    }

    func webView(_ webView: WKWebView, runJavaScriptTextInputPanelWithPrompt prompt: String, defaultText: String?,
                 initiatedByFrame frame: WKFrameInfo) async -> String? {
        await withCheckedContinuation { (c: CheckedContinuation<String?, Never>) in
            jsDialog = JSDialog(kind: .prompt(defaultText: defaultText ?? ""), message: prompt) { ok, text in
                c.resume(returning: ok ? (text ?? "") : nil)
            }
        }
    }
}

extension WebTileController: WKDownloadDelegate {
    func download(_ download: WKDownload, decideDestinationUsing response: URLResponse, suggestedFilename: String) async -> URL? {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try? FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        let name = suggestedFilename.isEmpty ? "download" : (suggestedFilename as NSString).lastPathComponent
        let url = dir.appendingPathComponent(name)
        downloads[ObjectIdentifier(download)] = url
        return url
    }

    func downloadDidFinish(_ download: WKDownload) {
        // The file is handed to the share sheet (Files, AirDrop, …).
        if let url = downloads.removeValue(forKey: ObjectIdentifier(download)) { shareItems = [url] }
    }

    func download(_ download: WKDownload, didFailWithError error: any Error, resumeData: Data?) {
        loadError = "Download failed: \(error.localizedDescription)"
    }
}

extension WebTileController: WKScriptMessageHandler {
    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage) {
        // Only the page itself speaks for the tile (as only a tile's own
        // iframe does in the browser), never a frame inside it.
        guard message.frameInfo.isMainFrame, let s = message.body as? String,
              let req = TileBridge.parse(.string(s)) else { return }
        handle(req)
    }
}

/// WKUserContentController retains its handlers: this breaks the cycle.
@MainActor
final class WeakScriptHandler: NSObject, WKScriptMessageHandler {
    private weak var target: (any WKScriptMessageHandler)?
    init(_ target: any WKScriptMessageHandler) { self.target = target }
    func userContentController(_ ucc: WKUserContentController, didReceive message: WKScriptMessage) {
        target?.userContentController(ucc, didReceive: message)
    }
}
