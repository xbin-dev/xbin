import Foundation

// "Add tiles" (docs/protocol/agents.md §Sessions on several tiles): the
// list a session's further tiles are ticked in, as `GET
// /api/xbin/term/sessions/tiles?cwd=` answers it — the tiles the person may
// know, neighbours first, whether a session of theirs may have each, what
// it is to the tile they start from, and the set they had last. The app
// draws what comes out; what is ticked goes with the start.

/// One tile of the list.
public struct TilePickRow: Equatable, Sendable, Identifiable {
    public var tile: String
    /// Its title.
    public var name: String
    /// A session of this person's may have it; else `why`.
    public var can: Bool
    public var why: String
    /// It calls the tile one starts from; that one calls it.
    public var calls: Bool
    public var calledBy: Bool
    /// In the same folder.
    public var near: Bool
    /// Who else can edit it.
    public var others: [String]
    public var trusted: Bool
    public var id: String { tile }

    public init(tile: String, name: String = "", can: Bool = true, why: String = "", calls: Bool = false, calledBy: Bool = false,
                near: Bool = false, others: [String] = [], trusted: Bool = false) {
        self.tile = tile; self.name = name.isEmpty ? SessionTiles.base(tile) : name; self.can = can; self.why = why
        self.calls = calls; self.calledBy = calledBy; self.near = near; self.others = others; self.trusted = trusted
    }

    /// What it is to the tile one starts from (the web's words; "" nothing).
    public var relation: String { calls && calledBy ? "both ways" : calls ? "calls it" : calledBy ? "called by it" : "" }
    /// Who else can edit it, as short as a row takes it: "bob", "bob +2".
    public var othersWord: String { others.count > 1 ? "\(others[0]) +\(others.count - 1)" : others.first ?? "" }
}

/// The list as xbind answers it.
public struct TilePickList: Equatable, Sendable {
    public var rows: [TilePickRow]
    /// The set of the last session on several tiles that started here.
    public var last: [String]

    public init(rows: [TilePickRow] = [], last: [String] = []) { self.rows = rows; self.last = last }

    public static func path(_ cwd: String) -> String { "/api/xbin/term/sessions/tiles?cwd=" + TermDirectory.encodeComponent(cwd) }

    /// nil: not such a list. A row without a tile is left out, a wrong type reads as absent.
    public static func decode(_ data: Data) -> TilePickList? {
        guard let o = try? JSONSerialization.jsonObject(with: data) as? [String: Any], let list = o["tiles"] as? [Any] else { return nil }
        let rows = list.compactMap { v -> TilePickRow? in
            guard let r = v as? [String: Any], let tile = r["tile"] as? String, !tile.isEmpty else { return nil }
            func yes(_ k: String) -> Bool { r[k] as? Bool == true }
            return TilePickRow(tile: tile, name: r["name"] as? String ?? "", can: yes("can"), why: r["why"] as? String ?? "",
                               calls: yes("calls"), calledBy: yes("calledBy"), near: yes("near"),
                               others: r["others"] as? [String] ?? [], trusted: yes("trusted"))
        }
        return TilePickList(rows: rows, last: o["last"] as? [String] ?? [])
    }
}

/// The list while tiles are ticked in it.
public struct TilePick: Equatable, Sendable {
    /// The tile the session starts in: always in the set, not in the list.
    public let first: String
    /// Tiles a running session has already: ticked, and they stay.
    public let has: Set<String>
    public private(set) var list: TilePickList
    /// What is ticked beside `first`, in the order it was.
    public private(set) var picked: [String]
    public var search = ""
    /// What was ticked when the list opened: it leads.
    private var lead: [String] = []

    /// One press for a whole group.
    public struct Group: Equatable, Sendable, Identifiable {
        public enum Kind: String, Sendable, CaseIterable { case last, calls, calledBy, near }
        public var kind: Kind
        public var tiles: [String]
        /// Every one of them is ticked: the press takes them out again.
        public var on: Bool
        public var id: String { kind.rawValue }
        public var words: String {
            switch kind {
            case .last: return "Last time"
            case .calls: return "Calls it"
            case .calledBy: return "It calls"
            case .near: return "Same folder"
            }
        }
    }

    public init(first: String, has: [String] = [], picked: [String] = [], list: TilePickList = TilePickList()) {
        self.first = first
        self.has = Set(has)
        self.list = list
        self.picked = []
        for t in has + picked where t != first && !self.picked.contains(t) { self.picked.append(t) }
        lead = self.picked
    }

    /// The list opens: no search, what is ticked on top.
    public mutating func opened() { search = ""; lead = picked }

    /// xbind's answer: what was ticked stays, but for what can't be added now.
    public mutating func take(_ l: TilePickList) {
        list = l
        let no = Set(l.rows.filter { !$0.can }.map(\.tile))
        picked.removeAll { !has.contains($0) && no.contains($0) }
    }

    /// The set it comes to.
    public var tiles: SessionTiles { SessionTiles(first, picked) }
    /// What it adds to the ones the session has.
    public var added: [String] { picked.filter { !has.contains($0) } }
    public var room: Int { SessionTiles.most - 1 - picked.count }

    public func isPicked(_ tile: String) -> Bool { picked.contains(tile) }

    /// Whether a press on the row does something: it may be added while there is room, or taken out.
    public func isOpen(_ r: TilePickRow) -> Bool { !has.contains(r.tile) && (isPicked(r.tile) || (r.can && room > 0)) }

    /// Why a row stands grey ("" it doesn't).
    public func why(_ r: TilePickRow) -> String {
        if has.contains(r.tile) || isPicked(r.tile) { return "" }
        if !r.can { return r.why }
        return room > 0 ? "" : "\(SessionTiles.most) tiles at most"
    }

    public mutating func toggle(_ tile: String) {
        guard let r = rows.first(where: { $0.tile == tile }), isOpen(r) else { return }
        if let i = picked.firstIndex(of: tile) { picked.remove(at: i) } else { picked.append(tile) }
    }

    public mutating func drop(_ tile: String) { if !has.contains(tile) { picked.removeAll { $0 == tile } } }

    private var open: Set<String> { Set(list.rows.filter(\.can).map(\.tile)) }

    /// Every row there is: what was ticked as the list opened — one xbind
    /// doesn't list any more has a row all the same, to be taken out by —
    /// then xbind's order: neighbours first.
    private var rows: [TilePickRow] {
        let known = Dictionary(list.rows.map { ($0.tile, $0) }, uniquingKeysWith: { a, _ in a })
        let top = lead.map { known[$0] ?? TilePickRow(tile: $0, can: false, why: "not listed any more") }
        return top + list.rows.filter { $0.tile != first && !lead.contains($0.tile) }
    }

    /// The groups there are: only of tiles that may be added.
    public var groups: [Group] {
        let open = open
        return Group.Kind.allCases.compactMap { k in
            let all: [String]
            switch k {
            case .last: all = list.last
            case .calls: all = list.rows.filter(\.calls).map(\.tile)
            case .calledBy: all = list.rows.filter(\.calledBy).map(\.tile)
            case .near: all = list.rows.filter(\.near).map(\.tile)
            }
            let tiles = all.filter { $0 != first && open.contains($0) && !has.contains($0) }
            return tiles.isEmpty ? nil : Group(kind: k, tiles: tiles, on: tiles.allSatisfy(isPicked))
        }
    }

    /// A group's press: all of it in (as many as there is room for), or — all in already — out.
    public mutating func toggle(_ g: Group) {
        if g.on {
            picked.removeAll { g.tiles.contains($0) }
        } else {
            for t in g.tiles where !isPicked(t) && room > 0 { picked.append(t) }
        }
    }

    /// The rows the search leaves.
    public var shown: [TilePickRow] {
        let words = search.lowercased().split(separator: " ")
        let rows = rows
        return words.isEmpty ? rows : rows.filter { r in
            let text = ([r.name, r.tile, r.relation] + r.others).joined(separator: " ").lowercased()
            return words.allSatisfy { text.contains($0) }
        }
    }
}
