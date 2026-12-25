import Foundation
import XbinCore

// A suggested rewrite (`edits`, D419, native/spec/tree.md "Edits"): the
// runtime made the parts; this is what a decision does to the text, how a
// change is read out and where the focus goes — web/xb/rt-edits.js answers
// the same (native/spec/edits-vectors.json).

/// What was decided about a change.
public enum EditDecision: String, Sendable, Hashable {
    case open, accept, reject
}

/// A place where the two texts differ: `old` goes, `new` comes (either may be empty).
public struct EditChange: Sendable, Hashable {
    public let old: String
    public let new: String

    public init(old: String, new: String) {
        self.old = old
        self.new = new
    }

    /// The change as it is read out.
    public func words(_ d: EditDecision = .open) -> String {
        let what: String
        if !old.isEmpty && !new.isEmpty {
            what = "replaces \(Self.named(old)) with \(Self.named(new))"
        } else if !old.isEmpty {
            what = "removes \(Self.named(old))"
        } else {
            what = "adds \(Self.named(new))"
        }
        switch d {
        case .open: return what
        case .accept: return what + ", accepted"
        case .reject: return what + ", rejected"
        }
    }

    private static func named(_ s: String) -> String {
        let words = s.split(whereSeparator: \.isWhitespace)
        if !words.isEmpty { return "“\(words.joined(separator: " "))”" }
        return s.contains(where: \.isNewline) ? "a line break" : "a space"
    }
}

public enum EditPart: Sendable, Hashable {
    /// What both texts have.
    case same(String)
    case change(EditChange)
}

/// A stretch of the text as it is drawn.
public struct EditSpan: Sendable, Hashable {
    public enum Look: Sendable, Hashable {
        /// Words that stand: common to both, or decided.
        case plain
        /// Struck out, in the colour of danger.
        case old
        /// Underlined, on the tint of what is well.
        case new
    }

    public let text: String
    public let look: Look
    /// The change it belongs to.
    public let change: Int?

    public init(_ text: String, _ look: Look = .plain, change: Int? = nil) {
        self.text = text
        self.look = look
        self.change = change
    }
}

/// Where a rewrite stands: its parts, what was decided, which change is in focus.
public struct EditsModel: Sendable, Equatable {
    public let parts: [EditPart]
    public let changes: [EditChange]
    /// One per change.
    public private(set) var decisions: [EditDecision]
    /// The change in focus; nil when nothing changed.
    public private(set) var focus: Int?

    /// - Parameters:
    ///   - decisions: by change; missing ones (and anything that isn't a decision) are open.
    ///   - focus: the person's place; nil: the first change that is open.
    public init(parts: [EditPart], decisions: [EditDecision] = [], focus: Int? = nil) {
        self.parts = parts
        let all = parts.compactMap { p -> EditChange? in if case .change(let c) = p { return c } else { return nil } }
        changes = all
        let padded = all.indices.map { $0 < decisions.count ? decisions[$0] : .open }
        self.decisions = padded
        self.focus = all.isEmpty ? nil : min(all.count - 1, max(0, focus ?? padded.firstIndex(of: .open) ?? 0))
    }

    /// From a node's `parts` and its `decisions` as the app shows them.
    public init(parts: JSONValue?, decisions: JSONValue?, focus: Int? = nil) {
        self.init(parts: Self.parts(parts),
                  decisions: (decisions?.arrayValue ?? []).map { EditDecision(rawValue: $0.stringValue ?? "") ?? .open }, focus: focus)
    }

    /// The wire's parts; what isn't one is left out.
    public static func parts(_ v: JSONValue?) -> [EditPart] {
        (v?.arrayValue ?? []).compactMap { p in
            guard let o = p.objectValue else { return nil }
            if let s = o["same"]?.stringValue { return .same(s) }
            guard o["old"] != nil || o["new"] != nil else { return nil }
            return .change(EditChange(old: o["old"]?.stringValue ?? "", new: o["new"]?.stringValue ?? ""))
        }
    }

    /// How many changes are open.
    public var open: Int { decisions.count { $0 == .open } }

    /// The whole text by the decisions so far; a change still open is as it was.
    public var text: String {
        var out = "", i = 0
        for p in parts {
            switch p {
            case .same(let s): out += s
            case .change(let c):
                out += decisions[i] == .accept ? c.new : c.old
                i += 1
            }
        }
        return out
    }

    /// The payload of `decide`.
    public var payload: JSONValue {
        ["decisions": .array(decisions.map { .string($0.rawValue) }), "text": .string(text), "open": .int(Int64(open))]
    }

    /// "2 of 5".
    public var place: String { focus.map { "\($0 + 1) of \(changes.count)" } ?? "" }
    public var hasPrevious: Bool { (focus ?? 0) > 0 }
    public var hasNext: Bool { focus.map { $0 + 1 < changes.count } ?? false }

    public mutating func go(to i: Int) {
        if changes.indices.contains(i) { focus = i }
    }

    /// Accepts or rejects change `i`; the same again opens it again. The
    /// focus goes to the next open change (``next(after:in:)``), and stays
    /// at one that was opened.
    public mutating func decide(_ d: EditDecision, at i: Int) {
        guard changes.indices.contains(i) else { return }
        decisions[i] = decisions[i] == d ? .open : d
        focus = decisions[i] == .open ? i : Self.next(after: i, in: decisions)
    }

    /// Where the focus goes once `i` is decided: the next open change, else
    /// the first one, else it stays.
    public static func next(after i: Int, in decisions: [EditDecision]) -> Int {
        decisions.indices.first { $0 > i && decisions[$0] == .open } ?? decisions.firstIndex(of: .open) ?? i
    }

    /// The text as it is drawn: an open change shows both its words, a
    /// decided one what stands. One that left nothing and is in focus has an
    /// en space to stand for it.
    public var spans: [EditSpan] {
        var out: [EditSpan] = [], i = 0
        for p in parts {
            switch p {
            case .same(let s): out.append(EditSpan(s))
            case .change(let c):
                if decisions[i] == .open {
                    if !c.old.isEmpty { out.append(EditSpan(Self.seen(c.old, new: false), .old, change: i)) }
                    if !c.new.isEmpty { out.append(EditSpan(Self.seen(c.new, new: true), .new, change: i)) }
                } else {
                    let stands = decisions[i] == .accept ? c.new : c.old
                    if !stands.isEmpty || focus == i { out.append(EditSpan(stands.isEmpty ? "\u{2002}" : stands, change: i)) }
                }
                i += 1
            }
        }
        return out
    }

    /// Blanks alone, as something to see.
    static func seen(_ s: String, new: Bool) -> String {
        guard !s.isEmpty, s.allSatisfy(\.isWhitespace) else { return s }
        return s.map { c in
            if c.isNewline { return "\u{23CE}" + (new ? "\n" : "") }
            return c == "\t" ? "\u{21E5}" : "\u{2423}"
        }.joined()
    }
}
