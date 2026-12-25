#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Settings → Coding agents and Sign-ins (D340, the app's half) against the
/// e2e xbind, whose catalog is xbin's four coding agents and the scripted
/// fake ("Fake agent (tests)", which keeps saved sign-ins as Claude Code
/// does): Home → Settings → Coding agents; another agent made the default
/// with one tap, kept across a relaunch; one hidden — the tile's launcher
/// stops offering it and names it on a line that opens Settings right on
/// Coding agents, where it is shown again and the launcher offers it once
/// more; an agent's detail, its mode a new session starts in (no bypass
/// mode offered), a model and a setting cleared back to the agent's own;
/// the fake's saved sign-ins — a pasted key added, a second one, Make
/// default, Rename, Remove through its confirmation — each checked on the
/// server; workflows switched on (test06). `test05Gallery` shoots every new screen light and dark
/// (`agents-<light|dark>-NN-<screen>.png`). Every test puts the e2e
/// account's agent preferences back and removes the sign-ins it saved.
final class XbinCodingAgentSettingsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The zero state for a test, and a teardown that puts the account's
    /// agent preferences back as they were (the default and claude's
    /// starting choices) and removes the fake's sign-ins.
    @MainActor private func prepare() async throws -> E2EServer {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let saved = try await s.agentPrefs()
        let harness = saved["harness"] as? String ?? ""
        let claude = (saved["harnesses"] as? [String: Any])?["claude"] as? [String: Any]
        let mode = claude?["mode"] as? String, model = claude?["model"] as? String
        let options = claude?["options"] as? [String: String]
        try await s.resetCodingAgents()
        addTeardownBlock {
            try? await s.resetCodingAgents()
            let claudeBack: [String: Any] = ["mode": mode.map { $0 as Any } ?? NSNull(), "model": model.map { $0 as Any } ?? NSNull(),
                                             "options": options.map { $0 as Any } ?? NSNull()]
            let back: [String: Any] = ["harness": harness, "harnesses": ["claude": claudeBack]]
            _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: back)
        }
        return s
    }

    // MARK: Helpers

    @MainActor private func launch(_ extra: [String] = []) throws -> E2E {
        let e = try E2E(self)
        e.app.launchArguments += extra
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }
    @MainActor private func toggle(_ e: E2E, _ id: String) -> XCUIElement { e.app.switches.matching(identifier: id).firstMatch }

    /// Home → Settings → Coding agents.
    @MainActor private func openCodingAgents(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let settings = e.app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), "Home's Settings", file: file, line: line)
        settings.tap()
        let row = button(e, "settings-coding-agents")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "Settings → Coding agents", file: file, line: line)
        row.tap()
        XCTAssertTrue(button(e, "coding-agent:claude").waitForExistence(timeout: 30), "the coding agents' rows", file: file, line: line)
    }

    /// Scrolls the page in front until `element` can be tapped.
    @MainActor private func reveal(_ e: E2E, _ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        var tries = 0
        while !(element.exists && e.hittableInWindow(element)), tries < 12 {
            e.app.swipeUp(velocity: .slow)
            tries += 1
        }
        e.settled(element)
        XCTAssertTrue(element.exists && e.hittableInWindow(element), "\(element) in reach", file: file, line: line)
    }

    /// Back from the Settings page titled `title`: its own bar's first
    /// button — never `navigationBars.buttons` alone, which on an iPad (the
    /// sheet a card over the window) found the window's bar behind it first.
    @MainActor private func back(_ e: E2E, from title: String, file: StaticString = #filePath, line: UInt = #line) {
        let b = e.app.navigationBars[title].buttons.firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 10) && b.isHittable, "\(title)'s Back", file: file, line: line)
        b.tap()
        XCTAssertTrue(e.until(10) { !e.app.navigationBars[title].exists }, "left \(title)", file: file, line: line)
    }

    /// Turns a switch to `on`: a tap on it, and once more at its knob's end
    /// where the first landed on its label's place.
    @MainActor private func set(_ e: E2E, _ sw: XCUIElement, _ on: Bool, file: StaticString = #filePath, line: UInt = #line) {
        let want = on ? "1" : "0"
        guard (sw.value as? String) != want else { return }
        sw.tap()
        if !e.until(5, { (sw.value as? String) == want }) {
            sw.coordinate(withNormalizedOffset: CGVector(dx: 0.85, dy: 0.5)).tap()
        }
        XCTAssertTrue(e.until(10) { (sw.value as? String) == want }, "\(sw) is \(want)", file: file, line: line)
    }

    // MARK: Tests

    /// The list, and another agent made the default with one tap: on the
    /// server at once, and still so after a relaunch.
    @MainActor
    func test01DefaultSurvivesARelaunch() async throws {
        _ = try await prepare()
        let e = try launch()
        openCodingAgents(e)
        for id in ["claude", "codex", "gemini", "opencode", "fake"] {
            XCTAssertTrue(button(e, "coding-agent:\(id)").exists || e.until(5, { button(e, "coding-agent:\(id)").exists }), "a row for \(id)")
            XCTAssertTrue(toggle(e, "coding-agent-shown:\(id)").exists, "\(id)'s Shown to me")
        }
        // the row reads as its parts: the name, then (on a D339 xbind) its version as an element of its own
        XCTAssertTrue(button(e, "coding-agent:fake").label.contains("Fake agent"), button(e, "coding-agent:fake").label)
        XCTAssertTrue(button(e, "coding-agent-default:claude").isSelected, "claude is the default (seeded)")
        e.shot("agents-01-list")

        let fake = button(e, "coding-agent-default:fake")
        reveal(e, fake)
        XCTAssertFalse(fake.isSelected)
        fake.tap()
        await e.eventually("the default is the fake on the server", timeout: 15) {
            (try await e.server.agentPrefs()["harness"] as? String) == "fake"
        }
        XCTAssertTrue(e.until(10) { fake.isSelected }, "the fake's Default mark")
        XCTAssertFalse(button(e, "coding-agent-default:claude").isSelected, "one default")

        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        openCodingAgents(e)
        let again = button(e, "coding-agent-default:fake")
        reveal(e, again)
        XCTAssertTrue(e.until(10) { again.isSelected }, "the default survives a relaunch")
        e.shot("agents-02-default-after-relaunch")
    }

    /// Hiding one: the launcher stops offering it and names it on a line
    /// that opens Settings → Coding agents; shown again there, the open
    /// launcher offers it once more. Hiding the default clears it.
    @MainActor
    func test02HiddenLeavesTheLauncher() async throws {
        _ = try await prepare()
        let e = try launch()
        openCodingAgents(e)
        set(e, toggle(e, "coding-agent-shown:codex"), false)
        await e.eventually("codex hidden on the server", timeout: 15) {
            ((try await e.server.agentPrefs()["harnesses"] as? [String: Any])?["codex"] as? [String: Any])?["hidden"] as? Bool == true
        }
        // hiding the default (claude) clears it: no Default mark, none on the server
        set(e, toggle(e, "coding-agent-shown:claude"), false)
        await e.eventually("hiding the default clears it", timeout: 15) {
            (try await e.server.agentPrefs()["harness"] as? String ?? "") == ""
        }
        XCTAssertTrue(e.until(10) { !button(e, "coding-agent-default:claude").isSelected }, "no Default mark on a hidden agent")
        XCTAssertTrue(e.element("coding-agents-no-default").exists || e.until(5, { e.element("coding-agents-no-default").exists }), "the page says the default is no pick of theirs now (xbin's, D342, or none)")
        e.shot("agents-03-hidden")
        set(e, toggle(e, "coding-agent-shown:claude"), true)
        button(e, "settings-done").tap()

        e.openLauncher("apps/welcome")
        XCTAssertTrue(e.launcherBox("Agent").waitForExistence(timeout: 30), "the launcher offers the fake")
        XCTAssertTrue(button(e, "launch:agent:claude").exists, "and claude")
        XCTAssertFalse(button(e, "launch:agent:codex").exists, "codex, hidden, isn't offered")
        let line = button(e, "agents-hidden-line")
        XCTAssertTrue(line.waitForExistence(timeout: 10), "the line naming what is hidden")
        XCTAssertTrue(line.label.contains("Hidden by you: Codex"), line.label)
        e.shot("agents-04-launcher-hidden")

        reveal(e, line)
        line.tap()
        let codex = toggle(e, "coding-agent-shown:codex")
        XCTAssertTrue(codex.waitForExistence(timeout: 20), "the line opens Settings → Coding agents")
        set(e, codex, true)
        await e.eventually("codex shown again on the server", timeout: 15) {
            ((try await e.server.agentPrefs()["harnesses"] as? [String: Any])?["codex"] as? [String: Any])?["hidden"] as? Bool != true
        }
        button(e, "settings-done").tap()
        XCTAssertTrue(button(e, "launch:agent:codex").waitForExistence(timeout: 15), "the open launcher offers codex again")
        XCTAssertFalse(button(e, "agents-hidden-line").exists, "and names nothing hidden")
    }

    /// An agent's detail: the mode a new session starts in (radio rows; no
    /// bypass mode offered), a model and a setting cleared back to the
    /// agent's own — each on the server.
    @MainActor
    func test03DetailModeModelAndSettings() async throws {
        try await prepare().putAgentPrefs(["harnesses": ["claude": ["model": "e2e-model", "options": ["effort": "high"]]]])
        let e = try launch()
        openCodingAgents(e)
        button(e, "coding-agent:claude").tap()
        let plan = button(e, "agent-detail-mode:plan")
        XCTAssertTrue(plan.waitForExistence(timeout: 20), "claude's modes")
        XCTAssertTrue(button(e, "agent-detail-mode:default").isSelected, "the agent's own default to begin with")
        XCTAssertFalse(button(e, "agent-detail-mode:bypassPermissions").exists, "a bypass mode is never a default")
        // its version where xbind reports one (D339), and nothing where it doesn't
        let version = try await e.server.providerVersion("claude")
        XCTAssertEqual(e.element("agent-detail-version").exists, !version.isEmpty, "the version row as xbind reports it (\(version))")
        // (the row is one element to assistive technology: its title, then the version — "Version, 2.1.347")
        if !version.isEmpty {
            let row = e.element("agent-detail-version").label
            XCTAssertTrue(row == version || row.hasSuffix(", \(version)"), "the version row reads the version xbind reports (\(row); \(version))")
        }
        e.shot("agents-05-detail")
        plan.tap()
        await e.eventually("claude starts in plan", timeout: 15) { try await e.server.claudePrefs()["mode"] as? String == "plan" }
        XCTAssertTrue(e.until(10) { plan.isSelected }, "plan selected")

        let clearModel = button(e, "agent-detail-model-clear")
        reveal(e, clearModel)
        clearModel.tap()
        await e.eventually("the model cleared", timeout: 15) { try await e.server.claudePrefs()["model"] == nil }
        let clearEffort = button(e, "agent-detail-option-clear:effort")
        reveal(e, clearEffort)
        clearEffort.tap()
        await e.eventually("the effort cleared", timeout: 15) { (try await e.server.claudePrefs()["options"] as? [String: Any])?["effort"] == nil }
        XCTAssertTrue(e.until(10) { !clearModel.exists && !clearEffort.exists }, "nothing left to clear")

        let back = button(e, "agent-detail-mode:default")
        reveal(e, back)
        back.tap()
        await e.eventually("back to the agent's own mode", timeout: 15) { try await e.server.claudePrefs()["mode"] == nil }
    }

    /// The fake's saved sign-ins from its detail: a pasted key (the first is
    /// the default), a second one, Make default, Rename, Remove through its
    /// confirmation — each on the server.
    @MainActor
    func test04SavedSignIns() async throws {
        _ = try await prepare()
        let e = try launch()
        openCodingAgents(e)
        let fakeRow = button(e, "coding-agent:fake")
        reveal(e, fakeRow)
        fakeRow.tap()

        func add(_ secret: String, _ name: String) {
            let paste = button(e, "signin-paste:fake")
            reveal(e, paste)
            paste.tap()
            let field = e.app.secureTextFields.matching(identifier: "signin-secret").firstMatch
            XCTAssertTrue(field.waitForExistence(timeout: 15), "the paste sheet")
            field.tap()
            field.typeText(secret)
            let nameField = e.app.textFields.matching(identifier: "signin-name").firstMatch
            e.fill(nameField, name)
            if name == "E2E one" { e.shot("agents-06-paste") }
            button(e, "signin-save").tap()
            XCTAssertTrue(e.element("signin-saved").waitForExistence(timeout: 20), "Saved as \(name)")
            button(e, "signin-add-close").tap()
        }

        add("sk-ant-api03-e2e-test-key-0001", "E2E one")
        let afterOne = try await e.server.fakeSignins()
        let first = try XCTUnwrap(afterOne.first { $0["name"] as? String == "E2E one" })
        let firstID = try XCTUnwrap(first["id"] as? String)
        XCTAssertEqual(first["default"] as? Bool, true, "the first saved is the default")
        XCTAssertTrue(e.element("signin-default:\(firstID)").waitForExistence(timeout: 15), "its default badge")

        add("sk-ant-api03-e2e-test-key-0002", "E2E two")
        let afterTwo = try await e.server.fakeSignins()
        let second = try XCTUnwrap(afterTwo.first { $0["name"] as? String == "E2E two" })
        let secondID = try XCTUnwrap(second["id"] as? String)
        XCTAssertNotEqual(second["default"] as? Bool, true)

        let make = button(e, "signin-make-default:\(secondID)")
        reveal(e, make)
        e.shot("agents-07-two-signins")
        make.tap()
        await e.eventually("the second is the default", timeout: 15) {
            try await e.server.fakeSignins().first { $0["id"] as? String == secondID }?["default"] as? Bool == true
        }
        XCTAssertTrue(e.element("signin-default:\(secondID)").waitForExistence(timeout: 15), "the badge moved")

        let rename = button(e, "signin-rename:\(secondID)")
        reveal(e, rename)
        rename.tap()
        let alert = e.app.alerts.firstMatch
        XCTAssertTrue(alert.waitForExistence(timeout: 10), "Rename asks for the name")
        let field = alert.textFields.firstMatch
        field.tap()
        if let now = field.value as? String, !now.isEmpty { field.typeText(String(repeating: "\u{8}", count: now.count)) }
        field.typeText("E2E renamed")
        alert.buttons["Save"].tap()
        await e.eventually("renamed on the server", timeout: 15) {
            try await e.server.fakeSignins().contains { $0["id"] as? String == secondID && $0["name"] as? String == "E2E renamed" }
        }

        let remove = button(e, "signin-remove:\(firstID)")
        reveal(e, remove)
        remove.tap()
        // the confirmation says what Remove does first; its Remove is the dialog's, not the row's
        let confirm = e.app.buttons.matching(NSPredicate(format: "label == %@ AND NOT (identifier BEGINSWITH %@)", "Remove", "signin-remove")).firstMatch
        XCTAssertTrue(confirm.waitForExistence(timeout: 10), "Remove's confirmation")
        XCTAssertTrue(e.containing("Coding agents running on it are ended").exists, "it says what it does")
        e.shot("agents-08-remove-confirm")
        confirm.tap()
        await e.eventually("removed on the server", timeout: 15) {
            let left = try await e.server.fakeSignins()
            return !left.contains { $0["id"] as? String == firstID }
        }
        XCTAssertTrue(e.until(10) { !e.app.otherElements.matching(identifier: "signin:\(firstID)").firstMatch.exists }, "its row is gone")
    }

    /// "Let xbin Agent run workflows" (D411): off as the server has it, with
    /// what that means; turned on there by one tap, and shown so after a
    /// relaunch.
    @MainActor
    func test06Workflows() async throws {
        let s = try await prepare()
        do { try await s.putAgentPrefs(["workflows": "off"]) } catch { throw XCTSkip("this xbind has no switch for workflows: \(error)") }
        addTeardownBlock { try? await s.putAgentPrefs(["workflows": NSNull(), "workflowTokens": NSNull()]) }
        let e = try launch()
        openCodingAgents(e)
        let sw = toggle(e, "workflows-on")
        XCTAssertTrue(e.revealSwitch(sw), "Let xbin Agent run workflows")
        reveal(e, sw)
        XCTAssertEqual(sw.value as? String, "0", "off, as the server has it")
        XCTAssertTrue(e.containing("Up to 200 agents a workflow").exists, "how large one may be")
        e.wsTip("Let xbin Agent run workflows", says: "runs many agents", shot: "agents-60-workflows-tip") // what one is, on demand
        e.shot("agents-60-workflows-off")
        e.setSwitch(sw, true)
        await e.eventually("workflows on, on the server", timeout: 15) { (try await s.agentPrefs()["workflows"] as? String ?? "on") == "on" }
        // past how many tokens one is marked as large, and starts no more agents (D418)
        func kept(_ k: String) async throws -> Int? { (try await s.agentPrefs()["workflowTokens"] as? [String: Any])?[k] as? Int }
        let warn = e.app.textFields["workflow-tokens-warn"], most = e.app.textFields["workflow-tokens-max"]
        XCTAssertTrue(warn.waitForExistence(timeout: 10) && most.exists, "the two figures, while workflows are on")
        reveal(e, most)
        XCTAssertEqual([warn.placeholderValue, most.placeholderValue], ["3,000,000", "no limit"], "what holds while nothing is set")
        warn.tap()
        warn.typeText("5M\n")
        await e.eventually("the warning, on the server", timeout: 15) { try await kept("warn") == 5_000_000 }
        XCTAssertTrue(e.until(10) { warn.value as? String == "5,000,000" }, "drawn as it stands: \(String(describing: warn.value))")
        most.tap()
        most.typeText("12\n")
        XCTAssertTrue(e.containing("Stop past: From 1,000 to 1,000,000,000 tokens").waitForExistence(timeout: 10), "why it can't be saved")
        let none = try await kept("max")
        XCTAssertNil(none, "nothing changed")
        XCTAssertEqual(most.value as? String, "12", "what was typed stays, to be put right")
        most.coordinate(withNormalizedOffset: CGVector(dx: 0.98, dy: 0.5)).tap() // (after its last digit: the words stand at the right)
        most.typeText("000000")
        XCTAssertEqual(most.value as? String, "12000000")
        most.typeText("\n")
        await e.eventually("the limit, on the server", timeout: 15) { try await kept("max") == 12_000_000 }
        e.shot("agents-61-workflows-on")

        // the app shows the switch where xbind says it: an answer without the key reads as an xbind that has none
        let said = try await s.agentPrefs()["workflows"] as? String
        XCTAssertEqual(said, "on", "GET /agent/prefs says the switch as it stands, on too: without it the app has no switch to show")
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        openCodingAgents(e)
        XCTAssertTrue(e.revealSwitch(sw), "still there after a relaunch")
        XCTAssertEqual(sw.value as? String, "1")
    }

    /// Every new screen, light and dark: Settings, Coding agents (one
    /// hidden, the fake the default), an agent's detail, its sign-ins,
    /// Sign-ins, the paste sheet, and the launcher's line.
    @MainActor
    func test05Gallery() async throws {
        let s = try await prepare()
        try await s.putAgentPrefs(["harness": "fake", "harnesses": ["opencode": ["hidden": true], "claude": ["mode": "plan", "model": "e2e-model", "options": ["effort": "high"]]]])
        _ = try await s.send("POST", "/api/xbin/agent/signins", json: ["harness": "fake", "secret": "sk-ant-oat01-e2e-gallery-token", "name": "Gallery"])
        _ = try await s.send("POST", "/api/xbin/agent/signins", json: ["harness": "fake", "secret": "sk-ant-api03-e2e-gallery-key", "name": "Spare key"])
        for mode in ["light", "dark"] {
            var n = 0
            func shot(_ e: E2E, _ name: String) {
                n += 1
                e.shot(String(format: "agents-%@-%02d-%@", mode, n, name))
            }
            let e = try launch(["-XbinAppearance", mode])
            let settings = e.app.buttons["Settings"]
            XCTAssertTrue(settings.waitForExistence(timeout: 30), "Home's Settings")
            settings.tap()
            XCTAssertTrue(button(e, "settings-coding-agents").waitForExistence(timeout: 20))
            _ = e.until(2) { false }
            shot(e, "settings")
            button(e, "settings-coding-agents").tap()
            XCTAssertTrue(button(e, "coding-agent:claude").waitForExistence(timeout: 30))
            _ = e.until(2) { false }
            shot(e, "coding-agents")
            button(e, "coding-agent:claude").tap()
            XCTAssertTrue(button(e, "agent-detail-mode:plan").waitForExistence(timeout: 20))
            shot(e, "detail-claude")
            back(e, from: "Claude Code")
            let fake = button(e, "coding-agent:fake")
            reveal(e, fake)
            fake.tap()
            let paste = button(e, "signin-paste:fake")
            reveal(e, paste)
            shot(e, "detail-fake-signins")
            paste.tap()
            XCTAssertTrue(e.app.secureTextFields.matching(identifier: "signin-secret").firstMatch.waitForExistence(timeout: 15))
            shot(e, "paste-sheet")
            button(e, "signin-add-close").tap()
            back(e, from: "Fake agent (tests)")
            let signins = button(e, "coding-agents-signins")
            reveal(e, signins)
            signins.tap()
            XCTAssertTrue(e.element("signins-none:claude").waitForExistence(timeout: 20) || button(e, "signin-paste:fake").exists)
            shot(e, "signins")
            e.app.swipeUp(velocity: .slow)
            e.app.swipeUp(velocity: .slow)
            shot(e, "signins-end")
            button(e, "settings-done").tap()

            e.openLauncher("apps/welcome")
            XCTAssertTrue(button(e, "agents-hidden-line").waitForExistence(timeout: 30), "the launcher's line")
            shot(e, "launcher")
            e.app.terminate()
        }
    }
}

// MARK: - The e2e account's coding-agent settings, through the API

extension E2EServer {
    /// GET /api/xbin/agent/prefs.
    func agentPrefs() async throws -> [String: Any] {
        try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/prefs")) as? [String: Any] ?? [:]
    }

    func putAgentPrefs(_ patch: [String: Any]) async throws {
        _ = try await send("PUT", "/api/xbin/agent/prefs", json: patch)
    }

    /// A coding agent's `version` in GET /api/xbin/agent/providers ("" none).
    func providerVersion(_ id: String) async throws -> String {
        let rows = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/providers")) as? [[String: Any]] ?? []
        return rows.first { $0["id"] as? String == id }?["version"] as? String ?? ""
    }

    /// What claude's new sessions start with (agent/prefs harnesses.claude).
    func claudePrefs() async throws -> [String: Any] {
        ((try await agentPrefs())["harnesses"] as? [String: Any])?["claude"] as? [String: Any] ?? [:]
    }

    /// The fake's saved sign-ins (GET /api/xbin/agent/signins).
    func fakeSignins() async throws -> [[String: Any]] {
        let j = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/signins")) as? [String: Any]
        let hs = j?["harnesses"] as? [[String: Any]] ?? []
        return hs.first { $0["id"] as? String == "fake" }?["signins"] as? [[String: Any]] ?? []
    }

    /// The tests' zero state: claude the default, nothing hidden, claude's
    /// starting choices empty, none of the fake's sign-ins saved.
    func resetCodingAgents() async throws {
        var hs: [String: Any] = [:]
        for id in ["xbin", "claude", "codex", "gemini", "opencode", "fake"] { hs[id] = ["hidden": NSNull()] }
        try await putAgentPrefs(["harnesses": hs])
        try await putAgentPrefs(["harness": "claude", "harnesses": ["claude": ["mode": NSNull(), "model": NSNull(), "options": NSNull()]]])
        for sg in try await fakeSignins() {
            if let id = sg["id"] as? String { _ = try? await send("DELETE", "/api/xbin/agent/signins/\(id)") }
        }
    }
}
