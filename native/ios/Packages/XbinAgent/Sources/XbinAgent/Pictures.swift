import Foundation

// The pictures an agent was shown (D398; docs/protocol/agents.md §Images a
// call answered with; the web's web/chat/media-model.js, held to it by
// js-parity.json's `media`). A call's `tool.update` carries a picture as
// base64 in its content — 2.8 MB of text for a 2 MB screenshot — so a
// session of screenshots kept as events would hold hundreds of megabytes.
// The transcript therefore takes the pictures OUT of an event as it folds it
// (``AgentEvent/lifted(into:)``): their bytes go to a file of this process
// (``PictureStore``), and the log, the items and the gallery hold a
// ``ToolImage`` — its facts and a reference. The file goes with the last
// reference to it.
//
// An xbind since D416 doesn't send the bytes at all when asked not to
// (`images=ref`, which this client always asks): the item is the picture's
// facts and its name in the log, and what is drawn of it is fetched when it
// is drawn (PictureLoader.swift). An older one's events are lifted as before.
//
// What a picture IS is what its bytes say (``PictureHead``): PNG, JPEG, GIF
// or WebP, never what was declared; anything else — an SVG first of all — is
// not a picture here and is only counted.

/// What an image's first bytes say: its type and its size as it is shown (0
/// when the header doesn't say).
public struct PictureHead: Sendable, Hashable {
    public var mime: String
    public var width: Int
    public var height: Int

    /// How much of an image is read for its size (a JPEG's frame header
    /// follows its metadata).
    public static let headBytes = 256 << 10

    /// nil: not a PNG, JPEG, GIF or WebP.
    public init?(_ data: Data) {
        let b = [UInt8](data.prefix(Self.headBytes))
        guard b.count >= 12 else { return nil }
        if Self.at(b, 0, [0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]) {
            mime = "image/png"
            let known = b.count >= 24 && Self.at(b, 12, Array("IHDR".utf8))
            (width, height) = known ? (Self.be32(b, 16), Self.be32(b, 20)) : (0, 0)
        } else if Self.at(b, 0, Array("GIF87a".utf8)) || Self.at(b, 0, Array("GIF89a".utf8)) {
            mime = "image/gif"
            (width, height) = (Self.le16(b, 6), Self.le16(b, 8))
        } else if Self.at(b, 0, [0xFF, 0xD8, 0xFF]) {
            mime = "image/jpeg"
            (width, height) = Self.jpeg(b)
        } else if Self.at(b, 0, Array("RIFF".utf8)), Self.at(b, 8, Array("WEBP".utf8)) {
            mime = "image/webp"
            (width, height) = Self.webp(b)
        } else {
            return nil
        }
    }

    // (every read is bounds-checked: the bytes are an agent's. Past the end reads 0)
    private static func byte(_ b: [UInt8], _ i: Int) -> Int { i >= 0 && i < b.count ? Int(b[i]) : 0 }
    private static func at(_ b: [UInt8], _ i: Int, _ s: [UInt8]) -> Bool { i >= 0 && i + s.count <= b.count && b[i..<(i + s.count)].elementsEqual(s) }
    private static func be16(_ b: [UInt8], _ i: Int) -> Int { byte(b, i) << 8 | byte(b, i + 1) }
    private static func le16(_ b: [UInt8], _ i: Int) -> Int { byte(b, i) | byte(b, i + 1) << 8 }
    private static func be32(_ b: [UInt8], _ i: Int) -> Int { be16(b, i) << 16 | be16(b, i + 2) }
    private static func le32(_ b: [UInt8], _ i: Int) -> Int { le16(b, i) | le16(b, i + 2) << 16 }

    /// A JPEG's frame header (SOF), turned as its EXIF orientation says a viewer shows it.
    private static func jpeg(_ b: [UInt8]) -> (Int, Int) {
        var turned = false
        var i = 2
        while i + 9 < b.count {
            guard b[i] == 0xFF else { return (0, 0) }
            let m = b[i + 1]
            if m == 0xFF { i += 1; continue } // fill
            if m == 0x01 || (0xD0...0xD8).contains(m) { i += 2; continue }
            if (0xC0...0xCF).contains(m), m != 0xC4, m != 0xC8, m != 0xCC {
                let h = be16(b, i + 5), w = be16(b, i + 7)
                return turned ? (h, w) : (w, h)
            }
            if m == 0xE1, at(b, i + 4, Array("Exif\0\0".utf8)) { turned = (5...8).contains(orientation(b, i + 10)) } // (past 8 it says nothing)
            i += 2 + be16(b, i + 2)
        }
        return (0, 0)
    }

    private static func orientation(_ b: [UInt8], _ start: Int) -> Int {
        let le = at(b, start, Array("II".utf8))
        func short(_ i: Int) -> Int { le ? le16(b, i) : be16(b, i) }
        let dir = start + (le ? le32(b, start + 4) : be32(b, start + 4))
        guard dir + 2 < b.count else { return 1 }
        for k in 0..<min(short(dir), 64) {
            let e = dir + 2 + k * 12
            if e + 10 > b.count { break }
            if short(e) == 0x0112 { return short(e + 8) }
        }
        return 1
    }

    private static func webp(_ b: [UInt8]) -> (Int, Int) {
        guard b.count >= 30 else { return (0, 0) }
        if at(b, 12, Array("VP8X".utf8)) {
            return (1 + (byte(b, 24) | byte(b, 25) << 8 | byte(b, 26) << 16), 1 + (byte(b, 27) | byte(b, 28) << 8 | byte(b, 29) << 16))
        }
        if at(b, 12, Array("VP8L".utf8)) {
            return (1 + ((byte(b, 22) & 0x3F) << 8 | byte(b, 21)), 1 + ((byte(b, 24) & 0x0F) << 10 | byte(b, 23) << 2 | byte(b, 22) >> 6))
        }
        if at(b, 12, Array("VP8 ".utf8)) { return (le16(b, 26) & 0x3FFF, le16(b, 28) & 0x3FFF) }
        return (0, 0)
    }
}

/// Where xbind has a picture an event names (D416): the log it is in and
/// its place there. The client that read the event says whose log it is.
public struct PictureRef: Sendable, Hashable {
    /// The session (`/term/sessions/<id>`); "" while no client named it.
    public var session: String
    /// It was read from a past session's log (`/agent/history/<id>`).
    public var past: Bool
    /// `<seq>.<i>`: the event, and the picture's place among its images.
    public var ref: String

    public init(session: String, past: Bool = false, ref: String) {
        self.session = session
        self.past = past
        self.ref = ref
    }
}

/// One picture, as an event told of it or a file was read: its facts, and
/// its bytes or where to ask for them.
public struct ToolImage: Sendable, Hashable {
    public var mime: String
    /// Its size in bytes, and as it is shown in pixels (0: not known).
    public var bytes: Int
    public var width: Int
    public var height: Int
    public private(set) var source: Source

    public enum Source: Sendable, Hashable {
        /// The bytes are here: an older xbind's event carried them, or a file was read.
        case here(PictureBytes)
        /// xbind has them.
        case there(PictureRef)
    }

    /// Its bytes, when they are here (nil: to be asked for, ``PictureLoader``).
    public var held: PictureBytes? { if case .here(let b) = source { return b }; return nil }
    /// Where to ask for them (nil: they are here).
    public var ref: PictureRef? { if case .there(let r) = source { return r }; return nil }

    /// Names the picture: a view's and a cache's key.
    public var name: String {
        switch source {
        case .here(let b): return b.name
        case .there(let r): return (r.past ? "past/" : "") + r.session + "/" + r.ref
        }
    }

    /// nil: the bytes are none of the types drawn.
    public init?(data: Data, store: PictureStore = .shared) {
        guard let head = PictureHead(data) else { return nil }
        mime = head.mime
        bytes = data.count
        width = head.width
        height = head.height
        source = .here(store.keep(data))
    }

    /// An event's base64.
    init?(base64: String, store: PictureStore = .shared) {
        guard base64.utf8.count >= 16, let data = Data(base64Encoded: base64) else { return nil }
        self.init(data: data, store: store)
    }

    /// An event's picture by reference: `{type: "image", mimeType, ref,
    /// bytes, w, h}`. nil: none of the types drawn (`other`), or no reference.
    init?(reference j: JSONValue) {
        guard let r = j["ref"]?.string, !r.isEmpty, j["other"]?.bool != true else { return nil }
        mime = j["mimeType"]?.string ?? ""
        guard Self.types[mime] != nil else { return nil }
        func count(_ k: String) -> Int { j[k]?.double.map { $0 > 0 && $0 < 1e12 ? Int($0) : 0 } ?? 0 }
        bytes = count("bytes")
        (width, height) = (count("w"), count("h"))
        if width == 0 || height == 0 { (width, height) = (0, 0) }
        source = .there(PictureRef(session: "", ref: r))
    }

    /// The same, in the log it was read from.
    func named(session: String, past: Bool) -> ToolImage {
        guard case .there(var r) = source, r.session.isEmpty else { return self }
        r.session = session
        r.past = past
        var i = self
        i.source = .there(r)
        return i
    }

    /// "1600 × 900" ("" not known).
    public var sizeText: String { width > 0 && height > 0 ? "\(width) × \(height)" : "" }
    private static let types = ["image/png": "PNG", "image/jpeg": "JPEG", "image/gif": "GIF", "image/webp": "WebP"]
    /// PNG, JPEG, GIF, WebP.
    public var typeText: String { Self.types[mime] ?? "" }
    /// Its type, its size, its weight: an element each.
    public var facts: [String] { [typeText, sizeText, Self.bytesText(bytes)].filter { !$0.isEmpty } }

    /// 812 B, 212 KB, 3.1 MB.
    public static func bytesText(_ n: Int) -> String {
        if n <= 0 { return "" }
        if n < 1024 { return "\(n) B" }
        if n < 1024 * 1024 { return "\(Int((Double(n) / 1024).rounded())) KB" }
        let tenths = Int((Double(n) / 1_048_576 * 10).rounded())
        return "\(tenths / 10).\(tenths % 10) MB"
    }
}

/// A picture's bytes: in a file of this process (a small one in memory),
/// gone with the last reference. Equal when the bytes are, so a page of the
/// log read again gives the same rows.
public final class PictureBytes: Sendable, Hashable {
    public let count: Int
    let key: Key
    private let memory: Data?
    /// Its file (nil: held in memory).
    public let file: URL?
    private let store: PictureStore

    struct Key: Sendable, Hashable {
        var count: Int
        var digest: Int
        init(_ d: Data) {
            count = d.count
            var h = Hasher()
            d.withUnsafeBytes { h.combine(bytes: $0) }
            digest = h.finalize()
        }
    }

    init(key: Key, memory: Data?, file: URL?, store: PictureStore) {
        count = key.count
        self.key = key
        self.memory = memory
        self.file = file
        self.store = store
    }

    deinit { if let file { store.dropped(key, file) } }

    /// The bytes (a file's mapped, not read); nil when they are not kept any
    /// more: the store passed its limit.
    public func data() -> Data? {
        if let memory { return memory }
        return file.flatMap { try? Data(contentsOf: $0, options: .mappedIfSafe) }
    }

    /// Names the bytes: a cache's key.
    public var name: String { "\(key.count)-\(key.digest)" }

    public static func == (a: PictureBytes, b: PictureBytes) -> Bool { a === b || a.key == b.key }
    public func hash(into h: inout Hasher) { h.combine(key) }
}

/// Where pictures' bytes are while something refers to them: one directory
/// of files in the process's temporary directory, protected while the device
/// is locked. The same picture is kept once. At most `limit` bytes: past it
/// the oldest files go, and what still refers to them says so.
public final class PictureStore: @unchecked Sendable {
    public static let shared = PictureStore()
    /// Below this a picture stays in memory.
    static let small = 32 << 10

    private let dir: URL
    private let limit: Int
    private let lock = NSLock()
    /// Files whose last reference went. A deinit can run while `lock` is held
    /// (a weak reference read here may be the last), so it only leaves its
    /// file here; whoever holds the lock clears up.
    private let gone = Gone()
    private var live: [PictureBytes.Key: Ref] = [:]
    private var order: [(key: PictureBytes.Key, file: URL)] = [] // the files, oldest first
    private var total = 0
    private var made = false

    private struct Ref { weak var it: PictureBytes? }

    private final class Gone: @unchecked Sendable {
        private let lock = NSLock()
        private var files: [(PictureBytes.Key, URL)] = []
        func add(_ k: PictureBytes.Key, _ f: URL) { lock.withLock { files.append((k, f)) } }
        func take() -> [(PictureBytes.Key, URL)] { lock.withLock { defer { files = [] }; return files } }
        var isEmpty: Bool { lock.withLock { files.isEmpty } }
    }

    private func locked<T>(_ f: () -> T) -> T {
        let r = lock.withLock { clear(); return f() }
        clearIfFree()
        return r
    }

    /// Clears up unless someone holds the lock: they do it as they leave.
    private func clearIfFree() {
        while !gone.isEmpty, lock.try() {
            clear()
            lock.unlock()
        }
    }

    private func clear() {
        for (key, file) in gone.take() {
            if let i = order.firstIndex(where: { $0.file == file }) { remove(at: i) }
            if let r = live[key], r.it == nil { live[key] = nil }
        }
    }

    private static var root: URL { FileManager.default.temporaryDirectory.appendingPathComponent("xbin-agent-pictures", isDirectory: true) }

    public init(limit: Int = 256 << 20) {
        dir = Self.root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        self.limit = limit
    }

    /// What an earlier run of the app left behind (it was ended with a
    /// session open). At launch, before anything is kept.
    public static func sweep() { try? FileManager.default.removeItem(at: root) }

    /// Bytes in files now, and how many files (the tests read them).
    public var held: (bytes: Int, files: Int) { locked { (total, order.count) } }

    func keep(_ data: Data) -> PictureBytes {
        let key = PictureBytes.Key(data)
        return locked {
            if let have = live[key]?.it, have.file.map({ f in order.contains { $0.file == f } }) ?? true { return have }
            let it: PictureBytes
            if data.count >= Self.small, let file = write(data) {
                order.append((key, file))
                total += data.count
                it = PictureBytes(key: key, memory: nil, file: file, store: self)
                while total > limit, order.count > 1 { remove(at: 0) }
            } else {
                it = PictureBytes(key: key, memory: data, file: nil, store: self)
            }
            live[key] = Ref(it: it)
            if live.count > 512 { live = live.filter { $0.value.it != nil } }
            return it
        }
    }

    private func write(_ data: Data) -> URL? {
        do {
            if !made {
                try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
                made = true
            }
            let file = dir.appendingPathComponent(UUID().uuidString)
            #if canImport(UIKit)
            try data.write(to: file, options: [.completeFileProtectionUnlessOpen]) // (an event may come as the device locks)
            #else
            try data.write(to: file)
            #endif
            return file
        } catch {
            made = false
            return nil // no room: it stays in memory
        }
    }

    private func remove(at i: Int) {
        let e = order.remove(at: i)
        total -= e.key.count
        try? FileManager.default.removeItem(at: e.file)
    }

    fileprivate func dropped(_ key: PictureBytes.Key, _ file: URL) {
        gone.add(key, file)
        clearIfFree()
    }
}

// MARK: - out of the events

extension AgentEvent {
    /// What stands in the log for a picture's base64.
    static let takenOut = "(the picture's bytes are kept aside)"

    /// The event with its pictures' bytes taken out of its JSON into the
    /// store (``pictures``, by their place in `content`); itself when it has
    /// none. A copy of the same base64 in `rawOutput` (a log from before
    /// xbind dropped it) goes too.
    func lifted(into store: PictureStore = .shared) -> AgentEvent {
        guard pictures.isEmpty, type == AgentEventType.toolUpdate.rawValue || type == AgentEventType.toolCall.rawValue,
              let list = data["content"]?.array, var d = data.object else { return self }
        var content = list
        var found: [Int: ToolContent] = [:]
        var taken: Set<String> = []
        for (i, it) in list.enumerated() {
            guard case .image(let mime, let base64) = ToolContent(json: it) else { continue }
            found[i] = ToolContent.kept(mimeType: mime, base64: base64, store: store)
            taken.insert(base64)
            content[i] = Self.replacing(it, taken)
        }
        guard !found.isEmpty else { return self }
        d["content"] = .array(content)
        if let raw = d["rawOutput"] { d["rawOutput"] = Self.replacing(raw, taken) }
        return AgentEvent(self, data: .object(d), pictures: found)
    }

    /// The event with its pictures by reference said to be in this session's
    /// log (or a past session's): only the client that read it knows.
    func named(session: String, past: Bool = false) -> AgentEvent {
        guard type == AgentEventType.toolUpdate.rawValue || type == AgentEventType.toolCall.rawValue,
              let list = data["content"]?.array else { return self }
        var found: [Int: ToolContent] = [:]
        for (i, it) in list.enumerated() {
            if case .picture(let p) = ToolContent(json: it) { found[i] = .picture(p.named(session: session, past: past)) }
        }
        return found.isEmpty ? self : AgentEvent(self, data: data, pictures: found)
    }

    private static func replacing(_ v: JSONValue, _ taken: Set<String>, depth: Int = 0) -> JSONValue {
        switch v {
        case .string(let s) where s.utf8.count >= 16 && taken.contains(s): return .string(takenOut)
        case .array(let a) where depth < 8: return .array(a.map { replacing($0, taken, depth: depth + 1) })
        case .object(let o) where depth < 8: return .object(JSONObject(o.entries.map { ($0.key, replacing($0.value, taken, depth: depth + 1)) }))
        default: return v
        }
    }
}

extension ToolContent {
    /// A picture item with its bytes kept: `.picture`, or `.otherPicture`
    /// when they are none of the types drawn.
    static func kept(mimeType: String, base64: String, store: PictureStore = .shared) -> ToolContent {
        ToolImage(base64: base64, store: store).map(ToolContent.picture) ?? .otherPicture(mimeType: mimeType)
    }
}
