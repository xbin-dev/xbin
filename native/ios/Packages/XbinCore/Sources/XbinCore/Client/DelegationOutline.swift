import Foundation

// Two things of a plan's review the web's sheet decides in its component
// (web/bx-agent-changes.js `noteOf`, `outlined`; D362), ported here and held
// to it by `Resources/screen-words.json` (`node native/tools/delegation-words.mjs
// --screen-words`, which reads `noteOf` out of that file: `make js-test` fails
// while the vectors are stale, `swift test` while this differs).

extension DelegationWords {
    /// xbind's note on a line as a tag, an icon and its sentence: one with a
    /// caps tag of its own ("CODE: …", D294) reads as ``warning(_:)`` reads
    /// it; one without (a screen line's "the screen is a Canvas: its mode
    /// places the tiles…") is a NOTE — never drawn as a warning.
    public static func note(_ w: String) -> (tag: String, icon: String, text: String) {
        // (the web's /^[A-Z][A-Z ]{1,20}:/)
        let head = w.prefix { $0 != ":" }
        let tagged = head.count < w.count && (2...21).contains(head.count)
            && head.first.map { $0.isASCII && $0.isUppercase } == true
            && head.dropFirst().allSatisfy { ($0.isASCII && $0.isUppercase) || $0 == " " }
        return tagged ? warning(w) : ("NOTE", "info", w)
    }

    /// One line of a state xbind wrote as an outline: how deep it sits (its
    /// leading blanks, in characters) and its text.
    public struct OutlineLine: Sendable, Equatable {
        public var indent: Int
        public var text: String
    }

    /// A before or after xbind wrote as an indented outline (a screen's
    /// arrangement: "Side by side:" and its 2-space indents, D362) as its
    /// lines — drawn a line a block in the code face, each indent kept, a
    /// line too long for the width hanging under its own text — or nil: a
    /// state of one line, drawn as it is. An empty line keeps its place.
    public static func outline(_ text: String?) -> [OutlineLine]? {
        guard let text, text.contains("\n") else { return nil }
        return text.split(separator: "\n", omittingEmptySubsequences: false).map { l in
            let body = l.drop { $0.isWhitespace }
            return OutlineLine(indent: l.count - body.count, text: body.isEmpty ? "\u{00a0}" : String(body))
        }
    }
}
