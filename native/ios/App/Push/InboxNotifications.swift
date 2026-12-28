import Foundation
import UIKit
import UserNotifications
import XbinCore

/// The notification inbox on the phone (D347, D438; docs/protocol/
/// notifications.md, native/spec/push.md): what the app does with the rows'
/// alerts, and what putting one away here does to its row.
///
/// - **Two surfaces** (`inbox/2`): a row that isn't quiet stands on the
///   phones until it is done or the person puts it away here; opening it,
///   being at its place, the web's own dismissal end nothing. A quiet one is
///   over once it was looked at, anywhere.
/// - **A tap** (or Open, Review…) opens the link — AppDelegate's router — and
///   tells xbind the row was opened. iOS took the alert; the row stays in the
///   list and on the badge.
/// - **Put away** (a swipe, a stack cleared, the list's Dismiss): the row
///   goes from the phones, now or when there is a connection
///   (``dismissed(_:)``, ``compare()``, ``tell(_:)``; PhoneAlerts keeps what
///   isn't told yet).
/// - **What ended** comes off the phone: after every sweep (each activation,
///   background refresh, a `notifications` event while the events socket is
///   up; XbinCore's InboxSweepRule), and by a background push naming rows
///   (`inbox.clear`) — best-effort, iOS rations them.
/// - **The banner** is held back at the very place (AppModel.isAt), and a
///   quiet one has none anywhere.
/// - **The badge**: the phones' own count, summed across workspaces; what the
///   extension adds to a push's `badge` is kept for it (AgentNoticeStore's
///   inbox adjust). A workspace nothing was read of keeps its last count.
///
/// All of it only where the workspace lists `inbox/1`: elsewhere the app is
/// what it was (AgentNotifications' badge and sweep). With `inbox/1` alone
/// opening a row ends it everywhere, and a swipe says nothing, as before.
@MainActor
final class InboxNotifications {
    static let shared = InboxNotifications()

    private var comparing: Task<Void, Never>?

    var group: String? { AppInfo.sharedKeychainGroup }

    /// Says what the person put away, reads what changed in `w`'s inbox,
    /// takes back the alerts of what ended, and sets the badge.
    func sweep(_ w: WorkspaceModel) async {
        await tell(w)
        guard w.inbox.enabled else { return }
        guard let began = await w.inbox.sweep() else { return }
        let delivered = await Self.delivered()
        let gone = InboxSweepRule.stale(delivered, app: w.id, mirror: w.inbox.mirror, sweptAt: began)
        if !gone.isEmpty {
            PhoneAlerts.shared.takeBack(gone)
            PushReceipts.removed(gone, delivered: delivered) { w.inbox.mirror.end($0) } // the received record (D394)
            #if DEBUG
            NSLog("xbin-inbox: took back %d notification(s) that ended in %@", gone.count, w.id)
            #endif
        }
        AgentNotifications.shared.updateBadge()
        // the place in front: the person is looking at it
        if UIApplication.shared.applicationState == .active { await w.inbox.readWhereShown() }
    }

    /// `w`'s badge, and what the extension is to add to a push's count for
    /// it; nil while nothing was read of it: its last count stands.
    func badge(_ w: WorkspaceModel) -> Int? {
        guard w.inbox.enabled else { return w.inbox.known ? w.needsYouCount : nil }
        guard w.inbox.mirror.loaded else { return nil }
        let n = w.inbox.badge
        AgentNoticeStore.setInboxAdjust(n - w.inbox.mirror.counts.badge, w.id, group: group)
        return n
    }

    /// A notification was opened (its tap, Open, Review…): xbind is told. Not
    /// for its other actions — Mute, Deny, Allow once, Reply act on the
    /// thing, and xbind resolves what they settle.
    func opened(info: [String: String], action: String) {
        guard [UNNotificationDefaultActionIdentifier, "open", AgentNotice.openAction, AgentNotice.reviewAction].contains(action),
              let nid = info["nid"], let app = info["app"], let w = AppModel.shared.workspace(app) else { return }
        Task { await TunnelManager.shared.inBackground { await w.inbox.markOpened(nid) } }
    }

    // MARK: Put away here

    /// iOS says the person put an alert away (`a`: the row it stood for): its
    /// row goes from this phone at once, xbind is told, and the rest of a
    /// stack cleared with it is looked for. Within the time iOS gives.
    func dismissed(_ a: PhoneAlert?) async {
        if let a { gone([a]) }
        await TunnelManager.shared.inBackground {
            if let a, let w = AppModel.shared.workspace(a.app) { await tell(w) }
            await compare()
        }
    }

    /// Finds what the person put away since the last time — Notification
    /// Center against the alerts this phone was handed (AlertLedger) — and
    /// tells xbind. At every run of the app: brought to the front, a
    /// background refresh, a background push, a swipe. It looks twice, some
    /// seconds apart: a tap takes an alert too, and says so a moment later.
    func compare() async {
        if let c = comparing { return await c.value }
        let c = Task {
            // (in the background iOS gives half a minute for all of it)
            for _ in 0..<(UIApplication.shared.applicationState == .background ? 3 : 5) {
                let p = await PushManager.shared.readPermission()
                let there = await PhoneAlerts.inCenter()
                let now = Date().timeIntervalSince1970
                guard let look = PhoneAlerts.shared.with({ $0.look(there, shown: p.keepsAlerts, summary: p.summary == .enabled, now: now) }) else { break }
                gone(look.away)
                guard look.again, !Task.isCancelled else { break }
                try? await Task.sleep(nanoseconds: UInt64((AlertLedger.settle + 0.2) * 1e9))
            }
            for id in PhoneAlerts.shared.with(\.waiting) ?? [] {
                if let w = AppModel.shared.workspace(id) { await tell(w) }
            }
        }
        comparing = c
        await c.value
        comparing = nil
    }

    /// What was put away goes from this phone's list and its badge, before
    /// xbind knows.
    private func gone(_ alerts: [PhoneAlert]) {
        guard !alerts.isEmpty else { return }
        for a in alerts { PushReceipts.dismissed(a) }
        for (app, of) in Dictionary(grouping: alerts, by: \.app) {
            // (an xbind with `inbox/1` alone has one state for every surface: the row stays as it is)
            guard let w = AppModel.shared.workspace(app), w.inbox.stands != false else { continue }
            if w.inbox.mirror.loaded {
                w.inbox.putAway(Dictionary(of.map { ($0.row, $0.count) }) { max($0, $1) })
            } else {
                let n = InboxBadge.putAway(of, count: AgentNoticeStore.counts(group: group)[app] ?? 0, adjust: AgentNoticeStore.inboxAdjust(app, group: group))
                AgentNoticeStore.setInboxAdjust(n.adjust, app, group: group)
                AgentNoticeStore.setCount(n.count, for: app, group: group)
            }
        }
        #if DEBUG
        NSLog("xbin-inbox: %d put away on this phone", alerts.count)
        #endif
        AgentNotifications.shared.updateBadge()
    }

    /// Tells `w`'s xbind the rows put away here that it doesn't know of yet.
    /// Without a connection they are kept. An xbind with `inbox/1` alone has
    /// one state for every surface: a swipe tells it nothing, as before.
    func tell(_ w: WorkspaceModel) async {
        guard let rows = PhoneAlerts.shared.with({ $0.untold(w.id) }), !rows.isEmpty, let stands = await w.inbox.learn() else { return }
        guard stands else {
            PhoneAlerts.shared.with { $0.forget(w.id, alerts: false, now: Date().timeIntervalSince1970) }
            return
        }
        await w.inbox.tell(rows)
        AgentNotifications.shared.updateBadge()
    }

    /// Put away in the app's own list: its alerts go too.
    func putAwayHere(_ rows: [String: Int], in w: WorkspaceModel) async {
        PhoneAlerts.shared.with { $0.putAway(app: w.id, rows: rows, now: Date().timeIntervalSince1970) }
        let ids = await Self.delivered().filter { $0.app == w.id && rows[$0.nid] != nil }
        PhoneAlerts.shared.takeBack(ids.map(\.identifier))
        for d in ids { PushReceipts.dismissed(PhoneAlert(id: d.identifier, app: w.id, row: d.nid, at: 0), inApp: true) }
        AgentNotifications.shared.updateBadge()
    }

    // MARK: Arriving

    /// How a notification that arrives with the app in front is presented:
    /// held back at the very place it is about, a quiet one in Notification
    /// Center alone (XbinCore's InboxPresence) — and not at all when its row
    /// was over before it came.
    func presentation(info: [String: String], quiet: Bool) async -> (shown: InboxPresentation, atPlace: Bool) {
        let app = info["app"]
        let active = UIApplication.shared.applicationState == .active
        let at = active ? await AppModel.shared.isAt(app: app, link: info["link"] ?? "") : false
        let w = app.flatMap { AppModel.shared.workspace($0) }
        if let w, let nid = info["nid"], w.inbox.mirror.isOver(nid, count: info["count"].flatMap(Int.init) ?? 0) { return (.nothing, at) }
        return (InboxPresence.presentation(quiet: quiet, atPlace: at, stands: w?.inbox.stands == true), at)
    }

    /// A background push that names rows whose alert is to go (`inbox.clear`):
    /// those notifications go, the badge follows, and a sweep confirms it.
    func cleared(_ opened: PushOpen.Opened) async -> UIBackgroundFetchResult {
        guard let c = InboxClear(opened.payload) else { return .noData }
        let delivered = await Self.delivered()
        let gone = InboxSweepRule.cleared(delivered, app: opened.appWorkspace, ids: c.ids)
        PhoneAlerts.shared.takeBack(gone)
        PushReceipts.removed(gone, delivered: delivered) { _ in nil }
        if let b = opened.payload.badge {
            let n = InboxBadge.adjusted(server: b, adjust: AgentNoticeStore.inboxAdjust(opened.appWorkspace, group: group))
            let total = AgentNoticeStore.setCount(n, for: opened.appWorkspace, group: group)
            UNUserNotificationCenter.current().setBadgeCount(total) { _ in }
        }
        await TunnelManager.shared.inBackground {
            if let w = AppModel.shared.workspace(opened.appWorkspace) { await sweep(w) }
            await compare()
        }
        return .newData
    }

    #if DEBUG
    /// The UI tests' reading of the phone (`-XbinInboxProbe YES`): each
    /// delivered notification as `title|thread|level|nid`, one a line, then
    /// `drawn=<title>|<pictures at its end>|<subtitle>|<the badge it carries>`
    /// of each, and
    /// `badge=<the count the app sets>`. A simulator's Springboard doesn't say a notification's thread or
    /// interruption level.
    func probe() async -> String {
        let notes: [String] = await withCheckedContinuation { (c: CheckedContinuation<[String], Never>) in
            UNUserNotificationCenter.current().getDeliveredNotifications { notes in
                c.resume(returning: notes.map { n in
                    let ct = n.request.content
                    let level: String
                    switch ct.interruptionLevel {
                    case .passive: level = "passive"
                    case .timeSensitive: level = "timeSensitive"
                    case .critical: level = "critical"
                    default: level = "active"
                    }
                    let line = "\(ct.title)|\(ct.threadIdentifier)|\(level)|\(ct.userInfo["nid"] as? String ?? "")"
                    return line + "\ndrawn=\(ct.title)|\(ct.attachments.count)|\(ct.subtitle)|\(ct.badge.map { "\($0)" } ?? "-")"
                })
            }
        }
        return (notes.sorted() + ["badge=\(AgentBadge.total(AgentNoticeStore.counts(group: group)))"]).joined(separator: "\n")
    }
    #endif

    static func delivered() async -> [InboxDelivered] {
        await withCheckedContinuation { (c: CheckedContinuation<[InboxDelivered], Never>) in
            UNUserNotificationCenter.current().getDeliveredNotifications { notes in
                c.resume(returning: notes.compactMap { n in
                    let info = n.request.content.userInfo
                    guard let nid = info["nid"] as? String, !nid.isEmpty else { return nil }
                    return InboxDelivered(identifier: n.request.identifier, app: info["app"] as? String ?? "", nid: nid, date: n.date)
                })
            }
        }
    }
}
