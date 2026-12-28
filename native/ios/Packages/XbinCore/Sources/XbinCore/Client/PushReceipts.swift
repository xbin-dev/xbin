import Foundation

// What this phone did with the notifications it got (D394): the Notification
// Service Extension and the app each keep a ring of what they handled — the
// extension: shown (with which picture, D438), or shown as the relay's "New
// activity" because it could not be opened, and why; the app: no banner
// because the person was looking at it, taken back because it ended, opened,
// put away here — in the Keychain group they share (Shared/PushReceived.swift; the app has no app group).
// Content-free: the notification's identifier, its row's id, its kind, the
// app's workspace id, when, and a code. Never a title or a body.

/// One thing that happened to one notification.
public struct PushReceipt: Sendable, Equatable, Codable {
    public enum Outcome: String, Sendable, Codable {
        /// Drawn with its own text (the extension, or Debug's in-app draw).
        case shown
        /// Left as the relay's "New activity": it could not be opened (`reason`).
        case unopened
        /// No banner: the person was at the very place it is about.
        case here
        /// Taken back: it ended (`reason`: ``InboxTaken``).
        case removed
        /// Tapped, or opened with Open or Review….
        case opened
        /// Put away by the person on this phone (`reason` `app`: in the app's list).
        case dismissed
    }

    /// ``Outcome/dismissed``'s reason for the app's own Dismiss.
    public static let inApp = "app"

    /// The notification's identifier (the system's; Debug's in-app draw
    /// keeps the original's).
    public var id: String
    /// Its inbox row ("" none).
    public var row: String
    /// Its kind ("" unknown: it could not be opened).
    public var kind: String
    /// The app's workspace id ("" unknown).
    public var workspace: String
    /// Seconds since 1970.
    public var at: Double
    public var outcome: Outcome
    /// `unopened`'s code (``PushUnopened``), `removed`'s (``InboxTaken``), `dismissed`'s.
    public var reason: String
    /// What it was drawn with (``NoticePictureOutcome``'s code; "" not said).
    public var picture: String

    public init(id: String, row: String = "", kind: String = "", workspace: String = "", at: Double, outcome: Outcome, reason: String = "",
                picture: String = "") {
        self.id = Self.clip(Self.original(id), 64)
        self.row = Self.clip(row, 64)
        self.kind = Self.clip(kind, 64)
        self.workspace = Self.clip(workspace, 40)
        self.at = at
        self.outcome = outcome
        self.reason = Self.clip(reason, 16)
        self.picture = Self.clip(picture, 16)
    }

    enum CodingKeys: String, CodingKey { case id = "i", row = "r", kind = "k", workspace = "w", at = "t", outcome = "o", reason = "x", picture = "p" }

    public init(from decoder: Decoder) throws {
        let c = try decoder.container(keyedBy: CodingKeys.self)
        self.init(id: try c.decode(String.self, forKey: .id), row: try c.decodeIfPresent(String.self, forKey: .row) ?? "",
                  kind: try c.decodeIfPresent(String.self, forKey: .kind) ?? "",
                  workspace: try c.decodeIfPresent(String.self, forKey: .workspace) ?? "", at: try c.decode(Double.self, forKey: .at),
                  outcome: try c.decode(Outcome.self, forKey: .outcome), reason: try c.decodeIfPresent(String.self, forKey: .reason) ?? "",
                  picture: try c.decodeIfPresent(String.self, forKey: .picture) ?? "")
    }

    public func encode(to encoder: Encoder) throws {
        var c = encoder.container(keyedBy: CodingKeys.self)
        try c.encode(id, forKey: .id)
        if !row.isEmpty { try c.encode(row, forKey: .row) }
        if !kind.isEmpty { try c.encode(kind, forKey: .kind) }
        if !workspace.isEmpty { try c.encode(workspace, forKey: .workspace) }
        try c.encode(at.rounded(), forKey: .at)
        try c.encode(outcome, forKey: .outcome)
        if !reason.isEmpty { try c.encode(reason, forKey: .reason) }
        if !picture.isEmpty { try c.encode(picture, forKey: .picture) }
    }

    /// Debug's in-app draw (`-XbinDrawPushInApp`) posts the push it opened
    /// as `drawn.<the push's identifier>`: one notification, one record.
    public static let drawnPrefix = "drawn."

    static func original(_ id: String) -> String { id.hasPrefix(drawnPrefix) ? String(id.dropFirst(drawnPrefix.count)) : id }

    static func clip(_ s: String, _ n: Int) -> String { s.count > n ? String(s.prefix(n)) : s }
}

/// Why a push stayed "New activity" (the extension's, and Debug's in-app
/// draw's, reading of it — native/spec/push.md §4 steps 1–3).
public enum PushUnopened: String, Sendable, CaseIterable {
    /// No sealed part (`xbin`) in it.
    case none
    /// A sealed part of no known version or size.
    case envelope
    /// The phone has not been unlocked since it started: the keys can't be read yet.
    case locked
    /// No workspace key on this phone.
    case noKeys = "no-keys"
    /// None of this phone's workspace keys opens it.
    case noKey = "no-key"
    /// Opened, but what it carried can't be read.
    case payload
    /// Opened, but it names another workspace than the key's.
    case workspace

    /// Its words, the device named as the app's idiom says (`d`).
    public func words(_ d: DeviceNoun) -> String {
        switch self {
        case .none: return "it carried nothing sealed"
        case .envelope: return "its sealed part is damaged"
        case .locked: return "the \(d.name) wasn't unlocked since it started"
        case .noKeys: return "this \(d.name) holds no workspace key"
        case .noKey: return "no key on this \(d.name) opens it"
        case .payload: return "what it carried can't be read"
        case .workspace: return "it named another workspace"
        }
    }
}

/// One writer's ring: the newest ``capacity`` receipts, oldest first, kept
/// as compact JSON (about 170 bytes each: a Keychain item under 10 KB).
public struct PushReceiptLog: Sendable, Equatable {
    public static let capacity = 50

    public private(set) var entries: [PushReceipt]

    public init(_ entries: [PushReceipt] = []) {
        self.entries = Array(entries.suffix(Self.capacity))
    }

    /// From what was stored: anything unreadable is an empty ring.
    public init(data: Data?) {
        guard let data, let e = try? JSONDecoder().decode([PushReceipt].self, from: data) else { self.init(); return }
        self.init(e)
    }

    public mutating func add(_ r: PushReceipt) {
        // (the extension says a notification twice: as it is opened, and with the picture it got: one entry)
        if let last = entries.last, last.id == r.id, last.outcome == r.outcome { entries.removeLast() }
        entries.append(r)
        if entries.count > Self.capacity { entries.removeFirst(entries.count - Self.capacity) }
    }

    public mutating func add(_ rs: [PushReceipt]) { for r in rs { add(r) } }

    public var data: Data { (try? JSONEncoder().encode(entries)) ?? Data("[]".utf8) }

    /// Every writer's receipts together, oldest first (by time; a writer's
    /// own order breaks ties).
    public static func merged(_ logs: [PushReceiptLog]) -> [PushReceipt] {
        logs.enumerated().flatMap { li, l in l.entries.enumerated().map { (r: $0.element, k: (li, $0.offset)) } }
            .sorted { $0.r.at != $1.r.at ? $0.r.at < $1.r.at : ($0.k.0, $0.k.1) < ($1.k.0, $1.k.1) }
            .map(\.r)
    }
}

/// The Diagnostics screen's Received rows: one per notification, the newest
/// first, at most 50 — when it came, its kind, and what came of it last.
public struct PushReceivedRow: Sendable, Equatable, Identifiable {
    public var id: String
    public var row: String
    public var kind: String
    public var workspace: String
    /// When it came (its first receipt).
    public var at: Double
    public var outcome: PushReceipt.Outcome
    public var reason: String
    /// ``NoticePictureOutcome``'s code ("" not said).
    public var picture: String

    public init(id: String, row: String, kind: String, workspace: String, at: Double, outcome: PushReceipt.Outcome, reason: String, picture: String = "") {
        self.id = id
        self.row = row
        self.kind = kind
        self.workspace = workspace
        self.at = at
        self.outcome = outcome
        self.reason = reason
        self.picture = picture
    }

    /// Its picture's facts, each an element of its own ([] nothing to say).
    public var pictureWords: [String] { NoticePictureOutcome(code: picture)?.words ?? [] }

    /// What came of it, said (the device named as `d`).
    public func words(_ d: DeviceNoun) -> String { Self.words(outcome, reason: reason, d) }

    public static func words(_ o: PushReceipt.Outcome, reason: String, _ d: DeviceNoun) -> String {
        switch o {
        case .shown: return "Shown"
        case .unopened:
            let why = PushUnopened(rawValue: reason)?.words(d) ?? reason
            return why.isEmpty ? "Shown as New activity" : "Shown as New activity: \(why)"
        case .here: return "No banner: you were looking at it"
        case .removed:
            switch InboxTaken(rawValue: reason) {
            case .done?: return "Taken back: it was done"
            case .expired?: return "Taken back: its time was over"
            case .dismissed?: return "Taken back: dismissed on another device"
            case .read?, nil: return "Taken back: read elsewhere"
            case .cleared?: return "Taken back: it had ended"
            }
        case .opened: return "Opened"
        case .dismissed: return reason == PushReceipt.inApp ? "Dismissed in the app" : "Dismissed on this \(d.name)"
        }
    }

    /// The rows of `receipts` (oldest first, as ``PushReceiptLog/merged(_:)``
    /// gives them) about `workspace` — and those no workspace is known for
    /// (a push that could not be opened names none); nil: every workspace.
    public static func rows(_ receipts: [PushReceipt], workspace: String? = nil, limit: Int = PushReceiptLog.capacity) -> [PushReceivedRow] {
        var order: [String] = []
        var byID: [String: PushReceivedRow] = [:]
        for r in receipts {
            if var cur = byID[r.id] {
                cur.outcome = r.outcome
                cur.reason = r.reason
                if cur.row.isEmpty { cur.row = r.row }
                if cur.kind.isEmpty { cur.kind = r.kind }
                if cur.workspace.isEmpty { cur.workspace = r.workspace }
                if !r.picture.isEmpty { cur.picture = r.picture }
                byID[r.id] = cur
            } else {
                order.append(r.id)
                byID[r.id] = PushReceivedRow(id: r.id, row: r.row, kind: r.kind, workspace: r.workspace, at: r.at, outcome: r.outcome, reason: r.reason,
                                             picture: r.picture)
            }
        }
        let all = order.compactMap { byID[$0] }.filter { workspace == nil || $0.workspace.isEmpty || $0.workspace == workspace }
        return Array(all.sorted { $0.at > $1.at }.prefix(limit))
    }
}

extension PushOpener {
    /// What ``open(_:candidates:open:)`` found, and why nothing when nothing
    /// (D394): no keys, none that opens it, a payload that can't be read, or
    /// one that names another workspace — the first that fits, in that
    /// order of finding.
    public enum Outcome: Sendable, Equatable {
        case opened(Opened)
        case unopened(PushUnopened)

        public var opened: Opened? {
            if case .opened(let o) = self { return o }
            return nil
        }
    }

    public static func openReporting(_ env: PushEnvelope, candidates: [(appWorkspace: String, pushWorkspace: String?)],
                                     open: (String) -> Data?) -> Outcome {
        guard !candidates.isEmpty else { return .unopened(.noKeys) }
        var unreadable = false, otherWorkspace = false
        for c in candidates {
            guard let plain = open(c.appWorkspace) else { continue }
            guard let p = PushPayload(plaintext: plain) else { unreadable = true; continue }
            if let expected = c.pushWorkspace, !expected.isEmpty, expected != p.ws { otherWorkspace = true; continue }
            return .opened(Opened(appWorkspace: c.appWorkspace, payload: p))
        }
        return .unopened(otherWorkspace ? .workspace : unreadable ? .payload : .noKey)
    }
}
