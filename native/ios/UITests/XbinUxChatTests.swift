import XCTest

/// A chat between people (message rev 4, composer rev 4, D419) in the app,
/// by real gestures, on apps/ux-chat (scripts/testdata/e2e-tiles/ux-chat):
/// the line under its composer says what the tile heard, numbered.
/// - test01: a long press opens the message's menu — the reactions, Reply,
///   the tile's items with a submenu — and Select text the words, selectable.
/// - test02: a swipe to the right answers, and the composer takes the caret;
///   a short one doesn't, nor one on a wide code block scrolled away from
///   its start, which scrolls back; the transcript still scrolls under a
///   finger on a message, and a swipe from the edge goes back.
/// - test03: a reaction, what it answers (the tile jumps there), Try again
///   and a file, by a tap.
/// - test04: 500 messages scroll.
/// - test05: a room of plain messages opens at its end, as these do, and its
///   code block scrolls back under a finger.
/// - test06: at its start a code block leaves the swipe to the message.
final class XbinUxChatTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func room(_ name: String = "Allotment", last: String = "Who has the key on Friday?") throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-chat")!)
        let row = e.containing(name)
        // (what the device kept of the tile stands there first, a picture: it may be of the room, whose name is in the bar)
        XCTAssertTrue(e.until(60) { row.exists && !e.app.navigationBars[name].exists }, "the tile's rooms")
        row.tap()
        let end = e.app.staticTexts[last]
        XCTAssertTrue(end.waitForExistence(timeout: 30), "the room")
        e.settled(end)
        let short = end.frame.maxY - e.app.textViews["Message"].frame.minY
        print("ux-chat: \(name) opens with its last message \(short) from the composer")
        XCTAssertLessThan(short, 0, "\(name) opens at its end")
        return e
    }

    /// The tile heard `what` (within 10 s).
    @MainActor private func heard(_ e: E2E, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(e.containing(what).waitForExistence(timeout: 10), "the tile heard: \(what)", file: file, line: line)
    }

    @MainActor private func said(_ e: E2E) -> String {
        e.app.staticTexts.matching(NSPredicate(format: "label == 'nothing yet' OR label MATCHES %@", "[0-9]+: .*")).firstMatch.label
    }

    /// A finger on `element` goes `dx` to the side and lets go.
    @MainActor private func pull(_ element: XCUIElement, _ dx: CGFloat, dy: CGFloat = 0, at x: CGFloat = 0.3) {
        let from = element.coordinate(withNormalizedOffset: CGVector(dx: x, dy: 0.5))
        from.press(forDuration: 0.02, thenDragTo: from.withOffset(CGVector(dx: dx, dy: dy)), withVelocity: XCUIGestureVelocity(400), thenHoldForDuration: 0.1)
    }

    /// The code block goes left under a finger (and on, let go of), and back
    /// to its start under as many as it takes: scrolling it back is never a
    /// reply nor the way out of the room.
    @MainActor private func leftThenRight(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let code = e.containing("const wide")
        XCTAssertTrue(code.exists, "the code", file: file, line: line)
        let start = code.frame.minX, before = said(e)
        pull(code, -120, at: 0.1)
        e.settled(code)
        var at = code.frame.minX
        XCTAssertLessThan(at, start - 40, "the code went left", file: file, line: line)
        let window = e.app.windows.firstMatch // (the code itself begins left of the screen now)
        let y = code.frame.midY / window.frame.height
        for _ in 0..<8 where at < start - 1 {
            window.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: y))
                .press(forDuration: 0.02, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.7, dy: y)),
                       withVelocity: XCUIGestureVelocity(400), thenHoldForDuration: 0.1)
            guard code.waitForExistence(timeout: 5) else { break }
            e.settled(code)
            print("ux-chat: the code, from \(start), stood at \(at), is back at \(code.frame.minX)")
            XCTAssertGreaterThan(code.frame.minX, min(at + 60, start - 1), "…and back", file: file, line: line)
            at = code.frame.minX
        }
        XCTAssertTrue(code.exists, "still in the room", file: file, line: line)
        XCTAssertGreaterThan(at, start - 1.5, "…to its start", file: file, line: line)
        XCTAssertEqual(said(e), before, "it answered nothing", file: file, line: line)
    }

    @MainActor private func press(_ e: E2E, _ text: String) {
        e.app.staticTexts[text].press(forDuration: 1.0)
        XCTAssertTrue(e.app.buttons["Reply"].waitForExistence(timeout: 10), "the menu of \(text)")
    }

    @MainActor
    func test01ALongPressOpensTheMenu() throws {
        let e = try room()
        XCTAssertFalse(e.app.buttons["Message actions"].exists, "nothing stands by a message")
        press(e, "Two crates by the shed.")
        e.shot("ux-chat-01-menu")
        for item in ["Copy", "Remind me", "Delete", "Select text"] { XCTAssertTrue(e.app.buttons[item].exists, "\(item) in the menu") }
        let wow = e.app.buttons["😮"]
        XCTAssertTrue(wow.exists, "the reactions in the menu")
        XCTAssertLessThan(wow.frame.maxY, e.app.buttons["Reply"].frame.minY + 1, "…on top")
        wow.tap()
        heard(e, "react crates 😮")

        press(e, "Two crates by the shed.")
        e.app.buttons["Remind me"].tap()
        let tomorrow = e.app.buttons["Tomorrow"]
        XCTAssertTrue(tomorrow.waitForExistence(timeout: 10), "the submenu")
        tomorrow.tap()
        heard(e, "remind crates tomorrow")

        press(e, "Who has the key on Friday?")
        e.app.buttons["Select text"].tap()
        let words = e.app.textViews["message-words"]
        XCTAssertTrue(words.waitForExistence(timeout: 10), "the words by themselves")
        XCTAssertEqual(words.value as? String, "Who has the key on Friday?")
        words.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0)).withOffset(CGVector(dx: 40, dy: 24)).press(forDuration: 0.8)
        XCTAssertTrue(e.app.menuItems["Copy"].waitForExistence(timeout: 10) || e.app.buttons["Copy"].exists, "a part of them can be copied")
        e.shot("ux-chat-02-select")
        e.tapSheetDone()

        press(e, "Who has the key on Friday?")
        e.app.buttons["Reply"].tap()
        heard(e, "reply key")
        heard(e, "caret true")
    }

    @MainActor
    func test02ASwipeAnswers() throws {
        let e = try room()
        let key = e.app.staticTexts["Who has the key on Friday?"]
        // short of the point of no return: nothing
        pull(key, 38)
        e.settled(key)
        XCTAssertEqual(said(e), "nothing yet")
        // a wide code block scrolls under the finger, and answers nothing
        leftThenRight(e)
        // up and down is the transcript's, from a message too
        let y = key.frame.minY
        pull(key, 10, dy: 160)
        e.settled(key)
        XCTAssertGreaterThan(key.frame.minY, y + 60, "the transcript scrolled")
        XCTAssertEqual(said(e), "nothing yet")
        pull(e.app.staticTexts["The plan:"], -10, dy: -260)
        e.settled(key)
        // past it: a reply, and the caret in the composer
        pull(key, 110)
        heard(e, "reply key")
        heard(e, "caret true")
        e.shot("ux-chat-03-reply")
        XCTAssertTrue(e.app.navigationBars["Allotment"].exists, "the swipe wasn't Back")
        let composer = e.app.textViews["Message"]
        composer.typeText("Me")
        XCTAssertEqual(composer.value as? String, "Me", "typed where the caret is")
        // from the screen's edge it is (a finger that stops before two thirds of the way, iOS takes for a change of mind)
        e.edgeSwipe(fromLeft: true, fraction: 0.92)
        XCTAssertTrue(e.until(10) { e.app.navigationBars["Rooms"].exists && !e.app.navigationBars["Allotment"].exists }, "the edge goes back")
    }

    @MainActor
    func test03WhatATapSays() throws {
        let e = try room()
        e.app.buttons["seeds.csv"].tap()
        heard(e, "file plan 1")
        let chip = e.app.buttons.matching(identifier: "message-reaction").matching(NSPredicate(format: "label BEGINSWITH '👍'")).firstMatch
        XCTAssertEqual(chip.label, "👍, 2")
        chip.tap()
        heard(e, "react crates 👍")
        XCTAssertTrue(e.app.staticTexts["Not sent"].exists)
        e.app.buttons["Try again"].tap()
        heard(e, "retry lost")
        XCTAssertTrue(e.app.staticTexts["Sent"].waitForExistence(timeout: 10), "its word now")
        let quote = e.app.buttons["In reply to Ben Ochieng: Earlier line 1"]
        XCTAssertTrue(quote.exists, "what it answers")
        let far = e.app.staticTexts["Earlier line 2"] // (the one after it: the quote has its words too)
        XCTAssertFalse(e.hittableInWindow(far), "far above")
        quote.tap()
        heard(e, "quote answer")
        XCTAssertTrue(e.until(10) { e.hittableInWindow(far) }, "the tile went to it")
        e.settled(far)
        e.shot("ux-chat-04-quoted")
    }

    @MainActor
    func test04FiveHundredScroll() throws {
        let e = try room("The long one", last: "Earlier line 499")
        let transcript = e.app.scrollViews.firstMatch
        for _ in 0..<12 { transcript.swipeDown(velocity: .fast) }
        XCTAssertFalse(e.hittableInWindow(e.app.staticTexts["Earlier line 499"]), "far from its end")
        e.shot("ux-chat-05-long")
        let any = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH 'Earlier line'")).firstMatch
        XCTAssertTrue(any.exists)
        XCTAssertEqual(said(e), "nothing yet", "no flick answered anything")
    }

    /// …and a code block nobody can answer scrolls back too: iOS's swipe back
    /// over the content leaves it that drag.
    @MainActor
    func test05PlainMessagesOpenAtTheEnd() throws {
        let e = try room("The plain one", last: "Plain line 29")
        leftThenRight(e)
        XCTAssertTrue(e.app.navigationBars["The plain one"].exists, "the room")
    }

    /// At its start a code block has nothing to scroll back to: the swipe is
    /// the message's, a reply, and not iOS's way out of the room.
    @MainActor
    func test06ACodeBlockAtItsStart() throws {
        let e = try room()
        let code = e.containing("const wide")
        XCTAssertTrue(code.exists, "the code")
        pull(code, 110, at: 0.1)
        heard(e, "reply code")
        XCTAssertTrue(e.app.navigationBars["Allotment"].exists, "the swipe wasn't Back")
    }
}
