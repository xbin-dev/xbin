import Foundation
import UIKit
import UserNotifications
import XbinCore

/// The notification inbox on the phone (D347; docs/protocol/notifications.md,
/// native/spec/push.md): what the app does with the rows' notifications.
///
/// - **A tap** (or Open, Review…) opens the link — AppDelegate's router, as
///   before — and tells xbind the row was opened (`POST /notifications/<id>/
///   read`): read on every device, the web's popup closes and its count drops.
/// - **Handled elsewhere** comes off the phone: after every sweep (each
///   activation, background refresh, a `notifications` event while the
///   events socket is up) the delivered notifications whose rows are read,
///   dismissed, resolved or expired are removed (XbinCore's InboxSweepRule);
///   and a background push naming rows (`inbox.clear`, at most one every
///   30 s per device) removes those — best-effort, iOS rations them.
/// - **The banner** is held back only where the person is at the very
///   place (AppModel.isAt: the conversation, the session, the job).
/// - **The badge**: the inbox and Needs you, each thing once (InboxBadge),
///   summed across workspaces; what the extension adds to a push's `badge`
///   is kept for it (AgentNoticeStore's inbox adjust).
///
/// All of it only where the workspace lists `inbox/1`: elsewhere the app
/// is what it was (AgentNotifications' badge and sweep).
@MainActor
final class InboxNotifications {
    static let shared = InboxNotifications()

    var group: String? { AppInfo.sharedKeychainGroup }

    /// Reads what changed in `w`'s inbox, takes back the delivered
    /// notifications that were handled elsewhere, and sets the badge.
    func sweep(_ w: WorkspaceModel) async {
        guard w.inbox.enabled else { return }
        guard let began = await w.inbox.sweep() else { return }
        let delivered = await Self.delivered()
        let gone = InboxSweepRule.stale(delivered, app: w.id, mirror: w.inbox.mirror, sweptAt: began)
        if !gone.isEmpty {
            UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: gone)
            PushReceipts.removed(gone, delivered: delivered) // the received record (D394)
            #if DEBUG
            NSLog("xbin-inbox: took back %d notification(s) handled elsewhere in %@", gone.count, w.id)
            #endif
        }
        AgentNotifications.shared.updateBadge()
        // the place in front: what is about it is read (the person is looking at it)
        if UIApplication.shared.applicationState == .active { await w.inbox.readWhereShown() }
    }

    /// `w`'s badge (Needs you alone without the inbox), and what the
    /// extension is to add to a push's count for it.
    func badge(_ w: WorkspaceModel) -> Int {
        let n = w.inbox.badge
        if w.inbox.enabled, w.inbox.mirror.loaded {
            AgentNoticeStore.setInboxAdjust(n - w.inbox.mirror.counts.badge, w.id, group: group)
        }
        return n
    }

    /// A notification was opened (its tap, Open, Review…): its row is read
    /// on xbind. Not for its other actions — Mute, Deny, Allow once, Reply
    /// act on the thing, and xbind resolves what they settle.
    func opened(info: [String: String], action: String) {
        guard [UNNotificationDefaultActionIdentifier, "open", AgentNotice.openAction, AgentNotice.reviewAction].contains(action),
              let nid = info["nid"], let app = info["app"], let w = AppModel.shared.workspace(app) else { return }
        Task { await TunnelManager.shared.inBackground { await w.inbox.markOpened(nid) } }
    }

    /// Whether to hold a foreground banner back: the person is at the very
    /// place it is about.
    func isAt(app: String?, link: String) async -> Bool {
        guard UIApplication.shared.applicationState == .active else { return false }
        return await AppModel.shared.isAt(app: app, link: link)
    }

    /// A background push that names rows handled elsewhere (`inbox.clear`):
    /// those notifications go, the badge follows, and a sweep confirms it.
    func cleared(_ opened: PushOpen.Opened) async -> UIBackgroundFetchResult {
        guard let c = InboxClear(opened.payload) else { return .noData }
        let delivered = await Self.delivered()
        let gone = InboxSweepRule.cleared(delivered, app: opened.appWorkspace, ids: c.ids)
        if !gone.isEmpty {
            UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: gone)
            PushReceipts.removed(gone, delivered: delivered)
        }
        if let b = opened.payload.badge {
            let n = InboxBadge.adjusted(server: b, adjust: AgentNoticeStore.inboxAdjust(opened.appWorkspace, group: group))
            let total = AgentNoticeStore.setCount(n, for: opened.appWorkspace, group: group)
            UNUserNotificationCenter.current().setBadgeCount(total) { _ in }
        }
        if let w = AppModel.shared.workspace(opened.appWorkspace) {
            await TunnelManager.shared.inBackground { await sweep(w) }
        }
        return .newData
    }

    #if DEBUG
    /// The UI tests' reading of the phone (`-XbinInboxProbe YES`): each
    /// delivered notification as `title|thread|level|nid`, one a line, then
    /// `badge=<the count the app sets>`. A simulator's Springboard doesn't
    /// say a notification's thread or interruption level.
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
                    return "\(ct.title)|\(ct.threadIdentifier)|\(level)|\(ct.userInfo["nid"] as? String ?? "")"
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
