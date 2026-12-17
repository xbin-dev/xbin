import Foundation
import Testing
@testable import XbinCore

/// The restore's offer per person (D351, D353; docs/protocol/tiles.md): the
/// wire shapes xbind sends a tile's manager who is no workspace admin, as the
/// app reads them — each offered binding and grant with `may` (always sent),
/// `why` and `needsAdmin`; the preview's lines with `needsAdmin` and `why`
/// and its NEEDS AN ADMIN warning; a record's acts for a person who is no
/// admin; the link of xbind's inbox rows for such a person (`xbin/deleted`).
/// The app's words for them are the web's (checked against its sources).
@Suite struct TileRestoreOfferTests {
    /// POST /tiles/deleted/{id}/restore's answer, as internal/broker/tiledelete_offer.go writes it.
    static let answer = #"""
    {"tile":"apps/crm","lifecycle":"enabled","offer":{
      "bindings":[
        {"consumer":"apps/report","slot":"crm","ref":"apps/crm","provider":"apps/crm","may":true},
        {"consumer":"*","slot":"mail","ref":"apps/crm","provider":"apps/crm","may":false,"why":"only a workspace admin may set the workspace default","needsAdmin":true},
        {"consumer":"apps/other","slot":"db","ref":"apps/gone","provider":"apps/gone","may":false,"why":"apps/gone is not a tile"}],
      "grants":[
        {"from":"apps/report","target":"apps/crm","role":"reader","may":true},
        {"from":"apps/crm","target":"apps/billing","role":"writer","may":false,"why":"you don't manage apps/billing","needsAdmin":true}],
      "admin":["its public host crm.example.com (an admin's to put back)"]},
     "note":""}
    """#

    @Test func offerRowsFollowMay() throws {
        let ans = try JSONValue(parsing: Self.answer)
        let rows = TileDeleteWords.offerRows(ans["offer"])
        // what she may: preselected, in the checklist, posted with the routes' bodies
        let apply = rows.filter { $0.kind != .admin }
        #expect(apply.map(\.kind) == [.binding, .grant])
        #expect(apply.allSatisfy { $0.checked }, "what she may is preselected")
        #expect(apply[0].url == TileDeleteWords.Route.bindings && apply[0].body == ["component": "apps/report", "slot": "crm", "provider": "apps/crm", "add": true])
        #expect(apply[1].url == TileDeleteWords.Route.grants && apply[1].body == ["from": "apps/report", "target": "apps/crm", "role": "reader"])
        // the rest apart, never ticked: by name, with xbind's words
        let apart = rows.filter { $0.kind == .admin }
        #expect(apart.count == 4 && apart.allSatisfy { !$0.checked })
        #expect(apart.map(\.of) == [.binding, .binding, .grant, nil])
        #expect(apart.map(\.needsAdmin) == [true, false, true, false])
        #expect(apart[0].binding?.consumer == "every tile (the workspace default)" && apart[0].why == "only a workspace admin may set the workspace default")
        #expect(apart[1].text == "apps/other db bound to apps/gone: no one can re-apply it as things stand (apps/gone is not a tile)")
        #expect(apart[2].text == "apps/crm may use apps/billing (writer): you don't manage apps/billing")
        #expect(apart[3].text == "its public host crm.example.com (an admin's to put back)")
        // the sheet's two lists: what an admin puts back (the record's own admin entries too), what no one can now
        let admin = apart.filter { $0.needsAdmin || $0.of == nil }, none = apart.filter { $0.of != nil && !$0.needsAdmin }
        #expect(admin.count == 3 && none.count == 1)
        // the Undo's lines for them (shell-delete.js)
        #expect(apart.map(TileDeleteSay.leftLine) == [
            "Only a workspace admin puts this back: every tile (the workspace default) mail bound to apps/crm: only a workspace admin may set the workspace default",
            "apps/other db bound to apps/gone: no one can re-apply it as things stand (apps/gone is not a tile)",
            "Only a workspace admin puts this back: apps/crm may use apps/billing (writer): you don't manage apps/billing",
            "Only a workspace admin puts this back: its public host crm.example.com (an admin's to put back)",
        ])
        // nothing held back is ever posted: only checked binding and grant rows are
        #expect(rows.filter { $0.checked && ($0.kind == .binding || $0.kind == .grant) }.count == 2)
    }

    @Test func anOlderOfferWithoutMayIsTicked() throws {
        let rows = TileDeleteWords.offerRows(try JSONValue(parsing: #"{"bindings":[{"consumer":"apps/r","slot":"crm","ref":"apps/a","provider":"apps/a"}],"grants":[{"from":"apps/r","target":"apps/a","role":"reader"}]}"#))
        #expect(rows.map(\.kind) == [.binding, .grant] && rows.allSatisfy { $0.checked })
    }

    /// GET /tiles/delete-preview for a manager who is no admin (tiledelete_preview.go).
    @Test func previewMarksWhatNeedsAnAdmin() throws {
        let pv = try JSONValue(parsing: #"""
        {"tile":"apps/crm","consumers":[
            {"consumer":"apps/report","slot":"crm","ref":"apps/crm","provider":"apps/crm"},
            {"consumer":"*","slot":"mail","ref":"apps/crm","provider":"apps/crm","needsAdmin":true,"why":"only a workspace admin may set the workspace default"}],
          "own":[{"consumer":"apps/crm","slot":"db","ref":"apps/pg","provider":"apps/pg","mine":true}],
          "grants":[{"from":"apps/crm","target":"apps/billing","role":"writer","needsAdmin":true,"why":"you don't manage apps/billing"}],
          "people":0,"partitions":0,"jobs":0,"sandboxes":0,"backupKeys":0,"stores":1,"wipesAt":"2026-12-24T10:00:00Z",
          "warnings":["NEEDS AN ADMIN: after your restore, only a workspace admin may put back 2 of these: every tile's mail, apps/crm's grant on apps/billing"],
          "kept":[]}
        """#)
        let p = TileDeleteWords.preview(pv, admin: false)
        #expect(p.needsAdmin == 2)
        #expect(p.consumers.map(\.needsAdmin) == [false, true] && p.own.map(\.needsAdmin) == [false] && p.grants.map(\.needsAdmin) == [true])
        #expect(p.consumers[1].why == "only a workspace admin may set the workspace default" && p.grants[0].why == "you don't manage apps/billing")
        #expect(p.warnings.map(\.key) == ["NEEDS AN ADMIN"])
        #expect(p.warnings[0].text.hasPrefix("After your restore, only a workspace admin may put back 2 of these"))
        #expect(p.wipeNow == nil, "no wipe now for one who is no admin")
        #expect(TileDeleteSay.offeredBack(except: p.needsAdmin)
                == "A restore offers each one back to re-apply in one click, except the 2 marked: only a workspace admin may put those back.")
        #expect(TileDeleteSay.offeredBack(except: 1) == "A restore offers each one back to re-apply in one click, except the one marked: only a workspace admin may put it back.")
        #expect(TileDeleteSay.offeredBack(except: 0) == TileDeleteSay.offeredBack)
    }

    /// GET /tiles/deleted's records as a manager who is no admin sees them.
    @Test func recordActsForOneWhoIsNoAdmin() throws {
        let now = TileDeleteWords.ms("2026-12-17T10:00:00Z") ?? 0
        let managed = try JSONValue(parsing: #"{"id":"dt_1","tile":"apps/crm","state":"deleted","committed":"2026-12-16T10:00:00Z","wipe":{"at":"2026-12-23T10:00:00Z","state":"scheduled"},"archive":{"available":true,"mine":true}}"#)
        let person = TileDeleteWords.record(managed, now: now, admin: false)
        #expect(person.restore && !person.postpone && !person.wipe, "Restore, never Postpone or Wipe now")
        #expect(person.mine, "Download my data: her own partition data in it")
        let admin = TileDeleteWords.record(managed, now: now)
        #expect(admin.restore && admin.postpone && admin.wipe && admin.archive)
        // a record that holds only her data: no restore, her data's download
        let mine = try JSONValue(parsing: #"{"id":"dt_2","tile":"apps/p","state":"deleted","committed":"2026-12-16T10:00:00Z","mine":true,"wipe":{"at":"2026-12-23T10:00:00Z","state":"scheduled"},"archive":{"available":false,"mine":true}}"#)
        let m = TileDeleteWords.record(mine, now: now, admin: false)
        #expect(!m.restore && !m.archive && !m.postpone && !m.wipe && m.mine)
    }

    @Test func theDeletedTilesLink() throws {
        #expect(try DeepLink(string: "xbin://w/xbin/deleted#deleted=dt_0123") == .deletedTiles(workspace: "w", record: "dt_0123"))
        #expect(try DeepLink(string: "xbin://w/xbin/deleted") == .deletedTiles(workspace: "w", record: nil))
        #expect(try DeepLink(string: "xbin://w/xbin/deleted#deleted=..%2Fx") == .deletedTiles(workspace: "w", record: nil), "no such id: the list")
        #expect(try DeepLink(string: "xbin://w/xbin/deleted#tab=x&deleted=dt_9") == .deletedTiles(workspace: "w", record: "dt_9"))
        let l = DeepLink.deletedTiles(workspace: "w", record: "dt_1")
        let back = try DeepLink(string: l.string), list = try DeepLink(string: DeepLink.deletedTiles(workspace: "w", record: nil).string)
        #expect(l.workspace == "w" && back == l)
        #expect(list == .deletedTiles(workspace: "w", record: nil))
        // an inbox row's link (and a push's): xbind writes it relative
        #expect(PushPayload(ws: "", kind: "tile.deleted", title: "", link: "xbin/deleted#deleted=dt_7").deepLink(appWorkspace: "w")
                == .deletedTiles(workspace: "w", record: "dt_7"))
        #expect(PushPayload(ws: "", kind: "tile.deleted", title: "", link: "xbin/deleted").deepLink(appWorkspace: "w") == .deletedTiles(workspace: "w", record: nil))
        // the admin's link is as before
        #expect(DeletedLink.record(tile: "tiles/admin", fragment: "deleted=dt_1") == "dt_1")
        #expect(DeletedLink.record(fragment: "deleted=dt_1") == "dt_1" && DeletedLink.record(fragment: nil) == nil)
        // a handed-off activity may carry it
        #expect(HandoffLink.link(fromUserInfo: HandoffLink.userInfo(l)) == l)
    }

    /// The app says the web's words (bx-tile-delete.js, tiles-deleted-sheets.js, deleted-page.js,
    /// bx-tiles-deleted.js): each is found in the web's own source.
    @Test func theWebsWords() throws {
        func web(_ f: String) throws -> String { try String(contentsOf: repoFile("web/\(f)"), encoding: .utf8) }
        let sheets = try web("tiles-deleted-sheets.js"), del = try web("bx-tile-delete.js")
        let page = try web("deleted-page.js"), list = try web("bx-tiles-deleted.js"), parts = try web("partitions-deleted.js")
        for w in [TileDeleteSay.needsAdminHead, TileDeleteSay.notAsThingsStand, TileDeleteSay.nothingYours,
                  "Left unbound: a workspace admin puts ", " back (the admin console, or bx bind and bx grant)."] {
            #expect(sheets.contains(w), "tiles-deleted-sheets.js: \(w)")
        }
        #expect(del.contains(TileDeleteSay.needsAdminMark))
        #expect(del.contains("A restore offers each one back to re-apply in one click, except the ") && del.contains(" marked: only a workspace admin may put "))
        #expect(page.contains(TileDeleteSay.screenAboutPerson))
        #expect(list.contains(TileDeleteSay.emptyPerson))
        #expect(parts.contains(">\(TileDeleteSay.downloadMine)<"))
    }
}
