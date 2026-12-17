import Foundation
import Testing
@testable import XbinCore

/// TileDeleteWords is a port of web/tile-delete-words.js (D351, D352): the
/// vectors are that module's own output over a corpus of previews, answers,
/// offers and records (native/tools/app-words.mjs --tile-delete), in UTC.
@Suite struct TileDeleteWordsTests {
    let v: JSONValue
    let utc = TimeZone(identifier: "UTC")!
    init() throws { v = try Resources.json("tile-delete-words.json") }

    var now: Double { TileDeleteWords.ms(v["now"]?.stringValue ?? "") ?? 0 }
    private func s(_ j: JSONValue?) -> String { j?.stringValue ?? "" }
    private func strings(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).compactMap(\.stringValue) }

    @Test func routes() {
        let r = v["routes"]
        #expect(TileDeleteWords.Route.preview("apps/a b") == s(r?["preview"]))
        #expect(TileDeleteWords.Route.del == s(r?["del"]) && TileDeleteWords.Route.list == s(r?["list"]))
        #expect(TileDeleteWords.Route.restore("d1") == s(r?["restore"]) && TileDeleteWords.Route.wipe("d1") == s(r?["wipe"]))
        #expect(TileDeleteWords.Route.postpone("d1") == s(r?["postpone"]) && TileDeleteWords.Route.archive("d1") == s(r?["archive"]))
        #expect(TileDeleteWords.Route.bindings == s(r?["bindings"]) && TileDeleteWords.Route.grants == s(r?["grants"]))
        for c in v["routeMissing"]?.arrayValue ?? [] {
            #expect(TileDeleteWords.routeMissing(Int(c[0]?.intValue ?? 0), c[1]) == c[2]?.boolValue, "\(c)")
        }
        for c in v["missing"]?.arrayValue ?? [] { #expect(TileDeleteWords.missing(s(c[0])) == s(c[1])) }
    }

    @Test func time() {
        for d in v["dates"]?.arrayValue ?? [] {
            let at = s(d["at"])
            #expect(TileDeleteWords.date(at, tz: utc) == s(d["date"]), "\(at)")
            #expect(TileDeleteWords.dateTime(at, tz: utc) == s(d["dateTime"]), "\(at)")
            #expect(TileDeleteWords.until(at, now: now) == s(d["until"]), "\(at)")
            #expect(TileDeleteWords.ago(at, now: now) == s(d["ago"]), "\(at)")
            #expect(TileDeleteWords.soon(at, now: now) == d["soon"]?.boolValue, "\(at)")
        }
        for c in v["moreUntil"]?.arrayValue ?? [] {
            let at = DelegateTime.rfc3339(Date(timeIntervalSince1970: (now + (c[0]?.doubleValue ?? 0) * 60000) / 1000))
            #expect(TileDeleteWords.until(at, now: now) == s(c[1]), "\(c)")
        }
        for c in v["moreAgo"]?.arrayValue ?? [] {
            let at = DelegateTime.rfc3339(Date(timeIntervalSince1970: (now - (c[0]?.doubleValue ?? 0) * 60000) / 1000))
            #expect(TileDeleteWords.ago(at, now: now) == s(c[1]), "\(c)")
        }
        for c in v["by"]?.arrayValue ?? [] { #expect(TileDeleteWords.by(c[0]) == s(c[1])) }
        for c in v["postponeDays"]?.arrayValue ?? [] { #expect(TileDeleteWords.postponeDays(s(c[0])) == Int(c[1]?.intValue ?? -1), "\(c)") }
        for c in v["postponedTo"]?.arrayValue ?? [] {
            #expect(TileDeleteWords.postponedTo(s(c[0]), days: Int(c[1]?.intValue ?? 0), now: now) == s(c[2]), "\(c)")
        }
    }

    private func binding(_ b: TileDeleteWords.Binding, _ j: JSONValue?) -> Bool {
        b.consumer == s(j?["consumer"]) && b.slot == s(j?["slot"]) && b.provider == s(j?["provider"]) && b.route == s(j?["route"])
            && b.cap == s(j?["cap"]) && b.mine == j?["mine"]?.boolValue && b.needsAdmin == j?["needsAdmin"]?.boolValue && b.why == s(j?["why"])
    }
    private func grant(_ g: TileDeleteWords.Grant, _ j: JSONValue?) -> Bool {
        g.from == s(j?["from"]) && g.target == s(j?["target"]) && g.role == s(j?["role"]) && g.needsAdmin == j?["needsAdmin"]?.boolValue && g.why == s(j?["why"])
    }

    @Test func previews() {
        for c in v["refusalHint"]?.arrayValue ?? [] { #expect(TileDeleteWords.refusalHint(s(c[0])) == s(c[1]), "\(c)") }
        for c in v["sentence"]?.arrayValue ?? [] { #expect(TileDeleteWords.sentence(s(c[0])) == s(c[1])) }
        let all = v["previews"]?.arrayValue ?? []
        #expect(all.count == 10)
        for c in all {
            let m = TileDeleteWords.preview(c["pv"], admin: c["admin"]?.boolValue == true), w = c["model"]
            let tag = "\(m.tile) admin=\(c["admin"]?.boolValue == true)"
            #expect(m.tile == s(w?["tile"]) && m.refusal == s(w?["refusal"]) && m.hint == s(w?["hint"]), "\(tag)")
            if !m.refusal.isEmpty { continue }
            #expect(m.stops == strings(w?["stops"]), "\(tag) stops \(m.stops)")
            #expect(m.people == s(w?["people"]) && m.held == s(w?["held"]) && m.wipeAt == s(w?["wipeAt"]) && m.partitions == s(w?["partitions"]), "\(tag)")
            #expect(m.notHeld == strings(w?["notHeld"]) && m.notBack == strings(w?["notBack"]), "\(tag)")
            let ws = w?["warnings"]?.arrayValue ?? []
            #expect(m.warnings.count == ws.count && zip(m.warnings, ws).allSatisfy { $0.key == s($1["key"]) && $0.text == s($1["text"]) }, "\(tag) \(m.warnings)")
            let cs = w?["consumers"]?.arrayValue ?? [], os = w?["own"]?.arrayValue ?? [], gs = w?["grants"]?.arrayValue ?? []
            #expect(m.consumers.count == cs.count && zip(m.consumers, cs).allSatisfy(binding), "\(tag) consumers")
            #expect(m.own.count == os.count && zip(m.own, os).allSatisfy(binding), "\(tag) own")
            #expect(m.grants.count == gs.count && zip(m.grants, gs).allSatisfy(grant), "\(tag) grants")
            if w?["wipeNow"] == .null { #expect(m.wipeNow == nil, "\(tag)") } else { #expect(m.wipeNow == strings(w?["wipeNow"]), "\(tag) \(m.wipeNow ?? [])") }
            #expect(m.needsAdmin == Int(w?["needsAdmin"]?.intValue ?? -1), "\(tag) needsAdmin")
        }
        for c in v["wipeNowRecords"]?.arrayValue ?? [] { #expect(TileDeleteWords.wipeNow(record: c[0]) == strings(c[1]), "\(c[0] ?? .null)") }
    }

    @Test func deleting() {
        for c in v["typed"]?.arrayValue ?? [] { #expect(TileDeleteWords.typedOK(s(c[0]), s(c[1])) == c[2]?.boolValue, "\(c)") }
        for c in v["body"]?.arrayValue ?? [] {
            let got = TileDeleteWords.body(s(c[0]), typed: s(c[1]), wipeNow: c[2]?.boolValue == true, typedWipe: s(c[3]))
            #expect((got ?? .null) == (c[4] ?? .null), "\(c)")
        }
        for c in v["deleted"]?.arrayValue ?? [] {
            let got = TileDeleteWords.deletedLine(c[0], now: now, tz: utc)
            #expect(got.text == s(c[1]?["text"]) && got.undo == c[1]?["undo"]?.boolValue, "\(got)")
        }
        for c in v["restored"]?.arrayValue ?? [] { #expect(TileDeleteWords.restoredLine(c[0]) == s(c[1])) }
    }

    @Test func offers() {
        for c in v["offers"]?.arrayValue ?? [] {
            let rows = TileDeleteWords.offerRows(c[0]), want = c[1]?.arrayValue ?? []
            #expect(rows.count == want.count, "\(rows.map(\.key))")
            for (r, w) in zip(rows, want) {
                #expect(r.key == s(w["key"]) && r.kind.rawValue == s(w["kind"]) && r.checked == w["checked"]?.boolValue, "\(r.key)")
                switch r.kind {
                case .binding: #expect(binding(r.binding!, w["line"]) && r.url == s(w["url"]) && r.body == w["body"], "\(r.key)")
                case .grant: #expect(grant(r.grant!, w["line"]) && r.url == s(w["url"]) && r.body == w["body"], "\(r.key)")
                case .admin:
                    #expect(r.text == s(w["text"]), "\(r.key)")
                    // an entry xbind's verdict held back (nx-fix-b B1): its kind, its line, the route's words
                    #expect((r.of?.rawValue ?? "") == s(w["of"]) && r.why == s(w["why"]) && r.needsAdmin == (w["needsAdmin"]?.boolValue ?? false), "\(r.key)")
                    if r.of == .binding { #expect(binding(r.binding!, w["line"]), "\(r.key)") }
                    if r.of == .grant { #expect(grant(r.grant!, w["line"]), "\(r.key)") }
                }
            }
            // every binding and grant is preselected; an admin's row never is
            #expect(rows.allSatisfy { $0.checked == ($0.kind != .admin) })
        }
        for c in v["summaries"]?.arrayValue ?? [] {
            let rows = (c[0]?.arrayValue ?? []).map { TileDeleteWords.OfferRow(key: s($0["key"]), kind: .init(rawValue: s($0["kind"]))!, checked: true) }
            let res = (c[1]?.arrayValue ?? []).map { TileDeleteWords.Result(key: s($0["key"]), ok: $0["ok"]?.boolValue == true) }
            #expect(TileDeleteWords.reapplySummary(rows, res) == s(c[2]), "\(c[2] ?? .null)")
        }
    }

    @Test func records() {
        // an admin (the console), and /xbin/deleted's person who is no admin (nx-fix-b B2)
        for (key, admin) in [("records", true), ("recordsPerson", false)] { for c in v[key]?.arrayValue ?? [] {
            let got = TileDeleteWords.record(c[0], now: now, tz: utc, admin: admin), w = c[1]
            let tag = "\(s(c[0]?["id"])) admin=\(admin)"
            #expect(got.state == s(w?["state"]) && got.word == s(w?["word"]) && got.tone == s(w?["tone"]), "\(tag) \(got)")
            #expect(got.detail == s(w?["detail"]) && got.wipeAt == s(w?["wipeAt"]) && got.working == w?["working"]?.boolValue, "\(tag) \(got.detail)")
            let a = w?["acts"]
            #expect(got.restore == a?["restore"]?.boolValue && got.archive == a?["archive"]?.boolValue && got.mine == a?["mine"]?.boolValue
                    && got.postpone == a?["postpone"]?.boolValue && got.wipe == a?["wipe"]?.boolValue, "\(tag) acts")
        } }
        #expect((v["recordsPerson"]?.arrayValue ?? []).count == 10)
    }
}
