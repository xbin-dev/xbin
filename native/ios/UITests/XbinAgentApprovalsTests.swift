import XCTest

/// Several waiting requests as one approval (D372), in a tile agent's
/// session on the app's agent screen, against the e2e xbind's scripted
/// agent: `permset` asks ten things at once (sdk/acp/acptest permset: three
/// the same "npm test", one the agent marks to refuse, "rm -rf build").
/// The group: ten lines, nine ticked; Allow unarmed at first (Debug's
/// -XbinAgentArmSeconds stretches the 600 ms so the test sees it), then
/// "Allow 9"; "Always allow ‘npm test’" answers the three it covers — the
/// two xbind's new rule answered say so ("your ‘Always allow’ for ‘npm
/// test’"); unticking a line makes Allow wait again; Allow answers exactly
/// the ticked lines; the last one, alone, is its own card again and Reject
/// answers it; the agent's turn then ends. Shots `approvals-NN-*.png`.
final class XbinAgentApprovalsTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func lines(_ e: E2E) -> XCUIElementQuery {
        e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "perm-line:"))
    }

    @MainActor
    func test01SeveralRequestsAreOneApproval() async throws {
        let e = try E2E(self)
        let s = e.server
        let id = try await s.startAgent(cwd: Self.tile)
        addTeardownBlock { await s.end(id) }
        try await s.prompt(id, "permset")
        e.app.launchArguments += ["-XbinAgentArmSeconds", "12"] // (ten lines are counted before it is looked at)
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(id)")!)

        let group = e.app.descendants(matching: .any).matching(identifier: "perm-group").firstMatch
        XCTAssertTrue(group.waitForExistence(timeout: 60), "the ten requests as one approval")
        XCTAssertTrue(e.until(20) { self.lines(e).count == 10 }, "ten lines (\(lines(e).count))")
        let allow = e.app.buttons.matching(identifier: "perm-group-allow").firstMatch
        XCTAssertEqual(allow.label, "Allow 9", "every line ticked but the one the agent marks to refuse")
        XCTAssertEqual(allow.value as? String, "waiting", "Allow answers nothing at first (the misclick guard)")
        XCTAssertTrue(e.containing("Deletes the build folder").exists, "the warned line says why it is unticked")
        e.shot("approvals-01-group")
        XCTAssertTrue(e.until(30) { allow.value as? String == "armed" }, "Allow arms")

        // the standing choice: one "always" for the three npm tests
        let always = e.app.buttons.matching(identifier: "perm-group-always").firstMatch
        XCTAssertTrue(always.exists && always.label.contains("‘npm test’"), "Always allow ‘npm test’ (\(always.exists ? always.label : "none"))")
        XCTAssertTrue(e.until(10) { always.isEnabled }, "armed like Allow")
        always.tap()
        XCTAssertTrue(e.until(30) { self.lines(e).count == 7 }, "the three it covers answered: seven wait (\(lines(e).count))")
        let byRule = e.containing("allowed by your ‘Always allow’ for ‘npm test’")
        XCTAssertTrue(byRule.waitForExistence(timeout: 20), "a request the rule answered says so")
        e.shot("approvals-02-always")

        // untick one: Allow stands for five now and waits again
        let first = lines(e).element(boundBy: 0)
        first.tap()
        XCTAssertTrue(e.until(5) { allow.label == "Allow 5" }, "unticked: \(allow.label)")
        XCTAssertEqual(allow.value as? String, "waiting", "what Allow stands for changed: it waits again")
        XCTAssertTrue(e.until(30) { allow.value as? String == "armed" })
        e.shot("approvals-03-unticked")
        allow.tap()
        // the unticked and the warned keep waiting: still two, still one approval
        XCTAssertTrue(e.until(30) { self.lines(e).count == 2 }, "Allow answered exactly the five ticked (\(lines(e).count) wait)")
        e.shot("approvals-04-two-left")
        XCTAssertTrue(e.containing("2 unticked requests stay waiting").exists, "the unticked lines keep waiting, in the web's words")
        // Deny what was seen: both
        let deny = e.app.buttons.matching(identifier: "perm-group-deny").firstMatch
        XCTAssertTrue(e.until(10) { deny.isEnabled && deny.label == "Deny all" }, "Deny all (\(deny.label))")
        deny.tap()
        XCTAssertTrue(e.until(30) { !group.exists }, "nothing waits")
        let ended = try await s.waitForTurn(id, 1, timeout: 60)
        XCTAssertTrue(ended, "the agent's turn ended: every request answered")
        e.shot("approvals-05-done")
    }
}
