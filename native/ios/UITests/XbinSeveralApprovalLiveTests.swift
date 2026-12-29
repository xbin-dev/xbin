import XCTest

/// A tile agent's start on several tiles, asked for by the person's
/// workspace agent and decided in the app, against the e2e xbind
/// (`XBIN_E2E_WSAGENT=1`: isolated, the model scripted by the message's `ws:`
/// line, the coding agent the scripted one): its row in Needs you, the
/// sheet, one tile unticked, the tiles trusted, the session on those left;
/// then one more tile for it, and its end.
///
/// Screenshots: `severallive-NN-<what>-<light|dark>.png`.
final class XbinSeveralApprovalLiveTests: XCTestCase {
    static let first = "apps/wide", phone = "apps/phone", welcome = "apps/welcome", things = "apps/things", report = "apps/report"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    @MainActor
    private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    @MainActor
    private func review(_ e: E2E, _ ref: String) {
        e.goHome()
        let needs = e.app.buttons["Needs you"]
        e.expect(needs, 60, "Home's Needs you row")
        XCTAssertTrue(e.wsHittable(needs))
        needs.tap()
        let open = button(e, "inbox-request:\(ref)")
        e.expect(open, 30, "its row")
        XCTAssertEqual(open.label, "Review…")
        XCTAssertFalse(button(e, "inbox-allow:\(ref)").exists, "no Start on the row: each tile is a row of the sheet")
        e.wsScrollTo(open)
    }

    @MainActor
    func test01LiveStartMoreAndEnd() async throws {
        let e = try E2E(self), s = e.server
        let mode = e.isPad ? "light" : "dark" // (each look on one of them)
        let run = try await s.wsPrepare("E2E several \(mode)")
        for t in [Self.first, Self.phone, Self.welcome, Self.things, Self.report] {
            for x in try await s.several(on: t) { await s.end(x.id) }
            for x in try await s.sessions(cwd: t) { await s.end(x.id) }
        }
        // another person can change one of them: whose code it is, is asked
        _ = try? await s.send("POST", "/api/xbin/users", json: ["id": "e2e-bob", "name": "Bob B."])
        _ = try await s.send("PUT", "/api/xbin/access", json: ["tile": Self.phone, "kind": "user", "id": "e2e-bob", "level": "terminal"])
        addTeardownBlock {
            _ = try? await s.send("PUT", "/api/xbin/access", json: ["tile": Self.phone, "kind": "user", "id": "e2e-bob", "level": ""])
            _ = try? await s.send("DELETE", "/api/xbin/users/e2e-bob")
            for x in (try? await s.several(on: Self.first)) ?? [] { await s.end(x.id) }
            for x in (try? await s.sessions(cwd: Self.things)) ?? [] { await s.end(x.id) }
        }
        // another agent at work on one
        let other = try await s.startAgent(cwd: Self.things)
        try await s.prompt(other, "stall here")

        let ref = try await s.wsFileSeveral(run, goal: "A line in each: fakeacp-steps: \(XbinSeveralTilesTests.work([Self.first, Self.phone, Self.welcome]))", tiles: [
            (Self.first, "it starts the family"), (Self.phone, "it reads the notes"), (Self.welcome, "it links to them"), (Self.things, "it lists them")])
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
        review(e, ref)
        XCTAssertEqual(e.app.descendants(matching: .any).matching(identifier: "inbox-title:\(ref)").firstMatch.label, "Start an agent on 4 tiles")
        e.shot("severallive-01-needs-you-\(mode)")
        button(e, "inbox-request:\(ref)").tap()

        let heading = e.element("approval-heading"), allow = button(e, "approval-allow")
        e.expect(heading, 30, "the sheet")
        XCTAssertEqual(heading.label, "Start an agent on 4 tiles?")
        XCTAssertTrue(e.element("approval-tile-\(Self.first)").label.contains("starts here"))
        let phone = button(e, "approval-tile-\(Self.phone)"), things = button(e, "approval-tile-\(Self.things)")
        XCTAssertTrue(phone.label.contains("e2e-bob can change it") && phone.label.contains("it reads the notes"), phone.label)
        XCTAssertTrue(things.label.contains("an agent works there now"), things.label)
        e.shot("severallive-02-sheet-\(mode)")
        things.tap()
        XCTAssertTrue(e.until(15) { heading.label == "Start an agent on 3 tiles?" }, "read again for the three left: \(heading.label)")
        let trust = button(e, "approval-home-trust")
        e.wsScrollTo(trust)
        XCTAssertTrue(e.until(15) { trust.isEnabled }, "trusting is armed like Allow")
        trust.tap()
        XCTAssertTrue(e.until(5) { trust.isSelected })
        e.shot("severallive-03-trusted-\(mode)")
        e.wsScrollTo(e.element("approval-left-out"))
        XCTAssertTrue(e.element("approval-left-out").label.contains(Self.things), "xbin's line about the one left out")
        e.shot("severallive-04-left-out-\(mode)")
        XCTAssertTrue(e.until(15) { allow.isEnabled }, "armed: \(allow.label)")
        allow.tap()
        XCTAssertTrue(e.until(30) { !heading.exists }, "decided")
        let three = [Self.first, Self.phone, Self.welcome]
        await e.eventually("a session on the three", timeout: 60) { try await s.several(on: Self.first).map(\.tiles) == [three] }
        let started = try await s.several(on: Self.first).first?.id
        let id = try XCTUnwrap(started)
        let homes = try await s.homes(on: Self.first)
        XCTAssertEqual(homes, ["own"], "trusted: the person's own home")
        let ended = try await s.waitForTurnEnd(id, timeout: 60)
        XCTAssertTrue(ended, "it did its work, asking nobody")

        // the conversation's card opens it; it is a session as any
        e.goHome()
        e.wsOpen()
        let card = button(e, "agent-session-open:\(id)")
        e.wsRevealInTranscript(card)
        XCTAssertTrue(e.element("agent-session:\(id)").exists && e.containing(" and 2 more").exists, "the card names its tiles")
        e.shot("severallive-05-card-\(mode)")
        card.tap()
        e.expect(button(e, "session-tiles"), 30, "the session")
        XCTAssertEqual(button(e, "session-tiles").label, "3 tiles")
        e.shot("severallive-06-session-\(mode)")

        // "also the report": one more tile for the session it has
        let more = try await s.wsFileSeveral(run, goal: "The report too: fakeacp-steps: \(XbinSeveralTilesTests.work([Self.report]))", tiles: [
            (Self.first, "it starts the family"), (Self.phone, "it reads the notes"), (Self.welcome, "it links to them"), (Self.report, "it counts them")])
        // (the conversation is still up, over the session: what waits is docked in it)
        let dock = button(e, "agent-dock-review:\(more)")
        e.expect(dock, 30, "docked in the conversation")
        XCTAssertEqual(dock.label, "Review: Give an agent 1 more tile")
        e.shot("severallive-06b-docked-\(mode)")
        dock.tap()
        e.expect(heading, 30, "its sheet")
        XCTAssertEqual(heading.label, "Give this agent 1 more tile?")
        XCTAssertFalse(phone.exists, "what it has stays")
        XCTAssertTrue(button(e, "approval-tile-\(Self.report)").isSelected)
        e.shot("severallive-07-one-more-\(mode)")
        XCTAssertEqual(allow.label, "Send")
        for _ in 0..<6 where !allow.isEnabled { e.app.swipeUp(velocity: .slow) }
        XCTAssertTrue(e.until(15) { allow.isEnabled })
        allow.tap()
        await e.eventually("the session on four, in the old one's place", timeout: 90) {
            let now = try await s.several(on: Self.first)
            return now.count == 1 && now[0].tiles == [Self.first, Self.phone, Self.report, Self.welcome] && now[0].id != id
        }

        let now = try await s.several(on: Self.first).first?.id
        let last = try XCTUnwrap(now)
        let done = try await s.waitForTurnEnd(last, timeout: 60)
        XCTAssertTrue(done, "the brief went to it")
        await s.end(last)
        await s.end(other)
    }

    /// The workspace agent asks to end one the person started: its line says it is on several.
    @MainActor
    func test02LiveEnd() async throws {
        let e = try E2E(self), s = e.server
        let mode = e.isPad ? "light" : "dark" // (each look on one of them)
        let run = try await s.wsPrepare("E2E several end")
        for x in try await s.several(on: Self.first) { await s.end(x.id) }
        let id = try await s.startSeveral([Self.first, Self.phone, Self.welcome])
        let ref = try await s.wsFileEnd(run, [id])
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
        review(e, ref)
        let title = e.app.descendants(matching: .any).matching(identifier: "inbox-title:\(ref)").firstMatch.label
        XCTAssertTrue(title.hasPrefix("End your ") && title.hasSuffix(" session on 3 tiles"), title)
        button(e, "inbox-request:\(ref)").tap()
        let line = button(e, "approval-end-\(id)"), allow = button(e, "approval-allow")
        e.expect(line, 30, "its line")
        XCTAssertTrue(line.label.contains("\(Self.first) and 2 more"), line.label)
        e.shot("severallive-08-end-\(mode)")
        XCTAssertTrue(e.until(15) { allow.isEnabled })
        allow.tap()
        await e.eventually("ended", timeout: 60) { try await s.several(on: Self.first).isEmpty }
    }
}

extension E2EServer {
    /// The agent writes one brief for `tiles`, the first first, and its
    /// start is asked for with the scripted coding agent: the request's id.
    func wsFileSeveral(_ run: Int, goal: String, tiles: [(tile: String, why: String)]) async throws -> String {
        func pending() async throws -> Set<String> {
            let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
            return Set((cards["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "session" && ($0["state"] as? String) == "pending" }.compactMap { $0["ref"] as? String })
        }
        let before = try await pending()
        let args = String(decoding: try JSONSerialization.data(withJSONObject: ["goal": goal, "done_when": "each says so", "tiles": tiles.map { ["tile": $0.tile, "why": $0.why] }],
                                                               options: [.sortedKeys, .withoutEscapingSlashes]), as: UTF8.self)
        try await wsSay(run, "One tile agent for these.", script: "tile_agent_brief \(args)")
        let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
        let brief = try XCTUnwrap((cards["briefs"] as? [[String: Any]] ?? []).compactMap { $0["id"] as? Int }.max(), "the brief's id")
        _ = try await wsCall("PUT", "/ws/sessions/\(run)/briefs/\(brief)", json: ["harness": "fake"])
        // (the agent's own start: it goes on in a session it has on fewer of them, where the brief's button starts anew)
        try await wsSay(run, "Go.", script: "tile_agent_start {\"brief\": \(brief)}")
        for _ in 0..<60 {
            if let id = try await pending().subtracting(before).first { return id }
            try await Task.sleep(for: .milliseconds(500))
        }
        throw Failure(description: "no start on several tiles was asked for")
    }
}
