import Foundation
import Testing
@testable import XbinTerm

/// A session on several tiles: one row, one tab, a place under each of its
/// tiles, counted once.
@Suite struct SessionTilesTests {
    static let six = ["apps/orders", "apps/alerts", "apps/invoices", "apps/shop", "apps/stock", "apps/web"]

    static func rows() -> [TermDirectoryEntry] {
        TermDirectory.decode(Data(#"""
        [{"id":"a1","cwd":"apps/orders","tiles":["apps/orders","apps/shop","apps/stock"],"kind":"agent","provider":"claude","status":"waiting_permission","pending":1},
         {"id":"s1","cwd":"apps/shop","kind":"shell"},
         {"id":"a2","cwd":"apps/stock","kind":"agent","provider":"codex","status":"running","tiles":"no list"}]
        """#.utf8))
    }

    @Test func theSet() {
        let s = SessionTiles("apps/orders", Self.six)
        #expect(s.all == Self.six && s.several && s.count == 6 && s.wire == Self.six)
        #expect(s.has("apps/orders") && s.has("apps/web") && !s.has("apps/we") && !s.has(""))
        #expect(s.name == "orders and 5 more" && s.countWords == "6 tiles" && s.worksWords == "works here and on 5 more tiles")
        // the first named or not, blanks and doubles: the same set
        #expect(SessionTiles("apps/orders", ["apps/shop", "", "apps/shop"]).all == ["apps/orders", "apps/shop"])
        #expect(SessionTiles("apps/orders", ["apps/shop"]).worksWords == "works here and on 1 more tile")
        // one tile says nothing of a set
        let one = SessionTiles("apps/orders", ["apps/orders"])
        #expect(!one.several && one.wire == nil && one.name == "orders" && one.countWords == "1 tile")
        #expect(SessionTiles("").all == [])
        // two that end the same go by their whole path
        let twins = SessionTiles("apps/shop", ["team/shop", "apps/web"])
        #expect(twins.label(of: "apps/shop") == "apps/shop" && twins.label(of: "team/shop") == "team/shop" && twins.label(of: "apps/web") == "web")
        #expect(twins.label(of: "crm/other") == "other", "one that is none of them")
    }

    @Test func theDirectorySaysItsTiles() {
        let rows = Self.rows()
        #expect(rows[0].on.all == ["apps/orders", "apps/shop", "apps/stock"])
        #expect(rows[1].on.all == ["apps/shop"] && rows[2].on.all == ["apps/stock"], "one tile, and a wrong type, say none")
        #expect(rows[0].title == "orders and 2 more" && rows[1].title == "shell" && rows[2].title == "codex")
        #expect(rows[0].statusFacts == ["3 tiles", "waiting: 1 permission"] && rows[2].statusFacts == ["working"])
        #expect(TermDirectory.listPath(cwd: "apps/shop", several: true) == "/api/xbin/term/sessions?cwd=apps%2Fshop&several=1")
        #expect(TermDirectory.listPath(cwd: "apps/shop") == "/api/xbin/term/sessions?cwd=apps%2Fshop")
        #expect(TermDirectory.listPath(several: true) == "/api/xbin/term/sessions")
    }

    @Test func itIsInEachTilesListAndBadge() {
        let rows = Self.rows()
        #expect(TermDirectory.forTile(rows, cwd: "apps/shop").map(\.id) == ["s1", "a1"])
        #expect(TermDirectory.forTile(rows, cwd: "apps/orders").map(\.id) == ["a1"])
        let by = TermDirectory.byTile(rows)
        #expect(by["apps/orders"] == TileSessions(agents: 1, needsYou: 1))
        #expect(by["apps/shop"] == TileSessions(shells: 1, agents: 1, needsYou: 1))
        #expect(by["apps/stock"] == TileSessions(agents: 2, needsYou: 1, busy: 1))
    }

    /// Three tiles say it waits; one thing waits.
    @Test func acrossTilesItCountsOnce() {
        var rows = Self.rows()
        #expect(TermDirectory.waiting(on: ["apps/orders", "apps/shop", "apps/stock"], rows) == 1)
        #expect(TermDirectory.waiting(on: ["apps/stock", "apps/web"], rows) == 1, "a screen without its first tile")
        #expect(TermDirectory.waiting(on: ["apps/web"], rows) == 0)
        rows[2].status = "waiting_permission"
        #expect(TermDirectory.waiting(on: ["apps/orders", "apps/shop", "apps/stock"], rows) == 2)
        // sessions of one tile count as before: the tiles that wait
        let two = [TermDirectoryEntry(id: "x", cwd: "t", kind: .agent, pending: 1), TermDirectoryEntry(id: "y", cwd: "t", kind: .agent, questions: 1)]
        #expect(TermDirectory.waiting(on: ["t", "u"], two) == 1)
    }

    /// Its tab is in its first tile's screen; in the others' it is a row of
    /// what runs there.
    @Test func oneTabAndARowElsewhere() {
        let rows = Self.rows()
        var first = SessionTabs(), other = SessionTabs()
        first.sync(rows, cwd: "apps/orders")
        #expect(first.tabs.map(\.session) == ["a1"] && first.tabs[0].label() == "orders and 2 more")
        #expect(first.running(rows, cwd: "apps/orders").isEmpty)
        other.sync(rows, cwd: "apps/shop")
        #expect(other.tabs.map(\.session) == ["s1"])
        #expect(other.running(rows, cwd: "apps/shop").map(\.id) == ["a1"])
        // the title an agent gave it, or the person, goes before the tiles
        var named = rows
        named[0].name = "Order numbers"
        first.sync(named, cwd: "apps/orders")
        #expect(first.tabs[0].label() == "Order numbers" && named[0].title == "Order numbers")
        // closed there: a row there as well
        first.close(first.tabs[0].key)
        #expect(first.running(rows, cwd: "apps/orders").map(\.id) == ["a1"])
    }

    @Test func theLauncherStartsOnAllOfThem() {
        let past = TileLauncher.Past(id: "h1", provider: "claude", turns: 2, loadable: true, on: SessionTiles("apps/orders", ["apps/orders", "apps/shop"]))
        let l = TileLauncher(tile: "apps/orders", others: Array(Self.six.dropFirst()), providers: [("claude", "Claude Code")], history: [past],
                             vmStatus: nil, vmPref: false)
        #expect(l.heading == "Start a session in orders and 5 more")
        #expect(l.recent[0].title == "orders and 1 more" && l.recent[0].facts == ["Claude Code", "2 tiles", "2 turns"] && l.recent[0].on.count == 2)
        let one = TileLauncher(tile: "apps/orders", providers: [], history: [], vmStatus: nil, vmPref: false)
        #expect(one.heading == "Start a session in apps/orders")
        // a shell's socket names each of them; one tile's is as it was
        #expect(TermPaths.socket(.new(TermNewSession(cwd: "apps/orders", tiles: ["apps/orders", "apps/shop"])))
            == "/ws/term?cwd=apps%2Forders&tiles=apps%2Forders&tiles=apps%2Fshop&gpu=none&api=1")
        #expect(TermPaths.socket(.new(TermNewSession(cwd: "apps/orders", tiles: ["apps/orders"]))) == "/ws/term?cwd=apps%2Forders&gpu=none&api=1")
    }

    @Test func aTerminalsFirstFrameSaysItsTiles() {
        guard case .session(let s) = TermCodec.decodeControl(#"{"op":"session","id":"s1","tiles":["apps/orders","apps/shop"]}"#) else { return #expect(Bool(false)) }
        #expect(s.tiles == ["apps/orders", "apps/shop"])
        #expect(TermCodec.decodeControl(#"{"op":"session","id":"s1"}"#) == .session(TermSessionInfo(id: "s1")))
    }

    @Test func theStripSaysItWorksOnMore() throws {
        let json = #"""
        [{"id":"a1","cwd":"apps/orders","tiles":["apps/orders","apps/shop","apps/stock"],"kind":"agent","provider":"claude","status":"running","turn":1},
         {"id":"a2","cwd":"apps/shop","kind":"agent","provider":"codex","status":"running","turn":1}]
        """#
        var s = TileAgentNoteStore()
        let rows = try #require(TileAgentNote.decode(Data(json.utf8)))
        s.apply(listing: rows, asked: Date(timeIntervalSince1970: 1), now: Date(timeIntervalSince1970: 1))
        let shown = try #require(s.shown())
        #expect(shown.session.on.first == "apps/orders", "its screen is its first tile's")
        #expect(shown.words.word == "works here and on 2 more tiles" && shown.words.short == "working on 3 tiles" && shown.words.button == "Open")
        #expect(s.shown(except: ["a1"])?.words.word == "is working on this tile")
        s.status("a1", TileAgentNote.Summary(status: "waiting_permission", pending: 1, questions: 0, needsSignin: false, turn: 1), at: Date(timeIntervalSince1970: 2))
        #expect(s.shown()?.words.word == "needs your answer")
    }
}

/// "Add tiles": the list xbind answers, what is ticked in it, what stands grey.
@Suite struct TilePickTests {
    static let json = #"""
    {"tiles":[
      {"tile":"apps/shop","name":"Shop","can":true,"calls":true,"near":true},
      {"tile":"apps/stock","name":"Stock","can":true,"calledBy":true,"near":true,"others":["bob"],"trusted":false},
      {"tile":"apps/web","can":true,"calls":true},
      {"tile":"apps/vault","name":"Vault","can":false,"why":"you can only read it","near":true},
      {"tile":"lab/wiki","name":"Wiki","can":true,"others":["bob","ann"],"trusted":true},
      {"name":"no tile"}],
     "last":["apps/orders","apps/shop","apps/vault","lab/wiki"]}
    """#

    static func pick(has: [String] = [], picked: [String] = []) -> TilePick {
        TilePick(first: "apps/orders", has: has, picked: picked, list: TilePickList.decode(Data(json.utf8))!)
    }

    @Test func decodes() {
        let p = Self.pick()
        #expect(TilePickList.path("apps/note tile") == "/api/xbin/term/sessions/tiles?cwd=apps%2Fnote%20tile")
        #expect(p.list.rows.map(\.tile) == ["apps/shop", "apps/stock", "apps/web", "apps/vault", "lab/wiki"])
        #expect(p.list.rows[2].name == "web", "no title: its last part")
        #expect(p.list.rows.map(\.relation) == ["calls it", "called by it", "calls it", "", ""] && p.list.rows[1].others == ["bob"])
        #expect(TilePickRow(tile: "a", calls: true, calledBy: true).relation == "both ways")
        #expect(TilePickList.decode(Data("[]".utf8)) == nil && TilePickList.decode(Data("{}".utf8)) == nil)
    }

    @Test func ticksAndGroups() {
        var p = Self.pick()
        #expect(p.groups.map(\.words) == ["Last time", "Calls it", "It calls", "Same folder"])
        #expect(p.groups.map(\.tiles.count) == [2, 2, 1, 2], "without the tile one starts from, and the one that can't be added")
        p.toggle(p.groups[1])
        #expect(p.tiles.all == ["apps/orders", "apps/shop", "apps/web"] && p.groups[1].on && !p.groups[0].on)
        p.toggle("lab/wiki")
        #expect(p.groups[0].on, "ticked by hand, a group is all in")
        p.toggle(p.groups[1])
        #expect(p.tiles.all == ["apps/orders", "lab/wiki"], "a group that is in goes out")
        p.toggle("apps/vault")
        #expect(!p.isPicked("apps/vault") && p.why(p.list.rows[3]) == "you can only read it")
        p.toggle("lab/wiki")
        #expect(p.tiles.several == false)
    }

    @Test func searchKeepsTheOrder() {
        var p = Self.pick()
        p.search = "ap s"
        #expect(p.shown.map(\.tile) == ["apps/shop", "apps/stock", "apps/web", "apps/vault"].filter { $0.contains("s") })
        p.search = "wiki"
        #expect(p.shown.map(\.tile) == ["lab/wiki"])
        p.search = "zzz"
        #expect(p.shown.isEmpty)
    }

    /// What is ticked as the list opens leads; one that isn't listed any
    /// more has a row, to be taken out by.
    @Test func whatIsTickedLeads() {
        var p = Self.pick()
        p.toggle("lab/wiki")
        #expect(p.shown.map(\.tile).last == "lab/wiki", "nothing moves under the finger")
        p.search = "x"
        p.opened()
        #expect(p.search.isEmpty && p.shown.map(\.tile) == ["lab/wiki", "apps/shop", "apps/stock", "apps/web", "apps/vault"])
        var q = Self.pick(picked: ["apps/gone"])
        #expect(q.shown.first?.tile == "apps/gone" && q.shown.first?.can == false && q.isOpen(q.shown[0]))
        q.toggle("apps/gone")
        #expect(q.picked.isEmpty && !q.isOpen(q.shown[0]) && q.why(q.shown[0]) == "not listed any more")
    }

    /// A running session's tiles are ticked and stay; what is added is said.
    @Test func aSessionsOwnTilesStay() {
        var p = Self.pick(has: ["apps/shop"])
        let shop = p.list.rows[0]
        #expect(p.isPicked("apps/shop") && !p.isOpen(shop) && p.why(shop) == "" && p.added.isEmpty)
        p.toggle("apps/shop"); p.drop("apps/shop")
        #expect(p.isPicked("apps/shop"))
        p.toggle("apps/stock")
        #expect(p.added == ["apps/stock"] && p.tiles.all == ["apps/orders", "apps/shop", "apps/stock"])
        #expect(p.groups.map(\.tiles) == [["lab/wiki"], ["apps/web"], ["apps/stock"], ["apps/stock"]])
    }

    /// The list again: what can't be added any more isn't ticked, the rest stays.
    @Test func aLaterAnswer() {
        var p = TilePick(first: "apps/orders", picked: ["apps/shop", "apps/vault", "apps/elsewhere"])
        #expect(p.tiles.count == 4)
        p.take(TilePickList.decode(Data(Self.json.utf8))!)
        #expect(p.picked == ["apps/shop", "apps/elsewhere"], "one the list doesn't name is xbind's to refuse")
    }

    @Test func fiftyAtMost() {
        let rows = (0..<60).map { TilePickRow(tile: "t/\($0)", near: true) }
        var p = TilePick(first: "a", list: TilePickList(rows: rows))
        p.toggle(p.groups[0])
        #expect(p.tiles.count == 50 && p.room == 0)
        #expect(!p.isOpen(rows[59]) && p.why(rows[59]) == "50 tiles at most" && p.isOpen(rows[0]))
        p.toggle("t/59")
        #expect(p.tiles.count == 50)
        p.toggle("t/0"); p.toggle("t/59")
        #expect(p.isPicked("t/59") && !p.isPicked("t/0"))
    }
}
