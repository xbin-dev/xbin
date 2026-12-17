import Foundation
import Observation
import XbinCore

/// What the person's coding agents last said of the account they run on and
/// of its plan usage (D360; docs/protocol/signins.md §Plan usage and the
/// account): `GET /agent/usage`, then each `agent-usage` event on the
/// person's own events socket replaces the row with its key. xbind keeps it
/// in memory only, and it is the person's alone: an admin's view-as, a
/// token that isn't theirs, an older xbind — a 403 or 404 — draw nothing.
/// It never goes to a log, a notification, a widget or a share sheet: the
/// app reads it here and shows it in Settings → Coding agents and on an
/// agent screen's header, nowhere else.
@MainActor @Observable
final class AgentUsageModel {
    @ObservationIgnored weak var workspace: WorkspaceModel?
    /// By key: `saved:<sign-in id>`, `home:<harness>`, `home:<harness>:tile:<id>`.
    private(set) var rows: [String: AgentUsage] = [:]
    /// Read once at least (a resync reads again).
    private(set) var loaded = false
    /// The route answered: this xbind keeps usage and it is the person's own device.
    private(set) var served = false
    /// The relative words ("resets in …", "seen … ago") are recomputed from
    /// this: views that show them tick it every minute.
    private(set) var now = Date()
    /// "Show my account's email" — this device's choice, on by default.
    var showEmail: Bool {
        didSet { UserDefaults.standard.set(showEmail, forKey: Self.showEmailKey) }
    }
    static let showEmailKey = "usage.showEmail"

    init(workspace: WorkspaceModel) {
        self.workspace = workspace
        let d = UserDefaults.standard
        showEmail = d.object(forKey: Self.showEmailKey) == nil ? true : d.bool(forKey: Self.showEmailKey) // (bool: a launch's "-usage.showEmail NO" too)
    }

    func load() async {
        guard let w = workspace, let r = try? await w.auth.send(DelegateRoute.agentUsage) else { return }
        loaded = true
        served = r.isSuccess
        guard r.isSuccess, let j = try? r.json() else {
            if r.status == 403 || r.status == 404 { rows = [:] } // not the person's own device, or an xbind without it: nothing
            return
        }
        var next: [String: AgentUsage] = [:]
        for u in AgentUsage.list(j) { next[u.key] = u }
        if next != rows { rows = next }
        tick()
    }

    /// How many times each row was said live (an event, a session's
    /// answer) — not by a list read: a header shows a row its session's
    /// agent said, never one kept from before.
    private(set) var said: [String: Int] = [:]

    /// `agent-usage` events heard: a header that has no key for its
    /// session yet asks again on each.
    private(set) var heard = 0

    /// One `agent-usage` event (the person's own socket).
    func hear(_ u: AgentUsage) {
        heard += 1
        #if DEBUG
        NSLog("xbin-usage event %d: %@", heard, u.key) // (the key alone: never an account's name or email)
        #endif
        apply(u)
    }

    /// A row said live: replaced whole.
    func apply(_ u: AgentUsage) {
        said[u.key, default: 0] += 1
        if rows[u.key] != u { rows[u.key] = u }
    }

    /// The key of the row a live session of the person's reports into
    /// (`?session=`; its snapshot, where one was said, kept in ``rows``):
    /// nil — someone else's session, the connector, an unknown one, a 403.
    func key(forSession id: String) async -> (key: String, usage: AgentUsage?)? {
        guard let w = workspace else { return nil }
        let r: APIResponse
        do { r = try await w.auth.send(DelegateRoute.agentUsage(session: id)) } catch {
            #if DEBUG
            NSLog("xbin-usage route session …%@ failed: %@", String(id.suffix(4)), "\(error)")
            #endif
            return nil
        }
        #if DEBUG
        NSLog("xbin-usage route session …%@: %d %@", String(id.suffix(4)), r.status, (try? r.json()).map { AgentUsage.forSession($0).key } ?? "-")
        #endif
        guard r.isSuccess, let j = try? r.json() else { return nil }
        let s = AgentUsage.forSession(j)
        guard !s.key.isEmpty else { return nil }
        if let u = s.usage { apply(u) }
        return s
    }

    /// The key a session reports into, once known (the header follows the
    /// events for it).
    func row(_ key: String) -> AgentUsage? { rows[key] }

    func tick() { now = Date() }

    /// What a coding agent's line in Settings shows: the snapshot of the
    /// sign-in its sessions use — the default saved one, or the CLI's own
    /// login in the home where that comes first or nothing is saved.
    func binding(for h: SignInsList.Harness?, harness id: String) -> (usage: AgentUsage?, kind: String) {
        let home = rows["home:\(id)"]
        if let own = h?.ownLogin, own.wins, home != nil { return (home, "") }
        if let sg = h?.signins.first(where: { $0.isDefault }) ?? h?.signins.first { return (rows["saved:\(sg.id)"], sg.kind) }
        return (home, "")
    }
}
