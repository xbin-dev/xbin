import Foundation

// Push notifications, the device side (native/spec/push.md; plans/native.md
// §14): the relay handle, the registration with xbind, keeping it working,
// and — for the Notification Service Extension — the envelope and payload.
// The crypto (X25519, X-Wing, HKDF, AES-GCM) is CryptoKit in the app and
// extension; everything around it is here.

/// `{"v":1,"epk","n","ct"}` — base64url fields, decoded.
public struct PushEnvelope: Sendable, Equatable {
    public var epk: Data
    public var nonce: Data
    /// Ciphertext followed by the 16-byte GCM tag.
    public var sealed: Data

    public init(epk: Data, nonce: Data, sealed: Data) {
        self.epk = epk
        self.nonce = nonce
        self.sealed = sealed
    }

    /// From `userInfo["xbin"]` (any Foundation JSON object) or its JSON.
    /// nil unless `v` is 1 and every field decodes to the right size.
    public init?(json: JSONValue) {
        guard json["v"]?.intValue == 1,
              let e = json["epk"]?.stringValue.flatMap(Base64URL.decode), e.count == 32,
              let n = json["n"]?.stringValue.flatMap(Base64URL.decode), n.count == 12,
              let c = json["ct"]?.stringValue.flatMap(Base64URL.decode), c.count >= 16
        else { return nil }
        self.init(epk: e, nonce: n, sealed: c)
    }

    public var ciphertext: Data { sealed.dropLast(16) }
    public var tag: Data { sealed.suffix(16) }

    /// The HKDF `info`: of the X25519 agreement alone, and of a secret before it.
    public static let info = Data("xbin-push-v1".utf8)
    public static let infoSecret = Data("xbin-push-v2".utf8)

    /// HKDF salt: `E || R` (the ephemeral key, then the device's public key).
    public func salt(recipientPublicKey r: Data) -> Data { epk + r }
}

/// The decrypted payload.
public struct PushPayload: Sendable, Equatable {
    public enum Kind: Sendable, Equatable {
        /// `tile` and `tile.<kind>` — a tile's (`POST /api/xbin/notify`) and
        /// xbind's partition notices (`tile.partition-switch`, …), which a
        /// tile can name too: what tells them apart is the link (an xbind
        /// page's is xbind's alone, ``PushPayload/page``). `account` and
        /// `account.<kind>`: xbind's notices about the person's account
        /// (`account.credential`: a sign-in someone else made for them,
        /// perhaps held until they allow or refuse it on the partitions
        /// page). Anything else shows like a tile's.
        case agentPermission, agentQuestion, agentTurn, tile(String?), account(String?), test, other(String)

        public init(_ raw: String) {
            switch raw {
            case "agent.permission": self = .agentPermission
            case "agent.question": self = .agentQuestion
            case "agent.turn": self = .agentTurn
            case "test": self = .test
            case "tile": self = .tile(nil)
            case "account": self = .account(nil)
            default:
                if raw.hasPrefix("tile.") { self = .tile(String(raw.dropFirst(5))) }
                else if raw.hasPrefix("account.") { self = .account(String(raw.dropFirst(8))) }
                else { self = .other(raw) }
            }
        }

        /// The notification category (actions per kind; the payload's
        /// ``PushPayload/category`` also reads the link).
        public var category: String {
            switch self {
            case .agentPermission, .agentQuestion: return "xbin.agent.needs-you"
            case .agentTurn: return "xbin.agent.turn"
            case .tile, .other: return "xbin.tile"
            case .account: return Self.accountCategory
            case .test: return "xbin.test"
            }
        }

        /// xbind's notices about the person's account: Review… (the page
        /// the link names, after the device is unlocked).
        public static let accountCategory = "xbin.account"

        /// xbind's notices that link one of its pages (D181): open that
        /// page — never "Mute this tile" (a tile's mute doesn't hold them
        /// back).
        public static func pageCategory(_ page: XbindPage) -> String { "xbin.page.\(page.rawValue)" }

        /// Needs the user's answer (goes to the Needs-you inbox).
        public var needsYou: Bool { self == .agentPermission || self == .agentQuestion }
    }

    public var ws: String
    public var kind: String
    public var title: String
    public var body: String
    public var link: String
    public var collapseID: String
    /// The workspace agent's kinds' own data (D241; ``AgentNoticeData``).
    public var agent: JSONValue?
    // The notification's inbox row (D347; push.md §2): absent from an xbind
    // without the inbox, and each left out when xbind had no room for it.
    /// The row: `POST /notifications/<id>/read` on a tap ("" none).
    public var id: String
    /// quiet | normal | important (nil: none sent).
    public var level: InboxLevel?
    /// The place inside the source: the phone's thread.
    public var group: InboxGroup?
    /// `counts.badge` in this workspace.
    public var badge: Int?
    /// A clearing push's own data (`inbox.clear`, ``InboxClear``).
    public var inbox: JSONValue?
    /// The send it is, of a row (0: not said): what a press (D423) and a
    /// dismissal told late (D438) name.
    public var count: Int
    /// A tile's buttons (D423, push.md §2.3); never without a `count`.
    public var actions: [NoticeAction]
    /// Whom it is from ("" nobody), the token of its own picture's link ("" it
    /// has none) and the tile's icon, a small PNG (D438, push.md §2.4).
    public var person: String
    public var picture: String
    public var icon: Data?

    public init(ws: String, kind: String, title: String, body: String = "", link: String = "", collapseID: String = "",
                agent: JSONValue? = nil, id: String = "", level: InboxLevel? = nil, group: InboxGroup? = nil, badge: Int? = nil,
                inbox: JSONValue? = nil, count: Int = 0, actions: [NoticeAction] = [], person: String = "", picture: String = "",
                icon: Data? = nil) {
        self.ws = ws
        self.kind = kind
        self.title = title
        self.body = body
        self.link = link
        self.collapseID = collapseID
        self.agent = agent
        self.id = id
        self.level = level
        self.group = group
        self.badge = badge
        self.inbox = inbox
        self.count = count
        self.actions = actions
        self.person = person
        self.picture = picture
        self.icon = icon
    }

    /// From the decrypted bytes; nil unless `v` is 1 (unknown fields ignored).
    /// The row's fields are read only when well-formed: an id of xbind's
    /// shape, a level of the three, a group with a key, a count.
    public init?(plaintext: Data) {
        guard let j = try? JSONValue(parsing: plaintext), j["v"]?.intValue == 1,
              let ws = j["ws"]?.stringValue, !ws.isEmpty else { return nil }
        let id = j["id"]?.stringValue ?? ""
        self.init(ws: ws, kind: j["kind"]?.stringValue ?? "", title: j["title"]?.stringValue ?? "",
                  body: j["body"]?.stringValue ?? "", link: j["link"]?.stringValue ?? "",
                  collapseID: j["collapseId"]?.stringValue ?? "", agent: j["agent"].flatMap { $0.objectValue != nil ? $0 : nil },
                  id: Self.isRowID(id) ? id : "", level: j["level"]?.stringValue.flatMap(InboxLevel.init(rawValue:)),
                  group: InboxGroup(json: j["group"]), badge: j["badge"]?.intValue.map(AgentBadge.clamp),
                  inbox: j["inbox"].flatMap { $0.objectValue != nil ? $0 : nil })
        if !self.id.isEmpty, let n = j["count"]?.intValue, n > 0 {
            actions = NoticeAction.list(json: j["actions"], tile: tile)
            count = Int(clamping: n)
        }
        person = NoticePerson.name(j["person"])
        picture = NoticePicture.token(j["picture"])
        icon = NoticePicture.icon(j["icon"])
    }

    /// The tile a tile's link names ("" for every other).
    public var tile: String {
        if case .tile(let t, _) = InboxPlace(link: link) { return t }
        return ""
    }

    /// An inbox row's id as xbind makes them (`n_` and 20 of 0-9 a-v; up to
    /// 64 URL-safe characters accepted, so a later shape still reads).
    public static func isRowID(_ s: String) -> Bool {
        (3...64).contains(s.count) && s.hasPrefix("n_")
            && s.unicodeScalars.allSatisfy { $0.isASCII && (CharacterSet.alphanumerics.contains($0) || $0 == "_" || $0 == "-") }
    }

    public var typedKind: Kind { Kind(kind) }

    /// The deep link to open: `xbin://<app workspace id>/<link>` (§4), or
    /// the workspace itself for an empty or unusable link.
    public func deepLink(appWorkspace: String) -> DeepLink {
        let base = DeepLink.workspace(appWorkspace)
        let l = link.trimmingCharacters(in: .whitespaces)
        guard !l.isEmpty, !l.hasPrefix("/"), !l.contains("://") else { return base }
        return (try? DeepLink(string: "\(DeepLink.scheme)://\(appWorkspace)/\(l)")) ?? base
    }

    /// `userInfo` the extension attaches for the app (`{ws, kind, link}`,
    /// and the row's id as `nid` when it has one — what a tap reads and the
    /// sweep takes back by —, with the send it is: what a press and a
    /// dismissal name).
    public var userInfo: [String: String] {
        var u = ["ws": ws, "kind": kind, "link": link]
        if !id.isEmpty { u["nid"] = id }
        if !id.isEmpty, count > 0 { u[NoticePress.countKey] = String(count) }
        if !actions.isEmpty { // what a press of one needs (NoticePress)
            u[NoticePress.actionsKey] = JSONValue.array(actions.map(\.json)).jsonString
        }
        return u
    }

    /// The xbind page the link names (`xbin/<page>`, D181), if it names
    /// one this app knows. Only xbind links its own pages: a tile's links
    /// are always under its own `c/<tile>/`, an agent's `agent/<id>`.
    public var page: XbindPage? {
        if case .page(_, let p) = deepLink(appWorkspace: "w") { return p }
        return nil
    }

    /// The notification's category — its actions (push.md §4): an
    /// `account` notice's Review…; xbind's notices linking one of its pages
    /// (`tile.partition-switch`, `-deleted`, `-consent`, `-reset`) Open,
    /// without "Mute this tile"; everything else by its kind (a tile's —
    /// `tile.partition-…` from a tile included, whose link is its own —
    /// and unknown kinds: `xbin.tile`).
    public var category: String {
        let k = typedKind
        if case .account = k { return Kind.accountCategory }
        if let page { return Kind.pageCategory(page) }
        return k.category
    }

    /// The notification's group (`threadIdentifier`): xbind's notices
    /// linking one of its pages a group of their own per page — what the
    /// person decides there stays together. A push that carries its inbox
    /// row (D347) threads per source and group, `<ws>/<tile>/<group key>`
    /// — an agent template's conversation stacks together, apart from its
    /// other conversations — and per tile without a group; xbind's own
    /// groups name their place (`agent/<session>`, `agent-jobs/<job>`,
    /// `xbin/agent`): `<ws>/<group key>`. Anything else: the workspace.
    public var threadID: String {
        if let page { return "\(ws)/\(page.link)" }
        guard !id.isEmpty || level != nil || group != nil else { return ws }
        var tile = ""
        if case .tile(let t, _) = InboxPlace(link: link) { tile = t }
        switch (tile.isEmpty, group?.key) {
        case (false, let k?): return "\(ws)/\(tile)/\(k)"
        case (false, nil): return "\(ws)/\(tile)"
        case (true, let k?): return "\(ws)/\(k)"
        case (true, nil): return ws
        }
    }
}

/// A registration as xbind reports it (`GET/POST /api/xbin/devices/push`).
public struct PushRegistration: Sendable, Equatable {
    public var deviceId: String
    public var kinds: [String]
    public var needsNewHandle: Bool
    public var relayError: String
    /// The secret its pushes are sealed with beside the X25519 key
    /// (push.md §1.1; nil: that key alone).
    public var secretId: String?

    public init(deviceId: String, kinds: [String] = [], needsNewHandle: Bool = false, relayError: String = "", secretId: String? = nil) {
        self.deviceId = deviceId
        self.kinds = kinds
        self.needsNewHandle = needsNewHandle
        self.relayError = relayError
        self.secretId = secretId
    }

    public init?(json: JSONValue) {
        guard let d = json["deviceId"]?.stringValue, !d.isEmpty else { return nil }
        self.init(deviceId: d, kinds: (json["kinds"]?.arrayValue ?? []).compactMap(\.stringValue),
                  needsNewHandle: json["needsNewHandle"]?.boolValue ?? false,
                  relayError: json["relayError"]?.stringValue ?? "", secretId: json["secretId"]?.stringValue)
    }
}

/// `GET /api/xbin/devices/push` → `{workspace, enabled, devices:[…]}`.
public struct PushStatus: Sendable, Equatable {
    public var workspace: String
    public var enabled: Bool
    public var devices: [PushRegistration]

    public init(workspace: String = "", enabled: Bool = false, devices: [PushRegistration] = []) {
        self.workspace = workspace
        self.enabled = enabled
        self.devices = devices
    }

    public init(json: JSONValue) {
        workspace = json["workspace"]?.stringValue ?? ""
        enabled = json["enabled"]?.boolValue ?? false
        var list = (json["devices"]?.arrayValue ?? []).compactMap(PushRegistration.init(json:))
        if list.isEmpty, let one = json["device"].flatMap(PushRegistration.init(json:)) { list = [one] }
        devices = list
    }
}

/// What the app keeps per workspace (Keychain, shared with the extension).
public struct PushState: Sendable, Equatable, Codable {
    /// The relay handle (one per workspace).
    public var handle: String?
    /// The relay it came from.
    public var relay: String?
    /// The APNs token it was registered with (hex).
    public var apnsToken: String?
    /// xbind's push id for the workspace (`ws` in payloads).
    public var pushWorkspace: String?
    /// The X25519 public key registered (base64url).
    public var publicKey: String?
    public var kinds: [String]

    public init(handle: String? = nil, relay: String? = nil, apnsToken: String? = nil, pushWorkspace: String? = nil,
                publicKey: String? = nil, kinds: [String] = []) {
        self.handle = handle
        self.relay = relay
        self.apnsToken = apnsToken
        self.pushWorkspace = pushWorkspace
        self.publicKey = publicKey
        self.kinds = kinds
    }
}

/// What to do for a workspace on launch/foreground (push.md §1.4).
public enum PushMaintenance: Sendable, Equatable {
    /// Nothing: registered, handle usable, token and key current.
    case none
    /// No handle yet (or the relay changed): `POST <relay>/v1/handles`, then register.
    case newHandle
    /// `needsNewHandle` (or the relay forgot it): a fresh handle — DELETE the
    /// old one — then register again.
    case replaceHandle(old: String)
    /// APNs issued a new token: `PUT <relay>/v1/handles/<h>`, then register.
    case updateToken(handle: String)
    /// The registration is missing or stale on xbind: register again.
    case register

    /// Decides from the local state, the current APNs token and relay, the
    /// key and kinds the app wants, and xbind's view (nil = unknown/offline).
    public static func plan(state: PushState, apnsToken: String, relay: String, publicKey: String, kinds: [String],
                            deviceId: String, server: PushStatus?) -> PushMaintenance {
        guard let handle = state.handle, state.relay == relay else { return .newHandle }
        let reg = server?.devices.first { $0.deviceId == deviceId }
        if let reg, reg.needsNewHandle { return .replaceHandle(old: handle) }
        if state.apnsToken != apnsToken { return .updateToken(handle: handle) }
        if server != nil, reg == nil { return .register }
        if state.publicKey != publicKey || Set(state.kinds) != Set(kinds) { return .register }
        if let reg, !kinds.isEmpty, Set(reg.kinds) != Set(kinds) { return .register }
        return .none
    }
}

/// The relay's HTTP (relay/README.md).
public enum PushRelayAPI {
    public static func newHandle(apnsToken: String, topic: String, production: Bool) -> APIRequest {
        .json("POST", "/v1/handles", body(apnsToken: apnsToken, topic: topic, production: production))
    }

    public static func updateHandle(_ handle: String, apnsToken: String, topic: String, production: Bool) -> APIRequest {
        .json("PUT", "/v1/handles/\(URLComponent.encode(handle))", body(apnsToken: apnsToken, topic: topic, production: production))
    }

    public static func deleteHandle(_ handle: String) -> APIRequest {
        APIRequest("DELETE", "/v1/handles/\(URLComponent.encode(handle))")
    }

    static func body(apnsToken: String, topic: String, production: Bool) -> JSONValue {
        ["apnsToken": .string(apnsToken), "topic": .string(topic), "env": .string(production ? "production" : "development")]
    }

    /// `{handle}` from `POST /v1/handles`.
    public static func handle(from json: JSONValue) -> String? {
        guard let h = json["handle"]?.stringValue, !h.isEmpty else { return nil }
        return h
    }

    /// The relay's `{error, code}` code (`handle_unknown`, …).
    public static func errorCode(_ r: APIResponse) -> String? { (try? r.json())?["code"]?.stringValue }
}

/// xbind's push routes for the device (a signed-in human only).
public enum PushAPI {
    /// The kinds this app registers for (a kind matches itself and every
    /// kind under it; none = all): agents, tiles (xbind's partition notices
    /// sit under `tile`), the person's account (`account.credential`, D181)
    /// and the test push. A kind the app doesn't register for never
    /// reaches it — `account` was missing before D181, and an older xbind
    /// accepts any well-formed kind.
    public static let appKinds = ["agent", "tile", "account", "test"]

    /// Whether `kinds` (a registration's) receive `kind` — xbind's rule
    /// (internal/push kindAllowed): `test` always, no kinds = everything.
    public static func receives(_ kinds: [String], _ kind: String) -> Bool {
        if kind == "test" || kinds.isEmpty { return true }
        return kinds.contains { kind == $0 || kind.hasPrefix($0 + ".") }
    }

    public static let registrations = "/api/xbin/devices/push"
    public static let prefs = "/api/xbin/push/prefs"
    public static let test = "/api/xbin/push/test"

    public static func register(deviceId: String, handle: String, publicKey: String, kinds: [String]) -> APIRequest {
        var body: [String: JSONValue] = ["deviceId": .string(deviceId), "handle": .string(handle),
                                         "publicKey": .string(publicKey)]
        if !kinds.isEmpty { body["kinds"] = .array(kinds.map(JSONValue.string)) }
        return .json("POST", registrations, .object(body))
    }

    /// The workspace makes secrets to seal with (`features` of ``registrations``).
    public static let secretFeature = "push-secret/1"

    /// The registrations, and what the workspace is told with every look:
    /// which secrets this phone holds, by id. It seals with none but those.
    public static func look(secrets: [String]) -> APIRequest {
        APIRequest("GET", "\(registrations)?secrets=\(secrets.joined(separator: ","))")
    }

    /// The registration again, asking for a new secret: `exchange` is the
    /// phone's half, the answer's (``exchange(_:)``) the workspace's.
    public static func register(deviceId: String, handle: String, publicKey: String, kinds: [String], exchange: Data) -> APIRequest {
        var o = (try? JSONValue(parsing: register(deviceId: deviceId, handle: handle, publicKey: publicKey, kinds: kinds).body ?? Data()))?
            .objectValue ?? [:]
        o["exchange"] = .string(Base64URL.encode(exchange))
        return .json("POST", registrations, .object(o))
    }

    public static func exchange(_ json: JSONValue) -> Data? { json["exchange"]?.stringValue.flatMap(Base64URL.decode) }

    public static func unregister(deviceId: String) -> APIRequest {
        APIRequest("DELETE", "\(registrations)/\(URLComponent.encode(deviceId))")
    }

    public static func setMuted(_ tiles: [String]) -> APIRequest {
        .json("PUT", prefs, ["mutedTiles": .array(tiles.map(JSONValue.string))])
    }

    public static func mutedTiles(_ json: JSONValue) -> [String] {
        (json["mutedTiles"]?.arrayValue ?? []).compactMap(\.stringValue)
    }
}

/// The extension's choice of key: which of the app's workspaces a payload
/// is for. `open` tries one workspace's key (CryptoKit) and returns the
/// plaintext, or nil when the GCM tag doesn't verify.
public enum PushOpener {
    public struct Opened: Sendable, Equatable {
        public var appWorkspace: String
        public var payload: PushPayload
    }

    /// Candidates are (app workspace id, xbind push id). A payload counts
    /// only when its `ws` is the push id of the workspace whose key opened it.
    /// (``openReporting(_:candidates:open:)`` also says why nothing opened.)
    public static func open(_ env: PushEnvelope, candidates: [(appWorkspace: String, pushWorkspace: String?)],
                            open: (String) -> Data?) -> Opened? {
        openReporting(env, candidates: candidates, open: open).opened
    }

    /// The relay's silent token check (`{"aps":{"content-available":1}}`, no
    /// `xbin`) — ignored.
    public static func isRelayProbe(_ userInfo: JSONValue) -> Bool {
        userInfo["xbin"] == nil && userInfo["aps"]?["content-available"]?.intValue == 1
            && userInfo["aps"]?["alert"] == nil
    }
}

/// APNs device tokens as the relay wants them: lowercase hex.
public enum APNsToken {
    public static func hex(_ token: Data) -> String { token.map { String(format: "%02x", $0) }.joined() }
}
