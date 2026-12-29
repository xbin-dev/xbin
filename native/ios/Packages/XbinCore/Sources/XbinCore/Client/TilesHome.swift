import Foundation

// Which home a session on several tiles gets (docs/protocol/signins.md §Your
// home on a tile that isn't only yours). It is the person's own where each
// of its tiles is theirs alone or trusted, else the first tile's fresh home.
// The app asks before such a session starts, once for all of them: it reads
// each tile's question (`GET /agent/signins/home?tile=`), and the answer is
// each one's answer (`PUT` the same), as if it had been asked there. A
// session on one tile starts as it always did, on the fresh home where
// nobody was asked.

/// One tile's question: who can change its code.
public struct TileHomeQuestion: Sendable, Equatable, Identifiable {
    public var tile: String
    public var name: String
    /// What the answer is bound to: the tile as it stands.
    public var basis: String
    /// Its owner, in words ("you" where it is the person's own).
    public var owner: String
    /// Who else can change its code; who could before.
    public var editors: [String]
    public var past: [String]
    /// false: this workspace lets nobody trust a tile (`forbidden`: why).
    public var allowed: Bool
    public var forbidden: String
    /// Who else can change it, everyone of them, each once: the owner where
    /// that isn't the person, then the others, then who could before (the
    /// web's whoCan).
    var can: [Can] = []
    struct Can: Sendable, Equatable {
        var who: String
        /// The way in, where it isn't their own ("org ops").
        var via = ""
        var was = ""
    }
    public var id: String { tile }

    /// `trust`: xbind's question; nil: not one.
    public init?(trust t: JSONValue?, tile: String) {
        guard let t, t.objectValue != nil, let basis = t["basis"]?.stringValue, !basis.isEmpty else { return nil }
        self.tile = tile
        self.basis = basis
        name = t["name"]?.stringValue ?? ""
        let names = t["names"]?.objectValue ?? [:]
        func beside(_ id: String, _ name: String?) -> String { name.map { $0.isEmpty || $0 == id ? id : "\(id) (\($0))" } ?? id }
        func list(_ k: String) -> [String] { (t[k]?.arrayValue ?? []).compactMap(\.stringValue) }
        let who = t["owner"]?.stringValue ?? "", whoName = t["ownerName"]?.stringValue
        switch t["ownerKind"]?.stringValue ?? "" {
        case "you": owner = "you"
        case "person": owner = beside(who, whoName)
        case "org": owner = "org \(beside(who, whoName))"
        default: owner = t["admin"]?.boolValue == true ? "the workspace (you administer it)" : "the workspace"
        }
        let through = t["through"]?.objectValue ?? [:]
        editors = list("editors").map { id in beside(id, names[id]?.stringValue) + (through[id]?.stringValue.map { " through \($0)" } ?? "") }
        let admins = Set(list("pastAdmins"))
        past = list("past").map { id in beside(id, names[id]?.stringValue) + (admins.contains(id) ? " (was a workspace admin)" : "") }
            + (t["pastMore"]?.boolValue == true || (t["pastMore"]?.intValue ?? 0) > 0 ? ["and others"] : [])
        let kind = t["ownerKind"]?.stringValue ?? ""
        func named(_ id: String) -> String { beside(id, names[id]?.stringValue) }
        can = (["person", "org"].contains(kind) ? [Can(who: owner)] : [])
            + list("editors").filter { kind != "person" || $0 != who }.map { Can(who: named($0), via: through[$0]?.stringValue ?? "") }
            + list("past").map { Can(who: named($0), was: admins.contains($0) ? " (was a workspace admin)" : " (before)") }
            + (past.count > list("past").count ? [Can(who: "others", was: " (before)")] : [])
        if can.isEmpty { can = [Can(who: "the workspace")] }
        allowed = t["allowed"]?.boolValue != false
        forbidden = t["forbidden"]?.stringValue ?? ""
    }

    /// The answer of `GET /agent/signins/home?tile=`: its question where the
    /// person has not answered for that tile, else nil.
    public static func of(_ answer: JSONValue?, tile: String) -> TileHomeQuestion? {
        guard answer?["home"]?["ask"]?.boolValue == true else { return nil }
        return TileHomeQuestion(trust: answer?["home"]?["trust"], tile: tile)
    }

    /// The person answered "a fresh home" for that tile: a session on it and
    /// others has one, and nobody is asked (the web's askSet).
    public static func settles(_ answer: JSONValue?) -> Bool {
        ["fresh", "copy"].contains(answer?["home"]?["mode"]?.stringValue ?? "") && answer?["home"]?["choice"]?.stringValue == "fresh"
    }

    /// Its facts, a row each.
    public var facts: [(label: String, people: [String])] {
        [("Owner", [owner]), ("Can change its code", editors), ("Could change it before", past)].filter { !$0.people.isEmpty }
    }
}

/// The question for all of a session's tiles that need one.
public struct TilesHomeQuestion: Sendable, Equatable, Identifiable {
    public enum Choice: String, Sendable { case fresh, trust }

    public var tiles: [TileHomeQuestion]
    public var id: String { tiles.map { "\($0.tile) \($0.basis)" }.joined(separator: "|") }
    /// The tiles are given to a running conversation in the person's own
    /// home, where its coding agent has its own copy of it.
    public var talk = false

    public init?(_ tiles: [TileHomeQuestion]) {
        guard !tiles.isEmpty else { return nil }
        self.tiles = tiles
    }

    /// One of the people who can change them, and what: each tile's name, or
    /// "all of them" where that is each of more than two.
    public struct Person: Sendable, Equatable, Identifiable {
        public var who: String
        public var what: [String]
        public var id: String { who }
    }

    /// Everybody who can change one of them, each once (the web's
    /// homePeopleWords): for a sheet that has a row for each tile already.
    public var people: [Person] {
        var order: [String] = [], on: [String: [(at: String, via: String)]] = [:]
        for t in tiles {
            for c in t.can {
                let who = c.who + c.was
                if on[who] == nil { order.append(who) }
                on[who, default: []].append((t.name.isEmpty ? t.tile : t.name, c.via))
            }
        }
        func through(_ via: String) -> String { via.isEmpty ? "" : " through \(via)" }
        return order.map { who in
            let all = on[who] ?? []
            if all.count == tiles.count, tiles.count > 2, all.allSatisfy({ $0.via == all[0].via }) { return Person(who: who, what: ["all of them" + through(all[0].via)]) }
            return Person(who: who, what: all.map { $0.at + through($0.via) })
        }
    }

    /// Why trusting isn't offered ("" it is).
    public var forbidden: String {
        guard let t = tiles.first(where: { !$0.allowed }) else { return "" }
        return "\(t.tile): \(t.forbidden.isEmpty ? "trusting a tile's source is switched off for this workspace" : t.forbidden)"
    }

    /// Somebody else can change one of them today.
    public var changeable: Bool { tiles.contains { !$0.editors.isEmpty || $0.owner != "you" && $0.past.isEmpty } }

    public static func request(_ tile: String) -> APIRequest { APIRequest("GET", "/api/xbin/agent/signins/home?tile=" + URLComponent.encode(tile)) }

    /// What `shown` says of a page that said trusting means the sign-in and the home.
    static let shown = "signin+home"

    /// One tile's part of the answer: trusting is for the tile as it was shown.
    public static func answer(_ t: TileHomeQuestion, _ c: Choice) -> APIRequest {
        var o: [String: JSONValue] = ["tile": .string(t.tile), "choice": .string(c.rawValue)]
        if c == .trust {
            o["basis"] = .string(t.basis)
            o["shown"] = .string(shown)
        }
        return .json("PUT", "/api/xbin/agent/signins/home", .object(o))
    }

    public enum Words {
        public static func title(_ n: Int) -> String { n == 1 ? "Which home for this session?" : "Which home for these tiles?" }
        private static func name(_ t: TileHomeQuestion?) -> String {
            guard let t else { return "this tile" }
            return t.name.isEmpty ? t.tile.split(separator: "/").last.map(String.init) ?? t.tile : t.name
        }
        /// `now`: somebody else can change one of them today, not only before.
        public static func intro(_ tiles: [TileHomeQuestion], now: Bool) -> String {
            let what = tiles.count == 1 ? "the code of \(name(tiles.first))" : "these tiles' code"
            return (now ? "Someone else can change \(what)." : "Someone else could change \(what) before.") + " What may it see of your home?"
        }
        public static let fresh = "Use a fresh home"
        public static func freshLine(talk: Bool = false) -> String {
            "Nothing from your home is visible to them" + (talk ? ". The agent starts anew and is told what was said" : "")
        }
        public static func trust(_ tiles: [TileHomeQuestion]) -> String { tiles.count == 1 ? "Trust \(name(tiles.first))" : "Trust these \(tiles.count) tiles" }
        public static func risk(_ n: Int) -> String { "\(n == 1 ? "Its" : "Their") code, and whoever can change it, can read and change your home (git identity, SSH keys, logins) and use your saved sign-in." }
        public static let changed = "A tile changed while you were deciding. Look again."
    }
}
