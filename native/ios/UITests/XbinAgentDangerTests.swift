import XCTest

/// A plan that deletes or disables a tile in the app (D353; docs/protocol/
/// delegation.md §Lines that disable or delete a tile): the sheet wears the
/// danger frame — the hazard bands at its top and bottom, a plain headline —
/// and the line is chosen only by its own confirmation. On a Debug build's
/// `-XbinAgentDemo plan-danger | plan-disable` (xbind's answers, held as
/// xbind holds them: the kinds known, the tile's path in confirm, the step-up;
/// plan-danger's first approve refused as changed), in light and in dark:
///
/// - the frame and the headline; the red button disabled until the path is
///   typed exactly — a typo keeps it so —, on the line, away from Decline,
///   which holds the bar's primary place;
/// - typed and pressed: xbind says what it does changed (a binding came) —
///   the line is shown anew, what was typed is gone, the button disabled
///   again; typed again: the recent-sign-in step, then the results say where
///   the deleted tile is restored;
/// - a disable: its toggle readies the button; Decline declines the plan.
///
/// Screenshots: `danger-<light|dark>-NN-<state>.png`.
final class XbinAgentDangerTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    func test01DangerApproval() throws {
        for mode in ["light", "dark"] {
            var n = 0
            func launch(_ demo: String) throws -> E2E {
                let e = try E2E(self)
                e.wsDemo(demo)
                e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentGate", "allow"]
                e.launch()
                e.ensureWorkspace()
                e.goHome()
                return e
            }
            func shot(_ e: E2E, _ name: String) {
                n += 1
                e.shot(String(format: "danger-%@-%02d-%@", mode, n, name))
            }

            // ---- a plan that deletes a tile ----
            var e = try launch("plan-danger")
            e.wsInbox("inbox-changeset:pl_danger")
            let heading = e.element("danger-heading")
            e.expect(heading, 30, "the danger review's headline")
            XCTAssertEqual(heading.label, "The workspace agent wants to DELETE the tile apps/old-export")
            XCTAssertTrue(e.element("danger-band-top").exists && e.element("danger-band-bottom").exists, "the hazard bands, top and bottom")
            let go = e.app.buttons.matching(identifier: "danger-go").firstMatch
            let decline = e.app.buttons.matching(identifier: "danger-decline").firstMatch
            XCTAssertTrue(decline.exists && decline.isEnabled, "Decline: the bar's primary place")
            XCTAssertFalse(e.app.buttons.matching(identifier: "changeset-allow").firstMatch.exists, "no Apply where Apply stands")
            XCTAssertTrue(e.containing("unbinds apps/reports's slot export").exists, "xbind's facts")
            XCTAssertTrue(e.containing("The agent’s reason — not checked by xbin").exists, "the agent's reason, labelled")
            shot(e, "review")
            let field = e.app.textFields.matching(identifier: "danger-type-1").firstMatch
            e.wsScrollTo(field)
            XCTAssertTrue(go.exists && !go.isEnabled, "the red button: disabled until the path is typed")
            XCTAssertLessThan(go.frame.minX, e.app.windows.firstMatch.frame.midX, "…on the line's leading edge")
            XCTAssertGreaterThan(decline.frame.maxX, go.frame.maxX, "…away from Decline, at the bar's end")
            field.tap()
            field.typeText("apps/old-expor")
            XCTAssertFalse(e.until(3) { go.isEnabled }, "a path half typed: still disabled")
            field.typeText("x")
            XCTAssertFalse(e.until(3) { go.isEnabled }, "a typo: still disabled")
            field.typeText("\u{8}t") // (the delete key, then the last letter)
            XCTAssertTrue(e.until(10) { go.isEnabled }, "the path typed exactly: the button is ready, a moment after")
            shot(e, "typed")
            e.tapAfterTyping(go)
            // xbind: a binding came since — the line anew, what was typed gone
            e.expect(e.element("danger-stale"), 30, "what it does changed: said, and asked again")
            XCTAssertTrue(e.until(10) { e.containing("unbinds apps/new-report's slot source").exists }, "the line as xbind describes it now")
            XCTAssertTrue(e.until(10) { (field.value as? String ?? "").isEmpty || (field.value as? String) == field.placeholderValue }, "what was typed is gone: \(String(describing: field.value))")
            XCTAssertFalse(go.isEnabled, "…and the button disabled again")
            shot(e, "stale")
            e.wsScrollTo(field)
            field.tap()
            field.typeText("apps/old-export")
            XCTAssertTrue(e.until(10) { go.isEnabled })
            e.tapAfterTyping(go)
            e.expect(e.element("changeset-stepup"), 30, "xbind's recent-sign-in step: always, for a line that deletes a tile")
            XCTAssertTrue(e.element("danger-band-top").exists, "the step-up is inside the frame too")
            let pw = e.app.secureTextFields.firstMatch
            e.expect(pw, 10, "the password field")
            pw.tap()
            pw.typeText("demo-password")
            e.tapAfterTyping(e.app.buttons.matching(identifier: "stepup-allow").firstMatch)
            e.expect(e.element("changeset-results"), 30, "the results")
            let done = e.element("danger-done-1")
            e.expect(done, 10, "where the deleted tile comes back")
            XCTAssertTrue(done.label.contains("bx tile restore d20261216T120000Z-0a1b2c3d") && done.label.contains("Deleted tiles"), done.label)
            XCTAssertFalse(e.element("changeset-closing").exists, "it doesn't close by itself: where it comes back is said")
            XCTAssertFalse(e.element("danger-band-top").exists, "decided: no frame")
            shot(e, "done")
            e.app.terminate()

            // ---- a plan that disables a tile: its toggle; Decline ----
            e = try launch("plan-disable")
            e.wsInbox("inbox-changeset:pl_disable")
            e.expect(e.element("danger-heading"), 30, "the danger review's headline")
            XCTAssertEqual(e.element("danger-heading").label, "The workspace agent wants to DISABLE the tile apps/crawler")
            let tick = e.app.switches.matching(identifier: "danger-tick-1").firstMatch
            e.wsScrollTo(tick)
            let go2 = e.app.buttons.matching(identifier: "danger-go").firstMatch
            XCTAssertFalse(go2.isEnabled, "disabled until the toggle names it")
            // a SwiftUI toggle outside a form turns on at its switch, not its label: tap the switch (the inner one where
            // the system exposes it, else the trailing edge of the row)
            let knob = tick.switches.firstMatch
            if knob.exists { knob.tap() } else { tick.coordinate(withNormalizedOffset: CGVector(dx: 0.94, dy: 0.5)).tap() }
            XCTAssertTrue(e.until(5) { (tick.value as? String) == "1" }, "the toggle is on: \(String(describing: tick.value))")
            XCTAssertTrue(e.until(10) { go2.isEnabled }, "the toggle on: ready")
            shot(e, "disable")
            let decline2 = e.app.buttons.matching(identifier: "danger-decline").firstMatch
            decline2.tap()
            e.expect(e.element("changeset-results"), 30, "declined: nothing was applied")
            XCTAssertTrue(e.containing("rejected").exists || e.containing("Nothing was applied").exists || e.containing("Rejected").exists, "declined")
            shot(e, "declined")
            e.app.terminate()
        }
    }
}
