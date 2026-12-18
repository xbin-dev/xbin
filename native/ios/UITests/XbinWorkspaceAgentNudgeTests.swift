#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// D334 in the app: a tile agent's failure and what resolved it, on the
/// app's own tile-agent card, and the Preferences switch that lets the
/// workspace agent send its tile agents on with xbin's words.
///
/// - test01 (demo `net`, as XbinWorkspaceAgentStatesTests test22): the
///   switch *Let my agent send its tile agents on after a failure*, the
///   web's words, on by default; off is saved at once and shown when
///   Preferences open again; on again once armed. Light and dark:
///   `nudge-<light|dark>-prefs*.png`.
/// - test02 (the e2e xbind with a workspace agent, `XBIN_E2E_WSAGENT=1`): a
///   tile agent whose turn fails (the scripted coding agent's `rpcerr`:
///   "rpc -32603: Internal error: this demo's request budget (300) is used
///   up"); its card says failed, with no second line for the same failure;
///   its person sends it on (a prompt of their own) and its turn ends well:
///   the card keeps its state and lists the failure — when, the error as it
///   was — with **Resolved**, the time and "sent on by you". Light and
///   dark: `nudge-<light|dark>-NN-<what>.png`.
final class XbinWorkspaceAgentNudgeTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
    }

    /// A Form's switch: its own control where the row holds one — once the
    /// row is in the middle of the window. On an iPad, Preferences is a card
    /// in the window's middle: at the top of its form the failure switch's
    /// row only peeked out of the card's bottom edge, existed and was
    /// hittable by XCUITest's measure, yet its switch's middle lay outside
    /// the card — the tap closed the sheet (2026-12-18).
    @MainActor
    static func flip(_ toggle: XCUIElement, in e: E2E) {
        e.wsCentre(toggle)
        let inner = toggle.switches.firstMatch
        if inner.exists { inner.tap() } else { toggle.tap() }
    }

    @MainActor
    func test01DemoNudgePreference() throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            e.wsDemo("net")
            e.app.launchArguments += ["-XbinAppearance", mode, "-XbinAgentGate", "allow"]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            e.wsChromeMenu("Preferences")
            let toggle = e.app.switches.matching(identifier: "prefs-nudge").firstMatch
            e.expect(e.app.buttons["Done"], 30, "Preferences")
            for _ in 0..<6 where !toggle.exists { e.app.swipeUp() }
            e.expect(toggle, 30, "the switch")
            e.wsScrollTo(toggle)
            XCTAssertTrue(toggle.label.contains("Let my agent send its tile agents on after a failure"), "its words: \(toggle.label)")
            XCTAssertTrue(e.until(10) { toggle.value as? String == "1" }, "on by default: \(toggle.value ?? "")")
            e.shot("nudge-\(mode)-prefs")
            // what it does, the section's footer, under it (a form makes it once scrolled to)
            let line = e.containing("With xbin’s own words, never its own")
            for _ in 0..<4 where !(line.exists && line.isHittable) { e.app.swipeUp() }
            XCTAssertTrue(e.until(5) { line.exists }, "what it does, under it")
            e.shot("nudge-\(mode)-prefs-line")
            e.wsScrollTo(toggle)
            // off: narrowing is never held
            Self.flip(toggle, in: e)
            XCTAssertTrue(e.until(10) { toggle.value as? String == "0" }, "off: \(toggle.value ?? "")")
            e.shot("nudge-\(mode)-prefs-off")
            e.tapSheetDone()
            e.wsChromeMenu("Preferences")
            e.expect(e.app.buttons["Done"], 30, "Preferences again")
            for _ in 0..<6 where !toggle.exists { e.app.swipeUp() }
            e.expect(toggle, 30, "the switch again")
            e.wsScrollTo(toggle)
            XCTAssertTrue(e.until(10) { toggle.value as? String == "0" }, "kept off: \(toggle.value ?? "")")
            // on again: it widens what the agent does unasked — armed like Allow, so a moment after the sheet shows
            Thread.sleep(forTimeInterval: 1.2)
            Self.flip(toggle, in: e)
            XCTAssertTrue(e.until(10) { toggle.value as? String == "1" }, "on again: \(toggle.value ?? "")")
            e.tapSheetDone()
            e.app.terminate()
        }
    }

    @MainActor
    func test02FailureResolvedOnCard() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment(), "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1", "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
        let run = try await server.wsPrepare("E2E tile agent failure")
        addTeardownBlock { try await server.wsEndTileAgents() } // its tile agent goes with the test, passed or not
        // a brief whose coding agent's turn fails as a provider's would: the scripted agent's rpcerr
        try await server.wsSay(run, "Start a tile agent in apps/note to rpcerr")
        let cards = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
        let brief = try XCTUnwrap((cards["briefs"] as? [[String: Any]] ?? []).last?["id"] as? Int, "the brief's id")
        _ = try await server.wsCall("PUT", "/ws/sessions/\(run)/briefs/\(brief)", json: ["harness": "fake", "goal": "rpcerr"])
        _ = try await server.wsCall("POST", "/ws/sessions/\(run)/briefs/\(brief)/start", json: [:])
        let after = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
        let ref = try XCTUnwrap((after["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "session" && ($0["state"] as? String) == "pending" }
            .compactMap { $0["ref"] as? String }.last, "the start's request")
        try await server.wsApprove(ref)
        var session = ""
        var deadline = Date().addingTimeInterval(60)
        while Date() < deadline {
            if let s = try await server.sessions(cwd: "apps/note").first(where: { $0.kind == "agent" }) {
                session = s.id
                let info = try JSONSerialization.jsonObject(with: await server.send("GET", "/api/xbin/term/sessions/\(s.id)")) as? [String: Any]
                if info?["status"] as? String == "error" { break }
            }
            try await Task.sleep(for: .milliseconds(500))
        }
        XCTAssertFalse(session.isEmpty, "the tile agent runs on apps/note")
        // the agent's backend records the failure (its reconcile follows xbind's notice)
        deadline = Date().addingTimeInterval(60)
        var recorded = false
        while Date() < deadline, !recorded {
            let c = try await server.wsCall("GET", "/ws/sessions/\(run)/cards")
            recorded = (c["agents"] as? [[String: Any]] ?? []).contains { ($0["session"] as? String) == session && !(($0["failures"] as? [Any]) ?? []).isEmpty }
            if !recorded { try await Task.sleep(for: .milliseconds(500)) }
        }
        XCTAssertTrue(recorded, "the failure is on the agent's record")

        for (i, mode) in ["light", "dark"].enumerated() {
            let e = try E2E(self)
            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            let card = e.app.descendants(matching: .any).matching(identifier: "agent-session:\(session)").firstMatch
            e.expect(card, 90, "the tile agent's card")
            let line = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "agent-session-failure:\(session):")).firstMatch
            if i == 0 {
                XCTAssertTrue(e.until(20) { card.label.contains("Failed") || card.staticTexts["Failed"].exists }, "the card says failed: \(card.label)")
                XCTAssertFalse(line.exists, "no second line for the failure the card's state says")
                e.shot("nudge-\(mode)-01-failed")
                // the person sends it on: a prompt of their own, and its turn ends well
                _ = try await server.send("POST", "/api/xbin/term/sessions/\(session)/prompt", json: ["text": "carry on"])
            }
            e.expect(line, 90, "the failure's line under the card's state")
            let mark = e.app.descendants(matching: .any).matching(identifier: line.identifier.replacingOccurrences(of: "agent-session-failure:", with: "agent-session-failure-mark:")).firstMatch
            XCTAssertTrue(e.until(30) { line.label.contains("Resolved") && line.label.contains("sent on by you") }, "resolved, by its person: \(line.label)")
            XCTAssertTrue(line.label.contains("this demo's request budget (300) is used up"), "the error as it was: \(line.label)")
            XCTAssertTrue(mark.exists, "the mark, an element of its own")
            XCTAssertFalse(line.label.contains("·"), "no middots in the line: \(line.label)")
            e.wsScrollTo(card)
            e.shot("nudge-\(mode)-02-resolved")
            e.app.terminate()
        }
    }
}

extension E2E {
    /// Drags the scrolling content in front (a sheet's form) until
    /// `element`'s middle lies in the window's middle band — inside a sheet
    /// whether it fills a phone or is a card in an iPad's window. The drags
    /// start at the window's middle, where both are.
    func wsCentre(_ element: XCUIElement) {
        let w = app.windows.firstMatch.frame
        guard w.height > 0 else { return }
        var tries = 0
        while element.exists, tries < 8 {
            let y = (element.frame.midY - w.minY) / w.height
            if y >= 0.35, y <= 0.65 { return }
            let (a, b): (CGFloat, CGFloat) = y > 0.65 ? (0.6, 0.45) : (0.4, 0.55)
            app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: a)).press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: b)))
            _ = app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 0.4) // (the scroll settles)
            tries += 1
        }
    }
}
