import Foundation

/// A `diff` node (or an agent's changed files): the file list and an
/// optional unified patch, split into coloured lines.
public struct ChatDiff: Sendable, Equatable {
    public struct File: Sendable, Hashable, Identifiable {
        public var path: String
        public var status: String
        public var added: Int
        public var removed: Int

        public init(path: String, status: String = "modified", added: Int = 0, removed: Int = 0) {
            self.path = path
            self.status = status
            self.added = added
            self.removed = removed
        }

        public var id: String { path }

        /// The status letter the reference renderer shows: A, D, R or M.
        public var letter: String {
            switch status.lowercased() {
            case "added", "add", "a", "new": return "A"
            case "deleted", "delete", "removed", "d": return "D"
            case "renamed", "r": return "R"
            case "modified", "m", "": return "M"
            default: return String(status.prefix(1)).uppercased()
            }
        }
    }

    public struct Line: Sendable, Hashable {
        public enum Kind: Sendable, Hashable { case file, hunk, added, removed, context }
        public var kind: Kind
        public var text: String
    }

    /// A line of a file by its number (rev 2): what it says without its
    /// sign, the sign, and the number in the new file, a removed line's in
    /// the old one; no number: not a line of the file (a @@ line).
    public struct Numbered: Sendable, Hashable, Identifiable {
        public var id: Int
        public var kind: Line.Kind
        public var text: String
        public var sign: String
        public var number: Int?
    }

    public var files: [File]
    public var lines: [Line]
    /// Rev 2: the patch alone on the screen itself, without a frame.
    public var plain = false
    /// Rev 2: long lines go on under their own start.
    public var wrap = false
    /// Rev 2: its lines with their numbers, by its @@ lines or from where the tile says it starts; nil: neither.
    public var numbered: [Numbered]?

    public init(files: [File], patch: String? = nil, plain: Bool = false, wrap: Bool = false, from: Int? = nil, to: Int? = nil) {
        self.files = files
        self.plain = plain
        self.wrap = wrap
        lines = ChatDiff.lines(patch ?? "")
        numbered = ChatDiff.numbers(lines, from: from, to: to)
    }

    /// The figures of the widest number, for the column they stand in.
    public var numberWidth: Int { String(numbered?.compactMap(\.number).max() ?? 0).count }

    public init(props p: Props) {
        self.init(files: p.objects("files").map {
            File(path: Props.text($0["path"]) ?? "", status: Props.text($0["status"]) ?? "",
                 added: $0["add"]?.intValue.map { Int(clamping: $0) } ?? 0,
                 removed: $0["del"]?.intValue.map { Int(clamping: $0) } ?? 0)
        }, patch: p.string("patch"), plain: p.string("style") == "plain", wrap: p.bool("wrap"),
           from: p["from"]?.intValue.map { Int(clamping: $0) }, to: p["to"]?.intValue.map { Int(clamping: $0) })
    }

    /// Numbers a patch's lines as the reference renderer does (render-chat.js
    /// `numberedPatch`).
    static func numbers(_ lines: [Line], from: Int?, to: Int?) -> [Numbered]? {
        var old = max(0, from ?? 0), new = max(0, to ?? 0)
        var on = old > 0 || new > 0
        guard on || lines.contains(where: { $0.text.hasPrefix("@@") }) else { return nil }
        return lines.enumerated().map { i, line in
            if let start = hunk(line.text) {
                (old, new, on) = (start.old, start.new, true)
                return Numbered(id: i, kind: .hunk, text: line.text, sign: "", number: nil)
            }
            let t = line.text
            guard on, !t.hasPrefix("\\"), !t.hasPrefix("diff "), !t.hasPrefix("index "), !t.hasPrefix("--- "), !t.hasPrefix("+++ ") else {
                return Numbered(id: i, kind: .file, text: t, sign: "", number: nil)
            }
            let rest = String(t.dropFirst())
            if t.hasPrefix("-") {
                defer { old += 1 }
                return Numbered(id: i, kind: .removed, text: rest, sign: "−", number: old)
            }
            defer { new += 1 }
            if t.hasPrefix("+") { return Numbered(id: i, kind: .added, text: rest, sign: "+", number: new) }
            old += 1
            return Numbered(id: i, kind: .context, text: rest, sign: "", number: new)
        }
    }

    /// Where a @@ line says its hunk starts, in the old file and the new.
    static func hunk(_ text: String) -> (old: Int, new: Int)? {
        guard text.hasPrefix("@@ -") else { return nil }
        let parts = text.split(separator: " ")
        guard parts.count > 2, parts[2].hasPrefix("+"),
              let old = Int(parts[1].dropFirst().prefix(while: \.isNumber)),
              let new = Int(parts[2].dropFirst().prefix(while: \.isNumber)) else { return nil }
        return (old, new)
    }

    /// Splits a unified patch (one trailing newline dropped) and classifies
    /// each line as the reference renderer does.
    public static func lines(_ patch: String) -> [Line] {
        guard !patch.isEmpty else { return [] }
        var text = patch
        if text.hasSuffix("\n") { text.removeLast() }
        return text.split(separator: "\n", omittingEmptySubsequences: false).map { raw in
            let l = String(raw)
            let kind: Line.Kind
            if l.hasPrefix("+++") || l.hasPrefix("---") || l.hasPrefix("diff ") || l.hasPrefix("index ") {
                kind = .file
            } else if l.hasPrefix("@@") {
                kind = .hunk
            } else if l.hasPrefix("+") {
                kind = .added
            } else if l.hasPrefix("-") {
                kind = .removed
            } else {
                kind = .context
            }
            return Line(kind: kind, text: l)
        }
    }
}
