import Foundation

/// What a session changed in each of its tiles, as its `files.changed`
/// events tell it: each turn's, and what the calls of the running one did so
/// far. A turn whose part of the log was unloaded stays counted.
public struct TileTally: Sendable, Equatable {
    /// A tile's: its files, and the lines that came and went (a line changed
    /// in two turns counts in both).
    public struct Lines: Sendable, Equatable {
        public var files: Set<String> = []
        public var added = 0
        public var removed = 0
        public var isEmpty: Bool { files.isEmpty }

        mutating func add(_ f: FileChange) { files.insert(f.path); added += f.add; removed += f.del }
        mutating func add(_ l: Lines) { files.formUnion(l.files); added += l.added; removed += l.removed }
    }

    /// The session's this one took the place of.
    private var before: [String: Lines] = [:]
    private var turns: [String: [String: Lines]] = [:]
    private var running: [String: Lines] = [:]

    public init() {}

    /// The tally the session starts with that takes this one's place, opened
    /// again with the conversation: its own log begins anew.
    public var carried: TileTally {
        var next = TileTally()
        let tiles = Set(before.keys).union(running.keys).union(turns.values.flatMap(\.keys))
        for t in tiles { next.before[t] = of(t) }
        return next
    }

    /// The transcript's items as they are now.
    public mutating func take(_ items: [TranscriptItem]) {
        running = [:]
        for it in items {
            switch it {
            case .changes(let c):
                turns[c.id] = Self.lines(c.files.changes)
                running = [:]
            case .tool(let t): count(t)
            default: break
            }
        }
    }

    private mutating func count(_ t: ToolCall) {
        if let f = t.files { for (tile, l) in Self.lines(f.changes) { running[tile, default: Lines()].add(l) } }
        for case .tool(let c) in t.children { count(c) }
    }

    private static func lines(_ changes: [FileChange]) -> [String: Lines] {
        changes.reduce(into: [:]) { $0[$1.tile, default: Lines()].add($1) }
    }

    /// What changed in `tile`.
    public func of(_ tile: String) -> Lines {
        var out = before[tile] ?? Lines()
        if let r = running[tile] { out.add(r) }
        for t in turns.values { if let l = t[tile] { out.add(l) } }
        return out
    }
}
