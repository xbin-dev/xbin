import XCTest

/// Projects in the agent's native view, used as a person uses them in a day
/// (API-projects.md "In the app"): on apps/projects, the agent's own view over
/// a fake backend with weeks of work in it (builtin-templates/agent/test/
/// native-tile.mjs, made by e2e-xbind.sh) — no provider and no sandbox, so
/// what one does here changes nothing but the page.
/// - test01: what waits: approved in its row, asked in its conversation.
/// - test02: a pull request: its checks, its change a file a page, sent back.
/// - test03: what is next: dragged into another order, First by a swipe.
/// - test04: a task made: the sheet, the caret in it.
/// - test05: the feed, the wiki and its links, the team.
/// - test06: checks that failed: the job, why, its log.
/// - test07: a new project: a repo picked, Create.
/// - test08: a restart comes back to the file one was reading.
/// Shots: `projects-NN-<what>.png`.
final class XbinAgentProjectsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    static let cents = "Prices in cents, everywhere"

    /// The project (or, with `list`, the place that lists them).
    @MainActor
    private func open(list: Bool = false) async throws -> E2E {
        let e = try E2E(self)
        guard try await e.server.components().contains("apps/projects") else { throw XCTSkip("no apps/projects on this xbind (e2e-xbind.sh makes it with node)") }
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/projects#proj\(list ? "" : "=7")")!)
        e.expect(list ? e.agentRow("Storefront") : e.agentRow("Coordinator"), 60, list ? "the projects" : "the project")
        return e
    }

    @MainActor
    private func button(_ e: E2E, _ label: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label == %@", label)).firstMatch
    }

    /// Where the list ends for a finger: over the box, the search field or the bar docked at its foot.
    @MainActor
    private func foot(_ e: E2E) -> CGFloat {
        let h = e.app.windows.firstMatch.frame.maxY
        let docked = [box(e), e.frontSearchFields.firstMatch, e.app.toolbars.buttons.firstMatch].filter(\.exists).map(\.frame).filter { !$0.isEmpty && $0.minY > h / 2 && $0.minX >= 0 }
        return (docked.map(\.minY).min() ?? h - 40) - 8
    }

    @MainActor
    private func box(_ e: E2E) -> XCUIElement { e.app.textViews.matching(NSPredicate(format: "label CONTAINS %@", "the coordinator")).firstMatch }

    /// Scrolls the list until `row` can be tapped — all of it above what is docked at the foot (it is the detail column's on an iPad).
    @MainActor
    private func reveal(_ e: E2E, _ row: XCUIElement, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let w = e.app.windows.firstMatch, x: CGFloat = e.isPad ? 0.7 : 0.5
        let clear = { row.exists && e.hittableInWindow(row) && row.frame.maxY < self.foot(e) }
        for _ in 0..<14 where !clear() {
            w.coordinate(withNormalizedOffset: CGVector(dx: x, dy: 0.62))
                .press(forDuration: 0.05, thenDragTo: w.coordinate(withNormalizedOffset: CGVector(dx: x, dy: 0.4)), withVelocity: .slow, thenHoldForDuration: 0.1)
        }
        if !clear() { print("projects: \(what) — \(row.exists ? "\(row.frame) \(row.label), the foot at \(foot(e))" : "not there"):\n\(e.app.debugDescription)") }
        XCTAssertTrue(clear(), what, file: file, line: line)
        e.settled(row)
    }

    @MainActor
    private func swipe(_ row: XCUIElement, from x0: CGFloat, to x1: CGFloat) {
        at(row, x0).press(forDuration: 0.05, thenDragTo: at(row, x1), withVelocity: .slow, thenHoldForDuration: 0.1)
    }

    /// A point of a row, `x` across what is seen of it: on an iPad a row of
    /// the screen beside the list goes on under the list, to the window's edge.
    @MainActor
    private func at(_ row: XCUIElement, _ x: CGFloat, _ y: CGFloat = 0.5) -> XCUICoordinate {
        let f = row.frame, words = row.staticTexts.firstMatch
        let left = words.exists ? max(f.minX, words.frame.minX - 16) : f.minX
        return row.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: y)).withOffset(CGVector(dx: left - f.minX + (f.maxX - left) * x, dy: 0))
    }

    /// A part of the project: a chip atop its list.
    @MainActor
    private func part(_ e: E2E, _ name: String) {
        let chip = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", name)), timeout: 10)
        XCTAssertNotNil(chip, "the chip \(name)")
        chip?.tap()
    }

    // MARK: Tests

    @MainActor
    func test01WhatWaits() async throws {
        let e = try await open()
        e.shot("projects-01-tasks")
        let db = e.agentRow("Clean up the staging database")
        e.expect(db, 10, "a task that waits for an approval")
        // (its own row says its state; an iPad's first is the one of all that waits, which says what it is about)
        XCTAssertTrue((db.label.contains("Needs your approval") || db.label.contains("Run a command")) && db.label.contains("psql staging"),
                      "what would run is in the row: \(db.label)")
        let yes = button(e, "Approve")
        XCTAssertTrue(e.until(10) { e.hittableInWindow(yes) }, "answered where it is read")
        yes.tap()
        XCTAssertTrue(e.until(10) { !yes.exists }, "it waits no more")
        e.shot("projects-02-approved")
        // (the project's row: an iPad has the one of all that waits beside it, which says no state)
        let asks = e.app.buttons.matching(NSPredicate(format: "label CONTAINS 'Which address provider' AND label CONTAINS 'Asks you'")).firstMatch
        reveal(e, asks, "a task that asks")
        XCTAssertTrue(asks.label.contains("Asks you") && asks.label.contains("Loqate"), asks.label)
        asks.tap()
        e.expect(e.app.textViews.matching(NSPredicate(format: "label CONTAINS %@", "Answer the question")).firstMatch, 20, "its conversation, to answer in")
        e.shot("projects-03-its-conversation")
        e.navBack()?.tap()
        e.expect(e.agentRow("Coordinator"), 10, "back: the project")

        // the coordinator: a message from the foot of the list
        let box = box(e)
        e.expect(box, 10, "the box")
        box.tap()
        box.typeText("What is left for Monday?")
        e.tapAfterTyping(button(e, "Send"))
        XCTAssertTrue(e.until(10) { !((box.value as? String) ?? "").contains("Monday") }, "sent: the box is empty again")
    }

    @MainActor
    func test02APullRequest() async throws {
        let e = try await open()
        let pull = e.agentRow(Self.cents)
        reveal(e, pull, "a pull request that is ready")
        XCTAssertTrue(pull.label.contains("Ready to merge") && pull.label.contains("+143"), pull.label)
        pull.tap()
        e.expect(e.containing("Prices come from the API as decimals"), 20, "what was asked")
        XCTAssertTrue(button(e, "Merge on GitHub").waitForExistence(timeout: 10), "the step that is a person's")
        XCTAssertTrue(e.containing("6 passed").exists, "its checks, in a line")
        e.shot("projects-04-a-task")

        let file = e.agentRow("total.ts")
        reveal(e, file, "a file it changed")
        file.tap()
        let count = { (n: String) in e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", n)).firstMatch }
        XCTAssertTrue(count("1 of 6").waitForExistence(timeout: 20), "a page for a file")
        XCTAssertTrue(e.containing("What the person pays").waitForExistence(timeout: 10), "what was added")
        e.shot("projects-05-a-file")
        let w = e.app.windows.firstMatch
        w.coordinate(withNormalizedOffset: CGVector(dx: 0.92, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: w.coordinate(withNormalizedOffset: CGVector(dx: e.isPad ? 0.5 : 0.1, dy: 0.5)), withVelocity: .fast, thenHoldForDuration: 0)
        XCTAssertTrue(count("2 of 6").waitForExistence(timeout: 10), "a swipe is the next file")
        button(e, "The file before").tap()
        XCTAssertTrue(count("1 of 6").waitForExistence(timeout: 10))
        button(e, "All files").tap()
        e.expect(e.agentRow("money.ts"), 10, "the files as a list")
        e.shot("projects-06-files")
        e.navBack()?.tap()

        let back = button(e, "Send back")
        let window = e.app.windows.firstMatch.frame
        XCTAssertTrue(e.until(10) { back.exists && window.contains(back.frame) }, "Send back beside Merge")
        // (where it is seen: XCUITest finds no point to tap in the bar at the foot of an iPad's column, a finger does)
        back.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap()
        let words = e.app.textViews["What to change"]
        XCTAssertTrue(words.waitForExistence(timeout: 10), "a sheet to write in")
        XCTAssertTrue(e.until(5) { e.softKeyboard() != nil }, "the caret is in it")
        words.typeText("Round the voucher down, please.")
        e.shot("projects-07-send-back")
        e.tapAfterTyping(button(e, "Send"))
        XCTAssertTrue(e.until(10) { !words.exists }, "sent")
    }

    @MainActor
    func test03WhatIsNext() async throws {
        let e = try await open()
        let day = e.agentRow("Show the delivery day"), stock = e.agentRow("Count what is in stock")
        reveal(e, stock, "the last that waits")
        reveal(e, day, "the first that waits")
        XCTAssertTrue(day.frame.minY < stock.frame.minY && day.label.contains("1st in line"), day.label)
        let receipts = e.agentRow("Translate the receipts")
        at(day, 0.4).press(forDuration: 0.6, thenDragTo: at(receipts, 0.4, 0.9), withVelocity: .slow, thenHoldForDuration: 0.4)
        XCTAssertTrue(e.until(10) { receipts.frame.minY < day.frame.minY }, "dragged below the one after it")
        XCTAssertTrue(e.until(10) { receipts.label.contains("1st in line") && !day.label.contains("1st in line") }, "that one starts next: \(receipts.label); \(day.label)")
        e.shot("projects-08-dragged")
        reveal(e, stock, "the last")
        swipe(stock, from: 0.1, to: 0.45)
        let first = button(e, "First")
        XCTAssertTrue(first.waitForExistence(timeout: 5) || e.until(5) { stock.frame.minY < receipts.frame.minY }, "the swipe the other way")
        e.shot("projects-09-first")
    }

    @MainActor
    func test04ATaskMade() async throws {
        let e = try await open()
        let new = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "New task")), timeout: 10)
        XCTAssertTrue(e.until(20) { new?.isEnabled == true }, "New task in the bar, once the tile runs")
        new?.tap()
        let what = e.app.textViews["What to do"]
        XCTAssertTrue(what.waitForExistence(timeout: 10), "what to do")
        XCTAssertTrue(e.until(5) { e.softKeyboard() != nil }, "the caret is in it: one types at once")
        what.typeText("Show how many are left when fewer than five are in stock.")
        e.shot("projects-10-new-task")
        e.tapAfterTyping(button(e, "Create"))
        let made = e.agentRow("Show how many are left")
        XCTAssertTrue(e.until(15) { !what.exists }, "the sheet is gone")
        reveal(e, made, "…and the task is there")
        e.shot("projects-11-made")
    }

    @MainActor
    func test05FeedWikiTeam() async throws {
        let e = try await open()
        part(e, "Feed")
        e.expect(e.containing("Opened PR #61"), 20, "what happened last")
        e.shot("projects-12-feed")
        part(e, "Wiki")
        let start = e.agentRow("Start here")
        e.expect(start, 20, "the pages")
        e.shot("projects-13-wiki")
        start.tap()
        // (words one can select are read a paragraph at a time, their links its actions: this one is a link and nothing else)
        let link = e.app.staticTexts.matching(NSPredicate(format: "label == %@ OR label == %@", "architecture", "• architecture")).firstMatch
        e.expect(link, 20, "a page, with links to others")
        e.shot("projects-14-page")
        e.settled(link)
        link.tap()
        e.expect(e.containing("The page is drawn on the server"), 20, "the page it names")
        e.navBack()?.tap()
        e.expect(link, 10, "back: the page before")
        e.navBack()?.tap()
        part(e, "Team")
        e.expect(e.containing("bob"), 20, "who takes part")
        e.shot("projects-15-team")
    }

    @MainActor
    func test06ChecksThatFailed() async throws {
        let e = try await open()
        let dark = e.agentRow("Dark mode for the checkout")
        reveal(e, dark, "a pull request whose checks failed")
        XCTAssertTrue(dark.label.contains("Checks failed"), dark.label)
        dark.tap()
        let job = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "unit tests (node 22)")).firstMatch
        reveal(e, job, "the job that failed, first")
        e.shot("projects-16-checks")
        job.tap()
        XCTAssertTrue(e.app.navigationBars.matching(NSPredicate(format: "identifier CONTAINS %@", "unit tests")).firstMatch.waitForExistence(timeout: 20)
                      || e.containing("unit tests (node 22)").waitForExistence(timeout: 5), "its own screen")
        e.expect(e.containing("to have a contrast of 4.5"), 20, "what it failed for")
        e.expect(e.containing("Process completed with exit code 1"), 20, "the end of its log")
        e.shot("projects-17-job")
    }

    @MainActor
    func test07ANewProject() async throws {
        let e = try await open(list: true)
        e.shot("projects-18-list")
        let new = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "New project")), timeout: 10)
        XCTAssertNotNil(new, "New project in the bar")
        new?.tap()
        let repo = e.agentRow("acme/web")
        e.expect(repo, 20, "the repos one can reach")
        repo.tap()
        let create = button(e, "Create")
        XCTAssertTrue(e.until(10) { create.exists && create.isEnabled && create.isHittable }, "a repo is all it takes")
        e.shot("projects-19-new")
        create.tap()
        XCTAssertTrue(e.until(20) { !create.exists }, "made")
        e.expect(e.containing("web"), 20, "its own screen")
        e.shot("projects-20-made")
    }

    @MainActor
    func test08WhereOneWas() async throws {
        let e = try await open()
        let pull = e.agentRow(Self.cents)
        reveal(e, pull, "a pull request")
        pull.tap()
        let file = e.agentRow("total.test.ts")
        reveal(e, file, "a file")
        file.tap()
        let at = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "2 of 6")).firstMatch
        e.expect(at, 20, "its page")
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/projects")!)
        e.expect(at, 60, "a restart comes back to it")
        e.navBack()?.tap()
        XCTAssertTrue(button(e, "Merge on GitHub").waitForExistence(timeout: 10), "back: the task")
    }
}
