import Foundation

// The images an agent looked at, as the app draws them (D398): what a call's
// card says of them, and the gallery's items — the port of the web's
// web/chat/media-model.js (its words, `pathOf`, `mediaOf`, `tileFile`,
// `Shelf`; js-parity.json's `media` holds this to it). Only what the agent
// saw is called that: a read that reported a path alone is `path`, and a
// file fetched since is `now`.

/// The words, the web's (media-model.js MEDIA_WORDS).
public enum MediaWords {
    public static let button = "Recent media"
    public static let buttonTitle = "The images this conversation's agent has read, newest first"
    public static let all = "All"
    public static let own = "This agent"
    public static let sub = "Sub-agents"
    public static let older = "Load older"
    public static let loading = "Loading…"
    public static let notAll = "Older events are not loaded."
    public static let partial = "Some sub-agents could not be read."
    public static let noneHere = "No images in the events loaded."
    public static let close = "Close"
    public static let newerImage = "Newer"
    public static let olderImage = "Older"
    public static let actual = "Actual size"
    public static let fit = "Fit"
    public static let goTo = "Go to the call"
    public static let seen = "As the agent saw it"
    public static let unseen = "Not shown to the agent: too many at once" // (the agent template's; no session's event says it)
    public static let now = "The file as it is now"
    public static let path = "Only the path was reported"
    public static let pathLong = "Only the path was reported, not the picture."
    public static let other = "The picture is of a type not drawn here (PNG, JPEG, GIF and WebP are)."
    public static let open = "Open the file as it is now"
    public static let gone = "The file is not there now"
    public static let refused = "You may not open this file"
    public static let goneVersion = "The version it read is no longer kept"
    public static let bad = "This image could not be drawn"
    public static let inMore = "More than one of its tiles has this file" // (a path that names none of them)
    public static let show = "Show it large"

    public static func of(_ i: Int, _ n: Int) -> String { "\(i) of \(n)" }
    public static func readBy(_ at: String, _ who: String) -> String {
        if !at.isEmpty, !who.isEmpty { return "read \(at) by \(who)" }
        return !at.isEmpty ? "read \(at)" : !who.isEmpty ? "read by \(who)" : ""
    }
    /// When it was read: 21:13 today, else with its date ("" not known).
    public static func time(_ ms: Int64, now: Date = Date(), timeZone: TimeZone = .current) -> String {
        guard ms > 0 else { return "" }
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = timeZone
        let d = Date(timeIntervalSince1970: Double(ms) / 1000)
        let f = DateFormatter()
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = timeZone
        f.dateFormat = cal.isDate(d, inSameDayAs: now) ? "HH:mm" : "MMM d HH:mm"
        return f.string(from: d)
    }
    public static func subWho(_ name: String) -> String { name.isEmpty ? "Sub-agent" : "Sub-agent: \(name)" }
}

/// Whether a picture is what the agent saw.
public enum MediaStanding: String, Sendable, Hashable {
    /// It came with the call's result.
    case seen
    /// The file as it is now, asked for because nothing better is known.
    case now
    /// A path alone was reported: no picture.
    case path

    public var words: String {
        switch self {
        case .seen: return MediaWords.seen
        case .now: return MediaWords.now
        case .path: return MediaWords.path
        }
    }
}

/// One image of a conversation, or a read that named one.
public struct MediaItem: Sendable, Hashable, Identifiable {
    /// Unique among a gallery's: the session (another's), the call and the image's place in it.
    public var id: String
    /// The call's item, and the transcript's row it is in (the outermost item).
    public var call: String
    public var row: String
    /// nil: a path alone was reported.
    public var image: ToolImage?
    public var path: String
    /// The path as a caption says it.
    public var name: String
    public var standing: MediaStanding
    /// Who read it, and whether a sub-agent did.
    public var who: String
    public var sub: Bool
    /// Unix ms (0: not known).
    public var at: Int64
    /// The sub-agent's own session it is from ("" this one).
    public var from: String
    /// Its place among the call's.
    var index: Int
    /// The tile its path says it is in, where the session has several ("" it
    /// has one, or the path doesn't say); `name` is then the path in it.
    public var tile = ""
}

/// A call's images (one call, as its card shows them).
public struct CallImage: Sendable, Hashable {
    public var index: Int
    public var image: ToolImage?
    public var path: String
    public var name: String
    public var standing: MediaStanding
    public var tile = ""
}

public enum Media {
    static func isImageFile(_ p: String) -> Bool {
        let l = p.lowercased()
        return [".png", ".jpg", ".jpeg", ".gif", ".webp"].contains { l.hasSuffix($0) }
    }

    /// The image file a finished read named when no picture came with it.
    public static func path(of t: ToolCall) -> String {
        guard t.kind == .read, t.status == .completed, t.images.isEmpty, t.otherImages == 0 else { return "" }
        return named(t).first(where: isImageFile) ?? ""
    }

    private static func named(_ t: ToolCall) -> [String] {
        let a = t.rawInput
        let one = [t.locations.first?.path, a?["file_path"]?.string, a?["path"]?.string, a?["filePath"]?.string, a?["abs_path"]?.string]
        return (one + t.locations.map(\.path) + t.diffs.map(\.path)).compactMap { $0 }
    }

    /// How a call's image is called: the file its arguments or location name.
    static func name(of t: ToolCall) -> String {
        let a = t.rawInput
        let named = [a?["file_path"]?.string, a?["path"]?.string, a?["filePath"]?.string, t.locations.first?.path]
        return (named + [t.label, t.title, t.name]).compactMap { $0 }.first { !$0.isEmpty } ?? "image"
    }

    /// What one call showed: its pictures, or the image file it named alone.
    /// `tiles`: the session's where it has several — of the paths the call
    /// names its file by, the one that says its tile is taken.
    public static func images(of t: ToolCall, tile: String = "", tiles: [String] = []) -> [CallImage] {
        func call(_ i: Int, _ image: ToolImage?, _ path: String, _ standing: MediaStanding) -> CallImage {
            guard tiles.count > 1 else { return CallImage(index: i, image: image, path: path, name: shortName(path, tile: tile), standing: standing) }
            let said = ([path] + named(t).filter(isImageFile)).first { TileFile.find($0, tiles: tiles) != nil } ?? path
            let at = TileFile.find(said, tiles: tiles)
            return CallImage(index: i, image: image, path: said, name: at?.path ?? shortName(said, tile: ""), standing: standing, tile: at?.tile ?? "")
        }
        if !t.images.isEmpty {
            let n = name(of: t)
            return t.images.enumerated().map { call($0, $1, n, .seen) }
        }
        let p = path(of: t)
        return p.isEmpty ? [] : [call(0, nil, p, .path)]
    }

    /// The call showed the agent a picture (drawn here or not), or named an image file it read.
    public static func shows(_ t: ToolCall) -> Bool { !t.images.isEmpty || t.otherImages > 0 || !path(of: t).isEmpty }

    /// What a call's line says of its pictures: one's size, or how many.
    public static func sizeWords(_ t: ToolCall) -> String { t.images.count > 1 ? "\(t.images.count) images" : t.images.first?.sizeText ?? "" }

    /// A path as a caption says it: relative to the tile when it lies there, else its last three parts.
    public static func shortName(_ path: String, tile: String) -> String {
        let rel = tileFile(path, tile: tile)
        if !rel.isEmpty { return rel }
        let parts = path.split(separator: "/")
        return parts.count > 3 ? "…/" + parts.suffix(3).joined(separator: "/") : path
    }

    /// A path an agent of a tile named, relative to the tile's directory; ""
    /// when it does not lie there as far as the text says. Never a path that
    /// climbs, or a hidden file's.
    public static func tileFile(_ path: String, tile: String) -> String {
        let t = tile.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard !path.isEmpty, !t.isEmpty else { return "" }
        var rel = path
        if path.hasPrefix("/") || path.hasPrefix("~") {
            guard let r = path.range(of: "/\(t)/", options: .backwards) else { return "" }
            rel = String(path[r.upperBound...])
        }
        while rel.hasPrefix("./") { rel.removeFirst(2) }
        let parts = rel.split(separator: "/", omittingEmptySubsequences: false)
        return !rel.isEmpty && parts.allSatisfy { !$0.isEmpty && !$0.hasPrefix(".") } ? rel : ""
    }

    /// The images of a transcript's items, oldest first, nested ones too.
    /// `who` reads at the top; `sub`: all of it is a sub-agent's, of the
    /// session `from`. `tiles`: the session's, where it has several.
    public static func items(_ items: [TranscriptItem], who: String = "", sub: Bool = false, from: String = "", tile: String = "",
                             tiles: [String] = []) -> [MediaItem] {
        var out: [MediaItem] = []
        func go(_ list: [TranscriptItem], _ row: String, _ who: String, _ sub: Bool) {
            for case .tool(let t) in list {
                let row = row.isEmpty ? t.id : row
                for x in images(of: t, tile: tile, tiles: tiles) {
                    out.append(MediaItem(id: (from.isEmpty ? "" : from + "/") + "\(t.id):\(x.index)", call: t.id, row: row, image: x.image, path: x.path, name: x.name,
                                         standing: x.standing, who: who, sub: sub, at: t.startedAt, from: from, index: x.index, tile: x.tile))
                }
                if !t.children.isEmpty { go(t.children, row, MediaWords.subWho(firstWords(t)), true) }
            }
        }
        go(items, "", who, sub)
        return out
    }

    private static func firstWords(_ t: ToolCall) -> String {
        let s = [t.rawInput?["description"]?.string ?? "", t.label, t.title].first { !$0.isEmpty } ?? ""
        let line = String(s.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false).first ?? "")
        return line.count > 60 ? String(line.prefix(59)) + "…" : line
    }

    /// The sub-agents of these items that are sessions of their own (D345): their id and label.
    public static func children(_ items: [TranscriptItem]) -> [(id: String, label: String)] {
        var out: [(String, String)] = []
        for it in items {
            let d: SubagentInfo?
            switch it {
            case .tool(let t): d = t.sub
            case .subagent(let c): d = c.sub
            default: d = nil
            }
            guard let d, !d.id.isEmpty, !out.contains(where: { $0.0 == d.id }) else { continue }
            out.append((d.id, SubagentView(d).title))
        }
        return out
    }
}

/// The items a screen has seen, by id: one the person may be looking at
/// stays when the page of the log it came from is unloaded. Of those not in
/// the transcript, which the shelf alone holds, the oldest go past `max`
/// bytes of pictures; what the transcript holds isn't counted, nor one that
/// is a reference (xbind has its bytes).
public struct MediaShelf: Sendable {
    private struct Held: Sendable {
        var it: MediaItem
        var live: Bool
        var n: Int
    }

    private let max: Int
    private var held: [String: Held] = [:]
    private var n = 0
    /// Newest first.
    public private(set) var items: [MediaItem] = []

    public init(max: Int = 64 << 20) { self.max = max }

    /// Takes items; `live`: they are what the transcript holds now (its
    /// earlier ones are then only kept). True when the shelf changed.
    @discardableResult
    public mutating func put(_ list: [MediaItem], live: Bool = false) -> Bool {
        var moved = false
        if live { for k in held.keys { held[k]!.live = false } }
        for it in list {
            if var e = held[it.id] {
                if live { e.live = true }
                if e.it != it { e.it = it; moved = true }
                held[it.id] = e
            } else {
                held[it.id] = Held(it: it, live: live, n: n)
                n += 1
                moved = true
            }
        }
        var size = held.values.reduce(0) { $1.live ? $0 : $0 + Self.weight($1.it) }
        if size > max {
            for e in held.values.sorted(by: Self.before) {
                if size <= max { break }
                if e.live || Self.weight(e.it) == 0 { continue }
                held[e.it.id] = nil
                size -= Self.weight(e.it)
                moved = true
            }
        }
        if moved { items = held.values.sorted { Self.before($1, $0) }.map(\.it) }
        return moved
    }

    /// Everything, this agent's and its sub-agents'.
    public var counts: (all: Int, own: Int, sub: Int) {
        let sub = items.count { $0.sub }
        return (items.count, items.count - sub, sub)
    }

    private static func weight(_ it: MediaItem) -> Int { it.image?.held?.count ?? 0 }

    /// Oldest first: by time; two at one moment, or without one, by their
    /// place in the conversation, else as they came.
    private static func before(_ x: Held, _ y: Held) -> Bool {
        let a = x.it, b = y.it
        if a.at > 0, b.at > 0, a.at != b.at { return a.at < b.at }
        if a.from == b.from {
            if a.call == b.call { return a.index < b.index }
            if let i = seq(a.call), let j = seq(b.call), i != j { return i < j }
        }
        return x.n < y.n
    }

    /// The seq a call's item is named by ("tool12").
    private static func seq(_ id: String) -> Int? { id.hasPrefix("tool") ? Int(id.dropFirst(4)) : nil }
}
