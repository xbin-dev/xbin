@_exported import Foundation
import Intents
import UIKit

// What PushManager uses of UserNotifications, and the UIKit members the
// SwiftUI stub check's UIKit lacks.

public struct UNAuthorizationOptions: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let alert = UNAuthorizationOptions(rawValue: 1), sound = UNAuthorizationOptions(rawValue: 2), badge = UNAuthorizationOptions(rawValue: 4)
}

public struct UNNotificationActionOptions: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let foreground = UNNotificationActionOptions(rawValue: 1), destructive = UNNotificationActionOptions(rawValue: 2)
    public static let authenticationRequired = UNNotificationActionOptions(rawValue: 4)
}

public enum UNNotificationInterruptionLevel: UInt, Sendable { case passive, active, timeSensitive, critical }

public final class UNNotificationSound: NSObject, @unchecked Sendable {
    public static let `default` = UNNotificationSound()
}

// A communication notification's intent (D438).
public protocol UNNotificationContentProviding: AnyObject {}
extension INSendMessageIntent: UNNotificationContentProviding {}

public final class UNNotificationAttachment: NSObject {
    public init(identifier: String, url: URL, options: [AnyHashable: Any]? = nil) throws {}
}
public let UNNotificationAttachmentOptionsTypeHintKey = "UNNotificationAttachmentOptionsTypeHintKey"

public class UNNotificationContent: NSObject, @unchecked Sendable {
    public var attachments: [UNNotificationAttachment] { [] }
    public var badge: NSNumber? { nil }
    public var body: String { "" }
    public var subtitle: String { "" }
    override public func copy() -> Any { self }
    public func updating(from provider: any UNNotificationContentProviding) throws -> UNNotificationContent { self }
    public var userInfo: [AnyHashable: Any] { [:] }
    public var threadIdentifier: String { "" }
    public var categoryIdentifier: String { "" }
    public var title: String { "" }
    override public func mutableCopy() -> Any { UNMutableNotificationContent() }
    public var interruptionLevel: UNNotificationInterruptionLevel { .active }
}

public final class UNMutableNotificationContent: UNNotificationContent, @unchecked Sendable {
    public var mutableTitle = ""
    override public var title: String { get { mutableTitle } set { mutableTitle = newValue } }
    public var mutableSubtitle = ""
    override public var subtitle: String { get { mutableSubtitle } set { mutableSubtitle = newValue } }
    public var mutableBody = ""
    override public var body: String { get { mutableBody } set { mutableBody = newValue } }
    public var mutableAttachments: [UNNotificationAttachment] = []
    override public var attachments: [UNNotificationAttachment] { get { mutableAttachments } set { mutableAttachments = newValue } }
    public var mutableBadge: NSNumber?
    override public var badge: NSNumber? { get { mutableBadge } set { mutableBadge = newValue } }
    public var sound: UNNotificationSound?
    public var mutableCategoryIdentifier = ""
    override public var categoryIdentifier: String { get { mutableCategoryIdentifier } set { mutableCategoryIdentifier = newValue } }
    public var mutableInterruptionLevel: UNNotificationInterruptionLevel = .active
    override public var interruptionLevel: UNNotificationInterruptionLevel {
        get { mutableInterruptionLevel } set { mutableInterruptionLevel = newValue }
    }
    public var relevanceScore: Double = 0
    public var mutableUserInfo: [AnyHashable: Any] = [:]
    override public var userInfo: [AnyHashable: Any] { get { mutableUserInfo } set { mutableUserInfo = newValue } }
    public var mutableThreadIdentifier = ""
    override public var threadIdentifier: String { get { mutableThreadIdentifier } set { mutableThreadIdentifier = newValue } }
}

public class UNNotificationTrigger: NSObject, @unchecked Sendable {}
public final class UNTimeIntervalNotificationTrigger: UNNotificationTrigger, @unchecked Sendable {
    public init(timeInterval: TimeInterval, repeats: Bool) {}
}

public final class UNNotificationRequest: NSObject, @unchecked Sendable {
    public var identifier: String { "" }
    public var content: UNNotificationContent { UNNotificationContent() }
    public init(identifier: String, content: UNNotificationContent, trigger: UNNotificationTrigger?) {}
    override init() {}
}

public final class UNNotification: NSObject, @unchecked Sendable {
    public var request: UNNotificationRequest { UNNotificationRequest() }
    public var date: Date { Date() }
}

public let UNNotificationDismissActionIdentifier = "com.apple.UNNotificationDismissActionIdentifier"
public let UNNotificationDefaultActionIdentifier = "com.apple.UNNotificationDefaultActionIdentifier"

// (none of the SDK's own is marked Sendable: these aren't)
public final class UNNotificationActionIcon: NSObject {
    public init(systemImageName: String) {}
}

public class UNNotificationAction: NSObject {
    public init(identifier: String, title: String, options: UNNotificationActionOptions = []) {}
    public init(identifier: String, title: String, options: UNNotificationActionOptions = [], icon: UNNotificationActionIcon?) {}
}

public final class UNTextInputNotificationAction: UNNotificationAction {
    public init(identifier: String, title: String, options: UNNotificationActionOptions = [], textInputButtonTitle: String,
                textInputPlaceholder: String) { super.init(identifier: identifier, title: title, options: options) }
    public init(identifier: String, title: String, options: UNNotificationActionOptions = [], icon: UNNotificationActionIcon?, textInputButtonTitle: String,
                textInputPlaceholder: String) { super.init(identifier: identifier, title: title, options: options) }
}

public struct UNNotificationCategoryOptions: OptionSet, Sendable {
    public let rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let customDismissAction = UNNotificationCategoryOptions(rawValue: 1)
}

public final class UNNotificationCategory: NSObject {
    public var identifier: String { "" }
    public var options: UNNotificationCategoryOptions { [] }
    public init(identifier: String, actions: [UNNotificationAction], intentIdentifiers: [String], options: UNNotificationCategoryOptions = []) {}
}

// The permission and its parts (D394: PushManager.readPermission).
public enum UNAuthorizationStatus: Int, Sendable { case notDetermined, denied, authorized, provisional, ephemeral }
public enum UNNotificationSetting: Int, Sendable { case notSupported, disabled, enabled }
public enum UNAlertStyle: Int, Sendable { case none, banner, alert }
public final class UNNotificationSettings: NSObject, @unchecked Sendable {
    public var authorizationStatus: UNAuthorizationStatus { .notDetermined }
    public var soundSetting: UNNotificationSetting { .enabled }
    public var badgeSetting: UNNotificationSetting { .enabled }
    public var alertSetting: UNNotificationSetting { .enabled }
    public var notificationCenterSetting: UNNotificationSetting { .enabled }
    public var lockScreenSetting: UNNotificationSetting { .enabled }
    public var alertStyle: UNAlertStyle { .banner }
    public var timeSensitiveSetting: UNNotificationSetting { .enabled }
    public var scheduledDeliverySetting: UNNotificationSetting { .disabled }
}

public final class UNUserNotificationCenter: @unchecked Sendable {
    public static func current() -> UNUserNotificationCenter { UNUserNotificationCenter() }
    public func getNotificationSettings(completionHandler: @escaping @Sendable (UNNotificationSettings) -> Void) {}
    public func setNotificationCategories(_ categories: Set<UNNotificationCategory>) {}
    public func getNotificationCategories(completionHandler: @escaping @Sendable (Set<UNNotificationCategory>) -> Void) {}
    public func requestAuthorization(options: UNAuthorizationOptions = []) async throws -> Bool { true }
    public func getDeliveredNotifications(completionHandler: @escaping @Sendable ([UNNotification]) -> Void) {}
    public func removeDeliveredNotifications(withIdentifiers identifiers: [String]) {}
    public func add(_ request: UNNotificationRequest, withCompletionHandler completionHandler: (@Sendable (Error?) -> Void)? = nil) {}
    public func setBadgeCount(_ newBadgeCount: Int, withCompletionHandler completionHandler: (@Sendable (Error?) -> Void)? = nil) {}
}

public enum UIBackgroundFetchResult: UInt, Sendable { case newData, noData, failed }

@MainActor public final class UIDevice {
    public static let current = UIDevice()
    public var model: String { "iPhone" }
    public var identifierForVendor: UUID? { nil }
}

extension UIApplication {
    public func registerForRemoteNotifications() {}
    nonisolated public static let willResignActiveNotification = Notification.Name("UIApplicationWillResignActiveNotification")
    nonisolated public static let didBecomeActiveNotification = Notification.Name("UIApplicationDidBecomeActiveNotification")
    public enum State: Int, Sendable { case active, inactive, background }
    public var applicationState: State { .active }
    public var isProtectedDataAvailable: Bool { true }
    // Debug's notification demo (D241) finishes in the background
    public func beginBackgroundTask(withName taskName: String?,
                                    expirationHandler handler: (@MainActor @Sendable () -> Void)? = nil) -> UIBackgroundTaskIdentifier {
        .invalid
    }
    public func endBackgroundTask(_ identifier: UIBackgroundTaskIdentifier) {}
}
public struct UIBackgroundTaskIdentifier: RawRepresentable, Hashable, Sendable {
    public var rawValue: Int
    public init(rawValue: Int) { self.rawValue = rawValue }
    public static let invalid = UIBackgroundTaskIdentifier(rawValue: 0)
}

// The Notification Service Extension's base (NotificationService/).
open class UNNotificationServiceExtension: NSObject {
    override public init() {}
    open func didReceive(_ request: UNNotificationRequest, withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {}
    open func serviceExtensionTimeWillExpire() {}
}
