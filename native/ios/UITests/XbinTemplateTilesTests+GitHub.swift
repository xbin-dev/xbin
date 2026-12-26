#if canImport(ObjectiveC)
import ObjectiveC
#endif
import XCTest

/// The scm-github template's view on `apps/gh`: the template's own files over
/// a GitHub made up in memory (scripts/testdata/e2e-tiles/gh/stub.js), so what
/// a review, a merge and a comment do is seen without an account. What can't
/// run here: GitHub itself, its sign-in, the backend that reads it (its Go
/// tests hold that, against a fake GitHub) and the notifications its webhooks
/// bring.
extension XbinTemplateTilesTests {
    /// The inbox: what waits for the person first; a filter; read again by a swipe.
    @MainActor
    func test30GitHubInbox() throws {
        let e = try open("apps/gh")
        let ada = row(e, "Keep the lift schedule")
        XCTAssertTrue(ada.waitForExistence(timeout: 60), "the inbox")
        XCTAssertTrue(ada.label.contains("asks for your review"), "what it waits for: \(ada.label)")
        XCTAssertTrue(ada.label.contains("Unread"), "read out as new: \(ada.label)")
        XCTAssertLessThan(ada.frame.minY, row(e, "Print the plan").frame.minY, "what waits stands first")
        e.shot("tiles-gh-01-inbox")
        e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Yours'")).firstMatch.tap()
        XCTAssertTrue(e.until(10) { !ada.exists && row(e, "Dim the quay lights").exists }, "the person's own alone")
        e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'All'")).firstMatch.tap()
        XCTAssertTrue(ada.waitForExistence(timeout: 10))
    }

    /// A review: the files one after another, a comment, then the approval, asked once.
    @MainActor
    func test31GitHubReview() throws {
        let e = try open("apps/gh", "#pr=northlight/harbour/231")
        XCTAssertTrue(button(e, "Approve").waitForExistence(timeout: 60), "the thing to do, in the bar")
        e.shot("tiles-gh-02-pull")

        let file = row(e, "schedule.go")
        for _ in 0..<5 where !file.exists || !file.isHittable { e.app.swipeUp() }
        file.tap()
        XCTAssertTrue(e.containing("b.Name = name").waitForExistence(timeout: 20), "its lines")
        e.shot("tiles-gh-03-diff")
        button(e, "Next file").tap()
        XCTAssertTrue(e.containing("schedule_test.go").waitForExistence(timeout: 10), "the next one")
        back(e, "#231")

        button(e, "Comment").tap()
        XCTAssertTrue(e.until(15) { e.softKeyboard() != nil }, "the caret is in the sheet")
        e.app.typeText("Checked on the tablet.")
        e.shot("tiles-gh-04-comment")
        button(e, "Send").tap()
        let said = e.containing("Checked on the tablet.")
        XCTAssertTrue(e.until(15) { button(e, "Approve").isHittable }, "sent, and closed")
        for _ in 0..<6 where !said.exists || !said.isHittable { e.app.swipeUp() }
        XCTAssertTrue(said.exists, "it stands in the conversation")

        button(e, "Approve").tap()
        let ask = e.containing("Approve #231?")
        XCTAssertTrue(ask.waitForExistence(timeout: 10), "asked, by its number")
        e.shot("tiles-gh-05-approve")
        answer(e, "Approve")
        XCTAssertTrue(e.until(20) { button(e, "Merge").exists }, "approved: it can be merged now")
        e.shot("tiles-gh-06-approved")
    }

    /// A merge names what it merges and where to; a No leaves it as it was.
    @MainActor
    func test32GitHubMerge() throws {
        let e = try open("apps/gh", "#pr=northlight/lamps/77")
        let merge = button(e, "Merge")
        XCTAssertTrue(merge.waitForExistence(timeout: 60), "ready to merge")
        merge.tap()
        XCTAssertTrue(e.containing("Merge #77 into main?").waitForExistence(timeout: 10), "named")
        e.shot("tiles-gh-07-merge")
        let no = button(e, "Cancel")
        // (a popover, an iPad's, has no Cancel of its own: a tap beside it)
        if no.exists { no.tap() } else { e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12)).tap() }
        XCTAssertTrue(e.until(10) { !e.containing("Merge #77 into main?").exists && merge.exists }, "not merged")
        merge.tap()
        XCTAssertTrue(e.containing("Merge #77 into main?").waitForExistence(timeout: 10), "asked anew")
        answer(e, "Squash and merge")
        XCTAssertTrue(e.containing("Merged by nora-lind").waitForExistence(timeout: 20), "merged")
        XCTAssertFalse(merge.exists, "and nothing left to merge")
        e.shot("tiles-gh-08-merged")
    }

    /// What failed: why, in its notes and its log; then run again.
    @MainActor
    func test33GitHubFailed() throws {
        let e = try open("apps/gh", "#pr=northlight/harbour/228")
        let check = row(e, "e2e (webkit)")
        XCTAssertTrue(check.waitForExistence(timeout: 60), "the failed check, first")
        check.tap()
        XCTAssertTrue(e.containing("keeps the lifts of a renamed berth").waitForExistence(timeout: 20), "what it noted")
        e.shot("tiles-gh-09-check")
        back(e, "#228")
        button(e, "Run again").tap()
        XCTAssertTrue(e.containing("1 check running").waitForExistence(timeout: 20), "it runs")
    }

    /// The largest text and the dark, to look at.
    @MainActor
    func test34GitHubDark() throws {
        let e = try open("apps/gh", appearance: "dark")
        XCTAssertTrue(row(e, "Keep the lift schedule").waitForExistence(timeout: 60))
        e.shot("tiles-gh-10-dark")
        row(e, "Keep the lift schedule").tap()
        XCTAssertTrue(button(e, "Approve").waitForExistence(timeout: 20))
        e.shot("tiles-gh-11-dark-pull")
    }

    /// Back in the bar: by its word, or the system's own.
    @MainActor
    private func back(_ e: E2E, _ word: String) {
        let named = e.app.navigationBars.buttons[word].firstMatch
        if named.exists && named.isHittable { named.tap() } else { e.app.navigationBars.buttons.matching(NSPredicate(format: "label == 'Back' OR identifier == 'BackButton'")).firstMatch.tap() }
    }

    /// A choice of the sheet of actions in front: the last button of that word that can be tapped (the bar's own of the
    /// same word stays under it).
    @MainActor
    private func answer(_ e: E2E, _ word: String) {
        let named = e.app.buttons.matching(NSPredicate(format: "label == %@", word))
        XCTAssertTrue(e.until(10) { named.allElementsBoundByIndex.contains { $0.isHittable } }, "a choice: \(word)")
        named.allElementsBoundByIndex.last { $0.isHittable }?.tap()
    }
}
