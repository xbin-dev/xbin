import XCTest

/// A mobile screen of the cards xbin ships (D350), shot as a person would
/// see it (native/AGENTS.md → "Mac mini"): the agent template, the calendar
/// and email examples (with `XBIN_E2E_CARDS=1`), the counter, the coding
/// sandbox, GitHub and messaging bridge templates, the starter and the
/// admin console — each at the size its tile proposes — light and dark, at
/// the default text size and at xxxLarge, top to bottom
/// (`cards-<light|dark>-<default|large>-NN.png`). Not a check of any one
/// card: the pictures are looked at (the report says what they show); it
/// fails only when the screen or a card doesn't come up.
final class XbinCardsGalleryTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    static let screenID = "e2eshipped1"

    /// The shipped tiles in screen order: (path, the template that makes it, nil: copied in by e2e-xbind.sh).
    static let tiles: [(path: String, template: String?)] = [
        ("apps/agent", nil), ("apps/calendar", nil), ("apps/email", nil), ("apps/counter", nil),
        ("apps/sandbox", "coding-sandbox"), ("apps/github", "scm-github"), ("apps/bridge", "agent-messaging-bridge"),
        ("apps/starter", "starter"), ("tiles/admin", nil),
    ]

    @MainActor
    func test01ShippedCards() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        var have = try await server.components()
        for t in Self.tiles where !have.contains(t.path) {
            guard let source = t.template else { continue }
            _ = try? await server.send("POST", "/api/xbin/templates/new", json: ["source": source, "path": t.path])
        }
        let wanted = Self.tiles.map(\.path)
        // the tiles made here go again afterwards (held as deleted): other tests list the workspace's tiles
        let made = Self.tiles.filter { $0.template != nil && !have.contains($0.path) }.map(\.path)
        addTeardownBlock {
            for p in made { _ = try? await server.send("POST", "/api/xbin/tiles/delete", json: ["tile": p, "confirm": p]) }
        }
        let deadline = Date().addingTimeInterval(90)
        while Date() < deadline {
            have = try await server.components()
            if Self.tiles.allSatisfy({ $0.template == nil || have.contains($0.path) }) { break }
            try await Task.sleep(for: .seconds(2))
        }
        let shown = wanted.filter { have.contains($0) }
        print("xbin-e2e cards gallery: \(shown.joined(separator: " ")); missing: \(wanted.filter { !have.contains($0) }.joined(separator: " "))")
        if shown.contains("apps/calendar") { try await server.seedCalendarWeek() }
        if shown.contains("apps/email") {
            // the email card reads the calendar once its owner allowed it (examples/email's grants)
            for target in ["apps/calendar", "res:apps/calendar/bus"] {
                _ = try? await server.send("POST", "/api/xbin/grants", json: ["from": "apps/email", "target": target, "role": "reader"])
            }
        }
        if shown.contains("apps/sandbox") {
            // the sandbox manager in its normal state: its cap:sandboxes approved, as a workspace admin does
            // (unapproved, its card says so: native/fixtures/tile-coding-sandbox-card-ungranted)
            _ = try? await server.send("POST", "/api/xbin/grants", json: ["from": "apps/sandbox", "target": "cap:sandboxes", "role": "writer"])
        }
        if shown.contains("apps/agent") {
            try? await server.resetAgent()
            _ = try? await server.ask("hello", title: "Plan the week")
        }
        try await server.seedShippedScreen(Self.screenID, shown)

        for (text, size) in [("default", nil), ("large", "UICTContentSizeCategoryXXXL")] as [(String, String?)] {
            for appearance in ["light", "dark"] {
                let e = try E2E(self)
                e.app.launchArguments += ["-XbinAppearance", appearance]
                if let size { e.app.launchArguments += ["-UIPreferredContentSizeCategoryName", size] }
                e.launch()
                e.ensureWorkspace()
                e.openScreen(Self.screenID)
                XCTAssertTrue(e.card(shown[0]).waitForExistence(timeout: 30), "the screen's first card")
                // the cards' runtimes come up (each card's own tree, or its default body), then the pictures
                _ = e.until(25) { shown.prefix(4).allSatisfy { e.card($0).staticTexts.count > 1 } }
                _ = e.app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 4)
                for n in 1...6 {
                    e.shot("cards-\(appearance)-\(text)-\(String(format: "%02d", n))")
                    let last = e.card(shown[shown.count - 1])
                    if last.exists, e.app.windows.firstMatch.frame.contains(last.frame) { break }
                    e.app.swipeUp()
                    _ = e.app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 1.5)
                }
                e.app.terminate()
            }
        }
    }
}

extension E2EServer {
    /// A week of the calendar example's events (its agenda on the card):
    /// two later today, one tomorrow, one the day after — once.
    func seedCalendarWeek() async throws {
        let day = DateFormatter()
        day.locale = Locale(identifier: "en_US_POSIX")
        day.dateFormat = "yyyy-MM-dd"
        let now = Date()
        let today = day.string(from: now)
        let existing = (try? JSONSerialization.jsonObject(with: await send("GET", "/api/apps/calendar/upcoming?days=7"))) as? [String: Any]
        if ((existing?["events"] as? [Any]) ?? []).count >= 3 { return }
        let hour = Calendar.current.component(.hour, from: now)
        let later = { (h: Int) in String(format: "%02d:%02d", min(23, hour + h), h == 1 ? 30 : 0) }
        let events: [[String: Any]] = [
            ["day": today, "time": later(1), "title": "Design review"],
            ["day": today, "time": later(3), "title": "Ship the release notes"],
            ["day": day.string(from: now.addingTimeInterval(86_400)), "time": "09:30", "title": "Standup"],
            ["day": day.string(from: now.addingTimeInterval(2 * 86_400)), "time": "14:00", "title": "Dentist"],
        ]
        for e in events { _ = try await send("POST", "/api/apps/calendar/events", json: e) }
    }

    /// A mobile screen of `paths`, each card at the size its tile proposes
    /// (no span or rows in its entry: the app takes the tile's).
    func seedShippedScreen(_ id: String, _ paths: [String]) async throws {
        let tiles: [[String: Any]] = paths.enumerated().map { i, p in ["path": p, "x": 0, "y": 384 * i, "w": 576, "h": 384, "mobile": ["i": i]] }
        let mobile: [String: Any] = ["id": id, "name": "Shipped cards", "icon": "🃏", "mode": "mobile", "parked": true,
                                     "arrange": ["mobile": ["v": 1]], "tiles": tiles]
        let web: [String: Any] = ["id": Self.webScreenID, "name": Self.webScreenName, "tiles": [Self.tile("apps/welcome", 0, 0)]]
        try await setPref("layout", ["screens": [web, mobile], "active": Self.webScreenID, "side": ["folders": []]])
        try await setPref("mobile-screens", nil)
    }
}
