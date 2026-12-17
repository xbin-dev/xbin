import Foundation

/// How a tile wants to show on the app's mobile screens (D348): the usable
/// part of its manifest's `"mobile"` key, as `/api/xbin/components` lists
/// it (`mobile: {screen?, card?, screens?, files?, problem?}`; docs/native.md
/// §Mobile screens). Lenient: what isn't understood is left out.
public struct TileMobile: Sendable, Hashable {
    /// The card entry (tile-relative), when the tile has one.
    public var screen: String?
    /// The card size the tile proposes, and the range a person may set.
    public var card: CardProposal?
    /// The tile's inner screens: routes of its native view the app can
    /// open directly (a panel at `#<route>`).
    public var screens: [InnerScreen]
    /// What xbind left out, in words (bx lint says the same).
    public var problem: String

    public init(screen: String? = nil, card: CardProposal? = nil, screens: [InnerScreen] = [], problem: String = "") {
        self.screen = screen
        self.card = card
        self.screens = screens
        self.problem = problem
    }

    public init?(json: JSONValue?) {
        guard let json, json.objectValue != nil else { return nil }
        var seen = Set<String>()
        let screens = (json["screens"]?.arrayValue ?? []).compactMap(InnerScreen.init(json:))
            .filter { seen.insert($0.route).inserted }
        self.init(screen: json["screen"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 },
                  card: CardProposal(json: json["card"]), screens: Array(screens.prefix(32)),
                  problem: json["problem"]?.stringValue ?? "")
    }

    /// One of `mobile.screens`: `{route, title, icon?}`.
    public struct InnerScreen: Sendable, Hashable, Identifiable {
        /// The view's `location.hash` without `#` (`orders`, `c=42`).
        public var route: String
        public var title: String
        /// An icon token name (docs/native.md §Icons).
        public var icon: String?
        public var id: String { route }

        public init(route: String, title: String, icon: String? = nil) {
            self.route = route
            self.title = title
            self.icon = icon
        }

        public init?(json: JSONValue) {
            var r = json["route"]?.stringValue ?? ""
            if r.hasPrefix("#") { r.removeFirst() }
            let t = (json["title"]?.stringValue ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
            guard !r.isEmpty, r.count <= 256, !t.isEmpty else { return nil }
            self.init(route: r, title: String(t.prefix(64)), icon: json["icon"]?.stringValue.flatMap { $0.isEmpty ? nil : $0 })
        }
    }
}

/// A card's size on a mobile screen: `span` columns and `rows` rows, or
/// `auto` rows — a full-width card whose height follows its content, up to
/// ``MobileGrid/maxRows`` (D348).
public struct CardSpan: Sendable, Hashable {
    public var span: Int
    /// Rows; nil = `"auto"`.
    public var rows: Int?

    public init(span: Int, rows: Int?) {
        self.span = span
        self.rows = rows
    }

    public var isAuto: Bool { rows == nil }

    /// `{span, rows}` as the wire has it (rows a number or `"auto"`); out of
    /// range values are clamped, a missing span is nil.
    public init?(json: JSONValue?) {
        guard let s = json?["span"]?.intValue else { return nil }
        let rows: Int?
        if json?["rows"]?.stringValue == "auto" { rows = nil } else {
            rows = Int(min(max(json?["rows"]?.intValue ?? Int64(MobileGrid.defaultRows), 1), Int64(MobileGrid.maxRows)))
        }
        self.init(span: Int(min(max(s, 1), Int64(MobileGrid.maxSpan))), rows: rows)
    }

    public var json: JSONValue {
        ["span": .int(Int64(span)), "rows": rows.map { .int(Int64($0)) } ?? .string("auto")]
    }
}

/// What a tile proposes for its card (`mobile.card`): a size, and the range
/// a person may set it within.
public struct CardProposal: Sendable, Hashable {
    public var size: CardSpan
    public var min: CardSpan?
    public var max: CardSpan?

    public init(size: CardSpan, min: CardSpan? = nil, max: CardSpan? = nil) {
        self.size = size
        self.min = min
        self.max = max
    }

    public init?(json: JSONValue?) {
        guard let size = CardSpan(json: json) else { return nil }
        self.init(size: size, min: CardSpan(json: json?["min"]), max: CardSpan(json: json?["max"]))
    }
}
