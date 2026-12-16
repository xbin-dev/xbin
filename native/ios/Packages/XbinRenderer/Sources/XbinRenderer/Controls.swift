#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// Controls (plans/native.md §8.3): button, toggle, picker, menu. The field
// is Field.swift.

/// A button's tap: its confirmation dialog first (`confirm`), then the
/// native copy (`copy`, no round trip), then the tile's `tap`.
@MainActor
enum ButtonPress {
    static func press(_ node: XbinNode, cx: XbinRenderContext?, confirm: ConfirmHost?, copied: @escaping @MainActor () -> Void) {
        let p = node.props
        guard !p.bool("disabled"), !p.bool("busy") else { return }
        let go: @MainActor () -> Void = {
            if let text = p.string("copy") {
                // rev 2: a message's Markdown — its source as plain text only, since the owner's
                // Copy as Markdown (2026-12-16; it was rich text, #34): a paste anywhere is the markdown
                if p.string("copyFormat") == "markdown" { cx?.services.copyMarkdown(text) } else { cx?.services.copy(text) }
                copied()
            }
            if node.listens(to: "tap") { cx?.emit(node, "tap") }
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
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.xbinCompact) private var compact
    @Environment(\.xbinInHStack) private var inHStack
    @State private var copied = false

    var body: some View {
        let p = node.props
        let role = p.string("role")
        let busy = p.bool("busy")
        let text = copied ? "Copied" : (p.string("label") ?? "")
        let symbol = copied ? XbinIcons.UI.checkmark : XbinIcons.symbol(p.string("icon"))
        // On a widget's card a button beside other things keeps its size
        // (one line, not filling), and labels never wrap.
        let hugs = compact != nil && inHStack
        let fill = (placement == .free || placement == .dock) && !hugs
        let iconOnly = (placement == .toolbar || placement == .inlineActions) && symbol != nil
        // Bars and chip rows keep a label on one line; elsewhere it wraps
        // (a long label at a large text size), as the reference's does.
        let oneLine = placement == .toolbar || placement == .chips || placement == .inlineActions || compact != nil
        let destructive = role == "destructive"
        let button = Button(role: destructive ? .destructive : nil) {
            ButtonPress.press(node, cx: cx, confirm: confirm) { flashCopied() }
        } label: {
            ButtonLabel(text: text, symbol: symbol, busy: busy, iconOnly: iconOnly, fill: fill, oneLine: oneLine)
                .fontWeight(role == "primary" && placement != .toolbar ? .semibold : nil)
        }
        .disabled(p.bool("disabled") || busy)
        .accessibilityLabel(Text(verbatim: text))
        // The renderer's accent tint would otherwise win over the destructive
        // role's red outside a list (bordered buttons, bar items).
        let danger = DangerTint(on: destructive)
        switch placement {
        case .free, .dock:
            // A widget's card is small: regular controls there.
            let size: ControlSize = compact == nil ? .large : .regular
            Group {
                switch role ?? "" {
                case "primary": button.buttonStyle(.borderedProminent).controlSize(size).foregroundStyle(XbinColor.onTint)
                    .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
                case "plain": button.buttonStyle(.borderless)
                default: button.buttonStyle(.bordered).controlSize(size).modifier(danger)
                    .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
                }
            }
            .fixedSize(horizontal: hugs, vertical: false)
        case .list:
            button
        case .chips:
            button.buttonStyle(.bordered).controlSize(.small).buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius)).modifier(danger)
        case .inlineActions:
            button.buttonStyle(.borderless).controlSize(.small).foregroundStyle(XbinColor.muted)
        default:
            button.buttonStyle(.borderless).modifier(danger)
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

    func body(content: Content) -> some View {
        if on { content.tint(XbinColor.tone(.danger)) } else { content }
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

    var body: some View {
        HStack(spacing: 6) {
            if busy {
                ProgressView().controlSize(.small)
            } else if let symbol {
                Image(systemName: symbol)
            }
            if !(iconOnly && (symbol != nil || busy)) && !text.isEmpty {
                Text(verbatim: text).lineLimit(oneLine ? 1 : nil)
            }
        }
        .frame(maxWidth: fill ? .infinity : nil)
    }
}

/// `menu`: a pull-down of its buttons (dividers between groups).
struct MenuNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinConfirm) private var confirm
    /// The host's own items, when this is the root screen's ⋯ (XbinHostMenu).
    @Environment(\.xbinHostMenuHere) private var hostMenu

    var body: some View {
        let p = node.props
        let label = p.string("label") ?? ""
        let symbol = XbinIcons.symbol(p.string("icon"))
        let context = cx
        let host = confirm
        let tile = hostMenu?.items ?? []
        Menu {
            MenuItemsView(menu: node, cx: context, confirm: host)
            if !tile.isEmpty {
                Section {
                    ForEach(tile) { item in
                        Button(item.title, systemImage: item.systemImage) { item.action() }
                    }
                }
            }
        } label: {
            if placement == .toolbar, let symbol {
                Label(label.isEmpty ? "More" : label, systemImage: symbol).labelStyle(.iconOnly)
            } else {
                Label {
                    Text(verbatim: label)
                } icon: {
                    if let symbol { Image(systemName: symbol) }
                }
            }
        }
    }
}

/// A menu's items: its buttons, dividers and (rev 2) submenus — a `menu`
/// inside a `menu` opens as a submenu. Context and confirm host are passed
/// in: a menu is rendered outside the environment of the view that holds it.
struct MenuItemsView: View {
    let menu: XbinNode
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?

    var body: some View {
        ForEach(Array(MenuItems.items(menu).enumerated()), id: \.offset) { _, item in
            switch item {
            case .divider:
                Divider()
            case .button(let b):
                ActionButton(node: b, cx: cx, confirm: confirm)
            case .submenu(let sub):
                Menu {
                    MenuItemsView(menu: sub, cx: cx, confirm: confirm)
                } label: {
                    if let symbol = XbinIcons.symbol(sub.props.string("icon")) {
                        Label(sub.props.string("label") ?? "", systemImage: symbol)
                    } else {
                        Text(verbatim: sub.props.string("label") ?? "")
                    }
                }
            }
        }
    }
}

/// `toggle`: `value` is controlled (`change {value}`).
struct ToggleNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx

    var body: some View {
        let isOn = mainBinding(
            get: { node.value("value")?.boolValue ?? false },
            set: { cx?.emit(node, "change", ["value": .bool($0)]) }
        )
        Toggle(isOn: isOn) {
            Text(verbatim: node.props.string("label") ?? "")
        }
        // A switch is on in green (the platform's, and the reference's
        // `ok`), not in the accent.
        .tint(XbinColor.tone(.ok))
        .disabled(node.props.bool("disabled"))
    }
}

/// `picker`: menu (default), segmented or inline; `value` is controlled
/// (`change {value}`).
struct PickerNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let p = node.props
        let options = PickerOption.list(p)
        let label = p.string("label") ?? ""
        let style = p.string("style") ?? "menu"
        let selection = mainBinding(
            get: { node.value("value") ?? .null },
            set: { v in
                if v != (node.value("value") ?? .null) { cx?.emit(node, "change", ["value": v]) }
            }
        )
        let picker = Picker(selection: selection) {
            ForEach(options) { o in
                PickerOptionLabel(option: o).tag(o.value)
            }
        } label: {
            Text(verbatim: label)
        }
        .disabled(p.bool("disabled"))
        switch style {
        case "segmented":
            if placement == .toolbar || label.isEmpty {
                picker.pickerStyle(.segmented).labelsHidden()
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    Text(verbatim: label).font(.footnote).foregroundStyle(XbinColor.muted)
                    picker.pickerStyle(.segmented).labelsHidden()
                }
            }
        case "inline" where placement == .list:
            picker.pickerStyle(.inline)
        case "inline":
            InlineChoices(options: options, selection: selection, label: label)
        default:
            if placement == .toolbar {
                BarPicker(options: options, selection: selection, label: label)
                    .disabled(p.bool("disabled"))
            } else {
                picker.pickerStyle(.menu)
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
    @ScaledMetric(relativeTo: .subheadline) private var maxWidth: CGFloat = 150

    var body: some View {
        let current = options.first { $0.value == selection.wrappedValue }
        let shown = current?.label ?? label
        Menu {
            Picker(selection: selection) {
                ForEach(options) { o in
                    PickerOptionLabel(option: o).tag(o.value)
                }
            } label: {
                Text(verbatim: label)
            }
            .pickerStyle(.inline)
        } label: {
            HStack(spacing: 4) {
                Text(verbatim: shown)
                    .lineLimit(1)
                    .truncationMode(.middle)
                    .frame(maxWidth: maxWidth)
                Image(systemName: XbinIcons.UI.pickerChevrons)
                    .font(.caption2.weight(.semibold))
                    .foregroundStyle(XbinColor.muted)
            }
            .font(.subheadline.weight(.medium))
        }
        .accessibilityLabel(Text(verbatim: label.isEmpty ? shown : "\(label): \(shown)"))
    }
}

private struct PickerOptionLabel: View {
    let option: PickerOption

    var body: some View {
        if let symbol = XbinIcons.symbol(option.icon) {
            Label(option.label, systemImage: symbol)
        } else {
            Text(verbatim: option.label)
        }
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
