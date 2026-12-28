import Foundation

// Putting an alert away on the phone (D438; native/spec/push.md §4 step 7):
// iOS tells the app of an alert swiped away (`customDismissAction`), but of
// one alone of a stack cleared together. So the phone keeps which alerts it
// was handed — the extension writes each it delivers, the app what it finds
// in Notification Center — and at every run the app compares: one that is
// gone from there, and that neither the app nor iOS took away for another
// reason, is one the person put away. What the person put away is told to
// xbind by row and send, when there is a connection, however late.
//
// Wrongly taking an alert for put away hides something that waits; missing
// one leaves it on the badge until the app is opened. So every doubt keeps
// it: an alert younger than a moment, one iOS may have expired (a week), a
// phone that shows nothing in Notification Center, a new install, another
// phone, a new version. Foundation only, tested on Linux; the stores and the
// system's side are Shared/PushReceived.swift and App/Push/PhoneAlerts.swift.

/// The alert of a row, as this phone was handed it.
public struct PhoneAlert: Sendable, Equatable, Codable {
    /// The notification's identifier: a new send of the row keeps it.
    public var id: String
    /// The app's workspace id.
    public var app: String
    public var row: String
    /// The send (the row's `count`; 0: not said).
    public var count: Int
    /// Seconds since 1970: when it was delivered.
    public var at: Double
    /// It isn't quiet: the badge counts it.
    public var counted: Bool

    public init(id: String, app: String, row: String, count: Int = 0, at: Double, counted: Bool = true) {
        self.id = id
        self.app = app
        self.row = row
        self.count = count
        self.at = at
        self.counted = counted
    }

    /// From what the extension left in a notification (nil: it has no row).
    public init?(id: String, info: [String: String], at: Double, quiet: Bool) {
        guard let row = info["nid"], PushPayload.isRowID(row), let app = info["app"], !app.isEmpty else { return nil }
        self.init(id: id, app: app, row: row, count: info[NoticePress.countKey].flatMap(Int.init) ?? 0, at: at, counted: !quiet)
    }

    enum CodingKeys: String, CodingKey { case id = "i", app = "w", row = "r", count = "c", at = "t", counted = "b" }
}

/// What the extension writes: the newest alerts it delivered, numbered, so
/// the app takes each once however often it reads them.
public struct DeliveredAlerts: Sendable, Equatable, Codable {
    public static let capacity = 64

    public struct Item: Sendable, Equatable, Codable {
        var n: Int
        var a: PhoneAlert
    }

    public private(set) var items: [Item] = []
    private var last = 0

    public init() {}

    /// From what was stored; anything unreadable is an empty one.
    public init(data: Data?) {
        self = data.flatMap { try? JSONDecoder().decode(DeliveredAlerts.self, from: $0) } ?? DeliveredAlerts()
    }

    public var data: Data { (try? JSONEncoder().encode(self)) ?? Data() }
    /// The newest one's number.
    public var through: Int { last }

    public mutating func add(_ a: PhoneAlert) {
        last += 1
        items.append(Item(n: last, a: a))
        if items.count > Self.capacity { items.removeFirst(items.count - Self.capacity) }
    }
}

/// The app's own book: the alerts Notification Center should hold, and what
/// the person put away that xbind doesn't know yet.
public struct AlertLedger: Sendable, Equatable, Codable {
    /// Seconds an alert must have been missing before it is put away: a tap
    /// takes it from Notification Center too, and its own word may come a
    /// moment after.
    public static let settle: Double = 4
    /// Seconds a delivered alert may take to be there.
    public static let arriving: Double = 15
    /// iOS lets go of an alert after a week by itself.
    public static let expiry: Double = 6.5 * 86400
    /// What was put away and could not be told is let go after this (a row
    /// lives no longer in history).
    static let keep: Double = 30 * 86400

    struct Untold: Sendable, Equatable, Codable {
        var c: Int
        var t: Double
    }

    /// The phone and the build it was written on.
    private var device: String
    private var build: String
    /// How far the extension's were taken (-1: not yet: those before are nothing to go by).
    private var taken = -1
    public private(set) var alerts: [String: PhoneAlert] = [:]
    private var untold: [String: [String: Untold]] = [:]
    /// Seen missing, and since when: this run's alone.
    private var missing: [String: Double] = [:]
    /// What went for another reason, and when (this run's): Notification
    /// Center may still list it for a moment.
    private var went: [String: Double] = [:]
    /// Found in Notification Center at least once.
    private var seen: Set<String> = []

    enum CodingKeys: String, CodingKey { case device, build, taken, alerts, untold, seen }

    /// What was stored, for this phone and this build of the app: another
    /// phone's (a restored backup, the app installed again) is no book of
    /// this Notification Center, and one from before an update may not be;
    /// what was put away stays to be told.
    public init(data: Data?, device: String, build: String, now: Double) {
        if let data, var l = try? JSONDecoder().decode(AlertLedger.self, from: data), l.device == device {
            if l.build != build {
                l.alerts = [:]
                l.seen = []
                l.taken = -1
                l.build = build
            }
            for (w, rows) in l.untold { l.untold[w] = rows.filter { now - $0.value.t < Self.keep } }
            self = l
        } else {
            self.device = device
            self.build = build
        }
    }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        device = try c.decode(String.self, forKey: .device)
        build = try c.decode(String.self, forKey: .build)
        taken = try c.decode(Int.self, forKey: .taken)
        alerts = try c.decode([String: PhoneAlert].self, forKey: .alerts)
        untold = try c.decode([String: [String: Untold]].self, forKey: .untold)
        seen = try c.decode(Set<String>.self, forKey: .seen)
    }

    public var data: Data { (try? JSONEncoder().encode(self)) ?? Data() }

    /// Takes what the extension delivered since the last time. Before
    /// anything else is done with the book: an alert that was tapped before
    /// the app read of it would come back as one that is missing.
    public mutating func take(_ d: DeliveredAlerts) {
        if taken < 0 { taken = d.through; return }
        guard !d.items.isEmpty else { return } // (nothing, or nothing readable: neither says what was taken)
        defer { taken = d.through }
        let from = d.through < taken ? 0 : taken // (started again: all of them are new)
        for i in d.items where i.n > from { put(i.a) }
    }

    /// A new alert under an identifier takes the old one's place: the
    /// person put nothing away.
    private mutating func put(_ a: PhoneAlert) {
        if let old = alerts[a.id], old.at > a.at { return }
        if let w = went[a.id], a.at <= w { return }
        if alerts[a.id]?.at != a.at { seen.remove(a.id) }
        alerts[a.id] = a
        missing[a.id] = nil
    }

    /// Alerts that went for another reason than the person putting them
    /// away: tapped, a button pressed, held back, taken back by the app.
    public mutating func left(_ ids: some Sequence<String>, now: Double) {
        for id in ids {
            alerts[id] = nil
            missing[id] = nil
            seen.remove(id)
            went[id] = now
        }
        if went.count > 500 { went = went.filter { now - $0.value < 60 } }
    }

    /// iOS says the person put `a` away.
    public mutating func putAway(_ a: PhoneAlert, now: Double) {
        left([a.id], now: now)
        note(a.app, a.row, a.count, now)
    }

    /// Put away in the app itself (its list's Dismiss).
    public mutating func putAway(app: String, rows: [String: Int], now: Double) {
        for (r, c) in rows { note(app, r, c, now) }
        left(alerts.values.filter { $0.app == app && rows[$0.row] != nil }.map(\.id), now: now)
    }

    private mutating func note(_ app: String, _ row: String, _ count: Int, _ now: Double) {
        let was = untold[app]?[row]
        untold[app, default: [:]][row] = Untold(c: Swift.max(count, was?.c ?? 0), t: now)
    }

    /// What a comparison came to.
    public struct Look: Sendable, Equatable {
        /// Put away by the person since the last one.
        public var away: [PhoneAlert] = []
        /// Something is missing that can't be judged yet: look again shortly.
        public var again = false
    }

    /// Compares the book with what Notification Center holds now (`there`:
    /// every notification of the app's, those without a row too, by
    /// identifier). `shown`: the person lets this app's notifications stay
    /// there — else their absence says nothing. `summary`: iOS keeps some for
    /// its summary and hands them over later: only one that was there once
    /// can be missing.
    public mutating func look(_ there: [String: PhoneAlert?], shown: Bool, summary: Bool, now: Double) -> Look {
        for (id, a) in there {
            missing[id] = nil
            if let a { put(a) } else { left([id], now: now) } // (another notification took its identifier)
            if alerts[id] != nil { seen.insert(id) }
        }
        var out = Look()
        let present = Set(there.keys)
        for (id, a) in alerts where !present.contains(id) {
            guard shown else { left([id], now: now); continue }
            let age = now - a.at
            if age >= Self.expiry { left([id], now: now); continue }
            if summary, !seen.contains(id) { continue }
            if age < Self.arriving, !seen.contains(id) { out.again = true; continue }
            guard let since = missing[id] else { missing[id] = now; out.again = true; continue }
            if now - since < Self.settle { out.again = true; continue }
            putAway(a, now: now)
            out.away.append(a)
        }
        out.away.sort { ($0.at, $0.id) < ($1.at, $1.id) }
        return out
    }

    // MARK: Telling xbind

    /// What `app`'s xbind is still to be told: rows, each with the send the
    /// person saw (0: not known).
    public func untold(_ app: String) -> [String: Int] { (untold[app] ?? [:]).mapValues(\.c) }

    public var waiting: [String] { untold.filter { !$0.value.isEmpty }.keys.sorted() }

    /// xbind took `rows` (as they were sent: a later putting away of one stays to be told).
    public mutating func told(_ app: String, _ rows: [String: Int]) {
        for (r, c) in rows where untold[app]?[r]?.c == c { untold[app]?[r] = nil }
        if untold[app]?.isEmpty == true { untold[app] = nil }
    }

    /// Nothing more of these rows: brought back, or sent again since.
    public mutating func forget(_ app: String, rows: some Sequence<String>) {
        for r in rows { untold[app]?[r] = nil }
        if untold[app]?.isEmpty == true { untold[app] = nil }
    }

    /// Nothing of a workspace: removed, or an xbind where a dismissal is
    /// every surface's (`inbox/1` alone: a swipe on the phone tells nothing).
    public mutating func forget(_ app: String, alerts too: Bool, now: Double) {
        untold[app] = nil
        if too { left(alerts.values.filter { $0.app == app }.map(\.id), now: now) }
    }
}
