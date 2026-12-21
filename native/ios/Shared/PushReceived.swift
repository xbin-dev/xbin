import Foundation
import XbinCore

/// What this phone did with its notifications (D394; XbinCore's PushReceipt),
/// shared by the Notification Service Extension and the app through the
/// Keychain group they already share (the app has no app group). Each writer
/// keeps its own ring — an item each, so neither overwrites what the other
/// just wrote — of at most 50 content-free receipts: an identifier, a row id,
/// a kind, the app's workspace id, a time and a code. Nothing here opens a
/// push or reaches a workspace.
///
/// The items are readable after the first unlock, as the push keys are: the
/// extension records while the phone is locked. Before the first unlock
/// since a start the Keychain gives neither the keys nor this record — the
/// push stays "New activity", and its receipt waits in the extension's memory
/// for its next write (lost if the system ends the extension first).
enum PushReceivedStore {
    enum Writer: String, Sendable {
        case `extension` = "nse"
        case app
    }

    static let service = "dev.xbin.pushreceived"

    /// What a writer couldn't store yet (the Keychain refused: locked).
    private final class Waiting: @unchecked Sendable {
        let lock = NSLock()
        var receipts: [String: [PushReceipt]] = [:]
    }

    private static let waiting = Waiting()

    /// Adds `receipt` to `writer`'s ring (with whatever waited); false when
    /// the Keychain refused it (it waits for the next one).
    @discardableResult
    static func record(_ receipt: PushReceipt, by writer: Writer, group: String?) -> Bool {
        let w = waiting
        w.lock.lock()
        defer { w.lock.unlock() }
        let new = (w.receipts[writer.rawValue] ?? []) + [receipt]
        var ring = PushReceiptLog(data: Keychain.read(service: service, account: writer.rawValue, group: group))
        ring.add(new)
        if Keychain.write(ring.data, service: service, account: writer.rawValue, group: group, accessibility: .afterFirstUnlockThisDevice) {
            w.receipts[writer.rawValue] = nil
            return true
        }
        w.receipts[writer.rawValue] = Array(new.suffix(PushReceiptLog.capacity))
        return false
    }

    /// Both rings together, oldest first.
    static func load(group: String?) -> [PushReceipt] {
        PushReceiptLog.merged([Writer.extension, .app].map {
            PushReceiptLog(data: Keychain.read(service: service, account: $0.rawValue, group: group))
        })
    }
}

/// Opening a push with this phone's workspace keys, and why not when not
/// (native/spec/push.md §4 steps 1–3): the extension's reading, which Debug's
/// in-app draw (`-XbinDrawPushInApp`) uses too.
enum PushUnseal {
    struct Opened {
        var appWorkspace: String
        var payload: PushPayload
        /// The switcher title, for the notification's subtitle.
        var title: String?
    }

    enum Outcome {
        case opened(Opened)
        case unopened(PushUnopened)
    }

    static func open(userInfo: [AnyHashable: Any], group: String?) -> Outcome {
        guard let raw = userInfo["xbin"] else { return .unopened(.none) }
        guard JSONSerialization.isValidJSONObject(raw), let data = try? JSONSerialization.data(withJSONObject: raw),
              let json = try? JSONValue(parsing: data), let env = PushEnvelope(json: json) else { return .unopened(.envelope) }
        let ring = PushKeyring.load(group: group)
        if ring.entries.isEmpty, Keychain.lockedOut(service: PushKeyring.service, account: PushKeyring.account, group: group) {
            return .unopened(.locked)
        }
        let candidates = ring.entries.map { (appWorkspace: $0.workspace, pushWorkspace: $0.pushWorkspace) }
        let found = PushOpener.openReporting(env, candidates: candidates) { ws in
            ring[ws].flatMap { PushCrypto.open(env, privateKey: $0.privateKey) }
        }
        switch found {
        case .opened(let o): return .opened(Opened(appWorkspace: o.appWorkspace, payload: o.payload, title: ring[o.appWorkspace]?.title))
        case .unopened(let why): return .unopened(why)
        }
    }

    /// The receipt for what came of the notification `id`: shown with its
    /// own text, or left as "New activity" and why.
    static func receipt(_ outcome: Outcome, id: String, at: Date = Date()) -> PushReceipt {
        switch outcome {
        case .opened(let o):
            return PushReceipt(id: id, row: o.payload.id, kind: o.payload.kind, workspace: o.appWorkspace,
                               at: at.timeIntervalSince1970, outcome: .shown)
        case .unopened(let why):
            return PushReceipt(id: id, at: at.timeIntervalSince1970, outcome: .unopened, reason: why.rawValue)
        }
    }
}
