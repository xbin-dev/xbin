import Foundation

// A deleted tile's record, the part a mobile screen's card reads (D351;
// docs/protocol/tiles.md `GET /tiles/deleted`): when a card's tile is no
// longer in the workspace and the person may know why — a workspace admin,
// a manager recorded when it was deleted, a person whose own partition
// data it holds — the card says when it was deleted and until when it can
// be restored, as the web's mobile editor does (web/mobile-screens.js
// `deletedRecord`, `cardKind`, `cardWords`). Anyone else, and an xbind
// before tile deletes (the route answers 404), gets no record: the card
// says only that the tile is no longer here.

/// One record of `GET /api/xbin/tiles/deleted` (the fields a card reads).
public struct DeletedTileRecord: Sendable, Equatable {
    public var id: String
    public var tile: String
    /// `deleting` | `deleted` | `restoring` | `failed` | `wiping`.
    public var state: String
    /// When the delete began.
    public var at: Date?
    /// When it committed (the tile left the workspace).
    public var committed: Date?
    /// When the wipe is due — after it, nothing can be restored (`wipe.at`,
    /// else the older `wipesAt`).
    public var wipesAt: Date?
    /// The wipe runs now: no restore any more.
    public var wiping: Bool

    public init(id: String, tile: String, state: String, at: Date? = nil, committed: Date? = nil, wipesAt: Date? = nil,
                wiping: Bool = false) {
        self.id = id
        self.tile = tile
        self.state = state
        self.at = at
        self.committed = committed
        self.wipesAt = wipesAt
        self.wiping = wiping
    }

    public init?(json: JSONValue) {
        guard let tile = json["tile"]?.stringValue, !tile.isEmpty else { return nil }
        let wipe = json["wipe"]
        self.init(id: json["id"]?.stringValue ?? "", tile: tile, state: json["state"]?.stringValue ?? "",
                  at: DelegateTime.date(json["at"]), committed: DelegateTime.date(json["committed"]),
                  wipesAt: DelegateTime.date(wipe?["at"]) ?? DelegateTime.date(json["wipesAt"]),
                  wiping: wipe?["state"]?.stringValue == "wiping")
    }

    /// The records of a `GET /tiles/deleted` answer (`{deleted: […]}`);
    /// none for anything else.
    public static func list(_ json: JSONValue?) -> [DeletedTileRecord] {
        (json?["deleted"]?.arrayValue ?? []).compactMap(DeletedTileRecord.init(json:))
    }

    /// The newest record of `path` whose tile is held (`deleted`: it can
    /// be restored), or nil — the web's `deletedRecord`.
    public static func held(_ records: [DeletedTileRecord], path: String) -> DeletedTileRecord? {
        var best: DeletedTileRecord?
        for r in records where r.tile == path && r.state == "deleted" {
            if best == nil || (r.at ?? .distantPast) > (best?.at ?? .distantPast) { best = r }
        }
        return best
    }

    /// The card's words for this record — "No longer in this workspace:
    /// deleted on Wed 23 Dec 2026; it can be restored until Wed 30 Dec
    /// 2026." (no restore date while the wipe runs) — or nil without a
    /// date to say (the plain words then).
    public func cardWords(zone: TimeZone = .current) -> String? {
        guard let on = committed ?? at else { return nil }
        let until = wiping ? nil : wipesAt
        return "No longer in this workspace: deleted on \(Self.dateWords(on, zone: zone))"
            + (until.map { "; it can be restored until \(Self.dateWords($0, zone: zone))" } ?? "") + "."
    }

    /// A date as every surface of a delete says it: "Wed 23 Dec 2026", in
    /// the device's time zone (web/tile-delete-words.js `dateWords`).
    public static func dateWords(_ d: Date, zone: TimeZone = .current) -> String {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = zone
        let c = cal.dateComponents([.weekday, .day, .month, .year], from: d)
        let days = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]
        let months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
        return "\(days[((c.weekday ?? 1) - 1) % 7]) \(c.day ?? 1) \(months[((c.month ?? 1) - 1) % 12]) \(c.year ?? 1970)"
    }

    /// The route a card's screen reads the records from.
    public static let route = "/api/xbin/tiles/deleted"
}
