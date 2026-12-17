import Foundation
import Testing
@testable import XbinCore

// A mobile screen's grid (D348): the column count, CSS Grid's sparse
// auto-placement, a card's size within its tile's range; and how a tile
// says what it wants (`/components` `mobile`).

@Suite struct MobileGridTests {
    @Test func columns() {
        #expect(MobileGrid.columns(width: 390) == 4)      // a phone, portrait
        #expect(MobileGrid.columns(width: 320) == 4)      // never fewer than 4
        #expect(MobileGrid.columns(width: 375) == 4)
        #expect(MobileGrid.columns(width: 750) == 6)      // a phone in landscape (inside its safe area): 7 → even
        #expect(MobileGrid.columns(width: 820) == 8)      // an iPad, portrait
        #expect(MobileGrid.columns(width: 1180) == 12)    // an iPad, landscape
        #expect(MobileGrid.columns(width: 2000) == 12)    // never more than 12
        #expect(MobileGrid.rowHeight(textScale: 0.8) == 44 && MobileGrid.rowHeight(textScale: 1.5) == 66)
        // 4 columns on a 390-point phone: 8-point margins and gaps
        #expect(MobileGrid.columnWidth(columns: 4, width: 390) == 87.5)
    }

    /// Placement is CSS Grid's sparse auto-placement: in order, a short
    /// card may sit beside a tall one, holes stay, nothing moves up.
    @Test func placement() {
        let s = { (span: Int, rows: Int?) in CardSpan(span: span, rows: rows) }
        // A 2×4 beside two 2×2s, then a full-width one under all of them.
        var p = MobileGrid.place([s(2, 4), s(2, 2), s(2, 2), s(4, 2)], columns: 4)
        #expect(p.map { [$0.column, $0.row] } == [[0, 0], [2, 0], [2, 2], [0, 4]])
        // A wide card after a small one leaves a hole the next small one doesn't go back to fill (sparse).
        p = MobileGrid.place([s(2, 3), s(4, 3), s(2, 3)], columns: 4)
        #expect(p.map { [$0.column, $0.row] } == [[0, 0], [0, 3], [0, 6]])
        // …but on 8 columns they share a row.
        p = MobileGrid.place([s(2, 3), s(4, 3), s(2, 3)], columns: 8)
        #expect(p.map { [$0.column, $0.row] } == [[0, 0], [2, 0], [6, 0]])
        // A span wider than the grid is the grid's width; auto rows only at full width.
        p = MobileGrid.place([s(8, 3), s(4, nil), s(2, nil)], columns: 4, autoRows: [1: 6])
        #expect(p.map { [$0.column, $0.row, $0.span, $0.rows] } == [[0, 0, 4, 3], [0, 3, 4, 6], [0, 9, 2, MobileGrid.defaultRows]])
        #expect(MobileGrid.rowCount(p) == 12)
        // Frames: 8-point margins and gaps on a 390-point phone, 44-point rows.
        let f = MobileGrid.frame(MobileGrid.Placed(index: 0, column: 2, row: 1, span: 2, rows: 3), columns: 4, width: 390, rowHeight: 44)
        #expect(f.x == 8 + 2 * (87.5 + 8) && f.y == 8 + 52 && f.width == 2 * 87.5 + 8 && f.height == 3 * 44 + 2 * 8)
        #expect(MobileGrid.height(rows: 3, rowHeight: 44) == 16 + 132 + 16)
        #expect(MobileGrid.rows(forHeight: 96, rowHeight: 44) == 2 && MobileGrid.rows(forHeight: 100, rowHeight: 44) == 3)
        #expect(MobileGrid.rows(forHeight: 2000, rowHeight: 44) == 8)
    }

    /// At a large text size every card grows by whole 44-point rows (D350's
    /// second round, kit-format.js `grownRows`), past 8 rows when the text
    /// asks; an `auto` card is its measured content's rows, up to 8 grown.
    @Test func grownPlacementAndAutoRows() {
        let s = { (span: Int, rows: Int?) in CardSpan(span: span, rows: rows) }
        let large = 23.0 / 17.0
        #expect(MobileGrid.grownRows(3, textScale: 1) == 3 && MobileGrid.grownRows(3, textScale: 0.8) == 3)
        // a 2 × 3's 148 points at 23/17 are 200.2: 4 rows' 200 within a point's slack
        #expect(MobileGrid.grownRows(3, textScale: large) == 4 && MobileGrid.grownRows(2, textScale: large) == 3)
        #expect(MobileGrid.grownRows(8, textScale: large) == 11 && MobileGrid.autoBound(textScale: large) == 11)
        #expect(MobileGrid.autoBound(textScale: 1) == 8)
        // at scale 1 the grown placement is the plain one
        let cards = [s(2, 3), s(2, 2), s(4, nil), s(2, 8)]
        #expect(MobileGrid.place(cards, columns: 4, autoRows: [2: 5], textScale: 1) == MobileGrid.place(cards, columns: 4, autoRows: [2: 5]))
        // grown: rows by grownRows, an 8-row card at 11, an unmeasured auto card at its bound
        let p = MobileGrid.place(cards, columns: 4, textScale: large)
        #expect(p.map(\.rows) == [4, 3, 11, 11])
        #expect(p.map { [$0.column, $0.row] } == [[0, 0], [2, 0], [0, 4], [0, 15]])
        // a measured auto card: its content, title bar and inset in whole rows, at most its bound
        #expect(MobileGrid.autoRows(content: 104) == 3, "a 2 × 3 card's content fills 3 rows")
        #expect(MobileGrid.autoRows(content: 105) == 4 && MobileGrid.autoRows(content: 0) == 1)
        #expect(MobileGrid.autoRows(content: 2000) == 8 && MobileGrid.autoRows(content: 2000, textScale: large) == 11)
        #expect(MobileGrid.place([s(4, nil)], columns: 4, autoRows: [0: 6], textScale: large).map(\.rows) == [6])
    }

    /// Who sets a card's size: the tile proposes, the person adjusts
    /// within its range.
    @Test func sizes() {
        let p = CardProposal(json: ["span": 2, "rows": 3, "min": ["span": 2, "rows": 2], "max": ["span": 4, "rows": "auto"]])!
        #expect(MobileGrid.defaultSize(proposal: p, drawsOwnCard: true) == CardSpan(span: 2, rows: 3))
        #expect(MobileGrid.defaultSize(proposal: nil, drawsOwnCard: true) == CardSpan(span: 2, rows: 3))
        #expect(MobileGrid.defaultSize(proposal: nil, drawsOwnCard: false) == CardSpan(span: 2, rows: 2))
        #expect(MobileGrid.clamp(CardSpan(span: 1, rows: 1), to: p) == CardSpan(span: 2, rows: 2))
        #expect(MobileGrid.clamp(CardSpan(span: 9, rows: 8), to: p) == CardSpan(span: 4, rows: 8))
        #expect(MobileGrid.clamp(CardSpan(span: 4, rows: nil), to: p) == CardSpan(span: 4, rows: nil))
        let fixed = CardProposal(json: ["span": 2, "rows": 2, "max": ["span": 2, "rows": 4]])!
        #expect(MobileGrid.clamp(CardSpan(span: 4, rows: nil), to: fixed) == CardSpan(span: 2, rows: 4), "auto only where the tile allows it")
        // the resize handle's steps
        #expect(MobileGrid.resized(CardSpan(span: 2, rows: 3), dSpan: 1, proposal: p, columns: 4) == CardSpan(span: 3, rows: 3))
        #expect(MobileGrid.resized(CardSpan(span: 4, rows: 3), dSpan: 1, proposal: nil, columns: 4) == CardSpan(span: 4, rows: 3))
        #expect(MobileGrid.resized(CardSpan(span: 2, rows: 2), dRows: -1, proposal: p, columns: 4) == CardSpan(span: 2, rows: 2))
        #expect(MobileGrid.resized(CardSpan(span: 2, rows: 2), dRows: 1, proposal: nil, columns: 4) == CardSpan(span: 2, rows: 3))
    }

    /// `/components` `mobile` and `native.pack`; whoami's `native.packs`.
    @Test func tileMobileFromComponents() throws {
        let t = try #require(TileInfo(json: ["path": "apps/shop", "native": ["entry": "native.js", "pack": .string(String(repeating: "a", count: 64))],
                                             "mobile": ["screen": "native/card.js",
                                                        "card": ["span": 2, "rows": 3, "min": ["span": 2, "rows": 2], "max": ["span": 4, "rows": "auto"]],
                                                        "screens": [["route": "orders", "title": "Orders", "icon": "list"], ["route": "#c=42", "title": " Chat "],
                                                                    ["route": "orders", "title": "dup"], ["route": "", "title": "no route"], ["route": "x"]],
                                                        "problem": "files: a/b left out"]]))
        #expect(t.nativePack == String(repeating: "a", count: 64))
        let m = try #require(t.mobile)
        #expect(m.screen == "native/card.js" && m.problem == "files: a/b left out")
        #expect(m.card?.size == CardSpan(span: 2, rows: 3) && m.card?.max == CardSpan(span: 4, rows: nil))
        #expect(m.screens.map(\.route) == ["orders", "c=42"] && m.screens[1].title == "Chat" && m.screens[0].icon == "list")
        #expect(t.innerScreens.count == 2)
        // a web tile's inner screens: none (they are routes of a native view)
        #expect(TileInfo(json: ["path": "apps/web", "mobile": ["screens": [["route": "a", "title": "A"]]]])?.innerScreens.isEmpty == true)
        #expect(TileInfo(json: ["path": "apps/bad", "native": ["entry": "n.js", "pack": "nothex"]])?.nativePack == nil)
        // a card alone (D350's second round): a card entry, no native entry — its screens are its page's fragments
        let alone = try #require(TileInfo(json: ["path": "tiles/admin", "mobile": ["screen": "card.js",
                                                                                     "screens": [["route": "deleted", "title": "Deleted tiles"]]]]))
        #expect(alone.cardAlone && !alone.opensNatively && alone.innerScreens.map(\.route) == ["deleted"])
        #expect(!t.cardAlone, "a tile with a native view is not a card alone")
        #expect(TileInfo(json: ["path": "apps/c", "chrome": true, "mobile": ["screen": "card.js"]])?.cardAlone == false)
        #expect(TileInfo(json: ["path": "apps/d", "mobile": ["screen": ""]])?.cardAlone == false)
        let w = Whoami(json: ["id": "a", "native": ["runtime": 1, "packs": 1, "card": 1]])
        #expect(w.nativePacks == 1 && w.nativeCard == 1)
        #expect(Whoami(json: ["id": "a", "native": ["runtime": 1]]).nativePacks == nil, "an xbind before packs")
    }

    /// A restored tile waits for what decides how it opens (D348): never
    /// its web page first and then the native view.
    @Test func surfaceWhenKnown() {
        let native = TileInfo(path: "apps/n", nativeEntry: "native.js")
        #expect(TileSurface.pickWhenKnown(nil, whoamiLoaded: false, catalogLoaded: false, serverRuntime: nil) == nil)
        #expect(TileSurface.pickWhenKnown(native, whoamiLoaded: false, catalogLoaded: true, serverRuntime: nil) == nil)
        #expect(TileSurface.pickWhenKnown(native, whoamiLoaded: true, catalogLoaded: true, serverRuntime: 1) == .native)
        #expect(TileSurface.pickWhenKnown(nil, whoamiLoaded: true, catalogLoaded: true, serverRuntime: 1) == .web)
        #expect(TileSurface.pickWhenKnown(nil, whoamiLoaded: true, catalogLoaded: false, serverRuntime: 1) == nil)
        #expect(TileSurface.pickWhenKnown(native, whoamiLoaded: false, catalogLoaded: false, serverRuntime: nil, forceWeb: true) == .web)
    }

    /// A card whose tile is gone says, from the tile's deleted record when
    /// the person may see one, when it was deleted and until when it can
    /// be restored — the web editor's words (web/mobile-screens.js).
    @Test func goneCardsDeletedRecord() throws {
        let json: JSONValue = ["deleted": [
            ["id": "d1", "tile": "apps/old", "state": "deleted", "at": "2026-12-20T10:00:00Z", "committed": "2026-12-20T10:00:05Z",
             "wipe": ["at": "2026-12-27T10:00:05.250Z", "state": "scheduled"]],
            ["id": "d0", "tile": "apps/old", "state": "deleted", "at": "2026-12-01T10:00:00Z", "wipesAt": "2026-12-08T10:00:00Z"],
            ["id": "d2", "tile": "apps/wiping", "state": "deleted", "at": "2026-12-20T10:00:00Z",
             "wipe": ["at": "2026-12-27T10:00:00Z", "state": "wiping"]],
            ["id": "d3", "tile": "apps/back", "state": "restoring", "at": "2026-12-20T10:00:00Z"],
            ["state": "deleted"],
        ]]
        let records = DeletedTileRecord.list(json)
        #expect(records.count == 4)
        let utc = TimeZone(identifier: "UTC")!
        let held = try #require(DeletedTileRecord.held(records, path: "apps/old"))
        #expect(held.id == "d1", "the newest held record")
        #expect(DeletedTileRecord.dateWords(held.committed!, zone: utc) == "Sun 20 Dec 2026")
        #expect(MobileCardKind.gone.words(deleted: held, zone: utc)
                == "No longer in this workspace: deleted on Sun 20 Dec 2026; it can be restored until Sun 27 Dec 2026.")
        // while its wipe runs there is no restoring it
        let wiping = try #require(DeletedTileRecord.held(records, path: "apps/wiping"))
        #expect(wiping.cardWords(zone: utc) == "No longer in this workspace: deleted on Sun 20 Dec 2026.")
        // a record that isn't held (being restored), none at all, an answer of another shape: the plain words
        #expect(DeletedTileRecord.held(records, path: "apps/back") == nil)
        #expect(MobileCardKind.gone.words(deleted: nil) == "No longer in this workspace, or not shared with you.")
        #expect(DeletedTileRecord.list(["error": "not found"]).isEmpty && DeletedTileRecord.list(nil).isEmpty)
        // the zone is the device's: late on the 20th in UTC is the 21st in Tokyo
        #expect(DeletedTileRecord.dateWords(DelegateTime.date("2026-12-20T20:00:00Z")!, zone: TimeZone(identifier: "Asia/Tokyo")!) == "Mon 21 Dec 2026")
    }

    @Test func preloadPolicy() {
        #expect(PreloadSetting.automatic.allows(satisfied: true, constrained: false, expensive: true))
        #expect(!PreloadSetting.automatic.allows(satisfied: true, constrained: true, expensive: false))
        #expect(!PreloadSetting.wifiOnly.allows(satisfied: true, constrained: false, expensive: true))
        #expect(PreloadSetting.wifiOnly.allows(satisfied: true, constrained: false, expensive: false))
        #expect(!PreloadSetting.never.allows(satisfied: true, constrained: false, expensive: false))
        #expect(!PreloadSetting.automatic.allows(satisfied: false, constrained: false, expensive: false))
        #expect(PreloadSetting(rawValue: PreloadSetting.fallback.rawValue) == .automatic)
    }

    @Test func homeSnapshot() throws {
        let at = Date(timeIntervalSince1970: 1_800_000_000.123)
        let s = HomeSnapshot(user: "ana", takenAt: at, whoami: ["id": "ana", "native": ["runtime": 1]], components: [["path": "apps/a"]],
                             screens: ["org": []], layout: ["screens": []], legacy: nil, report: ["apps/a": ["level": "ok"]])
        let d = try #require(s.encoded())
        let back = try #require(HomeSnapshot(data: d, user: "ana"))
        #expect(back.whoami == s.whoami && back.components == s.components && back.layout == s.layout && back.legacy == nil)
        #expect(abs(back.takenAt.timeIntervalSince(at)) < 0.002)
        #expect(HomeSnapshot(data: d, user: "bob") == nil, "never another person's Home")
        #expect(HomeSnapshot(data: Data("{\"v\":2,\"user\":\"ana\"}".utf8)) == nil)
        #expect(HomeSnapshot(data: Data("nope".utf8)) == nil)
        #expect(HomeSnapshot.fileName(user: "ana") == "home-ana.json")
        #expect(HomeSnapshot.fileName(user: "a/../b c") == "home-a%2f..%2fb%20c.json")
        #expect(HomeSnapshot(user: "x", takenAt: at, components: .string(String(repeating: "x", count: HomeSnapshot.maxBytes))).encoded() == nil)
    }
}
