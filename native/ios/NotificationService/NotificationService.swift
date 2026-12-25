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
/// NoticeCategories.swift): it waits for that, and goes without them when
/// the time runs out.
///
/// What came of each push — shown, or left as "New activity" and why — goes
/// into the received record the app's Diagnostics read (D394,
/// Shared/PushReceived.swift): content-free, never a title or a body.
final class NotificationService: UNNotificationServiceExtension {
    private var delivery: Delivery?

    override func didReceive(_ request: UNNotificationRequest,
                             withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
        let content = (request.content.mutableCopy() as? UNMutableNotificationContent) ?? UNMutableNotificationContent()
        let delivery = Delivery(content, contentHandler)
        self.delivery = delivery
        let outcome = PushUnseal.open(userInfo: request.content.userInfo, group: Self.keychainGroup)
        var category: NoticeCategory?
        if case .opened(let opened) = outcome {
            // the text, thread, category and userInfo; where the push carries
            // its inbox row (D347) the interruption level, the thread per
            // source and group, the subtitle, the row's id and the badge
            // (Shared/PushDraw.swift, XbinCore's InboxNotice)
            PushDraw.draw(opened.payload, appWorkspace: opened.appWorkspace, title: opened.title, group: Self.keychainGroup, into: content)
            category = PushDraw.category(opened.payload, group: Self.keychainGroup)
        }
        PushReceivedStore.record(PushUnseal.receipt(outcome, id: request.identifier), by: .extension, group: Self.keychainGroup)
        guard let category else { return delivery.send() }
        NoticeCategories.register(category, symbol: { XbinIcons.symbols[$0] }) { delivery.send(category: $0 ? category.identifier : nil) }
    }

    /// Out of time: what was drawn, without its buttons.
    override func serviceExtensionTimeWillExpire() { delivery?.send() }

    /// The notification, handed to iOS once: by the extension's queue, the
    /// categories' or iOS's own when the time runs out.
    private final class Delivery: @unchecked Sendable {
        private let lock = NSLock()
        private let content: UNMutableNotificationContent
        private var handler: ((UNNotificationContent) -> Void)?

        init(_ content: UNMutableNotificationContent, _ handler: @escaping (UNNotificationContent) -> Void) {
            self.content = content
            self.handler = handler
        }

        func send(category: String? = nil) {
            let h = lock.withLock { () -> ((UNNotificationContent) -> Void)? in
                defer { handler = nil }
                if handler != nil, let category { content.categoryIdentifier = category }
                return handler
            }
            h?(content)
        }
    }

    static var keychainGroup: String? {
        guard let g = Bundle.main.object(forInfoDictionaryKey: "XbinKeychainGroup") as? String,
              !g.isEmpty, !g.hasPrefix("$(") else { return nil }
        return g
    }
}
