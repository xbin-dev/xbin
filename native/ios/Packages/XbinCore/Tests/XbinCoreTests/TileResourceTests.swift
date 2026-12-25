import Foundation
import Testing
@testable import XbinCore

/// The escape hatches' confinement (TileResources.swift): what a tile hands
/// the app — an upload target, a pty socket, an image, a canvas page —
/// resolves only to that tile's own paths.
@Suite struct TileResourceTests {
    @Test func uploadTargets() {
        // the agent template's own target, {name} filled in
        #expect(TileResource.apiPath("/api/agent/runs/5/upload?name={name}", tile: "agent", name: "IMG 1.jpg")
            == "/api/agent/runs/5/upload?name=IMG%201.jpg")
        // …and its home composer's held draft (API.md: PUT /ask/upload?draft=&name=): the query kept
        #expect(TileResource.apiPath("/api/agent/ask/upload?draft=k-1_x&name={name}", tile: "agent", name: "a b&c.png")
            == "/api/agent/ask/upload?draft=k-1_x&name=a%20b%26c.png")
        // relative, root-relative (docs/native.md: under /api/<self>/ unless it starts with /api/), ./
        #expect(TileResource.apiPath("upload", tile: "apps/x") == "/api/apps/x/upload")
        #expect(TileResource.apiPath("/upload", tile: "apps/x") == "/api/apps/x/upload")
        #expect(TileResource.apiPath("./files/{name}", tile: "apps/x", name: "b?#.txt") == "/api/apps/x/files/b%3F%23.txt")
        #expect(TileResource.apiPath("up?name={name}&k=1", tile: "apps/x", name: "a&b=c.txt") == "/api/apps/x/up?name=a%26b%3Dc.txt&k=1")
        #expect(TileResource.apiPath("/c/x", tile: "apps/x") == "/api/apps/x/c/x")
        #expect(TileResource.apiPath("/api/apps/x", tile: "apps/x") == "/api/apps/x")
        #expect(TileResource.apiPath("/api/apps/x/", tile: "apps/x") == "/api/apps/x/")
        #expect(TileResource.apiPath("?q=1", tile: "apps/x") == "/api/apps/x/?q=1")
        #expect(TileResource.apiPath(".", tile: "apps/x") == "/api/apps/x/")
        // a tile path with characters that need encoding
        #expect(TileResource.apiPath("up", tile: "apps/my tile") == "/api/apps/my%20tile/up")
        #expect(TileResource.apiPath("/api/apps/my%20tile/up", tile: "apps/my tile") == "/api/apps/my%20tile/up")
        // raw characters a URL can't carry are encoded; escapes are kept
        #expect(TileResource.apiPath("dir/é x?n=a b&m=%41", tile: "t") == "/api/t/dir/%C3%A9%20x?n=a%20b&m=%41")
        // the fragment never reaches a server
        #expect(TileResource.apiPath("up#frag", tile: "t") == "/api/t/up")
    }

    @Test func uploadTargetsRefused() {
        let refused = [
            "/api/other/x",                 // another tile
            "/api/agent2/x",                // a sibling that merely shares the prefix
            "/api/xbin/frame-token",        // xbind's own API
            "/api/agent/../other/x",        // traversal
            "/api/agent/%2e%2e/other",      // encoded traversal
            "/api/agent/a%2fb",             // an encoded slash
            "/api/agent/a%5cb",             // an encoded backslash
            "../other/x", "./../x", "a/../../b", "a/./b",
            "https://evil.example/x", "http:x", "javascript:alert(1)", "data:text/plain,x", "a:b",
            "//evil.example/x", "\\\\evil\\x", "/api/agent\\..\\x",
            "/api//agent/x", "up//x",       // empty segments
            "/api/agent/%zz",               // a malformed escape
            "/api/agent/%ff",               // not UTF-8
            "up\nx", "up\u{7f}", "",
            "/api", "/api/",
        ]
        for r in refused {
            #expect(TileResource.apiPath(r, tile: "agent") == nil, "\(r.debugDescription) should be refused")
        }
        // {name} can't smuggle a traversal: it is one encoded component
        #expect(TileResource.apiPath("/api/agent/{name}", tile: "agent", name: "..") == nil)
        #expect(TileResource.apiPath("/api/agent/f/{name}", tile: "agent", name: "../../x") == nil)
        #expect(TileResource.apiPath("/api/agent/f?n={name}", tile: "agent", name: "../../x") == "/api/agent/f?n=..%2F..%2Fx")
        // a tile named like xbind's API, or a malformed tile path
        #expect(TileResource.apiPath("up", tile: "xbin") == nil)
        #expect(TileResource.apiPath("up", tile: "xbin/x") == nil)
        #expect(TileResource.apiPath("up", tile: "") == nil)
        #expect(TileResource.apiPath("up", tile: "a/../b") == nil)
    }

    // A system (sealed) component, xbin/<name> (D227): its own paths resolve
    // once xbind listed it (it is in `known`), and only then; nothing else
    // under xbin/ ever does. hack/xb-tile-resource.test.mjs replays these.
    @Test func sealedComponentResolvesOnlyWhenListed() {
        let known = ["apps/x", "xbin/wsagent"]
        #expect(TileResource.apiPath("up", tile: "xbin/wsagent", known: known) == "/api/xbin/wsagent/up")
        #expect(TileResource.apiPath("/api/xbin/wsagent/runs/5?name={name}", tile: "xbin/wsagent", known: known, name: "a b")
            == "/api/xbin/wsagent/runs/5?name=a%20b")
        #expect(TileResource.assetPath("logo.png", tile: "xbin/wsagent", known: known) == "/c/xbin/wsagent/logo.png")
        #expect(TileResource.pagePath("/c/xbin/wsagent/page.html#top", tile: "xbin/wsagent", known: known)
            == "/c/xbin/wsagent/page.html#top")
        for r in ["/api/xbin/grants", "/api/xbin/frame-token", "/api/xbin/other/x", "/api/xbin", "../grants",
                  "/api/xbin/wsagent/../grants", "/api/xbin/wsagent%2f..%2fgrants", "/api/apps/x/up"] {
            #expect(TileResource.apiPath(r, tile: "xbin/wsagent", known: known) == nil, "\(r) should be refused")
            #expect(TileResource.assetPath(r, tile: "xbin/wsagent", known: known) == nil, "\(r) should be refused")
        }
        #expect(TileResource.assetPath("/c/xbin/other/x", tile: "xbin/wsagent", known: known) == nil)
        #expect(TileResource.pagePath("/c/xbin/", tile: "xbin/wsagent", known: known) == nil)
        // not listed: refused as it always was
        #expect(TileResource.apiPath("up", tile: "xbin/wsagent") == nil)
        #expect(TileResource.apiPath("up", tile: "xbin/wsagent", known: ["apps/x"]) == nil)
        #expect(TileResource.assetPath("logo.png", tile: "xbin/wsagent", known: ["xbin/other"]) == nil)
        // and no other shape under xbin, listed or not
        for tile in ["xbin", "xbin/", "xbin/a/b", "xbin/Grants", "xbin/grants.x", "xbin/-a", "xbin/9a"] {
            #expect(TileResource.apiPath("up", tile: tile, known: [tile, "xbin"]) == nil, "\(tile) should be refused")
        }
    }

    @Test func nestedTilesOwnTheirPaths() {
        let known = ["apps", "apps/other", "apps/x"]
        #expect(TileResource.apiPath("other/up", tile: "apps", known: known) == nil)
        #expect(TileResource.apiPath("/api/apps/other/up", tile: "apps", known: known) == nil)
        #expect(TileResource.apiPath("/api/apps/other", tile: "apps", known: known) == nil)
        #expect(TileResource.apiPath("otherwise/up", tile: "apps", known: known) == "/api/apps/otherwise/up")
        #expect(TileResource.apiPath("up", tile: "apps/x", known: known) == "/api/apps/x/up")
        #expect(TileResource.assetPath("other/logo.png", tile: "apps", known: known) == nil)
        #expect(TileResource.pagePath("x/", tile: "apps", known: known) == nil)
    }

    @Test func frameParametersAreDropped() {
        #expect(TileResource.apiPath("pty?frame=abc&cols=80", tile: "t") == "/api/t/pty?cols=80")
        #expect(TileResource.apiPath("pty?fr%61me=abc", tile: "t") == "/api/t/pty")
        #expect(TileResource.apiPath("pty?frame", tile: "t") == "/api/t/pty")
        #expect(TileResource.apiPath("pty?framed=1", tile: "t") == "/api/t/pty?framed=1")
    }

    @Test func assetsAndPages() {
        #expect(TileResource.assetPath("logo.png", tile: "apps/x") == "/c/apps/x/logo.png")
        #expect(TileResource.assetPath("./img/a b.png", tile: "apps/x") == "/c/apps/x/img/a%20b.png")
        #expect(TileResource.assetPath("/c/apps/x/logo.png", tile: "apps/x") == "/c/apps/x/logo.png")
        // the agent template's thumbnails are its backend's
        #expect(TileResource.assetPath("/api/agent/runs/3/thumb?path=a%2Fb.png&w=480", tile: "agent")
            == "/api/agent/runs/3/thumb?path=a%2Fb.png&w=480")
        #expect(TileResource.assetPath("/logo.png", tile: "apps/x") == nil)
        #expect(TileResource.assetPath("/c/apps/y/logo.png", tile: "apps/x") == nil)
        #expect(TileResource.assetPath("../y/logo.png", tile: "apps/x") == nil)
        #expect(TileResource.assetPath("https://cdn.example/x.png", tile: "apps/x") == nil)

        #expect(TileResource.pagePath("chart.html", tile: "apps/x") == "/c/apps/x/chart.html")
        #expect(TileResource.pagePath("chart.html?d=1#dark", tile: "apps/x") == "/c/apps/x/chart.html?d=1#dark")
        #expect(TileResource.pagePath("/c/apps/x/sub/", tile: "apps/x") == "/c/apps/x/sub/")
        #expect(TileResource.pagePath("./", tile: "apps/x") == "/c/apps/x/")
        #expect(TileResource.pagePath("/api/apps/x/page", tile: "apps/x") == nil)
        #expect(TileResource.pagePath("/c/apps/y/", tile: "apps/x") == nil)
        #expect(TileResource.pagePath("//evil/", tile: "apps/x") == nil)
        let page = TileResource.pagePath("reports/5/coverage.html#top", tile: "apps/ci")!
        let u = TileResource.schemeURL(workspace: "W1", path: page)
        #expect(u?.absoluteString == "xbin-ws://w1/c/apps/ci/reports/5/coverage.html#top")
        #expect(u.flatMap { TileScheme.serverPath(for: $0, workspace: "w1") } == "/c/apps/ci/reports/5/coverage.html")
        #expect(TileResource.schemeURL(workspace: "w1", path: "c/x") == nil)
    }

    @Test func socketURL() throws {
        let o = try ServerOrigin(string: "https://ws.example.com")
        let path = try #require(TileResource.apiPath("pty?cols=80", tile: "apps/x"))
        #expect(TileResource.socketURL(origin: o, path: path, frameToken: "t+/=")?.absoluteString
            == "wss://ws.example.com/api/apps/x/pty?cols=80&frame=t%2B%2F%3D")
        let plain = try ServerOrigin(string: "http://127.0.0.1:9461")
        #expect(TileResource.socketURL(origin: plain, path: "/api/t/pty", frameToken: "abc")?.absoluteString
            == "ws://127.0.0.1:9461/api/t/pty?frame=abc")
    }

    @Test func methodsAndNames() {
        #expect(TileResource.uploadMethod(nil) == "PUT")
        #expect(TileResource.uploadMethod("") == "PUT")
        #expect(TileResource.uploadMethod("post") == "POST")
        #expect(TileResource.uploadMethod("PATCH") == "PATCH")
        #expect(TileResource.uploadMethod("DELETE") == nil)
        #expect(TileResource.uploadMethod("GET") == nil)

        #expect(TileResource.fileName("IMG_0001.HEIC", fallback: "f") == "IMG_0001.HEIC")
        #expect(TileResource.fileName("/private/var/tmp/report.pdf", fallback: "f") == "report.pdf")
        #expect(TileResource.fileName("a\\b\\c.txt", fallback: "f") == "c.txt")
        #expect(TileResource.fileName("..", fallback: "photo.jpg") == "photo.jpg")
        #expect(TileResource.fileName("  ", fallback: "photo.jpg") == "photo.jpg")
        #expect(TileResource.fileName("a\u{1}b.txt", fallback: "f") == "a_b.txt")
        let long = String(repeating: "é", count: 150) + ".jpeg"
        let n = TileResource.fileName(long, fallback: "f")
        #expect(n.utf8.count <= 200 && n.hasSuffix(".jpeg") && n.hasPrefix("éé"))
    }

    @Test func acceptFilter() {
        let any = AcceptFilter(nil)
        #expect(any.isAny && any.allowsImages && any.allowsFiles && any.accepts(name: "x.bin", mime: ""))
        let img = AcceptFilter("image/*")
        #expect(img.allowsImages && !img.allowsFiles && !img.allowsVideos)
        #expect(img.accepts(name: "a.jpg", mime: "image/jpeg") && !img.accepts(name: "a.pdf", mime: "application/pdf"))
        let mixed = AcceptFilter(" image/png , .PDF,text/plain")
        #expect(mixed.types == ["image/png", "text/plain"] && mixed.extensions == ["pdf"])
        #expect(mixed.allowsImages && mixed.allowsFiles)
        #expect(mixed.accepts(name: "x.pdf", mime: "") && mixed.accepts(name: "n", mime: "TEXT/PLAIN"))
        #expect(!mixed.accepts(name: "a.jpg", mime: "image/jpeg"))
        #expect(AcceptFilter("*/*").isAny)
        #expect(AcceptFilter(".csv").allowsFiles && !AcceptFilter(".csv").allowsImages)
    }

    @Test func uploadAnswers() throws {
        #expect(TileUpload.response(body: Data(#"{"path":"a.png","bytes":3}"#.utf8)) == ["path": "a.png", "bytes": 3])
        #expect(TileUpload.response(body: Data("stored".utf8)) == "stored")
        #expect(TileUpload.response(body: Data()) == "")
        let big = TileUpload.tooLarge(70 << 20)
        #expect(big["status"] == 413)
        // the agent template reads a refusal off the answer's text
        #expect(big.jsonString.contains("too large"))
    }

    /// docs/native.md: a file over 64 MiB is not sent and the tile gets
    /// `uploaded {name, response: {error, status: 413}}` for it — the
    /// pickers keep it as a placeholder (never read), and the plan answers
    /// it instead of dropping it.
    @Test func oversizedPicksAreAnsweredNotDropped() throws {
        let limits = PickLimits.tileUpload
        #expect(limits.reads(TileUpload.maxBytes, image: false) && !limits.reads(TileUpload.maxBytes + 1, image: true))
        let files = [
            PickedFile(name: "a b.png", mime: "image/png", data: Data([1, 2, 3])),
            PickedFile.unread(name: "movie.mov", mime: "video/quicktime", bytes: 70 << 20),
            PickedFile(name: "../../etc/passwd", mime: "", data: Data("x".utf8)),
        ]
        #expect(files[1].data.isEmpty && files[1].bytes == 70 << 20 && files[0].bytes == 3)
        let steps = TileUpload.plan(files, ref: "upload?name={name}", tile: "apps/x")
        #expect(steps.count == files.count, "every pick ends in an uploaded event")
        #expect(steps[0] == .send(name: "a b.png", path: "/api/apps/x/upload?name=a%20b.png"))
        guard case .answer(let name, let response) = steps[1] else { Issue.record("\(steps[1])"); return }
        #expect(name == "movie.mov" && response["status"] == 413 && response["error"]?.stringValue?.contains("too large") == true)
        #expect(steps[2] == .send(name: "passwd", path: "/api/apps/x/upload?name=passwd"))
        // bytes read past the limit (a camera shot, say) are answered the same way
        var big = PickedFile(name: "shot.jpg", mime: "image/jpeg", data: Data())
        big.data = Data(count: TileUpload.maxBytes + 1)
        #expect(TileUpload.plan([big], ref: "u", tile: "t") == [.answer(name: "shot.jpg", response: TileUpload.tooLarge(TileUpload.maxBytes + 1))])
        // a name that can't be placed in the target: answered, not dropped
        let nested = TileUpload.plan([files[0]], ref: "/api/apps/x/{name}", tile: "apps/x", known: ["apps/x/a b.png"])
        guard case .answer(_, let r)? = nested.first else { Issue.record("\(nested)"); return }
        #expect(r["error"] != nil && r["status"] == nil)
    }

    /// The agent reads a big photo (to redraw it smaller) but not a big file
    /// it could never send.
    @Test func pickLimits() {
        let agent = PickLimits(file: 10 << 20, image: 64 << 20)
        #expect(agent.reads(15 << 20, image: true) && !agent.reads(15 << 20, image: false))
        #expect(agent.limit(image: true) == 64 << 20 && agent.limit(image: false) == 10 << 20)
    }

    @Test func canvasDocument() {
        let d = CanvasDocument.wrap("<p>hi</p><script>alert(1)</script>")
        #expect(d.hasPrefix("<!doctype html>"))
        // the CSP comes before anything the tile wrote
        let csp = d.range(of: "Content-Security-Policy")!.lowerBound
        #expect(csp < d.range(of: "<p>hi</p>")!.lowerBound)
        #expect(CanvasDocument.csp.contains("default-src 'none'") && !CanvasDocument.csp.contains("script-src"))
        #expect(CanvasDocument.csp.contains("img-src data:") && CanvasDocument.csp.contains("style-src 'unsafe-inline'"))
    }

    /// A shared tile file is named after the file, not the reference (D208).
    @Test func shareName() {
        #expect(TileResource.shareName("api/agent/runs/5/dl/out/q3-figures.xlsx") == "q3-figures.xlsx")
        #expect(TileResource.shareName("api/agent/runs/5/dl/q3%20summary.pdf?xbin-partition=global") == "q3 summary.pdf")
        #expect(TileResource.shareName("api/agent/runs/5/raw?path=out%2Freport.pdf&xbin-partition=global") == "report.pdf")
        #expect(TileResource.shareName("/api/apps/reports/files/q3%20summary.pdf") == "q3 summary.pdf")
        #expect(TileResource.shareName("files/x.png") == "x.png")
        #expect(TileResource.shareName("raw?path=") == "file")
        #expect(TileResource.shareName("") == "file")
        #expect(TileResource.shareName("dl/a%2F..%2F..%2Fetc") == "etc", "never a path")
        // the response's Content-Disposition first (a zip is named only there)
        #expect(TileResource.dispositionName(#"attachment; filename="run-9-files.zip""#) == "run-9-files.zip")
        #expect(TileResource.dispositionName("attachment; filename=\"a.pdf\"; filename*=UTF-8''q3%20r%C3%A9sum%C3%A9.pdf") == "q3 résumé.pdf")
        #expect(TileResource.dispositionName(#"attachment; filename="../../etc/passwd""#) == "passwd", "never a path")
        #expect(TileResource.dispositionName("attachment; filename*=utf-8''r%C3%A9sum%C3%A9.pdf") == "résumé.pdf", "as Go's mime.FormatMediaType writes it")
        #expect(TileResource.dispositionName("attachment") == nil && TileResource.dispositionName(nil) == nil)
    }

    /// Rev 2 (D208): a tapped link never navigates; the tile gets its href,
    /// relative to the island's address when under it.
    @Test func canvasNavigation() {
        let b = CanvasDocument.base
        typealias N = CanvasDocument.Navigation
        // its own document, once, in its own frame
        #expect(N.decide(url: b, admitting: true, mainFrame: true, linkActivated: false, listens: false) == .allow)
        #expect(N.decide(url: b, admitting: false, mainFrame: true, linkActivated: false, listens: true) == .cancel)
        #expect(N.decide(url: b, admitting: true, mainFrame: false, linkActivated: false, listens: true) == .cancel)
        // links: reported when the tile listens, refused either way
        #expect(N.decide(url: b + "out/report.pdf", admitting: false, mainFrame: false, linkActivated: true, listens: true) == .link("out/report.pdf"))
        #expect(N.decide(url: b + "a%20b.docx", admitting: false, mainFrame: true, linkActivated: true, listens: true) == .link("a%20b.docx"))
        #expect(N.decide(url: b + "#top", admitting: false, mainFrame: true, linkActivated: true, listens: true) == .link("#top"))
        #expect(N.decide(url: "https://example.com/x", admitting: false, mainFrame: false, linkActivated: true, listens: true) == .link("https://example.com/x"))
        #expect(N.decide(url: b + "out/report.pdf", admitting: false, mainFrame: false, linkActivated: true, listens: false) == .cancel)
        // a meta refresh or a form is never a link
        #expect(N.decide(url: "https://evil.example/x", admitting: false, mainFrame: true, linkActivated: false, listens: true) == .cancel)
        // a zoom is a CSS zoom in the island's head (it reflows), as the reference's canvasDocument
        #expect(CanvasDocument.wrap("<p>x</p>", zoom: 1.25).contains("<style>html{zoom:1.25}</style></head>"))
        #expect(CanvasDocument.wrap("<p>x</p>", zoom: 2).contains("<style>html{zoom:2}</style></head>"))
        #expect(!CanvasDocument.wrap("<p>x</p>").contains("zoom") && !CanvasDocument.wrap("<p>x</p>", zoom: .nan).contains("zoom"))
        // zoom: 0.5 to 3, 1 when absent
        #expect(CanvasDocument.zoom(nil) == 1 && CanvasDocument.zoom(.nan) == 1 && CanvasDocument.zoom(0) == 1)
        #expect(CanvasDocument.zoom(0.1) == 0.5 && CanvasDocument.zoom(1.25) == 1.25 && CanvasDocument.zoom(9) == 3)
    }

    /// Rev 3 (D419): pictures from the web by the CSP and nothing else; no
    /// `<link>` is left for the parser, however it is written (the reference
    /// answers the same list: native/tools/canvas-parity.test.mjs).
    @Test func aLettersPictures() {
        #expect(CanvasDocument.cspWeb == CanvasDocument.csp.replacingOccurrences(of: "img-src data:;", with: "img-src data: https:;"))
        #expect(CanvasDocument.wrap("<p>x</p>").contains("content=\"\(CanvasDocument.csp)\""))
        let d = CanvasDocument.wrap("<p>x</p>", pictures: true)
        #expect(d.contains("content=\"\(CanvasDocument.cspWeb)\"") && !d.contains(CanvasDocument.csp))
        #expect(CanvasDocument.inert("<link rel=x><LINK/rel=x><Link\nrel=x><link\t><link>") == "<param rel=x><param/rel=x><param\nrel=x><param\t><param>")
        let other = "<linkx><a>link</a>&lt;link &gt;< link> žluť 😀 <link"
        #expect(CanvasDocument.inert(other) == other)
        #expect(!CanvasDocument.wrap("<LiNk rel=preconnect href=//a.example>").lowercased().contains("<link"))
    }

    /// Rev 3: what the measuring script reports becomes the island's height.
    @Test func aLettersHeight() {
        #expect(CanvasFit.Size(height: 420, scroll: false) == CanvasFit.Size(height: 420, scrolls: false))
        #expect(CanvasFit.Size(height: 30_000, scroll: false) == CanvasFit.Size(height: 20_000, scrolls: true))
        #expect(CanvasFit.Size(height: 420, scroll: true)?.scrolls == true)
        for h in [nil, 0, -5, .nan, .infinity] as [Double?] { #expect(CanvasFit.Size(height: h, scroll: false) == nil) }
        #expect(CanvasFit.Size(height: 980, width: 980, scroll: false, island: 390)?.height == 390, "a page of its own width, shown fitted")
        #expect(CanvasFit.Size(height: 500, width: 390, scroll: false, island: 390)?.height == 500)
        let letter = CanvasFit.script(unit: 240, html: true), page = CanvasFit.script(unit: 160, html: false)
        #expect(letter.contains(")(window, 240, ") && letter.contains("user-scalable=no") && letter.contains("messageHandlers.xbinFit"))
        #expect(page.contains(")(window, 160, ") && !page.contains("user-scalable"))
    }
}
