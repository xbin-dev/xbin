#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Approving a start accepts the sign-in it names (D268); deny with words,
/// several decided at once (D269) — as the web's chrome does, in the app's:
///
/// - the sheet's red warning, the sign-in's name a chip of its own, and the
///   quiet "Start without my sign-in" that says what the session runs on
///   instead and re-arms Start; a coding agent that names none; one whose
///   tile asks for its trust (the web's line: from here it runs without);
/// - a row of Needs you that starts such a start with the warning on it
///   (no opt-out there), and one with a trust line that is Deny and Review…;
/// - "Ask for changes…" on a row and on the sheet: Return is a new line,
///   "Deny and tell my agent" decides;
/// - Select all, the bar's warning with how many and which sign-ins, Allow
///   selected armed like Allow, and Deny selected for what can't be allowed;
/// - a plan's start lines on the sign-in: warned, ticked, the footer's count
///   beside Apply, a line's opt-out moving it, Apply held to what each showed.
///
/// Demos `signin`, `select`, `plan-signin` (App/Model/AgentDemo.swift: the
/// start-words corpus, as xbind would answer it — it holds an approve that
/// says the word to the sign-in shown, as xbind does). Screenshots:
/// `signin-NN-<what>.png`.
final class XbinWorkspaceAgentSigninTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func launch(_ demo: String, _ extra: [String] = []) throws -> E2E {
        let e = try E2E(self)
        e.wsDemo(demo)
        e.app.launchArguments += ["-XbinAgentGate", "allow"] + extra
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// Scrolls the sheet in front back up until `element` can be tapped
    /// (wsScrollTo only goes down).
    @MainActor private func scrollUp(_ e: E2E, _ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        var tries = 0
        while !(element.exists && element.isHittable), tries < 12 {
            e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)).press(forDuration: 0.05, thenDragTo: e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)))
            tries += 1
        }
        XCTAssertTrue(element.exists && element.isHittable, "\(element) can be scrolled back into reach", file: file, line: line)
    }

    /// Scrolls the list in front with the keyboard up: drags inside what the
    /// keyboard leaves of it, until `element` is above the keyboard.
    @MainActor private func revealAboveKeyboard(_ e: E2E, _ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        let keyboard = e.app.keyboards.firstMatch
        var tries = 0
        while !(element.exists && element.isHittable && (!keyboard.exists || element.frame.maxY < keyboard.frame.minY)), tries < 10 {
            e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45)).press(forDuration: 0.05, thenDragTo: e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.2)))
            tries += 1
        }
        XCTAssertTrue(element.exists && element.isHittable, "\(element) above the keyboard", file: file, line: line)
    }

    /// The sheet: the warning, the opt-out and back (Start waits again each
    /// time), a coding agent that names no sign-in, one whose tile asks for
    /// its trust, and Start — held by the demo to the sign-in shown.
    @MainActor
    func test01SheetWarning() throws {
        let e = try launch("signin", ["-XbinAgentArmSeconds", "3"])
        e.fuOpen("rq_st_with")
        let heading = e.element("approval-heading")
        e.expect(heading, 30, "the start's sheet")
        let warning = e.element("approval-signin-warning")
        e.wsScrollTo(warning)
        XCTAssertTrue(warning.label.contains("This session runs on your Claude Code sign-in.") && warning.label.contains("Work"), warning.label)
        XCTAssertTrue(warning.label.contains("Your workspace agent directs it and reads what it prints"), warning.label)
        XCTAssertFalse(button(e, "approval-signin-tick").exists, "no tick: Start is the acceptance")
        let allow = button(e, "approval-allow")
        XCTAssertEqual(allow.label, "Start")
        XCTAssertTrue(e.until(15) { allow.isEnabled }, "Start arms")
        e.shot("signin-01-sheet-warning")
        // Start without my sign-in: what it then runs on, Use my sign-in to take it back — Start waits again each time
        let without = button(e, "approval-signin-without")
        e.wsScrollTo(without)
        without.tap()
        let opted = e.element("approval-signin-opted-out")
        e.expect(opted, 10, "what it runs on without")
        XCTAssertEqual(opted.label, "Starts without your sign-in. Runs on the workspace's model.")
        XCTAssertFalse(allow.isEnabled, "what Start sends changed: it waits again")
        e.shot("signin-02-sheet-without")
        let back = button(e, "approval-signin-back")
        back.tap()
        XCTAssertTrue(e.until(10) { warning.exists }, "the warning again")
        XCTAssertFalse(allow.isEnabled, "…and Start waits again")
        // Codex: the connector serves it — no sign-in named, no warning (the picker is above, back up the sheet)
        scrollUp(e, e.fuPick("harness"))
        e.fuChoose(e.fuPick("harness"), "Codex")
        XCTAssertTrue(e.until(10) { !warning.exists }, "Codex runs on the workspace's model: nothing to accept")
        // Gemini CLI: its tile asks for its trust — the web's line; from here it runs without, and would start signed out
        scrollUp(e, e.fuPick("harness"))
        e.fuChoose(e.fuPick("harness"), "Gemini CLI")
        XCTAssertTrue(e.until(10) { e.containing("where the tile's trust line is ticked with it").exists }, "the trust line is the web's")
        XCTAssertFalse(warning.exists)
        XCTAssertTrue(e.until(10) { allow.label == "Start signed out — it will wait for you to sign in" }, allow.label)
        let out = e.element("approval-signed-out")
        XCTAssertTrue(out.exists && out.label.hasPrefix("Without your sign-in Gemini CLI would start signed out"), out.label)
        e.shot("signin-03-sheet-trust-on-web")
        // back to Claude Code, and Start: decided (the demo refuses a Start that doesn't name the sign-in shown)
        scrollUp(e, e.fuPick("harness"))
        e.fuChoose(e.fuPick("harness"), "Claude Code")
        XCTAssertTrue(e.until(10) { warning.exists && allow.label == "Start" })
        XCTAssertTrue(e.until(15) { allow.isEnabled })
        XCTAssertTrue(e.element("Request 3 of 5").exists, "the third of five that wait")
        allow.tap()
        // decided: the next that waits shows (the first of the three left)
        XCTAssertTrue(e.until(20) { e.element("Request 1 of 4").exists }, "decided, the next one shows")
        XCTAssertFalse(e.containing("isn't the one your sheet showed").exists, "Start named the sign-in it showed")
    }

    /// Needs you: a row that starts a start on the sign-in with the warning
    /// on it, one whose tile asks for its trust (Deny and Review…), and
    /// "Ask for changes…" on a row — Return a new line, its button decides.
    @MainActor
    func test02RowsAndWords() throws {
        let e = try launch("signin", ["-XbinAgentArmSeconds", "3"])
        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 60, "Home's Needs you")
        needs.tap()
        let start = button(e, "inbox-allow:rq_row_start_with")
        e.expect(start, 30, "the start's Start on its row")
        XCTAssertEqual(start.label.hasPrefix("Start"), true, start.label)
        let warning = e.element("inbox-rq_row_start_with-signin-warning")
        XCTAssertTrue(warning.exists && warning.label.contains("This session runs on your Claude Code sign-in.") && warning.label.contains("Work"), warning.label)
        XCTAssertFalse(button(e, "inbox-rq_row_start_with-signin-without").exists, "the opt-out is the sheet's, never a row's")
        let trust = button(e, "inbox-request:rq_row_start_with_trust")
        e.fuReveal(trust, up: false)
        XCTAssertFalse(button(e, "inbox-allow:rq_row_start_with_trust").exists, "a trust line is the sheet's: Deny and Review…")
        e.shot("signin-04-rows")
        // Ask for changes… on that row: the field, Return a new line, nothing decided until its own button
        let ask = button(e, "inbox-rq_row_start_with_trust-ask-changes")
        e.fuReveal(ask, up: false)
        ask.tap()
        let field = e.app.textViews.matching(identifier: "inbox-rq_row_start_with_trust-note-field").firstMatch
        e.expect(field, 10, "What should change?")
        field.tap()
        field.typeText("Use the staging table.\nNot the live one.")
        XCTAssertTrue((field.value as? String ?? "").contains("\n"), "Return is a new line: \(String(describing: field.value))")
        XCTAssertTrue(trust.exists, "nothing decided by Return")
        e.shot("signin-05-ask-for-changes")
        let send = button(e, "inbox-rq_row_start_with_trust-deny-note")
        revealAboveKeyboard(e, send)
        XCTAssertEqual(send.label, "Deny and tell my agent")
        XCTAssertTrue(e.until(15) { send.isEnabled })
        send.tap()
        XCTAssertTrue(e.until(20) { !trust.exists }, "denied with the words")
        // Start from the row: decided, held by the demo to the sign-in the warning named — back up the list to it
        e.fuReveal(start, up: true)
        XCTAssertTrue(e.until(15) { start.isEnabled }, "it arms")
        start.tap()
        XCTAssertTrue(e.until(20) { !start.exists }, "started from the row")
        XCTAssertFalse(e.containing("isn't the one your sheet showed").exists)
    }

    /// A brief that ends with xbin's standing lines, marked by xbind (D270):
    /// the agent's text in the box, the lines one closed element under it —
    /// on the row (whose fit counts only the agent's text) and on the sheet;
    /// opened, the lines as the brief carries them. Start from the row says
    /// all of the brief was on screen (the demo holds it to that, as xbind).
    @MainActor
    func test06StandingLines() throws {
        let e = try launch("signin", ["-XbinAgentArmSeconds", "3"])
        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 60, "Home's Needs you")
        needs.tap()
        let start = button(e, "inbox-allow:rq_row_start_standing")
        e.expect(e.app.buttons["inbox-select-all"], 30, "the list")
        e.fuReveal(start, up: false) // (the list is lazy: the last row exists once scrolled to)
        XCTAssertTrue(start.exists, "Start on the row: its agent text fits though the lines don't")
        let closed = button(e, "inbox-rq_row_start_standing-standing")
        XCTAssertTrue(closed.exists && closed.label.contains("xbin's standing lines"), closed.label)
        let text = e.element("inbox-text:rq_row_start_standing")
        XCTAssertTrue(text.label.contains("Goal: tidy the dice page.") && !text.label.contains("the same in every brief"), "the box holds the agent's text: \(text.label)")
        XCTAssertFalse(e.element("inbox-rq_row_start_standing-standing-lines").exists, "closed until opened")
        closed.tap()
        let lines = e.element("inbox-rq_row_start_standing-standing-lines")
        e.expect(lines, 10, "the lines, opened")
        XCTAssertTrue(lines.label.contains("Keep test and fixture data out of this tile's live data"), lines.label)
        e.shot("signin-11-standing-row")
        // the sheet: the same element under the brief; Start says all of the brief was on screen (the demo holds it to that)
        let review = button(e, "inbox-request:rq_row_start_standing")
        e.fuReveal(review, up: false)
        review.tap()
        let standing = button(e, "approval-standing")
        e.expect(standing, 30, "the sheet's element under the brief")
        XCTAssertFalse(e.element("approval-brief").label.contains("the same in every brief"), "the box holds the agent's text")
        e.wsScrollTo(standing)
        standing.tap()
        XCTAssertTrue(e.until(10) { e.element("approval-standing-lines").exists }, "opened")
        e.shot("signin-12-standing-sheet")
        let allow = button(e, "approval-allow")
        XCTAssertTrue(e.until(15) { allow.isEnabled }, "no Show all: the agent's text is whole")
        allow.tap()
        XCTAssertTrue(e.until(20) { e.element("Request 1 of 4").exists }, "decided, the next one shows")
        XCTAssertFalse(e.containing("not all of the text").exists, "all of the brief was on screen")
    }

    /// The sheet's "Ask for changes…": the field above the buttons, and
    /// "Deny and tell my agent".
    @MainActor
    func test03SheetDenyWithWords() throws {
        let e = try launch("signin")
        e.fuOpen("rq_st_with_needed")
        let heading = e.element("approval-heading")
        e.expect(heading, 30, "the start's sheet")
        let ask = button(e, "approval-ask-changes")
        e.expect(ask, 10, "Ask for changes… beside Deny")
        XCTAssertLessThan(ask.frame.minX, button(e, "approval-allow").frame.minX, "on Deny's side")
        ask.tap()
        let field = e.app.textViews.matching(identifier: "approval-note-field").firstMatch
        e.expect(field, 10, "What should change?")
        field.typeText("Use Codex for this one.\nIt has the tests.")
        let send = button(e, "approval-deny-note")
        XCTAssertTrue(e.until(10) { send.isEnabled })
        e.shot("signin-06-sheet-ask-for-changes")
        send.tap()
        XCTAssertTrue(e.until(20) { !field.exists }, "denied: the sheet moves on")
    }

    /// Several at once: Select all takes the starts on the person's sign-in
    /// with the rest; the bar warns how many and which sign-ins, and its
    /// Allow selected — armed like Allow — is the acceptance for each; Deny
    /// selected for rows that can't be allowed from the list.
    @MainActor
    func test04SelectionBar() throws {
        let e = try launch("select", ["-XbinAgentArmSeconds", "3"])
        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 60, "Home's Needs you")
        needs.tap()
        let all = button(e, "inbox-select-all")
        e.expect(all, 30, "Select all that can be allowed")
        XCTAssertEqual(all.label, "Select all that can be allowed (6)")
        XCTAssertTrue(e.element("inbox-group:rq_d_call").exists && e.containing("4 from one conversation").exists, "a run of one conversation")
        all.tap()
        let bar = e.element("inbox-bar-signin")
        e.expect(bar, 10, "the bar's warning")
        XCTAssertTrue(bar.label.contains("3 of these run on your sign-in") && bar.label.contains("Work") && bar.label.contains("Home"), bar.label)
        let allow = button(e, "inbox-bar-allow")
        XCTAssertEqual(allow.label, "Allow selected (6)")
        XCTAssertFalse(allow.isEnabled, "armed like Allow: not at once")
        XCTAssertTrue(e.until(15) { allow.isEnabled }, "it arms")
        e.shot("signin-07-selection-bar")
        allow.tap()
        // the outcome's line is inserted into the list as the decided rows leave it: its cell can be built
        // again between two snapshots, so its words are matched inside the query (one snapshot), never read
        // off an element found by an earlier one — `.label` of a line rebuilt meanwhile fails the test with
        // "Failed to get matching snapshot" (the whole-bundle run of 2026-12-17)
        let allowed = outcomeLine(e, "6 allowed")
        e.expect(allowed, 30, "the outcome: 6 allowed")
        e.shot("signin-08-selection-allowed")
        // what is left can't be allowed from the list: two boxes, Deny selected, the bar says why
        let long = button(e, "inbox-pick:rq_d_long"), plan = button(e, "inbox-pick:pl_dice")
        e.fuReveal(long, up: false)
        long.tap()
        e.fuReveal(plan, up: false)
        plan.tap()
        let deny = button(e, "inbox-bar-deny")
        e.expect(deny, 10, "Deny selected")
        XCTAssertEqual(deny.label, "Deny selected (2)")
        XCTAssertFalse(button(e, "inbox-bar-allow").exists, "Allow selected only where every one offers its Allow")
        XCTAssertTrue(e.element("inbox-bar-why").label.contains("2 selected are not allowed from the list"))
        XCTAssertTrue(e.until(15) { deny.isEnabled })
        deny.tap()
        e.expect(outcomeLine(e, "2 denied"), 30, "the outcome: 2 denied")
    }

    /// The group decision's outcome line holding `words`, matched in one snapshot.
    @MainActor private func outcomeLine(_ e: E2E, _ words: String) -> XCUIElement {
        e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier == %@ AND label CONTAINS %@", "inbox-group-done", words)).firstMatch
    }

    /// A plan's start lines on the person's sign-in: warned, ticked, the
    /// footer's count beside Apply; a line's opt-out moves it and Apply
    /// waits again; Apply sends what each line showed.
    @MainActor
    func test05PlanWarnedLines() throws {
        let e = try launch("plan-signin", ["-XbinAgentArmSeconds", "3"])
        e.wsInbox("inbox-changeset:pl_signin")
        let heading = e.element("changeset-heading")
        e.expect(heading, 30, "the plan's review")
        let foot = e.element("changeset-signin-foot")
        e.expect(foot, 10, "the footer's count beside Apply")
        XCTAssertTrue(foot.label.contains("2 of the ticked lines run on your sign-in"), foot.label)
        let one = e.element("changeset-1-signin-warning"), two = e.element("changeset-2-signin-warning")
        e.wsScrollTo(one)
        XCTAssertTrue(one.label.contains("Work") && one.label.contains("This session runs on your Claude Code sign-in."), one.label)
        let tick1 = e.app.buttons.matching(identifier: "changeset-tick-1").firstMatch.label
        XCTAssertTrue(tick1.hasPrefix("Change 1 of 6, selected"), "ticked like any line without a warning: \(tick1)")
        let apply = button(e, "changeset-allow")
        XCTAssertTrue(e.until(15) { apply.isEnabled }, "Apply arms")
        e.shot("signin-09-plan-warned")
        let without = button(e, "changeset-1-signin-without")
        e.wsScrollTo(without)
        without.tap()
        XCTAssertTrue(e.until(10) { foot.label.contains("1 of the ticked lines runs on your sign-in") }, foot.label)
        XCTAssertFalse(apply.isEnabled, "the count moved: Apply waits again")
        e.wsScrollTo(two)
        XCTAssertTrue(two.label.contains("Home"), two.label)
        XCTAssertTrue(e.containing("where the tile's trust line is ticked with it").exists, "line 3 asks for its tile's trust: the web's")
        e.shot("signin-10-plan-one-without")
        XCTAssertTrue(e.until(15) { apply.isEnabled })
        apply.tap()
        XCTAssertTrue(e.until(30) { e.element("changeset-results").exists || e.element("changeset-closing").exists || !heading.exists }, "applied")
        XCTAssertFalse(e.containing("names another saved sign-in").exists, "Apply named what each line showed")
    }
}
