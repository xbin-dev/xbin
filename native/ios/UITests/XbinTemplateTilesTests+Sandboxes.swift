#if canImport(ObjectiveC)
import ObjectiveC
#endif
import XCTest

/// The coding-sandbox template's native view on `apps/sandboxes`
/// (scripts/testdata/e2e-tiles/sandboxes): the template's own files against a
/// manager played in the page, since a real one needs an admin's
/// cap:sandboxes and VMs the e2e xbind has not. What can't run here: a
/// terminal's shell (its screen opens, nobody is at the other end), an
/// upload, and the backend itself (its Go tests, test/isolated).
extension XbinTemplateTilesTests {
    /// The list: a swipe starts one; one that something runs in asks before it stops.
    @MainActor
    func test20SandboxesList() throws {
        let e = try open("apps/sandboxes", "#mine")
        let api = row(e, "api-dev")
        XCTAssertTrue(api.waitForExistence(timeout: 60), "the sandboxes")
        XCTAssertTrue(api.label.contains("Running, 3 commands"), "what works in it, in words: \(api.label)")
        e.shot("sandboxes-01-list")

        let notes = row(e, "release-notes")
        swipe(notes, from: 0.15, to: 0.98)
        XCTAssertTrue(e.until(15) { row(e, "release-notes").label.contains("Running") }, "started by a swipe: \(notes.label)")

        swipe(row(e, "web-preview"), from: 0.15, to: 0.98)
        let ask = e.app.buttons["Stop"].firstMatch
        XCTAssertTrue(ask.waitForExistence(timeout: 10), "a command runs in it: it asks")
        e.shot("sandboxes-02-stop-asked")
        ask.tap()
        XCTAssertTrue(button(e, "Undo").waitForExistence(timeout: 15), "stopped, with a way back")

        chip(e, "All").tap()
        XCTAssertTrue(row(e, "crate-audit").waitForExistence(timeout: 10), "everyone's, what failed first")
        e.shot("sandboxes-03-all")
    }

    /// A new one in one tap, and what is in a sandbox.
    @MainActor
    func test21SandboxesOne() throws {
        let e = try open("apps/sandboxes", "#new")
        let create = button(e, "Create")
        XCTAssertTrue(create.waitForExistence(timeout: 60), "the sheet, filled in")
        XCTAssertTrue(create.isEnabled, "ready as it opens")
        e.shot("sandboxes-04-new")
        create.tap()
        let its = e.app.navigationBars.staticTexts["dev"].firstMatch.waitForExistence(timeout: 15)
        e.shot("sandboxes-04b-made")
        XCTAssertTrue(its, "its own screen")

        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/sandboxes#mine=sb-3f2a91c0d4")!)
        // (what works in it does nothing when it is tapped: no button, one thing to read)
        let working = e.app.collectionViews.otherElements.matching(NSPredicate(format: "label CONTAINS %@", "working, Claude Code")).firstMatch
        XCTAssertTrue(working.waitForExistence(timeout: 20), "what works in it now")
        XCTAssertTrue(button(e, "Terminal").exists, "the one button for now")
        e.shot("sandboxes-05-one")
        let files = row(e, "Files, /work")
        for _ in 0..<4 where !e.hittableInWindow(files) { e.app.swipeUp() }
        files.tap()
        let notes = row(e, "notes.txt")
        XCTAssertTrue(notes.waitForExistence(timeout: 15), "its files")
        e.shot("sandboxes-06-files")
        notes.tap()
        XCTAssertTrue(e.app.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "staging database")).firstMatch.waitForExistence(timeout: 15), "a text is read here")
    }

    /// An operator's images and settings: a size saved from its sheet.
    @MainActor
    func test22SandboxesSettings() throws {
        let e = try open("apps/sandboxes", "#images")
        let rust = row(e, "Rust")
        XCTAssertTrue(rust.waitForExistence(timeout: 60), "the images")
        XCTAssertTrue(rust.label.contains("The build failed"), "how its build went: \(rust.label)")
        e.shot("sandboxes-07-images")

        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/sandboxes#settings")!)
        let medium = row(e, "Medium")
        XCTAssertTrue(medium.waitForExistence(timeout: 20), "the sizes")
        e.shot("sandboxes-08-settings")
        for _ in 0..<3 where !e.hittableInWindow(medium) { e.app.swipeUp() }
        medium.tap()
        let save = button(e, "Save")
        XCTAssertTrue(save.waitForExistence(timeout: 10))
        XCTAssertFalse(save.isEnabled, "nothing to save yet")
        // (a stepper is one element to VoiceOver, adjusted as one: its + is at the line's end)
        let memory = e.app.descendants(matching: .any)["Memory"].firstMatch
        XCTAssertTrue(memory.waitForExistence(timeout: 5), "a stepper")
        memory.coordinate(withNormalizedOffset: CGVector(dx: 0.95, dy: 0.5)).tap()
        XCTAssertTrue(e.until(5) { save.isEnabled }, "something differs")
        e.shot("sandboxes-09-size")
        save.tap()
        XCTAssertTrue(e.until(15) { row(e, "Medium").label.contains("5 GiB") }, "saved: \(row(e, "Medium").label)")
    }

    /// A swipe on a row, from inside it: the last points before a column's edge are the column's own on an iPad.
    @MainActor
    private func swipe(_ el: XCUIElement, from: CGFloat, to: CGFloat) {
        el.coordinate(withNormalizedOffset: CGVector(dx: from, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: el.coordinate(withNormalizedOffset: CGVector(dx: to, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
    }
}
