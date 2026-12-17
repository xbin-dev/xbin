import Foundation

// The app's own screens (D348; docs/protocol/workspace.md §Mobile screens):
// a person's mobile screens live in their `layout` pref, beside the web
// shell's screens, and the app writes them by these rules — each held by
// MobileLayoutTests against the same layouts hack/mobile-screens.test.mjs
// gives a v0.3.79 shell (the compat baseline) and internal/obs's legacy
// fixture:
//
// - Per-screen fields only: nothing of a mobile screen at the top level
//   (an old shell's save keeps only the keys it knows).
// - `mode: "mobile"`, `parked: true` (an old shell then lists it in no
//   tab), and never `active`.
// - Never a layout of mobile screens alone: the first one in a layout with
//   no web screen seeds the web "Home" first (the workspace default's
//   tiles), and `active` names a web screen.
// - Filed as `#mobile:<id>` in a folder's items, never `#screen:<id>`.
// - Placement in `tiles[].mobile` {i, span, rows}; `x/y/w/h` kept
//   canvas-valid; every other field of an entry kept. A tile without
//   `mobile` (added by a web shell or an older app) follows the ordered
//   ones at a default size; removing a tile from `tiles` removes its card.
//
// Every edit works on the stored JSON (read fresh), so what another client
// wrote — drafts, recents, the sidebar, a newer app's fields — stays.

/// What a placed card stands for now (D348, D351; the web's `cardKind`,
/// web/mobile-screens.js): its tile; switched off in the workspace
/// (`disabled` or `hidden`) — drawn as a static card that never loads its
/// code; or no longer in the workspace (deleted, or not readable by the
/// person) — drawn saying so. The screen keeps the card's place either way.
public enum MobileCardKind: Sendable, Equatable {
    case tile(TileInfo)
    case switchedOff(TileInfo)
    case gone

    public init(path: String, catalog: Catalog) {
        guard let t = catalog[path] else { self = .gone; return }
        self = Self.isSwitchedOff(t) ? .switchedOff(t) : .tile(t)
    }

    /// Switched off: `disabled` or `hidden` (the web's `switchedOff`).
    public static func isSwitchedOff(_ t: TileInfo) -> Bool { t.state == "disabled" || t.state == "hidden" }

    /// The card's words when it isn't a tile's (the web's `cardWords`, its
    /// line) — for a tile no longer here, the dates of its deleted record
    /// when the person may see one (``DeletedTileRecord/held(_:path:)``).
    public func words(deleted record: DeletedTileRecord? = nil, zone: TimeZone = .current) -> String? {
        switch self {
        case .tile: return nil
        case .switchedOff(let t):
            return "Switched off (\(t.state)): an admin enables it again in the admin console. Its terminals and agent sessions keep working."
        case .gone: return record?.cardWords(zone: zone) ?? "No longer in this workspace, or not shared with you."
        }
    }

    /// ``words(deleted:zone:)`` without a record.
    public var words: String? { words() }
}

/// A card on a mobile screen.
public struct MobileCard: Sendable, Hashable, Identifiable {
    public var path: String
    /// The size its entry keeps; nil: none yet (the tile's default).
    public var size: CardSpan?
    public var id: String { path }

    public init(path: String, size: CardSpan? = nil) {
        self.path = path
        self.size = size
    }
}

public enum MobileLayout {
    public static let mode = "mobile"
    /// A folder item filing a mobile screen.
    public static let folderPrefix = "#mobile:"

    /// A stored screen is one of the app's (`mode: "mobile"`).
    public static func isMobile(_ screen: JSONValue) -> Bool { screen["mode"]?.stringValue == mode }

    /// A mobile screen's cards from its `tiles`: entries with `mobile.i` in
    /// that order (ties: as stored), then the rest as stored; each path once.
    public static func cards(_ tiles: JSONValue?) -> [MobileCard] {
        struct E { var card: MobileCard; var i: Int?; var at: Int }
        var seen = Set<String>()
        var es: [E] = []
        for (at, t) in (tiles?.arrayValue ?? []).enumerated() {
            guard let p = t["path"]?.stringValue ?? t.stringValue, !p.isEmpty, seen.insert(p).inserted else { continue }
            let m = t["mobile"]
            let i = m?["i"]?.intValue.flatMap { Int(exactly: $0) }
            es.append(E(card: MobileCard(path: p, size: CardSpan(json: m)), i: i, at: at))
        }
        let ordered = es.filter { $0.i != nil }.sorted { ($0.i!, $0.at) < ($1.i!, $1.at) }
        return (ordered + es.filter { $0.i == nil }).map(\.card)
    }

    // MARK: Writing (the layout pref, read fresh)

    /// `layout` with a new mobile screen at the end: `{id, name, icon?,
    /// mode, parked, tiles, arrange}` — its cards placed in order. A layout
    /// with no web screen gets the web "Home" first (`seed`: the workspace
    /// default's tiles as stored; `homeID` its id), and `active` names a
    /// web screen.
    public static func addingScreen(id: String, name: String, icon: String? = nil, cards: [MobileCard],
                                    to layout: JSONValue?, seed: JSONValue? = nil, homeID: String) -> JSONValue {
        var top = layout?.objectValue ?? [:]
        var screens = top["screens"]?.arrayValue ?? []
        if !screens.contains(where: { !isMobile($0) }) {
            let tiles = (seed?.arrayValue ?? []).filter { $0.objectValue != nil }
            screens.insert(.object(["id": .string(homeID), "name": "Home", "tiles": .array(tiles)]), at: 0)
        }
        var screen: [String: JSONValue] = ["id": .string(id), "name": .string(name), "mode": .string(mode), "parked": true,
                                           "tiles": .array(entries(cards, existing: [])),
                                           "arrange": ["mobile": ["v": 1]]]
        if let icon = ScreenIcon.valid(icon) { screen["icon"] = .string(icon) }
        screens.append(.object(screen))
        top["screens"] = .array(screens)
        top["active"] = webActive(top["active"]?.stringValue, screens).map { .string($0) } ?? top["active"]
        return .object(top)
    }

    /// `layout` with mobile screen `id`'s cards set to `cards`, in order
    /// (each entry's other fields kept; new ones placed on a free canvas
    /// spot; entries not among them removed). Nil when no such mobile
    /// screen is there.
    public static func settingCards(_ cards: [MobileCard], screen id: String, in layout: JSONValue?) -> JSONValue? {
        edit(screen: id, in: layout) { s in
            s["tiles"] = .array(entries(cards, existing: s["tiles"]?.arrayValue ?? []))
        }
    }

    /// `layout` with mobile screen `id` renamed and its emoji set (`icon`
    /// "" or one that isn't an emoji: none). Nil when it isn't there.
    public static func renaming(screen id: String, name: String?, icon: String?, in layout: JSONValue?) -> JSONValue? {
        edit(screen: id, in: layout) { s in
            if let name {
                let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
                if !n.isEmpty { s["name"] = .string(String(n.prefix(80))) }
            }
            if let icon {
                if let ok = ScreenIcon.valid(icon) { s["icon"] = .string(ok) } else { s["icon"] = nil }
            }
        }
    }

    /// `layout` without mobile screen `id`, and without the folder items
    /// filing it. Nil when it isn't there.
    public static func removingScreen(_ id: String, from layout: JSONValue?) -> JSONValue? {
        guard var top = layout?.objectValue, var screens = top["screens"]?.arrayValue,
              let i = screens.firstIndex(where: { $0["id"]?.stringValue == id && isMobile($0) }) else { return nil }
        screens.remove(at: i)
        top["screens"] = .array(screens)
        if var side = top["side"]?.objectValue, var folders = side["folders"]?.arrayValue {
            for (k, f) in folders.enumerated() {
                guard var fo = f.objectValue, let items = fo["items"]?.arrayValue else { continue }
                let kept = items.filter { $0.stringValue != folderPrefix + id }
                if kept.count != items.count {
                    fo["items"] = .array(kept)
                    folders[k] = .object(fo)
                }
            }
            side["folders"] = .array(folders)
            top["side"] = .object(side)
        }
        return .object(top)
    }

    /// `layout` with mobile screen `id` filed in folder `folder` (an item
    /// `#mobile:<id>` at its end), out of any other folder. Nil when the
    /// screen or the folder isn't there.
    public static func filing(screen id: String, inFolder folder: String, in layout: JSONValue?) -> JSONValue? {
        guard let base = removingFiling(id, layout), var top = base.objectValue, var side = top["side"]?.objectValue,
              var folders = side["folders"]?.arrayValue,
              let k = folders.firstIndex(where: { $0["id"]?.stringValue == folder }), var fo = folders[k].objectValue,
              (top["screens"]?.arrayValue ?? []).contains(where: { $0["id"]?.stringValue == id && isMobile($0) }) else { return nil }
        fo["items"] = .array((fo["items"]?.arrayValue ?? []) + [.string(folderPrefix + id)])
        folders[k] = .object(fo)
        side["folders"] = .array(folders)
        top["side"] = .object(side)
        return .object(top)
    }

    private static func removingFiling(_ id: String, _ layout: JSONValue?) -> JSONValue? {
        guard var top = layout?.objectValue else { return nil }
        if var side = top["side"]?.objectValue, var folders = side["folders"]?.arrayValue {
            for (k, f) in folders.enumerated() {
                guard var fo = f.objectValue, let items = fo["items"]?.arrayValue else { continue }
                fo["items"] = .array(items.filter { $0.stringValue != folderPrefix + id })
                folders[k] = .object(fo)
            }
            side["folders"] = .array(folders)
            top["side"] = .object(side)
        }
        return .object(top)
    }

    /// An org mobile screen's `tiles` for `PUT /screens/org` (D55): the
    /// stored entries with these cards placed — the same entry shape.
    public static func orgTiles(_ cards: [MobileCard], existing: JSONValue?) -> JSONValue {
        .array(entries(cards, existing: existing?.arrayValue ?? []))
    }

    // MARK: -

    /// The cards as `tiles` entries: an existing entry of the same path
    /// keeps every field (its canvas place too) and gets its `mobile`; a
    /// new one gets a free canvas spot (two per row) beside them.
    static func entries(_ cards: [MobileCard], existing: [JSONValue]) -> [JSONValue] {
        var byPath: [String: [String: JSONValue]] = [:]
        for e in existing { if let p = e["path"]?.stringValue, byPath[p] == nil, let o = e.objectValue { byPath[p] = o } }
        var out: [JSONValue] = []
        var seen = Set<String>()
        for (i, c) in cards.enumerated() where seen.insert(c.path).inserted {
            var e = byPath[c.path] ?? ["path": .string(c.path)]
            if e["x"]?.doubleValue == nil || e["y"]?.doubleValue == nil || e["w"]?.doubleValue == nil || e["h"]?.doubleValue == nil {
                let spot = LayoutPref.freeSpot(out + existing)
                e["x"] = number(spot.x)
                e["y"] = number(spot.y)
                e["w"] = number(LayoutPref.tileWidth)
                e["h"] = number(LayoutPref.tileHeight)
            }
            var m = e["mobile"]?.objectValue ?? [:]
            m["i"] = .int(Int64(i))
            if let s = c.size {
                m["span"] = .int(Int64(s.span))
                m["rows"] = s.rows.map { .int(Int64($0)) } ?? .string("auto")
            }
            e["mobile"] = .object(m)
            out.append(.object(e))
        }
        return out
    }

    /// A canvas coordinate as the shell writes one (a whole number as an integer).
    private static func number(_ d: Double) -> JSONValue {
        d == d.rounded() && abs(d) < 1e15 ? .int(Int64(d)) : .double(d)
    }

    /// Mobile screen `id` of `layout`, changed by `f`; nil when absent.
    private static func edit(screen id: String, in layout: JSONValue?, _ f: (inout [String: JSONValue]) -> Void) -> JSONValue? {
        guard var top = layout?.objectValue, var screens = top["screens"]?.arrayValue,
              let i = screens.firstIndex(where: { $0["id"]?.stringValue == id && isMobile($0) }),
              var s = screens[i].objectValue else { return nil }
        f(&s)
        // the rules every write keeps, whatever another client wrote before:
        // its cards placed in their order, every entry with a canvas place
        s["tiles"] = .array(entries(cards(s["tiles"]), existing: s["tiles"]?.arrayValue ?? []))
        s["mode"] = .string(mode)
        s["parked"] = true
        screens[i] = .object(s)
        top["screens"] = .array(screens)
        top["active"] = webActive(top["active"]?.stringValue, screens).map { .string($0) } ?? top["active"]
        return .object(top)
    }

    /// `active` as kept: the one stored unless it is absent or names a
    /// mobile screen (an org screen's id stays: the shell may show one);
    /// then the first web screen.
    private static func webActive(_ active: String?, _ screens: [JSONValue]) -> String? {
        let mobile = Set(screens.filter(isMobile).compactMap { $0["id"]?.stringValue })
        if let a = active, !a.isEmpty, !mobile.contains(a) { return a }
        return screens.first(where: { !isMobile($0) })?["id"]?.stringValue
    }

    // MARK: From a web screen…

    /// The cards of a mobile copy of web screen `web` (D348's "From a web
    /// screen…"): the person's old phone arrangement of it (the
    /// `mobile-screens` pref, D125) when there is one — its order, what it
    /// hid left out, small → 2 × 3, wide → 4 × 3 — else the screen's tiles
    /// in reading order at each tile's own default (`size`).
    public static func copyCards(of web: ScreenInfo, legacy: MobileScreens, visible: (String) -> Bool = { _ in true },
                                 size: (String) -> CardSpan) -> [MobileCard] {
        if legacy.screens[web.id] != nil {
            return legacy.cards(for: web.id, screenTiles: web.tiles, visible: visible).map {
                MobileCard(path: $0.path, size: CardSpan(span: $0.size == .wide ? 4 : 2, rows: 3))
            }
        }
        var seen = Set<String>()
        return web.tiles.filter { visible($0) && seen.insert($0).inserted }.map { MobileCard(path: $0, size: size($0)) }
    }
}
