import XCTest

/// The app's own screens (D348, D349), end to end on a simulator against
/// the e2e xbind (native/AGENTS.md → "Mac mini"): after the update Home is
/// empty and From a web screen… makes a COPY (the old phone arrangement's
/// order and sizes; the web screen and the old pref untouched); the grid
/// draws title-bar cards, and Edit resizes and reorders them into the
/// layout pref; a relaunch that can't reach the workspace paints Home and
/// the screen from the device and says "Can't connect" (D395: Offline is
/// only a phone without a network); a native tile that is
/// slow to draw says "Still loading", why, and offers the web page — it
/// never opens it by itself; a tile's inner screen opens from its long
/// press as a panel at its route, and Back leaves it. Screenshots:
/// `mobile-NN-*.png`.
final class XbinMobileScreensTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func element(_ e: E2E, _ id: String) -> XCUIElement {
        e.app.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    /// The update leaves web screens only (one arranged for the phone by
    /// the old app): Home says "No screens on this phone yet."; From a web
    /// screen… lists it, marked; the pick opens the copy — the counter four
    /// columns wide, apps/wide two, the hidden welcome page left out — with
    /// the app's title bars; then Edit: apps/wide dragged by its bar to the
    /// top, the counter a row taller; Done writes it all into the layout pref.
    @MainActor
    func test01EmptyHomeThenFromAWebScreen() async throws {
        let e = try E2E(self)
        try await e.server.seedWebScreensOnly()
        let legacyBefore = try await e.server.pref("mobile-screens") as? NSDictionary
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        XCTAssertTrue(element(e, "home-empty").waitForExistence(timeout: 30), "Home: No screens on this phone yet.")
        XCTAssertFalse(e.screenRow(E2EServer.webScreenID).exists, "the web screen is not on Home")
        e.shot("mobile-01-empty-home")

        e.app.buttons.matching(identifier: "home-from-web").firstMatch.tap()
        let pick = e.app.buttons.matching(identifier: "web-screen:\(E2EServer.webScreenID)").firstMatch
        XCTAssertTrue(pick.waitForExistence(timeout: 10), "From a web screen… lists the web screen")
        XCTAssertTrue(e.app.staticTexts["Arranged on your phone"].exists, "…marked as arranged on the phone before")
        e.shot("mobile-02-from-web")
        pick.tap()

        let counterBar = e.cardBar("apps/counter")
        XCTAssertTrue(counterBar.waitForExistence(timeout: 20), "the copy opens: its cards under the app's title bars")
        XCTAssertTrue(e.card("apps/wide").exists, "apps/wide's card")
        XCTAssertFalse(e.card("apps/welcome").exists, "the tile the old arrangement hid is left out")
        XCTAssertTrue(e.until(10) { e.card("apps/counter").frame.width > e.card("apps/wide").frame.width * 1.6 },
                      "the counter four columns wide, apps/wide two: \(e.card("apps/counter").frame) \(e.card("apps/wide").frame)")
        e.shot("mobile-03-copy")

        var copyID = ""
        await e.eventually("the copy in the layout pref", timeout: 20) {
            guard let s = try await e.server.mobileScreens().first(where: { $0["name"] as? String == E2EServer.webScreenName }) else { return false }
            copyID = s["id"] as? String ?? ""
            let c = E2EServer.cards(s)
            return s["parked"] as? Bool == true && c.map(\.path) == ["apps/counter", "apps/wide"] && c.map(\.span) == [4, 2] && c.map(\.rows) == [3, 3]
        }
        XCTAssertFalse(copyID.isEmpty || copyID == E2EServer.webScreenID, "a copy with an id of its own: \(copyID)")
        let layout = try await e.server.pref("layout") as? [String: Any]
        let screens = (layout?["screens"] as? [[String: Any]]) ?? []
        let web = screens.first { $0["id"] as? String == E2EServer.webScreenID }
        XCTAssertNil(web?["mode"], "the web screen stays a web screen")
        XCTAssertEqual((web?["tiles"] as? [Any])?.count, 3, "…with its tiles")
        XCTAssertEqual(layout?["active"] as? String, E2EServer.webScreenID, "the web's active screen untouched")
        let legacyAfter = try await e.server.pref("mobile-screens") as? NSDictionary
        XCTAssertEqual(legacyAfter, legacyBefore, "the old phone arrangement kept as it was")

        // Edit on the grid: apps/wide by its bar onto the counter; the counter's corner a row down.
        e.app.buttons["Edit"].tap()
        let grip = element(e, "card-grip:apps/wide")
        XCTAssertTrue(grip.waitForExistence(timeout: 10), "edit mode: the grips")
        grip.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5))
            .press(forDuration: 0.3, thenDragTo: e.card("apps/counter").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)))
        XCTAssertTrue(e.until(5) { e.card("apps/wide").frame.minY < e.card("apps/counter").frame.minY },
                      "apps/wide first: \(e.card("apps/wide").frame) vs \(e.card("apps/counter").frame)")
        let before = e.card("apps/counter").frame
        let handle = element(e, "card-resize:apps/counter")
        let start = handle.exists ? handle.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5))
                                  : e.card("apps/counter").coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.95))
        start.press(forDuration: 0.2, thenDragTo: start.withOffset(CGVector(dx: 0, dy: before.height / 3 + 4)))
        XCTAssertTrue(e.until(5) { e.card("apps/counter").frame.height > before.height + 20 }, "the counter a row taller")
        e.shot("mobile-04-edit")
        e.app.buttons["Done"].tap()
        await e.eventually("the edit in the layout pref", timeout: 20) {
            let c = try await e.server.mobileCards(copyID)
            return c.map(\.path) == ["apps/wide", "apps/counter"] && c.last?.rows == 4
        }
        e.shot("mobile-05-saved")

        // Home: the screen's row.
        e.goHome()
        XCTAssertTrue(e.screenRow(copyID).waitForExistence(timeout: 10), "Home lists the new screen")
        XCTAssertFalse(element(e, "home-empty").exists, "…and no longer says it has none")
        e.shot("mobile-06-home")
    }

    /// A launch that can't reach the workspace (Debug's -XbinUnreachable)
    /// paints Home and the screen from what the device kept, at once, with
    /// the mark saying so — "Can't connect" and why (D395; "Offline" is the
    /// phone's network only) — no spinner, no empty Home.
    @MainActor
    func test02RelaunchOfflinePaintsFromDisk() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        e.launch()
        e.ensureWorkspace()
        e.openScreen()
        XCTAssertTrue(e.cardBar("apps/welcome").waitForExistence(timeout: 30), "the screen online")
        // the counter's own card drawn (the device keeps it a moment after), and the snapshot written after the refresh
        XCTAssertTrue(e.card("apps/counter").buttons["+1"].waitForExistence(timeout: 60), "the counter's card online")
        _ = e.until(4) { false }
        e.app.terminate()

        e.app.launchArguments += ["-XbinUnreachable", "YES"]
        e.launch()
        let row = e.screenRow()
        let bar = e.cardBar("apps/welcome")
        // the window may restore the screen itself, or Home
        XCTAssertNotNil(e.first(of: [row, bar], timeout: 8), "Home or the screen painted from the device at once")
        // (a retry runs every few seconds and says its step meanwhile: wait for the failed state)
        XCTAssertTrue(e.until(15) { self.element(e, "failed-mark").exists && self.element(e, "mark-title").label == "Can't connect" },
                      "the Can't connect mark")
        XCTAssertFalse(element(e, "offline-mark").exists, "not Offline: the simulator has a network")
        e.shot("mobile-07-offline-home")
        e.openScreen()
        XCTAssertTrue(bar.waitForExistence(timeout: 8), "the screen's cards from the device")
        XCTAssertTrue(e.card("apps/counter").exists && e.card("apps/wide").exists, "every card")
        XCTAssertTrue(e.until(10) { e.card("apps/counter").descendants(matching: .any).matching(identifier: "kept-copy").firstMatch.exists },
                      "the counter's kept card, said so")
        e.shot("mobile-08-offline-screen")
        e.app.terminate()
    }

    /// A native tile that draws nothing for a minute (apps/slow): after
    /// about 6 s the stuck bar — "Still loading", the reason, Open the web
    /// page — and the web page does NOT open by itself; the button opens it.
    @MainActor
    func test03SlowTileSaysStillLoading() async throws {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.openTile("apps/slow")
        let stuck = element(e, "stuck-bar")
        XCTAssertTrue(stuck.waitForExistence(timeout: 20), "Still loading, after about 6 s")
        let reason = element(e, "stuck-reason")
        XCTAssertTrue(reason.exists, "why")
        print("xbin-e2e: the stuck reason: \(reason.label)")
        e.shot("mobile-09-still-loading")
        let page = e.app.webViews.staticTexts["The slow tile's web page"]
        XCTAssertFalse(e.until(15) { page.exists }, "never the web page by itself")
        XCTAssertTrue(stuck.exists, "still the bar")
        e.app.buttons.matching(identifier: "stuck-open-web").firstMatch.tap()
        XCTAssertTrue(page.waitForExistence(timeout: 30), "the web page, for this visit")
        e.shot("mobile-10-web-for-this-visit")
    }

    /// A tile's inner screen (apps/inner: `mobile.screens` [{route: orders}]):
    /// its long press lists "Orders"; it opens as a panel at `#orders` (the
    /// tile's view reads the route); Back leaves it.
    @MainActor
    func test04InnerScreenOpensAndGoesBack() async throws {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        let row = e.findTile("apps/inner")
        row.press(forDuration: 1.2)
        let orders = e.app.buttons["Orders"]
        XCTAssertTrue(orders.waitForExistence(timeout: 10), "the long press lists the tile's inner screen")
        e.shot("mobile-11-inner-menu")
        orders.tap()
        let order = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Order 42")).firstMatch
        XCTAssertTrue(order.waitForExistence(timeout: 30), "the panel at #orders: the tile's orders")
        XCTAssertFalse(e.app.staticTexts["Welcome to the inner tile"].exists, "not the tile's root")
        e.shot("mobile-12-inner-screen")
        (e.barItem("panel-back") ?? e.backButton).tap()
        // (the panel kept aside for forward keeps its tree: gone from the window, not from the app)
        XCTAssertTrue(e.until(10) { !order.exists || !e.hittableInWindow(order) }, "Back leaves the inner screen")
        XCTAssertTrue(e.app.searchFields["Search tiles"].exists || e.barItem("panel-back") == nil, "back where the tile was opened from")
        e.shot("mobile-13-back")
    }

    /// A tile switched off in the workspace (disabled) keeps its place on
    /// the screen as a static card that says so and loads nothing; Edit
    /// mode's "Edit on the web" opens the web's editor of the screen
    /// (`/xbin/mobile#<id>`), signed in.
    @MainActor
    func test06SwitchedOffCardAndEditOnTheWeb() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens()
        _ = try await e.server.send("POST", "/api/xbin/lifecycle", json: ["component": "apps/welcome", "state": "disabled"])
        let server = e.server
        addTeardownBlock { _ = try? await server.send("POST", "/api/xbin/lifecycle", json: ["component": "apps/welcome", "state": "enabled"]) }
        do {
            e.launch()
            e.ensureWorkspace()
            e.openScreen()
            let off = e.app.descendants(matching: .any).matching(identifier: "static-card").firstMatch
            XCTAssertTrue(off.waitForExistence(timeout: 30), "the switched-off tile's card stays on the screen")
            XCTAssertTrue(off.label.contains("Switched off"), "it says so: \(off.label)")
            XCTAssertFalse(e.cardBar("apps/welcome").exists, "no title bar to open it by")
            XCTAssertTrue(e.cardBar("apps/counter").waitForExistence(timeout: 10), "the others as they were")
            e.shot("mobile-30-switched-off")
            e.app.buttons["Edit"].tap()
            let web = element(e, "edit-on-web")
            XCTAssertTrue(web.waitForExistence(timeout: 10), "Edit on the web, in Edit mode")
            web.tap()
            XCTAssertTrue(e.app.navigationBars["Mobile screens"].waitForExistence(timeout: 20)
                          || e.app.staticTexts["Mobile screens"].waitForExistence(timeout: 5), "the web's mobile screens page")
            XCTAssertTrue(e.app.webViews.firstMatch.waitForExistence(timeout: 30), "in a web view, signed in")
            e.shot("mobile-31-edit-on-web")
        }
    }

    /// A card whose tile was deleted (D351): the e2e account is an admin,
    /// so it may see the tile's deleted record, and the card says when it
    /// was deleted and until when it can be restored — the web editor's
    /// words and dates; the screen keeps the card's place.
    @MainActor
    func test07GoneCardSaysWhenItWasDeleted() async throws {
        let e = try E2E(self)
        let path = "apps/gone\(Int.random(in: 1000...9999))"
        _ = try await e.server.send("POST", "/api/xbin/templates/new", json: ["source": "starter", "path": path])
        await e.eventually("\(path) in the workspace", timeout: 60) { try await e.server.components().contains(path) }
        try await e.server.seedCardScreen([(path, 2, 2), ("apps/counter", 2, 3)])
        _ = try await e.server.send("POST", "/api/xbin/tiles/delete", json: ["tile": path, "confirm": path])
        let list = try JSONSerialization.jsonObject(with: await e.server.send("GET", "/api/xbin/tiles/deleted")) as? [String: Any]
        let record = try XCTUnwrap((list?["deleted"] as? [[String: Any]])?.first { $0["tile"] as? String == path && $0["state"] as? String == "deleted" },
                                   "the deleted record of \(path)")
        let on = try XCTUnwrap(Self.dateWords(record["committed"] ?? record["at"]), "when it was deleted: \(record)")
        let until = try XCTUnwrap(Self.dateWords((record["wipe"] as? [String: Any])?["at"] ?? record["wipesAt"]), "when its wipe is due: \(record)")
        e.launch()
        e.ensureWorkspace()
        e.openScreen(E2EServer.cardsScreenID)
        let gone = e.card(path).descendants(matching: .any).matching(identifier: "static-card").firstMatch
        XCTAssertTrue(gone.waitForExistence(timeout: 30), "the gone tile's card keeps its place")
        let words = "No longer in this workspace: deleted on \(on); it can be restored until \(until)."
        XCTAssertTrue(e.until(20) { gone.label.contains(words) }, "it says when it was deleted and until when it can be restored: \(gone.label)")
        XCTAssertTrue(e.cardBar("apps/counter").exists, "the others as they were")
        e.shot("mobile-32-gone-card")
    }

    /// "Wed 23 Dec 2026" (web/tile-delete-words.js `dateWords`) of an RFC 3339 time, in this device's zone.
    static func dateWords(_ v: Any?) -> String? {
        guard let s = v as? String else { return nil }
        let p = ISO8601DateFormatter()
        p.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        var d = p.date(from: s)
        if d == nil { p.formatOptions = [.withInternetDateTime]; d = p.date(from: s) }
        guard let d else { return nil }
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.dateFormat = "EEE d MMM yyyy"
        return f.string(from: d)
    }

    /// The new surfaces light and dark (iPhone and iPad alike): Home with
    /// a screen, the grid, edit mode, the name and emoji sheet.
    @MainActor
    func test05Gallery() async throws {
        for appearance in ["light", "dark"] {
            let e = try E2E(self)
            try await e.server.seedScreens(folder: true)
            e.app.launchArguments += ["-XbinAppearance", appearance]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            XCTAssertTrue(e.screenRow().waitForExistence(timeout: 30))
            e.shot("mobile-\(appearance)-20-home")
            e.openScreen()
            XCTAssertTrue(e.cardBar("apps/welcome").waitForExistence(timeout: 20))
            _ = e.until(8) { e.card("apps/counter").staticTexts.count > 1 } // the counter's own card, once it ran
            e.shot("mobile-\(appearance)-21-screen")
            e.app.buttons["Edit"].tap()
            XCTAssertTrue(element(e, "card-grip:apps/welcome").waitForExistence(timeout: 10))
            e.shot("mobile-\(appearance)-22-edit")
            e.app.buttons["Name and emoji…"].tap()
            XCTAssertTrue(element(e, "screen-emoji").waitForExistence(timeout: 10))
            e.shot("mobile-\(appearance)-23-name")
            e.app.buttons["Cancel"].tap()
            e.app.buttons["Edit as a list"].tap()
            XCTAssertTrue(element(e, "edit-row:apps/welcome").waitForExistence(timeout: 10), "the list editor")
            e.shot("mobile-\(appearance)-24-list")
            e.app.buttons["Done"].tap()
            e.app.terminate()
        }
    }
}
