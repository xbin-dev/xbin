import Foundation
import XbinCore

// Vocabulary rev 2 (D189) — the parts of the navigation revision that
// don't draw: a row's swipe actions per edge, scroll targets and edges,
// search scopes and suggestions, and when a pull to refresh ends.

/// A row's `actions` children by edge (rev 2: `edge`, `full`): what is
/// swiped in from the trailing edge (the default) and from the leading one,
/// and whether a full swipe runs the first of each. The menu — behind the ⋯
/// and a long press, or with `menu="press"` (rev 3) a long press alone —
/// lists the leading edge's first, then the trailing's. Rev 3: a `menu`
/// among them is a submenu, and swiped a button whose tap opens its choices
/// (``MenuChoices``); a button's `place` keeps it to the swipe or the menu.
@MainActor
public struct RowActions {
    public let trailing: [XbinNode]
    public let leading: [XbinNode]
    public let trailingFull: Bool
    public let leadingFull: Bool
    /// The menu's items.
    public let menu: [MenuItems.Item]
    /// `menu="press"`: no ⋯.
    public let press: Bool

    public init(_ row: XbinNode) { self.init(row.children(of: "actions")) }

    /// The `actions` of a row or a message.
    public init(_ groups: [XbinNode]) {
        let lead = groups.filter { $0.props.string("edge") == "leading" }
        let trail = groups.filter { $0.props.string("edge") != "leading" }
        let swiped = { (gs: [XbinNode]) in
            gs.flatMap { $0.children.filter { ($0.type == "button" || $0.type == "menu") && Self.placed($0, "swipe") } }
        }
        trailing = swiped(trail)
        leading = swiped(lead)
        trailingFull = trail.contains { $0.props.bool("full") }
        leadingFull = lead.contains { $0.props.bool("full") }
        press = groups.contains { $0.props.string("menu") == "press" }
        // the groups one after the other, with a line between them only
        // where the tile drew one inside (rev 1 and 2: never)
        let listed = (lead + trail).map { MenuItems.tidy(MenuItems.items($0).filter { item in
            if case .button(let b) = item { return Self.placed(b, "menu") }
            return true
        }) }.filter { !$0.isEmpty }
        let ruled = listed.contains { $0.contains { if case .divider = $0 { return true } else { return false } } }
        menu = listed.enumerated().flatMap { i, g in (i > 0 && ruled ? [.divider] : []) + g }
    }

    private static func placed(_ n: XbinNode, _ where_: String) -> Bool {
        guard n.type == "button", let p = n.props.string("place"), p == "swipe" || p == "menu" else { return true }
        return p == where_
    }

    /// Every action, the leading edge's first.
    public var all: [XbinNode] { leading + trailing }

    /// The trailing swipe actions in SwiftUI's order (the first is
    /// outermost): reversed, so a destructive last button sits outermost as
    /// in rev 1 — but with `full`, the first button outermost, the one a
    /// full swipe runs.
    public var trailingSwipeOrder: [XbinNode] {
        guard trailingFull, let first = trailing.first else { return trailing.reversed() }
        return [first] + trailing.dropFirst().reversed()
    }
    public var isEmpty: Bool { trailing.isEmpty && leading.isEmpty && menu.isEmpty }
    /// Whether the row has the ⋯.
    public var showsButton: Bool { !press && !menu.isEmpty }
    /// Whether one of the swipes is a menu, whose choices open as a sheet.
    public var swipesMenu: Bool { all.contains { $0.type == "menu" } }

    /// An action VoiceOver reads out by name.
    public struct Spoken: Identifiable {
        public let name: String
        public let node: XbinNode
        public var id: ObjectIdentifier { node.id }
    }

    /// The actions for VoiceOver (`menu="press"`: nothing on screen says
    /// there are any): the menu's, a submenu's under its name ("Snooze:
    /// Tomorrow"), then what only swipes. `swipes`: the row's swipes are the
    /// system's, which reads those buttons out itself.
    public func spoken(swipes: Bool) -> [Spoken] {
        var out: [Spoken] = []
        for item in menu {
            if case .button(let b) = item { out.append(Spoken(name: b.props.string("label") ?? "", node: b)) }
            if case .submenu(let m) = item {
                out += MenuChoices.of(m, under: (m.props.string("label") ?? "") + ": ").map { Spoken(name: $0.label, node: $0.node) }
            }
        }
        out += all.filter { b in b.type == "button" && !out.contains { $0.node === b } }.map { Spoken(name: $0.props.string("label") ?? "", node: $0) }
        guard swipes else { return out }
        return out.filter { s in !all.contains { $0 === s.node } }
    }
}

/// A `menu`'s items: buttons, dividers and (rev 2) submenus, in order.
@MainActor
public enum MenuItems {
    public enum Item {
        case button(XbinNode)
        case divider
        case submenu(XbinNode)
    }

    /// Without a divider first, last or beside another.
    static func tidy(_ items: [Item]) -> [Item] {
        func line(_ i: Item) -> Bool { if case .divider = i { return true } else { return false } }
        var out: [Item] = []
        for i in items where !line(i) || (out.last.map { !line($0) } ?? false) { out.append(i) }
        if let last = out.last, line(last) { out.removeLast() }
        return out
    }

    public static func items(_ menu: XbinNode) -> [Item] {
        menu.children.compactMap { c in
            switch c.type {
            case "button": return .button(c)
            case "divider": return .divider
            case "menu": return .submenu(c)
            default: return nil
            }
        }
    }
}

/// A `scrollTo` value (rev 2): a child's key, or `start` / `end`; text
/// after a `#` only makes a new value (`end#3` jumps again).
public enum ScrollTarget: Sendable, Equatable {
    case start
    case end
    case key(String)

    public init?(_ raw: String?) {
        guard let raw else { return nil }
        let key = String(raw.split(separator: "#", maxSplits: 1, omittingEmptySubsequences: false).first ?? "")
        switch key {
        case "": return nil
        case "start": self = .start
        case "end": self = .end
        default: self = .key(key)
        }
    }
}

/// Finding the child an `anchor` or `scrollTo` names: by the tile's key=
/// (the wire key ends in `:<key>`) or by its wire key — among a list's or
/// transcript's children and the rows of its sections.
@MainActor
public enum ScrollKeys {
    public static func matches(_ node: XbinNode, _ key: String) -> Bool {
        node.key == key || node.key.hasSuffix(":" + key)
    }

    public static func child(of parent: XbinNode, key: String) -> XbinNode? {
        for c in parent.children {
            if matches(c, key) { return c }
            if c.type == "section", let r = c.children.first(where: { matches($0, key) }) { return r }
        }
        return nil
    }
}

/// The `edge` events a scroll view owes the tile as it moves: an edge it
/// reached or left since the last report (the first report of each edge
/// is a change too).
public struct ScrollEdges: Sendable, Equatable {
    public var atStart: Bool?
    public var atEnd: Bool?

    public init() {}

    /// Within `slack` points of the start and the end. Content that fits
    /// the viewport shows both ends wherever it sits (a short transcript
    /// anchored at the bottom: its end is in view, as the reference
    /// renderer's sentinel says).
    public static func at(offset: Double, viewport: Double, content: Double, slack: Double = 32) -> (start: Bool, end: Bool) {
        if content <= viewport { return (true, true) }
        return (offset <= slack, offset + viewport >= content - slack)
    }

    /// The changes to report, `(edge, at)`, and the new state.
    public mutating func update(start: Bool, end: Bool) -> [(edge: String, at: Bool)] {
        var out: [(edge: String, at: Bool)] = []
        if atStart != start { out.append(("start", start)); atStart = start }
        if atEnd != end { out.append(("end", end)); atEnd = end }
        return out
    }
}

/// A `screen`'s search (rev 2): its scopes, the selected one, and the
/// suggestions shown while the field has focus.
@MainActor
public struct SearchProps {
    public struct Option: Sendable, Equatable, Identifiable {
        public let value: String
        public let label: String
        public let icon: String?
        public var id: String { value }
    }

    public let scopes: [Option]
    /// The selected scope's value (the first scope's when none is).
    public let scope: String?
    public let suggestions: [Option]

    public init(_ screen: XbinNode) {
        let opts = { (name: String) -> [Option] in
            screen.props.objects(name).compactMap { o in
                guard let v = Props.text(o["value"]) else { return nil }
                return Option(value: v, label: Props.text(o["label"]).flatMap { $0.isEmpty ? nil : $0 } ?? v, icon: Props.text(o["icon"]))
            }
        }
        scopes = opts("scopes")
        suggestions = opts("suggestions")
        let s = Props.text(screen.value("scope"))
        scope = scopes.contains { $0.value == s } ? s : scopes.first?.value
    }
}

/// When a pull to refresh ends (rev 2 `refreshing`). A screen that binds
/// `refreshing` keeps the spinner up until the tile sets it false: the app
/// waits up to ``start`` for the tile to set it true (a reload that
/// finished at once never does), then until it is false again, at most
/// ``limit`` in all. A screen without it (rev 1) ends after ``legacy``.
public enum RefreshCompletion {
    public static let legacy: Duration = .milliseconds(600)
    public static let start: Duration = .seconds(1)
    public static let limit: Duration = .seconds(60)
    public static let poll: Duration = .milliseconds(100)

    public enum Phase: Sendable, Equatable { case waitingForStart, running, done }

    /// The next phase after a poll at `elapsed` that saw `refreshing`.
    public static func next(_ phase: Phase, refreshing: Bool, elapsed: Duration) -> Phase {
        if elapsed >= limit { return .done }
        switch phase {
        case .waitingForStart:
            if refreshing { return .running }
            return elapsed >= start ? .done : .waitingForStart
        case .running:
            return refreshing ? .running : .done
        case .done:
            return .done
        }
    }
}
