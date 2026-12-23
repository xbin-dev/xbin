import XCTest

/// The phone's screens and panels (plans/native.md §4, D125, D348), end to
/// end on a simulator against the e2e xbind (native/AGENTS.md → "Mac mini"):
/// Home lists the account's mobile screens (a layout seeded as the app
/// writes it), a screen shows its tiles as cards on the column grid, a tile
/// opens as the next panel; edge swipes go back and forward, a short one
/// only peeks; Edit reorders, resizes and removes cards into the layout
/// pref's mobile screen; + Create
/// tile makes a tile and opens it on "What should this tile be?", whose
/// agent (the fake one) answers the prompt; a chrome tile opens in the app's
/// web view, signed in by a web ticket; the terminal's keyboard follows a
/// drag down; the switcher says "Used recently". test09Gallery shoots every
/// new screen, light and dark.
final class XbinScreensTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// Home → the screen → a tile; a left-edge swipe back to the screen, a
    /// right-edge one forward to the tile again; a short slow left-edge
    /// drag only peeks (the tile stays); the bar's ‹ and ▦ go back too.
    @MainActor
    func test01BackAndForwardSwipes() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        let welcome = e.card("apps/welcome")
        XCTAssertTrue(welcome.waitForExistence(timeout: 20), "the screen's cards")
        XCTAssertTrue(e.card("apps/counter").exists && e.card("apps/wide").exists, "every tile of the screen as a card")
        e.shot("screens-01-screen")
        welcome.tap()
        let heading = e.app.webViews.firstMatch.staticTexts["Welcome to your workspace"]
        XCTAssertTrue(heading.waitForExistence(timeout: 30), "apps/welcome's page, full screen")
        XCTAssertEqual(e.backButton.label, E2EServer.screenName, "the bar's way back names the screen")
        // where the page ends in front: the window's width, or on an iPhone Duo what its vertical bar leaves
        let page = e.app.webViews.containing(.staticText, identifier: "Welcome to your workspace").firstMatch
        let front = page.frame

        // Back: the screen again, its Edit in the bar.
        e.edgeSwipe(fromLeft: true, fraction: 0.75)
        // (the screen's Edit in the window: on an iPhone Duo a panel kept aside keeps its vertical bar's items in the
        // tree, and asking one of those whether it can be tapped fails — E2E.barItem asks only the ones in the window)
        XCTAssertTrue(e.until(10) { e.barItem("Edit") != nil && e.hittableInWindow(welcome) }, "back on the screen after a left-edge swipe")
        // The tile's panel is kept aside, off screen to the right. Asked of
        // the web view itself: the page's own accessibility frames can keep
        // a position from mid-slide when the main thread is busy (the
        // screen's widget runtimes start as its cards reappear), so the
        // heading's isHittable isn't a reliable witness here.
        // (on an iPhone Duo the panel's width is what the vertical bar leaves, and the page kept aside starts there,
        // under the bar: 394 of 466 pt, 2026-12-01)
        XCTAssertTrue(e.until(5) { !page.exists || page.frame.minX >= front.maxX - 1 }, "the tile left the screen (kept aside for forward): \(page.frame), in front \(front)")
        e.shot("screens-01-back")

        // Forward: the same page, not reloaded from nothing.
        e.edgeSwipe(fromLeft: false, fraction: 0.75)
        XCTAssertTrue(heading.waitForExistence(timeout: 10), "forward to the tile after a right-edge swipe")
        XCTAssertTrue(e.until(5) { e.barItem("panel-back") != nil }, "the tile's bar")

        // A peek: a short slow drag from the left edge, then let go.
        e.edgeSwipe(fromLeft: true, fraction: 0.18, speed: 250)
        XCTAssertTrue(e.until(5) { heading.exists && e.barItem("panel-back") != nil && e.barItem("Edit") == nil }, "a short drag only peeks: still on the tile")
        e.shot("screens-01-after-peek")

        // No forward without a back first.
        e.edgeSwipe(fromLeft: false, fraction: 0.75)
        XCTAssertTrue(e.until(3) { heading.exists && e.barItem("panel-back") != nil }, "nothing to go forward to")

        // The bar: ‹ E2E screen, then ▦ Home.
        (e.barItem("panel-back") ?? e.backButton).tap()
        XCTAssertTrue(e.until(10) { e.barItem("Edit") != nil }, "‹ the screen")
        (e.barItem("panel-home") ?? e.homeButton).tap()
        XCTAssertTrue(e.screenRow().waitForExistence(timeout: 10), "▦ Home")
        e.shot("screens-01-home")
    }

    /// An iPad with the workspace agent's column open (D233): a swipe in from
    /// the screen's right edge begins over the column, and the panels behind
    /// stay where they are — forward begins right of the panels only across
    /// a closed Duo's vertical bar (D275). With the column closed, the same
    /// swipe goes forward.
    @MainActor
    func test01bRightEdgeOverTheAgentColumn() async throws {
        let e = try E2E(self)
        try XCTSkipUnless(e.isPad, "the agent's column is a regular width's (an iPad)")
        try await e.server.seedScreens()
        e.wsDemo("grants")
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        let welcome = e.card("apps/welcome")
        XCTAssertTrue(welcome.waitForExistence(timeout: 20), "the screen's cards")
        welcome.tap()
        let heading = e.app.webViews.firstMatch.staticTexts["Welcome to your workspace"]
        XCTAssertTrue(heading.waitForExistence(timeout: 30), "apps/welcome's page")
        e.edgeSwipe(fromLeft: true, fraction: 0.5)
        XCTAssertTrue(e.until(10) { e.barItem("Edit") != nil && e.hittableInWindow(welcome) }, "back on the screen: forward to the tile is possible")
        e.barItem("panel-agent")?.tap()
        e.expect(e.wsClose, 30, "the agent's column")
        e.shot("screens-01b-column")
        e.edgeSwipe(fromLeft: false, fraction: 0.3)
        _ = e.until(1.5) { false } // (the slide, had one begun)
        e.shot("screens-01b-after-swipe")
        // (the screen's Edit and its card in front: a forward to the tile takes both away — the tile's page in front of
        // the column's left, its heading not always hittable beside the column, 2026-12-01)
        XCTAssertTrue(e.barItem("Edit") != nil && e.hittableInWindow(welcome), "a swipe begun over the agent's column left the panels on the screen")
        XCTAssertTrue(e.wsClose.exists, "…and the column open")
        e.wsClose.tap()
        XCTAssertTrue(e.until(10) { !e.wsClose.exists }, "the column closed")
        e.edgeSwipe(fromLeft: false, fraction: 0.5)
        XCTAssertTrue(heading.waitForExistence(timeout: 10), "forward from the panels' own edge")
    }

    /// Edit on the grid (D348): apps/wide dragged by its bar onto the
    /// welcome card's place, the counter's corner dragged two rows down
    /// (it sits in the right-hand columns: a drag can't go past the
    /// screen's edge), the welcome card removed; Done writes the mobile screen's
    /// cards into the layout pref (each card's place), and a new launch
    /// shows the screen that way.
    @MainActor
    func test02EditReorderSavedAndRestored() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        XCTAssertTrue(e.card("apps/welcome").waitForExistence(timeout: 20))
        e.app.buttons["Edit"].tap()
        let wideGrip = e.app.descendants(matching: .any).matching(identifier: "card-grip:apps/wide").firstMatch
        XCTAssertTrue(wideGrip.waitForExistence(timeout: 10), "edit mode: the cards' grips")
        e.shot("screens-02-edit")

        // Reorder: apps/wide's bar dragged onto the welcome card.
        let welcome = e.card("apps/welcome")
        wideGrip.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5))
            .press(forDuration: 0.3, thenDragTo: welcome.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
        XCTAssertTrue(e.until(5) { e.card("apps/wide").frame.minY < e.card("apps/counter").frame.minY },
                      "apps/wide first: \(e.card("apps/wide").frame) vs \(e.card("apps/counter").frame)")
        // Resize: the counter's corner two rows down.
        let handle = e.app.descendants(matching: .any).matching(identifier: "card-resize:apps/counter").firstMatch
        let before = e.card("apps/counter").frame
        let row = (before.height + 8) / 3 // three rows and their two gaps, plus one gap
        let start = handle.exists ? handle.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
                                  : e.card("apps/counter").coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.95))
        start.press(forDuration: 0.2, thenDragTo: start.withOffset(CGVector(dx: 0, dy: row * 2)))
        XCTAssertTrue(e.until(5) { e.card("apps/counter").frame.height > before.height + row * 1.5 }, "the counter two rows taller")
        // Remove: the welcome card's badge.
        e.app.buttons.matching(identifier: "card-remove:apps/welcome").firstMatch.tap()
        XCTAssertTrue(e.until(5) { !e.card("apps/welcome").exists }, "the welcome card removed")
        e.shot("screens-02-edited")
        e.app.buttons["Done"].tap()

        await e.eventually("the cards in the layout pref", timeout: 20) {
            let c = try await e.server.mobileCards(E2EServer.screenID)
            return c.map(\.path) == ["apps/wide", "apps/counter"] && c[1].span == 2 && c[1].rows == 5
        }
        let stored = try await e.server.mobileScreens().first { $0["id"] as? String == E2EServer.screenID }
        XCTAssertEqual(stored?["parked"] as? Bool, true, "still parked (an old shell shows it nowhere)")
        let legacy = try await e.server.pref("mobile-screens")
        XCTAssertNil(legacy, "the old phone arrangement isn't written")
        XCTAssertFalse(e.card("apps/welcome").exists, "the removed tile's card is gone")
        e.shot("screens-02-saved")

        // A new launch: the same screen.
        e.app.terminate()
        e.launch()
        e.openScreen()
        let wide = e.card("apps/wide"), counter = e.card("apps/counter")
        XCTAssertTrue(wide.waitForExistence(timeout: 30) && counter.exists, "the cards after a relaunch")
        XCTAssertFalse(e.card("apps/welcome").exists, "still removed")
        XCTAssertTrue(wide.frame.minY < counter.frame.minY, "apps/wide first: \(wide.frame) vs \(counter.frame)")
        XCTAssertTrue(counter.frame.height > before.height + row * 1.5, "the counter five rows tall: \(counter.frame)")
        e.shot("screens-02-restored")
    }

    /// + Create tile: a name → the tile exists, a card on the mobile screen
    /// → "What should this tile be?" → a prompt
    /// to the fake agent, which answers it in the new tile's session.
    @MainActor
    func test03CreateTileAndBuildIt() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        let name = "Phone made \(Int.random(in: 1000...9999))"
        let path = "apps/" + name.lowercased().replacingOccurrences(of: " ", with: "-")
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        XCTAssertTrue(e.card("apps/welcome").waitForExistence(timeout: 20))
        e.app.buttons["Edit"].tap()
        e.app.buttons["Create tile"].tap()
        let field = e.element("Tile name", in: e.app.textFields)
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the create sheet")
        field.tap()
        field.typeText(name)
        e.shot("screens-03-create")
        e.tapAfterTyping(e.app.buttons["Create"])

        let chooser = e.app.staticTexts["What should this tile be?"]
        XCTAssertTrue(chooser.waitForExistence(timeout: 30), "the new tile opens on the build chooser")
        let components = try await e.server.components()
        XCTAssertTrue(components.contains(path), "\(path) created: \(components)")
        await e.eventually("a card on the mobile screen", timeout: 15) {
            try await e.server.mobileCards(E2EServer.screenID).contains { $0.path == path }
        }

        let prompt = e.element("Describe what it should do and show…", in: e.app.textViews)
        let promptField = e.element("Describe what it should do and show…", in: e.app.textFields)
        guard let which = e.first(of: [prompt, promptField], timeout: 10) else {
            e.shot("screens-03-no-prompt")
            XCTFail("the chooser's prompt")
            return
        }
        let input = which == 0 ? prompt : promptField
        input.tap()
        input.typeText("show the time")
        let fake = e.app.buttons["Fake agent (tests)"]
        XCTAssertTrue(fake.waitForExistence(timeout: 20), "the fake agent among the providers")
        e.tapAfterTyping(fake)
        e.shot("screens-03-chooser")
        e.app.buttons["Start building"].tap()

        let answer = e.containing("echo: show the time")
        let answered = answer.waitForExistence(timeout: 60)
        e.shot("screens-03-agent")
        XCTAssertTrue(answered, "the fake agent answered the chooser's prompt (screens-03-agent.png)")
        let agents = try await e.server.sessions(cwd: path).filter { $0.kind == "agent" }
        XCTAssertTrue(agents.contains { $0.provider == "fake" }, "a fake-agent session in \(path)")
        for s in agents { await e.server.end(s.id) }
    }

    /// A chrome tile (tiles/organisations: it acts as the user) opens in
    /// the app's web view on the workspace's own origin: the web ticket's
    /// "Continue as …" page, one tap, then the page signed in.
    @MainActor
    func test04ChromeTileSignedIn() throws {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.openTile("tiles/organisations")
        let web = e.app.webViews.firstMatch
        let proceed = web.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Continue as")).firstMatch
        let signedIn = web.staticTexts["My organisations"]
        guard let seen = e.first(of: [proceed, signedIn], timeout: 30) else {
            e.shot("screens-04-chrome-nothing")
            XCTFail("the web ticket's page or the tile")
            return
        }
        if seen == 0 {
            e.shot("screens-04-continue")
            proceed.tap()
        }
        XCTAssertTrue(signedIn.waitForExistence(timeout: 30), "tiles/organisations, signed in as the account")
        e.shot("screens-04-chrome-signed-in")
        XCTAssertFalse(e.app.buttons["Page back"].exists, "no page-back onto the spent ticket")
    }

    /// The terminal: the keyboard up, a drag from the output down into the
    /// keyboard takes it down.
    @MainActor
    func test05TerminalKeyboardFollowsADragDown() async throws {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.newSession("apps/welcome", "Terminal")
        await e.eventually("a shell session on apps/welcome", timeout: 30) {
            try await e.server.sessions(cwd: "apps/welcome").contains { $0.kind != "agent" }
        }
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4)).tap()
        XCTAssertTrue(e.until(15) { e.softKeyboard() != nil }, "the software keyboard")
        e.shot("screens-05-keyboard")
        let from = e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
        let to = e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97))
        from.press(forDuration: 0.05, thenDragTo: to, withVelocity: XCUIGestureVelocity(600), thenHoldForDuration: 0.1)
        let hidden = e.until(8) { e.softKeyboard() == nil }
        e.shot("screens-05-keyboard-dragged")
        XCTAssertTrue(hidden, "the keyboard went down with the drag")
        for s in try await e.server.sessions(cwd: "apps/welcome") where s.kind != "agent" {
            await e.server.end(s.id)
        }
    }

    /// The switcher lists what was used recently under "Used recently".
    @MainActor
    func test06SwitcherSaysUsedRecently() throws {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.openTile("apps/welcome")
        XCTAssertTrue(e.app.webViews.firstMatch.waitForExistence(timeout: 30))
        // (the switcher in front: on an iPhone Duo Home's panel, kept aside,
        // keeps its vertical bar's Workspaces in the tree too)
        e.openSwitcher(showing: e.app.staticTexts["Used recently"])
        XCTAssertTrue(e.app.staticTexts["Used recently"].waitForExistence(timeout: 10), "the switcher's Used recently")
        XCTAssertTrue(e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Welcome")).firstMatch.exists, "the tile in it")
        e.shot("screens-06-switcher")
    }

    /// Every new screen, light and dark, for looking at: Home, a screen,
    /// edit mode, the create sheet, the build chooser.
    @MainActor
    func test09Gallery() async throws {
        for appearance in ["light", "dark"] {
            let e = try E2E(self)
            try await e.server.seedScreens(folder: true)
            e.app.launchArguments += ["-XbinAppearance", appearance]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            XCTAssertTrue(e.screenRow().waitForExistence(timeout: 30))
            e.shot("gallery-\(appearance)-01-home")
            // All tiles: the web sidebar's tree (D128) — the seeded folder
            // first, then the workspace's tiles.
            e.app.buttons["All tiles"].tap()
            XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "folder:top/e2efold").firstMatch
                .waitForExistence(timeout: 10), "All tiles' personal folder")
            e.shot("gallery-\(appearance)-06-all-tiles")
            // (a lazy list: a workspace with more tiles than the e2e one's first few has apps/welcome below the fold)
            for _ in 0..<5 where !e.tileRow("apps/welcome").exists { e.app.swipeUp() }
            XCTAssertTrue(e.tileRow("apps/welcome").exists, "a workspace tile in All tiles")
            // All tiles' Back (on an iPhone Duo in the vertical bar: not a navigation bar's)
            XCTAssertNotNil(e.navBack(), "All tiles' Back")
            e.navBack()?.tap()
            XCTAssertTrue(e.screenRow().waitForExistence(timeout: 10), "back on Home")
            e.screenRow().tap()
            XCTAssertTrue(e.card("apps/welcome").waitForExistence(timeout: 20))
            e.shot("gallery-\(appearance)-02-screen")
            e.app.buttons["Edit"].tap()
            XCTAssertTrue(e.app.buttons["Create tile"].waitForExistence(timeout: 10))
            e.shot("gallery-\(appearance)-03-edit")
            e.app.buttons["Create tile"].tap()
            let field = e.element("Tile name", in: e.app.textFields)
            XCTAssertTrue(field.waitForExistence(timeout: 10))
            field.typeText("Weather \(appearance) \(Int.random(in: 100...999))")
            _ = e.until(3) { e.softKeyboard() != nil }
            e.shot("gallery-\(appearance)-04-create")
            e.tapAfterTyping(e.app.buttons["Create"])
            XCTAssertTrue(e.app.staticTexts["What should this tile be?"].waitForExistence(timeout: 30))
            _ = e.app.buttons["Fake agent (tests)"].waitForExistence(timeout: 10)
            e.shot("gallery-\(appearance)-05-chooser")
            e.app.terminate()
        }
    }
}
