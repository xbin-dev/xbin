import XCTest

/// The workspace agent's waiting tile calls as ONE approval in the app
/// (D372; AgentGroupSheet, XbinCore's DelegationGroup), against the e2e
/// xbind with the workspace agent (XBIN_E2E_WSAGENT=1) and its scripted
/// model, each request filed as "Set the note in apps/note to …" (a PUT on
/// apps/note that needs the person's approval). The dock's Review… opens the
/// group where its request is one of two or more:
/// - test01: three calls, one of them a body longer than a line — held until
///   opened; a line's own Deny; Allow 2 answers exactly the ticked lines;
/// - test02: "Always, every change to note" through the sheet's second step
///   (its "It also allows the 2 other requests…") — xbind sweeps the others
///   (`under: approval:…`);
/// - test03: a late arrival joins marked new and Allow waits again.
/// A conversation that read the web can't be made here (no web for the e2e
/// agent): the banner and marked lines are DelegationGroupTests' (the node
/// cases). Shots: `wsgroup-NN-*.png`.
final class XbinWorkspaceAgentGroupTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil, "no xbind to test against")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    @MainActor private func el(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }

    /// Opens the agent and the group from the dock's Review….
    @MainActor private func openGroup(_ e: E2E, count: Int, file: StaticString = #filePath, line: UInt = #line) {
        e.app.launchArguments += ["-XbinAgentArmSeconds", "3", "-XbinAgentGate", "allow"]
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()
        let review = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "agent-dock-review:")).firstMatch
        XCTAssertTrue(review.waitForExistence(timeout: 60), "the dock's Review…", file: file, line: line)
        XCTAssertTrue(e.containing("Your agent asks for \(count) changes").waitForExistence(timeout: 30), "the dock says it as one", file: file, line: line)
        review.tap()
        XCTAssertTrue(el(e, "group-allow").waitForExistence(timeout: 20), "the group's sheet", file: file, line: line)
    }

    /// The pending call refs on the session's cards.
    @MainActor private func pending(_ e: E2E, _ run: Int) async throws -> Set<String> {
        let cards = try await e.server.wsCall("GET", "/ws/sessions/\(run)/cards")
        return Set((cards["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "call" && ($0["state"] as? String) == "pending" }
            .compactMap { $0["ref"] as? String }.filter { !$0.isEmpty })
    }

    /// Files one note request and returns its id: the one new pending call (the cards' order is not the filing order).
    @MainActor private func file(_ e: E2E, _ run: Int, _ note: String) async throws -> String {
        let before = try await pending(e, run)
        try await e.server.wsSay(run, "Set the note in apps/note to \"\(note)\"")
        let new = try await pending(e, run).subtracting(before)
        return try XCTUnwrap(new.count == 1 ? new.first : nil, "one new pending call (\(new))")
    }

    @MainActor private func state(_ e: E2E, _ id: String) async throws -> (String, String) {
        let r = try await e.server.wsRequest(id)
        return (r["state"] as? String ?? "", r["under"] as? String ?? "")
    }

    @MainActor
    func test01TicksHeldDenyAllow() async throws {
        let e = try E2E(self)
        let run = try await e.server.wsPrepare("E2E group")
        let a = try await self.file(e, run, "Standup at 10:30")
        let long = "Standup moved to 10:30 in room B, " + String(repeating: "bring the quarterly numbers and the hiring plan, ", count: 3)
        let b = try await self.file(e, run, long)
        let c = try await self.file(e, run, "Lunch at noon")
        openGroup(e, count: 3)
        let allow = el(e, "group-allow")
        XCTAssertEqual(el(e, "group-tick:\(a)").value as? String, "ticked")
        XCTAssertEqual(el(e, "group-tick:\(b)").value as? String, "held", "a body longer than a line holds its line")
        XCTAssertTrue(el(e, "group-held:\(b)").exists, "…and says to open it")
        XCTAssertEqual(allow.value as? String, "waiting", "Allow answers nothing at first")
        e.shot("wsgroup-01-group")
        // opened: its whole body on screen, the line may be allowed
        el(e, "group-open:\(b)").tap()
        XCTAssertTrue(el(e, "group-body:\(b)").waitForExistence(timeout: 10), "the whole body")
        XCTAssertTrue(e.until(5) { self.el(e, "group-tick:\(b)").value as? String == "ticked" }, "opened: ticked")
        e.shot("wsgroup-02-opened")
        // a line's own Deny
        el(e, "group-line-deny:\(c)").tap()
        try await e.eventually("the line denied", timeout: 30) { try await self.state(e, c).0 == "denied" }
        XCTAssertTrue(e.until(20) { !self.el(e, "group-line:\(c)").exists }, "it leaves the group")
        XCTAssertTrue(e.until(10) { allow.label == "Allow 2" && allow.value as? String == "armed" }, "Allow 2, armed (\(allow.label))")
        allow.tap()
        try await e.eventually("both allowed", timeout: 30) {
            let (sa, _) = try await self.state(e, a), (sb, _) = try await self.state(e, b)
            return ["approved", "used"].contains(sa) && ["approved", "used"].contains(sb)
        }
        e.shot("wsgroup-03-allowed")
        let cs = try await state(e, c).0
        XCTAssertEqual(cs, "denied", "the denied one stays denied")
    }

    @MainActor
    func test02EveryChangeToTheTile() async throws {
        let e = try E2E(self)
        let run = try await e.server.wsPrepare("E2E group tile")
        for a in try await e.server.wsApprovals() { _ = try? await e.server.send("DELETE", "/api/xbin/delegate/approvals/\(a.id)") }
        let a = try await self.file(e, run, "One")
        let b = try await self.file(e, run, "Two")
        let c = try await self.file(e, run, "Three")
        addTeardownBlock { for x in (try? await e.server.wsApprovals()) ?? [] { _ = try? await e.server.send("DELETE", "/api/xbin/delegate/approvals/\(x.id)") } }
        openGroup(e, count: 3)
        let tile = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "group-always-tile:")).firstMatch
        XCTAssertTrue(tile.waitForExistence(timeout: 10) && tile.label.hasPrefix("Always, every change to "), "the tile's choice (\(tile.label))")
        XCTAssertTrue(e.containing("Always, this exact action (3)").exists, "and the exact action's, for the same call three times")
        XCTAssertTrue(e.until(10) { tile.isEnabled }, "armed like Allow")
        tile.tap()
        let also = el(e, "group-wider-also")
        XCTAssertTrue(also.waitForExistence(timeout: 10), "the sheet's second step")
        XCTAssertEqual(also.label, "It also allows the 2 other requests for this tile waiting here.")
        e.shot("wsgroup-04-wider")
        let go = el(e, "group-wider-allow")
        XCTAssertTrue(e.until(10) { go.isEnabled }, "its own arming")
        go.tap()
        try await e.eventually("all three allowed: one by the approval, two swept", timeout: 30) {
            var swept = 0
            for id in [a, b, c] {
                let (s, under) = try await self.state(e, id)
                guard ["approved", "used"].contains(s) else { return false }
                if under.hasPrefix("approval:") { swept += 1 }
            }
            return swept >= 2
        }
        e.shot("wsgroup-05-swept")
    }

    @MainActor
    func test03LateArrival() async throws {
        let e = try E2E(self)
        let run = try await e.server.wsPrepare("E2E group late")
        let a = try await self.file(e, run, "First")
        let b = try await self.file(e, run, "Second")
        openGroup(e, count: 2)
        let allow = el(e, "group-allow")
        XCTAssertTrue(e.until(10) { allow.value as? String == "armed" }, "armed")
        let late = try await self.file(e, run, "Third")
        XCTAssertTrue(el(e, "group-line:\(late)").waitForExistence(timeout: 30), "the late one joins")
        XCTAssertTrue(e.until(5) { allow.label == "Allow 3" }, "Allow stands for three (\(allow.label))")
        XCTAssertEqual(allow.value as? String, "waiting", "and waits again")
        XCTAssertTrue(e.containing("new").exists, "marked new")
        e.shot("wsgroup-06-late")
        XCTAssertTrue(e.until(10) { allow.value as? String == "armed" })
        allow.tap()
        try await e.eventually("all three allowed", timeout: 30) {
            for id in [a, b, late] { guard ["approved", "used"].contains(try await self.state(e, id).0) else { return false } }
            return true
        }
    }
}
