import Foundation

// Native code as content-addressed packs, the app's side (D349;
// docs/native.md §Packs — "What an app does with it"). xbind names a
// native tile's code as a pack: its files unchanged, each by SHA-256. The
// app keeps manifests and files by hash per workspace (``PackStore``),
// answers the runtime document's module requests from the device when it
// holds the current pack's manifest, and fetches only the files it lacks,
// each checked before it is kept (``PackLibrary``). The runtime document
// itself is always fetched: it is small, `no-store` and carries a fresh
// frame token; its `X-XBin-Native-Pack` header names the current pack.

/// A pack's manifest (`GET /c/<tile>/?native=pack`).
public struct PackManifest: Sendable, Equatable {
    public struct File: Sendable, Equatable {
        /// Lowercase hex SHA-256 of the bytes.
        public var hash: String
        public var size: Int
        /// The Content-Type xbind serves the file with.
        public var type: String

        public init(hash: String, size: Int, type: String) {
            self.hash = hash
            self.size = size
            self.type = type
        }
    }

    /// The pack's hash (also the manifest's ETag and the document's header).
    public var pack: String
    public var entry: String
    /// The card entry (`mobile.screen`, D348), when the tile has one.
    public var screen: String?
    /// Tile-relative path → file.
    public var files: [String: File]
    /// `/vendor/<name>` → file.
    public var vendor: [String: File]

    public init(pack: String, entry: String, screen: String? = nil, files: [String: File], vendor: [String: File] = [:]) {
        self.pack = pack
        self.entry = entry
        self.screen = screen
        self.files = files
        self.vendor = vendor
    }

    /// Lenient about what it doesn't use, strict about what it keeps: a
    /// file whose hash isn't a SHA-256 or whose path could leave the tile is
    /// left out (it loads by URL, as a skipped one does); a manifest without
    /// `pack` or of another major version is none.
    public init?(json: JSONValue) {
        guard json["v"]?.intValue == 1, let pack = json["pack"]?.stringValue, SHA256Hex.isHash(pack) else { return nil }
        func files(_ v: JSONValue?, vendor: Bool) -> [String: File] {
            var out: [String: File] = [:]
            for (path, f) in v?.objectValue ?? [:] {
                guard let h = f["h"]?.stringValue, SHA256Hex.isHash(h),
                      vendor ? PackKey.vendorNameOK(path) : PackKey.tilePathOK(path) else { continue }
                let size = f["size"]?.intValue.flatMap { Int(exactly: $0) } ?? 0
                guard size >= 0, size <= PackStore.maxFile else { continue }
                out[path] = File(hash: h, size: size, type: f["type"]?.stringValue ?? "text/javascript; charset=utf-8")
            }
            return out
        }
        self.init(pack: pack, entry: json["entry"]?.stringValue ?? "", screen: json["screen"]?.stringValue,
                  files: files(json["files"], vendor: false), vendor: files(json["vendor"], vendor: true))
    }

    /// The file a module request names, if the pack lists it.
    public func file(_ key: PackKey) -> File? {
        switch key {
        case .tile(let p): return files[p]
        case .vendor(let p): return vendor[p]
        }
    }

    /// Every file: tile files then vendor modules, each once by key.
    public var all: [(key: PackKey, file: File)] {
        files.sorted { $0.key < $1.key }.map { (PackKey.tile($0.key), $0.value) }
            + vendor.sorted { $0.key < $1.key }.map { (PackKey.vendor($0.key), $0.value) }
    }

    /// The bytes of all its files.
    public var totalBytes: Int { all.reduce(0) { $0 + $1.file.size } }
}

/// What a runtime document's request names in a pack: a tile file
/// (tile-relative) or a `/vendor/` module.
public enum PackKey: Sendable, Hashable {
    case tile(String)
    case vendor(String)

    /// The key of a request the scheme handler sees (path and query, as
    /// ``TileScheme/serverPath(for:workspace:)`` gives it) from `tile`'s
    /// runtime document: `/c/<tile>/<file>` — or the asset-token plane's
    /// `/c/~<token>/<tile>/<file>` (`--tile-assets=tokens`) — and
    /// `/vendor/<name>`. Nil for anything else: a query (`?native=1`, a
    /// computed `?v=`), another tile's file, the document itself, an API.
    public static func of(serverPath path: String, tile: String) -> PackKey? {
        guard !path.contains("?"), !path.contains("#") else { return nil }
        let decoded = path.removingPercentEncoding ?? path
        if decoded.hasPrefix("/vendor/") {
            let name = decoded
            return vendorNameOK(name) ? .vendor(name) : nil
        }
        guard decoded.hasPrefix("/c/") else { return nil }
        var rest = Substring(decoded.dropFirst(3))
        if rest.hasPrefix("~") {
            // the asset plane: /c/~<token>/<tile>/<path>
            guard let slash = rest.firstIndex(of: "/") else { return nil }
            rest = rest[rest.index(after: slash)...]
        }
        let prefix = tile + "/"
        guard rest.hasPrefix(prefix) else { return nil }
        let rel = String(rest.dropFirst(prefix.count))
        return tilePathOK(rel) ? .tile(rel) : nil
    }

    /// A tile-relative path a manifest may list: segments, no `..`, no
    /// empty or hidden ones' tricks, not absolute.
    static func tilePathOK(_ p: String) -> Bool {
        guard !p.isEmpty, !p.hasPrefix("/"), !p.contains("\\"), !p.contains("\0") else { return false }
        return p.split(separator: "/", omittingEmptySubsequences: false).allSatisfy { !$0.isEmpty && $0 != "." && $0 != ".." }
    }

    /// `/vendor/<name>`: a name of segments under /vendor/.
    static func vendorNameOK(_ p: String) -> Bool {
        p.hasPrefix("/vendor/") && tilePathOK(String(p.dropFirst("/vendor/".count)))
    }
}

/// The routes, headers and answers of packs (docs/native.md §Packs).
public enum PackRoute {
    /// The header on every runtime document naming its pack.
    public static let header = "X-XBin-Native-Pack"
    /// The most tiles one `GET /native/packs` asks about.
    public static let maxTilesPerAsk = 64

    /// `GET /c/<tile>/?native=pack`: the manifest (gated as the runtime document).
    public static func manifestPath(tile: String) -> String {
        "/c/\(URLComponent.encodePath(tile))/?native=pack"
    }

    /// A file by hash: `/c/<tile>/<path>?h=<sha256>` or `/vendor/<name>?h=<sha256>`.
    public static func filePath(tile: String, key: PackKey, hash: String) -> String {
        switch key {
        case .tile(let p): return "/c/\(URLComponent.encodePath(tile))/\(URLComponent.encodePath(p))?h=\(hash)"
        case .vendor(let p): return "/\(URLComponent.encodePath(p))?h=\(hash)"
        }
    }

    /// `GET /api/xbin/native/packs?tiles=a,b` — a screen's packs in one ask
    /// (paths encoded, the commas between them kept).
    public static func packsPath(tiles: [String]) -> String {
        "/api/xbin/native/packs?tiles=" + tiles.map { URLComponent.encode($0) }.joined(separator: ",")
    }

    /// `{packs: {tile: hash}, errors: {…}}` → the hashes.
    public static func packs(from json: JSONValue?) -> [String: String] {
        var out: [String: String] = [:]
        for (t, h) in json?["packs"]?.objectValue ?? [:] {
            if let s = h.stringValue, SHA256Hex.isHash(s) { out[t] = s }
        }
        return out
    }

    /// The pack a runtime document's response names (its header), if any.
    public static func pack(fromHeaders headers: [String: String]) -> String? {
        for (k, v) in headers where k.lowercased() == header.lowercased() {
            let s = v.trimmingCharacters(in: .whitespaces)
            return SHA256Hex.isHash(s) ? s : nil
        }
        return nil
    }

    /// A by-hash answer saying the file changed since that manifest (409
    /// `{"pack": "changed"}`): fetch the manifest again.
    public static func isPackChanged(_ r: APIResponse) -> Bool {
        r.status == 409 && ((try? r.json())?["pack"]?.stringValue == "changed")
    }

    /// The headers of a file answered from the device, as xbind would have
    /// sent them for a by-hash request: its type, its hash as the ETag,
    /// and — the runtime document is an opaque origin, which loads modules
    /// in CORS mode — `Access-Control-Allow-Origin: null` when it asked as
    /// `Origin: null` (xbind's nullOriginCORS).
    public static func responseHeaders(_ f: PackManifest.File, requestHeaders: [String: String]) -> [String: String] {
        var h = ["Content-Type": f.type, "ETag": "\"\(f.hash)\"", "Cache-Control": "private, max-age=31536000, immutable",
                 "Content-Length": String(f.size), "X-Content-Type-Options": "nosniff"]
        if requestHeaders.contains(where: { $0.key.lowercased() == "origin" && $0.value == "null" }) {
            h["Access-Control-Allow-Origin"] = "null"
            h["Vary"] = "Origin"
        }
        return h
    }
}
