import Foundation
import UIKit
import UserNotifications
import XbinCore

/// The alerts this phone was handed, and what its person put away (D438;
/// the rules: XbinCore's AlertLedger): the app's own book, in its Keychain —
/// of this device alone, readable once it was unlocked — beside what the
/// extension wrote of those it delivered (Shared/PushReceived.swift).
///
/// Everything that takes an alert off the phone for another reason goes
/// through ``takeBack(_:)`` or ``left(_:)``: what is gone and wasn't said here
/// is what the person put away.
final class PhoneAlerts: @unchecked Sendable {
    static let shared = PhoneAlerts()
    private static let account = "app"

    private let lock = NSLock()
    private var ledger: AlertLedger?
    private var device = ""

    private var now: Double { Date().timeIntervalSince1970 }

    /// At launch, before a notification's answer can come: which phone this
    /// is (the vendor's id: another after a restore or a new install).
    @MainActor func start() {
        let id = UIDevice.current.identifierForVendor?.uuidString ?? ""
        lock.withLock { device = id }
    }

    /// The book, read on first use, with the extension's word taken; written
    /// when `f` changed it. nil: it can't be read now (not unlocked since the
    /// phone started): nothing is known, and nothing done.
    @discardableResult
    func with<T>(_ f: (inout AlertLedger) -> T) -> T? {
        lock.withLock {
            guard !device.isEmpty, let delivered = DeliveredAlertsStore.load(group: AppInfo.sharedKeychainGroup) else { return nil }
            if ledger == nil {
                let data = Keychain.read(service: DeliveredAlertsStore.service, account: Self.account)
                if data == nil, Keychain.lockedOut(service: DeliveredAlertsStore.service, account: Self.account) { return nil }
                let build = "\(AppInfo.version) \(ProcessInfo.processInfo.operatingSystemVersionString)"
                ledger = AlertLedger(data: data, device: device, build: build, now: now)
            }
            guard var l = ledger else { return nil }
            l.take(delivered)
            let out = f(&l)
            if l != ledger || !stored {
                ledger = l
                stored = Keychain.write(l.data, service: DeliveredAlertsStore.service, account: Self.account, accessibility: .afterFirstUnlockThisDevice)
            }
            return out
        }
    }

    private var stored = false

    /// Alerts iOS took away as the person acted on them, or that never show.
    func left(_ ids: [String]) { with { $0.left(ids, now: now) } }

    /// Takes alerts off the phone: what they said ended, or is shown elsewhere.
    func takeBack(_ ids: [String]) {
        guard !ids.isEmpty else { return }
        left(ids)
        UNUserNotificationCenter.current().removeDeliveredNotifications(withIdentifiers: ids)
    }

    /// iOS says the person put this one away; it, if it stands for a row.
    func putAway(_ n: UNNotification) -> PhoneAlert? {
        let a = Self.alert(n)
        with { l in
            if let a { l.putAway(a, now: now) } else { l.left([n.request.identifier], now: now) }
        }
        return a
    }

    static func alert(_ n: UNNotification) -> PhoneAlert? {
        let c = n.request.content
        return PhoneAlert(id: n.request.identifier, info: SendableUserInfo(c.userInfo).strings, at: n.date.timeIntervalSince1970,
                          quiet: c.interruptionLevel == .passive)
    }

    /// Everything of this app's in Notification Center now, by identifier.
    static func inCenter() async -> [String: PhoneAlert?] {
        await withCheckedContinuation { (c: CheckedContinuation<[String: PhoneAlert?], Never>) in
            UNUserNotificationCenter.current().getDeliveredNotifications { notes in
                c.resume(returning: Dictionary(notes.map { ($0.request.identifier, alert($0)) }) { $1 })
            }
        }
    }
}
