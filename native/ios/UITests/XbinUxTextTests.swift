import XCTest

/// Words, letters and suggested edits by a person's own gestures (D419),
/// against the e2e xbind (native/AGENTS.md → "Mac mini"): the tile
/// apps/ux-text (scripts/testdata/e2e-tiles/ux-text) says in its first row
/// what it heard last.
///
/// - words: a tap on a link in plain text; a selection drawn across a
///   heading, a paragraph and a list, and Quote from the menu over it;
/// - a letter in HTML among a list's rows: as tall as its page, the screen
///   scrolls with a finger on it, its link and its words are the tile's, it
///   is the same page after its row was off the screen, and it follows a
///   turn of the phone; a page of the tile's own grows with what it shows;
/// - edits: a tap on a change, Accept, Reject, Next, and what the reply says;
/// - marks: highlighted words, tapped in a text, a document, one to select in
///   and a message; a link in one is still a link.
final class XbinUxTextTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func open(_ hash: String) throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-text#\(hash)")!)
        return e
    }

    /// The tile heard something with these words.
    @MainActor
    private func hears(_ e: E2E, _ words: String, _ why: String, file: StaticString = #filePath, line: UInt = #line) {
        let row = e.containing(words)
        let ok = row.waitForExistence(timeout: 15)
        if !ok { print("xbin-ux \(why):\n\(e.app.debugDescription)") }
        XCTAssertTrue(ok, why, file: file, line: line)
    }

    /// An item of the menu over selected words.
    @MainActor
    private func choose(_ e: E2E, _ item: String) {
        let menu = e.app.menuItems[item], button = e.app.buttons[item]
        XCTAssertTrue(e.until(10) { menu.exists || button.exists }, "\(item) in the menu over the words")
        (menu.exists ? menu : button).tap()
    }

    @MainActor
    func test01WordsAreTappedAndSelected() throws {
        let e = try open("words")
        XCTAssertTrue(e.containing("nothing yet").waitForExistence(timeout: 60), "the words screen")
        // a link in plain text
        let mail = e.app.links["ada@example.com"]
        XCTAssertTrue(mail.waitForExistence(timeout: 10), "the mail address is a link")
        e.shot("ux-text-01-words")
        mail.tap()
        hears(e, "link mailto:ada@example.com", "a tap on it is the tile's")
        // a selection from the heading over a paragraph and the list into the last lines
        let from = e.app.staticTexts["What moves"], to = e.app.staticTexts["Then the old store is read only."]
        XCTAssertTrue(from.exists && to.exists, "the document is read a paragraph at a time")
        from.coordinate(withNormalizedOffset: CGVector(dx: 0.1, dy: 0.5))
            .press(forDuration: 1, thenDragTo: to.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.5)
        e.shot("ux-text-02-selected")
        choose(e, "Quote")
        hears(e, "quote: What moves / The archive goes to the new store on Friday. / 1. Stop the importer. / 2. Compare the counts.", "one selection across paragraphs and a list")
        // and a word of plain text
        let plain = e.app.staticTexts["Plainwords here."]
        plain.coordinate(withNormalizedOffset: CGVector(dx: 0.1, dy: 0.5)).doubleTap()
        choose(e, "Make a task")
        hears(e, "task: Plainwords", "the tile's second item")
    }

    @MainActor
    func test02ALetterLiesAmongTheRows() throws {
        let e = try open("letter")
        let page = e.app.webViews.firstMatch
        XCTAssertTrue(page.waitForExistence(timeout: 60), "the letter's island")
        let line = page.staticTexts["Line 3 of the order"], after = e.containing("After the letter")
        XCTAssertTrue(line.waitForExistence(timeout: 20), "the letter drawn")
        XCTAssertTrue(e.until(10) { page.frame.height > 300 }, "as tall as its page (\(page.frame.height))")
        let tall = page.frame.height, wide = page.frame.width
        // 600 wide (and then 912 tall) in a phone's row: scaled down whole; in an iPad's as it is
        XCTAssertLessThan(tall, 912 * min(1, wide / 600) + 20, "scaled to the row (\(tall) at \(wide))")
        e.shot("ux-text-03-letter")
        page.links["Track the parcel"].tap()
        hears(e, "link https://shop.example/track/77120", "a link in it is the tile's")
        // its words
        page.staticTexts["Yourparcel is on its way."].coordinate(withNormalizedOffset: CGVector(dx: 0.05, dy: 0.5)).press(forDuration: 1.2)
        choose(e, "Quote")
        hears(e, "quote: Yourparcel", "its words are quoted")
        // a finger on the letter scrolls the screen
        let y = page.frame.minY
        line.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.05, thenDragTo: line.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: -8)))
        XCTAssertTrue(e.until(5) { page.frame.minY < y - 60 }, "the screen scrolled (\(y) → \(page.frame.minY))")
        XCTAssertTrue(e.until(5) { after.exists && abs(after.frame.minY - page.frame.maxY) < 40 }, "the next row lies under its end")
        e.shot("ux-text-04-letter-end")
        // its row leaves the screen and comes back
        for _ in 0..<6 where !(e.containing("Row 40").exists && e.containing("Row 40").isHittable) { e.app.swipeUp(velocity: .fast) }
        XCTAssertTrue(e.containing("Row 40").exists, "far below the letter")
        for _ in 0..<8 where !(e.containing("Before the letter").exists && e.containing("Before the letter").isHittable) { e.app.swipeDown(velocity: .fast) }
        XCTAssertTrue(page.exists && abs(page.frame.height - tall) <= 1, "the same height at once (\(page.frame.height), \(tall))")
        XCTAssertTrue(line.waitForExistence(timeout: 5), "and drawn")
        // turned: a wider row, and on a phone a taller letter; on an iPad the letter has its 600 either way
        addTeardownBlock { @MainActor in XCUIDevice.shared.orientation = .portrait } // (a failed step ends the test there: no `defer` runs)
        XCUIDevice.shared.orientation = .landscapeLeft
        let turned = e.until(15) { page.exists && page.frame.width > wide + 100 && (wide < 600 ? page.frame.height > tall * 1.2 : abs(page.frame.height - tall) <= 1) }
        e.shot("ux-text-05-letter-turned")
        XCTAssertTrue(turned, "turned: \(page.frame) after \(tall) at \(wide)")
        XCUIDevice.shared.orientation = .portrait
        XCTAssertTrue(e.until(15) { page.exists && abs(page.frame.height - tall) <= 1 }, "and back: \(page.frame)")
    }

    @MainActor
    func test03APageOfTheTilesOwnGrows() throws {
        let e = try open("page")
        let page = e.app.webViews.firstMatch, more = page.buttons["Show more"]
        XCTAssertTrue(more.waitForExistence(timeout: 60), "the tile's page, its scripts on")
        XCTAssertTrue(e.until(10) { page.frame.height > 60 && page.frame.height < 160 }, "as tall as what it shows, 100vh or not (\(page.frame.height))")
        let short = page.frame.height
        more.tap()
        XCTAssertTrue(e.until(10) { abs(page.frame.height - short - 300) < 3 }, "300 more (\(short) → \(page.frame.height))")
        XCTAssertTrue(e.containing("After the page").frame.minY >= page.frame.maxY - 1, "the next row under it")
        e.shot("ux-text-06-page")
    }

    @MainActor
    func test04SuggestedEdits() throws {
        let e = try open("edits")
        let first = e.app.buttons["replaces “thanks” with “Thank you”"]
        XCTAssertTrue(first.waitForExistence(timeout: 60), "the first change, read out")
        XCTAssertTrue(e.app.staticTexts["1 of 5"].exists, "in focus")
        e.shot("ux-text-07-edits")
        e.app.buttons["Accept"].tap()
        hears(e, "4 open", "accepted")
        XCTAssertTrue(e.containing("Thank you for the photos. We was").exists, "the reply so far")
        XCTAssertTrue(e.app.staticTexts["2 of 5"].waitForExistence(timeout: 5), "on to the next")
        e.app.buttons["Reject"].tap()
        hears(e, "3 open", "rejected")
        // a tap on a change goes to it
        let last = e.app.buttons["replaces “Cheers” with “Best regards,”"]
        last.tap()
        XCTAssertTrue(e.app.staticTexts["5 of 5"].waitForExistence(timeout: 5), "the tapped change is in focus")
        XCTAssertFalse(e.app.buttons["Next change"].isEnabled, "nothing after it")
        e.app.buttons["Previous change"].tap()
        XCTAssertTrue(e.app.staticTexts["4 of 5"].waitForExistence(timeout: 5), "one back")
        for n in ["2 open", "1 open", "0 open"] {
            e.app.buttons["Accept"].tap()
            hears(e, n, "accepted: \(n)")
        }
        e.shot("ux-text-08-edits-done")
        XCTAssertTrue(e.containing("We was hoping to come by next week. Would Friday after 5 suit you?").exists, "what was rejected stands as it was")
        // an accepted change, accepted again, is open again
        last.tapIfThere(or: e.app.buttons["replaces “Cheers” with “Best regards,”, accepted"])
        e.app.buttons["Accept"].tap()
        hears(e, "1 open", "open again")
    }

    @MainActor
    func test05HighlightedWords() throws {
        let e = try open("marks")
        let friday = e.app.links["by Friday"]
        XCTAssertTrue(friday.waitForExistence(timeout: 60), "a highlight that answers a tap")
        XCTAssertFalse(e.app.links["invoice"].exists, "one without an id is only marked")
        e.shot("ux-text-09-marks")
        friday.tap()
        hears(e, "mark threat", "in plain text")
        e.app.links["promised twice"].firstMatch.tap()
        hears(e, "mark promise", "in a document, its bold part")
        e.app.links["the invoice"].firstMatch.tap()
        hears(e, "link https://example.com/2041", "a link in a highlight is still a link")
        // the same document as one text to select in: its paragraphs are read one at a time
        let again = e.app.staticTexts["Again, the credit was promised twice"]
        XCTAssertTrue(e.revealInList(again), "the document to select in")
        again.coordinate(withNormalizedOffset: CGVector(dx: 0.85, dy: 0.5)).tap()
        hears(e, "mark promise", "a tap on it there")
        again.coordinate(withNormalizedOffset: CGVector(dx: 0.08, dy: 0.5)).doubleTap()
        choose(e, "Quote")
        hears(e, "quote: Again", "and its words are still selected")
        let monday = e.app.links["on Monday"]
        XCTAssertTrue(e.revealInList(monday), "the message")
        e.shot("ux-text-10-marks-message")
        monday.tap()
        hears(e, "mark date", "in a message")
    }
}

private extension XCUIElement {
    @MainActor
    func tapIfThere(or other: XCUIElement) { (exists ? self : other).tap() }
}
