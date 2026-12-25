import Foundation
import XbinCore

/// What a `tokenfield` reads from typed and pasted text (D419): one `add` for
/// each thing in it. The rules are web/xb/field-rules.js's too;
/// native/spec/field-vectors.json holds both.
public enum TokenText {
    public enum Kind: String, Sendable {
        case text, email, tel
        public init(_ s: String?) { self = Kind(rawValue: s ?? "") ?? .text }
    }

    /// One thing: the address, number or words, and the name before `<…>`.
    public struct Entry: Sendable, Equatable {
        public var text: String
        public var name: String?

        public init(_ text: String, name: String? = nil) {
            self.text = text
            self.name = name
        }

        /// The payload of `add`.
        public var payload: JSONValue {
            var o: [String: JSONValue] = ["text": .string(text)]
            if let name { o["name"] = .string(name) }
            return .object(o)
        }
    }

    /// What was taken out of a text, and what stays in the field.
    public struct Taken: Sendable, Equatable {
        public var add: [Entry]
        public var rest: String
    }

    /// Whether what was typed is one already, so leaving the field adds it.
    public static func looksWhole(_ text: String, _ kind: Kind) -> Bool { read(text, kind)?.whole ?? false }

    /// The typed text as one thing (return); nil when there is none.
    public static func ended(_ text: String, _ kind: Kind) -> Entry? { read(text, kind)?.entry }

    /// What is in the field after a change by typing: each piece ended by a
    /// comma, a semicolon or a line end is one `add`; the rest stays. A quote
    /// still open waits for its end. Nil: nothing ended.
    public static func typed(_ text: String, _ kind: Kind) -> Taken? {
        guard text.unicodeScalars.contains(where: separates) else { return nil }
        if kind == .email, quotes(text) % 2 == 1, !text.unicodeScalars.contains(where: ends) { return nil }
        let (done, rest) = pieces(text, kind)
        return Taken(add: done.compactMap { read($0, kind)?.entry }, rest: String(rest.drop(while: \.isWhitespace)))
    }

    /// One `add` for each thing in a paste; `rest` is a last piece that isn't
    /// whole yet. Nil: nothing to take apart, an ordinary paste.
    public static func pasted(_ text: String, _ kind: Kind) -> Taken? {
        var (done, rest) = pieces(text, kind)
        if kind == .email { // "a@x.org b@y.org": addresses with only spaces between
            func words(_ s: String) -> [String] {
                let w = s.split(whereSeparator: \.isWhitespace).map(String.init)
                return w.count > 1 && w.allSatisfy(isAddress) ? w : [s]
            }
            done = done.flatMap(words)
            var last = words(rest)
            rest = last.removeLast()
            done += last
        }
        var add = done.compactMap { read($0, kind)?.entry }
        let last = read(rest, kind)
        if add.isEmpty, last?.whole != true || kind == .text { return nil }
        if let last, last.whole {
            add.append(last.entry)
            rest = ""
        }
        return Taken(add: add, rest: trim(rest))
    }

    // MARK: One piece

    private static func read(_ piece: String, _ kind: Kind) -> (entry: Entry, whole: Bool)? {
        let t = trim(piece)
        guard !t.isEmpty else { return nil }
        guard kind != .text else { return (Entry(t), true) }
        if let at = t.lastIndex(of: "<") {
            let inside = bare(trim(String(t[t.index(after: at)...].prefix { $0 != ">" })))
            if !inside.isEmpty {
                let name = unquote(String(t[..<at]))
                return (Entry(inside, name: name.isEmpty || name == inside ? nil : name), isOne(inside, kind))
            }
        }
        let b = bare(t)
        return (Entry(b), isOne(b, kind))
    }

    private static func bare(_ s: String) -> String {
        for p in ["mailto:", "tel:"] where s.lowercased().hasPrefix(p) { return String(s.dropFirst(p.count)) }
        return s
    }

    private static func isOne(_ s: String, _ kind: Kind) -> Bool {
        switch kind {
        case .email: return s.count <= 254 && isAddress(s)
        case .tel:
            var digits = 0
            for (i, c) in s.unicodeScalars.enumerated() {
                if ("0"..."9").contains(c) { digits += 1 } else if !(c == "+" && i == 0), !" \t().-–/*#\u{A0}".unicodeScalars.contains(c) { return false }
            }
            return digits >= 3
        case .text: return true
        }
    }

    /// `ada@x.org`: no spaces, one @, a dot in what follows it, not at its end.
    static func isAddress(_ s: String) -> Bool {
        let parts = s.split(separator: "@", omittingEmptySubsequences: false)
        guard parts.count == 2, !parts[0].isEmpty, !s.contains(where: { $0.isWhitespace || "<>(),;:\"\\[]".contains($0) }) else { return false }
        guard let dot = parts[1].dropFirst().firstIndex(of: ".") else { return false }
        return parts[1].index(after: dot) < parts[1].endIndex && parts[1].last != "."
    }

    private static func unquote(_ s: String) -> String {
        var t = trim(s)
        if t.count > 1, t.hasPrefix("\""), t.hasSuffix("\"") {
            var out = "", escaped = false
            for c in t.dropFirst().dropLast() {
                if c == "\\", !escaped { escaped = true; continue }
                out.append(c)
                escaped = false
            }
            t = trim(out)
        }
        if t.count > 1, t.hasPrefix("'"), t.hasSuffix("'") { t = trim(String(t.dropFirst().dropLast())) } // (Outlook's)
        return t
    }

    private static func trim(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }

    // MARK: A text cut up

    private static func ends(_ c: Unicode.Scalar) -> Bool { c == "\n" || c == "\r" }
    private static func separates(_ c: Unicode.Scalar) -> Bool { ends(c) || ",;，；、".unicodeScalars.contains(c) }

    /// How many quotes a text has (escaped ones aside).
    private static func quotes(_ s: String) -> Int {
        var n = 0, escaped = false
        for c in s.unicodeScalars {
            if escaped { escaped = false } else if c == "\\" { escaped = true } else if c == "\"" { n += 1 }
        }
        return n
    }

    /// The text cut at commas, semicolons and line ends — not within quotes or
    /// <…> of a letter's addresses.
    private static func pieces(_ text: String, _ kind: Kind) -> (done: [String], rest: String) {
        let u = Array(text.unicodeScalars)
        // a lone " (5" pipes) quotes nothing
        let quoting = kind == .email && quotes(text) % 2 == 0
        var out: [String] = []
        var from = 0, quoted = false, angle = false
        func cut(_ a: Int, _ b: Int) -> String { var s = String.UnicodeScalarView(); s.append(contentsOf: u[a..<b]); return String(s) }
        var i = 0
        while i < u.count {
            let c = u[i]
            if quoted {
                if c == "\\" { i += 1 } else if c == "\"" { quoted = false }
            } else if quoting, c == "\"" {
                quoted = true
            } else if kind == .email, c == "<" {
                angle = u[i...].contains(">")
            } else if c == ">" {
                angle = false
            } else if separates(c), !(angle && !ends(c)) {
                out.append(cut(from, i))
                from = i + 1
                angle = false
            }
            i += 1
        }
        return (out, cut(min(from, u.count), u.count))
    }
}

/// One of the things a `tokenfield` holds (`value`).
public struct TokenItem: Sendable, Hashable, Identifiable {
    public var id: String
    public var text: String
    public var detail: String?
    public var icon: String?
    public var person: FieldPerson?
    public var tone: XbinTone?

    /// The tokens of the prop `value` (one without an id is known by its text).
    public static func list(_ v: JSONValue?) -> [TokenItem] {
        var seen: Set<String> = []
        return (v?.arrayValue ?? []).compactMap { x in
            guard case .object(let o) = x else { return nil }
            let text = Props.text(o["text"]) ?? ""
            guard let id = Props.text(o["id"]) ?? (text.isEmpty ? nil : text), seen.insert(id).inserted else { return nil }
            let detail = Props.text(o["detail"]), icon = Props.text(o["icon"])
            return TokenItem(id: id, text: text.isEmpty ? id : text, detail: detail?.isEmpty == false ? detail : nil,
                             icon: icon?.isEmpty == false ? icon : nil, person: FieldPerson(o["avatar"]), tone: XbinTone(Props.text(o["tone"])))
        }
    }

    /// For VoiceOver: whom, the address behind the name, that it can't stand.
    public var spoken: String {
        [text, detail == text ? nil : detail, tone == .danger ? "not valid" : nil].compactMap { $0 }.joined(separator: ", ")
    }
}

/// Which token is selected, and what a backspace does (D419): at the start of
/// the typed text it selects the last token, again it removes it.
public struct TokenSelection: Sendable, Equatable {
    public private(set) var selected: String?

    public init() {}

    public enum Backspace: Sendable, Equatable {
        /// An ordinary backspace in the typed text.
        case typing
        case select(String)
        case remove(String)
        /// Nothing before the caret.
        case none
    }

    public mutating func backspace(atStart: Bool, tokens: [String]) -> Backspace {
        if let s = selected, tokens.contains(s) {
            selected = nil
            return .remove(s)
        }
        selected = nil
        guard atStart else { return .typing }
        guard let last = tokens.last else { return .none }
        selected = last
        return .select(last)
    }

    /// A tap on a token: selected (a tap on the selected one lets it go).
    public mutating func tap(_ id: String) { selected = selected == id ? nil : id }

    /// Typing, leaving the field, a tap beside the tokens.
    public mutating func clear() { selected = nil }

    /// The tile's tokens now: one that is gone isn't selected.
    public mutating func tokens(_ ids: [String]) { if let s = selected, !ids.contains(s) { selected = nil } }
}

/// The lines of a tokenfield: the label, the tokens one after another, then
/// the typed text on what is left of the line, or on a line of its own.
public enum TokenFlow {
    public struct Box: Sendable, Equatable {
        public var x: Double, y: Double, width: Double, height: Double
    }

    public struct Placement: Sendable, Equatable {
        /// One for each size given, then the field's own.
        public var boxes: [Box]
        public var height: Double
    }

    /// `sizes`: the label's (if any) and the tokens'; each no wider than
    /// `width` (a longer one gets the line and is cut in its middle). `field`
    /// needs `least` of the line and is `fieldHeight` high; with 0 (nothing
    /// typed) it takes what is left, and never a line of its own.
    public static func place(_ sizes: [(width: Double, height: Double)], field least: Double, fieldHeight: Double, width: Double,
                             gap: Double, lineGap: Double) -> Placement {
        var boxes: [Box] = []
        var line: [Int] = []
        var x = 0.0, y = 0.0, high = 0.0
        func close() { // (each in the middle of its line)
            for i in line { boxes[i].y = y + (high - boxes[i].height) / 2 }
            line = []
        }
        func put(_ w: Double, _ h: Double, needs: Double) {
            if x > 0, needs > 0, x + needs > width + 0.01 {
                close()
                y += high + lineGap
                (x, high) = (0, 0)
            }
            line.append(boxes.count)
            boxes.append(Box(x: x, y: y, width: w, height: h))
            high = max(high, h)
            x += w + gap
        }
        for s in sizes {
            let w = min(s.width, width)
            put(w, s.height, needs: w)
        }
        put(0, fieldHeight, needs: min(least, width))
        boxes[boxes.count - 1].width = max(0, width - boxes[boxes.count - 1].x)
        close()
        return Placement(boxes: boxes, height: y + high)
    }
}
