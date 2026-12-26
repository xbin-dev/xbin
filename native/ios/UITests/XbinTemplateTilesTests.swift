#if canImport(ObjectiveC)
import ObjectiveC
#endif
import XCTest

/// The native views of the examples, the templates and the scaffold's admin
/// console, each opened on the e2e xbind and used for what it is for:
/// here `apps/counter`, `apps/email` and `apps/calendar` (examples/, their
/// own Go backends), `apps/things` (the starter template's
/// native.example.js, taken) and `tiles/admin`; in the extensions beside
/// this file the GitHub, sandbox and messaging bridge templates, which say
/// what of them can't run on an e2e xbind. Pictures: `tiles-*.png`.
final class XbinTemplateTilesTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: what each of them needs

    @MainActor
    func open(_ tile: String, _ hash: String = "", appearance: String? = nil) throws -> E2E {
        let e = try E2E(self)
        if let appearance { e.app.launchArguments += ["-XbinAppearance", appearance] }
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/\(tile)\(hash)")!)
        return e
    }

    /// The row that says `what`: a row reads as one button, its words in order.
    @MainActor
    func row(_ e: E2E, _ what: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", what)).firstMatch
    }

    /// The same in a tile's list. The screen the tile was opened over stays in XCUITest's snapshot (VoiceOver is not told
    /// of it), before the tile: the row of the inbox's card was swiped, 610 pt down, for the one in the inbox (2026-12-26).
    /// Cards stand in a scroll view, never in a list.
    @MainActor
    func listRow(_ e: E2E, _ what: String) -> XCUIElement {
        e.app.collectionViews.buttons.matching(NSPredicate(format: "label CONTAINS %@", what)).firstMatch
    }

    /// Whether the tile's name stands large over its rows, as it does on a screen nobody has scrolled (44 pt tall; the
    /// same words in the small bar are 20).
    @MainActor
    func isNamed(_ e: E2E, _ title: String) -> Bool {
        let names = e.app.navigationBars.staticTexts.matching(NSPredicate(format: "label == %@", title))
        return e.until(5) { names.allElementsBoundByIndex.contains { $0.frame.height > 30 } }
    }

    @MainActor
    func button(_ e: E2E, _ label: String) -> XCUIElement { e.app.buttons[label].firstMatch }

    /// A filter over a list: read out as its word and, after a comma, how many there are.
    @MainActor
    func chip(_ e: E2E, _ word: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label == %@ OR label BEGINSWITH %@", word, word + ", ")).firstMatch
    }

    /// `shown`, of the tile's first screen: a tile comes back to what was open in it when it was last left, and then
    /// this goes back from there, as a person does.
    @MainActor
    func atRoot(_ e: E2E, _ shown: XCUIElement, timeout: TimeInterval = 60) -> Bool {
        let back = e.app.navigationBars.buttons.matching(NSPredicate(format: "identifier == 'BackButton'")).firstMatch
        return e.until(timeout) {
            if shown.exists && shown.isHittable { return true }
            if back.exists && back.isHittable { back.tap() }
            return false
        }
    }

    /// A drag along a row, from and to a share of its width. (Never from its last points: an iPad takes a column's
    /// edge there, to resize it.)
    @MainActor
    private func swipe(_ el: XCUIElement, from: CGFloat, to: CGFloat) {
        el.coordinate(withNormalizedOffset: CGVector(dx: from, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: el.coordinate(withNormalizedOffset: CGVector(dx: to, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
    }

    /// A tile whose Go backend may be built first (minutes, on a cold cache): its first row.
    private static let built: TimeInterval = 240

    // MARK: the counter

    /// Count, set the goal in the form, reset and take it back.
    @MainActor
    func test01Counter() async throws {
        let e = try open("apps/counter")
        let before = try await e.server.counter()
        let plus = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == '+1'")), timeout: 60)
        XCTAssertNotNil(plus, "+1 in the bottom bar")
        plus?.tap()
        await e.eventually("counted", timeout: 30) { try await e.server.counter() == before + 1 }
        let named = isNamed(e, "Counter")
        e.shot("tiles-counter-01")
        XCTAssertTrue(named, "its name over it")

        button(e, "More").tap()
        button(e, "Goal and step").tap()
        let save = button(e, "Save")
        XCTAssertTrue(save.waitForExistence(timeout: 10), "the form")
        XCTAssertFalse(save.isEnabled, "nothing to save yet")
        // (a stepper is one adjustable element to VoiceOver, its + at its end. The meter behind the sheet is a Goal as
        // well, "1 of 100", and so are the words in either: the stepper is the one that says 100)
        let goal = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Goal' AND value == '100'")).firstMatch
        XCTAssertTrue(goal.waitForExistence(timeout: 5), "the goal's stepper")
        goal.coordinate(withNormalizedOffset: CGVector(dx: 0.96, dy: 0.5)).tap()
        e.shot("tiles-counter-02-form")
        XCTAssertTrue(e.until(5) { save.isEnabled }, "something to save")
        save.tap()
        XCTAssertTrue(e.until(15) { !save.exists }, "saved, and closed")

        button(e, "More").tap()
        button(e, "Reset").tap()
        await e.eventually("reset at once", timeout: 20) { try await e.server.counter() == 0 }
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 10), "with a way back")
        undo.tap()
        await e.eventually("taken back", timeout: 20) { try await e.server.counter() == before + 1 }
    }

    // MARK: the inbox

    /// Archive by a swipe and take it back; pick two; search.
    @MainActor
    func test02Email() throws {
        let e = try open("apps/email")
        let ada = listRow(e, "Slipway drawings")
        XCTAssertTrue(ada.waitForExistence(timeout: Self.built), "the inbox")
        let named = isNamed(e, "Inbox")
        e.shot("tiles-email-01")
        XCTAssertTrue(named, "its name over it")
        swipe(ada, from: 0.85, to: 0.02)
        let undo = button(e, "Undo")
        let archived = undo.waitForExistence(timeout: 10)
        e.shot("tiles-email-01b-archived")
        XCTAssertTrue(archived, "archived, with a way back")
        XCTAssertTrue(e.until(5) { !ada.exists }, "the row is gone")
        undo.tap()
        XCTAssertTrue(ada.waitForExistence(timeout: 15), "it is back")

        button(e, "Select").tap()
        XCTAssertTrue(button(e, "Done").waitForExistence(timeout: 10))
        e.settled(ada)
        ada.tap()
        listRow(e, "Invoice 2041").tap()
        XCTAssertTrue(e.element("2 selected").waitForExistence(timeout: 10), "the bar counts them")
        e.shot("tiles-email-02-picked")
        button(e, "Done").tap()
        XCTAssertTrue(button(e, "Select").waitForExistence(timeout: 10))
    }

    /// A letter in its original HTML; an answer that is written, sent and taken back.
    @MainActor
    func test03EmailLetter() throws {
        let e = try open("apps/email", "#m=m3")
        let web = e.app.webViews.firstMatch
        XCTAssertTrue(web.staticTexts["Dear friends,"].waitForExistence(timeout: Self.built), "the letter's own page")
        XCTAssertLessThanOrEqual(web.frame.width, e.app.windows.firstMatch.frame.width, "no wider than the screen")
        e.shot("tiles-email-03-letter")

        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/email#m=m2")!)
        XCTAssertTrue(e.containing("A friendly reminder").waitForExistence(timeout: 30), "the other letter")
        button(e, "Reply").tap()
        let body = e.app.textViews.matching(NSPredicate(format: "value CONTAINS %@", "Elena Marsh wrote:")).firstMatch
        XCTAssertTrue(body.waitForExistence(timeout: 20), "the answer")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the keyboard is up by itself")
        e.app.typeText("It is paid.")
        XCTAssertTrue(e.until(10) { (body.value as? String ?? "").hasPrefix("It is paid.") }, "typed above the quote: \(body.value ?? "")")
        e.shot("tiles-email-04-answer")
        button(e, "Send").tap()
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 15), "sent, with a way back")
        undo.tap()
        XCTAssertTrue(e.until(15) { (body.value as? String ?? "").hasPrefix("It is paid.") }, "back as it was")
    }

    // MARK: the calendar

    /// A new event from the bar, its screen, the week and the day; deleted, and back.
    @MainActor
    func test04Calendar() throws {
        let e = try open("apps/calendar", "#new")
        let title = e.app.textFields["Title"].firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: Self.built), "the form")
        XCTAssertFalse(button(e, "Add").isEnabled, "nothing to add yet")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the caret is in its title")
        let name = "Lunch \(UUID().uuidString.prefix(4))"
        e.app.typeText(name)
        e.shot("tiles-calendar-01-new")
        button(e, "Add").tap()
        let event = listRow(e, name)
        XCTAssertTrue(event.waitForExistence(timeout: 30), "on today's list under the month")
        e.shot("tiles-calendar-02-month")
        // (after eleven at night the next full hour is tomorrow's: its row is lower, and under the bar)
        let add = e.app.toolbars.firstMatch
        for _ in 0..<3 where add.exists && event.frame.maxY > add.frame.minY { e.app.swipeUp(velocity: .slow) }
        event.tap()
        XCTAssertTrue(button(e, "Add to this phone's calendar").waitForExistence(timeout: 15), "its own screen")
        e.shot("tiles-calendar-03-event")
        button(e, "Delete").tap()
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 15), "deleted, with a way back")
        undo.tap()
        XCTAssertTrue(event.waitForExistence(timeout: 20), "it is back")
        let week = e.app.segmentedControls.buttons["Week"].firstMatch
        week.tap()
        XCTAssertTrue(e.until(5) { week.isSelected }, "the week is chosen")
        XCTAssertTrue(button(e, "Add").waitForExistence(timeout: 10), "a week: something new from any day's header")
        XCTAssertTrue(event.waitForExistence(timeout: 10), "in its week")
        e.settled(event)
        e.shot("tiles-calendar-04-week")
        XCTAssertTrue(event.isHittable, "this week in front, not the one before")
        let bar: CGFloat = e.app.navigationBars.allElementsBoundByIndex.map { $0.frame }.filter { $0.minX == 0 }.map { $0.maxY }.max() ?? 0
        let days = NSPredicate(format: "label MATCHES %@", "(\\w+day, \\w+ \\d+|Today|Yesterday)")
        let heads: [CGRect] = e.app.collectionViews.staticTexts.matching(days).allElementsBoundByIndex.map { $0.frame }
        let front: [CGRect] = heads.filter { $0.minX >= 0 && $0.minX < 100 } // (the weeks at its sides are beyond the edges)
        let first: CGFloat = front.map { $0.minY }.min() ?? .infinity
        XCTAssertLessThan(first, bar + 60, "its first day right under the bar")
        XCTAssertGreaterThanOrEqual(front.map { $0.minX }.min() ?? 0, 16, "as far from the edge as any list's (8, before)")
        // (within the week: an iPad has the day beside it)
        guard let add = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Add")), timeout: 5) else { return XCTFail("this week's Add") }
        let edge = add.frame.maxX, w = e.app.windows.firstMatch
        func at(_ x: CGFloat) -> XCUICoordinate { w.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0.6)).withOffset(CGVector(dx: x - w.frame.minX, dy: 0)) }
        at(edge * 0.85).press(forDuration: 0.05, thenDragTo: at(edge * 0.1), withVelocity: .fast, thenHoldForDuration: 0)
        XCTAssertTrue(e.until(10) { !event.exists || !e.hittableInWindow(event) }, "the next week")
        e.shot("tiles-calendar-04b-next")
        button(e, "Today").tap()
        button(e, "Day").tap()
        let line = e.app.buttons.matching(NSPredicate(format: "label MATCHES %@", "\\w{3} \\d{1,2}(, \\d+)?"))
        XCTAssertTrue(e.until(10) { line.count >= 5 }, "a day: its week as a line of days")
        XCTAssertTrue(event.waitForExistence(timeout: 10), "on its day")
        e.settled(event)
        e.shot("tiles-calendar-05-day")
    }

    // MARK: the starter's own start

    /// An empty list, its one button, a thing saved, deleted and brought back.
    @MainActor
    func test05Starter() throws {
        let e = try open("apps/things")
        let first = button(e, "Add the first"), new = button(e, "New")
        XCTAssertTrue(new.waitForExistence(timeout: 60), "the list")
        let named = isNamed(e, "Things")
        e.shot("tiles-starter-01")
        XCTAssertTrue(named, "its name over it")
        if first.waitForExistence(timeout: 2) { first.tap() } else { new.tap() }
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the caret is in its title")
        let name = "Rope \(UUID().uuidString.prefix(4))"
        e.app.typeText(name)
        button(e, "Save").tap()
        let thing = row(e, name)
        XCTAssertTrue(thing.waitForExistence(timeout: 10), "saved")
        swipe(thing, from: 0.85, to: 0.02)
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 10), "deleted, with a way back")
        undo.tap()
        XCTAssertTrue(thing.waitForExistence(timeout: 10), "it is back")
        e.shot("tiles-starter-02")
    }

    // MARK: the admin console

    /// A grant that waits, approved here and taken back; the tiles; the people.
    @MainActor
    func test06Admin() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let grant: [String: Any] = ["from": "apps/email", "target": "res:apps/calendar/bus", "role": "reader"]
        _ = try? await server.send("DELETE", "/api/xbin/grants", json: grant)
        let e = try open("tiles/admin", "#now")
        let waits = row(e, "Read apps/calendar/bus")
        XCTAssertTrue(waits.waitForExistence(timeout: 60), "what waits for an admin")
        e.shot("tiles-admin-01")
        waits.tap()
        button(e, "Approve").tap()
        XCTAssertTrue(button(e, "Undo").waitForExistence(timeout: 20), "approved, with a way back")
        await e.eventually("the grant is there", timeout: 20) {
            let all = try JSONSerialization.jsonObject(with: await server.send("GET", "/api/xbin/grants")) as? [String: Any]
            return (all?["grants"] as? [[String: Any]] ?? []).contains { $0["from"] as? String == "apps/email" && $0["target"] as? String == "res:apps/calendar/bus" }
        }
        e.app.open(URL(string: "xbin://\(server.authority)/c/tiles/admin#tiles")!)
        XCTAssertTrue(row(e, "apps/counter").waitForExistence(timeout: 20), "the tiles")
        e.shot("tiles-admin-02-tiles")
        e.app.open(URL(string: "xbin://\(server.authority)/c/tiles/admin#people")!)
        XCTAssertTrue(row(e, server.user).waitForExistence(timeout: 20), "the people")
        e.shot("tiles-admin-03-people")
    }

    /// Each of them in the dark: pictures to look at.
    @MainActor
    func test09Dark() throws {
        for (tile, hash, shows) in [("apps/email", "", "Slipway drawings"), ("apps/calendar", "", "Month"), ("apps/counter", "", "+1"), ("tiles/admin", "#now", "Tiles")] {
            let e = try open(tile, hash, appearance: "dark")
            // (a tile comes back to where one was: the letter another test left open)
            let first = row(e, shows)
            XCTAssertTrue(e.until(Self.built) {
                if !first.exists, let back = e.navBack(timeout: 0) { back.tap() }
                return first.waitForExistence(timeout: 2)
            }, tile)
            e.shot("tiles-dark-\(tile.split(separator: "/").last ?? "")")
        }
    }
}
