import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// D425: the work behind an answer — the rules shared with xb/steps-rules.js
// (native/spec/steps-vectors.json), and how what is open lies in a
// transcript's lazy column.
@MainActor @Suite struct StepsTests {
    private func vectors() throws -> JSONValue {
        let url = try #require(XbinFixtures.locate(from: #filePath)).root.deletingLastPathComponent()
            .appendingPathComponent("spec/steps-vectors.json")
        return try JSONValue(parsing: Data(contentsOf: url))
    }

    private func node(_ k: String, _ t: String, _ p: [String: JSONValue] = [:], _ c: [XbinNode] = []) -> XbinNode {
        XbinNode(key: k, type: t, props: p, children: c)
    }

    @Test func titlesAreCutAlike() throws {
        for x in try #require(vectors()["cut"]?.arrayValue) {
            let title = x[0]?.stringValue ?? ""
            #expect(StepsRules.cut(title).rawValue == x[1]?.stringValue, "\(title)")
        }
    }

    @Test func aChildsLine() throws {
        for x in try #require(vectors()["line"]?.arrayValue) {
            let n = x["node"], want = x["is"]
            let line = XbinStepLine(type: n?["t"]?.stringValue ?? "", props: Props(n?["p"]?.objectValue ?? [:]))
            #expect(line.icon == want?["icon"]?.stringValue, "\(x.jsonString)")
            #expect(line.glyph == want?["glyph"]?.stringValue, "\(x.jsonString)")
            #expect(line.title == want?["title"]?.stringValue, "\(x.jsonString)")
            #expect(line.detail == want?["detail"]?.stringValue, "\(x.jsonString)")
            #expect((line.state?.rawValue ?? "") == want?["state"]?.stringValue, "\(x.jsonString)")
            #expect((line.live ?? "") == want?["live"]?.stringValue, "\(x.jsonString)")
        }
    }

    @Test func whatShowsUnderALiveLine() throws {
        for x in try #require(vectors()["peek"]?.arrayValue) {
            let kids = (x["titles"]?.arrayValue ?? []).enumerated().map { node("\($0.offset)", "toolcard", ["title": $0.element]) }
            let steps = node("s", "steps", x["p"]?.objectValue ?? [:], kids)
            let shown = StepsRules.peeked(steps)
            #expect(shown.map { .string($0.props.string("title") ?? "") } == x["shown"]?.arrayValue, "\(x.jsonString)")
            #expect(StepsRules.room(peek: StepsRules.peek(steps.props), shown: shown.count) == x["room"]?.intValue.map(Int.init), "\(x.jsonString)")
        }
    }

    @Test func whatStandsUnderAnAnswer() throws {
        for x in try #require(vectors()["foot"]?.arrayValue) {
            let buttons = (x["buttons"]?.arrayValue ?? []).enumerated().map { node("b\($0.offset)", "button", $0.element.objectValue ?? [:]) }
            let menu = node("a", "actions", ["menu": x["menu"] ?? .null], [node("d", "divider")] + buttons)
            #expect(StepsRules.footed(menu).map { .string($0.props.string("label") ?? "") } == x["is"]?.arrayValue, "\(x.jsonString)")
        }
        #expect(StepsRules.footed(nil).isEmpty)
        // …and then nothing stands beside the message, and a press opens them all
        let rules = ChatPressRules(items: 3, menu: "foot", emojis: [], reacts: false, replies: false)
        #expect(rules.press && !rules.button)
    }

    /// The transcript's rows: `key@depth` and the room above each.
    private func rows(_ kids: [XbinNode]) -> [String] {
        TranscriptRows.rows(kids).map { "\($0.node.key)@\($0.depth) \($0.form) \(Int($0.gap))" }
    }

    @Test func aFoldedTurnIsOneRow() {
        let steps = node("w", "steps", ["title": "Worked"], [node("a", "toolcard", ["style": "line"]), node("b", "toolcard", ["style": "line"])])
        let turn = [node("q", "message"), steps, node("m", "message")]
        #expect(rows(turn) == ["q@0 plain 0", "w@0 steps 14", "m@0 plain 14"])
        #expect(!TranscriptRows.isOpen(node("x", "steps", ["open": true])), "nothing in it: nothing to open")
    }

    /// Sixty steps are sixty rows of the column (it is lazy), at every depth.
    @Test func whatIsOpenLiesInTheColumn() {
        let inner = node("w2", "steps", ["open": true], [node("i1", "toolcard", ["style": "line"]), node("i2", "toolcard", ["style": "line"])])
        let agent = node("s2", "toolcard", ["style": "line", "open": true], [node("last", "markdown"), inner])
        let steps = node("w", "steps", ["open": true], [
            node("t", "thinking"), node("s1", "toolcard", ["style": "line"], [node("out", "code")]), agent,
            node("said", "message"), node("s3", "toolcard", ["style": "line"]), node("card", "toolcard", [:], [node("c", "code")]),
        ])
        #expect(rows([node("q", "message"), steps, node("m", "message")]) == [
            "q@0 plain 0", "w@0 steps 14", "t@1 step 0", "s1@1 line 0", "s2@1 line 0", "last@2 step 6", "w2@2 steps 6", "i1@3 line 0", "i2@3 line 0",
            "said@1 step 6", "s3@1 line 6", "card@1 step 6", "m@0 plain 14",
        ])
        let many = node("w", "steps", ["open": true], (0..<60).map { node("s\($0)", "toolcard", ["style": "line"]) })
        #expect(rows([many]).count == 61)
    }

    @Test func aFoldTheRendererHolds() {
        let n = node("w", "steps", [:], [node("a", "toolcard", ["style": "line"])])
        #expect(rows([n]).count == 1)
    }

    @Test func aLiveMarkIsSaid() {
        #expect(StepsRules.spoken(live: "work") == "working" && StepsRules.spoken(live: "agent") == "working")
        #expect(StepsRules.spoken(live: "needs") == "needs you" && StepsRules.spoken(live: "odd") == nil)
        #expect(XbinRowParts(Props(["title": "a", "live": "work"]))?.live == "work")
        #expect(XbinRowParts(Props(["title": "a", "live": "odd"])) == nil)
    }

    @Test func howManyCameSince() {
        let a = node("a", "message", ["role": "user"]), b = node("b", "message", ["role": "assistant"]), s = node("s", "message", ["role": "system"])
        let kids = [a, node("w", "steps"), b, s]
        #expect(StepsRules.came(after: a.id, in: kids) == 1)
        #expect(StepsRules.came(after: s.id, in: kids) == 0 && StepsRules.came(after: nil, in: kids) == 0)
    }
}
