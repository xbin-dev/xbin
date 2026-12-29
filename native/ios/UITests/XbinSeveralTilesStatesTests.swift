import XCTest

/// What the screen says of a session on several tiles where there is more to
/// say than "live": a family of tiles with backends, in every state a tile
/// can be in, read by an app that heard none of it; more tiles than the head
/// and the chips show, and the most there may be; a group of requests, each
/// with its tiles; a picture whose path several of them could mean.
final class XbinSeveralTilesStatesTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// Tiles of this test's own, `runtime` each.
    @MainActor
    private func make(_ s: E2EServer, _ tiles: [String], runtime: String = "static") async throws {
        addTeardownBlock {
            for t in tiles {
                for x in (try? await s.sessions(cwd: t)) ?? [] { await s.end(x.id) }
                _ = try? await s.send("POST", "/api/xbin/tiles/delete", json: ["tile": t, "confirm": t, "wipe": "now", "confirmWipe": t])
            }
        }
        for t in tiles { _ = try await s.send("POST", "/api/xbin/create", json: ["path": t, "runtime": runtime]) }
    }

    @MainActor
    private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    @MainActor
    private func launch(_ e: E2E, _ mode: String) {
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
    }

    /// A backend that starts at once, that never does, and one that waits for a file.
    static let server = """
    import os, signal, threading, time
    from http.server import BaseHTTPRequestHandler
    from socketserver import UnixStreamServer
    class H(BaseHTTPRequestHandler):
        def do_GET(self):
            self.send_response(200); self.send_header("Content-Length", "2"); self.end_headers(); self.wfile.write(b"ok")
        def log_message(self, *a): pass
    class S(UnixStreamServer):
        def get_request(self):
            r, _ = self.socket.accept(); return r, ("xbin", 0)
    s = S(os.environ["XBIN_SOCKET"], H)
    signal.signal(signal.SIGTERM, lambda *_: threading.Thread(target=s.shutdown).start())
    s.serve_forever()
    """
    static func b64(_ s: String) -> String { Data(s.utf8).base64EncodedString() }

    /// Five tiles with backends, before the app is there: it hears no build
    /// and has to be told — one that doesn't start though its version from
    /// before serves, one with changes that wait for the turn, one another
    /// agent works on, two that are live. Then one of those is built, for the
    /// four seconds its start takes, while the list is open.
    @MainActor
    func test01EveryStateReadNotHeard() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let first = "states/orders", broken = "states/stock", slow = "states/shop", shared = "states/invoices", live = "states/leads"
        let all = [first, shared, live, slow, broken]
        try await make(s, all, runtime: "python")
        func file(_ t: String, _ code: String) -> String { "mkdir -p ../../\(t)/backend; echo \(Self.b64(code)) | base64 -d > ../../\(t)/backend/server.py" }
        // (one line of a shell holds 4096 characters: written once, then copied)
        _ = try await s.shell(first, file(first, Self.server) + "; " + all.dropFirst().map { "mkdir -p ../../\($0)/backend; cp backend/server.py ../../\($0)/backend/" }.joined(separator: "; "))
        for t in all { // (its first version serves)
            for _ in 0..<150 where (try? await s.send("GET", "/api/\(t)/")) != Data("ok".utf8) { try await Task.sleep(nanoseconds: 200_000_000) }
            let answer = try await s.send("GET", "/api/\(t)/")
            XCTAssertEqual(String(decoding: answer, as: UTF8.self), "ok", "\(t) serves")
        }
        let id = try await s.startSeveral(all, mode: "yolo")
        // a turn that breaks one: xbind tells the agent, which answers that
        try await s.prompt(id, "run: " + file(broken, "raise SystemExit('no table orders_v2')"))
        _ = try await s.waitForTurn(id, 2, timeout: 60)
        // one that takes its time to start (xbind waits five seconds for a backend)
        try await s.prompt(id, "run: " + file(slow, "import time\ntime.sleep(4)\n" + Self.server))
        _ = try await s.waitForTurn(id, 3, timeout: 60)
        // another agent on one of them, at work
        let other = try await s.startAgent(cwd: shared)
        try await s.prompt(other, "stall here")
        // and the session at work itself, with a change that waits
        try await s.prompt(id, "fakeacp-steps: echo x >> note.txt; while [ ! -e done ]; do sleep 0.2; done")

        for mode in ["dark", "light"] {
            let e = try E2E(self)
            launch(e, mode)
            e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
            let head = button(e, "session-tiles")
            e.expect(head, 30, "its tiles at its head")
            XCTAssertEqual(head.label, "5 tiles")
            e.shot("severalstates-01-session-\(mode)")
            // (what xbind told the agent when the turn ended; the turns since stand below it)
            let from = e.containing("sent by xbin")
            for _ in 0..<12 where !e.hittableInWindow(from) { e.app.swipeDown() }
            XCTAssertTrue(e.hittableInWindow(from), "it says who sent it")
            e.shot("severalstates-01b-from-xbin-\(mode)")
            head.tap()
            for (t, word) in [(first, "not live yet"), (broken, "failed"), (slow, "live"), (shared, "another agent works on it"), (live, "live")] {
                let row = button(e, "session-tile:\(t)")
                e.expect(row, 15, "\(t) in the list")
                XCTAssertTrue(e.until(15) { row.label.contains(", \(word)") }, "\(t) is \(word): \(row.label)")
            }
            XCTAssertTrue(e.containing("no table orders_v2").exists || e.containing("exited").exists, "and why it failed")
            e.shot("severalstates-02-list-\(mode)")
            let row = button(e, "session-tile:\(slow)")
            async let built = s.send("POST", "/api/xbin/tile-build?tile=\(slow)")
            XCTAssertTrue(e.until(4) { row.label.contains(", building") }, "built while the list is open: \(row.label)")
            e.shot("severalstates-02b-building-\(mode)")
            _ = try await built
            XCTAssertTrue(e.until(10) { row.label.contains(", live") }, "and live again: \(row.label)")
            e.app.terminate()
        }
        _ = try await s.shell(first, "touch done")
        await s.end(other)
        await s.end(id)
    }
}

extension XbinSeveralTilesStatesTests {
    /// Six tiles: three icons and how many more at the head, chips and a
    /// "+n" on the launcher. The whole folder: fifty, and the rest say why not.
    @MainActor
    func test02ManyTiles() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let family = (0..<53).map { String(format: "family/t%02d", $0) }
        try await make(s, family)
        let e = try E2E(self)
        launch(e, "dark")
        e.openLauncher(family[0])
        button(e, "launcher-add-tiles").tap()
        e.expect(button(e, "add-tile:\(family[1])"), 30, "the list, its folder first")
        for t in family[1...5] { button(e, "add-tile:\(t)").tap() }
        button(e, "add-tiles-done").tap()
        XCTAssertTrue(e.containing("Start a session in t00 and 5 more").waitForExistence(timeout: 10))
        XCTAssertTrue(e.element("+1").exists || e.element("+2").exists || e.element("launcher-tile:\(family[5])").exists, "the chips, or how many more")
        e.shot("severalstates-03-six-chips-dark")
        e.launcherBox("Agent").tap()
        let head = button(e, "session-tiles")
        e.expect(head, 40, "the session")
        XCTAssertEqual(head.label, "6 tiles")
        e.shot("severalstates-04-six-head-dark")
        for x in try await s.several(on: family[1]) { await s.end(x.id) }
        e.app.terminate()

        // the most there may be
        let f = try E2E(self)
        launch(f, "light")
        f.openLauncher(family[0])
        button(f, "launcher-add-tiles").tap()
        f.expect(button(f, "add-tiles-group:near"), 30, "Same folder")
        button(f, "add-tiles-group:near").tap()
        XCTAssertTrue(f.element("50 tiles, the most", in: f.app.navigationBars.staticTexts).waitForExistence(timeout: 5), "as many as there is room for")
        f.shot("severalstates-05-fifty-light")
        let field = f.app.searchFields.firstMatch
        field.tap()
        field.typeText("t5")
        let out = f.element("add-tile:\(family[52])")
        f.expect(out, 5, "the last of the folder")
        XCTAssertFalse(button(f, "add-tile:\(family[52])").exists, "nothing to press")
        XCTAssertTrue(out.label.contains("50 tiles at most"), "it says why it can't: \(out.label)")
        f.shot("severalstates-06-fifty-full-light")
        button(f, "add-tiles-done").tap()
        XCTAssertTrue(f.containing("Start a session in t00 and 49 more").waitForExistence(timeout: 10))
        f.shot("severalstates-07-fifty-launcher-light")
        f.launcherBox("Agent").tap()
        f.expect(button(f, "session-tiles"), 60, "a session on fifty")
        XCTAssertEqual(button(f, "session-tiles").label, "50 tiles")
        button(f, "session-tiles").tap()
        f.expect(button(f, "session-tile:\(family[0])"), 15, "its list")
        f.shot("severalstates-08-fifty-list-light")
        for x in try await s.several(on: family[1]) { await s.end(x.id) }
    }

    /// Several requests at once, each line with its tiles; and a picture by a
    /// path that says no tile, which two of them have.
    @MainActor
    func test03GroupAndAPictureInTwo() async throws {
        let e = try E2E(self)
        let s = e.server
        let two = ["pics/a", "pics/b"]
        try await make(s, two)
        // a picture of one name, first in the second alone, then in both
        let png = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mNk+M9QDwADhgGAWjR9awAAAABJRU5ErkJggg=="
        func icon(_ t: String) -> String { "mkdir -p ../../\(t)/design; echo \(png) | base64 -d > ../../\(t)/design/icon.png" }
        _ = try await s.shell(two[0], icon(two[1]))
        let id = try await s.startSeveral(two)
        try await s.prompt(id, "media relative")
        _ = try await s.waitForTurn(id, 1, timeout: 30)
        try await s.prompt(id, "permset now")
        launch(e, "dark")
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(id)")!)
        e.expect(e.app.buttons.matching(identifier: "perm-group-allow").firstMatch, 40, "the group")
        XCTAssertTrue(e.containing("a and 1 more").exists, "its head names the tiles")
        XCTAssertFalse(e.element("tile-tag:\(two.joined(separator: ","))").firstMatch.exists, "a line about all of them says nothing more")
        e.shot("severalstates-09-group-dark")
        let deny = e.app.buttons.matching(identifier: "perm-group-deny").firstMatch
        XCTAssertTrue(e.until(10) { deny.isEnabled }, "armed")
        deny.tap()
        _ = try await s.waitForTurn(id, 2, timeout: 30)

        func now() {
            e.element("More", in: e.app.buttons).tap()
            button(e, "recent-media").tap()
            let open = button(e, "media-item-now:design/icon.png")
            e.expect(open, 20, "the picture, by the path the agent gave: the file as it is now")
            open.tap()
            XCTAssertTrue(e.until(15) { !open.exists }, "asked")
        }
        now()
        e.expect(button(e, "media-item:design/icon.png"), 10, "one of them has it: that one is shown")
        XCTAssertFalse(e.containing("More than one of its tiles").exists)
        e.shot("severalstates-10-picture-one-dark")
        e.app.terminate()
        _ = try await s.shell(two[0], icon(two[0]))
        launch(e, "light")
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(id)")!)
        e.expect(button(e, "session-tiles"), 30, "the session")
        now()
        XCTAssertTrue(e.containing("More than one of its tiles has this file").waitForExistence(timeout: 15), "both have it: none is shown for it")
        e.shot("severalstates-11-picture-two-light")
        await s.end(id)
    }
}
