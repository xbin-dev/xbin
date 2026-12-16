import Foundation

/// One workspace's native code on the device (D349): pack manifests and
/// files by hash, bounded, least recently used first out. Never shared
/// across workspaces — a sign-out or a workspace's removal deletes its
/// whole directory (``removeAll()``).
///
///     <dir>/index.json            {"v":1,"clock":N,"blobs":{"<h>":[size,used]},
///                                  "manifests":{"<pack>":used},"tiles":{"<tile>":"<pack>"}}
///     <dir>/blobs/<h[0..2]>/<h>   a file's bytes, checked against h before kept
///     <dir>/manifests/<pack>.json the manifest as xbind served it
///
/// A blob is kept only when its bytes hash to its name, so what the store
/// answers is always the bytes that hash names — never other bytes under
/// it. Not thread-safe: one owner (``PackLibrary``, an actor). With no
/// directory it keeps everything in memory (tests, a store that can't
/// write).
public final class PackStore {
    /// The bytes of files kept per workspace (the study's budget).
    public static let defaultBudget = 100 << 20
    /// The largest file a pack holds (xbind's limit too).
    public static let maxFile = 2 << 20
    /// Manifests kept (each a few KiB; the least recently used go).
    public static let maxManifests = 300

    public let directory: URL?
    public let budget: Int
    private let hasher: @Sendable (Data) -> String

    private struct Blob { var size: Int; var used: Int }
    private var blobs: [String: Blob] = [:]
    private var manifestsUsed: [String: Int] = [:]
    private var tiles: [String: String] = [:]
    private var clock = 0
    private var dirty = false
    // Memory mode (and a cache of parsed manifests either way).
    private var memoryBlobs: [String: Data] = [:]
    private var parsed: [String: PackManifest] = [:]

    public init(directory: URL?, budget: Int = PackStore.defaultBudget,
                hasher: @escaping @Sendable (Data) -> String = { SHA256Hex.hex($0) }) {
        self.directory = directory
        self.budget = max(PackStore.maxFile, budget)
        self.hasher = hasher
        loadIndex()
    }

    // MARK: Manifests

    /// The manifest of `pack`, when kept (marks it used).
    public func manifest(_ pack: String) -> PackManifest? {
        if let m = parsed[pack] { touchManifest(pack); return m }
        guard manifestsUsed[pack] != nil, let url = manifestURL(pack), let d = try? Data(contentsOf: url),
              let j = try? JSONValue(parsing: d), let m = PackManifest(json: j), m.pack == pack else {
            if manifestsUsed.removeValue(forKey: pack) != nil { dirty = true }
            return nil
        }
        parsed[pack] = m
        touchManifest(pack)
        return m
    }

    /// Keeps a manifest xbind served (`raw` as it came). Returns it parsed,
    /// or nil when it isn't one.
    @discardableResult
    public func put(manifest raw: Data) -> PackManifest? {
        guard let j = try? JSONValue(parsing: raw), let m = PackManifest(json: j) else { return nil }
        if let url = manifestURL(m.pack) {
            try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            guard (try? raw.write(to: url, options: .atomic)) != nil else { return m }
        }
        parsed[m.pack] = m
        touchManifest(m.pack)
        trimManifests()
        return m
    }

    /// The pack `tile` was last seen to have (a document's header, a
    /// screen's ask): what a preload compares with.
    public func currentPack(_ tile: String) -> String? { tiles[tile] }

    public func setCurrentPack(_ pack: String?, for tile: String) {
        guard tiles[tile] != pack else { return }
        tiles[tile] = pack
        dirty = true
    }

    // MARK: Files

    public func has(_ hash: String) -> Bool { blobs[hash] != nil }

    /// The bytes of `hash`, when kept (marks them used). A file that went
    /// missing or no longer hashes to its name is forgotten: nil.
    public func blob(_ hash: String) -> Data? {
        guard blobs[hash] != nil else { return nil }
        let data: Data?
        if let url = blobURL(hash) { data = try? Data(contentsOf: url) } else { data = memoryBlobs[hash] }
        guard let data, data.count == blobs[hash]?.size else {
            forget(hash)
            return nil
        }
        clock += 1
        blobs[hash]?.used = clock
        dirty = true
        return data
    }

    public enum PutError: Error, Equatable {
        /// The bytes don't hash to the name they came under.
        case mismatch(got: String)
        case tooBig
    }

    /// Keeps `data` as `hash` — only if it hashes to it.
    public func put(blob data: Data, hash: String) throws {
        guard data.count <= Self.maxFile else { throw PutError.tooBig }
        let got = hasher(data)
        guard got == hash else { throw PutError.mismatch(got: got) }
        if blobs[hash] != nil { return }
        if let url = blobURL(hash) {
            try FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
            try data.write(to: url, options: .atomic)
        } else {
            memoryBlobs[hash] = data
        }
        clock += 1
        blobs[hash] = Blob(size: data.count, used: clock)
        dirty = true
        trimBlobs()
    }

    /// The files of `m` not kept yet.
    public func missing(in m: PackManifest) -> [(key: PackKey, file: PackManifest.File)] {
        var seen = Set<String>()
        return m.all.filter { blobs[$0.file.hash] == nil && seen.insert($0.file.hash).inserted }
    }

    /// Whether every file of `m` is kept.
    public func isComplete(_ m: PackManifest) -> Bool { missing(in: m).isEmpty }

    /// The bytes of kept files.
    public var bytes: Int { blobs.values.reduce(0) { $0 + $1.size } }
    public var blobCount: Int { blobs.count }

    // MARK: Keeping it bounded

    private func trimBlobs() {
        var total = bytes
        guard total > budget else { return }
        for (h, b) in blobs.sorted(by: { $0.value.used < $1.value.used }) {
            guard total > budget else { break }
            forget(h)
            total -= b.size
        }
    }

    private func trimManifests() {
        guard manifestsUsed.count > Self.maxManifests else { return }
        for (p, _) in manifestsUsed.sorted(by: { $0.value < $1.value }).prefix(manifestsUsed.count - Self.maxManifests) {
            manifestsUsed[p] = nil
            parsed[p] = nil
            if let u = manifestURL(p) { try? FileManager.default.removeItem(at: u) }
        }
        dirty = true
    }

    private func forget(_ hash: String) {
        blobs[hash] = nil
        memoryBlobs[hash] = nil
        if let u = blobURL(hash) { try? FileManager.default.removeItem(at: u) }
        dirty = true
    }

    private func touchManifest(_ pack: String) {
        clock += 1
        manifestsUsed[pack] = clock
        dirty = true
    }

    // MARK: The directory

    /// Forgets everything, the directory included.
    public func removeAll() {
        blobs = [:]
        manifestsUsed = [:]
        tiles = [:]
        memoryBlobs = [:]
        parsed = [:]
        clock = 0
        dirty = false
        if let directory { try? FileManager.default.removeItem(at: directory) }
    }

    /// Writes the index when something changed.
    public func save() {
        guard dirty, let directory else { dirty = false; return }
        var b: [String: JSONValue] = [:]
        for (h, x) in blobs { b[h] = .array([.int(Int64(x.size)), .int(Int64(x.used))]) }
        var m: [String: JSONValue] = [:]
        for (p, u) in manifestsUsed { m[p] = .int(Int64(u)) }
        var t: [String: JSONValue] = [:]
        for (k, p) in tiles { t[k] = .string(p) }
        let index: JSONValue = ["v": 1, "clock": .int(Int64(clock)), "blobs": .object(b), "manifests": .object(m), "tiles": .object(t)]
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        if (try? index.jsonData.write(to: directory.appendingPathComponent("index.json"), options: .atomic)) != nil { dirty = false }
    }

    public var isDirty: Bool { dirty }

    private func loadIndex() {
        guard let directory, let d = try? Data(contentsOf: directory.appendingPathComponent("index.json")),
              let j = try? JSONValue(parsing: d), j["v"]?.intValue == 1 else { return }
        clock = Int(j["clock"]?.intValue ?? 0)
        for (h, v) in j["blobs"]?.objectValue ?? [:] {
            guard SHA256Hex.isHash(h), let a = v.arrayValue, a.count == 2, let s = a[0].intValue, let u = a[1].intValue else { continue }
            blobs[h] = Blob(size: Int(s), used: Int(u))
        }
        for (p, u) in j["manifests"]?.objectValue ?? [:] where SHA256Hex.isHash(p) { manifestsUsed[p] = Int(u.intValue ?? 0) }
        for (t, p) in j["tiles"]?.objectValue ?? [:] { if let s = p.stringValue, SHA256Hex.isHash(s) { tiles[t] = s } }
    }

    private func blobURL(_ hash: String) -> URL? {
        guard let directory, SHA256Hex.isHash(hash) else { return nil }
        return directory.appendingPathComponent("blobs", isDirectory: true)
            .appendingPathComponent(String(hash.prefix(2)), isDirectory: true).appendingPathComponent(hash)
    }

    private func manifestURL(_ pack: String) -> URL? {
        guard let directory, SHA256Hex.isHash(pack) else { return nil }
        return directory.appendingPathComponent("manifests", isDirectory: true).appendingPathComponent(pack + ".json")
    }
}
