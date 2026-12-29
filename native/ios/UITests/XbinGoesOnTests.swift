import XCTest

/// A session opened again as another (docs/protocol/agents.md §A session
/// opened again), end to end: what waits for the turn's end is xbind's, whoever
/// asked for it, and the screen that shows the old session goes on with the new
/// one — after the app was in the background, for a restart made elsewhere, by a
/// link to the old one. And a tile that changed while the app was away.
///
/// Screenshots: `goeson-NN-<what>-<light|dark>.png`.
final class XbinGoesOnTests: XCTestCase {
    static let first = "apps/wide", phone = "apps/phone"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func world(_ mode: String) async throws -> E2E {
        let e = try E2E(self)
        for s in try await e.server.allSessions() { await e.server.end(s.id) }
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
        return e
    }

    @MainActor private func open(_ e: E2E, _ id: String) { e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!) }
    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// A session on the first tile with a turn that runs until it is cancelled.
    @MainActor
    private func working(_ e: E2E, after words: String) async throws -> String {
        let id = try await e.server.startAgent(cwd: Self.first)
        try await e.server.prompt(id, words)
        let said = try await e.server.waitForTurn(id, 1, timeout: 60)
        XCTAssertTrue(said, "a first turn")
        try await e.server.prompt(id, "stall here")
        return id
    }

    @MainActor
    private func addPhone(_ e: E2E) {
        e.element("More", in: e.app.buttons).tap()
        e.app.buttons["Add tiles"].tap()
        let field = e.app.searchFields.firstMatch
        e.expect(field, 20, "the search")
        field.tap()
        field.typeText("phone")
        let row = button(e, "add-tile:\(Self.phone)")
        e.expect(row, 10, "the tile")
        row.tap()
        button(e, "add-tiles-add").tap()
    }

    /// A tile added while a turn runs, a message typed after it, words half typed — and the app in the background while
    /// the turn ends: the same screen is on the new session then.
    @MainActor
    func test01ATileDuringATurnAndTheAppAway() async throws {
        for mode in ["dark", "light"] {
            let e = try await world(mode)
            let id = try await working(e, after: "remember the word turnip")
            open(e, id)
            XCTAssertTrue(e.containing("stalling").waitForExistence(timeout: 30), "a turn at work")
            addPhone(e)
            let waits = e.element("agent-tiles-pending")
            e.expect(waits, 15, "it waits for the turn's end")
            XCTAssertEqual(waits.label, "Restarts on 2 tiles when this turn ends")
            let kept = try await e.server.waits(id)
            XCTAssertEqual(kept?.tiles, [Self.first, Self.phone], "xbind keeps it with the session")
            e.sendToAgent("and what was the word")
            e.expect(e.element("queued-chip"), 15, "the message is held")
            e.shot("goeson-01-waits-\(mode)")
            let input = e.agentComposer()
            input.typeText("half a thou")
            e.toBackground()
            _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/cancel", json: [:])
            var next = ""
            await e.eventually("another in its place, the message gone in", timeout: 60) {
                next = try await e.server.goneOn(id) ?? ""
                if next.isEmpty { return false }
                return try await e.server.said(next).contains("and what was the word")
            }
            e.app.activate()
            e.expect(button(e, "session-tiles"), 60, "the session on two tiles, on the same screen")
            XCTAssertEqual(button(e, "session-tiles").label, "2 tiles")
            XCTAssertTrue(e.containing("and what was the word").waitForExistence(timeout: 30), "the message went in")
            XCTAssertTrue(e.containing("turnip").exists, "with the conversation")
            XCTAssertTrue(e.until(20) { !e.element("agent-restarting").exists && !e.element("queued-chip").exists && !waits.exists }, "nothing waits any more")
            XCTAssertFalse(e.element("agent-ended").exists, "nothing ended")
            XCTAssertEqual(e.agentComposer().value as? String, "half a thou", "the words being typed stay")
            e.shot("goeson-02-went-on-\(mode)")
            e.agentComposer().typeText("ght")
            XCTAssertEqual(e.agentComposer().value as? String, "half a thought", "…with the keyboard at them")
            let left = try await e.server.sessions(cwd: Self.first).map(\.id)
            XCTAssertEqual(left, [next], "one session")
            e.app.terminate()
        }
    }

    /// Cancel takes it back for every client; what another client asks for shows here, and is taken back here.
    @MainActor
    func test02WhatWaitsIsEveryClients() async throws {
        let e = try await world("dark")
        let id = try await working(e, after: "hello")
        open(e, id)
        XCTAssertTrue(e.containing("stalling").waitForExistence(timeout: 30), "a turn at work")
        let r = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/restart", json: ["when": "idle", "tiles": [Self.first, Self.phone, "apps/welcome"]])
        XCTAssertEqual((try JSONSerialization.jsonObject(with: r) as? [String: Any])?["waits"] as? Bool, true)
        let waits = e.element("agent-tiles-pending")
        XCTAssertTrue(e.until(20) { waits.exists && waits.label == "Restarts on 3 tiles when this turn ends" }, "asked for elsewhere, said here")
        button(e, "agent-tiles-cancel").tap()
        XCTAssertTrue(e.until(20) { !waits.exists }, "taken back")
        await e.eventually("…for everybody", timeout: 10) { try await e.server.waits(id) == nil }
        // left on this screen, it is xbind's all the same
        addPhone(e)
        e.expect(waits, 15, "it waits")
        e.goHome()
        _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/cancel", json: [:])
        await e.eventually("the session on both, nobody looking", timeout: 60) { try await e.server.several(on: Self.phone).map(\.tiles) == [[Self.first, Self.phone]] }
    }

    /// An xbind that keeps no waits: this screen does, and the session goes on when the turn has ended all the same.
    @MainActor
    func test09AnXbindFromBefore() async throws {
        let e = try E2E(self)
        for s in try await e.server.allSessions() { await e.server.end(s.id) }
        e.app.launchArguments += ["-XbinAppearance", "dark", "-XbinNoRestartWaits", "YES"]
        e.launch()
        e.ensureWorkspace()
        let id = try await working(e, after: "remember the word swede")
        open(e, id)
        XCTAssertTrue(e.containing("stalling").waitForExistence(timeout: 30), "a turn at work")
        addPhone(e)
        let waits = e.element("agent-tiles-pending")
        e.expect(waits, 15, "it waits")
        let asked = try await e.server.waits(id)
        XCTAssertNil(asked, "xbind wasn't asked to keep it")
        _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/cancel", json: [:])
        e.expect(button(e, "session-tiles"), 60, "on two tiles once the turn is over")
        XCTAssertTrue(e.until(20) { !e.element("agent-restarting").exists && e.containing("swede").exists }, "with its conversation")
    }

    /// Restarted elsewhere while its reader is up in the conversation: the screen goes on, what they read stays where it
    /// is, what they opened stays open, and the words in the box are theirs.
    @MainActor
    func test03ARestartElsewhereKeepsThePlace() async throws {
        let e = try await world("light")
        let id = try await e.server.startAgent(cwd: Self.first)
        try await e.server.prompt(id, "long 24")
        let said = try await e.server.waitForTurn(id, 1, timeout: 90)
        XCTAssertTrue(said, "a long conversation")
        open(e, id)
        XCTAssertTrue(e.containing("done: 24 units").waitForExistence(timeout: 40), "its end")
        let input = e.agentComposer()
        input.tap()
        input.typeText("not yet")
        let window = e.app.windows.firstMatch.frame
        for _ in 0..<6 { e.drag(by: 420) }
        let at = try XCTUnwrap(e.topUnit(in: window), "a unit on screen, up in the conversation")
        XCTAssertLessThan(at.number, 23)
        XCTAssertTrue(e.until(10) { e.windowState.contains("following false") }, "the reader is up in it: \(e.windowState)")
        e.shot("goeson-03-reading-light")
        _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/restart", json: ["tiles": [Self.first, Self.phone]])
        e.expect(button(e, "session-tiles"), 60, "it goes on, on two tiles")
        XCTAssertTrue(e.until(30) { !e.element("agent-restarting").exists }, "it is there")
        let y = try XCTUnwrap(e.unitY(at.number), "what they read is still there")
        XCTAssertLessThan(abs(y - at.minY), 24, "…where it was: \(at.minY), now \(y)")
        e.shot("goeson-04-same-place-light")
        XCTAssertEqual(e.agentComposer().value as? String, "not yet")
        XCTAssertFalse(e.element("agent-ended").exists)
        // once more from there, at its end this time: it follows
        let second = try await XCTUnwrapAsync(await e.server.goneOn(id))
        e.sendToAgent(" and so on")
        await e.eventually("it takes what is said", timeout: 30) { try await e.server.said(second).contains { $0.contains("not yet") && $0.contains("and so on") } }
        let end = e.app.buttons["transcript-jump"]
        e.expect(end, 10, "the way back to the end")
        end.tap()
        let last = NSPredicate(format: "label BEGINSWITH 'echo: ' AND label CONTAINS 'and so on'")
        let echo = e.app.staticTexts.matching(last).firstMatch
        XCTAssertTrue(echo.waitForExistence(timeout: 20), "its answer")
        _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(second)/restart", json: ["tiles": [Self.first, Self.phone, "apps/welcome"]])
        XCTAssertTrue(e.until(60) { self.button(e, "session-tiles").label == "3 tiles" }, "on three")
        XCTAssertTrue(e.until(30) { !e.element("agent-restarting").exists && echo.exists }, "at its end")
        // a link to the first of them leads to the one that runs
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        open(e, id)
        e.expect(button(e, "session-tiles"), 60, "the old link")
        XCTAssertEqual(button(e, "session-tiles").label, "3 tiles")
        XCTAssertTrue(echo.waitForExistence(timeout: 30))
    }

    /// In a tile's sessions screen its tab stays, the same one.
    @MainActor
    func test04TheTabStays() async throws {
        let e = try await world("dark")
        let id = try await e.server.startAgent(cwd: Self.first)
        try await e.server.prompt(id, "remember the word radish")
        _ = try await e.server.startAgent(cwd: Self.first)
        e.openLauncher(Self.first)
        e.expect(e.sessionTabs.firstMatch, 30, "their tabs")
        XCTAssertTrue(e.until(20) { e.sessionTabs.count == 2 }, "two")
        e.sessionTabs.element(boundBy: 0).tap()
        XCTAssertTrue(e.containing("radish").waitForExistence(timeout: 30), "the first one's")
        _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/restart", json: ["tiles": [Self.first, Self.phone]])
        e.expect(button(e, "session-tiles"), 60, "it goes on in its tab")
        XCTAssertTrue(e.until(20) { !e.element("agent-restarting").exists && e.containing("radish").exists })
        XCTAssertEqual(e.sessionTabs.count, 2, "no tab more, none ended")
        XCTAssertTrue(e.sessionTabs.element(boundBy: 0).isSelected, "in its place, in front")
        XCTAssertFalse(e.sessionTabs.element(boundBy: 0).label.contains("ended"))
        e.shot("goeson-05-tab-dark")
    }

    /// Its agent lost the conversation (another home, which the question at the press said): one line says that it goes
    /// on from an earlier one, and a press opens that. Needs an xbind with sandboxes.
    @MainActor
    func test05TheEarlierConversation() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let mine = try await server.trustedTile("told")
        addTeardownBlock { await server.drop(mine) }
        let shared = "apps/calendar"
        let asks = try await server.asksHome([shared])
        try XCTSkipUnless(asks == [true], "this xbind asks nobody which home (no --isolate, or answered before)")
        for mode in ["light", "dark"] {
            let e = try await world(mode)
            let id = try await e.server.startAgent(cwd: mine.path)
            try await e.server.prompt(id, "the number is seven")
            let said = try await e.server.waitForTurn(id, 1, timeout: 60)
            XCTAssertTrue(said)
            if mode == "dark" { // (answered in the first round: the restart asks nobody)
                _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/restart", json: ["tiles": [mine.path, shared]])
                open(e, try await XCTUnwrapAsync(await e.server.goneOn(id)))
            } else {
                open(e, id)
                XCTAssertTrue(e.containing("the number is seven").waitForExistence(timeout: 30))
                e.element("More", in: e.app.buttons).tap()
                e.app.buttons["Add tiles"].tap()
                let field = e.app.searchFields.firstMatch
                e.expect(field, 20, "the search")
                field.tap()
                field.typeText("calendar")
                button(e, "add-tile:\(shared)").tap()
                button(e, "add-tiles-add").tap()
                let fresh = button(e, "tiles-home-fresh")
                e.expect(fresh, 20, "which home, asked at the press")
                for _ in 0..<4 where !e.hittableInWindow(fresh) { e.app.swipeUp() }
                fresh.tap()
            }
            let line = button(e, "agent-notice-earlier")
            e.expect(line, 90, "the line that it goes on from an earlier conversation")
            XCTAssertTrue(line.label.hasPrefix("Goes on from the earlier conversation"), line.label)
            e.settled(line)
            e.shot("goeson-06-earlier-\(mode)")
            line.tap()
            e.expect(e.element("agent-history-line"), 30, "the past session, read-only")
            XCTAssertTrue(e.containing("the number is seven").waitForExistence(timeout: 20), "what was said there")
            XCTAssertEqual(e.element("agent-history-line").label, "This conversation went on in a later session")
            e.shot("goeson-07-earlier-open-\(mode)")
            button(e, "agent-history-went-on").tap()
            XCTAssertTrue(e.until(10) { !e.element("agent-history-line").exists && line.exists }, "back in the one it went on as")
            line.tap()
            button(e, "agent-history-done").tap()
            e.app.terminate()
        }
    }

    nonisolated static func page(_ words: String) -> String {
        "<!doctype html><meta name=viewport content='width=device-width'><h1>\(words)</h1><p id=n></p><script>n.textContent='loaded '+Math.floor(performance.timeOrigin)</script>"
    }

    /// A tile whose code changed while the app was in the background shows the new one when it is back; one that didn't
    /// change isn't loaded again.
    @MainActor
    func test06ATileReloadedWhileAway() async throws {
        let e = try await world("light")
        let tile = try await e.server.trustedTile("away")
        addTeardownBlock { await e.server.drop(tile) }
        try await e.server.write(tile.path, "index.html", Self.page("first words"))
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/\(tile.path)")!)
        XCTAssertTrue(e.containing("first words").waitForExistence(timeout: 40), "the tile")
        let stamp = e.app.webViews.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'loaded '")).firstMatch
        e.expect(stamp, 10, "when it was loaded")
        let probe = e.element("events-probe"), was = stamp.label
        XCTAssertTrue(e.until(20) { probe.label == "opens 1 missed 0" }, "its socket: \(probe.label)")
        // away, and nothing changed: the page is the same one
        e.toBackground()
        e.app.activate()
        XCTAssertTrue(e.until(40) { probe.label == "opens 2 missed 0" }, "the socket was closed, and nothing was missed: \(probe.label)")
        XCTAssertFalse(e.until(3) { stamp.exists && stamp.label != was }, "not loaded again: \(stamp.label)")
        // away, and its code changed: the reload went out while the app's socket was closed
        e.toBackground()
        try await e.server.hearsReload(of: tile.path) { [server = e.server] in try await server.write(tile.path, "index.html", Self.page("second words")) }
        e.app.activate()
        XCTAssertTrue(e.containing("second words").waitForExistence(timeout: 40), "the reload it missed")
        XCTAssertTrue(e.until(10) { probe.label == "opens 3 missed 1" }, probe.label)
        XCTAssertTrue(e.until(10) { stamp.exists && stamp.label != was })
        e.shot("goeson-08-reloaded-light")
    }

    /// One of its tiles is deleted: the conversation says so, and stays readable.
    @MainActor
    func test07EndedForATilesSake() async throws {
        for mode in ["light", "dark"] {
            let e = try await world(mode)
            let tile = try await e.server.trustedTile("gone")
            let id = try await e.server.startSeveral([Self.first, tile.path])
            try await e.server.prompt(id, "remember the word leek")
            open(e, id)
            XCTAssertTrue(e.containing("leek").waitForExistence(timeout: 40), "the conversation")
            await e.server.drop(tile)
            e.expect(e.element("agent-ended"), 40, "it has ended")
            let line = e.app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", tile.path)).firstMatch
            e.expect(line, 10, "xbin says for which tile's sake")
            print("xbin-e2e ended: \(line.label)")
            XCTAssertTrue(e.containing("leek").exists, "what was said stays")
            e.shot("goeson-09-tile-gone-\(mode)")
            e.app.terminate()
        }
    }
}

extension XbinGoesOnTests {
    /// The one that is to take its place doesn't start: it says that it is on its way, then why it has ended, and what was
    /// said stays readable. (The scripted agent's next start fails 10 s in, by a file its `run:` leaves.)
    @MainActor
    func test10TheNextOneDoesNotStart() async throws {
        for mode in ["light", "dark"] {
            let e = try await world(mode)
            let id = try await e.server.startAgent(cwd: Self.first)
            try await e.server.prompt(id, "remember the word okra")
            let said = try await e.server.waitForTurn(id, 1, timeout: 60)
            XCTAssertTrue(said)
            try await e.server.prompt(id, "run: mkdir -p \"$HOME/.fakeacp\" && printf '%s' 'fakeacp: this start is the one the test breaks' > \"$HOME/.fakeacp/start-dies\" && echo armed")
            open(e, id)
            XCTAssertTrue(e.containing("run: armed").waitForExistence(timeout: 60), "the next start will fail")
            _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/restart", json: ["tiles": [Self.first, Self.phone]])
            let going = e.element("agent-restarting")
            e.expect(going, 20, "it says that it is on its way")
            XCTAssertTrue(e.containing("okra").exists && e.agentComposer().isEnabled, "what was said stays, and a message can be written")
            e.shot("goeson-11-restarting-\(mode)")
            e.expect(e.element("agent-ended"), 60, "none took its place")
            XCTAssertFalse(going.exists)
            let why = e.element("agent-ended-why")
            XCTAssertTrue(why.exists && why.label.contains("the one the test breaks"), "why: \(why.exists ? why.label : "nothing")")
            XCTAssertTrue(e.containing("okra").exists, "what was said is readable")
            e.shot("goeson-12-did-not-start-\(mode)")
            e.app.terminate()
        }
    }

    /// Another admin stops it: the conversation's end says who did.
    @MainActor
    func test08EndedByAnAdmin() async throws {
        let n = Int.random(in: 100_000...999_999), server = try XCTUnwrap(E2EServer.fromEnvironment())
        let admin = E2EServer(url: server.url, user: "e2estop\(n)", password: "e2e-stop-\(Int.random(in: 100_000...999_999))")
        _ = try await server.send("POST", "/api/xbin/users", json: ["id": admin.user, "name": "Olga", "role": "admin", "password": admin.password])
        addTeardownBlock { await server.removeUser(admin.user) }
        for mode in ["dark", "light"] {
            let e = try await world(mode)
            let id = try await e.server.startSeveral([Self.first, Self.phone])
            try await e.server.prompt(id, "remember the word chard")
            open(e, id)
            XCTAssertTrue(e.containing("chard").waitForExistence(timeout: 40), "the conversation")
            _ = try await admin.send("DELETE", "/api/xbin/term/sessions/\(id)")
            let why = e.element("agent-ended-why")
            e.expect(why, 40, "why it ended")
            XCTAssertEqual(why.label, "Olga, an admin, ended this session.")
            XCTAssertTrue(e.containing("chard").exists, "what was said stays")
            e.shot("goeson-10-by-an-admin-\(mode)")
            e.app.terminate()
        }
    }
}

/// `XCTUnwrap` of an answer awaited.
private func XCTUnwrapAsync<T>(_ v: T?, _ message: String = "", file: StaticString = #filePath, line: UInt = #line) async throws -> T {
    try XCTUnwrap(v, message, file: file, line: line)
}

extension E2EServer {
    struct Waits: Decodable, Sendable {
        struct Signin: Decodable, Sendable { let use: String?; let name: String? }
        let tiles: [String]?
        let signin: Signin?
    }

    struct GoesOnRow: Decodable, Sendable {
        let id: String
        let status: String?
        let was: [String]?
        let restart: Waits?
    }

    private func rows() async throws -> [GoesOnRow] { try JSONDecoder().decode([GoesOnRow].self, from: await send("GET", "/api/xbin/term/sessions")) }

    /// What session `id` waits for at its turn's end, as xbind says it (nil: nothing).
    func waits(_ id: String) async throws -> Waits? { try await rows().first { $0.id == id }?.restart }

    /// The session that `id` was opened again as, once its agent is up.
    func goneOn(_ id: String) async throws -> String? {
        for _ in 0..<120 {
            if let r = try await rows().first(where: { $0.was?.contains(id) == true }), r.status != "starting" { return r.id }
            try await Task.sleep(for: .milliseconds(250))
        }
        return nil
    }

    /// The person's words in session `id`'s log.
    func said(_ id: String) async throws -> [String] {
        let evs = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/term/sessions/\(id)/events?since=0")) as? [String: Any])?["events"] as? [[String: Any]] ?? []
        return evs.compactMap { e in
            guard e["type"] as? String == "message.delta", let d = e["data"] as? [String: Any], d["role"] as? String == "user" else { return nil }
            return d["text"] as? String
        }
    }

    /// A tile's file written as the web's editor writes it, over what is there.
    func write(_ tile: String, _ file: String, _ text: String) async throws {
        let q = tile.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? tile, path = "/api/xbin/code/file?component=\(q)&file=\(file)"
        let now = try? JSONSerialization.jsonObject(with: await send("GET", path)) as? [String: Any]
        _ = try await send("PUT", path, json: ["content": text, "base": now?["rev"] as? String ?? ""])
    }

    /// Does `act` and waits until every socket was told that `tile` reloads.
    func hearsReload(of tile: String, _ act: @Sendable () async throws -> Void) async throws {
        var c = try XCTUnwrap(URLComponents(string: address))
        c.scheme = c.scheme == "https" ? "wss" : "ws"
        c.path = "/ws/events"
        var r = URLRequest(url: try XCTUnwrap(c.url))
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        let ws = URLSession.shared.webSocketTask(with: r)
        ws.resume()
        defer { ws.cancel(with: .goingAway, reason: nil) }
        try await withCheckedThrowingContinuation { (k: CheckedContinuation<Void, any Error>) in // (it is open: nothing after this is missed)
            ws.sendPing { e in if let e { k.resume(throwing: e) } else { k.resume() } }
        }
        try await act()
        let deadline = Date().addingTimeInterval(30)
        while Date() < deadline {
            guard case .string(let s) = try await ws.receive(), let o = try? JSONSerialization.jsonObject(with: Data(s.utf8)) as? [String: Any] else { continue }
            if o["type"] as? String == "reload", o["component"] as? String == tile { return }
        }
        throw Failure(description: "no reload of \(tile)")
    }
}
