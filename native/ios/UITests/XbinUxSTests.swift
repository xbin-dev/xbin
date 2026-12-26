import XCTest

/// Screens, menus and pickers in the app (D419), with the gestures a person
/// makes: the e2e xbind's apps/ux-s (scripts/testdata/e2e-tiles/ux-s) shows a
/// scene a deep link and, in each, the last thing it heard — which is what
/// these tests read.
final class XbinUxSTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func scene(_ name: String, size: String? = nil) throws -> E2E {
        let e = try E2E(self)
        if let size { e.app.launchArguments += ["-UIPreferredContentSizeCategoryName", size] }
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-s#\(name)")!)
        XCTAssertTrue(e.containing("nothing yet").waitForExistence(timeout: 60), "the scene \(name)")
        return e
    }

    /// The tile heard `what` (its row, or a letter's bar, says so).
    @MainActor
    private func heard(_ e: E2E, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        if !e.containing(what).waitForExistence(timeout: 10) {
            e.shot("ux-s-fail")
            print("xbin-ux-s wanted \(what):\n\(e.app.debugDescription)")
            XCTFail("the tile heard: \(what)", file: file, line: line)
        }
    }

    // MARK: A list's filters and search

    @MainActor
    func test01FiltersBannerAndBars() throws {
        let e = try scene("filters")
        let all = e.app.buttons["All"], unread = e.app.buttons["Unread, 12"]
        XCTAssertTrue(unread.waitForExistence(timeout: 10) && all.isSelected && !unread.isSelected, "All is the chosen filter")
        e.shot("ux-s-01-filters")
        let window = e.app.windows.firstMatch.frame
        unread.tap()
        heard(e, #"1 chips {"value":"unread"}"#)
        XCTAssertTrue(e.until(5) { unread.isSelected && !all.isSelected }, "…and now Unread, said to VoiceOver too")
        // sideways, to the screen's edge
        let sent = e.app.buttons["Sent"]
        for _ in 0..<4 where !(sent.exists && sent.frame.maxX <= window.maxX && sent.frame.minX > 0) { e.app.buttons["Flagged"].swipeLeft() }
        sent.tap()
        heard(e, #"2 chips {"value":"sent"}"#)
        e.shot("ux-s-02-filters-scrolled")

        // the banner: its words, its buttons, its close button
        e.app.buttons["Try now"].tap()
        heard(e, "3 try now")
        e.containing("You are offline").tap()
        heard(e, "4 notice tap")
        e.app.buttons["Close"].firstMatch.tap()
        heard(e, "5 notice dismiss")
        XCTAssertTrue(e.until(5) { !e.app.buttons["Try now"].exists }, "the banner is gone")

        // the bottom bar: words between its buttons, the one that stands out
        XCTAssertTrue(e.app.staticTexts["Updated just now"].exists, "words in the bar")
        e.app.buttons["New message"].tap()
        heard(e, "6 compose")
        e.app.buttons["Filter"].tap()
        heard(e, "7 filter")
        // the rows go under the filters, which leave with them
        e.app.swipeUp()
        XCTAssertTrue(e.until(5) { !unread.exists || !unread.isHittable }, "the filters scroll away with the rows")
    }

    @MainActor
    func test02SearchTokensAndFocus() throws {
        let e = try scene("filters")
        let field = e.app.searchFields["Search mail"]
        // no room in the bar, beside its words: under the title, over the chips, its filters in sight
        theBar(e, field)
        let says = { field.value as? String ?? "" }
        XCTAssertTrue(says().contains("from Ada") && says().contains("This week"), "both filters are in it: \(says())")
        e.app.buttons["Open search"].tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the search opens with the keyboard up")
        heard(e, "1 open search")
        e.shot("ux-s-03-search-open")
        // the caret stands after the tokens: a delete takes the last one, and that is all the tile hears
        field.typeText(XCUIKeyboardKey.delete.rawValue)
        if !e.containing("remove-token").waitForExistence(timeout: 3) { field.typeText(XCUIKeyboardKey.delete.rawValue) } // (the first one selects it)
        heard(e, #"2 remove-token {"id":"week"}"#)
        field.typeText("lunch")
        heard(e, #"7 search {"value":"lunch"}"#)
        field.typeText("\n")
        heard(e, #"8 submit {"value":"lunch"}"#)
        e.shot("ux-s-04-search-tokens")
        // closed: what was in it is gone, and the tile hears so, once each
        closeSearch(e, field)
        heard(e, #"10 search {"value":""}"#)
        XCTAssertTrue(e.until(5) { field.exists && !says().contains("from Ada") }, "nothing left in it: \(says())")
        e.shot("ux-s-04b-search-closed")
        // and opened again, by a tap and by the tile
        field.tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "a tap opens it")
        closeSearch(e, field)
        XCTAssertTrue(e.until(10) { e.softKeyboard() == nil && e.app.buttons["Open search"].isHittable }, "closed")
        e.app.buttons["Open search"].tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the tile opens it again")
        heard(e, "11 open search")
    }

    /// Closes an open search: the ✕ at the end of its line, by its place
    /// (what the system calls it depends on where the field stands). An
    /// iPad's line has one only while something is in it; an empty search
    /// closes there as the keyboard goes, by a drag down the rows.
    @MainActor
    private func closeSearch(_ e: E2E, _ field: XCUIElement) {
        let window = e.app.windows.firstMatch
        if window.frame.width > 700, !e.app.buttons["Clear text"].exists { return e.app.swipeDown() }
        window.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0)).withOffset(CGVector(dx: window.frame.maxX - 38, dy: field.frame.midY)).tap()
    }

    /// The bottom bar's buttons and words one after another, inside the
    /// window; the search field as wide as the rows, over the filters.
    @MainActor
    private func theBar(_ e: E2E, _ field: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        let compose = e.app.buttons["New message"], filter = e.app.buttons["Filter"], words = e.app.staticTexts["Updated just now"]
        // (that each can be tapped: test01)
        XCTAssertTrue(e.until(5) { compose.exists && filter.exists && words.exists && field.exists }, "the bar and the field", file: file, line: line)
        let window = e.app.windows.firstMatch.frame, all = "\(filter.frame) \(words.frame) \(compose.frame) \(field.frame)"
        XCTAssertTrue(filter.frame.maxX <= words.frame.minX && words.frame.maxX <= compose.frame.minX && compose.frame.maxX <= window.maxX, "one after another: \(all)", file: file, line: line)
        XCTAssertTrue(window.contains(field.frame) && field.frame.width > window.width - 60 && field.frame.maxY <= e.app.buttons["All"].frame.minY,
                      "under the title: \(all)", file: file, line: line)
        XCTAssertEqual(e.app.searchFields.matching(NSPredicate(format: "label == 'Search mail'")).count, 1, "one search", file: file, line: line)
    }

    /// The same screen at the largest of the ordinary text sizes.
    @MainActor
    func test02bTheBarAtLargeText() throws {
        let e = try scene("filters", size: "UICTContentSizeCategoryXXXL")
        let field = e.app.searchFields["Search mail"]
        theBar(e, field)
        e.shot("ux-s-04c-bar-large")
        // (beside its filters: they take the middle of it)
        field.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.5)).tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "open")
        XCTAssertTrue(e.app.windows.firstMatch.frame.contains(field.frame), "inside the window: \(field.frame)")
        e.shot("ux-s-04d-search-large")
    }

    /// A filter chosen while searching: the field stays where it is, open,
    /// with the token in it.
    @MainActor
    func test02cASuggestionBecomesAToken() throws {
        let e = try scene("asks")
        let field = e.app.searchFields["Search people"]
        XCTAssertTrue(e.until(5) { field.isHittable }, "the field")
        e.shot("ux-s-04e-field")
        field.tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "open")
        field.typeText("a")
        let ada = e.app.buttons["from Ada"].firstMatch
        XCTAssertTrue(ada.waitForExistence(timeout: 5), "suggested")
        let was = field.frame
        ada.tap()
        heard(e, #"1 submit {"value":"ada"}"#)
        XCTAssertTrue(e.until(5) { field.exists && (field.value as? String ?? "").contains("from Ada") }, "in the field: \(String(describing: field.exists ? field.value : nil))")
        XCTAssertTrue(abs(field.frame.minY - was.minY) <= 1, "which hasn't moved: \(was) \(field.frame)")
        e.shot("ux-s-04f-token")
        closeSearch(e, field)
        heard(e, #"2 remove-token {"id":"ada"}"#)
        XCTAssertTrue(e.until(5) { field.isHittable }, "the field again")
    }

    // MARK: Menus and keys

    @MainActor
    func test03AMenuWithAButtonsTap() throws {
        let e = try scene("menus")
        let send = e.app.buttons["Send"]
        XCTAssertTrue(send.waitForExistence(timeout: 10))
        e.shot("ux-s-05-menus")
        send.tap()
        heard(e, "1 send")
        send.press(forDuration: 1.0)
        let tonight = e.app.buttons["Tonight"]
        XCTAssertTrue(tonight.waitForExistence(timeout: 5), "held, its menu opens")
        e.shot("ux-s-06-menu-held")
        tonight.tap()
        heard(e, "2 tonight")

        // choices and a toggle in a menu, ticked
        let view = e.app.buttons["View"]
        view.tap()
        let sender = e.app.buttons["Sender"]
        XCTAssertTrue(sender.waitForExistence(timeout: 5))
        XCTAssertTrue(e.app.staticTexts["Sort by"].exists, "its label over the choices")
        XCTAssertTrue(e.app.buttons["Date"].isSelected && !sender.isSelected, "the choice is ticked")
        e.shot("ux-s-07-menu-choices")
        sender.tap()
        heard(e, #"3 sort {"value":"from"}"#)
        view.tap()
        XCTAssertTrue(e.app.buttons["Files"].waitForExistence(timeout: 5))
        e.app.buttons["Files"].tap()
        heard(e, #"4 columns {"values":["from","files"]}"#)
        view.tap()
        let threads = e.element("Threads")
        XCTAssertTrue(threads.waitForExistence(timeout: 5))
        threads.tap()
        heard(e, #"5 threads {"value":false}"#)
    }

    @MainActor
    func test04KeysOnAHardwareKeyboard() throws {
        let e = try scene("menus")
        e.app.typeKey("r", modifierFlags: .command)
        heard(e, "1 first") // two have them: the first on screen
        e.app.typeKey("e", modifierFlags: .command) // its button is off
        e.app.typeKey("d", modifierFlags: [.command, .shift])
        heard(e, "2 delete")
        e.app.typeKey(" ", modifierFlags: [])
        heard(e, "3 pause")
        // in a text its own keys stay the text's; the ones with ⌘ still reach a button
        let field = e.app.textFields.firstMatch
        field.tap()
        field.typeText("oat")
        e.app.typeKey(" ", modifierFlags: [])
        e.app.typeKey("m", modifierFlags: [])
        XCTAssertTrue(e.until(5) { (field.value as? String) == "oat m" }, "the text's own space (\(String(describing: field.value)))")
        e.app.typeKey("r", modifierFlags: .command)
        heard(e, "4 first")
        // held, the keys of the screen are listed by the system
        XCUIElement.perform(withKeyModifiers: .command) {
            _ = e.app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 2.5)
            e.shot("ux-s-07b-keys-held")
        }
    }

    /// Keys by their names, by themselves, with no field in focus: those
    /// XCUITest can press. Its `typeKey` sends nothing for escape, delete,
    /// home, end, page up and page down (iOS 27.2: no press reaches
    /// UIApplication.sendEvent, and a field in focus deletes nothing), and
    /// return only as a line feed. On an iPad tab, the arrows, space and
    /// return may move or press the system's own focus instead (it took tab
    /// or an arrow once in five launches of six): what is certain there is a
    /// letter and a key with ⌘, wherever the focus has gone.
    @MainActor
    func test04bKeysByTheirNames() throws {
        let e = try scene("keys")
        let focus = e.app.windows.firstMatch.frame.width > 700
        let keys: [(String, String)] = [("return", "\n"), ("tab", "\t"), ("space", " "),
                                        ("up", XCUIKeyboardKey.upArrow.rawValue), ("down", XCUIKeyboardKey.downArrow.rawValue),
                                        ("left", XCUIKeyboardKey.leftArrow.rawValue), ("right", XCUIKeyboardKey.rightArrow.rawValue)]
        for (i, key) in keys.enumerated() {
            e.app.typeKey(key.1, modifierFlags: [])
            if !focus { heard(e, "\(i + 1) key \(key.0) {}") }
        }
        e.app.typeKey("j", modifierFlags: [])
        heard(e, "key j {}")
        e.app.typeKey(XCUIKeyboardKey.downArrow.rawValue, modifierFlags: .command)
        heard(e, "key cmd+down {}")
    }

    // MARK: One letter a page

    @MainActor
    func test05APagerOfLetters() throws {
        let e = try scene("letters")
        let first = e.app.staticTexts["Letter 1"]
        XCTAssertTrue(first.waitForExistence(timeout: 10))
        e.shot("ux-s-08-letters")
        // a page scrolls by itself, up and down
        let top = first.frame.minY
        e.app.swipeUp()
        XCTAssertTrue(e.until(5) { !first.exists || first.frame.minY < top - 50 }, "the letter scrolls")
        e.app.swipeLeft()
        heard(e, #"1 page {"key":"m2"}"#)
        let second = e.app.staticTexts["Letter 2"]
        XCTAssertTrue(second.waitForExistence(timeout: 5) && e.until(5) { second.isHittable }, "the next letter, at its top")

        // a swipe on what scrolls sideways itself moves that, never the page
        let code = e.containing("column 1  |")
        XCTAssertTrue(code.exists, "a line wider than the screen")
        e.shot("ux-s-09-letter-wide")
        let row = code.frame
        for _ in 0..<5 { e.drag(from: CGPoint(x: 300, y: row.midY), to: CGPoint(x: 60, y: row.midY)) } // past its end
        XCTAssertTrue(e.containing(#"1 page {"key":"m2"}"#).exists && second.isHittable, "the page stayed")
        e.shot("ux-s-10-letter-wide-scrolled")

        // VoiceOver's way: the marks are adjustable
        let marks = e.app.descendants(matching: .any)["pager-marks"]
        XCTAssertTrue(marks.waitForExistence(timeout: 5), "the pager's place, for VoiceOver")
        XCTAssertEqual(marks.value as? String, "2 of 200")

        // the tile turns it, far: only what is near is built
        e.app.buttons["To 100"].tap()
        XCTAssertTrue(e.app.staticTexts["Letter 100"].waitForExistence(timeout: 10) && e.until(5) { e.app.staticTexts["Letter 100"].isHittable }, "the tile's page")
        XCTAssertEqual(marks.value as? String, "100 of 200")
        XCTAssertFalse(e.app.staticTexts["Letter 50"].exists, "a page far from the front is not built")
        e.app.swipeRight()
        heard(e, #"page {"key":"m99"}"#)
    }

    // MARK: Sheets

    /// The sheet Note: the smallest box its bar is in. It ends at a phone's
    /// lower edge; on an iPad it is a card over the middle of the window.
    @MainActor
    private func card(_ e: E2E) -> CGRect {
        e.app.otherElements.containing(.navigationBar, identifier: "Note").allElementsBoundByIndex.map(\.frame).min { $0.height < $1.height } ?? .null
    }

    @MainActor
    func test06ASheetThatFitsAndHolds() throws {
        let e = try scene("sheets")
        let window = e.app.windows.firstMatch.frame
        e.app.buttons["New note"].tap()
        let title = e.app.navigationBars["Note"]
        XCTAssertTrue(title.waitForExistence(timeout: 10), "the sheet")
        e.settled(title)
        e.shot("ux-s-11-sheet-fit")
        let short = title.frame.minY
        let last = e.app.buttons["Add sixty lines"]
        XCTAssertTrue(short > window.height * 0.35, "as tall as what it holds (its top at \(short) of \(window.height))")
        XCTAssertTrue(last.isHittable && (0..<90).contains(card(e).maxY - last.frame.maxY), "…down to its last line (\(last.frame) in \(card(e)))")
        // it follows what it holds
        e.app.buttons["Add lines"].tap()
        XCTAssertTrue(e.until(5) { title.frame.minY < short - 30 }, "three lines more: taller")
        e.settled(title)
        e.shot("ux-s-12-sheet-fit-more")

        // nothing unsaved: a swipe down closes it
        title.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.05, thenDragTo: e.app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)), withVelocity: .fast, thenHoldForDuration: 0)
        XCTAssertTrue(e.until(10) { !title.exists }, "swiped away")
        heard(e, "3 dismiss")

        // something unsaved: it stays, and the tile hears of it
        e.app.buttons["New note"].tap()
        let field = e.app.textFields.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 10))
        field.tap()
        field.typeText("Milk")
        e.settled(title)
        title.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.05, thenDragTo: e.app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)), withVelocity: .fast, thenHoldForDuration: 0)
        heard(e, "In the sheet: 5 attempt")
        XCTAssertTrue(title.exists && (field.value as? String) == "Milk", "the sheet and what was written stayed")
        e.shot("ux-s-13-sheet-holds")

        // taller than the screen: held to it, and it scrolls
        if e.softKeyboard() != nil { field.typeText("\n") }
        e.tapAfterTyping(e.app.buttons["Add sixty lines"])
        XCTAssertTrue(e.until(5) { title.frame.minY < window.height * 0.25 }, "as tall as it may be: \(title.frame) in \(window)")
        e.settled(title)
        let end = e.app.staticTexts["Line 60"]
        for _ in 0..<8 where !e.hittableInWindow(end) { e.app.swipeUp() }
        XCTAssertTrue(e.until(5) { !e.app.buttons["Add sixty lines"].isHittable }, "its body scrolls")
        e.settled(end)
        XCTAssertTrue(e.hittableInWindow(end) && end.frame.maxY <= card(e).maxY, "…to its last line: \(end.frame) in \(card(e))")
        e.shot("ux-s-14-sheet-capped")
        // its own button still closes it
        e.app.buttons["Cancel"].tap()
        XCTAssertTrue(e.until(10) { !title.exists }, "closed by the tile")
        heard(e, "7 cancel")
    }

    // MARK: Pickers

    @MainActor
    func test07PickersInASheet() throws {
        let e = try scene("pickers")
        e.shot("ux-s-15-pickers")
        e.app.buttons["Folder"].tap()
        let search = e.frontSearchFields.firstMatch
        XCTAssertTrue(search.waitForExistence(timeout: 10), "a search over many options")
        XCTAssertTrue(e.app.buttons["Work"].isSelected, "opened at the chosen one")
        e.shot("ux-s-16-picker-sheet")
        search.tap()
        search.typeText("30 days")
        let junk = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Junk'")).firstMatch
        XCTAssertTrue(junk.waitForExistence(timeout: 5) && e.until(5) { !e.app.buttons["Bills"].exists }, "found by its line")
        junk.tap()
        heard(e, #"1 folder {"value":"junk"}"#)
        XCTAssertEqual(e.app.buttons["Folder"].value as? String, "Junk")

        // several: ticked, and heard once, on Done
        e.app.buttons["Labels"].tap()
        let urgent = e.app.buttons["Urgent"]
        XCTAssertTrue(urgent.waitForExistence(timeout: 10) && e.app.buttons["Later"].isSelected)
        urgent.tap()
        e.app.buttons["Money"].tap()
        e.app.buttons["Later"].tap()
        XCTAssertTrue(e.until(5) { urgent.isSelected && !e.app.buttons["Later"].isSelected }, "ticked as tapped")
        e.shot("ux-s-17-picker-several")
        e.app.buttons["Done"].tap()
        heard(e, #"2 labels {"values":["urgent","money"]}"#)
        XCTAssertEqual(e.app.buttons["Labels"].value as? String, "Urgent, Money")

        e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Everything'")).firstMatch.tap()
        heard(e, #"3 notify {"value":"all"}"#)
        let wheel = e.app.pickerWheels.firstMatch
        if !(wheel.exists && wheel.isHittable) { e.app.swipeUp() }
        XCTAssertTrue(wheel.waitForExistence(timeout: 5), "the drum")
        wheel.adjust(toPickerWheelValue: "12:00")
        e.shot("ux-s-18-wheel")
        if !e.containing("Heard").exists { e.app.swipeDown() }
        heard(e, #"hour {"value":12}"#)
    }

    // MARK: Sideways, a timer, an empty state

    @MainActor
    func test08CardsPlacesAndATimer() throws {
        let e = try scene("trip")
        let monday = e.app.staticTexts["mon plan 1"]
        XCTAssertTrue(monday.waitForExistence(timeout: 10))
        e.shot("ux-s-19-trip")
        monday.swipeLeft()
        heard(e, #"1 day {"key":"tue"}"#)
        XCTAssertTrue(e.until(5) { e.app.staticTexts["tue plan 2"].isHittable }, "Tuesday, as tall as it is")
        e.shot("ux-s-20-trip-tuesday")
        let marks = e.app.descendants(matching: .any)["pager-marks"]
        XCTAssertEqual(marks.value as? String, "2 of 5")
        marks.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.5)).tap()
        heard(e, #"2 day {"key":"wed"}"#)

        let far = e.app.buttons["Kronborg"]
        for _ in 0..<4 where !e.hittableInWindow(far) { e.app.buttons["The Round Tower"].swipeLeft() }
        far.tap()
        heard(e, "3 place Kronborg")

        let timer = e.app.staticTexts.matching(NSPredicate(format: "label ENDSWITH ' left' OR label ENDSWITH ' ago'")).firstMatch
        XCTAssertTrue(timer.waitForExistence(timeout: 5), "the timer, in words")
        let was = timer.label
        XCTAssertTrue(e.until(5) { timer.label != was }, "it runs (\(was))")

        if !e.app.buttons["Buy one"].isHittable { e.app.swipeUp() }
        e.app.buttons["Buy one"].tap()
        e.shot("ux-s-21-empty")
        if !e.containing("4 buy").exists { e.app.swipeDown() }
        heard(e, "4 buy")
    }

    /// An iPad: the preview's and the app's sidebar button aside, the same
    /// scene in a wide window (XBIN_SIM_ENSURE an iPad; skipped on a phone).
    @MainActor
    func test09Wide() throws {
        let e = try scene("filters")
        try XCTSkipIf(e.app.windows.firstMatch.frame.width < 700, "a phone")
        e.shot("ux-s-pad-01-filters")
        e.app.buttons["Unread, 12"].tap()
        heard(e, #"1 chips {"value":"unread"}"#)
    }
}

extension E2E {
    /// A slow drag between two points of the window, a finger that holds at the end.
    func drag(from: CGPoint, to: CGPoint) {
        let origin = app.windows.firstMatch.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0))
        origin.withOffset(CGVector(dx: from.x, dy: from.y))
            .press(forDuration: 0.05, thenDragTo: origin.withOffset(CGVector(dx: to.x, dy: to.y)), withVelocity: .default, thenHoldForDuration: 0.05)
    }
}
