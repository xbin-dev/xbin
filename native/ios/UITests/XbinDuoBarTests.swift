#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The panels' bars on every screen the app has (D200, D275): the controls
/// that belong in the bar are there, each once, tappable, inside the window
/// — and on an iPhone Duo (`XBIN_DUO=1`) in the system's vertical bar at the
/// screen's side, the workspace agent's button among them even when the
/// keyboard leaves the bar three places or two and the rest folds into its
/// ⋯ (the owner: "always visible on the duo status sidebar"). A screen a
/// native tile pushes keeps the switcher and the agent's button. A Duo
/// whose bar items sit in a top bar is a
/// build without the Duo code: the test fails. Elsewhere the same items
/// are checked in the top bar.
///
/// Screenshots and a listing of the bars' items, per screen:
/// `duo-<NN>-<screen>.png` / `.txt` (the listing as the accessibility tree
/// has it). Not covered: an open or book-posed Duo (no test can set the
/// pose, native/AGENTS.md → "The iPhone Duo").
final class XbinDuoBarTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = true
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// Signed in, the agent's demo state with five things that wait (its
    /// button shows a count on every bar), on Home.
    @MainActor
    private func start(_ seed: Bool = false) async throws -> E2E {
        let e = try E2E(self)
        if seed { try await e.server.seedScreens() }
        e.wsDemo("grants")
        e.launch()
        e.ensureWorkspace()
        e.dismissSystemAlerts()
        e.goHome()
        e.expect(e.wsButton, 60, "the agent's button")
        print("xbin-e2e: device \(ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] ?? "?"), Duo: \(e.onDuo)")
        return e
    }

    /// Home, a screen, a web tile, a native tile.
    @MainActor
    func test01Panels() async throws {
        let e = try await start(true)
        e.barCheck("duo-01-home", ["Workspaces", "panel-agent"])
        if e.onDuo {
            // Home's search folds into a button at the bar's foot
            XCTAssertNotNil(e.barItem("Search"), "Home: the search button at the vertical bar's foot")
        }

        e.openScreen()
        e.expect(e.card("apps/welcome"), 20, "the screen's cards")
        e.barCheck("duo-02-screen", ["Workspaces", "panel-home", "Edit", "panel-agent"])
        e.barItem("Edit")?.tap()
        e.expect(e.app.buttons["Done"], 10, "the screen's edit mode")
        e.barCheck("duo-03-screen-edit", ["Workspaces", "panel-home", "Done", "panel-agent"])
        e.barItem("Done")?.tap()
        XCTAssertTrue(e.until(10) { e.barItem("Edit") != nil }, "Done leaves edit mode")

        e.card("apps/welcome").tap()
        e.expect(e.app.webViews.firstMatch.staticTexts["Welcome to your workspace"], 30, "apps/welcome's page")
        e.barCheck("duo-04-web-tile", ["Workspaces", "panel-back", "More", "panel-agent"])
        // the tile's ⋯ works from the bar
        e.barItem("More")?.tap()
        e.expect(e.app.buttons["Sessions & tools"], 10, "the web tile's ⋯ menu")
        e.duoDump("duo-05-web-tile-menu")
        e.app.buttons["Reload"].tap()
        // and Back from the bar goes to the screen
        e.barItem("panel-back")?.tap()
        XCTAssertTrue(e.until(10) { e.barItem("Edit") != nil }, "the bar's Back returns to the screen")

        e.goHome()
        e.openTile("apps/counter")
        e.expect(e.app.buttons["+1"], 60, "the counter")
        e.barCheck("duo-06-native-tile", ["Workspaces", "panel-back", "More", "panel-agent"])
        e.barItem("More")?.tap()
        e.expect(e.app.buttons["Open as web page"], 10, "the native tile's ⋯ menu")
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.9)).tap() // (closes the menu)
        XCTAssertTrue(e.until(5) { !e.app.buttons["Open as web page"].exists }, "the menu closes")

        // a deep link into a collapsing split: its detail pushed over the
        // list keeps the switcher and the agent's button beside the system's
        // Back (it had that Back alone)
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/desk#t=t-2")!)
        e.expect(e.app.staticTexts["t-2"], 60, "the deep-linked ticket")
        if e.isPad {
            // a tablet keeps both columns: nothing is pushed, the panel's bar stays
            e.barCheck("duo-07-split-columns", ["Workspaces", "panel-back", "panel-agent"])
        } else {
            // (the switcher where the bar has room: a Duo's vertical bar — a phone's top bar keeps the title)
            e.barCheck("duo-07-split-detail", e.onDuo ? ["Workspaces", "BackButton", "panel-agent"] : ["BackButton", "panel-agent"])
            e.barItem("BackButton")?.tap()
        }
        e.expect(e.containing("SSO login loops"), 20, "Back shows the list")
        e.barCheck("duo-08-split-list", ["Workspaces", "panel-back", "More", "panel-agent"])
    }

    /// A terminal tab, with the software keyboard up (the vertical bar
    /// shrinks to three places) and without it.
    @MainActor
    func test02Terminal() async throws {
        let e = try await start()
        for s in try await e.server.sessions(cwd: "apps/welcome") { await e.server.end(s.id) }
        e.newSession("apps/welcome", "Terminal")
        await e.eventually("a shell session on apps/welcome", timeout: 30) {
            try await e.server.sessions(cwd: "apps/welcome").contains { $0.kind != "agent" }
        }
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.5)).tap()
        _ = e.app.keyboards.firstMatch.waitForExistence(timeout: 20)
        // three places: the way back and the agent's button stay, the rest
        // goes into the system's ⋯
        e.barCheck("duo-10-terminal-keyboard", ["panel-back", "panel-agent"])
        XCTAssertNotNil(e.barItem("More") ?? e.barItem("BottomOverflowBarButtonItem"), "the terminal's ⋯ (or the bar's overflow holding it)")
        // the keyboard down: everything in view again. The app's own way — the terminal dragged down into it (D125) —
        // never the system keyboard's Hide key: on an iPad that key leaves the software keyboard minimized for the
        // whole simulator, and every later test's keyboard stayed down with it (E2ETests.test04's key row found "no
        // keyboard on screen" in a full run, its key row docked as with a hardware keyboard, 2026-12-01).
        for _ in 0..<3 where e.softKeyboard() != nil {
            e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3))
                .press(forDuration: 0.05, thenDragTo: e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)),
                       withVelocity: XCUIGestureVelocity(600), thenHoldForDuration: 0.1)
            _ = e.until(5) { e.softKeyboard() == nil }
        }
        e.barCheck("duo-11-terminal", ["Workspaces", "panel-back", "More", "panel-agent"])
        e.barItem("More")?.tap()
        e.expect(e.app.buttons["Find"], 10, "the terminal's ⋯ menu")
        e.duoDump("duo-12-terminal-menu")
        e.app.buttons["Find"].tap()
        e.duoDump("duo-13-terminal-find")
        for s in try await e.server.sessions(cwd: "apps/welcome") { await e.server.end(s.id) }
    }

    /// An agent session (the fake ACP agent).
    @MainActor
    func test03AgentSession() async throws {
        let e = try await start()
        for s in try await e.server.sessions(cwd: "apps/counter") { await e.server.end(s.id) }
        e.newSession("apps/counter", "Agent")
        let fake = e.app.buttons["Fake agent (tests)"]
        if fake.waitForExistence(timeout: 10) { fake.tap() }
        e.expect(e.element("Message the agent"), 30, "the agent's composer")
        e.barCheck("duo-20-agent-session", ["Workspaces", "panel-back", "panel-agent"])
        e.element("Message the agent").tap()
        _ = e.app.keyboards.firstMatch.waitForExistence(timeout: 10)
        // two places: the agent's button stays, and the way back or the ⋯
        e.barCheck("duo-21-agent-session-keyboard", ["panel-agent"])
        XCTAssertTrue(e.barItem("panel-back") != nil || e.barItem("BottomOverflowBarButtonItem") != nil,
                      "the way back, or the ⋯ that holds it")
        for s in try await e.server.sessions(cwd: "apps/counter") { await e.server.end(s.id) }
    }

    /// What comes up over the panels: the switcher, Settings, the workspace
    /// agent, Needs you and an approval.
    @MainActor
    func test04OverThePanels() async throws {
        let e = try await start()
        e.openSwitcher(showing: e.app.buttons["Add a workspace"])
        e.duoDump("duo-30-switcher")
        e.sheetCheck("the switcher", [e.app.buttons["Add a workspace"]])
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.97)).tap()
        _ = e.until(5) { !e.app.buttons["Add a workspace"].isHittable }
        e.goHome()

        let settings = e.app.buttons["Settings"]
        e.expect(settings, 10, "Home's Settings")
        e.wsScrollTo(settings)
        settings.tap()
        let done = e.app.buttons["Done"]
        e.expect(done, 10, "Settings' Done")
        e.duoDump("duo-31-settings")
        e.sheetCheck("Settings", [done])
        done.tap()
        XCTAssertTrue(e.until(10) { !done.exists }, "Done closes Settings")

        e.wsOpen()
        e.duoDump("duo-32-agent")
        e.sheetCheck("the workspace agent", [e.wsClose, e.app.buttons.matching(identifier: "agent-chrome-menu").firstMatch])
        e.wsClose.tap()
        XCTAssertTrue(e.until(10) { !e.wsClose.exists }, "Close closes the agent")
        e.barCheck("duo-33-home-after-agent", ["Workspaces", "panel-agent"])

        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 30, "Home's Needs you")
        needs.tap()
        e.expect(e.app.buttons.matching(identifier: "inbox-request:rq_call").firstMatch, 20, "Needs you's rows")
        e.duoDump("duo-34-needs-you")
        let inboxDone = e.app.buttons["Done"]
        e.sheetCheck("Needs you", [inboxDone])
        inboxDone.tap()
        XCTAssertTrue(e.until(10) { !inboxDone.exists }, "Done closes Needs you")
        e.wsInbox("inbox-request:rq_call")
        let allow = e.app.buttons.matching(identifier: "approval-allow").firstMatch
        e.expect(allow, 30, "the approval")
        e.duoDump("duo-35-approval")
        e.sheetCheck("the approval", [allow, e.app.buttons.matching(identifier: "approval-deny").firstMatch,
                                       e.app.buttons.matching(identifier: "approval-later").firstMatch])
        e.app.buttons.matching(identifier: "approval-later").firstMatch.tap()
        XCTAssertTrue(e.until(10) { !allow.exists }, "Not now closes the approval")
        e.barCheck("duo-36-home", ["Workspaces", "panel-agent"])

        // xbind's own page in the app (Settings → Your partitions)
        e.goHome()
        settings.tap()
        let entry = e.app.buttons["Your partitions"]
        if entry.waitForExistence(timeout: 20) {
            entry.tap()
            let web = e.app.webViews.firstMatch
            let proceed = web.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Continue as")).firstMatch
            if proceed.waitForExistence(timeout: 20) { proceed.tap() }
            _ = web.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Partitioned tiles you use")).firstMatch
                .waitForExistence(timeout: 30)
            e.barCheck("duo-37-xbind-page", ["Workspaces", "panel-back", "panel-agent"])
        } else {
            e.duoDump("duo-37-no-partitions-entry")
        }
    }

    /// What a tile pushes over its panel, on every device (D275): the
    /// system's Back, which pops it, and the agent's button beside it — and
    /// the switcher where the bar has room for it (a Duo's vertical bar, an
    /// iPad); in a phone's top bar it took the title's place — each once (an
    /// iPad's agent column open too), the title in view and clear of them.
    /// A collapsed split's detail (apps/desk; an iPad keeps both columns and
    /// pushes nothing), a hosted nav's screens (apps/agent: a conversation
    /// over its list, its subagent over it — where the e2e xbind has the
    /// agent template), a rev-1 nav's screen (apps/stack) and a window a web
    /// tile opens (apps/phone's xbin.window); in the demo state, whose counts
    /// widen the switcher and the agent's button; then the same at the
    /// largest accessibility text size. `duo-5N-…` / `duo-6N-…` (large).
    @MainActor
    func test05PushedScreens() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let agent = try await server.components().contains("apps/agent")
        var conversation = 0
        if agent {
            try await server.resetAgent()
            // a workspace past its first conversations, as the complete suite leaves it: ids of two digits, so the
            // subagent's card carries a chip like "#28" — at the largest text its header once pushed Open past the
            // card's edge (2026-12-21). Throwaway conversations take the ids below 10, whatever ran before
            var pad = 0
            while pad < 10 {
                pad = try await server.ask("quick", title: "E2E pad")
                _ = try? await server.send("DELETE", "/api/apps/agent/runs/\(pad)")
            }
            conversation = try await server.ask("delegate", title: "E2E delegate")
            try await server.waitForAnswer(conversation, "The helper counted.")
        }
        for (pass, big) in [false, true].enumerated() {
            let e = try E2E(self)
            if big {
                e.app.launchArguments += ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"]
            }
            e.wsDemo("grants")
            e.launch()
            e.ensureWorkspace()
            e.dismissSystemAlerts()
            e.goHome()
            e.expect(e.wsButton, 60, "the agent's button")
            let n = 50 + 10 * pass
            let pad = e.isPad
            // a phone's top bar: Back and the agent's button; with room, the switcher too
            let pushed = pad || e.onDuo ? ["Workspaces", "BackButton", "panel-agent"] : ["BackButton", "panel-agent"]
            let all = ["Workspaces", "BackButton", "panel-agent", "panel-back"]
            // (a link: the tile in front, as Home's search would open it)
            let open = { (path: String) in e.app.open(URL(string: "xbin://\(e.server.authority)/c/\(path)")!) }

            // a split: its detail pushed over the list on a phone
            open("apps/desk")
            let ticket = e.containing("Invoice shows the wrong VAT")
            e.expect(ticket, 60, "the desk's list")
            ticket.tap()
            e.expect(e.app.staticTexts["t-2"], 20, "the ticket")
            if pad {
                e.barCheck("duo-\(n)-split-columns", ["Workspaces", "panel-back", "panel-agent"])
                e.barOnce("duo-\(n)-split-columns", all)
            } else {
                e.barCheck("duo-\(n)-split-detail", pushed)
                e.barOnce("duo-\(n)-split-detail", all)
                e.titleClear("duo-\(n)-split-detail", "Invoice shows the wrong VAT", of: pushed)
                e.barItem("BackButton")?.tap()
                XCTAssertTrue(e.until(10) { ticket.isHittable }, "Back pops the ticket")
            }

            // a hosted nav: a conversation (its own ✎ and ⋯ in the bar), and
            // its subagent pushed over it
            if agent {
                // (a link to it: at the largest text size its row is below the list's fold)
                open("apps/agent#c=\(conversation)")
                let counted = e.containing("The helper counted.")
                e.expect(counted, 30, "the conversation")
                if !pad {
                    e.barCheck("duo-\(n + 1)-conversation", pushed)
                    e.barOnce("duo-\(n + 1)-conversation", all)
                    e.titleClear("duo-\(n + 1)-conversation", "E2E delegate", of: pushed)
                }
                // the subagent's line, opened: its own way in, never another "Open" a panel under it holds
                let card = e.agentKid("counter")
                // wholly in the window and clear of the bar: a hittable sliver is not enough — before a6bff20ee the
                // largest text left Open 1.3 pt in a phone's window (its tap still landed) or under a Duo's bar
                let at = card.frame, window = e.app.windows.firstMatch.frame
                XCTAssertTrue(card.isHittable && window.insetBy(dx: -0.5, dy: -0.5).contains(at), "the card's Open wholly inside the window: \(at) in \(window)")
                for key in all { if let b = e.barItem(key) { XCTAssertTrue(at.intersection(b.frame).isNull, "the card's Open \(at) clear of the bar's \(key) \(b.frame)") } }
                card.tap()
                XCTAssertTrue(e.until(30) { !(counted.exists && counted.isHittable) }, "the subagent, over its parent")
                e.expect(e.containing("one, two, three"), 30, "the subagent")
                // (an iPad: the split's detail column shows it, with a Back of its own)
                e.barCheck("duo-\(n + 2)-subagent", pad ? ["Workspaces", "BackButton", "panel-back", "panel-agent"] : pushed)
                e.barOnce("duo-\(n + 2)-subagent", all)
                if !pad { e.titleClear("duo-\(n + 2)-subagent", "counter", of: pushed) }
                e.barItem("BackButton")?.tap()
                XCTAssertTrue(e.until(10) { counted.exists && counted.isHittable }, "Back returns to the conversation")
            }

            // a rev-1 nav: its next screen
            open("apps/stack")
            let book = e.containing("Restore a backup to staging")
            e.expect(book, 60, "the stack's list")
            book.tap()
            e.expect(e.app.staticTexts["rb-2"], 20, "the runbook")
            e.barCheck("duo-\(n + 3)-nav-pushed", pushed)
            e.barOnce("duo-\(n + 3)-nav-pushed", all)
            e.titleClear("duo-\(n + 3)-nav-pushed", "Restore a backup to staging", of: pushed)
            e.barItem("BackButton")?.tap()
            XCTAssertTrue(e.until(10) { book.isHittable }, "Back pops the runbook")

            // a window a web tile opens
            open("apps/phone")
            let opener = e.app.webViews.firstMatch.buttons["Open a window"]
            e.expect(opener, 30, "apps/phone's Open a window")
            opener.tap()
            let wide = e.app.webViews.staticTexts["wide-left-edge"]
            e.expect(wide, 30, "the window (apps/wide)")
            e.barCheck("duo-\(n + 4)-window", pushed)
            e.barOnce("duo-\(n + 4)-window", all + ["More"])
            e.titleClear("duo-\(n + 4)-window", "E2E window", of: pushed)
            if pad {
                // the agent's column beside it: its button stays one
                e.barItem("panel-agent")?.tap()
                e.expect(e.wsClose, 30, "the agent's column")
                e.duoDump("duo-\(n + 5)-window-agent-column")
                e.barOnce("duo-\(n + 5)-window-agent-column", all)
                e.wsClose.tap()
                XCTAssertTrue(e.until(10) { !e.wsClose.exists }, "Close closes the agent's column")
            }
            e.barItem("BackButton")?.tap()
            XCTAssertTrue(e.until(10) { opener.exists && opener.isHittable }, "Back closes the window")
            e.app.terminate()
        }
    }
}

extension E2E {
    /// The simulator is an iPhone Duo (iPhone19,4).
    var onDuo: Bool { ProcessInfo.processInfo.environment["SIMULATOR_MODEL_IDENTIFIER"] == "iPhone19,4" }

    /// The bar item `key` (an identifier or a label) of the panel in front:
    /// the hittable match inside the window (a panel kept aside has its own).
    func barItem(_ key: String) -> XCUIElement? {
        let window = app.windows.firstMatch.frame.insetBy(dx: -0.5, dy: -0.5)
        let q = app.buttons.matching(NSPredicate(format: "identifier == %@ OR label == %@", key, key))
        for el in q.allElementsBoundByIndex where el.exists && window.contains(el.frame) && el.frame.width > 0 {
            if el.isHittable { return el }
        }
        return nil
    }

    /// The vertical bar's strip at the window's trailing side (a closed
    /// Duo: its items are 50 pt wide, 23 pt from the edge).
    func inVerticalBar(_ f: CGRect) -> Bool {
        let w = app.windows.firstMatch.frame
        return f.minX >= w.maxX - 90 && f.maxX <= w.maxX + 0.5
    }

    /// The bar here holds `items` (identifiers or labels), each once,
    /// tappable, whole, apart from each other — on a Duo in the vertical
    /// bar; nothing in that bar is doubled. A screenshot and the listing go
    /// with it (`duoDump`).
    func barCheck(_ name: String, _ items: [String], file: StaticString = #filePath, line: UInt = #line) {
        duoDump(name)
        let window = app.windows.firstMatch.frame
        var frames: [(String, CGRect)] = []
        for key in items {
            guard let el = barItem(key) else {
                XCTFail("\(name): \(key) is in the bar and can be tapped", file: file, line: line)
                continue
            }
            let f = el.frame
            frames.append((key, f))
            XCTAssertTrue(window.insetBy(dx: -0.5, dy: -0.5).contains(f), "\(name): \(key) \(f) inside the window \(window)", file: file, line: line)
            XCTAssertGreaterThanOrEqual(f.height, 28, "\(name): \(key) \(f) is a whole bar item", file: file, line: line)
            XCTAssertGreaterThanOrEqual(f.width, 20, "\(name): \(key) \(f) is a whole bar item", file: file, line: line)
            if onDuo {
                XCTAssertTrue(inVerticalBar(f), "\(name): \(key) \(f) in the Duo's vertical bar (a top bar: the build has no Duo code)", file: file, line: line)
            } else {
                XCTAssertLessThan(f.minY, 140, "\(name): \(key) \(f) in the top bar", file: file, line: line)
            }
        }
        for i in frames.indices {
            for j in frames.indices where j > i {
                let both = frames[i].1.intersection(frames[j].1)
                XCTAssertTrue(both.isNull || both.width * both.height < 1, "\(name): \(frames[i].0) and \(frames[j].0) overlap", file: file, line: line)
            }
        }
        // the agent's button is never folded into the bar's overflow
        if items.contains("panel-agent"), barItem("BottomOverflowBarButtonItem") != nil {
            XCTAssertNotNil(barItem("panel-agent"), "\(name): the agent's button beside the overflow, not in it", file: file, line: line)
        }
        if onDuo {
            // nothing twice in the vertical bar
            var seen: [String: Int] = [:]
            for el in app.buttons.allElementsBoundByIndex where el.exists && !el.label.isEmpty && inVerticalBar(el.frame) && window.contains(el.frame) {
                guard el.isHittable else { continue }
                seen[el.label, default: 0] += 1
            }
            for (label, n) in seen where n > 1 {
                XCTFail("\(name): \(label) is in the vertical bar \(n) times", file: file, line: line)
            }
        }
    }

    /// None of `items` (identifiers or labels) can be tapped twice in the
    /// window: what the screen in front shows, the switcher and the agent's
    /// button never doubled — by a pushed screen's bar over the panel's, by
    /// an iPad's agent column. (Presence is barCheck's.)
    func barOnce(_ name: String, _ items: [String], file: StaticString = #filePath, line: UInt = #line) {
        let window = app.windows.firstMatch.frame.insetBy(dx: -0.5, dy: -0.5)
        for key in items {
            let q = app.buttons.matching(NSPredicate(format: "identifier == %@ OR label == %@", key, key))
            let frames = q.allElementsBoundByIndex.filter { $0.exists && $0.frame.width > 0 && window.contains($0.frame) && $0.isHittable }.map(\.frame)
            XCTAssertLessThanOrEqual(frames.count, 1, "\(name): \(key) can be tapped \(frames.count) times: \(frames)", file: file, line: line)
        }
    }

    /// The bar's title `title` is in view and none of `items` covers it.
    func titleClear(_ name: String, _ title: String, of items: [String], file: StaticString = #filePath, line: UInt = #line) {
        let window = app.windows.firstMatch.frame.insetBy(dx: -0.5, dy: -0.5)
        let q = app.navigationBars.staticTexts.matching(NSPredicate(format: "label == %@", title))
        guard let t = q.allElementsBoundByIndex.first(where: { $0.exists && $0.frame.width > 0 && window.contains($0.frame) }) else {
            XCTFail("\(name): the title \"\(title)\" in the bar", file: file, line: line)
            return
        }
        for key in items {
            guard let b = barItem(key) else { continue }
            let both = t.frame.intersection(b.frame)
            XCTAssertTrue(both.isNull || both.width < 2, "\(name): \(key) \(b.frame) over the title \(t.frame)", file: file, line: line)
        }
    }

    /// Something over the panels (a sheet, the switcher): its controls can
    /// be tapped, inside the window and — on a Duo — off the vertical bar's
    /// status at the top (the time and the signal).
    func sheetCheck(_ what: String, _ controls: [XCUIElement], file: StaticString = #filePath, line: UInt = #line) {
        let window = app.windows.firstMatch.frame
        for c in controls {
            XCTAssertTrue(until(10) { c.exists && c.isHittable }, "\(what): \(c) can be tapped", file: file, line: line)
            guard c.exists else { continue }
            XCTAssertTrue(window.insetBy(dx: -0.5, dy: -0.5).contains(c.frame), "\(what): \(c.frame) inside the window \(window)", file: file, line: line)
        }
    }

    /// A screenshot `<name>.png` and `<name>.txt` beside it: the window, the
    /// bars and every button with its frame (one accessibility snapshot).
    func duoDump(_ name: String) {
        _ = app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 1) // settle
        shot(name)
        var lines = ["window \(app.windows.firstMatch.frame)"]
        if let root = try? app.snapshot() {
            var stack: [any XCUIElementSnapshot] = [root]
            while let s = stack.popLast() {
                let kind: String
                switch s.elementType {
                case .navigationBar: kind = "navbar"
                case .toolbar: kind = "toolbar"
                case .tabBar: kind = "tabbar"
                case .searchField: kind = "search"
                case .button: kind = "button"
                case .menuButton: kind = "menubutton"
                case .sheet: kind = "sheet"
                default: kind = ""
                }
                if !kind.isEmpty, s.frame.width > 0 {
                    lines.append("\(kind) '\(s.label)' id='\(s.identifier)' \(s.frame) enabled=\(s.isEnabled)")
                }
                stack.append(contentsOf: s.children.reversed())
            }
        }
        if let dir = ProcessInfo.processInfo.environment["E2E_DIR"], !dir.isEmpty {
            try? lines.joined(separator: "\n").write(to: URL(fileURLWithPath: dir).appendingPathComponent(name + ".txt"),
                                                     atomically: true, encoding: .utf8)
        }
        print("xbin-e2e: \(name)\n" + lines.joined(separator: "\n"))
    }
}
