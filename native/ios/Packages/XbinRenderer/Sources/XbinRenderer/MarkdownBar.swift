#if canImport(UIKit)
import Observation
import SwiftUI
import UIKit
import XbinRendererModel

/// What stands over the keyboard of a `field` with a bar of its own (D419):
/// the tile's items (its `toolbar` child), the markdown marks
/// (`format="markdown"`), and Hide keyboard at the end, as over every field.
@MainActor
@Observable
final class InputBarModel {
    var markdown = false
    var toolbar: XbinNode?
    /// The marks that are on where the caret is.
    private(set) var active: Set<MarkdownEdit.Command> = []
    /// The text control it acts on.
    @ObservationIgnored let handle = TextInputHandle()
    @ObservationIgnored var cx: XbinRenderContext?
    @ObservationIgnored var confirm: ConfirmHost?

    func edited(_ text: String, _ selection: Range<Int>) {
        let now = MarkdownEdit.active(in: text, selection: selection)
        if now != active { active = now }
    }
}

/// The bar as the text control's accessory: Hide keyboard's toolbar as over
/// every field (Keyboard.swift), and before it a plate with what the tile and
/// markdown give, scrolled sideways where it is too long. (As an item of that
/// toolbar the plate was folded into a ⋯.)
final class XbinInputBar: UIView {
    let model: InputBarModel
    private let bar: UIView
    private let host: UIHostingController<InputBarItems>

    init(_ model: InputBarModel, owner: UIResponder) {
        self.model = model
        bar = XbinKeyboard.accessory(for: owner)
        host = UIHostingController(rootView: InputBarItems(model: model))
        super.init(frame: bar.frame)
        autoresizingMask = .flexibleWidth
        host.view.backgroundColor = .clear
        host.safeAreaRegions = []
        addSubview(bar)
        addSubview(host.view)
    }

    @available(*, unavailable)
    required init?(coder: NSCoder) { nil }

    override func layoutSubviews() {
        super.layoutSubviews()
        bar.frame = bounds
        // the bar's margin, and the room of Hide keyboard's button at its end
        let (margin, button): (CGFloat, CGFloat) = (16, 76)
        let left = effectiveUserInterfaceLayoutDirection == .rightToLeft ? button : margin
        host.view.frame = CGRect(x: left, y: 0, width: max(0, bounds.width - margin - button), height: bounds.height)
    }

    /// The accessory `v` should have: `bar`'s, or Hide keyboard alone.
    static func set(_ bar: InputBarModel?, on v: XbinField) {
        guard v.inputAccessoryView == nil || (v.inputAccessoryView as? XbinInputBar)?.model !== bar else { return }
        v.inputAccessoryView = accessory(bar, v)
        if v.isFirstResponder { v.reloadInputViews() }
    }

    static func set(_ bar: InputBarModel?, on v: XbinTextView) {
        guard v.inputAccessoryView == nil || (v.inputAccessoryView as? XbinInputBar)?.model !== bar else { return }
        v.inputAccessoryView = accessory(bar, v)
        if v.isFirstResponder { v.reloadInputViews() }
    }

    static func set(_ bar: InputBarModel?, on v: UITextField) { if let f = v as? XbinField { set(bar, on: f) } }

    private static func accessory(_ bar: InputBarModel?, _ owner: UIResponder) -> UIView {
        bar.map { XbinInputBar($0, owner: owner) } ?? XbinKeyboard.accessory(for: owner)
    }
}

/// The tile's items, then the marks: a row of its own, as high as the bar.
struct InputBarItems: View {
    let model: InputBarModel

    var body: some View {
        let own = model.toolbar?.children ?? []
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 2) {
                ForEach(own) { item in
                    NodeView(node: item).fixedSize().frame(minWidth: 40, minHeight: 44)
                }
                if !own.isEmpty && model.markdown {
                    Rectangle().fill(XbinColor.border).frame(width: 1, height: 22).padding(.horizontal, 4)
                }
                if model.markdown {
                    ForEach(MarkdownEdit.Command.allCases) { c in
                        MarkButton(command: c, on: model.active.contains(c)) { model.handle.mark(c) }
                    }
                }
            }
            .padding(.horizontal, 8)
        }
        .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
        .clipShape(Capsule())
        .glassEffect(.regular, in: Capsule())
        .environment(\.xbin, model.cx)
        .environment(\.xbinConfirm, model.confirm)
        .environment(\.xbinImages, model.cx?.images)
        .environment(\.xbinPlacement, .toolbar)
        .tint(XbinColor.tint)
        // (a bar over the keyboard keeps its height; the marks show large under a long press)
        .dynamicTypeSize(...DynamicTypeSize.xxxLarge)
    }
}

/// One mark: pressed while it is on where the caret is.
private struct MarkButton: View {
    let command: MarkdownEdit.Command
    let on: Bool
    let press: () -> Void

    var body: some View {
        Button(action: press) {
            Image(systemName: command.symbol)
                .font(.body.weight(on ? .bold : .regular))
                .foregroundStyle(on ? XbinColor.accentText : XbinColor.text)
                .frame(width: 38, height: 34)
                .background(on ? XbinColor.selection : Color.clear, in: .xbinPlate)
                .frame(height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityLabel(Text(verbatim: command.label))
        .accessibilityAddTraits(on ? .isSelected : [])
        .accessibilityShowsLargeContentViewer { Label(command.label, systemImage: command.symbol) }
    }
}
#endif
