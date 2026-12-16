import Foundation

/// One workspace's packs at work (D349; docs/native.md §Packs, "What an app
/// does with it"): the scheme handler asks it for a runtime document's
/// module requests, a screen asks it to preload. It holds the
/// workspace's ``PackStore`` and fetches what that lacks — the manifest
/// first (one request), then only the missing files, a few at a time, each
/// checked against its SHA-256 before it is kept. A `409 {"pack":
/// "changed"}` (the file changed since that manifest) fetches the
/// manifest again. Anything it can't answer — a file the manifest doesn't
/// list, a failed fetch — is the caller's to load by URL, as before packs.
///
/// `fetch` sends a GET for a tile with that tile's credential (the app:
/// its frame token, through the workspace's transport).
public actor PackLibrary {
    public typealias Fetch = @Sendable (_ tile: String, _ path: String) async throws -> APIResponse

    /// Files fetched at once for one pack.
    public static let parallel = 4

    /// A download in progress, for "Downloading code: N of M files".
    public struct Progress: Sendable, Equatable {
        public var done: Int
        public var total: Int
    }

    private let store: PackStore
    private let fetch: Fetch
    private var manifestTasks: [String: Task<PackManifest?, Never>] = [:]
    private var blobTasks: [String: Task<BlobResult, Never>] = [:]
    private var progress: [String: Progress] = [:]

    public init(store: PackStore, fetch: @escaping Fetch) {
        self.store = store
        self.fetch = fetch
    }

    // MARK: A runtime document

    /// `tile`'s runtime document named `pack` (its header): remember it.
    /// Whether its manifest is on the device already.
    @discardableResult
    public func documentNamed(_ pack: String, tile: String) -> Bool {
        store.setCurrentPack(pack, for: tile)
        return store.manifest(pack) != nil
    }

    /// A module request of `tile`'s runtime document whose pack is `pack`:
    /// the file's bytes and what to serve them as, from the device —
    /// fetched by hash first when the pack lists it and the device lacks
    /// it. Nil: load it by URL.
    public func answer(tile: String, pack: String, key: PackKey) async -> (data: Data, file: PackManifest.File)? {
        guard var m = await manifest(tile: tile, pack: pack), var f = m.file(key) else { return nil }
        if let d = store.blob(f.hash) { return (d, f) }
        switch await blob(tile: tile, key: key, file: f) {
        case .data(let d): return (d, f)
        case .failed: return nil
        case .changed:
            // The file changed since that manifest: the current one, once.
            guard let fresh = await manifest(tile: tile, pack: pack, refetch: true), fresh.pack != m.pack,
                  let nf = fresh.file(key) else { return nil }
            m = fresh
            f = nf
            if let d = store.blob(f.hash) { return (d, f) }
            if case .data(let d) = await blob(tile: tile, key: key, file: f) { return (d, f) }
            return nil
        }
    }

    // MARK: Whole packs (opening, preloading)

    /// Fetches `tile`'s manifest for `pack` (when not on the device) and
    /// every file it lacks. Whether the pack is complete on the device now.
    @discardableResult
    public func ensure(tile: String, pack: String) async -> Bool {
        guard var m = await manifest(tile: tile, pack: pack) else { return false }
        for attempt in 0..<2 {
            let missing = store.missing(in: m)
            if missing.isEmpty { return true }
            progress[tile] = Progress(done: 0, total: missing.count)
            var changed = false
            await withTaskGroup(of: BlobResult.self) { group in
                var next = 0
                func add() {
                    guard next < missing.count else { return }
                    let (key, file) = missing[next]
                    next += 1
                    group.addTask { await self.blob(tile: tile, key: key, file: file) }
                }
                for _ in 0..<Self.parallel { add() }
                while let r = await group.next() {
                    if case .changed = r { changed = true }
                    if case .data = r { progress[tile]?.done += 1 }
                    add()
                }
            }
            progress[tile] = nil
            guard changed, attempt == 0, let fresh = await manifest(tile: tile, pack: pack, refetch: true) else { break }
            m = fresh
        }
        store.save()
        return store.isComplete(m)
    }

    /// The packs of `tiles` in one ask (`GET /native/packs`), sent with
    /// `tile`'s credential — a screen's preload. The tiles whose pack the
    /// device doesn't hold whole get it fetched. `ask` sends the multi-tile
    /// request (the person's session: it is an API route).
    public func preload(tiles: [String], ask: @Sendable (_ path: String) async throws -> APIResponse) async {
        var packs: [String: String] = [:]
        for chunk in stride(from: 0, to: tiles.count, by: PackRoute.maxTilesPerAsk).map({ Array(tiles[$0..<min($0 + PackRoute.maxTilesPerAsk, tiles.count)]) }) {
            guard let r = try? await ask(PackRoute.packsPath(tiles: chunk)), r.isSuccess else { continue }
            packs.merge(PackRoute.packs(from: try? r.json())) { a, _ in a }
        }
        for t in tiles {
            guard let p = packs[t] else { continue }
            store.setCurrentPack(p, for: t)
            if let m = store.manifest(p), store.isComplete(m) { continue }
            await ensure(tile: t, pack: p)
        }
        store.save()
    }

    /// A download running for `tile`, if one is.
    public func progress(of tile: String) -> Progress? { progress[tile] }

    /// Whether the device holds `pack` whole.
    public func holds(_ pack: String) -> Bool {
        guard let m = store.manifest(pack) else { return false }
        return store.isComplete(m)
    }

    /// The pack `tile` was last seen to have.
    public func currentPack(_ tile: String) -> String? { store.currentPack(tile) }

    public func save() { store.save() }

    /// Sign-out, removal: everything goes, the directory too.
    public func removeAll() {
        for t in manifestTasks.values { t.cancel() }
        for t in blobTasks.values { t.cancel() }
        manifestTasks = [:]
        blobTasks = [:]
        progress = [:]
        store.removeAll()
    }

    // MARK: -

    /// The manifest of `pack` from the device, else fetched (one fetch per
    /// tile at a time). xbind may answer a newer pack than the document
    /// named (a save in between): that one is used — it is what the
    /// network would serve now.
    private func manifest(tile: String, pack: String, refetch: Bool = false) async -> PackManifest? {
        if !refetch, let m = store.manifest(pack) { return m }
        if let t = manifestTasks[tile] { return await t.value }
        let fetch = self.fetch
        let t = Task<PackManifest?, Never> {
            guard let r = try? await fetch(tile, PackRoute.manifestPath(tile: tile)), r.status == 200 else { return nil }
            return self.keep(manifest: r.body, tile: tile)
        }
        manifestTasks[tile] = t
        let m = await t.value
        manifestTasks[tile] = nil
        return m
    }

    private func keep(manifest raw: Data?, tile: String) -> PackManifest? {
        guard let raw, let m = store.put(manifest: raw) else { return nil }
        store.setCurrentPack(m.pack, for: tile)
        return m
    }

    enum BlobResult: Sendable {
        case data(Data)
        case changed
        case failed
    }

    /// `file` by hash (one fetch per hash at a time), checked and kept:
    /// `.data` only once the bytes hash to `file.hash` and are on the device.
    private func blob(tile: String, key: PackKey, file: PackManifest.File) async -> BlobResult {
        if let d = store.blob(file.hash) { return .data(d) }
        if let t = blobTasks[file.hash] { return await t.value }
        let fetch = self.fetch
        let t = Task<BlobResult, Never> {
            guard let r = try? await fetch(tile, PackRoute.filePath(tile: tile, key: key, hash: file.hash)) else { return .failed }
            if PackRoute.isPackChanged(r) { return .changed }
            guard r.status == 200 else { return .failed }
            return self.keep(blob: r.body, hash: file.hash) ? .data(r.body) : .failed
        }
        blobTasks[file.hash] = t
        let result = await t.value
        blobTasks[file.hash] = nil
        return result
    }

    private func keep(blob data: Data, hash: String) -> Bool {
        (try? store.put(blob: data, hash: hash)) != nil
    }
}
