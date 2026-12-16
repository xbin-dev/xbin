import XCTest

/// Tile widgets on the phone's screens (D125, native/spec/tree.md §13), end
/// to end on a simulator against the e2e xbind (native/AGENTS.md → "Mac
/// mini"): the native counter (examples/counter-go) draws its card with the
/// control kit (D350, its card.js) — the count, a +1 — and the +1 on the
/// card, a declarative action the app sends to the counter's own API,
/// increments it without opening the tile: live, and from the card's kept
/// copy with no runtime at all.
final class XbinWidgetTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The count, as the card's stat reads it to VoiceOver ("Count, 41, …").
    @MainActor
    private func stat(_ card: XCUIElement, _ n: Int) -> XCUIElement {
        card.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Count, \(n)")).firstMatch
    }

    /// The counter's card shows its count; the card's +1 (an action: the
    /// app POSTs the counter's own /count with its frame token, then the
    /// runtime refreshes) reaches the backend and the card shows the new
    /// count, and the screen stays; the count's own action opens the
    /// counter's History, an inner screen.
    @MainActor
    func test01CounterWidget() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        let before = try await e.server.counter()
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        let card = e.card("apps/counter")
        XCTAssertTrue(card.waitForExistence(timeout: 20), "the counter's card")
        let shown = stat(card, before).waitForExistence(timeout: 60)
        if !shown { e.shot("widgets-01-no-widget") }
        XCTAssertTrue(shown, "the counter's card shows \(before) (else: widgets-01-no-widget.png)")
        let plus = card.buttons["+1"]
        XCTAssertTrue(plus.waitForExistence(timeout: 10), "the card's +1")
        e.shot("widgets-01-counter")
        plus.tap()
        await e.eventually("the counter's backend at \(before + 1)", timeout: 30) {
            try await e.server.counter() == before + 1
        }
        XCTAssertTrue(stat(card, before + 1).waitForExistence(timeout: 20), "the card shows \(before + 1) (then: refresh)")
        XCTAssertTrue(e.app.buttons["Edit"].exists, "still on the screen: the +1 was the card's")
        e.shot("widgets-01-counter-after")

        // The count's action opens the counter at its inner screen, History.
        stat(card, before + 1).tap()
        let history = e.app.navigationBars["History"]
        XCTAssertTrue(history.waitForExistence(timeout: 30), "the counter's History, opened from the card")
        e.shot("widgets-01-counter-history")
    }

    /// A kept copy (Debug's -XbinCardsKept: cards start no runtime, as when
    /// the pool has no room or the app just launched): the card the counter
    /// drew last, and its +1 still works — the app runs the action itself.
    @MainActor
    func test02CounterCardFromAKeptCopy() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        // a live run first, so the card's tree is kept
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        let card = e.card("apps/counter")
        XCTAssertTrue(card.waitForExistence(timeout: 20), "the counter's card")
        XCTAssertTrue(card.buttons["+1"].waitForExistence(timeout: 60), "the counter's card, live")
        // the app keeps the card's tree on disk within 2 s of a change (WidgetCache)
        try await Task.sleep(for: .seconds(4))
        e.app.terminate()

        let before = try await e.server.counter()
        e.app.launchArguments += ["-XbinCardsKept", "YES"]
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        let kept = e.card("apps/counter")
        XCTAssertTrue(kept.waitForExistence(timeout: 20), "the counter's card")
        let plus = kept.buttons["+1"]
        XCTAssertTrue(plus.waitForExistence(timeout: 20), "the kept card's +1")
        e.shot("widgets-02-kept")
        plus.tap()
        await e.eventually("the counter's backend at \(before + 1), from the kept copy", timeout: 30) {
            try await e.server.counter() == before + 1
        }
        XCTAssertTrue(e.app.buttons["Edit"].exists, "still on the screen")
        e.shot("widgets-02-kept-after")
    }
}
