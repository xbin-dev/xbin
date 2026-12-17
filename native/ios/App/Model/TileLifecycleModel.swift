import Foundation
import Observation
import XbinCore

// Disable and delete in the app (D351, D352): the Delete… sheet's model,
// the Undo notices, the Deleted tiles screen's model. The routes are a
// person's own, called with the device's session; the words and rules are
// XbinCore's (TileDeleteWords, TileDeleteSay, TileManage — the web's own).

/// What a tile's menu asked for, presented by the window (TileLifecycleSheets).
enum TileAct: Identifiable, Equatable {
    case disable(String)
    case delete(String)
    /// The Deleted tiles screen, on a record when one is named (a link).
    case deleted(focus: String?)
    var id: String {
        switch self {
        case .disable(let p): return "disable:" + p
        case .delete(let p): return "delete:" + p
        case .deleted(let f): return "deleted:" + (f ?? "")
        }
    }
}

extension Notification.Name {
    /// A tile left the workspace: deleted here (object: the workspace's id;
    /// userInfo `tile`, `record`) — its placed cards become "gone" cards,
    /// screens showing it close. Restored: `xbinTileRestored`, the same keys.
    static let xbinTileGone = Notification.Name("xbinTileGone")
    static let xbinTileRestored = Notification.Name("xbinTileRestored")
}

/// The Delete… sheet: the preview first, then the path typed.
@MainActor
@Observable
final class TileDeleteModel {
    enum State: Equatable { case loading, ready, refused, missing, failed, busy }
    let workspace: WorkspaceModel
    let tile: String
    let admin: Bool
    private(set) var state: State = .loading
    private(set) var preview: TileDeleteWords.Preview?
    private(set) var error = ""
    var typed = ""
    var wipeNow = false { didSet { if !wipeNow { typedWipe = "" } } }
    var typedWipe = ""

    init(workspace: WorkspaceModel, tile: String) {
        self.workspace = workspace
        self.tile = tile
        admin = workspace.whoami?.admin ?? false
    }

    var body: JSONValue? { TileDeleteWords.body(tile, typed: typed, wipeNow: wipeNow, typedWipe: typedWipe) }
    var canDelete: Bool { body != nil && state == .ready }

    func load() async {
        state = .loading
        do {
            let r = try await workspace.auth.send(APIRequest("GET", TileDeleteWords.Route.preview(tile)))
            let j = try? r.json()
            if TileDeleteWords.routeMissing(r.status, j) { state = .missing; return }
            guard r.isSuccess else { error = TileDeleteWords.error(r); state = .failed; return }
            let m = TileDeleteWords.preview(j, admin: admin)
            preview = m
            state = m.refusal.isEmpty ? .ready : .refused
        } catch {
            self.error = TileDeleteSay.unreachable
            state = .failed
        }
    }

    /// POST /tiles/delete: the answer, or nil (the sheet says why).
    func delete() async -> JSONValue? {
        guard state == .ready, let body else { return nil }
        state = .busy
        error = ""
        defer { if state == .busy { state = .ready } }
        do {
            let r = try await workspace.auth.send(.json("POST", TileDeleteWords.Route.del, body))
            let j = try? r.json()
            if r.isSuccess { return j }
            error = TileDeleteWords.routeMissing(r.status, j) ? TileDeleteWords.missing("delete") : TileDeleteWords.error(r)
        } catch {
            self.error = TileDeleteSay.unreachableDelete
        }
        return nil
    }
}

/// The Undo notices: this person's deletes whose record stands, per
/// workspace, until restored, wiped or dismissed — and an Undo's result.
@MainActor
@Observable
final class TileLifecycleStore {
    static let shared = TileLifecycleStore()

    struct Notice: Identifiable, Equatable {
        var id: String
        var tile: String
        var text: String
        var undo: Bool
    }
    struct Result: Identifiable, Equatable {
        var id: String
        var ok: Bool
        var warn: Bool
        var text: String
        var lines: [String]
    }

    private(set) var notices: [String: [Notice]] = [:]
    private(set) var results: [String: [Result]] = [:]
    private(set) var busy: Set<String> = []

    func notices(_ w: WorkspaceModel) -> [Notice] { notices[w.id] ?? [] }
    func results(_ w: WorkspaceModel) -> [Result] { results[w.id] ?? [] }

    /// A delete's answer: its notice (Undo while the record stands, none for
    /// a wipe asked at once), the tile gone from the app's lists.
    func deleted(_ ans: JSONValue, in w: WorkspaceModel) {
        guard let id = ans["id"]?.stringValue, let tile = ans["tile"]?.stringValue else { return }
        let line = TileDeleteWords.deletedLine(ans, now: Date().timeIntervalSince1970 * 1000)
        notices[w.id, default: []].removeAll { $0.id == id }
        notices[w.id, default: []].insert(Notice(id: id, tile: tile, text: line.text, undo: line.undo), at: 0)
        NotificationCenter.default.post(name: .xbinTileGone, object: w.id, userInfo: ["tile": tile, "record": id])
        Task { await w.refresh() }
    }

    func dismiss(_ id: String, in w: WorkspaceModel) {
        notices[w.id]?.removeAll { $0.id == id }
        results[w.id]?.removeAll { $0.id == id }
    }

    /// Undo: the restore, then every offered binding and grant re-applied
    /// as the person (the web's Undo: all of them, each under their checks).
    func undo(_ n: Notice, in w: WorkspaceModel) async {
        guard !busy.contains(n.id) else { return }
        busy.insert(n.id)
        defer { busy.remove(n.id) }
        let r = await TilesDeletedModel.restore(n.id, tile: n.tile, in: w)
        switch r {
        case .failed(let text):
            results[w.id, default: []].removeAll { $0.id == n.id }
            results[w.id, default: []].append(Result(id: n.id, ok: false, warn: false, text: text, lines: []))
        case .restored(let ans):
            let rows = TileDeleteWords.offerRows(ans["offer"])
            let res = await TilesDeletedModel.reapply(rows, in: w)
            let byKey = Dictionary(rows.map { ($0.key, $0) }, uniquingKeysWith: { a, _ in a })
            var lines = res.filter { !$0.ok }.map { "\(byKey[$0.key]?.words ?? $0.key): \($0.error)" }
            // what the person may not put back (xbind's verdict): an admin's, or no one's as things stand (shell-delete.js)
            lines += rows.filter { $0.kind == .admin }.map(TileDeleteSay.leftLine)
            notices[w.id]?.removeAll { $0.id == n.id }
            let text = "\(TileDeleteWords.restoredLine(ans)) \(TileDeleteWords.reapplySummary(rows, res))."
            let ok = res.allSatisfy(\.ok) && !rows.contains { $0.of != nil }
            results[w.id, default: []].removeAll { $0.id == n.id }
            results[w.id, default: []].append(Result(id: n.id, ok: ok, warn: !ok, text: text, lines: lines))
            NotificationCenter.default.post(name: .xbinTileRestored, object: w.id, userInfo: ["tile": n.tile, "record": n.id])
            await w.refresh()
            if ok {
                try? await Task.sleep(nanoseconds: 12_000_000_000)
                results[w.id]?.removeAll { $0.id == n.id && $0.ok }
            }
        }
    }

    /// The list read again: a notice whose record no longer stands goes.
    func prune(_ live: Set<String>, in w: WorkspaceModel) {
        notices[w.id]?.removeAll { $0.undo && !live.contains($0.id) }
    }
}

/// The Deleted tiles screen: the records the server lists for this
/// person, and the acts on one.
@MainActor
@Observable
final class TilesDeletedModel {
    enum State: Equatable { case loading, ready, missing, failed }
    enum Restore { case restored(JSONValue), failed(String) }

    let workspace: WorkspaceModel
    private(set) var state: State = .loading
    private(set) var records: [DeletedTile] = []
    private(set) var unreadable: [(String, String)] = []
    private(set) var error = ""
    private(set) var busy = ""
    var note: (ok: Bool, text: String)?
    /// A restore's offer, for its checklist (every row the person may re-apply preselected; the rest apart).
    var restored: (record: DeletedTile, answer: JSONValue, rows: [TileDeleteWords.OfferRow])?
    private(set) var now = Date().timeIntervalSince1970 * 1000
    @ObservationIgnored private var poll: Task<Void, Never>?

    init(workspace: WorkspaceModel) { self.workspace = workspace }

    var isAdmin: Bool { workspace.whoami?.admin ?? false }

    func load() async {
        do {
            let r = try await workspace.auth.send(APIRequest("GET", TileDeleteWords.Route.list))
            let j = try? r.json()
            if TileDeleteWords.routeMissing(r.status, j) { state = .missing; records = []; return }
            guard r.isSuccess else { state = .failed; error = TileDeleteWords.error(r); return }
            records = DeletedTile.list(j)
            unreadable = DeletedTile.unreadable(j)
            state = .ready
            error = ""
            TileLifecycleStore.shared.prune(Set(records.map(\.id)), in: workspace)
        } catch {
            state = records.isEmpty ? .failed : .ready
            self.error = "xbind could not be reached."
        }
        now = Date().timeIntervalSince1970 * 1000
        poll?.cancel()
        let working = records.contains { ["deleting", "restoring"].contains($0.json["state"]?.stringValue ?? "") || $0.json["wipe"]?["state"]?.stringValue == "wiping" }
        if working { poll = Task { [weak self] in try? await Task.sleep(nanoseconds: 3_000_000_000); await self?.load() } }
    }

    func stop() { poll?.cancel() }

    /// A record's acts for this person: one who is no workspace admin gets no Postpone or Wipe now (the routes are
    /// an admin's), and Download my data where their partition data is in it (D351, D353).
    func view(_ r: DeletedTile) -> TileDeleteWords.RecordView { TileDeleteWords.record(r.json, now: now, admin: isAdmin) }

    static func restore(_ id: String, tile: String, in w: WorkspaceModel) async -> Restore {
        do {
            let r = try await w.auth.send(.json("POST", TileDeleteWords.Route.restore(id), .object([:])))
            let j = try? r.json()
            if r.isSuccess, let j { return .restored(j) }
            return .failed(TileDeleteWords.routeMissing(r.status, j) ? TileDeleteWords.missing("restore") : TileDeleteSay.notRestored(tile, TileDeleteWords.error(r)))
        } catch {
            return .failed(TileDeleteSay.unreachableRestore)
        }
    }

    static func reapply(_ rows: [TileDeleteWords.OfferRow], in w: WorkspaceModel) async -> [TileDeleteWords.Result] {
        var out: [TileDeleteWords.Result] = []
        for r in rows where r.checked && (r.kind == .binding || r.kind == .grant) {
            do {
                let a = try await w.auth.send(.json("POST", r.url, r.body))
                out.append(TileDeleteWords.Result(key: r.key, ok: a.isSuccess, error: a.isSuccess ? "" : TileDeleteWords.error(a)))
            } catch {
                out.append(TileDeleteWords.Result(key: r.key, ok: false, error: w.describe(error)))
            }
        }
        return out
    }

    func restore(_ rec: DeletedTile) async {
        busy = rec.id
        note = nil
        defer { busy = "" }
        switch await Self.restore(rec.id, tile: rec.tile, in: workspace) {
        case .restored(let ans):
            restored = (rec, ans, TileDeleteWords.offerRows(ans["offer"]))
            NotificationCenter.default.post(name: .xbinTileRestored, object: workspace.id, userInfo: ["tile": rec.tile, "record": rec.id])
            Task { await workspace.refresh() }
        case .failed(let text):
            note = (false, text)
        }
        await load()
    }

    /// The checklist's one button: the ticked rows re-applied as the person.
    func reapply() async -> [TileDeleteWords.Result] {
        guard let r = restored else { return [] }
        busy = "reapply"
        defer { busy = "" }
        return await Self.reapply(r.rows, in: workspace)
    }

    func postpone(_ rec: DeletedTile, days: Int) async -> String? {
        await act(.json("POST", TileDeleteWords.Route.postpone(rec.id), ["days": .int(Int64(days))]), rec: rec, missing: "postpone",
                  done: TileDeleteSay.postponed(rec.tile))
    }

    func wipe(_ rec: DeletedTile, typed: String) async -> String? {
        await act(.json("POST", TileDeleteWords.Route.wipe(rec.id), ["confirm": .string(typed.trimmingCharacters(in: .whitespacesAndNewlines))]),
                  rec: rec, missing: "wipe", done: TileDeleteSay.wipeRuns(rec.tile))
    }

    /// One act on a record: nil when done (the note says so), else why not.
    private func act(_ req: APIRequest, rec: DeletedTile, missing: String, done: String) async -> String? {
        busy = rec.id
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(req)
            let j = try? r.json()
            guard r.isSuccess else { return TileDeleteWords.routeMissing(r.status, j) ? TileDeleteWords.missing(missing) : TileDeleteWords.error(r) }
            note = (true, done)
            await load()
            return nil
        } catch {
            return workspace.describe(error)
        }
    }
}
