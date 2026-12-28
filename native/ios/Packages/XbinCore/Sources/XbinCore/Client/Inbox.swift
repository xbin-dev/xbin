import Foundation

// The notification inbox in the app (D347, D438; docs/protocol/notifications.md):
// the person's rows as xbind keeps them, the routes the app reads and
// changes them with, the `notifications` event, and the app's mirror of
// the live rows — reconciled from the list, the sweep (`?since=<seq>`) and
// the event as the web's inbox-model.js does it (a row is taken only when
// its `seq` is at least the one held). Foundation only, tested on Linux;
// App/Model/InboxModel.swift is the glue (the session, the socket),
// App/Push/InboxNotifications.swift what it does to the phone's delivered
// notifications and badge (InboxNotice.swift here decides that).
//
// Everything here is used only where the workspace lists `inbox/1` (`GET
// /whoami` or `GET /devices/push` → `features`): against an older xbind the
// app does what it did before. Where it lists `inbox/2` too (D438) a row
// that isn't quiet stands until it is done or put away, on the phones and on
// the web each for itself; with `inbox/1` alone opening one ends it.

/// A row's level (protocol page §Levels): quiet rows are kept, not counted,
/// pushed without a sound or a banner; normal is every sender's default;
/// important is counted and shown first. There is no critical level.
public enum InboxLevel: String, Sendable, Codable, CaseIterable, Comparable {
    case quiet, normal, important

    /// A wire value; anything else (absent included) reads as normal — as
    /// the web's `cleanRow` reads it.
    public init(wire: String?) {
        self = wire.flatMap(InboxLevel.init(rawValue:)) ?? .normal
    }

    private var rank: Int { self == .quiet ? 0 : self == .normal ? 1 : 2 }
    public static func < (a: InboxLevel, b: InboxLevel) -> Bool { a.rank < b.rank }
}

/// A row's state. `unread` and `read` are the inbox (live rows); the rest
/// are history. A state this app doesn't know is kept as it came and
/// counts as history (not live), as the web's `LIVE` set reads it.
public enum InboxState: Sendable, Hashable {
    case unread, read, dismissed, resolved, expired
    case other(String)

    public init(wire: String?) {
        switch wire ?? "unread" {
        case "", "unread": self = .unread
        case "read": self = .read
        case "dismissed": self = .dismissed
        case "resolved": self = .resolved
        case "expired": self = .expired
        case let s: self = .other(s)
        }
    }

    public var wire: String {
        switch self {
        case .unread: return "unread"
        case .read: return "read"
        case .dismissed: return "dismissed"
        case .resolved: return "resolved"
        case .expired: return "expired"
        case .other(let s): return s
        }
    }

    public var isLive: Bool { self == .unread || self == .read }
}

/// The place inside a row's source (a conversation, a session, a job):
/// what the web groups by and the phone threads by.
public struct InboxGroup: Sendable, Hashable {
    public var key: String
    public var title: String

    public init(key: String, title: String = "") {
        self.key = key
        self.title = title
    }

    /// `{key, title?}`; nil without a key (a group is absent then).
    public init?(json: JSONValue?) {
        guard let j = json, j.objectValue != nil, let k = j["key"]?.stringValue, !k.isEmpty else { return nil }
        self.init(key: String(k.prefix(256)), title: String((j["title"]?.stringValue ?? "").prefix(200)))
    }
}

/// Where the person put a row away, and when (unix s; 0: not there): the web
/// and the phones, each for itself (D438).
public struct InboxAway: Sendable, Hashable {
    public var web: Int64
    public var app: Int64

    public init(web: Int64 = 0, app: Int64 = 0) {
        self.web = web
        self.app = app
    }

    public init(json: JSONValue?) {
        func n(_ k: String) -> Int64 { json?[k]?.intValue ?? json?[k]?.doubleValue.map { Int64($0) } ?? 0 }
        self.init(web: n("web"), app: n("app"))
    }
}

/// What a row is to the person, in the order they are shown it: something
/// waits for them, something to know, something that finished.
public enum InboxSort: Int, Sendable, CaseIterable, Identifiable {
    case waits, know, finished
    public var id: Int { rawValue }
}

/// One of the person's notifications (protocol page §A row), read
/// leniently: strings where strings belong, capped as the web caps them.
public struct InboxRow: Sendable, Equatable, Identifiable {
    public var id: String
    /// `tile` | `xbin` | `wsagent`.
    public var sender: String
    /// What the caps go by: the tile for a tile's rows, else the sender.
    public var source: String
    /// The tile it is about ("" the workspace's).
    public var tile: String
    public var group: InboxGroup?
    public var kind: String
    public var title: String
    public var body: String
    /// Workspace-relative, exactly its push's link.
    public var link: String
    public var level: InboxLevel
    /// What the sender asked when xbind stored it lower (nil: as asked).
    public var asked: InboxLevel?
    public var limited: Bool
    /// Why it is at its level, with the numbers ("" as asked).
    public var why: String
    /// It waits for the person (a question, an approval).
    public var needs: Bool
    public var expires: Int64
    /// As the phones have it (an answer to a device's session): one put away
    /// on the web alone is still `unread` here.
    public var state: InboxState
    public var away: InboxAway
    /// When they first opened it, on either (0: not yet). One that isn't
    /// quiet stands on, drawn as seen.
    public var opened: Int64
    /// When the state was set (unix s), and who set it: `web`, `device:<id>`,
    /// `source`, `auto`, `limit`, `watch` ("" not said).
    public var at: Int64
    public var via: String
    public var created: Int64
    public var updated: Int64
    /// Sends collapsed into it (at least 1).
    public var count: Int
    /// The person's change counter at its last change.
    public var seq: UInt64
    /// A tile's buttons, and what became of the one pressed (D423).
    public var actions: [NoticeAction]
    public var acted: InboxActed?
    /// The picture its tile sent: a path on this workspace ("" none), and
    /// whom it shows ("" nobody: a picture, not an avatar).
    public var picture: String
    public var person: String

    public init(id: String, sender: String = "tile", source: String = "", tile: String = "", group: InboxGroup? = nil,
                kind: String = "tile", title: String = "", body: String = "", link: String = "", level: InboxLevel = .normal,
                asked: InboxLevel? = nil, limited: Bool = false, why: String = "", needs: Bool = false, expires: Int64 = 0,
                state: InboxState = .unread, away: InboxAway = InboxAway(), opened: Int64 = 0, at: Int64 = 0, via: String = "",
                created: Int64 = 0, updated: Int64 = 0, count: Int = 1, seq: UInt64 = 0,
                actions: [NoticeAction] = [], acted: InboxActed? = nil, picture: String = "", person: String = "") {
        self.id = id
        self.sender = sender
        self.source = source.isEmpty ? (sender == "tile" ? tile : sender) : source
        self.tile = tile
        self.group = group
        self.kind = kind
        self.title = title
        self.body = body
        self.link = link
        self.level = level
        self.asked = asked
        self.limited = limited
        self.why = why
        self.needs = needs
        self.expires = expires
        self.state = state
        self.away = away
        self.opened = opened
        self.at = at
        self.via = via
        self.created = created
        self.updated = updated == 0 ? created : updated
        self.count = Swift.max(1, count)
        self.seq = seq
        self.actions = actions
        self.acted = acted
        self.picture = picture
        self.person = person
    }

    /// nil without an id (the web's `cleanRow`).
    public init?(json j: JSONValue) {
        guard j.objectValue != nil, let id = j["id"]?.stringValue, !id.isEmpty, id.count <= 64 else { return nil }
        func s(_ k: String, _ n: Int = 2048) -> String { String((j[k]?.stringValue ?? "").prefix(n)) }
        func n(_ k: String) -> Int64 { j[k]?.intValue ?? j[k]?.doubleValue.map { Int64($0) } ?? 0 }
        let sender = s("sender", 16)
        let tile = s("tile", 512).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        var source = s("source", 512)
        if source.isEmpty { source = sender == "tile" ? tile : sender }
        self.init(id: id, sender: sender, source: source, tile: tile, group: InboxGroup(json: j["group"]),
                  kind: s("kind", 64), title: s("title", 200), body: s("body", 1000), link: s("link"),
                  level: InboxLevel(wire: j["level"]?.stringValue),
                  asked: j["asked"]?.stringValue.flatMap(InboxLevel.init(rawValue:)),
                  limited: j["limited"]?.boolValue ?? false, why: s("why", 400), needs: j["needs"]?.boolValue ?? false,
                  expires: n("expires"), state: InboxState(wire: j["state"]?.stringValue), away: InboxAway(json: j["away"]),
                  opened: n("opened"), at: n("at"), via: s("via", 80), created: n("created"),
                  updated: n("updated"), count: Int(clamping: n("count")), seq: UInt64(clamping: Swift.max(0, n("seq"))),
                  actions: sender == "tile" ? NoticeAction.list(json: j["actions"], tile: tile) : [], acted: InboxActed(json: j["acted"]),
                  picture: Self.picturePath(s("picture"), id: id), person: NoticePerson.name(j["person"]))
    }

    /// A row's picture is its own route on this workspace, and nothing else is
    /// asked for with the person's session.
    static func picturePath(_ s: String, id: String) -> String {
        let route = "\(InboxRoute.base)/\(URLComponent.encode(id))/picture"
        guard s == route || s.hasPrefix(route + "?") else { return "" }
        return s.dropFirst(route.count).allSatisfy { $0.isASCII && ($0.isLetter || $0.isNumber || "?=&-_.".contains($0)) } ? s : ""
    }

    public var isLive: Bool { state.isLive }
    public var isUnread: Bool { state == .unread }
    /// Counted in `unread` (and the badge): unread and not quiet. It stands:
    /// opened or not, until it is done or put away.
    public var isCounted: Bool { state == .unread && level != .quiet }
    /// The person hasn't looked at it: how it is drawn.
    public var isNew: Bool { state == .unread && opened == 0 }
    public var sort: InboxSort { needs ? .waits : level == .quiet ? .finished : .know }
    /// Put away on the phones and still in front of them on the web.
    public var standsOnWeb: Bool { state == .dismissed && level != .quiet && away.app > 0 && away.web == 0 }
    /// In xbind's `badge`: a live row that is counted or waits (once).
    public var inBadge: Bool { isLive && (isCounted || needs) }
}

/// `counts` (protocol page §A row), as the phones have them: unread (not
/// quiet), needs (live rows that wait), important (unread), badge (live rows
/// counted or waiting, each once) — what an app's badge shows for the
/// workspace, whoever asks.
public struct InboxCounts: Sendable, Equatable {
    public var unread: Int
    public var needs: Int
    public var important: Int
    public var badge: Int

    public init(unread: Int = 0, needs: Int = 0, important: Int = 0, badge: Int = 0) {
        self.unread = unread
        self.needs = needs
        self.important = important
        self.badge = badge
    }

    public init(json: JSONValue?) {
        func n(_ k: String) -> Int { Int(clamping: Swift.max(0, json?[k]?.intValue ?? 0)) }
        self.init(unread: n("unread"), needs: n("needs"), important: n("important"), badge: n("badge"))
    }

    /// The counts of `rows`, by xbind's rules (what the web's countsOf does).
    public static func of(_ rows: some Sequence<InboxRow>) -> InboxCounts {
        var c = InboxCounts()
        for r in rows where r.isLive {
            if r.isCounted { c.unread += 1 }
            if r.needs { c.needs += 1 }
            if r.state == .unread && r.level == .important { c.important += 1 }
            if r.isCounted || r.needs { c.badge += 1 }
        }
        return c
    }
}

private func seqOf(_ j: JSONValue?) -> UInt64 { UInt64(clamping: Swift.max(0, j?["seq"]?.intValue ?? 0)) }

/// `GET /notifications` (a page of a view): newest first.
public struct InboxPage: Sendable, Equatable {
    public var items: [InboxRow]
    public var counts: InboxCounts
    /// The next page's `?cursor=` ("" on the last).
    public var cursor: String
    public var seq: UInt64

    public init(items: [InboxRow], counts: InboxCounts = InboxCounts(), cursor: String = "", seq: UInt64 = 0) {
        self.items = items
        self.counts = counts
        self.cursor = cursor
        self.seq = seq
    }

    public init?(json: JSONValue) {
        guard json.objectValue != nil, let items = json["items"]?.arrayValue else { return nil }
        self.init(items: items.compactMap(InboxRow.init(json:)), counts: InboxCounts(json: json["counts"]),
                  cursor: json["cursor"]?.stringValue ?? "", seq: seqOf(json))
    }
}

/// `GET /notifications?since=<seq>` — the app's sweep: every row changed
/// after the cursor, each as it is now.
public struct InboxSweep: Sendable, Equatable {
    public var items: [InboxRow]
    /// The next call's cursor.
    public var seq: UInt64
    /// Another page follows from `seq`.
    public var more: Bool
    /// The cursor was older than rows deleted since: `items` are every live
    /// row, and one the app holds that isn't among them is gone.
    public var reset: Bool
    public var counts: InboxCounts

    public init(items: [InboxRow], seq: UInt64, more: Bool = false, reset: Bool = false, counts: InboxCounts = InboxCounts()) {
        self.items = items
        self.seq = seq
        self.more = more
        self.reset = reset
        self.counts = counts
    }

    public init?(json: JSONValue) {
        guard json.objectValue != nil, let items = json["items"]?.arrayValue else { return nil }
        self.init(items: items.compactMap(InboxRow.init(json:)), seq: seqOf(json), more: json["more"]?.boolValue ?? false,
                  reset: json["reset"]?.boolValue ?? false, counts: InboxCounts(json: json["counts"]))
    }
}

/// The `notifications` event's data (protocol page §The event): what
/// changed (`add`, `update`, `state`, `prefs`), the rows it names (at most
/// 100; `more`: list again), the counts, the person's seq.
public struct InboxEvent: Sendable, Equatable {
    public var op: String
    public var ids: [String]
    public var more: Bool
    public var counts: InboxCounts
    public var seq: UInt64

    public init(op: String, ids: [String] = [], more: Bool = false, counts: InboxCounts = InboxCounts(), seq: UInt64 = 0) {
        self.op = op
        self.ids = ids
        self.more = more
        self.counts = counts
        self.seq = seq
    }

    public init?(json: JSONValue?) {
        guard let d = json, d.objectValue != nil, let op = d["op"]?.stringValue, !op.isEmpty else { return nil }
        self.init(op: op, ids: Array((d["ids"]?.arrayValue ?? []).compactMap(\.stringValue).prefix(100)),
                  more: d["more"]?.boolValue ?? false, counts: InboxCounts(json: d["counts"]), seq: seqOf(d))
    }
}

/// What a change names (protocol page §Changing state): rows by id (at most
/// 500), rows as a send of them was seen (row → its `count`; 0: not known —
/// one sent again since is left as it is), the rows a place's filters all
/// match, or all.
public enum InboxSelector: Sendable, Equatable {
    case ids([String])
    case seen([String: Int])
    case place(source: String = "", tile: String = "", group: String = "")
    case all

    public var json: JSONValue {
        switch self {
        case .ids(let ids): return ["ids": .array(ids.prefix(500).map(JSONValue.string))]
        case .seen(let rows):
            let ids = rows.keys.sorted().prefix(InboxRoute.maxIDs)
            let seen = Dictionary(uniqueKeysWithValues: ids.compactMap { id in rows[id].flatMap { $0 > 0 ? (id, JSONValue.int(Int64($0))) : nil } })
            var o: [String: JSONValue] = ["ids": .array(ids.map(JSONValue.string))]
            if !seen.isEmpty { o["seen"] = .object(seen) }
            return .object(o)
        case .all: return ["all": true]
        case .place(let source, let tile, let group):
            var o: [String: JSONValue] = [:]
            if !source.isEmpty { o["source"] = .string(source) }
            if !tile.isEmpty { o["tile"] = .string(tile) }
            if !group.isEmpty { o["group"] = .string(group) }
            return .object(o)
        }
    }
}

/// The person's routes (each answers their own inbox only).
public enum InboxRoute {
    public static let base = "/api/xbin/notifications"
    /// The feature word (`GET /whoami`, `GET /devices/push` → `features`).
    public static let feature = "inbox/1"
    /// …and of D438: the phones' own state and counts, `opened`, pictures,
    /// quiet pushes.
    public static let feature2 = "inbox/2"
    /// The most rows one change names.
    public static let maxIDs = 500
    /// The push registration kind the clearing background push comes under
    /// (`inbox.clear`; the app registers for it only where the feature is
    /// listed; an xbind from before the push accepts the kind and never
    /// sends one — docs/protocol/notifications.md).
    public static let pushKind = "inbox"

    public static func supported(_ features: [String]) -> Bool { features.contains(feature) }
    public static func perSurface(_ features: [String]) -> Bool { supported(features) && features.contains(feature2) }

    /// `GET /notifications?view=` (inbox | history | all), newest first.
    public static func list(view: String = "inbox", cursor: String = "", limit: Int = 0) -> APIRequest {
        var q = ["view=\(URLComponent.encode(view))"]
        if !cursor.isEmpty { q.append("cursor=\(URLComponent.encode(cursor))") }
        if limit > 0 { q.append("limit=\(limit)") }
        return APIRequest("GET", "\(base)?\(q.joined(separator: "&"))")
    }

    /// The sweep: what changed after `since` (0: from the start).
    public static func sweep(since: UInt64, limit: Int = 500) -> APIRequest {
        APIRequest("GET", "\(base)?since=\(since)&limit=\(limit)")
    }

    public static let counts = APIRequest("GET", "\(base)/counts")

    public static func read(_ s: InboxSelector) -> APIRequest { .json("POST", "\(base)/read", s.json) }
    public static func dismiss(_ s: InboxSelector) -> APIRequest { .json("POST", "\(base)/dismiss", s.json) }
    public static func restore(_ s: InboxSelector) -> APIRequest { .json("POST", "\(base)/restore", s.json) }

    /// The open of one row (a notification's tap): a quiet one is read,
    /// everywhere; any other is `opened` and stands on (an xbind with
    /// `inbox/1` alone: read, everywhere).
    public static func readOne(_ id: String) -> APIRequest {
        APIRequest("POST", "\(base)/\(URLComponent.encode(id))/read")
    }

    /// A tile's button pressed (D423): the send the person saw (`count`),
    /// their words where it takes them.
    public static func act(_ id: String, action: String, count: Int, text: String = "") -> APIRequest {
        var body: [String: JSONValue] = ["action": .string(action), "count": .int(Int64(count))]
        if !text.isEmpty { body["text"] = .string(text) }
        return .json("POST", "\(base)/\(URLComponent.encode(id))/act", .object(body))
    }

    public static let prefs = APIRequest("GET", "\(base)/prefs")

    public static func setPrefs(_ p: InboxPrefs) -> APIRequest { .json("PUT", "\(base)/prefs", p.putBody) }

    /// `{changed, counts, seq}` (or `{row, counts, seq}`): the counts and seq.
    public static func counts(of answer: JSONValue?) -> (counts: InboxCounts, seq: UInt64)? {
        guard let a = answer, a.objectValue != nil, a["counts"]?.objectValue != nil else { return nil }
        return (InboxCounts(json: a["counts"]), seqOf(a))
    }
}

/// The app's copy of the person's live rows in one workspace — reconciled
/// by `seq` as the web's Inbox class does: a row is taken only when its seq
/// is at least the one held (answers that cross on the wire can't put a row
/// back into an older state), the counts from the answer with the highest
/// seq; a sweep's `reset` lists every live row, so a held row it doesn't
/// list, and that nothing newer has changed, is gone.
public struct InboxMirror: Sendable, Equatable {
    /// The live rows by id.
    public private(set) var rows: [String: InboxRow] = [:]
    /// Rows that left the live set, at the seq they left it.
    public private(set) var gone: [String: UInt64] = [:]
    /// …and how each ended, where xbind said (`local`: this app's own word).
    private var ended: [String: InboxState] = [:]
    /// The highest seq any answer carried: the next sweep's cursor.
    public private(set) var seq: UInt64 = 0
    public private(set) var counts = InboxCounts()
    private var countsSeq: UInt64 = 0
    private var hasCounts = false
    /// A full read happened (the list, or a sweep's reset): a row not held
    /// is not live.
    public private(set) var loaded = false

    public init() {}

    private func seenSeq(_ id: String) -> UInt64? {
        switch (rows[id]?.seq, gone[id]) {
        case let (r?, g?): return Swift.max(r, g)
        case let (r?, nil): return r
        case let (nil, g?): return g
        default: return nil
        }
    }

    /// One row as xbind says it is now — taken only when its seq is higher
    /// than the one held (the same seq is the same change, or one this app
    /// drew ahead of xbind's word). True when it changed what is held.
    @discardableResult
    public mutating func put(_ row: InboxRow) -> Bool {
        if let s = seenSeq(row.id), row.seq <= s { return false }
        if row.isLive {
            rows[row.id] = row
            gone[row.id] = nil
            ended[row.id] = nil
        } else {
            rows[row.id] = nil
            gone[row.id] = row.seq
            ended[row.id] = row.state
        }
        if row.seq > seq { seq = row.seq }
        return true
    }

    private mutating func takeCounts(_ c: InboxCounts, _ s: UInt64) {
        if !hasCounts || s >= countsSeq {
            counts = c
            countsSeq = s
            hasCounts = true
        }
    }

    /// A change's or a count's answer (`{counts, seq}`), or an event's.
    public mutating func apply(counts c: InboxCounts, seq s: UInt64) { takeCounts(c, s) }

    /// The full list of live rows (`GET /notifications?view=inbox`, every
    /// page): held rows it doesn't list, and that nothing newer changed,
    /// are gone. `seq` is the answer's.
    @discardableResult
    public mutating func apply(list items: [InboxRow], counts c: InboxCounts, seq s: UInt64) -> Bool {
        var changed = !loaded
        let ids = Set(items.map(\.id))
        for (id, r) in rows where !ids.contains(id) && r.seq <= s {
            // (a row the list doesn't name, that nothing after it changed: it left the inbox)
            rows[id] = nil
            gone[id] = s
            changed = true
        }
        for r in items where r.isLive { changed = put(r) || changed }
        if s > seq { seq = s }
        takeCounts(c, s)
        loaded = true
        return changed
    }

    /// A sweep's page.
    @discardableResult
    public mutating func apply(sweep: InboxSweep) -> Bool {
        if sweep.reset { return apply(list: sweep.items, counts: sweep.counts, seq: sweep.seq) }
        var changed = false
        for r in sweep.items { changed = put(r) || changed }
        if sweep.seq > seq { seq = sweep.seq }
        takeCounts(sweep.counts, sweep.seq)
        return changed
    }

    /// The person opened rows, drawn before xbind answers (the next sweep
    /// brings xbind's word): a quiet one is read; any other is `opened` and
    /// stands (`stands` false, an xbind with `inbox/1` alone: read too). The
    /// rows keep their seq, so xbind's next word on them replaces this.
    public mutating func open(_ ids: [String], stands: Bool, at: Int64) {
        for id in ids {
            guard var r = rows[id], r.state == .unread else { continue }
            if r.opened == 0 { r.opened = at }
            if !stands || r.level == .quiet { r.state = .read }
            rows[id] = r
        }
    }

    /// The person put rows away (row → the send they saw, 0: as it is): out
    /// of the inbox before xbind answers, and again after a list read before
    /// it was told. One sent again since is another notification, and stays;
    /// those are answered.
    @discardableResult
    public mutating func putAway(_ seen: [String: Int]) -> [String] {
        var again: [String] = []
        for (id, count) in seen {
            guard let r = rows[id] else { continue }
            if count > 0, r.count > count { again.append(id); continue }
            rows[id] = nil
            gone[id] = r.seq
            ended[id] = .dismissed
        }
        return again
    }

    /// The live rows, newest first (by `updated`, then seq).
    public var live: [InboxRow] {
        rows.values.sorted { a, b in
            a.updated != b.updated ? a.updated > b.updated : a.seq != b.seq ? a.seq > b.seq : a.id > b.id
        }
    }

    /// Whether xbind is known to have moved this row out of the inbox.
    public func left(_ id: String) -> Bool { rows[id] == nil && gone[id] != nil }

    /// Whether the `count`th send of a row is known to be over: an alert of it
    /// that arrives now came late (0: whichever send it is).
    public func isOver(_ id: String, count: Int) -> Bool {
        if let r = rows[id] { return r.state == .read && r.count >= count }
        return ended[id] != nil && count <= 1
    }

    /// How a row ended, where it is known (nil: it stands, or nobody said).
    public func end(_ id: String) -> InboxState? {
        if let r = rows[id] { return r.state == .read ? .read : nil }
        return ended[id]
    }
}

/// The person's preferences (protocol page §Preferences), as read: a cap
/// per source, quiet hours as stored, how a phone shows quiet rows, the caps
/// there are and the sources they have heard from.
public struct InboxPrefs: Sendable, Equatable {
    /// One source the person heard from (`known`).
    public struct Known: Sendable, Equatable, Identifiable {
        public var source: String
        public var sender: String
        public var tile: String
        public var last: Int64
        public var rows: Int
        public var id: String { source }

        public init(source: String, sender: String = "tile", tile: String = "", last: Int64 = 0, rows: Int = 0) {
            self.source = source
            self.sender = sender
            self.tile = tile
            self.last = last
            self.rows = rows
        }
    }

    public struct QuietHours: Sendable, Equatable {
        public var from: String
        public var to: String
        public var tz: String
    }

    /// source → `normal` | `quiet` | `off` (`all` is never stored).
    public var sources: [String: String]
    public var quietHours: QuietHours?
    /// How a phone shows quiet rows: `silent` (the default with `inbox/2`: in
    /// Notification Center, no sound, no banner) | `none` (not at all).
    public var phoneQuiet: String
    public var caps: [String]
    public var known: [Known]

    public init(sources: [String: String] = [:], quietHours: QuietHours? = nil, phoneQuiet: String = "",
                caps: [String] = InboxPrefs.allCaps, known: [Known] = []) {
        self.sources = sources
        self.quietHours = quietHours
        self.phoneQuiet = phoneQuiet
        self.caps = caps
        self.known = known
    }

    public static let allCaps = ["all", "normal", "quiet", "off"]

    public init?(json j: JSONValue) {
        guard j.objectValue != nil else { return nil }
        var src: [String: String] = [:]
        for (k, v) in j["sources"]?.objectValue ?? [:] { if let c = v.stringValue, !k.isEmpty { src[k] = c } }
        var qh: QuietHours?
        if let q = j["quietHours"], let f = q["from"]?.stringValue, let t = q["to"]?.stringValue {
            qh = QuietHours(from: f, to: t, tz: q["tz"]?.stringValue ?? "")
        }
        let caps = (j["caps"]?.arrayValue ?? []).compactMap(\.stringValue)
        let known: [Known] = (j["known"]?.arrayValue ?? []).compactMap { k in
            guard let s = k["source"]?.stringValue, !s.isEmpty else { return nil }
            return Known(source: s, sender: k["sender"]?.stringValue ?? "", tile: k["tile"]?.stringValue ?? "",
                         last: k["last"]?.intValue ?? 0, rows: Int(clamping: k["rows"]?.intValue ?? 0))
        }
        self.init(sources: src, quietHours: qh, phoneQuiet: j["phoneQuiet"]?.stringValue ?? "",
                  caps: caps.isEmpty ? Self.allCaps : caps, known: known)
    }

    /// A source's cap (`all` when none is stored).
    public func cap(_ source: String) -> String { sources[source] ?? "all" }

    /// The same preferences with `source` capped `cap` (`all` lifts it).
    public func setting(_ source: String, cap: String) -> InboxPrefs {
        var p = self
        p.sources[source] = cap == "all" ? nil : cap
        return p
    }

    /// The same preferences with quiet rows on the phones, or not at all.
    public func setting(phoneQuiet: String) -> InboxPrefs {
        var p = self
        p.phoneQuiet = phoneQuiet
        return p
    }

    /// `PUT` replaces: everything the person has, with the change — never
    /// `caps` or `known` (xbind's).
    public var putBody: JSONValue {
        var o: [String: JSONValue] = ["sources": .object(sources.mapValues(JSONValue.string))]
        if let q = quietHours {
            var h: [String: JSONValue] = ["from": .string(q.from), "to": .string(q.to)]
            if !q.tz.isEmpty { h["tz"] = .string(q.tz) }
            o["quietHours"] = .object(h)
        }
        if !phoneQuiet.isEmpty { o["phoneQuiet"] = .string(phoneQuiet) }
        return .object(o)
    }

    /// The sources a settings page offers caps for: every one the person
    /// heard from (newest first, as xbind lists them), then any capped one
    /// that has no rows any more (a tile muted long ago: its way back).
    public var listed: [Known] {
        var out = known
        let seen = Set(known.map(\.source))
        for s in sources.keys.sorted() where !seen.contains(s) {
            let sender = s == "xbin" || s == "wsagent" ? s : "tile"
            out.append(Known(source: s, sender: sender, tile: sender == "tile" ? s : ""))
        }
        return out
    }
}
