import Foundation
import Observation
import XbinCore

/// What the app knows of its own push, kept where the Notifications
/// section's status line and the Diagnostics screen read it (D394): the
/// permission as last read, each step's last attempt with its error and
/// time (Apple's token; per workspace the relay handle and the registration
/// — UserDefaults, nothing secret), what each workspace said (`GET
/// /push/status`, D391, or an older xbind's `GET /devices/push`), the test
/// notification's answer and the received record. PushManager reports into
/// it; XbinCore's PushStatusLine decides the line.
@MainActor @Observable
final class PushHealth {
    static let shared = PushHealth()

    private(set) var permission: PushPermission?
    private(set) var steps: PushSteps
    /// `GET /push/status` per app workspace (D391).
    private(set) var full: [String: PushServerStatus] = [:]
    /// Whether the workspace answers `GET /push/status` (false: an older
    /// xbind — its record is not shown; nil: not asked yet).
    private(set) var hasStatus: [String: Bool] = [:]
    /// `GET /devices/push` (or the registration's answer) per app workspace.
    private(set) var listing: [String: PushServerStatus] = [:]
    private(set) var tests: [String: PushTestAnswer] = [:]
    /// Something runs for the workspace: a test, Register again, Turn on (one mark).
    private(set) var working: [String: String] = [:]
    /// What a fix was refused with, by workspace (Turn on's 502: the relay's words).
    private(set) var fixWords: [String: String] = [:]
    /// Both writers' receipts, oldest first (refreshed with the screen).
    private(set) var received: [PushReceipt] = []

    private static let key = "pushSteps"

    init() {
        steps = UserDefaults.standard.data(forKey: Self.key).flatMap { try? JSONDecoder().decode(PushSteps.self, from: $0) } ?? PushSteps()
    }

    private var now: Double { Date().timeIntervalSince1970 }

    private func save() {
        if let d = try? JSONEncoder().encode(steps) { UserDefaults.standard.set(d, forKey: Self.key) }
    }

    // MARK: What PushManager reports

    func permissionRead(_ p: PushPermission) {
        if permission != p { permission = p }
    }

    func tokenArrived() {
        steps.apns = PushStep(at: now)
        save()
    }

    func tokenFailed(_ words: String) {
        steps.apns = PushStep(at: now, error: words)
        save()
    }

    func relayStep(_ ws: String, error: String?, newHandle: Bool) {
        steps[ws].relay = PushStep(at: now, error: error)
        if newHandle, error == nil { steps[ws].handleAt = now }
        save()
    }

    func xbindStep(_ ws: String, error: String?) {
        steps[ws].xbind = PushStep(at: now, error: error)
        // the workspace took a handle the relay gave: an older relay failure no longer stands
        if error == nil, steps[ws].relay?.ok == false { steps[ws].relay = PushStep(at: now) }
        save()
    }

    /// The workspace lists this phone as registered, its handle usable: an
    /// earlier failure no longer stands.
    func confirmed(_ ws: String) {
        var s = steps[ws]
        if s.relay?.ok == false { s.relay = PushStep(at: now) }
        if s.xbind?.ok == false { s.xbind = PushStep(at: now) }
        guard s != steps[ws] else { return }
        steps[ws] = s
        save()
    }

    func listed(_ ws: String, _ json: JSONValue) {
        listing[ws] = PushServerStatus(json: json)
    }

    func forget(_ ws: String) {
        steps.workspaces[ws] = nil
        full[ws] = nil
        hasStatus[ws] = nil
        listing[ws] = nil
        tests[ws] = nil
        fixWords[ws] = nil
        save()
    }

    // MARK: What the screen does

    /// Reads it all again for `w`: the permission, what the workspace says,
    /// the received record.
    func refresh(_ w: WorkspaceModel) async {
        await PushManager.shared.readPermission()
        reloadReceived()
        if let r = try? await w.auth.send(APIRequest("GET", PushServerStatus.route)) {
            if r.isSuccess, let j = try? r.json() {
                full[w.id] = PushServerStatus(json: j)
                hasStatus[w.id] = true
            } else if r.status == 404 || r.status == 405 {
                hasStatus[w.id] = false // an older xbind: nothing more to say
            }
        }
        if let j = try? await w.auth.json(APIRequest("GET", PushAPI.registrations)) { listing[w.id] = PushServerStatus(json: j) }
    }

    /// The received record read again (on this phone: no request).
    func reloadReceived() {
        let r = PushManager.shared.receivedLog()
        if r != received { received = r }
    }

    func sendTest(_ w: WorkspaceModel) async {
        guard working[w.id] == nil else { return }
        working[w.id] = PushDiagnosticsWords.sendTest
        tests[w.id] = nil
        // a refusal's words: the status sentence held for its code (D391's 409 has none)
        let status = full[w.id]
        let answer = await PushManager.shared.sendTest(w) { code in status?.why == code ? status?.words : nil }
        tests[w.id] = answer
        working[w.id] = nil
        await refresh(w)
    }

    func registerAgain(_ w: WorkspaceModel) async {
        guard working[w.id] == nil else { return }
        working[w.id] = PushDiagnosticsWords.registerAgain
        fixWords[w.id] = nil
        await PushManager.shared.registerAgain(w)
        working[w.id] = nil
        await refresh(w)
    }

    /// An admin's Turn on (the off line's fix): push on for the workspace,
    /// then this iPhone registered at once (Register again's path), and the
    /// line decided anew. No confirmation; the app has no Turn off.
    func turnOn(_ w: WorkspaceModel) async {
        guard working[w.id] == nil else { return }
        working[w.id] = PushDiagnosticsWords.turnOn
        fixWords[w.id] = nil
        do {
            let r = try await w.auth.send(PushServerStatus.turnOn)
            if r.isSuccess {
                await PushManager.shared.registerAgain(w)
            } else {
                fixWords[w.id] = APIError(r).message // 409: the environment sets it; 502: the relay's words
            }
        } catch {
            fixWords[w.id] = w.describe(error)
        }
        working[w.id] = nil
        await refresh(w)
    }

    // MARK: What is shown

    /// This phone's registration as the workspace has it (the fuller
    /// answer first).
    func device(_ w: WorkspaceModel) -> PushServerDevice? {
        let id = PushManager.shared.deviceID(w)
        return full[w.id]?.device(id) ?? listing[w.id]?.device(id)
    }

    /// Whether the workspace lists this phone (nil: not read) — by either
    /// answer: the registration's own, made after a status read, counts.
    func registered(_ w: WorkspaceModel) -> Bool? {
        let id = PushManager.shared.deviceID(w)
        let answers = [full[w.id], listing[w.id]].compactMap { $0 }
        guard !answers.isEmpty else { return nil }
        return answers.contains { $0.device(id) != nil }
    }

    func facts(_ w: WorkspaceModel) -> PushHealthFacts {
        let pm = PushManager.shared
        let st = pm.state(w.id)
        let d = device(w)
        let server = full[w.id] ?? listing[w.id]
        return PushHealthFacts(relaySet: !pm.relayHost.isEmpty, permission: permission, token: pm.apnsToken, apns: steps.apns,
                               handle: st.handle != nil && st.relay == pm.relayOrigin, relay: steps[w.id].relay,
                               registered: registered(w), needsNewHandle: d?.needsNewHandle ?? false, xbind: steps[w.id].xbind,
                               enabled: server?.enabled, serverWords: full[w.id]?.words ?? "", serverWhy: full[w.id]?.why ?? "",
                               lastResult: d?.lastResult ?? "", lastWords: d?.lastWords ?? "", admin: full[w.id]?.admin ?? false,
                               device: AppInfo.device)
    }

    /// The permission was read and the workspace answered: the line can be
    /// said without guessing (before that, nothing is claimed wrong).
    func known(_ w: WorkspaceModel) -> Bool { permission != nil && (full[w.id] != nil || listing[w.id] != nil) }

    /// The notification inbox's line for `w` (nil: none — On, a new
    /// install, a build without a relay, or not known yet).
    func inboxLine(_ w: WorkspaceModel) -> PushStatusLine? { known(w) ? PushStatusLine.inbox(facts(w)) : nil }

    func line(_ w: WorkspaceModel) -> PushStatusLine { PushStatusLine.decide(facts(w)) }

    /// The Received rows about `w` (and those no workspace is known for).
    func receivedRows(_ w: WorkspaceModel) -> [PushReceivedRow] { PushReceivedRow.rows(received, workspace: w.id) }

    /// How many the person put away on this phone that `w` isn't told of yet.
    func untold(_ w: WorkspaceModel) -> Int { PhoneAlerts.shared.with { $0.untold(w.id).count } ?? 0 }

    /// The workspace's record, newest first (nil: an xbind without it).
    func log(_ w: WorkspaceModel) -> [PushLogEntry]? { hasStatus[w.id] == true ? full[w.id]?.log ?? [] : nil }

    /// "Copy diagnostics": all of the screen, plain, nothing secret.
    func report(_ w: WorkspaceModel) -> String {
        let pm = PushManager.shared
        let st = pm.state(w.id)
        return PushDiagnosticsReport.text(.init(
            app: AppInfo.version, workspace: w.origin.authority, line: line(w), permission: permission, token: pm.apnsToken,
            apns: steps.apns, production: AppInfo.apnsProduction, relayHost: pm.relayHost, handle: st.handle, steps: steps[w.id],
            device: device(w), registered: registered(w), received: receivedRows(w), log: log(w), untold: untold(w), noun: AppInfo.device))
    }
}
