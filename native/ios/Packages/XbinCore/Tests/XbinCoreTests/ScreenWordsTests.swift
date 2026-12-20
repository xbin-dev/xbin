import Foundation
import Testing
@testable import XbinCore

/// The workspace agent's screen lines in the app (D362) say what the web
/// says: the vectors are the web's own output over plans of `screen.new`,
/// `screen.layout` and `screen.set` lines as xbind answers them
/// (native/tools/screen-words.mjs; `make js-test` fails while they are
/// stale) — the kinds and their tags, the ticks, each line's state, its
/// before and after with the outline's lines, its warnings and notes (a
/// note with no caps tag of its own is a NOTE), the log's row, and the
/// decided plan's rows on the agent's page.
@Suite struct ScreenWordsTests {
    let v: JSONValue

    init() throws { v = try Resources.json("screen-words.json") }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func ints(_ j: JSONValue?) -> [Int] { (j?.arrayValue ?? []).compactMap { $0.intValue.map { Int($0) } } }
    private func tagged(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).map { "\(s($0, "tag"))|\(s($0, "icon"))|\(s($0, "text"))" } }
    private func lines(_ j: JSONValue?) -> [DelegationWords.OutlineLine]? {
        guard let a = j?.arrayValue else { return nil }
        return a.map { DelegationWords.OutlineLine(indent: Int($0["indent"]?.intValue ?? -1), text: s($0, "text")) }
    }

    @Test func kinds() throws {
        let kinds = try #require(v["kinds"]?.arrayValue)
        #expect(kinds.count == 3)
        for k in kinds {
            let kind = s(k, "kind")
            #expect(DelegationWords.kindTag(kind) == s(k, "tag"), "\(kind)")
            #expect(PlanWords.knownKind(kind) == k["known"]?.boolValue && PlanWords.newerKinds.contains(kind) == k["newer"]?.boolValue, "\(kind)")
        }
        // the app names in an Apply's knows every kind the web names
        #expect(PlanWords.newerKinds == (v["newerKinds"]?.arrayValue ?? []).compactMap(\.stringValue))
        let knows = (body(DelegateRoute.apply("cs1", items: [1]))["knows"]?.arrayValue ?? []).compactMap(\.stringValue)
        for k in ["screen.new", "screen.layout", "screen.set"] { #expect(knows.contains(k), "\(k) in knows") }
    }

    @Test func sets() throws {
        let sets = try #require(v["sets"]?.arrayValue)
        #expect(sets.count >= 4)
        for c in sets {
            let cs = try #require(AdminChangeSet(json: c["json"]))
            #expect(PlanWords.planTicks(cs) == ints(c["ticks"]), "\(cs.id): ticks")
            let items = c["items"]?.arrayValue ?? []
            #expect(items.count == cs.items.count, "\(cs.id)")
            for (it, w) in zip(cs.items, items) {
                let at = "\(cs.id) \(it.n)"
                #expect(DelegationWords.kindTag(it.kind) == s(w, "tag"), "\(at): tag")
                #expect(PlanWords.lineState(it).rawValue == s(w, "state"), "\(at): state")
                let r = DelegationWords.resultOf(it)
                #expect(r.word == s(w["result"], "word") && r.text == s(w["result"], "text"), "\(at): result")
                #expect(it.before == w["before"]?.stringValue && it.after == w["after"]?.stringValue, "\(at): before \(it.before ?? "nil") after \(it.after ?? "nil")")
                #expect(DelegationWords.outline(it.before) == lines(w["beforeLines"]), "\(at): before's lines")
                #expect(DelegationWords.outline(it.after) == lines(w["afterLines"]), "\(at): after's lines")
                #expect(it.warnings.map { let x = DelegationWords.warning($0); return "\(x.tag)|\(x.icon)|\(x.text)" } == tagged(w["warnings"]), "\(at): warnings")
                #expect(it.notes.map { let x = DelegationWords.note($0); return "\(x.tag)|\(x.icon)|\(x.text)" } == tagged(w["notes"]), "\(at): notes")
            }
        }
    }

    @Test func notes() throws {
        let notes = try #require(v["notes"]?.arrayValue)
        #expect(notes.count >= 10)
        for n in notes {
            let x = DelegationWords.note(s(n, "w"))
            #expect("\(x.tag)|\(x.icon)|\(x.text)" == tagged(.array([n["note"] ?? .null])).first, "\(s(n, "w"))")
        }
    }

    @Test func log() throws {
        for c in try #require(v["audit"]?.arrayValue) {
            let d = DelegationWords.did(AuditRow(json: c["json"] ?? .null))
            #expect(d.text == s(c, "text") && d.strong == s(c, "strong") && d.detail == (c["detail"]?.arrayValue ?? []).compactMap(\.stringValue), "\(s(c["json"], "class"))")
            #expect(d.icon == s(c, "icon") && d.group == s(c, "group"), "\(s(c["json"], "class"))")
        }
    }

    @Test func prefs() throws {
        let p = try #require(v["prefs"])
        #expect(AgentScreensWords.title == s(p, "title") && AgentScreensWords.label == s(p, "label") && AgentScreensWords.line == s(p, "line"))
        for w in [AgentScreensWords.title, AgentScreensWords.label, AgentScreensWords.line] { #expect(!w.contains("·")) }
        for c in try #require(p["on"]?.arrayValue) {
            #expect(AgentScreensWords.on(c["prefs"]) == (c["on"]?.boolValue == true), "\(c["prefs"]?.jsonString ?? "")")
        }
        for c in try #require(p["patches"]?.arrayValue) {
            let want = c["patch"].flatMap { $0.isNull ? nil : $0 }
            #expect(AgentScreensWords.patch(c["prefs"], on: c["on"]?.boolValue == true) == want, "\(c["prefs"]?.jsonString ?? "") → \(c["on"]?.jsonString ?? "")")
        }
    }

    @Test func cardRows() throws {
        let got = PageWords.rows(v["card"]?["json"]?["lines"]?.arrayValue ?? [])
        let want = v["card"]?["rows"]?.arrayValue ?? []
        #expect(got.count == want.count && want.count >= 6)
        for (a, b) in zip(got, want) {
            #expect(Int64(a.n) == b["n"]?.intValue && a.kind == s(b, "kind") && a.result == s(b, "result") && a.shape == s(b, "shape"), "\(a)")
            #expect(a.actGlyph == s(b["act"], "glyph") && a.actLabel == s(b["act"], "label") && a.tile == s(b, "tile") && a.text == s(b, "text"), "\(a)")
            #expect(a.statusGlyph == s(b["status"], "glyph") && a.statusTone == s(b["status"], "tone") && a.statusWord == s(b["status"], "word"), "\(a)")
            let els = (b["els"]?.arrayValue ?? []).map { PageWords.RowElement(t: s($0, "t"), text: s($0, "text"), part: s($0, "part"), of: s($0, "of")) }
            #expect(a.els == els, "\(a.n): \(a.els) vs \(els)")
        }
    }
}
