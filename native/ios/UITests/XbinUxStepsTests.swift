import XCTest

/// The work behind an answer (`steps`, a tool's `line`, glyphs under an
/// answer, the button back to the end; D425) in the app, on apps/ux-steps
/// (scripts/testdata/e2e-tiles/ux-steps), whose turns stream from its
/// backend.
/// - test01: a folded turn opens under the finger, a step in it too, and
///   both close again; the glyphs under an answer: Copied, the long press.
/// - test02: while it works the line stays where it is and as high as it is,
///   its words change; when it ends it is the quiet line, a failed step on it.
/// - test03: a reader who scrolled up isn't moved by the turn that ends
///   below, sees how many steps came, goes back by one tap, and is taken
///   along with the next turn.
/// - test04: sixty steps, open, under a finger.
final class XbinUxStepsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func room(_ id: String) throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-steps#t=chats/\(id)")!)
        XCTAssertTrue(e.app.textViews["Message"].waitForExistence(timeout: 60), "the conversation")
        XCTAssertTrue(steps(e).waitForExistence(timeout: 60), "a turn's line")
        return e
    }

    /// The last turn's line.
    @MainActor private func steps(_ e: E2E) -> XCUIElement {
        let all = e.app.buttons.matching(identifier: "steps")
        return all.count > 1 ? all.element(boundBy: all.count - 1) : all.firstMatch
    }

    @MainActor private func steps(_ e: E2E, says words: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "identifier == 'steps' AND label CONTAINS %@", words)).firstMatch
    }

    @MainActor private func line(_ e: E2E, _ title: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "identifier == 'tool-line' AND label CONTAINS %@", title)).firstMatch
    }

    @MainActor
    func test01OpenedAndFolded() throws {
        let e = try room("c2")
        let turn = steps(e)
        e.settled(turn)
        print("ux-steps: \(turn.label) \(turn.frame)")
        XCTAssertTrue(turn.label.contains("Worked for") && turn.label.contains("6 steps"), turn.label)
        e.shot("steps-01-folded")
        let y = turn.frame.minY
        turn.tap()
        let read = line(e, "service-0.conf")
        XCTAssertTrue(read.waitForExistence(timeout: 10), "its steps")
        e.settled(turn)
        print("ux-steps: opened, its line went from \(y) to \(turn.frame.minY); a step is \(read.frame)")
        XCTAssertLessThan(abs(turn.frame.minY - y), 2, "it stays under the finger")
        e.shot("steps-02-opened")
        let at = read.frame.minY
        read.tap()
        XCTAssertTrue(e.containing("output 0").waitForExistence(timeout: 10), "what came of it")
        e.settled(read)
        XCTAssertLessThan(abs(read.frame.minY - at), 2, "a step stays under the finger too")
        e.shot("steps-03-a-step")
        turn.tap()
        XCTAssertTrue(e.until(10) { !read.exists }, "folded again")
        e.settled(turn)
        XCTAssertLessThan(abs(turn.frame.minY - y), 2, "…in its place")

        e.app.swipeUp()
        let copy = e.app.buttons.matching(NSPredicate(format: "identifier == 'message-glyph' AND label == 'Copy'")).element(boundBy: 0)
        XCTAssertTrue(copy.waitForExistence(timeout: 10), "a glyph under the answer")
        let last = e.app.buttons.matching(NSPredicate(format: "identifier == 'message-glyph' AND label == 'Copy'"))
        let glyph = last.element(boundBy: last.count - 1)
        e.settled(glyph)
        glyph.tap()
        XCTAssertTrue(e.app.buttons["Copied"].waitForExistence(timeout: 5), "it says so where it was tapped")
        e.shot("steps-04-copied")
        let quotes = e.app.buttons.matching(NSPredicate(format: "identifier == 'message-glyph' AND label == 'Quote'"))
        quotes.element(boundBy: quotes.count - 1).tap()
        XCTAssertTrue(e.containing("quote o2").waitForExistence(timeout: 10), "the tile heard it")
        XCTAssertFalse(e.app.buttons["Why this answer"].exists, "what is kept for the menu isn't in the line")
        e.app.staticTexts["Two ways out:"].firstMatch.press(forDuration: 1.0)
        XCTAssertTrue(e.app.buttons["Why this answer"].waitForExistence(timeout: 10), "the long press has all of them")
        e.shot("steps-05-menu")
        e.app.buttons["Why this answer"].tap()
        XCTAssertTrue(e.containing("why o").waitForExistence(timeout: 10))
    }

    @MainActor
    func test02WhileItWorks() throws {
        let e = try room("c3")
        e.app.buttons["Twelve steps"].tap()
        // (what runs is said for 0.4 s, and XCTest looks once a second: its line is known by what it says all the while)
        let turn = e.app.buttons.matching(NSPredicate(format: "identifier == 'steps' AND label CONTAINS 'working'")).firstMatch
        let there = turn.waitForExistence(timeout: 60) // (the first turn builds the tile's backend)
        e.shot("steps-06-live")
        XCTAssertTrue(there, "the live line")
        var places: Set<Int> = [], heights: Set<Int> = [], words: Set<String> = []
        var until = Date().addingTimeInterval(60) // (eight seconds from the first look that counts)
        while Date() < until, words.count < 5, turn.exists {
            let f = turn.frame, said = turn.label
            if said.contains("Writing") { break } // (the answer takes its room from here on)
            // (the line has its two newest steps under it from the third on; a turn that starts slowly is seen before)
            if (0..<3).contains(where: { said.contains(" \($0) step") }) || said.contains("Starting") { continue }
            if words.isEmpty { until = Date().addingTimeInterval(8) }
            places.insert(Int(f.minY.rounded()))
            heights.insert(Int(f.height.rounded()))
            words.insert(said)
        }
        print("ux-steps: while it works at \(places) high \(heights): \(words.count) different words, \(words.first ?? "")")
        XCTAssertGreaterThan(words.count, 2, "its words change")
        XCTAssertLessThanOrEqual((places.max() ?? 0) - (places.min() ?? 0), 2, "the line doesn't move")
        XCTAssertEqual(heights.count, 1, "nor grow")
        let done = steps(e, says: "12 steps")
        XCTAssertTrue(e.until(30) { done.exists && done.label.contains("Worked for") }, "it ended: \(turn.label)")
        XCTAssertTrue(e.containing("Nothing else reads that clock").waitForExistence(timeout: 10), "the answer")
        e.settled(done)
        e.shot("steps-07-ended")
        XCTAssertTrue(done.label.contains("Failed"), "the step that failed shows on the folded line: \(done.label)")
        for _ in 0..<2 where !e.hittableInWindow(done) { e.app.swipeDown() }
        let y = done.frame.minY
        done.tap()
        let agent = line(e, "Look for other readers")
        XCTAssertTrue(agent.waitForExistence(timeout: 10), "the sub-agent among them")
        e.settled(done)
        XCTAssertLessThan(abs(done.frame.minY - y), 2, "opened in place")
        e.shot("steps-08-sixteen")
        for _ in 0..<3 where !e.hittableInWindow(agent) { e.app.swipeUp() }
        e.settled(agent)
        agent.tap()
        let its = steps(e, says: "3 steps")
        XCTAssertTrue(its.waitForExistence(timeout: 10), "its own work")
        its.tap()
        XCTAssertTrue(line(e, "Searched").waitForExistence(timeout: 10), "a level further in")
        e.shot("steps-09-in-steps")
    }

    @MainActor
    func test03AReaderFurtherUp() throws {
        let e = try room("c1") // (forty turns: an iPad has somewhere to scroll to)
        e.app.buttons["Slow steps"].tap()
        XCTAssertTrue(steps(e, says: "Reading").waitForExistence(timeout: 60), "it works")
        e.app.swipeDown()
        let asked = e.app.staticTexts.matching(NSPredicate(format: "label MATCHES 'Question [0-9]+ about the disk'"))
        XCTAssertTrue(asked.firstMatch.waitForExistence(timeout: 10), "an older turn")
        e.settled(asked.firstMatch)
        let room = 140...e.app.windows.firstMatch.frame.midY
        guard let one = (0..<asked.count).map({ asked.element(boundBy: $0) }).first(where: { room.contains($0.frame.minY) }) else { return XCTFail("no question in sight") }
        let words = e.app.staticTexts[one.label]
        let y = words.frame.minY
        let back = e.app.buttons["transcript-jump"]
        XCTAssertTrue(back.waitForExistence(timeout: 10), "a way back")
        XCTAssertTrue(e.until(10) { back.label.contains("new") }, "…that says how many came: \(back.label)")
        e.shot("steps-10-further-up")
        var most: CGFloat = 0
        let ended = e.containing(": done"), until = Date().addingTimeInterval(60)
        while Date() < until, !ended.exists, words.exists { most = max(most, abs(words.frame.minY - y)) }
        XCTAssertTrue(ended.exists, "the turn ended meanwhile")
        for _ in 0..<5 where words.exists { most = max(most, abs(words.frame.minY - y)) }
        print("ux-steps: what is read moved \(most) while the turn went on and ended")
        XCTAssertLessThan(most, 2, "the reader wasn't moved")
        e.shot("steps-11-ended-below")
        back.tap()
        _ = e.until(5) { !back.exists }
        e.shot("steps-12-back-at-the-end")
        XCTAssertFalse(back.exists, "at the end again")
        let end = e.containing("Nothing else reads that clock")
        XCTAssertTrue(end.waitForExistence(timeout: 10) && e.hittableInWindow(end), "the answer's last words")

        // back at the end by their own hand, they are taken along again as the next turn goes on
        e.app.buttons["Twelve steps"].tap()
        let next = steps(e, says: "12 steps")
        XCTAssertTrue(e.until(60) { next.exists && next.label.contains("Worked for") }, "the next turn")
        let ends = e.app.descendants(matching: .staticText).matching(NSPredicate(format: "label CONTAINS 'Nothing else reads that clock'"))
        XCTAssertTrue(e.until(10) { ends.count > 0 && e.hittableInWindow(ends.element(boundBy: ends.count - 1)) }, "its answer is in sight, to its last words")
        XCTAssertFalse(back.exists, "they never left the end")
        e.shot("steps-12b-followed")
    }

    @MainActor
    func test04SixtySteps() throws {
        let e = try room("c3")
        e.app.buttons["Sixty steps"].tap()
        let done = steps(e, says: "60 steps")
        XCTAssertTrue(e.until(40) { done.exists && done.label.contains("Worked for") }, "it ended")
        for _ in 0..<2 where !e.hittableInWindow(done) { e.app.swipeDown() }
        e.settled(done)
        let y = done.frame.minY
        let before = Date()
        done.tap()
        XCTAssertTrue(line(e, "Read ").waitForExistence(timeout: 10))
        print("ux-steps: sixty steps opened in \(Date().timeIntervalSince(before)) s, \(e.app.buttons.matching(identifier: "tool-line").count) of them laid out")
        e.settled(done)
        XCTAssertLessThan(abs(done.frame.minY - y), 2, "opened in place")
        // (a phone has 30 of them, a tall iPad 53: what is on the screen and as much again)
        XCTAssertLessThan(e.app.buttons.matching(identifier: "tool-line").count, e.app.windows.firstMatch.frame.width > 700 ? 60 : 45,
                          "only those near the screen are there")
        e.shot("steps-13-sixty")
        let flings = Date()
        for _ in 0..<4 { e.app.swipeUp(velocity: .fast) }
        print("ux-steps: four flings in \(Date().timeIntervalSince(flings)) s")
        e.shot("steps-14-sixty-below")
        let end = e.containing("Nothing else reads that clock")
        XCTAssertTrue(end.exists, "past all of them to the answer")
    }
}
