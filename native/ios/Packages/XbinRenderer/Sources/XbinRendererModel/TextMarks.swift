import Foundation
import XbinCore

// Highlighted words (`highlights` on `text`, `markdown` and `message`, D433;
// native/spec/tree.md "Highlights"). The runtime finds the places; what comes
// here is where they are and how they look.

/// How a highlight looks, and what a tap on it reports.
public struct MarkLook: Sendable, Hashable {
    /// nil: a highlighter's yellow.
    public var tone: XbinTone?
    /// Only where the tile listens for a tap on it.
    public var id: String?
    /// What it means, read out with the words.
    public var label: String?

    public init(tone: XbinTone? = nil, id: String? = nil, label: String? = nil) {
        self.tone = tone
        self.id = id
        self.label = label
    }

    init(_ o: [String: JSONValue]) {
        func words(_ k: String) -> String? { o[k]?.stringValue.flatMap { $0.isEmpty ? nil : $0 } }
        self.init(tone: XbinTone(o["tone"]?.stringValue), id: words("id"), label: words("label"))
    }

    /// What VoiceOver says of the words.
    public var spoken: String { label ?? "highlighted" }

    private static let scheme = "xbin-highlight"

    /// The tap as an address, the way text in SwiftUI is tapped. No link of a
    /// document's has this scheme (``Markdown/isOpenable(_:)``, ``TextLinks``).
    public var url: URL? {
        guard let id, let path = id.addingPercentEncoding(withAllowedCharacters: .alphanumerics) else { return nil }
        return URL(string: "\(Self.scheme):\(path)")
    }

    /// The highlight an address stands for; nil: it is a link.
    public static func id(of url: URL) -> String? {
        guard url.scheme == scheme else { return nil }
        return String(url.absoluteString.dropFirst(scheme.count + 1)).removingPercentEncoding
    }
}

/// A highlighted stretch of plain text.
public struct TextMark: Sendable, Hashable {
    /// Where, in UTF-16 units.
    public var range: Range<Int>
    public var look: MarkLook

    public init(range: Range<Int>, look: MarkLook = MarkLook()) {
        self.range = range
        self.look = look
    }

    /// The `marks` of a node or a code block, in order; what lies in another or before it is left out.
    public static func list(_ v: JSONValue?) -> [TextMark] {
        var out: [TextMark] = []
        for m in v?.arrayValue ?? [] {
            guard let o = m.objectValue, let start = o["start"]?.intValue, let end = o["end"]?.intValue,
                  start >= Int64(out.last?.range.upperBound ?? 0), end > start, end <= Int64(Int32.max) else { continue }
            out.append(TextMark(range: Int(start)..<Int(end), look: MarkLook(o)))
        }
        return out
    }

    /// A stretch of plain text that looks one way.
    public struct Piece: Sendable, Hashable {
        public var text: String
        public var link: String?
        public var mark: MarkLook?
    }

    /// `text` cut where a link or a highlight begins or ends (each in order, none in another of its kind).
    public static func pieces(_ text: String, links: [TextLink], marks: [TextMark]) -> [Piece] {
        let units = Array(text.utf16)
        let cuts = Set([0, units.count] + links.flatMap { [$0.range.lowerBound, $0.range.upperBound] } + marks.flatMap { [$0.range.lowerBound, $0.range.upperBound] })
            .filter { $0 <= units.count }.sorted()
        var out: [Piece] = [], l = 0, m = 0
        for (from, to) in zip(cuts, cuts.dropFirst()) {
            while l < links.count, links[l].range.upperBound <= from { l += 1 }
            while m < marks.count, marks[m].range.upperBound <= from { m += 1 }
            out.append(Piece(text: String(decoding: units[from..<to], as: UTF16.self),
                             link: l < links.count && links[l].range.contains(from) ? links[l].href : nil,
                             mark: m < marks.count && marks[m].range.contains(from) ? marks[m].look : nil))
        }
        return out
    }
}
