import XCTest

/// Tile icons in the app (D369; docs/tile-icons.md, the web's
/// `<bx-tile-icon>`): every place the app names a tile draws its plate —
/// Home's search rows, a screen's card bars, a tile's own bar, the
/// switcher's "Used recently", the inbox's source heading — the picture
/// xbind serves at the smallest size at least the drawn pixels, `ground=night`
/// in dark mode; a switched-off tile's card dimmed; a tile with no icon of
/// its own (apps/wide, scripts/testdata/e2e-tiles) xbind's grey fallback
/// plate with its letter. What is drawn is read from Debug's plate probe
/// (`-XbinPlateProbe YES`: `place:path=ready <px> <ground>[ dim]`).
/// Screenshots `icons-<light|dark>-NN-*.png`.
final class XbinTileIconsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The probe's lines: `place:path` → state.
    @MainActor private func plates(_ e: E2E) -> [String: String] {
        let p = e.app.descendants(matching: .any).matching(identifier: "plate-probe").firstMatch
        guard p.exists else { return [:] }
        var out: [String: String] = [:]
        for line in p.label.split(separator: "\n") {
            guard let eq = line.firstIndex(of: "=") else { continue }
            out[String(line[..<eq])] = String(line[line.index(after: eq)...])
        }
        return out
    }

    /// Waits until `place:path` reads `want`; fails with what it read.
    @MainActor private func expectPlate(_ e: E2E, _ key: String, _ want: String, _ what: String,
                                        file: StaticString = #filePath, line: UInt = #line) {
        var seen = ""
        let ok = e.until(30) { seen = plates(e)[key] ?? "(none)"; return seen == want }
        XCTAssertTrue(ok, "\(what): \(key) reads \(want), not \(seen)", file: file, line: line)
    }

    /// The served size a plate `points` wide asks for on this simulator
    /// (TileIcon.servedSize: the smallest of xbind's sizes at least the pixels).
    @MainActor private func px(_ points: CGFloat) -> Int {
        let scale = XCUIScreen.main.screenshot().image.scale
        let want = Int((points * scale).rounded(.up))
        return [16, 24, 32, 48, 64, 96, 128, 180, 256, 512].first { $0 >= want } ?? 512
    }

    /// The e2e workspace's rows: every one carries iconImage; the counter's and
    /// the welcome tile's are their own files, apps/wide's is the fallback.
    private static func checkRows(_ s: E2EServer) async throws {
        let rows = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/components")) as? [[String: Any]] ?? []
        func row(_ p: String) -> [String: Any]? { rows.first { $0["path"] as? String == p } }
        for p in ["apps/counter", "apps/welcome", "apps/wide"] {
            XCTAssertFalse((row(p)?["iconImage"] as? String ?? "").isEmpty, "\(p)'s row carries iconImage")
        }
        XCTAssertEqual(row("apps/counter")?["iconOwn"] as? Bool, true, "the counter's icon is its own (examples/counter-go/icon.svg)")
        XCTAssertNil(row("apps/wide")?["iconOwn"], "apps/wide has none: xbind's fallback")
    }

    @MainActor
    func test01PlatesWhereTilesAreNamed() async throws { try await walk("light") }

    @MainActor
    func test02PlatesInDark() async throws { try await walk("dark") }

    @MainActor
    private func walk(_ appearance: String) async throws {
        let e = try E2E(self)
        let s = e.server
        try await Self.checkRows(s)
        try await s.seedScreens()
        let inbox = (try? await s.inboxPrepare()) != nil
        if inbox { _ = try await s.tileNotify("apps/counter", title: "E2E plate note", body: "From the counter.") }
        let g = appearance == "dark" ? "night" : "day"
        e.app.launchArguments += ["-XbinPlateProbe", "YES", "-XbinAppearance", appearance]
        e.launch()
        e.ensureWorkspace()

        // Home's search: a tile with its own icon, and one with the fallback
        XCTAssertTrue(e.findTile("apps/counter").waitForExistence(timeout: 30), "search finds the counter")
        expectPlate(e, "row:apps/counter", "ready \(px(20)) \(g)", "a search row's plate")
        e.shot("icons-\(appearance)-01-search")
        e.endSearch()
        XCTAssertTrue(e.findTile("apps/wide").waitForExistence(timeout: 30), "search finds apps/wide")
        expectPlate(e, "row:apps/wide", "ready \(px(20)) \(g)", "the fallback plate (a tile with no icon)")
        e.shot("icons-\(appearance)-02-fallback")
        e.endSearch()

        // a screen's cards: each bar's plate left of the name
        e.openScreen()
        XCTAssertTrue(e.cardBar("apps/counter").waitForExistence(timeout: 30), "the screen's cards")
        for p in ["apps/counter", "apps/welcome", "apps/wide"] {
            expectPlate(e, "card:\(p)", "ready \(px(16)) \(g)", "\(p)'s card bar")
        }
        e.shot("icons-\(appearance)-03-screen")

        // a tile's own bar: a web tile's inline bar, its plate beside its name (a native view whose own tree titles its
        // screen in large shows the plate once the large title folds into the bar)
        e.cardBar("apps/welcome").tap()
        expectPlate(e, "bar:apps/welcome", "ready \(px(20)) \(g)", "the tile's bar")
        e.shot("icons-\(appearance)-04-tile-bar")
        // the name beside the plate, or — a phone's bar with no room between its buttons — the plate alone, named:
        // an element called "Welcome" in the bar's band at the top of the window
        // (an iPhone's bar — the screen's way back, the switcher, ⋯, the agent's button — leaves the system no room for a
        // title: it drops the principal item, plate and all, as it showed no title there before; checked where it fits)
        let top = e.app.windows.firstMatch.frame.minY + 140
        if e.app.windows.firstMatch.frame.width > 700 { XCTAssertTrue(e.until(10) {
            let named = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "Welcome"))
            return (0..<min(named.count, 8)).contains { named.element(boundBy: $0).frame.maxY < top && named.element(boundBy: $0).frame.height > 0 }
        }, "the bar names the tile (its plate, and its name where there is room)") }

        // the switcher's Used recently, from the screen's bar (a Duo's vertical bar folds it away on a tile's screen;
        // Home names it in its header)
        e.openScreen()
        XCTAssertTrue(e.cardBar("apps/counter").waitForExistence(timeout: 20), "back on the screen")
        if let sw = e.barItem("Workspaces") {
            sw.tap()
            XCTAssertTrue(e.app.staticTexts["Used recently"].waitForExistence(timeout: 10), "the switcher opens")
        } else {
            e.openSwitcher(showing: e.app.staticTexts["Used recently"])
        }
        expectPlate(e, "switcher:apps/welcome", "ready \(px(20)) \(g)", "Used recently")
        e.shot("icons-\(appearance)-05-switcher")
        e.app.buttons.matching(identifier: "switcher-recent").firstMatch.tap() // the tile again: the switcher closes
        XCTAssertTrue(e.until(10) { !e.app.staticTexts["Used recently"].exists }, "the switcher closed")

        // the notification inbox: its row's picture
        if inbox {
            e.goHome()
            let needs = e.app.buttons["Needs you"]
            XCTAssertTrue(needs.waitForExistence(timeout: 20), "Home's Needs you")
            needs.tap()
            XCTAssertTrue(e.containing("E2E plate note").waitForExistence(timeout: 30), "the counter's notification in the inbox")
            expectPlate(e, "inbox:apps/counter", "ready \(px(32)) \(g)", "the inbox's row: what it is from")
            e.shot("icons-\(appearance)-06-inbox")
            e.tapSheetDone()
        }

        guard appearance == "light" else { return }
        // a switched-off tile's card: its plate dimmed, never repainted
        // The order that failed in the complete suite (2026-12-21): the workspace's partition modes already settled, so
        // the disable is answered by its `reload` alone. A fresh workspace settles them at its first manifest write after
        // the workspace agent came up (xbin/wsagent's auto mode: a `partitions` mode event, about 0.3 s after) — and that
        // event, not the disable's `reload`, was what made an app before da4e27094 read its catalog again; any workspace
        // past its first change sends none. A throwaway write on another tile settles them first, whatever ran before.
        for state in ["disabled", "enabled"] {
            _ = try await s.send("POST", "/api/xbin/lifecycle", json: ["component": "apps/report", "state": state])
        }
        addTeardownBlock { _ = try? await s.send("POST", "/api/xbin/lifecycle", json: ["component": "apps/report", "state": "enabled"]) }
        try await Task.sleep(nanoseconds: 3_000_000_000) // the rescan's debounce, its event, a catalog read: all over
        // xbind's answer read, and its own view of the tile checked, before the card is: a refusal fails here with
        // the server's words (send throws on one), an answer that didn't switch it off says what it said
        let answer = try await s.send("POST", "/api/xbin/lifecycle", json: ["component": "apps/wide", "state": "disabled"])
        addTeardownBlock { _ = try? await s.send("POST", "/api/xbin/lifecycle", json: ["component": "apps/wide", "state": "enabled"]) }
        let said = (try? JSONSerialization.jsonObject(with: answer)) as? [String: Any]
        XCTAssertEqual(said?["state"] as? String, "disabled", "xbind's answer to the disable: \(String(decoding: answer.prefix(300), as: UTF8.self))")
        let rows = (try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/components")) as? [[String: Any]]) ?? []
        let wide = rows.first { $0["path"] as? String == "apps/wide" }
        XCTAssertEqual(wide?["state"] as? String, "disabled", "xbind lists apps/wide switched off: \(wide ?? [:])")
        e.openScreen()
        // (its own place: an iPad keeps the screen's live card aside in its panel stack, which may draw again)
        expectPlate(e, "card-off:apps/wide", "ready \(px(16)) \(g) dim", "a switched-off tile's card")
        e.shot("icons-\(appearance)-07-switched-off")
    }
}
