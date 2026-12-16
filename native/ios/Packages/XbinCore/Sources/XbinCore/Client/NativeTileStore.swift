import Foundation

/// `xbin.native.store` on the device (D350, native/spec/tree.md §16): a
/// small key/value store per tile, for what a native view keeps between its
/// runs — the last answers of its API (`cachedApi`, `{etag, body}`), a draft,
/// a choice — so a card paints from it at once. The app answers a tile's
/// `{op:"call", what:"store"}` with ``handle(_:scope:)``, for the scope it
/// keeps the tile's store under (the tile's path; a person's partition of a
/// tile is a scope of its own). Never secrets: it is plain data on the
/// device, as `saveState` is.
///
/// The rules — `web/xb/store-memory.js`'s, held to
/// native/spec/store-vectors.json (NativeTileStoreTests): a key is a string
/// of 1–200 characters without control characters; a value is JSON, at most
/// 1 MiB as JSON text; a tile's keys and values at most 5 MiB (UTF-8 bytes
/// of each key plus its value's JSON text as `JSON.stringify` writes it); a
/// broken rule rejects with an error whose message starts with its code
/// (`bad-key:`, `bad-value:`, `too-big:`, `full:`, `bad-op:`) and changes
/// nothing. Past 50 MiB for the workspace, the least recently used OTHER
/// tiles' stores go, whole. Fixed numbers: no free-space probing (the
/// privacy manifest needs no reason for it).
///
/// Where the bytes live is the ``NativeStoreBackend``'s:
/// ``MemoryStoreBackend`` (tests, previews), ``FileStoreBackend`` (one JSON
/// file per scope in a directory the app gives it — Application Support,
/// per workspace, excluded from backup; the app clears it at sign-out, when
/// a workspace is removed, when a tile leaves `/components` and on a
/// partition change). Not thread-safe: use it from one isolation domain
/// (the app: the main actor).
public final class NativeTileStore {
    public struct Limits: Sendable, Equatable {
        public var key: Int
        public var value: Int
        public var tile: Int
        public var workspace: Int

        public init(key: Int = 200, value: Int = 1 << 20, tile: Int = 5 << 20, workspace: Int = 50 << 20) {
            self.key = key
            self.value = value
            self.tile = tile
            self.workspace = workspace
        }

        /// 200 characters, 1 MiB, 5 MiB, 50 MiB.
        public static let standard = Limits()
    }

    public let backend: NativeStoreBackend
    public let limits: Limits
    private let now: () -> Date
    private var loaded: [String: Scope] = [:]

    /// One tile's entries: key → the value's JSON text, its byte count, and
    /// when it was last used.
    struct Scope {
        var entries: [String: String]
        var used: Int
        var at: Date
    }

    public init(backend: NativeStoreBackend, limits: Limits = .standard, now: @escaping () -> Date = Date.init) {
        self.backend = backend
        self.limits = limits
        self.now = now
    }

    /// The bytes `scope` uses (keys and values, as the quota counts them).
    public func used(_ scope: String) -> Int { load(scope).used }

    /// Answers a store request (`args` of `{op:"call", what:"store"}`):
    /// get → the value or null; set → true; delete → whether it was there;
    /// keys → the keys with `prefix`, sorted. An error's ``NativeStoreError/message``
    /// is what the tile's promise rejects with.
    public func handle(_ args: JSONValue, scope: String) -> Result<JSONValue, NativeStoreError> {
        do { return .success(try run(args, scope: scope)) } catch let e as NativeStoreError { return .failure(e) } catch {
            return .failure(NativeStoreError("bad-op", "\(error)"))
        }
    }

    private func run(_ args: JSONValue, scope: String) throws -> JSONValue {
        let op = args["op"]?.stringValue
        var s = load(scope)
        switch op {
        case "get":
            let k = try key(args["key"])
            touch(scope, &s)
            guard let text = s.entries[k] else { return .null }
            return (try? JSONValue(parsing: text)) ?? .null
        case "set":
            let k = try key(args["key"])
            guard let v = args["value"] else { throw NativeStoreError("bad-value", "a value is JSON (no undefined, functions or non-finite numbers)") }
            let text = NativeTileStore.text(v)
            let size = Self.bytes(text)
            if size > limits.value { throw NativeStoreError("too-big", "a value is at most 1 MiB as JSON") }
            let old = s.entries[k].map { Self.bytes(k) + Self.bytes($0) } ?? 0
            let next = s.used - old + Self.bytes(k) + size
            if next > limits.tile { throw NativeStoreError("full", "the tile's store is full (5 MiB): delete what it no longer needs") }
            s.entries[k] = text
            s.used = next
            s.at = now()
            save(scope, s)
            evict(keeping: scope)
            return true
        case "delete":
            let k = try key(args["key"])
            guard let old = s.entries.removeValue(forKey: k) else { return false }
            s.used -= Self.bytes(k) + Self.bytes(old)
            s.at = now()
            save(scope, s)
            return true
        case "keys":
            let prefix = args["prefix"]?.stringValue ?? ""
            touch(scope, &s)
            return .array(s.entries.keys.filter { $0.hasPrefix(prefix) }.sorted(by: Self.before).map(JSONValue.string))
        default:
            throw NativeStoreError("bad-op", "unknown store op \(args["op"]?.jsonString ?? "null") (get, set, delete, keys)")
        }
    }

    /// Forgets `scope`'s store (the tile left `/components`, a partition
    /// changed).
    public func remove(_ scope: String) {
        loaded[scope] = nil
        backend.remove(scope)
    }

    /// Forgets every store (sign-out, the workspace removed).
    public func removeAll() {
        loaded = [:]
        for s in backend.scopes() { backend.remove(s) }
    }

    // MARK: - Internals

    private func key(_ v: JSONValue?) throws -> String {
        guard case .string(let k)? = v, (1...limits.key).contains(k.utf16.count), !NativeAction.hasControl(k) else {
            throw NativeStoreError("bad-key", "a key is a string of 1 to 200 characters, no control characters")
        }
        return k
    }

    private func load(_ scope: String) -> Scope {
        if let s = loaded[scope] { return s }
        let saved = backend.load(scope)
        let entries = saved?.entries ?? [:]
        let s = Scope(entries: entries, used: entries.reduce(0) { $0 + Self.bytes($1.key) + Self.bytes($1.value) },
                      at: saved?.at ?? .distantPast)
        loaded[scope] = s
        return s
    }

    private func touch(_ scope: String, _ s: inout Scope) {
        s.at = now()
        loaded[scope] = s
        backend.touch(scope, at: s.at)
    }

    private func save(_ scope: String, _ s: Scope) {
        loaded[scope] = s
        backend.save(scope, entries: s.entries, at: s.at)
    }

    /// Past the workspace's limit, the least recently used other scopes go
    /// (sizes from the backend's footprint: no scope is read for it).
    private func evict(keeping scope: String) {
        var others = backend.footprint().filter { $0.scope != scope }
        var total = others.reduce(load(scope).used) { $0 + $1.bytes }
        guard total > limits.workspace else { return }
        others.sort { $0.at < $1.at }
        for o in others where total > limits.workspace {
            remove(o.scope)
            total -= o.bytes
        }
    }

    static func before(_ a: String, _ b: String) -> Bool { a.utf16.lexicographicallyPrecedes(b.utf16) }

    static func bytes(_ s: String) -> Int { s.utf8.count }

    /// A value's JSON text as `JSON.stringify` writes it — what the quota
    /// counts on both sides (keys in any order: the count is the same).
    static func text(_ v: JSONValue) -> String {
        var out = ""
        write(v, &out)
        return out
    }

    private static func write(_ v: JSONValue, _ out: inout String) {
        switch v {
        case .null: out += "null"
        case .bool(let b): out += b ? "true" : "false"
        case .int(let i): out += String(i)
        case .double(let d):
            if !d.isFinite { out += "null" } else if d.rounded() == d && abs(d) < 1e21 { out += String(format: "%.0f", d) } else { out += "\(d)" }
        case .string(let s): string(s, &out)
        case .array(let a):
            out += "["
            for (i, x) in a.enumerated() { if i > 0 { out += "," }; write(x, &out) }
            out += "]"
        case .object(let o):
            out += "{"
            for (i, k) in o.keys.sorted().enumerated() {
                if i > 0 { out += "," }
                string(k, &out)
                out += ":"
                write(o[k]!, &out)
            }
            out += "}"
        }
    }

    private static func string(_ s: String, _ out: inout String) {
        out += "\""
        for u in s.unicodeScalars {
            switch u {
            case "\"": out += "\\\""
            case "\\": out += "\\\\"
            case "\n": out += "\\n"
            case "\r": out += "\\r"
            case "\t": out += "\\t"
            case "\u{08}": out += "\\b"
            case "\u{0C}": out += "\\f"
            default:
                if u.value < 0x20 { out += String(format: "\\u%04x", u.value) } else { out.unicodeScalars.append(u) }
            }
        }
        out += "\""
    }
}

/// A refused store request: its code (`bad-key`, `bad-value`, `too-big`,
/// `full`, `bad-op`) and words; ``message`` (`"<code>: <words>"`) is what
/// the tile's promise rejects with.
public struct NativeStoreError: Error, Sendable, Equatable {
    public var code: String
    public var words: String
    public init(_ code: String, _ words: String) {
        self.code = code
        self.words = words
    }
    public var message: String { "\(code): \(words)" }
}

/// Where a ``NativeTileStore`` keeps its scopes.
public protocol NativeStoreBackend: AnyObject {
    /// A scope's entries (key → the value's JSON text) and when it was last
    /// used; nil when it has none.
    func load(_ scope: String) -> (entries: [String: String], at: Date)?
    func save(_ scope: String, entries: [String: String], at: Date)
    /// The scope was read (its last use moves, for the eviction order).
    func touch(_ scope: String, at: Date)
    func remove(_ scope: String)
    /// Every scope it holds.
    func scopes() -> [String]
    /// Every scope with the bytes it takes and its last use — cheaply (a
    /// file's size and time), for the workspace's limit.
    func footprint() -> [(scope: String, bytes: Int, at: Date)]
}

/// Scopes in memory (tests, previews).
public final class MemoryStoreBackend: NativeStoreBackend {
    private var data: [String: (entries: [String: String], at: Date)] = [:]
    public init() {}
    public func load(_ scope: String) -> (entries: [String: String], at: Date)? { data[scope] }
    public func save(_ scope: String, entries: [String: String], at: Date) { data[scope] = (entries, at) }
    public func touch(_ scope: String, at: Date) { if data[scope] != nil { data[scope]!.at = at } }
    public func remove(_ scope: String) { data[scope] = nil }
    public func scopes() -> [String] { Array(data.keys) }
    public func footprint() -> [(scope: String, bytes: Int, at: Date)] {
        data.map { ($0.key, $0.value.entries.reduce(0) { $0 + $1.key.utf8.count + $1.value.utf8.count }, $0.value.at) }
    }
}

/// Scopes as files in `directory`, one per scope —
/// `<percent-encoded scope>.json` = `{"v":1,"at":<ms>,"entries":{key: <JSON text>}}`
/// — written atomically. The app gives it a directory of the workspace's
/// in Application Support, marks it excluded from backup and sets its data
/// protection (`.completeUntilFirstUserAuthentication`, as the workspace
/// list's); this type only reads and writes files.
public final class FileStoreBackend: NativeStoreBackend {
    public let directory: URL
    public init(directory: URL) { self.directory = directory }

    private func file(_ scope: String) -> URL {
        let name = scope.addingPercentEncoding(withAllowedCharacters: .alphanumerics.union(CharacterSet(charactersIn: "-_."))) ?? scope
        return directory.appendingPathComponent(name + ".json")
    }

    public func load(_ scope: String) -> (entries: [String: String], at: Date)? {
        guard let data = try? Data(contentsOf: file(scope)), let json = try? JSONValue(parsing: data),
              json["v"]?.intValue == 1, let o = json["entries"]?.objectValue else { return nil }
        var entries: [String: String] = [:]
        for (k, v) in o { if let t = v.stringValue { entries[k] = t } }
        return (entries, Date(timeIntervalSince1970: (json["at"]?.doubleValue ?? 0) / 1000))
    }

    public func save(_ scope: String, entries: [String: String], at: Date) {
        let json: JSONValue = ["v": 1, "at": .int(Int64((at.timeIntervalSince1970 * 1000).rounded())),
                               "entries": .object(entries.mapValues(JSONValue.string))]
        try? FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true)
        try? json.jsonData.write(to: file(scope), options: .atomic)
    }

    public func touch(_ scope: String, at: Date) {
        // the order of eviction only: the file's own time, not a rewrite
        try? FileManager.default.setAttributes([.modificationDate: at], ofItemAtPath: file(scope).path)
    }

    public func remove(_ scope: String) { try? FileManager.default.removeItem(at: file(scope)) }

    public func scopes() -> [String] {
        let names = (try? FileManager.default.contentsOfDirectory(atPath: directory.path)) ?? []
        return names.filter { $0.hasSuffix(".json") }.compactMap { String($0.dropLast(5)).removingPercentEncoding }
    }

    public func footprint() -> [(scope: String, bytes: Int, at: Date)] {
        scopes().compactMap { s in
            guard let a = try? FileManager.default.attributesOfItem(atPath: file(s).path) else { return nil }
            return (s, (a[.size] as? NSNumber)?.intValue ?? 0, (a[.modificationDate] as? Date) ?? .distantPast)
        }
    }
}
