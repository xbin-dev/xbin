#if canImport(UIKit)
import SwiftUI
import UIKit
import XbinCore
import XbinRendererModel

/// `edits` (D419): a suggested rewrite, accepted or rejected change by
/// change. The runtime made the parts; what stands, what is drawn and where
/// the focus goes is ``EditsModel``. `decisions` is controlled, reported with
/// `decide`; the focus is the renderer's, and begins again with another
/// rewrite.
struct EditsNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @State private var focus: Int?

    var body: some View {
        let model = EditsModel(parts: node.props["parts"], decisions: node.value("decisions"), focus: focus)
        let disabled = node.props.bool("disabled")
        VStack(alignment: .leading, spacing: 8) {
            EditsText(model: model, enabled: !disabled, go: { focus = $0 }, decide: decide)
            if let at = model.focus {
                EditsBar(model: model, disabled: disabled, go: { focus = $0 }) { decide($0, at) }
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .onChange(of: node.props["parts"]) {
            focus = nil
            cx?.model.setRendererValue(node.key, "decisions", [])
        }
    }

    private func decide(_ d: EditDecision, _ i: Int) {
        var m = EditsModel(parts: node.props["parts"], decisions: node.value("decisions"), focus: focus)
        m.decide(d, at: i)
        focus = m.focus
        cx?.emit(node, "decide", m.payload)
        // (VoiceOver stays where it is: the change says what became of it)
    }
}

/// The text with its changes: one text view, a tap on a change its focus.
private struct EditsText: UIViewRepresentable {
    let model: EditsModel
    let enabled: Bool
    let go: @MainActor (Int) -> Void
    let decide: @MainActor (EditDecision, Int) -> Void

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> WordsView {
        let v = WordsView(frame: .zero, textContainer: nil)
        v.isSelectable = false // a tap is the change's
        v.addGestureRecognizer(UITapGestureRecognizer(target: context.coordinator, action: #selector(Coordinator.tapped(_:))))
        context.coordinator.view = v
        return v
    }

    func updateUIView(_ v: WordsView, context: Context) {
        let c = context.coordinator, look = WordsLook(context.environment)
        let changed = c.shown?.spans != model.spans || c.look != look
        let spoken = changed || c.shown != model || c.shows?.enabled != enabled
        c.shows = self
        c.shown = model
        c.look = look
        v.spoken = { [weak c] in c?.elements($0) ?? [] }
        if changed { v.show(Self.words(model.spans, look)) } else if spoken { v.forget() }
        v.outlined = model.focus
    }

    func sizeThatFits(_ proposal: ProposedViewSize, uiView: WordsView, context: Context) -> CGSize? {
        if let w = proposal.width, w <= 0 { return CGSize(width: 0, height: uiView.fitted(1).height) }
        return uiView.fitted(proposal.width.flatMap { $0.isFinite ? $0 : nil } ?? 10_000)
    }

    static func words(_ spans: [EditSpan], _ look: WordsLook) -> Words {
        let out = NSMutableAttributedString(string: ""), font = look.font(.body)
        for (i, s) in spans.enumerated() {
            var a: [NSAttributedString.Key: Any] = [.font: font, .foregroundColor: look.color(), .paragraphStyle: look.paragraph]
            if let c = s.change { a[.xbinChange] = c }
            switch s.look {
            case .plain: break
            case .old:
                a[.foregroundColor] = XbinColor.uiShade(XbinPalette.danger)
                a[.strikethroughStyle] = NSUnderlineStyle.single.rawValue
            case .new:
                a[.underlineStyle] = NSUnderlineStyle.single.rawValue
                a[.backgroundColor] = XbinColor.uiShade(XbinPalette.okBg)
            }
            let piece = NSMutableAttributedString(string: s.text, attributes: a)
            // a little room between what goes and what comes in its place
            if s.look == .old, i + 1 < spans.count, spans[i + 1].look == .new, let last = s.text.indices.last {
                let r = NSRange(last..., in: s.text)
                piece.addAttribute(.kern, value: font.pointSize * 0.15, range: r)
            }
            out.append(piece)
        }
        return Words(text: out)
    }

    @MainActor
    final class Coordinator: NSObject {
        weak var view: WordsView?
        var shows: EditsText?
        var shown: EditsModel?
        var look: WordsLook?

        @objc func tapped(_ g: UITapGestureRecognizer) {
            guard let v = view, let m = shown, let i = v.change(at: g.location(in: v), of: m.changes.count) else { return }
            shows?.go(i)
        }

        /// The text a part at a time: a change says what it does, its
        /// actions decide it, a double tap brings the focus to it.
        func elements(_ v: WordsView) -> [UIAccessibilityElement] {
            guard let m = shown else { return [] }
            var out: [UIAccessibilityElement] = [], at = 0, i = 0
            for p in m.parts {
                switch p {
                case .same(let s):
                    let e = WordsElement(v, NSRange(location: at, length: s.utf16.count))
                    e.accessibilityLabel = s
                    e.accessibilityTraits = .staticText
                    if s.contains(where: { !$0.isWhitespace }) { out.append(e) }
                    at += s.utf16.count
                case .change(let c):
                    let n = i, d = m.decisions[n], r = v.range(ofChange: n) ?? NSRange(location: at, length: 0)
                    let e = WordsElement(v, r)
                    e.accessibilityLabel = c.words(d)
                    e.accessibilityTraits = m.focus == n ? [.button, .selected] : .button
                    e.activate = { [weak self] in self?.shows?.go(n) }
                    if shows?.enabled == true {
                        e.accessibilityCustomActions = [(EditDecision.accept, "Accept"), (.reject, "Reject")].map { what, name in
                            UIAccessibilityCustomAction(name: d == what ? "Open again" : name) { [weak self] _ in
                                self?.shows?.decide(what, n)
                                return true
                            }
                        }
                    }
                    out.append(e)
                    at = max(at, NSMaxRange(r))
                    i += 1
                }
            }
            return out
        }
    }
}

/// Previous, Next, where one is, Reject, Accept; two lines where one is too narrow.
private struct EditsBar: View {
    let model: EditsModel
    let disabled: Bool
    let go: @MainActor (Int) -> Void
    let decide: @MainActor (EditDecision) -> Void

    var body: some View {
        ViewThatFits(in: .horizontal) {
            HStack(spacing: 8) {
                steps
                Spacer(minLength: 0)
                choices
            }
            VStack(alignment: .leading, spacing: 4) {
                steps
                choices
            }
            VStack(alignment: .leading, spacing: 4) {
                steps
                choice("Reject", "xmark", .reject)
                choice("Accept", "checkmark", .accept)
            }
        }
        .buttonStyle(.borderless) // each its own in a list's row
    }

    private var steps: some View {
        HStack(spacing: 0) {
            step("Previous change", "chevron.backward", by: -1, model.hasPrevious)
                .padding(.leading, -12) // its glyph at the text's edge
            step("Next change", "chevron.forward", by: 1, model.hasNext)
            Text(verbatim: model.place)
                .font(.subheadline)
                .monospacedDigit()
                .foregroundStyle(XbinColor.muted)
                .fixedSize()
                .padding(.leading, 8)
        }
    }

    private var choices: some View {
        HStack(spacing: 8) {
            choice("Reject", "xmark", .reject)
            choice("Accept", "checkmark", .accept)
        }
    }

    private func step(_ label: String, _ symbol: String, by n: Int, _ on: Bool) -> some View {
        Button { go((model.focus ?? 0) + n) } label: {
            Image(systemName: symbol).font(.body.weight(.semibold)).frame(minWidth: 44, minHeight: 44).contentShape(Rectangle())
        }
        .disabled(!on)
        .accessibilityLabel(label)
    }

    private func choice(_ label: String, _ symbol: String, _ what: EditDecision) -> some View {
        let on = model.focus.map { model.decisions[$0] == what } ?? false
        let color = what == .accept ? XbinColor.ok : XbinColor.danger
        return Button { decide(what) } label: {
            Label(label, systemImage: symbol)
                .labelStyle(.titleAndIcon)
                .font(.subheadline.weight(.semibold))
                .lineLimit(1)
                .fixedSize()
                .padding(.horizontal, 12)
                .frame(minHeight: 44)
                .foregroundStyle(on ? XbinColor.surface : color)
                .background(on ? color : Color.clear, in: RoundedRectangle.xbinPlate)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(color, lineWidth: 1))
                .contentShape(Rectangle())
        }
        .disabled(disabled)
        .opacity(disabled ? 0.4 : 1)
        .accessibilityAddTraits(on ? .isSelected : [])
    }
}
#endif
