#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The restore's offer per person (D351, D353) as a tile's manager who is no
/// workspace admin — an account of the test's own, the admin of an org of
/// its own that owns two fresh tiles; the provider's llm slot bound to the
/// LLM connector (a workspace admin's binding, D226), a grant from the
/// consumer that she may re-apply. Against the e2e xbind (with its LLM
/// connector: XBIN_E2E_WSAGENT=1), signed in as her in a fresh start:
/// - test01: the tile's Delete… marks the binding only an admin could put
///   back (and says how many in its footnote), offers no Wipe now, and asks
///   for the path typed before the red button arms; then Settings → Deleted
///   tiles shows her record with Restore and no Postpone or Wipe now;
///   Restore's checklist ticks the grant alone, lists the LLM binding under
///   "Needs a workspace admin", unticked; Re-apply puts back the grant and
///   leaves the binding unbound — each checked on the server;
/// - test02: the inbox row xbind wrote her about the delete (its link
///   `xbin/deleted#deleted=<id>`) opens Deleted tiles on that record.
/// Shots: `mgr-NN-<what>.png`.
final class XbinTileRestoreManagerTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        try XCTSkipIf(ProcessInfo.processInfo.environment["XBIN_E2E_WSAGENT"] != "1",
                      "XBIN_E2E_WSAGENT unset: the e2e xbind has no LLM connector to bind (e2e-xbind.sh)")
    }

    /// The test signed in as her in a fresh start: the next launch forgets that workspace (device revoked).
    override func tearDownWithError() throws {
        guard E2EServer.fromEnvironment() != nil else { return }
        MainActor.assumeIsolated { E2E.forgetFreshWorkspaces() }
    }

    struct Fixture {
        let manager: E2EServer
        let prov: String
        let cons: String
    }

    private static func json(_ s: E2EServer, _ method: String, _ path: String, _ body: [String: Any]? = nil) async throws -> [String: Any] {
        (try JSONSerialization.jsonObject(with: try await s.send(method, path, json: body)) as? [String: Any]) ?? [:]
    }

    private static func q(_ s: String) -> String { s.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? s }

    /// Her account, her org and its two tiles, the admin's LLM binding and the grant; all removed whatever happens.
    @MainActor private func fixture(_ admin: E2EServer) async throws -> Fixture {
        let n = "\(Int(Date().timeIntervalSince1970) % 100000)\(Int.random(in: 10...99))"
        let org = "e2emgr\(n)", user = "mgr\(n)", password = "e2e-mgr-\(Int.random(in: 100_000...999_999))"
        let prov = "apps/e2eprov\(n)", cons = "apps/e2econs\(n)"
        _ = try await admin.send("POST", "/api/xbin/orgs", json: ["id": org, "name": "E2E managers \(n)"])
        _ = try await admin.send("POST", "/api/xbin/users", json: ["id": user, "name": "E2E Manager", "role": "user", "password": password,
                                                                  "orgs": [["org": org, "level": "terminal", "create": true, "admin": true]]])
        for (p, t) in [(prov, "E2E provider"), (cons, "E2E consumer")] {
            _ = try await admin.send("POST", "/api/xbin/create", json: ["path": p, "title": t, "owner": "org:\(org)"])
        }
        addTeardownBlock {
            for p in [prov, cons] {
                let list = (try? await Self.json(admin, "GET", "/api/xbin/tiles/deleted"))?["deleted"] as? [[String: Any]] ?? []
                for r in list where (r["tile"] as? String) == p {
                    if let id = r["id"] as? String { _ = try? await admin.send("POST", "/api/xbin/tiles/deleted/\(id)/wipe", json: ["confirm": p]) }
                }
                if (try? await admin.components())?.contains(p) == true {
                    _ = try? await admin.send("POST", "/api/xbin/tiles/delete", json: ["tile": p, "confirm": p, "wipe": "now", "confirmWipe": p])
                }
            }
            _ = try? await admin.send("DELETE", "/api/xbin/users/\(user)")
            _ = try? await admin.send("DELETE", "/api/xbin/orgs/\(org)")
        }
        // the provider asks for an LLM: its manifest gains an `llm` slot (the editor's route, as the admin)
        let file = try await Self.json(admin, "GET", "/api/xbin/code/file?component=\(Self.q(prov))&file=xbin.json")
        var manifest = (try? JSONSerialization.jsonObject(with: Data((file["content"] as? String ?? "{}").utf8)) as? [String: Any]) ?? [:]
        manifest["interfaces"] = ["llm": ["kind": "http", "service": "openai"]]
        let text = String(decoding: try JSONSerialization.data(withJSONObject: manifest, options: [.prettyPrinted, .sortedKeys]), as: UTF8.self)
        _ = try await admin.send("PUT", "/api/xbin/code/file?component=\(Self.q(prov))&file=xbin.json",
                                 json: ["content": text + "\n", "base": file["rev"] as? String ?? ""])
        let e = try E2E(self)
        await e.eventually("the provider's llm slot read from its manifest", timeout: 30) {
            let b = try await Self.json(admin, "GET", "/api/xbin/bindings")
            let pending = (b["pending"] as? [[String: Any]] ?? []).contains { ($0["component"] as? String) == prov && ($0["slot"] as? String) == "llm" }
            return pending || ((b["bindings"] as? [String: Any])?[prov] as? [String: Any])?["llm"] != nil
        }
        // the workspace admin's binding (D226), which she may not make — and a grant she may
        _ = try await admin.send("POST", "/api/xbin/bindings", json: ["component": prov, "slot": "llm", "provider": "xbin:llm", "add": true])
        _ = try await admin.send("POST", "/api/xbin/grants", json: ["from": cons, "target": prov, "role": "reader"])
        return Fixture(manager: E2EServer(url: admin.url, user: user, password: password), prov: prov, cons: cons)
    }

    private static func llmBound(_ s: E2EServer, _ prov: String) async throws -> Bool {
        let b = try await json(s, "GET", "/api/xbin/bindings")
        let slot = ((b["bindings"] as? [String: Any])?[prov] as? [String: Any])?["llm"]
        return slot.map { String(describing: $0).contains("xbin:llm") } ?? false
    }

    private static func granted(_ s: E2EServer, _ cons: String, _ prov: String) async throws -> Bool {
        let any = try JSONSerialization.jsonObject(with: try await s.send("GET", "/api/xbin/grants"))
        let list = (any as? [String: Any])?["grants"] as? [[String: Any]] ?? (any as? [[String: Any]] ?? [])
        return list.contains { ($0["from"] as? String) == cons && ($0["target"] as? String) == prov && ($0["role"] as? String) == "reader" }
    }

    private static func record(_ s: E2EServer, _ tile: String) async throws -> [String: Any]? {
        (try await json(s, "GET", "/api/xbin/tiles/deleted"))["deleted"].flatMap { $0 as? [[String: Any]] }?.first { ($0["tile"] as? String) == tile }
    }

    /// The app in a fresh start, signed in as her.
    @MainActor private func launchAs(_ manager: E2EServer) throws -> E2E {
        let e = try E2E(self, as: manager)
        e.launchFresh()
        let login = e.app.buttons["Log in"]
        XCTAssertTrue(login.waitForExistence(timeout: 30), "the Welcome of a fresh start")
        e.signIn()
        e.goHome()
        return e
    }

    @MainActor private func any(_ e: E2E, _ id: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: id).firstMatch }
    @MainActor private func button(_ e: E2E, _ id: String) -> XCUIElement { e.app.buttons.matching(identifier: id).firstMatch }

    /// D351, D353: Delete…, then Deleted tiles' Restore and its checklist, as her.
    @MainActor
    func test01DeleteAndRestoreAsAManager() async throws {
        let admin = try XCTUnwrap(E2EServer.fromEnvironment())
        let f = try await fixture(admin)
        let boundBefore = try await Self.llmBound(admin, f.prov)
        XCTAssertTrue(boundBefore, "the admin's LLM binding stands")
        let e = try launchAs(f.manager)
        let row = e.findTile(f.prov)
        row.press(forDuration: 1.2)
        let del = e.app.buttons["Delete…"]
        XCTAssertTrue(del.waitForExistence(timeout: 10), "Delete… in the tile's menu (its org's admin manages it)")
        del.tap()
        // the plan: the line only an admin could put back is marked, the footnote counts it; no Wipe now
        let lead = any(e, "tile-delete-lead")
        XCTAssertTrue(lead.waitForExistence(timeout: 20), "the plan, from the preview")
        e.shot("mgr-01-delete-sheet")
        // (by its words: the line's mark and the binding's provider, wherever the identifiers fall)
        let marked = e.app.descendants(matching: .any)
            .matching(NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", "needs an admin to put back", "xbin:llm")).firstMatch
        XCTAssertTrue(marked.waitForExistence(timeout: 5), "the LLM binding, marked")
        XCTAssertTrue(marked.label.contains("needs an admin to put back"), marked.label)
        XCTAssertTrue(marked.label.contains("xbin:llm"), marked.label)
        let offered = any(e, "tile-delete-offered")
        XCTAssertEqual(offered.label, "A restore offers each one back to re-apply in one click, except the one marked: only a workspace admin may put it back.")
        XCTAssertFalse(any(e, "tile-delete-wipe-now").exists, "no Wipe now for one who is no admin")
        // the destructive rule: nothing preselected, the path typed before the red button arms
        let go = button(e, "tile-delete-go")
        XCTAssertTrue(go.exists && !go.isEnabled, "the red button waits for the path")
        let typed = e.app.textFields.matching(identifier: "tile-delete-typed").firstMatch
        XCTAssertTrue(typed.waitForExistence(timeout: 5))
        if !e.hittableInWindow(typed) { e.app.swipeUp(velocity: .slow) }
        typed.tap()
        typed.typeText(f.prov)
        XCTAssertTrue(e.until(5) { go.isEnabled }, "the path typed: armed a moment later")
        go.tap()
        await e.eventually("the record on the server", timeout: 30) { try await Self.record(admin, f.prov) != nil }
        let recorded = try await Self.record(admin, f.prov)
        let id = try XCTUnwrap(recorded?["id"] as? String)
        let grantedAfterDelete = try await Self.granted(admin, f.cons, f.prov)
        XCTAssertFalse(grantedAfterDelete, "the delete revoked the grant")

        // Settings → Deleted tiles: her record, Restore alone (from Home: the tile was found in All tiles)
        e.goHome()
        let settings = e.app.buttons["Settings"]
        if !settings.waitForExistence(timeout: 10) {
            // why Settings isn't there after the delete (2026-12-17: not found even after going Home)
            let search = e.app.searchFields["Search tiles"]
            print("xbin-e2e restore: no Settings after the delete; search field \(search.exists) value \(String(describing: search.value)) cancel \(e.app.buttons["Cancel"].exists) bars \(e.app.navigationBars.allElementsBoundByIndex.map(\.identifier))")
            e.shot("mgr-01b-no-settings")
            e.endSearch()
        }
        XCTAssertTrue(settings.waitForExistence(timeout: 30))
        settings.tap()
        let deletedRow = button(e, "settings-deleted-tiles")
        XCTAssertTrue(e.revealInList(deletedRow), "Settings → Deleted tiles")
        deletedRow.tap()
        let rec = any(e, "deleted-row:\(id)")
        XCTAssertTrue(rec.waitForExistence(timeout: 20), "her record's row")
        XCTAssertTrue(any(e, "deleted-about").label.hasPrefix("The deleted tiles you managed"), "the screen's words for one who is no admin")
        let restore = rec.buttons.matching(identifier: "deleted-restore").firstMatch
        XCTAssertTrue(restore.exists, "Restore")
        XCTAssertFalse(rec.buttons.matching(identifier: "deleted-postpone").firstMatch.exists, "no Postpone")
        XCTAssertFalse(rec.buttons.matching(identifier: "deleted-wipe").firstMatch.exists, "no Wipe now")
        e.shot("mgr-02-deleted-tiles")
        restore.tap()

        // the checklist: the grant ticked, the LLM binding apart for an admin, never ticked
        let line = any(e, "restored-line")
        XCTAssertTrue(line.waitForExistence(timeout: 30), "the restore's sheet")
        XCTAssertTrue(line.label.hasPrefix("\(f.prov) is back where it was"), line.label)
        let rows = e.app.descendants(matching: .any).matching(identifier: "restored-row")
        XCTAssertEqual(rows.count, 1, "one row she may re-apply: the grant")
        XCTAssertTrue(rows.firstMatch.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", f.cons)).firstMatch.exists,
                      "the row names the grant's tile")
        XCTAssertEqual(rows.firstMatch.switches.firstMatch.value as? String, "1", "preselected")
        XCTAssertTrue(any(e, "restored-needs-admin").exists, "Needs a workspace admin")
        let apart = any(e, "restored-apart-admin")
        XCTAssertTrue(apart.exists && apart.label.contains("xbin:llm"), apart.label)
        XCTAssertEqual(apart.switches.count, 0, "never ticked: no switch")
        let reapply = button(e, "restored-reapply")
        XCTAssertEqual(reapply.label, "Re-apply 1")
        e.shot("mgr-03-checklist")
        reapply.tap()
        await e.eventually("the grant re-applied", timeout: 20) { try await Self.granted(admin, f.cons, f.prov) }
        XCTAssertTrue(any(e, "restored-summary").waitForExistence(timeout: 10))
        XCTAssertTrue(e.until(10) { self.any(e, "restored-summary").label.hasPrefix("1 grant re-applied") }, any(e, "restored-summary").label)
        let boundAfter = try await Self.llmBound(admin, f.prov)
        XCTAssertFalse(boundAfter, "the LLM binding is left for an admin: never posted")
        let listed = try await admin.components()
        XCTAssertTrue(listed.contains(f.prov), "the tile back")
        e.shot("mgr-04-reapplied")
        button(e, "restored-close").tap()
    }

    /// D353: the inbox row about her delete links xbind's deleted tiles page; the app opens its own screen there.
    @MainActor
    func test02InboxRowOpensTheRecord() async throws {
        let admin = try XCTUnwrap(E2EServer.fromEnvironment())
        let f = try await fixture(admin)
        let del = try await Self.json(f.manager, "POST", "/api/xbin/tiles/delete", ["tile": f.prov, "confirm": f.prov])
        let id = try XCTUnwrap(del["id"] as? String)
        let link = "xbin/deleted#deleted=\(id)"
        var nid = ""
        let e0 = try E2E(self)
        await e0.eventually("her inbox row about the delete, linking \(link)", timeout: 30) {
            let o = try await Self.json(f.manager, "GET", "/api/xbin/notifications?view=all&limit=500")
            nid = (o["items"] as? [[String: Any]] ?? []).first { ($0["link"] as? String) == link }?["id"] as? String ?? ""
            return !nid.isEmpty
        }
        let e = try launchAs(f.manager)
        e.openNeedsYou()
        let row = any(e, "inbox-row:\(nid)")
        XCTAssertTrue(row.waitForExistence(timeout: 30), "the row in Needs you's Notifications")
        e.shot("mgr-05-inbox-row")
        row.tap()
        let rec = any(e, "deleted-row:\(id)")
        XCTAssertTrue(rec.waitForExistence(timeout: 30), "Deleted tiles, on the record the row's link names")
        XCTAssertFalse(rec.buttons.matching(identifier: "deleted-wipe").firstMatch.exists, "no Wipe now")
        e.shot("mgr-06-row-opened-record")
    }
}
