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

    var body: some View {
        let mono = props.string("mono")
        let tone = props.tone()
        let badge = props.nonEmpty("badge")
        let detail = props.nonEmpty("detail")
        let stacked = typeSize.isAccessibilitySize
            || (typeSize >= .xxxLarge && (props.nonEmpty("subtitle") != nil || badge != nil))
        if stacked {
            HStack(alignment: .firstTextBaseline, spacing: 12) {
                lead(tone: tone, badge: badge, gap: 0)
                VStack(alignment: .leading, spacing: 4) {
                    titles(mono: mono)
                    if let detail { detailText(detail, mono: mono) }
                    if let badge { Pill(text: badge, tone: tone).fixedSize() }
                }
                .frame(maxWidth: .infinity, alignment: .leading)
                trailing(gap: 0)
            }
            .accessibilityElement(children: .combine)
        } else {
            HStack(alignment: .center, spacing: 0) {
                lead(tone: tone, badge: badge, gap: 12)
                titles(mono: mono).layoutPriority(2)
                Spacer(minLength: 12)
                if let detail {
                    if RowLabel.shortDetail(detail) {
                        detailText(detail, mono: mono).fixedSize()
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
        }
    }

    /// A detail short enough ("14:13", "23.5 MB", a short hash) to keep
    /// whole on one line.
    static func shortDetail(_ s: String) -> Bool { s.count <= 12 }

    /// The icon or tone dot, `gap` points before the text (nothing at all
    /// without either).
    @ViewBuilder
    private func lead(tone: XbinTone?, badge: String?, gap: CGFloat) -> some View {
        if let icon = props.nonEmpty("icon") {
            XbinIconImage(name: icon, tone: tone ?? .accent)
                .font(.body)
                .frame(width: 26)
                .padding(.trailing, gap)
        } else if let tone, badge == nil {
            Circle().fill(XbinColor.tone(tone)).frame(width: 8, height: 8).padding(.trailing, gap)
        }
    }

    private func titles(mono: String?) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            WrappingText(text: props.string("title") ?? "", mono: mono == "title" || mono == "all")
                .font(.body)
                .foregroundStyle(XbinColor.text)
            if let s = props.nonEmpty("subtitle") {
                WrappingText(text: s, mono: mono == "subtitle" || mono == "all")
                    .font(.subheadline)
                    .foregroundStyle(XbinColor.muted)
            }
        }
    }

    private func detailText(_ d: String, mono: String?) -> some View {
        WrappingText(text: d, mono: mono == "detail" || mono == "all")
            .font(.body)
            .foregroundStyle(XbinColor.muted)
    }

    /// Check and chevron, `gap` points after what precedes them.
    @ViewBuilder
    private func trailing(gap: CGFloat) -> some View {
        let selected = props.bool("selected")
        let nav = props.bool("nav")
        if selected || nav {
            HStack(spacing: 8) {
                if selected {
                    Image(systemName: XbinIcons.UI.checkmark)
                        .fontWeight(.semibold)
                        .foregroundStyle(XbinColor.accentText)
                        .accessibilityLabel("Selected")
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
/// hyphenating it (``TextBreaks``): hostnames, hashes, metric names. Not
/// for selectable text — the break opportunities would be copied along.
struct WrappingText: View {
    let text: String
    var mono = false

    var body: some View {
        if TextBreaks.applies(to: text, mono: mono) {
            Text(verbatim: TextBreaks.anywhere(text, mono: mono))
                .monospaced(mono)
                .accessibilityLabel(Text(verbatim: text))
        } else {
            Text(verbatim: text).monospaced(mono)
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
