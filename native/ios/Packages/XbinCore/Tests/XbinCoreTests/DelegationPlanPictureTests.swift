import Foundation
import Testing
@testable import XbinCore

/// PlanPicture is a port of the web chrome's web/agent-plan-picture.js
/// (D471): the vectors are that module's own output
/// (native/tools/delegation-words.mjs --plan-pictures, its plans in
/// native/tools/plan-pictures.mjs and the other words' own), and the port
/// must draw each line, say each warning and list each plan's contents
/// exactly the same.
@Suite struct DelegationPlanPictureTests {
    let v: JSONValue
    /// Each plan of the vectors with what the web makes of it.
    let cases: [(set: AdminChangeSet, want: JSONValue)]

    init() throws {
        v = try Resources.json("plan-pictures.json")
        let words = try Resources.json("delegation-words.json")
        // (the other words' plans and batches are held in their own file, by id)
        var held: [String: JSONValue] = [:]
        for c in (words["plans"]?.arrayValue ?? []) + (words["changesets"]?.arrayValue ?? []) { held[c["json"]?["id"]?.stringValue ?? ""] = c["json"] }
        cases = try ((v["own"]?.arrayValue ?? []) + (v["others"]?.arrayValue ?? [])).map { w in
            (try #require(AdminChangeSet(json: w["json"] ?? held[w["id"]?.stringValue ?? ""])), w)
        }
    }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func strings(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).compactMap(\.stringValue) }
    private func element(_ j: JSONValue?) -> PlanPicture.Element? {
        guard let j, j.objectValue != nil else { return nil }
        return .init(t: s(j, "t"), icon: s(j, "icon"), name: s(j, "name"), dir: s(j, "dir"), sub: s(j, "sub"), tile: s(j, "tile"), title: s(j["tip"], "title"), text: s(j["tip"], "text"))
    }
    private func elements(_ j: JSONValue?) -> [PlanPicture.Element] { (j?.arrayValue ?? []).compactMap(element) }
    private func risk(_ j: JSONValue) -> PlanPicture.Risk { .init(tag: s(j, "tag"), icon: s(j, "icon"), text: s(j, "text"), full: s(j, "full"), whole: j["whole"]?.boolValue == true) }

    @Test func pictures() throws {
        var kinds = Set<String>()
        for (cs, want) in cases {
            let lines = want["lines"]?.arrayValue ?? []
            #expect(lines.count == cs.items.count, "\(cs.id)")
            for (it, l) in zip(cs.items, lines) {
                let p = PlanPicture(it, in: cs), w = l["picture"], at = "\(cs.id) \(it.n) \(it.kind)"
                var e = PlanPicture()
                e.verb = s(w, "verb")
                e.icon = s(w, "icon")
                e.tile = s(w, "tile")
                e.from = element(w?["from"])
                e.slot = s(w, "slot")
                e.source = element(w?["source"])
                e.was = elements(w?["was"])
                e.to = elements(w?["to"])
                e.through = elements(w?["through"])
                e.role = element(w?["role"])
                e.roleWas = s(w, "roleWas")
                e.ratio = w?["ratio"]?.doubleValue ?? 0
                e.plain = s(w, "plain")
                e.label = s(w, "label")
                e.facts = strings(w?["facts"])
                e.marks = (w?["marks"]?.arrayValue ?? []).map { .init(id: s($0, "id"), icon: s($0, "icon"), text: s($0, "text"), full: s($0, "full")) }
                e.more = strings(w?["more"])
                e.states = w?["states"]?.boolValue == true
                e.said = s(w, "said")
                e.risks = (w?["risks"]?.arrayValue ?? []).map(risk)
                #expect(p == e, "\(at)\n got \(p)\nwant \(e)")
                #expect(it.warnings.map(PlanPicture.risk) == (l["risks"]?.arrayValue ?? []).map(risk), "\(at): each warning alone")
                if p.plain.isEmpty, !it.kind.isEmpty { kinds.insert(it.kind) }
            }
        }
        #expect(kinds == Set(PlanWords.kinds), "every kind is drawn somewhere: \(Set(PlanWords.kinds).symmetricDifference(kinds))")
    }

    @Test func contents() throws {
        #expect(v["from"]?.intValue == Int64(PlanPicture.contentsFrom))
        for (cs, want) in cases {
            for c in want["contents"]?.arrayValue ?? [] {
                let ticks = (c["ticks"]?.arrayValue ?? []).compactMap { $0.intValue.map { Int($0) } }
                let rows = (c["rows"]?.arrayValue ?? []).map { r in
                    PlanPicture.Contents(tile: s(r, "tile"), name: s(r, "name"), dir: s(r, "dir"), steps: (r["steps"]?.arrayValue ?? []).map { st in
                        .init(n: Int(st["n"]?.intValue ?? 0), icon: s(st, "icon"), label: s(st, "label"), verb: s(st, "verb"), said: s(st, "said"), state: s(st, "state"), risks: strings(st["risks"]), admin: st["admin"]?.boolValue == true)
                    })
                }
                #expect(PlanPicture.contents(cs, ticks: ticks) == rows, "\(cs.id) \(ticks)")
            }
        }
    }

    /// Nothing xbind says of a line is lost for want of a shorter form: each
    /// effect is a mark, a fact or behind the picture, each warning is there,
    /// and one this app doesn't know is shown as xbind wrote it.
    @Test func nothingIsDropped() throws {
        for (cs, _) in cases {
            for it in cs.items {
                let p = PlanPicture(it, in: cs)
                let held = p.marks.map(\.full) + p.facts + p.more
                for e in it.effects { #expect(held.contains { $0 == e || $0.contains(e.dropFirst()) }, "\(cs.id) \(it.n): \(e)") }
                #expect(p.risks.map(\.full) == it.warnings.map { DelegationWords.warning($0).text }, "\(cs.id) \(it.n)")
                #expect(p.said == it.line || it.line.isEmpty, "\(cs.id) \(it.n)")
            }
        }
        let new = PlanPicture.risk("NEWER: a warning this page has no short words for stays as xbind wrote it.")
        #expect(new.whole && new.tag == "NEWER" && new.text == "a warning this page has no short words for stays as xbind wrote it.")
    }
}
