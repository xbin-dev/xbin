import Foundation

// The inbox on the phone (D347, D438; docs/protocol/notifications.md, native/
// spec/push.md §2–§4): how a push that carries its row is drawn (the
// interruption level from its level, its thread per source and group, the
// subtitle, the badge), which place a notification is about and when the
// person is AT it (the foreground banner held back), which delivered
// notifications a sweep takes off the phone, the badge across the inbox and
// Needs you, and the inbox's words. Foundation only, tested on Linux; the
// extension (NotificationService, Shared/PushDraw.swift) and the app
// (App/Push/InboxNotifications.swift) are glue around it.

// MARK: - Drawing a push

/// How a notification interrupts (UNNotificationInterruptionLevel's cases
/// this app uses: never critical, which Apple grants for health and safety).
public enum InboxInterruption: String, Sendable, Equatable {
    case passive, active, timeSensitive
}

/// What the extension draws beyond the title and body.
public struct InboxNoticeLook: Sendable, Equatable {
    public var interruption: InboxInterruption
    /// UNNotificationContent.relevanceScore (0…1): what the system's summary
    /// puts first.
    public var relevance: Double
    /// No sound for a quiet one delivered silently.
    public var sound: Bool
    public var threadID: String
    /// The workspace and the tile: "Calendar in Acme", or the workspace.
    public var subtitle: String
}

public enum InboxNotice {
    /// The interruption level a row's level asks for: important →
    /// time-sensitive (it breaks through a Focus the person lets it),
    /// normal → active, quiet → passive (it waits in Notification Center: no
    /// sound, no banner). No level (an older xbind): active, as before.
    public static func interruption(_ level: InboxLevel?) -> InboxInterruption {
        switch level {
        case .important?: return .timeSensitive
        case .quiet?: return .passive
        default: return .active
        }
    }

    public static func relevance(_ i: InboxInterruption) -> Double {
        switch i {
        case .timeSensitive: return 1
        case .active: return 0.5
        case .passive: return 0.1
        }
    }

    /// The stronger of two (the workspace agent's approvals are drawn
    /// time-sensitive by D241 whatever level xbind stored them at).
    public static func max(_ a: InboxInterruption, _ b: InboxInterruption) -> InboxInterruption {
        let rank: (InboxInterruption) -> Int = { $0 == .passive ? 0 : $0 == .active ? 1 : 2 }
        return rank(a) >= rank(b) ? a : b
    }

    /// The subtitle: where it comes from — the tile a `c/<tile>/…` link
    /// names, in the workspace ("Calendar in Acme"); the workspace alone for
    /// everything else (xbind's own, an agent session's: their title names
    /// the thing). Each part as the person knows it: the tile's last path
    /// part humanized (the extension has no catalog), the app's title for
    /// the workspace.
    public static func subtitle(link: String, workspace: String?) -> String {
        let ws = (workspace ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        guard case .tile(let t, _) = InboxPlace(link: link), !t.isEmpty else { return ws }
        let name = TileInfo.humanize(t)
        return ws.isEmpty ? name : "\(name) in \(ws)"
    }

    /// Everything the extension draws from the payload's inbox fields, for
    /// workspace `title` (the app's name for it).
    public static func look(_ p: PushPayload, workspaceTitle title: String?) -> InboxNoticeLook {
        let i = interruption(p.level)
        return InboxNoticeLook(interruption: i, relevance: relevance(i), sound: i != .passive, threadID: p.threadID,
                               subtitle: p.id.isEmpty && p.level == nil ? (title ?? "") : subtitle(link: p.link, workspace: title))
    }
}

// MARK: - Places

/// What a notification — a row — is about: the place its link names.
public enum InboxPlace: Sendable, Hashable {
    /// `c/<tile>/[#fragment]`: the tile, at the fragment ("" the tile itself).
    case tile(String, fragment: String)
    /// `agent/<session>`.
    case session(String)
    /// `term/<session>` (no notification links one today; a link may).
    case terminal(String)
    /// `agent-jobs/<job>`.
    case job(String)
    /// `xbin/<page>` (the inbox itself: `xbin/inbox`).
    case page(XbindPage)
    /// `xbin/agent#…`: one thing of the workspace agent's.
    case workspaceAgent(AgentRoute)
    /// No link, or one this app doesn't know: the workspace.
    case workspace

    public init(link: String) {
        switch PushPayload(ws: "", kind: "", title: "", link: link).deepLink(appWorkspace: "w") {
        case .tile(_, let t, let f): self = .tile(t, fragment: Self.normal(f))
        case .agent(_, let s): self = .session(s)
        case .terminal(_, let s): self = .terminal(s)
        case .agentJob(_, let j): self = .job(j)
        case .page(_, let p): self = .page(p)
        case .workspaceAgent(_, let r): self = .workspaceAgent(r)
        default: self = .workspace
        }
    }

    /// A fragment or a document's hash as places compare them: without its
    /// `#`, percent-decoded.
    public static func normal(_ f: String?) -> String {
        var s = f ?? ""
        if s.hasPrefix("#") { s.removeFirst() }
        return s.removingPercentEncoding ?? s
    }
}

/// What a window shows, as the banner rule reads it: the tile in front and
/// where in it the person is now (a native view's document hash, which the
/// agent template keeps at its place: `c=102`; else the fragment it was
/// opened at), the agent session, the scheduled job, xbind's page.
public struct InboxShown: Sendable, Equatable {
    public var tile: String?
    public var hash: String?
    public var session: String?
    public var terminal: String?
    public var job: String?
    public var page: XbindPage?

    public init(tile: String? = nil, hash: String? = nil, session: String? = nil, terminal: String? = nil, job: String? = nil,
                page: XbindPage? = nil) {
        self.tile = tile
        self.hash = hash
        self.session = session
        self.terminal = terminal
        self.job = job
        self.page = page
    }
}

public enum InboxPresence {
    /// Whether the person is AT `place` — the same conversation, session,
    /// job or page, not merely the same tile — so a notification about it
    /// needs no banner (push.md §4 step 5). A tile-wide notification (no
    /// fragment) is at the tile. Where the app can't tell, it isn't: a
    /// banner too many beats one missed.
    public static func isAt(_ place: InboxPlace, _ shown: InboxShown) -> Bool {
        switch place {
        case .tile(let t, let f):
            guard let st = shown.tile, st == t else { return false }
            return f.isEmpty || InboxPlace.normal(shown.hash) == f
        case .session(let s): return shown.session == s
        case .terminal(let s): return shown.terminal == s
        case .job(let j): return shown.job == j
        case .page(let p): return shown.page == p
        case .workspaceAgent, .workspace: return false
        }
    }

    /// The live rows the person is looking at the place of, that xbind isn't
    /// told of yet (each row's own link at the place shown) — the web's
    /// chrome does the same for its places. A quiet one is read by it; any
    /// other is `opened`, once, and stands (`stands` false, an xbind with
    /// `inbox/1` alone: read too).
    public static func toRead(_ shown: InboxShown, in rows: some Sequence<InboxRow>, stands: Bool) -> [String] {
        rows.filter { unseen($0, stands: stands) && isAt(InboxPlace(link: $0.link), shown) }.map(\.id)
    }

    /// …of the place `link` names.
    public static func toRead(link: String, in rows: some Sequence<InboxRow>, stands: Bool) -> [String] {
        let place = InboxPlace(link: link)
        return rows.filter { unseen($0, stands: stands) && InboxPlace(link: $0.link) == place }.map(\.id)
    }

    private static func unseen(_ r: InboxRow, stands: Bool) -> Bool {
        r.isUnread && (!stands || r.level == .quiet || r.opened == 0)
    }

    /// How a notification that arrives with the app in front is presented.
    /// A quiet one waits in Notification Center; at the very place it is
    /// about there is no banner — a quiet one is read there and gone, any
    /// other waits in Notification Center until it is done or put away
    /// (`stands` false: gone too, as before).
    public static func presentation(quiet: Bool, atPlace: Bool, stands: Bool) -> InboxPresentation {
        if atPlace { return quiet || !stands ? .nothing : .list }
        return quiet ? .list : .banner
    }
}

public enum InboxPresentation: Sendable, Equatable {
    /// A banner with its sound, and Notification Center.
    case banner
    /// Notification Center alone.
    case list
    case nothing
}

// MARK: - Taking delivered notifications back

/// A notification the phone still shows, as the sweep reads it.
public struct InboxDelivered: Sendable, Equatable {
    public var identifier: String
    /// The app's workspace id (`userInfo.app`).
    public var app: String
    /// Its row (`userInfo.nid`; "" none: an older xbind's, or not a row).
    public var nid: String
    public var date: Date

    public init(identifier: String, app: String, nid: String, date: Date) {
        self.identifier = identifier
        self.app = app
        self.nid = nid
        self.date = date
    }
}

/// Why an alert was taken back, for the received record (D394).
public enum InboxTaken: String, Sendable, CaseIterable {
    case read, done, expired, dismissed
    /// A clearing push named it, or the row is simply gone.
    case cleared

    public init(_ s: InboxState?) {
        switch s {
        case .read?: self = .read
        case .resolved?: self = .done
        case .expired?: self = .expired
        case .dismissed?: self = .dismissed
        default: self = .cleared
        }
    }
}

public enum InboxSweepRule {
    /// The identifiers of `app`'s delivered notifications that ended, after a
    /// sweep that began at `sweptAt`: their row is read (a quiet one; any,
    /// where the xbind lists `inbox/1` alone), or xbind moved it out of the
    /// phones' inbox (resolved, expired, put away on another phone), or — the
    /// mirror holding every live row — it isn't live, for one delivered
    /// before the sweep began (a newer one may be a row the sweep hasn't seen
    /// yet). Put away or opened on the web it stands. Notifications without a
    /// row stay.
    public static func stale(_ delivered: [InboxDelivered], app: String, mirror m: InboxMirror, sweptAt: Date) -> [String] {
        delivered.filter { d in
            guard d.app == app, !d.nid.isEmpty else { return false }
            if let r = m.rows[d.nid] { return r.state != .unread }
            if m.left(d.nid) { return true }
            return m.loaded && d.date < sweptAt
        }.map(\.identifier)
    }

    /// The identifiers a clearing push (`inbox.clear`) names in `app`.
    public static func cleared(_ delivered: [InboxDelivered], app: String, ids: [String]) -> [String] {
        let s = Set(ids)
        return delivered.filter { $0.app == app && !$0.nid.isEmpty && s.contains($0.nid) }.map(\.identifier)
    }
}

/// A background push that names rows whose alert is to go (kind
/// `inbox.clear`; its `inbox` member `{v: 1, ids, seq?}`, the payload's
/// `badge`; xbind names at most 24, one push every 30 s per device). The
/// app registers kind `inbox` only where `inbox/1` is listed; it takes
/// those notifications off the phone and sets the badge. At most `maxIDs`
/// are read.
public struct InboxClear: Sendable, Equatable {
    public static let kind = "inbox.clear"
    public static let maxIDs = 64

    public var ids: [String]
    public var seq: UInt64

    public init?(_ p: PushPayload) {
        guard p.kind == Self.kind, let m = p.inbox, m.objectValue != nil, m["v"]?.intValue == 1 else { return nil }
        ids = Array((m["ids"]?.arrayValue ?? []).compactMap(\.stringValue).filter { !$0.isEmpty && $0.count <= 64 }.prefix(Self.maxIDs))
        seq = UInt64(clamping: Swift.max(0, m["seq"]?.intValue ?? 0))
    }
}

// MARK: - The badge

/// Something Needs you lists — an agent session that waits, a request or a
/// change set of the workspace agent's — as the inbox's rows name it.
public enum InboxNeed: Sendable, Hashable {
    case session(String)
    case request(String)
    case changeset(String)
    case other(String)

    /// The need a waiting row stands for, by its link: `agent/<session>`,
    /// `xbin/agent#r=<id>`, `#cs=<id>` (nil: none Needs you lists).
    ///
    /// xbind makes a row for each of these within seconds (D438's table);
    /// `other` is what no row says.
    public static func of(_ row: InboxRow) -> InboxNeed? {
        guard row.needs else { return nil }
        switch InboxPlace(link: row.link) {
        case .session(let s): return .session(s)
        case .workspaceAgent(.request(let id)): return .request(id)
        case .workspaceAgent(.changeset(let id)): return .changeset(id)
        default: return nil
        }
    }
}

public enum InboxBadge {
    /// One workspace's badge: the live rows that are counted (unread, not
    /// quiet) or wait, and what Needs you lists — each once: a waiting row
    /// that stands for something Needs you lists is that thing, counted
    /// once however many rows stand for it.
    ///
    /// `stands` (the app's badge with `inbox/2`): the phones' own count, xbind's
    /// `counts.badge` — the rows. A thing Needs you lists whose row the person
    /// put away here isn't counted; what has no row at all (`other`) is added.
    public static func count(rows: some Sequence<InboxRow>, needs: Set<InboxNeed>, stands: Bool) -> Int {
        if stands {
            let rowless = needs.filter { if case .other = $0 { return true }; return false }
            return AgentBadge.clamp(rows.reduce(0) { $0 + ($1.inBadge ? 1 : 0) } + rowless.count)
        }
        var n = 0
        for r in rows where r.inBadge {
            if let need = InboxNeed.of(r), needs.contains(need) { continue }
            n += 1
        }
        return AgentBadge.clamp(n + needs.count)
    }

    /// A workspace's count and the extension's difference for it after the
    /// person put `alerts` away with nothing read of the workspace (the app
    /// woken with no connection): each counted row once. xbind's next push
    /// still counts them until it is told.
    public static func putAway(_ alerts: [PhoneAlert], count: Int, adjust: Int) -> (count: Int, adjust: Int) {
        let n = Set(alerts.filter(\.counted).map(\.row)).count
        return (Swift.max(0, count - n), adjust - n)
    }

    /// The extension's count for a workspace from a push's `badge` (xbind's
    /// `counts.badge`) and the app's last difference to it (Needs you's
    /// things without a row, rows that stand for one thing): never below 0.
    public static func adjusted(server: Int, adjust: Int) -> Int { AgentBadge.clamp(server + adjust) }

    /// The badge an alert may carry for `total`: never 0. An alert that says 0
    /// makes iOS empty the app's Notification Center as it takes the number off
    /// the icon (iOS 27, measured; `setBadgeCount(0)` doesn't) — and 0 is
    /// the usual count beside a quiet one, which would go with all the others,
    /// and be taken for put away. nil: the icon is set to none another way.
    public static func carried(_ total: Int) -> Int? { total > 0 ? AgentBadge.clamp(total) : nil }

    /// Whether a push's `badge` is older than the one last taken (`newest`: its
    /// row): pushes may arrive in another order than they were sent, and the
    /// first send of a row has the row's own time, which its id sorts by.
    public static func isOutdated(row: String, count: Int, newest: String) -> Bool {
        count == 1 && row.count == newest.count && row < newest
    }
}

// MARK: - The inbox's list

/// The inbox section's list: what waits for the person, what they must know,
/// what finished — each newest first, important ones before.
public struct InboxPart: Sendable, Equatable, Identifiable {
    public var sort: InboxSort
    public var rows: [InboxRow]
    public var id: Int { sort.rawValue }
}

public enum InboxList {
    static func rank(_ r: InboxRow) -> Int { r.state == .unread ? (r.level == .important ? 2 : 1) : 0 }
    static func newer(_ a: InboxRow, _ b: InboxRow) -> Bool {
        a.updated != b.updated ? a.updated > b.updated : a.seq != b.seq ? a.seq > b.seq : a.id > b.id
    }
    static func byRank(_ a: InboxRow, _ b: InboxRow) -> Bool { rank(a) != rank(b) ? rank(a) > rank(b) : newer(a, b) }

    public static func parts(_ rows: [InboxRow]) -> [InboxPart] {
        InboxSort.allCases.compactMap { s in
            let of = rows.filter { $0.sort == s }.sorted(by: byRank)
            return of.isEmpty ? nil : InboxPart(sort: s, rows: of)
        }
    }

    /// The rows the inbox section shows: the live ones, but not a waiting
    /// row that stands for something Needs you already lists above it.
    public static func shown(_ live: [InboxRow], needs: Set<InboxNeed>) -> [InboxRow] {
        live.filter { r in InboxNeed.of(r).map { !needs.contains($0) } ?? true }
    }
}

// MARK: - Words

/// The inbox's words, the web's where the web has them (web/bx-inbox.js,
/// web/inbox-prefs.js).
public enum InboxWords {
    public static let section = "Notifications"
    public static let history = "History"
    public static let historyFooter = "What you dismiss, what its source settles and what expires stays here for 30 days."
    public static let historyEmpty = "Nothing in History."
    public static let markAllRead = "Mark all read"
    public static let dismiss = "Dismiss"
    public static let dismissAll = "Dismiss all"
    public static let restore = "Restore"
    public static let markRead = "Mark read"

    /// A source as people know it: a tile's title (else its last part
    /// humanized), xbin, their workspace agent.
    public static func source(_ source: String, title: String? = nil) -> String {
        switch source {
        case "xbin": return "xbin"
        case "wsagent": return "Your workspace agent"
        default:
            if let t = title?.trimmingCharacters(in: .whitespacesAndNewlines), !t.isEmpty { return t }
            return source.isEmpty ? "Workspace" : TileInfo.humanize(source)
        }
    }

    /// What a source sends, for xbind's own (the settings' second line).
    public static func sender(_ sender: String) -> String {
        switch sender {
        case "xbin": return "Agent sessions and scheduled jobs"
        case "wsagent": return "Requests, questions and reports"
        default: return ""
        }
    }

    /// A part's heading (web/bx-inbox.js's filters).
    public static func part(_ s: InboxSort) -> String {
        switch s {
        case .waits: return "Needs you"
        case .know: return "Take note"
        case .finished: return "Quiet"
        }
    }

    /// A row's level and state, spoken (its glyph's label).
    public static func spoken(_ r: InboxRow) -> String {
        var parts = [r.isNew ? "New" : "Opened"]
        if r.level == .important { parts.append("Important") }
        if r.level == .quiet { parts.append("Quiet") }
        if r.needs { parts.append("needs you") }
        return parts.joined(separator: ", ")
    }

    /// A history row's state.
    public static func state(_ s: InboxState) -> String {
        switch s {
        case .dismissed: return "Dismissed"
        case .resolved: return "Resolved"
        case .expired: return "Expired"
        case .read: return "Read"
        case .unread: return "Unread"
        case .other(let x): return x.prefix(1).uppercased() + x.dropFirst()
        }
    }

    /// How a row in History ended, and where: "Dismissed on this iPhone",
    /// "Done". `device`: this one's id. A row the phones put away that still
    /// stands on the web says so in a second fact.
    public static func ended(_ r: InboxRow, device: String, noun: DeviceNoun) -> [String] {
        var out: [String] = []
        switch r.state {
        case .dismissed:
            if r.via == "auto" || r.via == "limit" { out.append("Expired") } // (a quiet one's week, or room for newer ones)
            else if r.via == "web" { out.append("Dismissed on the web") }
            else if !device.isEmpty, r.via == "device:" + device { out.append("Dismissed on this \(noun.name)") }
            else if r.via.hasPrefix("device") { out.append("Dismissed on another device") }
            else { out.append(state(r.state)) }
            if r.standsOnWeb { out.append("Still on the web") }
        case .resolved: out.append("Done")
        default: out.append(state(r.state))
        }
        return out
    }

    /// How quiet rows come to the phones, as the person picks it.
    public static let phoneQuiet: [(value: String, name: String)] = [("silent", "Without a sound"), ("none", "Not at all")]

    /// A cap, as the person picks it: its name and what it means.
    public static func cap(_ c: String) -> (name: String, means: String) {
        switch c {
        case "normal": return ("Up to normal", "An important one comes as normal: counted, a banner")
        case "quiet": return ("Quiet", "Kept in your inbox, not counted: no banner, never pushed to your phone")
        case "off": return ("Off", "Nothing kept or pushed from it")
        default: return ("All", "As its source sends them: important ones are time-sensitive")
        }
    }

    /// A source capped quiet or off: what a notification's "Mute this tile" did.
    public static func muted(_ cap: String) -> Bool { cap == "quiet" || cap == "off" }

    /// Quiet hours as xbind stores them, truthfully: nothing follows them yet.
    public static func quietHours(_ q: InboxPrefs.QuietHours?) -> (value: String, note: String) {
        guard let q else { return ("Not set", "Set on the web. Notifications don't follow quiet hours yet.") }
        let tz = q.tz.isEmpty ? "UTC" : q.tz
        return ("\(q.from)–\(q.to) \(tz)", "Stored with your settings. Notifications don't follow them yet: they still arrive during these hours.")
    }

    /// Unix seconds as a short age: now, 5m, 3h, 2d, then the date (the web's `ago`).
    public static func ago(_ at: Int64, now: Date = Date(), calendar: Calendar = .current) -> String {
        guard at > 0 else { return "" }
        let s = Swift.max(0, now.timeIntervalSince1970 - Double(at))
        if s < 45 { return "now" }
        if s < 3600 { return "\(Swift.max(1, Int((s / 60).rounded())))m" }
        if s < 86400 { return "\(Int(s / 3600))h" }
        if s < 7 * 86400 { return "\(Int(s / 86400))d" }
        let d = Date(timeIntervalSince1970: TimeInterval(at))
        let months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"]
        let c = calendar.dateComponents([.year, .month, .day], from: d)
        let y = calendar.component(.year, from: now)
        let m = months[Swift.max(0, Swift.min(11, (c.month ?? 1) - 1))]
        return "\(m) \(c.day ?? 1)" + (c.year != y ? " \(c.year ?? y)" : "")
    }
}
