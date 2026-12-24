#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `row`: a list row — leading icon (or a tone dot), title and subtitle,
/// trailing detail, badge, check and chevron; content children below; an
/// `actions` child folds behind a trailing ⋯ menu and also becomes swipe
/// actions (in a list) and a context menu. A row the tile listens to taps
/// on is a button.
struct RowView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinConfirm) private var confirm
    /// Its action runs (D350): a spinner at the trailing end, taps held.
    @State private var running = false

    var body: some View {
        let p = node.props
        let actions = RowActions(node)
        let buttons = actions.all
        let content = node.children.filter { $0.type != "actions" }
        let disabled = p.bool("disabled")
        // rev 2 (D350): a row with an action is a button too
        let tappable = (node.listens(to: "tap") || p.has("action")) && !disabled
        let tap: @MainActor () -> Void = { cx?.act(node, "tap", confirm: confirm) { running = $0 } }
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .center, spacing: 4) {
                // a row outside a list or a card group (a card, a scroll
                // screen, a stack): at least 44 pt, its text 10 pt from top
                // and bottom — the list's row, and the reference's
                // (D350's second round: 44 pt for one line, about 62 for two)
                if tappable {
                    if placement == .list {
                        Button { tap() } label: { RowLabel(props: p).contentShape(Rectangle()) }
                            .foregroundStyle(XbinColor.text)
                            .disabled(running)
                    } else {
                        Button { tap() } label: { RowLabel(props: p).contentShape(Rectangle()) }
                            .buttonStyle(.plain)
                            .disabled(running)
                    }
                } else {
                    RowLabel(props: p)
                }
                if running { ProgressView().controlSize(.small) }
                if !buttons.isEmpty {
                    // Its own hit target beside the row's tap (borderless,
                    // so a List doesn't fold it into the row's button).
                    ActionsMenu(buttons: buttons, cx: cx, confirm: confirm, label: "Actions")
                        .padding(.trailing, -6)
                }
            }
            if !content.isEmpty {
                VStack(alignment: .leading, spacing: 8) { ForEach(content) { NodeView(node: $0) } }
                    .environment(\.xbinPlacement, .free)
            }
        }
        .padding(.vertical, placement == .free ? XbinRowMetrics.freePadding : 0)
        .frame(minHeight: placement == .free ? XbinRowMetrics.minHeight : nil, alignment: .leading)
        .opacity(disabled ? 0.5 : 1)
        .modifier(RowActionsModifier(actions: actions, swipe: placement == .list, cx: cx, confirm: confirm))
    }
}

/// A row's text and accessories. The title column is laid out first, so a
/// short detail or badge never squeezes it into early wraps; a long detail
/// wraps beside it (never truncated). At large text sizes the detail and
/// badge go under the title — from xxxLarge in a row with a subtitle or
/// badge, as the reference renderer's large-text row does, and in every row
/// at the accessibility sizes (as `LabeledContent` does) — instead of
/// breaking every word into syllables beside it.
struct RowLabel: View {
    let props: Props
    @Environment(\.dynamicTypeSize) private var typeSize
    /// The icon's column, which grows with it (to a point: see `icon(_:)`).
    @ScaledMetric(relativeTo: .body) private var iconSide: CGFloat = 24

    var body: some View {
        let mono = props.string("mono")
        let tone = props.tone()
        let badge = props.nonEmpty("badge")
        // rev 3: a moment the app formats in place of the detail
        let detailAt = XbinKit.date(props.raw["detailAt"])
        let detail: String? = detailAt == nil ? props.nonEmpty("detail") : "-" // with detailAt: detailView draws the moment
        let stacked = typeSize.isAccessibilitySize
            || (typeSize >= .xxxLarge && (props.nonEmpty("subtitle") != nil || badge != nil))
        if stacked {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                lead(tone: tone, badge: badge, gap: 0)
                VStack(alignment: .leading, spacing: 4) {
                    titles(mono: mono)
                    if let detail { detailView(detail, at: detailAt, mono: mono) }
                    if let badge { Pill(text: badge, tone: tone).fixedSize() }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                trailing(gap: 0)
            }
            .accessibilityElement(children: .combine)
            .accessibilityHint(Text(verbatim: StatNodeView.leaving(props.raw["action"]) ?? ""))
            .accessibilityValue(XbinTreeRow(props)?.state ?? "")
            .accessibilityAddTraits(props.bool("selected") ? .isSelected : [])
        } else {
            HStack(alignment: .center, spacing: 0) {
                lead(tone: tone, badge: badge, gap: 12)
                titles(mono: mono).layoutPriority(2)
                Spacer(minLength: 12)
                if let detail {
                    if detailAt != nil || RowLabel.shortDetail(detail) {
                        detailView(detail, at: detailAt, mono: mono).fixedSize()
                    } else {
                        detailText(detail, mono: mono)
                            .multilineTextAlignment(.trailing)
                            .layoutPriority(1)
                    }
                }
                if let badge { Pill(text: badge, tone: tone).fixedSize().padding(.leading, 8) }
                trailing(gap: 8)
            }
            .accessibilityElement(children: .combine)
            .accessibilityHint(Text(verbatim: StatNodeView.leaving(props.raw["action"]) ?? ""))
            .accessibilityValue(XbinTreeRow(props)?.state ?? "")
            .accessibilityAddTraits(props.bool("selected") ? .isSelected : [])
        }
    }

    /// A detail short enough ("14:13", "23.5 MB", a short hash) to keep
    /// whole on one line.
    static func shortDetail(_ s: String) -> Bool { s.count <= 12 }

    /// The icon or tone dot, `gap` points before the text (nothing at all
    /// without either).
    @ViewBuilder
    private func lead(tone: XbinTone?, badge: String?, gap: CGFloat) -> some View {
        // rev 4: a row of a tree — stepped in, a caret (or its room) before the icon
        if let tree = XbinTreeRow(props) {
            HStack(spacing: 4) {
                Group {
                    if let open = tree.open {
                        Image(systemName: XbinIcons.UI.chevronForward).rotationEffect(.degrees(open ? 90 : 0))
                    } else {
                        Color.clear
                    }
                }
                .font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
                .frame(width: 14, height: 14)
                if let name = props.nonEmpty("icon") { icon(name, tone).frame(width: min(iconSide, 38)) }
            }
            .padding(.leading, CGFloat(tree.level) * 18 - 4)
            .padding(.trailing, gap == 0 ? 0 : 8)
        } else if let name = props.nonEmpty("icon") {
            icon(name, tone)
                .frame(width: min(iconSide, 38) + 2)
                .padding(.trailing, gap)
        } else if let tone, badge == nil {
            Circle().fill(XbinColor.tone(tone)).frame(width: 8, height: 8).padding(.trailing, gap)
        }
    }

    /// The icon at the text's size, up to where it would run over the title.
    private func icon(_ name: String, _ tone: XbinTone?) -> some View {
        XbinIconImage(name: name, tone: tone ?? .accent).font(.body).dynamicTypeSize(...DynamicTypeSize.accessibility1)
    }

    private func titles(mono: String?) -> some View {
        // rev 3: line limits, the last line ending in "…" (the reference's line clamp)
        let titleLines = XbinRowMetrics.lines(props.number("titleLines"))
        let subtitleLines = XbinRowMetrics.lines(props.number("subtitleLines"))
        let title = props.string("title") ?? ""
        let titleMono = mono == "title" || mono == "all"
        return VStack(alignment: .leading, spacing: 2) {
            Group {
                if let at = XbinKit.date(props.raw["titleAt"]) {
                    // rev 3: the title's {time}, a moment the app formats
                    XbinMoment(at: at, format: props.string("titleFormat"), hour12: props.raw["hour12"]?.boolValue, fallback: "time") {
                        WrappingText(text: XbinKit.fillTime(title, $0), mono: titleMono)
                    }
                } else {
                    WrappingText(text: title, mono: titleMono)
                }
            }
            .font(.body)
            .foregroundStyle(XbinColor.text)
            .lineLimit(titleLines)
            .truncationMode(.tail)
            if let s = props.nonEmpty("subtitle") {
                WrappingText(text: s, mono: mono == "subtitle" || mono == "all")
                    .font(.subheadline)
                    .foregroundStyle(XbinColor.muted)
                    .lineLimit(subtitleLines)
                    .truncationMode(.tail)
            }
        }
    }

    private func detailText(_ d: String, mono: String?) -> some View {
        WrappingText(text: d, mono: mono == "detail" || mono == "all")
            .font(.body)
            .foregroundStyle(XbinColor.muted)
    }

    /// The detail, or (rev 3) the moment `detailAt` the app keeps current.
    @ViewBuilder
    private func detailView(_ d: String, at: Date?, mono: String?) -> some View {
        if let at {
            XbinMoment(at: at, format: props.string("detailFormat"), hour12: props.raw["hour12"]?.boolValue) {
                Text(verbatim: $0).monospacedDigit().lineLimit(1)
            }
            .font(.body)
            .foregroundStyle(XbinColor.muted)
        } else {
            detailText(d, mono: mono)
        }
    }

    /// Check and chevron (or, for a link action, the glyph that says it
    /// leaves the app), `gap` points after what precedes them.
    @ViewBuilder
    private func trailing(gap: CGFloat) -> some View {
        // a row whose icon is a tick box draws it there
        let selected = props.bool("selected") && !["square", "check-square", "minus-square"].contains(props.string("icon") ?? "")
        let nav = props.bool("nav")
        let leaves = !nav && props.raw["action"]?["link"] != nil
        if leaves && !selected {
            Image(systemName: XbinIcons.symbol("external") ?? "arrow.up.right.square")
                .font(.footnote)
                .foregroundStyle(XbinColor.muted)
                .padding(.leading, gap)
                .accessibilityHidden(true)
        } else if selected || nav {
            HStack(spacing: 8) {
                if selected {
                    Image(systemName: XbinIcons.UI.checkmark)
                        .fontWeight(.semibold)
                        .foregroundStyle(XbinColor.accentText)
                        .accessibilityHidden(true) // the row's trait says it
                }
                if nav {
                    Image(systemName: XbinIcons.UI.chevronForward)
                        .font(.footnote.weight(.semibold))
                        .foregroundStyle(.tertiary)
                        .accessibilityHidden(true)
                }
            }
            .padding(.leading, gap)
        }
    }
}

/// An `actions` child folded behind a ⋯: a pull-down of its buttons, in
/// their order (a row's trailing ⋯, a message's under its bubble). The
/// context and confirm host are passed in: a menu is rendered outside the
/// environment of the view that holds it.
struct ActionsMenu: View {
    let buttons: [XbinNode]
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?
    let label: String
    var compact = false
    @ScaledMetric(relativeTo: .body) private var side: CGFloat = 30

    var body: some View {
        Menu {
            ForEach(buttons) { ActionButton(node: $0, cx: cx, confirm: confirm) }
        } label: {
            Image(systemName: XbinIcons.UI.more)
                .font(compact ? .footnote.weight(.semibold) : .body.weight(.medium))
                .foregroundStyle(XbinColor.muted)
                .frame(minWidth: side, minHeight: compact ? side * 0.8 : side)
                .contentShape(Rectangle())
        }
        .menuStyle(.button)
        .buttonStyle(.borderless)
        .menuOrder(.fixed)
        .fixedSize()
        .accessibilityLabel(Text(verbatim: label))
    }
}

/// A message's Copy as Markdown (the owner's, 2026-12-16; the web's
/// chat/views.js copyView): a direct button by the message — the person's
/// and the agent's — that puts its markdown source on the pasteboard as
/// plain text only, so a paste anywhere is the markdown; a message still
/// being written copies what has arrived (`text` is read at the tap). It
/// shows "Copied" with a check for 1.5 s. `copy` puts the text (default:
/// ``XbinPasteboard/copyMarkdown(_:)``; a tile's goes through its services).
public struct CopyMarkdownButton: View {
    let label: String
    let text: @MainActor () -> String
    let copy: @MainActor (String) -> Void
    @State private var copiedAt: Date?
    @ScaledMetric(relativeTo: .body) private var side: CGFloat = 30

    public init(label: String = CopyWords.label, text: @escaping @MainActor () -> String,
                copy: @escaping @MainActor (String) -> Void = { XbinPasteboard.copyMarkdown($0) }) {
        self.label = label
        self.text = text
        self.copy = copy
    }

    public var body: some View {
        let done = copiedAt != nil
        Button {
            let t = text()
            guard !t.isEmpty else { return }
            copy(t)
            let at = Date()
            copiedAt = at
            Task { @MainActor in
                try? await Task.sleep(for: .seconds(CopyWords.doneSeconds))
                if copiedAt == at { copiedAt = nil }
            }
        } label: {
            HStack(spacing: 4) {
                Image(systemName: done ? XbinIcons.UI.checkmark : "doc.on.doc")
                    .font(.footnote.weight(.semibold))
                if done { Text(CopyWords.done).font(.caption) }
            }
            .foregroundStyle(done ? XbinColor.ok : XbinColor.muted)
            .frame(minWidth: side, minHeight: side * 0.8)
            .contentShape(Rectangle())
        }
        .buttonStyle(.borderless)
        .fixedSize()
        .accessibilityLabel(Text(verbatim: done ? CopyWords.done : label))
        .accessibilityIdentifier("copy-markdown")
    }
}

/// Text that wraps a long identifier at characters rather than
/// hyphenating it (``TextBreaks``): hostnames, hashes, metric names — and
/// only one wider than the line, as `overflow-wrap: anywhere` does; the
/// others wrap at spaces (D350's second round: "ap|ps/calendar"). Each
/// candidate word is measured in a hidden copy in the same font. Not for
/// selectable text — the break opportunities would be copied along.
struct WrappingText: View {
    let text: String
    var mono = false
    @State private var line: Double = 0
    @State private var widths: [String: Double] = [:]

    var body: some View {
        let words = TextBreaks.candidates(text, mono: mono)
        if words.isEmpty {
            Text(verbatim: text).monospaced(mono)
        } else {
            Text(verbatim: TextBreaks.anywhere(text, mono: mono, only: TextBreaks.tooWide(words, widths: widths, line: line)))
                .monospaced(mono)
                .accessibilityLabel(Text(verbatim: text))
                .onGeometryChange(for: Double.self) { Double($0.size.width) } action: { line = $0 }
                .background(alignment: .topLeading) {
                    ZStack(alignment: .topLeading) {
                        ForEach(words, id: \.self) { w in
                            Text(verbatim: w).monospaced(mono).fixedSize().hidden()
                                .onGeometryChange(for: Double.self) { Double($0.size.width) } action: { widths[w] = $0 }
                        }
                    }
                    .accessibilityHidden(true)
                }
        }
    }
}

/// A row's `actions`: swipe actions (in a `List`) from the trailing edge
/// and (rev 2, `edge="leading"`) the leading one, a full swipe running the
/// first button where `full` says so; a context menu (everywhere), besides
/// the ⋯ menu. Destructive buttons sit outermost.
private struct RowActionsModifier: ViewModifier {
    let actions: RowActions
    let swipe: Bool
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?

    func body(content: Content) -> some View {
        let buttons = actions.all
        if buttons.isEmpty {
            content
        } else if swipe {
            content
                .swipeActions(edge: .trailing, allowsFullSwipe: actions.trailingFull) {
                    ForEach(actions.trailingSwipeOrder) { b in
                        ActionButton(node: b, cx: cx, confirm: confirm, swipe: true)
                    }
                }
                .swipeActions(edge: .leading, allowsFullSwipe: actions.leadingFull) {
                    ForEach(actions.leading) { b in
                        ActionButton(node: b, cx: cx, confirm: confirm, swipe: true, leading: true)
                    }
                }
                .contextMenu {
                    ForEach(buttons) { ActionButton(node: $0, cx: cx, confirm: confirm, swipe: false) }
                }
        } else {
            content.contextMenu {
                ForEach(buttons) { ActionButton(node: $0, cx: cx, confirm: confirm, swipe: false) }
            }
        }
    }
}

/// A button drawn as a swipe action or a menu item. Context and confirm host
/// are passed in: menus and swipe actions are rendered outside the row's
/// environment.
struct ActionButton: View {
    let node: XbinNode
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?
    var swipe = false
    /// A leading-edge swipe action: in the accent (mark read, pin), as the
    /// system's leading actions are coloured.
    var leading = false

    var body: some View {
        let p = node.props
        let destructive = p.string("role") == "destructive"
        let label = p.string("label") ?? ""
        let button = Button(role: destructive ? .destructive : nil) {
            ButtonPress.press(node, cx: cx, confirm: confirm, copied: {})
        } label: {
            if let symbol = XbinIcons.symbol(p.string("icon")) {
                Label(label, systemImage: symbol)
            } else {
                Text(verbatim: label)
            }
        }
        .disabled(p.bool("disabled") || p.bool("busy"))
        if swipe && !destructive {
            button.tint(leading ? XbinColor.tint : Color(uiColor: .systemGray))
        } else {
            button
        }
    }
}
#endif
