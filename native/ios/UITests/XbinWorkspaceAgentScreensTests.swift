import XCTest

/// Screens the workspace agent proposes, in the app (D362, D363;
/// docs/protocol/delegation.md §Screens, workspace.md §Screens a plan
/// writes), against the e2e xbind with a workspace agent
/// (`XBIN_E2E_WSAGENT=1`: hack/fakeopenai scripted by the message's `ws:`
/// line, so `plan_propose` files the plan as the agent's own).
///
/// - test01PlanMakesAPhoneScreen: a plan of a phone screen (a card's size
///   clamped: xbind's note), an arrangement of the person's Tiled web screen
///   and a new screen of an org. The review: each line's tag, the phone
///   screen's cards and the Tiled outline a line a block with its indents
///   (each deeper line further in, also at the largest text size, dark), the
///   clamp a NOTE not a WARNING, the person's own lines ticked, the org's
///   line unticked with its SHARED warning; one Apply → xbind writes the
///   layout, Home lists the phone screen once the layout reloads, its cards
///   in order and their sizes, as the layout pref holds them.
///   `wsscreens-NN-<what>.png`.
/// - test02ApplyElsewhere: the app open on Home, a plan's phone screen
///   applied elsewhere (the web's Apply: the person's other login) → Home
///   lists it with no relaunch. `wsscreens-elsewhere-NN-<what>.png`.
/// - test03Preference: "Let my agent see and arrange my screens" — on by
///   default, its line under it, off saved at once (xbind's preferences say
///   so), kept, on again once armed. `wsscreens-prefs-NN-<what>.png`.
final class XbinWorkspaceAgentScreensTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    private static func stamp() -> String { "\(Int(Date().timeIntervalSince1970) % 1_000_000)\(Int.random(in: 10...99))" }

    @MainActor
    func test01PlanMakesAPhoneScreen() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let n = Self.stamp()
        let org = "e2escr\(n)", orgName = "E2E screens \(n)", pager = "Pager \(n)", board = "Board \(n)"
        _ = try await s.send("POST", "/api/xbin/orgs", json: ["id": org, "name": orgName])
        addTeardownBlock {
            _ = try? await s.send("DELETE", "/api/xbin/orgs/\(org)")
            try? await s.seedScreens()
        }
        try await s.seedTiledScreen()
        let run = try await s.wsPrepare("E2E screens \(n)")
        let ref = try await s.wsScreenPlan(run, title: "Screens for the counter", changes: [
            ["kind": "screen.new", "args": ["name": pager, "phone": true,
                                            "layout": [["tile": "apps/counter", "span": 6, "rows": 2], ["tile": "apps/wide", "span": 2, "rows": 3]]],
             "why": "the counter on the phone"],
            ["kind": "screen.layout", "args": ["screen": "me/\(E2EServer.tiledScreenID)",
                                               "layout": ["row": ["apps/welcome", ["col": ["apps/counter", "apps/wide"]]]]],
             "why": "the wide page under the counter"],
            ["kind": "screen.new", "args": ["name": board, "for": "org:\(org)", "layout": ["apps/counter"]], "why": "the team's board"],
        ])
        addTeardownBlock { _ = try? await s.send("POST", "/api/xbin/delegate/changesets/\(ref)/reject", json: [:]) } // (a run that stopped before Apply)

        func tick(_ e: E2E, _ i: Int) -> XCUIElement { e.app.buttons.matching(identifier: "changeset-tick-\(i)").firstMatch }
        func line(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }
        var shots = 0
        func shot(_ e: E2E, _ name: String) {
            shots += 1
            e.shot(String(format: "wsscreens-%02d-%@", shots, name))
        }
        func review(_ e: E2E) -> XCUIElement {
            e.wsInbox("inbox-changeset:\(ref)")
            let heading = e.element("changeset-heading")
            e.expect(heading, 30, "the plan's review")
            XCTAssertEqual(heading.label, "Your agent proposes 3 changes")
            return heading
        }
        /// The Tiled outline: a line a block, each deeper line further in, the siblings at one x.
        func outlineHolds(_ e: E2E, _ what: String) {
            let l = (0..<5).map { line(e, "changeset-after-2-\($0)") }
            e.wsScrollTo(l[4])
            XCTAssertEqual(l.map(\.label), ["Side by side:", "apps/welcome", "One above the other:", "apps/counter", "apps/wide"], what)
            let x = l.map(\.frame.minX)
            XCTAssertTrue(x[1] > x[0] + 4 && abs(x[2] - x[1]) < 1.5 && x[3] > x[2] + 4 && abs(x[4] - x[3]) < 1.5, "\(what): the indents kept \(x)")
            XCTAssertTrue(l[3].frame.minY > l[2].frame.minY && l[2].frame.minY > l[1].frame.minY, "\(what): a line a block")
        }

        // ---- the review, light: tags, rows, the note, the ticks (the first launch signs in) ----
        var e = try E2E(self)
        e.app.launchArguments += ["-XbinAppearance", "light"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        _ = review(e)
        let one = tick(e, 1)
        XCTAssertTrue(one.label.hasPrefix("Change 1 of 3, selected. Add the phone screen “\(pager)” to your screens: 2 cards"), one.label)
        XCTAssertTrue(one.label.contains("Note: apps/counter: 6×2 is outside what its card allows, so 4×2") && !one.label.contains("Warning"), one.label)
        XCTAssertEqual(line(e, "changeset-after-1-0").label, "1. apps/counter (4×2)")
        XCTAssertEqual(line(e, "changeset-after-1-1").label, "2. apps/wide (2×3)")
        let note = line(e, "changeset-note-1")
        XCTAssertTrue(note.exists && note.label.contains("NOTE") && !note.label.contains("WARNING"), "xbind's tagless note reads NOTE: \(note.label)")
        XCTAssertTrue(e.element("new screen").exists || e.element("NEW SCREEN").exists, "the line's tag")
        shot(e, "review-phone-screen")
        let two = tick(e, 2)
        XCTAssertTrue(two.label.hasPrefix("Change 2 of 3, selected. Arrange your screen “\(E2EServer.tiledScreenName)”"), two.label)
        outlineHolds(e, "at the default size")
        XCTAssertEqual((0..<3).map { line(e, "changeset-before-2-\($0)").label }, ["Side by side:", "apps/welcome", "apps/counter"])
        XCTAssertTrue(e.element("screen layout").exists || e.element("SCREEN LAYOUT").exists, "the arrangement's tag")
        shot(e, "review-outline")
        let three = tick(e, 3)
        let shared = line(e, "changeset-warning-3")
        e.wsScrollTo(shared)
        XCTAssertTrue(shared.label.contains("SHARED") && shared.label.contains("everyone in \(orgName) sees this screen"), shared.label)
        XCTAssertTrue(three.label.hasPrefix("Change 3 of 3, not selected. Add the screen “\(board)” to"), "a shared screen's line starts unticked: \(three.label)")
        XCTAssertTrue(three.label.contains("Warning, shared: everyone in \(orgName) sees this screen"), three.label)
        shot(e, "review-shared-warning")
        e.app.terminate()

        // ---- the review at the largest text size, dark: the outline keeps its indents ----
        e = try E2E(self)
        e.app.launchArguments += ["-XbinAppearance", "dark", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        _ = review(e)
        e.wsScrollTo(line(e, "changeset-after-1-1"))
        shot(e, "review-xxxl-phone-screen")
        outlineHolds(e, "at the largest text size")
        shot(e, "review-xxxl-outline")
        e.app.terminate()

        // ---- light again: one Apply ----
        e = try E2E(self)
        e.app.launchArguments += ["-XbinAppearance", "light", "-XbinAgentArmSeconds", "3"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        _ = review(e)
        let apply = e.app.buttons.matching(identifier: "changeset-allow").firstMatch
        XCTAssertEqual(apply.label, "Apply 2 changes…", "the person's own two lines, ticked")
        XCTAssertTrue(e.until(15) { apply.isEnabled }, "Apply arms")
        apply.tap()
        let results = e.element("changeset-results")
        e.expect(results, 60, "the results, in place")
        shot(e, "results")

        // xbind applied the two lines of the person's own, never the org's
        let cs = try await s.wsChangeSet(ref)
        let items = cs["items"] as? [[String: Any]] ?? []
        XCTAssertEqual(items.map { $0["result"] as? String ?? "" }, ["applied", "applied", "rejected"], "\(items)")
        let made = try XCTUnwrap((items.first?["out"] as? [String: Any])?["screen"] as? String, "the new screen's ref")
        XCTAssertTrue(made.hasPrefix("me/"), made)
        let id = String(made.dropFirst(3))
        let cards = try await s.mobileCards(id)
        XCTAssertEqual(cards.map(\.path), ["apps/counter", "apps/wide"])
        XCTAssertEqual(cards.map(\.span), [4, 2])
        XCTAssertEqual(cards.map(\.rows), [2, 3])

        // Home lists it once the layout reloads (xbind's write: the prefs event has no writer); its cards in order, sized
        if e.app.buttons.matching(identifier: "changeset-done").firstMatch.exists { e.app.buttons.matching(identifier: "changeset-done").firstMatch.tap() }
        XCTAssertTrue(e.until(20) { !results.exists }, "the review closed")
        e.goHome()
        let row = e.screenRow(id)
        e.expect(row, 30, "Home lists the phone screen the plan made")
        XCTAssertTrue(row.label.contains(pager), row.label)
        shot(e, "home")
        e.openScreen(id)
        let counter = e.card("apps/counter"), wide = e.card("apps/wide")
        e.expect(counter, 30, "the counter's card")
        e.expect(wide, 30, "apps/wide's card")
        XCTAssertTrue(e.until(10) { counter.frame.minY < wide.frame.minY && counter.frame.width > wide.frame.width * 1.6 },
                      "the counter first, four columns to apps/wide's two: \(counter.frame) \(wide.frame)")
        shot(e, "phone-screen")
        e.app.terminate()
    }

    @MainActor
    func test02ApplyElsewhere() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let n = Self.stamp(), desk = "Desk \(n)"
        // the layout as it was is put back when the test ends, with an informed write (D363 keeps the agent's
        // screen through a blind one): the next class finds no Desk of this test's
        let before = try (try await s.pref("layout")).map { try JSONSerialization.data(withJSONObject: $0) } // (Data: Sendable)
        addTeardownBlock {
            if let d = before, let b = try? JSONSerialization.jsonObject(with: d) as? [String: Any] {
                try? await s.seedLayout(b)
            } else {
                try? await s.seedScreens()
            }
            let after = (try? await s.pref("layout") as? [String: Any])?["screens"] as? [[String: Any]] ?? []
            XCTAssertFalse(after.contains { ($0["name"] as? String) == desk }, "\(desk) gone with the test")
        }
        try await s.seedTiledScreen()
        let run = try await s.wsPrepare("E2E screens elsewhere \(n)")
        let ref = try await s.wsScreenPlan(run, title: "A desk on the phone", changes: [
            ["kind": "screen.new", "args": ["name": desk, "phone": true, "layout": ["apps/wide", ["tile": "apps/counter", "span": 4, "rows": 3]]], "why": "both at hand"],
        ])
        addTeardownBlock { _ = try? await s.send("POST", "/api/xbin/delegate/changesets/\(ref)/reject", json: [:]) }
        let e = try E2E(self)
        e.app.launchArguments += ["-XbinAppearance", "light"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.expect(e.app.buttons.matching(identifier: "home-from-web").firstMatch, 30, "Home, loaded")
        XCTAssertFalse(e.containing(desk).exists, "no \(desk) yet")
        e.shot("wsscreens-elsewhere-01-before")
        // the web's Apply: the person's other login approves it while the app shows Home
        _ = try await s.send("POST", "/api/xbin/delegate/changesets/\(ref)/approve",
                             json: ["items": [1], "knows": ["screen.new", "screen.layout", "screen.set", "notes"]])
        let applied = try await s.wsChangeSet(ref)
        let made = ((applied["items"] as? [[String: Any]])?.first?["out"] as? [String: Any])?["screen"] as? String
        let id = String(try XCTUnwrap(made, "the new screen's ref: \(applied)").dropFirst(3))
        let row = e.screenRow(id)
        e.expect(row, 30, "Home lists it with no relaunch")
        e.shot("wsscreens-elsewhere-02-home")
        e.openScreen(id)
        let wide = e.card("apps/wide"), counter = e.card("apps/counter")
        e.expect(counter, 30, "the counter's card")
        XCTAssertTrue(e.until(10) { wide.exists && wide.frame.minY <= counter.frame.minY }, "apps/wide first: \(wide.frame) \(counter.frame)")
        e.shot("wsscreens-elsewhere-03-screen")
        e.app.terminate()
    }

    @MainActor
    func test03Preference() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["screens": NSNull()])
        addTeardownBlock { _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["screens": NSNull()]) }
        func saved() async throws -> Any? {
            (try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/agent/prefs")) as? [String: Any])?["screens"]
        }
        let e = try E2E(self)
        e.app.launchArguments += ["-XbinAppearance", "light", "-XbinAgentGate", "allow"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()
        e.wsChromeMenu("Preferences")
        e.expect(e.app.buttons["Done"], 30, "Preferences")
        let toggle = e.app.switches.matching(identifier: "prefs-screens").firstMatch
        for _ in 0..<6 where !toggle.exists { e.app.swipeUp() }
        e.expect(toggle, 30, "the switch")
        e.wsScrollTo(toggle)
        XCTAssertTrue(toggle.label.contains("Let my agent see and arrange my screens"), "its words: \(toggle.label)")
        XCTAssertTrue(e.until(10) { toggle.value as? String == "1" }, "on by default: \(toggle.value ?? "")")
        let words = e.containing("It reads your own screens and proposes new ones")
        for _ in 0..<4 where !(words.exists && words.isHittable) { e.app.swipeUp() }
        XCTAssertTrue(e.until(5) { words.exists }, "what it does, under it")
        e.shot("wsscreens-prefs-01-on")
        e.wsScrollTo(toggle)
        XbinWorkspaceAgentNudgeTests.flip(toggle, in: e) // off: narrowing is never held
        XCTAssertTrue(e.until(10) { toggle.value as? String == "0" }, "off: \(toggle.value ?? "")")
        await e.eventually("xbind keeps it off", timeout: 15) { try await saved() as? Bool == false }
        e.shot("wsscreens-prefs-02-off")
        e.tapSheetDone()
        e.wsChromeMenu("Preferences")
        e.expect(e.app.buttons["Done"], 30, "Preferences again")
        for _ in 0..<6 where !toggle.exists { e.app.swipeUp() }
        e.expect(toggle, 30, "the switch again")
        e.wsScrollTo(toggle)
        XCTAssertTrue(e.until(10) { toggle.value as? String == "0" }, "kept off: \(toggle.value ?? "")")
        // on again: it widens what the agent reads — armed like Allow, so a moment after the sheet shows
        try await Task.sleep(for: .milliseconds(1200))
        XbinWorkspaceAgentNudgeTests.flip(toggle, in: e)
        XCTAssertTrue(e.until(10) { toggle.value as? String == "1" }, "on again: \(toggle.value ?? "")")
        await e.eventually("xbind has it on (never set)", timeout: 15) { let v = try await saved(); return v == nil || v is NSNull }
        e.tapSheetDone()
        e.app.terminate()
    }
}

extension E2EServer {
    /// A Tiled web screen of the person's own beside the screens tests' web
    /// screen (D362: a line arranges it), and no phone screen.
    static let tiledScreenID = "e2etiled"
    static let tiledScreenName = "E2E tiled"

    func seedTiledScreen() async throws {
        let web: [String: Any] = ["id": Self.webScreenID, "name": Self.webScreenName,
                                  "tiles": [Self.tile("apps/welcome", 0, 0), Self.tile("apps/counter", 576, 0), Self.tile("apps/wide", 0, 384)]]
        let tiled: [String: Any] = ["id": Self.tiledScreenID, "name": Self.tiledScreenName, "mode": "tiled",
                                    "tiles": [Self.tile("apps/welcome", 0, 0), Self.tile("apps/counter", 576, 0)],
                                    "arrange": ["tiling": ["split": "row", "ratio": 0.5, "a": ["leaf": "apps/welcome"], "b": ["leaf": "apps/counter"]]]]
        try await seedLayout(["screens": [web, tiled], "active": Self.webScreenID, "side": ["folders": []]])
        try await setPref("mobile-screens", nil)
    }

    /// A plan of `changes` proposed by the scripted model (its
    /// `plan_propose`) — the change set's id at xbind once it is proposed.
    func wsScreenPlan(_ run: Int, title: String, changes: [[String: Any]]) async throws -> String {
        let args = String(decoding: try JSONSerialization.data(withJSONObject: ["title": title, "changes": changes], options: [.sortedKeys, .withoutEscapingSlashes]),
                          as: UTF8.self)
        try await wsSay(run, "Lay out my screens.", script: "plan_propose \(args)")
        let deadline = Date().addingTimeInterval(30)
        while Date() < deadline {
            let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
            if let ref = (cards["requests"] as? [[String: Any]] ?? []).first(where: { ($0["kind"] as? String) == "changeset" && ($0["state"] as? String) == "proposed" })?["ref"] as? String,
               !ref.isEmpty { return ref }
            try await Task.sleep(for: .milliseconds(400))
        }
        let said = (try await wsCall("GET", "/runs/\(run)/view")["messages"] as? [[String: Any]] ?? []).last?["content"] as? String ?? ""
        throw Failure(description: "the plan wasn't proposed; the agent said: \(said.prefix(400))")
    }

    /// A change set as xbind answers it to the person.
    func wsChangeSet(_ id: String) async throws -> [String: Any] {
        let any = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/delegate/changesets/\(id)")) as? [String: Any] ?? [:]
        return any["changeset"] as? [String: Any] ?? any
    }
}
