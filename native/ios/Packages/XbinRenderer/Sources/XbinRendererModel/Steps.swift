import Foundation
import XbinCore

// The work behind an answer (`steps`, a toolcard's `line`, D425): the rules
// it is drawn by, as xb/steps-rules.js has them (one set of vectors:
// native/spec/steps-vectors.json), and how an opened one lies in its
// transcript — every step a row of the transcript's own lazy column.

/// What a child of `steps` says on one line.
public struct XbinStepLine: Sendable, Equatable {
    /// An icon name; empty with a ``glyph``.
    public var icon: String
    /// A `step`'s own character, in place of an icon.
    public var glyph: String?
    public var title: String
    public var detail: String
    public var state: ToolState?
    /// `work`, `agent`, `needs` (``XbinLive``) or nil.
    public var live: String?

    public init(icon: String, glyph: String? = nil, title: String, detail: String = "", state: ToolState? = nil, live: String? = nil) {
        self.icon = icon
        self.glyph = glyph
        self.title = title
        self.detail = detail
        self.state = state
        self.live = XbinLive.mark(live)
    }

    @MainActor
    public init(_ node: XbinNode) { self.init(type: node.type, props: node.props) }

    public init(type: String, props p: Props) {
        let failed: ToolState? = p.string("tone") == "danger" ? .error : nil
        switch type {
        case "toolcard":
            let chip = p.objects("chips").lazy.compactMap { Props.text($0["text"]) }.first
            self.init(icon: p.nonEmpty("icon") ?? "wrench", title: p.string("title") ?? "", detail: p.nonEmpty("detail") ?? chip ?? "",
                      state: ToolState(rawValue: p.string("state") ?? ""), live: p.string("live"))
        case "steps":
            self.init(icon: "list", title: p.string("title") ?? "", detail: p.string("detail") ?? "",
                      state: failed ?? (p.string("tone") == "warn" ? .canceled : nil), live: p.string("live"))
        case "thinking":
            self.init(icon: "bulb", title: ChatThinking(id: "", props: p).label)
        case "step":
            self.init(icon: "", glyph: p.nonEmpty("glyph") ?? "•", title: p.string("text") ?? "", state: failed)
        case "image":
            self.init(icon: "photo", title: p.nonEmpty("alt") ?? "Picture")
        case "files":
            let files = p.objects("files")
            self.init(icon: "paperclip", title: files.first.flatMap { Props.text($0["name"]) }.flatMap { $0.isEmpty ? nil : $0 } ?? "Files",
                      detail: files.count > 1 ? "\(files.count) files" : "")
        case "card":
            self.init(icon: p.nonEmpty("icon") ?? "doc", title: p.string("title") ?? "", detail: p.string("badge") ?? "", live: p.string("live"))
        case "notice":
            self.init(icon: "info", title: Self.firstLine(p.nonEmpty("title") ?? p.string("text") ?? ""), state: failed)
        default:
            self.init(icon: "chat", title: Self.firstLine(p.string("text") ?? ""))
        }
    }

    /// The first line with words, without the marks markdown begins one with.
    static func firstLine(_ text: String) -> String {
        for raw in text.split(separator: "\n") {
            var line = raw.drop(while: \.isWhitespace)
            while let rest = Self.afterMark(line) { line = rest.drop(while: \.isWhitespace) }
            let words = line.filter { !"*_`".contains($0) }.trimmingCharacters(in: .whitespaces)
            if !words.isEmpty { return words }
        }
        return ""
    }

    /// `line` after a heading's, a list's or a quote's mark; nil without one.
    private static func afterMark(_ line: Substring) -> Substring? {
        guard let c = line.first else { return nil }
        if c == ">" { return line.dropFirst() }
        let mark: Substring
        switch c {
        case "#": mark = line.prefix(while: { $0 == "#" })
        case "-", "*", "+": mark = line.prefix(1)
        case _ where c.isASCII && c.isNumber:
            let digits = line.prefix(while: { $0.isASCII && $0.isNumber })
            guard let end = line.dropFirst(digits.count).first, end == "." || end == ")" else { return nil }
            mark = line.prefix(digits.count + 1)
        default: return nil
        }
        guard c != "#" || mark.count <= 6, let next = line.dropFirst(mark.count).first, next.isWhitespace else { return nil }
        return line.dropFirst(mark.count)
    }
}

public enum StepsRules {
    /// Where a title that doesn't fit is cut: in the middle for one that
    /// names a path or a file (its end says which), else at its end.
    public enum Cut: String, Sendable { case middle, end }

    private static let before: Set<Character> = ["\"", "'", "`", "(", "["]
    private static let after: Set<Character> = ["\"", "'", "`", ")", "]", ",", ":", ";"]

    /// A word names a path when it has a slash after its first character, or
    /// ends in a dot and one to six letters or digits, a letter first.
    public static func cut(_ title: String) -> Cut {
        for raw in title.split(whereSeparator: \.isWhitespace) {
            var word = raw.drop(while: { before.contains($0) })
            while let last = word.last, after.contains(last) { word.removeLast() }
            if word.dropFirst().contains("/") { return .middle }
            guard let dot = word.lastIndex(of: "."), dot > word.startIndex, word.first != "." else { continue }
            let ext = word[word.index(after: dot)...]
            guard (1...6).contains(ext.count), ext.allSatisfy({ $0.isASCII && ($0.isLetter || $0.isNumber) }), ext.first?.isLetter == true else { continue }
            return .middle
        }
        return .end
    }

    /// How many of its newest children show under the line while it is live
    /// and folded: 0 to 3, 1 when it says nothing.
    public static func peek(_ p: Props) -> Int {
        guard let n = p.number("peek"), n.isFinite else { return 1 }
        return Int(min(3, max(0, (n + 0.5).rounded(.down))))
    }

    /// The children that show there, the newest last; ones that say nothing
    /// are passed over.
    @MainActor
    public static func peeked(_ steps: XbinNode) -> [XbinNode] {
        let most = peek(steps.props)
        guard most > 0 else { return [] }
        var out: [XbinNode] = []
        for child in steps.children.reversed() where !XbinStepLine(child).title.isEmpty {
            out.append(child)
            if out.count == most { break }
        }
        return out.reversed()
    }

    /// The lines there is room for under a live, folded one: held while
    /// there is less to show, so the first step moves nothing.
    public static func room(peek: Int, shown: Int) -> Int { min(peek, max(shown, 1)) }

    /// How many buttons stand under an answer at most.
    public static let foot = 4

    /// The buttons of an `actions menu="foot"` that stand under the message.
    @MainActor
    public static func footed(_ menu: XbinNode?) -> [XbinNode] {
        guard let menu, menu.props.string("menu") == "foot" else { return [] }
        return glyphs(menu)
    }

    /// A menu's first four buttons with a glyph, without those kept for the
    /// menu itself.
    @MainActor
    public static func glyphs(_ menu: XbinNode) -> [XbinNode] {
        Array(menu.children(of: "button").filter {
            ($0.props.nonEmpty("icon") != nil || $0.props["copy"] != nil) && $0.props.string("place") != "menu"
        }.prefix(foot))
    }

    /// What is read out for a live mark.
    public static func spoken(live: String?) -> String? {
        switch XbinLive.mark(live) {
        case "needs"?: return "needs you"
        case nil: return nil
        default: return "working"
        }
    }

    /// How long it has gone on, read out: "2 minutes 42 seconds".
    public static func elapsedWords(_ at: Date, now: Date) -> String {
        let words = XbinKit.timerWords(at, now: now)
        return words.hasSuffix(" ago") ? String(words.dropLast(4)) : words
    }

    /// How many messages came after `last` stood at the end, for the button
    /// back to it (0: it is still the last, or gone).
    @MainActor
    public static func came(after last: ObjectIdentifier?, in kids: [XbinNode]) -> Int {
        guard let last, let at = kids.lastIndex(where: { $0.id == last }) else { return 0 }
        return kids[(at + 1)...].filter { $0.type == "message" && $0.props.string("role") != "system" }.count
    }
}

/// One row of a transcript's column (D425). An opened `steps` lies in the
/// column as its line and a row for each of its children, and so does an
/// opened tool line, at every depth: the column is lazy, so sixty steps cost
/// what is on the screen, and each is a place the scroll position can hold.
/// A row is one node, so its identity is the node's whatever opens above it.
public struct TranscriptRow: Identifiable, Equatable {
    public enum Form: Sendable, Equatable {
        /// A child of the transcript, drawn as ever.
        case plain
        /// The line of a `steps`.
        case steps
        /// A toolcard's line.
        case line
        /// Anything else among the steps.
        case step
    }

    public let node: XbinNode
    /// How many bodies it is stepped in by.
    public let depth: Int
    public let form: Form
    /// The room above it, in points.
    public let gap: Double

    public nonisolated var id: ObjectIdentifier { node.id }

    public nonisolated static func == (a: TranscriptRow, b: TranscriptRow) -> Bool {
        a.node === b.node && a.depth == b.depth && a.form == b.form && a.gap == b.gap
    }
}

public enum TranscriptRows {
    /// Between two children of the transcript.
    public static let apart: Double = 14
    /// Round what is no line among the lines, and under an opened body.
    public static let around: Double = 6
    /// A body's step to the side; its hairline stands at 1.
    public static let indent: Double = 12

    /// The rows of `kids`, those of what is open among them.
    @MainActor
    public static func rows(_ kids: [XbinNode], depth: Int = 0) -> [TranscriptRow] {
        var out: [TranscriptRow] = []
        add(kids, depth: depth, into: &out)
        return out
    }

    @MainActor
    private static func add(_ kids: [XbinNode], depth: Int, into out: inout [TranscriptRow]) {
        for (i, kid) in kids.enumerated() {
            let form = form(kid, depth: depth)
            let line = form != .plain && (form != .step || kid.type == "thinking" || kid.type == "step")
            var gap = 0.0
            if let last = out.last {
                if depth == 0 { gap = apart }
                else if last.depth > depth { gap = around } // what was opened above ends here
                else if !line || (i > 0 && !isLine(kids[i - 1], depth: depth)) { gap = around }
            }
            out.append(TranscriptRow(node: kid, depth: depth, form: form, gap: gap))
            if form == .steps || form == .line, isOpen(kid) { add(kid.children, depth: depth + 1, into: &out) }
        }
    }

    @MainActor
    private static func form(_ n: XbinNode, depth: Int) -> TranscriptRow.Form {
        if n.type == "steps" { return .steps }
        if n.type == "toolcard", n.props.string("style") == "line" { return .line }
        return depth == 0 ? .plain : .step
    }

    @MainActor
    private static func isLine(_ n: XbinNode, depth: Int) -> Bool {
        switch form(n, depth: depth) {
        case .steps, .line: return true
        case .step: return n.type == "thinking" || n.type == "step"
        case .plain: return false
        }
    }

    /// A fold as it is shown: the tile's `open`, or the renderer's own.
    @MainActor
    public static func isOpen(_ n: XbinNode) -> Bool { !n.children.isEmpty && n.value("open")?.boolValue == true }
}
