#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

// Content primitives (plans/native.md §8.2) and the escape hatches (§8.5).
// Markdown and charts have files of their own.

/// `text`: always verbatim (`Text(verbatim:)` — never markup, §8.2), in a
/// type role and tone. Unless selectable, a long identifier in it wraps at
/// characters instead of being hyphenated (``WrappingText``). Rev 2 (D419):
/// `links` (``LinkedText``), and with a `selectionMenu` a text view
/// (``WordsText``), whose menu the tile's items stand in. Rev 3 (D433):
/// `highlights`, which the runtime sends as `marks`.
struct TextNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    /// In a muted row (D324): the text colour is the muted one, muted the subtle one.
    @Environment(\.xbinMuted) private var muted

    var body: some View {
        let p = node.props
        let role = XbinTypeRole(p.string("style")) ?? .body
        let lines = p.number("lines").map { Int(max(0, $0)) } ?? 0
        let mono = p.bool("mono") || role == .mono
        let menu = WordsMenu(node, cx), text = p.string("text") ?? "", links = p.bool("links"), tone = p.tone()
        let marks = TextMark.list(p["marks"])
        if !menu.items.isEmpty {
            WordsText(key: "\(p.string("style") ?? "") \(mono) \(links) \(p.string("tone") ?? "") \(marks) \(text)", lines: lines, menu: menu) {
                WordsBuilder.plain(text, font: $0.font(role, mono: p.bool("mono")), color: $0.color(tone), links: links, marks: marks, look: $0)
            }
        } else if links || !marks.isEmpty {
            LinkedText(text: text, links: links, marks: marks, link: menu.link)
                .font(XbinFont.font(role))
                .monospaced(p.bool("mono"))
                .foregroundStyle(Quiet.tone(tone, muted: muted))
                .lineLimit(lines > 0 ? lines : nil)
                .modifier(SelectableIf(on: p.bool("selectable")))
        } else if p.bool("selectable") {
            Text(verbatim: p.string("text") ?? "")
                .font(XbinFont.font(role))
                .monospaced(p.bool("mono"))
                .foregroundStyle(Quiet.tone(p.tone(), muted: muted))
                .lineLimit(lines > 0 ? lines : nil)
                .textSelection(.enabled)
        } else {
            WrappingText(text: p.string("text") ?? "", mono: mono)
                .font(XbinFont.font(role))
                .monospaced(p.bool("mono"))
                .foregroundStyle(Quiet.tone(p.tone(), muted: muted))
                .lineLimit(lines > 0 ? lines : nil)
        }
    }
}

/// SwiftUI's own selection, where a tile asked for it.
struct SelectableIf: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View {
        if on { content.textSelection(.enabled) } else { content }
    }
}

/// `icon`: a symbol in a square box that scales with the text size, so a
/// row of icons with captions lines up (SF Symbols differ in height: `minus`
/// is a sliver, `trash` is tall), like the reference's fixed icon box.
struct IconNodeView: View {
    let node: XbinNode
    @ScaledMetric(relativeTo: .body) private var box: CGFloat = 24

    var body: some View {
        XbinIconImage(name: node.props.string("name"), tone: node.props.tone())
            .font(.body)
            .frame(width: box, height: box)
    }
}

/// `notice`: an inset banner in a tone (`info` is neutral). Rev 2 (D419):
/// buttons under its words, a tap on them, a close button — each only where
/// the tile gave one or listens.
struct NoticeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let p = node.props
        let tone = XbinNoticeTone(p.string("tone")) ?? .info
        let color = tone.tone.map(XbinColor.tone) ?? XbinColor.muted
        let buttons = node.children(of: "button")
        let words = HStack(alignment: .top, spacing: 10) {
            Image(systemName: tone.symbol).foregroundStyle(color).font(.body)
            VStack(alignment: .leading, spacing: 2) {
                if let t = p.nonEmpty("title") { Text(verbatim: t).font(.subheadline.weight(.semibold)) }
                if let x = p.nonEmpty("text") { Text(verbatim: x).font(.subheadline) }
            }
            .foregroundStyle(XbinColor.text)
            Spacer(minLength: 0)
        }
        .accessibilityElement(children: .combine)
        let content = VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .top, spacing: 0) {
                if let tap = cx?.action(node, "tap") {
                    Button(action: tap) { words.contentShape(Rectangle()) }.buttonStyle(.plain)
                } else {
                    words
                }
                if let dismiss = cx?.action(node, "dismiss") {
                    Button(action: dismiss) {
                        Image(systemName: XbinIcons.UI.close).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.muted)
                            .frame(width: 44, height: 44).contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                    .padding(-12) // 44 pt to a finger, the banner no taller for it
                    .accessibilityLabel("Close")
                }
            }
            if !buttons.isEmpty { BannerButtons(buttons: buttons).padding(.leading, 28) }
        }
        let fill = tone == .info ? XbinColor.fill : color.opacity(0.12)
        if placement == .list {
            content.listRowBackground(fill)
        } else {
            content
                .padding(12)
                .background(fill, in: RoundedRectangle.xbinPlate)
        }
    }
}

/// A notice's or an empty state's buttons (rev 2, D419), side by side and on
/// a line of their own where there is no room.
struct BannerButtons: View {
    let buttons: [XbinNode]

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) { ForEach(buttons) { NodeView(node: $0) } }
            VStack(alignment: .leading, spacing: 8) { ForEach(buttons) { NodeView(node: $0) } }
        }
        .environment(\.xbinPlacement, .banner)
    }
}

/// `progress`: a bar with its label and percentage, or a spinner when
/// `value` is absent.
struct ProgressNodeView: View {
    let node: XbinNode

    var body: some View {
        let p = node.props
        let label = p.nonEmpty("label")
        if let v = p.number("value") {
            let clamped = min(1, max(0, v))
            VStack(alignment: .leading, spacing: 6) {
                if let label {
                    HStack(alignment: .firstTextBaseline) {
                        Text(verbatim: label).font(.subheadline)
                        Spacer(minLength: 8)
                        Text(verbatim: "\(Int((clamped * 100).rounded()))%")
                            .font(.subheadline)
                            .monospacedDigit()
                            .foregroundStyle(XbinColor.muted)
                    }
                }
                ProgressView(value: clamped)
            }
        } else {
            HStack(spacing: 8) {
                ProgressView()
                if let label { Text(verbatim: label).font(.subheadline).foregroundStyle(XbinColor.muted) }
            }
        }
    }
}

/// `code`: monospaced text, scrolling sideways unless `wrap`, with a copy
/// button when `copy`.
struct CodeNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let p = node.props
        let copy: (@MainActor (String) -> Void)? = p.bool("copy") ? cx?.services.copy : nil
        CodeBlock(text: p.string("text") ?? "", wrap: p.bool("wrap"), onCopy: copy)
    }
}

/// A block of code: horizontally scrolling (or wrapped) monospaced text on a
/// neutral fill, with an optional copy button beside it (never over the
/// text) and an optional language label above it (markdown's fence info).
/// Reused by markdown code blocks and the agent screen's tool output.
public struct CodeBlock: View {
    public let text: String
    public var wrap: Bool
    public var language: String?
    public var onCopy: (@MainActor (String) -> Void)?
    /// What of it is highlighted (D433).
    public var marks: [TextMark]
    @State private var copied = false

    public init(text: String, wrap: Bool = false, language: String? = nil, marks: [TextMark] = [], onCopy: (@MainActor (String) -> Void)? = nil) {
        self.text = text
        self.wrap = wrap
        self.language = language
        self.marks = marks
        self.onCopy = onCopy
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let language, !language.isEmpty {
                Text(verbatim: language)
                    .font(.caption2)
                    .foregroundStyle(XbinColor.muted)
                    .padding(.horizontal, 12)
                    .padding(.top, 8)
                    .padding(.bottom, -4)
                    .accessibilityHidden(true)
            }
            HStack(alignment: .top, spacing: 0) {
                Group {
                    if wrap {
                        words
                            .font(XbinFont.code)
                            .frame(maxWidth: .infinity, alignment: .leading)
                            .padding(12)
                    } else {
                        ScrollView(.horizontal, showsIndicators: false) {
                            words
                                .font(XbinFont.code)
                                .fixedSize(horizontal: true, vertical: false)
                                .padding(12)
                        }
                        .frame(maxWidth: .infinity, alignment: .leading)
                    }
                }
                .textSelection(.enabled)
                if let onCopy {
                    Button {
                        onCopy(text)
                        copied = true
                        Task { @MainActor in
                            try? await Task.sleep(for: .seconds(1.2))
                            copied = false
                        }
                    } label: {
                        Image(systemName: copied ? XbinIcons.UI.checkmark : "doc.on.doc")
                            .font(.footnote)
                            .padding(.horizontal, 10)
                            .padding(.vertical, 10)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel(copied ? "Copied" : "Copy")
                }
            }
        }
        .background(XbinColor.fill, in: RoundedRectangle.xbinPlate)
    }

    private var words: Text { marks.isEmpty ? Text(verbatim: text) : Text(MarkdownText.plain(text, links: [], marks: marks)) }
}

/// `empty`: a `ContentUnavailableView`, compact inside a list or card.
struct EmptyNodeView: View {
    let node: XbinNode
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let p = node.props
        let symbol = XbinIcons.symbol(p.string("icon"))
        let title = p.string("title") ?? ""
        let text = p.nonEmpty("text")
        let buttons = node.children(of: "button") // rev 2 (D419)
        if placement == .list || placement == .card {
            VStack(spacing: 4) {
                if let symbol { Image(systemName: symbol).font(.title3).foregroundStyle(XbinColor.muted) }
                if !title.isEmpty { Text(verbatim: title).font(.subheadline.weight(.semibold)) }
                if let text { Text(verbatim: text).font(.footnote).foregroundStyle(XbinColor.muted) }
                if !buttons.isEmpty { BannerButtons(buttons: buttons).padding(.top, 6) }
            }
            .multilineTextAlignment(.center)
            .frame(maxWidth: .infinity)
            .padding(.vertical, 8)
        } else {
            ContentUnavailableView {
                Label {
                    Text(verbatim: title)
                } icon: {
                    if let symbol { Image(systemName: symbol) }
                }
            } description: {
                if let text { Text(verbatim: text) }
            } actions: {
                if !buttons.isEmpty { BannerButtons(buttons: buttons) }
            }
        }
    }
}

/// `terminal`: the app's terminal view for the tile's pty endpoint
/// (``XbinServices/terminal``); a placeholder without one. With the screen to
/// itself (``ScreenLayout/fillTerminal``) it is typed into where it is.
struct TerminalNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinFills) private var fills

    var body: some View {
        let p = node.props
        let request = XbinTerminalRequest(key: node.key, src: p.string("src") ?? "", title: p.nonEmpty("title"), fills: fills)
        if let make = cx?.services.terminal {
            make(request).frame(minHeight: fills ? 0 : 240)
        } else {
            VStack(alignment: .leading, spacing: 0) {
                HStack(spacing: 6) {
                    Image(systemName: XbinIcons.UI.terminal)
                    Text(verbatim: request.title ?? "terminal")
                }
                .font(.caption)
                .foregroundStyle(Color(xbinHex: XbinPalette.Terminal.barText))
                .padding(.horizontal, 12)
                .padding(.vertical, 8)
                Text(verbatim: "# \(request.src.isEmpty ? "pty" : request.src)\n$ ▍")
                    .font(XbinFont.code)
                    .foregroundStyle(Color(xbinHex: XbinPalette.Terminal.foreground))
                    .padding(.horizontal, 12)
                    .padding(.bottom, 12)
                Spacer(minLength: 0)
            }
            .frame(maxWidth: .infinity, minHeight: 160, alignment: .topLeading)
            .background(Color(xbinHex: XbinPalette.Terminal.background), in: RoundedRectangle.xbinPlate)
            .accessibilityElement(children: .combine)
        }
    }
}

/// `canvas`: the app's WebView island (``XbinServices/canvas``); a
/// placeholder without one. Rev 2 (D208): `fill` takes the height it is
/// given (``ScreenLayout/fillCanvas`` gives it the rest of the screen),
/// `zoom` and a tapped link (`link {href}`) go to the app's island. Rev 3
/// (D419): `fit` leaves the height to the island, which knows its page's;
/// `images` and the selection menu are the island's too.
struct CanvasNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let p = node.props
        let props = CanvasProps(node)
        var request = XbinCanvasRequest(key: node.key, src: p.nonEmpty("src"), html: p.string("html"), height: props.height)
        request.fill = props.fill
        request.zoom = props.zoom
        if node.listens(to: "link") {
            let n = node
            let context = cx
            request.onLink = { href in context?.emit(n, "link", ["href": .string(href)]) }
        }
        request.fit = props.fit
        request.pictures = props.pictures
        request.selection = SelectionMenu.items(p)
        if !request.selection.isEmpty { request.onSelection = WordsMenu(node, cx).choose }
        let make = cx?.services.canvas
        let height: CGFloat? = props.fill || (props.fit && make != nil) ? nil : CGFloat(props.height)
        return Group {
            if let make {
                make(request)
            } else {
                RoundedRectangle.xbinPlate
                    .strokeBorder(XbinColor.border, style: StrokeStyle(lineWidth: 1, dash: [5, 4]))
                    .overlay {
                        Label(request.src ?? "canvas", systemImage: XbinIcons.UI.canvas)
                            .font(.footnote)
                            .foregroundStyle(XbinColor.muted)
                    }
            }
        }
        .frame(maxWidth: .infinity, minHeight: height, maxHeight: props.fill ? .infinity : height)
    }
}
#endif
