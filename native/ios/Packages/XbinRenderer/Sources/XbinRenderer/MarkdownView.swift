#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// Markdown tokens (tree.md §11) drawn natively: headings, paragraphs of
/// styled runs (built from the tokens' text, never parsed as markup), lists
/// with task boxes, horizontally scrolling code, quotes, tables as a
/// `Grid`, rules. A tapped link goes to `onLink` (nothing opens by itself).
/// Shared by the `markdown` primitive, markdown messages and the agent
/// screen.
public struct MarkdownView: View {
    public let blocks: [MarkdownBlock]
    public var onLink: (@MainActor (URL) -> Void)?

    public init(blocks: [MarkdownBlock], onLink: (@MainActor (URL) -> Void)? = nil) {
        self.blocks = blocks
        self.onLink = onLink
    }

    public var body: some View {
        let handler = onLink
        MarkdownBlocks(blocks: blocks, spacing: 10)
            .environment(\.openURL, OpenURLAction { url in
                MainActor.assumeIsolated { handler?(url) }
                return .handled
            })
    }
}

/// The styled text of inline tokens at a base font; code spans in `code`
/// (the base font monospaced when nil).
enum MarkdownText {
    static func attributed(_ inlines: [MarkdownInline], font: Font, code: Font? = nil) -> AttributedString {
        var out = AttributedString()
        for run in Markdown.runs(inlines) {
            var a = AttributedString(run.text)
            var f = run.code ? (code ?? font.monospaced()) : font
            if run.strong { f = f.bold() }
            if run.emphasis { f = f.italic() }
            a[AttributeScopes.SwiftUIAttributes.FontAttribute.self] = f
            if run.strikethrough {
                a[AttributeScopes.SwiftUIAttributes.StrikethroughStyleAttribute.self] = .single
            }
            if run.code {
                a[AttributeScopes.SwiftUIAttributes.BackgroundColorAttribute.self] = XbinColor.fill
            }
            if let href = run.link, let url = URL(string: href) {
                a[AttributeScopes.FoundationAttributes.LinkAttribute.self] = url
                a[AttributeScopes.SwiftUIAttributes.ForegroundColorAttribute.self] = XbinColor.accentText
                a[AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute.self] = .single
            }
            if let mark = run.mark { highlight(&a, mark) }
            out.append(a)
        }
        return out
    }

    /// Words as a highlighter leaves them (D433): in the text colour on the
    /// tone's tint; one that answers a tap underlined, a link in one too.
    static func highlight(_ a: inout AttributedString, _ mark: MarkLook) {
        a[AttributeScopes.SwiftUIAttributes.BackgroundColorAttribute.self] = XbinColor.mark(mark.tone)
        a[AttributeScopes.SwiftUIAttributes.ForegroundColorAttribute.self] = XbinColor.text
        a[AttributeScopes.AccessibilityAttributes.TextCustomAttribute.self] = [mark.spoken]
        if a[AttributeScopes.FoundationAttributes.LinkAttribute.self] == nil, let url = mark.url {
            a[AttributeScopes.FoundationAttributes.LinkAttribute.self] = url
            a[AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute.self] = Text.LineStyle(pattern: .solid, color: XbinColor.muted)
        }
    }

    /// Plain text with its links and highlights.
    static func plain(_ text: String, links: [TextLink], marks: [TextMark]) -> AttributedString {
        var out = AttributedString()
        for piece in TextMark.pieces(text, links: links, marks: marks) {
            var a = AttributedString(piece.text)
            if let url = piece.link.flatMap({ URL(string: $0) }) {
                a[AttributeScopes.FoundationAttributes.LinkAttribute.self] = url
                a[AttributeScopes.SwiftUIAttributes.ForegroundColorAttribute.self] = XbinColor.accentText
                a[AttributeScopes.SwiftUIAttributes.UnderlineStyleAttribute.self] = .single
            }
            if let mark = piece.mark { highlight(&a, mark) }
            out.append(a)
        }
        return out
    }

    static func heading(_ level: Int) -> Font {
        switch level {
        case 1: return Font.title2.bold()
        case 2: return Font.title3.bold()
        case 3: return Font.headline
        case 4: return Font.subheadline.bold()
        default: return Font.footnote.bold()
        }
    }
}

/// Blocks in a column.
struct MarkdownBlocks: View {
    let blocks: [MarkdownBlock]
    var spacing: CGFloat = 10

    var body: some View {
        VStack(alignment: .leading, spacing: spacing) {
            ForEach(Array(blocks.enumerated()), id: \.offset) { _, block in
                MarkdownBlockView(block: block)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// One block.
struct MarkdownBlockView: View {
    let block: MarkdownBlock
    /// In a muted row (D324): headings and quotes a step quieter.
    @Environment(\.xbinMuted) private var muted

    var body: some View {
        switch block {
        case .heading(let level, let inlines):
            Text(MarkdownText.attributed(inlines, font: MarkdownText.heading(level)))
                .foregroundStyle(level >= 6 ? Quiet.secondary(muted) : Quiet.text(muted))
                .padding(.top, level <= 2 ? 6 : 2)
                .accessibilityAddTraits(.isHeader)
        case .paragraph(let inlines):
            // Code spans a size down, as the reference draws them (0.86em):
            // SF Mono at the body size reads large beside the text, and at
            // the large sizes a span that no longer fit a line was
            // hyphenated ("CHECKOUT_IDLE_-TIMEOUT").
            Text(MarkdownText.attributed(inlines, font: .body, code: .system(.subheadline, design: .monospaced)))
                .fixedSize(horizontal: false, vertical: true)
        case .list(let list):
            MarkdownListView(list: list)
        case .code(let text, let language, let marks):
            CodeBlock(text: text, language: language, marks: marks)
        case .quote(let blocks):
            HStack(alignment: .top, spacing: 10) {
                RoundedRectangle(cornerRadius: 1.5).fill(XbinColor.border).frame(width: 3)
                MarkdownBlocks(blocks: blocks, spacing: 8).foregroundStyle(Quiet.secondary(muted))
            }
            .fixedSize(horizontal: false, vertical: true)
        case .table(let table):
            MarkdownTableView(table: table)
        case .rule:
            Divider().padding(.vertical, 4)
        }
    }
}

private struct MarkdownListView: View {
    let list: MarkdownList

    var body: some View {
        VStack(alignment: .leading, spacing: list.loose ? 8 : 4) {
            ForEach(Array(list.items.enumerated()), id: \.offset) { i, item in
                HStack(alignment: .firstTextBaseline, spacing: 6) {
                    if item.task {
                        Image(systemName: item.checked ? "checkmark.square.fill" : "square")
                            .foregroundStyle(item.checked ? XbinColor.accentText : XbinColor.muted)
                            .accessibilityLabel(item.checked ? "done" : "to do")
                    } else {
                        Text(verbatim: list.marker(i))
                            .monospacedDigit()
                            .foregroundStyle(XbinColor.muted)
                    }
                    MarkdownBlocks(blocks: item.blocks, spacing: list.loose ? 8 : 4)
                }
            }
        }
    }
}

private struct MarkdownTableView: View {
    let table: MarkdownTable

    var body: some View {
        let columns = table.columns
        ScrollView(.horizontal, showsIndicators: false) {
            Grid(alignment: .leading, horizontalSpacing: 16, verticalSpacing: 8) {
                GridRow {
                    ForEach(0..<columns, id: \.self) { c in
                        cell(c < table.header.count ? table.header[c] : [], bold: true)
                            .gridColumnAlignment(Self.alignment(table.alignment(c)))
                    }
                }
                Divider()
                ForEach(Array(table.rows.enumerated()), id: \.offset) { _, row in
                    GridRow {
                        ForEach(0..<columns, id: \.self) { c in
                            cell(c < row.count ? row[c] : [], bold: false)
                        }
                    }
                }
            }
            .padding(12)
        }
        .background(XbinColor.fill.opacity(0.5), in: RoundedRectangle.xbinPlate)
    }

    private func cell(_ inlines: [MarkdownInline], bold: Bool) -> Text {
        Text(MarkdownText.attributed(inlines, font: bold ? Font.subheadline.bold() : .subheadline,
                                     code: .system(.footnote, design: .monospaced)))
    }

    static func alignment(_ a: MarkdownAlignment?) -> HorizontalAlignment {
        switch a {
        case .center?: return .center
        case .right?: return .trailing
        default: return .leading
        }
    }
}

/// `markdown`: the runtime's tokens; `link` events for tapped links. Rev 2
/// (D419): `selectable` — or a `selectionMenu` — makes its text one to select
/// across paragraphs (``SelectableMarkdown``), once it is all there.
struct MarkdownNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let context = cx
        let n = node
        let menu = WordsMenu(node, cx), blocks = Markdown.blocks(props: node.props)
        if (node.props.bool("selectable") || !menu.items.isEmpty) && !node.props.bool("streaming") {
            SelectableMarkdown(blocks: blocks, menu: menu)
        } else {
            MarkdownView(blocks: blocks) { url in context?.link(url, in: n) }
        }
    }
}
#endif
