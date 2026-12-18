import Foundation

// Settings → Sign-ins (D340, the app's half; D230's routes): the person's
// saved coding-agent sign-ins as the app lists and changes them — per
// coding agent, each one's name, kind, when it was saved and used, when it
// expires and whether its coding agent refused it; make default, rename,
// remove, and add one by pasting a key or token, or by xbind's guided
// sign-in (a page to open in the browser, a code to bring back). Metadata
// only: no answer carries a secret, and a pasted one goes from its field
// into one request. A port of web/agent-signins.js (`whyNot`, `kindWords`,
// `expiryWords`, `nextStep`) and web/agent-signin-list.js's words. Trusting
// a tile's source stays on the web.

/// `GET /agent/signins` as the Sign-ins screen reads it.
public struct SignInsList: Sendable, Equatable {
    /// A credential the coding agent takes pasted (`keys[]`).
    public struct Key: Sendable, Equatable {
        public var label: String
        /// "setup-token" | "api-key"
        public var kind: String
    }

    /// One coding agent that takes a credential xbind can keep.
    public struct Harness: Sendable, Equatable, Identifiable {
        public var id: String
        public var name: String
        /// xbind can run its own sign-in for the person.
        public var guided: Bool
        public var keys: [Key]
        /// The line that signs it in on one tile, in a terminal.
        public var login: String
        /// How many it keeps (8).
        public var max: Int
        /// The default first.
        public var signins: [SavedSignIn]
        /// The CLI's own login in the person's home, as a session last found
        /// it (`ownLogin`; nil: none seen) — Settings names it and signs it out.
        public var ownLogin: OwnLogin? = nil

        /// Another may be added: fewer than its limit.
        public var canAdd: Bool { signins.count < max }
        public var canPaste: Bool { !keys.isEmpty }
    }

    /// A CLI's own login in the person's home (GET /agent/signins `ownLogin`):
    /// how xbin saw it made (`via` "chatgpt": Codex's device code), whether it
    /// comes before a saved key there, and where and how it is signed out — the
    /// CLI's own `logout` line, run in a session of the person's on `tile`.
    public struct OwnLogin: Sendable, Equatable {
        public var via: String
        public var wins: Bool
        public var tile: String
        public var logout: String

        public init(json: JSONValue?) {
            via = json?["via"]?.stringValue ?? ""
            wins = json?["wins"]?.boolValue == true
            tile = json?["tile"]?.stringValue ?? ""
            logout = json?["logout"]?.stringValue ?? ""
        }
    }

    /// A guided sign-in of the person's still open (`flows[]`).
    public struct Flow: Sendable, Equatable {
        public var id: String
        public var harness: String
        /// The vendor's page, to open in the person's own browser.
        public var url: String
        /// The CLI asks for the code now.
        public var paste: Bool
    }

    public var available: Bool
    public var why: String
    /// open | sealed | locked | plaintext
    public var vault: String
    public var policyEnabled: Bool
    public var policyLocked: Bool
    /// A development workspace run without sandboxes.
    public var unisolated: Bool
    /// Someone else removed sign-ins of theirs ("" none).
    public var notice: String
    public var harnesses: [Harness]
    public var flows: [Flow]
    /// With `?session=` (DelegateRoute.signins(session:)): what that session
    /// may switch to (D361); nil from an older xbind, or without the query.
    public var sessionSwitch: SigninSwitch? = nil

    public init(json: JSONValue?) {
        available = json?["available"]?.boolValue == true
        why = json?["why"]?.stringValue ?? ""
        vault = json?["vault"]?.stringValue ?? ""
        let pol = json?["policy"]
        // (no policy at all: an xbind that keeps no switch — saving is on)
        policyEnabled = pol?.objectValue == nil ? true : pol?["enabled"]?.boolValue == true
        policyLocked = pol?["locked"]?.boolValue == true
        unisolated = json?["unisolated"]?.boolValue == true
        notice = json?["notice"]?["text"]?.stringValue ?? ""
        harnesses = (json?["harnesses"]?.arrayValue ?? []).compactMap { h in
            guard let id = h["id"]?.stringValue, !id.isEmpty else { return nil }
            let keys = (h["keys"]?.arrayValue ?? []).map { Key(label: $0["label"]?.stringValue ?? "", kind: $0["kind"]?.stringValue ?? "") }
            let all = (h["signins"]?.arrayValue ?? []).compactMap { SavedSignIn(json: $0, harness: id) }
            let max = Int(h["max"]?.intValue ?? 0)
            return Harness(id: id, name: h["name"]?.stringValue ?? id, guided: h["guided"]?.boolValue == true, keys: keys,
                           login: h["login"]?.stringValue ?? "", max: max > 0 ? max : 8,
                           signins: all.filter(\.isDefault) + all.filter { !$0.isDefault },
                           ownLogin: h["ownLogin"]?.objectValue == nil ? nil : OwnLogin(json: h["ownLogin"]))
        }
        flows = (json?["flows"]?.arrayValue ?? []).compactMap { f in
            guard let id = f["id"]?.stringValue, !id.isEmpty else { return nil }
            return Flow(id: id, harness: f["harness"]?.stringValue ?? "", url: f["url"]?.stringValue ?? "", paste: f["paste"]?.boolValue == true)
        }
        sessionSwitch = SigninSwitch.of(json)
    }

    public func harness(_ id: String) -> Harness? { harnesses.first { $0.id == id } }

    /// Every saved sign-in, under its coding agent's order.
    public var all: [SavedSignIn] { harnesses.flatMap(\.signins) }

    /// Why nothing can be saved now, as a sentence that says what to do —
    /// "" when it can (web `whyNot`).
    public var whyNot: String {
        if !available { return why.isEmpty ? "This workspace keeps no saved sign-ins." : why }
        if !policyEnabled {
            return policyLocked ? "Saving sign-ins is switched off for this workspace by its host."
                : "Saving sign-ins is switched off for this workspace — a workspace admin can switch it on."
        }
        if vault == "sealed" { return "The workspace vault is sealed: saved sign-ins can be used and changed again once an admin unseals it." }
        if vault == "locked" { return "The workspace vault is not set up yet, and a sign-in is never kept unsealed — an admin sets the vault up first." }
        return ""
    }

    /// A sign-in saved now takes the default's place: the default it has
    /// can't serve any more (refused or expired) — the web's card asks for
    /// that, and the docs say so (D267).
    public func replacesDefault(_ harness: String, now: Date = Date()) -> Bool {
        guard let d = self.harness(harness)?.signins.first(where: \.isDefault) else { return false }
        return !d.serves(now: now)
    }
}

/// The routes of the Sign-ins screen (docs/protocol/signins.md).
public enum SignInRoute {
    static let base = "/api/xbin/agent/signins"
    static func seg(_ s: String) -> String { URLComponent.encode(s) }

    public static let list = APIRequest("GET", base)

    /// A pasted key or token: `{harness, secret, name?, default?}` → 201 {signin}.
    public static func paste(harness: String, secret: String, name: String = "", makeDefault: Bool = false) -> APIRequest {
        var o: [String: JSONValue] = ["harness": .string(harness), "secret": .string(secret)]
        if !name.isEmpty { o["name"] = .string(name) }
        if makeDefault { o["default"] = .bool(true) }
        return .json("POST", base, .object(o))
    }

    public static func rename(_ id: String, name: String) -> APIRequest { .json("PUT", "\(base)/\(seg(id))", ["name": .string(name)]) }
    public static func makeDefault(_ id: String) -> APIRequest { .json("PUT", "\(base)/\(seg(id))", ["default": .bool(true)]) }
    /// → {ok, ended}: forgotten, and the sessions running on it ended.
    public static func remove(_ id: String) -> APIRequest { APIRequest("DELETE", "\(base)/\(seg(id))") }
    public static let dismissNotice = APIRequest("DELETE", "\(base)/notice")

    /// xbind's guided sign-in: → 202 {flow: {id, harness, url, paste, expiresAt}}.
    public static func guided(harness: String, name: String = "", makeDefault: Bool = false) -> APIRequest {
        var o: [String: JSONValue] = ["harness": .string(harness)]
        if !name.isEmpty { o["name"] = .string(name) }
        if makeDefault { o["default"] = .bool(true) }
        return .json("POST", "\(base)/guided", .object(o))
    }

    /// The code the page showed: 201 {signin} · 409 the code again · 502 · 504.
    public static func code(_ flow: String, code: String) -> APIRequest { .json("POST", "\(base)/guided/\(seg(flow))", ["code": .string(code)]) }
    public static func cancel(_ flow: String) -> APIRequest { APIRequest("DELETE", "\(base)/guided/\(seg(flow))") }
}

/// What a change on the Sign-ins screen came to.
public enum SignInOutcome: Sendable, Equatable {
    /// Done; the sign-in xbind answered with, where it did.
    case done(SavedSignIn?)
    /// The guided sign-in's CLI refused the code as malformed and asks again.
    case again(String)
    /// Refused: xbind's words, then what to do.
    case failed(String)

    /// Reads a route's answer. `code`: it answered a guided sign-in's code
    /// (a 409 is "the code again" there, a refusal elsewhere).
    public static func read(_ r: APIResponse, code: Bool = false) -> SignInOutcome {
        let j = try? r.json()
        if r.isSuccess { return .done(SavedSignIn(json: j?["signin"])) }
        if code, r.status == 409 { return .again(SignInWords.notWhole) }
        return .failed(SignInWords.refusal(status: r.status, error: j?["error"]?.stringValue ?? ""))
    }

    /// A guided sign-in's start: the flow, or why not.
    public static func flow(_ r: APIResponse) -> Result<SignInsList.Flow, SignInFailure> {
        let j = try? r.json()
        if r.isSuccess, let f = j?["flow"], let id = f["id"]?.stringValue, !id.isEmpty {
            return .success(.init(id: id, harness: f["harness"]?.stringValue ?? "", url: f["url"]?.stringValue ?? "", paste: f["paste"]?.boolValue == true))
        }
        return .failure(SignInFailure(words: SignInWords.refusal(status: r.isSuccess ? 0 : r.status, error: j?["error"]?.stringValue ?? "")))
    }
}

public struct SignInFailure: Error, Sendable, Equatable {
    public var words: String
    public init(words: String) { self.words = words }
}

/// The Sign-ins screen's words — the web's (web/agent-signin-list.js,
/// web/agent-signin.js, web/agent-signins.js).
public enum SignInWords {
    public static let title = "Coding-agent sign-ins"
    public static let lead = "Sign in to a coding agent once. xbind keeps the sign-in sealed with the workspace vault — it is never shown again, to you or anyone — and uses it for the coding agents you start. On a tile that isn't only yours — someone else owns it or can change it — xbin asks first whether you trust its source."
    public static let unisolated = "This workspace runs without sandboxes (a development workspace): everything it runs could read a coding agent's sign-in."
    public static let unreadable = "The saved sign-ins could not be read. Reload, or sign in to this workspace again."
    public static let trustOnWeb = "Which tiles you trust, and your homes on tiles you haven't trusted, are on the web: Settings → Sign-ins."
    public static let defaultBadge = "default"
    public static let makeDefault = "Make default"
    public static let rename = "Rename"
    public static let remove = "Remove"
    public static let addGuided = "Add a sign-in"
    public static let addKey = "Add a key"
    public static let pasteInstead = "Paste a key instead"
    public static let secretPlaceholder = "Paste the key or token"
    public static let namePlaceholder = "Name it (optional), e.g. Work"
    public static let save = "Save"
    public static let saving = "Saving…"
    public static let openPage = "Open sign-in page"
    public static let codePlaceholder = "Paste the code the page shows"
    public static let codeWaiting = "Waiting for the CLI to ask for the code…"
    public static let finish = "Finish"
    public static let checking = "Checking the code…"
    public static let waiting = "Open the sign-in page and sign in there, then paste the code it shows and press Finish."
    public static let notWhole = "That is not the whole code: copy it again from the sign-in page."
    public static let pasteFirst = "Paste the key or token first."
    public static let tryAgain = "Try again"
    public static let renamePrompt = "The sign-in's name"
    public static let unreachable = "xbind could not be reached — check the connection and try again."

    public static func starting(_ name: String) -> String { "Starting \(name)'s sign-in…" }
    public static func saved(_ name: String) -> String { "Saved as \(name)." }
    /// Its default: new sessions of the coding agent use it.
    public static func makeDefaultHint(_ harness: String) -> String { "New sessions of \(harness) use this one" }

    /// A sign-in's kind for people.
    public static func kind(_ kind: String) -> String {
        switch kind {
        case "setup-token": return "subscription token"
        case "access-token": return "workspace access token" // a ChatGPT workspace's at-… token for Codex
        default: return "API key"
        }
    }

    /// What to say of its expiry: "" while far off or unknown, "expires in
    /// 12 days" from 30 days before, "expires tomorrow", "expired — sign in
    /// again" (web `expiryWords`).
    public static func expiry(_ sg: SavedSignIn, now: Date = Date()) -> String {
        guard let e = sg.expiresAt else { return "" }
        let left = e.timeIntervalSince(now)
        if left <= 0 { return "expired — sign in again" }
        let days = Int((left / 86_400).rounded(.up))
        if days > 30 { return "" }
        return days == 1 ? "expires tomorrow" : "expires in \(days) days"
    }

    /// One fact of a sign-in's row; `tone`: "" | "warn" | "bad".
    public struct Fact: Sendable, Equatable, Hashable {
        public var text: String
        public var tone: String
    }

    /// The row's facts, each an element of its own (the web's meta): its
    /// kind, when it was saved, when it was last used, its expiry, a refusal.
    public static func facts(_ sg: SavedSignIn, now: Date = Date(), zone: TimeZone = .current) -> [Fact] {
        var out = [Fact(text: kind(sg.kind), tone: ""),
                   Fact(text: "saved \(SavedSignIns.dayWords(sg.createdAt, now: now, zone: zone))", tone: ""),
                   Fact(text: sg.lastUsedAt.map { "used \(SavedSignIns.dayWords($0, now: now, zone: zone))" } ?? "not used yet", tone: "")]
        let e = expiry(sg, now: now)
        if !e.isEmpty { out.append(Fact(text: e, tone: e.hasPrefix("expired") ? "bad" : "warn")) }
        let r = sg.refusedWords(now: now, zone: zone)
        if !r.isEmpty { out.append(Fact(text: r, tone: "bad")) }
        return out
    }

    /// It waits for the person — the "needs you" mark: refused or expired.
    public static func needsYou(_ sg: SavedSignIn, now: Date = Date()) -> Bool { !sg.serves(now: now) }

    /// A coding agent with none saved (the web's words).
    public static func none(_ h: SignInsList.Harness) -> String {
        if h.guided { return "None saved. Sign in once and xbind uses it for your \(h.name) sessions." }
        let keys = h.keys.map(\.label).joined(separator: ", or ")
        return "None saved. \(h.name) takes a pasted key (\(keys)); its own subscription login stays on the tile — \(h.login)."
    }

    /// "your Claude subscription token (claude setup-token), or Anthropic API key".
    public static func keyWords(_ h: SignInsList.Harness?) -> String {
        let labels = (h?.keys ?? []).map(\.label)
        return labels.isEmpty ? "the key" : "your \(labels.joined(separator: ", or "))"
    }

    public static func pasteLine(_ h: SignInsList.Harness?) -> String {
        "Paste \(keyWords(h)). It is sealed with the workspace vault and never shown again."
    }

    /// Remove's confirmation: what it does, first.
    public static func removeConfirm(_ sg: SavedSignIn, harness: String) -> String {
        "Coding agents running on it are ended. The \(kind(sg.kind)) itself stays valid at \(harness)'s provider until it expires or you revoke it there."
    }
    public static func removeTitle(_ sg: SavedSignIn) -> String { "Remove \(sg.name)?" }

    /// A refusal: xbind's words, then what to do about it (web `nextStep`).
    public static func refusal(status: Int, error: String) -> String {
        let said = error.isEmpty ? (status == 0 ? unreachable : "the request failed (\(status))") : error
        return [said, nextStep(status)].filter { !$0.isEmpty }.joined(separator: " ")
    }

    public static func nextStep(_ status: Int) -> String {
        switch status {
        case 429: return "Wait a minute, then start again."
        case 502: return "Start again; if it keeps failing, paste a key instead or sign in on the tile in a terminal."
        case 503: return "Ask a workspace admin to unseal the vault."
        case 504: return "Start again."
        default: return ""
        }
    }

    /// A guided sign-in's page is opened only where it is an https URL
    /// with a host (xbind pins it to the vendor's own hosts and path).
    public static func openable(_ url: String) -> URL? {
        guard let u = URL(string: url), u.scheme?.lowercased() == "https", let host = u.host, !host.isEmpty, u.user == nil else { return nil }
        return u
    }
}
