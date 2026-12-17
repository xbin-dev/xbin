#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Deleting a tile in the app (D351, D352) and what the inbox and a
/// session's notices left for it (D347), against the e2e xbind (its account
/// a workspace admin):
/// - test01: a tile's long press → Delete…: the plan first, the red button
///   off until the path is typed exactly (no autocorrect, no capitals),
///   then the notice with Undo; Undo restores it in place — each checked on
///   the server;
/// - test02: Settings → Deleted tiles: the record, who and when, its wipe's
///   date and countdown; Postpone… moves the wipe; Restore, then its
///   checklist, closes with the tile back;
/// - test03: Wipe now… asks for the path typed, then the wipe runs;
/// - test04: the inbox's link to a record (`c/tiles/admin/#deleted=<id>`)
///   opens Deleted tiles on it;
/// - test05: an info notice in a tile agent session has its ×, which hides
///   it by its words (the dismissed pref's `notices`), for good;
/// - test06 (with the workspace agent): a notification's link
///   `xbin/agent#c=<conversation>` opens the agent's view on that
///   conversation — one made after the view read its list too;
/// - test07: Disable… asks first (Cancel changes nothing), then switches
///   the tile off.
/// Shots: `life-NN-<what>.png`.
final class XbinTileLifecycleTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor private func launch() throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        return e
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }
    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    private static func json(_ s: E2EServer, _ method: String, _ path: String, _ body: [String: Any]? = nil) async throws -> [String: Any] {
        (try JSONSerialization.jsonObject(with: try await s.send(method, path, json: body)) as? [String: Any]) ?? [:]
    }

    /// A fresh tile of the test's own, and its removal whatever happens.
    @MainActor private func freshTile(_ s: E2EServer, _ tag: String) async throws -> String {
        let path = "apps/e2e\(tag)\(Int(Date().timeIntervalSince1970) % 100000)"
        _ = try await s.send("POST", "/api/xbin/create", json: ["path": path, "title": "E2E \(tag)"])
        addTeardownBlock {
            let list = (try? await Self.json(s, "GET", "/api/xbin/tiles/deleted"))?["deleted"] as? [[String: Any]] ?? []
            for r in list where (r["tile"] as? String) == path {
                if let id = r["id"] as? String { _ = try? await s.send("POST", "/api/xbin/tiles/deleted/\(id)/wipe", json: ["confirm": path]) }
            }
            if (try? await s.components())?.contains(path) == true {
                _ = try? await s.send("POST", "/api/xbin/tiles/delete", json: ["tile": path, "confirm": path, "wipe": "now", "confirmWipe": path])
            }
        }
        return path
    }

    /// A tile's lifecycle state as GET /components says it (absent: enabled; nil: not listed).
    private static func state(_ s: E2EServer, _ tile: String) async throws -> String? {
        let list = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/components")) as? [[String: Any]] ?? []
        guard let c = list.first(where: { ($0["path"] as? String) == tile }) else { return nil }
        return c["state"] as? String ?? "enabled"
    }

    private static func record(_ s: E2EServer, _ tile: String) async throws -> [String: Any]? {
        (try await Self.json(s, "GET", "/api/xbin/tiles/deleted"))["deleted"].flatMap { $0 as? [[String: Any]] }?.first { ($0["tile"] as? String) == tile }
    }

    /// D351: Delete… from the menu, the typed path, the notice and Undo.
    @MainActor
    func test01DeleteTypedPathAndUndo() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let tile = try await freshTile(s, "del")
        let e = try launch()
        e.app.terminate(); e.launch(); e.ensureWorkspace(); e.goHome() // the catalog lists the new tile
        let row = e.findTile(tile)
        row.press(forDuration: 1.2)
        let del = e.app.buttons["Delete…"]
        XCTAssertTrue(del.waitForExistence(timeout: 10), "Delete… in the tile's menu (its manager)")
        XCTAssertTrue(e.app.buttons["Disable…"].exists, "Disable… beside it")
        e.shot("life-01-menu")
        del.tap()
        let lead = any(e, "tile-delete-lead")
        XCTAssertTrue(lead.waitForExistence(timeout: 20), "the plan, from the preview")
        XCTAssertTrue(lead.label.hasPrefix("It stops now and leaves every screen."), lead.label)
        let go = button(e, "tile-delete-go")
        XCTAssertTrue(go.exists && !go.isEnabled, "the red button waits for the path")
        let typed = e.app.textFields.matching(identifier: "tile-delete-typed").firstMatch
        XCTAssertTrue(typed.waitForExistence(timeout: 5))
        if !e.hittableInWindow(typed) { e.app.swipeUp(velocity: .slow) }
        typed.tap()
        typed.typeText(tile.uppercased())
        XCTAssertEqual(typed.value as? String, tile.uppercased(), "no autocorrect, no capitals added or taken")
        XCTAssertFalse(go.isEnabled, "another spelling is not the path")
        typed.typeText(String(repeating: "\u{8}", count: tile.count) + tile + "\n") // Return deletes nothing
        let early = try await Self.record(s, tile)
        XCTAssertNil(early, "Return deleted nothing")
        XCTAssertTrue(e.until(5) { go.isEnabled }, "the path typed: the button is armed a moment later")
        e.shot("life-02-typed")
        go.tap()
        let notice = any(e, "tile-deleted-notice")
        XCTAssertTrue(notice.waitForExistence(timeout: 20), "the notice after the delete")
        XCTAssertTrue(notice.label.hasPrefix("\(tile) was deleted. Its data is held until "), notice.label)
        let rec = try await Self.record(s, tile)
        XCTAssertNotNil(rec, "the record on the server")
        let listed = try await s.components()
        XCTAssertFalse(listed.contains(tile), "the tile left the listing")
        e.shot("life-03-deleted-notice")
        button(e, "tile-deleted-undo").tap()
        let restored = any(e, "tile-restored-notice")
        XCTAssertTrue(restored.waitForExistence(timeout: 30), "what the Undo came to")
        XCTAssertTrue(restored.label.hasPrefix("\(tile) is back where it was"), restored.label)
        await e.eventually("the tile back in the listing", timeout: 20) { try await s.components().contains(tile) }
        let after = try await Self.record(s, tile)
        XCTAssertNil(after, "no record once restored")
        e.shot("life-04-restored")
    }

    /// Opens Settings → Deleted tiles.
    @MainActor private func openDeleted(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let settings = e.app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), file: file, line: line)
        settings.tap()
        let row = button(e, "settings-deleted-tiles")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "Settings → Deleted tiles", file: file, line: line)
        row.tap()
    }

    /// D351, D352: the screen, Postpone, Restore with its checklist.
    @MainActor
    func test02DeletedTilesPostponeRestore() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let tile = try await freshTile(s, "rst")
        let del = try await Self.json(s, "POST", "/api/xbin/tiles/delete", ["tile": tile, "confirm": tile])
        let id = try XCTUnwrap(del["id"] as? String)
        let at0 = ((try await Self.record(s, tile))?["wipe"] as? [String: Any])?["at"] as? String ?? ""
        let e = try launch()
        openDeleted(e)
        let row = any(e, "deleted-row:\(id)")
        XCTAssertTrue(row.waitForExistence(timeout: 20), "the record's row")
        XCTAssertTrue(row.descendants(matching: .any).matching(identifier: "deleted-countdown").firstMatch.label.hasPrefix("in "), "its countdown")
        e.shot("life-05-deleted-tiles")
        row.buttons.matching(identifier: "deleted-postpone").firstMatch.tap()
        let days = e.app.textFields.matching(identifier: "postpone-days").firstMatch
        XCTAssertTrue(days.waitForExistence(timeout: 10))
        days.tap()
        days.typeText("2")
        button(e, "postpone-go").tap()
        await e.eventually("the wipe moved two days", timeout: 20) {
            let at = ((try await Self.record(s, tile))?["wipe"] as? [String: Any])?["at"] as? String ?? ""
            return !at.isEmpty && at != at0
        }
        XCTAssertTrue(any(e, "deleted-note").waitForExistence(timeout: 10), "the screen says it was postponed")
        row.buttons.matching(identifier: "deleted-restore").firstMatch.tap()
        let line = any(e, "restored-line")
        XCTAssertTrue(line.waitForExistence(timeout: 30), "the restore's sheet")
        XCTAssertTrue(line.label.hasPrefix("\(tile) is back where it was"), line.label)
        e.shot("life-06-restored-sheet")
        let close = e.first(of: [e.app.buttons["Skip"], e.app.buttons["Close"]], timeout: 5)
        XCTAssertNotNil(close)
        (close == 0 ? e.app.buttons["Skip"] : e.app.buttons["Close"]).tap()
        await e.eventually("the tile back", timeout: 20) { try await s.components().contains(tile) }
    }

    /// D352: Wipe now, the path typed.
    @MainActor
    func test03WipeNow() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let tile = try await freshTile(s, "wip")
        let del = try await Self.json(s, "POST", "/api/xbin/tiles/delete", ["tile": tile, "confirm": tile])
        let id = try XCTUnwrap(del["id"] as? String)
        let e = try launch()
        openDeleted(e)
        let row = any(e, "deleted-row:\(id)")
        XCTAssertTrue(row.waitForExistence(timeout: 20))
        row.buttons.matching(identifier: "deleted-wipe").firstMatch.tap()
        let typed = e.app.textFields.matching(identifier: "wipe-typed").firstMatch
        XCTAssertTrue(typed.waitForExistence(timeout: 10))
        let go = button(e, "wipe-go")
        XCTAssertFalse(go.isEnabled, "nothing typed: no wipe")
        typed.tap()
        typed.typeText(tile)
        XCTAssertTrue(e.until(5) { go.isEnabled }, "the path typed arms it a moment later")
        e.shot("life-07-wipe")
        go.tap()
        await e.eventually("the wipe began", timeout: 30) {
            let r = try await Self.record(s, tile)
            return r == nil || ((r?["wipe"] as? [String: Any])?["state"] as? String) == "wiping"
        }
    }

    /// D352: the inbox's link to a record.
    @MainActor
    func test04LinkOpensTheRecord() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let tile = try await freshTile(s, "lnk")
        let del = try await Self.json(s, "POST", "/api/xbin/tiles/delete", ["tile": tile, "confirm": tile])
        let id = try XCTUnwrap(del["id"] as? String)
        let e = try launch()
        e.app.open(URL(string: "xbin://\(s.authority)/c/tiles/admin#deleted=\(id)")!)
        XCTAssertTrue(any(e, "deleted-row:\(id)").waitForExistence(timeout: 30), "Deleted tiles, on the record the link names")
        e.shot("life-08-link")
        _ = try? await s.send("POST", "/api/xbin/tiles/deleted/\(id)/restore", json: [:])
    }

    /// D347's notices: the × hides an info line by its words, for good.
    @MainActor
    func test05NoticeDismiss() async throws { try await noticeDismiss([], shots: "life") }

    /// The order a slow network makes, forced (-XbinNoticeReadDelay: the store's read lands after the ×): the
    /// dismissed line never comes back.
    @MainActor
    func test08NoticeDismissWhileItsReadIsOnItsWay() async throws {
        try await noticeDismiss(["-XbinNoticeReadDelay", "3"], shots: "life-slow")
    }

    /// PROOF RUN ONLY (removed after): the same order without the fix (-XbinNoticeUnguarded) brings the line back.
    @MainActor
    func test09ProofUnguardedLoadBringsItBack() async throws {
        let opts = XCTExpectedFailure.Options()
        opts.isStrict = true
        XCTExpectFailure("the unguarded load puts the dismissed line back", options: opts) // (every failure after this, expected; none: the test fails)
        try await noticeDismiss(["-XbinNoticeReadDelay", "3", "-XbinNoticeUnguarded", "YES"], shots: "life-proof")
    }

    @MainActor
    private func noticeDismiss(_ extra: [String], shots: String) async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let tile = "apps/welcome"
        let before = try? await s.send("GET", "/api/xbin/prefs/dismissed")
        addTeardownBlock {
            for x in (try? await s.sessions(cwd: tile)) ?? [] where x.provider == "xbin" || x.provider == "fake" { await s.end(x.id) }
            if let b = before, let v = try? JSONSerialization.jsonObject(with: b) as? [String: Any] { try? await s.setPref("dismissed", v) }
            else { try? await s.setPref("dismissed", nil) }
        }
        try? await s.setPref("dismissed", nil)
        let e = try E2E(self)
        e.app.launchArguments += extra
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openLauncher(tile)
        let xbin = button(e, "launch:agent:xbin"), fake = button(e, "launch:agent:fake")
        let which = e.first(of: [xbin, fake], timeout: 30)
        XCTAssertNotNil(which, "an agent's box")
        // (settled first: tapped while the launcher still slid in, the tap started nothing — 2026-12-17, m1)
        let box = which == 0 ? xbin : fake
        e.settled(box)
        box.tap()
        var session = ""
        await e.eventually("a session", timeout: 60) {
            session = try await s.sessions(cwd: tile).first { $0.provider == (which == 0 ? "xbin" : "fake") }?.id ?? ""
            return !session.isEmpty
        }
        let x = button(e, "agent-notice-dismiss")
        if !x.waitForExistence(timeout: 30) {
            let log = String(decoding: try await s.send("GET", "/api/xbin/term/sessions/\(session)/events"), as: UTF8.self)
            try XCTSkipUnless(log.contains("\"info\":true"), "this session's log holds no info notice to hide (\(which == 0 ? "xbin Agent" : "the fake"))")
            XCTFail("the log holds an info notice the app doesn't offer to hide")
        }
        // the notice that has the × (a session shows more than one info line now — its home, its model calls: the ×
        // query met the next line's × after the first went, 2026-12-17), by its words
        let notice = e.app.descendants(matching: .any).matching(identifier: "agent-notice").allElementsBoundByIndex
            .first { $0.buttons.matching(identifier: "agent-notice-dismiss").firstMatch.exists }
        let words = notice?.staticTexts.firstMatch.label ?? ""
        XCTAssertFalse(words.isEmpty, "the dismissible line's words")
        let line = e.app.staticTexts.matching(NSPredicate(format: "label == %@", words)).firstMatch
        e.shot("\(shots)-09-notice")
        (notice?.buttons.matching(identifier: "agent-notice-dismiss").firstMatch ?? x).tap()
        if e.until(10, { !line.exists }) {
            // …and it stays gone (a read on its way when the × was tapped used to put it back)
            XCTAssertFalse(e.until(6) { line.exists }, "the dismissed line came back")
        } else {
            // what still says the words (a row of the store, or something else that draws them)
            let all = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", words)).allElementsBoundByIndex
            let rows = e.app.descendants(matching: .any).matching(identifier: "agent-notice").allElementsBoundByIndex
            print("xbin-e2e notice: \(all.count) elements say it: \(all.map { "\($0.elementType.rawValue)@\($0.frame)" }); rows \(rows.count), with × \(rows.filter { $0.buttons.matching(identifier: "agent-notice-dismiss").firstMatch.exists }.count)")
            e.shot("\(shots)-09b-still-there")
            XCTAssertTrue(e.until(20) { !line.exists }, "the line goes (late)")
            XCTFail("the line stayed 10 s after its ×")
        }
        await e.eventually("the dismissal stored", timeout: 15) {
            let v = try await s.pref("dismissed") as? [String: Any]
            return !((v?["notices"] as? [String: Any]) ?? [:]).isEmpty
        }
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(session)")!)
        XCTAssertTrue(e.element("Message the agent", in: e.app.textViews).waitForExistence(timeout: 60), "the session again")
        _ = e.until(5) { false } // its notices drawn
        XCTAssertFalse(line.exists, "hidden for good: \(words)")
        e.shot("\(shots)-10-notice-hidden")
    }

    /// D351: Disable… asks first, in the web's words, Cancel the default; Cancel changes nothing, Disable switches
    /// it off (it leaves the listing) — enabled again here after.
    @MainActor
    func test07DisableConfirmation() async throws {
        let s = try XCTUnwrap(E2EServer.fromEnvironment())
        let tile = try await freshTile(s, "dis")
        addTeardownBlock { _ = try? await s.send("POST", "/api/xbin/lifecycle", json: ["component": tile, "state": "enabled"]) }
        let e = try launch()
        e.app.terminate(); e.launch(); e.ensureWorkspace(); e.goHome() // the catalog lists the new tile
        let row = e.findTile(tile)
        row.press(forDuration: 1.2)
        let disable = e.app.buttons["Disable…"]
        XCTAssertTrue(disable.waitForExistence(timeout: 10), "Disable… in the tile's menu (its manager)")
        disable.tap()
        let alert = e.app.alerts["Disable"]
        XCTAssertTrue(alert.waitForExistence(timeout: 10), "the confirmation")
        XCTAssertTrue(alert.staticTexts.matching(NSPredicate(format: "label BEGINSWITH %@", "Disable \(tile)? It stops now and leaves everyone's screens")).count > 0,
                      "the web's words")
        e.shot("life-12-disable-confirm")
        alert.buttons["Cancel"].tap()
        XCTAssertTrue(e.until(5) { !alert.exists }, "Cancel closes it")
        let still = try await Self.state(s, tile)
        XCTAssertEqual(still, "enabled", "Cancel changed nothing")
        row.press(forDuration: 1.2)
        XCTAssertTrue(disable.waitForExistence(timeout: 10))
        disable.tap()
        XCTAssertTrue(alert.waitForExistence(timeout: 10))
        alert.buttons["Disable"].tap()
        await e.eventually("switched off on the server", timeout: 20) { try await Self.state(s, tile) == "disabled" }
        e.shot("life-13-disabled")
    }

    /// D347: `xbin/agent#c=<id>` — the view's own address for a notification's conversation.
    @MainActor
    func test06ConversationLink() async throws {
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no workspace agent (e2e-xbind.sh)")
        let e = try E2E(self)
        _ = try await e.server.wsPrepare("E2E conv first")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.wsOpen()
        XCTAssertTrue(e.containing("E2E conv first").waitForExistence(timeout: 30), "the agent on the first conversation")
        // a conversation the view's list doesn't hold yet
        let later = try await e.server.wsCall("POST", "/ws/sessions", json: ["name": "E2E conv later"])
        let id = try XCTUnwrap((later["session"] as? [String: Any])?["id"] as? Int)
        e.app.buttons.matching(identifier: "agent-close").firstMatch.tap()
        e.app.open(URL(string: "xbin://\(e.server.authority)/xbin/agent#c=\(id)")!)
        XCTAssertTrue(e.containing("E2E conv later").waitForExistence(timeout: 30), "the agent opened on the conversation the link names")
        e.shot("life-11-conversation-link")
    }
}
