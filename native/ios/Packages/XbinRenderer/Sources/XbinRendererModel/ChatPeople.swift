import Foundation
import XbinCore

// A chat between people (message rev 4, D419): whom a message is from, what
// became of it, what it answers, the reactions under it — and the rules the
// views only draw: whose picture shows, when a swipe is a reply, what a long
// press offers.

/// Whom a message is from (`avatar`): the picture beside its bubble.
public struct ChatPerson: Sendable, Hashable {
    public var name: String
    public var src: String?
    public var tone: XbinTone?

    public init(name: String, src: String? = nil, tone: XbinTone? = nil) {
        self.name = name
        self.src = src
        self.tone = tone
    }

    /// From the prop; nil without one, or one that names nobody.
    public init?(_ o: [String: JSONValue]?) {
        guard let o else { return nil }
        let src = Props.text(o["src"]) ?? ""
        self.init(name: Props.text(o["name"]) ?? "", src: src.isEmpty ? nil : src, tone: XbinTone(Props.text(o["tone"])))
        if name.isEmpty && self.src == nil { return nil }
    }
}

/// What became of the person's own message (`status`).
public enum ChatDelivery: String, Sendable, CaseIterable {
    case sending, sent, delivered, read, failed

    /// The word under it.
    public var word: String {
        switch self {
        case .sending: "Sending…"
        case .sent: "Sent"
        case .delivered: "Delivered"
        case .read: "Read"
        case .failed: "Not sent"
        }
    }
}

/// What a message answers (`quote`): who said it, and one line of it.
public struct ChatQuote: Sendable, Hashable {
    public var sender: String
    /// One line: its line breaks are spaces.
    public var text: String

    public init(sender: String, text: String) {
        self.sender = sender
        self.text = text.split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }

    public init?(_ o: [String: JSONValue]?) {
        guard let o else { return nil }
        self.init(sender: Props.text(o["sender"]) ?? "", text: Props.text(o["text"]) ?? "")
        if sender.isEmpty && text.isEmpty { return nil }
    }

    /// "In reply to Ana: See you at six".
    public var spoken: String {
        let who = sender.isEmpty ? "In reply" : "In reply to \(sender)"
        return text.isEmpty ? who : "\(who): \(text)"
    }
}

/// A reaction under a message (`reactions`).
public struct ChatReaction: Sendable, Hashable, Identifiable {
    public var emoji: String
    /// How many gave it; under 2 the emoji says it alone.
    public var count: Int
    /// The person did.
    public var mine: Bool
    /// Who, read out.
    public var label: String?

    public init(emoji: String, count: Int = 1, mine: Bool = false, label: String? = nil) {
        self.emoji = emoji
        self.count = count
        self.mine = mine
        self.label = label
    }

    public var id: String { emoji }

    /// The reactions a message shows: each emoji once, as first given; none
    /// that nobody gave.
    public static func list(_ objects: [[String: JSONValue]]) -> [ChatReaction] {
        var seen = Set<String>()
        return objects.compactMap { o in
            guard let e = Props.text(o["emoji"]), !e.isEmpty else { return nil }
            let n = o["count"]?.doubleValue ?? 1
            guard n.isFinite, n >= 1, seen.insert(e).inserted else { return nil }
            let who = Props.text(o["label"]) ?? ""
            return ChatReaction(emoji: e, count: Int(min(n, 1e9)), mine: o["mine"]?.boolValue ?? false, label: who.isEmpty ? nil : who)
        }
    }

    /// "❤️, 3, Ana, Ben and you" — "❤️, 2, yours too" without a `label`.
    public var spoken: String {
        var parts = [emoji]
        if count > 1 { parts.append(String(count)) }
        if let label { parts.append(label) } else if mine { parts.append(count > 1 ? "yours too" : "yours") }
        return parts.joined(separator: ", ")
    }
}

/// Whose picture shows in a transcript (`avatar`): messages of one sender in
/// a row show it once, by the last one; the others keep its place, so their
/// bubbles stand in one line. A child of another kind between two of them
/// (a day, a card) ends the row, and so does the person's own message.
public enum ChatRuns {
    public enum Beside: Sendable, Equatable {
        /// No picture, and no room for one: as ever.
        case none
        /// Its place kept: a later message of the sender shows it.
        case held
        case shown
    }

    /// `people[i]`: whom the transcript's child `i` is from — nil for what
    /// isn't another's message with an `avatar`.
    public static func beside(_ people: [ChatPerson?]) -> [Beside] {
        people.indices.map { i in
            guard let p = people[i] else { return .none }
            return i + 1 < people.count && people[i + 1] == p ? .held : .shown
        }
    }
}

/// A message pulled to the right to answer it (`@reply`), as a finger drags
/// it: how far it moved, and whether letting go now replies.
public struct ReplySwipe: Sendable, Equatable {
    /// The point of no return.
    public static let point = 56.0
    /// How far past it the message still gives.
    public static let give = 24.0

    /// How far the message stands from its place.
    public private(set) var offset = 0.0
    /// Let go now, it is a reply.
    public private(set) var armed = false

    public init() {}

    /// Whether a drag that starts with this velocity is one: to the right,
    /// and clearly so — the rest is the transcript's scrolling.
    public static func begins(vx: Double, vy: Double) -> Bool { vx > 0 && vx > abs(vy) * 1.5 }

    /// The finger is `x` from where it began. True at the moment the point
    /// of no return is passed (the app's haptic).
    public mutating func moved(_ x: Double) -> Bool {
        let was = armed
        // (past the point it follows more and more slowly)
        offset = x <= 0 ? 0 : x <= Self.point ? x : Self.point + Self.give * (1 - 1 / (1 + (x - Self.point) / 60))
        // (8 points back before it lets go of it: no flutter at the point)
        armed = x >= (was ? Self.point - 8 : Self.point)
        return armed && !was
    }

    /// The finger left. Whether it was a reply.
    public mutating func ended(cancelled: Bool = false) -> Bool {
        defer { self = ReplySwipe() }
        return armed && !cancelled
    }

    /// How far the arrow has come, 0 to 1.
    public var progress: Double { min(1, offset / Self.point) }
}

/// What a message's long press and its ⋯ hold (`actions`, `emojis`,
/// `@reply`).
public struct ChatPressRules: Sendable, Equatable {
    /// A long press on the bubble opens the menu. Its words are then chosen
    /// by Select text in it, as in Messages.
    public var press: Bool
    /// The ⋯ and the copy button beside the message, as before rev 4.
    public var button: Bool
    /// At most 6, each once.
    public var emojis: [String]
    public var reply: Bool

    /// `items`: how many things its `actions` hold. `menu`: their `menu`.
    /// `reacts`, `replies`: the tile listens. Without anything of rev 4 it is
    /// the ⋯ alone.
    public init(items: Int, menu: String?, emojis: [String], reacts: Bool, replies: Bool) {
        var seen = Set<String>()
        self.emojis = reacts ? Array(emojis.filter { !$0.isEmpty && seen.insert($0).inserted }.prefix(6)) : []
        reply = replies
        let quiet = menu == "press" || menu == "foot" // (rev 4 of `actions`: its glyphs are under the message)
        button = items > 0 && !quiet
        press = (items > 0 && quiet) || replies || !self.emojis.isEmpty
    }
}

extension MenuItems {
    /// A menu's buttons one after the other, a submenu's by both names
    /// ("Snooze: Tomorrow") — what VoiceOver offers in place of the menu.
    /// Those that can't be pressed now are left out.
    @MainActor
    public static func flat(_ menu: XbinNode, under: String = "") -> [(words: String, button: XbinNode)] {
        items(menu).flatMap { item -> [(words: String, button: XbinNode)] in
            switch item {
            case .button(let b):
                let label = b.props.string("label") ?? ""
                return b.props.bool("disabled") || b.props.bool("busy") || label.isEmpty ? [] : [(under + label, b)]
            case .submenu(let m):
                let name = m.props.string("label") ?? ""
                return flat(m, under: under + (name.isEmpty ? "" : name + ": "))
            default: return []
            }
        }
    }
}
