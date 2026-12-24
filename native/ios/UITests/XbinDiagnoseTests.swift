#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// "Diagnose context" in the app (D355) and the capture switch (D354),
/// against the e2e xbind (its fake agent: a session xbind serves no model
/// requests for, so the debugger draws its event log — "as xbind saw it
/// over ACP"):
/// - test01: a tile agent session's tab menu opens the debugger on that
///   session — on an iPhone its compact sheet first, "Open the full
///   debugger" one tap further; on an iPad the web debugger at once, on
///   `/xbin/trace#s=<session>` — and Done leaves it, back where it was;
/// - test02: the agent screen's ⋯ has the same entry; a past session's
///   screen (read-only) has it too, on `#h=`;
/// - test03: Settings → Coding agents: the switch is on by default; off
///   offers "Delete them" (which deletes, said in the web's words) or "Keep
///   them"; on again removes the key; an admin's workspace switch sets the
///   connector's sessions.keep — each checked on the server;
/// - test04 (with the workspace agent, XBIN_E2E_WSAGENT=1): the agent menu's
///   Diagnose context opens the agent's own page in debug mode on the
///   conversation on screen, and Done leaves it;
/// - test05: an agent template's conversation row (apps/agent, its native
///   view) carries Diagnose context in its menu: a canvas of its own page
///   in debug mode, which keeps the fragment (`#debug&trace=<run>`) and
///   fills the screen; Back leaves it.
/// Shots: `diag-NN-<what>.png`.
final class XbinDiagnoseTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func launch() throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }

    @MainActor private var pad: Bool {
        #if canImport(UIKit)
        return UIDevice.current.userInterfaceIdiom == .pad
        #else
        return false
        #endif
    }

    /// The entry, in whatever menu is open.
    /// The newest agent message's line with the transcript at its end: its Copy takes a tap (it says Copied), then
    /// its ⋯ opens with Why? — the Why? item, the menu open. Each by the element's own tap, at its centre.
    @MainActor static func newestLineActs(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let mores = e.app.buttons.matching(NSPredicate(format: "label == %@", "Message actions"))
        e.expect(mores.firstMatch, 30, "the agent message's ⋯", file: file, line: line)
        let more = mores.allElementsBoundByIndex.max { $0.frame.minY < $1.frame.minY } ?? mores.firstMatch
        let at = more.frame
        let copy = e.app.buttons.matching(identifier: "copy-markdown").allElementsBoundByIndex
            .first { abs($0.frame.midY - at.midY) < 4 && $0.frame.maxX <= at.minX + 1 }
        XCTAssertNotNil(copy, "the newest answer's Copy beside its ⋯ \(at)", file: file, line: line)
        copy?.tap()
        XCTAssertTrue(e.until(2) { e.app.buttons["Copied"].exists }, "the newest answer's Copy takes its tap: \(copy?.frame ?? .zero)",
                      file: file, line: line)
        // (Copied for 1.5 s: the line as it was before the ⋯)
        _ = e.until(3) { !e.app.buttons["Copied"].exists }
        more.tap()
        let why = e.app.buttons["Why?"]
        XCTAssertTrue(why.waitForExistence(timeout: 10), "Why? in the newest answer's ⋯ \(at)", file: file, line: line)
        return why
    }

    @MainActor private func tapDiagnose(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let item = e.app.buttons["Diagnose context"]
        XCTAssertTrue(item.waitForExistence(timeout: 10), "Diagnose context in the menu", file: file, line: line)
        item.tap()
    }

    /// The debugger is up: on an iPhone the compact sheet, then the full one
    /// a tap further; on an iPad the full one. Then Done, and it is gone.
    @MainActor private func throughDebugger(_ e: E2E, shot name: String, file: StaticString = #filePath, line: UInt = #line) {
        if !pad {
            let full = e.app.buttons.matching(identifier: "trace-open-full").firstMatch
            XCTAssertTrue(full.waitForExistence(timeout: 20), "the compact sheet's Open the full debugger", file: file, line: line)
            // the sheet says what xbind holds of it: for the fake agent, nothing but its event log
            let said = e.first(of: [any(e, "trace-failed"), any(e, "trace-truth")], timeout: 30)
            XCTAssertNotNil(said, "the sheet says what xbind holds", file: file, line: line)
            e.shot("diag-\(name)-sheet")
            full.tap()
        }
        let done = e.app.buttons.matching(identifier: "trace-done").firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 20), "the full debugger's Done", file: file, line: line)
        XCTAssertTrue(any(e, "trace-web").waitForExistence(timeout: 20), "the debugger's web view", file: file, line: line)
        // the page itself, signed in: through the web ticket's "Continue as …" (one tap, as every xbind page the app
        // opens; a web view that kept the session from an earlier test goes straight on), then xbind's /xbin/trace —
        // its own controls inside the web view (web/trace/app-head.js: the bar's search, its close, the tree's
        // toggle; the page has no heading of its own), never the app bar's title
        let web = e.app.webViews.firstMatch
        let proceed = web.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Continue as")).firstMatch
        let page = web.descendants(matching: .any).matching(NSPredicate(format: "label == %@ OR label == %@ OR label == %@",
            "Search the requests", "Close the debugger", "Show or hide the runs and sessions")).firstMatch
        let seen = e.first(of: [proceed, page], timeout: 45)
        if seen == nil { e.shot("diag-\(name)-neither") }
        XCTAssertNotNil(seen, "the web ticket's page or the debugger", file: file, line: line)
        if seen == 0 {
            e.shot("diag-\(name)-continue")
            proceed.tap()
        }
        let loaded = page.waitForExistence(timeout: 45)
        _ = e.until(loaded ? 3 : 0) { false } // the debugger draws its event log
        e.shot("diag-\(name)-full")
        XCTAssertTrue(loaded, "the debugger's page loaded, signed in", file: file, line: line)
        XCTAssertFalse(web.secureTextFields.firstMatch.exists, "no password form", file: file, line: line)
        done.tap()
        XCTAssertTrue(e.until(10) { !done.exists }, "Done leaves the debugger", file: file, line: line)
    }

    /// D355: a tab's long press → Diagnose context.
    @MainActor
    func test01TabMenuOpensTheDebugger() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        addTeardownBlock { for x in (try? await s.sessions(cwd: Self.tile)) ?? [] where x.provider == "fake" { await s.end(x.id) } }
        let e = try launch()
        e.newSession(Self.tile, "Agent")
        await e.eventually("a fake agent session on \(Self.tile)", timeout: 60) {
            try await s.sessions(cwd: Self.tile).contains { $0.provider == "fake" }
        }
        let tab = e.sessionTabs.matching(NSPredicate(format: "label CONTAINS %@", "agent")).firstMatch
        XCTAssertTrue(tab.waitForExistence(timeout: 30), "the agent's tab")
        tab.press(forDuration: 1.2)
        e.shot("diag-01-tab-menu")
        tapDiagnose(e)
        throughDebugger(e, shot: "02-tab")
        XCTAssertTrue(tab.waitForExistence(timeout: 10), "back on the sessions screen, the tab still there")
    }

    /// D355: the agent screen's ⋯, live and past.
    @MainActor
    func test02AgentScreenMenu() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        addTeardownBlock { for x in (try? await s.sessions(cwd: Self.tile)) ?? [] where x.provider == "fake" { await s.end(x.id) } }
        let e = try launch()
        e.newSession(Self.tile, "Agent")
        await e.eventually("a fake agent session", timeout: 60) { try await s.sessions(cwd: Self.tile).contains { $0.provider == "fake" } }
        let composer = e.element("Message the agent", in: e.app.textViews)
        XCTAssertTrue(composer.waitForExistence(timeout: 60), "its composer")
        let more = e.app.buttons.matching(NSPredicate(format: "label == %@ OR identifier == %@", "More", "ellipsis.circle")).firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20), "the agent's ⋯")
        more.tap()
        tapDiagnose(e)
        throughDebugger(e, shot: "03-agent-menu")
        // the session ends: its tab is a past one, read-only, and its ⋯ still diagnoses it (#h=) — prompted first, as
        // xbind keeps no history of a session never prompted (term/history.go saveHistory: "nothing worth keeping")
        for x in try await s.sessions(cwd: Self.tile) where x.provider == "fake" {
            _ = try await s.send("POST", "/api/xbin/term/sessions/\(x.id)/prompt", json: ["text": "hello"])
        }
        _ = e.until(2) { false } // its turn begins (a prompted session counts a turn)
        for x in try await s.sessions(cwd: Self.tile) where x.provider == "fake" { await s.end(x.id) }
        let tab = e.sessionTabs.matching(NSPredicate(format: "label CONTAINS %@", "ended")).firstMatch
        XCTAssertTrue(tab.waitForExistence(timeout: 30), "the tab says the session ended")
        tab.press(forDuration: 1.2)
        tapDiagnose(e)
        throughDebugger(e, shot: "04-ended")
    }

    /// D354: the capture switch and its delete offer; the admin's switch.
    @MainActor
    func test03CaptureSwitch() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let prefs = { () async throws -> [String: Any] in
            (try JSONSerialization.jsonObject(with: try await s.send("GET", "/api/xbin/agent/prefs")) as? [String: Any]) ?? [:]
        }
        let config = { () async throws -> [String: Any] in
            (try JSONSerialization.jsonObject(with: try await s.send("GET", "/api/xbin/llm/config")) as? [String: Any]) ?? [:]
        }
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["keepRequests": NSNull()])
        let wsKeep = ((try? await config())?["sessions"] as? [String: Any])?["keep"] as? Bool
        addTeardownBlock {
            _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["keepRequests": NSNull()])
            if let wsKeep { _ = try? await s.send("PUT", "/api/xbin/llm/config", json: ["sessions": ["keep": wsKeep]]) }
        }
        let e = try launch()
        let settings = e.app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30))
        settings.tap()
        let row = e.app.buttons.matching(identifier: "settings-coding-agents").firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 20))
        row.tap()
        let sw = e.app.switches.matching(identifier: "keep-requests").firstMatch
        // a Form's rows past the fold are not in the tree until scrolled to: the page is its bar's title
        XCTAssertTrue(e.app.navigationBars["Coding agents"].waitForExistence(timeout: 30), "the page")
        // (in reach inside the list: an iPad's Settings is a card whose edge clips a row the window calls hittable)
        XCTAssertTrue(e.revealInList(sw), "the capture switch, in reach in the list")
        XCTAssertTrue(e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "About Keep my agent sessions")).firstMatch.exists, "what it keeps, on demand")
        if wsKeep == false {
            XCTAssertFalse(sw.isEnabled, "the workspace keeps none: off, and it says why")
        } else {
            XCTAssertEqual(sw.value as? String, "1", "on by default, preselected")
            e.shot("diag-05-keep-on")
            sw.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
            await e.eventually("keepRequests false on the server", timeout: 15) { try await prefs()["keepRequests"] as? Bool == false }
            let del = e.app.buttons.matching(identifier: "keep-requests-delete").firstMatch
            let keep = e.app.buttons.matching(identifier: "keep-requests-leave").firstMatch
            XCTAssertTrue(del.waitForExistence(timeout: 10) && keep.exists, "off offers Delete them or Keep them")
            XCTAssertEqual(del.label, "Delete them")
            XCTAssertEqual(keep.label, "Keep them")
            e.shot("diag-06-keep-off-offer")
            del.tap()
            let said = any(e, "keep-requests-said")
            XCTAssertTrue(said.waitForExistence(timeout: 15), "what the delete came to")
            XCTAssertEqual(said.label, "Deleted")
            XCTAssertFalse(del.exists, "the offer goes")
            e.shot("diag-07-keep-deleted")
            sw.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
            await e.eventually("keepRequests back to the default", timeout: 15) {
                let k = try await prefs()["keepRequests"]
                return k == nil || k is NSNull || (k as? Bool) == true
            }
        }
        // the admin's switch (the e2e account is a workspace admin): on a phone and in an iPad's card alike — in reach
        // inside the card's own list, never over the window's list behind it (A3, 2026-12-17)
        let ws = e.app.switches.matching(identifier: "keep-requests-workspace").firstMatch
        if wsKeep != nil {
            XCTAssertTrue(e.revealInList(ws), "the workspace's switch, in reach in the card's list")
            let before = ws.value as? String
            ws.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
            let want = before != "1"
            _ = e.until(1) { false }
            e.shot("diag-08-keep-workspace")
            await e.eventually("sessions.keep \(want) on the server", timeout: 15) {
                ((try await config())["sessions"] as? [String: Any])?["keep"] as? Bool == want
            }
        }
    }

    /// D355: the workspace agent's menu.
    @MainActor
    func test04WorkspaceAgentMenu() async throws {
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
        let e = try E2E(self)
        _ = try await e.server.wsPrepare("E2E diagnose")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()
        let menu = e.app.buttons.matching(identifier: "agent-chrome-menu").firstMatch
        e.expect(menu, 30, "the agent's menu")
        // the view tells the chrome which conversation is on screen once it drew it
        XCTAssertTrue(e.containing("E2E diagnose").waitForExistence(timeout: 30), "the agent on the prepared conversation")
        var found = false
        for _ in 0..<10 {
            menu.tap()
            if e.app.buttons["Diagnose context"].waitForExistence(timeout: 3) { found = true; break }
            // the menu closes on a tap inside the sheet (above it the sheet would go)
            e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)).tap()
            _ = e.until(2) { false }
        }
        if !found { menu.tap(); _ = e.until(1) { false }; e.shot("diag-09-menu-no-item") }
        // (the agent's conversations are its partition's runs, ids from 2^40 up: an app that bounded a run id at
        // Int32 never offered the item — A1, 2026-12-17)
        XCTAssertTrue(found, "Diagnose context in the menu")
        e.shot("diag-09-menu")
        e.app.buttons["Diagnose context"].tap()
        let done = e.app.buttons.matching(identifier: "trace-done").firstMatch
        XCTAssertTrue(done.waitForExistence(timeout: 20), "the full debugger over the agent")
        XCTAssertTrue(any(e, "trace-web").waitForExistence(timeout: 20))
        _ = e.until(8) { false } // the page draws
        e.shot("diag-10-menu-debugger")
        done.tap()
        XCTAssertTrue(e.until(10) { !done.exists }, "Done leaves it")
        XCTAssertTrue(menu.waitForExistence(timeout: 10), "back on the agent")
    }

    /// D355: the agent template's own entry (native/convs.js, native/debug.js), in the app's canvas.
    @MainActor
    func test05TemplateConversationRow() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let run = try await e.server.ask("hello", title: "E2E diagnose row")
        try await e.server.waitForAnswer(run, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let row = e.agentRow("E2E diagnose row")
        e.backToList(row) // (a relaunch restores the screen it was left on)
        e.expect(row, 60, "the conversation's row")
        row.press(forDuration: 1.2)
        let item = e.app.buttons["Diagnose context"]
        XCTAssertTrue(item.waitForExistence(timeout: 10), "the row's menu carries Diagnose context (the app draws canvas rev 2)")
        e.shot("diag-11-row-menu")
        item.tap()
        // the canvas: the instance's own page in debug mode, at the conversation's run — the fragment kept
        let web = e.app.webViews.firstMatch
        XCTAssertTrue(web.waitForExistence(timeout: 30), "the debugger's canvas")
        XCTAssertTrue(e.until(60) { e.app.webViews.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "run \(run)")).count > 0
                                    || e.app.webViews.staticTexts.matching(NSPredicate(format: "label CONTAINS %@", "E2E diagnose row")).count > 0 },
                      "the debugger is on this conversation (the fragment reached the page)")
        let win = e.app.windows.firstMatch.frame, f = web.frame
        XCTAssertTrue(f.height > win.height * 0.6 && f.width > win.width * 0.9, "the canvas fills the screen: \(f) in \(win)")
        e.shot("diag-12-row-debugger")
        // an iPhone's Back; on an iPad the debugger has the whole width and, opened from the list, nothing under it to go
        // Back to: the sidebar's button asks for the list, and the debugger goes (native/main.js)
        let sidebar = e.app.buttons.matching(NSPredicate(format: "identifier == %@ OR label == %@", "ToggleSidebar", "Show Sidebar")).firstMatch
        let back = e.navBack(timeout: pad ? 3 : 10) ?? (pad && sidebar.waitForExistence(timeout: 5) ? sidebar : nil)
        XCTAssertNotNil(back, "Back (or an iPad's sidebar button) leaves the debugger")
        back?.tap()
        XCTAssertTrue(e.until(10) { e.app.webViews.count == 0 }, "the debugger left")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "back on the list")
    }

    /// D356: "Why?" on a tile agent session's message: xbind's analyses for tile sessions (stage B). The e2e's fake
    /// agent keeps no model requests, so the sheet says plainly, in the refusal's own words, that it can't be asked
    /// (an iPad opens the full debugger at its Why view at once).
    @MainActor
    func test07TileSessionWhy() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        addTeardownBlock { for x in (try? await s.sessions(cwd: Self.tile)) ?? [] where x.provider == "fake" { await s.end(x.id) } }
        let e = try launch()
        e.newSession(Self.tile, "Agent")
        await e.eventually("a fake agent session", timeout: 60) { try await s.sessions(cwd: Self.tile).contains { $0.provider == "fake" } }
        for x in try await s.sessions(cwd: Self.tile) where x.provider == "fake" {
            _ = try await s.send("POST", "/api/xbin/term/sessions/\(x.id)/prompt", json: ["text": "why test"])
        }
        let why = e.app.buttons.matching(identifier: "agent-why").firstMatch
        e.expect(why, 60, "Why? under the agent's answer")
        e.shot("diag-16-session-why-button")
        why.tap()
        if pad {
            throughDebugger(e, shot: "17-session-why")
            return
        }
        let refused = any(e, "trace-why-refused")
        XCTAssertTrue(refused.waitForExistence(timeout: 30), "Why? says it can't be asked here")
        e.shot("diag-17-session-why-sheet")
        XCTAssertTrue(refused.label.hasPrefix("Analyses are not served for this trajectory"), "in the refusal's own words: \(refused.label)")
        XCTAssertFalse(e.app.buttons.matching(identifier: "trace-why-ask").firstMatch.exists, "nothing to start")
        let full = e.app.buttons.matching(identifier: "trace-open-full").firstMatch
        XCTAssertTrue(full.exists, "the full debugger one tap further")
        e.app.swipeDown(velocity: .fast)
        XCTAssertTrue(e.until(10) { !refused.exists }, "the sheet goes")
    }

    /// D366, D364: the full debugger is the web kit in a web view — its new controls work by touch: the token axis's
    /// Taller and Shorter (the height's Fit turns into its zoom and back), the width's Zoom in and Zoom out and Fit;
    /// a call selected by a tap shows its request, whose "Show Pretty" opens its pop-up, scrolls and closes.
    @MainActor
    func test09DebuggerByTouch() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let run = try await e.server.ask("hello", title: "E2E touch")
        try await e.server.waitForAnswer(run, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let row = e.agentRow("E2E touch")
        e.backToList(row) // (a relaunch restores the screen it was left on)
        e.expect(row, 60, "the conversation's row")
        row.press(forDuration: 1.2)
        let item = e.app.buttons["Diagnose context"]
        XCTAssertTrue(item.waitForExistence(timeout: 10), "Diagnose context in the row's menu")
        item.tap()
        let web = e.app.webViews.firstMatch
        XCTAssertTrue(web.waitForExistence(timeout: 30), "the debugger")
        let taller = web.buttons["Taller"], shorter = web.buttons["Shorter"]
        XCTAssertTrue(taller.waitForExistence(timeout: 60), "the token axis's Height controls (Taller)")
        XCTAssertTrue(shorter.exists && web.buttons["Zoom in"].exists && web.buttons["Zoom out"].exists, "Shorter, and the Width controls")
        e.shot("diag-21-touch-graph")
        // (the e2e's trajectory is one call of 100 tokens: the height zooms no further than 256 tokens over the lane —
        // graph.js kvMax — so Taller has nothing to show here; the taps reach the bar: Zoom in, Zoom out, Log, Linear)
        taller.tap()
        web.buttons["Zoom in"].tap()
        web.buttons["Zoom out"].tap()
        let log = web.buttons["Log"]
        if log.exists {
            log.tap()
            XCTAssertTrue(e.until(10) { (web.buttons["Log"].value as? String ?? "").contains("1") || web.buttons["Log"].isSelected }, "a tap on the bar's Log reaches it (\(String(describing: web.buttons["Log"].value)))")
            web.buttons["Linear"].tap()
        }
        e.shot("diag-22-touch-zoomed")
        // a call: tapped in the graph, its request shown; Show Pretty opens, scrolls, closes
        let pretty = web.buttons["Show Pretty"]
        if !pretty.waitForExistence(timeout: 5) {
            // the request's first part, opened by a tap: its block carries Show Pretty
            let part = web.staticTexts["base prompt"]
            if part.waitForExistence(timeout: 10) { part.tap() }
        }
        if pretty.waitForExistence(timeout: 15) {
            pretty.tap()
            let close = web.buttons["Close"]
            XCTAssertTrue(close.waitForExistence(timeout: 10), "the Show Pretty pop-up opens")
            e.shot("diag-23-touch-pretty")
            web.swipeUp()
            close.tap()
            XCTAssertTrue(e.until(10) { !web.buttons["Close"].exists || !web.buttons["Close"].isHittable }, "it closes by a tap")
        } else {
            e.shot("diag-23-touch-no-pretty")
            XCTFail("no Show Pretty reached by touch on the selected call")
        }
    }

    /// D365, D366: "Why?" on the WORKSPACE agent's answer gets an answer — its analysis runs under the
    /// conversation's own agent session (refused, 403 xbin_llm_policy, before this batch), on its model alone; the
    /// scripted model's analyst answers with claims citing the request. The element is shown with the question
    /// ("About message …"), and no failure is drawn.
    @MainActor
    func test08WorkspaceAgentWhy() async throws {
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
        let e = try E2E(self)
        let run = try await e.server.wsPrepare("E2E ws why")
        // two answers: on an iPad's dock with one, and on a phone's with two, the newest answer's Copy and ⋯ took no
        // tap — its selectable words reached up over their line (2026-12-21)
        try await e.server.wsSay(run, "Look at the map for me.", script: "workspace_map", timeout: 180)
        try await e.server.wsSay(run, "And once more.", script: "workspace_map", timeout: 180)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()
        XCTAssertTrue(e.containing("E2E ws why").waitForExistence(timeout: 30), "the agent on the prepared conversation")
        let why = Self.newestLineActs(e)
        e.shot("diag-18-ws-why-item")
        why.tap()
        // the template's own Why (native/why.js) or the conversation's debugger at its Why view (the web kit)
        let ask = e.app.buttons["Ask"]
        let askWeb = e.app.webViews.buttons["Ask why"]
        let which = e.first(of: [ask, askWeb], timeout: 120)
        e.shot("diag-19-ws-why-offer")
        XCTAssertNotNil(which, "the offer: Ask, the conversation's model and the budget said first")
        // (the template's own Why says "About this message", the debugger's "About message …")
        let about = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "About")).firstMatch
        XCTAssertTrue(about.waitForExistence(timeout: 20), "the element it is about, with the question")
        if which == 1 {
            let q = e.app.webViews.textViews.firstMatch
            if q.exists { q.tap(); q.typeText("Why did it look at the map?") }
            askWeb.tap()
        } else {
            // the hittable Ask (the conversation under the sheet may hold another)
            let hit = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Ask")), timeout: 10)
            XCTAssertNotNil(hit, "a hittable Ask")
            hit?.tap()
        }
        let failed = e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@ OR label CONTAINS %@",
                                                                             "xbin_llm_policy", "It ended without an answer")).firstMatch
        let cited = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@ OR label == %@ OR label == %@",
                                                                            "Quoted from the request", "verified", "The answer")).firstMatch
        let end = e.first(of: [cited, failed], timeout: 240)
        e.shot("diag-20-ws-why-answer")
        XCTAssertEqual(end, 0, "the analyst answered (claims citing the request), not the failed state: \(failed.exists ? failed.label : "")")
        XCTAssertFalse(failed.exists, "no failure drawn")
    }

    /// D356: "Why?" on an agent message of a template conversation (native/why.js): the offer's model and budget
    /// before starting, then it runs on the instance's analyst and ends — answered, or failed in its own words (the
    /// e2e's fake model writes no analysis) — and Back leaves it.
    @MainActor
    func test06TemplateMessageWhy() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let run = try await e.server.ask("hello", title: "E2E why")
        try await e.server.waitForAnswer(run, "Hello from the fake model.")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let row = e.agentRow("E2E why")
        e.backToList(row) // (a relaunch restores the screen it was left on)
        e.expect(row, 60, "the conversation's row")
        row.tap()
        e.expect(e.containing("Hello from the fake model."), 30, "the conversation")
        // the agent's message: its Copy beside a ⋯ that now holds Why? (the person's has its Copy alone) — each takes
        // its tap
        let why = Self.newestLineActs(e)
        e.shot("diag-13-message-why-item")
        why.tap()
        let ask = e.app.buttons["Ask"]
        let budget = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Asking why: up to ")).firstMatch
        let refused = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@ OR label BEGINSWITH %@",
                                                             "Analyses are not served", "You may read this trajectory")).firstMatch
        let first = e.first(of: [ask, refused], timeout: 30)
        e.shot("diag-14-message-why-offer")
        XCTAssertEqual(first, 0, "the offer: Ask, with the model and the budget said first")
        XCTAssertTrue(budget.exists, "the budget before starting")
        XCTAssertTrue(e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Model: ")).firstMatch.exists, "the model the offer names first")
        ask.tap()
        // it ends: the answer's claims, or the end in the web's words
        let answered = e.app.staticTexts["The answer"]
        let ended = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@ OR label == %@", "The answer ", "It wrote nothing.")).firstMatch
        let end = e.first(of: [answered, ended], timeout: 240)
        e.shot("diag-15-message-why-end")
        XCTAssertNotNil(end, "the analysis ended and said so")
        let back = e.navBack(timeout: 10)
        XCTAssertNotNil(back, "Back leaves Why?")
        back?.tap()
        XCTAssertTrue(e.containing("Hello from the fake model.").waitForExistence(timeout: 20), "back on the conversation")
    }
}
