import XCTest

/// The approval that waits in the workspace agent's conversation, docked
/// above the composer where the input is (D302) — the app's own card, from
/// xbind's reading of the id the agent's view names (`request` with `dock`,
/// rev 2), against the e2e xbind with a workspace agent
/// (`XBIN_E2E_WSAGENT=1`, as XbinWorkspaceAgentTests): expanded with Review…
/// and Not now, and no Allow; its card in the conversation a quiet line with
/// no Review… of its own; Review… opens the app's own sheet, and closing
/// it decides nothing; Not now sets it aside — its quiet line, still with
/// Review… — and the request still waits at xbind. Light and dark
/// screenshots (wsagent-dock-*). "Or tell your agent what to do instead…"
/// then a message: the request withdrawn (D335). Filed while the agent's
/// turn still runs, it docks at once, held — Review… disabled in its place
/// under the web's line why and when — and comes alive when the turn ends,
/// a moment later (D381).
final class XbinWorkspaceAgentDockTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    @MainActor
    func testDockedApprovalReviewsAndSetsAside() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            let run = try await e.server.wsPrepare("E2E dock \(mode)")
            let ref = try await e.server.wsFileNoteRequest(run, note: "docked \(mode)")
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()

            // docked above the composer: what waits, Review… and Not now — and nothing that approves
            let dock = e.app.descendants(matching: .any).matching(identifier: "agent-request-dock:\(ref)").firstMatch
            e.expect(dock, 90, "the approval docked where the input is")
            let review = e.app.buttons.matching(identifier: "agent-dock-review:\(ref)").firstMatch
            let later = e.app.buttons.matching(identifier: "agent-dock-later:\(ref)").firstMatch
            e.expect(later, 20, "expanded: Not now")
            XCTAssertTrue(review.exists, "…and Review…")
            XCTAssertEqual(review.label, "Review: Approve a change to Note", "Review… says what it reviews")
            XCTAssertFalse(e.app.buttons.matching(identifier: "approval-allow").firstMatch.exists, "no Allow outside the app's sheet")
            let composer = e.wsComposer
            e.expect(composer, 20, "the composer, under it")
            XCTAssertTrue(dock.frame.maxY <= composer.frame.minY + 2, "the dock is above the composer: \(dock.frame), \(composer.frame)")
            // its card in the conversation is a quiet line meanwhile: no second Review… (the dock is where it is reviewed)
            let record = e.app.descendants(matching: .any).matching(identifier: "agent-request:\(ref)").firstMatch
            XCTAssertTrue(record.exists, "the card in the transcript stays, as a quiet line")
            XCTAssertFalse(e.app.buttons.matching(identifier: "agent-review:\(ref)").firstMatch.exists, "…with no Review… of its own")
            XCTAssertEqual(e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Review")).count, 1, "one Review… on screen")
            e.shot("wsagent-dock-expanded-\(mode)")

            // Review…: the app's own sheet; closing it decides nothing
            review.tap()
            let heading = e.element("approval-heading")
            e.expect(heading, 30, "the app's approval sheet")
            e.shot("wsagent-dock-sheet-\(mode)")
            e.app.buttons.matching(identifier: "approval-later").firstMatch.tap()
            XCTAssertTrue(e.until(10) { !heading.exists }, "the sheet closes")
            let afterSheet = try await e.server.wsRequestState(ref)
            XCTAssertEqual(afterSheet, "pending", "closing the sheet decided nothing")

            // Not now: its quiet line, still with Review…; nothing declined
            e.expect(later, 10, "Not now again")
            later.tap()
            XCTAssertTrue(later.waitForNonExistence(timeout: 10), "set aside: the quiet line")
            XCTAssertTrue(dock.exists && review.exists, "…still docked, with Review…")
            XCTAssertFalse(e.app.buttons.matching(identifier: "agent-review:\(ref)").firstMatch.exists, "the transcript's line stays quiet: the dock's line keeps Review…")
            let afterLater = try await e.server.wsRequestState(ref)
            XCTAssertEqual(afterLater, "pending", "Not now declined nothing")
            e.shot("wsagent-dock-quiet-\(mode)")
            e.app.terminate()
        }
    }

    /// D381: a request filed while the agent's turn keeps running is docked
    /// from that moment, expanded — what waits, Not now — with Review…
    /// disabled in its place under xbin's line ("Available when your agent
    /// finishes its turn", the web's HOLD); Needs you is not held. When the
    /// turn ends the line goes and Review… comes alive by itself — only after
    /// the arming delay (stretched to 4 s here, so the test sees it wait) —
    /// and opens the app's sheet; closing it decides nothing. Screenshots
    /// wsagent-dock-held-* (light and dark).
    @MainActor
    func testHeldWhileTheTurnRunsThenAlive() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            let run = try await e.server.wsPrepare("E2E dock held \(mode)")
            e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentArmSeconds", "4"]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            let ref = try await e.server.wsFileNoteRequestHeld(run, note: "held \(mode)", workMs: 30000)

            let dock = e.app.descendants(matching: .any).matching(identifier: "agent-request-dock:\(ref)").firstMatch
            e.expect(dock, 60, "docked from the moment it is filed, while the turn runs")
            let held = e.app.descendants(matching: .any).matching(identifier: "agent-dock-held:\(ref)").firstMatch
            e.expect(held, 20, "xbin's line why and when")
            XCTAssertTrue(held.label.contains("Available when your agent finishes its turn") && held.label.contains("Until then your agent can still change or withdraw it."),
                          "the web's words: \(held.label)")
            let review = e.app.buttons.matching(identifier: "agent-dock-review:\(ref)").firstMatch
            XCTAssertTrue(review.exists, "Review… keeps its place")
            XCTAssertFalse(review.isEnabled, "…and waits while the turn runs")
            XCTAssertTrue(e.app.buttons.matching(identifier: "agent-dock-later:\(ref)").firstMatch.isEnabled, "Not now decides nothing: it stays")
            let instead = e.app.buttons.matching(identifier: "agent-dock-instead:\(ref)").firstMatch
            XCTAssertFalse(instead.exists, "held: no \"Or tell your agent…\" — the message box under it is the way to say something")
            XCTAssertFalse(e.app.buttons.matching(identifier: "approval-allow").firstMatch.exists, "no Allow outside the app's sheet")
            e.shot("wsagent-dock-held-\(mode)")

            // the turn ends: the line goes, Review… waits the arming delay, then answers
            XCTAssertTrue(held.waitForNonExistence(timeout: 60), "the turn ended: the line goes")
            XCTAssertFalse(review.isEnabled, "come alive, Review… still waits a moment (the 600 ms rule, stretched)")
            XCTAssertTrue(e.until(15) { review.isEnabled }, "…then answers")
            XCTAssertTrue(instead.exists, "alive: \"Or tell your agent what to do instead…\" is back")
            review.tap()
            let heading = e.element("approval-heading")
            e.expect(heading, 30, "the app's approval sheet")
            e.app.buttons.matching(identifier: "approval-later").firstMatch.tap()
            XCTAssertTrue(e.until(10) { !heading.exists }, "the sheet closes")
            let after = try await e.server.wsRequestState(ref)
            XCTAssertEqual(after, "pending", "nothing was decided")
            e.app.terminate()
        }
    }

    /// "Or tell your agent what to do instead…" (D335, the web foot's words):
    /// beside Not now on the docked approval; it sets the approval aside,
    /// the caret is in the message box and the box says what sending does;
    /// the message the person then sends takes the request's place — xbind
    /// says withdrawn, the dock is gone, and the conversation's card says
    /// why in plain words. Screenshots wsagent-dock-instead-*.
    @MainActor
    func testTellInsteadWithdrawsWhatWaitsOnSend() async throws {
        let e = try E2E(self)
        let run = try await e.server.wsPrepare("E2E dock instead")
        let ref = try await e.server.wsFileNoteRequest(run, note: "docked instead")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()

        let dock = e.app.descendants(matching: .any).matching(identifier: "agent-request-dock:\(ref)").firstMatch
        e.expect(dock, 90, "the approval docked where the input is")
        let instead = e.app.buttons.matching(identifier: "agent-dock-instead:\(ref)").firstMatch
        e.expect(instead, 20, "expanded: Or tell your agent what to do instead…")
        XCTAssertEqual(instead.label, "Or tell your agent what to do instead…", "the web foot's words")
        XCTAssertTrue(e.app.buttons.matching(identifier: "agent-dock-later:\(ref)").firstMatch.exists, "…beside Not now")
        instead.tap()

        // set aside, the caret in the message box, the box saying what sending does — nothing declined yet
        let armed = "Say what to do instead — sending withdraws what waits"
        let composer = e.app.descendants(matching: .any).matching(NSPredicate(format: "placeholderValue == %@ OR label == %@", armed, armed)).firstMatch
        e.expect(composer, 20, "the box says what sending does")
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the caret is in the message box: the keyboard is up")
        XCTAssertTrue(instead.waitForNonExistence(timeout: 10), "set aside: the dock's quiet line")
        let before = try await e.server.wsRequestState(ref)
        XCTAssertEqual(before, "pending", "choosing to write declined nothing")
        e.shot("wsagent-dock-instead-armed")

        composer.typeText("Leave the note as it is.") // (no tap first: the caret is there already)
        e.tapAfterTyping(e.app.buttons["Send"])

        // the message took the request's place: withdrawn at xbind, the dock gone, the card says why
        var state = ""
        let deadline = Date().addingTimeInterval(30)
        while Date() < deadline {
            state = try await e.server.wsRequestState(ref)
            if state == "withdrawn" { break }
            try await Task.sleep(for: .milliseconds(400))
        }
        XCTAssertEqual(state, "withdrawn", "the message sent instead withdrew it")
        XCTAssertTrue(dock.waitForNonExistence(timeout: 30), "nothing docked any more")
        let card = e.app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Withdrawn: you told your agent what to do instead")).firstMatch
        e.expect(card, 30, "the card in the conversation says why")
        XCTAssertFalse(e.app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "Withdrawn by the agent")).firstMatch.exists,
                       "not the agent's own withdrawal's words")
        e.shot("wsagent-dock-instead-withdrawn")
        e.app.terminate()
    }
}
