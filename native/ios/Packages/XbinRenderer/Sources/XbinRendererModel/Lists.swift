import Foundation
import XbinCore

// Rows and lists beyond the plain row (D419, docs/native-patterns.md "Rows
// and lists") — the parts that don't draw: what a row with a person shows,
// a row's menu and a swiped menu's choices, picking and dropping rows (as
// web/xb/rt-lists.js does it, the runtime's own), and when a list's changes
// are animated.

/// What a row shows beyond the plain one (`row` rev 5): nil when it uses
/// none of it, and is drawn as it always was (render-lists.js `isFull`).
public struct XbinRowParts: Sendable, Equatable {
    public struct Person: Sendable, Equatable {
        public let name: String
        public let src: String
        public let tone: XbinTone
    }

    public struct Mark: Sendable, Equatable {
        public let icon: String
        public let tone: XbinTone?
        public let label: String
    }

    public struct Chip: Sendable, Equatable {
        public let text: String
        public let tone: XbinTone?
    }

    public static let maxMarks = 4

    public let avatar: Person?
    public let unread: Bool
    /// Rev 6: the live mark in the margin, in place of the unread dot (``XbinLive``).
    public let live: String?
    public let text: String?
    /// 1 to 4, 2 unless told.
    public let textLines: Int
    /// `detailPlace="title"`: the detail (and the chevron) end the title's
    /// line, the badge the subtitle's.
    public let detailOnTitle: Bool
    public let marks: [Mark]
    public let chips: [Chip]

    public init?(_ p: Props) {
        avatar = p.object("avatar").map {
            Person(name: Props.text($0["name"]) ?? "", src: Props.text($0["src"]) ?? "", tone: XbinTone(Props.text($0["tone"])) ?? .accent)
        }
        unread = p.bool("unread")
        live = XbinLive.mark(p.string("live"))
        text = p.nonEmpty("text")
        textLines = XbinRowMetrics.lines(p.number("textLines")) ?? 2
        detailOnTitle = p.string("detailPlace") == "title"
        marks = p.objects("marks").prefix(Self.maxMarks).map {
            Mark(icon: Props.text($0["icon"]) ?? "", tone: XbinTone(Props.text($0["tone"])), label: Props.text($0["label"]) ?? "")
        }
        chips = p.objects("chips").compactMap { c in
            guard let t = Props.text(c["text"]), !t.isEmpty else { return nil }
            return Chip(text: t, tone: XbinTone(Props.text(c["tone"])))
        }
        if avatar == nil && !unread && live == nil && text == nil && !detailOnTitle && marks.isEmpty && chips.isEmpty { return nil }
    }

    /// More than a title and a subtitle: the picture stands at the top, not
    /// in the middle.
    public var isTall: Bool { text != nil || !chips.isEmpty }
}

/// A row's small picture in the place of its icon (`row` rev 7 `picture`):
/// a square as wide as the icon's column in a row of one line, larger beside
/// two or three (render-lists.js `pictureOf`, `--xb-pic-…`).
public struct XbinRowPicture: Sendable, Equatable {
    /// Where it is tried in turn: its small copy first. Empty: it has none,
    /// and the icon stands in the square.
    public let from: [String]
    /// How many lines the row's words stand in, 1 to 3.
    public let lines: Int

    /// Nil: the row has none (or an `avatar`, which goes first).
    public init?(_ p: Props) {
        guard let o = p.object("picture"), p.object("avatar") == nil else { return nil }
        from = [Props.text(o["low"]), Props.text(o["src"])].compactMap(\.self).filter { !$0.isEmpty }
        let chips = p.objects("chips").contains { Props.text($0["text"])?.isEmpty == false }
        lines = p.nonEmpty("text") != nil || chips ? 3
            : p.nonEmpty("subtitle") != nil || (p.string("detailPlace") == "title" && p.nonEmpty("badge") != nil) ? 2 : 1
    }

    /// The square's side; nil: the icon's column.
    public func side(dense: Bool) -> Double? { lines == 1 ? nil : lines == 2 ? (dense ? 32 : 40) : (dense ? 44 : 56) }
}

/// The plate of a swipe's button by its `tone`: Concrete Day's status
/// colours in both appearances, because the system writes white on it
/// (4.5:1 — on Night's lighter ones white is not readable). render-theme.js
/// PLATE is the same table.
public enum XbinPlate {
    public static let ink: UInt32 = 0xFFFFFF

    public static func color(_ tone: XbinTone) -> UInt32 {
        switch tone {
        case .muted: return XbinPalette.muted.day
        case .accent: return XbinPalette.accent.day
        case .ok: return XbinPalette.ok.day
        case .warn: return XbinPalette.warn.day
        case .danger: return XbinPalette.danger.day
        }
    }
}

/// A list's rows by key: what is picked, where a row is dropped
/// (web/xb/rt-lists.js; hack/xb-native-lists.test.mjs and ListRowsTests hold
/// both to the same cases). Rows are named by their wire keys here: the
/// runtime translates them to and from the tile's own (tree.md §6 "Rows by
/// key").
@MainActor
public enum XbinListRows {
    /// The nodes whose children are rows: the list, then its sections.
    public static func groups(_ list: XbinNode) -> [XbinNode] { [list] + list.children(of: "section") }

    /// Its rows, those of its sections too, in the list's order.
    public static func rows(_ list: XbinNode) -> [XbinNode] {
        list.children.flatMap { c in c.type == "section" ? c.children(of: "row") : c.type == "row" ? [c] : [] }
    }

    /// Whether the tile has anything to do with picking: only then is the
    /// list one whose rows can be selected.
    public static func offersPicking(_ list: XbinNode) -> Bool {
        list.binds("selecting") || list.binds("selected") || list.listens(to: "selecting") || list.listens(to: "select")
    }

    /// Whether its rows can be dragged: with `reorder`, and a tile that hears
    /// where (dropped with nobody told, the runtime would go on counting
    /// places in the old order).
    /// `group`: one of its sections, whose rows may be kept where they are (`reorder` false, section rev 4).
    public static func canReorder(_ list: XbinNode, _ group: XbinNode? = nil) -> Bool {
        list.props.bool("reorder") && list.listens(to: "move") && group?.props.raw["reorder"]?.boolValue != false
    }

    /// The person picks rows now.
    public static func isPicking(_ list: XbinNode) -> Bool { list.value("selecting")?.boolValue ?? false }

    public static func picked(_ list: XbinNode) -> Set<String> {
        Set((list.value("selected")?.arrayValue ?? []).compactMap { Props.text($0) })
    }

    /// `select`'s keys when exactly `rows` of the rows on screen are picked:
    /// those in the list's order, then what was picked and has no row now
    /// (filtered out: it stays picked).
    public static func keys(_ list: XbinNode, picking rows: Set<String>) -> [String] {
        let all = Self.rows(list).map(\.key)
        let known = Set(all)
        let gone = (list.value("selected")?.arrayValue ?? []).compactMap { Props.text($0) }.filter { !known.contains($0) }
        return all.filter(rows.contains) + gone
    }

    /// What a drop says: nil when the row stays where it was.
    public struct Drop: Equatable, Sendable {
        public let key: String
        /// The row it now stands before; nil: at the end.
        public let before: String?
    }

    /// The row at `from` let go in front of the child at `to` (as they stand
    /// now; the count: at the end): before the next row from there on —
    /// nothing but rows is named.
    public static func drop(_ children: [XbinNode], from: Int, to: Int) -> Drop? {
        guard children.indices.contains(from), children[from].type == "row", to >= 0 else { return nil }
        let row = children[from]
        func next(_ i: Int) -> String? { children.dropFirst(i).first { $0.type == "row" && $0 !== row }?.key }
        return next(to) == next(from) ? nil : Drop(key: row.key, before: next(to))
    }

    /// The drop of VoiceOver's Move up and Move down; nil: it can't.
    public static func step(_ children: [XbinNode], _ row: XbinNode, up: Bool) -> Drop? {
        let rows = children.filter { $0.type == "row" }
        guard let i = rows.firstIndex(where: { $0 === row }) else { return nil }
        if up { return i > 0 ? Drop(key: row.key, before: rows[i - 1].key) : nil }
        guard i + 1 < rows.count else { return nil }
        return Drop(key: row.key, before: i + 2 < rows.count ? rows[i + 2].key : nil)
    }
}

/// Which changes of a list's rows are animated: rows that come, go or move
/// in a list that was there — never the first ones, nor a list whose rows
/// are all others now, nor rows that keep streaming in.
public struct ListMotion: Sendable, Equatable {
    /// Changes closer together than this (seconds) are a stream: after the
    /// first, none of them moves.
    public static let quiet = 0.4

    var last: Double?

    public init() {}

    /// The children of a list (or a section) went from `old` to `new` at
    /// `now` (seconds, any clock).
    public mutating func animates(from old: [String], to new: [String], at now: Double) -> Bool {
        defer { last = now }
        if let last, now - last < Self.quiet { return false }
        guard !old.isEmpty else { return false }
        // (the last ones leaving is a change to see; other rows altogether are another list)
        return new.isEmpty ? old.count <= 3 : !Set(old).isDisjoint(with: new)
    }

    /// The node types whose children are a list's rows.
    static let types: Set<String> = ["list", "section", "screen"]

    /// A number that is another one after every change to animate under
    /// `roots` (a list, a list screen's sections): what the view's animation
    /// follows.
    @MainActor
    public static func tick(_ roots: [XbinNode]) -> Int {
        roots.reduce(0) { sum, n in
            sum + n.motion + (n.type == "list" ? n.children(of: "section").reduce(0) { $0 + $1.motion } : 0)
        }
    }
}

/// A swiped `menu`'s choices as a sheet of actions: its buttons in order,
/// those of a menu inside it under its name ("Later: Monday").
@MainActor
public enum MenuChoices {
    public struct Choice: Identifiable {
        public let label: String
        public let node: XbinNode
        public var id: ObjectIdentifier { node.id }
    }

    public static func of(_ menu: XbinNode, under: String = "") -> [Choice] {
        menu.children.flatMap { c -> [Choice] in
            let label = under + (c.props.string("label") ?? "")
            switch c.type {
            case "button": return [Choice(label: label, node: c)]
            case "menu": return of(c, under: label + ": ")
            default: return []
            }
        }
    }
}
