@_exported import UIKit
@MainActor public final class WKWebsiteDataStore {
    public init(forIdentifier: UUID) {}
    public static func nonPersistent() -> WKWebsiteDataStore { WKWebsiteDataStore(forIdentifier: UUID()) }
    public static func remove(forIdentifier: UUID) async throws {}
    public let httpCookieStore = WKHTTPCookieStore()
}
@MainActor public final class WKHTTPCookieStore {
    public enum CookiePolicy: Int, Sendable { case allow, disallow }
    public func setCookiePolicy(_ policy: CookiePolicy) async {}
}
@MainActor public final class WKWebpagePreferences { public var allowsContentJavaScript = true }
@MainActor public final class WKPreferences { public var javaScriptCanOpenWindowsAutomatically = false }
public struct WKAudiovisualMediaTypes: OptionSet, Sendable { public let rawValue: Int; public init(rawValue: Int) { self.rawValue = rawValue }; public static let all = WKAudiovisualMediaTypes(rawValue: 7) }
@MainActor public final class WKWebViewConfiguration {
    public init() {}
    public var websiteDataStore = WKWebsiteDataStore.nonPersistent()
    public var defaultWebpagePreferences = WKWebpagePreferences()
    public var preferences = WKPreferences()
    public var allowsInlineMediaPlayback = false
    public var mediaTypesRequiringUserActionForPlayback: WKAudiovisualMediaTypes = []
    public var suppressesIncrementalRendering = false
    public var userContentController = WKUserContentController()
}
@MainActor public final class WKFrameInfo { public var isMainFrame: Bool { true } }
public enum WKNavigationType: Int, Sendable { case linkActivated, formSubmitted, backForward, reload, formResubmitted, other = -1 }
@MainActor public final class WKNavigationAction {
    public var request: URLRequest { URLRequest(url: URL(string: "about:blank")!) }
    public var targetFrame: WKFrameInfo? { nil }
    public var navigationType: WKNavigationType { .other }
}
public enum WKNavigationActionPolicy: Sendable { case cancel, allow, download }
@MainActor public protocol WKNavigationDelegate: AnyObject {
    func webView(_ webView: WKWebView, decidePolicyFor navigationAction: WKNavigationAction) async -> WKNavigationActionPolicy
    func webView(_ webView: WKWebView, respondTo challenge: URLAuthenticationChallenge) async -> (URLSession.AuthChallengeDisposition, URLCredential?)
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView)
}
@MainActor open class WKWebView: UIView {
    public init(frame: CGRect, configuration: WKWebViewConfiguration) { super.init(frame: frame) }
    public required init?(coder: NSCoder) { super.init(coder: coder) }
    public var configuration: WKWebViewConfiguration { WKWebViewConfiguration() }
    public weak var navigationDelegate: (any WKNavigationDelegate)?
    public var scrollView: UIScrollView { UIScrollView() }
    public var allowsLinkPreview = true
    public var allowsBackForwardNavigationGestures = false
    public var url: URL? { nil }
    @discardableResult public func loadHTMLString(_ s: String, baseURL: URL?) -> Int { 0 }
    public func stopLoading() {}
}
// Shell/BrandImage.swift: an SVG drawn once by an offscreen web view.
@MainActor public final class WKNavigation {}
@MainActor public final class WKSnapshotConfiguration {
    public init() {}
    public var rect: CGRect = .zero
    public var afterScreenUpdates = true
}
@MainActor public final class WKContentWorld {
    public static var page: WKContentWorld { WKContentWorld() }
    public static var defaultClient: WKContentWorld { WKContentWorld() }
}
extension WKWebView {
    public func takeSnapshot(with configuration: WKSnapshotConfiguration?,
                             completionHandler: @escaping @MainActor @Sendable (UIImage?, (any Error)?) -> Void) {}
    public func callAsyncJavaScript(_ functionBody: String, arguments: [String: Any] = [:], in frame: WKFrameInfo? = nil,
                                    contentWorld: WKContentWorld) async throws -> Any? { nil }
}
// Tiles/TileFileLooks.swift: a file from disk, nothing from the web (D419).
@MainActor public final class WKContentRuleList {}
@MainActor public final class WKContentRuleListStore {
    public static func `default`() -> WKContentRuleListStore! { WKContentRuleListStore() }
    public func compileContentRuleList(forIdentifier identifier: String!, encodedContentRuleList: String!) async throws -> WKContentRuleList? { nil }
}
extension WKUserContentController { public func add(_ contentRuleList: WKContentRuleList) {} }
extension WKWebView {
    @discardableResult public func loadFileURL(_ url: URL, allowingReadAccessTo readAccessURL: URL) -> WKNavigation? { nil }
}
