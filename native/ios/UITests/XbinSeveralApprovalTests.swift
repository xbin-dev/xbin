import XCTest

/// The approval of a tile agent's start on several tiles (`-XbinAgentDemo
/// several`: xbind's answers, held as xbind holds them): a row a tile with
/// its tick, Allow once every row was on screen, the start read again for
/// the tiles left, the one question about tiles others can change, one more
/// tile for a session it has, and a plan's line.
///
/// Screenshots: `severalapprove-NN-<what>-<light|dark>.png`.
final class XbinSeveralApprovalTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func launch(_ mode: String) throws -> E2E {
        let e = try E2E(self)
        e.wsDemo("several")
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor
    private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// A brief as long as six tiles' starts have it (6,000 characters and more) is there whole, with its length: once
    /// every row was on screen it can be allowed. Of one longer than a sheet shows at once the foot says what holds
    /// Allow back, and one press shows it.
    @MainActor
    func test05DemoShowAll() throws {
        let e = try E2E(self)
        e.wsDemo("several")
        e.app.launchArguments += ["-XbinAppearance", "light", "-XbinAgentDemoLongBrief", "95"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsInbox("inbox-request:rq_six")
        e.expect(e.element("approval-heading"), 30, "its sheet")
        e.wsScrollTo(button(e, "approval-tile-lib/items"))
        XCTAssertTrue(e.until(10) { button(e, "approval-allow").isEnabled }, "whole at once: nothing holds it back")
        let brief = e.element("approval-brief")
        XCTAssertTrue(e.until(5) { brief.exists && brief.label.contains(" characters") && !brief.label.contains("first ") }, "its length: \(brief.label.suffix(60))")
        e.app.terminate()
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            e.wsDemo("several")
            e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentDemoLongBrief", "270"]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsInbox("inbox-request:rq_six")
            let allow = button(e, "approval-allow"), show = button(e, "approval-note")
            e.expect(e.element("approval-heading"), 30, "its sheet")
            e.wsScrollTo(button(e, "approval-tile-lib/items"))
            XCTAssertTrue(e.until(10) { show.exists && show.label == "Show all of the text to allow it" }, "the foot says what holds it back, as a press")
            XCTAssertFalse(allow.isEnabled)
            e.shot("severalapprove-11-show-all-\(mode)")
            show.tap()
            XCTAssertTrue(e.until(10) { !show.exists && allow.isEnabled }, "all of it, and it can be allowed")
            let brief = e.element("approval-brief")
            XCTAssertTrue(e.until(5) { brief.exists && brief.frame.minY > 0 && brief.frame.minY < 400 }, "the text is in view: \(brief.frame)")
            e.settled(brief)
            e.shot("severalapprove-12-shown-\(mode)")
            e.app.terminate()
        }
    }

    /// The start can't be read for the tiles left: Allow stays off, and one press asks again.
    @MainActor
    func test04DemoReadAgain() throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            e.wsDemo("several")
            e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentDemoReadFails", "YES"]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsInbox("inbox-request:rq_six")
            let heading = e.element("approval-heading"), allow = button(e, "approval-allow")
            e.expect(heading, 30, "its sheet")
            e.wsScrollTo(button(e, "approval-tile-lib/items"))
            XCTAssertTrue(e.until(10) { allow.isEnabled }, "every row was on screen")
            let stock = button(e, "approval-tile-apps/stock"), again = button(e, "approval-note")
            e.wsScrollTo(stock)
            stock.tap()
            XCTAssertTrue(e.until(10) { again.exists && again.label == "It couldn't be read for these tiles. Try again" }, "the foot says that it couldn't be read, as the press that asks again")
            XCTAssertFalse(allow.isEnabled, "nothing is allowed that wasn't read")
            e.shot("severalapprove-10-read-again-\(mode)")
            let why = e.element("approval-problem")
            e.wsScrollTo(why)
            XCTAssertTrue(why.label.contains("the workspace is restarting"), "xbind's words")
            again.tap()
            XCTAssertTrue(e.until(10) { !again.exists && allow.isEnabled }, "read, and armed again")
            XCTAssertEqual(heading.label, "Start an agent on 5 tiles?")
            e.app.terminate()
        }
    }

    /// Six tiles, one unticked: held until all were seen, read again, started on five.
    @MainActor
    func test01DemoSixTiles() throws {
        for mode in ["light", "dark"] {
            let e = try launch(mode)
            // its row in Needs you says how many, and offers no Start of its own
            XCTAssertFalse(button(e, "inbox-allow:rq_six").exists)
            e.wsInbox("inbox-request:rq_six")
            let heading = e.element("approval-heading")
            e.expect(heading, 30, "its sheet")
            XCTAssertEqual(heading.label, "Start an agent on 6 tiles?")
            let allow = button(e, "approval-allow"), note = e.element("approval-note")
            XCTAssertEqual(allow.label, "Start signed out", "two of them are not only the person's: the saved sign-in waits for their trust")
            let first = e.element("approval-tile-apps/orders"), shop = button(e, "approval-tile-apps/shop"), stock = button(e, "approval-tile-apps/stock")
            e.expect(first, 10, "the tile it starts in")
            XCTAssertTrue(first.label.contains("starts here") && !button(e, "approval-tile-apps/orders").exists, "it has no tick: \(first.label)")
            XCTAssertTrue(shop.isSelected && shop.label.contains("it creates orders") && shop.label.contains("bob and carol can change it"), shop.label)
            e.shot("severalapprove-01-six-\(mode)")
            // the whole of it has to be on screen: nothing is allowed before
            if note.exists, note.label == "Scroll to the last tile to allow it" { XCTAssertFalse(allow.isEnabled) }
            let last = button(e, "approval-tile-lib/items")
            e.wsScrollTo(last)
            XCTAssertTrue(e.until(10) { allow.isEnabled }, "every row was on screen: \(note.exists ? note.label : "")")
            XCTAssertTrue(stock.label.contains("an agent works there now"), stock.label)
            e.shot("severalapprove-02-six-end-\(mode)")
            // one left out: read again for the five, and xbin says so after the brief
            e.wsScrollTo(stock)
            stock.tap()
            XCTAssertTrue(e.until(10) { !stock.isSelected && heading.label == "Start an agent on 5 tiles?" }, heading.label)
            XCTAssertTrue(e.until(10) { allow.isEnabled }, "armed again")
            // put away and opened again: it stays out
            button(e, "approval-later").tap()
            XCTAssertTrue(e.until(10) { !heading.exists }, "decided later")
            e.goHome()
            e.wsInbox("inbox-request:rq_six")
            XCTAssertTrue(e.until(20) { heading.exists && heading.label == "Start an agent on 5 tiles?" }, "still five: \(heading.exists ? heading.label : "none")")
            e.wsScrollTo(stock)
            XCTAssertFalse(stock.isSelected, "what was taken out stays out")
            e.wsScrollTo(last)
            XCTAssertTrue(e.containing("Internet").exists || !e.containing("No internet").exists, "the network it gets")
            XCTAssertTrue(e.until(10) { allow.isEnabled }, "every row was on screen again")
            // which home: the fresh one is ready, trusting is the person's own
            let fresh = button(e, "approval-home-fresh"), trust = button(e, "approval-home-trust")
            e.wsScrollTo(trust)
            XCTAssertTrue(fresh.isSelected && !trust.isSelected && trust.label.hasPrefix("Trust these 2 tiles"), trust.label)
            let people = e.app.descendants(matching: .any).matching(identifier: "approval-trust-person")
            XCTAssertEqual((0..<people.count).map { people.element(boundBy: $0).label },
                           ["bob (Bob B.): Shop", "carol (Carol C.): Shop, Leads", "org sales: Leads", "dave: Leads", "erin (before): Leads"], "each person once, with what they can change")
            e.shot("severalapprove-03-home-\(mode)")
            XCTAssertEqual(allow.label, "Start signed out", "without the trust its sign-in doesn't go in")
            trust.tap()
            XCTAssertTrue(e.until(10) { trust.isSelected && allow.label == "Start" }, "with it, it does: \(allow.label)")
            e.settled(trust)
            e.shot("severalapprove-04-trusted-\(mode)")
            let left = e.element("approval-left-out")
            e.wsScrollTo(left)
            XCTAssertTrue(left.label.contains("apps/stock"), left.label)
            e.shot("severalapprove-05-left-out-\(mode)")
            XCTAssertTrue(e.until(10) { allow.isEnabled })
            allow.tap()
            // decided: the next that waits comes — one more tile for a session it has
            XCTAssertTrue(e.until(20) { heading.exists && heading.label == "Give this agent 1 more tile?" }, heading.label)
            XCTAssertEqual(allow.label, "Send")
            XCTAssertFalse(button(e, "approval-tile-apps/shop").exists, "what it has stays")
            let new = button(e, "approval-tile-apps/reports")
            XCTAssertTrue(new.isSelected && new.label.contains("new to it"), new.label)
            XCTAssertLessThan(new.frame.minY, e.element("approval-tile-apps/orders").frame.minY, "what it is given comes first")
            e.shot("severalapprove-06-one-more-\(mode)")
            button(e, "approval-new-session").tap()
            XCTAssertTrue(e.until(10) { button(e, "approval-tile-apps/shop").exists }, "a new one has none of it yet: each has its tick")
            XCTAssertEqual(heading.label, "Start an agent on 3 tiles?")
            e.app.terminate()
        }
    }

    /// A plan's line on several: each tile a row, and one tick for the line.
    @MainActor
    func test02DemoPlanLine() throws {
        let e = try launch("dark")
        e.wsInbox("inbox-changeset:pl_several")
        e.expect(e.element("changeset-heading"), 30, "the plan")
        let row = e.element("approval-tile-lib/items")
        e.wsScrollTo(row)
        XCTAssertTrue(row.label.contains("the shared order type lives there"), row.label)
        XCTAssertFalse(button(e, "approval-tile-lib/items").exists, "no tick of its own")
        XCTAssertTrue(button(e, "changeset-tick-2").isSelected)
        e.shot("severalapprove-07-plan-dark")
        let apply = button(e, "changeset-allow")
        XCTAssertTrue(e.until(10) { apply.isEnabled })
        apply.tap()
        XCTAssertTrue(e.until(20) { !e.element("changeset-heading").exists || e.containing("applied").exists }, "applied")
    }

    /// At the largest text and on an iPad the rows stay whole.
    @MainActor
    func test03DemoLargestText() throws {
        let once = try launch("light") // (signed in at the ordinary size)
        once.app.terminate()
        let e = try E2E(self)
        e.wsDemo("several")
        e.app.launchArguments += ["-XbinAppearance", "light", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsInbox("inbox-request:rq_six")
        e.expect(e.element("approval-heading"), 30, "its sheet")
        e.shot("severalapprove-08-largest-light")
        let allow = button(e, "approval-allow")
        XCTAssertFalse(allow.isEnabled, "most rows are below: nothing is allowed yet")
        for t in ["apps/invoices", "apps/shop", "apps/stock", "crm/leads", "lib/items"] { e.wsScrollTo(button(e, "approval-tile-\(t)")) }
        e.shot("severalapprove-09-largest-rows-light")
        for _ in 0..<6 where !allow.isEnabled { e.app.swipeUp(velocity: .slow) }
        XCTAssertTrue(e.until(10) { allow.isEnabled }, "every row was on screen")
    }
}
