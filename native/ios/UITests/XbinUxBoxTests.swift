import XCTest

/// The composer's box, the app's mic in it and the dock over it (D425,
/// D426), by a person's own gestures on apps/ux-box
/// (scripts/testdata/e2e-tiles/ux-box): the line at a screen's top says what
/// the tile heard last, numbered.
/// - test01: idle it is one line over the transcript's end; the caret gives
///   the text its lines and the controls a row, the keyboard right under it;
///   it grows to six lines; the last message stays above it; Send, and Hide
///   keyboard brings the one line back.
/// - test02: the mic: words come and the tile hears none of them until ✓;
///   ✕ gives it nothing; Home turns the mic off and leaves the words.
/// - test03: a tile that leaves the screen while it is heard keeps nothing.
/// - test04: the dock: half of the screen at most, all of the code by a tap,
///   the answers in sight; an answer with a word of why, over the keyboard;
///   the next one asked, then none.
/// - test05: a dock at a list's foot, in a sheet, in a tab, in a column.
/// - test06: the box full, and a phone on its side.
/// - test07: dark, and large text: pictures.
/// - test08: a dock comes and goes while one reads.
/// - test09: the motions, on film.
final class XbinUxBoxTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func open(_ place: String, says: String? = nil, look: [String] = []) throws -> E2E {
        let e = try E2E(self)
        if let says { e.app.launchArguments += ["-XbinDictates", says] }
        e.app.launchArguments += look
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#\(place)")!)
        XCTAssertTrue(e.containing(place == "sheet" ? "Open the sheet" : "nothing yet").waitForExistence(timeout: 60), "the tile's \(place)")
        return e
    }

    @MainActor private func box(_ e: E2E) -> XCUIElement { e.app.otherElements["composer-box"].firstMatch }
    @MainActor private func field(_ e: E2E) -> XCUIElement { e.app.textViews["Follow up"].firstMatch }

    /// The tile heard `what`.
    @MainActor private func heard(_ e: E2E, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(e.containing(what).waitForExistence(timeout: 10), "the tile heard: \(what)", file: file, line: line)
    }

    /// The last message lies above `what`, near it.
    @MainActor private func endsAbove(_ e: E2E, _ what: XCUIElement, _ why: String, file: StaticString = #filePath, line: UInt = #line) {
        let last = e.app.staticTexts["The last line."].firstMatch
        let ok = e.until(8) { last.exists && last.frame.maxY <= what.frame.minY + 1 && what.frame.minY - last.frame.maxY < 60 }
        XCTAssertTrue(ok, "\(why): the last line \(last.exists ? "\(last.frame)" : "gone") over \(what.frame)", file: file, line: line)
    }

    @MainActor
    func test01TheBox() throws {
        let e = try open("talk")
        let box = box(e), field = field(e)
        XCTAssertTrue(box.waitForExistence(timeout: 20), "the box")
        endsAbove(e, box, "idle")
        XCTAssertLessThanOrEqual(box.frame.height, 56, "one line while nobody writes")
        XCTAssertTrue(e.app.buttons["Dictate"].isHittable && e.app.buttons["Attach"].isHittable, "+ and the mic")
        XCTAssertFalse(e.app.buttons["Send"].exists, "Send's place is the mic's while nothing is written")
        let window = e.app.windows.firstMatch.frame
        XCTAssertGreaterThan(box.frame.maxY, window.maxY - 60, "at the screen's foot")
        e.shot("ux-box-01-idle")
        // the caret: the text has its lines, the controls the row under them
        field.tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the keyboard")
        XCTAssertTrue(e.until(5) { box.frame.height > 70 }, "two rows (\(box.frame.height))")
        e.settled(box)
        let kb = e.softKeyboard() ?? .zero
        XCTAssertLessThanOrEqual(box.frame.maxY, kb.minY, "over the keyboard")
        XCTAssertGreaterThan(box.frame.maxY, kb.minY - 120, "right over it (\(box.frame), \(kb))")
        endsAbove(e, box, "with the keyboard")
        e.shot("ux-box-02-caret")
        // it grows with the draft, to six lines
        field.typeText("One")
        XCTAssertTrue(e.app.buttons["Send"].waitForExistence(timeout: 5), "Send once something is written")
        heard(e, "input One")
        let one = box.frame.height
        field.typeText("\nTwo\nThree")
        XCTAssertTrue(e.until(5) { box.frame.height > one + 30 }, "three lines (\(one) → \(box.frame.height))")
        let three = box.frame.height
        field.typeText("\nFour\nFive\nSix")
        XCTAssertTrue(e.until(5) { box.frame.height > three + 30 }, "six")
        let six = box.frame.height
        field.typeText("\nSeven\nEight")
        XCTAssertLessThanOrEqual(abs(box.frame.height - six), 2, "and no more")
        endsAbove(e, box, "with six lines")
        e.shot("ux-box-03-six-lines")
        e.tapAfterTyping(e.app.buttons["Send"])
        heard(e, "send One")
        XCTAssertTrue(e.until(5) { box.frame.height < one + 4 }, "small again")
        // Hide keyboard: one line
        e.app.buttons["keyboard-hide"].firstMatch.tap()
        XCTAssertTrue(e.until(8) { box.frame.height <= 56 }, "one line again (\(box.frame.height))")
        endsAbove(e, box, "after the keyboard went")
        // the commands, over the box
        field.tap()
        field.typeText("/")
        let commands = e.app.descendants(matching: .any)["composer-commands"].firstMatch
        let there = commands.waitForExistence(timeout: 5)
        if !there { e.shot("ux-box-04-no-commands"); print("ux-box: \(e.app.debugDescription)") }
        XCTAssertTrue(there, "the commands")
        XCTAssertLessThanOrEqual(commands.frame.maxY, box.frame.minY, "over the box")
        e.shot("ux-box-04-commands")
        e.containing("/compact").tap()
        heard(e, "input /compact")
        XCTAssertTrue(e.until(5) { !commands.exists }, "chosen")
    }

    @MainActor
    func test02TheMic() throws {
        let e = try open("talk", says: "check the exports | and tell finance")
        let words = e.app.staticTexts["composer-heard"].firstMatch
        e.app.buttons["Dictate"].tap()
        XCTAssertTrue(e.until(10) { words.exists && words.label.contains("check the exports and tell finance") }, "the words, with those before the pause")
        e.shot("ux-box-10-hearing")
        XCTAssertTrue(e.containing("nothing yet").exists, "the tile heard none of them")
        // ✕: nothing of it
        e.app.buttons["Cancel dictation"].tap()
        XCTAssertTrue(e.app.buttons["Dictate"].waitForExistence(timeout: 5), "the mic again")
        XCTAssertTrue(e.containing("nothing yet").exists, "nor after ✕")
        // Home: the mic goes off, the words wait
        e.app.buttons["Dictate"].tap()
        XCTAssertTrue(e.until(10) { words.exists && words.label.contains("check the exports") }, "heard again")
        XCTAssertTrue(e.app.descendants(matching: .any)["composer-ear"].firstMatch.exists, "the level and the time")
        e.toBackground()
        e.app.activate()
        XCTAssertTrue(e.app.staticTexts["Paused"].waitForExistence(timeout: 15) || e.containing("Paused").exists, "the mic is off")
        XCTAssertTrue(words.exists && words.label.contains("check the exports"), "the words wait")
        XCTAssertTrue(e.containing("nothing yet").exists, "in the app's hands")
        e.shot("ux-box-11-paused")
        // ✓: as if typed, once
        e.app.buttons["Use these words"].tap()
        heard(e, "1: input check the exports")
        XCTAssertTrue(e.app.buttons["Send"].waitForExistence(timeout: 5), "a draft to send")
        e.shot("ux-box-12-accepted")
        e.app.buttons["Send"].tap()
        heard(e, "2: send check the exports")
    }

    @MainActor
    func test03ATileThatLeavesIsNotHeard() throws {
        let e = try open("talk", says: "a word for nobody else")
        e.app.buttons["Dictate"].tap()
        let words = e.app.staticTexts["composer-heard"].firstMatch
        XCTAssertTrue(e.until(10) { words.exists && words.label.contains("a word") }, "heard")
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#asks")!)
        XCTAssertTrue(e.app.navigationBars["Asks"].waitForExistence(timeout: 30), "the tile again, elsewhere")
        XCTAssertTrue(e.containing("nothing yet").exists, "it heard nothing")
        XCTAssertFalse(words.exists, "and nothing waits")
        XCTAssertTrue(e.app.buttons["Dictate"].exists, "the mic is off")
    }

    @MainActor
    func test04TheDock() throws {
        let e = try open("asks")
        let dock = e.app.descendants(matching: .any)["dock"].firstMatch, box = box(e)
        XCTAssertTrue(dock.waitForExistence(timeout: 20), "the dock")
        XCTAssertEqual(dock.label, "Waits for you: Run a script", "what VoiceOver says of it")
        endsAbove(e, dock, "under the dock")
        let window = e.app.windows.firstMatch.frame
        XCTAssertLessThanOrEqual(box.frame.minY - dock.frame.minY, window.height / 2 + 12, "half of the screen at most")
        let yes = e.app.buttons["Approve"], no = e.app.buttons["Deny"]
        XCTAssertTrue(yes.isHittable && no.isHittable, "both answers in sight")
        XCTAssertLessThanOrEqual(abs(yes.frame.midY - no.frame.midY), 2, "side by side")
        XCTAssertGreaterThan(yes.frame.minX, no.frame.minX, "the likely one under the thumb")
        e.shot("ux-box-20-dock")
        // all of the code, and the answers still there
        let code = e.app.buttons["approval-code"].firstMatch
        XCTAssertTrue(code.exists, "the code is cut, so a tap shows all")
        code.tap()
        _ = e.until(2) { false }
        XCTAssertTrue(yes.isHittable, "Approve in sight with all of the code")
        XCTAssertLessThanOrEqual(box.frame.minY - dock.frame.minY, window.height / 2 + 12, "still half")
        e.shot("ux-box-21-all-of-the-code")
        // the keyboard for a message: the dock keeps over the box, smaller
        field(e).tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the keyboard")
        e.settled(box)
        XCTAssertTrue(yes.isHittable, "Approve over the keyboard")
        XCTAssertGreaterThan(dock.frame.minY, e.app.navigationBars.firstMatch.frame.maxY, "under the bar")
        e.shot("ux-box-22-dock-and-keyboard")
        e.app.buttons["keyboard-hide"].firstMatch.tap()
        XCTAssertTrue(e.until(8) { e.softKeyboard() == nil }, "put away")
        yes.tap()
        heard(e, "1: script yes")
        // the next one, with a word of why
        XCTAssertTrue(e.until(8) { dock.exists && dock.label == "Waits for you: Empty a table" }, "the next (\(dock.label))")
        e.settled(dock)
        endsAbove(e, dock, "under the next")
        e.shot("ux-box-23-next")
        let why = e.app.textFields["Feedback (optional)"].exists ? e.app.textFields["Feedback (optional)"] : e.app.textViews["Feedback (optional)"]
        why.tap()
        why.typeText("not the whole table")
        e.shot("ux-box-24-feedback")
        e.tapAfterTyping(no)
        heard(e, "2: table no because not the whole table")
        // answers that need rows of their own
        XCTAssertTrue(e.until(8) { dock.exists && dock.label.contains("Write to finance") }, "the third")
        XCTAssertTrue(yes.exists && !why.exists, "and it asks for no word")
        // (on an iPad they fit side by side)
        XCTAssertTrue(window.width > 600 ? abs(yes.frame.midY - no.frame.midY) < 2 : no.frame.midY > yes.frame.midY + 40, "a column on a phone")
        e.shot("ux-box-25-column")
        no.tap()
        heard(e, "3: write no")
        XCTAssertTrue(e.until(8) { !dock.exists }, "nothing waits: no dock")
        endsAbove(e, box, "the dock gone")
        e.shot("ux-box-26-gone")
    }

    /// A reader who has scrolled: at the end they stay at it as a dock comes
    /// and goes; further up nothing moves under their eyes.
    @MainActor
    func test08ADockComesWhileOneReads() throws {
        let e = try open("talk")
        let dock = e.app.descendants(matching: .any)["dock"].firstMatch, box = box(e), ask = e.app.buttons["Ask"].firstMatch
        endsAbove(e, box, "idle")
        e.app.swipeDown(velocity: .slow)
        e.app.swipeUp(velocity: .fast)
        endsAbove(e, box, "scrolled away and back")
        ask.tap()
        XCTAssertTrue(dock.waitForExistence(timeout: 10), "asked")
        endsAbove(e, dock, "at the end, a dock comes")
        ask.tap()
        XCTAssertTrue(e.until(5) { !dock.exists }, "and goes")
        endsAbove(e, box, "at the end, it goes")
        e.app.swipeDown(velocity: .fast)
        for _ in 0..<3 { e.app.swipeDown(velocity: .slow) }
        XCTAssertFalse(e.app.staticTexts["The last line."].firstMatch.isHittable, "well away from the end")
        // a question that stands where no dock will come
        let high = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'Question '")).allElementsBoundByIndex
            .first { $0.frame.minY > 180 && $0.frame.minY < 440 }
        let row = e.app.staticTexts[try XCTUnwrap(high?.label, "a question in the upper half")].firstMatch
        e.settled(row)
        let at = row.frame.minY
        e.shot("ux-box-27-up")
        ask.tap()
        XCTAssertTrue(dock.waitForExistence(timeout: 10), "asked again")
        e.settled(row)
        XCTAssertLessThanOrEqual(abs(row.frame.minY - at), 2, "what is read stays where it is (\(at) → \(row.frame.minY))")
        e.shot("ux-box-28-up-dock")
    }

    @MainActor
    func test05WhereverAScreenStands() throws {
        let e = try open("foot")
        let dock = e.app.descendants(matching: .any)["dock"].firstMatch
        XCTAssertTrue(dock.waitForExistence(timeout: 20), "at a list's foot")
        e.shot("ux-box-30-foot")
        for _ in 0..<4 { e.app.swipeUp(velocity: .fast) }
        let last = e.app.staticTexts["Row 30"]
        XCTAssertTrue(e.until(5) { last.exists && last.frame.maxY <= dock.frame.minY + 1 }, "the last row above it (\(last.frame), \(dock.frame))")
        e.app.buttons["Everybody"].firstMatch.tap()
        e.app.buttons["Answer"].tap()
        XCTAssertTrue(e.containing("answer open").waitForExistence(timeout: 10), "answered")
        // in a sheet
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#sheet")!)
        let row = e.containing("Open the sheet")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "the screen under the sheet")
        row.tap()
        XCTAssertTrue(e.app.buttons["Approve"].waitForExistence(timeout: 10), "in a sheet")
        e.settled(dock)
        endsAbove(e, dock, "in a sheet")
        e.shot("ux-box-31-sheet")
        e.app.buttons["Approve"].tap()
        heard(e, "script yes")
        // in a tab
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#tabs")!)
        XCTAssertTrue(e.app.buttons["Ask"].waitForExistence(timeout: 20), "the tabs")
        endsAbove(e, box(e), "in a tab")
        e.shot("ux-box-32-tab")
        e.app.buttons["Ask"].firstMatch.tap()
        XCTAssertTrue(e.app.buttons["Approve"].waitForExistence(timeout: 10), "a dock in a tab")
        e.settled(dock)
        endsAbove(e, dock, "in a tab with a dock")
        e.shot("ux-box-33-tab-dock")
        // in a split's column
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#split")!)
        XCTAssertTrue(e.app.navigationBars["In a column"].waitForExistence(timeout: 20) || e.containing("In a column").exists, "the column")
        e.app.buttons["Ask"].firstMatch.tap()
        XCTAssertTrue(e.app.buttons["Approve"].waitForExistence(timeout: 10), "a dock in a column")
        e.settled(dock)
        endsAbove(e, dock, "in a column")
        e.shot("ux-box-34-column")
    }

    @MainActor
    func test06FullAndOnItsSide() throws {
        let e = try open("full")
        let box = box(e)
        XCTAssertTrue(box.waitForExistence(timeout: 20), "the box")
        XCTAssertTrue(e.app.buttons["Stop"].isHittable && e.app.buttons["Send"].isHittable, "Stop and Send while a turn runs")
        e.shot("ux-box-40-full")
        e.app.buttons["Payroll only"].tap()
        heard(e, "reply payroll")
        e.app.buttons["Remove schedules.csv"].tap()
        heard(e, "remove f1")
        e.app.buttons["Stop"].tap()
        heard(e, "stop")
        // on its side with the keyboard up: a dock folds to a line where there is no room
        addTeardownBlock { @MainActor in XCUIDevice.shared.orientation = .portrait }
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#asks")!)
        XCTAssertTrue(e.app.buttons["Approve"].waitForExistence(timeout: 20), "asked")
        XCUIDevice.shared.orientation = .landscapeLeft
        let window = e.app.windows.firstMatch
        XCTAssertTrue(e.until(10) { window.frame.width > window.frame.height }, "turned")
        e.shot("ux-box-41-side")
        XCTAssertTrue(e.app.buttons["Approve"].isHittable, "answers on its side")
        field(e).tap()
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil || e.app.keyboards.firstMatch.exists }, "the keyboard")
        e.settled(box)
        e.shot("ux-box-42-side-keyboard")
        XCTAssertTrue(field(e).isHittable, "one can write")
        XCTAssertGreaterThanOrEqual(box.frame.minY, e.app.navigationBars.firstMatch.frame.maxY - 1, "under the bar")
        e.app.buttons["keyboard-hide"].firstMatch.tap()
        XCTAssertTrue(e.until(10) { e.app.buttons["Approve"].isHittable }, "and the dock is back once the keyboard went")
    }

    /// The motions, to be looked at on film (`XBIN_E2E_RECORD=1`: the run's recording.mov),
    /// with the app's animations on: the keyboard comes and goes, a dock comes and goes at the end and further up.
    @MainActor
    func test09Motion() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["XBIN_E2E_RECORD"] == "1", "a film for people (XBIN_E2E_RECORD=1)")
        var e = try open("talk")
        e.app.terminate()
        e = try E2E(self)
        e.app.launchArguments = ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-XbinUITesting", "NO"]
        e.app.launch()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#talk")!)
        XCTAssertTrue(e.containing("nothing yet").waitForExistence(timeout: 60), "the tile")
        let ask = e.app.buttons["Ask"].firstMatch
        let dock = e.app.descendants(matching: .any)["dock"].firstMatch
        for _ in 0..<2 {
            field(e).tap()
            _ = e.until(5) { e.softKeyboard() != nil }
            e.app.buttons["keyboard-hide"].firstMatch.tap()
            _ = e.until(5) { e.softKeyboard() == nil }
        }
        for _ in 0..<2 {
            ask.tap()
            XCTAssertTrue(dock.waitForExistence(timeout: 10), "asked")
            ask.tap()
            XCTAssertTrue(dock.waitForNonExistence(timeout: 10), "gone")
        }
        e.app.swipeDown(velocity: .slow)
        ask.tap()
        XCTAssertTrue(dock.waitForExistence(timeout: 10), "asked")
        ask.tap()
        XCTAssertTrue(dock.waitForNonExistence(timeout: 10), "gone")
    }

    /// Pictures alone, for a pair of eyes: dark, and large text.
    @MainActor
    func test07Looks() throws {
        for (name, look) in [("dark", ["-XbinAppearance", "dark"]), ("xxxl", ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryXXXL"]),
                             ("ax3", ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXL"])] {
            let e = try open("talk", says: "check the exports and tell finance", look: look)
            e.shot("ux-box-50-\(name)-idle")
            field(e).tap()
            _ = e.until(10) { e.softKeyboard() != nil }
            e.settled(box(e))
            e.shot("ux-box-51-\(name)-caret")
            e.app.buttons["keyboard-hide"].firstMatch.tap()
            e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#asks")!)
            XCTAssertTrue(e.app.buttons["Approve"].waitForExistence(timeout: 20), "asked (\(name))")
            e.settled(e.app.buttons["Approve"])
            e.shot("ux-box-52-\(name)-dock")
            e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-box#full")!)
            XCTAssertTrue(e.app.buttons["Stop"].waitForExistence(timeout: 20), "full (\(name))")
            e.shot("ux-box-53-\(name)-full")
            e.app.terminate()
        }
    }
}
