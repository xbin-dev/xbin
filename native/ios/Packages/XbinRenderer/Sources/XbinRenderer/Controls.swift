#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// Controls (plans/native.md §8.3): button, toggle, picker. The field is
// Field.swift, the menu Menus.swift, a picker's newer styles Pickers.swift.

/// A button's tap: its confirmation dialog first (`confirm`), then the
/// native copy (`copy`, no round trip), then the tile's `tap`.
@MainActor
enum ButtonPress {
    static func press(_ node: XbinNode, cx: XbinRenderContext?, confirm: ConfirmHost?, copied: @escaping @MainActor () -> Void,
                      running: @escaping @MainActor (Bool) -> Void = { _ in }, attach: (@MainActor () -> Void)? = nil) {
        let p = node.props
        guard !p.bool("disabled"), !p.bool("busy") else { return }
        let go: @MainActor () -> Void = {
            // rev 6 (D419): the tap of an `attach` button is the picker's (in a swipe or a menu: the app shows how far it is)
            if p.has("attach") { return attach?() ?? AttachRun().start(node, cx: cx, shown: false) }
            if let text = p.string("copy") {
                // rev 2: a message's Markdown — its source as plain text only, since the owner's
                // Copy as Markdown (2026-12-16; it was rich text, #34): a paste anywhere is the markdown
                if p.string("copyFormat") == "markdown" { cx?.services.copyMarkdown(text) } else { cx?.services.copy(text) }
                copied()
            }
            // rev 3 (D350): the tile's handler while live, else the action, which the app runs
            if node.listens(to: "tap") || p.has("action") { cx?.act(node, "tap", confirm: confirm, running: running) }
        }
        guard let c = p.object("confirm") else { return go() }
        // Never act without the confirmation the tile asked for.
        confirm?.ask(ConfirmHost.Request(
            title: Props.text(c["title"]) ?? "",
            message: Props.text(c["message"]),
            label: Props.text(c["label"]) ?? p.nonEmpty("label") ?? "OK",
            destructive: c["destructive"]?.boolValue ?? false,
            action: go
        ))
    }
}

/// `button`: looks like its place — prominent full width in a free layout,
/// a tinted row in a list, an icon in the toolbar, a chip in a composer.
struct ButtonNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinInBox) private var inBox // (a composer's box: a chip as its files are)
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.xbinCompact) private var compact
    @Environment(\.xbinInHStack) private var inHStack
    @State private var copied = false
    /// Asks its `confirm` where it stands: from the level's own dialog the question came up in the middle of the
    /// screen, away from what was tapped. (A bar's, a menu's, a swipe's and a card's have the level's.)
    @State private var here = ConfirmHost()
    /// Its action runs (D350): busy meanwhile.
    @State private var running = false
    /// Its uploads (rev 6 `attach`).
    @State private var attach = AttachRun()

    var body: some View {
        // rev 4 (D350's second round): the label's {time}, a moment the app
        // formats in the reader's locale and keeps current
        if let at = XbinKit.date(node.props.raw["labelAt"]) {
            XbinMoment(at: at, format: node.props.string("labelFormat"), hour12: node.props.raw["hour12"]?.boolValue, fallback: "time") {
                content(XbinKit.fillTime(node.props.string("label") ?? "", $0))
            }
        } else {
            content(node.props.string("label") ?? "")
        }
    }

    @ViewBuilder
    private func content(_ label: String) -> some View {
        let p = node.props
        let role = p.string("role")
        let busy = p.bool("busy") || running
        let sending = attach.busy ? attach.progress : nil // rev 6: how far its uploads are, in the button
        let text = copied ? "Copied" : sending != nil ? "Uploading \(attach.words)" : label
        // a link action leaves the app: its glyph when the tile gave none, its host named (tree.md §14)
        let leaving = StatNodeView.leaving(p.raw["action"])
        let symbol = copied ? XbinIcons.UI.checkmark : XbinIcons.symbol(p.string("icon")) ?? (leaving != nil ? XbinIcons.symbol("external") : nil)
        // On a widget's card a button beside other things keeps its size
        // (one line, not filling), and labels never wrap.
        let hugs = compact != nil && inHStack
        let fill = (placement == .free || placement == .dock) && !hugs
        // rev 5 (D414): a ring in place of the icon; in a bar and a composer's row it stands alone
        let gauge = XbinGauge(p.raw["gauge"])
        let iconOnly = ((placement == .toolbar || placement == .inlineActions) && (symbol != nil || gauge != nil))
            || (placement == .controls && gauge != nil)
        // Bars and chip rows keep a label on one line; elsewhere it wraps
        // (a long label at a large text size), as the reference's does.
        let oneLine = placement == .toolbar || placement == .chips || placement == .inlineActions || placement == .controls || compact != nil
        let destructive = role == "destructive"
        let row = placement == .list && p.string("style") == nil // a row by itself: its icon in the rows' own column
        let asks = p.has("confirm") && compact == nil && (placement == .list || placement == .free || placement == .dock)
        let button = PressOrMenu(role: destructive ? .destructive : nil, sources: Attach.menu(node, cx: cx), row: row) {
            ButtonPress.press(node, cx: cx, confirm: asks ? here : confirm, copied: { flashCopied() }, running: { running = $0 }, attach: { attach.start(node, cx: cx) })
        } pick: { source in
            attach.start(node, cx: cx, source: source)
        } label: {
            ButtonLabel(text: text, symbol: symbol, busy: busy || attach.busy, iconOnly: iconOnly, fill: fill, oneLine: oneLine, gauge: copied ? nil : gauge,
                        sent: sending?.whole, column: row)
                .padding(.horizontal, placement == .toolbar && !iconOnly ? XbinRowMetrics.barWords : 0)
                .fontWeight(role == "primary" && placement != .toolbar ? .semibold : nil)
        }
        .disabled(p.bool("disabled") || busy || attach.busy || (p.has("attach") && cx?.services.attach == nil))
        .modifier(ButtonKeys(node: node)) // (rev 6)
        .modifier(AsksHere(host: asks ? here : nil))
        .accessibilityLabel(Text(verbatim: copied || sending != nil ? text : p.nonEmpty("spoken") ?? text)) // (spoken: rev 5)
        .accessibilityHint(Text(verbatim: leaving ?? ""))
        // The renderer's accent tint would otherwise win over the destructive
        // role's red outside a list (bordered buttons, bar items).
        // Rev 6: `tone` colours any button (a destructive one stays danger).
        let colour: Color? = destructive ? XbinColor.tone(.danger) : p.tone().map(XbinColor.tone)
        let danger = ToneTint(colour: colour)
        if placement == .toolbar, p.string("style") == "filled" {
            // toolbar rev 3 (D419): the one that stands out — the bar's own tinted glass
            button.buttonStyle(.glassProminent).tint(colour ?? XbinColor.tint)
        // rev 3 (D350): a look of its own, whatever the place, and a compact size
        } else if let style = p.string("style"), ["filled", "tinted", "bordered", "plain"].contains(style), placement != .toolbar {
            let small = p.string("size") == "s"
            Group {
                switch style {
                case "filled": button.buttonStyle(.borderedProminent).foregroundStyle(XbinColor.onTint)
                case "tinted": button.buttonStyle(.bordered).modifier(danger)
                case "bordered": button.buttonStyle(.borderless).modifier(danger).padding(.horizontal, small ? 10 : 14).padding(.vertical, small ? 4 : 8)
                    .frame(minHeight: small ? XbinButtonMetrics.smallHeight : nil)
                    .overlay(RoundedRectangle.xbinPlate.strokeBorder(colour ?? XbinColor.accentText, lineWidth: 1))
                // a small plain button is a 28-pt target too, as the reference's (D350's second round)
                default: button.buttonStyle(.borderless).modifier(danger).frame(minHeight: small ? XbinButtonMetrics.smallHeight : nil)
                }
            }
            .controlSize(small ? .small : compact == nil ? .large : .regular)
            .font(small ? .footnote.weight(.semibold) : nil)
            .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
            .tint(colour ?? XbinColor.tint)
            .fixedSize(horizontal: hugs || small, vertical: false)
        } else {
        switch placement {
        case .free, .dock:
            // A widget's card is small: regular controls there.
            let size: ControlSize = compact == nil ? .large : .regular
            Group {
                switch role ?? "" {
                case "primary": button.buttonStyle(.borderedProminent).controlSize(size).foregroundStyle(XbinColor.onTint).modifier(danger)
                    .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
                case "plain": button.buttonStyle(.borderless).modifier(danger)
                default: button.buttonStyle(.bordered).controlSize(size).modifier(danger)
                    .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
                }
            }
            .fixedSize(horizontal: hugs, vertical: false)
        case .list:
            // (a plain list draws a button's words as any words: the accent says it is one)
            button.modifier(ToneWords(colour: destructive || p.bool("disabled") || busy ? nil : colour ?? XbinColor.accentText))
        case .chips where inBox:
            button.buttonStyle(BoxChipStyle(ink: colour ?? XbinColor.text))
        case .chips:
            button.buttonStyle(.bordered).controlSize(.small).buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius)).modifier(danger)
        case .banner:
            Group {
                switch role ?? "" {
                case "primary": button.buttonStyle(.borderedProminent).foregroundStyle(XbinColor.onTint)
                case "plain": button.buttonStyle(.borderless)
                default: button.buttonStyle(.bordered).modifier(danger)
                }
            }
            .font(.subheadline.weight(.semibold)).controlSize(.regular).buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
        case .inlineActions:
            button.buttonStyle(.borderless).controlSize(.small).foregroundStyle(p.tone().map(XbinColor.toneText) ?? XbinColor.muted)
        case .controls:
            button.buttonStyle(.plain).modifier(ToneWords(colour: destructive ? nil : colour)).modifier(ComposerControlLook(strong: role == "primary"))
        default:
            button.buttonStyle(.borderless).modifier(danger)
        }
        }
    }

    private func flashCopied() {
        copied = true
        Task { @MainActor in
            try? await Task.sleep(for: .seconds(1.2))
            copied = false
        }
    }
}

/// Red for a destructive button where the role alone doesn't colour it.
struct DangerTint: ViewModifier {
    let on: Bool

    func body(content: Content) -> some View { content.modifier(ToneTint(colour: on ? XbinColor.tone(.danger) : nil)) }
}

/// A button's own colour — red for a destructive one, whose role alone
/// doesn't colour it, else its `tone` (rev 6) — where it has one.
struct ToneTint: ViewModifier {
    let colour: Color?

    func body(content: Content) -> some View {
        if let colour { content.tint(colour) } else { content }
    }
}

/// The same for a button whose words take their colour from the foreground.
struct ToneWords: ViewModifier {
    let colour: Color?

    func body(content: Content) -> some View {
        if let colour { content.foregroundStyle(colour) } else { content }
    }
}

/// A button's icon (or spinner while `busy`) and label.
struct ButtonLabel: View {
    let text: String
    let symbol: String?
    let busy: Bool
    var iconOnly = false
    var fill = false
    var oneLine = true
    var gauge: XbinGauge?
    /// How much of what it attaches is up, 0 to 1 (rev 6).
    var sent: Double?
    /// A row of a list by itself: what leads it stands in the column of the other rows' icons (``RowLead``), so
    /// the words of rows under each other begin at one line whatever their icons' widths.
    var column = false
    @ScaledMetric(relativeTo: .body) private var iconSide: CGFloat = 24

    var body: some View {
        HStack(spacing: column ? 12 : 6) {
            if sent != nil || busy || gauge != nil || symbol != nil {
                lead.frame(width: column ? min(iconSide, 38) + 2 : nil)
            }
            if !(iconOnly && (symbol != nil || gauge != nil || busy)) && !text.isEmpty {
                Text(verbatim: text).lineLimit(oneLine ? 1 : nil)
            }
        }
        .frame(maxWidth: fill ? .infinity : nil)
    }

    @ViewBuilder private var lead: some View {
        if let sent {
            UploadRing(value: sent)
        } else if busy {
            ProgressView().controlSize(.small)
        } else if let gauge {
            XbinGaugeRing(gauge)
        } else if let symbol {
            Image(systemName: symbol)
        }
    }
}

/// How a control of a composer's own row looks (composer rev 3): small and
/// quiet, on one line, a 44 pt target.
struct ComposerControlLook: ViewModifier {
    /// A `primary` one: what waits for the person.
    var strong = false

    func body(content: Content) -> some View {
        content.font(.footnote.weight(strong ? .semibold : .medium)).foregroundStyle(strong ? XbinColor.warn : XbinColor.muted)
            .frame(minHeight: 44)
            .contentShape(Rectangle())
    }
}

/// `toggle`: `value` is controlled (`change {value}`).
struct ToggleNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinConfirm) private var confirm
    /// Its action's call runs (D350): held meanwhile.
    @State private var running = false

    var body: some View {
        // rev 2 (D350): the change runs the toggle's action when no live handler takes it
        let isOn = mainBinding(
            get: { node.value("value")?.boolValue ?? false },
            set: { cx?.act(node, "change", ["value": .bool($0)], confirm: confirm) { running = $0 } }
        )
        Toggle(isOn: isOn) {
            HStack(spacing: 4) {
                Text(verbatim: node.props.string("label") ?? "")
                NodeTip(node: node, label: node.props.string("label") ?? "")
            }
        }
        // A switch is on in green (the platform's, and the reference's
        // `ok`), not in the accent.
        .tint(XbinColor.tone(.ok))
        .disabled(node.props.bool("disabled") || running)
    }
}

/// `picker`: menu (default), segmented or inline; `value` is controlled
/// (`change {value}`). Rev 4 (D419): chips, a sheet, a drum, several at once
/// (Pickers.swift).
struct PickerNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.dynamicTypeSize) private var typeSize

    var body: some View {
        let p = node.props
        let options = PickerOption.list(p)
        let label = p.string("label") ?? ""
        let style = p.string("style") ?? "menu"
        let selection = mainBinding(
            get: { node.value("value") ?? .null },
            set: { v in
                // rev 2 (D350): the change runs the picker's action when no live handler takes it
                if v != (node.value("value") ?? .null) { cx?.act(node, "change", ["value": v], confirm: confirm) }
            }
        )
        let picker = Picker(selection: selection) {
            PickerOptionItems(options: options)
        } label: {
            HStack(spacing: 4) {
                Text(verbatim: label)
                NodeTip(node: node, label: label)
            }
        }
        .disabled(p.bool("disabled"))
        switch style {
        case "chips": ChipsPicker(node: node)
        case "sheet": SheetPicker(node: node)
        case "wheel": WheelPicker(node: node, selection: selection)
        case "inline" where PickerState(node).isRich: InlineOptions(node: node)
        case "segmented":
            if placement == .toolbar || placement == .controls || label.isEmpty {
                picker.pickerStyle(.segmented).labelsHidden()
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(spacing: 4) {
                        Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted)
                        NodeTip(node: node, label: label)
                    }
                    picker.pickerStyle(.segmented).labelsHidden()
                }
            }
        case "inline" where placement == .list:
            // (the system gives a label its own row over the options, an empty one too)
            if label.isEmpty { picker.pickerStyle(.inline).labelsHidden() } else { picker.pickerStyle(.inline) }
        case "inline":
            InlineChoices(options: options, selection: selection, label: label)
        default:
            if placement == .toolbar || placement == .controls {
                BarPicker(options: options, selection: selection, label: label, inComposer: placement == .controls)
                    .disabled(p.bool("disabled"))
            } else if typeSize.isAccessibilitySize {
                // the system's own row is as high as one line of the choice here, and draws the rest over its neighbours:
                // the label, and the choice on a line under it
                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 4) {
                        Text(verbatim: label)
                        NodeTip(node: node, label: label)
                    }
                    BarPicker(options: options, selection: selection, label: label, ownLine: true)
                }
                .disabled(p.bool("disabled"))
            } else if placement == .list || label.isEmpty {
                picker.pickerStyle(.menu)
            } else {
                // (the system writes a menu picker's label in a list or a form alone: in a card, and in a sheet that fits, it is ours)
                HStack(spacing: 12) {
                    HStack(spacing: 4) {
                        Text(verbatim: label)
                        NodeTip(node: node, label: label)
                    }
                    .layoutPriority(1) // (a long choice is cut short, never what it is a choice of)
                    BarPicker(options: options, selection: selection, label: label, trailing: true)
                }
                .disabled(p.bool("disabled"))
            }
        }
    }
}

/// A menu picker in a bar: its current choice, small and on one line
/// (truncated in the middle past 150 points), with the up-down chevrons;
/// the options open as a menu with a check on the current one. A full-size
/// menu picker crowded a chat's title out of the bar.
private struct BarPicker: View {
    let options: [PickerOption]
    let selection: Binding<JSONValue>
    let label: String
    /// In a composer's own row (rev 3): that row's look, and more of the name.
    var inComposer = false
    /// Under its label in a list, at the accessibility sizes: the whole
    /// line, in text that still fits a choice's name on it.
    var ownLine = false
    /// Beside its label in a card or a sheet that fits: at the line's end, as wide as is left.
    var trailing = false
    @ScaledMetric(relativeTo: .subheadline) private var maxWidth: CGFloat = 150
    @ScaledMetric(relativeTo: .footnote) private var maxWidthInComposer: CGFloat = 190

    var body: some View {
        let current = options.first { $0.value == selection.wrappedValue }
        let shown = current?.label ?? label
        Menu {
            Picker(selection: selection) {
                PickerOptionItems(options: options)
            } label: {
                Text(verbatim: label)
            }
            .pickerStyle(.inline)
        } label: {
            let face = HStack(spacing: 4) {
                Text(verbatim: shown)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: ownLine || trailing ? .infinity : inComposer ? maxWidthInComposer : maxWidth,
                           alignment: ownLine ? .leading : trailing ? .trailing : .center)
                Image(systemName: XbinIcons.UI.pickerChevrons)
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(XbinColor.muted)
            }
            if ownLine {
                face.font(.body).foregroundStyle(XbinColor.accentText).dynamicTypeSize(...DynamicTypeSize.accessibility1)
            } else if trailing {
                face.font(.body).foregroundStyle(XbinColor.accentText)
            } else if inComposer {
                face.modifier(ComposerControlLook())
            } else {
                face.font(.subheadline.weight(.medium))
            }
        }
        .accessibilityLabel(Text(verbatim: label.isEmpty ? shown : "\(label): \(shown)"))
    }
}

/// An inline picker outside a `List`: its options as a card of rows with a
/// check on the selected one.
private struct InlineChoices: View {
    let options: [PickerOption]
    let selection: Binding<JSONValue>
    let label: String

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            if !label.isEmpty { Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted).padding(.horizontal, 16) }
            VStack(spacing: 0) {
                ForEach(Array(options.enumerated()), id: \.offset) { i, o in
                    if i > 0 { Divider().padding(.leading, 16) }
                    Button { selection.wrappedValue = o.value } label: {
                        HStack {
                            PickerOptionLabel(option: o).foregroundStyle(XbinColor.text)
                            Spacer()
                            if selection.wrappedValue == o.value {
                                Image(systemName: XbinIcons.UI.checkmark).foregroundStyle(XbinColor.accentText)
                            }
                        }
                        .padding(.horizontal, 16)
                        .padding(.vertical, 11)
                        .contentShape(Rectangle())
                    }
                    .buttonStyle(.plain)
                }
            }
            .background(XbinColor.surface, in: RoundedRectangle.xbinPlate)
        }
    }
}
#endif
