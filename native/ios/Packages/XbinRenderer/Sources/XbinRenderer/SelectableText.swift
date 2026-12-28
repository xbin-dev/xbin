#if canImport(UIKit)
#if canImport(CoreText)
import CoreText
#endif
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

// Words a person selects (D419): text and documents drawn by a text view that
// can't be edited, so a selection goes across paragraphs, headings, lists and
// quotes, and the tile's own items stand in its menu, before Copy. Used only
// where a tile asks for it (`markdown` `selectable`, a `selectionMenu`):
// everything else keeps SwiftUI's Text. The lines come from MarkdownFlow
// (tested on Linux); here they become an attributed string that looks as
// MarkdownView's stacks do.

/// The menu over selected words, and what a tap on a link does.
struct WordsMenu {
    var items: [SelectionItem] = []
    /// An item was chosen for these words.
    var choose: @MainActor (_ id: String, _ text: String) -> Void = { _, _ in }
    var link: (@MainActor (URL) -> Void)?

    /// A node's own: its `selectionMenu`, `selection` and `link` events.
    @MainActor
    init(_ node: XbinNode, _ cx: XbinRenderContext?) {
        items = SelectionMenu.items(node.props)
        choose = { id, text in cx?.emit(node, "selection", SelectionMenu.payload(id, text)) }
        link = { url in cx?.link(url, in: node) }
    }

    init(link: (@MainActor (URL) -> Void)? = nil) { self.link = link }
}

/// Text as it is given to the view.
struct Words {
    /// One paragraph as it is read out.
    struct Line {
        var range: NSRange
        var spoken: String
        /// As it is copied, where that is something else.
        var plain: String?
        var heading = false
        var links: [(words: String, url: URL)] = []
        /// What of it is highlighted (D433), in reading order.
        var marks: [(range: NSRange, words: String, look: MarkLook)] = []
    }

    /// A quote's bar beside lines, or a rule in place of one.
    struct Mark {
        enum Kind { case bar, rule }
        var kind: Kind
        var lines: ClosedRange<Int>
        var x: CGFloat
        /// The bar comes from the piece above, or goes on into the one below.
        var fromTop = false
    }

    var text = NSAttributedString(string: "")
    var lines: [Line] = []
    var marks: [Mark] = []
    /// The room above the first line.
    var above: CGFloat = 0
    /// The room a text view leaves under its last line for the next one, and
    /// SwiftUI's Text does not (its font's leading).
    var below: CGFloat = 0
}

extension NSAttributedString.Key {
    /// What a stretch is in plain text, where that isn't its characters (a task's box).
    static let xbinPlain = NSAttributedString.Key("xbin.plain")
    /// The number of the change a stretch belongs to (`edits`).
    static let xbinChange = NSAttributedString.Key("xbin.change")
}

// MARK: - The look

/// Fonts and colours of a text view, as SwiftUI's Text has them.
struct WordsLook: Equatable {
    var size: DynamicTypeSize
    var muted = false
    var scheme: ColorScheme = .light
    var direction: LayoutDirection = .leftToRight

    init(_ e: EnvironmentValues) {
        size = e.dynamicTypeSize
        muted = e.xbinMuted
        scheme = e.colorScheme
        direction = e.layoutDirection
    }

    private var traits: UITraitCollection { UITraitCollection(preferredContentSizeCategory: UIContentSizeCategory(size)) }

    func font(_ style: UIFont.TextStyle, bold: Bool = false, italic: Bool = false, mono: Bool = false) -> UIFont {
        var d = UIFontDescriptor.preferredFontDescriptor(withTextStyle: style, compatibleWith: traits)
        if mono, let m = d.withDesign(.monospaced) { d = m }
        var t: UIFontDescriptor.SymbolicTraits = d.symbolicTraits
        if bold { t.insert(.traitBold) }
        if italic { t.insert(.traitItalic) }
        if bold || italic, let e = d.withSymbolicTraits(t) { d = e }
        return UIFont(descriptor: d, size: 0)
    }

    /// A `text` node's role (``XbinFont/font(_:)``).
    func font(_ role: XbinTypeRole, mono: Bool = false) -> UIFont {
        let styles: [XbinTypeRole: UIFont.TextStyle] = [.title: .title1, .title2: .title2, .title3: .title3, .headline: .headline, .body: .body,
                                                        .callout: .callout, .subheadline: .subheadline, .footnote: .footnote,
                                                        .caption: .caption1, .caption2: .caption2]
        if let style = styles[role] { return font(style, mono: mono) }
        let large = role == .largeTitle
        return UIFontMetrics(forTextStyle: large ? .largeTitle : .body)
            .scaledFont(for: XbinFont.uiFont(large ? XbinFaces.display : XbinFaces.mono, size: large ? 34 : 17, monospaced: !large), compatibleWith: traits)
    }

    /// The text colour, or the muted one in a muted row; `quoted`: a step quieter.
    func color(quoted: Bool = false) -> UIColor {
        XbinColor.uiShade(quoted ? (muted ? XbinPalette.subtle : XbinPalette.muted) : (muted ? XbinPalette.muted : XbinPalette.text))
    }

    func color(_ tone: XbinTone?) -> UIColor {
        switch tone {
        case nil: return color()
        case .muted?: return color(quoted: true)
        case .accent?: return XbinColor.uiShade(XbinPalette.accent)
        case .ok?: return XbinColor.uiShade(XbinPalette.ok)
        case .warn?: return XbinColor.uiShade(XbinPalette.warn)
        case .danger?: return XbinColor.uiShade(XbinPalette.danger)
        }
    }

    /// Text begins at the reading direction's side, as SwiftUI's does, whatever script it is in.
    var paragraph: NSMutableParagraphStyle {
        let p = NSMutableParagraphStyle()
        p.alignment = direction == .rightToLeft ? .right : .left
        return p
    }
}

// MARK: - Building

@MainActor
enum WordsBuilder {
    /// Plain text of a `text` node or a message; with `links`, its links are links.
    static func plain(_ s: String, font: UIFont, color: UIColor, links: Bool, marks: [TextMark] = [], look: WordsLook) -> Words {
        let out = NSMutableAttributedString(string: s, attributes: [.font: font, .foregroundColor: color, .paragraphStyle: look.paragraph])
        var line = Words.Line(range: NSRange(location: 0, length: out.length), spoken: s)
        if links {
            for l in LinkMemo.shared.links(s) {
                guard let url = URL(string: l.href) else { continue }
                let r = NSRange(location: l.range.lowerBound, length: l.range.count)
                out.addAttributes(linked(url), range: r)
                line.links.append((out.attributedSubstring(from: r).string, url))
            }
        }
        for m in marks where m.range.upperBound <= out.length {
            let r = NSRange(location: m.range.lowerBound, length: m.range.count)
            // (a link in it stays one, and answers the tap)
            var free: [NSRange] = []
            out.enumerateAttribute(.link, in: r) { v, part, _ in if v == nil { free.append(part) } }
            out.addAttributes([.backgroundColor: XbinColor.uiShade(XbinPalette.mark(m.look.tone)), .foregroundColor: XbinColor.uiShade(XbinPalette.text)], range: r)
            for part in free { out.addAttributes(tapped(m.look), range: part) }
            line.marks.append((r, out.attributedSubstring(from: r).string, m.look))
        }
        return Words(text: out, lines: [line], below: font.leading)
    }

    private static func linked(_ url: URL) -> [NSAttributedString.Key: Any] {
        [.link: url, .foregroundColor: XbinColor.uiShade(XbinPalette.accent), .underlineStyle: NSUnderlineStyle.single.rawValue]
    }

    /// What a highlight that answers a tap has besides its tint.
    private static func tapped(_ m: MarkLook) -> [NSAttributedString.Key: Any] {
        guard let url = m.url else { return [:] }
        return [.textItemTag: url.absoluteString, .underlineStyle: NSUnderlineStyle.single.rawValue, .underlineColor: XbinColor.uiShade(XbinPalette.muted)]
    }

    /// Lines of a document as one text. `joined`: how many of the first
    /// line's leads come from the piece above it.
    static func flow(_ flow: [FlowLine], joined: Int, look: WordsLook) -> Words {
        let out = NSMutableAttributedString(string: "")
        var words = Words(above: CGFloat(flow.first?.above ?? 0))
        var bars: [Int: Int] = [:] // depth → the first line of the quote that is open there
        func close(_ depth: Int, at line: Int, x: CGFloat) {
            if let from = bars.removeValue(forKey: depth) {
                words.marks.append(Words.Mark(kind: .bar, lines: from...line, x: x, fromTop: from == 0 && depth < joined))
            }
        }
        var leading: CGFloat = 0 // under the last line of the paragraph before
        var xs: [CGFloat] = [] // where each lead of the line before began
        var before: [FlowLead] = []
        for (n, l) in flow.enumerated() {
            let base = l.quoted ? look.color(quoted: true) : look.color()
            let start = out.length
            // what stands before the words: each lead's room, the shown markers in it
            var x: CGFloat = 0, at: [CGFloat] = [], first: CGFloat = 0
            var tabs: [NSTextTab] = []
            let marks = NSMutableAttributedString(string: "")
            for lead in l.leads {
                at.append(x)
                switch lead {
                case .quote:
                    x += 13
                case .item(let marker, let shown):
                    let m = mark(marker, look: look)
                    if shown {
                        if marks.length == 0 { first = x }
                        marks.append(m)
                        marks.append(NSAttributedString(string: "\t", attributes: [.font: look.font(.body)]))
                    }
                    x += ceil(m.size().width) + 6
                    if shown { tabs.append(NSTextTab(textAlignment: look.direction == .rightToLeft ? .right : .left, location: x)) }
                }
            }
            out.append(marks)
            let style = look.paragraph
            style.headIndent = x
            style.firstLineHeadIndent = marks.length == 0 ? x : first
            style.tabStops = tabs
            style.paragraphSpacingBefore = n == 0 ? 0 : max(0, CGFloat(l.above) - leading)
            var line = Words.Line(range: NSRange(location: start, length: 0), spoken: l.spoken, plain: l.plain)
            switch l.kind {
            case .rule:
                style.minimumLineHeight = 9
                style.maximumLineHeight = 9
                out.append(NSAttributedString(string: " ", attributes: [.font: look.font(.caption2)]))
                words.marks.append(Words.Mark(kind: .rule, lines: n...n, x: x))
                leading = 0
            case .heading(let level):
                let f = Self.heading(level)
                append(l.runs, to: out, style: f.style, bold: f.bold, code: f.style, color: level >= 6 ? look.color(quoted: true) : look.color(), look: look, line: &line)
                line.heading = true
                leading = look.font(f.style, bold: f.bold).leading
            case .body:
                append(l.runs, to: out, style: .body, bold: false, code: .subheadline, color: base, look: look, line: &line)
                leading = look.font(.body).leading
            }
            line.range.length = out.length - start
            if n + 1 < flow.count { out.append(NSAttributedString(string: "\n", attributes: [.font: look.font(.body)])) }
            out.addAttribute(.paragraphStyle, value: style, range: NSRange(location: start, length: out.length - start))
            words.lines.append(line)
            // the bars of the quotes it is in
            let kept = zip(l.leads, before).prefix { Self.same($0, $1) }.count
            for d in bars.keys.sorted(by: >) where d >= kept || d >= l.leads.count || l.leads[d] != .quote { close(d, at: n - 1, x: xs[d]) }
            for (d, lead) in l.leads.enumerated() where lead == .quote && bars[d] == nil { bars[d] = n }
            xs = at
            before = l.leads
        }
        for d in bars.keys.sorted(by: >) { close(d, at: flow.count - 1, x: xs[d]) }
        words.text = out
        words.below = leading
        return words
    }

    /// One container, not two of a kind that follow each other: an item's
    /// marker is shown on its first line only.
    static func same(_ a: FlowLead, _ b: FlowLead) -> Bool {
        switch (a, b) {
        case (.quote, .quote): return true
        case (.item(let m, let shown), .item(let n, _)): return m == n && !shown
        default: return false
        }
    }

    /// How many leads a piece shares with the one above it.
    static func joined(_ piece: FlowPiece, after: FlowPiece?) -> Int {
        guard let after else { return 0 }
        let last: [FlowLead]
        if case .text(let lines) = after { last = lines.last?.leads ?? [] } else { last = after.leads }
        return zip(piece.leads, last).prefix { same($0, $1) }.count
    }

    private static func heading(_ level: Int) -> (style: UIFont.TextStyle, bold: Bool) {
        switch level {
        case 1: return (.title2, true)
        case 2: return (.title3, true)
        case 3: return (.headline, false)
        case 4: return (.subheadline, true)
        default: return (.footnote, true)
        }
    }

    /// A list's marker, as MarkdownListView draws it.
    private static func mark(_ m: FlowMarker, look: WordsLook) -> NSAttributedString {
        switch m {
        case .text(let s):
            let f = look.font(.body)
            let digits = f.fontDescriptor.addingAttributes([.featureSettings: [[UIFontDescriptor.FeatureKey.type: kNumberSpacingType,
                                                                                UIFontDescriptor.FeatureKey.selector: kMonospacedNumbersSelector]]])
            return NSAttributedString(string: s, attributes: [.font: UIFont(descriptor: digits, size: 0), .foregroundColor: XbinColor.uiShade(XbinPalette.muted)])
        case .task(let checked):
            let f = look.font(.body)
            let image = UIImage(systemName: checked ? "checkmark.square.fill" : "square", withConfiguration: UIImage.SymbolConfiguration(font: f))
            let a = NSMutableAttributedString(attributedString: NSAttributedString(attachment: NSTextAttachment(image: image ?? UIImage())))
            // (a symbol in text takes the text's colour)
            a.addAttributes([.xbinPlain: m.plain, .font: f, .foregroundColor: XbinColor.uiShade(checked ? XbinPalette.accent : XbinPalette.muted)],
                            range: NSRange(location: 0, length: a.length))
            return a
        }
    }

    private static func append(_ runs: [MarkdownRun], to out: NSMutableAttributedString, style: UIFont.TextStyle, bold: Bool, code: UIFont.TextStyle,
                               color: UIColor, look: WordsLook, line: inout Words.Line) {
        for run in runs {
            var a: [NSAttributedString.Key: Any] = [
                .font: look.font(run.code ? code : style, bold: bold || run.strong, italic: run.emphasis, mono: run.code), .foregroundColor: color,
            ]
            if run.strikethrough { a[.strikethroughStyle] = NSUnderlineStyle.single.rawValue }
            if run.code { a[.backgroundColor] = XbinColor.uiShade(XbinPalette.hover) }
            if let href = run.link, let url = URL(string: href) {
                a.merge(linked(url)) { _, new in new }
                line.links.append((run.text, url))
            }
            if let m = run.mark {
                a[.backgroundColor] = XbinColor.uiShade(XbinPalette.mark(m.tone))
                a[.foregroundColor] = XbinColor.uiShade(XbinPalette.text)
                if a[.link] == nil { a.merge(tapped(m)) { _, new in new } }
                line.marks.append((NSRange(location: out.length, length: run.text.utf16.count), run.text, m))
            }
            // a break inside of a paragraph is no end of it
            out.append(NSAttributedString(string: run.text.replacingOccurrences(of: "\n", with: "\u{2028}"), attributes: a))
        }
    }
}

/// The links of the plain texts on screen, found once (NSDataDetector takes
/// a while on a long one, and a view's body runs often).
@MainActor
final class LinkMemo {
    static let shared = LinkMemo()
    private var found: [String: [TextLink]] = [:]
    private var order: [String] = []

    func links(_ s: String) -> [TextLink] {
        if let l = found[s] { return l }
        let l = TextLinks.find(in: s)
        found[s] = l
        order.append(s)
        if order.count > 200 { found[order.removeFirst()] = nil }
        return l
    }
}

// MARK: - The text view

/// A text view that shows words and lets them be selected, never edited.
final class WordsView: UITextView {
    var words = Words()
    var menu = WordsMenu()
    /// The change in focus (`edits`), outlined.
    var outlined: Int? { didSet { if outlined != oldValue { setNeedsLayout() } } }
    private var marks: [UIView] = []
    private var outline: [UIView] = []
    private var heights: [CGFloat: CGSize] = [:]
    private var read: [UIAccessibilityElement]?
    /// Something else reads the words out (`edits`).
    var spoken: (@MainActor (WordsView) -> [UIAccessibilityElement])?

    override init(frame: CGRect, textContainer: NSTextContainer?) {
        super.init(frame: frame, textContainer: textContainer)
        isEditable = false
        isScrollEnabled = false
        backgroundColor = .clear
        textContainerInset = .zero
        self.textContainer.lineFragmentPadding = 0
        linkTextAttributes = [:] // (a link has its look in the text, where a highlight's goes over it: these would go over both)
        tintColor = XbinColor.uiTint
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    func show(_ w: Words) {
        words = w
        textContainerInset.top = w.above
        attributedText = w.text
        superview?.setNeedsLayout()
        forget()
    }

    func forget() {
        heights = [:]
        read = nil
        invalidateIntrinsicContentSize()
        setNeedsLayout()
    }

    /// Its size at a width: as wide as its longest line, no wider than given.
    func fitted(_ width: CGFloat) -> CGSize {
        if let s = heights[width] { return s }
        let s = sizeThatFits(CGSize(width: width, height: .greatestFiniteMagnitude))
        let fitted = CGSize(width: min(width, ceil(s.width)), height: ceil((s.height - words.below) * 3) / 3)
        heights[width] = fitted
        return fitted
    }

    // MARK: Plain text

    /// The words of a range as plain text: a task's box as `[x]`, a break as a new line.
    func plain(_ range: NSRange) -> String {
        guard range.length > 0, NSMaxRange(range) <= textStorage.length else { return "" }
        var out = ""
        textStorage.enumerateAttribute(.xbinPlain, in: range) { v, r, _ in
            out += (v as? String) ?? textStorage.attributedSubstring(from: r).string
        }
        return out.replacingOccurrences(of: "\u{2028}", with: "\n").replacingOccurrences(of: "\t", with: " ")
    }

    override func copy(_ sender: Any?) {
        let s = plain(selectedRange)
        if !s.isEmpty { UIPasteboard.general.string = s }
    }

    // MARK: Where lines are

    /// The rectangles of a range, one a line.
    func rects(_ range: NSRange) -> [CGRect] {
        guard let m = textLayoutManager, let c = m.textContentManager,
              let from = c.location(c.documentRange.location, offsetBy: range.location),
              let to = c.location(from, offsetBy: range.length), let r = NSTextRange(location: from, end: to) else { return [] }
        m.ensureLayout(for: r)
        var out: [CGRect] = []
        m.enumerateTextSegments(in: r, type: .standard, options: [.rangeNotRequired]) { _, f, _, _ in
            let f = f.offsetBy(dx: textContainerInset.left, dy: textContainerInset.top)
            if let last = out.last, abs(last.midY - f.midY) < min(last.height, f.height) / 2 { out[out.count - 1] = last.union(f) } else { out.append(f) }
            return true
        }
        return out
    }

    override func layoutSubviews() {
        super.layoutSubviews()
        drawMarks()
        drawOutline()
    }

    private func drawMarks() {
        while marks.count > words.marks.count { marks.removeLast().removeFromSuperview() }
        while marks.count < words.marks.count {
            let v = UIView()
            v.isUserInteractionEnabled = false
            insertSubview(v, at: 0)
            marks.append(v)
        }
        for (v, m) in zip(marks, words.marks) {
            let top = rects(words.lines[m.lines.lowerBound].range).first ?? .zero, end = rects(words.lines[m.lines.upperBound].range).last ?? .zero
            var f: CGRect
            switch m.kind {
            case .bar:
                f = CGRect(x: m.x, y: m.fromTop ? 0 : top.minY, width: 3, height: end.maxY - (m.fromTop ? 0 : top.minY))
                v.backgroundColor = XbinColor.uiShade(XbinPalette.border)
                v.layer.cornerRadius = 1.5
            case .rule:
                let thin = 1 / max(1, traitCollection.displayScale)
                f = CGRect(x: m.x, y: top.minY + 4, width: bounds.width - m.x, height: thin)
                v.backgroundColor = .separator
            }
            if effectiveUserInterfaceLayoutDirection == .rightToLeft { f.origin.x = bounds.width - f.maxX }
            v.frame = f
        }
    }

    private func drawOutline() {
        var rects: [CGRect] = []
        if let i = outlined, let r = range(ofChange: i) { rects = self.rects(r).map { $0.insetBy(dx: -2, dy: -1) } }
        while outline.count > rects.count { outline.removeLast().removeFromSuperview() }
        while outline.count < rects.count {
            let v = UIView()
            v.isUserInteractionEnabled = false
            v.layer.borderWidth = 2
            v.layer.cornerRadius = 2
            addSubview(v)
            outline.append(v)
        }
        for (v, r) in zip(outline, rects) {
            v.layer.borderColor = XbinColor.uiShade(XbinPalette.accent).resolvedColor(with: traitCollection).cgColor
            v.frame = r
        }
    }

    // MARK: Changes (`edits`)

    func range(ofChange i: Int) -> NSRange? {
        var found: NSRange?
        textStorage.enumerateAttribute(.xbinChange, in: NSRange(location: 0, length: textStorage.length)) { v, r, _ in
            if v as? Int == i { found = found.map { NSUnionRange($0, r) } ?? r }
        }
        return found
    }

    /// The change under a point (a little beside it is still on it).
    func change(at p: CGPoint, of count: Int) -> Int? {
        var best: (Int, CGFloat)?
        for i in 0..<count {
            guard let r = range(ofChange: i) else { continue }
            for rect in rects(r) {
                let dx = max(rect.minX - p.x, 0, p.x - rect.maxX), dy = max(rect.minY - p.y, 0, p.y - rect.maxY)
                let d = max(dx, dy)
                if d <= 12, d < (best?.1 ?? .infinity) { best = (i, d) }
            }
        }
        return best?.0
    }

    // MARK: VoiceOver

    // A paragraph at a time, as SwiftUI's Text reads (a text view reads its
    // whole document in one go), each with its links, the tile's items and
    // Copy as actions.
    override var isAccessibilityElement: Bool {
        get { false }
        set {}
    }

    override var accessibilityElements: [Any]? {
        get {
            if let read { return read }
            let made = spoken?(self) ?? words.lines.filter { !$0.spoken.isEmpty }.map(element)
            read = made
            return made
        }
        set {}
    }

    private func element(_ l: Words.Line) -> UIAccessibilityElement {
        let e = WordsElement(self, l.range)
        e.accessibilityLabel = l.spoken
        e.accessibilityTraits = l.heading ? [.staticText, .header] : .staticText
        var actions = l.links.map { link in
            UIAccessibilityCustomAction(name: "Open \(link.words)") { [weak self] _ in
                self?.menu.link?(link.url)
                return true
            }
        }
        // what a highlight means is said after the words, and one that answers a tap is an action
        let meant = l.marks.compactMap { m in m.look.label.map { "\($0): \(m.words)" } }
        if !meant.isEmpty { e.accessibilityHint = meant.joined(separator: ", ") }
        actions += l.marks.compactMap { m in
            guard let url = m.look.url else { return nil }
            return UIAccessibilityCustomAction(name: m.look.label ?? m.words) { [weak self] _ in
                self?.menu.link?(url)
                return true
            }
        }
        let text = l.plain ?? l.spoken
        actions += menu.items.map { item in
            UIAccessibilityCustomAction(name: item.label) { [weak self] _ in
                self?.menu.choose(item.id, text)
                return true
            }
        }
        actions.append(UIAccessibilityCustomAction(name: "Copy") { _ in
            UIPasteboard.general.string = text
            return true
        })
        e.accessibilityCustomActions = actions
        return e
    }
}

/// A ``WordsView`` in the room SwiftUI's Text takes: without the leading
/// under its last line. The text view itself keeps that room and reaches out
/// of the box by it — a text view shorter than its text leaves the last line
/// out altogether.
final class WordsBox: UIView {
    let view = WordsView(frame: .zero, textContainer: nil)

    init() {
        super.init(frame: .zero)
        addSubview(view)
        setContentHuggingPriority(.defaultLow, for: .horizontal)
        setContentCompressionResistancePriority(.defaultLow, for: .horizontal)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    override func layoutSubviews() {
        super.layoutSubviews()
        view.frame = CGRect(x: 0, y: 0, width: bounds.width, height: bounds.height + ceil(view.words.below) + 1)
    }

    /// The size for what SwiftUI proposes.
    func fitted(_ proposal: ProposedViewSize) -> CGSize {
        if let w = proposal.width, w <= 0 { return CGSize(width: 0, height: view.fitted(1).height) }
        return view.fitted(proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? 10_000)
    }
}

/// A stretch of a ``WordsView`` as VoiceOver meets it.
final class WordsElement: UIAccessibilityElement {
    private let range: NSRange
    var activate: (@MainActor () -> Void)?

    init(_ view: WordsView, _ range: NSRange) {
        self.range = range
        super.init(accessibilityContainer: view)
    }

    override var accessibilityFrame: CGRect {
        get {
            guard let v = accessibilityContainer as? WordsView else { return .zero }
            let all = v.rects(range)
            guard let first = all.first else { return .zero }
            return UIAccessibility.convertToScreenCoordinates(all.dropFirst().reduce(first) { $0.union($1) }, in: v)
        }
        set {}
    }

    override func accessibilityActivate() -> Bool {
        guard let activate else { return false }
        activate()
        return true
    }
}

/// A ``WordsView`` in SwiftUI. It is built again only when what it shows
/// changed (`key`), so a selection outlives the tile's other updates.
struct WordsText<Key: Equatable>: UIViewRepresentable {
    let key: Key
    var lines = 0
    let menu: WordsMenu
    let build: @MainActor (WordsLook) -> Words

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WordsBox {
        let box = WordsBox()
        box.view.delegate = context.coordinator
        return box
    }

    func updateUIView(_ box: WordsBox, context: Context) {
        let c = context.coordinator, look = WordsLook(context.environment), v = box.view
        v.menu = menu
        if v.textContainer.maximumNumberOfLines != lines {
            v.textContainer.maximumNumberOfLines = lines
            v.textContainer.lineBreakMode = lines > 0 ? .byTruncatingTail : .byWordWrapping
            v.forget()
        }
        guard c.key != key || c.look != look else { return }
        c.key = key
        c.look = look
        v.show(build(look))
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: WordsBox, context: Context) -> CGSize? { uiView.fitted(proposal) }

    @MainActor
    final class Coordinator: NSObject, UITextViewDelegate {
        var key: Key?
        var look: WordsLook?

        func textView(_ v: UITextView, editMenuForTextIn range: NSRange, suggestedActions: [UIMenuElement]) -> UIMenu? {
            guard let v = v as? WordsView, range.length > 0, !v.menu.items.isEmpty else { return nil }
            let own = v.menu.items.map { item in
                UIAction(title: item.label, image: XbinIcons.symbol(item.icon).flatMap { UIImage(systemName: $0) }) { [weak v] _ in
                    guard let v else { return }
                    v.menu.choose(item.id, v.plain(range))
                }
            }
            return UIMenu(children: own + suggestedActions)
        }

        func textView(_ v: UITextView, primaryActionFor item: UITextItem, defaultAction: UIAction) -> UIAction? {
            let url: URL
            switch item.content {
            case .link(let u): url = u
            case .tag(let t): // a highlight
                guard let u = URL(string: t) else { return nil }
                url = u
            default: return nil
            }
            return UIAction { _ in (v as? WordsView)?.menu.link?(url) }
        }

        /// A long press on a link selects its words; no preview of where it goes.
        func textView(_ v: UITextView, menuConfigurationFor item: UITextItem, defaultMenu: UIMenu) -> UITextItem.MenuConfiguration? { nil }
    }
}

// MARK: - A document

/// Markdown whose text is selected across its paragraphs, looking as
/// ``MarkdownView`` does: text between code and tables is one text view.
struct SelectableMarkdown: View {
    let blocks: [MarkdownBlock]
    let menu: WordsMenu
    @Environment(\.xbinMuted) private var muted

    var body: some View {
        let pieces = MarkdownFlow.pieces(blocks)
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(pieces.enumerated()), id: \.offset) { i, piece in
                let joined = WordsBuilder.joined(piece, after: i > 0 ? pieces[i - 1] : nil)
                switch piece {
                case .text(let lines):
                    WordsText(key: piece, menu: menu) { WordsBuilder.flow(lines, joined: joined, look: $0) }
                case .block(let block, let leads, let above):
                    FlowBlock(block: block, leads: leads, above: above, joined: joined, link: menu.link)
                }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// Code or a table among the text, beside its quotes' bars and its item's marker.
private struct FlowBlock: View {
    let block: MarkdownBlock
    let leads: [FlowLead]
    let above: Double
    let joined: Int
    let link: (@MainActor (URL) -> Void)?

    var body: some View {
        let handler = link
        HStack(alignment: .firstTextBaseline, spacing: 0) {
            ForEach(Array(leads.enumerated()), id: \.offset) { _, lead in
                switch lead {
                case .quote:
                    Color.clear.frame(width: 13, height: 1)
                case .item(let marker, let shown):
                    marking(marker).opacity(shown ? 1 : 0).accessibilityHidden(!shown).padding(.trailing, 6)
                }
            }
            MarkdownBlockView(block: block).textSelection(.enabled)
        }
        .padding(.top, above)
        .overlay(alignment: .topLeading) {
            // the bars of the quotes it is in (a lone item's room before one is its marker's: rare, left out)
            ForEach(leads.indices.filter { leads[$0] == .quote }, id: \.self) { d in
                RoundedRectangle(cornerRadius: 1.5).fill(XbinColor.border).frame(width: 3)
                    .padding(.top, d < joined ? 0 : above)
                    .padding(.leading, CGFloat(leads[..<d].count { $0 == .quote }) * 13)
            }
        }
        .environment(\.openURL, OpenURLAction { url in
            MainActor.assumeIsolated { handler?(url) }
            return .handled
        })
    }

    @ViewBuilder
    private func marking(_ m: FlowMarker) -> some View {
        switch m {
        case .text(let s):
            Text(verbatim: s).monospacedDigit().foregroundStyle(XbinColor.muted)
        case .task(let checked):
            Image(systemName: checked ? "checkmark.square.fill" : "square")
                .foregroundStyle(checked ? XbinColor.accentText : XbinColor.muted)
                .accessibilityLabel(checked ? "done" : "to do")
        }
    }
}

// MARK: - A message's words

/// The words of a message's bubble: a tile's `links` and `selectionMenu`
/// (message rev 4) and `highlights` (rev 6) where it gives them, else SwiftUI's own text, selectable
/// within a block. What the tile gave is read from its node (the message's
/// id is its key): the app's own transcript has none.
struct MessageWords: View {
    let message: ChatMessage
    let onLink: (@MainActor (URL) -> Void)?
    /// False where a long press is something else (a message's menu).
    var selectable = true
    /// An item of the tile's was chosen for selected words (the sheet they are selected in goes).
    var chosen: (@MainActor () -> Void)?
    @Environment(\.xbin) private var cx

    var body: some View {
        let node = cx?.model.node(message.id)
        let menu = {
            var m = node.map { WordsMenu($0, cx) } ?? WordsMenu(link: onLink)
            if let chosen { m.choose = { [choose = m.choose] id, text in chosen(); choose(id, text) } }
            return m
        }()
        let offers = selectable && !menu.items.isEmpty
        let links = node?.props.bool("links") ?? false, marks = TextMark.list(node?.props["marks"])
        if let blocks = message.markdown {
            if offers && !message.streaming {
                SelectableMarkdown(blocks: blocks, menu: menu)
            } else {
                // Selectable as the plain text is (#34): within a block — a
                // paragraph, a list item, a cell —, SwiftUI's selection.
                MarkdownView(blocks: blocks, onLink: onLink)
                    .modifier(SelectableIf(on: selectable))
            }
        } else if offers {
            WordsText(key: "\(links)\(marks)\(message.text)", menu: menu) {
                WordsBuilder.plain(message.text, font: $0.font(.body), color: $0.color(), links: links, marks: marks, look: $0)
            }
        } else if links || !marks.isEmpty {
            LinkedText(text: message.text, links: links, marks: marks, link: menu.link)
                .fixedSize(horizontal: false, vertical: true)
                .modifier(SelectableIf(on: selectable))
        } else {
            Text(verbatim: message.text)
                .fixedSize(horizontal: false, vertical: true)
                .modifier(SelectableIf(on: selectable))
        }
    }
}

/// Plain text whose addresses and numbers are links (`links`), and parts of
/// it highlighted: SwiftUI's Text; a tap goes the way a markdown link's does.
struct LinkedText: View {
    let text: String
    var links = true
    var marks: [TextMark] = []
    let link: (@MainActor (URL) -> Void)?

    var body: some View {
        let handler = link
        Text(MarkdownText.plain(text, links: links ? LinkMemo.shared.links(text) : [], marks: marks))
            .environment(\.openURL, OpenURLAction { url in
                MainActor.assumeIsolated { handler?(url) }
                return .handled
            })
    }
}
#endif
