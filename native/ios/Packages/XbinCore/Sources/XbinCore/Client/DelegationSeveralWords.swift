import Foundation

// A tile agent's start on several tiles, as its person approves it
// (docs/protocol/delegation.md §A start on several tiles): one sheet, a row
// for each tile — why it is needed, who else can change it, whether another
// agent works on it now — with a tick each. The rules it keeps:
//
//   - the tile it starts in stays, and so does what a session it continues
//     has already; every other tick may be taken away, and the start is then
//     read again for the tiles that are left (``DelegateRoute/request(_:tiles:)``)
//     before it can be allowed;
//   - it is allowed only once every row has been on screen, and only here:
//     never from a row of Needs you, never from a notification;
//   - the approval says so (`knows: ["tiles"]`) and names the tiles left —
//     xbind starts nothing for one that doesn't.

public enum SeveralWords {
    /// The word an approve, a Try again and a plan's apply say: every tile of the start was drawn, a row each.
    public static let knows = "tiles"

    /// One tile of the start, as xbind previews it.
    public struct Tile: Sendable, Equatable, Identifiable {
        public var tile: String
        public var name: String
        /// Why it is needed: the agent's own words ("" none) — quoted, unchecked.
        public var reason: String
        /// The person's own level on it.
        public var level: String
        /// Who else can change its code.
        public var others: [String]
        /// Its person trusts it all the same.
        public var trusted: Bool
        /// Coding agents at work on it now.
        public var agents: Int
        /// The session starts there.
        public var first: Bool
        /// The session it continues has it already.
        public var has: Bool
        /// An earlier line of its plan makes it.
        public var new: Bool
        public var id: String { tile }
    }

    /// A start read again for `tiles` of its tiles: xbind draws its preview
    /// for them; the request itself still asks for all.
    public static func drawn(_ r: DelegateRequest, for tiles: [String]) -> DelegateRequest {
        var out = r
        out.tiles = tiles.count > 1 ? tiles : []
        return out
    }

    /// The rows of a start request's sheet; none for a start on one tile.
    public static func tiles(_ r: DelegateRequest) -> [Tile] { r.kind == .session ? tiles(start: r.session) : [] }

    /// …of a start as xbind describes it: a request's `preview.session`, a plan line's `start`.
    public static func tiles(start: JSONValue?) -> [Tile] {
        let rows = (start?["tiles"]?.arrayValue ?? []).compactMap { t -> Tile? in
            guard let path = t["tile"]?.stringValue, !path.isEmpty else { return nil }
            let name = t["name"]?.stringValue ?? ""
            return Tile(tile: path, name: name.isEmpty ? DelegationWords.lastOf(path) : name, reason: t["reason"]?.stringValue ?? "",
                        level: t["level"]?.stringValue ?? "", others: (t["others"]?.arrayValue ?? []).compactMap(\.stringValue),
                        trusted: t["trusted"]?.boolValue == true, agents: Int(t["working"]?.intValue ?? 0),
                        first: t["first"]?.boolValue == true, has: t["has"]?.boolValue == true, new: t["new"]?.boolValue == true)
        }
        return rows.count > 1 ? rows : []
    }

    /// Whether a row has a tick: not the tile it starts in, nor one the
    /// session it continues has (`continuing`: a new one instead has none yet).
    public static func ticks(_ t: Tile, continuing: Bool) -> Bool { !t.first && !(t.has && continuing) }

    /// The tiles still ticked, in the rows' order.
    public static func left(_ rows: [Tile], without: Set<String>, continuing: Bool = false) -> [String] {
        rows.filter { !(ticks($0, continuing: continuing) && without.contains($0.tile)) }.map(\.tile)
    }

    /// A row's facts, each an element of its own.
    public static func facts(_ t: Tile, continuing: Bool = false) -> [String] {
        [t.first ? "starts here" : t.has && continuing ? "it has it already" : "", t.new ? "this plan makes it" : "",
         t.agents > 0 ? (t.agents == 1 ? "another agent works on it" : "\(t.agents) other agents work on it") : "",
         t.others.isEmpty ? "" : "\(names(t.others)) can change it\(t.trusted ? ", and you trust it" : "")"].filter { !$0.isEmpty }
    }

    /// "bob", "bob and ann", "bob, ann and eve": everyone, never cut.
    static func names(_ xs: [String]) -> String { xs.count < 2 ? xs.joined() : "\(xs.dropLast().joined(separator: ", ")) and \(xs[xs.count - 1])" }

    /// "6 tiles".
    public static func count(_ n: Int) -> String { n == 1 ? "1 tile" : "\(n) tiles" }

    /// The tiles of a request, all of them ("" one): xbind's own list, or the preview's.
    static func on(_ r: DelegateRequest) -> Int { max(r.tiles.count, tiles(r).count) }

    /// What a continue adds to the session it goes to; none for a new start.
    public static func adds(_ r: DelegateRequest) -> [String] {
        guard let c = StartWords.contOf(r.session) else { return [] }
        return (c["adds"]?.arrayValue ?? []).compactMap(\.stringValue)
    }

    /// A start's title as a row of Needs you says it (nil: on one tile).
    static func title(_ r: DelegateRequest) -> String? {
        guard on(r) > 1 else { return nil }
        let more = adds(r).count
        return more > 0 ? "Give a tile agent \(count(more)) more" : r.isResume ? "Continue the tile agent on \(count(on(r)))" : "Start an agent on \(count(on(r)))"
    }

    /// The sheet's heading (nil: on one tile). `continuing`: the session the start offers is continued.
    static func heading(_ r: DelegateRequest, continuing: Bool = false, again: Bool = false) -> ApprovalHeading? {
        guard on(r) > 1 else { return nil }
        let n = count(on(r)), more = adds(r).count
        if continuing { return ApprovalHeading(before: "Continue the session on ", strong: n, after: more > 0 ? ", \(more) of them new?" : "?") }
        if again { return ApprovalHeading(before: "Try again to start an agent on ", strong: n, after: "?") }
        return ApprovalHeading(before: r.isResume ? "Continue the tile agent on " : "Start an agent on ", strong: n, after: "?")
    }

    /// Where a session is, for a sentence about it ("orders and 5 more"; nil: on one tile).
    static func place(_ tiles: [String]) -> String? {
        guard tiles.count > 1, let first = tiles[0].split(separator: "/").last else { return nil }
        return "\(first) and \(tiles.count - 1) more"
    }

    /// xbin's own line after the brief, about the tiles left out ("" none).
    public static func leftOut(_ r: DelegateRequest) -> String { r.session["leftOut"]?["line"]?.stringValue ?? "" }

    /// The label over the rows, and what holds Allow back until each was seen.
    public static let group = "Tiles it may change"
    public static let unseen = "Scroll through all of the tiles to allow it"
    public static let reading = "Reading it again for the tiles that are left"

    /// An approve's or a Try again's body for a start on several: the word,
    /// and the tiles still ticked — said also where every one is.
    public static func body(_ body: JSONValue, left: [String]) -> JSONValue {
        guard var o = body.objectValue else { return body }
        var says = o["knows"]?.arrayValue ?? []
        if !says.contains(.string(knows)) { says.append(.string(knows)) }
        o["knows"] = .array(says)
        o["tiles"] = .array(left.map { .string($0) })
        return .object(o)
    }

    // MARK: Which home, and whose code

    /// What a start asks about the code of its tiles that others can change.
    public struct Trust: Sendable, Equatable {
        /// Each tile that needs an answer.
        public var question: TilesHomeQuestion
        /// It is the Home line's (the home follows the answer); else only
        /// the saved sign-in waits for it.
        public var home: Bool

        /// "Others can change shop, stock and leads".
        public var line: String { "Others can change \(names(question.tiles.map { $0.name.isEmpty ? $0.tile : $0.name }))" }
        /// The two answers, the first one ready.
        public var fresh: (label: String, line: String) {
            home ? (TilesHomeQuestion.Words.fresh, "Nothing from your home is visible to these tiles") : ("Start without my sign-in", "It starts signed out, or on the workspace's model")
        }
    }

    /// The start's question, as picked; nil: nobody else can change its
    /// tiles, or its person trusts them.
    public static func trust(_ r: DelegateRequest) -> Trust? {
        guard r.kind == .session, on(r) > 1 else { return nil }
        func of(_ q: JSONValue?) -> TilesHomeQuestion? {
            guard let q, q.objectValue != nil else { return nil }
            let each = q["tiles"]?.arrayValue ?? [q]
            return TilesHomeQuestion(each.compactMap { t in t["tile"]?.stringValue.flatMap { TileHomeQuestion(trust: t, tile: $0) } })
        }
        if let q = of(RowWords.homeQuestion(r)) { return Trust(question: q, home: true) }
        return of(r.session["signInTrust"]).map { Trust(question: $0, home: false) }
    }

    /// The answer in the approval's body (the web's homeBody): the home the
    /// person chose — or, where only the sign-in waits for it, their trust —
    /// and, trusting, the questions this sheet showed: each tile as it stood.
    public static func answer(_ body: JSONValue, _ t: Trust?, trusted: Bool) -> JSONValue {
        guard let t, var o = body.objectValue else { return body }
        if t.home { o["home"] = trusted ? "trust" : "fresh" } else if trusted { o["trust"] = true }
        if trusted {
            o["shown"] = .string(TilesHomeQuestion.shown)
            var seen = o["seen"]?.objectValue ?? [:]
            seen["trust"] = .array(t.question.tiles.map { .string($0.basis) })
            o["seen"] = .object(seen)
        }
        return .object(o)
    }
}
