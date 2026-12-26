import XCTest

/// Tile widgets on the phone's screens (D125, native/spec/tree.md §13), end
/// to end on a simulator against the e2e xbind (native/AGENTS.md → "Mac
/// mini"): the native counter (examples/counter-go) draws its card with the
/// control kit (D350, its card.js) — the count, a +1 — and the +1 on the
/// card, a declarative action the app sends to the counter's own API,
/// increments it without opening the tile: live, and from the card's kept
/// copy with no runtime at all. The card lab (`apps/cardlab`, a card alone:
/// scripts/testdata/e2e-tiles/cardlab) holds the kit's second round: its
/// `auto` card sized to what it draws, the box it is told at each text size,
/// its title bar and `open` action opening its web page, a `link` action that
/// opens Safari only with the tile's cap:open-links, and a kept card adopting
/// its runtime's tree by key under the one working mark.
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
    /// counter, who counted last on its list.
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

        // The count's action opens the counter: its list of who counted last.
        stat(card, before + 1).tap()
        let last = e.app.staticTexts.matching(NSPredicate(format: "label ==[c] %@", "Last counted")).firstMatch
        XCTAssertTrue(last.waitForExistence(timeout: 30), "the counter, opened from the card")
        e.shot("widgets-01-counter-opened")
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

    // MARK: The kit's second round (D350): the card lab

    /// The card lab's card, by what it says.
    @MainActor
    private func lab(_ e: E2E, _ prefix: String) -> XCUIElement {
        e.card("apps/cardlab").descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", prefix)).firstMatch
    }

    /// The card lab is in this workspace (scripts/testdata/e2e-tiles).
    @MainActor
    private func needsLab(_ e: E2E) async throws {
        let has = try await e.server.components().contains("apps/cardlab")
        try XCTSkipIf(!has, "no apps/cardlab on this xbind")
    }

    /// A card alone (no native view): its card draws from its card entry;
    /// it is `auto`, so the app sizes it to what it draws (not 8 rows); it
    /// is told its box (4 × auto, the default text scale); its title bar
    /// opens its web page, and its `open` action the page at that
    /// fragment. A tile with no card of its own says what a tap does.
    @MainActor
    func test03CardAloneAndItsAutoBox() async throws {
        let e = try E2E(self)
        try await needsLab(e)
        try await e.server.seedCardScreen([("apps/cardlab", 4, 0), ("apps/counter", 2, 3), ("apps/welcome", 2, 2)])
        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        let card = e.card("apps/cardlab")
        XCTAssertTrue(card.waitForExistence(timeout: 30), "the card lab's card")
        let box = lab(e, "box ")
        XCTAssertTrue(box.waitForExistence(timeout: 60), "a card alone draws its card")
        XCTAssertTrue(box.label.hasPrefix("box 4xauto scale 1.00 grown "), "the box it is told: \(box.label)")
        let second = card.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Second")).firstMatch
        XCTAssertTrue(second.waitForExistence(timeout: 10), "its open action's button")
        // auto: as tall as its content (title bar, inset, the lines and the buttons) in whole rows — not its 8-row bound
        XCTAssertTrue(e.until(10) { card.frame.height < 4 * 44 + 3 * 8 + 1 }, "an auto card is sized to its content: \(card.frame)")
        XCTAssertLessThan(card.frame.maxY - second.frame.maxY, 8 + 44 + 8 + 1, "no blank band under the content: \(card.frame) \(second.frame)")
        e.shot("widgets-03-card-alone")
        // the default card says what a tap does
        let line = e.card("apps/welcome").descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "Opens its web page.")).firstMatch
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the default card's line: \(e.card("apps/welcome").debugDescription.prefix(600))")

        // the title bar opens its web page
        e.cardBar("apps/cardlab").tap()
        XCTAssertTrue(e.app.webViews.staticTexts["cardlab-page"].waitForExistence(timeout: 30), "a card alone opens its web page")
        e.goBack()
        // its open action: the web page at that fragment
        XCTAssertTrue(second.waitForExistence(timeout: 20))
        second.tap()
        XCTAssertTrue(e.app.webViews.staticTexts["cardlab-second"].waitForExistence(timeout: 30), "an open action of a card alone: its page at #second")
        e.shot("widgets-03-card-alone-second")
    }

    /// The reader's text size reaches the box the tile is told (D350's
    /// second round): at xxxLarge the scale and the rows an `auto` card's
    /// bound grows to (11), and the screen's cards grow by whole rows.
    @MainActor
    func test04LargeTextGrowsTheBox() async throws {
        let e = try E2E(self)
        try await needsLab(e)
        try await e.server.seedCardScreen([("apps/cardlab", 4, 0), ("apps/counter", 2, 3)])
        e.app.launchArguments += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryXXXL"]
        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        let box = lab(e, "box ")
        XCTAssertTrue(box.waitForExistence(timeout: 60), "the card lab's card")
        // its runtime's own tree, told this launch's box — not the copy kept at the default size an earlier
        // launch left (it reads "scale 1.00" at once: phone1, phone2)
        let probe = e.app.descendants(matching: .any).matching(identifier: "card-mirror:apps/cardlab").firstMatch
        XCTAssertTrue(e.until(40) { (probe.value as? String ?? "").hasSuffix("live") && !box.label.contains("scale 1.00") },
                      "the live card at this text size: \(box.label) \(probe.value ?? "-")")
        e.shot("widgets-04-large-text")
        // "box 4xauto scale S grown G": the reader's scale (body text's 23 points at xxxLarge over 17) and the rows 8 grow to
        let words = box.label.split(separator: " ")
        let scale = words.count == 6 ? Double(words[3]) ?? 0 : 0
        XCTAssertGreaterThan(scale, 1.25, "the box carries the text scale: \(box.label)")
        XCTAssertEqual(box.label, "box 4xauto scale \(words.count == 6 ? String(words[3]) : "?") grown \(Self.grownRows(8, scale))",
                       "an auto card's bound grows with the text")
        // a 2 × 3 card grows by whole rows at this size (its 148 points times the scale)
        let counter = e.card("apps/counter")
        XCTAssertTrue(counter.waitForExistence(timeout: 20))
        let rows = Double(Self.grownRows(3, scale))
        XCTAssertLessThan(abs(counter.frame.height - (rows * 44 + (rows - 1) * 8)), 1, "the counter's 2 × 3 grown to \(rows) rows: \(counter.frame)")
    }

    /// XbinCardGrid.grownRows (kit-format.js): the rows a card of `rows` takes at a text scale.
    static func grownRows(_ rows: Int, _ scale: Double) -> Int {
        let h = Double(rows) * 44 + Double(rows - 1) * 8
        return scale > 1 ? max(rows, Int(((h * scale + 8 - 1) / 52).rounded(.up))) : rows
    }

    /// A `link` action opens the system browser only while the tile holds
    /// cap:open-links: without it nothing opens and the screen says why in
    /// a line; with it, Safari comes to the front.
    @MainActor
    func test05LinkNeedsTheGrant() async throws {
        let e = try E2E(self)
        try await needsLab(e)
        let server = e.server
        try await server.seedCardScreen([("apps/cardlab", 4, 0)])
        try await server.grantLinks("apps/cardlab", false)
        addTeardownBlock { try? await server.grantLinks("apps/cardlab", false) }
        let safari = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
        let example = { e.card("apps/cardlab").buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Example")).firstMatch }

        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        XCTAssertTrue(example().waitForExistence(timeout: 60), "the card's link button")
        e.waitForScreenRefreshed()
        example().tap()
        let notice = e.app.descendants(matching: .any).matching(identifier: "card-notice").firstMatch
        XCTAssertTrue(notice.waitForExistence(timeout: 10), "the screen says why nothing opened")
        XCTAssertTrue(notice.label.contains("Not opened") && notice.label.contains("open links"), "in one line: \(notice.label)")
        XCTAssertNotEqual(safari.state, .runningForeground, "no browser without the grant")
        e.shot("widgets-05-link-refused")
        e.app.terminate()

        try await server.grantLinks("apps/cardlab", true)
        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        XCTAssertTrue(example().waitForExistence(timeout: 60))
        e.waitForScreenRefreshed() // (the catalog read after the grant: the tile's sandbox lists cap:open-links)
        example().tap()
        XCTAssertTrue(e.until(20) { safari.state == .runningForeground }, "the link opens in Safari")
        e.app.activate()
    }

    /// A kept card whose runtime comes up (D350): drawn at once from the
    /// device, its title bar carrying the one working mark ("refreshing")
    /// while the tile holds ready(); then the runtime's tree adopted by key
    /// — what changed (its run count) changes, the card is never mounted
    /// again (no flash), and the mark goes.
    @MainActor
    func test06KeptCardAdoptsItsTreeByKey() async throws {
        let e = try E2E(self)
        try await needsLab(e)
        try await e.server.seedCardScreen([("apps/cardlab", 4, 0)])
        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        let readyLine = lab(e, "runs ")
        let first = e.app.descendants(matching: .any).matching(identifier: "card-mirror:apps/cardlab").firstMatch
        // this runtime's own tree after its ready() — not a kept copy an earlier test left, which says "ready yes" too
        XCTAssertTrue(e.until(60) { readyLine.exists && readyLine.label.hasSuffix("ready yes") && (first.value as? String ?? "").hasSuffix("live") },
                      "the lab's card, live and ready: \(readyLine.label) \(first.value ?? "-")")
        let runs = Int(readyLine.label.split(separator: " ")[1]) ?? 0
        // the app keeps the card's tree on disk within 2 s of a change (WidgetCache)
        try await Task.sleep(for: .seconds(4))
        e.app.terminate()

        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        let bar = e.cardBar("apps/cardlab")
        let probe = e.app.descendants(matching: .any).matching(identifier: "card-mirror:apps/cardlab").firstMatch
        let kept = lab(e, "runs \(runs) ready yes").waitForExistence(timeout: 20)
        e.shot("widgets-06-kept")
        XCTAssertTrue(kept, "the kept copy, at once: \(lab(e, "runs ").label), \(probe.value ?? "-"), \(bar.value ?? "-")")
        XCTAssertTrue(e.until(6) { (bar.value as? String ?? "").contains("refreshing") },
                      "its title bar says it is being brought up to date: \(bar.value ?? "")")
        XCTAssertEqual(probe.value as? String, "1 kept", "the kept copy, mounted once")
        e.shot("widgets-06-kept-refreshing")
        XCTAssertTrue(lab(e, "runs \(runs + 1) ready yes").waitForExistence(timeout: 40), "the runtime's tree, after its ready()")
        XCTAssertEqual(probe.value as? String, "1 live", "adopted by key: never mounted again")
        XCTAssertTrue(e.until(5) { !(bar.value as? String ?? "").contains("refreshing") }, "the mark goes: \(bar.value ?? "")")
        e.shot("widgets-06-adopted")
    }
}

extension E2EServer {
    static let cardsScreenID = "e2ecards1"
    static let cardsScreenName = "E2E cards"

    /// A mobile screen of `cards` — path, columns, rows (0: `auto`) — beside
    /// one web screen, as the app writes it (D348).
    func seedCardScreen(_ cards: [(path: String, span: Int, rows: Int)]) async throws {
        let web: [String: Any] = ["id": Self.webScreenID, "name": Self.webScreenName, "tiles": [Self.tile("apps/welcome", 0, 0)]]
        let tiles: [[String: Any]] = cards.enumerated().map { i, c in
            let rows: Any = c.rows == 0 ? "auto" : c.rows
            return ["path": c.path, "x": 0, "y": 384 * i, "w": 576, "h": 384, "mobile": ["i": i, "span": c.span, "rows": rows] as [String: Any]]
        }
        let mobile: [String: Any] = ["id": Self.cardsScreenID, "name": Self.cardsScreenName, "mode": "mobile", "parked": true,
                                     "arrange": ["mobile": ["v": 1]], "tiles": tiles]
        try await seedLayout(["screens": [web, mobile], "active": Self.webScreenID, "side": ["folders": []]])
        try await setPref("mobile-screens", nil)
    }

    /// Grants (or takes back) a tile's cap:open-links.
    func grantLinks(_ tile: String, _ on: Bool) async throws {
        let body: [String: Any] = ["from": tile, "target": "cap:open-links", "role": "writer"]
        if on { _ = try await send("POST", "/api/xbin/grants", json: body) } else { _ = try? await send("DELETE", "/api/xbin/grants", json: body) }
    }
}

extension E2E {
    /// The screen in front is no longer re-reading what it painted from the
    /// device (its working mark gone, D395): the workspace's catalog is current.
    func waitForScreenRefreshed() {
        let mark = app.descendants(matching: .any).matching(identifier: "refreshing-mark").firstMatch
        _ = until(30) { !mark.exists }
    }

    /// Back from the panel in front (the system's Back, or the panel's).
    func goBack() {
        let back = app.navigationBars.buttons["BackButton"]
        if back.exists && back.isHittable { back.tap() } else if backButton.exists { backButton.tap() }
        _ = app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 0.6) // the slide
    }
}
