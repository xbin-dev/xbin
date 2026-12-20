import Foundation
import Testing
@testable import XbinCore

/// DangerWords is a port of the web chrome's `agent-danger-words.js` (D353):
/// the vectors are that module's own output over a corpus of plans that
/// disable or delete a tile (native/tools/delegation-words.mjs
/// --danger-words), and the port must say exactly the same — which lines
/// wear the frame, that none starts ticked, what an approve names and
/// confirms for each thing the person typed or toggled, when the red button
/// may be pressed and its words, the Needs row, and the card's rows.
@Suite struct DelegationDangerWordsTests {
    let v: JSONValue

    init() throws { v = try Resources.json("danger-words.json") }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func ints(_ j: JSONValue?) -> [Int] { (j?.arrayValue ?? []).compactMap { $0.intValue.map { Int($0) } } }
    private func given(_ j: JSONValue?) -> [Int: String] {
        var out: [Int: String] = [:]
        for (k, x) in j?.objectValue ?? [:] { if let n = Int(k), let t = x.stringValue { out[n] = t } }
        return out
    }

    @Test func theWords() throws {
        #expect(DangerWords.kinds == (v["kinds"]?.arrayValue ?? []).compactMap(\.stringValue))
        let w = v["words"]
        #expect(DangerWords.band == s(w, "band") && DangerWords.facts == s(w, "facts") && DangerWords.reason == s(w, "reason"))
        #expect(DangerWords.decline == s(w, "decline") && DangerWords.enter == s(w, "enter") && DangerWords.stale == s(w, "stale"))
        #expect([1, 2].map(DangerWords.others) == (w?["others"]?.arrayValue ?? []).compactMap(\.stringValue))
        for k in DangerWords.kinds { #expect(PlanWords.knownKind(k) && PlanWords.newerKinds.contains(k), "\(k): drawn, and named in an apply's knows") }
    }

    @Test func sets() throws {
        let sets = try #require(v["sets"]?.arrayValue)
        #expect(sets.count >= 5)
        let now = try #require(DelegateTime.date(.string("2026-11-16T10:16:00Z"))) // the corpus's NOW
        for c in sets {
            let cs = try #require(AdminChangeSet(json: c["json"]))
            let id = cs.id
            #expect(DangerWords.of(cs).map(\.n) == ints(c["of"]), "\(id): of")
            #expect(DangerWords.heading(cs) == s(c, "heading"), "\(id): heading")
            #expect(DangerWords.need(cs) == s(c, "need"), "\(id): need")
            let pn = PlanWords.planNeed(cs)
            #expect(pn.danger == s(c["planNeed"], "danger") && pn.title == s(c["planNeed"], "title") && pn.parts == (c["planNeed"]?["parts"]?.arrayValue ?? []).compactMap(\.stringValue), "\(id): planNeed \(pn)")
            let ticks = PlanWords.planTicks(cs)
            #expect(ticks == ints(c["ticks"]), "\(id): ticks \(ticks)")
            let lines = c["lines"]?.arrayValue ?? []
            #expect(lines.count == cs.items.count, "\(id)")
            for (it, l) in zip(cs.items, lines) {
                let d = DangerWords.isDanger(it)
                #expect(d == l["danger"]?.boolValue, "\(id) \(it.n): danger")
                #expect(DangerWords.tile(it) == s(l, "tile") && DangerWords.verb(it) == s(l, "verb"), "\(id) \(it.n): tile, verb")
                #expect((d ? DangerWords.type(it) : "") == s(l, "type") && (d ? DangerWords.tick(it) : "") == s(l, "tick"), "\(id) \(it.n): type, tick")
                #expect((d ? DangerWords.stays(it) : "") == s(l, "stays"), "\(id) \(it.n): stays")
                #expect(DangerWords.text(it) == s(l, "text"), "\(id) \(it.n): text \(DangerWords.text(it))")
                #expect(DelegationWords.kindTag(it.kind) == s(l, "tag") && PlanWords.knownKind(it.kind) == l["known"]?.boolValue, "\(id) \(it.n): tag")
                #expect(PlanWords.lineState(it).rawValue == s(l, "state"), "\(id) \(it.n): state")
                let r = DelegationWords.resultOf(it)
                #expect(r.word == s(l["result"], "word") && r.text == s(l["result"], "text"), "\(id) \(it.n): result")
            }
            let others = ticks.filter { n in !DangerWords.isDanger(cs.items.indices.contains(n - 1) ? cs.items[n - 1] : nil) }.count
            for g in c["given"]?.arrayValue ?? [] {
                let gv = given(g["given"])
                #expect(DangerWords.chosen(cs, ticks: ticks, given: gv) == ints(g["chosen"]), "\(id) \(gv): chosen")
                let body = Dictionary(uniqueKeysWithValues: (g["body"]?.objectValue ?? [:]).map { (Int($0.key) ?? 0, $0.value.stringValue ?? "") })
                #expect(DangerWords.body(cs, given: gv) == body, "\(id) \(gv): body")
                #expect(DangerWords.armed(cs, given: gv) == g["armed"]?.boolValue, "\(id) \(gv): armed")
                #expect(DangerWords.button(cs, given: gv, others: others) == s(g, "button"), "\(id) \(gv): button \(DangerWords.button(cs, given: gv, others: others))")
                #expect(cs.items.map { DangerWords.confirmed($0, gv[$0.n]) } == (g["confirmed"]?.arrayValue ?? []).compactMap(\.boolValue), "\(id) \(gv): confirmed")
            }
            // the Needs row: what is asked, in the danger tone
            let rows = AgentNeed.rows(requests: [], changesets: [cs], now: now, zone: TimeZone(identifier: "UTC")!)
            let want = c["rows"]?.arrayValue ?? []
            #expect(rows.count == want.count, "\(id): rows")
            for (r, w) in zip(rows, want) {
                #expect(r.title == s(w, "title") && r.danger == s(w, "danger") && r.parts == (w["parts"]?.arrayValue ?? []).compactMap(\.stringValue), "\(id): row \(r)")
            }
        }
    }

    /// The card's rows on the agent's page (D337): a deleted tile and one switched off.
    @Test func cards() throws {
        for c in v["cards"]?.arrayValue ?? [] {
            let got = PageWords.rows(c["json"]?["lines"]?.arrayValue ?? [])
            let want = c["rows"]?.arrayValue ?? []
            #expect(got.count == want.count && !want.isEmpty)
            for (a, b) in zip(got, want) {
                #expect(Int64(a.n) == b["n"]?.intValue && a.kind == s(b, "kind") && a.result == s(b, "result") && a.shape == s(b, "shape") && a.open == b["open"]?.boolValue, "\(a)")
                #expect(a.actGlyph == s(b["act"], "glyph") && a.actLabel == s(b["act"], "label") && a.tile == s(b, "tile") && a.text == s(b, "text"), "\(a)")
                #expect(a.statusGlyph == s(b["status"], "glyph") && a.statusTone == s(b["status"], "tone") && a.statusWord == s(b["status"], "word"), "\(a)")
                #expect(a.els.isEmpty && (b["els"]?.arrayValue ?? []).isEmpty && a.subs.map(\.text) == (b["subs"]?.arrayValue ?? []).map { s($0, "text") }, "\(a)")
            }
        }
    }

    /// The approve the app sends: the kinds it draws, and each confirmed
    /// line's tile — never one the person didn't confirm; a refusal as
    /// changed names its lines.
    @Test func theApprove() throws {
        let cs = try #require(AdminChangeSet(json: try JSONValue(parsing: #"{"id":"0123456789abcdef01234567","plan":true,"state":"proposed","items":[{"n":1,"kind":"tile.delete","args":{"tile":"apps/old"},"line":"Delete the tile apps/old"},{"n":2,"kind":"binding.set","args":{},"line":"Bind"}]}"#)))
        let req = DelegateRoute.apply(cs.id, items: DangerWords.chosen(cs, ticks: [1, 2], given: [1: "apps/old"]), confirm: DangerWords.body(cs, given: [1: "apps/old"]))
        let body = try JSONValue(parsing: try #require(req.body))
        #expect(body["items"] == [1, 2] && body["confirm"] == ["1": "apps/old"])
        let knows = (body["knows"]?.arrayValue ?? []).compactMap(\.stringValue)
        #expect(knows.contains("tile.delete") && knows.contains("tile.disable"))
        let typo = DelegateRoute.apply(cs.id, items: DangerWords.chosen(cs, ticks: [1, 2], given: [1: "apps/ol"]), confirm: DangerWords.body(cs, given: [1: "apps/ol"]))
        let tb = try JSONValue(parsing: try #require(typo.body))
        #expect(tb["items"] == [2] && tb["confirm"] == nil, "a typo chooses nothing and confirms nothing")
        let stale = DelegateOutcome.read(APIResponse(status: 409, headers: [:], body: Data(#"{"error":"what line 1 does changed","changed":[1],"danger":true}"#.utf8)))
        #expect(stale == .changed(what: "danger:1", message: "what line 1 does changed") && DangerWords.changedLines("danger:1") == [1])
        let confirm = DelegateOutcome.read(APIResponse(status: 409, headers: [:], body: Data(#"{"error":"type it","confirm":{"1":"apps/old"}}"#.utf8)))
        #expect(confirm == .failed("type it"), "refused, still waiting — never read as gone")
        #expect(DangerWords.changedLines("signin") == nil)
    }
}
