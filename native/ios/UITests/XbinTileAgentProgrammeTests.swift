#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The xbin-tile-agent programme in the app (D342, D344, D345 and the copy
/// button), against the e2e xbind — xbin Agent's program there is the
/// scripted agent (e2e-xbind.sh's XBIN_AGENT_PROGRAM), offered where the
/// LLM connector serves the e2e account (XBIN_E2E_WSAGENT=1: fakeopenai):
/// - test01: xbin Agent is the launcher's first box, the default it starts
///   on, its session answers; with the connector off for coding agents it
///   is not offered and the launcher says why in xbind's words;
/// - test02: Settings → Coding agents: xbin Agent's row (Workspace models),
///   the default as xbin's while the person picked none, its page without
///   sign-ins; the sub-agent switches (off by default; on; the default
///   sub-agent; My sign-in and its note); the admin's Builds while an agent
///   works — each checked on the server;
/// - test03: a tile held while an agent works: Reload held with the changed
///   file and Reload now, the build checked on the server;
/// - test04: sub-agents: xbin Agent's agent_spawn as a card (its state, its
///   answer's first line), the result said as a sub-agent's, the child's tab
///   right after its parent's; one that waits for its person: needs you on
///   its card and on both tabs, Open shows its tab;
/// - test05: Copy as Markdown in the tile agent's screen and the workspace
///   agent's view: the message's source pasted back as written.
/// Shots: `tap-NN-<what>.png`.
final class XbinTileAgentProgrammeTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: Helpers

    @MainActor private func launch() throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }
    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }

    @MainActor private func shot(_ e: E2E, _ n: String) { e.shot("tap-\(n)") }

    /// Scrolls the page in front until `element` can be tapped — and is
    /// below a sheet's bar, which takes a touch XCUITest calls hittable
    /// (native/AGENTS.md: "A control is tapped only once it is wholly below a
    /// sheet's bar"): one near the top is dragged a little down.
    @MainActor private func reveal(_ e: E2E, _ element: XCUIElement, up: Bool = true, file: StaticString = #filePath, line: UInt = #line) {
        var tries = 0, dir = up
        while !(element.exists && e.hittableInWindow(element)), tries < 21 {
            // a row above where the list was scrolled to (an iPad's short card: the previous reveal went to its end)
            // is never met going on down — seven swipes without it, the other way (2026-12-17)
            if tries == 7, !element.exists { dir.toggle() }
            if dir { e.app.swipeUp(velocity: .slow) } else { e.app.swipeDown(velocity: .slow) }
            tries += 1
        }
        // judged by the scrolling list it sits in — an iPad's sheet is a card in the middle of the window, whose
        // edges clip it while the window calls it hittable — never the window alone
        let window = e.app.windows.firstMatch.frame
        func band() -> (XCUIElement?, CGRect) {
            guard element.exists else { return (nil, window) } // (never a gone element's frame: that read fails the test)
            let f = element.frame
            // the list that holds it by its identifier: a row scrolled under the card's edge lies over the window's own
            // list behind the card, which held its point and called it in reach (iPad, 2026-12-17)
            let all = e.app.collectionViews.allElementsBoundByIndex.filter(\.exists), id = element.identifier
            let holding = id.isEmpty ? [] : all.filter { $0.descendants(matching: .any).matching(identifier: id).firstMatch.exists }
            let lists = holding.isEmpty ? all.filter { $0.frame.contains(CGPoint(x: f.midX, y: f.minY)) } : holding
            guard let list = lists.min(by: { $0.frame.height < $1.frame.height }) else { return (nil, window) }
            return (list, list.frame)
        }
        var nudges = 0
        while element.exists, nudges < 5 {
            let (list, b) = band()
            let top = max(b.minY, 0) + (list == nil ? 170 : 60), bottom = min(b.maxY, window.maxY) - (list == nil ? 120 : 30)
            let f = element.frame
            guard f.minY < top || f.maxY > bottom else { break }
            let down = f.minY < top
            let on = list ?? e.app
            on.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: down ? 0.35 : 0.65))
                .press(forDuration: 0.05, thenDragTo: on.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: down ? 0.6 : 0.35)))
            nudges += 1
        }
        e.settled(element)
        let (_, inside) = band()
        XCTAssertTrue(element.exists && e.hittableInWindow(element) && element.frame.minY >= inside.minY && element.frame.maxY <= inside.maxY,
                      "\(element) in reach: frame \(element.exists ? element.frame : .zero), hittable \(element.exists && element.isHittable), list \(band().1), window \(window)",
                      file: file, line: line)
    }

    /// Turns a switch to `on` (a tap, once more at its knob's end).
    @MainActor private func set(_ e: E2E, _ sw: XCUIElement, _ on: Bool, file: StaticString = #filePath, line: UInt = #line) {
        let want = on ? "1" : "0"
        guard (sw.value as? String) != want else { return }
        sw.tap()
        if !e.until(5, { (sw.value as? String) == want }) {
            sw.coordinate(withNormalizedOffset: CGVector(dx: 0.9, dy: 0.5)).tap()
        }
        XCTAssertTrue(e.until(10) { (sw.value as? String) == want }, "\(sw) is \(want)", file: file, line: line)
    }

    /// Home → Settings → Coding agents.
    @MainActor private func openCodingAgents(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let settings = e.app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), "Home's Settings", file: file, line: line)
        settings.tap()
        let row = button(e, "settings-coding-agents")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "Settings → Coding agents", file: file, line: line)
        row.tap()
        XCTAssertTrue(button(e, "coding-agent:xbin").waitForExistence(timeout: 30), "xbin Agent's row", file: file, line: line)
    }

    /// A tab of the tile's sessions screen whose label starts with `prefix`.
    @MainActor private func tab(_ e: E2E, _ prefix: String) -> XCUIElement {
        e.sessionTabs.matching(NSPredicate(format: "label BEGINSWITH %@", prefix)).firstMatch
    }

    /// Pastes the pasteboard into `field` through its edit menu (the
    /// person's own paste: no prompt) and returns what the field holds.
    @MainActor private func paste(_ e: E2E, into field: XCUIElement, file: StaticString = #filePath, line: UInt = #line) -> String {
        field.tap()
        // (the box goes up with the keyboard and takes its controls to a row under the text: pressed on the way, it was
        // the model's button that was under the finger)
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the caret is in it", file: file, line: line)
        e.settled(field)
        field.press(forDuration: 1.2)
        let menu = e.app.menuItems["Paste"], item = e.app.buttons["Paste"]
        let i = e.first(of: [menu, item], timeout: 8)
        XCTAssertNotNil(i, "the edit menu's Paste", file: file, line: line)
        (i == 0 ? menu : item).tap()
        _ = e.until(5) { !((field.value as? String) ?? "").isEmpty }
        return field.value as? String ?? ""
    }

    // MARK: Tests

    /// D342: the launcher opens on the row xbind marks default — xbin
    /// Agent where it can start — and a start there runs it; where it can't
    /// (the connector off for coding agents), the launcher says why.
    @MainActor
    func test01XbinAgentIsTheDefault() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let harness = try await s.tapPrefs()["harness"] as? String ?? ""
        let llmAgents = try await s.connectorForAgents()
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["harness": "", "harnesses": ["xbin": ["hidden": NSNull()]]])
        addTeardownBlock {
            _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["harness": harness])
            if let on = llmAgents { _ = try? await s.send("PUT", "/api/xbin/llm/config", json: ["sessions": ["agents": on]]) }
            for x in (try? await s.sessions(cwd: Self.tile)) ?? [] where x.provider == "xbin" { await s.end(x.id) }
        }
        let row = try await s.providerRow("xbin", cwd: Self.tile)
        let available = row != nil && (row?["unavailable"] as? String ?? "").isEmpty
        let e = try launch()
        if available {
            XCTAssertEqual(row?["default"] as? Bool, true, "xbind marks xbin Agent the default where it can start")
            e.openLauncher(Self.tile)
            let xbin = button(e, "launch:agent:xbin"), fake = button(e, "launch:agent:fake")
            XCTAssertTrue(xbin.waitForExistence(timeout: 30), "xbin Agent's box")
            XCTAssertTrue(fake.waitForExistence(timeout: 5), "the fake's box")
            XCTAssertTrue(xbin.frame.minY < fake.frame.minY || (xbin.frame.minY == fake.frame.minY && xbin.frame.minX < fake.frame.minX),
                          "the default comes first among the agents (\(xbin.frame), \(fake.frame))")
            XCTAssertTrue(xbin.label.contains("xbin Agent"), xbin.label)
            shot(e, "01-launcher-default")
            xbin.tap()
            await e.eventually("an xbin Agent session on \(Self.tile)", timeout: 60) {
                try await s.sessions(cwd: Self.tile).contains { $0.provider == "xbin" }
            }
            XCTAssertTrue(tab(e, "xbin Agent").waitForExistence(timeout: 30), "its tab says xbin Agent")
            let composer = e.element("Message the agent", in: e.app.textViews)
            XCTAssertTrue(composer.waitForExistence(timeout: 60), "its composer")
            composer.tap()
            composer.typeText("hello from the app")
            e.tapAfterTyping(e.app.buttons["Send"])
            XCTAssertTrue(e.containing("echo: hello from the app").waitForExistence(timeout: 60), "xbin Agent's program answers")
            shot(e, "02-xbin-session")
            // the connector off for coding agents: xbin Agent can't run, and the launcher says why
            _ = try await s.send("PUT", "/api/xbin/llm/config", json: ["sessions": ["agents": false]])
            await e.eventually("xbind says xbin Agent is unavailable", timeout: 20) {
                !((try await s.providerRow("xbin", cwd: Self.tile)?["unavailable"] as? String) ?? "").isEmpty
            }
            e.app.terminate()
            e.launch()
            e.ensureWorkspace()
            e.goHome()
        }
        e.openLauncher(Self.tile)
        let line = any(e, "launcher-not-offered")
        XCTAssertTrue(line.waitForExistence(timeout: 30), "the launcher says what isn't offered")
        reveal(e, line)
        XCTAssertTrue(line.label.hasPrefix("xbin Agent isn\u{2019}t offered here: "), line.label)
        XCTAssertFalse(button(e, "launch:agent:xbin").exists, "xbin Agent is not offered")
        XCTAssertTrue(button(e, "launch:agent:fake").exists, "the others are")
        shot(e, "03-launcher-not-offered")
    }

    /// D342, D344, D345 in Settings → Coding agents.
    @MainActor
    func test02SettingsRowSubagentsAndTurnHold() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let harness = try await s.tapPrefs()["harness"] as? String ?? ""
        let hold = try await s.turnHold()
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["harness": "", "subagents": NSNull(), "harnesses": ["xbin": ["hidden": NSNull()]]])
        addTeardownBlock {
            _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["harness": harness, "subagents": NSNull()])
            if let hold { _ = try? await s.send("PUT", "/api/xbin/workspace-settings", json: ["agentTurnHold": hold]) }
        }
        let row = try await s.providerRow("xbin", cwd: nil)
        let available = (row?["unavailable"] as? String ?? "").isEmpty
        let e = try launch()
        openCodingAgents(e)
        let xbin = button(e, "coding-agent:xbin")
        XCTAssertTrue(xbin.label.contains(available ? "Workspace models" : "Not available"), "xbin Agent's sign-in column: \(xbin.label)")
        if available {
            XCTAssertTrue(button(e, "coding-agent-default:xbin").isSelected, "none picked: xbind's default row")
            let footer = any(e, "coding-agents-no-default")
            reveal(e, footer)
            XCTAssertEqual(footer.label, "New sessions start xbin Agent: xbin's default while you have picked none.")
        }
        let others = try await s.versions().filter { $0.key != "xbin" && !$0.value.isEmpty }
        if others.isEmpty, let v = row?["version"] as? String, !v.isEmpty {
            XCTAssertFalse(xbin.label.contains(v), "no Version column for xbin Agent's alone: \(xbin.label)")
        }
        shot(e, "10-coding-agents")
        reveal(e, xbin, up: false)
        xbin.tap()
        XCTAssertTrue(any(e, "agent-detail-no-signin").waitForExistence(timeout: 15), "xbin Agent's page says it has no sign-in")
        XCTAssertFalse(button(e, "signin-add:xbin").exists, "…and has no sign-ins section")
        shot(e, "11-xbin-agent-page")
        let back = e.app.navigationBars["xbin Agent"].buttons.firstMatch
        XCTAssertTrue(back.waitForExistence(timeout: 10))
        back.tap()

        // sub-agents (D345): off by default, then on, the default sub-agent, my sign-in and its note
        let on = e.app.switches.matching(identifier: "subagents-on").firstMatch
        reveal(e, on)
        XCTAssertEqual(on.value as? String, "0", "Let xbin Agent start other coding agents is off by default")
        let policyOff = try await s.subagentsPolicyOff()
        if policyOff {
            XCTAssertFalse(on.isEnabled, "the workspace's policy is off: the switch is off and says why")
            XCTAssertTrue(any(e, "subagents-about").label.hasPrefix("Off for this workspace"))
        } else {
            set(e, on, true)
            await e.eventually("sub-agents on, on the server", timeout: 15) { (try await s.tapPrefs()["subagents"] as? [String: Any])?["on"] as? Bool == true }
            let fixed = any(e, "subagent-fixed:xbin")
            reveal(e, fixed)
            XCTAssertTrue(fixed.exists, "xbin Agent's sub-agents run on the workspace's models: no choice")
            let dflt = button(e, "subagent-default:fake")
            reveal(e, dflt)
            dflt.tap()
            await e.eventually("the default sub-agent on the server", timeout: 15) { (try await s.tapPrefs()["subagents"] as? [String: Any])?["harness"] as? String == "fake" }
            let use = any(e, "subagent-use:claude")
            reveal(e, use)
            // the segmented control's first segment, My sign-in (its own button where the tree has one)
            let mine = use.buttons["My sign-in"]
            if mine.exists, e.hittableInWindow(mine) { mine.tap() } else { use.coordinate(withNormalizedOffset: CGVector(dx: 0.25, dy: 0.5)).tap() }
            if !e.until(5, { e.app.buttons.matching(NSPredicate(format: "label == %@ AND selected == true", "My sign-in")).count > 0 }) {
                XCTFail("My sign-in not selected after a tap: \(use.elementType.rawValue) \(use.frame) segments \(use.buttons.count) mine \(mine.exists) \(mine.frame)")
            }
            await e.eventually("claude's sub-agents on my sign-in, on the server", timeout: 15) {
                ((try await s.tapPrefs()["subagents"] as? [String: Any])?["use"] as? [String: Any])?["claude"] as? String == "signin"
            }
            let note = any(e, "subagent-note:claude")
            XCTAssertTrue(note.waitForExistence(timeout: 10), "a choice that can't hold says so")
            // (what it then does: the workspace's models, where its LLM connector carries claude; else it can't start — Subagents.swift)
            XCTAssertTrue(["No saved sign-in: the workspace's models until you save one", "Can't start: save a sign-in first"].contains(note.label), note.label)
            shot(e, "12-subagents")
        }

        // the workspace's policy off (D345): the switch is off for everyone, disabled, and says why
        if !policyOff {
            _ = try await s.send("PUT", "/api/xbin/agents/policy", json: ["subagents": "off"])
            addTeardownBlock { _ = try? await s.send("PUT", "/api/xbin/agents/policy", json: ["subagents": "on"]) }
            e.app.terminate()
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            openCodingAgents(e)
            let off = e.app.switches.matching(identifier: "subagents-on").firstMatch
            reveal(e, off)
            XCTAssertFalse(off.isEnabled, "the workspace's policy is off: the switch can't be turned")
            XCTAssertEqual(off.value as? String, "0", "and is off, whatever the person chose")
            XCTAssertTrue(any(e, "subagents-about").label.hasPrefix("Off for this workspace"),
                          any(e, "subagents-about").label)
            shot(e, "14-subagents-policy-off")
            _ = try await s.send("PUT", "/api/xbin/agents/policy", json: ["subagents": "on"])
        }

        // the admin's turn hold (D344)
        if let hold {
            let sw = e.app.switches.matching(identifier: "agent-turn-hold").firstMatch
            reveal(e, sw)
            XCTAssertEqual(sw.value as? String, hold ? "1" : "0", "the switch says the workspace's setting")
            set(e, sw, !hold)
            await e.eventually("agentTurnHold on the server", timeout: 15) { try await s.turnHold() == !hold }
            shot(e, "13-turn-hold")
            set(e, sw, hold)
            await e.eventually("agentTurnHold back", timeout: 15) { try await s.turnHold() == hold }
        }
    }

    /// D344: an agent's turn holds the tile; the sessions screen says so
    /// with the changed file and builds it with one tap.
    @MainActor
    func test03ReloadHeld() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        guard try await s.holdOf(Self.tile) != nil else { throw XCTSkip("this xbind has no tile-build (before D344)") }
        guard try await s.turnHold() != false else { throw XCTSkip("the workspace's turn hold is off") }
        let made = try JSONSerialization.jsonObject(with: await s.send("POST", "/api/xbin/term/sessions",
                                                                        json: ["kind": "agent", "cwd": Self.tile, "provider": "fake", "mode": "yolo"])) as? [String: Any]
        let id = try XCTUnwrap(made?["id"] as? String)
        addTeardownBlock { await s.end(id) }
        await waitIdle(s, id)
        _ = try await s.send("POST", "/api/xbin/term/sessions/\(id)/prompt",
                             json: ["text": "fakeacp-steps: echo held > e2e-held.txt ||| sleep 120"])
        await e2eWait(s, "the tile held with a changed file", 60) { (try await s.holdOf(Self.tile)).map { $0.held && $0.changed >= 1 } ?? false }
        let e = try launch()
        e.openLauncher(Self.tile)
        let bar = any(e, "tile-hold")
        XCTAssertTrue(bar.waitForExistence(timeout: 30), "Reload held under the tabs")
        XCTAssertTrue(bar.label.hasPrefix("Reload held, "), bar.label)
        let files = any(e, "tile-hold-files")
        XCTAssertTrue(files.label.hasSuffix("file") || files.label.hasSuffix("files"), files.label)
        shot(e, "20-reload-held")
        let now = button(e, "tile-hold-reload")
        XCTAssertTrue(now.isEnabled)
        now.tap()
        await e.eventually("built: nothing waits", timeout: 90) { (try await s.holdOf(Self.tile))?.changed == 0 }
        XCTAssertTrue(e.until(30) { !bar.exists }, "the bar goes once nothing waits")
        shot(e, "21-reloaded")
    }

    /// D345: xbin Agent's sub-agents in its transcript and the tile's tabs.
    @MainActor
    func test04SubagentCards() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let row = try await s.providerRow("xbin", cwd: Self.tile)
        guard let row, (row["unavailable"] as? String ?? "").isEmpty else { throw XCTSkip("xbin Agent can't start here (XBIN_E2E_WSAGENT=1 connects a model)") }
        guard try await !s.subagentsPolicyOff() else { throw XCTSkip("the workspace's policy is off for sub-agents") }
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["subagents": ["on": true, "harness": "fake"]])
        let made = try JSONSerialization.jsonObject(with: await s.send("POST", "/api/xbin/term/sessions",
                                                                        json: ["kind": "agent", "cwd": Self.tile, "provider": "xbin", "name": "E2E parent"])) as? [String: Any]
        let pid = try XCTUnwrap(made?["id"] as? String)
        addTeardownBlock {
            for x in (try? await s.sessions(cwd: Self.tile)) ?? [] { await s.end(x.id) }
            _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["subagents": NSNull()])
        }
        await waitIdle(s, pid)
        _ = try await s.send("POST", "/api/xbin/term/sessions/\(pid)/prompt",
                             json: ["text": #"mcp agent_spawn {"task":"paras 3","label":"Parser fix","wait":false}"#])
        var child = ""
        await e2eWait(s, "a sub-agent of the session", 60) {
            child = try await s.sessionRows(cwd: Self.tile).first { $0["parent"] as? String == pid }?["id"] as? String ?? ""
            return !child.isEmpty
        }
        let e = try launch()
        e.openLauncher(Self.tile)
        let parentTab = tab(e, "E2E parent")
        XCTAssertTrue(parentTab.waitForExistence(timeout: 30), "the parent's tab")
        parentTab.tap()
        let card = any(e, "subagent:\(child)")
        XCTAssertTrue(card.waitForExistence(timeout: 60), "the spawn call is the sub-agent's card")
        XCTAssertTrue(e.until(90) { card.value as? String == "done" }, "it finishes: \(card.value ?? "")")
        XCTAssertTrue(card.label.contains("Parser fix"), card.label)
        XCTAssertTrue(e.containing("Paragraph 1 of the answer, streamed.").waitForExistence(timeout: 20), "the answer's first line on the folded card")
        XCTAssertTrue(e.containing("from a sub-agent of this session, sent by xbin").waitForExistence(timeout: 60), "its result in the conversation, said as a sub-agent's")
        // the child's tab right after its parent's, a sub-agent's
        let childTab = e.sessionTabs.matching(NSPredicate(format: "label CONTAINS %@", "a sub-agent")).firstMatch
        XCTAssertTrue(childTab.waitForExistence(timeout: 30), "the sub-agent's tab")
        let tabs = e.sessionTabs.allElementsBoundByIndex.sorted { $0.frame.minX < $1.frame.minX }
        let pi = tabs.firstIndex { $0.label == parentTab.label }, ci = tabs.firstIndex { $0.label == childTab.label }
        XCTAssertNotNil(pi)
        XCTAssertEqual(ci, pi.map { $0 + 1 }, "right after its parent's: \(tabs.map(\.label))")
        shot(e, "30-subagent-card")

        // one that waits for its person: needs you on its card and on both tabs; Open shows its tab
        _ = try await s.send("POST", "/api/xbin/term/sessions/\(pid)/queue", json: ["text": #"mcp agent_spawn {"task":"perm please","label":"Asker","wait":false}"#])
        var asker = ""
        await e2eWait(s, "the second sub-agent waits for its person", 90) {
            let rows = try await s.sessionRows(cwd: Self.tile)
            asker = rows.first { $0["parent"] as? String == pid && $0["id"] as? String != child && (($0["pending"] as? Int ?? 0) > 0 || $0["status"] as? String == "waiting_permission") }?["id"] as? String ?? ""
            return !asker.isEmpty
        }
        let askerCard = any(e, "subagent:\(asker)")
        XCTAssertTrue(askerCard.waitForExistence(timeout: 60))
        XCTAssertTrue(e.until(60) { askerCard.value as? String == "approval" }, "its card waits: \(askerCard.value ?? "")")
        XCTAssertTrue(askerCard.label.contains("needs you: an approval"), askerCard.label)
        let needs = e.sessionTabs.matching(NSPredicate(format: "label CONTAINS %@", "needs you"))
        XCTAssertTrue(e.until(30) { needs.count >= 2 }, "needs you on its tab and its parent's: \(needs.allElementsBoundByIndex.map(\.label))")
        shot(e, "31-subagent-needs-you")
        let open = button(e, "subagent-open:\(asker)")
        reveal(e, open, up: false) // the card is above the conversation's end: back towards older lines
        open.tap()
        let askerTab = e.sessionTabs.matching(NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", "a sub-agent", "needs you")).firstMatch
        XCTAssertTrue(e.until(20) { askerTab.exists && askerTab.isSelected }, "Open shows the sub-agent's own tab")
        shot(e, "32-subagent-opened")
    }

    /// Copy as Markdown: the message's source on the pasteboard as written,
    /// pasted back — in the tile agent's screen, and in the workspace
    /// agent's view where the xbind has one.
    @MainActor
    func test05CopyAsMarkdown() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let made = try JSONSerialization.jsonObject(with: await s.send("POST", "/api/xbin/term/sessions",
                                                                        json: ["kind": "agent", "cwd": Self.tile, "provider": "fake", "name": "E2E copy"])) as? [String: Any]
        let id = try XCTUnwrap(made?["id"] as? String)
        addTeardownBlock { await s.end(id) }
        await waitIdle(s, id)
        let words = "**bold** and `code` here"
        _ = try await s.send("POST", "/api/xbin/term/sessions/\(id)/prompt", json: ["text": words])
        let e = try launch()
        e.openLauncher(Self.tile)
        let fakeTab = tab(e, "E2E copy")
        XCTAssertTrue(fakeTab.waitForExistence(timeout: 30))
        fakeTab.tap()
        XCTAssertTrue(e.containing("echo: ").waitForExistence(timeout: 60), "the answer")
        let copies = e.app.buttons.matching(identifier: "copy-markdown")
        XCTAssertTrue(e.until(20) { copies.count >= 2 }, "a Copy as Markdown by the person's message and by the answer")
        let last = copies.allElementsBoundByIndex.max { $0.frame.minY < $1.frame.minY }!
        XCTAssertEqual(last.label, "Copy as Markdown")
        last.tap()
        XCTAssertTrue(e.until(3) { last.label == "Copied" }, "it says Copied: \(last.label)")
        shot(e, "40-copied")
        let composer = e.element("Message the agent", in: e.app.textViews)
        XCTAssertEqual(paste(e, into: composer), "echo: " + words, "the answer's markdown source, not its rendering")

        // the workspace agent's view: the person's message (where this xbind has the workspace agent)
        guard ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] == "1" else { return }
        let run = try await s.wsPrepare("E2E copy")
        try await s.wsSay(run, "Please note **this** and _that_.")
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()
        let mine = e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "Please note")).firstMatch
        XCTAssertTrue(mine.waitForExistence(timeout: 30))
        // the person's own message holds its Copy behind a long press (D425: no glyph by what one said oneself)
        mine.press(forDuration: 1.0)
        // (the menu's: the answers behind it have theirs as a glyph under them)
        let b = e.app.buttons.matching(NSPredicate(format: "label == 'Copy as Markdown' AND identifier != 'message-glyph'")).firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 10), "a copy in the message's menu")
        shot(e, "41-ws-copy")
        b.tap()
        XCTAssertEqual(paste(e, into: e.wsComposer), "Please note **this** and _that_.")
    }

    // MARK: Server waits

    @MainActor private func waitIdle(_ s: E2EServer, _ id: String) async {
        await e2eWait(s, "session \(id) idle", 90) {
            let rows = try await s.sessionRows(cwd: Self.tile)
            return rows.first { $0["id"] as? String == id }?["status"] as? String == "idle"
        }
    }

    @MainActor private func e2eWait(_ s: E2EServer, _ what: String, _ timeout: TimeInterval, file: StaticString = #filePath, line: UInt = #line,
                         _ condition: () async throws -> Bool) async {
        let deadline = Date().addingTimeInterval(timeout)
        var last: (any Error)?
        while Date() < deadline {
            do { if try await condition() { return } } catch { last = error }
            try? await Task.sleep(nanoseconds: 500_000_000)
        }
        XCTFail("\(what): not within \(Int(timeout)) s\(last.map { " (\($0))" } ?? "")", file: file, line: line)
    }
}

/// The server's side of these tests.
extension E2EServer {
    func tapPrefs() async throws -> [String: Any] {
        try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/prefs")) as? [String: Any] ?? [:]
    }

    /// A coding agent's row of GET /agent/providers (with a tile: `?cwd=&all=1`).
    func providerRow(_ id: String, cwd: String?) async throws -> [String: Any]? {
        let q = cwd.map { "?cwd=\($0)&all=1" } ?? ""
        let rows = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/providers\(q)")) as? [[String: Any]] ?? []
        return rows.first { $0["id"] as? String == id }
    }

    /// Every coding agent's version (GET /agent/providers).
    func versions() async throws -> [String: String] {
        let rows = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/providers")) as? [[String: Any]] ?? []
        var out: [String: String] = [:]
        for r in rows { if let id = r["id"] as? String { out[id] = r["version"] as? String ?? "" } }
        return out
    }

    /// The LLM connector's switch for coding agents (nil: unread).
    func connectorForAgents() async throws -> Bool? {
        let c = try? JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/llm/config")) as? [String: Any]
        return (c?["sessions"] as? [String: Any])?["agents"] as? Bool
    }

    /// The workspace's turn hold (nil: an xbind before D344).
    func turnHold() async throws -> Bool? {
        let c = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/workspace-settings")) as? [String: Any]
        return c?["agentTurnHold"] as? Bool
    }

    func subagentsPolicyOff() async throws -> Bool {
        let p = try? JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agents/policy")) as? [String: Any]
        return p?["subagents"] as? String == "off"
    }

    /// GET /api/xbin/tile-build?tile= (nil: refused or absent).
    func holdOf(_ tile: String) async throws -> (held: Bool, changed: Int)? {
        guard let d = try? await send("GET", "/api/xbin/tile-build?tile=\(tile)"),
              let o = try? JSONSerialization.jsonObject(with: d) as? [String: Any], o["held"] != nil else { return nil }
        return (o["held"] as? Bool ?? false, o["changed"] as? Int ?? 0)
    }

    /// The tile's session rows as xbind lists them (parent, status, pending…).
    func sessionRows(cwd: String) async throws -> [[String: Any]] {
        try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/term/sessions?cwd=\(cwd)")) as? [[String: Any]] ?? []
    }
}
