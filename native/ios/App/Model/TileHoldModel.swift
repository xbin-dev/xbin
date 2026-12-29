import Foundation
import Observation
import XbinCore
import XbinTerm

/// A tile held while a coding agent works on it (D344; the web's
/// frame-hold.js): `GET /api/xbin/tile-build?tile=` when shown, then the
/// tile's `hold` events (a reconnect reads it again), and Reload now —
/// `POST` the same — with its result. A 403 or 404 (an xbind before D344, a
/// person who may not build the tile) shows nothing. The words and the rule
/// are XbinCore's (``TileHold``, ``TileHoldWords``); ``TileHoldBar`` draws it
/// wherever the app shows a tile's state by its agent: the tile's sessions
/// screen, under its tabs, and the tile's agent strip.
@MainActor
@Observable
final class TileHoldModel {
    let tile: String
    @ObservationIgnored private weak var workspace: WorkspaceModel?
    /// The hold as read and followed; nil: nothing to show (unread, refused, older).
    private(set) var hold: TileHold?
    /// This app's Reload now is on its way.
    private(set) var busy = false
    /// What the last Reload now came to when it didn't build ("" none).
    private(set) var error = ""

    init(tile: String, workspace: WorkspaceModel) {
        self.tile = tile
        self.workspace = workspace
    }

    /// The chip shows: held with files waiting, or a build now running.
    var shown: Bool { hold?.shown(busy: busy) ?? false }

    /// How many more tiles the session at work on this one has (0: it alone).
    var more: Int {
        let at = workspace?.sessions.first { $0.isAgentBusy && $0.on.several && $0.on.has(tile) }
        return at?.on.others.count ?? 0
    }

    func load() async {
        guard let w = workspace,
              let r = try? await w.auth.send(APIRequest("GET", TileHold.path(tile))) else { return }
        guard r.isSuccess, let j = try? r.json() else {
            if r.status == 403 || r.status == 404 { hold = nil }
            return
        }
        hold = TileHold(json: j)
    }

    /// Follows the tile's `hold` events until cancelled.
    func follow() async {
        guard let w = workspace else { return }
        for await e in w.events.holds(of: tile) {
            guard let e else {
                await load()
                continue
            }
            if let h = hold { hold = h.updated(by: e) } // (a refused read stays refused)
        }
    }

    /// Builds and reloads the tile now: the working mark until it answers;
    /// on a failed build the phase and the first line of the error.
    func reloadNow() async {
        guard let w = workspace, !busy else { return }
        busy = true
        error = ""
        defer { busy = false }
        do {
            let r = try await w.auth.send(APIRequest("POST", TileHold.path(tile)))
            let j = try? r.json()
            if !r.isSuccess {
                error = TileHoldWords.refused(status: r.status, error: j?["error"]?.stringValue ?? "")
            } else {
                error = TileBuildResult(json: j).failure
            }
        } catch {
            self.error = TileHoldWords.unreachable
        }
        await load()
    }
}
