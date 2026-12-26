import XCTest

/// The agent template's Automations place on the app's native controls
/// (native/auto*.js of the template), against the
/// e2e xbind's apps/agent with the scripted model (XbinAgentNativeTests'
/// helpers).
///
/// - test01: one list with the schedule's cadence in words; a full swipe
///   from the trailing edge pauses it, Undo puts it back; one from the
///   leading edge runs it.
/// - test02: a schedule made in the form: the caret is in it, Create waits
///   for words, weekdays by a chip; it opens, runs from its bar, and its run
///   is listed by what it came to.
/// - test03: what the picks can't say opens under Custom, in words, and
///   leaving something unsaved asks.
/// - test04Gallery: the list, a schedule and the form, light, dark and at the
///   largest text: `autos-<light|dark|largest>-NN-<screen>.png`.
final class XbinAgentAutomationsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func openAutomations(_ e: E2E) {
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        e.agentPlace("Automations")
    }

    @MainActor
    private func swipe(_ row: XCUIElement, from x0: CGFloat, to x1: CGFloat) {
        row.coordinate(withNormalizedOffset: CGVector(dx: x0, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: row.coordinate(withNormalizedOffset: CGVector(dx: x1, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
    }

    @MainActor
    private func button(_ e: E2E, _ label: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label == %@", label)).firstMatch
    }

    /// The + of the list, and `kind` in its menu.
    @MainActor
    private func new(_ e: E2E, _ kind: String) {
        let plus = button(e, "New")
        e.expect(plus, 20, "New")
        plus.tap()
        e.expect(button(e, kind), 10, "\(kind) in its menu")
        button(e, kind).tap()
    }

    @MainActor
    func test01TheListAndItsSwipes() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.schedule(name: "E2E digest", goal: "quick")
        openAutomations(e)
        let row = e.agentRow("E2E digest")
        e.expect(row, 60, "the schedule on the list")
        XCTAssertTrue(row.label.contains("Every day at 03:00"), "its cadence in words: \(row.label)")
        XCTAssertFalse(row.label.contains("* * *"), "never the cron line: \(row.label)")
        if !e.isPad { e.expect(e.app.navigationBars.staticTexts["Automations"], 10, "the place's name over it") }
        e.shot("autos-01-list")

        e.settled(row)
        swipe(row, from: 0.85, to: 0.02)
        let undo = button(e, "Undo")
        e.expect(undo, 10, "paused, with a way back")
        await e.eventually("paused on the server", timeout: 15) { try await e.server.scheduleRow(id)?["enabled"] as? Bool == false }
        e.shot("autos-02-paused")
        undo.tap()
        await e.eventually("on again", timeout: 15) { try await e.server.scheduleRow(id)?["enabled"] as? Bool == true }

        e.settled(row)
        swipe(row, from: 0.12, to: 0.98)
        await e.eventually("it ran", timeout: 60) { try await e.server.automationRuns(id).count == 1 }
        XCTAssertTrue(e.until(30) { row.label.contains("Quick answer") }, "what came of it, on the row: \(row.label)")
        e.shot("autos-03-ran")
    }

    @MainActor
    func test02ANewSchedule() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        openAutomations(e)
        new(e, "Schedule")
        let create = button(e, "Create")
        e.expect(create, 20, "the form")
        XCTAssertFalse(create.isEnabled, "nothing to create yet")
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the caret is in what to do")
        e.app.textViews.firstMatch.typeText("quick")
        XCTAssertTrue(e.until(10) { create.isEnabled }, "words are enough")
        e.tapAfterTyping(button(e, "Weekdays"))
        e.shot("autos-04-form")
        create.tap()
        XCTAssertTrue(create.waitForNonExistence(timeout: 20), "the sheet goes")
        var id = 0
        await e.eventually("it is there", timeout: 20) {
            let s = try await e.server.scheduleRows().first
            id = s?["id"] as? Int ?? 0
            return (s?["cron"] as? String)?.hasSuffix("0 9 * * 1-5") == true
        }
        let run = button(e, "Run now")
        e.expect(run, 20, "its own screen, with Run now in its bar")
        e.shot("autos-05-schedule")
        run.tap()
        await e.eventually("it ran", timeout: 60) { try await e.server.automationRuns(id).count == 1 }
        let said = e.agentRow("Quick answer")
        e.expect(said, 30, "its run, by what it came to")
        e.shot("autos-06-run-listed")
        said.tap()
        e.expect(e.said("Quick answer."), 30, "the run, open")
    }

    @MainActor
    func test03CustomAndUnsaved() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.schedule(name: "E2E quarterly", goal: "quick", cron: "0 8 1 1,7 *")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#auto=schedule:\(id)")!)
        e.expect(button(e, "Run now"), 60, "the schedule, by its link")
        XCTAssertNotNil(e.agentMenuOpen(with: "Edit"), "its ⋯")
        button(e, "Edit").tap() // (over the screen the link pushed: SwiftUI took that one away as the sheet came)
        let save = button(e, "Save")
        e.expect(save, 20, "the form")
        e.expect(e.containing("On the 1st of January and July at 08:00"), 10, "the line in words")
        e.shot("autos-07-custom")
        let cron = e.app.textFields.matching(NSPredicate(format: "value == %@", "0 8 1 1,7 *")).firstMatch
        e.expect(cron, 10, "the line itself")
        cron.tap()
        cron.typeText("x")
        e.expect(e.containing("out of range"), 10, "what is wrong with it")
        XCTAssertFalse(save.isEnabled)
        e.shot("autos-08-wrong")
        button(e, "Cancel").tap()
        e.expect(button(e, "Discard"), 10, "it asks first")
        e.shot("autos-09-unsaved")
        button(e, "Discard").tap()
        XCTAssertTrue(save.waitForNonExistence(timeout: 10), "gone")
        XCTAssertTrue(e.until(10) { self.button(e, "Run now").isHittable }, "and the schedule is where it was")
        e.shot("autos-10-after")
        let cronNow = try await e.server.scheduleRow(id)?["cron"] as? String
        XCTAssertEqual(cronNow, "0 8 1 1,7 *", "and nothing saved")
    }

    @MainActor
    func test04Gallery() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        try await server.prepareAgent()
        let id = try await server.schedule(name: "Morning digest", goal: "quick", cron: "0 9 * * 1-5")
        for (name, cron) in [("Overdue invoices", "0 */2 * * *"), ("Release notes", "0 15 * * 5"), ("Quarterly report for the people who run the warehouse in the north", "0 8 1 1,4,7,10 *")] {
            _ = try await server.schedule(name: name, goal: "hello", cron: cron)
        }
        let paused = try await server.schedule(name: "Weekly plan", goal: "hello", cron: "0 17 * * 0")
        _ = try await server.send("PUT", "/api/apps/agent/schedules/\(paused)", json: ["enabled": false])
        try await server.trigger(id)
        for (mode, args) in [("light", ["-XbinAppearance", "light"]), ("dark", ["-XbinAppearance", "dark"]),
                             ("largest", ["-XbinAppearance", "light", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"])] {
            let e = try E2E(self)
            var n = 0
            func shot(_ what: String) {
                n += 1
                _ = e.until(1) { false }
                e.shot(String(format: "autos-%@-%02d-%@", mode, n, what))
            }
            e.app.launchArguments += args
            openAutomations(e)
            let row = e.agentRow("Overdue invoices")
            e.expect(row, 60, "the list")
            shot("list")
            new(e, "Schedule")
            e.expect(button(e, "Create"), 20, "the form")
            shot("form")
            button(e, "Cancel").tap()
            _ = button(e, "Create").waitForNonExistence(timeout: 10)
            e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#auto=schedule:\(id)")
            e.expect(button(e, "Run now"), 30, "a schedule")
            shot("schedule")
            e.app.terminate()
        }
    }
}

extension E2EServer {
    /// The account's schedules as the agent lists them (GET /api/apps/agent/schedules).
    func scheduleRows() async throws -> [[String: Any]] {
        let list = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/schedules"))
        return (list as? [[String: Any]]) ?? []
    }

    func scheduleRow(_ id: Int) async throws -> [String: Any]? {
        try await scheduleRows().first { $0["id"] as? Int == id }
    }
}
