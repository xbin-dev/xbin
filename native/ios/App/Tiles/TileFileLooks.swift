import AVFoundation
import AVKit
import Foundation
import QuickLook
import UIKit
import UniformTypeIdentifiers
import WebKit
import XbinCore

/// What draws a file that is here, in a page of the file viewer
/// (``FileLook``, TileFilePreview.swift).
@MainActor
enum FileLooks {
    /// - links: a link in a document may leave the app (cap:open-links).
    /// - done: true: it is there to see (a web view's process may take
    ///   seconds to start); false: it can't be drawn after all.
    static func controller(_ file: URL, links: Bool, done: @escaping @MainActor (Bool) -> Void) -> UIViewController? {
        let look: UIViewController
        switch FileLook.of(file.lastPathComponent) {
        case .page: return WebLook(file, picture: false, links: links, done: done)
        case .picture: return WebLook(file, picture: true, links: links, done: done)
        case .media: look = MediaLook(file)
        case .system:
            guard shows(file) else { return nil }
            look = SystemLook(file, links: links)
        }
        Task { done(true) }
        return look
    }

    /// Quick Look has more than a name for it (which it "previews" of any
    /// file). Not a contact: its page stayed blank.
    private static func shows(_ file: URL) -> Bool {
        guard let type = UTType(filenameExtension: file.pathExtension), QLPreviewController.canPreview(file as NSURL) else { return false }
        let known: [UTType] = [.image, .audiovisualContent, .spreadsheet, .presentation, .compositeContent, .threeDContent]
        return known.contains { type.conforms(to: $0) }
    }
}

/// Paper, words, slides or a picture in a web view: no scripts, nothing from
/// the web, a store nothing outlives.
private final class WebLook: UIViewController, WKNavigationDelegate {
    private let file: URL
    private let picture: Bool
    private let links: Bool
    private let done: @MainActor (Bool) -> Void
    private var first = true

    init(_ file: URL, picture: Bool, links: Bool, done: @escaping @MainActor (Bool) -> Void) {
        (self.file, self.picture, self.links, self.done) = (file, picture, links, done)
        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        Task { [weak self] in
            // (made once: the store keeps it)
            let rule = try? await WKContentRuleListStore.default().compileContentRuleList(forIdentifier: "xbin-no-web", encodedContentRuleList: FileLook.noWeb)
            guard let rule else { self?.done(false); return }
            self?.show(rule)
        }
    }

    private func show(_ rule: WKContentRuleList) {
        let c = WKWebViewConfiguration()
        c.websiteDataStore = .nonPersistent()
        c.defaultWebpagePreferences.allowsContentJavaScript = false
        c.userContentController.add(rule)
        let v = WKWebView(frame: view.bounds, configuration: c)
        v.navigationDelegate = self
        v.allowsLinkPreview = false
        v.allowsBackForwardNavigationGestures = false
        v.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(v)
        var page = file
        if picture {
            page = file.deletingLastPathComponent().appendingPathComponent("picture.html")
            guard (try? Data(FileLook.pictureHTML(file.lastPathComponent).utf8).write(to: page)) != nil else { return done(false) }
        }
        v.loadFileURL(page, allowingReadAccessTo: picture ? file.deletingLastPathComponent() : file)
    }

    func webView(_ webView: WKWebView, decidePolicyFor action: WKNavigationAction) async -> WKNavigationActionPolicy {
        guard let url = action.request.url else { return .cancel }
        let link = action.navigationType == .linkActivated
        if FileLook.admits(url.absoluteString, first: first, link: link) {
            first = false
            return .allow
        }
        if link, links { TileCalls.openExternally(url) } // (by the rule of every link out: no other scheme, no forwarding code)
        return .cancel
    }

    func webView(_ webView: WKWebView, didFailProvisionalNavigation navigation: WKNavigation!, withError error: any Error) { done(false) }
    func webView(_ webView: WKWebView, didFail navigation: WKNavigation!, withError error: any Error) { done(false) }
    func webViewWebContentProcessDidTerminate(_ webView: WKWebView) { done(false) }
    func webView(_ webView: WKWebView, didFinish navigation: WKNavigation!) { done(true) }
}

/// Sound and film in the system's player: it begins once its page is in
/// front, as what a person opened, and is still once the page is turned.
private final class MediaLook: UIViewController {
    private let player: AVPlayer
    private var begun = false

    init(_ file: URL) {
        player = AVPlayer(url: file)
        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        // (heard with the ring switch off too, as what a person starts by hand)
        try? AVAudioSession.sharedInstance().setCategory(.playback, mode: .moviePlayback)
        let c = AVPlayerViewController()
        c.player = player
        c.allowsPictureInPicturePlayback = false
        addChild(c)
        c.view.frame = view.bounds
        c.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(c.view)
        c.didMove(toParent: self)
    }

    override func viewDidAppear(_ animated: Bool) {
        super.viewDidAppear(animated)
        if !begun { player.play() }
        begun = true
    }

    override func viewDidDisappear(_ animated: Bool) {
        super.viewDidDisappear(animated)
        if presentedViewController == nil { player.pause() } // (not for its full screen)
    }
}

/// Quick Look, with one file.
private final class SystemLook: UIViewController, QLPreviewControllerDataSource, @preconcurrency QLPreviewControllerDelegate {
    private let file: URL
    private let links: Bool

    init(_ file: URL, links: Bool) {
        (self.file, self.links) = (file, links)
        super.init(nibName: nil, bundle: nil)
    }

    @available(*, unavailable) required init?(coder: NSCoder) { nil }

    override func viewDidLoad() {
        super.viewDidLoad()
        let q = QLPreviewController()
        q.dataSource = self
        q.delegate = self
        addChild(q)
        q.view.frame = view.bounds
        q.view.autoresizingMask = [.flexibleWidth, .flexibleHeight]
        view.addSubview(q.view)
        q.didMove(toParent: self)
    }

    func numberOfPreviewItems(in controller: QLPreviewController) -> Int { 1 }
    func previewController(_ controller: QLPreviewController, previewItemAt index: Int) -> any QLPreviewItem { file as NSURL }
    func previewControllerDidDismiss(_ controller: QLPreviewController) {}
    func previewController(_ controller: QLPreviewController, shouldOpen url: URL, for item: any QLPreviewItem) -> Bool {
        if links { TileCalls.openExternally(url) }
        return false // (opened here, by that rule, or not at all)
    }
}
