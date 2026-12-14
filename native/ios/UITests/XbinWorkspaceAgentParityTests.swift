#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The workspace agent's native view level with its web page of v0.3.95
/// (D324), end to end on the e2e xbind with a workspace agent
/// (`XBIN_E2E_WSAGENT=1`, as XbinWorkspaceAgentTests): the scripted model
/// (hack/fakeopenai's phrasebook) and the scripted coding agent.
///
/// - test01: a conversation compacted by the person's /compact (the
///   agent's own route, as the view's command sends it): the summarised
///   turns stay in the conversation (D322 — drawn `muted`; before, the view
///   showed them not), the compaction's line says why ("because you
///   asked", D332) and the web's second sentence, the connection line the
///   context (in use of the budget, the window and its source),
///   "Show the summary" folds the summary under it; the composer's "/" shows
///   xbin's commands, and /help is drawn here, nothing sent to the model.
///   Light and dark: `parity-<light|dark>-NN-<what>.png`.
/// - test02: a tile agent at work (a start the person allows; its coding
///   agent's script sleeps through its one step): the bar's
///   control ("1 needs you" or "1 working"), its sheet with the agent's card
///   and Show in conversation, which brings the conversation back to the
///   card. Light and dark: `parity-<light|dark>-NN-<what>.png`.
/// - test03: the app's own cards in a summarised turn (`muted` on `request`
///   rev 3 and `session` rev 2): a note's change allowed and a tile agent's
///   start allowed, then the person's asks and their /compact — the decided
///   request and the tile agent's card are drawn as quietly as the rows
///   around them. Light and dark: `parity-<light|dark>-2N-<what>.png`.
final class XbinWorkspaceAgentParityTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    static let line = "Your agent now works from a summary of the dimmed turns above."
    static let ask = "What tiles do I have?"

    @MainActor
    func test01SummarisedTurnsAndCommands() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let run = try await server.wsPrepare("E2E summarised")
        for _ in 0..<4 { try await server.wsSay(run, Self.ask) }
        try await Self.compact(server, run)
        let shown = try await server.wsCall("GET", "/runs/\(run)/view?compacted=1")["messages"] as? [[String: Any]] ?? []
        let asked = shown.filter { ($0["role"] as? String) == "user" && ($0["content"] as? String) == Self.ask }
        XCTAssertEqual(asked.count, 4, "the view holds every turn, the summarised ones flagged")
        XCTAssertTrue(asked.contains { ($0["compacted"] as? Bool) == true }, "some of them summarised")

        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ what: String) {
                n += 1
                e.shot(String(format: "parity-%@-%02d-%@", mode, n, what))
            }
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            // the line: why (D332: a person's /compact — "because you asked"), then the web's second sentence
            let line = e.containing(Self.line)
            e.expect(line, 90, "the compaction's line")
            XCTAssertTrue(line.label.hasPrefix("Earlier turns were summarised because you asked."), "its first sentence says why: \(line.label)")
            // the context beside the model on the connection line (D332): in use of the budget, the window and its source
            let context = e.containing("tokens in use of a")
            e.expect(context, 30, "the connection line's context")
            XCTAssertTrue(context.label.contains("as its provider lists it"), "the window and where xbin has it from: \(context.label)")
            shot("context")
            // the summary the agent works from, folded under it
            let show = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Show the summary")).firstMatch
            e.expect(show, 30, "Show the summary")
            show.tap()
            e.expect(e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Hide the summary")).firstMatch, 15, "Hide the summary")
            shot("summary-open")
            // every asking turn is in the conversation — the summarised ones too (before D324 the view showed them not:
            // one of the four). Counted as the conversation is read up, each by its place in the conversation's content:
            // a lazy list holds only some of them at a time on a small screen (a closed iPhone Duo held three).
            let asks = e.app.staticTexts.matching(NSPredicate(format: "label == %@", Self.ask))
            let conversation = Self.conversation(e, around: line)
            let content = conversation.children(matching: .other).firstMatch
            var seen = Set<Int>()
            func note() {
                let top = content.frame.minY
                for a in asks.allElementsBoundByIndex where a.exists { seen.insert(Int((a.frame.minY - top).rounded())) }
            }
            _ = e.until(20) { asks.count >= 1 }
            note()
            // read up to them: flicks on the conversation itself (a drag at the sheet's own top would move the sheet),
            // until the person's first ask is on screen
            for _ in 0..<10 {
                if asks.element(boundBy: 0).isHittable, asks.element(boundBy: 0).frame.minY > conversation.frame.minY { break }
                conversation.swipeDown(velocity: .slow)
                _ = e.until(1) { false }
                note()
            }
            XCTAssertGreaterThanOrEqual(seen.count, 4, "the summarised turns are in the conversation: \(seen.count) of 4")
            XCTAssertTrue(asks.element(boundBy: 0).isHittable, "the first, summarised turn is on screen")
            shot("summarised-turns")

            // the composer's "/": xbin's own commands; /help drawn here, nothing sent
            let before = try await server.wsMessageCount(run)
            let box = e.wsComposer
            e.expect(box, 30, "the composer")
            box.tap()
            box.typeText("/")
            e.expect(e.element("/compact"), 15, "xbin's commands in the palette")
            XCTAssertTrue(e.element("/help").exists && e.element("/clear").exists && e.element("/stop").exists && e.element("/model").exists)
            shot("slash-menu")
            box.typeText("help")
            e.tapAfterTyping(e.app.buttons["Send"])
            e.expect(e.containing("Commands here"), 20, "/help drawn in the conversation")
            XCTAssertTrue(e.containing("sent as it is").exists, "…with how a line is sent as it is")
            shot("help")
            let after = try await server.wsMessageCount(run)
            XCTAssertEqual(after, before, "nothing went to the model")
            e.app.terminate()
        }
    }

    @MainActor
    func test02TileAgentsControl() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let run = try await server.wsPrepare("E2E tile agents")
        addTeardownBlock { try await server.wsEndTileAgents() } // its tile agent goes with the test, passed or not
        // a brief whose coding agent sleeps through its one step: it works (or, in a mode that asks, waits for its person)
        try await server.wsSay(run, "Start a tile agent in apps/note to fakeacp-steps: sleep 300")
        let cards = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
        let brief = try XCTUnwrap((cards["briefs"] as? [[String: Any]] ?? []).last?["id"] as? Int, "the brief's id")
        _ = try await server.wsCall("PUT", "/ws/sessions/\(run)/briefs/\(brief)", json: ["harness": "fake", "goal": "fakeacp-steps: sleep 300"])
        _ = try await server.wsCall("POST", "/ws/sessions/\(run)/briefs/\(brief)/start", json: [:])
        let after = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
        let ref = try XCTUnwrap((after["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "session" && ($0["state"] as? String) == "pending" }
            .compactMap { $0["ref"] as? String }.last, "the start's request")
        // the person allows it (their own session, as the app's sheet sends it: XbinWorkspaceAgentTests test05 drives the sheet)
        try await server.wsApprove(ref)
        var session = ""
        let deadline = Date().addingTimeInterval(60)
        while Date() < deadline, session.isEmpty {
            session = try await server.sessions(cwd: "apps/note").first { $0.kind == "agent" }?.id ?? ""
            if session.isEmpty { try await Task.sleep(for: .milliseconds(500)) }
        }
        XCTAssertFalse(session.isEmpty, "the tile agent runs on apps/note")

        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ what: String) {
                n += 1
                e.shot(String(format: "parity-%@-%02d-%@", mode, 10 + n, what))
            }
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            // the bar's control: what waits first, then what works
            // (by its whole words: the agent's own bar button says "Workspace agent, working · 1 tile agent" too)
            let control = e.app.buttons.matching(NSPredicate(format: "label == %@ OR label == %@", "1 needs you", "1 working")).firstMatch
            e.expect(control, 90, "the bar's control for the session's tile agents")
            XCTAssertTrue(["1 needs you", "1 working"].contains(control.label), "it says what waits or works: \(control.label)")
            let card = e.app.descendants(matching: .any).matching(identifier: "agent-session:\(session)").firstMatch
            e.expect(card, 60, "the tile agent's card in the conversation")
            shot("control-and-card")
            control.tap()
            let title = e.app.staticTexts["Tile agents of this session"]
            e.expect(title, 30, "its sheet")
            let showIn = e.app.buttons["Show in conversation"]
            e.expect(showIn, 15, "Show in conversation")
            XCTAssertTrue(e.app.buttons.matching(NSPredicate(format: "label == %@ OR label == %@", "Open", "Answer")).firstMatch.exists, "Open, or Answer when it waits")
            shot("tile-agents")
            showIn.tap()
            XCTAssertTrue(e.until(15) { !title.exists }, "the sheet goes")
            XCTAssertTrue(e.until(20) { card.exists && card.isHittable }, "the conversation shows its card")
            shot("shown-in-conversation")
            e.app.terminate()
        }
    }

    /// The conversation's scroll view: the one holding `element` (found
    /// once, by where it is — a lazy list drops a row from the tree as it
    /// scrolls out).
    @MainActor
    static func conversation(_ e: E2E, around element: XCUIElement) -> XCUIElement {
        let f = element.frame
        let at = e.app.scrollViews.allElementsBoundByIndex.lastIndex { $0.frame.contains(CGPoint(x: f.midX, y: f.midY)) } ?? 0
        return e.app.scrollViews.element(boundBy: at)
    }

    /// The person's /compact, as the view's command sends it (the agent's
    /// own route), and its step in the journal.
    @MainActor
    static func compact(_ server: E2EServer, _ run: Int) async throws {
        _ = try await server.wsCall("POST", "/runs/\(run)/compact", json: [:])
        let deadline = Date().addingTimeInterval(90)
        var compacted = false
        while Date() < deadline, !compacted {
            let steps = try await server.wsCall("GET", "/runs/\(run)/view?compacted=1")["steps"] as? [[String: Any]] ?? []
            compacted = steps.contains { ($0["kind"] as? String) == "compaction" }
            if !compacted { try await Task.sleep(for: .milliseconds(500)) }
        }
        XCTAssertTrue(compacted, "the conversation was compacted")
    }

    @MainActor
    func test03SummarisedCardsAreQuiet() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        let run = try await server.wsPrepare("E2E quiet cards")
        // its tile agent finishes its brief and stays, idle: ended with the test, passed or not (left alive, it was
        // "1 tile agent" in the Home row of a later class's test)
        addTeardownBlock { try await server.wsEndTileAgents() }
        // the turns a compaction will fold: a note's change, allowed; a tile agent's start, allowed (the fake answers its brief)
        let done = try await server.wsFileNoteRequest(run, note: "Lunch moved to 12:30")
        try await server.wsApprove(done)
        // a tile agent whose brief runs one command and ends its turn (a mode that doesn't ask: it never waits for
        // the person — one that waits keeps the tail and is never quiet), allowed, finished
        let goal = "fakeacp-steps: echo quiet"
        try await server.wsSay(run, "Start a tile agent in apps/note to \(goal)")
        let cards = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
        let brief = try XCTUnwrap((cards["briefs"] as? [[String: Any]] ?? []).last?["id"] as? Int, "the brief's id")
        _ = try await server.wsCall("PUT", "/ws/sessions/\(run)/briefs/\(brief)", json: ["harness": "fake", "goal": goal])
        _ = try await server.wsCall("POST", "/ws/sessions/\(run)/briefs/\(brief)/start", json: [:])
        let filed = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
        let start = try XCTUnwrap((filed["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "session" && ($0["state"] as? String) == "pending" }
            .compactMap { $0["ref"] as? String }.last, "the start's request")
        try await server.wsApprove(start)
        var session = ""
        var finished = false
        let deadline = Date().addingTimeInterval(90)
        while Date() < deadline, !finished {
            let agents = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")["agents"] as? [[String: Any]] ?? []
            if let a = agents.last {
                session = a["session"] as? String ?? session
                finished = !session.isEmpty && (a["status"] as? String) == "idle" && (a["waits"] as? Bool) != true
            }
            if !finished { try await Task.sleep(for: .milliseconds(500)) }
        }
        XCTAssertTrue(finished, "the tile agent ran its brief on apps/note and finished (\(session))")
        for _ in 0..<4 { try await server.wsSay(run, Self.ask) }
        try await Self.compact(server, run)

        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ what: String) {
                n += 1
                e.shot(String(format: "parity-%@-%02d-%@", mode, 20 + n, what))
            }
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            e.expect(e.containing(Self.line), 90, "the compaction's line")
            let request = e.app.descendants(matching: .any).matching(identifier: "agent-request:\(done)").firstMatch
            let card = e.app.descendants(matching: .any).matching(identifier: "agent-session:\(session)").firstMatch
            shot("opened")
            // read up to them: flicks down on the conversation itself (the view loads the summarised pages as the
            // reader nears its top) until both are on screen — never one more: at its top a pull lowers the sheet
            let conversation = Self.conversation(e, around: e.containing(Self.line))
            let first = e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Set the note in apps/note")).firstMatch
            for _ in 0..<16 {
                if request.exists, request.isHittable, card.exists, card.isHittable { break }
                // its first message on screen: the top is reached, and a pull there lowers the sheet
                if first.exists, first.isHittable, first.frame.minY > conversation.frame.minY { break }
                conversation.swipeDown(velocity: .slow)
                _ = e.until(1) { false }
            }
            if !(request.exists && request.isHittable) {
                print("xbin-e2e: quiet cards not reached:\n\(e.app.debugDescription)")
                shot("not-reached")
            }
            XCTAssertTrue(request.exists && request.isHittable, "the decided request of the summarised turn is on screen")
            XCTAssertFalse(e.app.buttons["agent-review:\(done)"].exists, "decided: nothing to review")
            shot("quiet-cards")
            // …and down to the tile agent's card of the same summarised turn, wholly above the message box
            let box = e.wsComposer
            let whole = { card.exists && card.isHittable && (!box.exists || card.frame.maxY <= box.frame.minY - 4) }
            for _ in 0..<8 where !whole() {
                if card.exists, !card.frame.isEmpty, box.exists, card.frame.maxY > box.frame.minY {
                    // (just under the box: a short drag, not a flick past it)
                    let from = conversation.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6))
                    from.press(forDuration: 0.05, thenDragTo: conversation.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.4)))
                } else {
                    conversation.swipeUp(velocity: .slow)
                }
                _ = e.until(1) { false }
            }
            XCTAssertTrue(card.exists && card.isHittable, "the finished tile agent's card of the summarised turn is on screen")
            shot("quiet-tile-agent")
            e.app.terminate()
        }
    }
}
