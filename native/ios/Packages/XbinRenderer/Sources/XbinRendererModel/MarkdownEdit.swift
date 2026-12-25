import Foundation

/// What the bar over the keyboard of a `field format="markdown"` does to the
/// text (D419), as pure functions: (text, selection, command) → (text,
/// selection). The reference renderer has the same rules
/// (web/xb/markdown-edit.js); native/spec/markdown-edit-vectors.json holds
/// both. A selection is a range of UTF-16 units, as UITextView counts; the
/// value stays what is typed: marks are text.
public enum MarkdownEdit {
    public enum Command: String, Sendable, CaseIterable, Identifiable {
        case bold, italic, strike, link, list, numbers, quote, code
        public var id: String { rawValue }

        /// Its words for VoiceOver and the large content viewer.
        public var label: String {
            switch self {
            case .bold: return "Bold"
            case .italic: return "Italic"
            case .strike: return "Strikethrough"
            case .link: return "Link"
            case .list: return "Bulleted list"
            case .numbers: return "Numbered list"
            case .quote: return "Quote"
            case .code: return "Code"
            }
        }

        /// Its SF Symbol.
        public var symbol: String {
            switch self {
            case .bold: return "bold"
            case .italic: return "italic"
            case .strike: return "strikethrough"
            case .link: return "link"
            case .list: return "list.bullet"
            case .numbers: return "list.number"
            case .quote: return "text.quote"
            case .code: return "chevron.left.forwardslash.chevron.right"
            }
        }
    }

    public struct Result: Sendable, Equatable {
        public var text: String
        public var selection: Range<Int>

        public init(text: String, selection: Range<Int>) {
            self.text = text
            self.selection = selection
        }
    }

    // MARK: What a field calls

    /// `command` on the selection; again takes it off.
    public static func apply(_ command: Command, to text: String, selection: Range<Int>) -> Result {
        let t = Units(text)
        let s = max(0, min(selection.lowerBound, t.count)), e = max(s, min(selection.upperBound, t.count))
        switch command {
        case .link: return link(t, s, e)
        case .list, .numbers, .quote: return blocks(t, s, e, command)
        case .code where t.touched(s, e).count > 1: return codeBlock(t, s, e)
        default: return inline(t, s, e, Mark(command))
        }
    }

    /// Return in a list or a quote: the next item, or the end of the list on
    /// an empty one. Nil: an ordinary line break.
    public static func newline(in text: String, selection: Range<Int>) -> Result? {
        let t = Units(text)
        let s = max(0, min(selection.lowerBound, t.count)), e = max(s, min(selection.upperBound, t.count))
        let p = t.parse(t.line(at: s))
        guard p.item != nil || !p.quote.isEmpty, s >= p.content, !t.inFence(p.start) else { return nil }
        if s == e, p.blank { // an empty item: the list ends here (an item of a quote: the quote goes on)
            let from = p.item != nil ? p.start + p.quote.count : p.start
            return Result(text: Units.string(t.u[..<from]) + Units.string(t.u[p.end...]), selection: from..<from)
        }
        var mark = ""
        if let i = p.item { mark = i.number.map { "\($0 + 1)\(i.sign)" } ?? i.sign; mark += i.gap }
        let put = "\n" + Units.string(p.quote) + Units.string(p.indent) + mark + (p.task.isEmpty ? "" : "[ ] ")
        var edits = [Edit(at: s, del: e - s, ins: put)]
        if let n = p.item?.number { // the items below move on by one, as long as they counted on
            var want = n + 1, empty = false
            var i = t.lineEnd(e) + 1
            while i <= t.count {
                let q = t.parse(t.line(at: i))
                if q.blank && q.item == nil {
                    if empty { break }
                    empty = true
                } else {
                    empty = false
                    let deeper = q.quote == p.quote && q.indent.count > p.indent.count
                    if !deeper {
                        guard q.quote == p.quote, q.indent == p.indent, q.item?.number == want else { break }
                        edits.append(Edit(at: q.at, del: String(want).utf16.count, ins: String(want + 1)))
                        want += 1
                    }
                }
                i = q.end + 1
            }
        }
        let caret = s + put.utf16.count
        return Result(text: run(t, edits, 0, 0).text, selection: caret..<caret)
    }

    /// The commands that are on at the selection (the bar's pressed buttons).
    public static func active(in text: String, selection: Range<Int>) -> Set<Command> {
        let t = Units(text)
        let s = max(0, min(selection.lowerBound, t.count)), e = max(s, min(selection.upperBound, t.count))
        var on: Set<Command> = []
        let a = t.lineStart(s), b = t.lineEnd(s)
        if e <= b {
            for c in [Command.bold, .italic, .strike, .code] {
                let m = Mark(c)
                if spans(t, a, b, m).contains(where: { $0.holds(s, e) })
                    || (s == e && (emptyPair(t, a, b, s, m) || pastSpace(t, a, s, m) != nil)) { on.insert(c) }
            }
            if linkAt(t, s, e) != nil { on.insert(.link) }
        }
        let lines = t.touched(s, e).map { t.parse($0) }
        let full = lines.filter { lines.count == 1 || $0.item != nil || !$0.blank }
        if !full.isEmpty {
            if full.allSatisfy({ !$0.quote.isEmpty }) { on.insert(.quote) }
            if full.allSatisfy({ $0.item != nil && $0.item?.number == nil }) { on.insert(.list) }
            if full.allSatisfy({ $0.item?.number != nil }) { on.insert(.numbers) }
        }
        if t.inFence(a) { on.insert(.code) }
        return on
    }

    // MARK: How a line looks while it is written

    /// A stretch of a line as the field draws it: the marks quieter than the
    /// words, the words as they will read.
    public struct Styled: Sendable, Equatable {
        public enum Look: Sendable { case mark, bold, italic, strike, code }
        public var range: Range<Int>
        public var look: Look
    }

    /// The looks of one line (UTF-16 ranges in it; its text stays as typed).
    public static func looks(ofLine line: String) -> [Styled] {
        let t = Units(line)
        let end = t.lineEnd(0)
        var out: [Styled] = []
        func add(_ a: Int, _ b: Int, _ l: Styled.Look) { if b > a { out.append(Styled(range: a..<b, look: l)) } }
        if t.fence((0, end)) {
            add(0, end, .mark)
            return out
        }
        let p = t.parse((0, end))
        add(0, p.at, .mark)
        if p.item != nil { add(p.at, p.content, .mark) }
        let code = spans(t, 0, end, Mark(.code))
        for (c, look) in [(Command.code, Styled.Look.code), (.bold, .bold), (.italic, .italic), (.strike, .strike)] {
            let ks = look == .code ? code : spans(t, 0, end, Mark(c)).filter { k in !code.contains { k.open >= $0.from && k.open < $0.to || k.to >= $0.from && k.to < $0.to } }
            for k in ks {
                add(k.open, k.from, .mark)
                add(k.from, k.to, look)
                add(k.to, k.close, .mark)
            }
        }
        return out
    }

    // MARK: Words

    private struct Mark {
        let kind: Command
        let chars: [UInt16]
        let len: Int
        let add: String

        init(_ c: Command) {
            kind = c
            switch c {
            case .italic: (chars, len, add) = ([star, under], 1, "*")
            case .strike: (chars, len, add) = ([tilde], 2, "~~")
            case .code: (chars, len, add) = ([tick], 1, "`")
            default: (chars, len, add) = ([star, under], 2, "**")
            }
        }

        /// A run of n of its characters holds the mark: `*` 1, `**` 2, `***` both.
        func fits(_ n: Int) -> Bool {
            switch kind {
            case .italic: return n % 2 == 1
            case .code: return n == 1
            default: return n >= 2
            }
        }
    }

    /// A marked stretch of a line: the opening mark at `open`, the words
    /// `from..<to`, the closing mark `to..<close`.
    private struct Span {
        let open: Int, from: Int, to: Int, close: Int

        /// All of s..<e is marked (its marks may be selected with it; the
        /// caret is between them).
        func holds(_ s: Int, _ e: Int) -> Bool {
            e > s ? s >= open && e <= close && max(s, from) < min(e, to) : s >= from && s <= to
        }
    }

    private static func spans(_ t: Units, _ a: Int, _ b: Int, _ m: Mark) -> [Span] {
        var out: [Span] = []
        for c in m.chars {
            var open: Int?
            var i = a
            while i < b {
                guard t.u[i] == c else { i += 1; continue }
                var j = i
                while j < b, t.u[j] == c { j += 1 }
                if m.fits(j - i) {
                    let canClose = i > a && !t.space(i - 1) && !(c == under && t.word(j))
                    let canOpen = j < b && !t.space(j) && !(c == under && i > a && t.word(i - 1))
                    if let o = open, canClose {
                        out.append(Span(open: o - m.len, from: o, to: i, close: i + m.len))
                        open = nil
                    } else if canOpen {
                        open = j
                    }
                }
                i = j
            }
        }
        return out
    }

    /// `**|**`: the mark's own empty pair round the caret.
    private static func emptyPair(_ t: Units, _ a: Int, _ b: Int, _ s: Int, _ m: Mark) -> Bool {
        for c in m.chars {
            var l = 0, r = 0
            while s - l > a, t.u[s - l - 1] == c { l += 1 }
            while s + r < b, t.u[s + r] == c { r += 1 }
            if l == r, l > 0, m.fits(l) { return true }
        }
        return false
    }

    /// `**words |**`: a space typed last would keep the mark from closing (it
    /// is no mark after a space), so it goes behind the mark, and the caret
    /// with it.
    private static func pastSpace(_ t: Units, _ a: Int, _ s: Int, _ m: Mark) -> Result? {
        var x = s
        while x > a, t.u[x - 1] == blank || t.u[x - 1] == tab { x -= 1 }
        guard x < s, x > a, s + m.len <= t.count else { return nil }
        let mark = t.u[s..<(s + m.len)]
        guard let c = mark.first, m.chars.contains(c), mark.allSatisfy({ $0 == c }) else { return nil }
        let moved = Units(Array(t.u[..<x]) + mark + t.u[x..<s] + t.u[(s + m.len)...])
        guard spans(moved, a, moved.lineEnd(a), m).contains(where: { $0.to == x }) else { return nil }
        let caret = s + m.len
        return Result(text: Units.string(moved.u), selection: caret..<caret)
    }

    private static func inline(_ t: Units, _ s: Int, _ e: Int, _ m: Mark) -> Result {
        let a = t.lineStart(s)
        let len = m.len
        if s == e {
            let b = t.lineEnd(s)
            // an empty pair round the caret: taken away again
            if emptyPair(t, a, b, s, m) { return run(t, [Edit(at: s - len, del: 2 * len)], s, s) }
            if let out = pastSpace(t, a, s, m) { return out }
            if let k = spans(t, a, b, m).first(where: { s >= $0.from && s <= $0.to }) {
                if s == k.to { return Result(text: t.string, selection: k.close..<k.close) } // at its end: out of it
                return run(t, [Edit(at: k.open, del: len), Edit(at: k.to, del: len)], s, s)
            }
            if t.word(s - 1), t.word(s) {
                var x = s, y = s
                while t.word(x - 1) { x -= 1 }
                while t.word(y) { y += 1 }
                return run(t, [Edit(at: x, ins: m.add), Edit(at: y, ins: m.add)], s, s)
            }
            let caret = s + m.add.utf16.count
            return Result(text: run(t, [Edit(at: s, ins: m.add + m.add)], s, s).text, selection: caret..<caret)
        }
        // line by line: a mark doesn't reach over a line that is a paragraph or an item of its own
        struct Part { var x: Int, y: Int; let spans: [Span]; let on: Span? }
        var parts: [Part] = []
        for l in t.touched(s, e) {
            let p = t.parse(l)
            var x = max(s, p.content), y = min(e, l.end) // (never round an item's own mark)
            while x < y, t.space(x) { x += 1 }
            while y > x, t.space(y - 1) { y -= 1 }
            guard x < y else { continue }
            let ks = spans(t, l.start, l.end, m)
            parts.append(Part(x: x, y: y, spans: ks, on: ks.first { $0.holds(x, y) }))
        }
        guard !parts.isEmpty else { return Result(text: t.string, selection: s..<e) }
        var edits: [Edit] = []
        if parts.allSatisfy({ $0.on != nil }) {
            for p in parts { if let k = p.on { edits += unmark(t, k, max(p.x, k.from), min(p.y, k.to), m) } }
        } else {
            for i in parts.indices where parts[i].on == nil {
                for k in parts[i].spans where k.open < parts[i].y && k.close > parts[i].x { // reaches into one: that one becomes part of it
                    parts[i].x = min(parts[i].x, k.open)
                    parts[i].y = max(parts[i].y, k.close)
                    edits += [Edit(at: k.open, del: len), Edit(at: k.to, del: len)]
                }
                edits += [Edit(at: parts[i].x, ins: m.add), Edit(at: parts[i].y, ins: m.add)]
            }
        }
        return run(t, edits, parts[0].x, parts[parts.count - 1].y)
    }

    /// The edits that take the mark off s..<e inside its span: the whole
    /// span's, or the span split round the words.
    private static func unmark(_ t: Units, _ k: Span, _ s: Int, _ e: Int, _ m: Mark) -> [Edit] {
        let mark = Units.string(t.u[k.to..<k.close])
        var a = s, b = e
        while a > k.from, t.space(a - 1) { a -= 1 }
        while b < k.to, t.space(b) { b += 1 }
        return [a > k.from ? Edit(at: a, ins: mark) : Edit(at: k.open, del: m.len),
                b < k.to ? Edit(at: b, ins: mark) : Edit(at: k.to, del: m.len)]
    }

    // MARK: Lines

    private static func blocks(_ t: Units, _ s: Int, _ e: Int, _ kind: Command) -> Result {
        let lines = t.touched(s, e).map { t.parse($0) }
        let one = lines.count == 1
        let full = lines.filter { one || $0.item != nil || !$0.blank }
        let has: (Line) -> Bool = {
            switch kind {
            case .quote: return !$0.quote.isEmpty
            case .list: return $0.item != nil && $0.item?.number == nil
            default: return $0.item?.number != nil
            }
        }
        var edits: [Edit] = []
        if !full.isEmpty, full.allSatisfy(has) {
            for p in lines where has(p) {
                edits.append(kind == .quote ? Edit(at: p.start, del: p.firstQuote) : Edit(at: p.at, del: p.content - p.at))
            }
        } else if kind == .quote {
            for p in lines where p.quote.isEmpty { edits.append(Edit(at: p.start, ins: p.blank && !one ? ">" : "> ")) }
        } else {
            var next: [Int: Int] = [:] // indent → the number that comes
            if lines[0].start > 0 {
                let above = t.parse(t.line(at: lines[0].start - 1))
                if let n = above.item?.number, above.indent == lines[0].indent, above.quote == lines[0].quote { next[above.indent.count] = n + 1 }
            }
            for p in full {
                let depth = p.indent.count
                next = next.filter { $0.key <= depth }
                let n = next[depth] ?? 1
                next[depth] = n + 1
                edits.append(Edit(at: p.at, del: p.item != nil ? p.content - p.at - p.task.count : 0, ins: kind == .list ? "- " : "\(n). "))
            }
        }
        return run(t, edits, s, e)
    }

    private static func codeBlock(_ t: Units, _ s: Int, _ e: Int) -> Result {
        let lines = t.touched(s, e)
        let first = lines[0], last = lines[lines.count - 1]
        if first.start > 0, last.end < t.count {
            let above = t.line(at: first.start - 1), below = t.line(at: last.end + 1)
            if t.fence(above), t.fence(below) {
                return run(t, [Edit(at: above.start, del: first.start - above.start), Edit(at: last.end, del: below.end - last.end)], first.start, last.end)
            }
        }
        if lines.count > 2, t.fence(first), t.fence(last) {
            return run(t, [Edit(at: first.start, del: first.end + 1 - first.start), Edit(at: last.start - 1, del: last.end - last.start + 1)],
                       first.end + 1, last.start - 1)
        }
        return run(t, [Edit(at: first.start, ins: "```\n"), Edit(at: last.end, ins: "\n```")], first.start, last.end)
    }

    // MARK: Links

    /// The `[words](address)` round s..<e on its line (not a picture's).
    private static func linkAt(_ t: Units, _ s: Int, _ e: Int) -> (open: Int, close: Int, words: Range<Int>)? {
        let end = t.lineEnd(s)
        var i = t.lineStart(s)
        while i < end {
            guard t.u[i] == 0x5B /* [ */, let r = t.first(of: 0x5D, stop: [0x5B], from: i + 1, to: end), r + 1 < end, t.u[r + 1] == 0x28,
                  let p = t.first(of: 0x29, stop: [0x28], from: r + 2, to: end) else { i += 1; continue }
            let picture = i > 0 && t.u[i - 1] == 0x21
            let close = p + 1
            if !picture, s >= i, e <= close, !(s == e && (s == i || s == close)) { return (i, close, (i + 1)..<r) }
            i = close
        }
        return nil
    }

    private static func link(_ t: Units, _ s0: Int, _ e0: Int) -> Result {
        var s = s0, e = e0
        if let at = linkAt(t, s, e) {
            let words = t.u[at.words]
            return Result(text: Units.string(t.u[..<at.open] + words + t.u[at.close...]), selection: at.open..<(at.open + words.count))
        }
        if s == e, t.word(s - 1), t.word(s) {
            while t.word(s - 1) { s -= 1 }
            while t.word(e) { e += 1 }
        }
        while s < e, t.space(s) { s += 1 }
        while e > s, t.space(e - 1) { e -= 1 }
        let words = Units.string(t.u[s..<e])
        let low = words.lowercased()
        let address = !words.contains(where: \.isWhitespace) && ["https://", "http://", "mailto:", "www."].contains { low.hasPrefix($0) && low.utf16.count > $0.utf16.count }
        let put = address ? "[](\(words))" : "[\(words)]()"
        let caret = s + (address || words.isEmpty ? 1 : put.utf16.count - 1)
        return Result(text: Units.string(t.u[..<s]) + put + Units.string(t.u[e...]), selection: caret..<caret)
    }

    // MARK: The text

    private static let star: UInt16 = 0x2A, under: UInt16 = 0x5F, tilde: UInt16 = 0x7E, tick: UInt16 = 0x60
    fileprivate static let blank: UInt16 = 0x20, tab: UInt16 = 0x09, line: UInt16 = 0x0A

    private struct Edit {
        var at: Int
        var del = 0
        var ins = ""
    }

    /// The edits done. A start moves past what is put in at it, an end stays
    /// before it, so the marks stay outside.
    private static func run(_ t: Units, _ edits: [Edit], _ s: Int, _ e: Int) -> Result {
        let es = edits.enumerated().sorted {
            ($0.element.at, $0.element.del > 0 ? 1 : 0, $0.offset) < ($1.element.at, $1.element.del > 0 ? 1 : 0, $1.offset)
        }.map(\.element)
        var out: [UInt16] = []
        out.reserveCapacity(t.count + 32)
        var i = 0
        for x in es {
            out += t.u[i..<max(i, x.at)]
            out += Array(x.ins.utf16)
            i = x.at + x.del
        }
        out += t.u[i...]
        func move(_ p: Int, start: Bool) -> Int {
            var q = p
            for x in es {
                let n = x.ins.utf16.count, end = x.at + x.del
                if end < p || (end == p && (x.del > 0 || start)) { q += n - x.del } else if x.at < p { q += x.at - p + (start ? n : 0) }
            }
            return q
        }
        let a = move(s, start: true)
        let b = e > s ? max(a, move(e, start: false)) : a
        return Result(text: Units.string(out), selection: a..<b)
    }

    fileprivate struct Line {
        let start: Int, end: Int
        /// The quote's marks, and how much of them is the first level.
        let quote: ArraySlice<UInt16>, firstQuote: Int
        let indent: ArraySlice<UInt16>
        let item: (sign: String, number: Int?, gap: String)?
        let task: ArraySlice<UInt16>
        /// Where an item's mark is or would be, and where the words begin.
        let at: Int, content: Int
        let blank: Bool
    }

    /// The text as UTF-16 units.
    fileprivate struct Units {
        let u: [UInt16]
        var count: Int { u.count }
        var string: String { Units.string(u) }

        init(_ s: String) { u = Array(s.utf16) }
        init(_ u: [UInt16]) { self.u = u }

        static func string(_ s: some Collection<UInt16>) -> String { String(decoding: s, as: UTF16.self) }

        func lineStart(_ i: Int) -> Int {
            var x = i
            while x > 0, u[x - 1] != MarkdownEdit.line { x -= 1 }
            return x
        }

        func lineEnd(_ i: Int) -> Int {
            var x = i
            while x < u.count, u[x] != MarkdownEdit.line { x += 1 }
            return x
        }

        func line(at i: Int) -> (start: Int, end: Int) { (lineStart(i), lineEnd(i)) }

        func first(of c: UInt16, stop: [UInt16], from: Int, to: Int) -> Int? {
            var i = from
            while i < to {
                if u[i] == c { return i }
                if stop.contains(u[i]) { return nil }
                i += 1
            }
            return nil
        }

        /// White space (or off the text).
        func space(_ i: Int) -> Bool {
            guard u.indices.contains(i) else { return true }
            guard let s = Unicode.Scalar(u[i]) else { return false }
            return s.properties.isWhitespace || s == "\u{FEFF}"
        }

        /// A letter of a script that puts spaces between its words: only there
        /// is "the word the caret is in" a word (a run of kana and kanji is a
        /// sentence).
        func word(_ i: Int) -> Bool {
            guard u.indices.contains(i) else { return false }
            let c = u[i]
            var cp = UInt32(c)
            if UTF16.isLeadSurrogate(c), i + 1 < u.count, UTF16.isTrailSurrogate(u[i + 1]) {
                cp = 0x10000 + ((UInt32(c) - 0xD800) << 10) + (UInt32(u[i + 1]) - 0xDC00)
            } else if UTF16.isTrailSurrogate(c), i > 0, UTF16.isLeadSurrogate(u[i - 1]) {
                cp = 0x10000 + ((UInt32(u[i - 1]) - 0xD800) << 10) + (UInt32(c) - 0xDC00)
            }
            if cp >= 0x2E80 || (0x0E00..<0x0F00).contains(cp) || (0x1000..<0x10A0).contains(cp) || (0x1780..<0x1800).contains(cp) { return false }
            guard let s = Unicode.Scalar(cp) else { return false }
            switch s.properties.generalCategory {
            case .uppercaseLetter, .lowercaseLetter, .titlecaseLetter, .modifierLetter, .otherLetter, .decimalNumber, .letterNumber, .otherNumber,
                 .nonspacingMark, .spacingMark, .enclosingMark: return true
            default: return false
            }
        }

        /// The lines the selection touches (one that ends at a line's start
        /// doesn't touch it).
        func touched(_ s: Int, _ e: Int) -> [(start: Int, end: Int)] {
            var out: [(start: Int, end: Int)] = []
            var i = lineStart(s)
            while true {
                let end = lineEnd(i)
                out.append((i, end))
                i = end + 1
                if i > u.count || i > e || (i == e && e > s) { return out }
            }
        }

        func fence(_ l: (start: Int, end: Int)) -> Bool {
            var i = l.start
            while i < l.end, i - l.start < 3, u[i] == MarkdownEdit.blank || u[i] == MarkdownEdit.tab { i += 1 }
            guard i + 3 <= l.end else { return false }
            return u[i..<(i + 3)].allSatisfy { $0 == tick } || u[i..<(i + 3)].allSatisfy { $0 == tilde }
        }

        func inFence(_ start: Int) -> Bool {
            var on = false
            var i = 0
            while i < start {
                let l = (start: i, end: lineEnd(i))
                if fence(l) { on.toggle() }
                i = l.end + 1
            }
            return on
        }

        /// What a line begins with: the quote's marks, the indent, an item's
        /// mark (with its tick box), and where its words begin.
        func parse(_ l: (start: Int, end: Int)) -> Line {
            let gap: (UInt16) -> Bool = { $0 == MarkdownEdit.blank || $0 == MarkdownEdit.tab }
            var i = l.start, firstQuote = 0
            while true {
                var j = i
                while j < l.end, j - i < 3, gap(u[j]) { j += 1 }
                guard j < l.end, u[j] == 0x3E else { break }
                j += 1
                if j < l.end, gap(u[j]) { j += 1 }
                if firstQuote == 0 { firstQuote = j - l.start }
                i = j
            }
            let quote = u[l.start..<i]
            var at = i
            while at < l.end, gap(u[at]) { at += 1 }
            let indent = u[i..<at]
            var item: (sign: String, number: Int?, gap: String)?
            var content = at, task = u[at..<at]
            var j = at
            if j < l.end, u[j] == 0x2D || u[j] == star || u[j] == 0x2B {
                j += 1
                let g = j
                while j < l.end, gap(u[j]) { j += 1 }
                if j > g { item = (Units.string(u[at..<g]), nil, Units.string(u[g..<j])); content = j }
            } else {
                while j < l.end, j - at < 9, (0x30...0x39).contains(u[j]) { j += 1 }
                if j > at, j < l.end, u[j] == 0x2E || u[j] == 0x29, let n = Int(Units.string(u[at..<j])) {
                    let sign = Units.string(u[j...j])
                    j += 1
                    let g = j
                    while j < l.end, gap(u[j]) { j += 1 }
                    if j > g { item = (sign, n, Units.string(u[g..<j])); content = j }
                }
            }
            if item != nil, content + 4 <= l.end, u[content] == 0x5B, u[content + 2] == 0x5D, gap(u[content + 3]),
               [0x20, 0x78, 0x58].contains(u[content + 1]) {
                var k = content + 3
                while k < l.end, gap(u[k]) { k += 1 }
                task = u[content..<k]
                content = k
            }
            return Line(start: l.start, end: l.end, quote: quote, firstQuote: firstQuote, indent: indent, item: item, task: task, at: at,
                        content: content, blank: (content..<l.end).allSatisfy { space($0) })
        }
    }
}

/// The part of a text that changed: what a text view replaces, so its undo
/// and the rest of its text stay as they are.
public struct TextChange: Sendable, Equatable {
    /// In the old text, in UTF-16 units.
    public var range: Range<Int>
    public var replacement: String

    public init(_ range: Range<Int>, _ replacement: String) {
        self.range = range
        self.replacement = replacement
    }

    /// Nil when nothing changed. Never cuts a surrogate pair or a grapheme.
    public init?(from old: String, to new: String) {
        guard old != new else { return nil }
        let a = Array(old), b = Array(new)
        var p = 0, q = 0
        while p < a.count, p < b.count, a[p] == b[p] { p += 1 }
        while q < a.count - p, q < b.count - p, a[a.count - 1 - q] == b[b.count - 1 - q] { q += 1 }
        let start = a[..<p].reduce(0) { $0 + $1.utf16.count }
        let gone = a[p..<(a.count - q)].reduce(0) { $0 + $1.utf16.count }
        range = start..<(start + gone)
        replacement = String(b[p..<(b.count - q)])
    }

    public func applied(to text: String) -> String {
        let u = Array(text.utf16)
        let a = min(range.lowerBound, u.count), b = min(range.upperBound, u.count)
        return String(decoding: u[..<a] + Array(replacement.utf16) + u[b...], as: UTF16.self)
    }
}
