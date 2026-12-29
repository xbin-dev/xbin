import Foundation
import Observation
import XbinCore
import XbinTerm

// A session on several tiles (docs/protocol/agents.md §Sessions on several
// tiles), the app's state around it: the list tiles are ticked in, the home
// question asked once before such a session starts, and where each tile of
// one stands. The rules are the packages' (XbinTerm's SessionTiles and
// TilePick, XbinCore's TilesHomeQuestion and TileStanding).

/// "Add tiles": xbind's list for a tile, and what is ticked in it.
@MainActor
@Observable
final class TilePickModel: Identifiable {
    let workspace: WorkspaceModel
    var pick: TilePick
    /// xbind answered at least once.
    private(set) var loaded = false
    private(set) var problem: String?

    /// `has`: the tiles a running session has already.
    init(workspace: WorkspaceModel, first: String, has: [String] = []) {
        self.workspace = workspace
        pick = TilePick(first: first, has: has)
    }

    func load() async {
        do {
            let r = try await workspace.auth.call(APIRequest("GET", TilePickList.path(pick.first)))
            guard let list = TilePickList.decode(r.body) else { return }
            pick.take(list)
            loaded = true
            problem = nil
        } catch {
            problem = workspace.describe(error)
        }
    }
}

/// The home question for a session on several tiles, asked once for all of
/// them before it starts.
@MainActor
@Observable
final class TilesHomeModel {
    private(set) var question: TilesHomeQuestion?
    private(set) var problem = ""
    private(set) var busy = false
    @ObservationIgnored private var waits: CheckedContinuation<TilesHomeQuestion.Choice?, Never>?

    /// The sheet's binding: swiped away is Cancel.
    var asking: Bool {
        get { question != nil }
        set { if !newValue { answer(nil) } }
    }

    /// The person's answer (nil: Cancel).
    func answer(_ c: TilesHomeQuestion.Choice?) {
        guard let w = waits else { return }
        waits = nil
        w.resume(returning: c)
    }

    /// True: the session may start on `on` — nobody has to be asked, or the
    /// person answered. One tile is never asked about. `talk`: they are given
    /// to a running conversation in the person's own home.
    func settle(_ w: WorkspaceModel, _ on: SessionTiles, talk: Bool = false) async -> Bool {
        guard question == nil else { return false } // (another start's, still open)
        guard on.several, var q = await read(w, on.all) else { return true }
        problem = ""
        q.talk = talk
        defer { question = nil; problem = "" }
        while true {
            let choice = await withCheckedContinuation { c in
                waits = c
                question = q
            }
            guard let choice else { return false }
            busy = true
            problem = await send(w, q, choice)
            if problem.isEmpty { busy = false; return true }
            // what is still open, as it stands now (a tile that changed has another question)
            let again = await read(w, on.all)
            busy = false
            guard let again else { return true }
            q = again
            q.talk = talk
        }
    }

    /// Each tile's own question, those the person has not answered; nil: none.
    private func read(_ w: WorkspaceModel, _ tiles: [String]) async -> TilesHomeQuestion? {
        let auth = w.auth
        let found = await withTaskGroup(of: (TileHomeQuestion?, settled: Bool).self, returning: [String: TileHomeQuestion].self) { g in
            for t in tiles {
                g.addTask {
                    guard let r = try? await auth.send(TilesHomeQuestion.request(t)), r.isSuccess else { return (nil, false) }
                    let j = try? r.json()
                    return (TileHomeQuestion.of(j, tile: t), TileHomeQuestion.settles(j))
                }
            }
            var out: [String: TileHomeQuestion] = [:], settled = false
            for await (q, fresh) in g {
                if let q { out[q.tile] = q }
                settled = settled || fresh
            }
            return settled ? [:] : out
        }
        return TilesHomeQuestion(tiles.compactMap { found[$0] })
    }

    /// Why it wasn't taken ("" it was).
    private func send(_ w: WorkspaceModel, _ q: TilesHomeQuestion, _ c: TilesHomeQuestion.Choice) async -> String {
        for t in q.tiles {
            do {
                let r = try await w.auth.send(TilesHomeQuestion.answer(t, c))
                if r.isSuccess { continue }
                let j = try? r.json()
                if r.status == 409, j?["changed"]?.boolValue == true { return TilesHomeQuestion.Words.changed }
                return "\(t.tile): \(j?["error"]?.stringValue ?? "it wasn't taken (\(r.status))")"
            } catch {
                return w.describe(error)
            }
        }
        return ""
    }
}

/// Where each tile of a session stands, while its list is open.
@MainActor
@Observable
final class SessionTilesModel {
    let workspace: WorkspaceModel
    let on: SessionTiles
    private let holds: [String: TileHoldModel]

    init(workspace: WorkspaceModel, on: SessionTiles) {
        self.workspace = workspace
        self.on = on
        holds = Dictionary(uniqueKeysWithValues: on.all.map { ($0, TileHoldModel(tile: $0, workspace: workspace)) })
    }

    /// Reads and follows every tile's hold until the list closes, and reads
    /// once which of them are being built.
    func follow() async {
        await withTaskGroup(of: Void.self) { g in
            g.addTask { [workspace] in
                if let j = try? await workspace.auth.json(APIRequest("GET", "/api/xbin/components")) { await workspace.hearBuilds(j) }
            }
            for h in holds.values {
                g.addTask { await h.load() }
                g.addTask { await h.follow() }
            }
        }
    }

    /// `working`: the session itself is at work.
    func standing(_ tile: String, working: Bool) -> TileStanding {
        TileStanding(building: workspace.building[tile] != nil, heard: workspace.buildHeard[tile], hold: holds[tile]?.hold, working: working)
    }
}

extension WorkspaceModel {
    /// "Orders and 5 more", the tiles by their titles; the one tile's title alone.
    func name(of on: SessionTiles) -> String {
        let first = tile(on.first)?.title ?? TileInfo.humanize(on.first)
        return on.several ? "\(first) and \(on.others.count) more" : first
    }
}
