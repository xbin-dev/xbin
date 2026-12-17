#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Scheduled tile-agent jobs (D346) against the e2e xbind: the tile's
/// Scheduled list (the sessions screen's Tools → Scheduled) — rows with the
/// cadence in xbind's words, the switch and Run now, each checked on the
/// server, a run's outcome in the job's view; every job of the account's in
/// Settings → Coding agents with its switch; a proposal xbin Agent made
/// through the door (`mcp schedule_propose …`, the scripted agent as its
/// program: e2e-xbind.sh's XBIN_AGENT_PROGRAM, the connector under
/// XBIN_E2E_WSAGENT=1) as a card in the transcript whose Enable switches it
/// on; and `test04Gallery` (`jobs-<light|dark>-NN-<what>.png`). Each test
/// removes the account's jobs before and after. Skipped on an xbind
/// without /agent/jobs.
final class XbinAgentJobsTests: XCTestCase {
    static let tile = "apps/welcome"
    static let other = "apps/counter"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The zero state: none of the account's jobs, and none after the test.
    @MainActor private func prepare() async throws -> E2EServer {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let st = try await s.status("GET", "/api/xbin/agent/jobs")
        try XCTSkipIf(st == 404 || st == 405, "this xbind keeps no scheduled jobs (D346)")
        try await s.removeJobs()
        addTeardownBlock {
            try? await s.removeJobs()
            await s.endXbinSessions(Self.tile)
        }
        return s
    }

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

    /// The tile's sessions screen → Tools → Scheduled.
    @MainActor private func openScheduled(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        e.openLauncher(Self.tile, file: file, line: line)
        let tools = button(e, "sessions-tools")
        XCTAssertTrue(tools.waitForExistence(timeout: 30), "the sessions screen's Tools", file: file, line: line)
        tools.tap()
        let item = e.app.buttons["Scheduled"]
        XCTAssertTrue(item.waitForExistence(timeout: 10), "Scheduled in the Tools menu", file: file, line: line)
        item.tap()
        XCTAssertTrue(e.element("jobs-list").waitForExistence(timeout: 20) || button(e, "jobs-new").waitForExistence(timeout: 5),
                      "the tile's Scheduled list", file: file, line: line)
    }

    /// Home → Settings → Coding agents.
    @MainActor private func openCodingAgents(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let settings = e.app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), "Home's Settings", file: file, line: line)
        settings.tap()
        let row = button(e, "settings-coding-agents")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "Settings → Coding agents", file: file, line: line)
        row.tap()
    }

    /// Scrolls the page in front until `element` can be tapped.
    @MainActor private func reveal(_ e: E2E, _ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        var tries = 0
        while !(element.exists && e.hittableInWindow(element)), tries < 14 {
            e.app.swipeUp(velocity: .slow)
            tries += 1
        }
        e.settled(element)
        XCTAssertTrue(element.exists && e.hittableInWindow(element), "\(element) in reach", file: file, line: line)
    }

    /// Turns a switch to `on`, a second tap at its knob's end when the first missed.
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

    /// The tile's list: the rows with xbind's cadence words; the switch
    /// on and off (on the server each time); Run now → a run with its
    /// outcome, the same in the job's view as on the server.
    @MainActor
    func test01TileListSwitchAndRunNow() async throws {
        let s = try await prepare()
        let digest = try await s.createJob(["tile": Self.tile, "name": "Log digest", "cadence": "@every 6h",
                                            "prompt": "Read the backend log since the last digest and summarise new errors."])
        let weekly = try await s.createJob(["tile": Self.tile, "name": "Weekly report", "cadence": "0 9 * * 1",
                                            "prompt": "Write the weekly usage report.", "state": "off"])
        let e = try launch()
        openScheduled(e)
        let row = button(e, "job:\(digest)")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "the job's row")
        XCTAssertTrue(row.label.contains("Log digest") && row.label.contains("every 6 hours"), "name and xbind's cadence words: \(row.label)")
        // (the cadence in words is xbind's: the row shows the job's `every` as the server says it)
        let weeklyWords = try await s.job(weekly)["every"] as? String ?? ""
        XCTAssertFalse(weeklyWords.isEmpty, "xbind words the cadence")
        XCTAssertTrue(button(e, "job:\(weekly)").label.contains(weeklyWords), "\(weeklyWords): \(button(e, "job:\(weekly)").label)")
        e.shot("jobs-01-tile-list")

        // the switch: on, then off — the person's own act, on the server each time
        let sw = toggle(e, "job-switch:\(weekly)")
        XCTAssertTrue(sw.waitForExistence(timeout: 10), "the weekly job's switch")
        set(e, sw, true)
        await e.eventually("weekly on, with a next run", timeout: 15) {
            let j = try await s.job(weekly)
            return j["state"] as? String == "on" && (j["next"] as? String ?? "") != ""
        }
        set(e, sw, false)
        await e.eventually("weekly off", timeout: 15) { try await s.job(weekly)["state"] as? String == "off" }

        // Run now: a run with an outcome; the app shows the server's
        let run = button(e, "job-run:\(digest)")
        XCTAssertTrue(run.isEnabled, "Run now on a job that is on")
        run.tap()
        var outcome = "", runID = ""
        await e.eventually("the run ends", timeout: 120) {
            let j = try await s.job(digest)
            guard j["running"] == nil || j["running"] is NSNull, let r = (j["runs"] as? [[String: Any]])?.first else { return false }
            outcome = r["outcome"] as? String ?? ""
            runID = r["id"] as? String ?? ""
            return ["finished", "failed", "stopped", "skipped"].contains(outcome)
        }
        let words = ["finished": "Finished", "failed": "Failed", "stopped": "Stopped", "skipped": "Skipped"][outcome] ?? outcome
        XCTAssertTrue(e.until(20) { row.label.contains(words) }, "the row's last outcome is the server's (\(words)): \(row.label)")
        row.tap()
        let runRow = e.app.otherElements.matching(identifier: "job-run:\(runID)").firstMatch
        // (the last runs are the sheet's last section: a lazy form makes the row once scrolled to)
        XCTAssertTrue(button(e, "job-done").waitForExistence(timeout: 15), "the job's view")
        reveal(e, runRow)
        XCTAssertTrue(runRow.exists, "the run in the job's last runs")
        XCTAssertTrue(runRow.buttons.matching(identifier: "job-outcome").firstMatch.exists || runRow.staticTexts[words].exists || runRow.label.contains(words),
                      "its outcome: \(runRow.label)")
        e.shot("jobs-02-job-view")
        if ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] == "1" {
            // xbin Agent can run here (the connector, the scripted program): the run finished with the agent's answer
            XCTAssertEqual(outcome, "finished", "a run with xbin Agent on the connector finishes")
            XCTAssertTrue(e.until(10) { runRow.label.contains("echo:") || e.app.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "echo:")).firstMatch.exists },
                          "its summary, the agent's answer")
        }
        button(e, "job-done").tap()
    }

    /// D347: a job's "Notify me": the job's value preselected (a new job's default, failures), what it means under
    /// it; Every run's end, saved, is the job's on the server — and back.
    @MainActor
    func test05NotifyMe() async throws {
        let s = try await prepare()
        let id = try await s.createJob(["tile": Self.tile, "name": "Notify digest", "cadence": "@every 6h",
                                        "prompt": "Summarise the new errors.", "state": "off"])
        let before = try await s.job(id)["notify"] as? String ?? "failures"
        let e = try launch()
        openScheduled(e)
        let row = button(e, "job:\(id)")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "the job's row")
        row.tap()
        XCTAssertTrue(button(e, "job-done").waitForExistence(timeout: 15), "the job's view")
        let picker = e.app.descendants(matching: .any).matching(identifier: "job-notify").firstMatch
        e.revealInList(picker)
        XCTAssertTrue(picker.exists, "Notify me")
        XCTAssertTrue(e.containing("Failures, and when its agent tells me").exists || before == "always", "the job's value, preselected (failures)")
        XCTAssertTrue(e.containing("its agent tells you what it finds").exists || before == "always", "what it means, under it")
        e.shot("jobs-05-notify-me")
        picker.tap()
        let always = e.app.buttons["Every run’s end"]
        XCTAssertTrue(always.waitForExistence(timeout: 10), "the choices")
        always.tap()
        XCTAssertTrue(e.containing("one notification a run, however it ended").waitForExistence(timeout: 5), "its words under it")
        let save = button(e, "job-save")
        e.revealInList(save)
        XCTAssertTrue(save.isEnabled, "a change: Save")
        save.tap()
        await e.eventually("notify always on the server", timeout: 15) { try await s.job(id)["notify"] as? String == "always" }
        e.shot("jobs-06-notify-saved")
        button(e, "job-done").tap()
        _ = try? await s.send("DELETE", "/api/xbin/agent/jobs/\(id)")
    }

    /// Settings → Coding agents lists every tile's job, and its switch
    /// switches it there.
    @MainActor
    func test02SettingsListsEveryTile() async throws {
        let s = try await prepare()
        let a = try await s.createJob(["tile": Self.tile, "name": "Welcome check", "cadence": "@daily", "prompt": "Check the page."])
        let b = try await s.createJob(["tile": Self.other, "name": "Counter check", "cadence": "@every 2h", "prompt": "Check the counter."])
        let e = try launch()
        openCodingAgents(e)
        let rowA = button(e, "job:\(a)"), rowB = button(e, "job:\(b)")
        reveal(e, rowA)
        XCTAssertTrue(rowA.label.contains(Self.tile) && rowA.label.contains("Welcome check"), "the tile on the row: \(rowA.label)")
        reveal(e, rowB)
        XCTAssertTrue(rowB.label.contains(Self.other) && rowB.label.contains("every 2 hours"), rowB.label)
        e.shot("jobs-03-settings")
        let sw = toggle(e, "job-switch:\(b)")
        XCTAssertTrue(sw.exists, "its switch")
        XCTAssertEqual(sw.value as? String, "1")
        sw.tap() // one tap, the person's own act
        await e.eventually("switched off from Settings", timeout: 15) { try await s.job(b)["state"] as? String == "off" }
        let switches = e.app.switches.matching(identifier: "job-switch:\(b)")
        XCTAssertTrue(e.until(15) { (switches.firstMatch.value as? String) == "0" },
                      "the row says off: \(switches.count) switch(es), \(switches.allElementsBoundByIndex.map { "\($0.value ?? "nil")" })")
    }

    /// An xbin Agent session proposes a job through the door: the call's
    /// card in the transcript (name, cadence in words, the prompt's first
    /// lines) with Enable, the one tap; the tile's list says Proposed;
    /// Enable switches it on (on the server, in the device's zone).
    @MainActor
    func test03ProposalCardEnable() async throws {
        let s = try await prepare()
        let why = try await s.xbinAgentWhyNot(Self.tile)
        try XCTSkipIf(why != "", "xbin Agent can't start on \(Self.tile) in this xbind: \(why)")
        let sid = try await s.startXbinAgent(Self.tile)
        await e2eIdle(s, sid)
        let args = #"{"name":"Morning triage","cadence":"30 7 * * *","prompt":"Read the new issues since yesterday.\nLabel each one.\nList what needs a person.\nPost the list to the team."}"#
        _ = try await s.send("POST", "/api/xbin/term/sessions/\(sid)/prompt", json: ["text": "mcp schedule_propose " + args])
        var jid = ""
        let deadline = Date().addingTimeInterval(60)
        while jid.isEmpty, Date() < deadline {
            jid = (try? await s.jobs())?.first { $0["name"] as? String == "Morning triage" && $0["state"] as? String == "proposed" }?["id"] as? String ?? ""
            if jid.isEmpty { try? await Task.sleep(nanoseconds: 500_000_000) }
        }
        XCTAssertFalse(jid.isEmpty, "the agent proposed the job")

        let e = try launch()
        openScheduled(e)
        let row = button(e, "job:\(jid)")
        XCTAssertTrue(row.waitForExistence(timeout: 20) && row.label.contains("Proposed"), "the list says Proposed: \(row.label)")
        XCTAssertTrue(button(e, "job-enable:\(jid)").exists, "Enable on its row")
        // the session's tab: the transcript, the card under the call
        let tab = e.sessionTabs.matching(NSPredicate(format: "label CONTAINS %@", "agent")).firstMatch
        XCTAssertTrue(tab.waitForExistence(timeout: 20), "the xbin Agent session's tab")
        tab.tap()
        let card = e.app.otherElements.matching(identifier: "job-card:\(jid)").firstMatch
        XCTAssertTrue(card.waitForExistence(timeout: 30), "the proposal's card in the transcript")
        reveal(e, card)
        XCTAssertTrue(card.staticTexts["every day at 07:30"].exists, "its cadence in words")
        XCTAssertTrue(card.staticTexts["Morning triage"].exists, "its name")
        let prompt = card.descendants(matching: .any).matching(identifier: "job-card-prompt").firstMatch
        XCTAssertTrue(prompt.label.contains("Read the new issues since yesterday.") && prompt.label.hasSuffix("…"), "the prompt's first lines: \(prompt.label)")
        e.shot("jobs-04-proposal-card")
        let enable = card.buttons.matching(identifier: "job-enable:\(jid)").firstMatch
        XCTAssertTrue(enable.isHittable, "Enable, one tap")
        enable.tap()
        await e.eventually("enabled on the server, in a zone, with a next run", timeout: 15) {
            let j = try await s.job(jid)
            return j["state"] as? String == "on" && (j["timezone"] as? String ?? "") != "" && (j["next"] as? String ?? "") != ""
        }
        XCTAssertTrue(card.descendants(matching: .any).matching(identifier: "job-enabled:\(jid)").firstMatch.waitForExistence(timeout: 15), "the card says Enabled")
        e.shot("jobs-05-proposal-enabled")
    }

    /// The new screens, light and dark: the tile's list, a job's view, the
    /// new job's form, Settings' section.
    @MainActor
    func test04Gallery() async throws {
        let s = try await prepare()
        let digest = try await s.createJob(["tile": Self.tile, "name": "Log digest", "cadence": "@every 6h",
                                            "prompt": "Read the backend log since the last digest and summarise new errors.", "deployment": ""])
        _ = try await s.createJob(["tile": Self.tile, "name": "Nightly dependency check", "cadence": "0 3 * * 1-5",
                                   "prompt": "Check go.mod for outdated modules, update them, run the tests and report what changed."])
        _ = try await s.createJob(["tile": Self.tile, "name": "Weekly report", "cadence": "0 9 * * 1", "prompt": "Write the weekly usage report.", "state": "off"])
        _ = try? await s.send("POST", "/api/xbin/agent/jobs/\(digest)/run")
        await e2eRunEnded(s, digest)
        for mode in ["light", "dark"] {
            var n = 0
            func shot(_ e: E2E, _ name: String) {
                n += 1
                e.shot(String(format: "jobs-%@-%02d-%@", mode, n, name))
            }
            let e = try launch(["-XbinAppearance", mode])
            openScheduled(e)
            XCTAssertTrue(button(e, "job:\(digest)").waitForExistence(timeout: 20))
            _ = e.until(2) { false }
            shot(e, "tile-list")
            button(e, "job:\(digest)").tap()
            // (the sheet's bar: an iPad's sheet is a card whose lazy form makes Save only once scrolled to)
            XCTAssertTrue(button(e, "job-done").waitForExistence(timeout: 15))
            shot(e, "job")
            e.app.swipeUp(velocity: .slow)
            shot(e, "job-runs")
            button(e, "job-done").tap()
            let new = button(e, "jobs-new")
            XCTAssertTrue(new.waitForExistence(timeout: 10))
            new.tap()
            XCTAssertTrue(button(e, "job-create").waitForExistence(timeout: 10))
            shot(e, "new-job")
            button(e, "job-new-cancel").tap()
            e.app.terminate()
            let f = try launch(["-XbinAppearance", mode])
            openCodingAgents(f)
            let row = button(f, "job:\(digest)")
            reveal(f, row)
            shot(f, "settings")
            f.app.terminate()
        }
    }

    // MARK: Helpers on the server

    @MainActor private func e2eIdle(_ s: E2EServer, _ id: String) async {
        let deadline = Date().addingTimeInterval(90)
        while Date() < deadline {
            let rows = (try? await s.sessionRows(Self.tile)) ?? []
            if rows.first(where: { $0["id"] as? String == id })?["status"] as? String == "idle" { return }
            try? await Task.sleep(nanoseconds: 500_000_000)
        }
        XCTFail("the xbin Agent session \(id) never went idle")
    }

    @MainActor private func e2eRunEnded(_ s: E2EServer, _ id: String) async {
        let deadline = Date().addingTimeInterval(120)
        while Date() < deadline {
            if let j = try? await s.job(id), j["running"] == nil || j["running"] is NSNull, !((j["runs"] as? [Any]) ?? []).isEmpty { return }
            try? await Task.sleep(nanoseconds: 500_000_000)
        }
    }
}

// MARK: - The e2e account's jobs, through the API

extension E2EServer {
    /// A request's status alone (a route this xbind may not have).
    func status(_ method: String, _ path: String) async throws -> Int {
        var r = URLRequest(url: URL(string: address + path)!)
        r.httpMethod = method
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        r.timeoutInterval = 15
        let (_, response) = try await URLSession.shared.data(for: r)
        return (response as? HTTPURLResponse)?.statusCode ?? 0
    }

    /// GET /api/xbin/agent/jobs → the account's jobs.
    func jobs() async throws -> [[String: Any]] {
        let j = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/jobs")) as? [String: Any]
        return j?["jobs"] as? [[String: Any]] ?? []
    }

    func job(_ id: String) async throws -> [String: Any] {
        try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/jobs/\(id)")) as? [String: Any] ?? [:]
    }

    /// POST /api/xbin/agent/jobs (a person's: on unless it says off) → its id.
    func createJob(_ body: [String: Any]) async throws -> String {
        var b = body
        b["timezone"] = b["timezone"] ?? TimeZone.current.identifier
        let j = try JSONSerialization.jsonObject(with: await send("POST", "/api/xbin/agent/jobs", json: b)) as? [String: Any]
        guard let id = j?["id"] as? String, !id.isEmpty else { throw Failure(description: "POST /api/xbin/agent/jobs: no id") }
        return id
    }

    func removeJobs() async throws {
        for j in try await jobs() {
            if let id = j["id"] as? String { _ = try? await send("DELETE", "/api/xbin/agent/jobs/\(id)") }
        }
    }

    /// The account's session rows on a tile.
    func sessionRows(_ tile: String) async throws -> [[String: Any]] {
        try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/term/sessions?cwd=\(tile)")) as? [[String: Any]] ?? []
    }

    /// Why xbin Agent can't start on `tile` ("" it can): GET /agent/providers?cwd=&all=1.
    func xbinAgentWhyNot(_ tile: String) async throws -> String {
        let rows = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/agent/providers?cwd=\(tile)&all=1")) as? [[String: Any]] ?? []
        guard let x = rows.first(where: { $0["id"] as? String == "xbin" }) else { return "this xbind has no xbin Agent" }
        return x["unavailable"] as? String ?? ""
    }

    /// An xbin Agent session on `tile` → its id.
    func startXbinAgent(_ tile: String) async throws -> String {
        let j = try JSONSerialization.jsonObject(with: await send("POST", "/api/xbin/term/sessions",
                                                                  json: ["cwd": tile, "kind": "agent", "provider": "xbin"])) as? [String: Any]
        guard let id = j?["id"] as? String, !id.isEmpty else { throw Failure(description: "POST /api/xbin/term/sessions: no id") }
        return id
    }

    /// Ends the account's xbin Agent sessions on `tile`.
    func endXbinSessions(_ tile: String) async {
        for r in (try? await sessionRows(tile)) ?? [] where r["provider"] as? String == "xbin" {
            if let id = r["id"] as? String { _ = try? await send("DELETE", "/api/xbin/term/sessions/\(id)") }
        }
    }
}
