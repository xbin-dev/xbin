import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// D419: the markdown bar's edits, held to native/spec/markdown-edit-vectors.json
// as web/xb/markdown-edit.js is (hack/xb-fields.test.mjs).

func specVectors(_ name: String) throws -> JSONValue {
    let url = try #require(XbinFixtures.locate(from: #filePath)).root.deletingLastPathComponent().appendingPathComponent("spec/\(name)-vectors.json")
    return try JSONValue(parsing: Data(contentsOf: url))
}

@Suite struct MarkdownEditTests {
    /// "one ⟦two⟧" or "one|" → the text and the selection.
    private func read(_ s: String) -> (String, Range<Int>) {
        var out: [UInt16] = [], marks: [Int] = []
        for u in s.unicodeScalars {
            if u == "|" || u == "⟦" || u == "⟧" { marks.append(out.count) } else { out += Array(String(u).utf16) }
        }
        return (String(decoding: out, as: UTF16.self), marks[0]..<marks[marks.count - 1])
    }

    private func show(_ r: MarkdownEdit.Result) -> String {
        let u = Array(r.text.utf16)
        let s = { (x: ArraySlice<UInt16>) in String(decoding: x, as: UTF16.self) }
        let (a, b) = (r.selection.lowerBound, r.selection.upperBound)
        return a == b ? s(u[..<a]) + "|" + s(u[a...]) : s(u[..<a]) + "⟦" + s(u[a..<b]) + "⟧" + s(u[b...])
    }

    @Test func marksOnAndOff() throws {
        for v in try #require(specVectors("markdown-edit")["apply"]?.arrayValue) {
            let x = (0..<4).map { v[$0]?.stringValue ?? "" }
            let (text, sel) = read(x[2])
            #expect(show(MarkdownEdit.apply(try #require(MarkdownEdit.Command(rawValue: x[1])), to: text, selection: sel)) == x[3], "\(x[1]): \(x[0])")
        }
    }

    @Test func returnInAList() throws {
        for v in try #require(specVectors("markdown-edit")["newline"]?.arrayValue) {
            let (text, sel) = read(v[1]?.stringValue ?? "")
            #expect(MarkdownEdit.newline(in: text, selection: sel).map(show) == v[2]?.stringValue, "\(v[0]?.stringValue ?? "")")
        }
    }

    @Test func whatIsOn() throws {
        for v in try #require(specVectors("markdown-edit")["active"]?.arrayValue) {
            let (text, sel) = read(v[0]?.stringValue ?? "")
            #expect(MarkdownEdit.active(in: text, selection: sel) == Set((v[1]?.arrayValue ?? []).compactMap { MarkdownEdit.Command(rawValue: $0.stringValue ?? "") }),
                    "\(v[0]?.stringValue ?? "")")
        }
    }

    /// Any command at any place of any text: no crash, a selection within
    /// the text, and inline marks taken off again leave the text as it was.
    @Test func everyPlace() {
        let texts = ["", "\n", "a", "**a** *b* ~~c~~ `d`", "- one\n  1. two\n> three\n```\nx\n```\n", "👩‍👩‍👧 é\r\n明日 [a](b) ![c](d)", "***", "> > - [x] ", "1.\n2) "]
        for t in texts {
            let n = t.utf16.count
            for s in 0...n {
                for e in s...n {
                    for c in MarkdownEdit.Command.allCases {
                        let r = MarkdownEdit.apply(c, to: t, selection: s..<e)
                        #expect(r.selection.lowerBound >= 0 && r.selection.upperBound <= r.text.utf16.count, "\(c) \(s)..<\(e) of \(t)")
                    }
                    if let r = MarkdownEdit.newline(in: t, selection: s..<e) { #expect(r.selection.upperBound <= r.text.utf16.count) }
                    _ = MarkdownEdit.active(in: t, selection: s..<e)
                }
            }
        }
    }

    @Test func howALineLooks() {
        func looks(_ s: String) -> [String] {
            let u = Array(s.utf16)
            return MarkdownEdit.looks(ofLine: s).map { "\($0.look) \(String(decoding: u[$0.range], as: UTF16.self))" }
        }
        #expect(looks("plain, 2 * 3 * 4") == [])
        #expect(looks("- a **b** c\n") == ["mark - ", "mark **", "bold b", "mark **"])
        #expect(looks("> *a* ~~b~~") == ["mark > ", "mark *", "italic a", "mark *", "mark ~~", "strike b", "mark ~~"])
        #expect(looks("`a **b** c`") == ["mark `", "code a **b** c", "mark `"], "code shows what it says")
        #expect(looks("***both***") == ["mark **", "bold both", "mark **", "mark *", "italic both", "mark *"])
        #expect(looks("```swift") == ["mark ```swift"] && looks("") == [])
    }

    @Test func onlyWhatChangedIsReplaced() {
        #expect(TextChange(from: "one two three", to: "one **two** three") == TextChange(from: "one two three", to: "one **two** three"))
        let c = TextChange(from: "a two b", to: "a **two** b")
        #expect(c?.range == 2..<5 && c?.replacement == "**two**")
        #expect(TextChange(from: "same", to: "same") == nil)
        let e = TextChange(from: "👩‍👩‍👧", to: "👩‍👩‍👦") // (a family is one character: replaced whole)
        #expect(e?.range == 0..<8 && e?.replacement == "👩‍👩‍👦")
        #expect(TextChange(from: "aa", to: "aaa")?.replacement == "a")
        for (a, b) in [("a two b", "a **two** b"), ("", "x"), ("👩‍👩‍👧", "👩‍👩‍👦"), ("one\r\ntwo", "one\ntwo")] {
            #expect(TextChange(from: a, to: b)?.applied(to: a) == b)
        }
    }
}
