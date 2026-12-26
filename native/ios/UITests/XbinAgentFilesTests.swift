#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// A conversation's files in the agent template's native view, and what is
/// pushed beside them: against the e2e xbind with apps/agent and the
/// scripted model.
///
/// - test01: the tree without a ⋯: a folder folds, a swipe deletes and Undo
///   brings it back, a search finds by name, a long press has the rest; many
///   picked with the app's circles, Share and Delete at the foot.
/// - test02: a file read, written with the keyboard up at once, left unsaved
///   (the list says so, and it is there again), saved and taken back; a
///   change that came meanwhile, said with three ways on; its versions.
/// - test03: pictures as a grid, one in the app's own viewer.
/// - test04: memory edited in place, and taken back.
/// - test05: the same screens light, dark and at the largest text:
///   `files-<light|dark|largest>-NN-<screen>.png`.
final class XbinAgentFilesTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: helpers

    @MainActor
    private func write(_ s: E2EServer, _ run: Int, _ path: String, _ text: String) async throws {
        _ = try await s.send("PUT", "/api/apps/agent/runs/\(run)/file", json: ["path": path, "content": text])
    }

    @MainActor
    private func seed(_ s: E2EServer, _ title: String, pictures: Int = 0) async throws -> Int {
        try await s.prepareAgent()
        let run = try await s.ask("hello", title: title)
        try await s.waitForAnswer(run, "Hello from the fake model.")
        for (path, text) in [("report.md", "# Quarter\n\nInvoices are late."), ("notes/todo.md", "- call the bank"), ("notes/2026/plan.md", "Plan"), ("data/orders.csv", "id,total\n1,20\n2,35\n")] {
            try await write(s, run, path, text)
        }
        for i in 0..<pictures { _ = try await s.upload(run, "board-\(i + 1).png", Self.board(i)) }
        return run
    }

    @MainActor
    private func open(_ e: E2E, _ run: Int) {
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(run)")!)
        e.expect(e.containing("Hello from the fake model."), 60, "the conversation")
    }

    /// Files, from the conversation's ⋯ (a wide screen's bar has it too).
    @MainActor
    private func openFiles(_ e: E2E, _ count: Int) {
        XCTAssertNotNil(e.agentMenuOpen(with: "Files \(count)"), "Files in the conversation's ⋯")
        e.app.buttons["Files \(count)"].firstMatch.tap()
        e.expect(e.app.navigationBars["Files"], 20, "Files")
    }

    @MainActor private func row(_ e: E2E, _ name: String) -> XCUIElement { e.agentRow(name) }
    @MainActor private func button(_ e: E2E, _ label: String) -> XCUIElement { e.app.buttons[label].firstMatch }

    /// A full swipe over a row, from inside it.
    @MainActor
    private func swipe(_ r: XCUIElement, from x0: Double, to x1: Double) {
        r.coordinate(withNormalizedOffset: CGVector(dx: x0, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: r.coordinate(withNormalizedOffset: CGVector(dx: x1, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
    }

    /// The text that is being written: the one text view of the screen.
    @MainActor
    private func page(_ e: E2E, _ holds: String) -> XCUIElement {
        e.app.textViews.matching(NSPredicate(format: "value CONTAINS %@", holds)).firstMatch
    }

    private static func board(_ n: Int) -> Data {
        #if canImport(UIKit)
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: 480, height: 300), format: f).pngData { c in
            [UIColor.systemIndigo, .systemTeal, .systemPink, .systemOrange][n % 4].setFill()
            c.fill(CGRect(x: 0, y: 0, width: 480, height: 300))
            UIColor.white.withAlphaComponent(0.85).setFill()
            for k in 0..<4 { c.fill(CGRect(x: 20 + (k % 2) * 230, y: 20 + (k / 2) * 140, width: 210, height: 120)) }
        }
        #else
        return Data()
        #endif
    }

    // MARK: tests

    @MainActor
    func test01TheTree() async throws {
        let e = try E2E(self)
        let run = try await seed(e.server, "E2E tree")
        open(e, run)
        openFiles(e, 4)
        let notes = row(e, "notes"), todo = row(e, "todo.md"), report = row(e, "report.md")
        e.expect(todo, 20, "a file in its folder")
        XCTAssertEqual(notes.value as? String, "expanded", "VoiceOver: \(notes.value ?? "")")
        e.shot("files-01-tree")
        // the row has no ⋯ of its own
        XCTAssertFalse(e.app.buttons.matching(NSPredicate(format: "label == %@", "Actions")).firstMatch.exists, "no ⋯ on a row")
        notes.tap()
        XCTAssertTrue(e.until(10) { !todo.exists && (notes.value as? String) == "collapsed" }, "it folds")
        notes.tap()
        e.expect(todo, 10, "and opens")

        // a swipe deletes at once; Undo brings it back, as it was
        swipe(report, from: 0.85, to: 0.02)
        e.expect(button(e, "Undo"), 10, "deleted, with a way back")
        XCTAssertTrue(e.until(10) { !report.exists }, "the row is gone")
        e.shot("files-02-deleted")
        button(e, "Undo").tap()
        e.expect(report, 10, "it is back")
        let text = try await e.server.send("GET", "/api/apps/agent/runs/\(run)/file?path=report.md")
        XCTAssertTrue(String(decoding: text, as: UTF8.self).contains("Invoices are late."), "with what it held")

        // a long press has the rest
        report.press(forDuration: 1.1)
        e.expect(button(e, "Copy its path"), 10, "the row's menu")
        XCTAssertTrue(button(e, "Ask about it").exists && button(e, "Delete").exists)
        e.shot("files-03-menu")
        e.closeMenu()
        XCTAssertTrue(e.until(10) { !e.app.buttons["Copy its path"].exists }, "closed")

        // a search, by name, says where it is
        let search = e.app.searchFields.firstMatch
        for _ in 0..<2 where !(search.exists && search.isHittable) { e.app.swipeDown() }
        e.expect(search, 10, "the search field")
        search.tap()
        search.typeText("todo")
        XCTAssertTrue(e.until(10) { todo.exists && todo.label.contains("notes") && !report.exists }, "found, with its folder: \(todo.exists ? todo.label : "none")")
        e.shot("files-04-search")
        let cancel = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label ==[c] 'cancel' OR label ==[c] 'close'")), timeout: 5)
        cancel?.tap()
        e.expect(report, 10, "all of them again")

        // many: the app's circles; a folder takes what it holds
        XCTAssertNotNil(e.agentMenuOpen(with: "Select"))
        button(e, "Select").tap()
        e.expect(button(e, "Done"), 10, "picking")
        e.settled(notes)
        notes.tap()
        XCTAssertTrue(e.element("2 selected").waitForExistence(timeout: 10), "the folder's two")
        XCTAssertTrue(e.until(5) { todo.isSelected }, "each of them picked")
        report.tap()
        XCTAssertTrue(e.element("3 selected").waitForExistence(timeout: 10))
        e.shot("files-05-picked")
        e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Delete")), timeout: 5)?.tap()
        XCTAssertTrue(e.until(10) { !todo.exists && !report.exists && row(e, "orders.csv").exists }, "all three")
        button(e, "Undo").tap()
        XCTAssertTrue(e.until(15) { todo.exists && report.exists }, "and back")
    }

    @MainActor
    func test02OneFile() async throws {
        let e = try E2E(self), s = e.server
        let run = try await seed(s, "E2E one file")
        open(e, run)
        openFiles(e, 4)
        func saved() async throws -> String {
            let d = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/apps/agent/runs/\(run)/file?path=report.md")) as? [String: Any]
            return d?["content"] as? String ?? ""
        }
        row(e, "report.md").tap()
        e.expect(e.containing("Invoices are late."), 20, "as it reads")
        XCTAssertFalse(e.containing("# Quarter").exists, "a heading, not its mark")
        e.shot("files-10-read")
        button(e, "Edit").tap()
        let text = page(e, "# Quarter")
        e.expect(text, 10, "the text itself")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "the keyboard is up by itself")
        XCTAssertFalse(button(e, "Save").isEnabled, "nothing to save yet")
        e.app.typeText("Draft. ")
        XCTAssertTrue(e.until(10) { button(e, "Save").isEnabled && (text.value as? String ?? "").hasPrefix("Draft. ") }, "typed at its start: \(text.value ?? "")")
        e.shot("files-11-edit")

        // left as it is: the list says so, and it is there again
        e.navBack()?.tap()
        e.expect(row(e, "report.md"), 10, "the list")
        XCTAssertTrue(e.until(5) { row(e, "report.md").label.contains("Not saved") }, "said in its row: \(row(e, "report.md").label)")
        e.shot("files-12-not-saved")
        row(e, "report.md").tap()
        e.expect(page(e, "Draft. "), 10, "what was typed")
        button(e, "Save").tap()
        e.expect(button(e, "Undo"), 10, "saved, with a way back")
        await e.eventually("saved", timeout: 10) { try await saved().hasPrefix("Draft. ") }
        button(e, "Undo").tap()
        await e.eventually("as it was", timeout: 10) { try await saved() == "# Quarter\n\nInvoices are late." }

        // the agent writes it while somebody types
        button(e, "Edit").tap()
        e.expect(page(e, "# Quarter"), 10, "the text")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil })
        e.app.typeText("Mine. ")
        try await write(s, run, "report.md", "Theirs.")
        button(e, "Save").tap()
        e.expect(e.containing("came while you were writing"), 10, "said")
        e.shot("files-13-meanwhile")
        button(e, "Compare").tap()
        e.expect(e.app.navigationBars["Yours and theirs"], 10, "one against the other")
        XCTAssertTrue(e.containing("Theirs.").exists && e.containing("Mine. # Quarter").exists, "both")
        e.shot("files-14-compare")
        e.navBack()?.tap()
        e.expect(button(e, "Keep mine"), 10, "back to the text")
        button(e, "Keep mine").tap()
        await e.eventually("mine, over theirs", timeout: 10) { try await saved().hasPrefix("Mine. ") }

        // every one of them is kept
        XCTAssertNotNil(e.agentMenuOpen(with: "Versions"))
        button(e, "Versions").tap()
        e.expect(e.app.navigationBars["Versions"], 10, "its versions")
        let theirs = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", "Version 4", "7 B")).firstMatch
        e.expect(theirs, 10, "the one that was written over")
        e.shot("files-15-versions")
        theirs.tap()
        e.expect(button(e, "Put back"), 10, "one version")
        e.shot("files-16-version")
        button(e, "Put back").tap()
        await e.eventually("theirs again", timeout: 10) { try await saved() == "Theirs." }
    }

    @MainActor
    func test03Pictures() async throws {
        let e = try E2E(self)
        let run = try await seed(e.server, "E2E boards", pictures: 5)
        open(e, run)
        openFiles(e, 9)
        let kind = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Pictures")).firstMatch
        e.expect(kind, 10, "the kinds there are")
        kind.tap()
        let pics = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "file:board-"))
        XCTAssertTrue(e.until(10) { pics.count == 5 }, "a thumbnail each: \(pics.count)")
        _ = e.until(2) { false }
        e.shot("files-20-pictures")
        pics.element(boundBy: 1).tap()
        let out = e.app.buttons.matching(NSPredicate(format: "label ==[c] 'done' OR label ==[c] 'close'")).firstMatch
        e.expect(out, 20, "the app's own viewer")
        _ = e.until(2) { false }
        e.shot("files-21-viewer")
        out.tap()
        XCTAssertTrue(e.until(10) { pics.firstMatch.isHittable }, "back among them")
    }

    @MainActor
    func test04Memory() async throws {
        let e = try E2E(self), s = e.server
        let run = try await seed(s, "E2E memory")
        for (k, v) in [("bank", "The bank opens at nine."), ("tone", "Short sentences.")] {
            _ = try await s.send("PUT", "/api/apps/agent/runs/\(run)/memory", json: ["key": k, "value": v])
        }
        func kept() async throws -> [String: Any] {
            let v = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/apps/agent/runs/\(run)/view?limit=1")) as? [String: Any]
            return v?["memory"] as? [String: Any] ?? [:]
        }
        open(e, run)
        e.agentTool("Memory")
        let bank = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "The bank opens at nine.")).firstMatch
        e.expect(bank, 20, "a row with what it says")
        e.shot("files-30-memory")
        bank.tap()
        e.expect(page(e, "The bank opens at nine."), 10, "open in place")
        XCTAssertTrue(e.until(10) { e.softKeyboard() != nil }, "with the keyboard")
        e.app.typeText(" Not on Sundays.")
        e.shot("files-31-memory-edit")
        button(e, "Done").tap()
        await e.eventually("saved", timeout: 10) { try await kept()["bank"] as? String == "The bank opens at nine. Not on Sundays." }
        button(e, "Undo").tap()
        await e.eventually("and taken back", timeout: 10) { try await kept()["bank"] as? String == "The bank opens at nine." }
        let tone = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Short sentences.")).firstMatch
        swipe(tone, from: 0.85, to: 0.02)
        await e.eventually("deleted", timeout: 10) { try await kept()["tone"] == nil }
        e.expect(button(e, "Undo"), 10, "with a way back")
        button(e, "Undo").tap()
        await e.eventually("back", timeout: 10) { try await kept()["tone"] != nil }
    }

    @MainActor
    func test05Gallery() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let run = try await seed(server, "E2E files gallery", pictures: 4)
        for (mode, args) in [("light", ["-XbinAppearance", "light"]), ("dark", ["-XbinAppearance", "dark"]),
                             ("largest", ["-XbinAppearance", "light", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"])] {
            let e = try E2E(self)
            var n = 0
            func shot(_ what: String) {
                n += 1
                _ = e.until(1) { false }
                e.shot(String(format: "files-%@-%02d-%@", mode, n, what))
            }
            e.app.launchArguments += args
            open(e, run)
            openFiles(e, 8)
            e.expect(row(e, "orders.csv"), 20, "the files")
            shot("tree")
            row(e, "orders.csv").tap()
            e.expect(e.containing("35"), 20, "a table")
            shot("table")
            e.navBack()?.tap()
            e.expect(row(e, "report.md"), 10, "the list")
            for _ in 0..<4 where !e.hittableInWindow(row(e, "report.md")) { e.app.swipeUp(velocity: .slow) }
            row(e, "report.md").tap()
            e.expect(e.containing("Invoices are late."), 20, "a text")
            shot("text")
            button(e, "Edit").tap()
            XCTAssertTrue(e.until(10) { e.softKeyboard() != nil })
            shot("edit")
            e.app.terminate()
        }
    }
}

extension E2E {
    /// A tool screen of the open conversation, by any of its names: in the
    /// conversation's ⋯, or a row of its Details behind it.
    func agentTool(_ name: String, or other: String = "", file: StaticString = #filePath, line: UInt = #line) {
        let entry = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@ OR label BEGINSWITH %@", name, other.isEmpty ? name : other)).firstMatch
        let details = app.buttons["Details"].firstMatch
        let mores = app.buttons.matching(NSPredicate(format: "label == %@", "More"))
        for i in (0..<mores.count).reversed() {
            let more = mores.element(boundBy: i)
            guard more.exists, more.isHittable else { continue }
            more.tap()
            if entry.waitForExistence(timeout: 2), entry.isHittable { return entry.tap() }
            if details.exists {
                details.tap()
                expect(app.navigationBars["Details"], 10, "the conversation's details", file: file, line: line)
                for _ in 0..<4 where !(entry.exists && entry.isHittable) { app.swipeUp(velocity: .slow) }
                XCTAssertTrue(entry.waitForExistence(timeout: 5), "\(name) in the details", file: file, line: line)
                return entry.tap()
            }
            closeMenu()
        }
        XCTFail("\(name): neither in a ⋯ nor in the details", file: file, line: line)
    }
}
