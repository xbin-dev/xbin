import Foundation

/// A native node's `action` (D350, native/spec/tree.md §14): what THE APP
/// does on a tap — or a control's change — whether or not the tile's
/// runtime is live, so a card drawn from a kept copy still responds. The
/// rules are `web/xb/actions.js`'s; both answer native/spec/action-vectors.json
/// (NativeActionTests). The app runs an action only after ``check(_:tile:known:valued:)``
/// passes, with the tile's own credential (its frame token), and runs
/// nothing for one it refuses.
///
/// - `{open: route}` — an inner screen: the tile's view at `#route`
/// - `{web: path}` — the tile's web page at `/c/<tile>/<path>`
/// - `{copy: text}` — the clipboard
/// - `{share: {text?, url?, file?}}` — the share sheet; `file` the tile's own
/// - `{call: {method?, path, body?, confirm?, then?}}` — a request to the
///   tile's OWN API (``TileResource/apiPath(_:tile:known:name:)``: never
///   another tile's, never xbind's `/api/xbin/…` — so never a route that
///   decides, which refuses a tile's credential anyway, D233)
public enum NativeAction: Sendable, Equatable {
    case open(route: String)
    case web(path: String)
    case copy(text: String)
    case share(text: String?, url: String?, file: String?)
    case call(Call)

    /// A `call`, resolved.
    public struct Call: Sendable, Equatable {
        /// POST (the default), PUT, PATCH or DELETE.
        public var method: String
        /// The request's path: `/api/<tile>/…`, canonical.
        public var path: String
        /// The JSON body as the tile gave it (see ``body(value:)``).
        public var body: JSONValue?
        /// The app asks first: `{title, message, label, destructive}`.
        public var confirm: JSONValue?
        /// `refresh`: after a 2xx the card refreshes
        /// (``RuntimeCall/refresh(_:)`` to a live runtime; else the app
        /// refreshes its kept copy).
        public var then: String?

        /// The body to send: a control's new `value` merged into an object
        /// body (`{value}` alone when there is none); any other body as it
        /// is. `value` nil: the body as it is (a tap).
        public func body(value: JSONValue?) -> JSONValue? { NativeAction.callBody(body, value: value) }

        public var refreshes: Bool { then == "refresh" }
    }

    public static let kinds = ["open", "web", "copy", "share", "call"]
    public static let callMethods = ["POST", "PUT", "PATCH", "DELETE"]
    /// The longest copied or shared text an action may carry.
    public static let textMax = 64 * 1024
    static let routeMax = 512

    /// The primitives whose action follows a change of their value (a call
    /// carrying it as the body's `value`); every other one's, a tap.
    public static let valued: Set<String> = ["toggle", "picker", "stepper", "slider"]

    /// The event a primitive's action follows: `change` for the valued
    /// ones, else `tap`.
    public static func event(for type: String) -> String { valued.contains(type) ? "change" : "tap" }

    /// The action a user's event on a node runs: its `action`, or a `kv`'s
    /// tapped row's (`payload.index`). nil: none.
    public static func of(type: String, props: [String: JSONValue], payload: JSONValue = [:]) -> JSONValue? {
        if type == "kv" {
            guard let i = payload["index"]?.intValue, let rows = props["rows"]?.arrayValue,
                  i >= 0, Int(i) < rows.count else { return nil }
            return rows[Int(i)]["action"]
        }
        return props["action"]
    }

    /// Whether `json` is an action the app runs for `tile` (`known`: the
    /// workspace's tile paths, for nested tiles; `valued`: it sits on a
    /// control whose change it follows — a call is the only kind there).
    public static func check(_ json: JSONValue, tile: String, known: [String] = [], valued: Bool = false) -> Result<NativeAction, NativeActionError> {
        guard case .object(let o) = json else { return .failure("an action is an object with one of open, web, copy, share, call") }
        let extra = o.keys.filter { !kinds.contains($0) }.sorted()
        if !extra.isEmpty { return .failure("unknown kind \(extra.map { "\"\($0)\"" }.joined(separator: ", ")) (open, web, copy, share, call)") }
        let present = kinds.filter { o[$0] != nil && o[$0] != .null }
        guard present.count == 1, let kind = present.first, let v = o[kind] else {
            return .failure(present.isEmpty ? "no kind (open, web, copy, share, call)" : "one kind per action, got \(present.joined(separator: " and "))")
        }
        if valued && kind != "call" { return .failure("a control's action is a call (got \(kind))") }
        switch kind {
        case "open":
            guard case .string(var route) = v else { return .failure("open is a route (a string)") }
            if route.hasPrefix("#") { route.removeFirst() }
            if route.utf16.count > routeMax || hasControl(route) { return .failure("open: not a route") }
            return .success(.open(route: route))
        case "web":
            guard case .string(let path) = v else { return .failure("web is a path of the tile (a string)") }
            let trimmed = path.trimmingCharacters(in: .whitespaces)
            guard let p = TileResource.pagePath(trimmed.isEmpty ? "./" : path, tile: tile, known: known) else {
                return .failure("web: \"\(path)\" is not a page of this tile")
            }
            return .success(.web(path: p))
        case "copy":
            guard case .string(let text) = v else { return .failure("copy is the text to copy") }
            if text.utf16.count > textMax { return .failure("copy: over 64 KiB") }
            return .success(.copy(text: text))
        case "share":
            guard case .object(let s) = v else { return .failure("share is {text?, url?, file?}") }
            var text: String?, url: String?, file: String?
            if let t = s["text"], t != .null {
                guard case .string(let x) = t, x.utf16.count <= textMax else { return .failure("share.text is text (at most 64 KiB)") }
                text = x
            }
            if let u = s["url"], u != .null {
                guard case .string(let x) = u, isWebURL(x) else { return .failure("share.url is an http(s) URL") }
                url = x
            }
            if let f = s["file"], f != .null {
                guard case .string(let x) = f else { return .failure("share.file is a path of the tile") }
                guard let p = TileResource.assetPath(x, tile: tile, known: known) else { return .failure("share.file: \"\(x)\" is not a file of this tile") }
                file = p
            }
            if text == nil && url == nil && file == nil { return .failure("share: nothing to share (text, url or file)") }
            return .success(.share(text: text, url: url, file: file))
        default: // call
            guard case .object(let c) = v else { return .failure("call is {method?, path, body?, confirm?, then?}") }
            var method = "POST"
            if let m = c["method"], m != .null {
                guard case .string(let x) = m, callMethods.contains(x.uppercased()) else { return .failure("call.method: POST, PUT, PATCH or DELETE") }
                method = x.uppercased()
            }
            guard case .string(let raw)? = c["path"], !raw.trimmingCharacters(in: .whitespaces).isEmpty else {
                return .failure("call.path is a path of the tile's own API")
            }
            guard let path = TileResource.apiPath(raw, tile: tile, known: known) else {
                return .failure("call.path \"\(raw)\" is not this tile's own API (/api/\(tile)/…)")
            }
            var then: String?
            if let t = c["then"], t != .null {
                guard t == "refresh" else { return .failure("call.then: refresh") }
                then = "refresh"
            }
            var confirm: JSONValue?
            if let x = c["confirm"], x != .null {
                guard case .object = x else { return .failure("call.confirm is {title, message, label, destructive}") }
                confirm = x
            }
            let body = c["body"]
            return .success(.call(Call(method: method, path: path, body: body, confirm: confirm, then: then)))
        }
    }

    /// The body a control's call sends (see ``Call/body(value:)``).
    public static func callBody(_ body: JSONValue?, value: JSONValue?) -> JSONValue? {
        guard let value else { return body }
        switch body {
        case nil, .null?: return ["value": value]
        case .object(var o)?:
            o["value"] = value
            return .object(o)
        case let other?: return other
        }
    }

    /// The JSON of the resolved action, as the vectors write it
    /// (`{kind, …}`; paths resolved).
    public var json: JSONValue {
        switch self {
        case .open(let r): return ["kind": "open", "route": .string(r)]
        case .web(let p): return ["kind": "web", "path": .string(p)]
        case .copy(let t): return ["kind": "copy", "text": .string(t)]
        case .share(let t, let u, let f):
            var o: [String: JSONValue] = ["kind": "share"]
            if let t { o["text"] = .string(t) }
            if let u { o["url"] = .string(u) }
            if let f { o["file"] = .string(f) }
            return .object(o)
        case .call(let c):
            var o: [String: JSONValue] = ["kind": "call", "method": .string(c.method), "path": .string(c.path)]
            if let b = c.body { o["body"] = b }
            if let x = c.confirm { o["confirm"] = x }
            if let t = c.then { o["then"] = .string(t) }
            return .object(o)
        }
    }

    static func hasControl(_ s: String) -> Bool { s.unicodeScalars.contains { $0.value < 0x20 || $0.value == 0x7F } }

    static func isWebURL(_ s: String) -> Bool {
        let l = s.lowercased()
        guard l.hasPrefix("http://") || l.hasPrefix("https://"), s.count > (l.hasPrefix("https") ? 8 : 7) else { return false }
        return !s.unicodeScalars.contains { $0.properties.isWhitespace }
    }
}

/// Why an action was refused (nothing ran).
public struct NativeActionError: Error, Sendable, Equatable, ExpressibleByStringInterpolation, CustomStringConvertible {
    public var reason: String
    public init(_ reason: String) { self.reason = reason }
    public init(stringLiteral value: String) { reason = value }
    public var description: String { reason }
}

/// What a run action came to — handed to a live runtime that listens as
/// `done {status, ok, body}` (a call; a `kv`'s also `index`), and how the
/// app tells the person: a failed call shows on the control, and a valued
/// control drawn without a live runtime goes back to its value.
public struct NativeActionResult: Sendable, Equatable {
    public var ok: Bool
    public var status: Int
    public var body: JSONValue

    public init(ok: Bool, status: Int, body: JSONValue = .null) {
        self.ok = ok
        self.status = status
        self.body = body
    }

    /// The `done` event's payload (`index` for a `kv` row).
    public func donePayload(index: Int? = nil) -> JSONValue {
        var o: [String: JSONValue] = ["status": .int(Int64(status)), "ok": .bool(ok), "body": body]
        if let index { o["index"] = .int(Int64(index)) }
        return .object(o)
    }
}

// MARK: - link (D350's second round)

/// A `{link: "https://…"}` action (native/spec/tree.md §14): an https page
/// outside the workspace, which the app opens in the system browser —
/// never an in-app web view, never with the tile's credential or the
/// person's session — after naming its ``host`` (the control's
/// accessibility label says where a tap goes). `web/xb/actions.js`
/// `checkLink` gives the same answers (action-vectors.json). With the
/// feature `open.schemes` (D420) also an address of Mail's, the phone's or
/// Messages' (``checkOpen(_:)``, NativeOpen.swift), and for
/// `xbin.native.open` an http page.
public struct NativeLink: Sendable, Equatable {
    public enum Scheme: String, Sendable, CaseIterable { case https, http, mailto, tel, sms }

    /// The URL, its scheme lower-cased.
    public var url: String
    public var scheme: Scheme
    /// A page's host (and port), lower-cased: what the app names before leaving.
    public var host: String
    /// Whom a `tel:` calls, a `sms:` writes to (empty: nobody yet).
    public var number: String

    public init(url: String, scheme: Scheme = .https, host: String = "", number: String = "") {
        self.url = url
        self.scheme = scheme
        self.host = host
        self.number = number
    }

    /// The longest URL a link may carry (UTF-16 units, as JavaScript counts).
    public static let max = 2048

    /// Whether `s` is a URL a link action may open: https only (no other
    /// scheme — javascript:, data:, file:, http:, a custom one — and no
    /// scheme-relative or relative URL), no user or password before the
    /// host, no backslash, space, control or format character (C0, DEL,
    /// C1, bidi overrides, zero-widths), a host of plain ASCII letters,
    /// digits and hyphens (punycode for others) or a bracketed IPv6
    /// address, a port 1–65535, at most 2048 characters.
    public static func check(_ s: String) -> Result<NativeLink, NativeActionError> { web(s, .https) }

    static let noHidden = "no spaces, backslashes, control or format characters"

    /// Whether anything in `s` is a space, a backslash, a control character
    /// (C0, DEL, C1) or a format one (bidi overrides, zero-widths).
    static func hides(_ s: String) -> Bool {
        s.unicodeScalars.contains { u in
            if u.value <= 0x20 || (0x7F...0x9F).contains(u.value) || u == "\\" { return true }
            switch u.properties.generalCategory {
            case .format, .spaceSeparator, .lineSeparator, .paragraphSeparator: return true
            default: return false
            }
        }
    }

    /// An https (or http) URL by those rules.
    /// `underscores`: a host may have them, as names in use do.
    static func web(_ s: String, _ scheme: Scheme, max: Int = max, underscores: Bool = false) -> Result<NativeLink, NativeActionError> {
        if s.utf16.count > max { return .failure("over \(max) characters") }
        if hides(s) { return .failure("\(noHidden)") }
        let start = scheme.rawValue + "://"
        guard s.utf8.count >= start.utf8.count, s.prefix(start.count).lowercased() == start else {
            return .failure("https only (no other scheme, no relative URL)")
        }
        let rest = String(s.dropFirst(start.count))
        let authority = String(rest.prefix { $0 != "/" && $0 != "?" && $0 != "#" }).lowercased()
        if authority.contains("@") { return .failure("no user or password in the URL") }
        var host = authority
        var port: Substring?
        if authority.hasPrefix("[") {
            guard let close = authority.firstIndex(of: "]") else { return .failure("not a host and port") }
            host = String(authority[...close])
            let after = authority[authority.index(after: close)...]
            if !after.isEmpty {
                guard after.first == ":" else { return .failure("not a host and port") }
                port = after.dropFirst()
            }
            let inner = host.dropFirst().dropLast()
            guard !inner.isEmpty, inner.allSatisfy({ $0.isHexDigit || $0 == ":" || $0 == "." }) else { return .failure("not a host and port") }
        } else if let colon = authority.firstIndex(of: ":") {
            host = String(authority[..<colon])
            port = authority[authority.index(after: colon)...]
        }
        if let port {
            guard (1...5).contains(port.count), port.allSatisfy({ $0.isASCII && $0.isNumber }) else { return .failure("not a host and port") }
            guard let n = Int(port), (1...65535).contains(n) else { return .failure("a port is 1–65535") }
        }
        if host.isEmpty { return .failure("no host") }
        if !host.hasPrefix("[") && !host.split(separator: ".", omittingEmptySubsequences: false).allSatisfy({ label($0, underscores) }) {
            return .failure("the host is ASCII letters, digits and hyphens (punycode for others)")
        }
        return .success(NativeLink(url: start + rest, scheme: scheme, host: authority))
    }

    private static func label(_ l: Substring, _ underscores: Bool) -> Bool {
        guard (1...63).contains(l.count), l.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber || $0 == "-" || underscores && $0 == "_") }) else { return false }
        return l.first != "-" && l.last != "-"
    }

    /// The URL to hand the system browser when the tile may open links
    /// (`cap:open-links`, ND11 — as `xbin.native.open`); else why not.
    public func open(canOpenLinks: Bool) -> Result<URL, NativeActionError> {
        guard canOpenLinks else { return .failure("link: this tile may not open links (cap:open-links)") }
        guard let u = systemURL else { return .failure("link: not a URL") }
        return .success(u)
    }

    /// What VoiceOver adds to the control's name: where a tap goes.
    public var accessibilityWords: String {
        switch scheme {
        case .https, .http: return "opens \(host) outside the app"
        case .mailto: return "opens Mail"
        case .tel: return "calls \(number)"
        case .sms: return number.isEmpty ? "opens Messages" : "writes to \(number) in Messages"
        }
    }

    /// Where it goes, short: the host, the number, Mail.
    public var place: String {
        if !host.isEmpty { return host }
        if !number.isEmpty { return number }
        return scheme == .mailto ? "Mail" : "Messages"
    }
}

/// Every action a node may carry, the link included (D350's second round):
/// ``NativeAction`` (open, web, copy, share, call — what ``NativeAction/check(_:tile:known:valued:)``
/// answers, unchanged) or a ``NativeLink``. The app runs a link only when
/// its caps list the feature `action.link` (``NativeCaps/linkFeature``),
/// in the system browser, when the tile holds `cap:open-links`.
public enum NativeCardAction: Sendable, Equatable {
    case action(NativeAction)
    case link(NativeLink)

    /// The rules of action-vectors.json for every kind.
    public static func check(_ json: JSONValue, tile: String, known: [String] = [], valued: Bool = false) -> Result<NativeCardAction, NativeActionError> {
        guard case .object(let o) = json, let l = o["link"], l != .null else {
            return NativeAction.check(json, tile: tile, known: known, valued: valued).map { .action($0) }
        }
        let present = (NativeAction.kinds + ["link"]).filter { o[$0] != nil && o[$0] != .null }
        let extra = o.keys.filter { !NativeAction.kinds.contains($0) && $0 != "link" }.sorted()
        if !extra.isEmpty { return .failure("unknown kind \(extra.map { "\"\($0)\"" }.joined(separator: ", "))") }
        if present.count != 1 { return .failure("one kind per action, got \(present.joined(separator: " and "))") }
        if valued { return .failure("a control's action is a call (got link)") }
        guard case .string(let s) = l else { return .failure("link: an https URL (a string)") }
        switch NativeLink.checkOpen(s) {
        case .success(let x):
            if x.scheme == .http { return .failure("link: https, mailto, tel or sms (no http)") }
            // (kept with a card, named on it: a link's own length and host rules)
            if x.scheme == .https { return NativeLink.check(s).map { .link($0) }.mapError { NativeActionError("link: \($0.reason)") } }
            return .success(.link(x))
        case .failure(let e): return .failure(NativeActionError("link: \(e.reason)"))
        }
    }

    /// The resolved action's JSON, as the vectors write it.
    public var json: JSONValue {
        switch self {
        case .action(let a): return a.json
        case .link(let l):
            if l.scheme == .https { return ["kind": "link", "url": .string(l.url), "host": .string(l.host)] }
            var o: [String: JSONValue] = ["kind": "link", "url": .string(l.url), "scheme": .string(l.scheme.rawValue)]
            if !l.number.isEmpty { o["number"] = .string(l.number) }
            return .object(o)
        }
    }
}
