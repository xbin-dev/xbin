import Foundation
import XCTest

/// One Touch ID prompt at a time, for the workspace that is open (D408). The
/// report of 2026-12-23: two workspaces in the app, their sessions run out,
/// and the prompt went from one to the other without end — each cancelled
/// the other's, and each one that went away made the app "active", which
/// started every workspace again.
///
/// A simulator signs without a prompt, so the app launches with Debug's
/// `-XbinFakePrompt YES` (App/Model/FakePrompt.swift): a stand-in over the
/// whole app that behaves as the system's does — a second one cancels the
/// first, and one that goes away makes the scene active — and that lists
/// every prompt shown (`fake-prompts`). The app has two workspaces: the e2e
/// xbind under two accounts, each with its own device key, session, live
/// updates and push registration, as two servers would be. Each test
/// launches with both sessions gone (`-XbinForgetSessions YES`) and push
/// allowed, so all three that can start a sign-in do.
///
/// "It loads" is a screen seeded on the server while the app wasn't running:
/// nothing the device keeps can draw it.
final class XbinSignInPromptTests: XCTestCase {
    /// How long "no further prompt" is watched for.
    static let quiet: TimeInterval = 20

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The two workspaces are forgotten after the class (left behind, they would be the next fresh start's leftovers).
    override class func tearDown() {
        MainActor.assumeIsolated {
            guard second != nil else { return }
            second = nil
            E2E.forgetFreshWorkspaces()
        }
    }

    /// The second workspace's account, once the app has both.
    @MainActor private static var second: E2EServer?

    // MARK: The tests

    /// A launch: one prompt, for the workspace open in front, which stands
    /// until it is answered; confirmed, that workspace loads and nobody asks
    /// again. The other is never asked for.
    @MainActor
    func test01LaunchAsksOnceForTheOpenWorkspace() async throws {
        let e = try E2E(self)
        let (open, other) = try await launchedWithSessionsGone(e)
        XCTAssertTrue(e.until(60) { !self.prompts(e).isEmpty }, "a prompt: \(line(e))")
        e.shot("prompt-01-launch")
        // nobody touches it for a while: it stays, and no other comes
        var seen = watch(e, 10)
        e.shot("prompt-02-launch-stands")
        XCTAssertEqual(seen, ["\(open.user) up"], "\(seen.count) prompts within 10 s of the first, nobody answering")
        XCTAssertTrue(e.element("fake-prompt-reason").label.hasPrefix("Sign in to "), "the reason the app gives iOS")
        answer(e, "confirm")
        loads(e, open)
        seen = watch(e, Self.quiet)
        e.shot("prompt-03-launch-loaded")
        XCTAssertEqual(seen, ["\(open.user) confirmed"], "\(seen.count) prompts within \(Int(Self.quiet)) s of the answer; never \(other.user)'s")
        loads(e, open)
    }

    /// The other workspace, opened: one prompt, for that one. Back to the
    /// first, whose session is there: none.
    @MainActor
    func test02OpeningTheOtherAsksForIt() async throws {
        let e = try E2E(self)
        let (open, other) = try await launchedWithSessionsGone(e)
        XCTAssertTrue(e.until(60) { !self.prompts(e).isEmpty }, "a prompt: \(line(e))")
        answer(e, "confirm")
        loads(e, open)
        switchTo(e, other)
        XCTAssertTrue(e.until(30) { self.prompts(e).count > 1 }, "opened, it asks: \(line(e))")
        e.shot("prompt-04-other-opened")
        var seen = watch(e, 5)
        XCTAssertEqual(seen, ["\(open.user) confirmed", "\(other.user) up"], "one more, for the one opened")
        answer(e, "confirm")
        loads(e, other)
        seen = watch(e, Self.quiet)
        e.shot("prompt-05-other-loaded")
        XCTAssertEqual(seen, ["\(open.user) confirmed", "\(other.user) confirmed"], "no further prompt")
        switchTo(e, open)
        loads(e, open)
        XCTAssertEqual(watch(e, 5), seen, "back to the first: it is signed in")
    }

    /// Cancel is an answer: no second prompt, the bar says so, and its Try
    /// again asks once.
    @MainActor
    func test03CancelIsNotFollowedByAnother() async throws {
        let e = try E2E(self)
        let (open, _) = try await launchedWithSessionsGone(e)
        XCTAssertTrue(e.until(60) { !self.prompts(e).isEmpty }, "a prompt: \(line(e))")
        answer(e, "cancel")
        var seen = watch(e, Self.quiet)
        e.shot("prompt-06-cancelled")
        XCTAssertEqual(seen, ["\(open.user) cancelled"], "\(seen.count) prompts within \(Int(Self.quiet)) s of Cancel")
        XCTAssertTrue(e.containing("Sign-in cancelled.").exists, "the bar says why")
        let again = e.app.buttons["Try again"]
        XCTAssertTrue(e.hittableInWindow(again), "…and has Try again")
        again.tap()
        XCTAssertTrue(e.until(30) { self.prompts(e).count > 1 }, "Try again asks: \(line(e))")
        seen = watch(e, 5)
        XCTAssertEqual(seen, ["\(open.user) cancelled", "\(open.user) up"], "once")
        answer(e, "confirm")
        loads(e, open)
        XCTAssertFalse(again.exists, "the bar is gone")
        seen = watch(e, Self.quiet)
        e.shot("prompt-07-tried-again")
        XCTAssertEqual(seen, ["\(open.user) cancelled", "\(open.user) confirmed"], "no further prompt")
    }

    /// Cancelled, then away and back: coming back to the app asks once more,
    /// for the open workspace only.
    @MainActor
    func test04BackFromTheBackgroundAsksOnceMore() async throws {
        let e = try E2E(self)
        let (open, _) = try await launchedWithSessionsGone(e)
        XCTAssertTrue(e.until(60) { !self.prompts(e).isEmpty }, "a prompt: \(line(e))")
        answer(e, "cancel")
        XCTAssertEqual(watch(e, 5), ["\(open.user) cancelled"])
        e.toBackground()
        e.app.activate()
        XCTAssertTrue(e.until(30) { self.prompts(e).count > 1 }, "back in the app, it asks: \(line(e))")
        XCTAssertEqual(watch(e, 10), ["\(open.user) cancelled", "\(open.user) up"], "once")
        answer(e, "confirm")
        loads(e, open)
        XCTAssertEqual(watch(e, Self.quiet), ["\(open.user) cancelled", "\(open.user) confirmed"], "no further prompt")
        e.shot("prompt-08-back-loaded")
    }

    /// The app's own lock ("Require Face ID to open") takes its turn with the
    /// sign-ins: its prompt alone, no second one by itself after Cancel, no
    /// workspace's before it is unlocked, and then one, for the open one.
    @MainActor
    func test05TheLockComesFirst() async throws {
        let e = try E2E(self)
        let (open, _) = try await launchedWithSessionsGone(e, ["-appLock", "YES"])
        XCTAssertTrue(e.until(60) { !self.prompts(e).isEmpty }, "the lock's prompt: \(line(e))")
        XCTAssertEqual(watch(e, 5), ["lock up"], "the lock's prompt alone")
        e.shot("prompt-09-lock")
        answer(e, "cancel")
        XCTAssertEqual(watch(e, 10), ["lock cancelled"], "cancelled: locked, and nothing asks")
        let unlock = e.app.buttons["Unlock"]
        XCTAssertTrue(unlock.exists && unlock.isHittable, "the lock's Unlock")
        e.shot("prompt-10-locked")
        unlock.tap()
        XCTAssertTrue(e.until(10) { self.prompts(e).count > 1 }, "Unlock asks: \(line(e))")
        answer(e, "confirm")
        XCTAssertTrue(e.until(30) { self.prompts(e).count > 2 }, "unlocked, the open workspace asks: \(line(e))")
        XCTAssertEqual(watch(e, 5), ["lock cancelled", "lock confirmed", "\(open.user) up"], "one, for the open one")
        answer(e, "confirm")
        loads(e, open)
        XCTAssertEqual(watch(e, Self.quiet), ["lock cancelled", "lock confirmed", "\(open.user) confirmed"], "no further prompt")
        e.shot("prompt-11-unlocked-loaded")
    }

    /// A cold start with the session gone never ends up idle: the window
    /// shows the workspace a moment before the app is active, and what asked
    /// too early goes on once it is. Every launch gets its prompt, one, for
    /// the open workspace.
    @MainActor
    func test06EveryColdStartAsks() async throws {
        let e = try E2E(self)
        for n in 1...6 {
            let (open, _) = try await launchedWithSessionsGone(e)
            XCTAssertTrue(e.until(30) { !self.prompts(e).isEmpty }, "launch \(n) asks: \(line(e))")
            XCTAssertEqual(watch(e, 3), ["\(open.user) up"], "launch \(n)")
            if n % 2 == 0 { // (answered as soon as it is there, too)
                answer(e, "confirm")
                loads(e, open)
                XCTAssertEqual(prompts(e), ["\(open.user) confirmed"], "launch \(n)")
            }
        }
    }

    // MARK: The two workspaces

    /// The app with both workspaces and neither session, just launched (with
    /// `extra` arguments): the account whose workspace is open, and the
    /// other. Each has a new screen the app hasn't seen (``loads(_:_:file:line:)``).
    @MainActor
    private func launchedWithSessionsGone(_ e: E2E, _ extra: [String] = []) async throws -> (open: E2EServer, other: E2EServer) {
        let second = try await bothWorkspaces(e)
        e.app.terminate()
        screen = "prompt\(Int.random(in: 100_000...999_999))"
        for s in [e.server, second] {
            let tile = E2EServer.tile("apps/welcome", 0, 0, (0, 4, 2))
            let own: [String: Any] = ["id": screen, "name": "\(s.user) \(screen)", "mode": "mobile", "parked": true,
                                      "arrange": ["mobile": ["v": 1]], "tiles": [tile]]
            try await s.seedLayout(["screens": [own], "active": screen, "side": ["folders": []]])
        }
        // Push allowed, with a token: a registration for every workspace, whose request can start a sign-in too.
        // Its relay is this run's own (XBIN_E2E_PUSH) or none that answers: never the project's.
        let relay = ProcessInfo.processInfo.environment["XBIN_E2E_PUSH_RELAY"].flatMap { $0.isEmpty ? nil : $0 } ?? "http://127.0.0.1:1"
        e.app.launchArguments = ["-XbinFakePrompt", "YES", "-XbinForgetSessions", "YES", "-XbinFreshStart", "YES", "-XbinFreshKeep", "YES",
                                 "-pushRelay", relay, "-XbinPushPermission", "authorized", "-XbinFakeAPNsToken", String(repeating: "ab", count: 32)] + extra
        e.launch()
        XCTAssertTrue(e.until(30) { [e.server.user, second.user].contains(self.front(e)) }, "a workspace in front: \(line(e))")
        return front(e) == second.user ? (second, e.server) : (e.server, second)
    }

    /// The screen of this launch, on Home once the workspace was read.
    private var screen = ""

    /// Signed in twice, as a person adds a second workspace (the switcher's
    /// Add a workspace), once for the class.
    @MainActor
    private func bothWorkspaces(_ e: E2E) async throws -> E2EServer {
        if let s = Self.second { return s }
        let s = try await e.server.makeUser("prompt")
        e.launchFresh()
        XCTAssertTrue(e.app.buttons["Log in"].waitForExistence(timeout: 30))
        e.signIn()
        let add = e.app.buttons["Add a workspace"]
        XCTAssertTrue(e.openSwitcher(showing: add), "the switcher's Add a workspace")
        add.tap()
        XCTAssertTrue(e.app.buttons["Cancel"].waitForExistence(timeout: 10), "Log in, in a sheet")
        e.enterAddress(s.address)
        let user = e.element("Username", in: e.app.textFields)
        XCTAssertTrue(user.waitForExistence(timeout: 30), "the password form")
        e.fill(user, s.user)
        let password = e.element("Password", in: e.app.secureTextFields)
        password.tap()
        password.typeText(s.password + "\n")
        XCTAssertTrue(e.app.buttons["Cancel"].waitForNonExistence(timeout: 60), "the sheet closes")
        e.dismissSavePassword()
        XCTAssertTrue(e.openSwitcher(showing: row(e, s)), "both in the switcher")
        XCTAssertTrue(row(e, e.server).exists, "both in the switcher")
        Self.second = s
        return s
    }

    /// The switcher's row of an account's workspace (the e2e account's name is E2E Tester, makeUser's E2E <prefix>).
    @MainActor private func row(_ e: E2E, _ s: E2EServer) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", s.user == e.server.user ? "E2E Tester" : "E2E prompt",
                                           s.url.host ?? "127.0.0.1")).firstMatch
    }

    @MainActor private func switchTo(_ e: E2E, _ s: E2EServer, file: StaticString = #filePath, line: UInt = #line) {
        let r = row(e, s)
        guard e.openSwitcher(showing: r, file: file, line: line) else { return }
        r.tap()
        XCTAssertTrue(e.until(10) { self.front(e) == s.user }, "\(s.user)'s workspace is open", file: file, line: line)
    }

    /// The workspace in front was read from the server: this launch's screen
    /// is on its Home, with no mark left, no error and no sign-in bar.
    @MainActor private func loads(_ e: E2E, _ s: E2EServer, file: StaticString = #filePath, line: UInt = #line) {
        let row = e.screenRow(screen)
        let marks = ["refreshing-mark", "failed-mark", "offline-mark", "home-error"].map { e.element($0) }
        let ok = e.until(45) { row.exists && row.label.contains(s.user) && !marks.contains { $0.exists } }
        if !ok { e.shot("prompt-not-loaded") }
        XCTAssertTrue(ok, "\(s.user)'s workspace loads (screen \(row.exists), \(marks.filter(\.exists).map(\.identifier))); \(self.line(e))", file: file, line: line)
        XCTAssertFalse(e.app.buttons["Try again"].exists, "no sign-in bar", file: file, line: line)
    }

    // MARK: The prompts

    /// The stand-in's list as it reads: `front=<account>|1 <account> up|…`.
    @MainActor private func line(_ e: E2E) -> String {
        let el = e.app.descendants(matching: .any).matching(identifier: "fake-prompts").firstMatch
        return el.exists ? el.label : "(no list)"
    }

    @MainActor private func front(_ e: E2E) -> String {
        line(e).split(separator: "|").first.map { String($0.dropFirst("front=".count)) } ?? ""
    }

    /// Every prompt since the launch: `<account> <up, confirmed, cancelled, replaced or left>`.
    @MainActor private func prompts(_ e: E2E) -> [String] {
        line(e).split(separator: "|").dropFirst().map { $0.split(separator: " ").dropFirst().joined(separator: " ") }
    }

    /// The prompts after `seconds` more, whatever came.
    @MainActor private func watch(_ e: E2E, _ seconds: TimeInterval) -> [String] {
        _ = e.until(seconds) { false }
        let all = prompts(e)
        print("xbin-e2e: prompts after \(Int(seconds)) s: \(line(e))")
        return all
    }

    /// Confirm or Cancel, on the prompt in front.
    @MainActor private func answer(_ e: E2E, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let button = e.app.buttons.matching(identifier: "fake-prompt-\(what)").firstMatch
        XCTAssertTrue(e.until(5) { self.prompts(e).last?.hasSuffix(" up") == true && button.exists && button.isHittable }, "the prompt's \(what)",
                      file: file, line: line)
        let n = prompts(e).count
        button.tap()
        // (that one: the lock's is followed by the open workspace's at once)
        XCTAssertTrue(e.until(5) { let all = self.prompts(e); return all.count >= n && !all[n - 1].hasSuffix(" up") }, "answered: \(self.line(e))",
                      file: file, line: line)
    }
}
