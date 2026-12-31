import Foundation

// The app's notification diagnostics (D394; plans/push-diagnostics.md): what
// the phone knows of its own push — the permission and its parts, Apple's
// token, the relay handle, the registration with each workspace — and what
// the workspace says (`GET /api/xbin/push/status`, D391), put together as one
// status line (the first thing that is wrong, with its fix), the test
// notification's answer (each phone's, in xbind's words), and the plain text
// "Copy diagnostics" hands over: never a whole token, key or handle. The app
// reads the system and sends the requests; everything decided is here.

/// UNNotificationSettings as the app reads them, Foundation only.
public struct PushPermission: Sendable, Equatable, Codable {
    public enum Status: String, Sendable, Codable { case notDetermined, denied, authorized, provisional, ephemeral }
    public enum Part: String, Sendable, Codable { case enabled, disabled, notSupported }
    /// How a banner stays: none, for a moment (banner), until dismissed (alert).
    public enum Style: String, Sendable, Codable { case none, banner, alert }

    public var status: Status
    public var lockScreen: Part
    public var notificationCenter: Part
    public var alert: Part
    public var alertStyle: Style
    public var sound: Part
    /// An important one may break through a Focus.
    public var timeSensitive: Part
    /// iOS keeps those that aren't time-sensitive for its scheduled summary.
    public var summary: Part

    public init(status: Status, lockScreen: Part = .enabled, notificationCenter: Part = .enabled, alert: Part = .enabled,
                alertStyle: Style = .banner, sound: Part = .enabled, timeSensitive: Part = .enabled, summary: Part = .disabled) {
        self.status = status
        self.lockScreen = lockScreen
        self.notificationCenter = notificationCenter
        self.alert = alert
        self.alertStyle = alertStyle
        self.sound = sound
        self.timeSensitive = timeSensitive
        self.summary = summary
    }

    /// Alerts stay in Notification Center: one missing there went for a
    /// reason (AlertLedger).
    public var keepsAlerts: Bool { allowed && notificationCenter == .enabled }

    /// The app may post (provisional and ephemeral ones quietly).
    public var allowed: Bool { status == .authorized || status == .provisional || status == .ephemeral }

    /// A notification shows somewhere: the lock screen, Notification Centre
    /// or a banner.
    public var shownSomewhere: Bool {
        lockScreen == .enabled || notificationCenter == .enabled || (alert == .enabled && alertStyle != .none)
    }

    /// What the Debug seam `-XbinPushPermission <status>` stands in for.
    public static func seam(_ raw: String) -> PushPermission? {
        guard let s = Status(rawValue: raw) else { return nil }
        let off = s == .denied || s == .notDetermined
        let part: Part = off ? .disabled : .enabled
        return PushPermission(status: s, lockScreen: part, notificationCenter: part, alert: part, alertStyle: off ? .none : .banner, sound: part)
    }
}

/// A step's last attempt: when, and its error (nil: it went through).
public struct PushStep: Sendable, Equatable, Codable {
    /// Seconds since 1970.
    public var at: Double
    public var error: String?

    public init(at: Double, error: String? = nil) {
        self.at = at
        self.error = error
    }

    public var ok: Bool { error == nil }
}

/// What the app keeps of its own push steps (no secret in it: when each
/// last ran and its error): Apple's token and, per app workspace, the relay
/// handle and the registration with the workspace.
public struct PushSteps: Sendable, Equatable, Codable {
    public struct Workspace: Sendable, Equatable, Codable {
        public var relay: PushStep?
        /// When the relay handle in use was made.
        public var handleAt: Double?
        public var xbind: PushStep?

        public init(relay: PushStep? = nil, handleAt: Double? = nil, xbind: PushStep? = nil) {
            self.relay = relay
            self.handleAt = handleAt
            self.xbind = xbind
        }
    }

    public var apns: PushStep?
    public var workspaces: [String: Workspace]

    public init(apns: PushStep? = nil, workspaces: [String: Workspace] = [:]) {
        self.apns = apns
        self.workspaces = workspaces
    }

    public subscript(ws: String) -> Workspace {
        get { workspaces[ws] ?? Workspace() }
        set { workspaces[ws] = newValue }
    }
}

/// A registration as `GET /devices/push` and `GET /push/status` report it
/// (`deviceView`; D391 adds the last try and its result).
public struct PushServerDevice: Sendable, Equatable {
    public var deviceId: String
    public var kinds: [String]
    public var created: Double?
    public var updated: Double?
    public var lastSent: Double?
    public var needsNewHandle: Bool
    public var relayError: String
    public var lastTry: Double?
    /// `ok` or a code of D391's table ("" none yet).
    public var lastResult: String
    public var lastWords: String
    public var sent: Int?
    public var failed: Int?
    /// Sealed with a secret of a hybrid exchange, too (`secretId`).
    public var secret: Bool

    public init(deviceId: String, kinds: [String] = [], created: Double? = nil, updated: Double? = nil, lastSent: Double? = nil,
                needsNewHandle: Bool = false, relayError: String = "", lastTry: Double? = nil, lastResult: String = "",
                lastWords: String = "", sent: Int? = nil, failed: Int? = nil, secret: Bool = false) {
        self.deviceId = deviceId
        self.kinds = kinds
        self.created = created
        self.updated = updated
        self.lastSent = lastSent
        self.needsNewHandle = needsNewHandle
        self.relayError = relayError
        self.lastTry = lastTry
        self.lastResult = lastResult
        self.lastWords = lastWords
        self.sent = sent
        self.failed = failed
        self.secret = secret
    }

    public init?(json: JSONValue) {
        guard let d = json["deviceId"]?.stringValue, !d.isEmpty else { return nil }
        func time(_ k: String) -> Double? { json[k]?.doubleValue.flatMap { $0 > 0 ? $0 : nil } }
        self.init(deviceId: d, kinds: (json["kinds"]?.arrayValue ?? []).compactMap(\.stringValue), created: time("created"),
                  updated: time("updated"), lastSent: time("lastSent"), needsNewHandle: json["needsNewHandle"]?.boolValue ?? false,
                  relayError: json["relayError"]?.stringValue ?? "", lastTry: time("lastTry"),
                  lastResult: json["lastResult"]?.stringValue ?? "", lastWords: json["lastWords"]?.stringValue ?? "",
                  sent: json["sent"]?.intValue.map(Int.init), failed: json["failed"]?.intValue.map(Int.init),
                  secret: !(json["secretId"]?.stringValue ?? "").isEmpty)
    }

    /// What its notifications are encrypted with.
    public var encryption: String { secret ? "ML-KEM-768 and X25519" : "X25519" }

    /// When it was last registered (xbind's `updated`, else `created`).
    public var registeredAt: Double? { updated ?? created }
}

/// One notification of the person's push log (`GET /push/status` → `log`,
/// D391): content-free — when, from, what kind, what came of it.
public struct PushLogEntry: Sendable, Equatable {
    public struct Device: Sendable, Equatable {
        public var deviceId: String
        public var result: String
        public var words: String
        public var at: Double?
    }

    public var id: String
    public var at: Double?
    public var row: String
    public var kind: String
    public var source: String
    /// The trail's `state`: pushed, none, failed, pending.
    public var state: String
    public var why: String
    /// xbind's sentence for it, shown as it is.
    public var words: String
    /// Once xbind told the phones to take it back: its sentence ("" not).
    public var clearedWords: String
    public var devices: [Device]

    public init?(json: JSONValue) {
        guard json.objectValue != nil else { return nil }
        let push = json["push"]
        id = json["id"]?.stringValue ?? ""
        at = json["at"]?.doubleValue
        row = json["row"]?.stringValue ?? ""
        kind = json["kind"]?.stringValue ?? ""
        source = json["source"]?.stringValue ?? ""
        state = push?["state"]?.stringValue ?? ""
        why = push?["why"]?.stringValue ?? ""
        words = push?["words"]?.stringValue ?? ""
        clearedWords = push?["cleared"]?["words"]?.stringValue ?? ""
        devices = (json["devices"]?.arrayValue ?? []).compactMap { d in
            guard let id = d["deviceId"]?.stringValue else { return nil }
            return Device(deviceId: id, result: d["result"]?.stringValue ?? "", words: d["words"]?.stringValue ?? "", at: d["at"]?.doubleValue)
        }
    }
}

/// What the workspace says about the person's push: `GET /push/status`
/// (D391), or — an xbind without it — `GET /devices/push`, which has no
/// words and no log.
public struct PushServerStatus: Sendable, Equatable {
    public var enabled: Bool
    /// `off` when push is off ("" otherwise).
    public var why: String
    /// xbind's sentence for the workspace's push ("" from an older xbind).
    public var words: String
    public var workspace: String
    /// The caller may turn push on.
    public var admin: Bool
    public var devices: [PushServerDevice]
    /// The newest first (`GET /push/status` only).
    public var log: [PushLogEntry]

    public init(enabled: Bool = false, why: String = "", words: String = "", workspace: String = "", admin: Bool = false,
                devices: [PushServerDevice] = [], log: [PushLogEntry] = []) {
        self.enabled = enabled
        self.why = why
        self.words = words
        self.workspace = workspace
        self.admin = admin
        self.devices = devices
        self.log = log
    }

    public init(json: JSONValue) {
        var list = (json["devices"]?.arrayValue ?? []).compactMap(PushServerDevice.init(json:))
        if list.isEmpty, let one = json["device"].flatMap(PushServerDevice.init(json:)) { list = [one] }
        self.init(enabled: json["enabled"]?.boolValue ?? false, why: json["why"]?.stringValue ?? "",
                  words: json["words"]?.stringValue ?? "", workspace: json["workspace"]?.stringValue ?? "",
                  admin: json["admin"]?.boolValue ?? false, devices: list,
                  log: (json["log"]?.arrayValue ?? []).compactMap(PushLogEntry.init(json:)))
    }

    public func device(_ id: String) -> PushServerDevice? { devices.first { $0.deviceId == id } }

    /// xbind's own route (D391).
    public static let route = "/api/xbin/push/status"

    /// An admin's Turn on: `PUT /api/xbin/push/config {}` — the relay and
    /// key already stored, or the default relay registered (200: the config;
    /// 409 where the environment sets it; 502 when the relay can't be reached).
    public static let turnOn = APIRequest.json("PUT", "/api/xbin/push/config", .object([:]))
}

/// What the status line is decided from: one workspace on this phone.
public struct PushHealthFacts: Sendable, Equatable {
    /// The app has a relay to register at (Info.plist or Settings).
    public var relaySet: Bool
    /// The system's answer (nil: not read yet).
    public var permission: PushPermission?
    /// Apple's token (hex), once given.
    public var token: String?
    /// The last ask for one, when it failed.
    public var apns: PushStep?
    /// A relay handle is kept for this workspace at today's relay.
    public var handle: Bool
    public var relay: PushStep?
    /// The workspace lists this phone's registration (nil: unknown, offline).
    public var registered: Bool?
    public var needsNewHandle: Bool
    public var xbind: PushStep?
    /// Push is on for the workspace (nil: unknown).
    public var enabled: Bool?
    /// xbind's sentence for the workspace's push ("" none: an older xbind).
    public var serverWords: String
    /// xbind's code for what is wrong there: `off`, `no-device`, `stale`, a
    /// later one ("" none, or an older xbind).
    public var serverWhy: String
    /// This phone's last result there (`ok` or a code; "" none) and its words.
    public var lastResult: String
    public var lastWords: String
    /// The person may turn push on there (`GET /push/status`'s `admin`).
    public var admin: Bool
    /// What the sentences call this device (the app's idiom).
    public var device: DeviceNoun

    public init(relaySet: Bool = true, permission: PushPermission? = nil, token: String? = nil, apns: PushStep? = nil,
                handle: Bool = false, relay: PushStep? = nil, registered: Bool? = nil, needsNewHandle: Bool = false,
                xbind: PushStep? = nil, enabled: Bool? = nil, serverWords: String = "", serverWhy: String = "", lastResult: String = "",
                lastWords: String = "", admin: Bool = false, device: DeviceNoun = .iPhone) {
        self.relaySet = relaySet
        self.permission = permission
        self.token = token
        self.apns = apns
        self.handle = handle
        self.relay = relay
        self.registered = registered
        self.needsNewHandle = needsNewHandle
        self.xbind = xbind
        self.enabled = enabled
        self.serverWords = serverWords
        self.serverWhy = serverWhy
        self.lastResult = lastResult
        self.lastWords = lastWords
        self.admin = admin
        self.device = device
    }

    /// This phone was ever registered for the workspace: a relay handle, a
    /// step at the relay or the workspace, or the workspace lists it.
    public var everRegistered: Bool { handle || relay != nil || xbind != nil || registered == true }
}

/// The Notifications section's status line (D394): the first thing that is
/// wrong, in the app's words where the phone knows it and xbind's where the
/// workspace does, with the fix the app can offer.
public struct PushStatusLine: Sendable, Equatable {
    public enum Code: String, Sendable {
        case noRelay, notAsked, notAllowed, shownNowhere, noToken, relay, workspace, off, on
    }

    public enum Fix: String, Sendable { case none, allow, openSettings, registerAgain, turnOn }

    public var code: Code
    public var words: String
    public var fix: Fix
    /// When the error it says was seen (nil: not an error of a step).
    public var at: Double?
    /// `on` only: the last notification's result when it didn't reach this
    /// phone (xbind's words; "" none).
    public var detail: String

    public init(_ code: Code, _ words: String, fix: Fix = .none, at: Double? = nil, detail: String = "") {
        self.code = code
        self.words = words
        self.fix = fix
        self.at = at
        self.detail = detail
    }

    public var ok: Bool { code == .on }

    public static func decide(_ f: PushHealthFacts) -> PushStatusLine {
        typealias W = PushDiagnosticsWords
        guard f.relaySet else { return PushStatusLine(.noRelay, W.noRelay) }
        if let p = f.permission {
            switch p.status {
            case .notDetermined: return PushStatusLine(.notAsked, W.notAsked(f.device), fix: .allow)
            case .denied: return PushStatusLine(.notAllowed, W.notAllowed(f.device), fix: .openSettings)
            default: if !p.shownSomewhere { return PushStatusLine(.shownNowhere, W.shownNowhere(f.device), fix: .openSettings) }
            }
        }
        if f.token == nil {
            return PushStatusLine(.noToken, W.noToken(f.apns?.error), fix: .registerAgain, at: f.apns?.error == nil ? nil : f.apns?.at)
        }
        if let r = f.relay, let e = r.error { return PushStatusLine(.relay, W.notAtRelay(e), fix: .registerAgain, at: r.at) }
        // (a handle is kept only once the workspace took it: a refusal there leaves none)
        if let x = f.xbind, let e = x.error { return PushStatusLine(.workspace, W.notWithWorkspace(e), fix: .registerAgain, at: x.at) }
        if !f.handle { return PushStatusLine(.relay, W.notAtRelay(nil), fix: .registerAgain) }
        if f.needsNewHandle { return PushStatusLine(.workspace, W.notWithWorkspace(W.needsNewHandle), fix: .registerAgain) }
        if f.registered == false { return PushStatusLine(.workspace, W.notWithWorkspace(nil), fix: .registerAgain) }
        if f.enabled == false || f.serverWhy == "off" {
            // an admin turns it on from here (PUT /push/config {}); xbind says `admin` false where the environment sets it
            return PushStatusLine(.off, f.serverWords.isEmpty ? W.offFallback : f.serverWords, fix: f.admin ? .turnOn : .none)
        }
        // what the workspace knows and the phone doesn't (`no-device`, `stale`, a later code): its words
        if !f.serverWhy.isEmpty, !f.serverWords.isEmpty { return PushStatusLine(.workspace, f.serverWords, fix: .registerAgain) }
        return PushStatusLine(.on, W.on(f.device), detail: PushResult.failed(f.lastResult) ? (f.lastWords.isEmpty ? f.lastResult : f.lastWords) : "")
    }

    /// The line the notification inbox shows at its top (nil: none) — the
    /// status line whenever it isn't On, but never for a new install: a
    /// phone never asked for permission and never registered there isn't
    /// failing, it hasn't started (the system's `notDetermined` and none of
    /// ``PushHealthFacts/everRegistered``). Nor for a build without a relay:
    /// push is off in it by configuration, not by a fault.
    public static func inbox(_ f: PushHealthFacts) -> PushStatusLine? {
        let line = decide(f)
        switch line.code {
        case .on, .noRelay: return nil
        default:
            if f.permission?.status == .notDetermined, !f.everRegistered { return nil }
            return line
        }
    }
}

/// A trail's or a phone's result code (D391; xbind may add codes: their
/// words are shown as they come, whatever the code).
public enum PushResult {
    /// Still on its way: no answer yet (`pending`), held for its turn's end (`turn`).
    public static func waiting(_ code: String) -> Bool { code == "pending" || code == "turn" }

    /// It didn't reach the phone (a code other than ok, none, a wait, or
    /// `resolved`: handled before anything was due).
    public static func failed(_ code: String) -> Bool { !code.isEmpty && code != "ok" && code != "resolved" && !waiting(code) }
}

/// `POST /push/test`'s answer as the app says it (D391): a 202 with each
/// phone's answer (`results[].words`, verbatim) — an older xbind's 202 has
/// only the count —, or a refusal whose words follow its `code`.
public struct PushTestAnswer: Sendable, Equatable {
    public struct Phone: Sendable, Equatable {
        public var deviceId: String
        /// `ok` or a code of D391's table.
        public var result: String
        public var words: String

        public init(deviceId: String, result: String, words: String) {
            self.deviceId = deviceId
            self.result = result
            self.words = words
        }

        public var ok: Bool { result == "ok" }
        /// No answer within the bound: it may still arrive.
        public var waiting: Bool { PushResult.waiting(result) }
    }

    /// The answer as a whole ("" when the phones' answers say it all).
    public var words: String
    public var phones: [Phone]
    /// Accepted (202).
    public var sent: Bool

    public init(words: String, phones: [Phone] = [], sent: Bool) {
        self.words = words
        self.phones = phones
        self.sent = sent
    }

    /// From the route's status and body; `error` is what the app says of a
    /// status it has no words for (the transport's, or the body's error).
    /// A 409 has a `code` (`off`, `no-device`, `stale`) and no words: the
    /// status sentence the app holds for that code (`held`: `GET
    /// /push/status`'s `words` when its `why` is that code), else the
    /// refusal's `error`.
    public static func from(status: Int, json: JSONValue?, error: String, held: (String) -> String? = { _ in nil }) -> PushTestAnswer {
        let words = json?["words"]?.stringValue ?? ""
        switch status {
        case 202:
            let phones = (json?["results"]?.arrayValue ?? []).compactMap { r -> Phone? in
                guard let d = r["deviceId"]?.stringValue else { return nil }
                return Phone(deviceId: d, result: r["result"]?.stringValue ?? "", words: r["words"]?.stringValue ?? "")
            }
            if phones.isEmpty && words.isEmpty { return PushTestAnswer(words: PushDiagnosticsWords.testSentOld, sent: true) }
            return PushTestAnswer(words: phones.isEmpty ? words : "", phones: phones, sent: true)
        case 409:
            if !words.isEmpty { return PushTestAnswer(words: words, sent: false) }
            if let c = json?["code"]?.stringValue, !c.isEmpty {
                if let w = held(c), !w.isEmpty { return PushTestAnswer(words: w, sent: false) }
                if let e = json?["error"]?.stringValue, !e.isEmpty { return PushTestAnswer(words: e, sent: false) }
            }
            // an older xbind's 409 (no code): the app's words, as before
            return PushTestAnswer(words: PushDiagnosticsWords.testRefusedOld, sent: false)
        case 429:
            return PushTestAnswer(words: words.isEmpty ? PushDiagnosticsWords.testTooMany : words, sent: false)
        default:
            return PushTestAnswer(words: words.isEmpty ? error : words, sent: false)
        }
    }
}

/// The diagnostics' words — short and plain; two facts are two elements,
/// never one string with a separator.
public enum PushDiagnosticsWords {
    public static let noRelay = "No notification relay is set in this app."
    public static func notAsked(_ d: DeviceNoun) -> String { "Not asked on this \(d.name) yet." }
    public static func notAllowed(_ d: DeviceNoun) -> String { "Not allowed on this \(d.name)." }
    public static func shownNowhere(_ d: DeviceNoun) -> String { "Allowed, but shown nowhere on this \(d.name)." }
    public static func noToken(_ e: String?) -> String { e.map { "No token from Apple: \($0)" } ?? "No token from Apple yet." }
    public static func notAtRelay(_ e: String?) -> String { e.map { "Not registered at the relay: \($0)" } ?? "Not registered at the relay yet." }
    public static func notWithWorkspace(_ e: String?) -> String {
        e.map { "Not registered with this workspace: \($0)" } ?? "Not registered with this workspace yet."
    }
    public static let needsNewHandle = "it needs a new relay handle."
    /// An older xbind's `enabled: false` (it says no words of its own).
    public static let offFallback = "Phone notifications are off for this workspace."
    public static func on(_ d: DeviceNoun) -> String { "On for this \(d.name)" }
    /// Diagnostics' section, a test answer's own row: "This iPhone".
    public static func thisDevice(_ d: DeviceNoun) -> String { "This \(d.name)" }

    public static let allow = "Allow notifications"
    public static let openSettings = "Open Settings"
    public static let registerAgain = "Register again"
    public static let turnOn = "Turn on"
    public static let sendTest = "Send a test notification"
    public static let diagnostics = "Diagnostics"
    public static let copy = "Copy diagnostics"

    public static func fix(_ f: PushStatusLine.Fix) -> String {
        switch f {
        case .none: return ""
        case .allow: return allow
        case .openSettings: return openSettings
        case .registerAgain: return registerAgain
        case .turnOn: return turnOn
        }
    }

    // the test (an older xbind's answers: the app's words, as before)
    public static let testSentOld = "Sent — it should arrive in a few seconds."
    public static let testRefusedOld = "Push isn't on for this workspace yet (an admin turns it on), or this device isn't registered."
    public static let testTooMany = "Too many test pushes — wait a minute."

    // the permission's parts
    public static func status(_ s: PushPermission.Status) -> String {
        switch s {
        case .notDetermined: return "Not asked yet"
        case .denied: return "Not allowed"
        case .authorized: return "Allowed"
        case .provisional: return "Allowed quietly"
        case .ephemeral: return "Allowed for now"
        }
    }

    public static func part(_ p: PushPermission.Part, _ d: DeviceNoun) -> String {
        switch p {
        case .enabled: return "On"
        case .disabled: return "Off"
        case .notSupported: return "Not on this \(d.name)"
        }
    }

    public static func banners(_ p: PushPermission, _ d: DeviceNoun) -> String {
        guard p.alert == .enabled else { return part(p.alert, d) }
        switch p.alertStyle {
        case .none: return "Off"
        case .banner: return "On"
        case .alert: return "On, until dismissed"
        }
    }

    /// Apple's token: yes with its first 8 characters.
    public static func token(_ hex: String?, error: String?) -> String {
        if let hex, !hex.isEmpty { return "Yes, \(short(hex))" }
        return error ?? "None yet"
    }

    public static func environment(production: Bool) -> String { production ? "Production" : "Development" }

    /// A key, token or handle: its first 8 characters at most.
    public static func short(_ s: String) -> String { s.count > 8 ? String(s.prefix(8)) + "…" : s }

    public static func yesNo(_ b: Bool) -> String { b ? "Yes" : "No" }

    /// A notification's kind, said.
    public static func kind(_ k: String) -> String {
        if k.isEmpty { return "Unknown kind" }
        switch PushPayload.Kind(k) {
        case .agentPermission: return "Agent permission"
        case .agentQuestion: return "Agent question"
        case .agentTurn: return "Agent turn"
        case .tile: return "Tile"
        case .account: return "Account"
        case .test: return "Test"
        case .other(let raw): return raw
        }
    }

    /// A result code of D391's table that came with no words.
    public static func result(_ code: String) -> String { code == "ok" ? "Delivered" : code }
}

/// The text "Copy diagnostics" hands over: what the screen shows, plain,
/// UTC times, and nothing secret — a token or handle as its first 8
/// characters, every line scrubbed as the tunnel's log is (TunnelLog.redact).
public enum PushDiagnosticsReport {
    public struct Input: Sendable {
        public var app: String
        public var workspace: String
        public var line: PushStatusLine
        public var permission: PushPermission?
        public var token: String?
        public var apns: PushStep?
        public var production: Bool
        public var relayHost: String
        public var handle: String?
        public var steps: PushSteps.Workspace
        public var device: PushServerDevice?
        public var registered: Bool?
        public var received: [PushReceivedRow]
        public var log: [PushLogEntry]?
        /// Put away on this phone, the workspace not told yet.
        public var untold: Int
        /// What the copy calls this device.
        public var noun: DeviceNoun

        public init(app: String, workspace: String, line: PushStatusLine, permission: PushPermission?, token: String?, apns: PushStep?,
                    production: Bool, relayHost: String, handle: String?, steps: PushSteps.Workspace, device: PushServerDevice?,
                    registered: Bool?, received: [PushReceivedRow], log: [PushLogEntry]?, untold: Int = 0, noun: DeviceNoun) {
            self.app = app
            self.workspace = workspace
            self.line = line
            self.permission = permission
            self.token = token
            self.apns = apns
            self.production = production
            self.relayHost = relayHost
            self.handle = handle
            self.steps = steps
            self.device = device
            self.registered = registered
            self.received = received
            self.log = log
            self.untold = untold
            self.noun = noun
        }
    }

    public static func text(_ i: Input) -> String {
        typealias W = PushDiagnosticsWords
        func t(_ s: Double?) -> String { s.map { TunnelLog.timestamp(Date(timeIntervalSince1970: $0)) } ?? "never" }
        func step(_ s: PushStep?) -> String {
            guard let s else { return "not tried" }
            return s.error.map { "failed \(t(s.at)): \($0)" } ?? "ok \(t(s.at))"
        }
        var out = ["xbin \(i.app)", "Workspace: \(i.workspace)", "Status: \(i.line.words)"]
        if !i.line.detail.isEmpty { out.append("Last result: \(i.line.detail)") }
        out += ["", W.thisDevice(i.noun)]
        if let p = i.permission {
            out += ["  Permission: \(W.status(p.status))", "  Lock screen: \(W.part(p.lockScreen, i.noun))",
                    "  Notification Centre: \(W.part(p.notificationCenter, i.noun))", "  Banners: \(W.banners(p, i.noun))",
                    "  Sounds: \(W.part(p.sound, i.noun))", "  Through a Focus: \(W.part(p.timeSensitive, i.noun))",
                    "  Scheduled Summary: \(W.part(p.summary, i.noun))"]
        } else {
            out.append("  Permission: not read yet")
        }
        out += ["  Apple's token: \(W.token(i.token, error: i.apns?.error))", "  Apple's token, last ask: \(step(i.apns))",
                "  Environment: \(W.environment(production: i.production))", "  Relay: \(i.relayHost.isEmpty ? "none" : i.relayHost)",
                "  Relay handle: \(i.handle.map { "\(W.short($0)) made \(t(i.steps.handleAt))" } ?? "none")",
                "  Relay, last step: \(step(i.steps.relay))", "", "This workspace",
                "  Registered: \(i.registered.map { $0 ? "yes, \(t(i.device?.registeredAt))" : "no" } ?? "unknown")",
                "  Registration, last step: \(step(i.steps.xbind))"]
        if let d = i.device {
            out += ["  Kinds: \(d.kinds.isEmpty ? "all" : d.kinds.joined(separator: ", "))", "  Encryption: \(d.encryption)",
                    "  Needs a new handle: \(W.yesNo(d.needsNewHandle))",
                    "  Last sent: \(t(d.lastSent))",
                    "  Last result: \(d.lastResult.isEmpty ? "none" : d.lastResult)\(d.lastWords.isEmpty ? "" : ": \(d.lastWords)")"]
        }
        if i.untold > 0 { out.append("  Dismissed here, the workspace not told yet: \(i.untold)") }
        out += ["", "Received (\(i.received.count))"]
        out += i.received.map { r in
            "  \(t(r.at)) \(W.kind(r.kind)): \(r.words(i.noun))\(r.row.isEmpty ? "" : " [\(r.row)]")"
                + r.pictureWords.map { ". " + $0 }.joined()
        }
        if let log = i.log {
            out += ["", "The workspace's record (\(log.count))"]
            out += log.map { e in
                "  \(t(e.at)) \(e.source.isEmpty ? "-" : e.source) \(e.kind): \(e.words.isEmpty ? e.state : e.words)"
                    + (e.clearedWords.isEmpty ? "" : " \(e.clearedWords)")
            }
        }
        return out.map(TunnelLog.redact).joined(separator: "\n") + "\n"
    }
}
