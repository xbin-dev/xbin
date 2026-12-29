import Foundation
import Testing
@testable import XbinCore

/// A start on several tiles in the app against the web's own words and
/// bodies (native/tools/several-start-words.mjs, over web/agent-several-words.js).
@Suite struct SeveralStartWordsTests {
    @Test func theWebsWordsAndBodies() throws {
        let url = try #require(Bundle.module.url(forResource: "several-start-words", withExtension: "json", subdirectory: "Resources"))
        let v = try JSONValue(parsing: String(contentsOf: url, encoding: .utf8))
        func words(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).compactMap(\.stringValue) }
        func heading(_ j: JSONValue?) -> String { ["before", "strong", "after"].compactMap { j?[$0]?.stringValue }.joined() }
        #expect(v["knows"]?.stringValue == SeveralWords.knows)
        #expect(["legend", "unseen", "unseenPlan", "drawing", "adds", "acts", "calls"].map { v["words"]?[$0]?.stringValue }
            == [SeveralWords.legend, SeveralWords.unseen, SeveralWords.unseenPlan, SeveralWords.reading, SeveralWords.addsLine, SeveralWords.acts, SeveralWords.calls])
        let cases = v["requests"]?.arrayValue ?? []
        #expect(cases.count > 8)
        for c in cases {
            let r = try #require(DelegateRequest(json: c["request"])), at = Comment(rawValue: r.id)
            #expect(DelegationWords.needTitle(r) == c["need"]?.stringValue && DelegationWords.heading(r).plain == heading(c["heading"]), at)
            let now = DelegateTime.date(.string("2026-12-29T10:05:00Z"))!
            #expect(StartWords.batch(requests: [r], failed: [], now: now, zone: TimeZone(identifier: "UTC")!).first?.parts ?? [] == words(c["parts"]), at)
            guard let said = c["said"] else { continue }
            let pick = StartWords.pickOf(r), rows = SeveralWords.tiles(r), session = DelegationWords.sessionRows(r)
            #expect(session.modeText == said["mode"]?.stringValue && session.others == said["calls"]?.stringValue, at)
            #expect(SeveralWords.leftOut(r) == said["leftOut"]?.stringValue && (SeveralWords.trust(r)?.question.tiles.map(\.basis) ?? []) == words(said["trust"]), at)
            #expect((StartWords.inPlace(r) != nil) == said["inPlace"]?.boolValue && StartWords.startView(r, pick).remember.shown == said["remember"]?.boolValue, at)
            for s in c["sheets"]?.arrayValue ?? [] {
                let on = s["continuing"]?.boolValue == true, off = Set(words(s["off"])), adds = SeveralWords.adds(r)
                let p = on == pick.cont ? pick : StartWords.contChoice(pick, r, false)
                let left = SeveralWords.left(rows, without: off, continuing: on), order = SeveralWords.order(rows, adds: adds, continuing: on)
                #expect(left == words(s["left"]) && order.map(\.tile) == words(s["order"]), at)
                #expect(order.filter { !SeveralWords.ticks($0, continuing: on) }.map(\.tile) == words(s["locked"]), at)
                #expect(order.map { SeveralWords.facts($0, adds: adds, continuing: on) } == (s["facts"]?.arrayValue ?? []).map(words), at)
                #expect(SeveralWords.asksHome(r, continuing: on) == s["asks"]?.boolValue, at)
                #expect(SeveralWords.heading(r, left: left.count, continuing: on)?.plain == heading(s["heading"]), at)
                let base = StartWords.sheetBody(r, pick: p, onScreen: "Goal: one API.", base: ["grant": "once"])
                #expect(SeveralWords.body(base, left: left, of: rows) == s["body"], at)
                // (the home question's answer: the web's homeBody then setBody)
                if let t = SeveralWords.trust(r), t.home { #expect(SeveralWords.body(SeveralWords.answer(base, t, trusted: true), left: left, of: rows) == s["trusting"], at) }
            }
        }
    }

    private func vectors() throws -> JSONValue {
        let url = try #require(Bundle.module.url(forResource: "several-start-words", withExtension: "json", subdirectory: "Resources"))
        return try JSONValue(parsing: String(contentsOf: url, encoding: .utf8))
    }

    /// Who can change the tiles a start asks about: each person once, with what they can change.
    @Test func eachPersonOnce() throws {
        let sets = try vectors()["people"]?.arrayValue ?? []
        #expect(sets.count >= 5)
        for s in sets {
            let tiles = (s["tiles"]?.arrayValue ?? []).compactMap { TileHomeQuestion(trust: $0, tile: $0["tile"]?.stringValue ?? "") }
            let want = (s["people"]?.arrayValue ?? []).map { TilesHomeQuestion.Person(who: $0["who"]?.stringValue ?? "", what: ($0["what"]?.arrayValue ?? []).compactMap(\.stringValue)) }
            #expect(TilesHomeQuestion(tiles)?.people == want)
        }
    }

    /// What a fresh home means, also for a conversation that runs; and who answered it for one of the tiles isn't asked.
    @Test func aFreshHome() throws {
        #expect([false, true].map { TilesHomeQuestion.Words.freshLine(talk: $0) } == (try vectors()["fresh"]?.arrayValue ?? []).map(\.stringValue))
        func home(_ s: String) throws -> JSONValue { try JSONValue(parsing: #"{"home":\#(s)}"#) }
        #expect(try TileHomeQuestion.settles(home(#"{"mode":"fresh","choice":"fresh"}"#)) && TileHomeQuestion.settles(home(#"{"mode":"copy","choice":"fresh"}"#)))
        #expect(try !TileHomeQuestion.settles(home(#"{"mode":"fresh","ask":true}"#)) && !TileHomeQuestion.settles(home(#"{"mode":"own","choice":"fresh"}"#)) && !TileHomeQuestion.settles(nil))
    }

    /// A start's brief, by its length: whole up to 16,000 characters, with its length under it (the web's briefShown).
    @Test func aBriefByItsLength() throws {
        let v = try vectors(), lines = v["lines"]?.stringValue ?? "", all = v["long"]?.arrayValue ?? []
        #expect(all.count == 16 && !lines.isEmpty)
        var r = DelegationWords.sessionRows(try #require(DelegateRequest(json: v["requests"]?[0]?["request"])))
        for c in all {
            func n(_ k: String) -> Int { Int(c[k]?.intValue ?? -1) }
            let text = String(repeating: "é", count: n("n")), standing = c["standing"]?.boolValue == true
            (r.brief, r.briefText, r.standing) = standing ? (text + lines, text, lines) : (text, "", "")
            let b = DelegationWords.briefShown(r, all: c["all"]?.boolValue == true)
            #expect(b.clipped == c["clipped"]?.boolValue && b.shown == n("shown") && b.total == n("total") && b.box.count == n("box") && b.text.count == n("text")
                && DelegationWords.lengthNote(b) == c["note"]?.stringValue, "\(c)")
        }
    }
}
