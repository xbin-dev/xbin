import Foundation

// A coding agent's device-code sign-in on a session (Codex's "Sign in with
// ChatGPT"; docs/agent-signins.md → "Codex: sign in with ChatGPT"). The
// session's adapter signs its CLI in; xbind hands the page and the one-time
// code to the person who asked, in the answer to their own request alone
// (POST /term/sessions/{id}/signin/device) — never an event, the history,
// another viewer. A port of web/agent-signin-device.js: its words, its
// allow-list (a page is a link only when it is the provider's own, exactly)
// and its code reader — DeviceSignInWordsTests holds the two to the same
// vectors (device-words.json). Draw the page and the code from
// ``DeviceState`` alone: never from a model's text, a tile's page or a
// tool's output.

/// The provider's device sign-in (GET /agent/providers `device`; the status's
/// `login.device` while this session can run it).
public struct DeviceSignin: Sendable, Equatable {
    public var method: String
    /// The button: "Sign in with ChatGPT".
    public var label: String
    /// The provider's own device page, exactly.
    public var page: String
    /// Seconds a code lives.
    public var ttl: Int
    /// The CLI's own warning, said beside the code.
    public var warn: String
    /// What to say when the provider refuses device codes.
    public var enable: String

    public init?(json: JSONValue?) {
        guard let m = json?["method"]?.stringValue, !m.isEmpty else { return nil }
        method = m
        label = json?["label"]?.stringValue ?? ""
        page = json?["page"]?.stringValue ?? ""
        ttl = Int(json?["ttl"]?.intValue ?? 0)
        warn = json?["warn"]?.stringValue ?? ""
        enable = json?["enable"]?.stringValue ?? ""
    }

    public init(method: String, label: String, page: String, ttl: Int, warn: String = "", enable: String = "") {
        self.method = method; self.label = label; self.page = page; self.ttl = ttl; self.warn = warn; self.enable = enable
    }
}

/// The sign-in as its person sees it (the route's answer).
public struct DeviceState: Sendable, Equatable {
    /// none | waiting | done | failed
    public var state: String
    public var url: String
    public var code: String
    public var message: String
    /// xbind says the page is the provider's own.
    public var link: Bool
    /// When the code stops working.
    public var until: Date?
    public var error: String
    /// The provider has device codes switched off (``DeviceSignin/enable`` says what to do).
    public var refused: Bool

    public init(json: JSONValue?) {
        state = json?["state"]?.stringValue ?? "none"
        let d = json?["device"]
        url = d?["url"]?.stringValue ?? ""
        message = d?["message"]?.stringValue ?? ""
        code = d?["code"]?.stringValue ?? DeviceSignInWords.codeOf(message)
        link = d?["link"]?.boolValue == true
        until = (json?["until"]?.doubleValue).map { Date(timeIntervalSince1970: $0 / 1000) }
        error = json?["error"]?.stringValue ?? ""
        refused = json?["refused"]?.boolValue == true
    }

    /// The page is drawn as a link: xbind says so AND it is the catalog's page, exactly.
    public func isLink(_ device: DeviceSignin?) -> Bool { link && DeviceSignInWords.isPage(device, url) }
}

extension DelegateRoute {
    /// Start (or, the person's own under way, get again) a session's device-code sign-in.
    public static func deviceSignin(session: String) -> APIRequest {
        APIRequest("POST", "/api/xbin/term/sessions/" + URLComponent.encode(session) + "/signin/device")
    }
    /// Read it (a reload, the outcome).
    public static func deviceSigninState(session: String) -> APIRequest {
        APIRequest("GET", "/api/xbin/term/sessions/" + URLComponent.encode(session) + "/signin/device")
    }
    /// Cancel it (the adapter cancels its login).
    public static func deviceSigninCancel(session: String) -> APIRequest {
        APIRequest("DELETE", "/api/xbin/term/sessions/" + URLComponent.encode(session) + "/signin/device")
    }
}

/// web/agent-signin-device.js `DEVICE`, `devicePage`, `deviceCodeOf`.
public enum DeviceSignInWords {
    public static func whereWords(_ name: String) -> String {
        "\(name) signs in in your home on this workspace: your sessions on your own tiles and on the tiles you trust share the login, and xbind keeps no copy."
    }
    public static func starting(_ name: String) -> String { "Starting \(name)'s sign-in…" }
    public static let waiting = "Open the sign-in page, sign in, and enter the code there. This card finishes by itself."
    public static let open = "Open sign-in page"
    public static let copyLink = "Copy link"
    public static let copyCode = "Copy code"
    public static let copied = "Copied"
    public static let codeLabel = "One-time code"
    public static func lifetime(_ ttl: Int?) -> String {
        let s = Double((ttl ?? 0) > 0 ? ttl! : 900)
        return "The code works for \(max(1, Int((s / 60).rounded(.toNearestOrAwayFromZero)))) minutes."
    }
    public static func notRecognised(_ page: String) -> String {
        let shown = page.hasPrefix("https://") ? String(page.dropFirst(8)) : page
        return "xbin doesn't recognise this address: it isn't the provider's own sign-in page (\(shown)). Don't open it or enter the code there."
    }
    public static func done(_ name: String) -> String {
        "Signed in to \(name). The login is in your home: your sessions on your own tiles and on the tiles you trust use it."
    }
    public static func failed(_ why: String) -> String { why.isEmpty ? "The sign-in didn't finish." : "The sign-in didn't finish: \(why)" }
    public static let cancelled = "The sign-in was cancelled."

    /// The provider's own device page, exactly (https, no user part, port, query or fragment).
    public static func isPage(_ device: DeviceSignin?, _ raw: String) -> Bool {
        guard let page = device?.page, !page.isEmpty, raw == page, let u = URLComponents(string: page) else { return false }
        return u.scheme == "https" && u.user == nil && u.password == nil && u.port == nil && u.query == nil && u.fragment == nil
    }

    /// The code after the adapter's last colon, when it is one ("" otherwise).
    public static func codeOf(_ message: String) -> String {
        guard let i = message.lastIndex(of: ":") else { return "" }
        let code = message[message.index(after: i)...].trimmingCharacters(in: .whitespacesAndNewlines)
        guard (4...24).contains(code.count) else { return "" }
        let ok = code.unicodeScalars.allSatisfy { $0.isASCII && (CharacterSet.alphanumerics.contains($0) || $0 == "-") }
        return ok ? code : ""
    }

    /// Settings' word on a CLI's own login in the person's home (agent-signin-own.js `ownWords`).
    public static func ownText(_ own: SignInsList.OwnLogin) -> String {
        own.via == "chatgpt" ? "ChatGPT, signed in in your home" : "Signed in in your home"
    }
    /// The line beside it, what it is and where it is used (`ownWords().title`).
    public static func ownTitle(_ own: SignInsList.OwnLogin, name: String) -> String {
        "\(name)'s own login in your home on this workspace: your sessions on your own tiles and on the tiles you trust use it.\(own.wins ? " It comes before a saved sign-in there." : "")"
    }
    /// Its Sign out, run for the person; where the app can't run it, the words
    /// that say how.
    public static let signOut = "Sign out"
    public static func signOutByHand(_ line: String) -> String { "Sign out with `\(line)` in a terminal on one of your tiles." }
    /// Who can have a ChatGPT workspace access token (Codex's `access-token`
    /// kind), said where one is pasted (web/agent-signins.js ACCESS_TOKEN_WHO).
    public static let accessTokenWho = "An at-… token is a ChatGPT workspace access token, for ChatGPT Business and Enterprise: a member makes one on the workspace admin console's Access tokens page, once the workspace's owner allows them; it lasts as long as the owner's policy says. A Plus or Pro account signs in with ChatGPT instead."
}
