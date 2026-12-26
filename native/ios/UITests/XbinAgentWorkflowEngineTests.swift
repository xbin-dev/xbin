#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Workflows as the real xbind and the real engine say them (D411), where
/// XbinAgentWorkflowTests plays logs.
/// - test01: the agent template's native view (apps/agent, its model
///   scripted: "ws: workflow {…}" makes it call the tool, "ws: sleep …" keeps
///   an agent at work): the line in the conversation; opened, every agent;
///   one of them, its answer; back, twice; Stop, confirmed, ends it.
/// - test02: the Agent tab through xbind, the fake agent's "workflow N"
///   script (sdk/acp/acptest/flow.go): one that is done as xbind's log has
///   it, its line; then one followed as it runs.
/// - test03: the workspace agent's native view, as test01.
/// - test04: xbin Agent itself in the Agent tab (XBIN_E2E_XBIN_AGENT=1),
///   asking before changes: two agents of its workflow wait; a waiting row
///   leads to their approval, one Allow answers both, the workflow ends.
/// Each skips where the xbind's agents run no workflows.
/// Shots: `flow-real-NN-<what>.png`.
final class XbinAgentWorkflowEngineTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// Three agents that answer at once, then three that work for a few minutes (the scripted model sleeps a minute at most).
    private var script: String { script(step: "note") }

    private func script(step: String) -> String {
        """
        export const meta = { name: 'review', description: 'Review the change', phases: [{ title: 'Find' }, { title: 'Check', detail: 'refute each finding' }, { title: 'Report' }] }
        phase('Find')
        log('3 files')
        const found = await parallel(['main.go', 'router.go', 'store/migrate.go'].map((f) => () => agent('quick look at ' + f, { label: f })))
        log(found.filter(Boolean).length + ' findings')
        phase('Check')
        const r = await parallel(['The timeout is never cleared when the caller goes away', 'A second start reuses the buffer', 'An encoded slash reaches the wrong handler'].map((c) => () => agent('ws: ' + [1, 2, 3, 4].map((k) => 'sleep 55000 \\u003b\\u003b \(step) {"text":"' + c + ' ' + k + '"}').join(' \\u003b\\u003b '), { label: c })))
        return { holds: r.filter(Boolean).length }
        """
    }

    @MainActor
    func test01TheTemplatesNativeView() async throws {
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let call = String(decoding: try JSONSerialization.data(withJSONObject: ["script": script, "summary": "Review the change"], options: [.withoutEscapingSlashes]), as: UTF8.self)
        let id = try await e.server.ask("ws: workflow \(call)", title: "E2E workflow")
        guard let run = try await e.server.workflow(of: id) else { throw XCTSkip("this xbind's agent template runs no workflows") }
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        let card = e.app.buttons.matching(NSPredicate(format: "identifier == 'tool-line' AND label CONTAINS %@", "review")).firstMatch
        e.expect(card, 60, "the workflow's line in the conversation")
        for w in ["3 of 6", "Find", "Check", "Report"] { e.expect(e.containing(w), 20, "it says “\(w)”") }
        e.shot("flow-real-01-template-card")

        let open = e.app.buttons.matching(identifier: "toolcard-open").firstMatch
        XCTAssertTrue(e.until(10) { open.exists && open.isHittable }, "the card's Open")
        open.tap()
        let work = e.agentRow("The timeout is never cleared")
        e.expect(work, 20, "every agent, those at work first")
        e.shot("flow-real-02-template-all")
        let main = e.agentRow("main.go")
        e.expect(main, 10, "a finished phase's agents")
        main.tap()
        e.expect(e.containing("quick look at main.go"), 20, "what it answered")
        e.shot("flow-real-03-template-agent")
        e.navBack(timeout: 5)?.tap()
        e.expect(work, 10, "back: every agent")

        let stop = e.app.buttons.matching(NSPredicate(format: "label == %@", "Stop")).firstMatch
        XCTAssertTrue(e.until(10) { stop.exists && stop.isHittable }, "Stop in its bar")
        stop.tap()
        let sure = e.app.buttons.matching(NSPredicate(format: "label == %@", "Stop it")).firstMatch
        e.expect(sure, 10, "it asks first")
        e.shot("flow-real-04-template-stop")
        sure.tap()
        await e.eventually("the workflow is stopped on the server", timeout: 20) { (try await e.server.workflowState(run)) == "canceled" }
        e.expect(e.containing("Stopped"), 20, "…and says so here")
        e.navBack(timeout: 5)?.tap()
        e.expect(card, 10, "back: the conversation")
        e.shot("flow-real-05-template-stopped")
    }

    @MainActor
    func test02TheAgentTab() async throws {
        let e = try E2E(self)
        let id = try await e.server.startAgent(cwd: "apps/welcome")
        try await e.server.prompt(id, "workflow 14")
        let ended = try await e.server.waitForTurnEnd(id, timeout: 60)
        XCTAssertTrue(ended, "the turn ended")
        let log = String(decoding: try await e.server.send("GET", "/api/xbin/term/sessions/\(id)/events?limit=200"), as: UTF8.self)
        guard log.contains("\"workflow\":{") else {
            await e.server.end(id)
            throw XCTSkip("this xbind's log carries no workflows")
        }
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        let head = e.app.descendants(matching: .any).matching(identifier: "flow-head").firstMatch
        e.expect(head, 40, "the workflow's card, from xbind's log")
        XCTAssertEqual(head.value as? String, "collapsed", "done: its line")
        XCTAssertTrue(head.label.contains("done") && head.label.contains("14 agents"), head.label)
        e.shot("flow-real-06-tab-done")

        // one that runs, followed live; the session's Stop ends it
        try await e.server.prompt(id, "workflow stall 14")
        let heads = e.app.descendants(matching: .any).matching(identifier: "flow-head")
        XCTAssertTrue(e.until(30) { (0..<heads.count).contains { heads.element(boundBy: $0).label.contains("13 of 14 agents") } }, "the second one, as far as it gets")
        e.shot("flow-real-07-tab-running")
        await e.server.end(id)
    }

    /// The workspace agent's native view (native/ws-chat.js, native/ws.js), which draws the same card and screens.
    @MainActor
    func test03TheWorkspaceAgentsView() async throws {
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1", "no workspace agent on this xbind (XBIN_E2E_WSAGENT=1: e2e-xbind.sh)")
        let e = try E2E(self)
        let id = try await e.server.wsPrepare("E2E workflow")
        let call = String(decoding: try JSONSerialization.data(withJSONObject: ["script": script(step: "workspace_map"), "summary": "Review the change"], options: [.withoutEscapingSlashes]), as: UTF8.self)
        _ = try await e.server.wsCall("POST", "/runs/\(id)/message", json: ["text": "Review it all.\nws: workflow \(call)"])
        guard try await e.server.wsWorkflow(of: id) else { throw XCTSkip("this xbind's workspace agent runs no workflows") }
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/xbin/agent#c=\(id)")!)
        let card = e.app.buttons.matching(NSPredicate(format: "identifier == 'tool-line' AND label CONTAINS %@", "review")).firstMatch
        e.expect(card, 90, "the workflow's line in the conversation")
        e.expect(e.containing("3 of 6"), 20, "how far it is")
        e.shot("flow-real-08-ws-card")
        let open = e.app.buttons.matching(identifier: "toolcard-open").firstMatch
        XCTAssertTrue(e.until(10) { open.exists && open.isHittable }, "the card's Open")
        open.tap()
        let work = e.agentRow("The timeout is never cleared")
        e.expect(work, 20, "every agent, those at work first")
        e.shot("flow-real-09-ws-all")
        work.tap()
        e.expect(e.containing("Hide its steps"), 20, "one of them, its steps there at once while it works")
        e.shot("flow-real-10-ws-agent")
        e.navBack(timeout: 5)?.tap()
        e.expect(work, 10, "back: every agent")
        let stop = e.app.buttons.matching(NSPredicate(format: "label == %@", "Stop")).firstMatch
        XCTAssertTrue(e.until(10) { stop.exists && stop.isHittable }, "Stop in its bar")
        stop.tap()
        let sure = e.app.buttons.matching(NSPredicate(format: "label == %@", "Stop it")).firstMatch
        e.expect(sure, 10, "it asks first")
        sure.tap()
        e.expect(e.containing("Stopped"), 30, "stopped, and says so")
        e.navBack(timeout: 5)?.tap()
        e.expect(card, 10, "back: the conversation")
        e.shot("flow-real-11-ws-stopped")
    }

    @MainActor
    func test04XbinAgentItself() async throws {
        let e = try E2E(self)
        let script = """
        export const meta = { name: 'review', description: 'Review the change', phases: [{ title: 'Find' }, { title: 'Check' }] }
        phase('Find')
        await agent('quick look', { label: 'main.go' })
        phase('Check')
        return { said: await parallel(['one', 'two'].map((n) => () => agent('ws: bash {"command":"echo ' + n + '","summary":"Say ' + n + '"}', { label: 'Refute ' + n }))) }
        """
        let call = String(decoding: try JSONSerialization.data(withJSONObject: ["script": script, "summary": "Review the change"], options: [.withoutEscapingSlashes]), as: UTF8.self)
        guard let id = try await e.server.startXbinAgent(cwd: "apps/welcome") else { throw XCTSkip("no xbin Agent on this xbind (XBIN_E2E_WSAGENT=1, XBIN_E2E_XBIN_AGENT=1)") }
        addTeardownBlock { await e.server.end(id) }
        try await e.server.prompt(id, "ws: workflow \(call)")
        guard try await e.server.asks(id, 2) else { throw XCTSkip("xbin Agent is the scripted agent here (XBIN_E2E_XBIN_AGENT=1), or runs no workflows") }
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
        let head = e.app.descendants(matching: .any).matching(identifier: "flow-head").firstMatch
        e.expect(head, 40, "the workflow's card")
        XCTAssertTrue(e.until(15) { head.label.contains("2 waiting for you") }, head.label)
        let rows = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@ AND value == %@", "flow-agent:", "waiting"))
        XCTAssertEqual(rows.count, 2, "both on their rows")
        let first = rows.firstMatch
        for _ in 0..<6 where !e.hittableInWindow(first) { e.app.swipeDown(velocity: .slow) }
        e.shot("flow-real-12-xbin-waiting")
        first.tap()
        let allow = e.app.buttons.matching(identifier: "perm-group-allow").firstMatch
        XCTAssertTrue(e.until(10) { e.hittableInWindow(allow) && allow.value as? String == "armed" }, "their approval, one for both")
        e.shot("flow-real-13-xbin-approval")
        allow.tap()
        XCTAssertTrue(e.until(40) { head.exists && head.label.contains("done in") }, "allowed, it ends: \(head.exists ? head.label : "no head in view")")
        XCTAssertTrue(head.label.contains("3 agents"), head.label)
        e.shot("flow-real-14-xbin-done")
    }
}

extension E2EServer {
    /// A session of xbin Agent that asks before changes (nil: it can't start here).
    func startXbinAgent(cwd: String) async throws -> String? {
        guard let d = try? await send("POST", "/api/xbin/term/sessions", json: ["kind": "agent", "cwd": cwd, "provider": "xbin", "mode": "ask"]) else { return nil }
        return (try JSONSerialization.jsonObject(with: d) as? [String: Any])?["id"] as? String
    }

    /// Waits until the session has asked `n` times (a first build of xbin Agent takes minutes); false: its turn ended without.
    func asks(_ id: String, _ n: Int) async throws -> Bool {
        for _ in 0..<600 {
            let d = try await send("GET", "/api/xbin/term/sessions/\(id)/events?limit=200")
            let types = ((try JSONSerialization.jsonObject(with: d) as? [String: Any])?["events"] as? [[String: Any]] ?? []).compactMap { $0["type"] as? String }
            if types.filter({ $0 == "permission.request" }).count >= n { return true }
            if types.contains("turn.end") { return false }
            try await Task.sleep(for: .milliseconds(500))
        }
        return false
    }

    /// The workflow a conversation started (nil: none within 15 s), once three of its agents answered.
    func workflow(of id: Int) async throws -> Int? {
        for _ in 0..<30 {
            let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/runs/\(id)/view")) as? [String: Any]
            if let run = (o?["links"] as? [[String: Any]])?.first?["childId"] as? Int,
               let d = try? await send("GET", "/api/apps/agent/runs/\(run)/workflow"),
               let v = try JSONSerialization.jsonObject(with: d) as? [String: Any], v["done"] as? Int == 3 { return run }
            try await Task.sleep(for: .milliseconds(500))
        }
        return nil
    }

    /// Whether the workspace agent's conversation started a workflow whose first three agents answered (within 20 s).
    func wsWorkflow(of id: Int) async throws -> Bool {
        for _ in 0..<40 {
            if let run = (try await wsCall("GET", "/runs/\(id)/view")["links"] as? [[String: Any]])?.first?["childId"] as? Int,
               let v = try? await wsCall("GET", "/runs/\(run)/workflow"), v["done"] as? Int == 3 { return true }
            try await Task.sleep(for: .milliseconds(500))
        }
        return false
    }

    func workflowState(_ run: Int) async throws -> String {
        (try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/runs/\(run)/workflow")) as? [String: Any])?["state"] as? String ?? ""
    }
}
