import Foundation
import Testing
@testable import XbinCore

/// Disable and delete in the app (D351, D352): who is offered them, the
/// confirmation's and the sheet's words (the web's), the link to a deleted
/// tile's record, and a record as the app reads it.
@Suite struct TileLifecycleTests {
    @Test func managers() {
        let admin = Whoami(json: ["kind": "user", "id": "ana", "admin": true, "features": ["tile-delete/1"]])
        let owner = Whoami(json: ["kind": "user", "id": "bo", "admin": false, "owned": ["apps/mine"], "features": ["tile-delete/1"]])
        let orgAdmin = Whoami(json: ["kind": "user", "id": "cy", "admin": false, "orgs": [["id": "sales", "admin": true]], "features": ["tile-delete/1"]])
        let plain = Whoami(json: ["kind": "user", "id": "di", "admin": false, "features": ["tile-delete/1"]])
        #expect(TileManage.canManage(path: "apps/x", owner: "", who: admin))
        #expect(TileManage.canManage(path: "apps/mine", owner: "user:bo", who: owner))
        #expect(!TileManage.canManage(path: "apps/x", owner: "", who: owner))
        #expect(TileManage.canManage(path: "apps/s", owner: "org:sales", who: orgAdmin))
        #expect(!TileManage.canManage(path: "apps/t", owner: "org:ops", who: orgAdmin))
        #expect(!TileManage.canManage(path: "apps/x", owner: "", who: plain))
        #expect(!TileManage.canManage(path: "apps/x", owner: "", who: nil))
        #expect(TileManage.seesDeleted(admin) && TileManage.seesDeleted(owner) && TileManage.seesDeleted(orgAdmin))
        #expect(!TileManage.seesDeleted(plain))
        #expect(!TileManage.seesDeleted(Whoami(json: ["admin": true])), "no tile-delete/1: no screen")
    }

    @Test func deletable() {
        #expect(TileManage.deletable("apps/x"))
        for p in ["", "root", "shell", "tiles/admin", "xbin/wsagent"] { #expect(!TileManage.deletable(p), "\(p)") }
    }

    @Test func words() throws {
        #expect(TileManage.disableQuestion("apps/x") == "Disable apps/x? It stops now and leaves everyone's screens; an admin enables it again in the admin console. Its terminals and agent sessions keep working.")
        let r = TileManage.lifecycle("apps/x", "disabled")
        #expect(r.method == "POST" && r.path == "/api/xbin/lifecycle")
        #expect(try JSONValue(parsing: r.body ?? Data()) == ["component": "apps/x", "state": "disabled"])
        #expect(TileDeleteSay.lead(date: "Wed 23 Dec 2026", until: "in 7 days")
                == "It stops now and leaves every screen. Everything of it is held, restorable in place, until Wed 23 Dec 2026 (in 7 days); then it is wiped.")
        #expect(TileDeleteSay.deleteButton("apps/x", wipeNow: false) == "Delete apps/x" && TileDeleteSay.deleteButton("apps/x", wipeNow: true) == "Delete and wipe now")
        #expect(TileDeleteSay.postponeButton(3) == "Postpone 3 days" && TileDeleteSay.postponeButton(1) == "Postpone 1 day")
        #expect(TileDeleteSay.typeToDelete("apps/x") == "Type apps/x to delete it")
    }

    @Test func links() {
        #expect(DeletedLink.record(tile: "tiles/admin", fragment: "deleted=dt_0123") == "dt_0123")
        #expect(DeletedLink.record(tile: "tiles/admin", fragment: "tab=runtime&deleted=dt_9") == "dt_9")
        #expect(DeletedLink.record(tile: "tiles/admin", fragment: "deleted=../x") == nil)
        #expect(DeletedLink.record(tile: "apps/x", fragment: "deleted=dt_1") == nil)
        #expect(DeletedLink.record(tile: "tiles/admin", fragment: nil) == nil)
        #expect(DeletedLink.kinds.contains("tile.wipe-failed") && DeletedLink.kinds.count == 6)
    }

    @Test func records() throws {
        let j = try JSONValue(parsing: #"""
        {"deleted":[{"id":"d1","tile":"apps/a","state":"deleted","at":"2026-12-15T10:00:00Z","committed":"2026-12-15T10:00:01Z","by":{"user":"ana","via":"web"},
          "unbound":{"bindings":[{"consumer":"apps/r","slot":"crm","ref":"apps/a","provider":"apps/a"}],"grants":[{"from":"apps/b","target":"apps/a","role":"reader"}]},
          "kept":["people's homes stay"]},
         {"id":"d2","tile":"apps/p","state":"deleted","committed":"2026-12-15T10:00:00Z","wipe":{"at":"2026-12-22T10:00:00Z","state":"scheduled"},"archive":{"available":false,"mine":true},"mine":true},
         {"tile":"no id"}],
         "unreadable":{"d9":"its record is not JSON"}}
        """#)
        let list = DeletedTile.list(j)
        #expect(list.map(\.id) == ["d1", "d2"])
        #expect(list[0].by == "ana" && list[0].when == "2026-12-15T10:00:01Z" && !list[0].mine)
        #expect(list[0].unbound.bindings.map(\.consumer) == ["apps/r"] && list[0].unbound.grants.map(\.role) == ["reader"])
        #expect(list[0].kept == ["People's homes stay."])
        #expect(list[1].mine)
        #expect(DeletedTile.unreadable(j).map(\.0) == ["d9"])
    }
}
