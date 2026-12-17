#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Codex's "Sign in with ChatGPT" in the app (docs/agent-signins.md → "Codex:
/// sign in with ChatGPT"), against the scripted agent as codex-acp 2.15.0
/// behaves: an e2e xbind of its own run with XBIN_E2E_FAKE_ARGS="--require-login
/// --codex-auth --device-ms=20000 --account=codex" (session/new refused signed out; the code
/// "FAKE-12345" for the fake provider's own page https://example.invalid/device;
/// a ChatGPT login written into the home once the code is "entered"). Its
/// cases per home (`~/.fakeacp/device.json`, written through a hidden shell):
/// a page that isn't the provider's, a refusal. No real account; nothing
/// contacts a provider. Skipped on an xbind whose fake has no device sign-in.
///
/// - test01: the banner's one button; the sheet with the page as a link, the
///   code, its lifetime counting down, the CLI's warning; the gate (another
///   signed-in person: 403 and no code; no code in the session's events);
///   the page opens in Safari; done by itself, a turn works; Settings names
///   the home login, its Sign out runs the CLI's logout.
/// - test02: a page that isn't the provider's: plain text and the warning,
///   no Open; Cancel ends it (the route says none).
/// - test03: the provider refuses device codes: how to switch them on, Try again.
///
/// Screenshots: `codex-NN-<what>.png`.
final class XbinCodexSigninTests: XCTestCase {
    /// This run's tile (`trustedTile`): its sessions mount the account's real home.
    private var tile = ""
    static let code = "FAKE-12345"
    static let page = "https://example.invalid/device"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The suite's xbind: its fake offers a device sign-in, else the test is skipped.
    static func requireCodexShape(_ s: E2EServer) async throws {
        let fake = try await fakeProvider(s)
        if fake?["device"] == nil {
            throw XCTSkip("the e2e xbind's fake agent has no device sign-in: run with XBIN_E2E_FAKE_ARGS=\"--require-login --codex-auth --device-ms=20000 --account=codex\"")
        }
    }

    static func fakeProvider(_ s: E2EServer) async throws -> [String: Any]? {
        let list = try JSONSerialization.jsonObject(with: try await s.send("GET", "/api/xbin/agent/providers")) as? [[String: Any]] ?? []
        return list.first { $0["id"] as? String == "fake" }
    }

    /// Signed out, the device sign-in as the flags say (or `json` for this home), no session left.
    @MainActor private func reset(_ e: E2E, device json: String? = nil) async throws {
        for s in try await e.server.allSessions() { await e.server.end(s.id) }
        let write = json.map { "mkdir -p ~/.fakeacp && printf '%s' '\($0)' > ~/.fakeacp/device.json" } ?? "rm -f ~/.fakeacp/device.json"
        if tile.isEmpty {
            let s = e.server, t = try await s.trustedTile("cdx")
            tile = t.path
            addTeardownBlock { await s.drop(t) }
        }
        _ = try await e.server.shell(tile, "rm -rf ~/.codex; \(write)")
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }
    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// A new fake session on the tile, signed out: its banner offers Sign in with ChatGPT first.
    @MainActor private func signedOut(_ e: E2E, shot name: String? = nil) {
        e.newSession(tile, "Agent")
        let b = button(e, "device-signin-banner")
        XCTAssertTrue(b.waitForExistence(timeout: 60), "the signed-out session's banner offers the device sign-in")
        XCTAssertEqual(b.label, "Sign in with ChatGPT")
        XCTAssertTrue(e.containing("signs in in your home on this workspace").exists, "the banner says where the login goes")
        if let name { e.shot(name) }
    }

    @MainActor private func status(_ e: E2E) -> XCUIElement { any(e, "device-signin-status") }

    @MainActor
    func test01SignInWithChatGPT() async throws {
        let e = try E2E(self)
        try await Self.requireCodexShape(e.server)
        try await reset(e)
        let other = try await e.server.makeUser("codexpeer")
        let server = e.server
        addTeardownBlock { await server.removeUser(other.user) }
        e.launch()
        e.ensureWorkspace()
        signedOut(e, shot: "codex-01-banner")

        // one tap: the sheet opens on it, started
        button(e, "device-signin-banner").tap()
        let code = any(e, "device-signin-code")
        XCTAssertTrue(code.waitForExistence(timeout: 30), "the code")
        XCTAssertTrue(code.label.contains(Self.code), code.label)
        XCTAssertTrue(button(e, "device-signin-open").exists, "the provider's own page is a link")
        XCTAssertFalse(any(e, "device-signin-unrecognised").exists, "no warning on the provider's own page")
        XCTAssertEqual(any(e, "device-signin-lifetime").label, "The code works for 15 minutes.")
        XCTAssertTrue(any(e, "device-signin-expires").exists, "its lifetime counts down")
        XCTAssertTrue(any(e, "device-signin-warn").label.hasPrefix("Continue only if you started this login"), any(e, "device-signin-warn").label)
        XCTAssertTrue(button(e, "device-signin-copy-code").exists && button(e, "device-signin-cancel").exists)
        e.shot("codex-02-waiting")

        // the gate: the code reaches only the session's person
        let sessions = try await e.server.allSessions()
        let id = try XCTUnwrap(sessions.first?.id)
        let route = "/api/xbin/term/sessions/\(id)/signin/device"
        let again = try await e.server.raw("POST", route)
        XCTAssertTrue(again.status == 202 || again.status == 200, "asked again: \(again.status)")
        XCTAssertTrue(again.body.contains(Self.code), "asked again, the person gets the same code")
        for m in ["GET", "POST"] {
            let r = try await other.raw(m, route)
            XCTAssertTrue(r.status == 403 && !r.body.contains(Self.code), "another signed-in person: \(m) refused (\(r.status)), no code")
        }
        let mine = try await e.server.eventsText(session: id)
        XCTAssertFalse(mine.contains(Self.code), "the session's events hold no code")

        // the page opens in Safari, never in the app
        button(e, "device-signin-open").tap()
        let safari = XCUIApplication(bundleIdentifier: "com.apple.mobilesafari")
        XCTAssertTrue(safari.wait(for: .runningForeground, timeout: 20), "the sign-in page opens in Safari")
        e.app.activate()
        XCTAssertTrue(code.waitForExistence(timeout: 20), "back in the app, the code is still shown")

        // it finishes by itself (the fake: 20 s after the code went out)
        XCTAssertTrue(e.until(60) { (self.status(e).value as? String) == "done" }, "the sign-in finishes: \(status(e).label)")
        XCTAssertTrue(status(e).label.hasPrefix("Signed in to Fake agent (tests)."), status(e).label)
        e.shot("codex-03-done")
        button(e, "device-signin-done").tap()
        XCTAssertTrue(e.until(20) { !self.button(e, "device-signin-banner").exists }, "the banner goes once the session opens")
        await e.eventually("the route says done, no code", timeout: 10) {
            let st = try await e.server.raw("GET", route)
            return st.body.contains("\"done\"") && !st.body.contains(Self.code)
        }

        // a turn works on the new login, and its account says its plan in the header (--account=codex: ChatGPT Plus)
        e.sendToAgent("hello after the sign-in")
        XCTAssertTrue(e.containing("echo: hello after the sign-in").waitForExistence(timeout: 30), "a turn works on the new login")
        let plan = any(e, "agent-usage-plan")
        XCTAssertTrue(plan.waitForExistence(timeout: 30), "the header says the plan")
        XCTAssertEqual(plan.label, "ChatGPT Plus")
        e.shot("codex-04-header")

        // Settings → Coding agents names the home login, with its account; the email is this device's choice
        e.openCodingAgents()
        let fake = button(e, "coding-agent:fake")
        XCTAssertTrue(e.until(20) { fake.label.contains("ChatGPT, signed in in your home") }, "the row names the home login: \(fake.label)")
        let email = e.app.switches.matching(identifier: "usage-show-email").firstMatch
        XCTAssertTrue(email.waitForExistence(timeout: 10), "Show my account's email")
        XCTAssertEqual(email.value as? String, "1", "on by default")
        e.shot("codex-05-settings-row")
        // this device's choice, off first: the home login's row says its plan and no email (the page made anew each
        // time — a launch again — since a Form's lower sections and the way back differ between iPhone and iPad)
        e.setSwitch(email, false)
        fake.tap()
        let signOut = button(e, "own-login-signout:fake")
        // (its row is in the sign-ins section, under the agent's own: in reach once the page scrolled)
        XCTAssertTrue(signOut.waitForExistence(timeout: 20) || e.revealInList(signOut), "the home login's Sign out")
        XCTAssertTrue(e.revealInList(any(e, "usage-plan:home:fake")), "the home login's plan, in reach")
        XCTAssertEqual(any(e, "usage-plan:home:fake").label, "ChatGPT Plus")
        XCTAssertFalse(any(e, "usage-account:home:fake").exists && any(e, "usage-account:home:fake").label.contains("@"), "off: no email shown")
        e.shot("codex-07-email-off")
        // on again (the device's default, for the tests after; kept across a launch): the email shows
        e.openCodingAgents()
        e.setSwitch(e.app.switches.matching(identifier: "usage-show-email").firstMatch, true)
        button(e, "coding-agent:fake").tap()
        XCTAssertTrue(signOut.waitForExistence(timeout: 20) || e.revealInList(signOut), "the home login's Sign out")
        _ = e.revealInList(signOut)
        let account = any(e, "usage-account:home:fake")
        XCTAssertTrue(account.waitForExistence(timeout: 10) && account.label.contains("@"), "the account's email: \(account.label)")
        e.shot("codex-06-own-login")
        signOut.tap()
        let said = any(e, "own-login-said:fake")
        XCTAssertTrue(said.waitForExistence(timeout: 60), "Sign out says what the CLI said")
        XCTAssertTrue(said.label.localizedCaseInsensitiveContains("logged out"), said.label)
        e.shot("codex-08-signed-out")
        // signed out: a new session offers the sign-in again (from a Home without Settings over it)
        for s in try await e.server.allSessions() { await e.server.end(s.id) }
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        signedOut(e)
        for s in try await e.server.allSessions() { await e.server.end(s.id) }
    }

    @MainActor
    func test02ForeignPageAndCancel() async throws {
        let e = try E2E(self)
        try await Self.requireCodexShape(e.server)
        let foreign = "https://chatgpt.example.invalid/device"
        try await reset(e, device: #"{"url":"\#(foreign)"}"#)
        e.launch()
        e.ensureWorkspace()
        signedOut(e)
        button(e, "device-signin-banner").tap()
        let plain = any(e, "device-signin-url-plain")
        XCTAssertTrue(plain.waitForExistence(timeout: 30), "a page that isn't the provider's is plain text")
        XCTAssertEqual(plain.label, foreign)
        XCTAssertFalse(button(e, "device-signin-open").exists, "and no Open")
        XCTAssertEqual(any(e, "device-signin-unrecognised").label,
                       "xbin doesn't recognise this address: it isn't the provider's own sign-in page (example.invalid/device). Don't open it or enter the code there.")
        e.shot("codex-09-foreign-page")
        button(e, "device-signin-cancel").tap()
        XCTAssertTrue(e.until(10) { (self.status(e).value as? String) == "cancelled" }, "Cancel ends it")
        XCTAssertEqual(status(e).label, "The sign-in was cancelled.")
        XCTAssertTrue(button(e, "device-signin-retry").exists && button(e, "device-signin-terminal").exists, "Try again, and the other ways")
        let sessions = try await e.server.allSessions()
        let id = try XCTUnwrap(sessions.first?.id)
        await e.eventually("the route says none", timeout: 10) {
            let st = try await e.server.raw("GET", "/api/xbin/term/sessions/\(id)/signin/device")
            return st.body.contains("\"none\"") && !st.body.contains(Self.code)
        }
        e.shot("codex-10-cancelled")
        try await reset(e)
    }

    @MainActor
    func test03Refused() async throws {
        let e = try E2E(self)
        try await Self.requireCodexShape(e.server)
        try await reset(e, device: #"{"refuse":true}"#)
        let provider = try await Self.fakeProvider(e.server)
        let enable = try XCTUnwrap(provider?["device"] as? [String: Any])["enable"] as? String ?? ""
        XCTAssertFalse(enable.isEmpty, "the provider says how to switch device codes on")
        e.launch()
        e.ensureWorkspace()
        signedOut(e)
        button(e, "device-signin-banner").tap()
        XCTAssertTrue(e.until(30) { (self.status(e).value as? String) == "failed" }, "refused: \(status(e).label)")
        XCTAssertEqual(status(e).label, enable)
        XCTAssertTrue(button(e, "device-signin-retry").exists, "Try again")
        XCTAssertFalse(any(e, "device-signin-code").exists, "no code")
        e.shot("codex-11-refused")
        try await reset(e)
    }
}
