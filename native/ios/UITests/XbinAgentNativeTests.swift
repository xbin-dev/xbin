#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The agent template's native view (D190) end to end: the e2e xbind's
/// apps/agent — a copy of the agent builtin template answering through
/// apps/llm-gw from hack/fakeopenai's scripted model (e2e-xbind.sh; it is
/// left out, and these tests skip, where xbind has no gocryptfs) — in the
/// app. The model's script is chosen by words of the last message: `hello`
/// → "Hello from the fake model.", `quick` → "Quick answer.", `delegate` →
/// a subagent "counter" answering "one, two, three" → "The helper
/// counted.", `long N` → N units, "done: N units".
///
/// - test01: the view opens on Chats, the first of its places (D424); a
///   conversation opens pushed over it — over the bar of tabs too — and Back
///   returns to the list (an iPhone); on an iPad
///   the list stays beside it and the sidebar button hides and shows it.
/// - test02: a deep link `…/c/apps/agent#c=<id>` opens [list, chat] from a
///   cold start, and a second link reaches the running view.
/// - test03: New chat → the caret is in the box → a first message → the
///   conversation takes the new chat screen's place (Back goes to the list,
///   not to New chat).
/// - test04: a subagent's line opens it pushed over its parent, Back
///   returns to the parent; the place Automations → a schedule →
///   its run, pushed, and Back returns to the schedule.
/// - test05: the button back to the end of a long conversation when news
///   arrives while the reader is up the transcript.
/// - test08: a `confirm` on a pushed screen (the conversation's Delete)
///   asks over that screen.
/// - test09: a sheet's dismissal over a pushed conversation keeps it.
/// - test12: on an iPad a left-edge swipe on the detail column's pushed
///   screen (a subagent over its parent) goes back to the parent — not the
///   split's own swipe revealing the list, not the panel closing (#74).
/// - test13: on an iPad's column root (nothing to pop) with the list hidden
///   the same swipe is the split's own again: it shows the list, the tile's
///   panel stays (#74 made it close the panel).
/// - test06Gallery: the screens above in light and dark,
///   `agent-<light|dark>-NN-<screen>.png`.
///
/// Every test starts from an empty agent: the e2e account's conversations
/// and schedules are deleted first. The list itself — what its rows say and
/// do, the places, the search — is XbinAgentChatsTests'.
final class XbinAgentNativeTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    func test01ListThenChatAndBack() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("hello", title: "E2E hello")
        try await e.server.waitForAnswer(id, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let row = e.agentRow("E2E hello")
        e.backToList(row)
        e.expect(row, 60, "the native view opens on the conversation list")
        XCTAssertTrue(e.app.buttons["New chat"].exists, "…with New chat in its bar")
        if !e.isPad {
            e.expectBarTitle("Agent", "the tile's name in a phone's bar")
            e.expectBarTitle("Chats", "the place's, over its list")
        }
        e.shot("agent-01-list")

        row.tap()
        let answer = e.said("Hello from the fake model.")
        e.expect(answer, 30, "the conversation opens")
        e.shot("agent-02-chat")
        e.expectBarTitle("E2E hello", "the conversation's title in the bar")
        // (once: it is a button that opens the details, whose words the bar lists again as a text)
        let titles = e.app.buttons.matching(NSPredicate(format: "identifier == 'screen-title' AND label == 'E2E hello'"))
        XCTAssertTrue(e.until(10) { titles.count == 1 }, "…once, beside the list too: \(titles.count)")
        if e.isPad {
            XCTAssertTrue(e.until(10) { row.isHittable }, "an iPad keeps the list beside the conversation")
            e.toggleSidebar(hides: row)
            e.shot("agent-03-detail-only")
            e.toggleSidebar(shows: row)
        } else {
            XCTAssertTrue(e.covered(row), "a phone pushes the conversation over the list")
            XCTAssertFalse(e.app.tabBars.firstMatch.exists && e.app.tabBars.firstMatch.isHittable, "…and over the bar of tabs: it has the whole screen")
            e.tapNavBack(listShows: row, "Back returns to the list")
            XCTAssertFalse(answer.exists, "…and the conversation is gone")
            XCTAssertTrue(e.backButton.exists, "the tile's panel is still in front")
            e.shot("agent-03-list-again")
        }
    }

    @MainActor
    func test02DeepLinks() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let first = try await e.server.ask("hello", title: "E2E linked")
        try await e.server.waitForAnswer(first, "Hello from the fake model.")
        let second = try await e.server.ask("quick", title: "E2E second link")
        try await e.server.waitForAnswer(second, "Quick answer.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()

        // a cold start with the link (XCUIApplication.open relaunches)
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(first)")!)
        let answer = e.said("Hello from the fake model.")
        e.expect(answer, 60, "the linked conversation")
        e.shot("agent-04-deep-link")
        let row = e.agentRow("E2E linked")
        if e.isPad {
            XCTAssertTrue(e.until(10) { row.isHittable }, "an iPad shows the list beside it")
        } else {
            XCTAssertTrue(e.covered(row), "a phone shows it over the list")
            e.tapNavBack(listShows: row, "Back from a linked conversation returns to the list")
        }

        // a link while the view runs: xbn.navigate → hashchange
        e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#c=\(second)")
        let quick = e.said("Quick answer.")
        e.expect(quick, 30, "the second link's conversation")
        e.shot("agent-05-link-running")
        if !e.isPad {
            e.tapNavBack(listShows: e.agentRow("E2E second link"), "…and Back returns to the list")
        }
    }

    @MainActor
    func test03NewChat() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let newChat = e.app.buttons.matching(NSPredicate(format: "label == %@", "New chat")).firstMatch
        e.backToList(newChat)
        e.expect(newChat, 60, "the list's New chat")
        newChat.tap()
        let hi = e.containing("What do you need?")
        e.expect(hi, 20, "the new chat screen")
        if !e.isPad { e.expectBarTitle("New chat", "the new chat screen's title in a phone's bar") }
        e.shot("agent-06-new-chat")
        let input = e.composer("Ask anything…")
        XCTAssertTrue(input.exists, "the new chat's composer")
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the caret is in the box: nothing to tap first")
        input.tap()
        input.typeText("quick")
        e.tapAfterTyping(e.app.buttons["Send"])
        let answer = e.said("Quick answer.")
        e.expect(answer, 60, "the first message started a conversation that answers")
        XCTAssertTrue(e.until(10) { !hi.exists }, "…in the new chat screen's place")
        let started = Date()
        let working = e.containing("Working")
        let settled = e.until(45) { !working.exists }
        print("xbin-e2e: the started conversation settled \(settled) after \(Date().timeIntervalSince(started)) s")
        XCTAssertTrue(settled, "the started conversation settles (its Working… goes)")
        XCTAssertFalse(e.until(2) { e.app.buttons["transcript-jump"].exists }, "no way back to the end at the end of a conversation just started")
        e.shot("agent-07-new-chat-started")
        // (the agent titles it from the message: "Titled quick" from the fake model)
        var title = ""
        await e.eventually("the conversation on the server", timeout: 20) {
            title = try await e.server.conversations().compactMap(\.title).first { $0.contains("quick") } ?? ""
            return !title.isEmpty
        }
        if !e.isPad {
            let row = e.agentRow(title)
            e.tapNavBack(listShows: row, "Back from the started conversation goes to the list")
            XCTAssertFalse(hi.exists, "…not to New chat")
        }
    }

    /// The composer's keyboard can be put away (#30): Hide keyboard over
    /// it, the draft kept.
    @MainActor
    func test10HideKeyboard() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let newChat = e.app.buttons.matching(NSPredicate(format: "label == %@", "New chat")).firstMatch
        e.backToList(newChat)
        e.expect(newChat, 60, "the list's New chat")
        newChat.tap()
        let input = e.composer("Ask anything…")
        XCTAssertTrue(input.exists, "the new chat's composer")
        input.tap()
        input.typeText("a draft")
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the composer brings the keyboard up")
        let hide = e.app.buttons.matching(identifier: "keyboard-hide").firstMatch
        XCTAssertTrue(hide.waitForExistence(timeout: 10), "Hide keyboard over the keyboard")
        e.shot("keyboard-02-composer-hide-button")
        hide.tap()
        XCTAssertTrue(e.until(10) { !e.app.keyboards.firstMatch.exists }, "Hide keyboard puts it away")
        XCTAssertTrue(e.containing("a draft").exists || (input.value as? String)?.contains("a draft") == true, "…the draft kept")
        // (it is kept on the device too: the next test's new chat would open with it)
        let box = e.app.textViews.firstMatch
        box.tap()
        box.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 12))
        _ = e.until(2) { false }
    }

    @MainActor
    func test04SubagentAndAutomationRun() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let parent = try await e.server.ask("delegate", title: "E2E delegate")
        try await e.server.waitForAnswer(parent, "The helper counted.")
        let schedule = try await e.server.schedule(name: "E2E digest", goal: "quick")
        try await e.server.trigger(schedule)
        await e.eventually("the schedule's run answered", timeout: 30) {
            try await e.server.automationRuns(schedule).count == 1
        }
        e.launch()
        e.ensureWorkspace()
        e.goHome()

        // the subagent, opened from its line, over its parent
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(parent)")!)
        let counted = e.said("The helper counted.")
        e.expect(counted, 60, "the parent conversation")
        let open = e.agentKid("counter")
        XCTAssertTrue(e.containing("one, two, three").waitForExistence(timeout: 20), "its answer in its line")
        e.shot("agent-08-subagent-line")
        open.tap()
        XCTAssertTrue(e.until(30) { !(counted.exists && counted.isHittable) }, "pushed over its parent")
        let child = e.containing("one, two, three")
        e.expect(child, 30, "the subagent's conversation")
        e.shot("agent-09-subagent")
        e.tapNavBack(listShows: counted, "Back from the subagent returns to its parent")

        // the place Automations → the schedule → its run
        if !e.isPad { e.tapNavBack(listShows: e.agentRow("E2E delegate"), "Back to the list") }
        e.agentMenu("Automations")
        let item = e.agentRow("E2E digest")
        e.expect(item, 30, "the Automations screen lists the schedule")
        e.shot("agent-10-automations")
        item.tap()
        let run = e.agentRow("Quick answer") // (its runs share its name: each is what it came to)
        e.expect(run, 30, "the schedule's runs")
        run.tap()
        let answer = e.said("Quick answer.")
        e.expect(answer, 30, "the run's conversation, pushed")
        e.shot("agent-11-automation-run")
        e.tapNavBack(listShows: run, "Back from the run returns to the schedule")
    }

    /// D208 (#41, #49): a report the agent rendered (`html report`: the
    /// fake model writes report.html and renders it) is a reader — on an
    /// iPhone pushed over the conversation and filling the screen, on an
    /// iPad beside the conversation, half each, with a Close that brings the
    /// list back. − / + zoom it in place.
    @MainActor
    func test11ReportReader() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("html report", title: "E2E report")
        try await e.server.waitForAnswer(id, "Report rendered.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        let answer = e.said("Report rendered.")
        let page = e.app.webViews.firstMatch
        // a render under a minute old opens by itself; else its card opens it
        if !page.waitForExistence(timeout: 20) {
            e.expect(answer, 30, "the conversation")
            let made = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "report.html")).firstMatch
            e.expect(made, 20, "what the turn made, under its work")
            made.tap()
        }
        e.expect(page, 30, "the report")
        XCTAssertTrue(page.staticTexts["Q3 revenue"].waitForExistence(timeout: 20), "the report drawn")
        let window = e.app.windows.firstMatch.frame
        e.shot(e.isPad ? "agent-17-report-halves" : "agent-17-report-reader")
        if e.isPad {
            XCTAssertTrue(e.until(10) { answer.exists && answer.isHittable }, "the conversation beside the report")
            let ratio = page.frame.width / window.width
            XCTAssertTrue(ratio > 0.35 && ratio < 0.6, "half each (\(page.frame.width) of \(window.width))")
            // D213: the bar between them drags to any ratio — each side
            // keeps 280 pt
            e.dragHalves(report: page, beside: answer, shots: "agent-17")
        } else {
            XCTAssertTrue(page.frame.height > window.height * 0.6, "the report fills the screen (\(page.frame.height) of \(window.height))")
        }
        let zoomIn = e.app.buttons["Zoom in"]
        e.expect(zoomIn, 10, "− / + in the bottom bar")
        zoomIn.tap()
        zoomIn.tap()
        e.expect(e.app.buttons["125%"], 10, "zoomed to 125 %")
        e.shot(e.isPad ? "agent-18-report-halves-zoomed" : "agent-18-report-reader-zoomed")
        // a link to one of the run's files (its render step's links, D207):
        // the share sheet for the file, under its own name
        let link = page.links["The figures"]
        e.expect(link, 10, "the report's link to figures.csv")
        link.tap()
        let sheet = e.app.otherElements["ActivityListView"]
        let copy = e.app.buttons.matching(NSPredicate(format: "label == %@ OR label == %@", "Copy", "Save to Files")).firstMatch
        XCTAssertTrue(e.until(20) { sheet.exists || copy.exists }, "the share sheet for figures.csv")
        // named after the file (an iPad's sheet drops the extension: "figures"),
        // a moment after the sheet itself on an iPad (it failed once, 2026-11-01)
        let named = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "figures")).firstMatch
        XCTAssertTrue(e.until(10) { named.exists }, "…named after the file")
        e.shot(e.isPad ? "agent-19-report-share-pad" : "agent-19-report-share")
        let close = e.app.buttons.matching(NSPredicate(format: "label == %@ OR identifier == %@", "Close", "header.closeButton")).firstMatch
        if close.exists { close.tap() } else { e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.1)).tap() }
        XCTAssertTrue(e.until(10) { !(sheet.exists || copy.exists) }, "the share sheet closes")
        if e.isPad {
            let close = e.app.buttons["Close"]
            e.expect(close, 10, "the report's Close")
            close.tap()
            let row = e.agentRow("E2E report")
            XCTAssertTrue(e.until(15) { row.exists && row.isHittable }, "Close brings the list back beside the conversation")
            XCTAssertFalse(page.exists, "…and the report is gone")
            e.shot("agent-20-report-closed")
        } else {
            e.tapNavBack(listShows: answer, "Back from the report returns to the conversation")
        }
    }

    @MainActor
    func test05JumpToLatest() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("paras 40", title: "E2E long")
        try await e.server.waitForAnswer(id, "Paragraph 40 of the answer", timeout: 120)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        e.expect(e.containing("Paragraph 40 of the answer"), 60, "the long conversation's end")
        // up the transcript, then news from the server
        for _ in 0..<4 { e.drag(by: e.app.windows.firstMatch.frame.height * 0.5) }
        _ = e.until(1) { false }
        try await e.server.message(id, "quick")
        let pill = e.app.buttons["transcript-jump"]
        e.expect(pill, 30, "a way back to the end")
        XCTAssertTrue(e.until(20) { pill.label.contains("new") }, "…that counts the news: \(pill.label)")
        e.shot("agent-12-back-to-the-end")
        pill.tap()
        let answer = e.said("Quick answer.")
        XCTAssertTrue(answer.waitForExistence(timeout: 30) && e.until(10) { answer.isHittable }, "the newest rows after the jump")
        XCTAssertTrue(pill.waitForNonExistence(timeout: 10), "it goes at the bottom")
    }

    /// An iPad (or an open Duo): the list hides behind the bar's sidebar
    /// button — the conversation goes full width —, stays hidden when a link
    /// opens another conversation and across a relaunch (the view's saved
    /// state), and comes back with the same button.
    @MainActor
    func test07SidebarStaysHidden() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let first = try await e.server.ask("hello", title: "E2E hello")
        try await e.server.waitForAnswer(first, "Hello from the fake model.")
        let second = try await e.server.ask("quick", title: "E2E second")
        try await e.server.waitForAnswer(second, "Quick answer.")
        e.launch()
        e.ensureWorkspace()
        try XCTSkipUnless(e.isPad, "the sidebar is an iPad's (a phone's list is the stack's root)")
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(first)")!)
        e.expect(e.said("Hello from the fake model."), 60, "the linked conversation")
        let row = e.agentRow("E2E second")
        XCTAssertTrue(e.until(10) { row.isHittable }, "the list beside it")
        e.toggleSidebar(hides: row)
        e.shot("agent-13-sidebar-hidden")

        e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#c=\(second)")
        e.expect(e.said("Quick answer."), 30, "a link opens another conversation")
        XCTAssertFalse(e.until(3) { row.isHittable }, "…with the list still hidden")

        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        e.expect(e.said("Quick answer."), 60, "a relaunch comes back to the conversation")
        XCTAssertFalse(e.until(3) { row.isHittable }, "…with the list still hidden")
        e.toggleSidebar(shows: row)
        e.shot("agent-14-sidebar-shown")
    }

    /// A button's `confirm` on a screen pushed over the list (a phone: the
    /// conversation is a destination of the app's stack) asks there and
    /// then: Delete among the conversation's details shows its dialog over
    /// them, and Cancel keeps it. The dialog used to be presented
    /// from the covered list — nothing showed, and it popped up over the
    /// list after Back (QA, 2026-10-08).
    @MainActor
    func test08ConfirmOnAPushedScreen() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("hello", title: "E2E confirm")
        try await e.server.waitForAnswer(id, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        let answer = e.said("Hello from the fake model.")
        e.expect(answer, 60, "the conversation")
        e.agentDetails("Delete")
        let ask = e.app.staticTexts["Delete this conversation and its history?"]
        e.expect(ask, 10, "the Delete confirmation shows over the conversation")
        e.shot("agent-15-confirm-pushed")
        // iOS 27 draws it on an iPhone as a popover (over the sheet, or the
        // bar's More) with no Cancel button: a tap outside it cancels —
        // beside it, at the screen's edge: it can stand in the middle.
        let cancel = e.app.buttons["Cancel"]
        if cancel.waitForExistence(timeout: 3) {
            cancel.tap()
        } else {
            e.app.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0)).withOffset(CGVector(dx: 8, dy: ask.frame.midY)).tap()
        }
        XCTAssertTrue(ask.waitForNonExistence(timeout: 10), "Cancel closes it")
        XCTAssertTrue(answer.exists, "…and the conversation stays")
        let ids = try await e.server.conversations().map(\.id)
        XCTAssertTrue(ids.contains(id), "nothing was deleted")
    }

    /// A sheet over a conversation pushed over the list (a phone) leaves the
    /// conversation where it was: More → Share, swiped away, and the
    /// conversation is still in front. On v0.3.69 (QA, 2026-10-08) the
    /// conversation closed under the sheet as it opened: the runtime's top
    /// level went from the split alone to a fragment of it and the sheet,
    /// the renderer drew the two differently, and the split it drew anew
    /// dropped the destination it had pushed ("split … hosted set false
    /// shown true" in the xbin-nav log) — seen once the sheet went.
    @MainActor
    func test09SheetKeepsThePushedScreen() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("hello", title: "E2E sheet")
        try await e.server.waitForAnswer(id, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        try XCTSkipIf(e.isPad, "an iPad shows the conversation beside the list, not pushed")
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        let answer = e.said("Hello from the fake model.")
        e.expect(answer, 60, "the conversation")
        e.agentMenu("Share")
        let sheet = e.containing("Who can see it")
        e.expect(sheet, 15, "the share sheet")
        // swiped away by its grabber area, as a person does
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12))
            .press(forDuration: 0.05, thenDragTo: e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.95)))
        XCTAssertTrue(sheet.waitForNonExistence(timeout: 10), "the sheet goes")
        _ = e.until(3) { false }
        e.shot("agent-16-after-sheet")
        XCTAssertTrue(answer.exists && answer.isHittable, "the conversation is still in front")
        XCTAssertTrue(e.covered(e.agentRow("E2E sheet")), "…not the list")
    }

    /// #74: a split column's nav is the renderer's, no UINavigationController — its pushed screen had no edge
    /// swipe back: the split's own swipe revealed the list with the subagent still open. The list hidden, the
    /// column reaches the screen's left edge.
    @MainActor
    func test12EdgeSwipePopsAColumnScreen() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let parent = try await e.server.ask("delegate", title: "E2E delegate")
        try await e.server.waitForAnswer(parent, "The helper counted.")
        e.launch()
        e.ensureWorkspace()
        try XCTSkipUnless(e.isPad, "a split's column (a phone's stack pops with the system's own swipe)")
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(parent)")!)
        let counted = e.said("The helper counted.")
        e.expect(counted, 60, "the parent conversation")
        let row = e.agentRow("E2E delegate")
        XCTAssertTrue(e.until(10) { row.isHittable }, "the list beside it")
        e.toggleSidebar(hides: row)
        e.agentKid("counter").tap()
        XCTAssertTrue(e.until(30) { !(counted.exists && counted.isHittable) }, "the subagent, pushed over its parent")
        e.expect(e.containing("one, two, three"), 30, "…with what it answered")
        let child = e.app.buttons.matching(NSPredicate(format: "identifier == 'screen-title' AND label BEGINSWITH 'counter'")).firstMatch
        XCTAssertTrue(child.exists, "its title over it")
        // one set of bars: the split's columns name what they show, the tile's panel bar doesn't name the tile again
        XCTAssertFalse(e.app.descendants(matching: .any).matching(identifier: "tile-bar-title").firstMatch.exists,
                       "no tile name over the columns' own bars")
        e.edgeSwipe(fromLeft: true, fraction: 0.4)
        XCTAssertTrue(e.until(10) { counted.exists && counted.isHittable }, "the swipe goes back to the parent (the panel stays)")
        // (by its title: what it answered stands in its line in the parent too)
        XCTAssertTrue(e.until(5) { !child.exists }, "…the subagent popped")
        XCTAssertFalse(row.isHittable, "…without revealing the list")
        e.shot("agent-17-edge-swipe-back")
    }

    /// #74 follow-up: on the column's root screen nothing pops, so a left-edge swipe with the list hidden stays the
    /// split's own and shows the list — #74 had the split's swipe wait for the app's, which closed the tile's panel.
    @MainActor
    func test13EdgeSwipeOnAColumnRootShowsTheList() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let id = try await e.server.ask("hello", title: "E2E root")
        try await e.server.waitForAnswer(id, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        try XCTSkipUnless(e.isPad, "a split's column (a phone has no list beside the conversation)")
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        let answer = e.said("Hello from the fake model.")
        e.expect(answer, 60, "the conversation, the column's root")
        let row = e.agentRow("E2E root")
        if !(row.exists && row.isHittable) {
            let show = e.app.buttons.matching(NSPredicate(format: "identifier == %@ OR label == %@", "ToggleSidebar", "Show Sidebar")).firstMatch
            if show.exists { show.tap() }
        }
        XCTAssertTrue(e.until(10) { row.isHittable }, "the list beside it")
        e.toggleSidebar(hides: row)
        e.edgeSwipe(fromLeft: true, fraction: 0.4)
        XCTAssertTrue(e.until(10) { row.exists && row.isHittable }, "the swipe shows the list")
        XCTAssertTrue(answer.exists, "…and the tile's panel stays open")
        e.shot("agent-18-edge-swipe-root")
    }

    /// The screens of the tests above, light and dark.
    @MainActor
    func test06Gallery() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        try await server.prepareAgent()
        let hello = try await server.ask("hello", title: "E2E hello")
        try await server.waitForAnswer(hello, "Hello from the fake model.")
        let parent = try await server.ask("delegate", title: "E2E delegate")
        try await server.waitForAnswer(parent, "The helper counted.")
        let long = try await server.ask("paras 40", title: "E2E long")
        try await server.waitForAnswer(long, "Paragraph 40 of the answer", timeout: 120)
        let schedule = try await server.schedule(name: "E2E digest", goal: "quick")
        try await server.trigger(schedule)
        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ name: String) {
                n += 1
                e.shot(String(format: "agent-%@-%02d-%@", mode, n, name))
            }
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.openAgent()
            let row = e.agentRow("E2E hello")
            e.backToList(row)
            e.expect(row, 60, "the list")
            shot(e.isPad ? "split-list" : "list")
            row.tap()
            e.expect(e.said("Hello from the fake model."), 30, "a conversation")
            shot(e.isPad ? "split-chat" : "chat-pushed")
            if e.isPad {
                e.toggleSidebar(hides: row)
                shot("sidebar-hidden")
                e.toggleSidebar(shows: row)
            }
            let newChat = e.app.buttons.matching(NSPredicate(format: "label == %@", "New chat")).firstMatch
            if !e.isPad { e.tapNavBack(listShows: row, "back to the list") }
            e.expect(newChat, 10, "New chat")
            newChat.tap()
            e.expect(e.containing("What do you need?"), 20, "the new chat screen")
            shot("new-chat")

            e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(parent)")!)
            e.expect(e.said("The helper counted."), 60, "the linked conversation")
            shot("deep-link")
            let open = e.agentKid("counter")
            shot("subagent-line")
            open.tap()
            _ = e.until(20) { !e.said("The helper counted.").isHittable }
            shot("subagent")

            e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#auto=schedule:\(schedule)")
            if e.agentRow("Quick answer").waitForExistence(timeout: 30) { shot("automation") }

            e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#c=\(long)")
            if e.containing("Paragraph 40 of the answer").waitForExistence(timeout: 30) {
                for _ in 0..<4 { e.drag(by: e.app.windows.firstMatch.frame.height * 0.5) }
                _ = e.until(1) { false }
                try await server.message(long, "quick")
                if e.app.buttons["transcript-jump"].waitForExistence(timeout: 30) { shot("back-to-the-end") }
                try await server.waitForAnswer(long, "Quick answer.")
            }
            e.app.terminate()
        }
    }
}

// MARK: - The agent's API, as the e2e account

extension E2EServer {
    struct Conversation: Decodable, Sendable {
        let id: Int
        let title: String?
    }

    struct Conversations: Decodable, Sendable {
        let items: [Conversation]
        let pinned: [Conversation]?
    }

    /// The account's conversations (GET /api/apps/agent/conversations), archived ones with `archived`.
    func conversations(archived: Bool = false) async throws -> [Conversation] {
        let d = try JSONDecoder().decode(Conversations.self, from: await send("GET", "/api/apps/agent/conversations?limit=200\(archived ? "&archived=1" : "")"))
        return d.items + (d.pinned ?? [])
    }

    /// Skips without apps/agent; else empties it for the account.
    func prepareAgent() async throws {
        guard try await components().contains("apps/agent") else {
            throw XCTSkip("the e2e xbind has no apps/agent (no gocryptfs there, or XBIN_E2E_AGENT=0: e2e-xbind.sh)")
        }
        try await resetAgent()
    }

    /// An empty agent for the account: its conversations (and their
    /// subagents) and its schedules deleted.
    func resetAgent() async throws {
        for c in try await conversations() + conversations(archived: true) {
            _ = try? await send("DELETE", "/api/apps/agent/runs/\(c.id)")
        }
        let list = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/schedules"))
        let items = (list as? [[String: Any]]) ?? ((list as? [String: Any])?["items"] as? [[String: Any]]) ?? []
        for s in items {
            if let id = s["id"] as? Int { _ = try? await send("DELETE", "/api/apps/agent/schedules/\(id)") }
        }
    }

    /// A new conversation from its first message (POST /api/apps/agent/ask); its id.
    func ask(_ text: String, title: String) async throws -> Int {
        let o = try JSONSerialization.jsonObject(with: await send("POST", "/api/apps/agent/ask", json: ["text": text, "title": title])) as? [String: Any]
        return try XCTUnwrap(o?["id"] as? Int, "the new conversation's id")
    }

    /// Another message into a conversation (POST /api/apps/agent/runs/<id>/message).
    func message(_ id: Int, _ text: String) async throws {
        _ = try await send("POST", "/api/apps/agent/runs/\(id)/message", json: ["text": text])
    }

    /// Waits until the conversation has said `text` and its turn is over.
    func waitForAnswer(_ id: Int, _ text: String, timeout: TimeInterval = 60) async throws {
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/runs/\(id)")) as? [String: Any]
            let status = (o?["run"] as? [String: Any])?["status"] as? String ?? ""
            let said = (o?["messages"] as? [[String: Any]] ?? []).contains { ($0["content"] as? String ?? "").contains(text) }
            if said, status != "running" { return }
            try await Task.sleep(for: .milliseconds(500))
        }
        throw Failure(description: "conversation \(id) did not answer \"\(text)\" within \(Int(timeout)) s")
    }

    /// A schedule of the account's (POST /api/apps/agent/schedules); its id.
    func schedule(name: String, goal: String, cron: String = "0 3 * * *") async throws -> Int {
        let o = try JSONSerialization.jsonObject(with: await send("POST", "/api/apps/agent/schedules",
                                                                  json: ["name": name, "cron": cron, "goal": goal])) as? [String: Any]
        return try XCTUnwrap(o?["id"] as? Int, "the new schedule's id")
    }

    /// Runs a schedule now (POST /api/apps/agent/schedules/<id>/trigger).
    func trigger(_ id: Int) async throws {
        _ = try await send("POST", "/api/apps/agent/schedules/\(id)/trigger")
    }

    /// A schedule's runs that answered.
    func automationRuns(_ id: Int) async throws -> [Conversation] {
        let d = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/automations/schedule/\(id)/runs")) as? [String: Any]
        let items = d?["items"] as? [[String: Any]] ?? []
        return items.filter { ($0["status"] as? String) == "idle" }.compactMap { r in
            (r["id"] as? Int).map { Conversation(id: $0, title: r["title"] as? String) }
        }
    }
}

// MARK: - Driving the agent's native view

extension E2E {
    /// Asserts `element` appears within `timeout`; on a failure the screen
    /// is kept as `fail-<n>.png` (and the tree goes to the log).
    func expect(_ element: XCUIElement, _ timeout: TimeInterval, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        if element.waitForExistence(timeout: timeout) { return }
        shot("fail-\(line)")
        print("xbin-e2e: \(what) — not there:\n\(app.debugDescription)")
        XCTFail(what, file: file, line: line)
    }

    /// `title` is in the navigation bars (`count` times, when given): a
    /// crowded bar drops its title.
    func expectBarTitle(_ title: String, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let q = app.navigationBars.staticTexts.matching(NSPredicate(format: "label == %@", title))
        let ok = until(10) { q.count > 0 }
        if !ok { print("xbin-e2e: bar titles \(q.count) × \(title):\n\(app.navigationBars.debugDescription)") }
        XCTAssertTrue(ok, "\(what) (\(q.count) in the bars)", file: file, line: line)
    }

    /// A tablet: the agent's split shows two columns.
    var isPad: Bool {
        #if canImport(UIKit)
        return UIDevice.current.userInterfaceIdiom == .pad // (the window's frame can read 0 right after a launch)
        #else
        return app.windows.firstMatch.frame.width >= 700
        #endif
    }

    /// Opens apps/agent's native view (a link: a cold start on its list).
    func openAgent() {
        app.open(URL(string: "xbin://\(server.authority)/c/apps/agent")!)
    }

    /// A row of the agent's lists (a conversation, an automation, a run):
    /// one button whose label combines its texts — its marks' words before its
    /// title ("Unread, …", "needs you, Unread, …"), what was said last after it.
    /// Never the bar's: an open conversation's title is a button that says the
    /// same, and so may the way back to it.
    func agentRow(_ title: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "NOT (identifier IN {'screen-title', 'BackButton'}) AND label MATCHES %@", "(?s)(?:(?i:unread|working|agent working|needs you), )*\(NSRegularExpression.escapedPattern(for: title)).*")).firstMatch
    }

    /// `row` is not on the screen: what was pushed over its list covers it, once
    /// the push has come to its end.
    func covered(_ row: XCUIElement) -> Bool { until(5) { !row.exists || !row.isHittable } }

    /// `text` said in the open conversation: in what it scrolls, a scroll view.
    /// A list is a collection view, and its rows say how the last thing said
    /// starts — the row as a button, and its line as a text of its own.
    func said(_ text: String) -> XCUIElement {
        app.scrollViews.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ AND elementType != %d", text, XCUIElement.ElementType.button.rawValue)).firstMatch
    }

    /// Types `words` into the search of the screen in front, and gives its
    /// field. Home, kept aside behind a tile, has one of its own ("Search
    /// tiles"), before it in the tree. A list in a tab has its search as its
    /// first row, or a button of the bar: that opens the field. `beside`: that
    /// of the screen beside an iPad's list, which has one too.
    @discardableResult
    func search(_ words: String, beside: Bool = false, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let fields = frontSearchFields
        let half = beside && isPad ? app.windows.firstMatch.frame.midX : 0
        func front(_ query: XCUIElementQuery, _ timeout: TimeInterval) -> XCUIElement? {
            var found: XCUIElement?
            _ = until(timeout) {
                found = (0..<query.count).map { query.element(boundBy: $0) }.first { self.hittableInWindow($0) && $0.frame.midX > half } // (of one that slides away XCUITest can't say, and fails)
                return found != nil
            }
            return found
        }
        var field = front(fields, 3)
        if field == nil, let way = front(app.buttons.matching(NSPredicate(format: "label == 'Search'")), 3) {
            way.tap()
            field = front(fields, 10)
        }
        guard let field else {
            shot("fail-\(line)")
            print("xbin-e2e: no search in front:\n\(app.debugDescription)")
            XCTFail("the search of the screen in front", file: file, line: line)
            return fields.firstMatch
        }
        field.tap()
        field.typeText(words)
        return field
    }

    /// The search fields but Home's.
    var frontSearchFields: XCUIElementQuery {
        app.searchFields.matching(NSPredicate(format: "NOT (label == 'Search tiles' OR placeholderValue == 'Search tiles')"))
    }

    /// The agent's places (D424): a phone's bar of tabs, a wide screen's chips.
    static let agentPlaces = ["Chats", "Projects", "Automations", "Agents"]

    /// Opens a place of the agent's view: at its first screen already, or
    /// once what is pushed over it is gone.
    func agentPlace(_ name: String, file: StaticString = #filePath, line: UInt = #line) {
        let tab = app.tabBars.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", name)).firstMatch
        let chip = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", name))
        // (the view is there once it has a way about: until then neither a tab nor a Back says anything — and the tabs of
        // the picture a device kept, which stands while the tile starts, take no tap)
        _ = until(30) { (tab.exists && tab.isHittable) || (isPad && chip.firstMatch.exists) || navBack(timeout: 0) != nil }
        for _ in 0..<5 {
            if tab.waitForExistence(timeout: 2), tab.isHittable { tab.tap(); return }
            // (asked in the window alone: of one that was scrolled out of it XCUITest can't say, and fails)
            var front: XCUIElement?
            if isPad, until(3, { front = (0..<chip.count).map { chip.element(boundBy: $0) }.first { self.hittableInWindow($0) }; return front != nil }) {
                front?.tap()
                return
            }
            // (at the largest text the chips are wider than the list: pulled along until this one is there)
            if isPad, chip.firstMatch.exists {
                let f = chip.firstMatch.frame, on = f.midX > 180
                let at = { (x: CGFloat) in self.app.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0)).withOffset(CGVector(dx: x, dy: f.midY)) }
                at(on ? 300 : 40).press(forDuration: 0.05, thenDragTo: at(on ? 40 : 300), withVelocity: .slow, thenHoldForDuration: 0.1)
                continue
            }
            guard let back = navBack(timeout: 1) else { break }
            back.tap()
        }
        print("xbin-nav no place \(name):\n\(app.debugDescription)")
        XCTFail("the agent's place \(name)", file: file, line: line)
    }

    /// Back to the conversation list (a relaunch restores the stack it
    /// left, the settings over it too), until `row` shows.
    func backToList(_ row: XCUIElement) {
        if row.waitForExistence(timeout: 10), !row.isHittable, app.navigationBars["Settings"].exists { firstHittable(app.buttons.matching(NSPredicate(format: "label == %@", "Close")), timeout: 5)?.tap() }
        for _ in 0..<5 {
            if row.waitForExistence(timeout: 10), row.isHittable { return }
            guard let back = navBack(timeout: 1) else { break }
            back.tap()
        }
        if !row.exists || !row.isHittable { agentPlace("Chats") } // (…or the place it was left on)
    }

    /// The composer by its placeholder (a text view, or a field).
    func composer(_ placeholder: String) -> XCUIElement {
        let view = element(placeholder, in: app.textViews)
        let field = element(placeholder, in: app.textFields)
        return first(of: [view, field], timeout: 20) == 1 ? field : view
    }

    /// The line of a turn's work that says `words` (D425): the line of what was done, when that was one thing.
    func agentWork(_ words: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "identifier IN {'steps', 'tool-line'} AND label CONTAINS %@", words)).firstMatch
    }

    /// A step of it, once it is open.
    func agentStep(_ words: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "identifier == 'tool-line' AND label CONTAINS %@", words)).firstMatch
    }

    /// The way into the subagent `name`, the turn's one step: beside its line,
    /// which is opened (its answer is in it).
    func agentKid(_ name: String, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let work = agentWork(name), open = app.buttons.matching(identifier: "toolcard-open").firstMatch
        expect(work, 20, "the subagent's line", file: file, line: line)
        if work.value as? String != "expanded" { work.tap() }
        expect(open, 20, "its conversation is a tap away", file: file, line: line)
        settled(open)
        return open
    }

    /// The open conversation's details (a tap on its title), and `item` in
    /// them tapped.
    func agentDetails(_ item: String? = nil, file: StaticString = #filePath, line: UInt = #line) {
        guard let title = firstHittable(app.buttons.matching(identifier: "screen-title"), timeout: 10) else { return XCTFail("the title opens the details", file: file, line: line) }
        title.tap()
        expect(app.navigationBars["Details"], 15, "the details", file: file, line: line)
        guard let item else { return }
        let entry = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", item)).firstMatch
        for _ in 0..<5 where !(entry.exists && entry.isHittable) { app.swipeUp() }
        expect(entry, 5, "\(item) among the details", file: file, line: line)
        entry.tap()
    }

    /// An item of the conversation list's More menu. The tile's own panel
    /// has a More too: the one whose menu holds `item` is the list's. A place
    /// (Automations, Projects) is not in it any more: its tab, or its chip.
    func agentMenu(_ item: String, file: StaticString = #filePath, line: UInt = #line) {
        if Self.agentPlaces.contains(item) { return agentPlace(item, file: file, line: line) }
        let entry = app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", item)).firstMatch
        let mores = app.buttons.matching(NSPredicate(format: "label == %@", "More"))
        for i in 0..<mores.count {
            let more = mores.element(boundBy: i)
            guard more.exists, more.isHittable else { continue }
            more.tap()
            if entry.waitForExistence(timeout: 3) {
                entry.tap()
                return
            }
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.04)).tap() // close that menu
        }
        XCTFail("a More menu with \(item)", file: file, line: line)
    }

    /// The split's sidebar button (an iPad) hides `list`, or shows it.
    func toggleSidebar(hides hidden: XCUIElement? = nil, shows shown: XCUIElement? = nil, file: StaticString = #filePath, line: UInt = #line) {
        let label = hidden != nil ? "Hide Sidebar" : "Show Sidebar"
        let button = app.buttons.matching(NSPredicate(format: "identifier == %@ OR label == %@", "ToggleSidebar", label)).firstMatch
        guard button.waitForExistence(timeout: 10) else {
            print("xbin-nav no sidebar button:\n\(app.debugDescription)")
            XCTFail("the split's sidebar button", file: file, line: line)
            return
        }
        button.tap()
        if let list = hidden {
            XCTAssertTrue(until(10) { !list.isHittable }, "the sidebar button hides the list", file: file, line: line)
        }
        if let list = shown {
            XCTAssertTrue(until(10) { list.isHittable }, "the sidebar button shows the list again", file: file, line: line)
        }
    }
}
