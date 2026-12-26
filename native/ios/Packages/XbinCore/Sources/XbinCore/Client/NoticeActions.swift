import Foundation

// A tile's buttons on its notification (D423; native/spec/push.md §2.3,
// docs/protocol/notifications.md §Buttons): how a row and a push carry them,
// the category iOS takes them from, what a press sends, and what is said of
// it. What a button does is xbind's alone: nothing here knows a path or a
// body. Foundation only, tested on Linux; the extension and the app
// (Shared/NoticeCategories.swift, App/Push/NoticeActions.swift,
// App/Shell/InboxActs.swift) are glue around it.

/// A button of a tile's notification.
public struct NoticeAction: Sendable, Hashable {
    /// It takes the person's words first.
    public struct Input: Sendable, Hashable {
        public var placeholder: String
        /// The button that sends them.
        public var button: String

        public init(placeholder: String = "", button: String = "") {
            self.placeholder = placeholder
            self.button = button.isEmpty ? "Send" : button
        }
    }

    public var id: String
    public var label: String
    /// An icon's name of the native vocabulary ("" none).
    public var icon: String
    public var destructive: Bool
    /// The phone has to be unlocked first, whatever else it is.
    public var unlock: Bool
    public var input: Input?
    /// The place it opens, workspace-relative as a row's link ("": it calls
    /// the tile instead).
    public var open: String

    public init(id: String, label: String, icon: String = "", destructive: Bool = false, unlock: Bool = false, input: Input? = nil, open: String = "") {
        self.id = id
        self.label = label
        self.icon = icon
        self.destructive = destructive
        self.unlock = unlock
        self.input = input
        self.open = open
    }

    static let maxActions = 4

    /// One as xbind sends it, for a notification of `tile`; nil unless
    /// well-formed — an id of its shape, a label, an open inside the tile.
    init?(json j: JSONValue, tile: String) {
        guard let id = j["id"]?.stringValue, (1...32).contains(id.count),
              id.unicodeScalars.allSatisfy({ $0.isASCII && (CharacterSet.alphanumerics.contains($0) || "._-".unicodeScalars.contains($0)) }),
              let label = j["label"]?.stringValue?.trimmingCharacters(in: .whitespacesAndNewlines), !label.isEmpty else { return nil }
        let open = j["open"]?.stringValue ?? ""
        if !open.isEmpty {
            guard case .tile(let t, _) = InboxPlace(link: open), t == tile else { return nil }
        }
        var input: Input?
        if let i = j["input"], i.objectValue != nil {
            input = Input(placeholder: String((i["placeholder"]?.stringValue ?? "").prefix(60)), button: String((i["button"]?.stringValue ?? "").prefix(40)))
        }
        self.init(id: id, label: String(label.prefix(40)), icon: j["icon"]?.stringValue ?? "",
                  destructive: j["destructive"]?.boolValue ?? false, unlock: j["unlock"]?.boolValue ?? false, input: input, open: open)
    }

    /// The buttons of a notification of `tile`: all of them, or none when
    /// one isn't well-formed (a button missing would be another question).
    public static func list(json: JSONValue?, tile: String) -> [NoticeAction] {
        guard let a = json?.arrayValue, (1...maxActions).contains(a.count), !tile.isEmpty else { return [] }
        let out = a.compactMap { NoticeAction(json: $0, tile: tile) }
        return out.count == a.count && Set(out.map(\.id)).count == out.count ? out : []
    }

    var json: JSONValue {
        var o: [String: JSONValue] = ["id": .string(id), "label": .string(label)]
        if !icon.isEmpty { o["icon"] = .string(icon) }
        if destructive { o["destructive"] = true }
        if unlock { o["unlock"] = true }
        if let i = input { o["input"] = ["placeholder": .string(i.placeholder), "button": .string(i.button)] }
        if !open.isEmpty { o["open"] = .string(open) }
        return .object(o)
    }
}

/// What became of a notification's button (a row's `acted`).
public struct InboxActed: Sendable, Hashable {
    public enum State: String, Sendable, Hashable { case running, done, failed }
    public var action: String
    public var state: State
    /// Who pressed it: `web` or `device:<id>`.
    public var via: String
    public var at: Int64
    /// Why it failed, in xbind's words.
    public var why: String

    public init(action: String, state: State, via: String = "", at: Int64 = 0, why: String = "") {
        self.action = action
        self.state = state
        self.via = via
        self.at = at
        self.why = why
    }

    public init?(json: JSONValue?) {
        guard let j = json, let a = j["action"]?.stringValue, !a.isEmpty,
              let s = j["state"]?.stringValue.flatMap(State.init(rawValue:)) else { return nil }
        self.init(action: a, state: s, via: j["via"]?.stringValue ?? "", at: j["at"]?.intValue ?? 0,
                  why: String((j["why"]?.stringValue ?? "").prefix(400)))
    }
}

/// What a row's buttons say in the app's inbox (the web's `actOf`).
public struct InboxActsLook: Sendable, Equatable {
    /// What this app knows of its own press, before xbind's word on it.
    public struct Here: Sendable, Equatable {
        public var count: Int
        public var busy: String
        public var why: String

        public init(count: Int, busy: String = "", why: String = "") {
            self.count = count
            self.busy = busy
            self.why = why
        }
    }

    /// The button being carried out ("" none): no other can be pressed.
    public var busy: String
    /// Why the last press failed or was refused, until another.
    public var why: String
    /// The label of the button that settled the row.
    public var did: String

    public init(_ r: InboxRow, here: Here? = nil) {
        let h = here?.count == r.count ? here : nil
        busy = h.map(\.busy).flatMap { $0.isEmpty ? nil : $0 } ?? (r.acted?.state == .running ? r.acted?.action ?? "" : "")
        did = r.acted?.state == .done ? r.actions.first { $0.id == r.acted?.action }?.label ?? "" : ""
        if !busy.isEmpty {
            why = ""
        } else if let w = h?.why, !w.isEmpty {
            why = w
        } else {
            why = r.acted?.state == .failed ? (r.acted?.why).flatMap { $0.isEmpty ? nil : $0 } ?? "It failed." : ""
        }
    }
}

// MARK: - The category

/// iOS takes a notification's buttons from a category the app registered;
/// these differ by notification, so the extension registers one for them.
public struct NoticeCategory: Sendable, Equatable {
    public struct Button: Sendable, Equatable {
        /// The notification action's identifier.
        public var identifier: String
        public var title: String
        public var icon: String
        /// It brings the app to the front (an `open`).
        public var foreground: Bool
        public var destructive: Bool
        /// The phone has to be unlocked first.
        public var unlock: Bool
        public var input: NoticeAction.Input?
    }

    public static let prefix = "xbin.do."
    static let actionPrefix = "do:"
    /// How many of them stay registered whether a notification uses them or not.
    public static let keep = 24

    public var identifier: String
    /// The tile's, in its order; Open and Mute this tile follow (the glue's).
    public var buttons: [Button]

    /// The category of `actions` on a notification of `tile`. Destroying,
    /// writing and what says `unlock` ask for the phone to be unlocked; under the app's own lock
    /// (`appLock`) every button does. The same buttons are the same category;
    /// another tile's never are, whatever they say.
    public init(_ actions: [NoticeAction], tile: String, appLock: Bool) {
        buttons = actions.map {
            Button(identifier: Self.actionPrefix + $0.id, title: $0.label, icon: $0.icon, foreground: !$0.open.isEmpty, destructive: $0.destructive,
                   unlock: $0.destructive || $0.unlock || $0.input != nil || appLock, input: $0.input)
        }
        let said: JSONValue = ["tile": .string(tile), "lock": .bool(appLock), "actions": .array(actions.map(\.json))]
        let bytes = SHA256Hex.digest(Data(said.jsonString.utf8)).prefix(8)
        identifier = Self.prefix + bytes.map { String(format: "%02x", $0) }.joined()
    }

    /// The registered dynamic categories to leave out as `adding` is
    /// registered: past `keep` of them, those no delivered notification uses.
    public static func stale(registered: some Sequence<String>, used: Set<String>, adding: String = "") -> Set<String> {
        let mine = Set(registered.filter { $0.hasPrefix(prefix) })
        guard mine.count >= keep else { return [] }
        return mine.subtracting(used).subtracting([adding])
    }
}

// MARK: - A press

/// What pressing a notification's button is, from what the extension left in
/// its `userInfo`.
public enum NoticePress: Sendable, Equatable {
    /// The place to open; the row is read, as by a tap.
    case open(link: String)
    case act(NoticeAct)

    static let countKey = "count", actionsKey = "acts"

    /// nil: not a tile's button.
    public static func of(info: [String: String], action: String, text: String?) -> NoticePress? {
        guard action.hasPrefix(NoticeCategory.actionPrefix), let nid = info["nid"], PushPayload.isRowID(nid),
              case .tile(let tile, _) = InboxPlace(link: info["link"] ?? ""),
              let count = info[countKey].flatMap(Int.init), count > 0,
              let json = info[actionsKey].flatMap({ try? JSONValue(parsing: Data($0.utf8)) }),
              let a = NoticeAction.list(json: json, tile: tile).first(where: { NoticeCategory.actionPrefix + $0.id == action }) else { return nil }
        if !a.open.isEmpty { return .open(link: a.open) }
        return .act(NoticeAct(row: nid, count: count, action: a, text: a.input == nil ? "" : (text ?? "").trimmingCharacters(in: .whitespacesAndNewlines)))
    }
}

/// One press: the row, the send the person saw, the button, their words.
public struct NoticeAct: Sendable, Equatable {
    public var row: String
    public var count: Int
    public var action: NoticeAction
    public var text: String

    public init(row: String, count: Int, action: NoticeAction, text: String = "") {
        self.row = row
        self.count = count
        self.action = action
        self.text = text
    }

    public var request: APIRequest { InboxRoute.act(row, action: action.id, count: count, text: text) }
    /// Asked for words and given none: there is nothing to send.
    public var isEmpty: Bool { action.input != nil && text.isEmpty }
}

/// What a press came to.
public enum NoticeActOutcome: Sendable, Equatable {
    case done
    /// The tile still works on it: xbind goes on without the phone.
    case running
    case failed(String)

    /// xbind's answer.
    public static func of(_ act: NoticeAct, status: Int, json: JSONValue?) -> NoticeActOutcome {
        let did = InboxActed(json: json?["row"]?["acted"])
        switch status {
        case 200..<300:
            switch did?.state {
            case .failed?: return .failed(did.flatMap { $0.why.isEmpty ? nil : $0.why } ?? "It failed.")
            case .running?: return .running
            default: return .done
            }
        case 409 where did?.action == act.action.id && did?.state == .done && act.text.isEmpty:
            return .done // the same button, pressed on another device first
        default:
            let why = json?["error"]?.stringValue ?? ""
            return .failed(why.isEmpty ? "xbin refused it (\(status))." : sentence(why))
        }
    }

    /// No answer came (offline, the phone's time ran out): what the row says
    /// when it could be read again — xbind may have got the press all the
    /// same — else that it isn't known to have been done.
    public static func unanswered(_ act: NoticeAct, reread: Bool, row: InboxRow?, workspace: String) -> NoticeActOutcome {
        if reread {
            guard let row else { return .done } // it left the inbox
            if row.count == act.count, let did = row.acted, did.action == act.action.id {
                switch did.state {
                case .running: return .running
                case .done: return .done
                case .failed: return .failed(did.why)
                }
            }
        }
        return .failed("\(workspace.isEmpty ? "xbin" : workspace) can't be reached.")
    }

    static func sentence(_ s: String) -> String {
        guard let f = s.first else { return s }
        let t = f.uppercased() + s.dropFirst()
        return ".!?".contains(t.last!) ? t : t + "."
    }
}

/// What the phone says of a press it has to say something about.
public enum NoticeActWords {
    public struct Note: Sendable, Equatable {
        public var title: String
        public var body: String
    }

    /// The person's own words come back with it: they are nowhere else.
    public static func failed(_ act: NoticeAct, _ why: String) -> Note {
        Note(title: "Couldn't do '\(act.action.label)'", body: act.text.isEmpty ? why : "\(why)\nYou wrote: \(act.text)")
    }

    public static func running(_ act: NoticeAct) -> Note {
        Note(title: "'\(act.action.label)' isn't done yet", body: "The tile is still working on it.")
    }

    /// `nid` keeps one of them a row: the next replaces it.
    public static func identifier(_ row: String) -> String { "xbin.act:\(row)" }
}
