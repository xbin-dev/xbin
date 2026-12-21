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
/// What came of each push — shown, or left as "New activity" and why — goes
/// into the received record the app's Diagnostics read (D394,
/// Shared/PushReceived.swift): content-free, never a title or a body.
final class NotificationService: UNNotificationServiceExtension {
    private var contentHandler: ((UNNotificationContent) -> Void)?
    private var fallback: UNNotificationContent?

    override func didReceive(_ request: UNNotificationRequest,
                             withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
        self.contentHandler = contentHandler
        fallback = request.content
        let content = (request.content.mutableCopy() as? UNMutableNotificationContent) ?? UNMutableNotificationContent()
        let outcome = PushUnseal.open(userInfo: request.content.userInfo, group: Self.keychainGroup)
        if case .opened(let opened) = outcome {
            // the text, thread, category and userInfo; where the push carries
            // its inbox row (D347) the interruption level, the thread per
            // source and group, the subtitle, the row's id and the badge
            // (Shared/PushDraw.swift, XbinCore's InboxNotice)
            PushDraw.draw(opened.payload, appWorkspace: opened.appWorkspace, title: opened.title, group: Self.keychainGroup, into: content)
        }
        PushReceivedStore.record(PushUnseal.receipt(outcome, id: request.identifier), by: .extension, group: Self.keychainGroup)
        contentHandler(content)
        self.contentHandler = nil
    }

    override func serviceExtensionTimeWillExpire() {
        if let h = contentHandler, let f = fallback { h(f) }
        contentHandler = nil
    }

    static var keychainGroup: String? {
        guard let g = Bundle.main.object(forInfoDictionaryKey: "XbinKeychainGroup") as? String,
              !g.isEmpty, !g.hasPrefix("$(") else { return nil }
        return g
    }
}
