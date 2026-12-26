import XCTest

/// The agent template's root on the app's native controls (D424, D427): its
/// four places and its list of conversations, against the e2e xbind's
/// apps/agent with the scripted model (XbinAgentNativeTests' `prepareAgent`,
/// `ask`, `agentRow`, `said`).
///
/// - test01: the places are a bar of tabs on a phone, chips on a wide screen;
///   one opens its own screen, a relaunch comes back to it.
/// - test02: a row says who said the last thing; Archive by a swipe from the
///   trailing edge, taken back by Undo; Unread by one from the leading edge.
/// - test03: several picked and archived together; the Archived filter has
///   them; a search finds words said, and marks a conversation's place.
/// - test04: an approval answered from its row: the call it says, Approve,
///   and the turn goes on.
/// - test05: a new chat's options go with its first message; what was typed
///   and not sent is there again after a relaunch.
/// - test06Gallery: the list with a dozen conversations, the filters, the new
///   chat and its options, light, dark and at the largest text:
///   `chats-<light|dark|largest>-NN-<screen>.png`.
final class XbinAgentChatsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func openList(_ e: E2E, _ row: String) -> XCUIElement {
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let r = e.agentRow(row)
        e.backToList(r)
        e.expect(r, 60, "the list with \(row)")
        return r
    }

    /// A swipe on a row, from `x0` to `x1` of its width (from inside the row:
    /// a column's edge is where an iPad takes the column itself).
    @MainActor
    private func swipe(_ row: XCUIElement, from x0: CGFloat, to x1: CGFloat) {
        row.coordinate(withNormalizedOffset: CGVector(dx: x0, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: row.coordinate(withNormalizedOffset: CGVector(dx: x1, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
    }

    /// The list's large title is on the screen, an iPad's column's too: a
    /// small one is a line of 20 points, and a phone's bar lists that one
    /// beside the large one, unseen.
    @MainActor
    private func titled(_ e: E2E, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let titles = e.app.navigationBars.staticTexts.matching(NSPredicate(format: "label == 'Chats'"))
        let all = { (0..<titles.count).map { titles.element(boundBy: $0) }.filter(\.exists) }
        XCTAssertTrue(e.until(5) { all().contains { $0.frame.height > 30 && e.hittableInWindow($0) } }, "\(what): \(all().map(\.frame))", file: file, line: line)
    }

    @MainActor
    private func button(_ e: E2E, _ label: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label == %@", label)).firstMatch
    }

    @MainActor
    func test01Places() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("hello", title: "E2E places")
        try await e.server.waitForAnswer(id, "Hello from the fake model.")
        let row = openList(e, "E2E places")
        if !e.isPad {
            let bar = e.app.tabBars.firstMatch
            e.expect(bar, 10, "a phone's bar of tabs")
            for name in ["Chats", "Projects", "Automations"] { XCTAssertTrue(bar.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", name)).firstMatch.exists, name) }
        }
        e.shot("chats-01-places")
        e.agentPlace("Automations")
        XCTAssertTrue(e.until(15) { !row.isHittable }, "another place in front")
        e.shot("chats-02-automations")
        e.agentPlace("Projects")
        _ = e.until(2) { false }
        e.shot("chats-03-projects")
        // where one was is kept
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        _ = e.until(4) { false }
        XCTAssertFalse(row.exists && row.isHittable, "a relaunch comes back to the place it was left on")
        e.agentPlace("Chats")
        XCTAssertTrue(row.waitForExistence(timeout: 20) && e.until(10) { row.isHittable }, "the chats again")
    }

    @MainActor
    func test02ARowAndItsSwipes() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let first = try await e.server.ask("hello", title: "E2E first")
        try await e.server.waitForAnswer(first, "Hello from the fake model.")
        let second = try await e.server.ask("quick", title: "E2E second")
        try await e.server.waitForAnswer(second, "Quick answer.")
        let row = openList(e, "E2E first")
        XCTAssertTrue(row.label.contains("Hello from the fake model."), "the last thing said, on its row: \(row.label)")
        XCTAssertFalse(e.app.buttons["Actions"].exists, "no ⋯ on a row")
        e.shot("chats-04-rows")

        swipe(row, from: 0.85, to: 0.02)
        let undo = button(e, "Undo")
        e.expect(undo, 10, "archived, with a way back")
        XCTAssertTrue(e.until(10) { !row.exists }, "the row is gone")
        e.shot("chats-05-archived")
        await e.eventually("archived on the server", timeout: 10) { try await !e.server.conversations().map(\.id).contains(first) }
        undo.tap()
        XCTAssertTrue(row.waitForExistence(timeout: 15), "it is back")
        await e.eventually("…on the server too", timeout: 10) { try await e.server.conversations().map(\.id).contains(first) }

        // unread and read again: the leading edge, all the way
        let was = row.label.hasPrefix("Unread")
        e.settled(row)
        swipe(row, from: 0.12, to: 0.98)
        XCTAssertTrue(e.until(10) { row.exists && row.label.hasPrefix("Unread") != was }, "a full swipe from the leading edge: \(row.label)")
        e.shot("chats-06-unread")
    }

    @MainActor
    func test03SeveralAndTheSearch() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        for (i, what) in ["hello", "quick", "use a tool"].enumerated() {
            let id = try await e.server.ask(what, title: "E2E pick \(i + 1)")
            try await e.server.waitForAnswer(id, i == 0 ? "Hello from the fake model." : i == 1 ? "Quick answer." : "Noted it.")
        }
        let one = openList(e, "E2E pick 1"), two = e.agentRow("E2E pick 2"), three = e.agentRow("E2E pick 3")
        XCTAssertNotNil(e.agentMenuOpen(with: "Select chats"), "the list's ⋯")
        button(e, "Select chats").tap()
        e.expect(button(e, "Done"), 10, "picking")
        e.settled(one)
        one.tap()
        two.tap()
        e.expect(e.element("2 selected"), 10, "the title counts them")
        e.shot("chats-07-picked")
        button(e, "Archive").tap()
        XCTAssertTrue(e.until(15) { !one.exists && !two.exists && three.exists }, "both archived, together")

        // the filter that has them now
        let archived = button(e, "Archived")
        e.expect(archived, 15, "something is archived: its filter is there")
        archived.tap()
        XCTAssertTrue(one.waitForExistence(timeout: 15) && two.exists, "both in the archive")
        titled(e, "its title stays over another filter's rows")
        e.shot("chats-08-archive")
        button(e, "All").tap()
        XCTAssertTrue(three.waitForExistence(timeout: 15))
        titled(e, "…and back")

        // words that were said, wherever: the archive too, and where
        e.search("fake model")
        XCTAssertTrue(one.waitForExistence(timeout: 20), "found by what was said in it")
        XCTAssertTrue(one.label.contains("Archived") || e.containing("Archived").exists, "…and where it is: \(one.label)")
        e.shot("chats-09-found")
        one.tap()
        e.expect(e.said("Hello from the fake model."), 30, "a hit opens its conversation")
    }

    @MainActor
    func test04ApprovedFromItsRow() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        _ = try await e.server.send("PATCH", "/api/apps/agent/config", json: ["approve": true])
        addTeardownBlock { _ = try? await e.server.send("PATCH", "/api/apps/agent/config", json: ["approve": false]) }
        let id = try await e.server.ask("call the welcome tile", title: "E2E approve")
        try await e.server.waitForPark(id)
        let row = openList(e, "E2E approve")
        XCTAssertTrue(row.label.contains("Ask the welcome tile"), "what it is about, in plain words: \(row.label)")
        XCTAssertTrue(row.label.contains("GET /api/apps/welcome/"), "all of what would run is on its row: \(row.label)")
        e.expect(e.containing("Needs you"), 10, "under its header")
        let approve = button(e, "Approve")
        e.expect(approve, 10, "Approve, there")
        XCTAssertTrue(button(e, "Deny").exists)
        e.shot("chats-10-approval")
        approve.tap()
        try await e.server.waitForAnswer(id, "done with xbin_call")
        XCTAssertTrue(e.until(20) { !approve.exists }, "nothing waits any more")
        XCTAssertTrue(row.waitForExistence(timeout: 10))
        e.shot("chats-11-approved")
    }

    @MainActor
    func test05TheNewChat() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("hello", title: "E2E before")
        try await e.server.waitForAnswer(id, "Hello from the fake model.")
        _ = openList(e, "E2E before")
        let newChat = button(e, "New chat")
        newChat.tap()
        e.expect(e.containing("What do you need?"), 20, "the new chat screen")
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the caret is in the box")
        e.expect(e.agentRow("hello"), 15, "what was asked before")
        let input = e.app.textViews.firstMatch
        input.typeText("quick thought")
        e.shot("chats-12-new-chat")

        // left, and the app gone: it is there again
        _ = e.until(2) { false } // (kept a moment after the typing pauses)
        e.app.terminate()
        _ = openList(e, "E2E before")
        button(e, "New chat").tap()
        XCTAssertTrue(input.waitForExistence(timeout: 20) && e.until(20) { (input.value as? String) == "quick thought" },
                      "what was typed and not sent, in the box: \(String(describing: input.value))")

        // its options: a sheet of the box's own row, gone with the message
        let options = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Options")).firstMatch
        e.expect(options, 10, "Options in the box's row")
        options.tap()
        let title = e.app.textFields.matching(NSPredicate(format: "label BEGINSWITH %@ OR placeholderValue BEGINSWITH %@", "Title", "From the first")).firstMatch
        e.expect(title, 15, "the options' Title")
        title.tap()
        title.typeText("E2E titled")
        e.shot("chats-13-options")
        button(e, "Done").tap()
        XCTAssertTrue(title.waitForNonExistence(timeout: 10), "the sheet goes")
        e.tapAfterTyping(e.app.buttons["Send"])
        e.expect(e.said("Quick answer."), 60, "it answers")
        await e.eventually("the title went with it", timeout: 20) { try await e.server.conversations().contains { $0.title == "E2E titled" } }
    }

    @MainActor
    func test06Gallery() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        try await server.prepareAgent()
        var asked: [(id: Int, says: String)] = []
        for i in 1...12 {
            asked.append((try await server.ask(i % 3 == 0 ? "quick" : "hello", title: ["Compare the three price lists", "Why was the import empty last night?", "Draft the answer to the Harbour Works complaint about the late delivery of the second batch", "Trip to Trieste"][i % 4] + " \(i)"), i % 3 == 0 ? "Quick answer." : "Hello from the fake model."))
        }
        for a in asked { try await server.waitForAnswer(a.id, a.says) }
        _ = try await server.schedule(name: "E2E digest", goal: "quick")
        for (mode, args) in [("light", ["-XbinAppearance", "light"]), ("dark", ["-XbinAppearance", "dark"]),
                             ("largest", ["-XbinAppearance", "light", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"])] {
            let e = try E2E(self)
            var n = 0
            func shot(_ what: String) {
                n += 1
                _ = e.until(1) { false }
                e.shot(String(format: "chats-%@-%02d-%@", mode, n, what))
            }
            e.app.launchArguments += args
            // (the first of the list: at the largest text the others are below the screen)
            let first = try await server.conversations().first?.title
            _ = openList(e, try XCTUnwrap(first))
            titled(e, "the list opens under its large title (\(mode))")
            shot("list")
            let unread = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Unread")).firstMatch
            if unread.exists, unread.isHittable, !unread.label.contains("Trip") { shot("filters") }
            e.agentPlace("Automations")
            shot("automations")
            e.agentPlace("Chats")
            button(e, "New chat").tap()
            e.expect(e.containing("What do you need?"), 20, "the new chat screen")
            shot("new-chat")
            let options = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Options")).firstMatch
            if options.waitForExistence(timeout: 5), options.isHittable {
                options.tap()
                e.expect(button(e, "Done"), 10, "the options")
                shot("options")
                // (one wrote as it was opened: the keyboard stood over it, 2026-12-26)
                XCTAssertTrue(e.until(5) { e.softKeyboard() == nil }, "the keyboard went as the options opened (\(mode))")
                button(e, "Done").tap()
            }
            e.app.terminate()
        }
    }
}

extension E2EServer {
    /// Waits until the conversation is parked on its person (a question, an approval).
    func waitForPark(_ id: Int, timeout: TimeInterval = 60) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/runs/\(id)")) as? [String: Any]
            if (o?["run"] as? [String: Any])?["status"] as? String == "waiting_input" { return }
            try await Task.sleep(for: .milliseconds(300))
        }
        throw Failure(description: "conversation \(id) never waited for its person")
    }
}
