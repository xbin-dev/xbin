import Foundation
import UserNotifications
import XbinCore

/// Decrypts xbin pushes (native/spec/push.md §4): the relay sends generic
/// text ("New activity") with the sealed payload under `xbin`; this
/// extension opens it with the workspace's key (shared by the app through
/// the Keychain access group) and shows the real title and body. Anything
/// it can't open stays as delivered.
///
/// The workspace agent's kinds (D241) are drawn from the request's own
/// fields by XbinCore's AgentNotice — the title xbind's words, the call
/// itself only where Allow once may be offered, the category (which actions
/// show) from those fields and the person's settings for the workspace,
/// never from text. This extension holds the push keys and those settings,
/// nothing else: it draws, it never decides.
///
/// A tile's buttons (D423, push.md §2.3) need a category of their own,
/// registered before the notification is delivered (Shared/
/// NoticeCategories.swift); its picture (D438, §2.4) is fetched meanwhile
/// (Shared/NoticePictures.swift). Whatever of these doesn't come in time, or
/// at all, the notification goes without it: its text, its row and the
/// buttons that are there come first.
///
/// What came of each push — shown, and with what, or left as "New activity"
/// and why — goes into the received record the app's Diagnostics read (D394,
/// Shared/PushReceived.swift): content-free, never a title or a body. Beside
/// it, the alerts handed to iOS: what the app finds the person put away by.
final class NotificationService: UNNotificationServiceExtension {
    private var delivery: Delivery?

    override func didReceive(_ request: UNNotificationRequest,
                             withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
        let content = (request.content.mutableCopy() as? UNMutableNotificationContent) ?? UNMutableNotificationContent()
        let id = request.identifier
        let outcome = PushUnseal.open(userInfo: request.content.userInfo, group: Self.keychainGroup)
        PushReceivedStore.record(PushUnseal.receipt(outcome, id: id), by: .extension, group: Self.keychainGroup)
        guard case .opened(let opened) = outcome else {
            let delivery = Delivery(content, contentHandler) {}
            self.delivery = delivery
            return delivery.send()
        }
        let p = opened.payload
        // the text, thread, category and userInfo; where the push carries
        // its inbox row (D347) the interruption level, the thread per
        // source and group, the subtitle, the row's id and the badge
        // (Shared/PushDraw.swift, XbinCore's InboxNotice)
        PushDraw.draw(p, appWorkspace: opened.appWorkspace, title: opened.title, group: Self.keychainGroup, into: content)
        let delivery = Delivery(content, contentHandler) {
            if let a = PushDraw.alert(p, id: id, appWorkspace: opened.appWorkspace) { DeliveredAlertsStore.add(a, group: Self.keychainGroup) }
        }
        self.delivery = delivery
        let category = PushDraw.category(p, group: Self.keychainGroup)
        Task.detached {
            async let picture = NoticePictures.find(p, address: opened.address)
            if let category, await NoticeCategories.registered(category, symbol: { XbinIcons.symbols[$0] }) { delivery.use(category: category.identifier) }
            let (png, found) = await picture
            delivery.freshen(p, group: Self.keychainGroup)
            var drawn = found
            let (dressed, person) = await NoticePictures.dress(delivery.base, p, app: opened.appWorkspace, png: png)
            drawn.person = person
            PushReceivedStore.record(PushUnseal.receipt(outcome, id: id, picture: drawn), by: .extension, group: Self.keychainGroup)
            delivery.send(dressed)
        }
    }

    /// Out of time: what was drawn, without what hasn't come.
    override func serviceExtensionTimeWillExpire() { delivery?.send() }

    /// The notification, handed to iOS once: by the work above, or by iOS's
    /// own queue when the time runs out.
    private final class Delivery: @unchecked Sendable {
        private let lock = NSLock()
        private let content: UNMutableNotificationContent
        private var handler: ((UNNotificationContent) -> Void)?
        /// Just before it goes.
        private let going: () -> Void

        init(_ content: UNMutableNotificationContent, _ handler: @escaping (UNNotificationContent) -> Void, going: @escaping () -> Void) {
            self.content = content
            self.handler = handler
            self.going = going
        }

        /// The notification as it is drawn so far, whole: a copy.
        var base: UNNotificationContent {
            lock.withLock { (content.copy() as? UNNotificationContent) ?? content }
        }

        func freshen(_ p: PushPayload, group: String?) { lock.withLock { PushDraw.freshen(content, p, group: group) } }

        func use(category: String) { lock.withLock { content.categoryIdentifier = category } }

        func send(_ dressed: UNNotificationContent? = nil) {
            let (h, c) = lock.withLock { () -> (((UNNotificationContent) -> Void)?, UNNotificationContent) in
                defer { handler = nil }
                return (handler, dressed ?? content)
            }
            guard let h else { return }
            going()
            h(c)
        }
    }

    static var keychainGroup: String? {
        guard let g = Bundle.main.object(forInfoDictionaryKey: "XbinKeychainGroup") as? String,
              !g.isEmpty, !g.hasPrefix("$(") else { return nil }
        return g
    }
}
