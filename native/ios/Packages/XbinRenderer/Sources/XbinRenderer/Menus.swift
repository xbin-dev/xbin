#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// `menu`: a pull-down of its buttons (dividers between groups). Rev 3
/// (D419): with a `tap` listener it is a button whose menu opens on a long
/// press (Send, held: Send later) — VoiceOver has what is in the menu as the
/// button's actions; `style` and `role` give it a button's look, `disabled`
/// turns it off.
struct MenuNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement
    @Environment(\.xbinConfirm) private var confirm
    @Environment(\.xbinInHStack) private var inHStack
    /// The host's own items, when this is the root screen's ⋯ (XbinHostMenu).
    @Environment(\.xbinHostMenuHere) private var hostMenu

    var body: some View {
        let look = MenuLook(node: node, placement: placement)
        Group {
            if node.listens(to: "tap") {
                Menu { items } label: { label(look) } primaryAction: { cx?.emit(node, "tap") }
                    .accessibilityActions { MenuVoiceActions(menu: node, cx: cx, confirm: confirm) }
            } else {
                Menu { items } label: { label(look) }
            }
        }
        .modifier(look)
        .disabled(node.props.bool("disabled"))
    }

    @ViewBuilder private var items: some View {
        let tile = hostMenu?.items ?? []
        MenuItemsView(menu: node, cx: cx, confirm: confirm)
        if !tile.isEmpty {
            Section {
                ForEach(tile) { item in
                    Button(item.title, systemImage: item.systemImage) { item.action() }
                }
            }
        }
    }

    @ViewBuilder private func label(_ look: MenuLook) -> some View {
        let label = node.props.string("label") ?? ""
        let symbol = XbinIcons.symbol(node.props.string("icon"))
        if placement == .toolbar, let symbol {
            Label(label.isEmpty ? "More" : label, systemImage: symbol).labelStyle(.iconOnly)
        } else if placement == .controls {
            HStack(spacing: 5) {
                if let symbol { Image(systemName: symbol) }
                Text(verbatim: label).lineLimit(1)
                Image(systemName: XbinIcons.UI.pickerChevrons).font(.caption2.weight(.semibold))
            }
            .modifier(ComposerControlLook())
        } else if look.isButton && placement != .toolbar {
            HStack(spacing: 6) {
                if let symbol { Image(systemName: symbol) }
                Text(verbatim: label)
                if !node.listens(to: "tap") { Image(systemName: XbinIcons.UI.pickerChevrons).font(.caption2.weight(.semibold)) }
            }
            .fontWeight(.semibold)
            .frame(maxWidth: (placement == .free || placement == .dock) && !inHStack ? .infinity : nil)
        } else {
            Label {
                Text(verbatim: label)
            } icon: {
                if let symbol { Image(systemName: symbol) }
            }
        }
    }
}

/// How a menu looks: as before, unless it has a button's `style` or `role`,
/// or a button's tap — then as a button does in its place.
private struct MenuLook: ViewModifier {
    enum Style: String { case filled, tinted, bordered, plain }

    let style: Style?
    let inBar: Bool

    @MainActor
    init(node: XbinNode, placement: XbinPlacement) {
        inBar = placement == .toolbar
        if let s = Style(rawValue: node.props.string("style") ?? "") {
            style = s
        } else if placement == .toolbar || placement == .controls || !(node.listens(to: "tap") || node.props.has("role")) {
            style = nil
        } else if placement == .list {
            style = .plain
        } else {
            style = node.props.string("role") == "primary" ? .filled : .tinted
        }
    }

    var isButton: Bool { style != nil }

    func body(content: Content) -> some View {
        let border = ButtonBorderShape.roundedRectangle(radius: XbinShapes.radius)
        switch style {
        case nil:
            content
        case .filled where inBar:
            // (with `.menuStyle(.button)`, or `.glassProminent`, a bar draws a menu as any other: iOS 27.2)
            content.buttonStyle(.borderedProminent).tint(XbinColor.tint)
        case _ where inBar: // (a bar draws the other looks by itself, as for a button)
            content
        case .filled:
            content.menuStyle(.button).buttonStyle(.borderedProminent).foregroundStyle(XbinColor.onTint).buttonBorderShape(border).controlSize(.large)
        case .tinted:
            content.menuStyle(.button).buttonStyle(.bordered).buttonBorderShape(border).controlSize(.large)
        case .bordered:
            content.menuStyle(.button).buttonStyle(.borderless).padding(.horizontal, 14).padding(.vertical, 8)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.accentText, lineWidth: 1))
        case .plain:
            content.menuStyle(.button).buttonStyle(.borderless)
        }
    }
}

/// A menu's items: its buttons, dividers, (rev 2) submenus — a `menu`
/// inside a `menu` opens as a submenu — and (rev 3) a picker's options and a
/// toggle, ticked. Context and confirm host are passed in: a menu is rendered
/// outside the environment of the view that holds it.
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
                ActionButton(node: b, cx: cx, confirm: confirm).keyboardShortcut(KeyShortcut(b.props)?.keys)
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
                .disabled(sub.props.bool("disabled"))
            case .picker(let p):
                MenuPicker(node: p, cx: cx, confirm: confirm)
            case .toggle(let t):
                Toggle(t.props.string("label") ?? "", isOn: mainBinding(
                    get: { t.value("value")?.boolValue ?? false },
                    set: { cx?.act(t, "change", ["value": .bool($0)], confirm: confirm) }))
                    .disabled(t.props.bool("disabled"))
            }
        }
    }
}

/// A picker inside a menu (rev 3): its options there, ticked, under its label
/// — or, with `style="menu"`, behind an item of its own that says the choice.
private struct MenuPicker: View {
    let node: XbinNode
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?

    var body: some View {
        let state = PickerState(node, inMenu: true)
        if !state.multiple, node.props.string("style") == "menu" {
            Picker(selection: mainBinding(get: { node.value("value") ?? .null },
                                          set: { v in if let o = state.options.first(where: { $0.value == v }) { choose(o) } })) {
                PickerOptionItems(options: state.options)
            } label: {
                Text(verbatim: state.label)
            }
            .pickerStyle(.menu)
        } else {
            // ticked items of the menu's own (an inline Picker leaves its label out there: iOS 27.2)
            ForEach(Array(PickerOptions.sections(state.options).enumerated()), id: \.element.id) { i, s in
                let heading = [i == 0 ? state.label : "", s.title].filter { !$0.isEmpty }.joined(separator: ": ")
                Section {
                    ForEach(s.options) { o in
                        Toggle(isOn: mainBinding(get: { PickerState(node, inMenu: true).isOn(o) }, set: { _ in choose(o) })) { PickerOptionLabel(option: o) }
                    }
                } header: {
                    if !heading.isEmpty { Text(verbatim: heading) }
                }
            }
        }
    }

    private func choose(_ o: PickerOption) {
        if let e = PickerState(node, inMenu: true).tap(o) { cx?.act(node, e.type, e.payload, confirm: confirm) }
    }
}

/// What is in a menu that opens on a long press, as VoiceOver's actions on
/// its button.
private struct MenuVoiceActions: View {
    let menu: XbinNode
    let cx: XbinRenderContext?
    let confirm: ConfirmHost?

    var body: some View {
        ForEach(MenuItems.actions(menu)) { a in
            Button(a.name) {
                switch a.does {
                case .press(let b): ButtonPress.press(b, cx: cx, confirm: confirm, copied: {})
                case .choose(let p, let o):
                    if let e = PickerState(p, inMenu: true).tap(o) { cx?.act(p, e.type, e.payload, confirm: confirm) }
                case .flip(let t):
                    cx?.act(t, "change", ["value": .bool(!(t.value("value")?.boolValue ?? false))], confirm: confirm)
                }
            }
        }
    }
}

/// A button's `shortcut` (rev 6, D419): its keys while it is on screen in the
/// tree in front and the first that has them (``ShortcutKeys``). SwiftUI
/// itself gives a disabled button none.
struct ButtonKeys: ViewModifier {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinInFront) private var inFront
    @Environment(\.xbinOffstage) private var offstage
    @Environment(\.xbinLayer) private var layer

    func body(content: Content) -> some View {
        if let keys = KeyShortcut(node.props), let cx {
            let has = inFront && !offstage && cx.keys.has(node.key, in: cx.model.root)
            content
                .keyboardShortcut(has ? keys.keys : nil)
                .onAppear { say(keys) }
                .onDisappear { cx.keys.hide(node.key) }
                .onChange(of: keys.id) { say(keys) }
                .onChange(of: offstage) { say(keys) }
        } else {
            content
        }
    }

    private func say(_ keys: KeyShortcut) {
        if offstage { cx?.keys.hide(node.key) } else { cx?.keys.show(node.key, keys, layer: layer) }
    }
}

/// What a sheet or a drawer of the tree holds: while it is up the buttons
/// under it have no keys.
struct FrontLayer: ViewModifier {
    @Environment(\.xbin) private var cx
    @Environment(\.xbinLayer) private var layer

    func body(content: Content) -> some View {
        let up = layer + 1
        content
            .environment(\.xbinLayer, up)
            .onAppear { cx?.keys.raise(up) }
            .onDisappear { cx?.keys.lower(up) }
    }
}

/// …as SwiftUI has them.
extension KeyShortcut {
    var keys: KeyboardShortcut {
        let k: KeyEquivalent
        switch key {
        case .character(let c): k = KeyEquivalent(c)
        case .named(let n):
            switch n {
            case .return: k = .return
            case .escape: k = .escape
            case .delete: k = .delete
            case .tab: k = .tab
            case .space: k = .space
            case .up: k = .upArrow
            case .down: k = .downArrow
            case .left: k = .leftArrow
            case .right: k = .rightArrow
            case .home: k = .home
            case .end: k = .end
            case .pageup: k = .pageUp
            case .pagedown: k = .pageDown
            }
        }
        var m: EventModifiers = []
        if cmd { m.insert(.command) }
        if shift { m.insert(.shift) }
        if alt { m.insert(.option) }
        if ctrl { m.insert(.control) }
        return KeyboardShortcut(k, modifiers: m)
    }
}
#endif
