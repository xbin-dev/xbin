import XCTest

/// The agent template's sandboxes and their terminals in its native view,
/// against apps/boxes: the view over a fake backend with sandboxes of every
/// state (builtin-templates/agent/test/sandboxes-seed.mjs), whose terminals
/// are real ones — a shell on the tile's own WebSocket (native/ios/scripts/
/// testdata/e2e-tiles/boxes).
///
/// - test01: a terminal has the screen to itself: the caret in it and the
///   keyboard up as it comes, its keys on the keyboard, typed into with both;
///   a second shell under a line of their names; Back leaves them running.
/// - test02: the sandboxes: each with how it is; an idle one stopped at once
///   and brought back, a busy one that asks first.
final class XbinAgentSandboxesTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func open() async throws -> E2E {
        let e = try E2E(self)
        guard try await e.server.components().contains("apps/boxes") else { throw XCTSkip("no apps/boxes on this xbind (e2e-xbind.sh makes it with node)") }
        _ = try await e.server.send("GET", "/api/apps/boxes/said") // its backend is built on the first call
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/boxes#c=1")!)
        e.expect(e.containing("They pass, all 41."), 60, "the conversation")
        return e
    }

    @MainActor private func button(_ e: E2E, _ label: String) -> XCUIElement { e.app.buttons[label].firstMatch }

    private struct Shell: Decodable {
        let tab: String, said: String, cols: Int, rows: Int, open: Bool
    }

    /// What the shells said, by the tile's backend: a command's own words hold no answer of its (`one-$((40+2))`).
    @MainActor
    private func shells(_ e: E2E) async throws -> [Shell] {
        try JSONDecoder().decode([Shell].self, from: await e.server.send("GET", "/api/apps/boxes/said"))
    }

    // MARK: tests

    @MainActor
    func test01ATerminalHasTheScreen() async throws {
        let e = try await open(), before = Set(try await shells(e).map(\.tab))
        func mine() async throws -> [Shell] { try await shells(e).filter { !before.contains($0.tab) } }
        e.agentDetails("Sandbox, api") // (the message box behind the sheet has a "Sandbox: api" of its own)
        let way = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Terminal")).firstMatch
        e.expect(way, 15, "the sandbox it works in")
        for _ in 0..<4 where !e.hittableInWindow(way) { e.app.swipeUp(velocity: .slow) }
        e.shot("boxes-01-here")
        way.tap()

        // it fills what the bar and the keyboard leave, and is written in where it is
        let term = e.app.descendants(matching: .any).matching(identifier: "tile-terminal").firstMatch
        e.expect(term, 15, "the terminal")
        XCTAssertTrue(e.until(15) { e.softKeyboard() != nil }, "the keyboard is up by itself")
        e.keyRowAboveKeyboard()
        await e.eventually("a prompt", timeout: 20) { try await mine().first?.said.contains("api $ ") == true }
        // under the lowest bar over it and as wide as its place: a phone's screen; on an iPad the column beside the list,
        // which has the tile's bar under the app's
        let window = e.app.windows.firstMatch.frame, at = term.frame
        let bars: [CGRect] = e.app.navigationBars.allElementsBoundByIndex.map { $0.frame }.filter { $0.minX < at.midX && $0.maxX > at.midX }
        let bar: CGFloat = bars.map { $0.maxY }.max() ?? 0
        XCTAssertGreaterThan(bar, 0, "a bar over it: \(bars)")
        XCTAssertLessThan(at.minY, bar + 24, "from right under the bar: \(at), \(bars)")
        XCTAssertGreaterThan(at.maxX, window.maxX - 10, "to the edge, but for a hair (4 pt): \(at)")
        if !e.isPad { XCTAssertGreaterThan(at.width, window.width - 10, "from edge to edge: \(at)") }
        e.app.typeText("echo one-$((40+2))\n")
        await e.eventually("the shell's answer", timeout: 10) { try await mine().first?.said.contains("one-42") == true }
        e.shot("boxes-02-terminal")

        // the keys row: ↑ has the last command back, ctrl then c leaves one that waits, tab completes
        e.app.typeText("clear\n")
        button(e, "Up arrow").tap()
        button(e, "Up arrow").tap()
        e.app.typeText("\n")
        await e.eventually("↑ ↑ and Return ran it again", timeout: 10) { try await (mine().first?.said ?? "").components(separatedBy: "one-42").count == 3 }
        e.app.typeText("sleep 600\n")
        button(e, "Control, sticky").tap()
        e.app.typeText("c")
        e.app.typeText("echo left-$?\n")
        await e.eventually("ctrl c ended it", timeout: 10) { try await mine().first?.said.contains("left-130") == true }
        e.app.typeText("echo /etc/hostn")
        button(e, "Tab").tap()
        e.app.typeText("\n")
        await e.eventually("tab completed the name", timeout: 10) { try await (mine().first?.said ?? "").components(separatedBy: "/etc/hostname").count >= 3 }
        e.shot("boxes-03-keys")

        // the shell knows how wide and high it is drawn, less what the keyboard covers
        let sized = try await mine()[0]
        XCTAssertTrue((30...80).contains(sized.cols) || e.isPad, "columns: \(sized.cols)")
        XCTAssertGreaterThan(sized.rows, 12, "rows over the keyboard")
        e.app.typeText("for i in $(seq 60); do echo line-$i; done\n")
        await e.eventually("sixty lines", timeout: 10) { try await mine().first?.said.contains("line-60") == true }
        _ = e.until(1) { false }
        e.shot("boxes-04-scrolled")

        // another beside it: a line of their names, each its own
        button(e, "New shell").tap()
        let second = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "api 2")).firstMatch
        e.expect(second, 10, "their names")
        await e.eventually("two shells", timeout: 20) { try await mine().filter { $0.said.contains("api $ ") }.count == 2 }
        XCTAssertTrue(e.until(15) { e.softKeyboard() != nil }, "the new one has the keyboard")
        e.app.typeText("echo in-$((1+1))-second\n")
        await e.eventually("typed into the one that is shown", timeout: 10) {
            let s = try await mine().filter { $0.said.contains("in-2-second") }
            return s.count == 1 && !s[0].said.contains("one-42")
        }
        e.shot("boxes-05-two")

        // Back leaves them running, and they are there again
        e.navBack()?.tap()
        e.expect(way, 10, "back at the sandbox")
        XCTAssertTrue(e.until(10) { e.softKeyboard() == nil }, "the keyboard went with it")
        await e.eventually("no page at either", timeout: 10) { try await mine().allSatisfy { !$0.open } }
        XCTAssertTrue(way.label.contains("2 open"), "said where they are: \(way.label)")
        e.shot("boxes-06-left")
        way.tap()
        e.expect(second, 10, "Terminal goes back to them")
        await e.eventually("no third shell", timeout: 15) { let all = try await mine(); return all.count == 2 && all.contains { $0.open } }
        e.navBack()?.tap()
        e.expect(way, 10, "the sandbox again")
        e.navBack()?.tap()
        e.expect(e.containing("They pass, all 41."), 10, "the conversation")
        e.agentDetails("Terminals 2")
        e.expect(second, 10, "both names")
        await e.eventually("the shell it was, its page back", timeout: 15) { try await mine().contains { $0.said.contains("in-2-second") && $0.open } }
        _ = e.until(1) { false }
        e.shot("boxes-07-again")
    }

    @MainActor
    func test02Sandboxes() async throws {
        let e = try await open()
        e.agentDetails("Sandbox, api") // (the message box behind the sheet has a "Sandbox: api" of its own)
        let every = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "All sandboxes")).firstMatch
        e.expect(e.app.navigationBars["api"], 15, "the sandbox it works in")
        // (the last row: made once it is near the screen)
        for _ in 0..<8 where !e.hittableInWindow(every) { e.app.swipeUp(velocity: .slow) }
        e.expect(every, 5, "the way to all of them")
        every.tap()
        e.expect(e.app.navigationBars["Sandboxes"], 10, "Sandboxes")
        let api = e.agentRow("api"), web = e.agentRow("web")
        e.expect(api, 10, "one of them")
        XCTAssertTrue(web.exists, "the others")
        e.shot("boxes-10-list")
        web.tap()
        e.expect(e.app.navigationBars["web"], 10, "one opened")
        _ = e.until(1) { false }
        e.shot("boxes-11-one")
        // nothing works in it: it stops at once, with a way back
        let start = button(e, "Start"), stops = e.app.buttons.matching(NSPredicate(format: "label == %@", "Stop"))
        stops.firstMatch.tap()
        e.expect(start, 15, "stopped: it can be started")
        e.expect(button(e, "Undo"), 5, "and at once taken back")
        e.shot("boxes-12-stopped")
        button(e, "Undo").tap()
        XCTAssertTrue(e.until(15) { stops.count == 1 && !start.exists }, "it runs again")

        // something works in this one: it asks, where the button was (the system's question grows out of it: one Stop)
        e.navBack()?.tap()
        e.expect(api, 10, "the list")
        api.tap()
        e.expect(e.app.navigationBars["api"], 10, "the busy one")
        stops.firstMatch.tap()
        let asks = e.app.staticTexts["Stop api?"]
        let asked = asks.waitForExistence(timeout: 10)
        e.shot("boxes-13-asked")
        XCTAssertTrue(asked, "it asks first")
        XCTAssertFalse(start.exists, "and nothing is stopped yet")
        stops.allElementsBoundByIndex.last { $0.isHittable }?.tap()
        e.expect(start, 15, "stopped")
        e.shot("boxes-14-stopped")
    }
}
