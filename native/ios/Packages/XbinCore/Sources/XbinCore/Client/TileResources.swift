import Foundation

// A native tile's escape hatches reach its own resources (plans/native.md
// §8.4, §8.5; docs/native.md "Escape hatches", "Security rules"): the
// composer's uploads and a `terminal`'s pty socket go to the tile's backend
// (`/api/<self>/…`), images and shared files to its page or backend, a
// `canvas` to one of its pages (`/c/<self>/…`). The app sends these with the
// tile's frame token, so every reference a tile hands over is resolved here
// and CONFINED to that tile: anything with a scheme or a host, another
// tile's path, xbind's own API, a traversal (`..`, `%2e%2e`, an encoded
// slash) or a path a longer tile owns is refused (nil). xbind authorizes
// every request anyway; this keeps the app from being the tile's proxy to
// anything else.

public enum TileResource {
    /// What a reference may resolve to.
    public enum Base: Sendable, Equatable {
        /// The tile's backend: `/api/<self>[/…]`.
        case api
        /// The tile's pages and assets: `/c/<self>[/…]`.
        case page
    }

    /// An upload target or a pty socket: `/api/<self>/…` (path and query,
    /// percent-encoded). A relative `ref` — or one starting with `/` but not
    /// `/api/` — is under `/api/<self>/`; `/api/…` must be the tile's own.
    /// `{name}` becomes `name`, encoded as one query/path component
    /// (docs/native.md: the composer's `upload.path`). `known`: the
    /// workspace's tile paths (a path a nested tile owns is refused).
    public static func apiPath(_ ref: String, tile: String, known: [String] = [], name: String? = nil) -> String? {
        var r = ref
        if let name { r = r.replacingOccurrences(of: "{name}", with: URLComponent.encode(name)) }
        return resolve(r, tile: tile, known: known, relativeTo: .api, allowed: [.api], rootRelative: .api)?.path
    }

    /// An image `src` or a shared file: a relative `ref` is a file of the
    /// tile's page (`/c/<self>/…`, as the runtime document's base URL makes
    /// it); `/c/<self>/…` and `/api/<self>/…` are the tile's own.
    public static func assetPath(_ ref: String, tile: String, known: [String] = []) -> String? {
        resolve(ref, tile: tile, known: known, relativeTo: .page, allowed: [.page, .api], rootRelative: nil)?.path
    }

    /// A `canvas src`: a page of the tile (`/c/<self>/…`, relative or
    /// absolute), with its fragment.
    public static func pagePath(_ ref: String, tile: String, known: [String] = []) -> String? {
        guard let r = resolve(ref, tile: tile, known: known, relativeTo: .page, allowed: [.page], rootRelative: nil) else { return nil }
        return r.fragment.map { r.path + "#" + $0 } ?? r.path
    }

    /// The composer's `upload.method`: PUT by default (docs/native.md);
    /// POST and PATCH too. Anything else is refused (nil).
    public static func uploadMethod(_ m: String?) -> String? {
        let u = (m ?? "").trimmingCharacters(in: .whitespaces).uppercased()
        if u.isEmpty { return "PUT" }
        return ["PUT", "POST", "PATCH"].contains(u) ? u : nil
    }

    /// The name a file shared from a tile (`xbin.native.share({file})`)
    /// gets in the share sheet: the last path segment of `ref`, decoded,
    /// without the query — or, for a `?path=` reference (the agent's
    /// `runs/{id}/raw?path=…`), that path's. The app named it after the
    /// raw reference before (D208): a report's PDF went to Mail as
    /// `raw?path=out%2Freport.pdf`.
    public static func shareName(_ ref: String) -> String {
        let parts = ref.split(separator: "?", maxSplits: 1, omittingEmptySubsequences: false)
        var name = String(parts.first ?? "")
        if parts.count > 1 {
            for pair in parts[1].split(separator: "&") {
                let kv = pair.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
                if kv.count == 2, kv[0] == "path" { name = String(kv[1]).replacingOccurrences(of: "+", with: " ") }
            }
        }
        if let i = name.lastIndex(of: "/") { name = String(name[name.index(after: i)...]) }
        return fileName(name.removingPercentEncoding ?? name, fallback: "file")
    }

    /// The file name a response's `Content-Disposition` gives (`filename*=`
    /// UTF-8 first, else `filename=`), made safe by ``fileName(_:fallback:)``;
    /// nil when it names none. A shared file takes it before
    /// ``shareName(_:)``: a zip's route (`runs/{id}/zip?path=…&name=`) names
    /// the archive only there (D208).
    public static func dispositionName(_ header: String?) -> String? {
        guard let header, !header.isEmpty else { return nil }
        var plain: String?
        var extended: String?
        for part in header.split(separator: ";").map({ $0.trimmingCharacters(in: .whitespaces) }) {
            let kv = part.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false)
            guard kv.count == 2 else { continue }
            let key = kv[0].trimmingCharacters(in: .whitespaces).lowercased()
            var value = kv[1].trimmingCharacters(in: .whitespaces)
            if key == "filename*" {
                // RFC 5987: charset'lang'percent-encoded
                let pieces = value.split(separator: "'", maxSplits: 2, omittingEmptySubsequences: false)
                if pieces.count == 3, pieces[0].lowercased() == "utf-8" { extended = String(pieces[2]).removingPercentEncoding }
            } else if key == "filename" {
                if value.count >= 2, value.hasPrefix("\""), value.hasSuffix("\"") {
                    value = String(value.dropFirst().dropLast()).replacingOccurrences(of: "\\\"", with: "\"")
                }
                plain = value
            }
        }
        guard let name = extended ?? plain, !name.isEmpty else { return nil }
        return fileName(name, fallback: "file")
    }

    /// A picked file's name as the tile sees it (`{name}`, `uploaded
    /// {name}`): the last path element, control characters replaced, at
    /// most 200 bytes (the extension kept); `fallback` when nothing is left.
    public static func fileName(_ raw: String, fallback: String) -> String {
        var s = raw
        if let i = s.lastIndex(where: { $0 == "/" || $0 == "\\" }) { s = String(s[s.index(after: i)...]) }
        s = String(String.UnicodeScalarView(s.unicodeScalars.map { $0.value < 0x20 || $0.value == 0x7f ? "_" : $0 }))
        s = s.trimmingCharacters(in: .whitespaces)
        if s.isEmpty || s == "." || s == ".." { s = fallback }
        if s.utf8.count > 200 {
            let ext = (s as NSString).pathExtension
            let keep = ext.isEmpty || ext.utf8.count > 16 ? "" : "." + ext
            var stem = String(s.dropLast(keep.count))
            while stem.utf8.count + keep.utf8.count > 200 { stem.removeLast() }
            s = stem + keep
        }
        return s
    }

    /// A tile's WebSocket (a `terminal`'s pty): the workspace's `ws(s)://`
    /// origin, the resolved path, and the frame token as `?frame=` (sockets
    /// can't carry the header; xbind consumes it and never forwards it).
    public static func socketURL(origin: ServerOrigin, path: String, frameToken: String) -> URL? {
        let sep = path.contains("?") ? "&" : "?"
        return URL(string: origin.webSocketOrigin + path + sep + "frame=" + URLComponent.encode(frameToken))
    }

    /// A resolved page path on the workspace's scheme
    /// (`xbin-ws://<workspace>/c/<self>/…`): what a canvas island loads
    /// through the scheme handler.
    public static func schemeURL(workspace: String, path: String) -> URL? {
        guard path.hasPrefix("/") else { return nil }
        return URL(string: "\(TileScheme.scheme)://\(workspace.lowercased())\(path)")
    }

    // MARK: - resolution

    /// A sealed component's own path: `xbin/<name>` (a lowercase letter,
    /// then letters, digits or "-", at most 24), and one xbind listed.
    static func isSealedTile(_ segs: [String], tile: String, known: [String]) -> Bool {
        guard segs.count == 2, let first = segs[1].unicodeScalars.first, first.value >= 0x61, first.value <= 0x7a,
              segs[1].unicodeScalars.count <= 24,
              segs[1].unicodeScalars.allSatisfy({ ($0.value >= 0x61 && $0.value <= 0x7a) || ($0.value >= 0x30 && $0.value <= 0x39) || $0 == "-" })
        else { return false }
        return known.contains(tile)
    }

    struct Resolved: Equatable {
        var path: String
        var fragment: String?
    }

    /// - relativeTo: the base of a relative reference.
    /// - allowed: the bases an absolute reference may name.
    /// - rootRelative: where `/x` (not under an allowed base) goes; nil: refused.
    static func resolve(_ ref: String, tile: String, known: [String], relativeTo: Base, allowed: [Base],
                        rootRelative: Base?) -> Resolved? {
        let tileSegs = tile.split(separator: "/", omittingEmptySubsequences: false).map(String.init)
        // `/api/xbin/…` is xbind's own API, whatever follows — but for a
        // system (sealed) component, `xbin/<name>` (D227, docs/sealed.md),
        // that xbind itself listed: it is in `known`, which has such a row
        // only for a client that asked (`?sealed=1`).
        guard !tile.isEmpty, !tileSegs.contains(where: { $0.isEmpty || $0 == "." || $0 == ".." }),
              tileSegs.first != "xbin" || isSealedTile(tileSegs, tile: tile, known: known) else { return nil }
        let s = ref.trimmingCharacters(in: .whitespaces)
        guard !s.isEmpty, !s.unicodeScalars.contains(where: { $0.value < 0x20 || $0.value == 0x7f || $0 == "\\" }),
              !hasScheme(s), !s.hasPrefix("//") else { return nil }

        var rest = Substring(s)
        var fragment: String?
        if let h = rest.firstIndex(of: "#") {
            fragment = String(rest[rest.index(after: h)...])
            rest = rest[..<h]
        }
        var query: Substring?
        if let q = rest.firstIndex(of: "?") {
            query = rest[rest.index(after: q)...]
            rest = rest[..<q]
        }

        // Segments of the whole server path, still encoded.
        var raw: [Substring]
        let encodedTile = tileSegs.map { URLComponent.encode($0)[...] }
        if rest.hasPrefix("/") {
            raw = rest.dropFirst().split(separator: "/", omittingEmptySubsequences: false)
            let head = raw.first.flatMap { decode($0) }
            let base: Base? = head == "api" ? .api : head == "c" ? .page : nil
            if let base, allowed.contains(base) {
                // an absolute path: checked below to be the tile's own
            } else if let rr = rootRelative, base != .api {
                // `/x` — under the tile's API (the composer's upload.path)
                raw = [prefix(rr)[...]] + encodedTile + raw
            } else {
                return nil
            }
        } else {
            var r = rest
            while r.hasPrefix("./") { r = r.dropFirst(2) }
            if r == "." { r = "" }
            raw = [prefix(relativeTo)[...]] + encodedTile + (r.isEmpty ? [""] : r.split(separator: "/", omittingEmptySubsequences: false))
        }

        // Every segment decodes to a plain name: no traversal, no encoded
        // separators; only the last may be empty (a trailing slash).
        var decoded: [String] = []
        for (i, seg) in raw.enumerated() {
            guard let d = decode(seg), d != ".", d != "..", !d.contains("/"), !d.contains("\\"),
                  !d.unicodeScalars.contains(where: { $0.value < 0x20 || $0.value == 0x7f }) else { return nil }
            if d.isEmpty && i != raw.count - 1 { return nil }
            decoded.append(d)
        }
        // The tile's own: `<api|c>/<tile segments>[/…]`, and no longer
        // known tile under it claims the rest (xbind resolves the longest).
        guard decoded.count >= 1 + tileSegs.count, decoded.first == "api" || decoded.first == "c",
              Array(decoded[1..<(1 + tileSegs.count)]) == tileSegs else { return nil }
        let after = decoded[(1 + tileSegs.count)...].filter { !$0.isEmpty }
        for k in known where k.hasPrefix(tile + "/") {
            let kSegs = k.split(separator: "/").map(String.init)
            let extra = Array(kSegs.dropFirst(tileSegs.count))
            if !extra.isEmpty, after.count >= extra.count, Array(after.prefix(extra.count)) == extra { return nil }
        }

        var path = "/" + raw.map { canonical($0) }.joined(separator: "/")
        if let query {
            let q = canonicalQuery(query)
            if !q.isEmpty { path += "?" + q }
        }
        return Resolved(path: path, fragment: fragment.map { canonical($0[...], keep: fragmentSafe) })
    }

    static func prefix(_ b: Base) -> String { b == .api ? "api" : "c" }

    /// A `:` before any `/`, `?` or `#`: a scheme (`https:`, `javascript:`,
    /// `data:`) — a relative reference's first segment never has one
    /// (RFC 3986 §4.2), so `a:b` is refused too.
    static func hasScheme(_ s: String) -> Bool {
        s.first { $0 == ":" || $0 == "/" || $0 == "?" || $0 == "#" } == ":"
    }

    /// Strict percent-decoding: nil on a malformed escape or invalid UTF-8.
    static func decode(_ seg: Substring) -> String? {
        var bytes: [UInt8] = []
        var it = Array(seg.utf8)[...]
        while let b = it.popFirst() {
            if b == UInt8(ascii: "%") {
                guard it.count >= 2, let hi = hex(it[it.startIndex]), let lo = hex(it[it.startIndex + 1]) else { return nil }
                bytes.append(hi << 4 | lo)
                it = it.dropFirst(2)
            } else {
                bytes.append(b)
            }
        }
        return String(validating: bytes, as: UTF8.self)
    }

    static func hex(_ c: UInt8) -> UInt8? {
        switch c {
        case UInt8(ascii: "0")...UInt8(ascii: "9"): return c - UInt8(ascii: "0")
        case UInt8(ascii: "a")...UInt8(ascii: "f"): return c - UInt8(ascii: "a") + 10
        case UInt8(ascii: "A")...UInt8(ascii: "F"): return c - UInt8(ascii: "A") + 10
        default: return nil
        }
    }

    // RFC 3986 pchar minus what would change the meaning; `%XX` escapes are kept.
    static let pathSafe = Set("abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-._~!$&'()*+,;=:@".utf8)
    static let querySafe = pathSafe.union("/?".utf8)
    static let fragmentSafe = querySafe

    /// A component as a server sees it: escapes kept, everything else that
    /// may not appear raw (spaces, non-ASCII, quotes) percent-encoded.
    static func canonical(_ s: Substring, keep: Set<UInt8> = pathSafe) -> String {
        var out = ""
        for b in s.utf8 {
            if keep.contains(b) || b == UInt8(ascii: "%") { out.unicodeScalars.append(Unicode.Scalar(b)) }
            else { out += String(format: "%%%02X", b) }
        }
        return out
    }

    /// The query, canonical, without any `frame` parameter (the app adds the
    /// tile's own token; a tile never names one).
    static func canonicalQuery(_ q: Substring) -> String {
        q.split(separator: "&", omittingEmptySubsequences: true).filter { p in
            let key = p.split(separator: "=", maxSplits: 1, omittingEmptySubsequences: false).first ?? ""
            let k = decode(key[...].replacingOccurrences(of: "+", with: " ")[...]) ?? String(key)
            return k != "frame"
        }.map { canonical($0, keep: querySafe) }.joined(separator: "&")
    }
}

// MARK: - The composer's pickers

/// The composer's `accept` (an `<input type=file>` accept list:
/// `image/*,.pdf,text/plain`): what the app's pickers offer.
public struct AcceptFilter: Sendable, Equatable {
    /// Media types and wildcards (`image/*`), lower-cased.
    public var types: [String]
    /// Extensions without the dot, lower-cased.
    public var extensions: [String]

    public init(_ accept: String?) {
        var t: [String] = []
        var e: [String] = []
        for part in (accept ?? "").split(separator: ",") {
            let p = part.trimmingCharacters(in: .whitespaces).lowercased()
            if p.hasPrefix("."), p.count > 1 { e.append(String(p.dropFirst())) }
            else if p.contains("/") { t.append(p) }
        }
        types = t
        extensions = e
    }

    /// No filter: anything goes.
    public var isAny: Bool { types.isEmpty && extensions.isEmpty || types.contains("*/*") }
    /// Photos and the camera are offered.
    public var allowsImages: Bool { isAny || types.contains { $0 == "image/*" || $0.hasPrefix("image/") } }
    /// Videos from the photo library.
    public var allowsVideos: Bool { isAny || types.contains { $0 == "video/*" || $0.hasPrefix("video/") } }
    /// Files is offered: something other than images is accepted (or
    /// anything is).
    public var allowsFiles: Bool { isAny || !extensions.isEmpty || types.contains { !$0.hasPrefix("image/") } }

    /// Whether a picked file passes (by type, else by extension).
    public func accepts(name: String, mime: String) -> Bool {
        if isAny { return true }
        let m = mime.lowercased()
        let ext = (name as NSString).pathExtension.lowercased()
        for t in types {
            if t == m { return true }
            if t.hasSuffix("/*"), m.hasPrefix(String(t.dropLast(1))) { return true }
        }
        return !ext.isEmpty && extensions.contains(ext)
    }
}

/// A file the user picked at an attach button (a native tile's composer,
/// the agent's): its bytes — or, when it was over the pick's limit
/// (``PickLimits``), only its size: `data` stays empty (a big file is never
/// read into memory whole) and whoever asked is still told
/// (``TileUpload/plan(_:ref:tile:known:)`` answers the tile `413`).
public struct PickedFile: Sendable, Equatable {
    public var name: String
    /// Its media type ("" when unknown).
    public var mime: String
    public var data: Data
    /// Set when the file was left unread for its size: that size.
    public var oversize: Int?

    public init(name: String, mime: String, data: Data) {
        self.name = name
        self.mime = mime
        self.data = data
        oversize = nil
    }

    /// A file too big to read: its name, type and size only.
    public static func unread(name: String, mime: String, bytes: Int) -> PickedFile {
        var f = PickedFile(name: name, mime: mime, data: Data())
        f.oversize = bytes
        return f
    }

    /// Its size: the bytes read, or the size it was left unread at.
    public var bytes: Int { oversize ?? data.count }
}

/// How big a picked file may be to be read at all; a bigger one becomes a
/// ``PickedFile/unread(name:mime:bytes:)`` placeholder. `image` applies to
/// photos, camera shots and image files, `file` to the rest: the agent
/// reads a big photo to redraw it smaller, but not a big PDF it can't send.
public struct PickLimits: Sendable, Equatable {
    public var file: Int
    public var image: Int

    public init(file: Int, image: Int) {
        self.file = file
        self.image = image
    }

    public func limit(image isImage: Bool) -> Int { isImage ? image : file }

    /// Whether a file of `bytes` is read (else: a placeholder).
    public func reads(_ bytes: Int, image isImage: Bool) -> Bool { bytes <= limit(image: isImage) }

    /// A native tile's uploads: anything up to ``TileUpload/maxBytes``.
    public static let tileUpload = PickLimits(file: TileUpload.maxBytes, image: TileUpload.maxBytes)
}

/// Upload limits and the answer handed to the tile.
public enum TileUpload {
    /// Largest file the app uploads for a tile (the scheme handler's body
    /// cap): a bigger one is not sent and the tile gets a 413-shaped answer.
    public static let maxBytes = 64 << 20

    /// One picked file's fate (``plan(_:ref:tile:known:)``).
    public enum Step: Sendable, Equatable {
        /// Upload its bytes to `path` (resolved: the tile's own API).
        case send(name: String, path: String)
        /// Send nothing; the tile gets `uploaded {name, response}` at once.
        case answer(name: String, response: JSONValue)
    }

    /// What happens to each picked file, in order — every one of them ends
    /// in an `uploaded` event (docs/native.md): over ``maxBytes`` (read, or
    /// left unread for its size) → ``tooLarge(_:)`` without a request;
    /// otherwise `ref` (the composer's `upload.path`) with its name, resolved
    /// under the tile's own API — or, when that can't be, a failure answer.
    public static func plan(_ files: [PickedFile], ref: String, tile: String, known: [String] = []) -> [Step] {
        files.map { f in
            let name = TileResource.fileName(f.name, fallback: "file")
            if f.oversize != nil || f.bytes > maxBytes { return .answer(name: name, response: tooLarge(f.bytes)) }
            guard let path = TileResource.apiPath(ref, tile: tile, known: known, name: name) else {
                return .answer(name: name, response: failure("upload failed: not one of the tile's own paths"))
            }
            return .send(name: name, path: path)
        }
    }

    /// The `response` of `uploaded {name, response}`: the backend's body,
    /// parsed when it is JSON, else its text (the preview host's rule).
    public static func response(body: Data) -> JSONValue {
        if let v = try? JSONValue(parsing: body) { return v }
        return .string(String(decoding: body, as: UTF8.self))
    }

    /// What the tile gets for a file the app refused or could not send:
    /// `{error, status?}` (a 413 for "too large", as a backend would say it).
    public static func failure(_ message: String, status: Int? = nil) -> JSONValue {
        var o: [String: JSONValue] = ["error": .string(message)]
        if let status { o["status"] = .int(Int64(status)) }
        return .object(o)
    }

    /// Too big for the app to send.
    public static func tooLarge(_ bytes: Int) -> JSONValue {
        failure("too large: \(bytes) bytes (the app sends at most \(maxBytes >> 20) MiB)", status: 413)
    }
}

// MARK: - canvas html

/// A `canvas html=` island: static markup, no scripts, no network. The app
/// loads it with JavaScript off, at an address of its own that nothing
/// answers (``base``), and every navigation refused; this is the document,
/// with a CSP that allows only inline styles and `data:` images.
public enum CanvasDocument {
    public static let csp = "default-src 'none'; img-src data:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'"
    /// The same with pictures from https addresses let in (`images="web"`,
    /// rev 3, D419): CSS pictures too, everything else refused as before.
    /// The web view gives them no cookies and keeps nothing
    /// (App/Tiles/LetterCanvas.swift).
    public static let cspWeb = "default-src 'none'; img-src data: https:; style-src 'unsafe-inline'; font-src data:; form-action 'none'; base-uri 'none'"

    /// The island's address (rev 2, D208): a link's href is resolved
    /// against it, so a relative one (`out/report.pdf`) is a link at all —
    /// with no address, WebKit can't resolve it and the tap did nothing —
    /// and the tile gets it back relative (``href(_:)``). A scheme of our
    /// own that no handler serves: the CSP refuses loads before they'd try.
    /// The reference renderer resolves the same way (`CANVAS_BASE`).
    public static let base = "xbin-canvas://island/"
    public static var baseURL: URL? { URL(string: base) }

    /// The href a `link` event carries for the URL a tap navigated to: one
    /// under ``base`` relative to it, any other as it is.
    public static func href(_ url: String) -> String {
        url.hasPrefix(base) ? String(url.dropFirst(base.count)) : url
    }

    /// The page zoom a `zoom` prop asks for: 0.5 to 3, 1 when absent or
    /// not a number.
    public static func zoom(_ value: Double?) -> Double {
        guard let value, value.isFinite, value > 0 else { return 1 }
        return min(3, max(0.5, value))
    }

    /// What an island does with a navigation (``StaticCanvas``'s
    /// navigation delegate): the document it loads itself (the island's
    /// address, in its main frame) is admitted; a tapped link is refused and
    /// reported to the tile when it listens (`link`, rev 2); anything else —
    /// a meta refresh, a form, an iframe, a link no one listens to — is
    /// refused.
    public enum Navigation: Equatable, Sendable {
        case allow
        case cancel
        case link(String)

        /// - Parameters:
        ///   - url: the navigation's URL.
        ///   - admitting: the island is loading its own document.
        ///   - mainFrame: the navigation targets the island's own frame
        ///     (false: a new window, or a subframe).
        ///   - linkActivated: a tap on a link.
        ///   - listens: the tile listens to `link`.
        public static func decide(url: String, admitting: Bool, mainFrame: Bool, linkActivated: Bool, listens: Bool) -> Navigation {
            if admitting, mainFrame, url == base || url == "about:blank" { return .allow }
            if linkActivated, listens, !url.isEmpty { return .link(CanvasDocument.href(url)) }
            return .cancel
        }
    }

    /// `html` without its `<link>` tags (`<param>`, as empty and as
    /// invisible, stands in their place). A link loads nothing under the
    /// CSP, but `preconnect` and `dns-prefetch` are no loads: whoever wrote
    /// the letter would learn from them that it was opened. The parser makes
    /// a link only of these very letters and a blank, a slash or the end of
    /// the tag, so none is left for it, however the letter is written.
    public static func inert(_ html: String) -> String {
        let tag = Array("<link".utf8), stands = Array("<param".utf8), ends: Set<UInt8> = [9, 10, 12, 13, 32, 47, 62]
        let u = Array(html.utf8)
        var out: [UInt8] = []
        out.reserveCapacity(u.count)
        var i = 0
        while i < u.count {
            if u[i] == tag[0], i + tag.count < u.count, ends.contains(u[i + tag.count]),
               (1..<tag.count).allSatisfy({ u[i + $0] | 0x20 == tag[$0] }) {
                out += stands
                i += tag.count
            } else {
                out.append(u[i])
                i += 1
            }
        }
        return out.count == u.count && out == u ? html : String(decoding: out, as: UTF8.self)
    }

    /// Run in every static island at document end, from the app's own world:
    /// a tapped link tells no one but the tile (`ping` is sent before the
    /// app is asked whether to go).
    public static let quietScript = "document.querySelectorAll('[ping]').forEach((a) => a.removeAttribute('ping'))"

    /// The island's document around `html`; `zoom` (rev 2, ``zoom(_:)``) a
    /// CSS zoom on the page, which reflows it — WKWebView's `pageZoom`
    /// scales an iPhone's page without reflowing it (a 125 % table ran off
    /// the screen's edge, D208).
    /// `pictures`: from the web too (rev 3, ``cspWeb``).
    public static func wrap(_ html: String, zoom: Double = 1, pictures: Bool = false) -> String {
        let z = Self.zoom(zoom)
        let zoomStyle = z == 1 ? "" : "<style>html{zoom:\(cssNumber(z))}</style>"
        return """
        <!doctype html><html><head><meta charset="utf-8">\
        <meta http-equiv="Content-Security-Policy" content="\(pictures ? cspWeb : csp)">\
        <meta http-equiv="x-dns-prefetch-control" content="off">\
        <meta name="viewport" content="width=device-width,initial-scale=1">\
        <meta name="color-scheme" content="light dark">\
        <meta name="referrer" content="no-referrer">\
        <style>html,body{margin:0;padding:0;background:transparent;font:-apple-system-body;-webkit-text-size-adjust:100%}</style>\
        \(zoomStyle)</head><body>\(inert(html))</body></html>
        """
    }

    /// A number as CSS writes it: `1.25`, `2` (no trailing `.0`).
    static func cssNumber(_ v: Double) -> String {
        v == v.rounded() ? String(Int(v)) : String(format: "%g", v)
    }
}
