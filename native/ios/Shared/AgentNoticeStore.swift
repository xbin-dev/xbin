import Foundation
import LocalAuthentication
import XbinCore

/// What the app and its Notification Service Extension share about the
/// workspace agent's notifications (D241; plans/wsagent/ios-stage2.md §9,
/// §11), in the Keychain access group, readable after the first unlock (the
/// extension runs while the phone is locked): per app workspace, the
/// person's settings — which lock-screen actions it offers — and its last
/// count of what waits, which the badge sums. Nothing here is a credential:
/// the extension can draw a notification, never decide one.
enum AgentNoticeStore {
    static let prefsService = "dev.xbin.agentnotify"
    static let badgeService = "dev.xbin.badges"
    static let badgeAccount = "counts"

    static func prefs(_ workspace: String, group: String?) -> AgentNotifyPrefs {
        guard let d = Keychain.read(service: prefsService, account: workspace, group: group),
              let p = try? JSONDecoder().decode(AgentNotifyPrefs.self, from: d) else { return AgentNotifyPrefs() }
        return p
    }

    static func setPrefs(_ p: AgentNotifyPrefs, _ workspace: String, group: String?) {
        guard let d = try? JSONEncoder().encode(p) else { return }
        Keychain.write(d, service: prefsService, account: workspace, group: group, accessibility: .afterFirstUnlockThisDevice)
    }

    /// The app's own lock ("Require Face ID to open"), copied here for the
    /// extension (review finding 2): under it, a notification offers Review
    /// only. The app writes it whenever it changes and at every launch.
    static let deviceAccount = "@device"

    static func appLock(group: String?) -> Bool {
        guard let d = Keychain.read(service: prefsService, account: deviceAccount, group: group),
              let v = try? JSONDecoder().decode([String: Bool].self, from: d) else { return false }
        return v["appLock"] ?? false
    }

    static func setAppLock(_ on: Bool, group: String?) {
        guard let d = try? JSONEncoder().encode(["appLock": on]) else { return }
        Keychain.write(d, service: prefsService, account: deviceAccount, group: group, accessibility: .afterFirstUnlockThisDevice)
    }

    /// The device as a notification is drawn or acted on: the app's lock,
    /// whether a passcode is set (without one, device authentication asks
    /// nothing), and — the app's to say — whether protected data is there.
    static func device(group: String?, protectedData: Bool = true) -> AgentNoticeDevice {
        AgentNoticeDevice(appLock: appLock(group: group),
                          hasPasscode: LAContext().canEvaluatePolicy(.deviceOwnerAuthentication, error: nil),
                          protectedData: protectedData)
    }

    static func counts(group: String?) -> [String: Int] {
        guard let d = Keychain.read(service: badgeService, account: badgeAccount, group: group),
              let c = try? JSONDecoder().decode([String: Int].self, from: d) else { return [:] }
        return c
    }

    /// Records `workspace`'s count and answers the total across workspaces.
    @discardableResult
    static func setCount(_ n: Int, for workspace: String, group: String?) -> Int {
        var c = counts(group: group)
        c[workspace] = AgentBadge.clamp(n) // 0…9999 (review finding 3): a hostile count never reaches the sum
        if let d = try? JSONEncoder().encode(c) {
            Keychain.write(d, service: badgeService, account: badgeAccount, group: group, accessibility: .afterFirstUnlockThisDevice)
        }
        return AgentBadge.total(c)
    }

    static func forget(_ workspace: String, group: String?) {
        Keychain.delete(service: prefsService, account: workspace, group: group)
        var c = counts(group: group)
        c[workspace] = nil
        if let d = try? JSONEncoder().encode(c) {
            Keychain.write(d, service: badgeService, account: badgeAccount, group: group, accessibility: .afterFirstUnlockThisDevice)
        }
        setInboxAdjust(nil, workspace, group: group)
        if var n = Keychain.read(service: badgeService, account: newestAccount, group: group).flatMap({ try? JSONDecoder().decode([String: String].self, from: $0) }),
           n.removeValue(forKey: workspace) != nil, let d = try? JSONEncoder().encode(n) {
            Keychain.write(d, service: badgeService, account: newestAccount, group: group, accessibility: .afterFirstUnlockThisDevice)
        }
    }

    // The notification inbox (D347): a push carries xbind's count of the
    // workspace's inbox (`badge`); the app's badge also counts what Needs
    // you lists without a row, and once what several rows stand for. The
    // app keeps the difference it last saw here, which the extension adds.
    static let adjustAccount = "inbox-adjust"

    static func inboxAdjust(_ workspace: String, group: String?) -> Int {
        guard let d = Keychain.read(service: badgeService, account: adjustAccount, group: group),
              let a = try? JSONDecoder().decode([String: Int].self, from: d) else { return 0 }
        return Swift.max(-AgentBadge.max, Swift.min(AgentBadge.max, a[workspace] ?? 0))
    }

    /// The row whose push last said a workspace's count, by which one that
    /// was overtaken on its way is known (InboxBadge.isOutdated). True: `row`'s
    /// count is taken, and remembered.
    static let newestAccount = "inbox-newest"

    static func takesBadge(of row: String, count: Int, _ workspace: String, group: String?) -> Bool {
        guard !row.isEmpty else { return true }
        var a = Keychain.read(service: badgeService, account: newestAccount, group: group).flatMap { try? JSONDecoder().decode([String: String].self, from: $0) } ?? [:]
        let newest = a[workspace] ?? ""
        if InboxBadge.isOutdated(row: row, count: count, newest: newest) { return false }
        guard row > newest else { return true }
        a[workspace] = row
        if let d = try? JSONEncoder().encode(a) {
            Keychain.write(d, service: badgeService, account: newestAccount, group: group, accessibility: .afterFirstUnlockThisDevice)
        }
        return true
    }

    static func setInboxAdjust(_ n: Int?, _ workspace: String, group: String?) {
        var a: [String: Int] = [:]
        if let d = Keychain.read(service: badgeService, account: adjustAccount, group: group),
           let old = try? JSONDecoder().decode([String: Int].self, from: d) { a = old }
        guard a[workspace] != n else { return }
        a[workspace] = n
        if let d = try? JSONEncoder().encode(a) {
            Keychain.write(d, service: badgeService, account: adjustAccount, group: group, accessibility: .afterFirstUnlockThisDevice)
        }
    }
}
