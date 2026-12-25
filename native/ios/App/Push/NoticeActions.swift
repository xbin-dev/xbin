import Foundation
import UserNotifications
import XbinCore

/// A tile's button pressed on its notification (D423; native/spec/push.md
/// §2.3): one request to xbind with the device's session, in the time iOS
/// gives the app for it. xbind makes the call; done, the notification is
/// gone (iOS took it off, xbind clears the person's other devices). What
/// didn't work is said in a quiet notification that opens the same place
/// and has the same buttons — with the words the person typed, which are
/// nowhere else. Nothing is kept to be sent later: a button that acts hours
/// after it was pressed is worse than one that says it didn't.
@MainActor
final class NoticeActions {
    static let shared = NoticeActions()

    /// iOS gives an action about 30 s; xbind answers within 20 (202: the tile
    /// still works on it).
    static let limit: Double = 24
    /// …and a read of the row after no answer came.
    static let reread: Double = 4

    func press(_ press: NoticePress, info: [String: String], in w: WorkspaceModel) async {
        switch press {
        case .open(let link):
            if let nid = info["nid"] { Task { await TunnelManager.shared.inBackground { await w.inbox.markOpened(nid) } } }
            AppModel.shared.open(link: PushPayload(ws: "", kind: "", title: "", link: link).deepLink(appWorkspace: w.id))
        case .act(let act):
            await TunnelManager.shared.inBackground {
                switch await w.inbox.act(act, limit: Self.limit, reread: Self.reread) {
                case .done: UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: [NoticeActWords.identifier(act.row)])
                case .running: say(NoticeActWords.running(act), act, info: info, in: w)
                case .failed(let why): say(NoticeActWords.failed(act, why), act, info: info, in: w)
                }
            }
            AgentNotifications.shared.updateBadge()
        }
    }

    /// One a row, the next in its place. It carries the row: opening it
    /// reads it, and the sweep takes it off once the row is settled.
    private func say(_ note: NoticeActWords.Note, _ act: NoticeAct, info: [String: String], in w: WorkspaceModel) {
        let c = UNMutableNotificationContent()
        c.title = note.title
        c.body = note.body
        c.subtitle = w.title
        c.threadIdentifier = info["thread"] ?? w.id
        c.categoryIdentifier = info["category"] ?? "xbin.tile"
        c.userInfo = info.filter { $0.key != "thread" && $0.key != "category" }
        c.interruptionLevel = .active // seen, not heard: no sound
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: NoticeActWords.identifier(act.row), content: c, trigger: nil))
    }
}
