import Foundation

// Which of a session's tiles a path is in. An agent on several tiles names
// files as it sees them: by the whole path, by the path from where it stands
// — the first tile's directory, unless it went elsewhere — or from the
// workspace's. Where the text says it, the file is named and asked for in
// that tile; where it doesn't, every tile may have it.

/// A file of a tile: the tile, and the path in it.
public struct TileFile: Sendable, Hashable {
    public var tile: String
    public var path: String

    public init(tile: String, path: String) { self.tile = tile; self.path = path }

    /// The one tile `path` says it lies in, nil when it says none (or only
    /// that it may be any). `tiles`: the session's, the first first.
    public static func find(_ path: String, tiles: [String]) -> TileFile? {
        if path.hasPrefix("/") || path.hasPrefix("~") {
            // the workspace's root is what comes before the tile: the shortest there is — under a tile, a folder
            // named as another one is only a folder — and of a tile and one within it, the inner
            let at = tiles.compactMap { t -> (root: Int, file: TileFile)? in
                let t = trim(t)
                guard !t.isEmpty, let r = path.range(of: "/\(t)/") else { return nil }
                return (path.distance(from: path.startIndex, to: r.lowerBound), TileFile(tile: t, path: String(path[r.upperBound...])))
            }
            return at.min { a, b in a.root != b.root ? a.root < b.root : a.file.tile.count > b.file.tile.count }?.file
        }
        guard let first = tiles.first.map(trim) else { return nil }
        // out of the first tile's directory ("../shop/main.go"), or the workspace's own path ("apps/shop/main.go")
        let from: [Substring] = path.hasPrefix("../") ? first.split(separator: "/") : []
        guard let whole = resolve(from, path) else { return nil }
        return tiles.map(trim).filter { !$0.isEmpty && whole.hasPrefix($0 + "/") }.max { $0.count < $1.count }
            .map { TileFile(tile: $0, path: String(whole.dropFirst($0.count + 1))) }
    }

    /// Every place `path` may be read from a tile's page, in this order: the
    /// one tile it says, else — a path from wherever the agent stood — each
    /// of them. Never a hidden file, or one that climbs.
    public static func places(_ path: String, tiles: [String]) -> [TileFile] {
        guard tiles.count > 1 else {
            return tiles.first.map { [TileFile(tile: trim($0), path: Media.tileFile(path, tile: $0))] }?.filter { !$0.path.isEmpty } ?? []
        }
        if let one = find(path, tiles: tiles) { return plain(one).map { [$0] } ?? [] }
        if path.hasPrefix("/") || path.hasPrefix("~") || path.hasPrefix("../") { return [] }
        return tiles.compactMap { t in
            let rel = Media.tileFile(path, tile: t)
            return rel.isEmpty ? nil : TileFile(tile: trim(t), path: rel)
        }
    }

    /// The one tile a call's own words say it works in: the file it names,
    /// the directory it runs in, or the only one of them its command names.
    /// "" when they say none, or several.
    public static func tile(of c: ToolCallRef, tiles: [String]) -> String {
        guard tiles.count > 1 else { return "" }
        let a = c.rawInput?.object != nil ? c.rawInput : nil
        let file = ToolReading.inputPath(a)
        if !file.isEmpty, let f = find(file, tiles: tiles) { return f.tile }
        for d in c.content { if case .diff(let d) = d, let f = find(d.path, tiles: tiles) { return f.tile } }
        for k in ["cwd", "workdir", "working_directory", "directory"] {
            if let d = a?[k]?.string, !d.isEmpty, let f = find(d.hasSuffix("/") ? d + "." : d + "/.", tiles: tiles) { return f.tile }
        }
        let command = ToolReading.command(rawInput: a, kind: ToolKind(rawValue: c.kind), title: c.title)
        let said = tiles.map(trim).filter { !$0.isEmpty && mentions(command, $0) }
        // (a tile within another is named with it: the inner one alone is meant)
        let inner = said.filter { t in !said.contains { $0 != t && $0.hasPrefix(t + "/") } }
        return inner.count == 1 ? inner[0] : ""
    }

    /// Whether `text` has `tile` as a path, not as part of a longer name.
    private static func mentions(_ text: String, _ tile: String) -> Bool {
        var at = text.startIndex
        let name = CharacterSet.alphanumerics.union(CharacterSet(charactersIn: "-_."))
        func ends(_ c: Character?) -> Bool { c.map { !$0.unicodeScalars.allSatisfy(name.contains) } ?? true }
        while let r = text.range(of: tile, range: at..<text.endIndex) {
            if ends(r.lowerBound > text.startIndex ? text[text.index(before: r.lowerBound)] : nil),
               ends(r.upperBound < text.endIndex ? text[r.upperBound] : nil) { return true }
            at = r.upperBound
        }
        return false
    }

    static func trim(_ t: String) -> String { t.trimmingCharacters(in: CharacterSet(charactersIn: "/")) }

    private static func plain(_ f: TileFile) -> TileFile? {
        let rel = Media.tileFile(f.path, tile: f.tile)
        return rel.isEmpty ? nil : TileFile(tile: f.tile, path: rel)
    }

    /// `path` taken from the folder `from`; nil when it climbs out of the workspace.
    private static func resolve(_ from: [Substring], _ path: String) -> String? {
        var parts = from
        for p in path.split(separator: "/") {
            if p == "." { continue }
            if p == ".." {
                if parts.popLast() == nil { return nil }
            } else {
                parts.append(p)
            }
        }
        return parts.joined(separator: "/")
    }
}
