import Foundation
import XbinCore

// A `pager` (D419): which child is in front, which are built, what stands
// under it — as web/xb/controls-model.js has it; both answer
// native/spec/controls-vectors.json.

public enum WireKey {
    /// The tile's key= of a child, from the wire keys ("r.0.1:tue" in "r.0":
    /// "tue"); the wire key where it has none. A repeat's key and the same
    /// key= on its element count once.
    public static func tileKey(parent: String, child: String) -> String {
        let rest = child.hasPrefix(parent + ".") ? child.dropFirst(parent.count + 1) : child[...]
        guard let i = rest.firstIndex(of: ":") else { return child }
        let key = Array(rest[rest.index(after: i)...])
        let half = (key.count - 1) / 2
        if key.count % 2 == 1, key[half] == ":", key[..<half] == key[(half + 1)...] { return String(key[..<half]) }
        return String(key)
    }
}

/// A pager's pages and the one in front.
@MainActor
public struct PagerState {
    public enum Marks: String, Sendable { case none, dots, count }

    public let pages: [XbinNode]
    public let front: Int
    public let marks: Marks
    /// `style="cards"`: the next one shows at the edge.
    public let cards: Bool
    /// The `height` token's points.
    public let height: Double?

    public init(_ pager: XbinNode) {
        let p = pager.props
        pages = pager.children
        front = Pager.index(pages.map(\.key), selected: Props.text(pager.value("selected")))
        marks = Pager.marks(count: pages.count, dots: p.optionalBool("dots"))
        cards = p.string("style") == "cards"
        height = XbinHeight(p.string("height"))?.points
    }

    /// The event that says page `i` is in front now, by the tile's key of it.
    public static func change(_ pager: XbinNode, to page: XbinNode) -> JSONValue {
        ["key": .string(WireKey.tileKey(parent: pager.key, child: page.key))]
    }

    /// A page that scrolls itself: no scroll view round it.
    public static func scrollsItself(_ page: XbinNode) -> Bool {
        page.type == "transcript" || page.type == "screen" || page.type == "nav" || (page.type == "canvas" && CanvasProps(page).fill)
    }

    /// In a pager of a given `height`: a page that takes the box it is given
    /// (a picture, a map), where others scroll inside it.
    public static func fillsBox(_ page: XbinNode) -> Bool { ["image", "map", "player", "chart", "canvas", "terminal"].contains(page.type) }
}

public enum Pager {
    /// The child of that key= (or wire key), else the first.
    public static func index(_ keys: [String], selected: String?) -> Int {
        guard let selected, !selected.isEmpty else { return 0 }
        return keys.firstIndex { $0 == selected || $0.hasSuffix(":" + selected) } ?? 0
    }

    /// Dots up to ten pages, "3 of 40" past them where dots were asked for.
    public static func marks(count: Int, dots: Bool?) -> PagerState.Marks {
        if count < 2 || dots == false { return .none }
        return count <= 10 ? .dots : dots == true ? .count : .none
    }

    /// Whether page `i` is built while `front` shows: it and its neighbours.
    public static func isBuilt(_ i: Int, front: Int) -> Bool { abs(i - front) <= 1 }

    /// The page in the middle of a pager `width` wide that stands at `x` of the
    /// `content` its `count` pages (all as wide, `gap` between them) make; nil
    /// before anything is laid out.
    public static func page(at x: Double, width: Double, content: Double, count: Int, gap: Double = 0) -> Int? {
        guard count > 0, width > 0, content > 0 else { return nil }
        let step = (content + gap) / Double(count)
        return min(count - 1, max(0, Int(((x + width / 2) / step).rounded(.down))))
    }

    /// "2 of 5".
    public static func words(_ i: Int, of count: Int) -> String { "\(i + 1) of \(count)" }

    /// How much of the next page a `cards` pager shows, and the gap before it.
    public static let peek = 28.0
    public static let gap = 10.0

    /// A page's width in a pager `width` points wide, `margin` points at each side.
    public static func pageWidth(_ width: Double, cards: Bool, margin: Double) -> Double {
        cards ? max(1, width - 2 * margin - peek) : max(1, width)
    }
}
