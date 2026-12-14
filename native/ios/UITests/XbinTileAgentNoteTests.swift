import XCTest

/// A tile says that a coding agent is working on it (D301) — the app's
/// strip on the tile's screen, against the e2e xbind's scripted fake agent
/// (started over the API, as the person's workspace agent would start one):
/// a turn that stalls is "working" on the screen's card and on the tile's
/// screen, under its page; × hides it; the turn's end says "finished"; a
/// permission says it needs the person, and Answer opens that session on the
/// agent screen. Light and dark screenshots (tileagentnote-*).
final class XbinTileAgentNoteTests: XCTestCase {
    static let tile = "apps/welcome"
    static let name = "Fake agent (tests)"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    func testStripSaysItWorksAndOpensTheSession() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        try await server.seedScreens()

        for mode in ["light", "dark"] {
            for s in try await server.sessions(cwd: Self.tile) where s.kind == "agent" { await server.end(s.id) }
            let id = try await server.startAgent(cwd: Self.tile)
            // the fake agent's handshake, then a turn that runs until cancelled (its line: "stalling")
            try await server.prompt(id, "stall here")

            let e = try E2E(self)
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.openScreen()
            // The screen's card: its sessions badge says an agent works.
            let card = e.card(Self.tile)
            XCTAssertTrue(card.waitForExistence(timeout: 20), "the screen's card for \(Self.tile)")
            let badge = card.descendants(matching: .any).matching(identifier: "sessions-badge").firstMatch
            XCTAssertTrue(e.until(20) { badge.exists && badge.label.contains("1 working") },
                          "the card's badge says it works (\(badge.exists ? badge.label : "no badge"))")
            e.shot("tileagentnote-card-\(mode)")

            // The tile's screen: the strip under its page.
            card.tap()
            let page = e.app.webViews.firstMatch
            XCTAssertTrue(page.staticTexts["Welcome to your workspace"].waitForExistence(timeout: 30), "apps/welcome's page")
            let open = e.app.buttons.matching(identifier: "agent-note-open").firstMatch
            XCTAssertTrue(open.waitForExistence(timeout: 20), "the strip's button")
            XCTAssertEqual(open.label.hasPrefix("Open \(Self.name) on "), true, "the button names the coding agent and the tile: \(open.label)")
            let strip = e.app.descendants(matching: .any).matching(identifier: "agent-note").firstMatch
            XCTAssertTrue(strip.exists, "the strip")
            let lined = e.until(15) { said(strip, "stalling").exists }
            e.shot("tileagentnote-working-\(mode)")
            // (a phone's strip may show the short word, "working": VoiceOver — and so XCUITest — hears the whole words)
            let says = said(strip, Self.name).exists && said(strip, "is working on this tile").exists
            if !says || !lined { print("xbin-e2e: the strip: \(strip.debugDescription)") }
            XCTAssertTrue(says, "the strip says who works")
            XCTAssertTrue(lined, "…and its last line")
            XCTAssertTrue(page.frame.maxY <= strip.frame.minY + 1, "the page ends where the strip starts: page \(page.frame), strip \(strip.frame)")

            // × hides it; the turn's end is a new state: "finished".
            e.app.buttons.matching(identifier: "agent-note-dismiss").firstMatch.tap()
            XCTAssertTrue(open.waitForNonExistence(timeout: 10), "× hides the strip")
            _ = try await server.send("POST", "/api/xbin/term/sessions/\(id)/cancel", json: [:])
            XCTAssertTrue(said(strip, "finished").waitForExistence(timeout: 20) && open.waitForExistence(timeout: 5),
                          "the turn's end shows \"finished\"")
            e.shot("tileagentnote-finished-\(mode)")

            // A permission: it needs the person — Answer.
            try await server.prompt(id, "perm")
            XCTAssertTrue(said(strip, "needs your answer").waitForExistence(timeout: 20), "the strip says it needs an answer")
            XCTAssertTrue(e.until(10) { open.label.hasPrefix("Answer \(Self.name) on ") }, "…and its button is Answer: \(open.label)")
            e.shot("tileagentnote-answer-\(mode)")

            // Answer: the agent screen on that session.
            open.tap()
            let transcript = e.app.descendants(matching: .any).matching(identifier: "agent-window").firstMatch
            XCTAssertTrue(transcript.waitForExistence(timeout: 30), "Answer opens the session on the agent screen")
            XCTAssertTrue(e.containing("stalling").waitForExistence(timeout: 20), "…that session's transcript")
            XCTAssertFalse(open.exists, "the tile's strip is gone with its screen")
            e.shot("tileagentnote-opened-\(mode)")
            await server.end(id)
            e.app.terminate()
        }

        // The largest text: the words wrap and the buttons go under them — nothing clipped, both buttons reachable.
        let id = try await server.startAgent(cwd: Self.tile)
        try await server.prompt(id, "stall here")
        let e = try E2E(self)
        e.app.launchArguments += ["-XbinAppearance", "dark", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"]
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(server.authority)/c/\(Self.tile)")!)
        let open = e.app.buttons.matching(identifier: "agent-note-open").firstMatch
        let dismiss = e.app.buttons.matching(identifier: "agent-note-dismiss").firstMatch
        XCTAssertTrue(open.waitForExistence(timeout: 30), "the strip at the largest text")
        _ = e.until(10) { e.containing("stalling").exists }
        e.shot("tileagentnote-working-largest-text-dark")
        let window = e.app.windows.firstMatch.frame
        XCTAssertTrue(open.isHittable && dismiss.isHittable, "both buttons reachable: \(open.frame), \(dismiss.frame)")
        XCTAssertTrue(open.frame.maxX <= window.maxX && dismiss.frame.maxX <= window.maxX && dismiss.frame.maxY <= window.maxY,
                      "inside the window: \(open.frame), \(dismiss.frame) in \(window)")
        await server.end(id)
    }

    /// A text of the strip's, by its words.
    @MainActor
    private func said(_ strip: XCUIElement, _ words: String) -> XCUIElement {
        strip.staticTexts.matching(NSPredicate(format: "label == %@", words)).firstMatch
    }
}
