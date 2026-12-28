import Foundation
import UserNotifications
import XbinCore

/// What the Notification Service Extension draws for an opened payload —
/// the workspace agent's kinds through AgentNoticeDraw (D241), everything
/// else from xbind's own text — and, where the push carries its inbox row
/// (D347; push.md §2), the row's part: the interruption level from its
/// level (important → time-sensitive, normal → active, quiet → passive and
/// silent; never critical), the thread per source and group, the subtitle
/// with the tile and the workspace, the row's id in `userInfo` (`nid`: a
/// tap reads it, the sweep takes it back by it), and the badge summed
/// across workspaces. Shared with the app only so its Debug UI tests run
/// this very code on xbind's real sealed pushes (a simulator's `simctl
/// push` doesn't wake the extension).
enum PushDraw {
    /// Fills `content` for `p` of app workspace `appWorkspace` (`title`: the
    /// app's name for it).
    static func draw(_ p: PushPayload, appWorkspace: String, title: String?, group: String?, into content: UNMutableNotificationContent) {
        let agent = AgentNoticeDraw.agent(p, appWorkspace: appWorkspace, group: group, into: content)
        if !agent {
            content.title = p.title
            content.body = p.body
            // per source and group where the push carries its row; else per
            // workspace, and xbind's notices linking one of its pages in a
            // group of their own, with that page's actions (D181)
            content.threadIdentifier = p.threadID
            content.categoryIdentifier = p.category
            var info = p.userInfo
            info["app"] = appWorkspace
            content.userInfo = info
        } else if !p.id.isEmpty {
            var info = content.userInfo
            for k in ["nid", "count"] { info[k] = p.userInfo[k] }
            content.userInfo = info
        }
        let look = InboxNotice.look(p, workspaceTitle: title)
        let subtitle = agent ? (title ?? "") : look.subtitle
        if !subtitle.isEmpty { content.subtitle = subtitle }
        if p.level != nil {
            // the workspace agent's approvals stay time-sensitive (D241) whatever level xbind stored
            let was: InboxInterruption = content.interruptionLevel == .timeSensitive ? .timeSensitive : .active
            let i = agent ? InboxNotice.max(was, look.interruption) : look.interruption
            content.interruptionLevel = Self.level(i)
            content.relevanceScore = InboxNotice.relevance(i)
            if i == .passive { content.sound = nil }
        }
        if let b = p.badge, AgentNoticeStore.takesBadge(of: p.id, count: p.count, appWorkspace, group: group) {
            // xbind's count for this workspace, as the app last reconciled it
            // with Needs you, with the other workspaces' last counts
            let n = InboxBadge.adjusted(server: b, adjust: AgentNoticeStore.inboxAdjust(appWorkspace, group: group))
            content.badge = NSNumber(value: AgentNoticeStore.setCount(n, for: appWorkspace, group: group))
        } else if p.badge != nil {
            content.badge = NSNumber(value: AgentBadge.total(AgentNoticeStore.counts(group: group))) // (a later one came first)
        }
        if let n = content.badge?.intValue { carry(n, content) }
    }

    /// `total` on `content` — and none, never as a 0 it carries
    /// (InboxBadge.carried): the icon's is taken off by itself.
    private static func carry(_ total: Int, _ content: UNMutableNotificationContent) {
        content.badge = InboxBadge.carried(total).map { NSNumber(value: $0) }
        if content.badge == nil { UNUserNotificationCenter.current().setBadgeCount(0) { _ in } }
    }

    /// The badge as it is now, for a notification that waited on its picture:
    /// one drawn after it may have gone before it, with a later count.
    static func freshen(_ content: UNMutableNotificationContent, _ p: PushPayload, group: String?) {
        guard p.badge != nil || p.agent?["badge"] != nil else { return }
        carry(AgentBadge.total(AgentNoticeStore.counts(group: group)), content)
    }

    /// The category a tile's own buttons need (D423), for a payload that
    /// carries some: registered (NoticeCategories) before the notification
    /// is delivered under it; until then it is `xbin.tile`'s, without them.
    static func category(_ p: PushPayload, group: String?) -> NoticeCategory? {
        p.actions.isEmpty ? nil : NoticeCategory(p.actions, tile: p.tile, appLock: AgentNoticeStore.appLock(group: group))
    }

    /// The alert as it is handed to iOS under `id`, for the book the app
    /// compares Notification Center with (nil: it has no row).
    static func alert(_ p: PushPayload, id: String, appWorkspace: String) -> PhoneAlert? {
        guard !p.id.isEmpty else { return nil }
        return PhoneAlert(id: id, app: appWorkspace, row: p.id, count: p.count, at: Date().timeIntervalSince1970, counted: p.level != .quiet)
    }

    static func level(_ i: InboxInterruption) -> UNNotificationInterruptionLevel {
        switch i {
        case .passive: return .passive
        case .active: return .active
        case .timeSensitive: return .timeSensitive
        }
    }
}
