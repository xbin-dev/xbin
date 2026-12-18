import Foundation

// The person's saved coding-agent sign-ins, as the app names and offers
// them (docs/protocol/signins.md §The list; D230, D267) — metadata only:
// no answer of xbind's carries a secret, and nothing here holds one.
//
// D267's rule, the web's (web/agent-signin.js `_usable`): a session's card
// offers a saved sign-in that would serve — its coding agent's default,
// not refused by it, not expired — before a new one is ever made; and a
// sign-in its vendor refused is said to be refused wherever it is named
// (web/agent-signin-list.js). Held to the web by the `signins` vectors
// (native/tools/delegation-words.mjs --start-words).

/// One saved sign-in (`GET /agent/signins` → harnesses[].signins[]).
public struct SavedSignIn: Sendable, Equatable, Identifiable {
    public var id: String
    /// The coding agent it signs in (its harness's id).
    public var harness: String
    /// The person's own label for it ("Work").
    public var name: String
    /// "setup-token" | "api-key".
    public var kind: String
    /// Its coding agent's default: what a session of the person's uses.
    public var isDefault: Bool
    public var expiresAt: Date?
    /// When the coding agent itself last refused it (nil: never).
    public var refusedAt: Date?
    /// The coding agent's words for that, masked by xbind.
    public var refused: String
    /// When it was saved and last used by a session (nil: unknown, never).
    public var createdAt: Date?
    public var lastUsedAt: Date?

    public init(id: String, harness: String, name: String, kind: String = "", isDefault: Bool = false, expiresAt: Date? = nil, refusedAt: Date? = nil, refused: String = "",
                createdAt: Date? = nil, lastUsedAt: Date? = nil) {
        self.id = id
        self.harness = harness
        self.name = name
        self.kind = kind
        self.isDefault = isDefault
        self.expiresAt = expiresAt
        self.refusedAt = refusedAt
        self.refused = refused
        self.createdAt = createdAt
        self.lastUsedAt = lastUsedAt
    }

    /// One `signin` object of xbind's (a list's row, or the answer of a save,
    /// rename or make-default); nil without an id. `harness`: its list's,
    /// where the row says none.
    public init?(json sg: JSONValue?, harness: String = "") {
        guard let id = sg?["id"]?.stringValue, !id.isEmpty else { return nil }
        self.init(id: id, harness: sg?["harness"]?.stringValue ?? harness, name: sg?["name"]?.stringValue ?? "",
                  kind: sg?["kind"]?.stringValue ?? "", isDefault: sg?["default"]?.boolValue == true,
                  expiresAt: SavedSignIns.ms(sg?["expiresAt"]), refusedAt: SavedSignIns.ms(sg?["refusedAt"]), refused: sg?["refused"]?.stringValue ?? "",
                  createdAt: SavedSignIns.ms(sg?["createdAt"]), lastUsedAt: SavedSignIns.ms(sg?["lastUsedAt"]))
    }

    public func expired(now: Date = Date()) -> Bool { expiresAt.map { $0 < now } ?? false }

    /// It would serve a session now: neither refused nor expired.
    public func serves(now: Date = Date()) -> Bool { refusedAt == nil && !expired(now: now) }

    /// "refused 2 days ago: sign in again" — the list's words ("" when its
    /// coding agent never refused it).
    public func refusedWords(now: Date = Date(), zone: TimeZone = .current) -> String {
        guard let refusedAt else { return "" }
        return "refused \(SavedSignIns.dayWords(refusedAt, now: now, zone: zone)): sign in again"
    }
}

public enum SavedSignIns {
    /// `GET /agent/signins` → every saved sign-in, under its coding agent.
    public static func list(_ json: JSONValue?) -> [SavedSignIn] {
        var out: [SavedSignIn] = []
        for h in json?["harnesses"]?.arrayValue ?? [] {
            let harness = h["id"]?.stringValue ?? ""
            for sg in h["signins"]?.arrayValue ?? [] {
                if let one = SavedSignIn(json: sg, harness: harness) { out.append(one) }
            }
        }
        return out
    }

    /// The saved sign-in a session of `harness` would be offered on its
    /// card: its default, where it serves (not refused, not expired) — nil
    /// otherwise (the web's `_usable`).
    public static func usable(_ list: [SavedSignIn], harness: String, now: Date = Date()) -> SavedSignIn? {
        guard let sg = list.first(where: { $0.harness == harness && $0.isDefault }), sg.serves(now: now) else { return nil }
        return sg
    }

    /// What `GET /agent/signins?tile=` says of a coding agent's sign-in on
    /// that tile (`here`): whether a session of the person's there would get
    /// a saved sign-in (`inject`), why not, and whether the only reason is
    /// that the tile's source isn't only theirs (`trust`: a question the web
    /// answers). nil where xbind said nothing.
    public struct Here: Sendable, Equatable {
        public var inject: Bool
        public var why: String
        public var trust: Bool
    }

    public static func here(_ json: JSONValue?, harness: String) -> Here? {
        guard let h = (json?["harnesses"]?.arrayValue ?? []).first(where: { $0["id"]?.stringValue == harness })?["here"], h.objectValue != nil else { return nil }
        return Here(inject: h["inject"]?.boolValue == true, why: h["why"]?.stringValue ?? "", trust: h["trust"]?.objectValue != nil)
    }

    /// "today", "yesterday", "12 days ago", or the date (the web's dayWords:
    /// days by `zone`'s midnights; an older one as its UTC date).
    public static func dayWords(_ d: Date?, now: Date = Date(), zone: TimeZone = .current) -> String {
        guard let d, d.timeIntervalSince1970 > 0 else { return "never" }
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = zone
        let days = Int((cal.startOfDay(for: now).timeIntervalSince(cal.startOfDay(for: d)) / 86_400).rounded(.down))
        if days <= 0 { return "today" }
        if days == 1 { return "yesterday" }
        if days < 60 { return "\(days) days ago" }
        let f = DateFormatter()
        f.calendar = Calendar(identifier: .gregorian)
        f.locale = Locale(identifier: "en_US_POSIX")
        f.timeZone = TimeZone(identifier: "UTC")
        f.dateFormat = "yyyy-MM-dd"
        return f.string(from: d)
    }

    /// xbind's times here are Unix milliseconds; 0 is none.
    static func ms(_ v: JSONValue?) -> Date? {
        guard let n = v?.doubleValue, n > 0 else { return nil }
        return Date(timeIntervalSince1970: n / 1000)
    }
}

/// What a live agent session of the person's runs on now and what it may
/// switch to (D361): `GET /agent/signins?session=<id>` → `switch`
/// (docs/protocol/signins.md §Switching a session's sign-in). The menu draws
/// it (AgentSwitchWords.menu) and decides nothing: xbind's `ok` is what may
/// be chosen, and the restart judges the choice again. An xbind before D361
/// answers no `switch` (it ignores `?session=`): nil, and the app offers no
/// switch there.
public struct SigninSwitch: Sendable, Equatable {
    /// What a restart's `signin` names besides a saved sign-in's id.
    public static let home = "home"
    public static let connector = "connector"

    /// The question a sign-in that waits for the tile's trust carries (as
    /// `here.trust`). The app doesn't answer it — trusting is on the web.
    public struct Trust: Sendable, Equatable {
        public var tile: String
        public var name: String
        public var basis: String
        /// you | person | org | workspace
        public var ownerKind: String
        public var owner: String
        public var editors: [String]
        /// false: trusting is switched off here (nil: not said).
        public var allowed: Bool?
        /// As xbind sent it.
        public var json: JSONValue

        public init?(json j: JSONValue?) {
            guard let j, j.objectValue != nil else { return nil }
            tile = j["tile"]?.stringValue ?? ""
            name = j["name"]?.stringValue ?? ""
            basis = j["basis"]?.stringValue ?? ""
            ownerKind = j["ownerKind"]?.stringValue ?? ""
            owner = j["owner"]?.stringValue ?? ""
            editors = (j["editors"]?.arrayValue ?? []).compactMap(\.stringValue)
            allowed = j["allowed"]?.boolValue
            json = j
        }
    }

    /// One thing the session may run on.
    public struct Option: Sendable, Equatable, Identifiable {
        public var id: String { use }
        /// What the restart's `signin` names: a saved sign-in's id, "home" or "connector".
        public var use: String
        /// saved | home | connector
        public var source: String
        /// A saved sign-in's name and kind (setup-token | api-key | access-token).
        public var name: String
        public var kind: String
        public var isDefault: Bool
        public var current: Bool
        /// It may be offered (the restart judges it again).
        public var ok: Bool
        /// Not ok: refused | expired | trust | home-first | unavailable.
        public var state: String
        public var why: String
        public var trust: Trust?
        /// D360's snapshot of that source (nil: nothing said since xbind started).
        public var usage: AgentUsage?

        public init?(json o: JSONValue) {
            guard o.objectValue != nil else { return nil }
            use = o["use"]?.stringValue ?? ""
            source = o["source"]?.stringValue ?? ""
            name = o["name"]?.stringValue ?? ""
            kind = o["kind"]?.stringValue ?? ""
            isDefault = o["default"]?.boolValue == true
            current = o["current"]?.boolValue == true
            ok = o["ok"]?.boolValue == true
            state = o["state"]?.stringValue ?? ""
            why = o["why"]?.stringValue ?? ""
            trust = Trust(json: o["trust"])
            usage = o["usage"].flatMap { $0.objectValue == nil ? nil : AgentUsage(json: $0) }
        }
    }

    public var session: String
    public var harness: String
    /// A saved sign-in's id | home | connector | none (signed out, or not settled).
    public var current: String
    /// A turn is at work: a switch ends it (the app waits for it to end).
    public var busy: Bool
    /// resumes | new (it can't be reopened: `why`) | none (nothing said yet).
    public var conversation: String
    public var why: String
    /// Why this session isn't switched here — a sub-agent's or a scheduled
    /// job's run ("" otherwise; `options` is empty then).
    public var fixed: String
    public var options: [Option]

    /// The `switch` object; nil where there is none or it has no options list.
    public init?(json sw: JSONValue?) {
        guard let sw, sw.objectValue != nil, let opts = sw["options"]?.arrayValue else { return nil }
        session = sw["session"]?.stringValue ?? ""
        harness = sw["harness"]?.stringValue ?? ""
        current = sw["current"]?.stringValue ?? ""
        busy = sw["busy"]?.boolValue == true
        conversation = sw["conversation"]?.stringValue ?? ""
        why = sw["why"]?.stringValue ?? ""
        fixed = sw["fixed"]?.stringValue ?? ""
        options = opts.compactMap { Option(json: $0) }
    }

    /// `GET /agent/signins?session=`'s answer → its `switch` (nil: an older
    /// xbind's, which has none).
    public static func of(_ answer: JSONValue?) -> SigninSwitch? { SigninSwitch(json: answer?["switch"]) }
}

extension DelegateRoute {
    /// The person's saved sign-ins, and with `tile` what a session of theirs
    /// there would get (`here`, per coding agent).
    public static func signins(tile: String) -> APIRequest {
        APIRequest("GET", "/api/xbin/agent/signins?tile=" + URLComponent.encode(tile))
    }

    /// The person's saved sign-ins with what their live session `session`
    /// may switch to (`switch`, D361). Asked on its own, never folded into
    /// the `?tile=` read: for anyone but the session's own person the whole
    /// answer is refused (403; another's session 404), and an older xbind
    /// answers the plain list.
    public static func signins(session: String) -> APIRequest {
        APIRequest("GET", "/api/xbin/agent/signins?session=" + URLComponent.encode(session))
    }
}
