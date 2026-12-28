import Foundation
import UIKit
import UserNotifications
import XbinCore

/// Push's diagnostics, the system's side (D394): the permission as the system
/// has it — read at every start, every return to the front and whenever the
/// Notifications section shows —, Apple's refusal of a token, Register again,
/// and the received record (Shared/PushReceived.swift). What is decided from
/// them is XbinCore's (PushDiagnostics.swift); what is kept is PushHealth's.
extension PushManager {
    /// Reads the permission and its parts, for the status line and the
    /// screen. Debug's `-XbinPushPermission <status>` stands in for the
    /// system's answer (the UI tests can't script a simulator's).
    @discardableResult
    func readPermission() async -> PushPermission {
        #if DEBUG
        if let seam = Self.permissionSeam {
            PushHealth.shared.permissionRead(seam)
            return seam
        }
        #endif
        let p: PushPermission = await withCheckedContinuation { c in
            UNUserNotificationCenter.current().getNotificationSettings { s in c.resume(returning: Self.permission(s)) }
        }
        PushHealth.shared.permissionRead(p)
        return p
    }

    /// The app came to the front: the permission read again, and Apple
    /// asked for a token when it is allowed and there is none — the person
    /// allowed notifications in Settings since, or the last ask failed.
    func cameToFront() async {
        let p = await readPermission()
        guard relay != nil, p.allowed, apnsToken == nil else { return }
        await register()
    }

    /// `didFailToRegisterForRemoteNotificationsWithError`: Apple's words, kept.
    func didFailToRegister(_ error: any Error) {
        PushHealth.shared.tokenFailed(error.localizedDescription)
    }

    /// Register again (the status line's fix, the Diagnostics screen): with
    /// no token from Apple, ask again (the permission first); else a fresh
    /// relay handle and a fresh registration with the workspace.
    func registerAgain(_ w: WorkspaceModel) async {
        guard apnsToken != nil else {
            await start()
            return
        }
        await maintain(w, force: true)
    }

    /// The received record, both writers' (oldest first).
    func receivedLog() -> [PushReceipt] { PushReceivedStore.load(group: keyGroup) }

    /// The relay's host ("" none).
    var relayHost: String { relay?.host ?? "" }

    /// The relay's origin, as a workspace's push state names the relay its
    /// handle came from.
    var relayOrigin: String? { relay?.origin }

    #if DEBUG
    /// `-XbinPushPermission denied|notDetermined|authorized|provisional|ephemeral`
    /// (Debug builds): what the app reads as the system's permission.
    static var permissionSeam: PushPermission? {
        UserDefaults.standard.string(forKey: "XbinPushPermission").flatMap(PushPermission.seam)
    }
    #endif

    nonisolated static func permission(_ s: UNNotificationSettings) -> PushPermission {
        func part(_ v: UNNotificationSetting) -> PushPermission.Part {
            switch v {
            case .enabled: return .enabled
            case .disabled: return .disabled
            default: return .notSupported
            }
        }
        let status: PushPermission.Status
        switch s.authorizationStatus {
        case .authorized: status = .authorized
        case .denied: status = .denied
        case .provisional: status = .provisional
        case .ephemeral: status = .ephemeral
        default: status = .notDetermined
        }
        let style: PushPermission.Style
        switch s.alertStyle {
        case .banner: style = .banner
        case .alert: style = .alert
        default: style = .none
        }
        return PushPermission(status: status, lockScreen: part(s.lockScreenSetting), notificationCenter: part(s.notificationCenterSetting),
                              alert: part(s.alertSetting), alertStyle: style, sound: part(s.soundSetting),
                              timeSensitive: part(s.timeSensitiveSetting), summary: part(s.scheduledDeliverySetting))
    }
}

/// The app's receipts (D394): no banner because the person was at the place,
/// taken back because it ended, opened, put away here.
enum PushReceipts {
    static func record(_ outcome: PushReceipt.Outcome, id: String, info: [AnyHashable: Any]) {
        let r = PushReceipt(id: id, row: info["nid"] as? String ?? "", kind: info["kind"] as? String ?? "",
                            workspace: info["app"] as? String ?? "", at: Date().timeIntervalSince1970, outcome: outcome)
        PushReceivedStore.record(r, by: .app, group: AppInfo.sharedKeychainGroup)
    }

    /// Notifications taken back because their rows ended (`end`: how, by row).
    static func removed(_ ids: [String], delivered: [InboxDelivered], end: (String) -> InboxState?) {
        let now = Date().timeIntervalSince1970
        for id in ids {
            let d = delivered.first { $0.identifier == id }
            PushReceivedStore.record(PushReceipt(id: id, row: d?.nid ?? "", workspace: d?.app ?? "", at: now, outcome: .removed,
                                                 reason: InboxTaken(d.flatMap { end($0.nid) }).rawValue),
                                     by: .app, group: AppInfo.sharedKeychainGroup)
        }
    }

    /// Put away by the person: on the phone, or (`inApp`) in the app's list.
    static func dismissed(_ a: PhoneAlert, inApp: Bool = false) {
        PushReceivedStore.record(PushReceipt(id: a.id, row: a.row, workspace: a.app, at: Date().timeIntervalSince1970, outcome: .dismissed,
                                             reason: inApp ? PushReceipt.inApp : ""), by: .app, group: AppInfo.sharedKeychainGroup)
    }
}
