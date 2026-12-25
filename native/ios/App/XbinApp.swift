import SwiftUI
import UIKit
import UserNotifications
import XbinAgent
import XbinCore
import XbinRenderer

@main
struct XbinApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var appDelegate
    @State private var model = AppModel.shared
    @Environment(\.scenePhase) private var scenePhase

    /// One window group; each window is a RootView with its own workspace
    /// and navigation (SceneModel). `openWindow(value: WindowTarget(…))`
    /// opens another on a workspace or a tile (iPad, Stage Manager, Mac).
    var body: some Scene {
        WindowGroup(for: WindowTarget.self) { $target in
            // The accent (cobalt, periwinkle in dark: Base Two, D185); each
            // window's appearance is RootView's (the person's theme).
            RootView(target: $target)
                .environment(model)
                .tint(XbinColor.accent)
                #if DEBUG
                .overlay(alignment: .topLeading) { if InboxProbe.asked { InboxProbe() } } // the UI tests' probe (D347)
                .overlay(alignment: .topTrailing) { if TilePlateProbe.on { TilePlateProbeView() } } // the plates drawn (D369)
                #endif
                #if DEBUG && targetEnvironment(simulator)
                .overlay(alignment: .bottomLeading) { if FakeSignInPrompt.on { FakePromptProbe() } } // the sign-in prompts shown (D408)
                #endif
        }
        .onChange(of: scenePhase) { _, phase in
            switch phase {
            case .active:
                model.sceneActive()
            case .background:
                if AppSettings.appLock { model.locked = true }
                model.enteredBackground()
            default: break
            }
        }
    }
}

/// APNs registration and notification taps.
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication,
                     didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        // the workspace agent's actions and follow-ups work with or without push (D241)
        UNUserNotificationCenter.current().setNotificationCategories(PushManager.categories.union(AgentNotifications.categories))
        AgentNotifications.shared.registerBackgroundRefresh() // before launch ends (BGTaskScheduler's rule)
        // the extension reads the app's lock from the shared settings (review finding 2)
        AgentNoticeStore.setAppLock(AppSettings.appLock, group: AppInfo.sharedKeychainGroup)
        BaseTwoChrome.apply()
        PictureStore.sweep() // pictures of sessions an earlier run had open (D398)
        #if DEBUG
        // The UI tests (-XbinUITesting): UIKit's animations off, so the app
        // is idle between steps — XCUITest waited 60 s for them after every
        // long press and menu. Never in a release build.
        if TerminalController.uiTesting { UIView.setAnimationsEnabled(false) }
        #endif
        // The remote kill switch before anything else (§23): a build whose
        // native views crash learns it's off even if a window restores
        // straight into one.
        AppModel.shared.refreshRemoteSwitch()
        if !AppModel.shared.workspaces.isEmpty { Task { await PushManager.shared.start() } }
        #if DEBUG
        AgentNoticeDemo.runIfAsked()
        #endif
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        PushManager.shared.didRegister(deviceToken: deviceToken)
    }

    /// Kept with its words for the diagnostics (D394): never silent.
    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: any Error) {
        #if DEBUG
        NSLog("xbin-push: APNs registration failed: %@", String(describing: error))
        #endif
        PushManager.shared.didFailToRegister(error)
    }

    /// A background push: the workspace agent's `agent.clear` takes back
    /// notifications that no longer stand (D241); the relay's silent token
    /// check carries no `xbin`: nothing to do.
    func application(_ application: UIApplication, didReceiveRemoteNotification userInfo: [AnyHashable: Any]) async
        -> UIBackgroundFetchResult {
        await AgentNotifications.shared.backgroundPush(SendableUserInfo(userInfo))
    }

    /// Foreground: no banner when the user is already looking at the very
    /// surface the notification links to (push.md §4.5).
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async
        -> UNNotificationPresentationOptions {
        let info = notification.request.content.userInfo
        #if DEBUG
        // The UI tests (D241, D347): a simulator's simctl push doesn't wake
        // the Notification Service Extension, so with -XbinDrawPushInApp the
        // app opens xbind's sealed push itself and draws it with the
        // extension's own code (Shared/PushDraw.swift), under the push's
        // identifier.
        if UserDefaults.standard.bool(forKey: "XbinDrawPushInApp"), info["xbin"] != nil {
            let outcome = PushUnseal.open(userInfo: info, group: AppInfo.sharedKeychainGroup)
            // what the extension records of it (D394)
            PushReceivedStore.record(PushUnseal.receipt(outcome, id: notification.request.identifier), by: .extension,
                                     group: AppInfo.sharedKeychainGroup)
            var opened: PushUnseal.Opened?
            if case .opened(let o) = outcome { opened = o }
            NSLog("xbin-push: a sealed push in front, opened: %@", opened.map { $0.payload.kind } ?? "no")
            if let opened {
                let content = UNMutableNotificationContent()
                content.sound = .default
                let ws = opened.appWorkspace
                let title = await MainActor.run { AppModel.shared.workspace(ws)?.title }
                PushDraw.draw(opened.payload, appWorkspace: opened.appWorkspace, title: title, group: AppInfo.sharedKeychainGroup, into: content)
                if let c = PushDraw.category(opened.payload, group: AppInfo.sharedKeychainGroup) {
                    let there = await withCheckedContinuation { (k: CheckedContinuation<Bool, Never>) in NoticeCategories.register(c, symbol: { XbinIcons.symbols[$0] }) { k.resume(returning: $0) } }
                    if there { content.categoryIdentifier = c.identifier }
                }
                do {
                    try await center.add(UNNotificationRequest(identifier: PushReceipt.drawnPrefix + notification.request.identifier, content: content,
                                                               trigger: nil))
                } catch {
                    NSLog("xbin-push: drawing it failed: %@", String(describing: error))
                }
                return []
            }
        }
        #endif
        let app = info["app"] as? String
        let link = info["link"] as? String ?? ""
        // what the app says of a button pressed (D423): always, the person is owed it wherever they are
        if notification.request.identifier.hasPrefix(NoticeActWords.identifier("")) { return [.banner, .list] }
        // only at the very place: the same conversation, session or job — not merely the same tile (D347)
        if await AppDelegate.isAt(app: app, link: link) {
            PushReceipts.record(.here, id: notification.request.identifier, info: info) // the received record (D394)
            return []
        }
        Task { @MainActor in await AppModel.shared.workspace(app ?? "")?.refreshSessions() }
        return [.banner, .list, .sound]
    }

    /// A notification's tap or action. The completion handler is called on
    /// the main thread: for an action that leaves the app in the background
    /// (Deny, Allow once, Reply — D241) UIKit snapshots the app when it is
    /// called, and from any other thread that is an uncaught exception (the
    /// `async` form of this method returns on whatever thread its last await
    /// resumed on).
    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse,
                                            withCompletionHandler completionHandler: @escaping () -> Void) {
        let info = response.notification.request.content.userInfo
        let app = info["app"] as? String ?? ""
        let link = info["link"] as? String ?? ""
        let action = response.actionIdentifier
        // The workspace agent's (D241): its actions decide only after a
        // re-read, with the device's session; a reply is a message.
        let text = (response as? UNTextInputNotificationResponse)?.userText
        let identifier = response.notification.request.identifier
        let strings = SendableUserInfo(info).strings
        if [UNNotificationDefaultActionIdentifier, "open", AgentNotice.openAction, AgentNotice.reviewAction].contains(action) {
            PushReceipts.record(.opened, id: identifier, info: info) // the received record (D394)
        }
        let done = MainThreadCompletion(completionHandler)
        let thread = response.notification.request.content.threadIdentifier, category = response.notification.request.content.categoryIdentifier
        let press = NoticePress.of(info: strings, action: action, text: text)
        if case .open? = press { PushReceipts.record(.opened, id: identifier, info: info) }
        Task { @MainActor in
            defer { done.call() }
            // a tile's own button (D423)
            if let press {
                guard let w = AppModel.shared.workspace(app) else { return }
                await NoticeActions.shared.press(press, info: strings.merging(["thread": thread, "category": category]) { $1 }, in: w)
                return
            }
            // opened: its inbox row is read everywhere (D347)
            InboxNotifications.shared.opened(info: strings, action: action)
            if await AgentNotifications.shared.handle(info: strings, action: action, text: text, identifier: identifier) { return }
            guard let w = AppModel.shared.workspace(app) else { return }
            if action == "mute" {
                // The action doesn't open the app: its request may bring the
                // workspace's tunnel up in the background (D211). A tile
                // agent session's notify_user (link `agent/<session>`, D347)
                // mutes the session's tile (InboxMute).
                Task { await TunnelManager.shared.inBackground {
                    if let path = await InboxMute.tile(link: link, in: w) { await PushManager.shared.mute(tile: path, in: w) }
                } }
                return
            }
            let payload = PushPayload(ws: "", kind: "", title: "", link: link)
            AppModel.shared.open(link: payload.deepLink(appWorkspace: w.id))
        }
    }

    /// Whether a foreground window is at the very place the notification is
    /// about (any window: each has its own workspace and surface).
    @MainActor static func isAt(app: String?, link: String) async -> Bool {
        await InboxNotifications.shared.isAt(app: app, link: link)
    }
}

/// What SwiftUI can't style from a view (D185): navigation bars' large
/// titles in Atkinson Hyperlegible Next 800 (D305), scaled with Dynamic Type
/// (the inline titles, bar items and body stay the system font).
enum BaseTwoChrome {
    @MainActor static func apply() {
        update()
        NotificationCenter.default.addObserver(forName: UIContentSizeCategory.didChangeNotification, object: nil,
                                               queue: .main) { _ in MainActor.assumeIsolated { update() } }
    }

    @MainActor private static func update() {
        let base = XbinFont.uiFont(XbinFaces.display, size: 34, fallbackWeight: .heavy)
        let large = UIFontMetrics(forTextStyle: .largeTitle).scaledFont(for: base, maximumPointSize: 64)
        UINavigationBar.appearance().largeTitleTextAttributes = [.font: large]
    }
}

/// A notification response's completion handler, carried to the main actor
/// and called there (UIKit's rule for it).
struct MainThreadCompletion: @unchecked Sendable {
    private let handler: () -> Void
    init(_ handler: @escaping () -> Void) { self.handler = handler }
    @MainActor func call() { handler() }
}
