#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// An end of the person's sessions and a plan's Dismiss, in the app (D321,
/// D318; the app's since D325), against the e2e xbind with a workspace agent
/// (`XBIN_E2E_WSAGENT=1`: e2e-xbind.sh — isolated, hack/fakeopenai scripted
/// by the message's `ws:` line). Each runs in light and in dark.
///
/// - test01EndSessions: the person has two terminals open on apps/note; the
///   agent asks to end both (`session_end`: they are the person's, so xbind
///   files one request of kind `end`); Needs you lists it as what it is,
///   with Deny and no Allow of its own; the sheet draws the two sessions,
///   both ticked, "End 2 sessions"; one unticked → "End 1 session", armed
///   again, none ticked never arms; Allow ends exactly the one still ticked
///   — xbind's directory still holds the other — and xbind recorded that
///   tick; the agent's card says what came of it ("1 ended, 1 not", the web
///   page card's words). `wsend-<mode>-NN-<what>.png`.
/// - test02PlanDismiss: a plan of two new tiles whose second line fails (the
///   tile was made by hand before the person applied it); its card lists
///   each line's outcome under the failure mark's paragraph, with Dismiss;
///   one tap → "Dismissed" and the time, the mark gone — the agent's
///   backend keeps it (dismissedMs), xbind's change set is as it was — and a
///   relaunch shows it dismissed still. `wsdismiss-<mode>-NN-<what>.png`.
final class XbinWorkspaceAgentEndTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    @MainActor
    func test01EndSessions() async throws {
        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ name: String) {
                n += 1
                e.shot(String(format: "wsend-%@-%02d-%@", mode, n, name))
            }
            let run = try await e.server.wsPrepare("E2E end \(mode)")
            let t1 = try await e.server.openTerminal(cwd: "apps/note")
            let t2 = try await e.server.openTerminal(cwd: "apps/note")
            let ref = try await e.server.wsFileEnd(run, [t1, t2])
            e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentArmSeconds", "3"]
            e.launch()
            e.ensureWorkspace()
            e.goHome()

            // Waiting for you: what it is in a line — a row that denies it and opens the sheet, never an Allow of its own
            let needs = e.app.buttons["Needs you"]
            e.expect(needs, 60, "Home's Needs you row")
            XCTAssertTrue(e.wsHittable(needs), "Needs you can be tapped")
            needs.tap()
            let title = e.app.descendants(matching: .any).matching(identifier: "inbox-title:\(ref)").firstMatch
            e.expect(title, 30, "the end's row in Needs you")
            XCTAssertEqual(title.label, "End 2 of your sessions", "the row says what it is")
            XCTAssertTrue(e.app.buttons.matching(identifier: "inbox-deny:\(ref)").firstMatch.exists, "the row denies it")
            XCTAssertFalse(e.app.buttons.matching(identifier: "inbox-allow:\(ref)").firstMatch.exists, "no Allow on the row")
            let review = e.app.buttons.matching(identifier: "inbox-request:\(ref)").firstMatch
            XCTAssertEqual(review.label, "Review…")
            shot("needs-you")
            e.wsScrollTo(review)
            review.tap()

            // the sheet: each session a line of its own, every one ticked
            let heading = e.element("approval-heading")
            e.expect(heading, 30, "the approval sheet")
            XCTAssertTrue(heading.label.contains("end 2 of your sessions"), "the heading: \(heading.label)")
            let l1 = e.app.buttons.matching(identifier: "approval-end-\(t1)").firstMatch
            let l2 = e.app.buttons.matching(identifier: "approval-end-\(t2)").firstMatch
            e.expect(l1, 10, "the first session's line")
            e.expect(l2, 10, "the second session's line")
            XCTAssertTrue(l1.isSelected && l2.isSelected, "every session starts ticked")
            XCTAssertTrue(l1.label.hasPrefix("Terminal, apps/note, started "), "what it is, where, since when: \(l1.label)")
            XCTAssertTrue(l1.label.contains("last input or output "), "…and when it was last active: \(l1.label)")
            XCTAssertTrue(e.containing("Sessions to end").exists && e.containing("They stop for good, with their processes").exists, "the sheet's words")
            XCTAssertTrue(e.containing("Both have been idle since this morning.").exists, "the agent's words, quoted")
            let allow = e.app.buttons.matching(identifier: "approval-allow").firstMatch
            XCTAssertEqual(allow.label, "End 2 sessions")
            XCTAssertTrue(e.until(15) { allow.isEnabled }, "Allow arms")
            shot("sheet-all-ticked")

            // one unticked: Allow says the count, and waits again
            e.wsScrollTo(l1)
            l1.tap()
            XCTAssertTrue(e.until(10) { !l1.isSelected && allow.label == "End 1 session" }, "unticked: \(l1.isSelected) \(allow.label)")
            XCTAssertFalse(allow.isEnabled, "a change of the ticks arms Allow again")
            // none ticked: nothing to allow
            e.wsScrollTo(l2)
            l2.tap()
            XCTAssertTrue(e.until(10) { allow.label == "End 0 sessions" }, allow.label)
            XCTAssertTrue(e.containing("Tick a session, or deny the request").exists, "why nothing can be allowed")
            sleep(4)
            XCTAssertFalse(allow.isEnabled, "nothing ticked: Allow never arms")
            l2.tap()
            XCTAssertTrue(e.until(10) { l2.isSelected && allow.label == "End 1 session" }, allow.label)
            XCTAssertTrue(e.until(15) { allow.isEnabled }, "Allow arms again")
            shot("sheet-one-unticked")
            allow.tap()
            XCTAssertTrue(e.until(20) { !heading.exists }, "the sheet goes after the decision")

            // exactly the one still ticked ended; the other is open — xbind's own directory, and its record of the tick
            await e.eventually("t2 ended, t1 still open", timeout: 90) {
                let live = try await e.server.sessions(cwd: "apps/note").map(\.id)
                return live.contains(t1) && !live.contains(t2)
            }
            let decided = try await e.server.wsRequest(ref)
            XCTAssertEqual(decided["ticked"] as? [String], [t2], "xbind recorded what was left ticked: \(decided)")

            // the card in the conversation says what came of it
            e.goHome()
            e.wsOpen()
            let outcome = e.app.descendants(matching: .any).matching(identifier: "agent-request-outcome:\(ref)").firstMatch
            e.wsRevealInTranscript(outcome)
            // (the agent's record says it as the web page's card does: "1 ended, 1 not"; the update the conversation was told names each)
            XCTAssertEqual(outcome.label, "1 ended, 1 not", "what came of it")
            shot("outcome")
            e.wsClose.tap()
            await e.server.end(t1)
            e.app.terminate()
        }
    }

    @MainActor
    func test02PlanDismiss() async throws {
        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ name: String) {
                n += 1
                e.shot(String(format: "wsdismiss-%@-%02d-%@", mode, n, name))
            }
            let run = try await e.server.wsPrepare("E2E dismiss \(mode)")
            let ref = try await e.server.wsFailedPlan(run, title: "Two bookkeeping tiles (\(mode))")
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()

            // the card: each line's outcome, the failure mark's paragraph, Results and Dismiss
            let dismiss = e.app.buttons.matching(identifier: "agent-dismiss:\(ref)").firstMatch
            e.wsRevealInTranscript(dismiss)
            XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "agent-plan-todo:\(ref)").firstMatch.exists, "the paragraph: what to do next")
            XCTAssertTrue(e.containing("The lines after it were skipped").exists)
            let line2 = e.app.descendants(matching: .any).matching(identifier: "agent-plan-line:\(ref):2").firstMatch
            XCTAssertTrue(line2.exists && (line2.label.contains("failed") || line2.label.contains("not applied")), "line 2's outcome: \(line2.label)")
            XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "agent-plan-line:\(ref):1").firstMatch.label.contains("applied"))
            XCTAssertTrue(e.containing("Your agent's words: Two bookkeeping tiles (\(mode))").exists, "the agent's words, quoted")
            XCTAssertTrue(dismiss.label.hasPrefix("Dismiss: "), "Dismiss says what it quiets: \(dismiss.label)")
            shot("plan-failed")
            // the card's top: its head, the agent's words and each line's outcome
            let words = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "Your agent's words: Two bookkeeping tiles (\(mode))")).firstMatch
            e.wsRevealTop(words)
            shot("plan-failed-lines")

            e.wsRevealInTranscript(dismiss)
            dismiss.tap()
            let dismissed = e.app.descendants(matching: .any).matching(identifier: "agent-dismissed:\(ref)").firstMatch
            e.expect(dismissed, 20, "the quiet record's Dismissed")
            XCTAssertTrue(dismissed.label.hasPrefix("Dismissed") && dismissed.label.range(of: #"\d\d:\d\d"#, options: .regularExpression) != nil, dismissed.label)
            XCTAssertFalse(dismiss.exists, "no Dismiss any more")
            XCTAssertFalse(e.app.descendants(matching: .any).matching(identifier: "agent-plan-todo:\(ref)").firstMatch.exists, "the paragraph is gone")
            XCTAssertTrue(line2.exists, "every line's outcome stays")
            let row = try await e.server.wsCard(run, ref: ref)
            XCTAssertGreaterThan(row["dismissedMs"] as? Int ?? 0, 0, "the agent's backend keeps it: \(row)")
            let set = try JSONSerialization.jsonObject(with: await e.server.send("GET", "/api/xbin/delegate/changesets/\(ref)")) as? [String: Any]
            XCTAssertEqual(set?["state"] as? String, "partial", "xbind's change set is as it was")
            shot("plan-dismissed")
            e.wsRevealTop(words)
            shot("plan-dismissed-lines")

            // after a relaunch: still the quiet record
            e.app.terminate()
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            let again = e.app.descendants(matching: .any).matching(identifier: "agent-dismissed:\(ref)").firstMatch
            e.wsRevealInTranscript(again)
            XCTAssertFalse(e.app.buttons.matching(identifier: "agent-dismiss:\(ref)").firstMatch.exists, "relaunched: still dismissed")
            shot("plan-dismissed-relaunched")
            e.wsClose.tap()
            e.app.terminate()
        }
    }
}

// MARK: - What the tests need of the e2e xbind

extension E2EServer {
    /// Opens a shell on `cwd` as the e2e account (`/ws/term`, a WebSocket)
    /// and leaves it open after the socket goes, as a closed tab does: its id.
    func openTerminal(cwd: String) async throws -> String {
        var c = try XCTUnwrap(URLComponents(string: address))
        c.scheme = c.scheme == "https" ? "wss" : "ws"
        c.path = "/ws/term"
        c.queryItems = [URLQueryItem(name: "cwd", value: cwd)]
        var r = URLRequest(url: try XCTUnwrap(c.url))
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        let ws = URLSession.shared.webSocketTask(with: r)
        ws.resume()
        defer { ws.cancel(with: .goingAway, reason: nil) }
        var id = ""
        let deadline = Date().addingTimeInterval(60)
        while Date() < deadline {
            switch try await ws.receive() {
            case .string(let s):
                if let o = try? JSONSerialization.jsonObject(with: Data(s.utf8)) as? [String: Any], o["op"] as? String == "session", let sid = o["id"] as? String {
                    id = sid
                    try await ws.send(.string(#"{"op":"resize","cols":80,"rows":24}"#))
                }
            case .data(let d):
                if !id.isEmpty, !d.isEmpty { return id } // the shell has said something: it runs
            @unknown default: break
            }
        }
        throw Failure(description: "no shell on \(cwd) within 60 s (session \(id))")
    }

    /// The agent asks to end `ids` (its `session_end`: the person's own, so
    /// xbind files one request of kind end) — the request's id at xbind.
    func wsFileEnd(_ run: Int, _ ids: [String]) async throws -> String {
        let args = String(decoding: try JSONSerialization.data(withJSONObject: ["sessions": ids, "why": "Both have been idle since this morning."],
                                                               options: [.sortedKeys, .withoutEscapingSlashes]), as: UTF8.self)
        try await wsSay(run, "End my two terminals on apps/note.", script: "session_end \(args)")
        let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
        let list = (cards["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "end" && ($0["state"] as? String) == "pending" }
        return try XCTUnwrap(list.compactMap { $0["ref"] as? String }.last { !$0.isEmpty }, "a pending end on the session's cards: \(cards["requests"] ?? [])")
    }

    /// The agent's own row for xbind's `ref` on the session's cards.
    func wsCard(_ run: Int, ref: String) async throws -> [String: Any] {
        let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
        return try XCTUnwrap((cards["requests"] as? [[String: Any]] ?? []).first { ($0["ref"] as? String) == ref }, "\(ref) on the session's cards")
    }

    /// A plan of two new tiles, proposed by the scripted model; the second
    /// made by hand before the person applies both, so that line fails (the
    /// UI harness's wsAgentPage recipe). The change set's id at xbind, once
    /// the agent's card has each line's outcome.
    func wsFailedPlan(_ run: Int, title: String) async throws -> String {
        let stamp = "\(Int(Date().timeIntervalSince1970) % 1_000_000)\(Int.random(in: 10...99))"
        let (b, c) = ("apps/e2ep\(stamp)b", "apps/e2ep\(stamp)c")
        let plan: [String: Any] = ["title": title, "changes": [b, c].map { ["kind": "tile.create", "args": ["template": "starter", "name": $0], "why": "the tile \($0)"] }]
        let args = String(decoding: try JSONSerialization.data(withJSONObject: plan, options: [.sortedKeys, .withoutEscapingSlashes]), as: UTF8.self)
        try await wsSay(run, "Make the bookkeeping tiles.", script: "plan_propose \(args)")
        var ref = ""
        let deadline = Date().addingTimeInterval(30)
        while ref.isEmpty, Date() < deadline {
            let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
            ref = (cards["requests"] as? [[String: Any]] ?? []).first { ($0["kind"] as? String) == "changeset" && ($0["state"] as? String) == "proposed" }?["ref"] as? String ?? ""
            if ref.isEmpty { try await Task.sleep(for: .milliseconds(400)) }
        }
        guard !ref.isEmpty else { throw Failure(description: "the plan wasn't proposed") }
        _ = try await send("POST", "/api/xbin/create", json: ["path": c, "title": "E2E \(stamp) C"])
        _ = try await send("POST", "/api/xbin/delegate/changesets/\(ref)/approve", json: ["items": [1, 2]])
        let until = Date().addingTimeInterval(90)
        while Date() < until {
            let row = try await wsCard(run, ref: ref)
            let results = (row["lines"] as? [[String: Any]] ?? []).map { $0["result"] as? String ?? "" }
            if results.count == 2, results[0] == "applied", ["failed", "stale"].contains(results[1]) { return ref }
            try await Task.sleep(for: .milliseconds(500))
        }
        throw Failure(description: "the plan's lines weren't decided as expected on its card")
    }
}

extension E2E {
    /// Scrolls the agent's transcript until `element` is in reach with room
    /// above it — the top of a card, for a shot of the card from its head.
    func wsRevealTop(_ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        wsRevealInTranscript(element, file: file, line: line)
        let top = app.windows.firstMatch.frame.minY + app.windows.firstMatch.frame.height * 0.3
        var tries = 0
        while element.exists, element.frame.minY < top, tries < 6 {
            let x = wsTranscriptX(element)
            app.coordinate(withNormalizedOffset: CGVector(dx: x, dy: 0.4)).press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: x, dy: 0.5)))
            tries += 1
        }
    }

    /// Where across the window the transcript is, as a fraction: under
    /// `element` once it has a frame, else under the agent's message box
    /// (an iPad's agent is a column at the trailing side — a drag in the
    /// window's middle moved Home's list), else the middle.
    func wsTranscriptX(_ element: XCUIElement) -> CGFloat {
        let w = app.windows.firstMatch.frame
        let box = wsComposer
        let f = element.exists && !element.frame.isEmpty ? element.frame : box.exists ? box.frame : .zero
        guard !f.isEmpty, w.width > 0 else { return 0.5 }
        return min(0.95, max(0.05, (f.midX - w.minX) / w.width))
    }

    /// Scrolls the agent's transcript until `element` can be tapped: up,
    /// from the newest — or down, once the element is known to lie below
    /// what shows (a small screen: a closed iPhone Duo's card was taller
    /// than the view, and the drags up reached the transcript's top and
    /// pulled the sheet down).
    func wsRevealInTranscript(_ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        var tries = 0
        let window = app.windows.firstMatch.frame
        while !(element.exists && element.isHittable), tries < 14 {
            if tries == 0, element.waitForExistence(timeout: 30), element.isHittable { break }
            let below = element.exists && !element.frame.isEmpty && element.frame.midY > window.midY
            let (a, b): (CGFloat, CGFloat) = below ? (0.7, 0.35) : (0.35, 0.7)
            let x = wsTranscriptX(element)
            let from = app.coordinate(withNormalizedOffset: CGVector(dx: x, dy: a))
            from.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: x, dy: b)))
            tries += 1
        }
        if !(element.exists && element.isHittable) { print("xbin-e2e: \(element) not in reach:\n\(app.debugDescription)"); shot("fail-reveal-\(line)") }
        XCTAssertTrue(element.exists && element.isHittable, "\(element) in the transcript", file: file, line: line)
    }
}
