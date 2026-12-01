#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Needs you decides as the web's Waiting for you does (D266): every row
/// that decides has Deny (Reject for a plan), Review… and — where the row
/// shows all its approval binds, its text whole on a phone's row — the
/// Allow, in that order, armed like the sheet's; a start whose saved
/// sign-in only its sheet ticks is Deny and Review…; a request that
/// replaced an earlier one says so (D265); while the agent is paused no row
/// offers Allow and the list says why once. The sheets: the replacement's
/// line, the saved sign-in's tick (D267, unticked), a start that would
/// begin signed out, and Not now's "Close — decide later". Demo `rows` and
/// `rows-paused` (App/Model/AgentDemo.swift: the start-words corpus, as
/// xbind would answer it — it holds every bound text to all of it).
/// Screenshots: `rows-NN-<what>.png`.
final class XbinWorkspaceAgentRowsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func launch(_ demo: String = "rows", _ extra: [String] = []) throws -> E2E {
        let e = try E2E(self)
        e.wsDemo(demo)
        e.app.launchArguments += ["-XbinAgentGate", "allow"] + extra
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// The rows: Deny, Review…, Allow, armed a moment after the list shows;
    /// what each binds on the row; an Allow and a Deny from the row.
    @MainActor
    func test01RowsDecide() throws {
        let e = try launch("rows", ["-XbinAgentArmSeconds", "4"])
        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 60, "Home's Needs you")
        needs.tap()
        // a tile call its row shows whole: the call on its line, the body, Deny · Review… · Allow once
        let allow = button(e, "inbox-allow:rq_row_call"), deny = button(e, "inbox-deny:rq_row_call"), review = button(e, "inbox-request:rq_row_call")
        e.expect(allow, 30, "the call's Allow on its row")
        XCTAssertFalse(allow.isEnabled, "not armed when the list shows")
        XCTAssertTrue(allow.label.hasPrefix("Allow once"), allow.label)
        XCTAssertEqual(deny.label, "Deny")
        XCTAssertLessThan(deny.frame.minX, review.frame.minX, "Deny left of Review…")
        XCTAssertLessThan(review.frame.minX, allow.frame.minX, "Review… left of Allow")
        XCTAssertEqual(e.element("inbox-line:rq_row_call").label, "POST apps/invoices/links/rebuild?dry=0")
        XCTAssertTrue(e.element("inbox-text:rq_row_call").label.contains(#""customer":"acme""#), "the body whole")
        e.shot("rows-01-needs-you")
        // a start whose saved sign-in only its sheet ticks: Deny and Review… only
        let signin = button(e, "inbox-request:rq_row_start_signin")
        e.fuReveal(signin, up: false)
        XCTAssertTrue(button(e, "inbox-deny:rq_row_start_signin").exists)
        XCTAssertFalse(button(e, "inbox-allow:rq_row_start_signin").exists, "its tick is the sheet's")
        // …a body its row can't show whole: Review…, Deny
        let long = button(e, "inbox-request:rq_row_call_long")
        e.fuReveal(long, up: false)
        XCTAssertFalse(button(e, "inbox-allow:rq_row_call_long").exists, "no Allow for a text the row can't show whole")
        // …a replacement says so, among its parts
        let replaces = button(e, "inbox-request:rq_row_start_replaces")
        e.fuReveal(replaces, up: true)
        XCTAssertTrue(e.containing("replaces an earlier request").exists, "the row says it replaces an earlier request")
        XCTAssertTrue(button(e, "inbox-allow:rq_row_start_replaces").exists, "a start as preselected: Start on its row")
        // a plan: Reject and Review… — the list's last row, below the replacement: down from there. (Asked to go
        // up, the reveal only found it when the list still held it, and whether it did depends on how far the
        // drags flung the list: an iPad's sheet, 2026-12-01, scrolled 550 pt a drag and had let it go.)
        let reject = button(e, "inbox-deny:pl_dice")
        e.fuReveal(reject, up: false)
        XCTAssertEqual(reject.label, "Reject")
        XCTAssertFalse(button(e, "inbox-allow:pl_dice").exists, "a plan's ticks are its review's")
        e.shot("rows-02-needs-you-more")

        // Allow from the row: armed, then decided — the demo holds the body to all of it, as xbind does
        e.fuReveal(allow, up: true)
        XCTAssertTrue(e.until(20) { allow.isEnabled }, "it arms")
        allow.tap()
        XCTAssertTrue(e.until(20) { !allow.exists }, "allowed from the row: it no longer waits")
        XCTAssertFalse(e.containing("not all of the text").exists, "all of the body was on the row")
        // an MCP tool's Allow once, and a web page's Deny
        let tool = button(e, "inbox-allow:rq_row_mcp")
        e.fuReveal(tool, up: false)
        XCTAssertTrue(e.until(20) { tool.isEnabled })
        tool.tap()
        XCTAssertTrue(e.until(20) { !tool.exists }, "the tool allowed from its row")
        let page = button(e, "inbox-deny:rq_row_web")
        e.fuReveal(page, up: true)
        XCTAssertTrue(e.until(20) { page.isEnabled })
        page.tap()
        XCTAssertTrue(e.until(20) { !page.exists }, "the page denied from its row")
        e.shot("rows-03-decided")
    }

    /// The sheets: the replacement's line in xbind's words, Not now's label,
    /// the saved sign-in's tick (unticked, armed), and a start that would
    /// begin signed out — its line above the buttons, Start signed out the
    /// secondary choice, gone once a coding agent that needs none is picked.
    @MainActor
    func test02Sheets() throws {
        let e = try launch()
        let heading = e.element("approval-heading")
        let later = button(e, "approval-later")
        let allow = button(e, "approval-allow")

        e.fuOpen("rq_row_start_replaces")
        e.expect(heading, 30, "the replacement's sheet")
        let banner = e.element("approval-replaces")
        e.expect(banner, 10, "its line")
        XCTAssertTrue(banner.label.contains("This replaces an earlier request from your agent, which is now withdrawn: nothing you allowed for that one carries over."), banner.label)
        XCTAssertEqual(later.label, "Close — decide later")
        e.shot("rows-04-replaces")
        later.tap()
        XCTAssertTrue(e.until(10) { !heading.exists })

        e.fuOpen("rq_row_start_signin")
        e.expect(heading, 30, "a start that offers the saved sign-in")
        let tick = button(e, "approval-signin-tick")
        e.wsScrollTo(tick)
        // (the brief under it in reach too: the whole line above the decision bar, for the picture)
        e.wsScrollTo(e.element("approval-brief"))
        XCTAssertFalse(tick.isSelected, "unticked")
        XCTAssertTrue(tick.label.contains("Use my Claude Code sign-in for this session") && tick.label.contains("Work"), tick.label)
        XCTAssertTrue(e.until(10) { tick.isEnabled }, "armed a moment after it shows")
        tick.tap()
        XCTAssertTrue(e.until(5) { tick.isSelected }, "the person's own tick")
        _ = e.until(1.5) { false } // (the frame after it, for the picture)
        e.shot("rows-05-signin-ticked")
        tick.tap()
        XCTAssertTrue(e.until(5) { !tick.isSelected }, "unticked again at once (narrowing is never held)")
        later.tap()
        XCTAssertTrue(e.until(10) { !heading.exists })

        e.fuOpen("rq_st_signed_out")
        e.expect(heading, 30, "a start that would begin signed out")
        let out = e.element("approval-signed-out")
        e.expect(out, 10, "the line above the buttons")
        XCTAssertTrue(out.label.hasPrefix("Gemini CLI would start signed out, and your workspace agent can't sign it in."), out.label)
        XCTAssertEqual(allow.label, "Start signed out — it will wait for you to sign in")
        e.shot("rows-06-signed-out")
        e.fuChoose(e.fuPick("harness"), "Codex")
        XCTAssertTrue(e.until(10) { !out.exists && allow.label == "Start" }, "Codex needs no sign-in: the ordinary Start (\(allow.label))")
        later.tap()
    }

    /// Paused: no row offers Allow, the list says why once; Deny stays.
    @MainActor
    func test03PausedRowsOfferNoAllow() throws {
        let e = try launch("rows-paused")
        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 60, "Home's Needs you")
        needs.tap()
        let deny = button(e, "inbox-deny:rq_row_call")
        e.expect(deny, 30, "the call's row")
        XCTAssertFalse(button(e, "inbox-allow:rq_row_call").exists, "paused: no Allow on any row")
        let stopped = e.element("inbox-stopped")
        XCTAssertTrue(stopped.exists && stopped.label.contains("Your agent is paused."), stopped.label)
        e.shot("rows-07-paused")
        XCTAssertTrue(e.until(20) { deny.isEnabled }, "Deny always works")
        deny.tap()
        XCTAssertTrue(e.until(20) { !deny.exists }, "denied while paused")
    }
}
