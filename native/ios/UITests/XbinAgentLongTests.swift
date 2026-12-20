import XCTest

/// A long agent conversation (D130, E3) on a simulator against the e2e
/// xbind: the Agent screen opens on the tail page, loads older pages as the
/// reader scrolls up without moving what they read, unloads what is far
/// below, and the "↓ N new — jump to latest" pill brings them back to the
/// newest. The fake agent's `long N` writes N units (a markdown message and
/// an edit card each, a thought every tenth): 300 units ≈ 630 rows. Small
/// pages and a small unload margin (Debug launch arguments) make it cross
/// pages and unload within a few screens.
final class XbinAgentLongTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    func testLongTranscriptHoldsItsPlace() async throws {
        let e = try E2E(self)
        let id = try await e.server.startAgent(cwd: "apps/welcome")
        try await e.server.prompt(id, "long 300")
        let done = try await e.server.waitForTurnEnd(id, timeout: 120)
        XCTAssertTrue(done, "the fake agent wrote its 300 units")

        // pages of 30 events (about ten units), 30 rows kept beyond the screen
        e.app.launchArguments += ["-XbinAgentPageLimit", "30", "-XbinAgentKeepMargin", "30"]
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        let last = e.containing("done: 300 units")
        XCTAssertTrue(last.waitForExistence(timeout: 40), "the tail: the agent's last line")
        e.shot("agent-long-tail")

        // Up, a drag at a time with no fling: every drag moves the text under
        // the finger by the drag and no more, pages loading above or not.
        let window = e.app.windows.firstMatch.frame
        let step = (window.height * 0.4).rounded()
        var lowest = 300
        var drags = 0
        var jumps: [String] = []
        while lowest > 270, drags < 45 {
            guard let anchor = e.topUnit(in: window) else {
                // a tall card fills the screen: move on
                e.drag(by: step)
                drags += 1
                continue
            }
            let before = anchor.minY
            e.drag(by: step)
            drags += 1
            let after = e.unitY(anchor.number) ?? .infinity
            if abs(after - before - step) > 40 { jumps.append("Unit \(anchor.number): moved \(after - before) for a \(step) pt drag") }
            // pages land (and far ones unload) once the list is at rest: that
            // must not move it either
            _ = e.until(1.2) { false }
            let rest = e.unitY(anchor.number) ?? .infinity
            if abs(rest - after) > 2 { jumps.append("Unit \(anchor.number): moved \(rest - after) at rest") }
            print("xbin-e2e: drag \(drags): Unit \(anchor.number) \(before) → \(after) → \(rest)")
            lowest = min(lowest, e.topUnit(in: window)?.number ?? lowest)
            if drags == 6 { e.shot("agent-long-mid-scroll") }
        }
        e.shot("agent-long-older")
        print("xbin-e2e: window up there: \(e.windowState)")
        XCTAssertTrue(jumps.isEmpty, "the transcript jumped:\n" + jumps.joined(separator: "\n"))
        XCTAssertTrue(lowest <= 270, "older pages loaded as the reader scrolled up (\(drags) drags reached unit \(lowest))")

        // News while the reader is up there: the pill counts it, and it
        // brings the reader down to it.
        try await e.server.prompt(id, "hello pill")
        let pill = e.app.buttons["transcript-jump"]
        let counted = e.until(30) { pill.exists && pill.label.contains("new") }
        print("xbin-e2e: window after the news: \(e.windowState)")
        e.shot("agent-long-pill")
        XCTAssertTrue(counted, "the jump-to-latest pill counts the news (\(pill.exists ? pill.label : "none"); \(e.windowState))")
        pill.tap()
        let echo = e.containing("echo: hello pill")
        XCTAssertTrue(echo.waitForExistence(timeout: 30), "the newest rows after the jump")
        XCTAssertTrue(e.until(10) { echo.isHittable || echo.frame.maxY <= window.maxY }, "…on screen: \(echo.frame)")
        XCTAssertTrue(pill.waitForNonExistence(timeout: 10), "the pill goes at the bottom")
        e.shot("agent-long-latest")
        await e.server.end(id)
    }
}

extension XbinAgentLongTests {
    /// A long first page with more above it, then the older page landing
    /// at once: the shape that drew nothing on a phone (#73's second commit
    /// read on a 2026-12-20 run, xbind's tail page then oversized). Made
    /// directly: the turn written and the server's tail page back to its
    /// size (a `limit=30` page of at most 40 events — no snapshot mark held
    /// open), then a first page of 700 events (Debug's
    /// -XbinAgentFirstPageLimit; about 470 rows, older true) and older pages
    /// of 30 — the first lands at once, with more above. The tail must be
    /// drawn.
    @MainActor
    func test03BigFirstPageThenAnOlderPage() async throws {
        let e = try E2E(self)
        let id = try await e.server.startAgent(cwd: "apps/welcome")
        try await e.server.prompt(id, "long 300")
        let done = try await e.server.waitForTurnEnd(id, timeout: 120)
        XCTAssertTrue(done, "the fake agent wrote its 300 units")
        let small = try await e.server.waitForSmallTail(id, limit: 30, atMost: 40, timeout: 90)
        XCTAssertTrue(small, "the server's tail page back to its size")

        e.app.launchArguments += ["-XbinAgentFirstPageLimit", "700", "-XbinAgentPageLimit", "30", "-XbinAgentKeepMargin", "30"]
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        let last = e.containing("done: 300 units")
        let drawn = last.waitForExistence(timeout: 40)
        print("xbin-e2e: big first page: drawn \(drawn); \(e.windowState)")
        e.shot("agent-long-big-first-page")
        XCTAssertTrue(drawn, "the tail drawn under a long first page and an older one (\(e.windowState))")
        await e.server.end(id)
    }

    /// D371: on an xbind whose ring holds a few dozen events (the e2e xbind
    /// started with XBIN_TEST_AGENT_RING=80; skipped where the ring holds the
    /// whole session), a long session's start is past the ring: flings up
    /// reach its first message from the session's kept log, every page
    /// above the ring arriving through the same page read; the loading row
    /// says the web's words while one is on its way; no "log limit" line is
    /// ever drawn (the log is kept), and the first message stays put once
    /// reached.
    @MainActor
    func test02ScrollsBackToTheFirstMessage() async throws {
        let e = try E2E(self)
        let id = try await e.server.startAgent(cwd: "apps/welcome")
        try await e.server.prompt(id, "first words of D371")
        let answered = try await e.server.waitForTurn(id, 1, timeout: 60)
        XCTAssertTrue(answered, "the first turn's answer")
        try await e.server.prompt(id, "long 160")
        let wrote = try await e.server.waitForTurn(id, 2, timeout: 180)
        XCTAssertTrue(wrote, "the fake agent wrote its 160 units")
        let replay = try JSONSerialization.jsonObject(with: await e.server.send("GET", "/api/xbin/term/sessions/\(id)/events?since=0")) as? [String: Any]
        try XCTSkipUnless(replay?["truncated"] as? Bool == true,
                          "the e2e xbind's ring holds the whole session: start it with XBIN_TEST_AGENT_RING=80 (D371's small ring)")

        e.app.launchArguments += ["-XbinAgentPageLimit", "40"]
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        XCTAssertTrue(e.containing("done: 160 units").waitForExistence(timeout: 40), "the tail")
        let first = e.containing("first words of D371")
        let limit = e.containing("log limit")
        let more = e.app.descendants(matching: .any).matching(identifier: "transcript-more").firstMatch
        var flings = 0
        var sawLoading = false
        var sawLimit = false
        while !(first.exists && first.isHittable), flings < 90 {
            e.app.swipeDown(velocity: .fast)
            flings += 1
            // (counted, not read: the row goes as a page lands, between a check and a read)
            let ids = e.app.descendants(matching: .any).matching(identifier: "transcript-more")
            if ids.matching(NSPredicate(format: "label == %@", "loading earlier messages…")).count > 0 { sawLoading = true }
            XCTAssertEqual(ids.matching(NSPredicate(format: "label != %@", "loading earlier messages…")).count, 0, "the loading row in the web's words")
            sawLimit = sawLimit || limit.exists
            if flings == 4 { e.shot("agent-kept-scrolling") }
        }
        print("xbin-e2e: \(flings) flings; \(e.windowState)")
        XCTAssertTrue(first.exists && first.isHittable, "the first message reached by scrolling up (\(flings) flings; \(e.windowState))")
        XCTAssertFalse(sawLimit || limit.exists, "no \"log limit\" line: the log is kept")
        XCTAssertTrue(sawLoading || flings < 3, "the loading row, in the web's words, while older pages came")
        // at rest at the top: nothing above but the first message's turn, no row loading still
        let y = first.frame.minY
        _ = e.until(2) { false }
        XCTAssertLessThan(abs(first.frame.minY - y), 2, "the first message stays put at the top (\(y) → \(first.frame.minY))")
        XCTAssertFalse(more.exists, "nothing older to load")
        e.shot("agent-kept-first-message")
        await e.server.end(id)
    }
}

extension E2EServer {
    /// `host:port` — how an xbin:// link names this workspace.
    var authority: String {
        let u = URL(string: address)
        return (u?.host ?? "localhost") + (u?.port.map { ":\($0)" } ?? "")
    }

    /// A fake-agent session on a tile (POST /api/xbin/term/sessions); its id.
    func startAgent(cwd: String) async throws -> String {
        let d = try await send("POST", "/api/xbin/term/sessions", json: ["kind": "agent", "cwd": cwd, "provider": "fake"])
        let o = try JSONSerialization.jsonObject(with: d) as? [String: Any]
        return try XCTUnwrap(o?["id"] as? String, "the new session's id")
    }

    /// Sends a prompt (the server waits for the agent's handshake).
    func prompt(_ id: String, _ text: String) async throws {
        _ = try await send("POST", "/api/xbin/term/sessions/\(id)/prompt", json: ["text": text])
    }

    /// Waits until the session's log has ended its turn `n` (`turn.end` `turn`).
    func waitForTurn(_ id: String, _ n: Int, timeout: TimeInterval) async throws -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            let d = try await send("GET", "/api/xbin/term/sessions/\(id)/events?limit=5")
            let evs = (try JSONSerialization.jsonObject(with: d) as? [String: Any])?["events"] as? [[String: Any]] ?? []
            if evs.contains(where: { $0["type"] as? String == "turn.end" && (($0["data"] as? [String: Any])?["turn"] as? Int ?? 0) >= n }) { return true }
            try await Task.sleep(for: .milliseconds(500))
        }
        return false
    }

    /// Waits until the session's log holds a turn.end (the tail page's last events).
    /// Waits until the session's tail page of `limit` events answers at most `atMost` (xbind lengthens a page to its
    /// first safe cut; a held cut makes it long for a while).
    func waitForSmallTail(_ id: String, limit: Int, atMost: Int, timeout: TimeInterval) async throws -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            let d = try await send("GET", "/api/xbin/term/sessions/\(id)/events?limit=\(limit)")
            let evs = (try JSONSerialization.jsonObject(with: d) as? [String: Any])?["events"] as? [[String: Any]] ?? []
            if evs.count <= atMost { return true }
            try await Task.sleep(for: .milliseconds(500))
        }
        return false
    }

    func waitForTurnEnd(_ id: String, timeout: TimeInterval) async throws -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            let d = try await send("GET", "/api/xbin/term/sessions/\(id)/events?limit=5")
            let evs = (try JSONSerialization.jsonObject(with: d) as? [String: Any])?["events"] as? [[String: Any]] ?? []
            if evs.contains(where: { $0["type"] as? String == "turn.end" }) { return true }
            try await Task.sleep(for: .milliseconds(500))
        }
        return false
    }
}

extension E2E {
    /// The Agent screen's window as a Debug build describes it.
    var windowState: String {
        let el = app.descendants(matching: .any).matching(identifier: "agent-window").firstMatch
        return el.exists ? el.label : "(no window readout)"
    }

    /// The topmost unit heading in the upper part of `window` (below the
    /// bars): its number and where it is. One snapshot of the whole screen.
    func topUnit(in window: CGRect) -> (number: Int, minY: CGFloat)? {
        guard let snap = try? app.snapshot() else { return nil }
        var best: (number: Int, minY: CGFloat)?
        func walk(_ s: any XCUIElementSnapshot) {
            if s.elementType == .staticText, s.label.hasPrefix("Unit "), let n = Int(s.label.dropFirst(5)) {
                let f = s.frame
                if f.minY > window.minY + 120, f.maxY < window.midY, best == nil || f.minY < best!.minY { best = (n, f.minY) }
            }
            for c in s.children { walk(c) }
        }
        walk(snap)
        return best
    }

    /// Drags the transcript down by `points` (scrolling up), holding still
    /// before lifting: no fling.
    func drag(by points: CGFloat) {
        let w = app.windows.firstMatch
        let h = w.frame.height
        let start = w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.25))
        let end = start.withOffset(CGVector(dx: 0, dy: min(points, h * 0.6)))
        start.press(forDuration: 0.05, thenDragTo: end, withVelocity: .slow, thenHoldForDuration: 0.3)
    }

    /// Where unit `n`'s heading is now (one snapshot), or nil when it isn't there.
    func unitY(_ n: Int) -> CGFloat? {
        guard let snap = try? app.snapshot() else { return nil }
        var y: CGFloat?
        func walk(_ s: any XCUIElementSnapshot) {
            if y == nil, s.elementType == .staticText, s.label == "Unit \(n)" { y = s.frame.minY }
            for c in s.children where y == nil { walk(c) }
        }
        walk(snap)
        return y
    }
}
