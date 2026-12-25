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

/// An island's web view: the tile's items in the menu over selected words,
/// and its width as it changes.
final class IslandWebView: WKWebView {
    private var items: [SelectionItem] = []
    private var choose: (@MainActor (String, String) -> Void)?
    /// It is laid out at another width.
    var onWidth: (@MainActor (CGFloat) -> Void)?
    private var width: CGFloat = 0

    static var world: WKContentWorld { WKContentWorld.world(name: CanvasFit.contentWorld) }

    func offer(_ items: [SelectionItem], _ choose: (@MainActor (String, String) -> Void)?) {
        self.items = items
        self.choose = choose
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        guard bounds.width != width else { return }
        width = bounds.width
        onWidth?(width)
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
    private var ended = 0
    var onLink: (@MainActor @Sendable (String) -> Void)?
    /// Where the reader was (a fraction of the page's height) before a
    /// zoom reloaded it.
    var restore: Double?
    var onLoaded: (@MainActor () -> Void)?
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

    /// The page's process ended (a picture too large, say): once more, twice at most.
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {
        ended += 1
        if ended <= 2 { go(webView) }
    }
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

    /// Another page: its size, if it was measured before.
    func begin(_ known: CanvasFit.Size?) {
        size = known
        scrolls(known?.scrolls ?? false)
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

/// An `html` island with `fit`: its web view and its page, kept while its
/// node is in the tree (TileHatches) — a list that recycles the row it is in
/// shows the same page again, at its height and with its selection.
@MainActor
final class LetterPage {
    let webView: IslandWebView
    let page = StaticPage()
    let fit: PageFit

    private struct Letter: Hashable {
        var html: String
        var zoom: Double
        var pictures: Bool
    }
    private var letter: Letter?
    private var width: CGFloat = 0
    /// What was measured lately, so that a letter opened again has its
    /// height at once: by its words, width and text size.
    private static var known: [Int: CanvasFit.Size] = [:]
    private static var order: [Int] = []

    init(unit: Double) {
        webView = StaticPage.webView(incremental: true)
        fit = PageFit(webView, unit: unit, html: true)
        webView.navigationDelegate = page
        webView.onWidth = { [weak self] in self?.laidOut($0) }
        fit.onSize = { [weak self] in self?.remember($0) }
        page.onLoaded = { [weak self] in self?.fit.again() }
    }

    func update(_ r: XbinCanvasRequest) {
        page.onLink = r.onLink
        webView.offer(r.selection, r.onSelection)
        let next = Letter(html: r.html ?? "", zoom: r.zoom, pictures: r.pictures)
        guard next != letter else { return }
        let another = letter?.html != next.html
        letter = next
        if width > 0 { load(another) }
    }

    func close() {
        webView.stopLoading()
        webView.navigationDelegate = nil
        webView.configuration.userContentController.removeScriptMessageHandler(forName: CanvasFit.handlerName, contentWorld: IslandWebView.world)
    }

    /// It is loaded once its width is known: laid out once, at that.
    private func laidOut(_ w: CGFloat) {
        guard w > 0 else { return }
        let first = width == 0
        width = w
        if first, letter != nil { load(true) } else { fit.again() }
    }

    private func load(_ another: Bool) {
        guard let letter else { return }
        if another { fit.begin(Self.known[key]) }
        page.load(letter.html, zoom: letter.zoom, pictures: letter.pictures, in: webView)
    }

    private var key: Int {
        var h = Hasher()
        h.combine(letter)
        h.combine(Double(width))
        h.combine(webView.traitCollection.preferredContentSizeCategory)
        return h.finalize()
    }

    private func remember(_ s: CanvasFit.Size) {
        let k = key
        if Self.known.updateValue(s, forKey: k) == nil { Self.order.append(k) }
        if Self.order.count > 200 { Self.known[Self.order.removeFirst()] = nil }
    }
}

/// The letter among the rows: nothing of it is drawn before its height is known.
struct LetterIsland: View {
    let letter: LetterPage
    let request: XbinCanvasRequest

    var body: some View {
        let size = letter.fit.size
        LetterHost(webView: letter.webView)
            .frame(maxWidth: .infinity)
            .frame(height: CGFloat(size?.height ?? request.height))
            .opacity(size == nil ? 0 : 1)
            .clipShape(RoundedRectangle(cornerRadius: XbinShapes.radius))
            .onChange(of: request, initial: true) { _, r in letter.update(r) }
    }
}

private struct LetterHost: UIViewRepresentable {
    let webView: IslandWebView
    func makeUIView(context: Context) -> IslandWebView { webView }
    func updateUIView(_ uiView: IslandWebView, context: Context) {}
}
