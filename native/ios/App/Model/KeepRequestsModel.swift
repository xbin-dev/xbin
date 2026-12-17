import Foundation
import Observation
import XbinCore

/// "Keep my agent sessions' model requests for Diagnose context" (D354, the
/// app's half): the person's switch (`keepRequests` in /agent/prefs, on by
/// default), what was kept deleted on their word (`DELETE
/// /agent/requests`), and — for a workspace admin — the workspace's own
/// switch (the connector's `sessions.keep`, `GET/PUT /llm/config`). Read
/// and written with the device's session; what xbind answers is the state.
/// The words and rules are XbinCore's KeepRequests (the web's own).
@MainActor
@Observable
final class KeepRequestsModel {
    let workspace: WorkspaceModel
    /// The person's preferences as xbind answered them (nil: not read, or
    /// a session that keeps none).
    private(set) var prefs: JSONValue?
    /// The workspace's switch as the person reads it (`GET /llm`), and as
    /// an admin reads and sets it (`GET /llm/config`).
    private(set) var workspaceKeeps: Bool?
    private(set) var config: JSONValue?
    /// Keeping was just switched off: the offer to delete what is kept.
    var asking = false
    private(set) var busy = ""
    /// What the last act came to: a line, good or bad, and whose (`keep`:
    /// the person's switch and its delete; `ws`: the workspace's).
    private(set) var said: (ok: Bool, text: String, of: String)?

    init(workspace: WorkspaceModel) { self.workspace = workspace }

    var isAdmin: Bool { workspace.whoami?.admin ?? false }
    var on: Bool { KeepRequests.on(prefs) }
    /// The workspace keeps none: the person's switch is off and says why.
    var workspaceOff: Bool { workspaceKeeps == false }
    /// The admin's row: shown where the connector says `sessions.keep`.
    var adminKeep: Bool? { isAdmin ? KeepRequests.workspace(config) : nil }
    var hostLocked: Bool { KeepRequests.hostLocked(config) }

    private func get(_ req: APIRequest) async -> JSONValue? {
        guard let r = try? await workspace.auth.send(req), r.isSuccess else { return nil }
        return try? r.json()
    }

    func load() async {
        async let p = get(DelegateRoute.prefs)
        async let s = get(KeepRequests.llmStatus)
        async let c = isAdmin ? get(KeepRequests.llmConfig) : nil
        if let pj = await p, pj.objectValue != nil { prefs = pj }
        workspaceKeeps = KeepRequests.workspace(await s)
        config = await c
        if let k = KeepRequests.workspace(config) { workspaceKeeps = k }
    }

    /// The person's switch: one merge patch; turning it off offers to
    /// delete what was kept.
    func set(_ want: Bool) async {
        guard busy.isEmpty, let patch = KeepRequests.patch(prefs, on: want) else { return }
        busy = "keep"
        said = nil
        asking = false
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(DelegateRoute.setPrefs(patch))
            guard r.isSuccess else {
                said = (false, (try? r.json())?["error"]?.stringValue ?? CodingAgents.Words.unsavedChange, "keep")
                Haptics.failed()
                return
            }
            prefs = (try? r.json()) ?? prefs
            if !want { asking = true }
        } catch {
            said = (false, workspace.describe(error), "keep")
            Haptics.failed()
        }
    }

    /// "Delete them": every model request kept of the person's sessions.
    func deleteKept() async {
        guard busy.isEmpty else { return }
        busy = "drop"
        said = nil
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(KeepRequests.deleteRequest)
            if r.isSuccess {
                said = (true, KeepRequests.deleted, "keep")
                asking = false
                Haptics.settle()
            } else {
                said = (false, (try? r.json())?["error"]?.stringValue ?? "They couldn't be deleted (\(r.status)).", "keep")
            }
        } catch {
            said = (false, "xbind could not be reached. Check the connection and try again.", "keep")
        }
    }

    /// "Keep them": the offer goes, nothing is deleted.
    func leave() { asking = false }

    /// The workspace's switch (an admin's): the answer is the state.
    func setWorkspace(_ want: Bool) async {
        guard busy.isEmpty, isAdmin else { return }
        busy = "ws"
        said = nil
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(KeepRequests.setWorkspace(want))
            guard r.isSuccess else {
                said = (false, (try? r.json())?["error"]?.stringValue ?? CodingAgents.Words.unsavedChange, "ws")
                Haptics.failed()
                return
            }
            if let j = try? r.json(), KeepRequests.workspace(j) != nil { config = j } else { config = await get(KeepRequests.llmConfig) }
            workspaceKeeps = KeepRequests.workspace(config) ?? want
        } catch {
            said = (false, workspace.describe(error), "ws")
            Haptics.failed()
        }
    }
}
