#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// A workflow of xbin Agent in the Agent tab (D411), forks and sub-agents'
/// figures (D409, D410), played from the logs the web's parity fixtures are
/// (Packages/XbinAgent/Tests/…/Fixtures/workflow.json, workflow-views.json:
/// Debug's -XbinAgentPlay, App/Agent/AgentPlay.swift), their times moved to
/// now. What the card must say is what the fixture says the web's says.
/// - test01: the recorded session: three sub-agents, one a fork, one failed,
///   each a line with its figures; the workflow's card while it runs; a
///   phase opened and an agent in it; the agent that waits leads to its
///   request; allowed, the workflow ends; its result; folded to its line.
/// - test02: sixty agents: those at work and those that failed on rows,
///   every one behind "Show all", one of them opened.
/// - test03: sixty agents moving once a second: the parts of the card that
///   changed are drawn and no other, and the transcript scrolls on.
/// - test04Gallery, test05GalleryLargestText: every state of a workflow and
///   seven sub-agents at once, light and dark; at the largest text.
/// Shots: `flow-<light|dark>-NN-<what>.png`.
final class XbinAgentWorkflowTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: the logs

    /// The moment the fixtures are looked at (agent-parity.mjs WF_NOW), seconds.
    static let recorded = 1_798_060_000.0

    private func fixture(_ name: String) throws -> [String: Any] {
        let url = try XCTUnwrap(Bundle(for: Self.self).url(forResource: name, withExtension: "json"), "\(name).json is a resource of the tests (project.yml)")
        return try XCTUnwrap(JSONSerialization.jsonObject(with: Data(contentsOf: url)) as? [String: Any])
    }

    /// The fixture's times moved to now: a workflow that runs has run as long as it had.
    private func now(_ x: Any) -> Any {
        let by = Date().timeIntervalSince1970.rounded() - Self.recorded
        if let o = x as? [String: Any] {
            return Dictionary(uniqueKeysWithValues: o.map { k, v -> (String, Any) in
                if ["started", "ended", "at"].contains(k), let n = v as? Double, n > 1e9 { return (k, n + by) }
                if k == "ts", let n = v as? Double { return (k, n + by * 1000) }
                return (k, now(v))
            })
        }
        return (x as? [Any])?.map(now) ?? x
    }

    private func view(_ name: String) throws -> [String: Any] {
        let all = try XCTUnwrap(fixture("workflow-views")["views"] as? [String: Any])
        return try XCTUnwrap((all[name] as? [String: Any])?["view"] as? [String: Any])
    }

    /// What the web's card says of a fixture: its facts, each phase in full.
    private func said(_ name: String) throws -> (facts: [String], phases: [String]) {
        let all = try XCTUnwrap(fixture("workflow-views")["views"] as? [String: Any])
        let out = try XCTUnwrap((all[name] as? [String: Any])?["out"] as? [String: Any])
        return (try XCTUnwrap(out["facts"] as? [[String: Any]]).compactMap { $0["text"] as? String },
                try XCTUnwrap(out["phases"] as? [[String: Any]]).compactMap { $0["said"] as? String })
    }

    private func call(_ id: String, _ view: [String: Any], status: String = "completed", script: String = "export const meta = { name: 'review' }") -> [String: Any] {
        ["type": "tool.call", "data": ["id": id, "kind": "other", "name": "workflow", "title": "Workflow", "status": status,
                                       "rawInput": ["description": "Run a workflow", "script": script], "workflow": view] as [String: Any]]
    }

    private let running: [String: Any] = ["type": "status", "data": ["status": "running", "agent": ["name": "xbin Agent"], "currentMode": "auto"] as [String: Any]]

    /// Launches on the played session.
    @MainActor private func play(_ events: [[String: Any]], probe: [String: Any]? = nil, text: String? = nil, appearance: String = "dark") throws -> E2E {
        let numbered = events.enumerated().map { i, e in e.merging(["seq": i + 1, "ts": e["ts"] ?? (Date().timeIntervalSince1970 * 1000).rounded()]) { $1 } }
        var file: [String: Any] = ["id": "play", "events": numbered,
                                   "session": ["id": "play", "cwd": "apps/welcome", "kind": "agent", "provider": "xbin", "title": "Workflows", "status": "running"]]
        if let probe { file["probe"] = probe }
        let url = FileManager.default.temporaryDirectory.appendingPathComponent("agent-play-\(UUID().uuidString).json")
        try JSONSerialization.data(withJSONObject: file).write(to: url)
        addTeardownBlock { try? FileManager.default.removeItem(at: url) }
        let e = try E2E(self)
        e.app.launchArguments += ["-XbinAgentPlay", url.path, "-XbinAppearance", appearance]
        if let text { e.app.launchArguments += ["-UIPreferredContentSizeCategoryName", text] }
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/play")!)
        return e
    }

    // MARK: finding

    @MainActor private func id(_ e: E2E, _ name: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: name).firstMatch }

    /// Scrolls until `x` can be tapped: up the transcript, then down.
    @MainActor private func reveal(_ e: E2E, _ x: XCUIElement, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let w = e.app.windows.firstMatch
        for k in 0..<24 where !e.hittableInWindow(x) {
            let up = k < 12
            w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: up ? 0.35 : 0.65))
                .press(forDuration: 0.05, thenDragTo: w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: up ? 0.65 : 0.35)), withVelocity: .slow, thenHoldForDuration: 0.1)
        }
        e.settled(x)
        XCTAssertTrue(e.hittableInWindow(x), "\(what) in reach", file: file, line: line)
    }

    /// The first card's line; a picture of what is there instead.
    @MainActor private func shown(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let head = id(e, "flow-head")
        let there = head.waitForExistence(timeout: 40)
        if !there { e.shot("flow-missing") }
        XCTAssertTrue(there, "the workflow's card", file: file, line: line)
        return head
    }

    /// Up the transcript until the first card's line is in view (a card at the largest text is many screens tall).
    @MainActor private func top(_ e: E2E, _ head: XCUIElement) {
        for _ in 0..<25 where !e.hittableInWindow(head) { e.app.swipeDown(velocity: .fast) }
        e.settled(head)
        XCTAssertTrue(e.hittableInWindow(head), "the first card's line in reach")
    }

    // MARK: Tests

    @MainActor
    func test01TheRecordedSession() throws {
        var log = try XCTUnwrap(now(fixture("workflow")["events"] as Any) as? [[String: Any]])
        XCTAssertEqual(log.count, 20)
        // the agent that waits asks (as xbind logs it: its call's id is the agent's own, made under the workflow's), and
        // the workflow ends once it is answered
        let ask: [String: Any] = ["type": "permission.request", "data": [
            "pid": "p1", "toolCall": ["id": "105-c1", "parent": "w", "kind": "execute", "title": "go test -race ./...", "rawInput": ["command": "go test -race ./..."]] as [String: Any],
            "options": [["optionId": "allow", "name": "Allow", "kind": "allow_once"], ["optionId": "reject", "name": "Reject", "kind": "reject_once"]],
            "meta": ["title": "A second start: Run go test -race ./..."]] as [String: Any]]
        log.insert(ask, at: 16)
        for i in 17..<log.count {
            log[i]["after"] = "p1"
            log[i]["at"] = 1500
        }
        let e = try play(log)
        let head = shown(e), card = id(e, "flow:w")
        let small = try said("small")
        XCTAssertTrue(head.label.hasPrefix("workflow review, Review the change, running"), head.label)
        for f in small.facts { XCTAssertTrue(head.label.contains(f), "its line says “\(f)”: \(head.label)") }
        XCTAssertEqual(head.value as? String, "expanded", "open by itself while it runs")
        e.shot("flow-dark-01-running")

        // the phases as the web says them: the finished one folded, the one at work open
        for (i, s) in small.phases.enumerated() { XCTAssertEqual(id(e, "flow-phase:\(i)").label, s) }
        XCTAssertFalse(id(e, "flow-agent:r101").exists)
        reveal(e, id(e, "flow-phase:0"), "the first phase")
        id(e, "flow-phase:0").tap()
        XCTAssertTrue(id(e, "flow-agent:r103").waitForExistence(timeout: 5), "its agents on rows")
        XCTAssertEqual(id(e, "flow-agent:r103").label, "store/migrate.go: failed, 14 steps, 72k tokens")

        // an agent opens: what the view has of it; back is the whole workflow
        reveal(e, id(e, "flow-agent:r103"), "the one that failed")
        id(e, "flow-agent:r103").tap()
        XCTAssertTrue(id(e, "flow-agent-state").waitForExistence(timeout: 10), "the agent's page")
        XCTAssertTrue(id(e, "flow-agent-state").label.hasPrefix("failed"), id(e, "flow-agent-state").label)
        XCTAssertTrue(e.containing("The model provider answered 529 three times.").exists, "why, from the workflow's log")
        e.shot("flow-dark-02-agent")
        e.app.navigationBars.buttons.firstMatch.tap()
        XCTAssertTrue(id(e, "flow-stands").waitForExistence(timeout: 10), "back is the workflow")
        XCTAssertTrue(id(e, "flow-work-agent:r104").exists, "those at work first")
        e.shot("flow-dark-03-all")
        let find = id(e, "flow-all-phase:0")
        reveal(e, find, "the first phase")
        find.tap()
        let done = id(e, "flow-all-agent:r101")
        reveal(e, done, "one that answered")
        done.tap()
        XCTAssertTrue(id(e, "flow-no-answer").waitForExistence(timeout: 10), "a session's view has no answers: said")
        e.tapSheetDone()

        // the one that waits leads to its request; allowed, the workflow ends
        let waiting = id(e, "flow-agent:r105")
        reveal(e, waiting, "the agent that waits")
        XCTAssertTrue(waiting.label.contains("waiting for you"), waiting.label)
        waiting.tap()
        let allow = e.app.buttons.matching(NSPredicate(format: "label == %@", "Allow")).firstMatch
        XCTAssertTrue(e.until(10) { e.hittableInWindow(allow) }, "its request in view")
        e.shot("flow-dark-04-request")
        allow.tap()
        XCTAssertTrue(e.until(20) { card.value as? String == "done" || (head.exists && head.label.contains("done in 3:35")) }, "the workflow ended: \(head.exists ? head.label : "no head")")
        reveal(e, head, "its line")
        XCTAssertEqual(head.value as? String, "expanded", "the reader opened a phase in it: it stays open")
        XCTAssertTrue(e.containing("notReviewed").exists, "its result laid out")
        e.shot("flow-dark-05-done-open")
        head.tap()
        XCTAssertTrue(e.until(5) { head.value as? String == "collapsed" })
        XCTAssertTrue(head.label.hasSuffix("holds: 2, refuted: 1, notReviewed: 1"), "folded: its line and what it came to: \(head.label)")

        // three sub-agents at once: a line each with its figures; the one that failed open
        let fork = e.containing("What did we agree on limits?")
        reveal(e, fork, "the fork's card")
        let works = e.app.descendants(matching: .any).matching(identifier: "subagent-work")
        let words = (0..<works.count).map { works.element(boundBy: $0).label }
        // (each card's button, whose words end with its state, then the line itself)
        for w in ["3 steps, 12k tokens", "fork, 1 step, 410 tokens", "4 steps, 16k tokens"] { XCTAssertTrue(words.contains(w), "“\(w)” in \(words)") }
        e.shot("flow-dark-06-subagents")
    }

    @MainActor
    func test02SixtyAgents() throws {
        let e = try play([running, call("w", now(view("big")) as! [String: Any], status: "in_progress")])
        let head = shown(e), big = try said("big")
        for f in big.facts { XCTAssertTrue(head.label.contains(f), "“\(f)” in \(head.label)") }
        for (i, s) in big.phases.enumerated() { XCTAssertTrue(id(e, "flow-phase:\(i)").label.hasPrefix(s), "phase \(i): \(id(e, "flow-phase:\(i)").label)") }
        let rows = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "flow-agent:"))
        XCTAssertEqual(rows.count, 14, "eight at work and three that failed; two and one: not sixty")
        let all = id(e, "flow-all:1")
        XCTAssertEqual(all.label, "Show all 38")
        reveal(e, all, "Show all")
        all.tap()
        let phase = id(e, "flow-all-phase:1")
        XCTAssertTrue(phase.waitForExistence(timeout: 10) && phase.value as? String == "expanded", "every agent, at that phase")
        XCTAssertTrue(e.until(5) { e.hittableInWindow(phase) }, "the phase in view")
        e.shot("flow-dark-07-sixty-all")
        let reused = id(e, "flow-all-agent:p1-0")
        reveal(e, reused, "the first of them")
        reused.tap()
        XCTAssertTrue(id(e, "flow-agent-state").waitForExistence(timeout: 10))
        XCTAssertTrue(id(e, "flow-agent-state").label.contains("reused"), id(e, "flow-agent-state").label)
        e.shot("flow-dark-08-sixty-one")
    }

    /// Sixty agents; three of the eight at work move at each of twelve updates, a second apart.
    @MainActor
    func test03UpdatesDrawWhatChanged() throws {
        func log(from: Double) throws -> [[String: Any]] {
            var v = now(try view("big")) as! [String: Any]
            var out = [running]
            // something to scroll through on either side of the card
            for k in 0..<12 { out.append(["type": "message.delta", "data": ["role": k % 2 == 0 ? "user" : "agent", "messageId": "m\(k)", "text": String(repeating: "Line \(k) of what was said before it. ", count: 12)]]) }
            out.append(call("w", v, status: "in_progress"))
            for k in 0..<12 {
                var phases = v["phases"] as! [[String: Any]], agents = phases[1]["agents"] as! [[String: Any]]
                let work = agents.indices.filter { agents[$0]["state"] as? String == "running" }
                for i in [work[k % work.count], work[(k + 2) % work.count], work[(k + 4) % work.count]] {
                    agents[i]["last"] = "go test ./... -run TestRoutes/\(k)"
                    agents[i]["steps"] = (agents[i]["steps"] as! Int) + 1
                }
                phases[1]["agents"] = agents
                v["phases"] = phases
                out.append(["type": "tool.update", "at": (from + Double(k)) * 1000 + 300, "data": ["id": "w", "workflow": v] as [String: Any]])
            }
            return out
        }
        // held still: what each of the last eleven updates draws (the first makes SwiftUI look at every part once more)
        var e = try play(log(from: 6), probe: ["from": 7, "quiet": 0, "moving": 12])
        _ = shown(e)
        let still = try measured(e, seconds: 24)
        XCTAssertTrue(still.hasSuffix("drawn: row 33"), "three rows an update, no phase, not the line: \(still)")
        e.app.terminate()

        // scrolled up and down all the while
        e = try play(log(from: 14), probe: ["from": 6, "quiet": 8, "moving": 12, "scroll": true])
        _ = shown(e)
        let moving = try measured(e, seconds: 32)
        let longest = moving.matches(of: /longest (\d+)/).compactMap { Int($0.1) }
        XCTAssertEqual(longest.count, 2, moving)
        XCTAssertLessThan(longest[1], max(60, longest[0] * 2), "no frame waits for an update: \(moving)")
    }

    /// The probe's words once it is done: nothing is asked of the app meanwhile.
    @MainActor private func measured(_ e: E2E, seconds: TimeInterval) throws -> String {
        Thread.sleep(forTimeInterval: seconds)
        let p = id(e, "agent-play-probe")
        XCTAssertTrue(p.waitForExistence(timeout: 10) && e.until(20) { p.label.hasPrefix("quiet") }, "measured: \(p.exists ? p.label : "no probe")")
        print("xbin-e2e: workflow updates: \(p.label)")
        return p.label
    }

    @MainActor
    func test04Gallery() throws { try gallery([("dark", nil), ("light", nil)]) }

    @MainActor
    func test05GalleryLargestText() throws { try gallery([("light", "UICTContentSizeCategoryAccessibilityXXXL")]) }

    @MainActor private func gallery(_ looks: [(String, String?)]) throws {
        for (look, text) in looks {
            let tag = "flow-\(look)-\(text == nil ? "" : "ax-")"
            for (k, names) in [["small"], ["big"], ["done", "canceled"], ["failed"]].enumerated() {
                let e = try play([running] + names.map { call($0, now(try view($0)) as! [String: Any], status: ["small", "big"].contains($0) ? "in_progress" : "completed") },
                                 text: text, appearance: look)
                let head = shown(e)
                e.shot("\(tag)2\(k)-\(names[0])-end")
                top(e, head)
                e.shot("\(tag)2\(k)-\(names[0])")
                e.app.terminate()
            }
            let e = try play([running, ["type": "message.delta", "data": ["role": "user", "text": "Look at all of it."]]] + crowd(7), text: text, appearance: look)
            XCTAssertTrue(e.app.buttons["Allow once"].waitForExistence(timeout: 40), "the request at the end")
            e.shot("\(tag)30-subagents")
            e.app.terminate()
        }
    }

    /// Seven sub-agents started at once, one a fork, one whose call asks.
    private func crowd(_ n: Int) -> [[String: Any]] {
        let tasks = ["Read the scheduler", "Read the store", "Find who calls Settle", "Compare the two parsers", "Look for a leak in the pool", "List the open routes", "Check the migrations"]
        var out: [[String: Any]] = (0..<n).map { i in
            ["type": "tool.call", "data": ["id": "s\(i)", "kind": "other", "title": tasks[i], "name": "subagent_spawn", "label": tasks[i], "status": "in_progress", "subagent": true,
                                           "rawInput": ["description": tasks[i], "prompt": tasks[i], "fork": i == 2] as [String: Any]] as [String: Any]]
        }
        for i in 0..<n {
            out.append(["type": "tool.call", "data": ["id": "s\(i)-1", "parent": "s\(i)", "kind": i % 2 == 0 ? "search" : "read", "status": i == 4 ? "pending" : "in_progress",
                                                      "title": i % 2 == 0 ? "grep \"Settle(\" internal/" : "Read internal/pool/pool_\(i).go"] as [String: Any]])
            out.append(["type": "tool.update", "data": ["id": "s\(i)", "stats": ["steps": 3 + i * 2, "tokens": 9100 + i * 7300]] as [String: Any]])
        }
        out.append(["type": "permission.request", "data": ["pid": "p1", "toolCall": ["id": "s4-1", "parent": "s4", "kind": "read", "title": "Read internal/pool/pool_4.go"],
                                                           "options": [["optionId": "allow", "name": "Allow once", "kind": "allow_once"], ["optionId": "no", "name": "Reject", "kind": "reject_once"]]] as [String: Any]])
        return out
    }
}
