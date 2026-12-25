import SwiftUI
import UIKit
import WebKit
import XbinCore
import XbinRenderer
import XbinRendererModel

// A `canvas` with a letter in it (rev 3, D419): an island as tall as its page
// among a screen's rows (`fit`), pictures from the web (`images`), the tile's
// own items over selected words (`selectionMenu`). What the page needs is
// measured by CanvasFit's script in a content world of the app's; the page's
// own scripts stay off, and what a static page may load is its CSP's
// (CanvasDocument) and this view's: a store of its own that is never written
// down, no cookies, no navigation. The hosted tests compile this file
// (native/ios/SnapshotTests/LetterTests.swift): it uses the packages only.

/// An island's web view: the tile's items in the menu over selected words.
final class IslandWebView: WKWebView {
    private var items: [SelectionItem] = []
    private var choose: (@MainActor (String, String) -> Void)?

    static var world: WKContentWorld { WKContentWorld.world(name: CanvasFit.contentWorld) }

    func offer(_ items: [SelectionItem], _ choose: (@MainActor (String, String) -> Void)?) {
        self.items = items
        self.choose = choose
    }

    override func buildMenu(with builder: any UIMenuBuilder) {
        super.buildMenu(with: builder)
        guard builder.system == .context, choose != nil, !items.isEmpty else { return }
        let own = items.map { item in
            UIAction(title: item.label, image: XbinIcons.symbol(item.icon).flatMap { UIImage(systemName: $0) }) { [weak self] _ in self?.report(item.id) }
        }
        builder.insertSibling(UIMenu(options: .displayInline, children: own), beforeMenu: .standardEdit)
    }

    /// The selected words, read by the app (the page's own scripts are off).
    func report(_ id: String) {
        evaluateJavaScript("String(getSelection())", in: nil, in: Self.world) { [weak self] r in
            guard case .success(let v) = r, let s = v as? String, !s.isEmpty else { return }
            self?.choose?(id, SelectionMenu.clip(s))
        }
    }
}

/// A static page's document and its rules. Admits only the document it loads
/// itself; every other navigation — a link, a meta refresh, a form, an iframe
/// — is refused, a tapped link handed to the tile when it listens
/// (``CanvasDocument/Navigation``).
@MainActor
final class StaticPage: NSObject, WKNavigationDelegate {
    private(set) var shown: String?
    private(set) var zoom: Double = 1
    private(set) var pictures = false
    private var admitting = 0
    private var cookiesOff = false
    private var waiting = false
    var onLink: (@MainActor @Sendable (String) -> Void)?
    /// Where the reader was (a fraction of the page's height) before a
    /// zoom reloaded it.
    var restore: Double?
    var onLoaded: (@MainActor () -> Void)?
    /// The page's process ended (a picture too large, the system short of memory).
    var onEnded: (@MainActor () -> Void)?
    /// A server's key to take for good: the hosted tests' own (nil in the app: the system decides).
    var trust: (@MainActor (SecTrust) -> Bool)?

    /// A web view for static pages: no scripts, a store nothing outlives.
    /// `incremental`: drawn while its pictures are still on their way.
    static func webView(incremental: Bool) -> IslandWebView {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .nonPersistent()
        c.defaultWebpagePreferences.allowsContentJavaScript = false
        c.preferences.javaScriptCanOpenWindowsAutomatically = false
        c.allowsInlineMediaPlayback = false
        c.mediaTypesRequiringUserActionForPlayback = .all
        c.suppressesIncrementalRendering = !incremental
        c.userContentController.addUserScript(WKUserScript(source: CanvasDocument.quietScript, injectionTime: .atDocumentEnd,
                                                           forMainFrameOnly: true, in: IslandWebView.world))
        let wv = IslandWebView(frame: .zero, configuration: c)
        wv.isOpaque = false
        wv.backgroundColor = .clear
        wv.scrollView.backgroundColor = .clear
        wv.allowsLinkPreview = false
        wv.allowsBackForwardNavigationGestures = false
        return wv
    }

    /// Another web view, with a store of its own.
    func begin() {
        shown = nil
        admitting = 0
        cookiesOff = false
        waiting = false
    }

    func load(_ html: String, zoom: Double, pictures: Bool, in wv: WKWebView) {
        shown = html
        self.zoom = zoom
        self.pictures = pictures
        guard pictures, !cookiesOff else { return go(wv) }
        // No picture is asked for before cookies are off for good.
        guard !waiting else { return }
        waiting = true
        Task { [weak self, weak wv] in
            guard let store = wv?.configuration.websiteDataStore.httpCookieStore else { return }
            await store.setCookiePolicy(.disallow)
            guard let self, let wv else { return }
            self.cookiesOff = true
            self.waiting = false
            self.go(wv)
        }
    }

    private func go(_ wv: WKWebView) {
        admitting += 1
        wv.loadHTMLString(CanvasDocument.wrap(shown ?? "", zoom: zoom, pictures: pictures), baseURL: CanvasDocument.baseURL)
    }

    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) {
        onLoaded?()
        guard let f = restore else { return }
        restore = nil
        let sv = webView.scrollView
        let top = -sv.adjustedContentInset.top
        let maxY = max(top, sv.contentSize.height - sv.bounds.height + sv.adjustedContentInset.bottom)
        sv.setContentOffset(CGPoint(x: sv.contentOffset.x, y: min(maxY, max(top, CGFloat(f) * sv.contentSize.height + top))), animated: false)
    }

    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy {
        let url = navigationAction.request.url?.absoluteString ?? ""
        let decision = CanvasDocument.Navigation.decide(
            url: url, admitting: admitting > 0, mainFrame: navigationAction.targetFrame?.isMainFrame == true,
            linkActivated: navigationAction.navigationType == .linkActivated, listens: onLink != nil)
        switch decision {
        case .allow:
            admitting -= 1
            return .allow
        case .link(let href):
            onLink?(href)
            return .cancel
        case .cancel:
            return .cancel
        }
    }

    /// A picture's server asks who one is: no one (the system judges its key).
    func webView(_ webView: WKWebView, respondTo challenge: URLAuthenticationChallenge) async -> (URLSession.AuthChallengeDisposition, URLCredential?) {
        guard challenge.protectionSpace.authenticationMethod == NSURLAuthenticationMethodServerTrust else { return (.rejectProtectionSpace, nil) }
        if let trust, let key = challenge.protectionSpace.serverTrust, trust(key) { return (.useCredential, URLCredential(trust: key)) }
        return (.performDefaultHandling, nil)
    }

    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { onEnded?() }
}

/// How tall an island's page is (``CanvasFit``): its script's reports, and
/// asking again where the page may not notice by itself.
@MainActor
@Observable
final class PageFit: NSObject {
    /// Nil until the page was measured.
    private(set) var size: CanvasFit.Size?
    @ObservationIgnored var onSize: (@MainActor (CanvasFit.Size) -> Void)?
    @ObservationIgnored private weak var webView: WKWebView?
    @ObservationIgnored private var watching: NSKeyValueObservation?
    @ObservationIgnored private var asked = false
    @ObservationIgnored private let html: Bool

    /// - Parameters:
    ///   - unit: what 100vh stands for, in points: the canvas's `height`.
    ///   - html: a static page of the app's; false: a page of the tile's.
    init(_ webView: WKWebView, unit: Double, html: Bool) {
        self.webView = webView
        self.html = html
        super.init()
        let c = webView.configuration.userContentController
        c.addUserScript(WKUserScript(source: CanvasFit.script(unit: unit, html: html), injectionTime: .atDocumentEnd, forMainFrameOnly: true, in: IslandWebView.world))
        c.add(PageFitReports(self), contentWorld: IslandWebView.world, name: CanvasFit.handlerName)
        let sv = webView.scrollView
        sv.contentInsetAdjustmentBehavior = .never
        sv.bounces = false
        sv.showsVerticalScrollIndicator = false
        scrolls(false)
        watching = sv.observe(\.contentSize) { [weak self] _, _ in
            MainActor.assumeIsolated { self?.again() }
        }
    }

    /// Measures again, once for however many asked in this turn.
    func again() {
        guard !asked else { return }
        asked = true
        Task { @MainActor [weak self] in
            self?.asked = false
            self?.webView?.evaluateJavaScript(CanvasFit.again, in: nil, in: IslandWebView.world) { _ in }
        }
    }

    fileprivate func report(_ body: Any) {
        guard let m = body as? [String: Any],
              let s = CanvasFit.Size(height: (m["height"] as? NSNumber)?.doubleValue, width: html ? nil : (m["width"] as? NSNumber)?.doubleValue,
                                     scroll: (m["scroll"] as? NSNumber)?.boolValue ?? false, island: webView.map { Double($0.bounds.width) }) else { return }
        if size != s { size = s }
        scrolls(s.scrolls)
        onSize?(s)
    }

    /// The screen scrolls, not the island, unless some of its page is outside of it.
    private func scrolls(_ on: Bool) {
        guard let sv = webView?.scrollView else { return }
        sv.isScrollEnabled = on
        sv.pinchGestureRecognizer?.isEnabled = false
        if !on, sv.contentOffset != .zero { sv.contentOffset = .zero }
    }
}

/// WKUserContentController retains its handlers: this breaks the cycle.
@MainActor
private final class PageFitReports: NSObject, WKScriptMessageHandler {
    private weak var fit: PageFit?
    init(_ fit: PageFit) { self.fit = fit }
    func userContentController(_ c: WKUserContentController, didReceive message: WKScriptMessage) {
        if message.frameInfo.isMainFrame { fit?.report(message.body) }
    }
}

/// An `html` island with `fit`: its page and its height, kept while its node
/// is in the tree (TileHatches) — a list that recycles the row it is in shows
/// the same page again, at its height and with its selection. A long thread
/// has many letters, and each web view is a process: only ``most`` of them
/// stay awake, the ones off the screen longest go first. A letter put to
/// sleep keeps its height, and loads again when it is shown.
@MainActor
@Observable
final class LetterPage {
    /// Nil until the page was measured.
    private(set) var size: CanvasFit.Size?
    @ObservationIgnored let box = LetterBox()
    @ObservationIgnored let page = StaticPage()
    @ObservationIgnored private(set) var webView: IslandWebView?
    @ObservationIgnored var onSize: (@MainActor (CanvasFit.Size) -> Void)?
    @ObservationIgnored private var fit: PageFit?
    @ObservationIgnored private let unit: Double

    private struct Letter: Hashable {
        var html: String
        var zoom: Double
        var pictures: Bool
    }
    @ObservationIgnored private var letter: Letter?
    @ObservationIgnored private var items: [SelectionItem] = []
    @ObservationIgnored private var choose: (@MainActor (String, String) -> Void)?
    @ObservationIgnored private var width: CGFloat = 0
    @ObservationIgnored private var closed = false
    /// How often its process ended on the screen; the third time it stays blank.
    @ObservationIgnored private var ended = 0
    /// When it left the screen.
    @ObservationIgnored private var left = ContinuousClock.now

    /// What was measured lately, so that a letter opened again has its
    /// height at once: by its words, width and text size.
    private static var known: [Int: CanvasFit.Size] = [:]
    private static var order: [Int] = []
    /// How many letters have a web view at once, besides the ones on the screen.
    static let most = 8
    private struct Awake { weak var letter: LetterPage? }
    private static var awake: [Awake] = []

    /// - Parameter unit: what 100vh stands for, in points: the canvas's `height`.
    init(unit: Double) {
        self.unit = unit
        box.onWidth = { [weak self] in self?.laidOut($0) }
        box.onWindow = { [weak self] in self?.shown($0) }
        page.onLoaded = { [weak self] in self?.fit?.again() }
        page.onEnded = { [weak self] in self?.stopped() }
    }

    func update(_ r: XbinCanvasRequest) {
        page.onLink = r.onLink
        (items, choose) = (r.selection, r.onSelection)
        webView?.offer(items, choose)
        let next = Letter(html: r.html ?? "", zoom: r.zoom, pictures: r.pictures)
        guard next != letter else { return }
        let another = letter?.html != next.html
        letter = next
        ended = 0
        guard width > 0 else { return }
        if another { size = Self.known[key] }
        if webView == nil { wake() } else { load() }
    }

    func close() {
        closed = true
        sleep()
    }

    /// It is loaded once its width is known: laid out once, at that.
    private func laidOut(_ w: CGFloat) {
        guard w > 0, w != width else { return }
        let first = width == 0
        width = w
        if first, letter != nil {
            size = Self.known[key]
            wake()
        } else {
            fit?.again()
        }
    }

    private func shown(_ on: Bool) {
        if on, width > 0, letter != nil { wake() }
        if !on { left = .now }
    }

    private func wake() {
        guard webView == nil, !closed else { return }
        let wv = StaticPage.webView(incremental: true)
        let f = PageFit(wv, unit: unit, html: true)
        f.onSize = { [weak self] in self?.measured($0) }
        page.begin()
        wv.navigationDelegate = page
        wv.offer(items, choose)
        box.hold(wv)
        (webView, fit) = (wv, f)
        load()
        Self.awake = Self.awake.filter { $0.letter != nil && $0.letter !== self } + [Awake(letter: self)]
        let idle = Self.awake.compactMap(\.letter).filter { $0 !== self && $0.box.window == nil }.sorted { $0.left < $1.left }
        idle.prefix(max(0, idle.count - Self.most)).forEach { $0.sleep() }
    }

    /// Its web view goes, its height stays.
    func sleep() {
        guard let wv = webView else { return }
        wv.stopLoading()
        wv.navigationDelegate = nil
        wv.configuration.userContentController.removeScriptMessageHandler(forName: CanvasFit.handlerName, contentWorld: IslandWebView.world)
        wv.removeFromSuperview()
        (webView, fit) = (nil, nil)
        Self.awake.removeAll { $0.letter == nil || $0.letter === self }
    }

    private func stopped() {
        sleep()
        guard box.window != nil else { return }
        ended += 1
        if ended <= 2 { wake() }
    }

    private func load() {
        guard let letter, let webView else { return }
        page.load(letter.html, zoom: letter.zoom, pictures: letter.pictures, in: webView)
    }

    private var key: Int {
        var h = Hasher()
        h.combine(letter)
        h.combine(Double(width))
        h.combine(box.traitCollection.preferredContentSizeCategory)
        return h.finalize()
    }

    private func measured(_ s: CanvasFit.Size) {
        if size != s { size = s }
        let k = key
        if Self.known.updateValue(s, forKey: k) == nil { Self.order.append(k) }
        if Self.order.count > 200 { Self.known[Self.order.removeFirst()] = nil }
        onSize?(s)
    }
}

/// Where a letter's web view is held: the same view for the letter's life,
/// whichever row shows it.
final class LetterBox: UIView {
    var onWidth: (@MainActor (CGFloat) -> Void)?
    var onWindow: (@MainActor (Bool) -> Void)?

    func hold(_ v: UIView) {
        v.frame = bounds
        addSubview(v)
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        for v in subviews where v.frame != bounds { v.frame = bounds }
        onWidth?(bounds.width)
    }

    override func didMoveToWindow() {
        super.didMoveToWindow()
        onWindow?(window != nil)
    }
}

/// The letter among the rows: nothing of it is drawn before its height is known.
struct LetterIsland: View {
    let letter: LetterPage
    let request: XbinCanvasRequest

    var body: some View {
        let size = letter.size
        LetterHost(box: letter.box)
            .frame(maxWidth: .infinity)
            .frame(height: CGFloat(size?.height ?? request.height))
            .opacity(size == nil ? 0 : 1)
            .clipShape(RoundedRectangle(cornerRadius: XbinShapes.radius))
            .onChange(of: request, initial: true) { _, r in letter.update(r) }
    }
}

private struct LetterHost: UIViewRepresentable {
    let box: LetterBox
    func makeUIView(context: Context) -> LetterBox { box }
    func updateUIView(_ uiView: LetterBox, context: Context) {}
}
