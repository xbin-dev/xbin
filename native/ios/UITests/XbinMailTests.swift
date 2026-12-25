#if canImport(ObjectiveC)
import ObjectiveC
#endif
import XCTest

/// An inbox as a native view, used as a person uses one (D419): the tile
/// apps/mail (scripts/testdata/e2e-tiles/mail), written with the vocabulary
/// alone. Each piece has tests of its own (XbinUx…Tests); here they are
/// together, on one tile, in the order of a morning's mail.
final class XbinMailTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func open(_ hash: String = "") throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/mail\(hash)")!)
        return e
    }

    @MainActor
    private func row(_ e: E2E, _ who: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", who)).firstMatch
    }

    @MainActor
    private func button(_ e: E2E, _ label: String) -> XCUIElement { e.app.buttons[label].firstMatch }

    /// The list: archive by a swipe and take it back, filter, pick two and archive them.
    @MainActor
    func test01TheList() throws {
        let e = try open()
        let ada = row(e, "Ada Okafor")
        XCTAssertTrue(ada.waitForExistence(timeout: 60), "the inbox")
        XCTAssertTrue(ada.label.contains("Unread"), "read out as unread: \(ada.label)")
        e.shot("mail-01-inbox")

        // (from inside the row: the last points before a column's edge are where an iPad takes the column itself, to resize it)
        ada.coordinate(withNormalizedOffset: CGVector(dx: 0.85, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: ada.coordinate(withNormalizedOffset: CGVector(dx: 0.02, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 10), "archived, with a way back")
        XCTAssertTrue(e.until(5) { !ada.exists }, "the row is gone")
        e.shot("mail-02-archived")
        undo.tap()
        XCTAssertTrue(ada.waitForExistence(timeout: 10), "it is back")

        button(e, "Invoices").tap()
        XCTAssertTrue(e.until(10) { !ada.exists && row(e, "Elena Marsh").exists }, "the filter")
        e.shot("mail-03-filtered")
        // (a narrow column's filters moved along to the one that was tapped)
        for _ in 0..<4 where !e.hittableInWindow(button(e, "All")) { button(e, "Invoices").swipeRight() }
        button(e, "All").tap()
        XCTAssertTrue(ada.waitForExistence(timeout: 10))

        button(e, "Select").tap()
        XCTAssertTrue(button(e, "Done").waitForExistence(timeout: 10))
        e.settled(ada)
        ada.tap()
        row(e, "Elena Marsh").tap()
        XCTAssertTrue(e.element("2 selected").waitForExistence(timeout: 10), "the title counts them")
        e.shot("mail-04-picked")
        button(e, "Archive").tap()
        XCTAssertTrue(e.until(10) { !ada.exists && !row(e, "Elena Marsh").exists }, "both archived")
        XCTAssertTrue(button(e, "Undo").waitForExistence(timeout: 10))
    }

    /// A letter as it was written, among native rows; then the next one.
    @MainActor
    func test02TheLetter() throws {
        let e = try open("#m=m3")
        let web = e.app.webViews.firstMatch
        XCTAssertTrue(web.staticTexts["Dear friends,"].waitForExistence(timeout: 60), "the letter's own page")
        XCTAssertTrue(e.until(10) { web.frame.height > 300 }, "as tall as it is: \(web.frame)")
        XCTAssertLessThanOrEqual(web.frame.width, e.app.windows.firstMatch.frame.width, "no wider than the screen")
        e.shot("mail-05-letter")
        button(e, "Load pictures").tap()
        XCTAssertTrue(e.until(10) { !e.app.buttons["Load pictures"].exists }, "asked once")

        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/mail#m=m1")!)
        let file = e.containing("Slipway-plan-v7.pdf")
        XCTAssertTrue(e.containing("The surveyor was here").waitForExistence(timeout: 30), "the other letter")
        for _ in 0..<4 where !file.exists || !file.isHittable { e.app.swipeUp() }
        e.shot("mail-06-files")
        file.tap()
        // (its way out is a cross or a word, by the iOS)
        let out = e.app.buttons.matching(NSPredicate(format: "label ==[c] 'done' OR label ==[c] 'close'")).firstMatch
        XCTAssertTrue(out.waitForExistence(timeout: 20), "the viewer")
        // (the words on the page itself: until they are there it only says that it loads)
        XCTAssertTrue(e.app.webViews.staticTexts["Slipway plan, version 7"].firstMatch.waitForExistence(timeout: 20), "the drawing's first page")
        e.shot("mail-07-viewer")
        out.tap()
        XCTAssertTrue(e.until(10) { file.isHittable }, "back in the letter")
    }

    /// A reply: the caret above the quote with the keyboard up, one more
    /// person, a swipe down that asks first, then sent and taken back.
    @MainActor
    func test03TheReply() throws {
        let e = try open("#m=m1")
        XCTAssertTrue(e.containing("The surveyor was here").waitForExistence(timeout: 60), "the letter")
        button(e, "Reply").tap()
        // (the letter under the sheet is a text view too, its words selectable)
        let body = e.app.textViews.matching(NSPredicate(format: "value CONTAINS %@", "Ada Okafor wrote:")).firstMatch
        XCTAssertTrue(body.waitForExistence(timeout: 20), "the sheet")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the keyboard is up by itself")
        e.app.typeText("On Thursday.")
        XCTAssertTrue(e.until(10) { (body.value as? String ?? "").hasPrefix("On Thursday.") }, "typed above the quote: \(body.value ?? "")")
        XCTAssertTrue(e.containing("Ada Okafor").exists, "to whom")
        e.shot("mail-08-reply")

        // asked twice: a question that was answered is asked anew, one that still waited would be in the way of the second
        let bin = button(e, "Delete draft"), stay = button(e, "Keep writing")
        for time in ["once", "again"] {
            button(e, "Cancel").tap()
            XCTAssertTrue(bin.waitForExistence(timeout: 10), "words are not thrown away unasked, \(time)")
            if time == "once" { e.shot("mail-09-asked") }
            // the way out: its own words, or a tap beside a popover (an iPad's), which has none
            if stay.exists { stay.tap() } else { e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12)).tap() }
            XCTAssertTrue(e.until(10) { !bin.exists && (body.value as? String ?? "").hasPrefix("On Thursday.") }, "still there, \(time)")
        }

        button(e, "Send").tap()
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 10), "sent, with a way back")
        undo.tap()
        XCTAssertTrue(e.until(15) { (body.value as? String ?? "").hasPrefix("On Thursday.") }, "the letter is back as it was")
    }

    /// The assistant: a suggested rewrite gone through, change by change.
    @MainActor
    func test04TheAssistant() throws {
        let e = try open("#m=agent")
        let accept = button(e, "Accept")
        XCTAssertTrue(accept.waitForExistence(timeout: 60), "a rewrite to go through")
        XCTAssertTrue(e.containing("1 of 5").exists, "five changes")
        e.shot("mail-10-assistant")
        for _ in 0..<4 { accept.tap() }
        button(e, "Reject").tap()
        e.shot("mail-11-decided")
        let composer = e.app.textViews.firstMatch
        composer.tap()
        composer.typeText("Thank you")
        e.shot("mail-12-asked")
        XCTAssertTrue(e.until(10) { (composer.value as? String ?? "").contains("Thank you") })
    }
}
