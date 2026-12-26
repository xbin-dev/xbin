#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

/// A permission card (D77 rules live in the model: the agent's own option
/// order, destructive rejects, the first plain allow prominent). Settled:
/// which option, and who answered. Rev 2 (D426): with an `icon` or `code`, and
/// in a dock, what is asked stands over what would run and the answers under
/// both in one row, the likely one filled at its end.
public struct ApprovalView: View {
    public let approval: ChatApproval
    public var onChoose: @MainActor (_ optionID: String, _ feedback: String) -> Void
    @State private var feedback = ""
    @Environment(\.xbinInDock) private var inDock

    public init(approval: ChatApproval, onChoose: @escaping @MainActor (_ optionID: String, _ feedback: String) -> Void) {
        self.approval = approval
        self.onChoose = onChoose
    }

    public var body: some View {
        if approval.hasNewLook || inDock {
            VStack(alignment: .leading, spacing: 10) {
                ApprovalWords(approval: approval)
                if approval.settled == nil { ApprovalAnswers(approval: approval, feedback: $feedback, onChoose: onChoose) }
            }
            .padding(14)
            .frame(maxWidth: .infinity, alignment: .leading)
            .modifier(ChatCard())
        } else {
            card
        }
    }

    private var card: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(spacing: 8) {
                Image(systemName: approval.settled == nil ? XbinIcons.UI.approval : XbinIcons.UI.answered)
                    .foregroundStyle(approval.settled == nil ? XbinColor.accentText : XbinColor.tone(.ok))
                Text(verbatim: approval.title).font(.headline)
            }
            if let text = approval.text {
                Text(verbatim: text)
                    .font(.callout)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if let note = approval.note {
                Text(verbatim: note).font(.footnote).foregroundStyle(XbinColor.muted)
            }
            if approval.settled != nil {
                ApprovalSettled(approval: approval)
            } else {
                if approval.feedback { ApprovalFeedback(text: $feedback) }
                VStack(spacing: 8) {
                    ForEach(Array(approval.options.enumerated()), id: \.offset) { i, option in
                        optionButton(option, emphasis: approval.emphasis(i))
                    }
                }
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .modifier(ChatCard())
    }

    @ViewBuilder
    private func optionButton(_ option: ApprovalOption, emphasis: ApprovalOption.Emphasis) -> some View {
        let choose = onChoose
        let text = feedback
        let button = Button(role: emphasis == .destructive ? .destructive : nil) {
            choose(option.id, approval.feedback ? text : "")
        } label: {
            Text(verbatim: option.label).frame(maxWidth: .infinity)
        }
        .controlSize(.large)
        if emphasis == .prominent {
            button.buttonStyle(.borderedProminent).tint(XbinColor.tint).foregroundStyle(XbinColor.onTint)
                .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
        } else {
            // A reject is red (the reference's r-destructive), not the tint.
            button.buttonStyle(.bordered).modifier(DangerTint(on: emphasis == .destructive))
                .buttonBorderShape(.roundedRectangle(radius: XbinShapes.radius))
        }
    }
}

/// The option picked and who answered, each its own element (no "·" between them).
private struct ApprovalSettled: View {
    let approval: ChatApproval

    var body: some View {
        let parts = approval.settledParts ?? []
        Label {
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { ForEach(Array(parts.enumerated()), id: \.offset) { Text(verbatim: $0.element) } }
                VStack(alignment: .leading, spacing: 2) { ForEach(Array(parts.enumerated()), id: \.offset) { Text(verbatim: $0.element) } }
            }
        } icon: { Image(systemName: XbinIcons.UI.checkmark) }
            .font(.subheadline)
            .foregroundStyle(XbinColor.muted)
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: approval.settledText ?? ""))
    }
}

private struct ApprovalFeedback: View {
    @Binding var text: String

    var body: some View {
        TextField("Feedback (optional)", text: $text, axis: .vertical)
            .lineLimit(2...5)
            .padding(10)
            .background(XbinColor.fill, in: RoundedRectangle.xbinPlate)
    }
}

/// Rev 2: what is asked — the title after its icon, the words, what would be
/// run or written, a note; settled, what became of it.
struct ApprovalWords: View {
    let approval: ChatApproval

    var body: some View {
        let settled = approval.settled != nil
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline, spacing: 8) {
                Image(systemName: settled ? XbinIcons.UI.answered : XbinIcons.symbol(approval.icon) ?? XbinIcons.UI.approval)
                    .foregroundStyle(settled ? XbinColor.tone(.ok) : XbinColor.accentText)
                    .accessibilityHidden(true)
                Text(verbatim: approval.title).font(.headline).foregroundStyle(XbinColor.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityAddTraits(.isHeader)
            }
            if let text = approval.text {
                Text(verbatim: text).font(.subheadline).foregroundStyle(XbinColor.text)
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
            }
            if let code = approval.code { ApprovalCode(code: code, more: approval.codeMore).id(code) } // (the next one's is folded again)
            if let note = approval.note {
                Text(verbatim: note).font(.footnote).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
            if settled { ApprovalSettled(approval: approval) }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// What would run, as it is: eight lines, and the words that say there is
/// more only where there is; a tap shows all of it in place.
private struct ApprovalCode: View {
    let code: String
    let more: (Bool) -> String
    @State private var all = false
    /// How tall eight lines of it are, and all of them.
    @State private var shown: CGFloat = 0
    @State private var whole: CGFloat = 0

    var body: some View {
        let cut = !all && whole > shown + 1
        let face = VStack(alignment: .leading, spacing: 4) {
            words.lineLimit(all ? nil : ChatApproval.codeLines)
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { if !all { shown = $0 } }
                .background(alignment: .topLeading) {
                    words.fixedSize(horizontal: false, vertical: true).hidden()
                        .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { whole = $0 }
                }
                .mask(alignment: .bottom) {
                    VStack(spacing: 0) {
                        Rectangle()
                        LinearGradient(colors: [.black, .black.opacity(cut ? 0.15 : 1)], startPoint: .top, endPoint: .bottom).frame(height: 22)
                    }
                }
            if cut || all {
                Text(verbatim: more(all)).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.accentText)
            }
        }
        .padding(.horizontal, 12)
        .padding(.vertical, 8)
        .frame(maxWidth: .infinity, alignment: .leading)
        .background(XbinColor.surface2)
        .overlay(alignment: .leading) { Rectangle().fill(XbinColor.border).frame(width: 2) }
        .clipShape(.xbinPlate)
        .contentShape(Rectangle())
        Group {
            if cut || all {
                Button { withAnimation(.snappy(duration: 0.2)) { all.toggle() } } label: { face }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text(verbatim: code))
                    .accessibilityHint(Text(verbatim: more(all)))
            } else {
                face.textSelection(.enabled)
            }
        }
        .accessibilityIdentifier("approval-code")
    }

    private var words: some View {
        Text(verbatim: code).font(XbinFont.code).foregroundStyle(XbinColor.text)
            .multilineTextAlignment(.leading)
            .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// Rev 2: the answers, side by side where their words fit on a line, the
/// likely one filled at its end; else a column of whole rows, as the tile
/// gave them. The field for a word of why stands over them.
struct ApprovalAnswers: View {
    let approval: ChatApproval
    @Binding var feedback: String
    let onChoose: @MainActor (_ optionID: String, _ feedback: String) -> Void

    var body: some View {
        VStack(spacing: 8) {
            if approval.feedback { ApprovalFeedback(text: $feedback) }
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { ForEach(approval.inARow, id: \.self) { answer($0).frame(maxWidth: 260) } }
                    .frame(maxWidth: .infinity, alignment: .trailing)
                VStack(spacing: 8) { ForEach(approval.options.indices, id: \.self) { answer($0, wraps: true) } }
            }
        }
    }

    private func answer(_ i: Int, wraps: Bool = false) -> some View {
        let o = approval.options[i]
        let likely = approval.emphasis(i) == .prominent
        return Button { onChoose(o.id, approval.feedback ? feedback : "") } label: { AnswerPlate(label: o.label, likely: likely, wraps: wraps) }
            .buttonStyle(PlatePress())
    }
}

/// An answer's face, 44 pt high: the likely one filled, the others quiet.
struct AnswerPlate: View {
    let label: String
    var likely = false
    var wraps = false

    var body: some View {
        Text(verbatim: label)
            .font(.headline)
            .fixedSize(horizontal: !wraps, vertical: true)
            .multilineTextAlignment(.center)
            .foregroundStyle(likely ? XbinColor.onAccent : XbinColor.text)
            .padding(.horizontal, 14)
            .padding(.vertical, 6)
            .frame(maxWidth: .infinity, minHeight: 44)
            .background(likely ? XbinColor.accent : XbinColor.fill, in: .xbinPlate)
            .contentShape(Rectangle())
    }
}

/// A plate that is pressed: a little quieter while the finger is on it.
struct PlatePress: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.7 : 1)
    }
}
#endif
