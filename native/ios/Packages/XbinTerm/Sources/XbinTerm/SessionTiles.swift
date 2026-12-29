import Foundation

// A session can have several tiles (docs/protocol/agents.md §Sessions on
// several tiles): the one it starts in, which stands for it wherever one
// tile has to, and others it reads and writes as well. Everything in the
// app that asks "is this session on this tile" asks it here.

/// The tiles of a session: the first, then the others.
public struct SessionTiles: Equatable, Hashable, Sendable {
    /// The tile it starts in (the row's `cwd`).
    public let first: String
    /// The rest, as xbind sorted them; none for an ordinary session.
    public let others: [String]

    /// At most this many (xbind refuses more).
    public static let most = 50

    /// `tiles`: xbind's list, the first tile among them or not.
    public init(_ first: String, _ tiles: [String] = []) {
        self.first = first
        var seen: Set<String> = [first, ""]
        others = tiles.filter { seen.insert($0).inserted }
    }

    public var all: [String] { (first.isEmpty ? [] : [first]) + others }
    public var several: Bool { !others.isEmpty }
    public var count: Int { all.count }

    /// Whether the session is on `tile`: its first, or any other.
    public func has(_ tile: String) -> Bool { !tile.isEmpty && (first == tile || others.contains(tile)) }

    /// What a request says of them: nil for one tile, which says nothing.
    public var wire: [String]? { several ? all : nil }

    /// A tile's name in a list of them: the end of its path that no other of
    /// them ends in — "shop", or "crm/shop" beside "team/shop" (the web's
    /// `shortNames`, web/several.js).
    public func label(of tile: String) -> String {
        let parts = tile.split(separator: "/", omittingEmptySubsequences: false)
        func end(_ p: [Substring], _ n: Int) -> String { p.suffix(n).joined(separator: "/") }
        let rest = all.filter { $0 != tile }.map { $0.split(separator: "/", omittingEmptySubsequences: false) }
        var n = 1
        while n < parts.count, rest.contains(where: { end($0, n) == end(parts, n) }) { n += 1 }
        return end(parts, n)
    }

    static func base(_ tile: String) -> String { tile.split(separator: "/").last.map(String.init) ?? tile }

    /// "orders and 5 more"; the one tile's name alone.
    public var name: String { several ? "\(Self.base(first)) and \(others.count) more" : Self.base(first) }

    /// "6 tiles".
    public var countWords: String { Self.countWords(count) }
    public static func countWords(_ n: Int) -> String { n == 1 ? "1 tile" : "\(n) tiles" }

    /// What a coding agent at work on them says on one of them.
    public var worksWords: String { "works here and on \(others.count) more \(others.count == 1 ? "tile" : "tiles")" }
}
