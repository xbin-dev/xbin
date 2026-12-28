import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// Highlighted words (`highlights`, D433), as the runtime sends them: `marks`
// on plain text and code, `mark` tokens in markdown. Finding them is the
// runtime's (hack/xb-highlights.test.mjs).

@Suite struct HighlightsTests {
    private func node(_ key: String) throws -> Node {
        try #require(fixtureSet().expected("highlights").root.find(key))
    }

    private func cut(_ s: String, _ m: TextMark) -> String { String(decoding: Array(s.utf16)[m.range], as: UTF16.self) }

    @Test func plainTextOfTheFixture() throws {
        let p = try node("r.1.0:l1").props, text = try #require(p["text"]?.stringValue)
        let marks = TextMark.list(p["marks"])
        #expect(marks.map { cut(text, $0) } == ["invoice", "INVOICE", "by Friday we will move to another supplier."])
        #expect(marks.map(\.look) == [MarkLook(), MarkLook(), MarkLook(tone: .danger, id: "threat", label: "a threat to leave")])
        #expect(marks[0].look.spoken == "highlighted" && marks[2].look.spoken == "a threat to leave")
        // emoji: positions are UTF-16 units
        let q = try node("r.1.0:l2").props, words = try #require(q["text"]?.stringValue), second = TextMark.list(q["marks"])
        #expect(second.map { cut(words, $0) } == ["invoice", "billing@example.com", "quick help 👍🏽", "last time"])
        let link = TextLink(range: second[1].range, href: "mailto:billing@example.com")
        let pieces = TextMark.pieces(words, links: [link], marks: second)
        #expect(pieces.map(\.text).joined() == words)
        #expect(pieces.first { $0.link != nil } == TextMark.Piece(text: "billing@example.com", link: link.href, mark: MarkLook(tone: .accent)))
    }

    @Test func aHighlightInPartOfALink() {
        let pieces = TextMark.pieces("see a.com/x now", links: [TextLink(range: 4..<11, href: "h")], marks: [TextMark(range: 0..<6), TextMark(range: 10..<15)])
        #expect(pieces == [.init(text: "see ", mark: MarkLook()), .init(text: "a.", link: "h", mark: MarkLook()), .init(text: "com/", link: "h"),
                           .init(text: "x", link: "h", mark: MarkLook()), .init(text: " now", mark: MarkLook())])
        #expect(TextMark.pieces("", links: [], marks: [TextMark(range: 0..<4)]).isEmpty)
        #expect(TextMark.pieces("ab", links: [], marks: [TextMark(range: 1..<9)]).map(\.text) == ["a", "b"], "one that runs past the end")
    }

    @Test func markdownOfTheFixture() throws {
        let blocks = Markdown.blocks(try node("r.2.0").props["tokens"])
        guard case .paragraph(let c) = blocks[1], case .paragraph(let next) = blocks[2] else { Issue.record("paragraphs"); return }
        let promise = MarkLook(tone: .warn, id: "promise", label: "a promise")
        #expect(Markdown.runs(c) == [MarkdownRun(text: "The credit note was "), MarkdownRun(text: "promised twice", strong: true, mark: promise),
                                     MarkdownRun(text: "\n"), MarkdownRun(text: "and never booked.", mark: promise)])
        #expect(Markdown.runs(next).first == MarkdownRun(text: "It was promised again", mark: promise))
        guard case .list(let l) = blocks[3], case .paragraph(let skipped) = l.items[0].blocks[0], case .paragraph(let saw) = l.items[1].blocks[0] else { Issue.record("a list"); return }
        #expect(Markdown.runs(skipped).contains(MarkdownRun(text: "CREDIT_NOTE", code: true, mark: MarkLook())))
        #expect(Markdown.runs(saw).contains(MarkdownRun(text: "the invoice", link: "https://example.com/invoices/2041", mark: MarkLook(tone: .accent))))
        guard case .code(let text, _, let marks) = try #require(blocks.last) else { Issue.record("code"); return }
        #expect(marks.map { cut(text, $0) } == ["CREDIT_NOTE"])
        // what is copied and read is the text alone
        #expect(Markdown.plainText(blocks).contains("promised twice\nand never booked.") && !Markdown.html(blocks).contains("mark"))
    }

    @Test func aTapIsAnAddressOfItsOwn() throws {
        for id in ["threat", "a b/c?d#e%", "ž👍", ":"] {
            let url = try #require(MarkLook(id: id).url)
            #expect(MarkLook.id(of: url) == id)
            #expect(!Markdown.isOpenable(url.absoluteString))
        }
        #expect(MarkLook().url == nil)
        #expect(MarkLook.id(of: try #require(URL(string: "https://example.com/xbin-highlight:x"))) == nil)
        // a document can't make one: a link of that scheme is its text
        #expect(Markdown.inlines([["t": "link", "href": "xbin-highlight:threat", "c": [["t": "text", "text": "x"]]]]) == [.span([.text("x")])])
    }

    @Test func whatIsBrokenIsLeftOut() {
        let marks: JSONValue = [["start": 2, "end": 4], ["start": 3, "end": 6], ["start": 5, "end": 5], ["start": -1, "end": 2], ["end": 9], "x", ["start": 7, "end": 9, "tone": "pink", "id": ""]]
        #expect(TextMark.list(marks) == [TextMark(range: 2..<4), TextMark(range: 7..<9)])
        #expect(TextMark.list(nil).isEmpty)
    }
}
