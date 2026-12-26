// A letter in a `canvas` (rev 3, D419) in WebKit, by the app's own code
// (App/Tiles/LetterCanvas.swift): the island as tall as its page and never
// running away from it, and what a letter that tries everything reaches.
// The same letters and the same rules as hack/xb-canvas-letter.test.mjs plays
// in Chromium; the web is two servers in this process, with the key of
// native/tools/testdata/localhost.p12. Only the hosted run has it
// (project.yml's XbinSnapshotTests): a web view needs an app.
#if canImport(UIKit) && canImport(Network) && canImport(WebKit)
import Foundation
import Network
import Security
import SwiftUI
import Testing
import UIKit
import WebKit
import XbinCore
import XbinRenderer
import XbinRendererModel

@MainActor
@Suite(.serialized) struct LetterTests {
    static let data = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        .appendingPathComponent("tools/testdata")

    // MARK: fit

    static func box(_ h: Int, _ style: String = "") -> String { "<div style=\"height:\(h)px;\(style)\"></div>" }

    @Test func asTallAsItsPage() async throws {
        let s = Shown(LetterPage(unit: 240))
        s.show(Self.box(300))
        try await s.settles(at: 300, "as tall as its page")
        s.show("<table width=600 cellspacing=0 cellpadding=0><tr><td>\(Self.box(300))</td></tr></table>")
        try await s.settles(at: 195, "a table of 600 on 390, scaled down whole")
        #expect(!s.web.scrollView.isScrollEnabled)
        // a width of all there is and a padding is always wider, whatever it is given
        s.show(Self.box(100, "width:100%;padding:0 20px"))
        try await s.settles(at: 91, "scaled once")
        s.show(Self.box(300, "width:4000px"))
        try await s.settles(at: 100, "a third at most")
        #expect(s.web.scrollView.isScrollEnabled, "the rest is reached sideways")
        s.show(Self.box(30_000))
        try await s.settles(at: 20_000, "20,000 at most")
        #expect(s.web.scrollView.isScrollEnabled)
    }

    @Test func thePageNeverRunsAwayFromTheIsland() async throws {
        let s = Shown(LetterPage(unit: 160))
        s.show("<style>.a{height:100vh}</style><div class=a></div>\(Self.box(50))")
        try await s.settles(at: 210, "100vh is the canvas's height")
        s.show("<style>.a{min-height:100vh}</style><div class=a>\(Self.box(50))</div>")
        try await s.settles(at: 50, "no least height")
        s.show("<style>html,body{height:100%!important;min-height:100%}</style>\(Self.box(70))")
        try await s.settles(at: 70, "the root's 100%")
        // it grows with the island, by a rule nothing can take back
        let steps = (0..<60).map { "@media (min-height:\(100 + $0 * 50)px){.g{height:\(160 + $0 * 50)px}}" }.joined()
        s.heights = []
        s.show("<style>\(steps)</style><div class=g></div>")
        try await s.still()
        // (three steps for whatever came, the page's own start and its load among them; how many of those WebKit tells apart
        // is its timing. The rule's bound, as hack/xb-fit-page.test.mjs has it: without it all sixty steps are gone, to 3110)
        #expect(s.height < 1500 && s.heights.count < 26, "stops: \(s.heights)")
        #expect(s.web.scrollView.isScrollEnabled, "nothing of it is out of reach")
        s.heights = []
        s.show("<style>.o{height:120px}@media (max-height:300px){.o{height:500px}}</style><div class=o></div>")
        try await s.still()
        #expect(s.heights.count < 12, "does not swing: \(s.heights)")
    }

    @Test func turnedAndWithLargerText() async throws {
        let s = Shown(LetterPage(unit: 160))
        s.show("<p style=\"margin:0\">\(String(repeating: "word ", count: 120))</p>")
        try await s.still()
        let tall = s.height
        #expect(tall > 160)
        s.resize(to: 800)
        try await s.until("fewer lines at 800") { s.height < tall * 0.7 }
        s.resize(to: 390)
        try await s.until("as before at 390") { abs(s.height - tall) <= 1 }
        // its text grows (as `-apple-system-body` does when the person changes the phone's text size, which a test
        // can't: WebKit reads the application's size, no override of a window's)
        try await s.run("document.body.style.fontSize = '30px'")
        try await s.until("larger text, a taller island") { s.height > tall * 1.3 }
    }

    /// A list that recycles the letter's row shows the same page again, at its height.
    @Test func aRecycledRowIsNotAnotherLetter() async throws {
        let web = try Web()
        let s = Shown(LetterPage(unit: 160))
        s.letter.page.trust = { _ in true }
        s.show("\(Self.box(200))<img src=\"\(web.secure)/img/40x100.svg\" style=\"display:block\">", pictures: true)
        try await s.settles(at: 300, "with its picture")
        let asked = web.paths.count
        s.away()
        try await Task.sleep(for: .milliseconds(300))
        s.back()
        #expect(s.letter.size?.height == 300, "its height at once")
        try await s.still()
        #expect(web.paths.count == asked && s.height == 300, "not loaded again")
        // the same letter opened anew has its height before it is loaded
        let again = Shown(LetterPage(unit: 160))
        again.letter.page.trust = { _ in true }
        again.show("\(Self.box(200))<img src=\"\(web.secure)/img/40x100.svg\" style=\"display:block\">", pictures: true)
        #expect(again.letter.size?.height == 300)
        try await again.settles(at: 300)
        // a thread of letters: the ones off the screen longest give their web views back, and keep their heights
        var others: [Shown] = []
        for i in 0..<(LetterPage.most + 2) {
            let o = Shown(LetterPage(unit: 160))
            o.show(Self.box(60 + i))
            try await o.settles(at: Double(60 + i))
            o.away()
            others.append(o)
        }
        let last = Shown(LetterPage(unit: 160))
        last.show(Self.box(50))
        try await last.settles(at: 50)
        #expect(others.filter { $0.letter.webView == nil }.count == 2 && others[0].letter.webView == nil, "\(others.map { $0.letter.webView != nil })")
        #expect(others.allSatisfy { $0.letter.size != nil } && s.letter.webView != nil, "what is on the screen stays")
        others[0].back()
        #expect(others[0].height == 60, "its height at once")
        try await others[0].until("awake again") { others[0].letter.webView?.isLoading == false }
        try await others[0].settles(at: 60)
    }

    /// The whole of a tall letter is drawn as the screen scrolls over it.
    @Test func itsEndIsDrawnToo() async throws {
        let s = Shown(LetterPage(unit: 160), screen: 800)
        s.show("<div style=\"height:5000px;background:#ff0000\"></div><div style=\"height:1000px;background:#0000ff\"></div>")
        try await s.settles(at: 6000)
        try await s.until("its start is drawn: \(s.colour(195, 400))") { s.colour(195, 400) == [255, 0, 0] } // (measured before it is painted)
        s.scroll.contentOffset.y = 5200
        try await s.until("its end is drawn: \(s.colour(195, 400))") { s.colour(195, 400) == [0, 0, 255] }
    }

    /// The measured page beside the reference's: the fixture's letter as a picture.
    @Test func theFixturesLetter() async throws {
        let raw = try JSONValue(parsing: Data(contentsOf: Self.data.deletingLastPathComponent().deletingLastPathComponent().appendingPathComponent("fixtures/mail-letter/data.json")))
        let html = try #require(raw["routes"]?["GET /api/apps/mail/threads/t-81"]?["json"]?["messages"]?[0]?["html"]?.stringValue)
        let s = Shown(LetterPage(unit: 240), width: 358)
        s.show(html)
        try await s.still()
        #expect(s.height > 200 && s.height < 280, "\(s.height)")
        try s.png("letter-fixture")
    }

    // MARK: what it reaches

    @Test(arguments: [false, true]) func aHostileLetterReachesOnlyPictures(pictures: Bool) async throws {
        let web = try Web()
        let html = try String(contentsOf: Self.data.appendingPathComponent("hostile-letter.html"), encoding: .utf8)
            .replacingOccurrences(of: "{{S}}", with: web.secure).replacingOccurrences(of: "{{H}}", with: web.plain).replacingOccurrences(of: "{{Q}}", with: web.quiet)
        let s = Shown(LetterPage(unit: 160))
        s.letter.page.trust = { _ in true }
        var links: [String] = []
        s.show(html, pictures: pictures, onLink: { links.append($0) })
        try await s.still()
        if pictures { try await s.until("its pictures are asked for") { web.paths.contains("/img/one.svg") && web.paths.contains("/img/to-http") } }
        // what a person may do to it
        for id in ["ping", "blank", "send"] { try await s.run("document.getElementById('\(id)').click()") }
        try await Task.sleep(for: .seconds(1)) // (time for a load that must not come)
        let paths = Set(web.paths)
        print("letter pictures=\(pictures): \(paths.sorted()) links \(links) quiet \(web.knocks) headers \(web.headers)")
        if pictures {
            #expect(paths.isSuperset(of: ["/img/one.svg", "/img/two.svg", "/img/srcset.svg", "/img/background.svg", "/img/table.svg", "/img/to-http", "/img/to-scheme"]))
            #expect(paths.filter { !$0.hasPrefix("/img/") }.isEmpty, "\(paths)")
        } else {
            #expect(paths.isEmpty, "\(paths)")
        }
        #expect(web.knocks == 0, "no connection made ahead")
        for h in web.headers {
            #expect(h.method == "GET" && h.fields["referer"] == nil && h.fields["cookie"] == nil && h.fields["authorization"] == nil, "\(h)")
        }
        #expect(s.web.url?.absoluteString == CanvasDocument.base, "it went nowhere")
        #expect(try await s.run("document.title") as? String != "ran", "its script did not run")
        #expect(links.map { URL(string: $0)?.path ?? $0 } == ["/no/navigated", "/no/blank"], "a tapped link is the tile's")
    }

    @Test func selectedWordsAreTheTiles() async throws {
        let s = Shown(LetterPage(unit: 160))
        var got: [(String, String)] = []
        s.show("<p id=w style=\"margin:0\">Quote <b>these</b> words</p><p>not these</p>", selection: [SelectionItem(id: "quote", label: "Quote")],
               onSelection: { got.append(($0, $1)) })
        try await s.still()
        try await s.run("getSelection().selectAllChildren(document.getElementById('w'))")
        s.web.report("quote")
        try await s.until("the words") { !got.isEmpty }
        #expect(got.first?.0 == "quote" && got.first?.1 == "Quote these words")
    }
}

// MARK: - A letter on a screen

@MainActor
private final class Shown {
    let letter: LetterPage
    let window: UIWindow
    let scroll = UIScrollView()
    var heights: [Double] = []
    private var host: UIHostingController<AnyView>?
    private var request = XbinCanvasRequest(key: "c", src: nil, html: "", height: 160)
    private var width: CGFloat
    private var token = 0

    init(_ letter: LetterPage, width: CGFloat = 390, screen: CGFloat = 844) {
        self.letter = letter
        self.width = width
        let scene = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }.first
        window = scene.map(UIWindow.init(windowScene:)) ?? UIWindow(frame: .zero)
        window.frame = CGRect(x: 0, y: 0, width: width, height: screen)
        let root = UIViewController()
        window.rootViewController = root
        window.isHidden = false
        scroll.frame = window.bounds
        scroll.contentInsetAdjustmentBehavior = .never
        root.view.addSubview(scroll)
        letter.onSize = { [weak self] s in self?.sized(s.height) }
    }

    var height: Double { letter.size?.height ?? 0 }
    var web: IslandWebView { letter.webView! }

    private func sized(_ h: Double) {
        if heights.last != h { heights.append(h) }
        token += 1
        layout()
    }

    private func layout() {
        guard let v = host?.view else { return }
        let h = CGFloat(letter.size?.height ?? request.height)
        v.frame = CGRect(x: 0, y: 0, width: width, height: h)
        scroll.contentSize = v.frame.size
        v.layoutIfNeeded()
    }

    func show(_ html: String, pictures: Bool = false, selection: [SelectionItem] = [], onLink: (@MainActor @Sendable (String) -> Void)? = nil,
              onSelection: (@MainActor (String, String) -> Void)? = nil) {
        request = XbinCanvasRequest(key: "c", src: nil, html: html, height: 160)
        request.fit = true
        request.pictures = pictures
        request.onLink = onLink
        request.selection = selection
        request.onSelection = onSelection
        back()
    }

    /// Its row leaves the screen, and comes back.
    func away() {
        host?.view.removeFromSuperview()
        host = nil
    }

    func back() {
        let v = AnyView(LetterIsland(letter: letter, request: request).frame(maxHeight: .infinity, alignment: .top))
        if let host {
            host.rootView = v
        } else {
            let h = UIHostingController(rootView: v)
            h.safeAreaRegions = []
            h.view.backgroundColor = .clear
            scroll.addSubview(h.view)
            host = h
        }
        layout()
    }

    func resize(to w: CGFloat) {
        width = w
        window.frame.size.width = w
        scroll.frame = window.bounds
        layout()
    }

    @discardableResult
    func run(_ js: String) async throws -> Any? {
        try await web.evaluateJavaScript(js, in: nil, contentWorld: IslandWebView.world)
    }

    func until(_ what: @autoclosure () -> String, _ ok: () -> Bool) async throws {
        for _ in 0..<500 {
            if ok() { return }
            try await Task.sleep(for: .milliseconds(20))
        }
        Issue.record("\(what()): height \(height), \(heights.suffix(20))")
    }

    /// Measured, and the same for half a second.
    func still() async throws {
        try await until("measured") { letter.size != nil && letter.webView?.isLoading == false }
        var last = (height, token), same = 0
        while same < 25 {
            try await Task.sleep(for: .milliseconds(20))
            if last == (height, token) { same += 1 } else { same = 0; last = (height, token) }
        }
    }

    func settles(at h: Double, _ what: String = "") async throws {
        try await until("\(what): \(h)") { abs(height - h) <= 1 }
        try await still()
        #expect(abs(height - h) <= 1, "\(what): \(height), \(heights.suffix(20))")
    }

    func colour(_ x: CGFloat, _ y: CGFloat) -> [Int] {
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        f.opaque = true
        let i = UIGraphicsImageRenderer(size: CGSize(width: 1, height: 1), format: f).image { c in
            c.cgContext.translateBy(x: -x, y: -y)
            window.drawHierarchy(in: window.bounds, afterScreenUpdates: true)
        }
        var px = [UInt8](repeating: 0, count: 4)
        let c = CGContext(data: &px, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                          bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)
        c?.draw(i.cgImage!, in: CGRect(x: 0, y: 0, width: 1, height: 1))
        return px.prefix(3).map(Int.init)
    }

    func png(_ name: String) throws {
        guard let out = SnapshotTests.outputDirectory else { return }
        let i = UIGraphicsImageRenderer(size: CGSize(width: width, height: CGFloat(height))).image { _ in
            window.drawHierarchy(in: window.bounds, afterScreenUpdates: true)
        }
        try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
        try i.pngData()?.write(to: out.appendingPathComponent("\(name).png"))
    }
}

// MARK: - The web

/// Two servers of pictures, one of them with a key, and a port that counts who comes.
private final class Web: @unchecked Sendable {
    struct Request: Sendable { var method: String, path: String, fields: [String: String] }
    private let queue = DispatchQueue(label: "letters")
    private var listeners: [NWListener] = []
    private var asked: [Request] = []
    private var came = 0
    private(set) var secure = "", plain = "", quiet = ""

    @MainActor
    init() throws {
        let pfx = try Data(contentsOf: LetterTests.data.appendingPathComponent("localhost.p12"))
        var items: CFArray?
        let status = SecPKCS12Import(pfx as CFData, [kSecImportExportPassphrase as String: "letters"] as CFDictionary, &items)
        let first = (items as? [[String: Any]])?.first
        guard status == errSecSuccess, let raw = first?[kSecImportItemIdentity as String] else { throw URLError(.secureConnectionFailed, userInfo: ["status": status]) }
        let identity = raw as! SecIdentity // swiftlint:disable:this force_cast
        let tls = NWProtocolTLS.Options()
        guard let own = sec_identity_create(identity) else { throw URLError(.secureConnectionFailed) }
        sec_protocol_options_set_local_identity(tls.securityProtocolOptions, own)
        secure = "https://127.0.0.1:\(try listen(NWParameters(tls: tls)) { [weak self] in self?.serve($0) })"
        plain = "http://127.0.0.1:\(try listen(.tcp) { [weak self] in self?.serve($0) })"
        quiet = "https://127.0.0.1:\(try listen(.tcp) { [weak self] c in self?.came += 1; c.cancel() })"
    }

    deinit { listeners.forEach { $0.cancel() } }

    var headers: [Request] { queue.sync { asked } }
    var paths: [String] { headers.map(\.path) }
    var knocks: Int { queue.sync { came } }

    private func listen(_ p: NWParameters, _ take: @escaping @Sendable (NWConnection) -> Void) throws -> UInt16 {
        let l = try NWListener(using: p, on: .any)
        let ready = DispatchSemaphore(value: 0)
        l.stateUpdateHandler = { s in
            switch s {
            case .ready, .failed: ready.signal()
            default: break
            }
        }
        l.newConnectionHandler = take
        l.start(queue: queue)
        ready.wait()
        listeners.append(l)
        guard let port = l.port?.rawValue, port != 0 else { throw URLError(.cannotConnectToHost) }
        return port
    }

    private func serve(_ c: NWConnection) {
        c.start(queue: queue)
        read(c, Data())
    }

    private func read(_ c: NWConnection, _ got: Data) {
        c.receive(minimumIncompleteLength: 1, maximumLength: 65536) { [weak self] d, _, done, err in
            guard let self else { return }
            let all = got + (d ?? Data())
            if let end = all.range(of: Data("\r\n\r\n".utf8)) {
                self.answer(c, String(decoding: all[..<end.lowerBound], as: UTF8.self))
            } else if done || err != nil {
                c.cancel()
            } else {
                self.read(c, all)
            }
        }
    }

    private func answer(_ c: NWConnection, _ head: String) {
        let lines = head.components(separatedBy: "\r\n"), first = lines[0].components(separatedBy: " ")
        var fields: [String: String] = [:]
        for l in lines.dropFirst() { if let i = l.firstIndex(of: ":") { fields[l[..<i].lowercased()] = l[l.index(after: i)...].trimmingCharacters(in: .whitespaces) } }
        let path = first.count > 1 ? first[1] : ""
        asked.append(Request(method: first[0], path: path, fields: fields))
        var status = "200 OK", more = "", body = ""
        switch path {
        case "/img/to-http": (status, more) = ("302 Found", "Location: \(plain)/no/redirected-http.svg\r\n")
        case "/img/to-scheme": (status, more) = ("302 Found", "Location: xbin-app://w/c/apps/other/logo.png\r\n")
        case "/img/to-data": (status, more) = ("302 Found", "Location: data:text/html,x\r\n")
        case "/img/login": (status, more) = ("401 Unauthorized", "WWW-Authenticate: Basic realm=\"x\"\r\n")
        default:
            let size = path.split(whereSeparator: { "/.".contains($0) }).compactMap { s -> [Substring]? in
                let p = s.split(separator: "x")
                return p.count == 2 && p.allSatisfy { Int($0) != nil } ? p : nil
            }.first ?? ["20", "20"]
            body = "<svg xmlns=\"http://www.w3.org/2000/svg\" width=\"\(size[0])\" height=\"\(size[1])\"><rect width=\"\(size[0])\" height=\"\(size[1])\" fill=\"teal\"/></svg>"
        }
        let out = "HTTP/1.1 \(status)\r\n\(more)Set-Cookie: seen=1; SameSite=None; Secure\r\nContent-Type: image/svg+xml\r\nContent-Length: \(body.utf8.count)\r\nConnection: close\r\n\r\n\(body)"
        c.send(content: Data(out.utf8), completion: .contentProcessed { _ in c.cancel() })
    }
}
#endif
