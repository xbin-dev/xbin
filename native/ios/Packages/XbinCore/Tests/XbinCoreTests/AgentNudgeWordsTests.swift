import Foundation
import Testing
@testable import XbinCore

/// AgentNudgeWords is a port of D334's words on the web — the Preferences
/// switch (web/agent-prefs.js), a tile agent's failure lines and marks (the
/// template's ws/words.js) and the log's sentence for a preset
/// (web/agent-chrome-words.js): the vectors are those modules' own output
/// over a corpus (native/tools/nudge-words.mjs; `make js-test` fails while
/// they are stale), times in UTC — the port must say exactly the same.
@Suite struct AgentNudgeWordsTests {
    let v: JSONValue
    let utc = TimeZone(identifier: "UTC")!

    init() throws { v = try Resources.json("nudge-words.json") }

    private func agent(_ j: JSONValue?) -> PageAgent {
        PageAgent(session: "s", status: j?["status"]?.stringValue ?? "", id: j?["id"]?.intValue ?? 0,
                  failures: (j?["failures"]?.arrayValue ?? []).map(PageFailure.init(json:)))
    }

    private func mark(_ j: JSONValue?) -> AgentNudgeWords.Mark {
        AgentNudgeWords.Mark(resolved: j?["resolved"]?.boolValue == true, word: j?["word"]?.stringValue ?? "", tone: j?["tone"]?.stringValue ?? "",
                             at: j?["at"]?.stringValue ?? "", how: j?["how"]?.stringValue ?? "")
    }

    @Test func prefs() throws {
        let p = try #require(v["prefs"])
        #expect(AgentNudgeWords.title == p["title"]?.stringValue)
        #expect(AgentNudgeWords.label == p["label"]?.stringValue)
        #expect(AgentNudgeWords.line == p["line"]?.stringValue)
        for w in [AgentNudgeWords.title, AgentNudgeWords.label, AgentNudgeWords.line] { #expect(!w.contains("·")) }
        for c in try #require(p["on"]?.arrayValue) {
            #expect(AgentNudgeWords.on(c["prefs"]) == (c["on"]?.boolValue == true), "\(c["prefs"]?.jsonString ?? "")")
        }
        for c in try #require(p["patches"]?.arrayValue) {
            let want = c["patch"].flatMap { $0.isNull ? nil : $0 }
            #expect(AgentNudgeWords.patch(c["prefs"], on: c["on"]?.boolValue == true) == want, "\(c["prefs"]?.jsonString ?? "") → \(c["on"]?.jsonString ?? "")")
        }
    }

    @Test func resolvedWords() throws {
        let by = try #require(v["resolvedBy"]?.objectValue)
        #expect(by.count == AgentNudgeWords.resolvedBy.count)
        for (k, w) in by { #expect(AgentNudgeWords.resolvedBy[k] == w.stringValue, "\(k)") }
        #expect(AgentNudgeWords.recentMs == v["recentMs"]?.intValue)
        #expect(AgentNudgeWords.maxLines == Int(v["max"]?.intValue ?? 0))
    }

    /// Every card of the corpus: the lines it lists, each with its mark.
    @Test func cards() throws {
        let now = Date(timeIntervalSince1970: Double(try #require(v["now"]?.intValue)) / 1000)
        let cards = try #require(v["cards"]?.arrayValue)
        #expect(cards.count >= 8)
        for c in cards {
            let a = agent(c["agent"])
            let got = AgentNudgeWords.lines(a, now: now, zone: utc)
            let want = (c["lines"]?.arrayValue ?? []).map { l in
                AgentNudgeWords.Line(id: l["id"]?.intValue ?? 0, when: l["when"]?.stringValue ?? "", error: l["error"]?.stringValue ?? "", mark: mark(l["mark"]))
            }
            #expect(got == want, "agent \(a.id) (\(a.status)): \(got.map { "\($0.when) \($0.mark.word) \($0.mark.at) \($0.mark.how)" })")
        }
    }

    @Test func marks() throws {
        for c in try #require(v["marks"]?.arrayValue) {
            let f = PageFailure(json: try #require(c["failure"]))
            #expect(AgentNudgeWords.mark(f, zone: utc) == mark(c["mark"]), "failure \(f.id)")
        }
    }

    /// The updates that told of a failure: each one's marks, by the tile agent, and the folded line's one mark.
    @Test func updates() throws {
        let agents = (v["cards"]?.arrayValue ?? []).map { agent($0["agent"]) }.map { (id: $0.id, failures: $0.failures) }
        let got = AgentNudgeWords.updateMarks(agents, zone: utc)
        let want = try #require(v["updates"]?.arrayValue)
        #expect(got.count == want.count)
        for u in want {
            let id = try #require(u["msgId"]?.intValue)
            let marks = try #require(got[id], "update \(id)")
            let wantMarks = (u["marks"]?.arrayValue ?? []).map { (agent: $0["agent"]?.intValue ?? 0, mark: mark($0["mark"])) }
            #expect(marks.map(\.agent) == wantMarks.map(\.agent), "update \(id): agents")
            #expect(marks.map(\.mark) == wantMarks.map(\.mark), "update \(id): marks")
            #expect(AgentNudgeWords.updateMark(marks) == mark(u["mark"]), "update \(id): its line's mark")
        }
    }

    /// The person's log: a preset's row as a sentence; refused and dry runs as any other.
    @Test func did() throws {
        for c in try #require(v["did"]?.arrayValue) {
            let d = DelegationWords.did(AuditRow(json: try #require(c["row"]))), w = c["did"]
            #expect(d.text == w?["text"]?.stringValue, "\(c["row"]?.jsonString ?? "")")
            #expect(d.strong == w?["strong"]?.stringValue)
            #expect(d.detail == (w?["detail"]?.arrayValue ?? []).compactMap(\.stringValue))
            #expect(d.icon == w?["icon"]?.stringValue)
            #expect(d.group == w?["group"]?.stringValue)
        }
        #expect(AgentNudgeWords.isNudge("/api/xbin/delegate/term-sessions/abc/nudge"))
        #expect(!AgentNudgeWords.isNudge("/api/xbin/delegate/term-sessions/a/b/nudge"))
        #expect(!AgentNudgeWords.isNudge("/api/xbin/delegate/term-sessions//nudge"))
        #expect(!AgentNudgeWords.isNudge("/api/xbin/delegate/term-sessions/end"))
    }
}
