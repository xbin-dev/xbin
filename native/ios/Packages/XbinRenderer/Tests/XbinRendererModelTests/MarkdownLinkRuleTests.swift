import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

/// The renderer's half of the link rule (D364's tightening): a `link` token
/// — the app's own lexer's, or a tile runtime's (web/xb/rt-markdown.js) —
/// is drawn as a tappable link only on http, https or mailto; any other
/// address (a `tel:`, `file:`, an app scheme, a tab-hidden `javascript:`)
/// is its words. The addresses are XbinCore's links.json, which the web's
/// hack/bx-md.test.mjs runs too (its `app` column).
@Suite struct MarkdownLinkRuleTests {
    @Test func aLinkTokenIsLiveExactlyWhereTheAppColumnSays() throws {
        let file = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .appendingPathComponent("../../../XbinCore/Tests/XbinCoreTests/Resources/markdown/links.json").standardized
        let cases = try #require(try JSONValue(parsing: Data(contentsOf: file))["cases"]?.arrayValue)
        #expect(cases.count >= 20)
        for c in cases {
            let href = try #require(c["href"]?.stringValue)
            let want = try #require(c["app"]?.boolValue)
            let token: JSONValue = ["t": "link", "href": .string(href), "c": [["t": "text", "text": "x"]]]
            let blocks = Markdown.blocks(.array([["t": "paragraph", "c": .array([token])]]))
            let runs = blocks.flatMap { b -> [MarkdownInline] in if case .paragraph(let i) = b { return i } else { return [] } }
            let live = runs.contains { if case .link = $0 { return true } else { return false } }
            #expect(live == want, "\(href.debugDescription) → \(blocks)")
            #expect(Markdown.isOpenable(href) == want)
            // the words stay where the link is refused
            #expect(Markdown.runs(runs).map(\.text).joined() == "x")
        }
    }
}
