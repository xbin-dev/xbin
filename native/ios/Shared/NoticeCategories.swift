import Foundation
import UserNotifications
import XbinCore

/// The notification categories a tile's buttons need (D423; native/spec/
/// push.md §2.3; the rules: XbinCore's NoticeCategory). iOS draws a
/// notification's actions from a category registered under its identifier,
/// and these differ by notification: the extension registers one before it
/// delivers, beside the app's own, and the app keeps them when it registers
/// its own again. Compiled into both.
enum NoticeCategories {
    /// What every tile notification has (the category `xbin.tile`): after
    /// the tile's own buttons.
    static var open: UNNotificationAction { UNNotificationAction(identifier: "open", title: "Open", options: [.foreground]) }
    static var mute: UNNotificationAction { UNNotificationAction(identifier: "mute", title: "Mute this tile", options: [.destructive]) }

    /// `c` as iOS takes it (`symbol`: a vocabulary icon's SF Symbol; an
    /// unknown name has none).
    static func category(_ c: NoticeCategory, symbol: (String) -> String?) -> UNNotificationCategory {
        let own = c.buttons.map { b -> UNNotificationAction in
            var options: UNNotificationActionOptions = []
            if b.foreground { options.insert(.foreground) }
            if b.destructive { options.insert(.destructive) }
            if b.unlock { options.insert(.authenticationRequired) }
            let icon = symbol(b.icon).map { UNNotificationActionIcon(systemImageName: $0) }
            guard let i = b.input else {
                return UNNotificationAction(identifier: b.identifier, title: b.title, options: options, icon: icon)
            }
            return UNTextInputNotificationAction(identifier: b.identifier, title: b.title, options: options, icon: icon,
                                                 textInputButtonTitle: i.button, textInputPlaceholder: i.placeholder)
        }
        return make(c.identifier, own + [open, mute])
    }

    /// Every category of the app's is made here: with `customDismissAction`,
    /// by which iOS says that the person swiped one away (D438) — the only
    /// thing that puts an alert away on the phone besides its row's end.
    static func make(_ identifier: String, _ actions: [UNNotificationAction]) -> UNNotificationCategory {
        UNNotificationCategory(identifier: identifier, actions: actions, intentIdentifiers: [], options: [.customDismissAction])
    }

    /// Registers `c` beside what is registered and answers once iOS has it
    /// (`done(true)`), or hasn't after a few reads: a notification delivered
    /// before then would show no buttons. The ones no delivered notification
    /// uses are left out when there are many.
    static func register(_ c: NoticeCategory, symbol: @escaping @Sendable (String) -> String?, then done: @escaping @Sendable (Bool) -> Void) {
        serial.async {
            let center = UNUserNotificationCenter.current()
            let have = registered()
            // (one an app from before D438 registered says nothing of a swipe: made again)
            guard !have.contains(where: { $0.identifier == c.identifier && $0.options.contains(.customDismissAction) }) else { return done(true) }
            let used = Held<Set<String>>([])
            step { ready in
                center.getDeliveredNotifications {
                    used.value = Set($0.map(\.request.content.categoryIdentifier))
                    ready()
                }
            }
            let stale = NoticeCategory.stale(registered: have.map(\.identifier), used: used.value, adding: c.identifier)
            center.setNotificationCategories(have.filter { !stale.contains($0.identifier) && $0.identifier != c.identifier }.union([category(c, symbol: symbol)]))
            // set answers nothing and takes effect on iOS's own time: a read after it comes back with it
            for _ in 0..<5 where !registered().contains(where: { $0.identifier == c.identifier }) {}
            done(registered().contains { $0.identifier == c.identifier })
        }
    }

    /// ``register(_:symbol:then:)``, awaited.
    static func registered(_ c: NoticeCategory, symbol: @escaping @Sendable (String) -> String?) async -> Bool {
        await withCheckedContinuation { k in register(c, symbol: symbol) { k.resume(returning: $0) } }
    }

    /// The app's own categories, registered; the notifications' that are
    /// there stay: ones still on the lock screen draw their buttons from them.
    static func setApp(_ own: Set<UNNotificationCategory>) {
        let own = Held(own)
        serial.async {
            let ids = Set(own.value.map(\.identifier))
            let kept = registered().filter { $0.identifier.hasPrefix(NoticeCategory.prefix) && !ids.contains($0.identifier) }
            UNUserNotificationCenter.current().setNotificationCategories(own.value.union(kept))
        }
    }

    /// One change at a time: each reads what is registered and writes it back.
    private static let serial = DispatchQueue(label: "dev.xbin.notice-categories")

    private static func registered() -> Set<UNNotificationCategory> {
        let have = Held<Set<UNNotificationCategory>>([])
        step { ready in
            UNUserNotificationCenter.current().getNotificationCategories {
                have.value = $0
                ready()
            }
        }
        return have.value
    }

    /// Waits for one answer of the notification center's (on `serial`, never
    /// the queue it answers on).
    private static func step(_ ask: (@escaping @Sendable () -> Void) -> Void) {
        let answered = DispatchSemaphore(value: 0)
        ask { answered.signal() }
        _ = answered.wait(timeout: .now() + 5)
    }

    /// A value handed from the notification center's queue to `serial` (or
    /// from the caller to it): one side is done with it before the other reads.
    private final class Held<T>: @unchecked Sendable {
        var value: T
        init(_ v: T) { value = v }
    }
}
