import XCTest

/// A long conversation on a slow link (D416), against the e2e xbind's fake
/// agent and its `workday` script (sdk/acp/acptest/workday.go: a 1.4 MB
/// screenshot every fourth step). `hack/demo/latency` in front of the xbind
/// makes the link slow; nothing here is held to a time: what a run took is
/// written beside its pictures (`slowlink.txt`).
final class XbinAgentSlowLinkTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The conversation: one named `workday` that is there already (a
    /// measuring run makes it beside the xbind, not over the slow link), else a new one.
    @MainActor private func workday(_ e: E2E) async throws -> String {
        let s = e.server
        let list = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/term/sessions?cwd=\(Self.tile)")) as? [[String: Any]] ?? []
        if let have = list.first(where: { $0["name"] as? String == "workday" })?["id"] as? String { return have }
        let sid = try await s.startAgent(cwd: Self.tile)
        addTeardownBlock { await s.end(sid) }
        try await s.prompt(sid, "workday 40")
        let ended = try await s.waitForTurnEnd(sid, timeout: 180)
        XCTAssertTrue(ended, "the fake agent's workday")
        return sid
    }

    private func note(_ line: String) {
        print("slowlink: \(line)")
        guard let dir = ProcessInfo.processInfo.environment["E2E_DIR"], !dir.isEmpty else { return }
        let f = URL(fileURLWithPath: dir).appendingPathComponent("slowlink.txt")
        let was = (try? String(contentsOf: f, encoding: .utf8)) ?? ""
        try? (was + line + "\n").write(to: f, atomically: true, encoding: .utf8)
    }

    @MainActor
    func test01OpensAtItsEnd() async throws {
        let e = try E2E(self)
        let sid = try await workday(e)
        e.app.launchArguments += ["-XbinAppearance", "light"]
        e.launch()
        e.ensureWorkspace()
        _ = e.until(20) { false } // (what the workspace itself reads first is not what is measured)
        let t0 = Date()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(sid)")!)
        let last = e.containing("workday: 40 steps")
        XCTAssertTrue(last.waitForExistence(timeout: 120), "the conversation's last message")
        note("opened: \(Int(Date().timeIntervalSince(t0) * 1000)) ms as the test sees it, from \(ISO8601DateFormatter().string(from: t0)); \(e.windowState)")
        e.shot("slowlink-01-opened")
        _ = e.until(20) { false }
        note("20 s later: \(e.windowState)")
        e.shot("slowlink-02-later")
    }
}
