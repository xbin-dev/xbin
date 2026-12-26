import XCTest

/// `tabs style="bar"` as the whole of a big tile (D424), on apps/ux-steps
/// (scripts/testdata/e2e-tiles/ux-steps): four tabs, each a `nav` whose
/// pushes cover the tabs.
/// - test01: a tab's list keeps its place when one comes back to it, badges
///   stand on their tabs, a push covers the bar and Back uncovers it.
/// - test02: a deep link picks its tab and pushes three screens; Back goes
///   one at a time; a restart comes back to the tab and all of its screens.
/// - test03: the tab changes while a screen is pushed, and back.
/// - test04: a `split` in a tab.
/// - test05: a tab's search is its list's first row (an iPad's a button of the
///   bar); a phone's tabs give way to it.
final class XbinUxTabsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func open(_ hash: String) throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-steps\(hash)")!)
        return e
    }

    /// The tab named `name`: in the bar at the foot, or an iPad's at the top.
    @MainActor private func tab(_ e: E2E, _ name: String) -> XCUIElement {
        let bar = e.app.tabBars.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", name)).firstMatch
        return bar.exists ? bar : e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", name)).firstMatch
    }

    /// What opens the search of the tab in front.
    @MainActor private func search(_ e: E2E) -> XCUIElement {
        let pad = e.app.windows.firstMatch.frame.width > 700
        return pad ? e.app.navigationBars.buttons["Search"].firstMatch : e.app.buttons["tab-search"]
    }

    @MainActor private func title(_ e: E2E, _ t: String) -> XCUIElement { e.app.navigationBars.staticTexts[t].firstMatch }

    @MainActor private func back(_ e: E2E) {
        let b = e.app.navigationBars.buttons["BackButton"].firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 10), "a way back")
        b.tap()
    }

    /// The tabs can be reached: on the screen, nothing over them.
    @MainActor private func tabsShown(_ e: E2E) -> Bool { e.hittableInWindow(tab(e, "Agents")) }

    @MainActor
    func test01TheTabs() throws {
        let e = try open("#t=chats")
        let first = e.containing("Conversation 1,")
        XCTAssertTrue(first.waitForExistence(timeout: 60), "the conversations")
        XCTAssertTrue(e.hittableInWindow(search(e)), "its search under the title, an iPad's in the bar")
        e.shot("tabs-01-chats")
        print("ux-tabs: \(tab(e, "Chats").label) \(tab(e, "Chats").frame) value \(String(describing: tab(e, "Chats").value))")

        for _ in 0..<3 { e.app.swipeUp() }
        let rows = e.app.descendants(matching: .any).matching(NSPredicate(format: "label MATCHES 'Conversation [0-9]+, .*'"))
        e.settled(rows.firstMatch)
        // (one in the middle of the screen: a tap on one at its edge scrolls it into sight first)
        let middle = e.app.windows.firstMatch.frame.midY
        guard let deep = (0..<rows.count).map({ rows.element(boundBy: $0) }).first(where: { $0.frame.minY > middle }) else { return XCTFail("no row in the middle") }
        let label = deep.label, y = deep.frame.minY
        tab(e, "Projects").tap()
        XCTAssertTrue(e.containing("Project 2").waitForExistence(timeout: 10), "the projects")
        XCTAssertTrue(e.until(5) { e.containing("Project 1,").frame.minY > 160 }, "its large title over it")
        e.shot("tabs-02-projects")
        tab(e, "Chats").tap()
        let again = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", label)).firstMatch
        XCTAssertTrue(again.waitForExistence(timeout: 10), "\(label) is there again")
        e.settled(again)
        print("ux-tabs: \(label) stood at \(y), stands at \(again.frame.minY)")
        XCTAssertLessThan(abs(again.frame.minY - y), 2, "the list kept its place")

        again.tap()
        XCTAssertTrue(e.app.textViews["Message"].waitForExistence(timeout: 20), "the conversation")
        XCTAssertFalse(tabsShown(e), "what is pushed covers the tabs")
        e.shot("tabs-03-pushed")
        back(e)
        XCTAssertTrue(e.until(10) { self.tabsShown(e) && again.exists }, "back among the tabs")
        e.settled(again)
        XCTAssertLessThan(abs(again.frame.minY - y), 2, "…where it was")
    }

    @MainActor
    func test02ALinkAndARestart() throws {
        let e = try open("#t=projects/p1/p1.t2/p1.t2.r3")
        XCTAssertTrue(title(e, "Screen p1.t2.r3").waitForExistence(timeout: 60), "the link's last screen")
        XCTAssertFalse(tabsShown(e))
        e.shot("tabs-04-deep")
        back(e)
        XCTAssertTrue(title(e, "Screen p1.t2").waitForExistence(timeout: 10), "one back")
        e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH 'Deeper'")).firstMatch.tap()
        XCTAssertTrue(title(e, "Screen p1.t2.3").waitForExistence(timeout: 10), "deeper again")

        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-steps")!)
        XCTAssertTrue(title(e, "Screen p1.t2.3").waitForExistence(timeout: 60), "after a restart, the same screen")
        e.shot("tabs-05-restored")
        back(e)
        XCTAssertTrue(title(e, "Screen p1.t2").waitForExistence(timeout: 10), "…with those under it")
        back(e)
        XCTAssertTrue(title(e, "Screen p1").waitForExistence(timeout: 10))
        back(e)
        XCTAssertTrue(e.until(10) { self.tabsShown(e) && e.containing("Project 2").exists }, "the projects, the tabs")
        XCTAssertTrue(tab(e, "Projects").isSelected, "their tab")
    }

    @MainActor
    func test03TheTabChangesUnderAScreen() throws {
        let e = try open("#t=automations/a1")
        XCTAssertTrue(title(e, "Screen a1").waitForExistence(timeout: 60))
        e.containing("Another tab at once").tap()
        XCTAssertTrue(title(e, "Screen p1.t2.r3").waitForExistence(timeout: 10), "another tab and its three screens, at once")
        e.settled(title(e, "Screen p1.t2.r3"))
        e.shot("tabs-06-switched")
        back(e)
        XCTAssertTrue(title(e, "Screen p1.t2").waitForExistence(timeout: 10), "its own screen under it")
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-steps#t=automations")!)
        XCTAssertTrue(e.until(20) { self.tabsShown(e) && self.tab(e, "Automations").isSelected }, "a link to a tab alone: its root")
        e.shot("tabs-07-root")
        tab(e, "Projects").tap()
        XCTAssertTrue(title(e, "Screen p1.t2").waitForExistence(timeout: 10), "a tab with a stack opens where it was left")
        e.shot("tabs-08-left-at")
    }

    @MainActor
    func test04ASplitInATab() throws {
        let e = try open("#split&t=chats")
        let first = e.containing("Conversation 1,")
        XCTAssertTrue(first.waitForExistence(timeout: 60), "the conversations")
        e.shot("tabs-09-split")
        first.tap()
        XCTAssertTrue(e.app.textViews["Message"].waitForExistence(timeout: 20), "the conversation")
        e.shot("tabs-10-split-open")
        print("ux-tabs: split, tabs shown \(tabsShown(e)); bars \(e.app.navigationBars.count)")
    }

    @MainActor
    func test05TheSearchOfATab() throws {
        let e = try open("#t=chats")
        XCTAssertTrue(e.containing("Conversation 1,").waitForExistence(timeout: 60), "the conversations")
        let row = search(e)
        XCTAssertTrue(row.waitForExistence(timeout: 10), "the search")
        e.settled(row)
        row.tap()
        let field = e.app.searchFields["Search conversations"]
        let there = field.waitForExistence(timeout: 10)
        e.shot("tabs-11-search")
        XCTAssertTrue(there, "the system's field")
        field.typeText("37")
        XCTAssertTrue(e.until(10) { e.containing("Conversation 37,").exists && !e.containing("Conversation 1,").exists }, "the rows it finds")
        e.shot("tabs-11-searching")
        if e.app.windows.firstMatch.frame.width < 700 { XCTAssertFalse(tabsShown(e), "the tabs are out of its way") }
        // (an iPad's field stays in the bar: its words go)
        let out = e.app.buttons.matching(NSPredicate(format: "label ==[c] 'close' OR label ==[c] 'cancel' OR label ==[c] 'clear text'"))
            .matching(NSPredicate(format: "label ==[c] %@ OR label ==[c] 'cancel'", e.app.windows.firstMatch.frame.width > 700 ? "clear text" : "close")).firstMatch
        XCTAssertTrue(out.waitForExistence(timeout: 5), "its way out")
        out.tap()
        XCTAssertTrue(e.until(10) { self.tabsShown(e) && e.containing("Conversation 1,").exists }, "all of them, and the tabs")
        e.shot("tabs-12-searched")
    }
}
