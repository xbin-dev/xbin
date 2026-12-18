import Foundation
import Testing
@testable import XbinCore

/// Links in agent and model text (D364's tightening; web/chat/md.js
/// `safeLink`): the cases in Resources/markdown/links.json, which the web's
/// hack/bx-md.test.mjs runs too. The app's native transcript lexes agent
/// markdown here (MarkdownLexer); a link is a link token only where the
/// file's `app` column says — never a `tel:`, `file:`, an app scheme or a
/// scheme hidden behind a tab or newline.
@Suite struct MarkdownLinkVectorTests {
    static func links(_ tokens: [JSONValue]) -> [String] {
        var out: [String] = []
        func walk(_ t: JSONValue) {
            if t["t"]?.stringValue == "link", let h = t["href"]?.stringValue { out.append(h) }
            for c in t["c"]?.arrayValue ?? [] { walk(c) }
            for c in t["tokens"]?.arrayValue ?? [] { walk(c) }
            for c in t["items"]?.arrayValue ?? [] { walk(c) }
        }
        tokens.forEach(walk)
        return out
    }

    @Test func liveExactlyWhereTheAppColumnSays() throws {
        let cases = try #require(try Resources.json("markdown/links.json")["cases"]?.arrayValue)
        #expect(cases.count >= 20)
        for c in cases {
            let src = try #require(c["md"]?.stringValue)
            let want = try #require(c["app"]?.boolValue)
            let href = try #require(c["href"]?.stringValue)
            let got = Self.links(MarkdownLexer.tokens(src).arrayValue ?? [])
            #expect(!got.isEmpty == want, "\(src.debugDescription) → \(got)")
            if want { #expect(got == [href], "\(src.debugDescription) → \(got)") }
            // the text stays: a refused link is drawn as its words
            if !want { #expect(!MarkdownLexer.tokens(src).description.isEmpty) }
            // the rule itself, on the address as given
            #expect(MarkdownLexer.isSafeLink(href) == want, "isSafeLink(\(href.debugDescription))")
        }
    }
}
