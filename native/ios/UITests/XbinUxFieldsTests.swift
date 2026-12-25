#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Fields and writing (D419) on a simulator, in the tile `ux-fields`
/// (testdata/e2e-tiles), which shows what it heard on every screen.
/// - test01: a reply in a sheet: the caret above the quoted text and the
///   keyboard up with no tap; the marks over the keyboard, a list that goes
///   on and ends, the tile's own button there, a template at the caret.
/// - test02: the same on a pushed screen; Hide keyboard.
/// - test03: recipients: typed and ended by a comma, what is offered,
///   backspace twice, a tap and its Remove, a paste of three, left half typed.
/// - test04: the person's contacts, in the system's list.
/// - test05: the picked kinds and the limits: a suggestion, a paste cut, a
///   day in the month in place, a day and a time from nothing.
/// - test06: a page that grows keeps its caret above the keyboard.
/// Shots: `ux-fields-NN-<what>.png`.
final class XbinUxFieldsTests: XCTestCase {
    static let tile = "apps/ux-fields"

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
        e.openTile(Self.tile)
        let b = e.app.buttons[button].firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 60), "the tile's \(button)")
        // (its rows are in the tree before the tile has come in from the side: a tap then has no point to go to, and is lost without a word)
        XCTAssertTrue(e.until(10) { e.hittableInWindow(b) }, "…where it can be tapped: \(b.frame)")
        e.settled(b)
        b.tap()
        return e
    }

    /// What the tile heard, newest first.
    @MainActor private func heard(_ e: E2E) -> String {
        let t = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Heard: ")).allElementsBoundByIndex.last { $0.exists }
        return t.map { String($0.label.dropFirst(7)) } ?? ""
    }

    @MainActor private func hears(_ e: E2E, _ words: String, _ timeout: TimeInterval = 10, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(e.until(timeout) { self.heard(e).contains(words) }, "the tile heard \(words): \(heard(e))", file: file, line: line)
    }

    @MainActor private func value(_ x: XCUIElement) -> String { x.value as? String ?? "" }

    @MainActor private func says(_ e: E2E, _ x: XCUIElement, _ text: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(e.until(10) { self.value(x) == text }, "the text is \(text.debugDescription): \(value(x).debugDescription)", file: file, line: line)
    }

    private let quoted = "\n\n> The engine might act upon other things."

    /// Writes a reply: the caret is where it should be, with nothing tapped.
    @MainActor private func write(_ e: E2E, _ shot: String) {
        let body = e.app.textViews.firstMatch
        XCTAssertTrue(body.waitForExistence(timeout: 20), "the page to write on")
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 20), "the keyboard is up, nothing was tapped")
        hears(e, "focus true")
        e.shot("\(shot)-open")
        e.app.typeText("Dear Ada,")
        says(e, body, "Dear Ada," + quoted)
    }

    // MARK: tests

    @MainActor
    func test01AReplyInASheet() throws {
        let e = try open("Reply in a sheet")
        write(e, "ux-fields-01")
        let body = e.app.textViews.firstMatch
        e.app.typeText("\n")
        e.tapAfterTyping(e.app.buttons["Bulleted list"].firstMatch) // (the bar comes back with the keyboard, which typing hid)
        e.app.typeText("one\n")
        says(e, body, "Dear Ada,\n- one\n- " + quoted)
        e.tapAfterTyping(e.app.buttons["Bold"].firstMatch)
        e.app.typeText("two")
        XCTAssertTrue(e.until(10) { e.app.buttons["Bold"].firstMatch.exists && e.app.buttons["Bold"].firstMatch.isSelected }, "Bold is on")
        e.shot("ux-fields-02-marks")
        e.tapAfterTyping(e.app.buttons["Bold"].firstMatch)
        e.app.typeText("\n\n")
        says(e, body, "Dear Ada,\n- one\n- **two**\n" + quoted)
        e.tapAfterTyping(e.app.buttons["Template"].firstMatch)
        says(e, body, "Dear Ada,\n- one\n- **two**\nKind regards" + quoted)
        hears(e, "template")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the tile's button leaves the keyboard up")
        e.shot("ux-fields-03-template")
        e.app.buttons["Close"].firstMatch.tap()
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForNonExistence(timeout: 10), "the sheet takes its keyboard with it")
    }

    @MainActor
    func test02AReplyOnAScreen() throws {
        let e = try open("Reply on a screen")
        write(e, "ux-fields-04")
        e.tapAfterTyping(e.app.buttons["keyboard-hide"].firstMatch)
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForNonExistence(timeout: 10), "Hide keyboard")
        hears(e, "focus false")
        e.shot("ux-fields-05-hidden")
    }

    @MainActor
    func test03Recipients() throws {
        let e = try open("Recipients")
        let to = e.app.textFields["To"].firstMatch
        XCTAssertTrue(to.waitForExistence(timeout: 20), "To")
        to.tap()
        to.typeText("ada@analytical.example,")
        hears(e, "add ada@analytical.example")
        says(e, to, "")
        to.typeText("gr")
        let grace = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Grace Hopper")).firstMatch
        XCTAssertTrue(grace.waitForExistence(timeout: 10), "Grace is offered")
        e.shot("ux-fields-06-offered")
        grace.tap()
        hears(e, "add grace@navy.example")
        let token = e.app.buttons["Grace Hopper, grace@navy.example"].firstMatch
        XCTAssertTrue(token.waitForExistence(timeout: 10), "her token, read out with her address")
        to.typeText(XCUIKeyboardKey.delete.rawValue)
        XCTAssertTrue(e.until(5) { token.isSelected }, "a backspace selects the last token")
        XCTAssertFalse(heard(e).contains("remove"), "…and removes nothing: \(heard(e))")
        e.shot("ux-fields-07-selected")
        to.typeText(XCUIKeyboardKey.delete.rawValue)
        hears(e, "remove grace@navy.example")
        let ada = e.app.buttons["ada@analytical.example"].firstMatch
        ada.tap()
        hears(e, "tap ada@analytical.example")
        e.app.buttons["Remove ada@analytical.example"].firstMatch.tap()
        hears(e, "remove ada@analytical.example")

        // a paste taken apart
        #if canImport(UIKit)
        UIPasteboard.general.string = "Ada <ada@x.org>, bob@y.org; \"Zed, Carol\" <carol@z.org>"
        #endif
        to.tap()
        to.press(forDuration: 1.2)
        let paste = e.app.menuItems["Paste"].firstMatch
        XCTAssertTrue(paste.waitForExistence(timeout: 10), "Paste")
        paste.tap()
        hears(e, "add carol@z.org (Zed, Carol) | add bob@y.org | add ada@x.org (Ada)")
        e.shot("ux-fields-08-pasted")

        // left half typed: kept; left with an address: added
        let other = e.app.textFields["Other"].firstMatch
        to.tap()
        to.typeText("dan")
        e.tapAfterTyping(other)
        says(e, to, "dan")
        to.tap()
        to.typeText("@d.org")
        e.tapAfterTyping(other)
        hears(e, "add dan@d.org")
    }

    @MainActor
    func test04Contacts() throws {
        let e = try open("Recipients")
        let button = e.app.buttons["Contacts"].firstMatch
        XCTAssertTrue(button.waitForExistence(timeout: 20), "Contacts")
        button.tap()
        // The simulator's own: Kate Bell has one address, David Taylor none. The list is known by her firm, which only it
        // says: her name is in the tile too, once she is added.
        let kate = e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "Creative Consulting")).firstMatch
        XCTAssertTrue(kate.waitForExistence(timeout: 30), "the system's list, with no permission asked")
        e.shot("ux-fields-09-contacts")
        kate.tap()
        let done = e.app.buttons["Done"].firstMatch
        if done.waitForExistence(timeout: 5) { done.tap() } else { e.app.buttons["Add"].firstMatch.tap() }
        hears(e, "add kate-bell@mac.com (Kate Bell)", 20)
        XCTAssertTrue(e.app.buttons["Kate Bell, kate-bell@mac.com"].firstMatch.waitForExistence(timeout: 10), "her token")
        e.shot("ux-fields-10-contact")
        // and nobody: the list pulled down, which leaves the button as good as before
        for n in 1...2 {
            XCTAssertTrue(e.until(10) { !kate.exists && button.isHittable && button.isEnabled }, "the list has gone and the button waits for nothing, \(n)")
            button.tap()
            XCTAssertTrue(kate.waitForExistence(timeout: 30), "the list again, \(n)")
            let w = e.app.windows.firstMatch
            w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.13)).press(forDuration: 0.1, thenDragTo: w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)))
            XCTAssertTrue(e.until(10) { !kate.exists && button.isHittable && button.isEnabled }, "pulled down it closes, and says so, \(n)")
        }
        XCTAssertEqual(heard(e), "add kate-bell@mac.com (Kate Bell)", "…and adds nobody")
    }

    @MainActor
    func test05KindsAndLimits() throws {
        let e = try open("Kinds")
        let city = e.app.textFields["City"].firstMatch
        XCTAssertTrue(city.waitForExistence(timeout: 20), "City")
        city.tap()
        city.typeText("Lo")
        let lodz = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Łódź")).firstMatch
        XCTAssertTrue(lodz.waitForExistence(timeout: 10), "a city is offered")
        e.shot("ux-fields-11-suggestion")
        lodz.tap()
        hears(e, "suggestion Lodz | change Lodz")
        says(e, city, "Lodz")
        XCTAssertTrue(lodz.waitForNonExistence(timeout: 5), "nothing more to offer")

        let short = e.app.textFields["Short"].firstMatch
        short.tap()
        short.typeText("abcdefg")
        says(e, short, "abcde")
        XCTAssertTrue(e.app.staticTexts["5 of 5 characters, the limit"].firstMatch.exists, "the count, in words")
        e.tapAfterTyping(e.app.buttons["keyboard-hide"].firstMatch)

        let set = e.app.buttons["When: choose a day and a time"].firstMatch
        XCTAssertTrue(set.waitForExistence(timeout: 10), "no day that nobody chose")
        set.tap()
        hears(e, "when 20")
        e.shot("ux-fields-12-when")

        e.app.swipeUp()
        let day = e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "March 11")).firstMatch
        XCTAssertTrue(day.waitForExistence(timeout: 10), "the month in place, at the first day there is")
        day.tap()
        e.shot("ux-fields-13-month")
        e.app.swipeDown() // (what it heard is at the top of the form)
        hears(e, "day 2027-03-11")
    }

    @MainActor
    func test06AGrowingPage() throws {
        let e = try open("Long")
        let page = e.app.textViews.firstMatch
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 20), "the keyboard is up")
        // (more than an iPad has room for over its keyboard)
        e.app.typeText((1...49).map { "Line \($0)" }.joined(separator: "\n"))
        XCTAssertTrue(e.until(20) { self.value(page).hasSuffix("Line 49") }, "typed: \(value(page).suffix(20))")
        e.plugInKeyboard(pasting: "\nLine 50", into: page)
        e.shot("ux-fields-14-long")
        // XCUITest cuts a text view's frame to what of it is seen, so its height is told by its neighbours: the caption
        // over it, long gone above the window, and the words under it, right below its last line. A text of a set
        // height that scrolled in itself would leave both where they were.
        let over = e.app.staticTexts["Heard: nothing"], under = e.app.staticTexts["The end of the page"]
        XCTAssertTrue(e.until(5) { under.frame.minY - over.frame.maxY > 1000 }, "fifty lines high, it scrolls nothing itself: \(over.frame) \(under.frame)")
        let window = e.app.windows.firstMatch.frame
        let end = { page.frame.maxY } // (of what is seen: its last line's, with the words below it right there)
        let keyboard = { e.softKeyboard()?.minY ?? window.maxY }
        XCTAssertTrue(e.until(12) { e.softKeyboard() != nil && end() <= keyboard() + 1 && end() > keyboard() - 200 && abs(under.frame.minY - end() - 12) < 4 },
                      "its last line, where the caret is, stands above the keyboard: \(end()), \(under.frame) and \(keyboard())")
        // and at its other end: the caret put there from the keyboard, above what is seen
        XCTAssertLessThanOrEqual(page.frame.minY, 0, "its first line is not seen")
        e.app.typeKey(XCUIKeyboardKey.upArrow.rawValue, modifierFlags: .command)
        e.app.typeKey(XCUIKeyboardKey.downArrow.rawValue, modifierFlags: [])
        e.app.typeText("Here ")
        XCTAssertTrue(e.until(5) { self.value(page).hasPrefix("Line 1\nHere Line 2\n") }, "typed in the second line: \(value(page).prefix(30))")
        XCTAssertTrue(e.until(5) { page.frame.minY > 0 }, "the page came back to its caret: \(page.frame)")
        e.shot("ux-fields-15-middle")
    }
}
