import XCTest

/// A plan's lines as elements (D471), on a Debug build's `-XbinAgentDemo
/// plan-nine`: nine lines with the arguments xbind keeps of them
/// (native/tools/plan-pictures.mjs).
///
/// - test01Review: the contents at the top, a row for each tile and a button
///   for each of its lines that shows the line; each card its picture, a
///   fact once, its few words' row; what stands behind it open under it with
///   the info button; a line it needs, shown; the contents follow the ticks.
/// - test02LargestText: the same at the largest text size: nothing wider
///   than the sheet.
///
/// - test03Looks: one line of each look (`plan-kinds`), top to bottom:
///   pictures to look at, and a line of a kind the app doesn't know, which is
///   xbind's sentence with both its states and can't be ticked.
///
/// Screenshots: `planpicture-<light|dark|xxxl|looks>-NN-<what>.png`.
final class XbinPlanPictureTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    private static let largest = ["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"]

    /// The nine lines' review in front.
    @MainActor
    private func review(_ mode: String, _ args: [String] = [], demo: String = "nine", lines: Int = 9) throws -> E2E {
        let e = try E2E(self)
        e.wsDemo("plan-\(demo)")
        e.app.launchArguments += ["-XbinAppearance", mode] + args
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsInbox("inbox-changeset:pl_\(demo)")
        let heading = e.element("changeset-heading")
        e.expect(heading, 30, "the plan's review")
        XCTAssertEqual(heading.label, "Your agent proposes \(lines) changes")
        return e
    }

    @MainActor
    private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    @MainActor
    func test01Review() throws {
        for mode in ["light", "dark"] {
            let e = try review(mode)
            var n = 0
            func shot(_ what: String) {
                n += 1
                _ = e.until(1) { false }
                e.shot(String(format: "planpicture-%@-%02d-%@", mode, n, what))
            }
            func step(_ i: Int) -> XCUIElement { button(e, "changeset-step-\(i)") }
            func tick(_ i: Int) -> XCUIElement { button(e, "changeset-tick-\(i)") }
            func text(_ id: String) -> String { e.element(id).label }

            // the contents: a row for each tile, its lines with their ticks and warnings
            for t in ["apps/dice", "apps/assistant", "apps/news", "apps/gw"] { XCTAssertTrue(e.element("changeset-contents:\(t)").exists, "the contents have \(t)") }
            XCTAssertEqual(step(3).label, "Line 3: Bind apps/assistant's llm to xbin:llm, not ticked, has a warning")
            XCTAssertEqual(step(8).label, "Line 8: Let apps/assistant use apps/calendar as reader, ticked")
            XCTAssertTrue(step(7).label.hasSuffix("not ticked, has 2 warnings"), step(7).label)
            shot("contents")

            // an entry shows its line
            step(9).tap()
            XCTAssertTrue(e.until(10) { tick(9).isHittable }, "line 9 in view")
            shot("last-line")

            // a fact once: the few words on the card, no state beside the picture, no tag of its kind
            e.app.swipeDown()
            e.app.swipeDown()
            e.wsScrollTo(tick(5))
            XCTAssertEqual(text("changeset-marks-5"), "can send what it reads there, admin, restarts")
            XCTAssertEqual(text("changeset-marks-3"), "spends the workspace’s LLM quota, admin, restarts, needs 2")
            XCTAssertFalse(e.element("changeset-before-5").exists || e.element("binding").exists || e.element("An admin change, applied as you").exists, "nothing said twice")
            XCTAssertEqual(text("changeset-reason-5"), "Agent’s reason, unchecked: The headlines come from there; the pictures from its CDN.")
            // (VoiceOver has xbind's whole sentence and its whole warning in the line's one element)
            XCTAssertTrue(tick(5).label.hasPrefix("Change 5 of 9, not selected. Bind apps/news's net to internet:news.example.com:443,*.cdn.example.net"), tick(5).label)
            XCTAssertTrue(tick(5).label.contains("Warning, egress: apps/news's code can reach news.example.com:443,*.cdn.example.net on the internet — and send anything it can read there"), tick(5).label)

            // what stands behind it, one tap away
            let more = e.element("changeset-detail-5"), info = button(e, "changeset-details-5")
            XCTAssertFalse(more.exists, "closed until it is asked for")
            info.tap()
            e.expect(more, 10, "the Details")
            for said in ["Bind apps/news's net to internet:news.example.com:443", "On the internet, port 443 (HTTPS) only.", "send anything it can read there", "An admin change, applied as you"] {
                XCTAssertTrue(more.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", said)).firstMatch.exists, "the Details say: \(said)")
            }
            shot("details")
            info.tap()
            XCTAssertTrue(e.until(10) { !more.exists }, "closed again")

            // a warning without few words, whole
            let whole = e.element("changeset-warning-7")
            e.wsScrollTo(whole)
            XCTAssertEqual(whole.label, "Warning, newer: a warning this page has no short words for stays as xbind wrote it.")
            shot("whole-warning")

            // a line that needs another shows it; unticking that one unticks it, and the contents say so
            e.app.swipeDown()
            e.wsScrollTo(tick(4))
            button(e, "changeset-needs-4-1").tap()
            XCTAssertTrue(e.until(10) { tick(1).isHittable }, "line 1 in view")
            tick(1).tap()
            XCTAssertTrue(e.until(10) { !tick(1).isSelected && !tick(4).isSelected }, "lines 1 and 4 unticked")
            XCTAssertTrue(e.until(10) { step(4).label.hasSuffix("not ticked") && step(2).label.hasSuffix(", ticked") }, "\(step(4).label); \(step(2).label)")
            e.app.terminate()
        }
    }

    @MainActor
    func test02LargestText() throws {
        let once = try E2E(self) // (signed in at the ordinary size)
        once.launch()
        once.ensureWorkspace()
        once.app.terminate()
        for mode in ["light", "dark"] {
            let e = try review(mode, Self.largest)
            let width = e.app.windows.firstMatch.frame.width
            var n = 0
            func shot(_ what: String) {
                n += 1
                _ = e.until(1) { false }
                e.shot(String(format: "planpicture-xxxl-%@-%02d-%@", mode, n, what))
            }
            func inside(_ id: String) {
                let f = e.element(id).frame
                XCTAssertTrue(f.width > 0 && f.minX >= 0 && f.maxX <= width + 0.5, "\(id) is no wider than the sheet: \(f) of \(width)")
            }
            shot("top")
            let five = button(e, "changeset-tick-5"), step = button(e, "changeset-step-5")
            e.wsScrollTo(step)
            inside("changeset-step-5")
            shot("contents")
            step.tap()
            XCTAssertTrue(e.until(10) { five.isHittable }, "line 5 in view")
            shot("line")
            for id in ["changeset-line-5", "changeset-tick-5"] { inside(id) }
            let info = button(e, "changeset-details-5")
            XCTAssertTrue(info.isHittable, "its Details can be opened")
            info.tap()
            e.expect(e.element("changeset-detail-5"), 10, "the Details")
            inside("changeset-detail-5")
            e.wsScrollTo(e.element("changeset-marks-5"))
            inside("changeset-marks-5")
            shot("details")
            e.app.terminate()
        }
    }

    @MainActor
    func test03Looks() throws {
        for mode in ["light", "dark"] {
            let e = try review(mode, demo: "kinds", lines: 17)
            func step(_ n: Int) -> XCUIElement { button(e, "changeset-step-\(n)") }
            func shot(_ n: Int) {
                _ = e.until(1.5) { false }
                e.shot(String(format: "planpicture-looks-%@-%02d", mode, n))
            }
            shot(0)
            // from the last line up: each entry of the contents is in reach from the top
            for n in [1, 4, 7, 10, 13, 16] {
                e.wsScrollTo(step(n))
                step(n).tap()
                XCTAssertTrue(e.until(10) { button(e, "changeset-tick-\(n)").isHittable }, "line \(n) in view")
                shot(n)
                if n == 16 {
                    let new = button(e, "changeset-tick-17")
                    e.wsScrollTo(e.element("changeset-after-17"))
                    XCTAssertFalse(new.isEnabled, "a kind this app doesn't know can't be ticked")
                    XCTAssertTrue(new.label.contains("Make the volume of apps/orders larger") && e.element("changeset-before-17").exists, new.label)
                    shot(17)
                }
                for _ in 0..<8 where !step(1).isHittable { e.app.swipeDown(velocity: .fast) }
            }
            e.app.terminate()
        }
    }
}
