#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Switching the sign-in of an open coding-agent session (D361; docs/
/// agent-signins.md → Switching an open session) on the agent screen,
/// against the scripted agent (it signs in as Claude Code does: a saved token
/// in its environment; `whoami` says which). The web harness's world
/// (agentsigninswitch.js): two saved sign-ins of the fake, Personal (the
/// default) and Work — obvious fakes; a trusted tile of the test's whose home
/// holds the fake's own login (`~/.fakeacp/credentials`); the workspace's
/// models (the bundle's xbind runs its connector). No real account anywhere.
///
/// - test01: the menu (Personal ticked, Work, the home's login, the
///   workspace's models; Add a sign-in…, Sign-ins…; no "·"); Work chosen —
///   this session restarts in place on it, its line and its notice say so,
///   the default is still Personal, the other session the same one; then the
///   home's login and the workspace's models; Add re-reads the menu.
/// - test02: a turn at work — the switch waits (the working mark, Cancel),
///   goes once the turn ended; Switch now stops the turn after asking.
/// - test03: a switch that starts a new conversation is asked first (forced:
///   -XbinSwitchConversationNew — the scripted agent always reopens).
/// - test04: an untrusted tile: its saved sign-ins wait for the trust, said
///   with where it is answered (the web).
/// - test05: a refused sign-in is shown greyed with its words (an xbind whose
///   fake has --require-login, else skipped).
/// - test06: a sub-agent's line is plain, its reason on a tap.
/// - test07: another person's session: no menu.
///
/// Screenshots: `switch-NN-<what>.png`.
final class XbinSigninSwitchTests: XCTestCase {

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    struct World: Sendable {
        let tile: String
        let personal: String
        let work: String
        /// Two sessions on Personal: `other` is never switched.
        let other: String
        let first: String
    }

    static let personalKey = "sk-ant-oat01-FAKEFAKE-e2e-switch-personal-0001"
    static let workKey = "sk-ant-oat01-FAKEFAKE-e2e-switch-work-0002"

    /// The world above; whatever the test does, the sessions, the saved
    /// sign-ins, the home's login and the tile go after it.
    @MainActor private func world(_ e: E2E, sessions: Bool = true) async throws -> World {
        let s = e.server
        let fake = try await XbinCodexSigninTests.fakeProvider(s)
        if fake == nil || fake?["device"] != nil { throw XCTSkip("the e2e xbind's fake agent is Codex-shaped (XbinCodexSigninTests' xbind)") }
        for x in try await s.allSessions() { await s.end(x.id) }
        try await Self.dropFakeSignins(s)
        let t = try await s.trustedTile("switch")
        addTeardownBlock { await s.drop(t) } // (teardown blocks run last-first: this one after the one below)
        addTeardownBlock {
            _ = try? await s.shell(t.path, "rm -f ~/.fakeacp/credentials")
            for x in (try? await s.allSessions()) ?? [] { await s.end(x.id) }
            try? await Self.dropFakeSignins(s)
        }
        _ = try await s.shell(t.path, "mkdir -p ~/.fakeacp && echo e2e > ~/.fakeacp/credentials")
        let personal = try await Self.save(s, Self.personalKey, "Personal")
        let work = try await Self.save(s, Self.workKey, "Work")
        guard sessions else { return World(tile: t.path, personal: personal, work: work, other: "", first: "") }
        let other = try await s.startAgent(cwd: t.path)
        let first = try await s.startAgent(cwd: t.path)
        for id in [other, first] {
            try await s.prompt(id, "hello")
            let done = try await s.waitForTurnEnd(id, timeout: 60)
            XCTAssertTrue(done, "a first turn on \(id)")
        }
        return World(tile: t.path, personal: personal, work: work, other: other, first: first)
    }

    static func save(_ s: E2EServer, _ secret: String, _ name: String) async throws -> String {
        let made = try JSONSerialization.jsonObject(with: try await s.send("POST", "/api/xbin/agent/signins",
                                                    json: ["harness": "fake", "secret": secret, "name": name])) as? [String: Any]
        return try XCTUnwrap((made?["signin"] as? [String: Any])?["id"] as? String ?? made?["id"] as? String, "the saved sign-in's id")
    }

    /// The account's saved sign-ins of the fake (GET /agent/signins).
    static func fakeSaved(_ s: E2EServer) async throws -> [[String: Any]] {
        let j = try JSONSerialization.jsonObject(with: try await s.send("GET", "/api/xbin/agent/signins")) as? [String: Any]
        let h = (j?["harnesses"] as? [[String: Any]] ?? []).first { $0["id"] as? String == "fake" }
        return h?["signins"] as? [[String: Any]] ?? []
    }

    static func dropFakeSignins(_ s: E2EServer) async throws {
        for sg in try await fakeSaved(s) { if let id = sg["id"] as? String { _ = try? await s.send("DELETE", "/api/xbin/agent/signins/\(id)") } }
    }

    /// The session's status and its unanswered permission requests' ids (GET /term/sessions/<id>).
    static func state(_ s: E2EServer, _ id: String) async throws -> (status: String, pids: [String]) {
        let j = try JSONSerialization.jsonObject(with: try await s.send("GET", "/api/xbin/term/sessions/\(id)")) as? [String: Any]
        let st = (j?["session"] as? [String: Any])?["status"] as? String ?? ""
        return (st, (j?["permissions"] as? [[String: Any]] ?? []).compactMap { $0["pid"] as? String })
    }

    /// The live sessions on the test's tile but `other` (the one switched has a new id each time).
    static func switched(_ s: E2EServer, _ w: World) async throws -> [String] {
        try await s.sessions(cwd: w.tile).filter { $0.kind == "agent" && $0.id != w.other }.map(\.id)
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }
    @MainActor private func anchor(_ e: E2E) -> XCUIElement { any(e, "agent-signin-switch") }
    @MainActor private func row(_ e: E2E, _ use: String) -> XCUIElement { any(e, "agent-switch-row-\(use)") }

    @MainActor private func open(_ e: E2E, _ id: String) {
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(id)")!)
    }

    @MainActor private func openMenu(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let a = anchor(e)
        XCTAssertTrue(a.waitForExistence(timeout: 40), "the sign-in line's switch", file: file, line: line)
        e.settled(a)
        a.tap()
        XCTAssertTrue(any(e, "agent-switch-add").waitForExistence(timeout: 15), "the menu", file: file, line: line)
    }

    /// The menu is as big as what it holds — no empty box under its actions — and sits under the anchor,
    /// clear of the top bar (a popover the system put beside the anchor covered Home, 2026-12-18).
    @MainActor private func fits(_ e: E2E, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let menu = e.app.scrollViews["agent-switch-menu"], actions = any(e, "agent-switch-list"), a = anchor(e)
        XCTAssertTrue(menu.waitForExistence(timeout: 10), "the menu's scroll view", file: file, line: line)
        e.settled(menu)
        let (m, l, an) = (menu.frame, actions.frame, a.frame)
        print("xbin-e2e fit \(what): menu \(m) actions \(l) anchor \(an)")
        let under = m.maxY - l.maxY
        if under < 0 || under > 64 || m.minY < an.maxY - 1 { e.shot("fit-\(what.replacingOccurrences(of: " ", with: "-"))") }
        XCTAssertTrue(under >= 0 && under <= 64, "\(what): as tall as its content (\(under) pt under the actions: menu \(m), actions \(l))", file: file, line: line)
        XCTAssertGreaterThanOrEqual(m.minY, an.maxY - 1, "\(what): under the anchor, not over the top bar (menu \(m), anchor \(an))", file: file, line: line)
    }

    @MainActor private func choose(_ e: E2E, _ use: String, file: StaticString = #filePath, line: UInt = #line) {
        let r = row(e, use)
        XCTAssertTrue(r.waitForExistence(timeout: 15) && r.isEnabled, "the row \(use), choosable", file: file, line: line)
        r.tap()
    }

    /// The anchor names `prefix` (the session restarted on it and the menu was read again).
    @MainActor private func anchorSays(_ e: E2E, _ prefix: String, _ timeout: TimeInterval = 45) -> Bool {
        e.until(timeout) { let a = self.anchor(e); return a.exists && a.label.hasPrefix(prefix) }
    }

    @MainActor
    func test01MenuSwitchesThisSessionOnly() async throws {
        let e = try E2E(self)
        let w = try await world(e)
        let s = e.server
        e.launch()
        e.ensureWorkspace()
        open(e, w.first)
        XCTAssertTrue(anchorSays(e, "Personal"), "the line names the sign-in in use: \(anchor(e).label)")
        openMenu(e)
        let personal = row(e, w.personal), work = row(e, w.work), home = row(e, "home"), models = row(e, "connector")
        XCTAssertTrue(personal.exists && personal.isSelected && personal.label.contains("in use"), "Personal ticked: \(personal.label)")
        XCTAssertTrue(work.exists && work.isEnabled && !work.isSelected && work.label.contains("token"), "Work offered: \(work.label)")
        XCTAssertTrue(home.exists && home.isEnabled && home.label.contains("own login"), "the home's own login: \(home.label)")
        XCTAssertTrue(models.exists && models.isEnabled && models.label.contains("Workspace models"), "the workspace's models: \(models.label)")
        XCTAssertTrue(any(e, "agent-switch-list").exists, "Sign-ins…")
        for r in [personal, work, home, models] { XCTAssertFalse(r.label.contains("·"), "no middle dot: \(r.label)") }
        XCTAssertFalse(any(e, "agent-switch-fresh").exists, "the conversation resumes: nothing said of a new one")
        fits(e, "the menu")
        // as wide as its rows need: the longest first line on one line, as short a row as Work's
        XCTAssertLessThanOrEqual(models.frame.height, work.frame.height + 2, "the workspace's models on one line: \(models.frame), Work \(work.frame)")
        e.shot("switch-01-menu")

        // Add a sign-in…: the add sheet for this coding agent; one saved meanwhile is a row once it closes
        any(e, "agent-switch-add").tap()
        let close = any(e, "signin-add-close")
        XCTAssertTrue(close.waitForExistence(timeout: 20), "the add sheet")
        let spare = try await Self.save(s, "sk-ant-api03-FAKEFAKE-e2e-switch-spare-0003", "Spare")
        close.tap()
        XCTAssertTrue(row(e, spare).waitForExistence(timeout: 20), "read again: the new one is a row to choose")
        _ = try? await s.send("DELETE", "/api/xbin/agent/signins/\(spare)")

        // Work: this session, in place
        choose(e, w.work)
        XCTAssertTrue(anchorSays(e, "Work"), "restarted on Work: \(anchor(e).label)")
        XCTAssertTrue(e.containing("Now signed in with Work.").waitForExistence(timeout: 20), "the session's own quiet line")
        let now = try await Self.switched(s, w)
        XCTAssertEqual(now.count, 1)
        XCTAssertFalse(now.contains(w.first), "a new session in its place")
        let live = try await s.sessions(cwd: w.tile).map(\.id)
        XCTAssertTrue(live.contains(w.other), "the other session is the same one: \(live)")
        let def = try await Self.fakeSaved(s).first { $0["default"] as? Bool == true }?["name"] as? String
        XCTAssertEqual(def, "Personal", "the default unchanged")
        e.sendToAgent("whoami")
        XCTAssertTrue(e.containing("account: token …0002").waitForExistence(timeout: 30), "the agent's own word: Work's token")
        e.shot("switch-02-work")

        // the home's own login, then the workspace's models
        openMenu(e)
        XCTAssertTrue(row(e, w.work).isSelected, "Work ticked now")
        choose(e, "home")
        XCTAssertTrue(anchorSays(e, "Fake agent (tests)'s own login"), "on the home's login: \(anchor(e).label)")
        XCTAssertTrue(e.containing("own login in this home.").waitForExistence(timeout: 20), "its line")
        e.shot("switch-03-home")
        openMenu(e)
        choose(e, "connector")
        XCTAssertTrue(anchorSays(e, "Workspace models"), "on the workspace's models: \(anchor(e).label)")
        XCTAssertTrue(e.containing("Now running on the workspace's models.").waitForExistence(timeout: 20), "its line")
        e.shot("switch-04-models")
        let still = try await s.sessions(cwd: w.tile).map(\.id)
        XCTAssertTrue(still.contains(w.other), "the other session still the same one: \(still)")
    }

    @MainActor
    func test02BusyTurnWaitsCancelAndSwitchNow() async throws {
        let e = try E2E(self)
        let w = try await world(e)
        let s = e.server
        e.app.launchArguments += ["-XbinAppearance", "dark"] // the menu, the waiting line and the question in the dark
        e.launch()
        e.ensureWorkspace()
        open(e, w.first)
        XCTAssertTrue(anchorSays(e, "Personal"))
        // a turn that waits for the person's answer: at work until it is given
        try await s.prompt(w.first, "perm")
        await e.eventually("the turn waits for a permission", timeout: 30) { try await Self.state(s, w.first).pids.count == 1 }
        openMenu(e)
        XCTAssertTrue(any(e, "agent-switch-busy").exists, "the menu says the switch waits")
        XCTAssertFalse(any(e, "agent-switch-leave").exists, "xbind keeps it: leaving the screen takes nothing back")
        fits(e, "the busy menu")
        e.shot("switch-05-menu-busy")
        choose(e, w.work)
        let pending = any(e, "agent-switch-pending")
        XCTAssertTrue(pending.waitForExistence(timeout: 10), "the switch waits")
        XCTAssertEqual(pending.label, "Switches to Work when this turn ends")
        XCTAssertTrue(any(e, "agent-switch-now").exists)
        e.shot("switch-06-pending")
        any(e, "agent-switch-cancel").tap()
        XCTAssertTrue(e.until(5) { !pending.exists }, "Cancel takes it back")
        let same = try await Self.switched(s, w)
        XCTAssertEqual(same, [w.first], "nothing switched")
        // again, and the turn ends: it goes then
        openMenu(e)
        choose(e, w.work)
        XCTAssertTrue(pending.waitForExistence(timeout: 10))
        let waiting = try await Self.state(s, w.first)
        let pid = try XCTUnwrap(waiting.pids.first, "the permission asked")
        _ = try await s.send("POST", "/api/xbin/term/sessions/\(w.first)/permissions/\(pid)", json: ["optionId": "once"])
        XCTAssertTrue(anchorSays(e, "Work"), "switched once the turn ended: \(anchor(e).label)")
        XCTAssertTrue(e.containing("Now signed in with Work.").waitForExistence(timeout: 20))
        XCTAssertFalse(pending.exists)

        // Switch now: the turn stops after a confirmation that says what is lost
        let after = try await Self.switched(s, w)
        let now = try XCTUnwrap(after.first)
        try await s.prompt(now, "stall")
        await e.eventually("a turn at work", timeout: 30) { try await Self.state(s, now).status == "running" }
        openMenu(e)
        choose(e, w.personal)
        XCTAssertTrue(pending.waitForExistence(timeout: 10) && pending.label == "Switches to Personal when this turn ends", pending.label)
        // where the words wrap (a phone), the actions stay on their first line, not centred on the pair
        let cancel = any(e, "agent-switch-cancel")
        XCTAssertLessThanOrEqual(abs(cancel.frame.minY - pending.frame.minY), 4, "the actions on the words' first line: \(cancel.frame) \(pending.frame)")
        any(e, "agent-switch-now").tap()
        let alert = e.app.alerts["Stop the turn and switch to Personal?"]
        XCTAssertTrue(alert.waitForExistence(timeout: 10), "asked first")
        XCTAssertTrue(alert.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "What the turn already did stays")).firstMatch.exists, "what is lost")
        e.shot("switch-07-switch-now")
        alert.buttons["Stop and switch"].tap()
        XCTAssertTrue(anchorSays(e, "Personal"), "switched at once: \(anchor(e).label)")
        let last = try await Self.switched(s, w)
        XCTAssertFalse(last.contains(now), "the stalled session gave its place: \(last)")
    }

    @MainActor
    func test03NewConversationIsAskedFirst() async throws {
        let e = try E2E(self)
        let w = try await world(e)
        e.app.launchArguments += ["-XbinSwitchConversationNew", "YES"]
        e.launch()
        e.ensureWorkspace()
        open(e, w.first)
        openMenu(e)
        let fresh = any(e, "agent-switch-fresh")
        XCTAssertTrue(fresh.exists && fresh.label.hasPrefix("Switching starts a new conversation"), "said before the switch: \(fresh.label)")
        choose(e, w.work)
        let alert = e.app.alerts["Switch to Work?"]
        XCTAssertTrue(alert.waitForExistence(timeout: 10), "a plain question first")
        e.shot("switch-08-new-conversation")
        alert.buttons["Cancel"].tap()
        XCTAssertFalse(anchorSays(e, "Work", 4), "not switched")
        let same = try await Self.switched(e.server, w)
        XCTAssertEqual(same, [w.first])
        if !row(e, w.work).exists { openMenu(e) }
        choose(e, w.work)
        XCTAssertTrue(alert.waitForExistence(timeout: 10))
        alert.buttons["Switch"].tap()
        XCTAssertTrue(anchorSays(e, "Work"), "switched: \(anchor(e).label)")
    }

    @MainActor
    func test04UntrustedTileSaysWhereTrustIsAnswered() async throws {
        let e = try E2E(self)
        _ = try await world(e, sessions: false)
        let s = e.server
        // a tile the account hasn't trusted (an e2e workspace's tiles weren't always only its own): on the workspace's models
        let t = TrustedTile(path: "apps/e2eswitchnt\(Int(Date().timeIntervalSince1970) % 100000)", trust: "")
        _ = try await s.send("POST", "/api/xbin/create", json: ["path": t.path, "title": "E2E untrusted"])
        addTeardownBlock { await s.drop(t) }
        let id = try await s.startAgent(cwd: t.path)
        try await s.prompt(id, "hello")
        _ = try await s.waitForTurnEnd(id, timeout: 60)
        e.launch()
        e.ensureWorkspace()
        open(e, id)
        XCTAssertTrue(anchorSays(e, "Workspace models"), "on the workspace's models: \(anchor(e).label)")
        openMenu(e)
        let saved = try await Self.fakeSaved(s)
        let personal = try XCTUnwrap(saved.first { $0["name"] as? String == "Personal" }?["id"] as? String)
        let r = row(e, personal)
        XCTAssertTrue(r.exists && r.isEnabled && r.label.contains("trust this tile first"), "it waits for the trust: \(r.label)")
        r.tap()
        let words = any(e, "agent-switch-trust-web")
        XCTAssertTrue(words.waitForExistence(timeout: 10) && words.label.hasPrefix("Whether you trust this tile's source is answered on the web"), words.label)
        XCTAssertTrue(any(e, "agent-switch-open-web").exists, "Open on the web")
        fits(e, "the menu with the trust line")
        e.shot("switch-09-trust")
        XCTAssertTrue(anchorSays(e, "Workspace models", 2), "nothing switched, nothing trusted")
    }

    @MainActor
    func test05RefusedSignInIsShownNotChosen() async throws {
        let e = try E2E(self)
        let w = try await world(e)
        let s = e.server
        // a token the fake refuses (with --require-login): marked refused once a session used it
        let old = try await Self.save(s, "sk-ant-oat01-FAKEFAKE-refused-0003", "Old")
        let r = try JSONSerialization.jsonObject(with: try await s.send("POST", "/api/xbin/term/sessions/\(w.other)/restart", json: ["signin": old])) as? [String: Any]
        let on = try XCTUnwrap((r?["session"] as? [String: Any])?["id"] as? String)
        try? await s.prompt(on, "hello")
        _ = try? await s.waitForTurnEnd(on, timeout: 30)
        let refused = try await Self.fakeSaved(s).first { $0["id"] as? String == old }?["refusedAt"] != nil
        try XCTSkipUnless(refused, "the e2e fake doesn't refuse a token (an xbind with XBIN_E2E_FAKE_ARGS=--require-login does)")
        e.launch()
        e.ensureWorkspace()
        open(e, w.first)
        openMenu(e)
        let row = row(e, old)
        XCTAssertTrue(row.exists && !row.isEnabled, "shown, not choosable")
        XCTAssertTrue(row.label.contains("refused: sign in again") && row.label.contains("refused it when a session last used it"), row.label)
        fits(e, "the menu with a refused row")
        e.shot("switch-10-refused")
        row.tap()
        XCTAssertTrue(anchorSays(e, "Personal", 3) && !any(e, "agent-switch-pending").exists, "a tap does nothing")
    }

    @MainActor
    func test06SubAgentLineIsPlain() async throws {
        let e = try E2E(self)
        let w = try await world(e, sessions: false)
        let s = e.server
        let why = try await s.xbinAgentWhyNot(w.tile)
        try XCTSkipUnless(why.isEmpty, "xbin Agent can't start on the test's tile: \(why)")
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["subagents": ["on": true, "harness": "fake"]])
        addTeardownBlock { _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["subagents": NSNull()]) }
        let made = try JSONSerialization.jsonObject(with: await s.send("POST", "/api/xbin/term/sessions",
                                                                        json: ["kind": "agent", "cwd": w.tile, "provider": "xbin", "name": "E2E parent"])) as? [String: Any]
        let pid = try XCTUnwrap(made?["id"] as? String)
        await e.eventually("the parent idle", timeout: 60) { try await Self.state(s, pid).status == "idle" }
        try await s.prompt(pid, #"mcp agent_spawn {"task":"hello","label":"Helper","wait":false}"#)
        var child = ""
        await e.eventually("a sub-agent of the session", timeout: 60) {
            child = try await s.sessionRows(cwd: w.tile).first { $0["parent"] as? String == pid }?["id"] as? String ?? ""
            return !child.isEmpty
        }
        e.launch()
        e.ensureWorkspace()
        open(e, child)
        let plain = any(e, "agent-signin-fixed")
        XCTAssertTrue(plain.waitForExistence(timeout: 40), "the line, plain")
        XCTAssertFalse(anchor(e).exists, "no menu")
        plain.tap()
        let reason = any(e, "agent-switch-fixed-why")
        XCTAssertTrue(reason.waitForExistence(timeout: 10) && reason.label.hasPrefix("A sub-agent runs on what your sub-agent setting gives it"), reason.label)
        e.shot("switch-11-subagent")
    }

    @MainActor
    func test07AnotherPersonSeesNoMenu() async throws {
        let e = try E2E(self)
        let w = try await world(e)
        let s = e.server
        // a second person (an admin too: xbind refuses them the switch all the same) with a session on the same tile
        let n = Int.random(in: 100_000...999_999)
        let other = E2EServer(url: s.url, user: "e2eswitch\(n)", password: "e2e-switch-\(Int.random(in: 100_000...999_999))")
        _ = try await s.send("POST", "/api/xbin/users", json: ["id": other.user, "name": "E2E switch", "role": "admin", "password": other.password])
        addTeardownBlock {
            for x in (try? await other.allSessions()) ?? [] { await other.end(x.id) }
            await s.removeUser(other.user)
        }
        let theirs = try await other.startAgent(cwd: w.tile)
        e.launch()
        e.ensureWorkspace()
        open(e, w.first)
        XCTAssertTrue(anchor(e).waitForExistence(timeout: 40), "the person's own session: the switch")
        open(e, theirs)
        XCTAssertTrue(e.until(20) { !self.anchor(e).exists }, "the person's own session's screen gave way")
        XCTAssertFalse(e.until(8) { self.anchor(e).exists }, "no switch on another's session")
        e.shot("switch-12-not-theirs")
        let asked = try await s.raw("GET", "/api/xbin/agent/signins?session=\(theirs)")
        XCTAssertEqual(asked.status, 404, "xbind refuses the whole answer: \(asked.body)")
    }
}
