import XCTest

/// What needs the person, answered on the agent template's notification
/// (D428; its _backend/needs_acts.go), against the e2e xbind's apps/agent
/// with the scripted model. Sealed pushes on the simulator as
/// XbinNoticeActionsTests' (XBIN_E2E_PUSH=1).
///
/// - test01: an approval whose words say all of what would run: Approve and
///   Deny under it; Approve runs the call without the app coming to the
///   front, and the notification goes.
/// - test02: a question: Reply…, and the words are the answer.
/// - test03: decided on the web meanwhile: the notification goes from the
///   phone.
final class XbinAgentNoticeTests: XCTestCase {
    var relay: String { ProcessInfo.processInfo.environment["XBIN_E2E_PUSH_RELAY"] ?? "" }

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
    }

    /// An agent that asks before side effects, the inbox empty, push on, Home in front.
    @MainActor
    private func ready() async throws -> E2E {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.server.prepareAgent()
        _ = try await e.server.send("PATCH", "/api/apps/agent/config", json: ["approve": true])
        addTeardownBlock { _ = try? await e.server.send("PATCH", "/api/apps/agent/config", json: ["approve": false]) }
        try await e.inboxPushReady(relay)
        e.goHome()
        return e
    }

    @MainActor
    func test01Approve() async throws {
        let e = try await ready()
        let id = try await e.server.ask("call the welcome tile", title: "E2E approve here")
        try await e.server.waitForPark(id)
        e.expect(e.notifyBanner("E2E approve here"), 90, "the push's banner")
        e.notifyActions("E2E approve here", until: "Approve")
        XCTAssertTrue(e.notifyContaining("Ask the welcome tile").exists, "what it is about, in plain words")
        XCTAssertTrue(e.notifyContaining("GET /api/apps/welcome/").exists, "and all of what would run")
        XCTAssertTrue(e.springboard.buttons["Deny"].exists, "Deny beside it")
        e.shot("notice-01-approve")
        e.springboard.buttons["Approve"].tap()
        try await e.server.waitForAnswer(id, "done with xbin_call")
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E approve here|") }, "gone from the phone: \(e.probe())")
        e.expectStillRunning("after Approve")
    }

    @MainActor
    func test02Reply() async throws {
        let e = try await ready()
        let id = try await e.server.ask("ask me a day", title: "E2E a day")
        try await e.server.waitForPark(id)
        e.expect(e.notifyBanner("E2E a day"), 90, "the push's banner")
        e.notifyActions("E2E a day", until: "Reply…")
        XCTAssertTrue(e.notifyContaining("Which day suits you?").exists, "the question itself")
        e.springboard.buttons["Reply…"].tap()
        e.dismissKeyboardTip()
        e.springboard.typeText("On Friday")
        e.shot("notice-02-reply")
        let send = e.springboard.buttons["Send"]
        if send.waitForExistence(timeout: 5) { send.tap() } else { e.springboard.typeText("\n") }
        try await e.server.waitForAnswer(id, "Booked for Friday.")
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E a day|") }, "gone from the phone: \(e.probe())")
    }

    @MainActor
    func test03DecidedElsewhere() async throws {
        let e = try await ready()
        let id = try await e.server.ask("call the welcome tile", title: "E2E decided")
        try await e.server.waitForPark(id)
        e.expect(e.notifyBanner("E2E decided"), 90, "the push's banner")
        _ = try await e.server.send("POST", "/api/apps/agent/runs/\(id)/approve", json: ["approve": false])
        await e.eventually("resolved for the person", timeout: 40) {
            try await e.server.inboxOf("E2E decided")?["state"] as? String == "resolved"
        }
        e.app.activate()
        XCTAssertTrue(e.until(60) { !e.probe().contains("E2E decided|") }, "gone from the phone: \(e.probe())")
        e.shot("notice-03-decided")
    }
}

extension E2EServer {
    /// The newest inbox row titled `title`.
    func inboxOf(_ title: String) async throws -> [String: Any]? {
        let o = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/notifications?view=all&limit=500")) as? [String: Any]) ?? [:]
        return (o["items"] as? [[String: Any]] ?? []).first { $0["title"] as? String == title }
    }
}
