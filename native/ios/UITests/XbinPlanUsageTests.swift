#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Plan usage and the account's name in the app (D360; docs/agent-signins.md →
/// "Plan usage and the account"), against the scripted agent shaped as
/// claude-agent-acp 0.117.1 reports them: the e2e account's home holds
/// `~/.fakeacp/account.json` ("Claude Max", an email) and `quota.json` (the
/// 5-hour window at 23 %, the weekly at 41.5 %) — written through a hidden
/// shell, removed after — and its scripts move the windows (`quota 85`) or
/// use them up (`quota-out`: the turn refused -32003). No real account.
///
/// - test01: the agent screen's header — the plan, the meter that binds, a
///   warning, "Plan limit reached" and when it resets; Settings → Coding
///   agents' row carries the limit.
/// - test02: a saved Claude token (a setup-token): "Claude subscription" and
///   "usage appears after the first turn", no email.
///
/// Skipped on an xbind whose fake is Codex-shaped (XbinCodexSigninTests'
/// own: its sign-ins can't save a setup-token). Screenshots: `usage-NN-<what>.png`.
final class XbinPlanUsageTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The suite's xbind (its fake Claude-shaped, else skipped); whatever the
    /// test does, the home loses the account and no session is left after it
    /// (later suites see none of it).
    @MainActor private func begin(_ e: E2E) async throws {
        let fake = try await XbinCodexSigninTests.fakeProvider(e.server)
        if fake == nil || fake?["device"] != nil { throw XCTSkip("the e2e xbind's fake agent is Codex-shaped (XbinCodexSigninTests' xbind)") }
        let s = e.server
        addTeardownBlock {
            _ = try? await s.shell(Self.tile, "rm -f ~/.fakeacp/account.json ~/.fakeacp/quota.json")
            for x in (try? await s.allSessions()) ?? [] { await s.end(x.id) }
        }
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }

    @MainActor
    func test01HeaderMeterAndLimit() async throws {
        let e = try E2E(self)
        try await begin(e)
        for x in try await e.server.allSessions() { await e.server.end(x.id) }
        let account = #"{"label":"Claude Max","email":"ada@example.test","organization":"Example Org","plan":"max"}"#
        _ = try await e.server.shell(Self.tile, "mkdir -p ~/.fakeacp && printf '%s' '\(account)' > ~/.fakeacp/account.json && printf '%s' '{\"five_hour\":23,\"seven_day\":41.5}' > ~/.fakeacp/quota.json")
        e.launch()
        e.ensureWorkspace()
        e.newSession(Self.tile, "Agent")
        e.sendToAgent("hello")
        XCTAssertTrue(e.containing("echo: hello").waitForExistence(timeout: 30), "a turn")

        // the plan and the meter that binds (the weekly window, the fuller)
        let plan = any(e, "agent-usage-plan")
        XCTAssertTrue(plan.waitForExistence(timeout: 30), "the header says the plan")
        XCTAssertEqual(plan.label, "Claude Max")
        let weekly = any(e, "usage-meter:seven_day")
        XCTAssertTrue(weekly.waitForExistence(timeout: 10) && weekly.label.contains("42%"), "the meter that binds: \(weekly.label)")
        XCTAssertFalse(any(e, "agent-usage-header").label.contains("ada@example.test"), "no email in the header")
        e.shot("usage-01-header")

        // the 5-hour window at 85 %: it binds now, warned
        e.sendToAgent("quota 85")
        XCTAssertTrue(e.containing("quota: 85").waitForExistence(timeout: 30), "the script ran")
        let fiveHour = any(e, "usage-meter:five_hour")
        XCTAssertTrue(e.until(20) { fiveHour.exists && fiveHour.label.contains("85%") }, "the 5-hour window binds: \(fiveHour.label)")
        XCTAssertTrue(fiveHour.label.contains("resets in"), "with its reset: \(fiveHour.label)")
        e.shot("usage-02-warning")

        // used up: the turn refused, the header says the limit and when it resets
        e.sendToAgent("quota-out")
        let limit = any(e, "usage-exceeded")
        XCTAssertTrue(limit.waitForExistence(timeout: 30), "Plan limit reached")
        XCTAssertEqual(limit.label, "Plan limit reached")
        XCTAssertTrue(any(e, "usage-exceeded-reset").label.hasPrefix("resets in"), any(e, "usage-exceeded-reset").label)
        XCTAssertTrue(e.containing("usage limit").waitForExistence(timeout: 10), "the turn's own sentence says it")
        e.shot("usage-03-limit")

        // Settings → Coding agents: the fake's row carries the limit
        e.openCodingAgents()
        let fake = e.app.buttons.matching(identifier: "coding-agent:fake").firstMatch
        XCTAssertTrue(e.until(20) { fake.label.contains("Plan limit reached") }, "the row carries the limit: \(fake.label)")
        XCTAssertTrue(e.app.switches.matching(identifier: "usage-show-email").firstMatch.exists, "Show my account's email")
        e.shot("usage-04-settings")
    }

    @MainActor
    func test02SetupTokenSaysWhatItCannot() async throws {
        let e = try E2E(self)
        try await begin(e)
        let made = try JSONSerialization.jsonObject(with: try await e.server.send("POST", "/api/xbin/agent/signins",
                                                    json: ["harness": "fake", "secret": "sk-ant-oat01-e2e-usage-token", "name": "Usage token"])) as? [String: Any]
        let id = try XCTUnwrap((made?["signin"] as? [String: Any])?["id"] as? String ?? made?["id"] as? String, "the saved sign-in's id: \(String(describing: made))")
        let server = e.server
        addTeardownBlock { _ = try? await server.send("DELETE", "/api/xbin/agent/signins/\(id)") }
        e.launch()
        e.ensureWorkspace()
        e.openCodingAgents()
        e.app.buttons.matching(identifier: "coding-agent:fake").firstMatch.tap()
        let plan = any(e, "usage-plan:saved:\(id)")
        XCTAssertTrue(plan.waitForExistence(timeout: 20), "the saved token's row says its plan")
        XCTAssertEqual(plan.label, "Claude subscription")
        XCTAssertEqual(any(e, "usage-note:saved:\(id)").label, "usage appears after the first turn")
        XCTAssertFalse(any(e, "usage-account:saved:\(id)").exists, "a token has no email")
        e.shot("usage-05-setup-token")
    }
}
