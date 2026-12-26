#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// `composer style="box"` (rev 5, D426): one box over the transcript's end with
// everything in it. While nobody writes in it, one line: +, the words, the
// controls, the mic or Send. The caret in it, a draft, a dictation: the text
// has its lines, the controls the row under them. What it shows when is
// ``ComposerBox``; the reference is web/xb/render-composer.js.

struct ComposerBoxView<Chips: View>: View {
    let composer: ChatComposer
    @Binding var text: String
    let onSend: @MainActor (String) -> Void
    let onStop: (@MainActor () -> Void)?
    let onAttach: (@MainActor () -> Void)?
    let onRemoveAttachment: (@MainActor (String) -> Void)?
    let extras: ComposerExtras
    let chips: Chips
    @State private var input = TextInputHandle()
    @State private var composing = false
    @State private var typing = false
    @State private var focusToken = FocusToken()
    @Environment(\.accessibilityReduceMotion) private var still
    /// The controls need this much of the one line (``ComposerLine/leastBar``), more of it in large text.
    @ScaledMetric(relativeTo: .footnote) private var least = CGFloat(ComposerLine.leastBar)

    var body: some View {
        let ear = extras.dictation
        let heard = ear?.state
        let matches = composer.slashMatches(text)
        VStack(alignment: .leading, spacing: 8) {
            if !matches.isEmpty { SlashPalette(commands: matches) { text = "/\($0.bare) " } }
            if !composer.replies.isEmpty { replies }
            box(ear, heard)
            if let ear, heard == nil, let problem = ear.app.problem(ear.composer) {
                Text(verbatim: problem).font(.caption).foregroundStyle(XbinColor.muted)
                    .padding(.horizontal, 12).padding(.vertical, 6)
                    .modifier(FloatingPlate())
                    .accessibilityIdentifier("composer-problem")
            }
        }
        // the app asked for the caret here (D335), or the tile did (`focus`): as it appears, and whenever the value changes
        .onChange(of: extras.focus?.asked ?? 0) { _, _ in input.takeFocus() }
        .task(id: extras.focusToken ?? "") { if focusToken.take(extras.focusToken) { input.takeFocus() } }
    }

    private func box(_ ear: ComposerEar?, _ heard: DictationState?) -> some View {
        let line = ComposerBox.oneLine(typing: typing, draft: text, hearing: heard != nil) && !composing
        return BoxLayout(line: line, least: least) {
            if hasTop { top.layoutValue(key: BoxPart.self, value: .top) }
            words(line, hidden: heard != nil)
            if let heard {
                AtMost(height: 140) {
                    ScrollView { HeardText(heard: heard).font(.body).frame(maxWidth: .infinity, alignment: .leading) }
                        .defaultScrollAnchor(.bottom)
                }
                .layoutValue(key: BoxPart.self, value: .heard)
            }
            // how wide the words over an empty text are, on one line
            Text(verbatim: composer.placeholder).font(.body).lineLimit(1).fixedSize().hidden().accessibilityHidden(true)
                .layoutValue(key: BoxPart.self, value: .ruler)
            if let ear, let heard {
                BoxButton(XbinIcons.UI.close, "Cancel dictation") { ear.cancel() }.layoutValue(key: BoxPart.self, value: .plus)
                EarLine(ear: ear, heard: heard).padding(.leading, 4).layoutValue(key: BoxPart.self, value: .bar)
                BoxButton("checkmark", "Use these words", filled: true) { text = Dictated.joined(text, ear.accept()) }
                    .accessibilityIdentifier("composer-dictation-done")
                    .layoutValue(key: BoxPart.self, value: .end)
            } else {
                if composer.canAttach, let onAttach {
                    BoxButton(XbinIcons.UI.attach, "Attach", action: onAttach).disabled(composer.disabled)
                        .layoutValue(key: BoxPart.self, value: .plus)
                }
                if let controls = extras.controls { controls.layoutValue(key: BoxPart.self, value: .bar) }
                end(ear).layoutValue(key: BoxPart.self, value: .end)
            }
        }
        .padding(.horizontal, 2)
        .frame(maxWidth: .infinity)
        .modifier(FloatingPlate())
        .contentShape(Rectangle())
        .onTapGesture { if heard == nil, !composer.disabled { input.takeFocus() } }
        .opacity(composer.disabled ? 0.6 : 1)
        .animation(still ? nil : .snappy(duration: 0.25), value: line)
        .animation(still ? nil : .snappy(duration: 0.25), value: heard == nil)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("composer-box")
    }

    private func words(_ line: Bool, hidden: Bool) -> some View {
        var style = ComposerView<Chips>.style(composer)
        style.placeholderLines = line ? 1 : 0
        style.placeholderReads = true
        return XbinTextArea(text: text, asOf: input.changes, style: style, lines: 1...6, handle: input, ownHide: true,
                            onInput: { text = $0 },
                            onFocus: { typing = $0; extras.onFocus?($0) },
                            onComposing: { composing = $0 },
                            onPasteFiles: extras.onPasteFiles)
            .disabled(composer.disabled)
            .opacity(hidden ? 0 : 1)
            .allowsHitTesting(!hidden)
            .accessibilityHidden(hidden)
            .layoutValue(key: BoxPart.self, value: .text)
    }

    // MARK: What the box ends with

    private func end(_ ear: ComposerEar?) -> some View {
        let e = ComposerBox.end(draft: text, composing: composing, busy: composer.busy, canStop: onStop != nil,
                                disabled: composer.disabled, mic: ear?.app.available == true)
        return HStack(spacing: 0) {
            if typing {
                BoxButton("keyboard.chevron.compact.down", "Hide keyboard") { XbinKeyboard.hide() }.accessibilityIdentifier("keyboard-hide")
            }
            if e.stop { BoxButton(XbinIcons.UI.stop, "Stop", plate: XbinColor.fill, ink: XbinColor.text, small: true) { onStop?() } }
            switch e.last {
            case .mic?:
                BoxButton("mic", "Dictate") {
                    XbinKeyboard.hide() // (spoken, not typed: the box comes down with the keyboard)
                    ear?.start()
                }
                .accessibilityIdentifier("composer-dictate")
            case .send(let ready)?:
                BoxButton(XbinIcons.UI.send, "Send", filled: ready) {
                    input.commitComposition() // marked text is committed (and reported) first
                    let draft = text
                    if composer.canSend(draft) { onSend(draft) }
                }
                .disabled(!ready)
            case nil: EmptyView()
            }
        }
    }

    // MARK: What stands over the words

    private var hasTop: Bool {
        composer.hint != nil || !composer.context.isEmpty || !composer.attachments.isEmpty || Chips.self != EmptyView.self
    }

    private var top: some View {
        VStack(alignment: .leading, spacing: 0) {
            if let hint = composer.hint {
                Text(verbatim: hint).font(.caption).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .padding(.horizontal, 6).padding(.top, 6).padding(.bottom, 2)
            }
            if !composer.context.isEmpty {
                sideways { ForEach(composer.context) { ContextChip(chip: $0, onTap: extras.onContext, onRemove: extras.onRemoveContext) } }
            }
            if !composer.attachments.isEmpty {
                sideways { ForEach(composer.attachments) { BoxFile(file: $0, onRemove: onRemoveAttachment) } }
            }
            if Chips.self != EmptyView.self { sideways { chips }.environment(\.xbinInBox, true) }
        }
        .dynamicTypeSize(...DynamicTypeSize.accessibility1) // (as a bar's words)
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    /// A row of chips: 44 pt to a finger, 36 to the eye.
    private func sideways(@ViewBuilder _ items: () -> some View) -> some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 6) { items() }.padding(.horizontal, 4).frame(minHeight: 44)
        }
        .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
        .padding(.vertical, -4)
    }

    private var replies: some View {
        VStack(alignment: .leading, spacing: 4) {
            if let label = extras.repliesLabel {
                Text(verbatim: label).font(.caption).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("composer-replies-label")
            }
            ScrollView(.horizontal, showsIndicators: false) {
                HStack(spacing: 8) {
                    ForEach(composer.replies) { QuickReply(reply: $0, disabled: composer.disabled, floats: true, onReply: extras.onReply) }
                }
            }
            .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
            .scrollClipDisabled() // (to the screen's edges)
        }
        .padding(.vertical, -4)
    }
}

/// The box's own row of controls (`toolbar`, rev 3): on one line, scrolling
/// sideways under the glyphs at its end.
struct BoxControls: View {
    let bar: ComposerBar

    var body: some View {
        ScrollView(.horizontal, showsIndicators: false) {
            HStack(spacing: 14) { ForEach(bar.controls + bar.gauges) { NodeView(node: $0).fixedSize() } }
                .padding(.leading, 6).padding(.trailing, 12)
        }
        .scrollBounceBehavior(.basedOnSize, axes: .horizontal)
        .mask {
            HStack(spacing: 0) {
                Rectangle()
                LinearGradient(colors: [.black, .clear], startPoint: .leading, endPoint: .trailing).frame(width: 12)
            }
        }
        .environment(\.xbinPlacement, .controls)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("composer-controls")
    }
}

/// A glyph of the box: 40 by 44 to a finger, on a 34 pt plate where it has one.
private struct BoxButton: View {
    let symbol: String
    let label: String
    var plate: Color?
    var ink: Color
    var small: Bool
    let action: @MainActor () -> Void
    @Environment(\.isEnabled) private var enabled

    init(_ symbol: String, _ label: String, filled: Bool = false, plate: Color? = nil, ink: Color? = nil, small: Bool = false,
         action: @escaping @MainActor () -> Void) {
        self.symbol = symbol
        self.label = label
        self.plate = filled ? XbinColor.accent : plate
        self.ink = filled ? XbinColor.onAccent : ink ?? XbinColor.muted
        self.small = small
        self.action = action
    }

    var body: some View {
        Button(action: action) {
            Image(systemName: symbol)
                .font(small ? .footnote.weight(.bold) : .body.weight(plate == nil ? .medium : .semibold))
                .foregroundStyle(ink.opacity(enabled ? 1 : 0.55))
                .frame(width: 34, height: 34)
                .background(plate ?? .clear, in: .xbinPlate)
                .overlay { if plate == XbinColor.fill { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) } }
                .frame(width: 40, height: 44)
                .contentShape(Rectangle())
        }
        .buttonStyle(PlatePress())
        .dynamicTypeSize(...DynamicTypeSize.accessibility1)
        .accessibilityLabel(Text(verbatim: label))
    }
}

private struct InBoxKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    /// Among the chips of a composer's box.
    var xbinInBox: Bool {
        get { self[InBoxKey.self] }
        set { self[InBoxKey.self] = newValue }
    }
}

/// A tile's button among the box's chips (what is queued): a plate as a file's is.
struct BoxChipStyle: ButtonStyle {
    let ink: Color

    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .font(.caption.weight(.medium))
            .foregroundStyle(ink)
            .padding(.horizontal, 8)
            .frame(minHeight: 44)
            .background { RoundedRectangle.xbinPlate.fill(XbinColor.fill).padding(.vertical, 7) }
            .contentShape(Rectangle())
            .opacity(configuration.isPressed ? 0.7 : 1)
    }
}

/// A file in the box: its kind, its name, how far it is on its way as a line
/// along its foot, ✕.
private struct BoxFile: View {
    let file: ChatAttachment
    let onRemove: (@MainActor (String) -> Void)?

    var body: some View {
        let going = file.isUploading ? file.progress : nil
        HStack(spacing: 0) {
            HStack(spacing: 5) {
                Image(systemName: file.mime.hasPrefix("image/") ? XbinIcons.UI.image : "doc").font(.caption2).foregroundStyle(XbinColor.muted)
                Text(verbatim: file.name).lineLimit(1).truncationMode(.middle).frame(maxWidth: 180)
                if let going { Text(verbatim: "\(Int((going * 100).rounded()))%").monospacedDigit().foregroundStyle(XbinColor.muted) }
            }
            .padding(.leading, 8).padding(.trailing, onRemove == nil ? 8 : 0)
            if let onRemove {
                Button { onRemove(file.id) } label: {
                    Image(systemName: XbinIcons.UI.close).font(.caption2.weight(.bold)).foregroundStyle(XbinColor.muted)
                        .frame(minWidth: 36, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Remove \(file.name)")
            }
        }
        .font(.caption.weight(.medium))
        .foregroundStyle(XbinColor.text)
        .frame(minHeight: 44)
        .background {
            RoundedRectangle.xbinPlate.fill(XbinColor.fill)
                .overlay(alignment: .bottomLeading) {
                    if let going {
                        Rectangle().fill(XbinColor.accent).frame(height: 2).scaleEffect(x: min(1, max(0, going)), anchor: .leading)
                    }
                }
                .clipShape(.xbinPlate)
                .padding(.vertical, 7)
        }
        .fixedSize()
    }
}

/// The commands that begin as the draft does, over the box.
private struct SlashPalette: View {
    let commands: [SlashCommand]
    let choose: @MainActor (SlashCommand) -> Void

    var body: some View {
        AtMost(height: 280) {
            ScrollView {
                VStack(alignment: .leading, spacing: 0) {
                    ForEach(commands) { c in
                        if c.id != commands.first?.id { Divider() }
                        Button { choose(c) } label: {
                            VStack(alignment: .leading, spacing: 1) {
                                HStack(spacing: 6) {
                                    Text(verbatim: "/\(c.bare)").font(XbinFont.mono(.subheadline, bold: true)).foregroundStyle(XbinColor.text)
                                    if let hint = c.hint { Text(verbatim: hint).font(XbinFont.mono(.footnote)).foregroundStyle(XbinColor.muted) }
                                }
                                if let d = c.description {
                                    Text(verbatim: d).font(.caption).foregroundStyle(XbinColor.muted).multilineTextAlignment(.leading)
                                }
                            }
                            .padding(.horizontal, 12).padding(.vertical, 7)
                            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
                            .contentShape(Rectangle())
                        }
                        .buttonStyle(PlatePress())
                    }
                }
            }
            .scrollBounceBehavior(.basedOnSize)
        }
        .modifier(FloatingPlate())
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("composer-commands")
    }
}

/// A plate over the transcript: the system's glass, tinted with the panel's
/// colour so words on it stay readable whatever passes under, Base Two's
/// corners and edge.
struct FloatingPlate: ViewModifier {
    func body(content: Content) -> some View {
        content
            .glassEffect(.regular.tint(XbinColor.surface.opacity(0.75)), in: RoundedRectangle.xbinPlate)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1).allowsHitTesting(false))
    }
}

// MARK: - Where the parts stand

private enum BoxSlot { case top, text, heard, ruler, plus, bar, end }

private struct BoxPart: LayoutValueKey {
    static let defaultValue = BoxSlot.top
}

/// The box's parts on one line or two (``ComposerLine``): the same views in
/// both, so the caret and the keyboard stay as it changes.
private struct BoxLayout: Layout {
    var line: Bool
    var least: CGFloat
    static let row: CGFloat = 44

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let w = proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? 320
        return CGSize(width: w, height: place(w, subviews).height)
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for (v, r) in place(bounds.width, subviews).at {
            v.place(at: CGPoint(x: bounds.minX + r.minX, y: bounds.minY + r.minY), proposal: ProposedViewSize(r.size))
        }
    }

    private func place(_ width: CGFloat, _ subviews: Subviews) -> (at: [(LayoutSubview, CGRect)], height: CGFloat) {
        func sub(_ s: BoxSlot) -> LayoutSubview? { subviews.first { $0[BoxPart.self] == s } }
        func own(_ v: LayoutSubview?) -> CGSize { v?.sizeThatFits(.unspecified) ?? .zero }
        var at: [(LayoutSubview, CGRect)] = []
        var y: CGFloat = 0
        if let top = sub(.top) {
            let h = top.sizeThatFits(ProposedViewSize(width: width - 4, height: nil)).height
            at.append((top, CGRect(x: 2, y: 4, width: width - 4, height: h)))
            y = h + 4
        }
        let (plus, bar, end, ruler) = (sub(.plus), sub(.bar), sub(.end), sub(.ruler))
        let (plusS, barS, endS, rulerS) = (own(plus), own(bar), own(end), own(ruler))
        let text = sub(.text)
        let row = max(Self.row, plusS.height, barS.height, endS.height)
        func mid(_ v: LayoutSubview?, _ x: CGFloat, _ w: CGFloat, _ size: CGSize, _ h: CGFloat) {
            if let v { at.append((v, CGRect(x: x, y: y + (h - size.height) / 2, width: w, height: size.height))) }
        }
        if let ruler { at.append((ruler, CGRect(x: 0, y: y, width: rulerS.width, height: rulerS.height))) }
        if line, let l = ComposerLine(width: Double(width), plus: Double(plusS.width), end: Double(endS.width), placeholder: Double(rulerS.width), bar: Double(barS.width),
                                         least: Double(least)) {
            let textH = text?.sizeThatFits(ProposedViewSize(width: CGFloat(l.textWidth), height: nil)).height ?? 0
            let h = max(row, textH + 12)
            mid(plus, 0, plusS.width, plusS, h)
            mid(text, CGFloat(l.textX), CGFloat(l.textWidth), CGSize(width: 0, height: textH), h)
            mid(bar, CGFloat(l.barX), CGFloat(l.barWidth), barS, h)
            mid(end, width - endS.width, endS.width, endS, h)
            return (at, y + h)
        }
        let words = width - 20
        let shown = sub(.heard) ?? text
        let h = shown?.sizeThatFits(ProposedViewSize(width: words, height: nil)).height ?? 0
        y += 10
        if let text { at.append((text, CGRect(x: 10, y: y, width: words, height: h))) }
        if let heard = sub(.heard) { at.append((heard, CGRect(x: 10, y: y, width: words, height: h))) }
        y += h + 2
        let from = max(plusS.width, 4)
        mid(plus, 0, plusS.width, plusS, row)
        mid(bar, from, max(0, min(barS.width, width - from - endS.width)), barS, row)
        mid(end, width - endS.width, endS.width, endS, row)
        return (at, y + row)
    }
}
#endif
