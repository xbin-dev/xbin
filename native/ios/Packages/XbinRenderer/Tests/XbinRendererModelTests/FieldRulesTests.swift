import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// D419: the rules of `field` rev 3 and `tokenfield`, held to
// native/spec/field-vectors.json as web/xb/field-rules.js is.
@Suite struct FieldRulesTests {
    private func strings(_ v: JSONValue, _ n: Int) -> [String] { (0..<n).map { v[$0]?.stringValue ?? "" } }
    private func entries(_ v: JSONValue?) -> [TokenText.Entry]? {
        v?.arrayValue?.map { TokenText.Entry($0[0]?.stringValue ?? "", name: $0[1]?.stringValue) }
    }

    @Test func tokensInAText() throws {
        let v = try specVectors("field")
        for x in try #require(v["pasted"]?.arrayValue) {
            let got = TokenText.pasted(x[1]?.stringValue ?? "", .init(x[0]?.stringValue))
            #expect(got?.add == entries(x[2]) && (got?.rest ?? "") == x[3]?.stringValue, "\(x.jsonString) gave \(String(describing: got))")
        }
        for x in try #require(v["typed"]?.arrayValue) {
            let text = x[1]?.stringValue ?? ""
            let got = TokenText.typed(text, .init(x[0]?.stringValue)) ?? .init(add: [], rest: text)
            #expect(got.add == entries(x[2]) && got.rest == x[3]?.stringValue, "\(x.jsonString) gave \(got)")
        }
        for x in try #require(v["whole"]?.arrayValue) {
            #expect(TokenText.looksWhole(x[1]?.stringValue ?? "", .init(x[0]?.stringValue)) == x[2]?.boolValue, "\(x.jsonString)")
        }
        #expect(TokenText.ended(" Ada <ada@x.org> ", .email) == .init("ada@x.org", name: "Ada") && TokenText.ended("  ", .email) == nil)
        #expect(TokenText.Entry("a@x.org", name: "A").payload == ["text": "a@x.org", "name": "A"])
    }

    @Test func theLimit() throws {
        let v = try specVectors("field")
        for x in try #require(v["limit"]?.arrayValue) {
            let after = x[1]?.stringValue ?? ""
            let got = TextLimit.cut(before: x[0]?.stringValue ?? "", after: after, max: x[2]?.intValue.map(Int.init))
            #expect((got?.text ?? after) == x[3]?.stringValue && (got != nil) == x[4]?.boolValue, "\(x.jsonString)")
        }
        #expect(TextLimit.cut(before: "abYZ", after: "ab123456YZ", max: 6)?.caret == 4)
        for x in try #require(v["counter"]?.arrayValue) {
            let got = TextLimit.counter(x[0]?.stringValue ?? "", max: x[1]?.intValue.map(Int.init))
            #expect(got?.count == x[2]?[0]?.intValue.map(Int.init) && got?.full == x[2]?[2]?.boolValue, "\(x.jsonString)")
        }
        #expect(TextLimit.counter("abcde", max: 5)?.spoken == "5 of 5 characters, the limit")
        #expect(TextLimit.max(Props(["max": .int(200)])) == 200 && TextLimit.max(Props(["max": .int(0)])) == nil && TextLimit.max(Props([:])) == nil)
    }

    @Test func datesAndColours() throws {
        let v = try specVectors("field")
        for x in try #require(v["moment"]?.arrayValue) {
            let kind = x[1]?.stringValue ?? ""
            let got = FieldValue.moment(x[0]?.stringValue ?? "", kind: kind).map { FieldValue.string($0, kind: kind) } ?? ""
            #expect(got == x[2]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["within"]?.arrayValue) {
            let s = strings(x, 5)
            let d = try #require(FieldValue.moment(s[0], kind: s[3]))
            #expect(FieldValue.string(FieldValue.within(d, FieldValue.bounds(from: s[1], to: s[2], kind: s[3])), kind: s[3]) == s[4], "\(x.jsonString)")
        }
        for x in try #require(v["colour"]?.arrayValue) {
            #expect((FieldColor(x[0]?.stringValue ?? "")?.hex ?? "") == x[1]?.stringValue, "\(x.jsonString)")
        }
        #expect(FieldColor(red: 1.2, green: -0.1, blue: .nan).hex == "#ff0000")
    }

    @Test func anEmptyDateStartsFromNow() throws {
        let now = Date(timeIntervalSince1970: 1_766_672_520) // 2025-12-25 14:22 UTC
        let tokyo = try #require(TimeZone(identifier: "Asia/Tokyo")), utc = try #require(TimeZone(identifier: "UTC"))
        #expect(FieldValue.string(FieldValue.start(now, kind: "datetime", zone: utc), kind: "datetime") == "2025-12-25T14:25")
        #expect(FieldValue.string(FieldValue.start(now, kind: "datetime", zone: tokyo), kind: "datetime") == "2025-12-25T23:25")
        #expect(FieldValue.string(FieldValue.start(now.addingTimeInterval(3600), kind: "date", zone: tokyo), kind: "date") == "2025-12-26")
        #expect(FieldValue.string(FieldValue.start(now, kind: "time", zone: utc), kind: "time") == "14:25")
    }

    @Test func focusAsksOncePerValue() throws {
        for x in try #require(specVectors("field")["asks"]?.arrayValue) {
            var t = FocusToken()
            var got: [Bool] = []
            for v in x[0]?.arrayValue ?? [] { got.append(t.take(v.stringValue)) }
            #expect(got == (x[1]?.arrayValue ?? []).map { $0.boolValue ?? false }, "\(x.jsonString)")
        }
        // (a view that can't have the caret yet asks until it came: the one made in its place asks too, and none after)
        var t = FocusToken()
        #expect([t.asks("a"), t.asks("a")] == [true, true])
        t.had()
        #expect([t.asks("a"), t.asks("b"), t.asks("b"), t.asks(nil), t.asks("")] == [false, true, true, false, false])
        #expect(t.asks("b") == true, "asked anew")
        #expect(TextCaret(nil) == .end && TextCaret("start").range(in: 9) == 0..<0 && TextCaret("all").range(in: 9) == 0..<9 && TextCaret("end").range(in: 9) == 9..<9)
    }

    @Test func aSnippetGoesInOnce() {
        func run(_ asks: [JSONValue?]) -> [String?] {
            var m = NodeMemory()
            var out: [String?] = []
            for a in asks { out.append(m.insert(a)?.text) }
            return out
        }
        // (there when the field appears: done already; the id says when, not the text)
        #expect(run([["id": "1", "text": "Hi"], ["id": "1", "text": "Hi"], ["id": "2", "text": "Hi"], ["id": "2", "text": "Other"], nil, ["id": "2", "text": "Hi"]])
                == [nil, nil, "Hi", nil, nil, "Hi"])
        #expect(run([nil, ["id": "a", "text": "Hi"]]) == [nil, "Hi"])
        var m = NodeMemory()
        _ = m.insert(nil)
        #expect(m.insert(["id": "1", "text": "(", "after": ")"]) == TextSnippet("(", after: ")"))
    }

    @MainActor @Test func theMemoryIsTheNodes() {
        let n = XbinNode(key: "a", type: "field", props: ["focus": "1"])
        let first = n.memory.focus.take(n.props.string("focus")), again = n.memory.focus.take(n.props.string("focus"))
        #expect(first && !again, "a new view of the same field doesn't take the caret again")
    }

    @Test func linesOfAMultiline() {
        func lines(_ p: [String: JSONValue]) -> FieldLines { FieldLines(Props(p)) }
        #expect(lines([:]) == FieldLines(low: 3, high: 8))
        #expect(lines(["maxLines": .int(0)]) == FieldLines(low: 3, high: nil))
        #expect(lines(["minLines": .int(12)]) == FieldLines(low: 12, high: 12), "a taller least lifts the most that nobody set")
        #expect(lines(["minLines": .int(1), "maxLines": .int(4)]) == FieldLines(low: 1, high: 4))
        #expect(lines(["maxLines": .int(2)]) == FieldLines(low: 2, high: 2))
        #expect(lines(["minLines": .int(6), "maxLines": .int(2)]) == FieldLines(low: 2, high: 2))
    }

    @Test func theCaretComesIntoSight() {
        // seen: 100…500 at offset 100; the caret's line 20 high, a margin of 12
        #expect(CaretScroll.offset(caret: 300...320, top: 100, bottom: 500, now: 100, margin: 12) == nil)
        #expect(CaretScroll.offset(caret: 490...510, top: 100, bottom: 500, now: 100, margin: 12) == 122)
        #expect(CaretScroll.offset(caret: 90...110, top: 100, bottom: 500, now: 100, margin: 12) == 78)
        #expect(CaretScroll.offset(caret: 90...110, top: 100, bottom: 100, now: 0, margin: 12) == nil)
    }

    @Test func backspaceAndTokens() {
        var s = TokenSelection()
        let t = ["a", "b"]
        let typing = s.backspace(atStart: false, tokens: t)
        #expect(typing == .typing)
        let first = s.backspace(atStart: true, tokens: t)
        #expect(first == .select("b") && s.selected == "b")
        let second = s.backspace(atStart: true, tokens: t)
        #expect(second == .remove("b") && s.selected == nil)
        s.tap("a")
        let tapped = s.backspace(atStart: false, tokens: t)
        #expect(tapped == .remove("a"), "the selected one goes, wherever the caret is")
        s.tap("a"); s.tap("a")
        #expect(s.selected == nil)
        s.tap("b"); s.tokens(["a"])
        let none = s.backspace(atStart: true, tokens: [])
        #expect(s.selected == nil && none == .none)
    }

    @Test func tokensOfTheTile() {
        let t = TokenItem.list([["id": "1", "text": "Ada", "detail": "ada@x.org"], ["id": "1", "text": "again"], ["text": "bob"], ["id": "3", "text": "zed", "tone": "danger"], "x"])
        #expect(t.map(\.id) == ["1", "bob", "3"])
        #expect(t.map(\.spoken) == ["Ada, ada@x.org", "bob", "zed, not valid"])
    }

    @Test func tokensOnLines() {
        // the label 20, tokens 100 and 120 wide, 26 high; the field needs 80
        let p = TokenFlow.place([(20, 22), (100, 26), (120, 26)], field: 80, fieldHeight: 22, width: 300, gap: 6, lineGap: 4)
        #expect(p.boxes == [.init(x: 0, y: 2, width: 20, height: 22), .init(x: 26, y: 0, width: 100, height: 26), .init(x: 132, y: 0, width: 120, height: 26),
                            .init(x: 0, y: 30, width: 300, height: 22)], "what is left of the line is too short to type on")
        #expect(p.height == 52)
        let wide = TokenFlow.place([(500, 26)], field: 80, fieldHeight: 22, width: 300, gap: 6, lineGap: 4)
        #expect(wide.boxes[0].width == 300 && wide.boxes[1] == .init(x: 0, y: 30, width: 300, height: 22))
        let idle = TokenFlow.place([(500, 26)], field: 0, fieldHeight: 22, width: 300, gap: 6, lineGap: 4)
        #expect(idle.height == 26 && idle.boxes[1].width == 0, "nothing typed: no line of its own")
        let empty = TokenFlow.place([(20, 22)], field: 80, fieldHeight: 22, width: 300, gap: 6, lineGap: 4)
        #expect(empty.boxes[1] == .init(x: 26, y: 0, width: 274, height: 22) && empty.height == 22)
    }

    @Test func suggestions() {
        let s = FieldSuggestion.list(Props(["suggestions": [["value": "a@x.org", "label": "Ada", "detail": "a@x.org", "avatar": ["name": "Ada", "tone": "ok"]], ["label": "Only words"], [:]]]))
        #expect(s.map(\.value) == ["a@x.org", "Only words"] && s[0].person?.tone == .ok && s[1].person == nil)
    }
}
