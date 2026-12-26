import XCTest

/// A month that shows what is on, a small picture in a row, a field for code
/// (`field` rev 4, `row` rev 7) on a simulator, in the tile `ux-extras`
/// (testdata/e2e-tiles), which shows what it heard. hack/xb-extras.test.mjs
/// drives the same tile in the reference renderer.
/// - test01: the marks read out after their days; a month turned to by a
///   swipe is reported and its marks come; the tile turns it by a value and
///   by `month`, and hears of the first alone.
/// - test02: a picture where the icon stands, by its small copy, by the
///   picture where the small copy is gone; none where there is none.
/// - test03: code typed as it is, on a line and over several; the tile's keys
///   go round what is selected; Return keeps the indentation; a tap where
///   there is no text puts the caret in it, under the text at its end.
/// - test04: the month of examples/calendar: its marks, and another month's.
/// Shots: `ux-extras-NN-<what>.png`.
final class XbinUxExtrasTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: helpers

    @MainActor private func open(_ button: String) throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.openTile("apps/ux-extras")
        let b = e.app.buttons[button].firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 60), "the tile's \(button)")
        XCTAssertTrue(e.until(10) { e.hittableInWindow(b) }, "…where it can be tapped: \(b.frame)")
        e.settled(b)
        b.tap()
        return e
    }

    /// What the tile heard, newest first.
    @MainActor private func heard(_ e: E2E) -> String {
        let t = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Heard: ")).firstMatch
        return t.exists ? String(t.label.dropFirst(7)) : ""
    }

    @MainActor private func hears(_ e: E2E, _ words: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(e.until(15) { self.heard(e).hasPrefix(words) }, "the tile heard \(words): \(heard(e))", file: file, line: line)
    }

    /// A day of the month in place, by its date ("March 11"), which is said with a weekday too (as a list's header may be: a day is a button).
    @MainActor private func day(_ e: E2E, _ date: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label MATCHES %@", ".*\\b\(date)\\b.*")).firstMatch
    }

    /// The day is said with `words` after it.
    @MainActor private func says(_ e: E2E, _ date: String, _ words: String, file: StaticString = #filePath, line: UInt = #line) {
        let d = day(e, date)
        XCTAssertTrue(d.waitForExistence(timeout: 10), date, file: file, line: line)
        XCTAssertTrue(e.until(10) { self.value(d).contains(words) }, "\(date) says \(words): \(d.label), \(value(d))", file: file, line: line)
    }

    /// The month swiped to the next, by the row `d` is in: within the month, which has its own width on an iPad
    /// (from its middle: the screen's edge is the app's).
    @MainActor private func turn(_ e: E2E, by d: XCUIElement) {
        let w = e.app.windows.firstMatch.frame, y = d.frame.midY - w.minY
        let left = e.app.buttons["DatePicker.Show"].firstMatch.frame.minX, right = e.app.buttons["DatePicker.NextMonth"].firstMatch.frame.maxX
        func at(_ x: CGFloat) -> XCUICoordinate {
            e.app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0)).withOffset(CGVector(dx: left - w.minX + (right - left) * x, dy: y))
        }
        at(0.7).press(forDuration: 0.05, thenDragTo: at(0.12), withVelocity: .fast, thenHoldForDuration: 0)
    }

    @MainActor private func value(_ x: XCUIElement) -> String { x.value as? String ?? "" }

    @MainActor private func holds(_ e: E2E, _ x: XCUIElement, _ text: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(e.until(10) { self.value(x) == text }, "the text is \(text.debugDescription): \(value(x).debugDescription)", file: file, line: line)
    }

    // MARK: tests

    @MainActor
    func test01AMonth() throws {
        let e = try open("Month")
        XCTAssertTrue(day(e, "March 11").waitForExistence(timeout: 20), "the month of its value")
        e.settled(day(e, "March 11"))
        e.shot("ux-extras-01-month")
        // the month and nothing of its neighbours at its sides, whatever room there is (on an iPad they showed)
        for other in ["February 6", "April 4"] { XCTAssertFalse(e.hittableInWindow(day(e, other)), "\(other), beside March") }
        says(e, "March 11", "3 events")
        says(e, "March 25", "A holiday, 7 birthdays")
        XCTAssertEqual(value(day(e, "March 12")), "", "nothing on that day")
        turn(e, by: day(e, "March 18"))
        hears(e, "days 2027-04 | month 2027-04")
        says(e, "April 8", "2 birthdays")
        e.settled(day(e, "April 8"))
        e.shot("ux-extras-02-turned")
        day(e, "April 8").tap()
        hears(e, "day 2027-04-08")
        e.shot("ux-extras-03-chosen")
        e.app.buttons["8 May"].firstMatch.tap()
        hears(e, "days 2027-05 | month 2027-05 | day 2027-04-08")
        says(e, "May 8", "Moving house")
        e.app.buttons["Back to March"].firstMatch.tap()
        hears(e, "days 2027-03 | days 2027-05")
        says(e, "March 11", "3 events")
        e.shot("ux-extras-04-back")
    }

    @MainActor
    func test02SmallPictures() throws {
        let e = try open("Pictures")
        func row(_ title: String) -> XCUIElement { e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", title)).firstMatch }
        func red(_ title: String) -> Int { XbinThemeGalleryTests.pixels(near: 0xE0321E, in: row(title).screenshot(), tolerance: 24) }
        XCTAssertTrue(row("red.png").waitForExistence(timeout: 20), "the rows")
        for title in ["red.png", "inside.png", "Lamp", "Kettle"] {
            XCTAssertTrue(e.until(20) { red(title) > 200 }, "\(title) has its picture: \(red(title))")
        }
        e.shot("ux-extras-05-pictures")
        for title in ["notes.md", "gone.png", "Budget"] { XCTAssertLessThan(red(title), 20, "\(title) has none") }
        XCTAssertGreaterThan(red("Kettle"), red("Lamp"), "larger beside three lines")
        XCTAssertGreaterThan(red("Lamp"), red("red.png"), "…than beside two, and one")
        row("Kettle").tap()
        hears(e, "row Kettle")
    }

    @MainActor
    func test03Code() throws {
        let e = try open("Code")
        let line = e.app.textFields["Condition"].firstMatch, script = e.app.textViews["Script"].firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 20), "Condition")
        // tapped in its middle, where there is no text yet
        e.settled(script)
        script.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)).tap()
        script.typeText("#")
        holds(e, script, "#")
        script.typeText(XCUIKeyboardKey.delete.rawValue)
        holds(e, script, "")
        e.tapAfterTyping(line)
        line.typeText("if \"a\" -- teh ")
        holds(e, line, "if \"a\" -- teh ")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the keyboard")
        e.tapAfterTyping(e.app.buttons["Brackets"].firstMatch)
        holds(e, line, "if \"a\" -- teh ()")
        line.typeText("x")
        holds(e, line, "if \"a\" -- teh (x)")
        e.shot("ux-extras-06-line")
        e.tapAfterTyping(script) // (by name, as Voice Control does: at its caret)
        script.typeText("for f\n")
        e.tapAfterTyping(e.app.buttons["Tab key"].firstMatch)
        holds(e, script, "for f\n\t")
        script.typeText("echo \"$f\"\ndone")
        holds(e, script, "for f\n\techo \"$f\"\n\tdone")
        XCTAssertEqual(value(line), "if \"a\" -- teh (x)", "a key puts it into its own field")
        e.shot("ux-extras-07-script")
        // (at the edge of its first word: a tap in a word puts the caret at the nearer end of it)
        script.coordinate(withNormalizedOffset: CGVector(dx: 0.01, dy: 0.05)).tap()
        script.typeText("# ")
        holds(e, script, "# for f\n\techo \"$f\"\n\tdone")
        script.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)).tap()
        script.typeText(";")
        holds(e, script, "# for f\n\techo \"$f\"\n\tdone;")
        // (three taps, not ⌘A: with other simulators beside it, one doesn't always get a key with ⌘)
        e.tapAfterTyping(line)
        line.tap(withNumberOfTaps: 3, numberOfTouches: 1)
        e.tapAfterTyping(e.app.buttons["Braces"].firstMatch)
        holds(e, line, "{if \"a\" -- teh (x)}")
    }

    @MainActor
    func test04TheCalendarTile() async throws {
        let e = try E2E(self)
        let calendar = Calendar.current, now = Date()
        func iso(_ d: Date) -> String {
            let c = calendar.dateComponents([.year, .month, .day], from: d)
            return String(format: "%04d-%02d-%02d", c.year ?? 0, c.month ?? 0, c.day ?? 0)
        }
        func title(_ d: Date) -> String { d.formatted(.dateTime.month(.wide).day().locale(Locale(identifier: "en_US"))) }
        let next = try XCTUnwrap(calendar.date(byAdding: .month, value: 1, to: try XCTUnwrap(calendar.dateInterval(of: .month, for: now)).start))
        let ninth = try XCTUnwrap(calendar.date(byAdding: .day, value: 8, to: next))
        let words = "Ferry \(UUID().uuidString.prefix(4))"
        for _ in 1...2 { _ = try await e.server.send("POST", "/api/apps/calendar/events", json: ["title": words, "day": iso(ninth), "time": ""]) }
        e.launch()
        e.ensureWorkspace()
        e.openTile("apps/calendar")
        let month = e.app.segmentedControls.buttons["Month"].firstMatch // (the month's own heading is a button "Month" too)
        XCTAssertTrue(month.waitForExistence(timeout: 240), "the tile (its backend is built when it is first opened)")
        month.tap() // (it opens as it was left: another test leaves it on its week or its day)
        let today = day(e, title(now))
        XCTAssertTrue(today.waitForExistence(timeout: 15), "this month")
        e.settled(today)
        e.shot("ux-extras-08-calendar")
        turn(e, by: today)
        XCTAssertTrue(e.until(10) { !today.exists || !today.isHittable }, "the month was turned")
        says(e, title(ninth), "event")
        XCTAssertTrue(e.containing(words).waitForExistence(timeout: 15), "what is on that month, under it")
        e.shot("ux-extras-09-next-month")
        e.app.buttons["Today"].firstMatch.tap()
        XCTAssertTrue(today.waitForExistence(timeout: 10), "back at today")
    }
}
