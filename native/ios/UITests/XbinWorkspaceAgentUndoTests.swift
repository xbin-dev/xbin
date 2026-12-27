#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// A summary of earlier turns taken back, in the app (D432), against the e2e
/// xbind with a workspace agent (`XBIN_E2E_WSAGENT=1`). The compaction's line
/// says what the context came to ("12.3k tokens → 9.1k tokens") with Undo
/// beside it; one tap puts the whole conversation back — the server's own
/// view says so —, the line says it was undone, and Undo is gone. Two
/// summaries: the newest is the one that can be undone, then the one before.
/// In light and in dark. `wsundo-<mode>-NN-<what>.png`.
final class XbinWorkspaceAgentUndoTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
    }

    @MainActor
    func test01UndoFromTheLine() async throws {
        for mode in ["light", "dark"] {
            var n = 0
            let e = try E2E(self)
            func shot(_ name: String) {
                n += 1
                e.shot(String(format: "wsundo-%@-%02d-%@", mode, n, name))
            }
            let run = try await e.server.wsPrepare("E2E undo \(mode)")
            for i in 1...5 { try await e.server.wsSay(run, "note number \(i): \(String(repeating: "the boxes in the yard are counted twice a day. ", count: 12))") }
            _ = try await e.server.wsCall("POST", "/runs/\(run)/compact", json: [:])
            for i in 6...8 { try await e.server.wsSay(run, "note number \(i): the yard is empty") }
            _ = try await e.server.wsCall("POST", "/runs/\(run)/compact", json: [:])
            let first = try await e.server.wsUndo(run)
            XCTAssertEqual(first?.ok, true, "the newest summary can be undone")
            let folded = try await e.server.wsFolded(run)
            XCTAssertGreaterThan(folded, 6, "earlier turns are folded")

            e.app.launchArguments += ["-XbinAppearance", mode]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.wsOpen()
            let undo = e.app.buttons.matching(NSPredicate(format: "label == 'Undo'"))
            e.expect(undo.firstMatch, 60, "Undo beside the newest summary's figures")
            XCTAssertEqual(undo.count, 1, "only the newest that stands has it")
            XCTAssertTrue(e.app.descendants(matching: .any).matching(NSPredicate(format: "label MATCHES %@", "(?s).*[0-9.]+k? tokens → [0-9.]+k? tokens.*")).firstMatch.exists,
                          "what the context came to")
            shot("line")

            e.wsRevealInTranscript(undo.firstMatch)
            undo.firstMatch.tap()
            let took = try await until(30) { try await e.server.wsUndo(run)?.step != first?.step }
            XCTAssertTrue(took, "the server undid it")
            let left = try await e.server.wsFolded(run)
            XCTAssertLessThan(left, folded, "its turns count again")
            let second = try await e.server.wsUndo(run)
            XCTAssertEqual(second?.ok, true, "the summary before it is the newest now")
            XCTAssertTrue(e.containing("was undone").waitForExistence(timeout: 20), "the line says that it was undone")
            shot("undone")

            e.expect(undo.firstMatch, 20, "Undo of the summary before it")
            e.wsRevealInTranscript(undo.firstMatch)
            undo.firstMatch.tap()
            let last = try await until(30) { try await e.server.wsUndo(run) == nil }
            XCTAssertTrue(last, "nothing is left to undo")
            let none = try await e.server.wsFolded(run)
            XCTAssertEqual(none, 0, "the whole conversation is back")
            XCTAssertTrue(e.until(20) { !undo.firstMatch.exists }, "and no Undo is on offer")
            shot("whole")

            // it goes on from the whole conversation: the next answer folds nothing again
            try await e.server.wsSay(run, "note number 9: thanks")
            let after = try await e.server.wsFolded(run)
            XCTAssertEqual(after, 0, "it stays undone")
            e.app.terminate()
        }
    }

    /// What the server says comes true within so many seconds.
    @MainActor
    private func until(_ seconds: TimeInterval, _ says: () async throws -> Bool) async throws -> Bool {
        let deadline = Date().addingTimeInterval(seconds)
        while Date() < deadline {
            if try await says() { return true }
            try await Task.sleep(for: .milliseconds(300))
        }
        return try await says()
    }
}

extension E2EServer {
    struct WsUndo: Equatable { let step: Int; let ok: Bool }

    /// Which summary of the conversation can be undone now (the view's `undo`; nil: none).
    func wsUndo(_ run: Int) async throws -> WsUndo? {
        guard let u = try await wsCall("GET", "/runs/\(run)/view")["undo"] as? [String: Any], let step = u["step"] as? Int else { return nil }
        return WsUndo(step: step, ok: (u["ok"] as? Bool) ?? false)
    }

    /// How many of its messages stand folded into a summary.
    func wsFolded(_ run: Int) async throws -> Int {
        let messages = try await wsCall("GET", "/runs/\(run)/view?compacted=1")["messages"] as? [[String: Any]] ?? []
        return messages.filter { ($0["compacted"] as? Bool) == true || ($0["compacted"] as? Int) == 1 }.count
    }
}
