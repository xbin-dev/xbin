import XCTest

/// The agent template's native view after D413 and D414: its bar and one ⋯
/// with icons, what the next message goes to in the message box's own row,
/// the settings in a sheet over the conversation, a conversation's files as
/// the tree of their directories, and a tip with the docs behind it. Against
/// the e2e xbind with apps/agent and the scripted model.
///
/// - test01: the bar and the ⋯ of a conversation; the model by the message
///   box; Files as a tree that folds, Select, one list and back.
/// - test02: Settings over a conversation: a page, a value typed and saved
///   by leaving, the conversation still behind it; swiped away with a value
///   typed, that is saved too.
/// - test03: the same screens, light, dark and at the largest text:
///   `head-<light|dark|largest>-NN-<screen>.png`.
final class XbinAgentHeadTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// A conversation with files in directories and a page of memory.
    @MainActor
    private func seed(_ server: E2EServer, _ title: String) async throws -> Int {
        try await server.prepareAgent()
        let id = try await server.ask("hello", title: title)
        try await server.waitForAnswer(id, "Hello from the fake model.")
        for (path, text) in [("report.md", "# Quarter\nInvoices are late."), ("notes/todo.md", "- call the bank"), ("notes/2026/plan.md", "Plan"), ("data/orders.csv", "id,total\n1,20\n")] {
            _ = try await server.send("PUT", "/api/apps/agent/runs/\(id)/file", json: ["path": path, "content": text])
        }
        _ = try await server.send("PUT", "/api/apps/agent/runs/\(id)/memory", json: ["key": "bank", "value": "The bank opens at nine."])
        return id
    }

    @MainActor
    private func open(_ e: E2E, _ id: Int) {
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        e.expect(e.said("Hello from the fake model."), 60, "the conversation")
    }

    @MainActor
    func test01OneBarAndTheTreeOfFiles() async throws {
        let e = try E2E(self)
        let id = try await seed(e.server, "E2E head")
        open(e, id)
        // what the next message goes to, by the message box
        let row = e.element("composer-controls")
        e.expect(row, 20, "the message box's own row")
        XCTAssertTrue(e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Model")).firstMatch.exists, "the model there")
        // the one menu: the few things done most, everything else behind the title
        let menu = e.agentMenuOpen(with: "Details")
        XCTAssertNotNil(menu, "the conversation's ⋯")
        XCTAssertFalse(e.app.buttons["Delete"].exists, "what ends it is among the details")
        XCTAssertFalse(e.app.buttons["Reload"].exists, "the app's items for the tile are in the list's ⋯ alone, beside this one too")
        if !e.isPad { XCTAssertTrue(e.app.buttons["Files 4"].exists && e.app.buttons["Share"].exists, "a phone's bar holds the ⋯ alone") }
        e.shot("head-menu")
        e.closeMenu()
        e.agentDetails()
        e.settled(e.app.navigationBars["Details"])
        e.shot("head-details")
        // what it has is there at once; the rest a drag away (the list makes its rows as they come: what is behind the
        // sheet has a Files and a Share too, which no finger reaches)
        for (words, drags) in [("Files", 0), ("Memory", 0), ("Share", 3), ("Compact", 3)] {
            let entry = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", words))
            var there = e.firstHittable(entry, timeout: 5)
            for _ in 0..<drags where there == nil { e.app.swipeUp(); there = e.firstHittable(entry, timeout: 1) }
            XCTAssertNotNil(there, "\(words) among the details")
        }
        e.shot("head-details-all")
        e.agentDetailsClose()
        if e.isPad { e.app.buttons["Files 4"].tap() } else { XCTAssertNotNil(e.agentMenuOpen(with: "Files 4")); e.app.buttons["Files 4"].tap() }
        // the tree: directories first, folded or not; a tap turns one
        e.expect(e.app.navigationBars["Files"], 20, "Files")
        let notes = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "notes")).firstMatch
        e.expect(notes, 20, "a directory")
        let before = notes.value as? String ?? ""
        XCTAssertTrue(["expanded", "collapsed"].contains(before), "VoiceOver: \(before)")
        let inside = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "todo.md")).firstMatch
        XCTAssertEqual(inside.exists, before == "expanded")
        XCTAssertFalse(e.app.buttons.matching(NSPredicate(format: "label == %@", "Actions")).firstMatch.exists, "no ⋯ on a row")
        e.shot("head-files")
        notes.tap()
        XCTAssertTrue(e.until(10) { (notes.value as? String ?? "") != before }, "it turned: \(notes.value ?? "")")
        XCTAssertTrue(e.until(10) { inside.exists == (before == "collapsed") }, "…and what it holds with it")
        if !inside.exists { notes.tap(); XCTAssertTrue(e.until(10) { inside.exists }) }
        // one list, and the tree again
        XCTAssertNotNil(e.agentMenuOpen(with: "Show one list"))
        e.app.buttons["Show one list"].tap()
        e.expect(e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@ AND label CONTAINS %@", "todo.md", "notes")).firstMatch, 10, "one list, each file with where it is")
        XCTAssertNotNil(e.agentMenuOpen(with: "Show directories"))
        e.app.buttons["Show directories"].tap()
        e.expect(notes, 10, "the tree again")
        // select: a directory takes what it holds
        XCTAssertNotNil(e.agentMenuOpen(with: "Select"))
        e.app.buttons["Select"].tap()
        e.expect(e.app.buttons["Done"].firstMatch, 10, "picking")
        e.settled(notes)
        notes.tap()
        XCTAssertTrue(e.element("2 selected").waitForExistence(timeout: 10), "the directory is what it holds")
        XCTAssertTrue(e.until(10) { notes.isSelected && inside.isSelected }, "both picked, and read out so")
        e.shot("head-files-select")
    }

    @MainActor
    func test02SettingsAreOverTheConversation() async throws {
        let e = try E2E(self)
        let id = try await seed(e.server, "E2E settings")
        let config = try JSONSerialization.jsonObject(with: await e.server.send("GET", "/api/apps/agent/config")) as? [String: Any] ?? [:]
        let was = config["maxDepth"] as? Int ?? 0 // (0: unset)
        addTeardownBlock { _ = try? await e.server.send("PATCH", "/api/apps/agent/config", json: ["maxDepth": was]) }
        func depth() async throws -> Int? {
            (try JSONSerialization.jsonObject(with: await e.server.send("GET", "/api/apps/agent/config")) as? [String: Any])?["maxDepth"] as? Int
        }
        open(e, id)
        if !e.isPad { e.tapNavBack(listShows: e.agentRow("E2E settings"), "the list, whose ⋯ has Settings") }
        // the list's ⋯ holds the app's items for the tile too, and says each thing once
        XCTAssertNotNil(e.agentMenuOpen(with: "Settings"), "the list's ⋯")
        XCTAssertTrue(e.app.buttons["Reload"].exists, "the app's items at its end")
        XCTAssertTrue(e.app.buttons["Select chats"].exists, "what is done to several is there; Automations and Projects are places of their own (D424)")
        e.shot("head-list-menu")
        e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Settings")), timeout: 5)?.tap() // (Home has one, behind)
        let bar = e.app.navigationBars["Settings"]
        e.expect(bar, 20, "Settings, a sheet")
        e.shot("head-settings")
        for page in ["Models", "Instructions", "Limits", "Features", "Classes", "Coding agents", "Skills", "MCP"] {
            XCTAssertTrue(e.agentRow(page).waitForExistence(timeout: 10), "the page \(page)")
        }
        /// Limits, and Depth (one adjustable element to VoiceOver, its + at its end) up a step.
        func deeper(to value: Int) {
            e.agentRow("Limits").tap()
            e.expect(e.app.navigationBars["Limits"], 20, "Limits")
            let steps = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == 'Depth' AND value != nil"))
            guard let depth = e.firstHittable(steps, timeout: 20) else { return XCTFail("a limit with its value on its line") }
            XCTAssertEqual(depth.value as? String, "\(value - 1)", "the limit as it is")
            depth.coordinate(withNormalizedOffset: CGVector(dx: 0.96, dy: 0.5)).tap()
            XCTAssertTrue(e.until(5) { depth.value as? String == "\(value)" }, "a step up: \(depth.value ?? "")")
        }
        deeper(to: 4) // (3 is the default: what an unset one says)
        e.shot("head-settings-limits")
        // back saves what was set
        let back = try XCTUnwrap(e.navBack(), "back to the pages")
        back.tap()
        await e.eventually("saved by leaving the page", timeout: 20) { try await depth() == 4 }
        // …and so does pulling the sheet away
        deeper(to: 5)
        if e.isPad { e.app.swipeDown() } // (the sheet itself: a drag from the bar behind it would take the window)
        if e.app.navigationBars["Limits"].exists { e.wsDismissSheet(e.app.navigationBars["Limits"]) }
        XCTAssertTrue(e.until(10) { !bar.exists && !e.app.navigationBars["Limits"].exists }, "the sheet goes")
        await e.eventually("saved by closing it", timeout: 20) { try await depth() == 5 }
        XCTAssertTrue(e.agentRow("E2E settings").exists, "what was behind it is there")
    }

    @MainActor
    func test03Gallery() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let id = try await seed(server, "E2E gallery head")
        for (mode, args) in [("light", ["-XbinAppearance", "light"]), ("dark", ["-XbinAppearance", "dark"]),
                             ("largest", ["-XbinAppearance", "light", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"])] {
            let e = try E2E(self)
            var n = 0
            func shot(_ what: String) {
                n += 1
                _ = e.until(1) { false }
                e.shot(String(format: "head-%@-%02d-%@", mode, n, what))
            }
            e.app.launchArguments += args
            open(e, id)
            shot("chat")
            XCTAssertNotNil(e.agentMenuOpen(with: "Files 4")) // (Delete is past the end at the largest size)
            shot("menu")
            if e.isPad { e.closeMenu() }
            e.app.buttons["Files 4"].tap()
            e.expect(e.app.navigationBars["Files"], 20, "Files")
            shot("files")
            if let back = e.navBack() { back.tap() }
            if !e.isPad {
                e.expect(e.said("Hello from the fake model."), 20, "the conversation again")
                e.tapNavBack(listShows: e.agentRow("E2E gallery head"), "the list")
            }
            shot("list")
            let newChat = e.app.buttons.matching(NSPredicate(format: "label == %@", "New chat")).firstMatch
            e.expect(newChat, 10, "New chat")
            newChat.tap()
            e.expect(e.containing("What do you need?"), 20, "the new chat screen")
            shot("new-chat")
            if !e.isPad, let back = e.navBack() { back.tap() }
            e.agentMenu("Settings")
            e.expect(e.app.navigationBars["Settings"], 20, "Settings")
            shot("settings")
            for page in ["Models", "Limits", "Features", "MCP"] {
                let row = e.agentRow(page)
                for _ in 0..<4 where !(row.exists && row.isHittable) { e.app.swipeUp() }
                row.tap()
                e.expect(e.app.navigationBars[page], 15, page)
                shot("settings-\(page.lowercased())")
                if page == "Limits" {
                    let tip = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "About ")).firstMatch
                    if tip.waitForExistence(timeout: 5), tip.isHittable {
                        tip.tap()
                        shot("tip")
                        e.closeTip()
                    }
                }
                e.navBack()?.tap()
            }
            // (left open they come back with the app: a restarted view shows the screens it had)
            let close = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Close")), timeout: 10) // (beside the bar on a Duo)
            XCTAssertNotNil(close, "the settings' Close")
            close?.tap()
            XCTAssertTrue(e.until(10) { !e.app.navigationBars["Settings"].exists }, "closed")
            e.app.terminate()
        }
    }
}

extension E2E {
    /// The ⋯ whose menu holds `item`, left open: the conversation's, a
    /// screen's or the list's — the tile's own panel may have a More too.
    @discardableResult
    func agentMenuOpen(with item: String) -> XCUIElement? {
        // (a fresh simulator is asked about notifications once, whenever that comes: answered first, or the menu goes with it)
        let allow = XCUIApplication(bundleIdentifier: "com.apple.springboard").alerts.buttons["Allow"]
        if allow.exists { allow.tap(); _ = until(5) { !allow.exists } }
        let entry = app.buttons[item]
        let mores = app.buttons.matching(NSPredicate(format: "label == %@", "More"))
        for i in 0..<mores.count {
            let more = mores.element(boundBy: i)
            guard more.exists, more.isHittable else { continue }
            more.tap()
            if entry.waitForExistence(timeout: 3) { return more }
            closeMenu()
        }
        return nil
    }

    func agentDetailsClose() {
        firstHittable(app.buttons.matching(NSPredicate(format: "label == %@", "Done")), timeout: 10)?.tap()
        _ = until(10) { !app.navigationBars["Details"].exists }
    }

    /// A menu left open, closed: a tap outside it. (Not in the bar at the top: the island there keeps a tap to itself.
    /// An iPad has no region to ask for, and may have a keyboard at its foot: in the middle, beside the list.)
    func closeMenu() {
        let outside = app.buttons["PopoverDismissRegion"]
        let beside = isPad ? CGVector(dx: 0.7, dy: 0.5) : CGVector(dx: 0.5, dy: 0.84)
        if outside.exists { outside.tap() } else { app.coordinate(withNormalizedOffset: beside).tap() }
        _ = until(1) { false }
    }
}
