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

    /// The tiles still ticked, in the request's order.
    public static func left(_ rows: [Tile], without: Set<String>, continuing: Bool = false) -> [String] {
        rows.filter { !(ticks($0, continuing: continuing) && without.contains($0.tile)) }.map(\.tile)
    }

    /// How many characters of the brief say again what the rows say: its
    /// lines of why each tile is needed ("- apps/a: why"). They aren't text
    /// that waits to be read (the web's saidInRows).
    public static func saidInRows(_ r: DelegateRequest, brief: String) -> Int {
        let goesOn = StartWords.contOf(r.session) != nil
        let said = Set(tiles(r).filter { !$0.reason.isEmpty && !($0.has && goesOn) }.map { "- \($0.tile): \($0.reason)" })
        guard !said.isEmpty else { return 0 }
        return brief.components(separatedBy: "\n").reduce(0) { said.contains($1) ? $0 + $1.unicodeScalars.count + 1 : $0 }
    }

    /// The rows as the sheet lists them: of a session it goes on in, what it
    /// is given comes first.
    public static func order(_ rows: [Tile], adds: [String], continuing: Bool) -> [Tile] {
        continuing ? rows.filter { adds.contains($0.tile) } + rows.filter { !adds.contains($0.tile) } : rows
    }

    /// A row's facts, each an element of its own.
    public static func facts(_ t: Tile, adds: [String] = [], continuing: Bool = false) -> [String] {
        [continuing && adds.contains(t.tile) ? "new to it" : !continuing && t.first ? "starts here" : "", t.new ? "made by this plan" : "",
         othersCan(t.others), t.agents > 1 ? "\(t.agents) agents work there now" : t.agents == 1 ? "an agent works there now" : ""].filter { !$0.isEmpty }
    }

    /// "bob can change it", "bob and 2 more can change it" ("" nobody).
    static func othersCan(_ o: [String]) -> String { o.isEmpty ? "" : "\(o[0])\(o.count > 1 ? " and \(o.count - 1) more" : "") can change it" }

    /// …everyone of them, and whether its person trusts it: what VoiceOver says for it (the web's tooltip).
    public static func othersSpoken(_ t: Tile) -> String { t.others.isEmpty ? "" : "\(names(t.others)) can change it\(t.trusted ? ", you trust it" : "")" }

    /// "bob", "bob and ann", "bob, ann and eve".
    static func names(_ xs: [String]) -> String { xs.count < 2 ? xs.joined() : "\(xs.dropLast().joined(separator: ", ")) and \(xs[xs.count - 1])" }

    /// "6 tiles".
    public static func count(_ n: Int) -> String { n == 1 ? "1 tile" : "\(n) tiles" }
    private static func more(_ n: Int) -> String { "\(n) more tile\(n == 1 ? "" : "s")" }

    /// How many tiles a request is about (1: not several): xbind's own list, or the preview's.
    static func on(_ r: DelegateRequest) -> Int { r.tiles.count > 1 ? r.tiles.count : max(1, tiles(r).count) }

    /// What a continue gives the session it goes on in; none for a new start.
    public static func adds(_ r: DelegateRequest) -> [String] { cont(r)?.adds ?? [] }
    private static func cont(_ r: DelegateRequest) -> (has: Int, adds: [String])? {
        guard r.kind == .session, let c = StartWords.contOf(r.session) else { return nil }
        return (c["tiles"]?.arrayValue?.count ?? 0, (c["adds"]?.arrayValue ?? []).compactMap(\.stringValue))
    }

    /// A request's title as a row of Needs you says it (nil: it is about one tile).
    static func title(_ r: DelegateRequest) -> String? {
        guard on(r) > 1 else { return nil }
        if r.kind == .message { return "Send a message to \(DelegationWords.messageAgent(r)) on \(count(on(r)))" }
        guard r.kind == .session else { return nil }
        let c = cont(r), more = c?.adds.count ?? 0
        return more > 0 ? "Give an agent \(Self.more(more))" : "\(c != nil || r.isResume ? "Continue" : "Start") an agent on \(count(on(r)))"
    }

    /// The sheet's heading (nil: about one tile). `left`: how many tiles are
    /// ticked; `continuing`: it goes on in the session the start offers.
    public static func heading(_ r: DelegateRequest, left: Int? = nil, continuing: Bool? = nil) -> ApprovalHeading? {
        guard on(r) > 1 else { return nil }
        let n = left ?? on(r)
        if r.kind == .message { return ApprovalHeading(before: "Send this message to the \(DelegationWords.messageAgent(r)) session on ", strong: count(n), after: "?") }
        guard r.kind == .session else { return nil }
        let c = continuing == false ? nil : cont(r), adds = c.map { n - $0.has } ?? 0
        if adds > 0 { return ApprovalHeading(before: "Give this agent ", strong: more(adds), after: "?") }
        if r.state == .failed, r.failureRetry { return ApprovalHeading(before: "Try again to start an agent on ", strong: count(n), after: "?") }
        return ApprovalHeading(before: c != nil || r.isResume ? "Continue the agent on " : "Start an agent on ", strong: count(n), after: "?")
    }

    /// What a start on several is called, as its row says beside how many ("" none).
    static func named(_ r: DelegateRequest) -> String { r.kind == .session && on(r) > 1 ? r.session["name"]?.stringValue ?? "" : "" }

    /// xbin's own line after the brief, about the tiles left out ("" none).
    public static func leftOut(_ r: DelegateRequest) -> String { r.session["leftOut"]?["line"]?.stringValue ?? "" }

    /// The sheet's words around the rows.
    public static let legend = "Tiles"
    public static let unseen = "Scroll to the last tile to allow it"
    public static let reading = "Reading it again"
    /// …where that failed: the press that asks again (the app's own; the web puts the tick back).
    public static let unread = "It couldn't be read for these tiles. Try again"
    /// …of a plan's Apply, while a ticked line's tiles were not all on screen.
    public static let unseenPlan = "Scroll to the last tile to apply it"
    public static let addsLine = "and, from xbin:"
    static let acts = "Edits files and runs commands in all of these tiles"
    static let calls = "It can call the tile APIs these tiles are granted"

    /// An approve's or a Try again's body for a start on several: the word,
    /// and the tiles still ticked where some are not.
    public static func body(_ body: JSONValue, left: [String], of rows: [Tile]) -> JSONValue {
        guard var o = body.objectValue else { return body }
        var says = o["knows"]?.arrayValue ?? []
        if !says.contains(.string(knows)) { says.append(.string(knows)) }
        o["knows"] = .array(says)
        if left.count < rows.count { o["tiles"] = .array(left.map { .string($0) }) }
        return .object(o)
    }

    /// The tiles a plan's chosen lines start an agent on, a key a line and
    /// tile: its Apply waits until each was on screen, as a start's does.
    public static func planKeys(_ c: AdminChangeSet, _ lines: [Int]) -> [String] {
        c.items.filter { lines.contains($0.n) && $0.kind == "agent.start" }.flatMap { it in tiles(start: it.start).map { planKey(it.n, $0.tile) } }
    }
    public static func planKey(_ line: Int, _ tile: String) -> String { "\(line) \(tile)" }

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
            home ? (TilesHomeQuestion.Words.fresh, TilesHomeQuestion.Words.freshLine()) : ("Start without my sign-in", "It starts signed out, or on the workspace's model")
        }
    }

    /// The sheet asks which home the session gets (the web's asksHome). One
    /// it goes on in has its home, and asks only where it is given a tile
    /// more and is on the person's own: a fresh one stays fresh.
    public static func asksHome(_ r: DelegateRequest, continuing: Bool) -> Bool {
        guard continuing, let c = StartWords.contOf(r.session) else { return true }
        return !adds(r).isEmpty && c["home"]?.stringValue != "fresh"
    }

    /// The start's question, as picked; nil: nobody else can change its
    /// tiles, or its person trusts them.
    public static func trust(_ r: DelegateRequest) -> Trust? {
        guard r.kind == .session, on(r) > 1 else { return nil }
        let names = Dictionary(tiles(r).map { ($0.tile, $0.name) }, uniquingKeysWith: { a, _ in a })
        func of(_ q: JSONValue?) -> TilesHomeQuestion? {
            guard let q, q.objectValue != nil else { return nil }
            let each = q["tiles"]?.arrayValue ?? [q]
            return TilesHomeQuestion(each.compactMap { t in
                guard let tile = t["tile"]?.stringValue, var one = TileHomeQuestion(trust: t, tile: tile) else { return nil }
                if one.name.isEmpty { one.name = names[tile] ?? "" } // (as its row says it)
                return one
            })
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
