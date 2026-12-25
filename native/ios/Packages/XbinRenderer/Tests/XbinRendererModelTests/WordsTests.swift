import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// Words a person selects, taps and decides on (D419): a suggested rewrite's
// state, held to native/spec/edits-vectors.json as web/xb/rt-edits.js is;
// links in plain text (text-link-vectors.json); a document flattened into
// lines one text view holds; the tile's own items over a selection.

private func spec(_ file: String) throws -> JSONValue {
    try JSONValue(parsing: Data(contentsOf: fixtureSet().root.deletingLastPathComponent().appendingPathComponent("spec/\(file)")))
}

@Suite struct EditsModelTests {
    @Test func theSharedVectors() throws {
        let v = try spec("edits-vectors.json")
        for c in v["diff"]?.arrayValue ?? [] {
            let m = EditsModel(parts: c["parts"], decisions: nil)
            let lf = { (s: JSONValue?) in (s?.stringValue ?? "").replacingOccurrences(of: "\r\n", with: "\n") }
            #expect(m.text == lf(c["before"]), "\(c["about"] ?? .null)")
            let all = EditsModel(parts: m.parts, decisions: m.changes.map { _ in .accept })
            #expect(all.text == lf(c["after"]) && all.open == 0)
        }
        let cases = try #require(v["decide"]?["cases"]?.arrayValue)
        #expect(cases.count >= 6)
        for c in cases {
            #expect(EditsModel(parts: v["decide"]?["parts"], decisions: c["decisions"]).payload == c["out"])
        }
        for c in v["words"]?.arrayValue ?? [] {
            let part = try #require(EditsModel.parts(.array([c["part"] ?? .null])).first)
            guard case .change(let change) = part else { Issue.record("a change"); continue }
            #expect(change.words(EditDecision(rawValue: c["decision"]?.stringValue ?? "") ?? .open) == c["words"]?.stringValue)
        }
        for c in v["next"]?.arrayValue ?? [] {
            let d = (c["decisions"]?.arrayValue ?? []).compactMap { EditDecision(rawValue: $0.stringValue ?? "") }
            #expect(EditsModel.next(after: Int(c["from"]?.intValue ?? -1), in: d) == Int(c["to"]?.intValue ?? -1))
        }
    }

    static let parts: [EditPart] = [.same("the "), .change(EditChange(old: "quick", new: "slow")), .same(" "),
                                    .change(EditChange(old: "brown ", new: "")), .same("fox"), .change(EditChange(old: " ", new: "\n")), .same("ran")]

    @Test func theFocusGoesOnToWhatIsOpen() {
        var m = EditsModel(parts: Self.parts)
        #expect(m.focus == 0 && m.place == "1 of 3" && !m.hasPrevious && m.hasNext)
        m.decide(.accept, at: 0)
        #expect(m.decisions == [.accept, .open, .open] && m.focus == 1 && m.open == 2)
        m.go(to: 2)
        #expect(m.place == "3 of 3" && !m.hasNext)
        m.decide(.reject, at: 2)
        #expect(m.focus == 1, "round to the first that is open")
        m.decide(.accept, at: 1)
        #expect(m.open == 0 && m.focus == 1 && m.text == "the slow fox ran")
        m.decide(.accept, at: 1)
        #expect(m.decisions[1] == .open && m.focus == 1 && m.text == "the slow brown fox ran", "the same again opens it")
        m.go(to: 9)
        #expect(m.focus == 1)
    }

    @Test func whatIsDrawn() {
        #expect(EditsModel(parts: Self.parts).spans == [
            EditSpan("the "), EditSpan("quick", .old, change: 0), EditSpan("slow", .new, change: 0), EditSpan(" "),
            EditSpan("brown ", .old, change: 1), EditSpan("fox"), EditSpan("\u{2423}", .old, change: 2), EditSpan("\u{23CE}\n", .new, change: 2), EditSpan("ran"),
        ])
        // decided: what stands, plain; a change that left nothing shows only while it is in focus
        #expect(EditsModel(parts: Self.parts, decisions: [.accept, .accept, .reject], focus: 0).spans == [
            EditSpan("the "), EditSpan("slow", change: 0), EditSpan(" "), EditSpan("fox"), EditSpan(" ", change: 2), EditSpan("ran"),
        ])
        #expect(EditsModel(parts: Self.parts, decisions: [.accept, .accept, .reject], focus: 1).spans[3] == EditSpan("\u{2002}", change: 1))
    }

    @Test func whatIsNotAPartIsLeftOut() throws {
        let m = EditsModel(parts: try JSONValue(parsing: #"[{"same":"a"},7,{},{"old":"b"},{"new":"c","x":1}]"#), decisions: .string("accept"), focus: 5)
        #expect(m.changes == [EditChange(old: "b", new: ""), EditChange(old: "", new: "c")] && m.focus == 1 && m.text == "ab")
        let none = EditsModel(parts: nil, decisions: nil)
        #expect(none.focus == nil && none.place.isEmpty && !none.hasNext && none.spans.isEmpty)
    }
}

@Suite struct TextLinksTests {
    /// The vectors through the rules: a finder that takes a sentence's
    /// punctuation along, and one that sees addresses everywhere.
    @Test func theSharedVectorsPassTheRules() throws {
        let v = try spec("text-link-vectors.json")
        let cases = try #require(v["cases"]?.arrayValue)
        #expect(cases.count >= 20)
        for c in cases {
            let text = c["text"]?.stringValue ?? ""
            let want = (c["links"]?.arrayValue ?? []).map { ($0[0]?.stringValue ?? "", $0[1]?.stringValue ?? "") }
            var found: [(range: Range<Int>, kind: TextLinks.Kind)] = [], from = text.startIndex
            for (words, href) in want {
                let r = try #require(text.range(of: words, range: from..<text.endIndex))
                let kind: TextLinks.Kind = href.hasPrefix("tel:") ? .phone : href.hasPrefix("mailto:") ? .mail : .web
                var end = r.upperBound
                if kind != .phone { while end < text.endIndex, ".,)!\"".contains(text[end]), text[end] != "\"" { end = text.index(after: end) } }
                found.append((text.utf16.distance(from: text.startIndex, to: r.lowerBound)..<text.utf16.distance(from: text.startIndex, to: end), kind))
                from = r.upperBound
            }
            let links = TextLinks.keep(found, in: text)
            let units = Array(text.utf16)
            #expect(links.map(\.href) == want.map(\.1), "\(text)")
            #expect(links.map { String(decoding: units[$0.range], as: UTF16.self) } == want.map(\.0), "\(text)")
        }
    }

    @Test func whatIsPartOfSomethingLongerIsNoLink() {
        for (text, words, kind) in [
            ("Edit README.md now", "README.md", TextLinks.Kind.web), ("see src/main.rs", "main.rs", .web), ("the /srv/www/example.com/x", "example.com/x", .web),
            ("my_example.com_key", "example.com", .web), ("foo@@example.com", "example.com", .web), ("git@example.com:team/repo", "git@example.com", .mail),
            ("Order 4155550132 has", "4155550132", .phone), ("INV-20261225-0042", "20261225-0042", .phone), ("at 192.168.1.100 now", "192.168.1.100", .phone),
            ("paid 25.12.2026", "25.12.2026", .phone), ("4111 1111 1111 1111", "4111 1111 1111 1111", .phone), ("xbin://open", "xbin://open", .web), ("ftp://example.com/x", "ftp://example.com/x", .web),
        ] {
            let r = text.range(of: words)!
            let range = text.utf16.distance(from: text.startIndex, to: r.lowerBound)..<text.utf16.distance(from: text.startIndex, to: r.upperBound)
            #expect(TextLinks.keep([(range, kind)], in: text).isEmpty, "\(text)")
        }
    }

    #if canImport(Darwin)
    /// The same with the system's own finder.
    @Test func theSharedVectorsWithTheSystemsFinder() throws {
        for c in try #require(spec("text-link-vectors.json")["cases"]?.arrayValue) {
            let text = c["text"]?.stringValue ?? "", units = Array(text.utf16)
            let got = TextLinks.find(in: text).map { [String(decoding: units[$0.range], as: UTF16.self), $0.href] }
            #expect(got == (c["links"]?.arrayValue ?? []).map { ($0.arrayValue ?? []).compactMap(\.stringValue) }, "\(text)")
        }
    }
    #endif
}

@Suite struct MarkdownFlowTests {
    private func t(_ s: String) -> [MarkdownInline] { [.text(s)] }
    private func item(_ b: [MarkdownBlock], task: Bool = false, checked: Bool = false) -> MarkdownListItem { MarkdownListItem(blocks: b, task: task, checked: checked) }

    @Test func textBetweenCodeAndTablesIsOne() {
        let list = MarkdownList(ordered: true, start: 9, loose: false, items: [
            item([.paragraph(t("one"))]),
            item([.paragraph(t("two")), .list(MarkdownList(ordered: false, start: 1, loose: false, items: [item([.paragraph(t("in"))]), item([])])), .paragraph(t("still two"))]),
        ])
        let p = MarkdownFlow.pieces([.heading(level: 1, t("Title")), .paragraph(t("text")), list.block, .quote([.paragraph(t("q1")), .paragraph(t("q2"))]), .rule,
                                     .code(text: "x", language: nil), .paragraph(t("after"))])
        #expect(p.count == 3)
        guard case .text(let lines) = p[0], case .block(.code, let leads, let above) = p[1], case .text(let last) = p[2] else { Issue.record("\(p)"); return }
        #expect(lines.map(\.plain) == ["Title", "text", "9. one", "10. two", "• in", "•", "still two", "q1", "q2", ""])
        #expect(lines.map(\.above) == [6, 10, 10, 4, 4, 4, 4, 10, 8, 10], "the room MarkdownView's stacks leave")
        #expect(lines.map(\.kind) == [.heading(1), .body, .body, .body, .body, .body, .body, .body, .body, .rule])
        #expect(lines[4].leads == [.item(.text("10."), shown: false), .item(.text("•"), shown: true)])
        #expect(lines[6].leads == [.item(.text("10."), shown: false)] && lines[7].quoted && !lines[6].quoted)
        #expect(leads.isEmpty && above == 10 && last.map(\.above) == [10])
    }

    @Test func codeInAnItemKeepsItsPlace() {
        let list = MarkdownList(ordered: false, start: 1, loose: true, items: [
            item([.paragraph(t("run")), .code(text: "make", language: "sh"), .paragraph(t("then"))]), item([.code(text: "x", language: nil)], task: true, checked: true),
        ])
        let p = MarkdownFlow.pieces([.quote([list.block])])
        #expect(p.count == 4)
        #expect(p.map(\.leads) == [
            [.quote, .item(.text("•"), shown: true)], [.quote, .item(.text("•"), shown: false)], [.quote, .item(.text("•"), shown: false)],
            [.quote, .item(.task(checked: true), shown: true)],
        ])
        #expect(FlowMarker.task(checked: false).plain == "[ ]")
        let task = FlowLine(kind: .body, runs: [MarkdownRun(text: "pay")], leads: [.item(.task(checked: true), shown: true)], above: 0)
        #expect(task.plain == "[x] pay" && task.spoken == "done pay")
    }

    @Test func theFixtureKeepsItsWords() throws {
        let root = try fixtureSet().expected("markdown").root
        let blocks = Markdown.blocks(try #require(root.find("r.0")).props["tokens"])
        let pieces = MarkdownFlow.pieces(blocks)
        #expect(pieces.count > 3)
        let words = { (s: String) in s.split(whereSeparator: \.isWhitespace).filter { $0 != "[x]" && $0 != "[ ]" && $0 != "[" && $0 != "]" && $0 != "•" && $0 != "—" } }
        let flat = pieces.map { p -> String in
            switch p {
            case .text(let l): return l.map(\.plain).joined(separator: "\n")
            case .block(let b, _, _): return Markdown.plainText([b])
            }
        }
        #expect(words(flat.joined(separator: "\n")) == words(Markdown.plainText(blocks)))
    }
}

private extension MarkdownList {
    var block: MarkdownBlock { .list(self) }
}

@Suite struct SelectionMenuTests {
    @Test func fourItemsWithAnIdAndALabel() throws {
        let raw = try JSONValue(parsing: #"{"selectionMenu":[{"id":"q","label":"Quote","icon":"quote"},{"id":"","label":"x"},{"label":"y"},3,{"id":"a","label":"A"},{"id":"b","label":"B"},{"id":"c","label":"C"},{"id":"d","label":"D"}]}"#)
        #expect(SelectionMenu.items(Props(raw.objectValue ?? [:])).map(\.id) == ["q", "a", "b", "c"])
        #expect(SelectionMenu.items(Props([:])).isEmpty)
    }

    @Test func aLongSelectionIsCutBetweenCharacters() {
        #expect(SelectionMenu.clip("short") == "short")
        let s = String(repeating: "a", count: SelectionMenu.longest - 1) + "👩‍👩‍👧tail"
        #expect(SelectionMenu.clip(s) == String(repeating: "a", count: SelectionMenu.longest - 1))
        #expect(SelectionMenu.payload("q", "w") == ["id": "q", "text": "w"])
    }
}
