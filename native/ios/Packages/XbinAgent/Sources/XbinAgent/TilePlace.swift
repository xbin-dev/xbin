import Foundation

// Which of a session's tiles a permission request is about (a port of the
// web's web/several-place.js, held to it by several-places.json). A file
// lies in one of them; a command is about the tile it runs in and those its
// paths name. One that names none may write in any of them, and then the
// request is about them all — that is said, not left out.

public enum TilePlace {
    /// The tiles `c` is about when it is asked for, in the session's order;
    /// none for a session on one tile.
    public static func asked(_ c: ToolCallRef, tiles: [String]) -> [String] {
        guard tiles.count > 1 else { return [] }
        let command = ToolReading.command(rawInput: c.rawInput, kind: ToolKind(rawValue: c.kind), title: c.title)
        let at = command.isEmpty ? ofPaths([ToolReading.inputPath(c.rawInput)] + c.content.compactMap { if case .diff(let d) = $0 { return d.path }; return nil }, tiles)
            : ofCommand(command, tiles)
        return at.isEmpty ? tiles : at
    }

    /// The one tile all those paths lie in; none where they lie in several, or nowhere.
    static func ofPaths(_ paths: [String], _ tiles: [String]) -> [String] {
        var at: Set<String> = []
        for p in paths where !p.isEmpty {
            if let t = tile(p, tiles) ?? (p.hasPrefix("/") || p.hasPrefix("~") ? nil : tile(fromFirst(tiles[0], p), tiles)) { at.insert(t) }
        }
        return at.count == 1 ? Array(at) : []
    }

    /// The tiles a command names by a path, with the one it runs in: the
    /// first, or where it goes first (`cd ../shop && …`).
    static func ofCommand(_ text: String, _ tiles: [String]) -> [String] {
        let apart = CharacterSet.whitespacesAndNewlines.union(CharacterSet(charactersIn: "'\"`;|&()=<>:,"))
        var named: Set<String> = []
        for w in text.components(separatedBy: apart) where w.contains("/") {
            var w = Substring(w)
            while w.hasSuffix("/") { w = w.dropLast() }
            if let t = tile(String(w), tiles) ?? (w == ".." || w.hasPrefix("../") ? tile(fromFirst(tiles[0], String(w)), tiles) : nil) { named.insert(t) }
        }
        guard !named.isEmpty else { return [] }
        let dir = goes(text).map { ofPaths([$0], tiles).first } ?? tiles[0]
        return tiles.filter { $0 == dir || named.contains($0) }
    }

    /// Where a command goes before anything else: `cd <dir>` and then more.
    private static func goes(_ text: String) -> String? {
        guard let m = text.firstMatch(of: /^\s*cd\s+(\S+)\s*(?:&&|;|\n)/) else { return nil }
        return String(m.1).replacing(/^['"]|['"]$/, with: "")
    }

    /// The tile a path lies in, whatever stands before the workspace's root: of a tile and one within it, the inner.
    private static func tile(_ path: String, _ tiles: [String]) -> String? {
        tiles.filter { path == $0 || path.hasPrefix("\($0)/") || path.hasSuffix("/\($0)") || path.contains("/\($0)/") }.max { $0.count < $1.count }
    }

    /// A relative path from the directory the session starts in.
    private static func fromFirst(_ first: String, _ path: String) -> String {
        var out = first.split(separator: "/")
        for s in path.split(separator: "/") { if s == ".." { _ = out.popLast() } else if s != "." { out.append(s) } }
        return out.joined(separator: "/")
    }
}
