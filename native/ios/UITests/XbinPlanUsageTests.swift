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

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The suite's xbind (its fake Claude-shaped, else skipped).
    @MainActor private func begin(_ e: E2E) async throws {
        let fake = try await XbinCodexSigninTests.fakeProvider(e.server)
        if fake == nil || fake?["device"] != nil { throw XCTSkip("the e2e xbind's fake agent is Codex-shaped (XbinCodexSigninTests' xbind)") }
    }

    /// A trusted tile of the test's (its sessions mount the real home) whose
    /// home has the fake's own login (`~/.fakeacp/credentials`: the session
    /// runs on it, not the workspace's connector — which has no plan) and the
    /// account; whatever the test does, the home loses all three and no
    /// session is left (later suites see none of it).
    @MainActor private func homeWithAccount(_ e: E2E) async throws -> String {
        let s = e.server
        for x in try await s.allSessions() { await s.end(x.id) }
        let t = try await s.trustedTile("usage")
        let tile = t.path
        addTeardownBlock { await s.drop(t) } // (teardown blocks run last-first: this one after the one below)
        addTeardownBlock {
            // the plan's limit lifted (a snapshot with nothing used up): xbind keeps the last word in memory, and
            // a later suite's Settings shouldn't say "Plan limit reached" for the fake
            if let id = try? await s.startAgent(cwd: tile) { try? await s.prompt(id, "quota 10"); _ = try? await s.waitForTurnEnd(id, timeout: 30) }
            _ = try? await s.shell(tile, "rm -f ~/.fakeacp/account.json ~/.fakeacp/quota.json ~/.fakeacp/credentials")
            for x in (try? await s.allSessions()) ?? [] { await s.end(x.id) }
        }
        let account = #"{"label":"Claude Max","email":"ada@example.test","organization":"Example Org","plan":"max"}"#
        _ = try await s.shell(tile, "mkdir -p ~/.fakeacp && printf '%s' '\(account)' > ~/.fakeacp/account.json && printf '%s' '{\"five_hour\":23,\"seven_day\":41.5}' > ~/.fakeacp/quota.json && echo e2e > ~/.fakeacp/credentials")
        return tile
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }

    @MainActor
    func test01HeaderMeterAndLimit() async throws {
        let e = try E2E(self)
        try await begin(e)
        let tile = try await homeWithAccount(e)
        e.launch()
        e.ensureWorkspace()
        e.newSession(tile, "Agent")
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

        // Settings → Coding agents: the fake's row carries the limit; opened, the home login's row its account
        e.openCodingAgents()
        let fake = e.app.buttons.matching(identifier: "coding-agent:fake").firstMatch
        XCTAssertTrue(e.until(20) { fake.label.contains("Plan limit reached") }, "the row carries the limit: \(fake.label)")
        let email = e.app.switches.matching(identifier: "usage-show-email").firstMatch
        XCTAssertTrue(email.exists && email.value as? String == "1", "Show my account's email, on")
        e.shot("usage-04-settings")
        fake.tap()
        let acct = any(e, "usage-account:home:fake")
        XCTAssertTrue(acct.waitForExistence(timeout: 20), "the home login's account")
        XCTAssertEqual(acct.label, "ada@example.test")
        XCTAssertEqual(any(e, "usage-plan:home:fake").label, "Claude Max")
        e.shot("usage-05-home-login")
        e.back(from: "Fake agent (tests)")
        email.tap()
        XCTAssertTrue(e.until(5) { email.value as? String == "0" }, "the switch turns off")
        fake.tap()
        XCTAssertTrue(any(e, "usage-plan:home:fake").waitForExistence(timeout: 20))
        XCTAssertFalse(any(e, "usage-account:home:fake").exists, "off: no email (and no name to show instead)")
        e.shot("usage-06-email-off")
        e.back(from: "Fake agent (tests)")
        email.tap() // (back on: this device's default, for the tests after)
        XCTAssertTrue(e.until(5) { email.value as? String == "1" })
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
        e.shot("usage-07-setup-token")
    }
}
