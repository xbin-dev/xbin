import Foundation
import Testing
@testable import XbinCore

/// A session on several tiles, in the app's own words: the home question
/// asked once for all of them, and where each of its tiles stands.
@Suite struct SeveralTilesTests {
    static func answer(_ trust: String, ask: Bool = true) -> JSONValue {
        try! JSONValue(parsing: #"{"home":{"mode":"fresh","ask":\#(ask),"trust":\#(trust)}}"#)
    }
    static let bobs = #"{"tile":"apps/shop","name":"Shop","basis":"tb2_a","ownerKind":"person","owner":"bob","ownerName":"Bob B","editors":["bob","ann"],"names":{"ann":"Ann A"},"through":{"ann":"apps"},"past":["eve"],"pastAdmins":["eve"],"pastMore":true,"allowed":true}"#

    @Test func aTilesQuestion() throws {
        let q = try #require(TileHomeQuestion.of(Self.answer(Self.bobs), tile: "apps/shop"))
        #expect(q.basis == "tb2_a" && q.owner == "bob (Bob B)" && q.editors == ["bob", "ann (Ann A) through apps"])
        #expect(q.past == ["eve (was a workspace admin)", "and others"] && q.allowed)
        #expect(q.facts.map(\.label) == ["Owner", "Can change its code", "Could change it before"])
        #expect(TileHomeQuestion.of(Self.answer(Self.bobs, ask: false), tile: "apps/shop") == nil, "answered: nothing to ask")
        #expect(TileHomeQuestion.of(try JSONValue(parsing: #"{"home":{"mode":"own"}}"#), tile: "a") == nil && TileHomeQuestion.of(nil, tile: "a") == nil)
        let mine = try #require(TileHomeQuestion.of(Self.answer(#"{"basis":"b","ownerKind":"you","editors":["bob"]}"#), tile: "a"))
        #expect(mine.owner == "you" && mine.facts.count == 2)
        let ws = try #require(TileHomeQuestion.of(Self.answer(#"{"basis":"b","ownerKind":"workspace","admin":true}"#), tile: "a"))
        #expect(ws.owner == "the workspace (you administer it)" && ws.facts.count == 1)
    }

    /// One answer for all: each tile's own, the trust for the tile as it was shown.
    @Test func oneAnswerForAll() throws {
        let a = try #require(TileHomeQuestion.of(Self.answer(Self.bobs), tile: "apps/shop"))
        let b = try #require(TileHomeQuestion.of(Self.answer(#"{"basis":"tb2_b","ownerKind":"org","owner":"acme","allowed":true}"#), tile: "lab/x"))
        let q = try #require(TilesHomeQuestion([a, b]))
        #expect(TilesHomeQuestion([]) == nil && q.forbidden == "")
        #expect(TilesHomeQuestion.request("apps/note tile").path == "/api/xbin/agent/signins/home?tile=apps%2Fnote%20tile")
        let trust = q.tiles.map { TilesHomeQuestion.answer($0, .trust) }
        #expect(trust.allSatisfy { $0.method == "PUT" && $0.path == "/api/xbin/agent/signins/home" })
        #expect(try trust.map { try JSONValue(parsing: $0.body ?? Data())["basis"]?.stringValue } == ["tb2_a", "tb2_b"])
        #expect(try JSONValue(parsing: trust[0].body ?? Data())["shown"]?.stringValue == "signin+home")
        let fresh = try JSONValue(parsing: TilesHomeQuestion.answer(a, .fresh).body ?? Data())
        #expect(fresh["choice"]?.stringValue == "fresh" && fresh["basis"] == nil && fresh["tile"]?.stringValue == "apps/shop")
        // a tile that changed is another question: what is armed for the old one isn't for it
        var later = a
        later.basis = "tb2_c"
        #expect(TilesHomeQuestion([later, b])?.id != q.id)
        #expect(q.changeable && TilesHomeQuestion.Words.intro(q.tiles, now: true) == "Someone else can change these tiles' code. What may it see of your home?")
        let was = try #require(TileHomeQuestion.of(Self.answer(#"{"basis":"b","ownerKind":"workspace","past":["eve"]}"#), tile: "a"))
        #expect(TilesHomeQuestion([was])?.changeable == false)
        #expect(TilesHomeQuestion.Words.intro([was], now: false) == "Someone else could change the code of a before. What may it see of your home?")
        #expect(TilesHomeQuestion.Words.title(1) == "Which home for this session?" && TilesHomeQuestion.Words.trust(q.tiles) == "Trust these 2 tiles" && TilesHomeQuestion.Words.trust([a]) == "Trust Shop")
        #expect(TilesHomeQuestion.Words.risk(1).hasPrefix("Its code, and whoever") && TilesHomeQuestion.Words.risk(2).hasPrefix("Their code"))
        // trusting is off here: said with the tile it is about
        let off = try #require(TileHomeQuestion.of(Self.answer(#"{"basis":"b","ownerKind":"you","allowed":false}"#), tile: "a"))
        #expect(TilesHomeQuestion([a, off])?.forbidden == "a: trusting a tile's source is switched off for this workspace")
    }

    @Test func whereATileStands() {
        func st(building: Bool = false, heard: String? = nil, _ hold: TileHold? = nil, working: Bool = false) -> TileStanding {
            TileStanding(building: building, heard: heard, hold: hold, working: working)
        }
        #expect(st() == .live && st(building: true, heard: "x") == .building && st(TileHold(building: true)) == .building)
        #expect(st(heard: "build failed:\n# shop/backend\nmain.go:3: undefined: x\nmore") == .failed("main.go:3: undefined: x"), "as xbind says it")
        #expect(st(heard: "x", TileHold(held: true, changed: 1, sessions: 1), working: true) == .failed("x"), "it goes on while it waits")
        #expect(st(TileHold(held: true, changed: 2, sessions: 1), working: true) == .waiting)
        #expect(st(TileHold(held: true, changed: 0, sessions: 1), working: true) == .live, "nothing of it changed")
        #expect(st(TileHold(held: true, changed: 0, sessions: 2), working: true) == .shared)
        #expect(st(TileHold(held: true, changed: 0, sessions: 1)) == .shared, "this one is idle: the one at work is another")
        #expect([TileStanding.building, .failed("x"), .shared, .waiting, .paused, .live].map(\.word)
            == ["building", "failed", "another agent works on it", "not live yet", "live reload is paused", "live"])
    }

    /// A failure the app didn't hear of — it was closed — is in the tile's own answer, though its old version serves.
    @Test func whatFailedBeforeTheAppLooked() throws {
        let read = TileHold(json: try JSONValue(parsing: #"{"tile":"a","enabled":true,"held":false,"changed":0,"sessions":0,"liveReload":"main","failed":"main.go:3: undefined: x"}"#))
        #expect(read.failed == "main.go:3: undefined: x" && read.paused == false)
        #expect(TileStanding(building: false, heard: nil, hold: read, working: false) == .failed("main.go:3: undefined: x"))
        #expect(TileStanding(building: false, heard: "", hold: read, working: false) == .live, "a build that went well since is newer")
        let held = read.updated(by: TileHold(json: try JSONValue(parsing: #"{"held":true,"changed":1,"sessions":1,"building":false}"#)))
        #expect(held.held && held.failed == read.failed && held.paused == false && held.enabled == true, "an event says nothing of these")
        let paused = TileHold(json: try JSONValue(parsing: #"{"held":false,"changed":0,"sessions":0,"liveReload":""}"#))
        #expect(paused.paused == true && TileStanding(building: false, heard: nil, hold: paused, working: false) == .paused)
        #expect(TileHold(json: nil).paused == nil)
    }

    @Test func aHeldTileSaysItIsOneOfSeveral() {
        #expect(TileHoldWords.explanation(TileHold(held: true, changed: 1, sessions: 1), more: 5).hasPrefix("A coding agent works on this tile and 5 more: saves wait"))
        #expect(TileHoldWords.explanation(TileHold(held: true, changed: 1, sessions: 2), more: 5).hasPrefix("2 coding agents work on this tile: "))
    }
}
