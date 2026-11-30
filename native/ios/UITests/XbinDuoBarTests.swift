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
        e.expect(e.app.webViews.firstMatch.staticTexts["the mental model"], 30, "apps/welcome's page")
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
        e.barCheck("duo-07-split-detail", ["Workspaces", "BackButton", "panel-agent"])
        e.barItem("BackButton")?.tap()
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
        // the keyboard down: everything in view again
        let hide = e.app.buttons.matching(NSPredicate(format: "label == %@ OR label == %@", "Hide keyboard", "Dismiss keyboard")).firstMatch
        if hide.exists, hide.isHittable { hide.tap() } else { e.app.swipeDown() }
        _ = e.until(10) { !e.app.keyboards.firstMatch.exists }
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
