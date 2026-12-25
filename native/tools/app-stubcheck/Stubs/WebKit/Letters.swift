import UIKit

// An island as tall as its page (App/Tiles/LetterCanvas.swift, D419): the
// app's own scripts in a world of their own, and what they report.
public enum WKUserScriptInjectionTime: Int, Sendable { case atDocumentStart, atDocumentEnd }
@MainActor public final class WKUserScript {
    public init(source: String, injectionTime: WKUserScriptInjectionTime, forMainFrameOnly: Bool, in contentWorld: WKContentWorld) {}
}
@MainActor public final class WKScriptMessage {
    public var body: Any { 0 }
    public var frameInfo: WKFrameInfo { fatalError() }
}
@MainActor public protocol WKScriptMessageHandler: NSObjectProtocol {
    func userContentController(_ userContentController: WKUserContentController, didReceive message: WKScriptMessage)
}
@MainActor public final class WKUserContentController {
    public init() {}
    public func addUserScript(_ userScript: WKUserScript) {}
    public func add(_ scriptMessageHandler: any WKScriptMessageHandler, contentWorld world: WKContentWorld, name: String) {}
    public func removeScriptMessageHandler(forName name: String, contentWorld: WKContentWorld) {}
}
extension WKContentWorld { public static func world(name: String) -> WKContentWorld { .page } }
extension WKWebView {
    public func evaluateJavaScript(_ javaScript: String, in frame: WKFrameInfo?, in contentWorld: WKContentWorld,
                                   completionHandler: (@MainActor @Sendable (Result<Any, any Error>) -> Void)? = nil) {}
}
public final class NSKeyValueObservation {}
extension UIView { public var subviews: [UIView] { [] } }
extension UIScrollView {
    public func observe<V>(_ keyPath: KeyPath<UIScrollView, V>, changeHandler: @escaping @Sendable (UIScrollView, Int) -> Void) -> NSKeyValueObservation { NSKeyValueObservation() }
    public var bounces: Bool { get { true } set {} }
    public var pinchGestureRecognizer: UIGestureRecognizer? { nil }
}
// Security's
public final class SecTrust {}
extension URLProtectionSpace { public var serverTrust: SecTrust? { nil } }
extension URLCredential { public convenience init(trust: SecTrust) { self.init(user: "", password: "", persistence: .none) } }
public let NSURLAuthenticationMethodServerTrust = "NSURLAuthenticationMethodServerTrust"
extension WKNavigationDelegate { // (optional in the SDK)
    public func webView(_ webView: WKWebView, respondTo challenge: URLAuthenticationChallenge) async -> (URLSession.AuthChallengeDisposition, URLCredential?) { (.performDefaultHandling, nil) }
    public func webViewWebContentProcessDidTerminate(_ webView: WKWebView) {}
}
