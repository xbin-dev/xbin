#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

/// The rounded surface every chat card sits on. A muted card (D324) has no
/// fill, only its edge; one that waits for the person (the live mark
/// `needs`, passed or worn: ``EnvironmentValues/xbinLiveMark``) is filled
/// with the warning's tint.
struct ChatCard: ViewModifier {
    var muted = false
    var mark: LiveMark?
    @Environment(\.xbinLiveMark) private var worn

    func body(content: Content) -> some View {
        let m = mark ?? worn
        content
            .background(m == .needs ? XbinColor.warnBackground : muted ? Color.clear : XbinColor.surface, in: RoundedRectangle.xbinPlate)
            .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: muted ? 1 : 0.5))
    }
}

/// A tool call: icon, headline, chips, a state badge (spinner while
/// writing/running, ✓, ✗, ⊘) and, when it has content, a fold. `onOpen`
/// adds a button that opens the call full screen (a subagent).
public struct ToolCardView<Content: View>: View {
    public let card: ChatToolCard
    @Binding public var isOpen: Bool
    public var hasContent: Bool
    public var onOpen: (@MainActor () -> Void)?
    /// What the line ends with before its state (the picture an image read
    /// showed, D398): the app's own, never a tree's. At the accessibility
    /// text sizes it is under the title, which needs the line.
    public var trailing: AnyView?
    /// A line of the app's own under the title and its chips (what a
    /// sub-agent does and what it used, D409): never a tree's.
    public var under: AnyView?
    @Environment(\.dynamicTypeSize) private var typeSize
    let content: Content

    public init(card: ChatToolCard, isOpen: Binding<Bool>, hasContent: Bool = true, trailing: AnyView? = nil, under: AnyView? = nil,
                onOpen: (@MainActor () -> Void)? = nil, @ViewBuilder content: () -> Content) {
        self.trailing = trailing
        self.under = under
        self.card = card
        _isOpen = isOpen
        self.hasContent = hasContent
        self.onOpen = onOpen
        self.content = content()
    }

    /// Muted, and not waiting for the person (what waits is never quieted).
    private var quiet: Bool { card.muted && card.live != "needs" }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .center, spacing: 8) {
                Button {
                    if hasContent { withAnimation(.snappy) { isOpen.toggle() } }
                } label: {
                    header.contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityValue(hasContent ? (isOpen ? "expanded" : "collapsed") : "")
                if let onOpen {
                    Button(action: onOpen) {
                        Image(systemName: XbinIcons.UI.expandFull).font(.footnote)
                    }
                    .buttonStyle(.borderless)
                    .accessibilityLabel("Open")
                    .accessibilityIdentifier("toolcard-open")
                }
            }
            .padding(12)
            if isOpen && hasContent {
                Divider()
                VStack(alignment: .leading, spacing: 8) { content }
                    .padding(12)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .environment(\.xbinMuted, quiet)
            }
        }
        // rev 2 (D324): quieter in a summarised turn; the live mark of a
        // subagent at work (D313)
        .modifier(ChatCard(muted: quiet, mark: LiveMark(prop: card.live)))
        .liveMark(LiveMark(prop: card.live))
    }

    private var title: some View {
        Text(verbatim: card.title)
            .font(.subheadline.weight(.medium))
            .foregroundStyle(Quiet.text(quiet))
    }

    /// The chips: on the title's line a row of their own size; stacked under
    /// the title they wrap whole, so at the largest text a card's chips (an
    /// id of two digits and a step count) never push the header, and its
    /// Open, past the card's edge.
    @ViewBuilder
    private func chips(wrapping: Bool) -> some View {
        if !card.chips.isEmpty {
            let pills = ForEach(Array(card.chips.enumerated()), id: \.offset) { _, chip in
                Pill(text: chip.text, tone: chip.tone, small: true)
            }
            if wrapping {
                FlowLayout(spacing: 4, hug: true) { pills }
            } else {
                HStack(spacing: 4) { pills }.fixedSize()
            }
        }
    }

    private var header: some View {
        HStack(alignment: .center, spacing: 10) {
            Image(systemName: XbinIcons.symbol(card.icon) ?? "wrench.and.screwdriver")
                .foregroundStyle(Quiet.secondary(quiet))
                .frame(width: 22)
            // title and chips on one line when they fit, else the chips under it
            VStack(alignment: .leading, spacing: 6) {
                ViewThatFits(in: .horizontal) {
                    HStack(alignment: .center, spacing: 6) {
                        title.lineLimit(1)
                        chips(wrapping: false)
                    }
                    VStack(alignment: .leading, spacing: 4) {
                        title.lineLimit(2)
                        chips(wrapping: true)
                    }
                }
                under
                if typeSize.isAccessibilitySize { trailing }
            }
            Spacer(minLength: 4)
            if !typeSize.isAccessibilitySize { trailing }
            ToolStateBadge(state: card.state)
            if hasContent {
                Image(systemName: XbinIcons.UI.chevronForward)
                    .font(.caption.weight(.semibold))
                    .foregroundStyle(Quiet.secondary(quiet))
                    .rotationEffect(.degrees(isOpen ? 90 : 0))
            }
        }
    }
}

extension ToolCardView where Content == EmptyView {
    public init(card: ChatToolCard, onOpen: (@MainActor () -> Void)? = nil) {
        self.init(card: card, isOpen: .constant(false), hasContent: false, onOpen: onOpen) { EmptyView() }
    }
}

/// A tool call's state at the end of its header.
struct ToolStateBadge: View {
    let state: ToolState?

    var body: some View {
        switch state {
        case .writing?, .running?:
            ProgressView().controlSize(.small).accessibilityLabel("Running")
        case .ok?:
            Image(systemName: XbinIcons.UI.stateOK).foregroundStyle(XbinColor.tone(.ok)).accessibilityLabel("Done")
        case .error?:
            Image(systemName: XbinIcons.UI.stateError).foregroundStyle(XbinColor.tone(.danger)).accessibilityLabel("Failed")
        case .canceled?:
            Image(systemName: XbinIcons.UI.stateCanceled).foregroundStyle(XbinColor.muted).accessibilityLabel("Canceled")
        case nil:
            EmptyView()
        }
    }
}

/// A permission card (D77 rules live in the model: the agent's own option
/// order, destructive rejects, the first plain allow prominent). Settled:
/// which option, and who answered.
public struct ApprovalView: View {
    public let approval: ChatApproval
    public var onChoose: @MainActor (_ optionID: String, _ feedback: String) -> Void
    @State private var feedback = ""

    public init(approval: ChatApproval, onChoose: @escaping @MainActor (_ optionID: String, _ feedback: String) -> Void) {
        self.approval = approval
        self.onChoose = onChoose
    }

    public var body: some View {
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
            if let parts = approval.settledParts {
                // the option and who answered, each its own element (no "·" between them)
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
            } else {
                if approval.feedback {
                    TextField("Feedback (optional)", text: $feedback, axis: .vertical)
                        .lineLimit(2...5)
                        .padding(10)
                        .background(XbinColor.fill, in: RoundedRectangle.xbinPlate)
                }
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

/// The agent's plan: a checklist with a done count. Rev 2 (D233): its own
/// title, numbered steps, a tag a step under its line (what it does or
/// where it stands — a glyph and a word in its tone), a note under the
/// entries, and a quiet line beside the title in place of the count.
public struct PlanView: View {
    public let plan: ChatPlan

    public init(plan: ChatPlan) { self.plan = plan }

    public var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            HStack(alignment: .firstTextBaseline) {
                Text(verbatim: plan.heading).font(.subheadline.weight(.semibold))
                Spacer()
                Text(verbatim: plan.trailing).font(.caption).foregroundStyle(XbinColor.muted)
                    .multilineTextAlignment(.trailing)
            }
            ForEach(Array(plan.entries.enumerated()), id: \.offset) { i, entry in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: Self.symbol(entry.status))
                        .foregroundStyle(Self.color(entry.status))
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: plan.line(i))
                            .font(.subheadline)
                            .foregroundStyle(entry.status == .completed ? XbinColor.muted : XbinColor.text)
                            .fixedSize(horizontal: false, vertical: true)
                        if let tag = plan.tag(i) { PlanTag(tag: tag) }
                    }
                }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: plan.accessibilityLine(i)))
            }
            if let note = plan.note {
                Text(verbatim: note)
                    .font(.footnote)
                    .foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
            }
        }
        .padding(14)
        .frame(maxWidth: .infinity, alignment: .leading)
        .modifier(ChatCard())
    }

    static func symbol(_ s: PlanStatus) -> String {
        switch s {
        case .completed: return XbinIcons.UI.planDone
        case .inProgress: return XbinIcons.UI.planActive
        case .pending: return XbinIcons.UI.planPending
        }
    }

    static func color(_ s: PlanStatus) -> Color {
        switch s {
        case .completed: return XbinColor.tone(.ok)
        case .inProgress: return XbinColor.accentText
        case .pending: return XbinColor.muted
        }
    }
}

/// A plan step's tag: a glyph and a word in its tone ("asks you").
private struct PlanTag: View {
    let tag: ChatPlan.Tag

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 4) {
            if let symbol = XbinIcons.symbol(tag.icon) { Image(systemName: symbol).font(.caption2) }
            Text(verbatim: tag.text).font(.caption.weight(.medium))
        }
        .foregroundStyle(tag.tone.map(XbinColor.toneText) ?? XbinColor.muted)
    }
}

/// Changed files (status letter, path, +/−) and, when given, the unified
/// patch with added/removed lines coloured. `onOpenFile` makes rows
/// tappable. Rev 2: numbered lines, long ones wrapped under their own start,
/// and `plain`, a page of them on the screen itself.
public struct DiffView: View {
    public let diff: ChatDiff
    public var onOpenFile: (@MainActor (String) -> Void)?

    public init(diff: ChatDiff, onOpenFile: (@MainActor (String) -> Void)? = nil) {
        self.diff = diff
        self.onOpenFile = onOpenFile
    }

    public var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(diff.files) { file in
                if let open = onOpenFile {
                    Button { open(file.path) } label: { fileRow(file).contentShape(Rectangle()) }
                        .buttonStyle(.plain)
                } else {
                    fileRow(file)
                }
            }
            if !diff.lines.isEmpty {
                if !diff.files.isEmpty { Divider().padding(.vertical, 6) }
                if let numbered = diff.numbered {
                    if diff.wrap { NumberedPatch(lines: numbered, width: diff.numberWidth) } else {
                        ScrollView(.horizontal, showsIndicators: false) { NumberedPatch(lines: numbered, width: diff.numberWidth, wrap: false) }
                    }
                } else if diff.wrap {
                    patch(wrap: true).textSelection(.enabled)
                } else {
                    ScrollView(.horizontal, showsIndicators: false) { patch(wrap: false) }.textSelection(.enabled)
                }
            }
        }
        .modifier(DiffFrame(plain: diff.plain))
    }

    private func patch(wrap: Bool) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(Array(diff.lines.enumerated()), id: \.offset) { _, line in
                Text(verbatim: line.text.isEmpty ? " " : line.text)
                    .font(.caption.monospaced())
                    .foregroundStyle(Self.foreground(line.kind))
                    .fixedSize(horizontal: !wrap, vertical: wrap)
                    .padding(.horizontal, 4)
                    .frame(maxWidth: wrap ? .infinity : nil, alignment: .leading)
                    .background(Self.background(line.kind))
            }
        }
    }

    private func fileRow(_ f: ChatDiff.File) -> some View {
        HStack(spacing: 8) {
            Text(verbatim: f.letter)
                .font(.caption.weight(.bold).monospaced())
                .foregroundStyle(Self.letterColor(f.letter))
                .frame(width: 16)
            Text(verbatim: f.path)
                .font(.footnote.monospaced())
                .foregroundStyle(XbinColor.text)
                .lineLimit(1)
                .truncationMode(.middle)
            Spacer(minLength: 4)
            if f.added > 0 { Text(verbatim: "+\(f.added)").foregroundStyle(XbinColor.toneText(.ok)) }
            if f.removed > 0 { Text(verbatim: "−\(f.removed)").foregroundStyle(XbinColor.toneText(.danger)) }
        }
        .font(.caption.monospacedDigit())
        .padding(.vertical, 5)
        .accessibilityElement(children: .combine)
    }

    /// A file's status letter as the reference colours it (render-chat.js
    /// st-A/st-D/st-M): added ok, deleted danger, modified the accent, the
    /// rest muted.
    static func letterColor(_ l: String) -> Color {
        switch l {
        case "A": return XbinColor.toneText(.ok)
        case "D": return XbinColor.toneText(.danger)
        case "M": return XbinColor.accent
        default: return XbinColor.muted
        }
    }

    static func foreground(_ k: ChatDiff.Line.Kind) -> Color {
        switch k {
        case .file: return XbinColor.muted
        case .hunk: return XbinColor.muted // the reference's dl-hunk
        case .added: return XbinColor.toneText(.ok)
        case .removed: return XbinColor.toneText(.danger)
        case .context: return XbinColor.text
        }
    }

    static func background(_ k: ChatDiff.Line.Kind) -> Color {
        switch k {
        case .added: return XbinColor.tone(.ok).opacity(0.12)
        case .removed: return XbinColor.tone(.danger).opacity(0.12)
        default: return Color.clear
        }
    }
}


/// A diff's frame: a card in a transcript, nothing where it is a page (`style="plain"`).
private struct DiffFrame: ViewModifier {
    let plain: Bool
    @Environment(\.xbinBleed) private var bleed

    func body(content: Content) -> some View {
        if plain {
            content.padding(.horizontal, 8).frame(maxWidth: .infinity, alignment: .leading)
                .background(XbinColor.surface).padding(.horizontal, -bleed)
        } else {
            content.padding(12).frame(maxWidth: .infinity, alignment: .leading).modifier(ChatCard())
        }
    }
}

/// A patch's lines with their numbers: the number, the sign, the line — wrapped
/// under its own start, or as long as it is (the scroll view round it is the
/// caller's). A line is one thing to VoiceOver: "added, line 15: …".
struct NumberedPatch: View {
    let lines: [ChatDiff.Numbered]
    let width: Int
    var wrap = true

    var body: some View {
        // a page of a thousand lines draws those on screen; a sideways one has to know its widest
        if wrap {
            LazyVStack(alignment: .leading, spacing: 0) { rows }
        } else {
            VStack(alignment: .leading, spacing: 0) { rows }
        }
    }

    private var rows: some View {
        ForEach(lines) { line in
            HStack(alignment: .firstTextBaseline, spacing: 0) {
                if let n = line.number {
                    Text(verbatim: String(repeating: " ", count: max(0, width - String(n).count)) + "\(n)")
                        .foregroundStyle(XbinColor.muted)
                    Text(verbatim: line.sign.isEmpty ? "   " : " \(line.sign) ")
                        .foregroundStyle(DiffView.foreground(line.kind))
                }
                Text(verbatim: line.text.isEmpty ? " " : line.text)
                    .foregroundStyle(line.number == nil ? XbinColor.muted : XbinColor.text)
                    .fixedSize(horizontal: !wrap, vertical: wrap)
                    .frame(maxWidth: wrap ? .infinity : nil, alignment: .leading)
                    .textSelection(.enabled)
            }
            .font(.caption.monospaced())
            .padding(.vertical, 1)
            .padding(.horizontal, 4)
            .background(DiffView.background(line.kind))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: spoken(line)))
        }
    }

    private func spoken(_ l: ChatDiff.Numbered) -> String {
        guard let n = l.number else { return l.text }
        let what = l.kind == .added ? "added, " : l.kind == .removed ? "removed, " : ""
        return "\(what)line \(n): \(l.text)"
    }
}
#endif
