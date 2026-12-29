import XCTest

/// A session on several tiles (docs/protocol/agents.md §Sessions on several
/// tiles), end to end against the e2e xbind and its scripted agent: started
/// on three from the launcher, its tiles' list, a row under the others, one
/// more tile added to a running one, resumed and cleared with its tiles.
final class XbinSeveralTilesTests: XCTestCase {
    static let first = "apps/wide", phone = "apps/phone", welcome = "apps/welcome", things = "apps/things"
    static let three = [first, phone, welcome]

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// `line` for the scripted agent: a line more in a file of each of `tiles`.
    static func writes(_ tiles: [String], _ file: String = "note.txt") -> String {
        "run: " + work(tiles, file)
    }
    static func work(_ tiles: [String], _ file: String = "note.txt") -> String {
        tiles.map { "echo $RANDOM >> ../../\($0)/\(file)" }.joined(separator: "; ")
    }

    @MainActor
    private func clean(_ server: E2EServer) async throws {
        for t in Self.three + [Self.things] { for s in try await server.sessions(cwd: t) { await server.end(s.id) } }
    }

    @MainActor
    private func start(_ e: E2E, _ mode: String) {
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
    }

    @MainActor
    private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// Ticks `tile`, found by the search.
    @MainActor
    private func tick(_ e: E2E, _ tile: String, search: String? = nil) {
        e.expect(e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'add-tile:'")).firstMatch, 20, "the list")
        if let search {
            let field = e.app.searchFields.firstMatch
            field.tap()
            field.typeText(search)
        }
        let row = button(e, "add-tile:\(tile)")
        for _ in 0..<12 where !e.hittableInWindow(row) { e.app.swipeUp(velocity: .slow) } // (a list makes its rows once they are scrolled to)
        e.expect(row, 5, "\(tile) in the list")
        row.tap()
        XCTAssertTrue(e.until(5) { row.isSelected }, "\(tile) ticked")
    }

    /// "Add tiles" on the launcher, the agent started on all three, what it
    /// did in each, its list, a press to a tile.
    @MainActor
    func test01StartOnThree() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await clean(e.server)
            start(e, mode)
            e.openLauncher(Self.first)
            e.expect(e.launcherBox("Agent"), 30, "the launcher")
            XCTAssertTrue(e.containing("Start a session in \(Self.first)").exists, "one tile: its path")
            e.shot("severaltiles-01-launcher-\(mode)")
            button(e, "launcher-add-tiles").tap()
            e.expect(e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH 'add-tile:'")).firstMatch, 20, "the list")
            XCTAssertFalse(button(e, "add-tile:\(Self.first)").exists, "without the tile one starts from")
            e.shot("severaltiles-02-list-\(mode)")
            tick(e, Self.phone, search: "phone")
            e.shot("severaltiles-03-search-\(mode)")
            e.app.searchFields.firstMatch.buttons["Clear text"].tap()
            tick(e, Self.welcome)
            XCTAssertTrue(e.element("3 tiles", in: e.app.navigationBars.staticTexts).exists, "the list's count")
            e.shot("severaltiles-04-ticked-\(mode)")
            button(e, "add-tiles-done").tap()
            XCTAssertTrue(e.containing("Start a session in wide and 2 more").waitForExistence(timeout: 10), "the heading says them")
            for t in Self.three { XCTAssertTrue(e.element("launcher-tile:\(t)").exists, "\(t)'s chip") }
            e.shot("severaltiles-05-launcher-three-\(mode)")
            e.launcherBox("Agent").tap()

            let tab = e.sessionTabs.matching(NSPredicate(format: "label BEGINSWITH %@", "wide and 2 more")).firstMatch
            e.expect(tab, 30, "its tab, named by its tiles")
            // (a tab is up while its session opens: xbind lists it once it has)
            await e.eventually("the session is listed", timeout: 40) { try await !e.server.several(on: Self.phone).isEmpty }
            let ids = try await e.server.several(on: Self.phone)
            XCTAssertEqual(ids.map(\.tiles), [Self.three], "one session, on the three")
            let head = button(e, "session-tiles")
            e.expect(head, 20, "its tiles' icons at its head")
            XCTAssertEqual(head.label, "3 tiles")
            e.sendToAgent(Self.writes(Self.three))
            XCTAssertTrue(e.containing("This turn changed 3 files in 3 tiles").waitForExistence(timeout: 60), "what the turn changed, and in how many")
            e.shot("severaltiles-06-session-\(mode)")
            e.containing("This turn changed 3 files in 3 tiles").tap()
            e.expect(button(e, "review-file:\(Self.phone)/note.txt"), 10, "each file with its tile")
            e.shot("severaltiles-07-changes-\(mode)")
            button(e, "review-file:\(Self.phone)/note.txt").tap()
            e.expect(e.element("tile-tag:\(Self.phone)"), 10, "the review says the tile")
            e.shot("severaltiles-08-review-\(mode)")
            e.tapSheetDone()

            head.tap()
            for t in Self.three {
                let row = button(e, "session-tile:\(t)")
                e.expect(row, 15, "\(t) in the session's list")
                XCTAssertTrue(e.until(10) { row.label.contains("1 line added") }, "what it changed there: \(row.label)")
            }
            e.shot("severaltiles-09-list-of-tiles-\(mode)")
            button(e, "session-tile:\(Self.phone)").tap()
            XCTAssertTrue(e.app.webViews.firstMatch.waitForExistence(timeout: 30), "a press opens the tile")
            try await clean(e.server)
            e.app.terminate()
        }
    }

    /// In its other tiles: the strip on the tile, the badge, a row on the
    /// launcher — and a press opens it.
    @MainActor
    func test02UnderAnotherTile() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await clean(e.server)
            let id = try await e.server.startSeveral(Self.three)
            try await e.server.prompt(id, "stall here")
            start(e, mode)
            e.openTile(Self.phone)
            let strip = e.element("agent-note")
            e.expect(strip, 30, "the strip on another of its tiles")
            XCTAssertTrue(e.containing("works here and on 2 more tiles").waitForExistence(timeout: 10), "it says it isn't this tile alone")
            e.shot("severaltiles-10-strip-\(mode)")
            button(e, "agent-note-open").tap()
            e.expect(button(e, "session-tiles"), 30, "Open shows the session")
            _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/cancel", json: [:])
            e.app.terminate()

            let again = try E2E(self)
            start(again, mode)
            again.openLauncher(Self.phone)
            let row = button(again, "launcher-running:\(id)")
            again.expect(row, 30, "its row in the other tile's launcher")
            XCTAssertTrue(row.label.contains("3 tiles"), "the row: \(row.label)")
            again.shot("severaltiles-11-row-\(mode)")
            row.tap()
            again.expect(again.sessionTabs.firstMatch, 20, "its tab, in its first tile's screen")
            again.expect(button(again, "session-tiles"), 20, "the session")
            try await clean(again.server)
            again.app.terminate()
        }
    }

    /// A running session on one tile gets another: opened again with its
    /// conversation; while a turn runs it waits for the end — or stops it,
    /// once the person says so.
    @MainActor
    func test03AddATile() async throws {
        let e = try E2E(self)
        try await clean(e.server)
        let id = try await e.server.startAgent(cwd: Self.first)
        try await e.server.prompt(id, "remember the word turnip")
        start(e, "dark")
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        XCTAssertTrue(e.containing("turnip").waitForExistence(timeout: 30), "the conversation")
        XCTAssertFalse(button(e, "session-tiles").exists, "one tile: nothing about tiles at its head")
        try await e.server.prompt(id, "stall here") // (a turn that lasts until it is stopped)
        XCTAssertTrue(e.containing("stalling").waitForExistence(timeout: 20), "a turn at work")
        e.element("More", in: e.app.buttons).tap()
        e.app.buttons["Add tiles"].tap()
        tick(e, Self.phone)
        e.shot("severaltiles-12-add-dark")
        button(e, "add-tiles-add").tap()
        let waits = e.element("agent-tiles-pending")
        e.expect(waits, 15, "it waits for the turn's end")
        XCTAssertEqual(waits.label, "Restarts on 2 tiles when this turn ends")
        XCTAssertFalse(button(e, "session-tiles").exists, "nothing ended meanwhile")
        e.shot("severaltiles-12b-waits-dark")
        _ = try await e.server.send("POST", "/api/xbin/term/sessions/\(id)/cancel", json: [:])
        e.expect(button(e, "session-tiles"), 60, "the session on two tiles")
        XCTAssertEqual(button(e, "session-tiles").label, "2 tiles")
        XCTAssertTrue(e.containing("turnip").waitForExistence(timeout: 30), "…with its conversation")
        e.shot("severaltiles-13-added-dark")
        let now = try await e.server.several(on: Self.phone)
        XCTAssertEqual(now.map(\.tiles), [[Self.first, Self.phone]])
        XCTAssertFalse(now.contains { $0.id == id }, "in the old one's place")
        // the next one now: the turn is stopped for it, after a yes
        let second = try XCTUnwrap(now.first?.id)
        try await e.server.prompt(second, "stall here")
        XCTAssertTrue(e.containing("stalling").waitForExistence(timeout: 20), "a turn at work")
        button(e, "session-tiles").tap()
        button(e, "session-tiles-add").tap()
        tick(e, Self.welcome)
        button(e, "add-tiles-add").tap()
        button(e, "agent-tiles-now").tap()
        let yes = e.app.alerts.buttons["Stop and restart"]
        e.expect(yes, 10, "it says what is lost")
        e.shot("severaltiles-12c-now-dark")
        yes.tap()
        await e.eventually("the session on three", timeout: 60) { try await e.server.several(on: Self.phone).map(\.tiles) == [[Self.first, Self.phone, Self.welcome]] }
        XCTAssertTrue(e.until(20) { self.button(e, "session-tiles").label == "3 tiles" })
        try await clean(e.server)
    }

    /// Ended and resumed, then cleared: on its three tiles both times.
    @MainActor
    func test04ResumeAndClear() async throws {
        let e = try E2E(self)
        try await clean(e.server)
        let id = try await e.server.startSeveral(Self.three)
        try await e.server.prompt(id, "remember the word parsnip")
        _ = try await e.server.waitForTurn(id, 1, timeout: 30)
        await e.server.end(id)
        start(e, "light")
        e.openLauncher(Self.phone)
        XCTAssertTrue(e.containing("3 tiles").waitForExistence(timeout: 30), "the past session, under another of its tiles")
        e.shot("severaltiles-14-recent-light")
        e.app.buttons["Resume"].firstMatch.tap()
        e.expect(button(e, "session-tiles"), 60, "resumed")
        XCTAssertEqual(button(e, "session-tiles").label, "3 tiles")
        await e.eventually("a session on the three", timeout: 20) { try await e.server.several(on: Self.phone).map(\.tiles) == [Self.three] }
        let resumed = try await e.server.several(on: Self.phone).map(\.id)
        e.sendToAgent("/clear")
        await e.eventually("another in its place, on the same tiles", timeout: 60) {
            let s = try await e.server.several(on: Self.phone)
            return s.map(\.tiles) == [Self.three] && s.map(\.id) != resumed
        }
        XCTAssertTrue(e.until(20) { self.button(e, "session-tiles").label == "3 tiles" }, "and its head says so")
        try await clean(e.server)
    }

    /// A terminal on two tiles: its icons over it, more added after a yes.
    @MainActor
    func test05ATerminal() async throws {
        let e = try E2E(self)
        try await clean(e.server)
        start(e, "dark")
        e.openLauncher(Self.first)
        button(e, "launcher-add-tiles").tap()
        tick(e, Self.phone)
        button(e, "add-tiles-done").tap()
        e.launcherBox("Terminal").tap()
        e.expect(button(e, "session-tiles"), 30, "the terminal's tiles")
        await e.eventually("a shell on two tiles", timeout: 20) {
            try await e.server.several(on: Self.phone).map { "\($0.kind ?? "") \($0.tiles?.count ?? 0)" } == ["shell 2"]
        }
        e.shot("severaltiles-15-terminal-dark")
        button(e, "session-tiles").tap()
        e.expect(button(e, "session-tile:\(Self.phone)"), 15, "its list")
        e.shot("severaltiles-16-terminal-list-dark")
        button(e, "session-tiles-add").tap()
        tick(e, Self.welcome)
        button(e, "add-tiles-add").tap()
        let yes = e.app.buttons["Restart the session"]
        e.expect(yes, 10, "it asks first: a shell has no conversation to come back to")
        e.shot("severaltiles-17-terminal-restart-dark")
        yes.tap()
        await e.eventually("a shell on three", timeout: 30) { try await e.server.several(on: Self.phone).map(\.tiles) == [Self.three] }
        XCTAssertTrue(e.until(20) { self.button(e, "session-tiles").label == "3 tiles" })
        try await clean(e.server)
    }
}

extension XbinSeveralTilesTests {
    /// What it asks and what it looked at say which of its tiles they are about.
    @MainActor
    func test07AsksAndPictures() async throws {
        let e = try E2E(self)
        try await clean(e.server)
        let id = try await e.server.startSeveral(Self.three)
        try await e.server.prompt(id, "perm-edit")
        start(e, "light")
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        e.expect(e.app.buttons["Reject"], 30, "the edit's card")
        XCTAssertTrue(e.element("tile-tag:\(Self.first)").exists, "the tile it is about")
        e.shot("severaltiles-20-permission-light")
        e.app.buttons["Reject"].tap()
        _ = try await e.server.waitForTurn(id, 1, timeout: 30)
        try await e.server.prompt(id, "media")
        _ = try await e.server.waitForTurn(id, 2, timeout: 30)
        e.element("More", in: e.app.buttons).tap()
        button(e, "recent-media").tap()
        let item = e.app.buttons.matching(identifier: "media-item:shots/board-before.png").firstMatch
        e.expect(item, 20, "a picture, by its path in the tile")
        XCTAssertTrue(item.label.hasSuffix(", in wide"), "and the tile, said: \(item.label)")
        e.shot("severaltiles-21-media-light")
        item.tap()
        XCTAssertTrue(e.until(10) { e.containing("wide, PNG, 1600").exists }, "the large view's facts begin with the tile")
        e.shot("severaltiles-22-picture-light")
        button(e, "media-large-done").tap()
        try await clean(e.server)
    }

    /// Tiles others can change (or could): which home, asked once for all of
    /// them. Needs an xbind with sandboxes (XBIN_E2E_XBIND_ARGS="--isolate
    /// --rootfs …"); without them every home is the person's own and nobody
    /// is asked.
    @MainActor
    func test06WhichHome() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let asks = try await server.asksHome([Self.first, Self.phone, Self.things, Self.welcome])
        try XCTSkipUnless(asks == [true, true, true, true], "this xbind asks nobody which home (no --isolate, or answered before): \(asks)")
        for (mode, tiles, id) in [("light", [Self.first, Self.phone], "tiles-home-fresh"), ("dark", [Self.things, Self.welcome], "tiles-home-trust")] {
            let e = try E2E(self)
            try await clean(e.server)
            start(e, mode)
            e.openLauncher(tiles[0])
            button(e, "launcher-add-tiles").tap()
            tick(e, tiles[1])
            button(e, "add-tiles-done").tap()
            e.launcherBox("Terminal").tap()
            e.expect(button(e, "tiles-home-fresh"), 20, "the question")
            for t in tiles { XCTAssertTrue(e.element("tiles-home-tile:\(t)").exists, "\(t) in it") }
            let none = try await e.server.several(on: tiles[1])
            XCTAssertTrue(none.isEmpty, "nothing starts before the answer")
            e.shot("severaltiles-18-home-\(mode)")
            let answer = button(e, id)
            for _ in 0..<4 where !e.hittableInWindow(answer) { e.app.swipeUp() }
            e.shot("severaltiles-19-home-answers-\(mode)")
            XCTAssertTrue(e.until(10) { answer.isEnabled }, "armed")
            answer.tap()
            e.expect(button(e, "session-tiles"), 40, "the terminal on both")
            // (the tiles' line is up while the session opens: its home is read once xbind lists it)
            await e.eventually("the terminal is listed", timeout: 40) { try await !e.server.homes(on: tiles[1]).isEmpty }
            let homes = try await e.server.homes(on: tiles[1])
            XCTAssertEqual(homes, [id == "tiles-home-fresh" ? "fresh" : "own"], "on the home that was chosen")
            let left = try await e.server.asksHome(tiles)
            XCTAssertEqual(left, [false, false], "answered for each of them")
            try await clean(e.server)
            e.app.terminate()
        }
    }
}

extension E2EServer {
    /// Whether a session of the account's on each of `tiles` waits for the answer which home.
    func asksHome(_ tiles: [String]) async throws -> [Bool] {
        var out: [Bool] = []
        for t in tiles {
            let q = t.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? t
            let j = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/signins/home?tile=\(q)")) as? [String: Any]
            out.append((j?["home"] as? [String: Any])?["ask"] as? Bool ?? false)
        }
        return out
    }

    /// The homes of the sessions on several tiles that have `tile`.
    func homes(on tile: String) async throws -> [String] {
        let q = tile.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? tile
        let rows = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/term/sessions?cwd=\(q)&several=1")) as? [[String: Any]] ?? []
        return rows.filter { ($0["tiles"] as? [String])?.count ?? 0 > 1 }.compactMap { ($0["home"] as? [String: Any])?["mode"] as? String }
    }

    struct SeveralSession: Decodable, Sendable {
        let id: String
        let cwd: String?
        let kind: String?
        let tiles: [String]?
    }

    /// The sessions on `tile` that have several (`several=1`).
    func several(on tile: String) async throws -> [SeveralSession] {
        let q = tile.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? tile
        return try JSONDecoder().decode([SeveralSession].self, from: await send("GET", "/api/xbin/term/sessions?cwd=\(q)&several=1")).filter { ($0.tiles?.count ?? 0) > 1 }
    }

    /// A session of the scripted agent on `tiles`, the first first.
    /// (`mode` "yolo": it asks nobody before a step).
    func startSeveral(_ tiles: [String], mode: String = "") async throws -> String {
        var body: [String: Any] = ["kind": "agent", "cwd": tiles[0], "tiles": tiles, "provider": "fake"]
        if !mode.isEmpty { body["mode"] = mode }
        let d = try await send("POST", "/api/xbin/term/sessions", json: body)
        let o = try JSONSerialization.jsonObject(with: d) as? [String: Any]
        return try XCTUnwrap(o?["id"] as? String, "the new session's id")
    }
}
