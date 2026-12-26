#if canImport(UIKit)
import SwiftUI
import XbinCore
import XbinRendererModel

// The work behind an answer (`steps`, D425) and a tool's line (`toolcard`
// `style="line"`): what a person sees most while an agent works, so nothing
// here moves that need not. The live line changes its words in place; its
// newest steps show in a room of a fixed height; the mark stands in the
// margin, so a line that ends keeps its words where they were. What is open
// lies in the transcript's own lazy column, a row for each step
// (TranscriptRows), stepped in under a hairline.

/// The sizes of a line of work: 34 points to the eye at the default text
/// size, 44 to a finger.
struct StepMetrics {
    static let line: CGFloat = 34
    static let peek: CGFloat = 28
    static let icon: CGFloat = 20
    /// How far a tap reaches past the line, above and below.
    static let reach: CGFloat = 5
}

/// Keeps the reader's place while something under their finger opens, and
/// says when the list is at rest (a transcript's, ``TranscriptView``).
@MainActor @Observable
final class TranscriptHold {
    /// No finger on the list, no deceleration.
    var idle = true
    /// Takes how far down the list is (nil: not known).
    @ObservationIgnored var willFold: @MainActor (CGFloat?) -> Void = { _ in }
    @ObservationIgnored var didFold: @MainActor () -> Void = {}
    @ObservationIgnored let keeper = FoldKeeper()

    /// Folds or unfolds: what was tapped stays where it is. (The list lets
    /// go of its end first, in an update of its own: with the rows in the same
    /// one it still held it, and the line went up by all that opened.)
    func fold(_ line: LineProbe, still: Bool, _ change: @escaping @MainActor () -> Void) {
        willFold(keeper.hold(line.view))
        DispatchQueue.main.async { [self] in
            if still {
                change()
                DispatchQueue.main.async { [self] in didFold() }
            } else {
                withAnimation(.snappy(duration: 0.25), completionCriteria: .logicallyComplete) { change() } completion: { [self] in didFold() }
            }
        }
    }
}

private struct TranscriptHoldKey: EnvironmentKey {
    static let defaultValue: TranscriptHold? = nil
}

extension EnvironmentValues {
    var xbinTranscriptHold: TranscriptHold? {
        get { self[TranscriptHoldKey.self] }
        set { self[TranscriptHoldKey.self] = newValue }
    }
}

/// One row of a transcript: a child of it as ever, or a part of the work
/// that is open, stepped in with the hairlines of what it belongs to.
struct TranscriptRowView<Plain: View>: View {
    let row: TranscriptRow
    @ViewBuilder let plain: () -> Plain

    var body: some View {
        content
            .padding(.leading, CGFloat(Double(row.depth) * TranscriptRows.indent))
            .padding(.top, CGFloat(row.gap))
            .frame(maxWidth: row.form == .plain ? nil : .infinity, alignment: .leading)
            .background(alignment: .leading) { if row.depth > 0 { StepGuides(depth: row.depth) } }
    }

    @ViewBuilder
    private var content: some View {
        switch row.form {
        case .plain: plain()
        case .steps: StepsLine(node: row.node)
        case .line: ToolLine(node: row.node)
        case .step where row.node.type == "thinking": ThinkingLine(node: row.node)
        case .step where row.node.type == "step":
            StepNote(node: row.node)
        case .step:
            NodeView(node: row.node)
                .environment(\.xbinPlacement, .toolcard)
                .modifier(Remark(on: row.node.type == "message" || row.node.type == "markdown"))
        }
    }
}

/// Among the steps a message is a remark said on the way: its words are as
/// large as the lines beside it, two text sizes under an answer's.
private struct Remark: ViewModifier {
    let on: Bool
    @Environment(\.dynamicTypeSize) private var size

    func body(content: Content) -> some View {
        let all = DynamicTypeSize.allCases
        let at = all.firstIndex(of: size) ?? 0
        content.dynamicTypeSize(on ? all[max(0, at - 2)] : size)
    }
}

/// The hairlines a stepped-in row stands beside, one for each body it is in.
private struct StepGuides: View {
    let depth: Int

    var body: some View {
        HStack(spacing: CGFloat(TranscriptRows.indent) - 1) {
            ForEach(0..<depth, id: \.self) { _ in Rectangle().fill(XbinColor.border).frame(width: 1) }
        }
        .padding(.leading, 1)
        .accessibilityHidden(true)
    }
}

/// `steps` where no transcript draws its rows (a dock, a card, a stack).
struct StepsNodeView: View {
    let node: XbinNode

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(TranscriptRows.rows([node])) { row in TranscriptRowView(row: row) { NodeView(node: row.node) } }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }
}

/// The line of a `steps`: the mark in the margin, what it is at, how many
/// there were, the time while it goes on, and under it the newest of them.
private struct StepsLine: View {
    let node: XbinNode
    @State private var probe = LineProbe()
    @Environment(\.xbin) private var cx
    @Environment(\.xbinTranscriptHold) private var hold
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// The lines of steps there is room for now: more at once, fewer only
    /// when the list is at rest, so a turn that ends never moves what the
    /// reader is scrolling.
    @State private var room: Int?
    /// What showed there last, until the room goes.
    @State private var last: [XbinNode] = []

    private struct Rest: Equatable {
        var wanted: Int
        var idle: Bool
    }

    var body: some View {
        let p = node.props
        let live = LiveMark(prop: p.string("live"))
        let open = TranscriptRows.isOpen(node)
        let shown = live != nil && !open ? StepsRules.peeked(node) : []
        let wanted = live != nil && !open ? StepsRules.room(peek: StepsRules.peek(p), shown: shown.count) : 0
        let rows = open ? 0 : max(wanted, room ?? 0)
        let fold = toggle(open)
        Button(action: fold) {
            VStack(alignment: .leading, spacing: 0) {
                StepsTitle(props: p, live: live, open: open, opens: !node.children.isEmpty)
                if rows > 0 { StepsPeek(steps: wanted > 0 ? shown : last, room: rows) }
            }
            .contentShape(Rectangle().inset(by: -StepMetrics.reach))
        }
        .buttonStyle(LineButtonStyle())
        .accessibilityElement(children: .combine)
        .accessibilityValue(LineChevron.words(opens: !node.children.isEmpty, open: open))
        .accessibilityIdentifier("steps")
        .background { LineProbeView(probe: probe) }
        .onChange(of: Rest(wanted: wanted, idle: true), initial: true) { _, now in
            if now.wanted > (room ?? 0) || open { room = now.wanted }
        }
        .onChange(of: shown.map(\.key), initial: true) { _, keys in if !keys.isEmpty { last = shown } }
        .task(id: Rest(wanted: wanted, idle: wanted < (room ?? 0) ? hold?.idle ?? true : true)) {
            guard wanted < (room ?? 0), hold?.idle ?? true else { return }
            withAnimation(reduceMotion ? nil : Animation.easeInOut(duration: 0.25)) { room = wanted }
        }
    }

    private func toggle(_ open: Bool) -> @MainActor () -> Void {
        let n = node, context = cx, still = reduceMotion, probe = probe
        guard !n.children.isEmpty else { return {} }
        let change: @MainActor () -> Void = { context?.emit(n, "toggle", ["open": .bool(!open)]) }
        guard let hold else { return change }
        return { hold.fold(probe, still: still, change) }
    }
}

/// The first line of a `steps`. Its words cross-fade in place and its time
/// is in digits of one width: nothing on it moves while it goes on.
private struct StepsTitle: View {
    let props: Props
    let live: LiveMark?
    let open: Bool
    let opens: Bool
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ScaledMetric(relativeTo: .subheadline) private var height = StepMetrics.line

    var body: some View {
        let muted = props.bool("muted") && live != .needs
        let stacked = typeSize.isAccessibilitySize
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 8) {
                title(muted)
                StepTone(tone: props.tone())
                Spacer(minLength: 4)
                if !stacked { figures }
                if opens { LineChevron(open: open) }
            }
            .frame(minHeight: height)
            .overlay(alignment: .leading) {
                if let live { MarginMark(mark: live).offset(x: -CGFloat(TranscriptRows.indent)).transition(.opacity) }
            }
            if stacked { HStack(spacing: 10) { figures }.padding(.bottom, 6) }
        }
        .animation(reduceMotion ? nil : Animation.easeOut(duration: 0.2), value: live)
    }

    private func title(_ muted: Bool) -> some View {
        let words = props.string("title") ?? ""
        return Text(verbatim: words)
            .font(.subheadline.weight(live == nil ? .regular : .semibold))
            .foregroundStyle(muted ? XbinColor.subtle : live != nil || open ? XbinColor.text : XbinColor.muted)
            .lineLimit(1)
            .truncationMode(StepsRules.cut(words) == .middle ? .middle : .tail)
            .contentTransition(.opacity)
            .animation(reduceMotion ? nil : Animation.easeOut(duration: 0.18), value: words)
    }

    @ViewBuilder
    private var figures: some View {
        if let d = props.nonEmpty("detail") { LineDetail(text: d) }
        if live != nil, let at = XbinKit.date(props["at"]) { StepsClock(at: at) }
    }
}

/// How long it goes on: counted by the app, a second at a time.
private struct StepsClock: View {
    let at: Date
    @Environment(\.xbin) private var cx

    var body: some View {
        if let pinned = cx?.options.now {
            words(pinned)
        } else {
            TimelineView(.periodic(from: XbinKit.timerTick(at, now: Date()), by: 1)) { words($0.date) }
        }
    }

    private func words(_ now: Date) -> some View {
        LineDetail(text: XbinKit.timerText(at, now: now))
            .accessibilityLabel(Text(verbatim: StepsRules.elapsedWords(at, now: now)))
            .accessibilityAddTraits(.updatesFrequently)
    }
}

/// The newest steps under a live line, in a room of a fixed height: a new
/// one comes in at the bottom, the oldest fades.
private struct StepsPeek: View {
    let steps: [XbinNode]
    let room: Int
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ScaledMetric(relativeTo: .footnote) private var height = StepMetrics.peek

    var body: some View {
        VStack(alignment: .leading, spacing: 0) {
            ForEach(steps) { step in
                StepFace(line: XbinStepLine(step), font: .footnote, quiet: true)
                    .frame(height: height)
                    .transition(.opacity)
            }
        }
        .frame(maxWidth: .infinity, minHeight: height * CGFloat(room), maxHeight: height * CGFloat(room), alignment: .bottomLeading)
        .clipped()
        .animation(reduceMotion ? nil : Animation.easeOut(duration: 0.2), value: steps.map(\.key))
    }
}

/// A line's face: icon, title, a quiet word and the state's glyph at its end.
private struct StepFace: View {
    let line: XbinStepLine
    var font: Font = .subheadline
    /// Under the live line: a size smaller, quieter.
    var quiet = false
    var muted = false
    var strong = false
    @ScaledMetric(relativeTo: .subheadline) private var side = StepMetrics.icon
    @Environment(\.dynamicTypeSize) private var typeSize
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        let stacked = typeSize.isAccessibilitySize && !quiet
        HStack(spacing: 8) {
            Group {
                if let glyph = line.glyph { Text(verbatim: glyph).fontWeight(.semibold) } else {
                    Image(systemName: XbinIcons.symbol(line.icon) ?? XbinIcons.placeholder).accessibilityHidden(true)
                }
            }
            .font(quiet ? .caption : .footnote)
            .foregroundStyle(muted ? XbinColor.subtle : XbinColor.muted)
            .frame(width: side)
            VStack(alignment: .leading, spacing: 2) {
                Text(verbatim: line.title)
                    .font(font)
                    .foregroundStyle(muted ? XbinColor.subtle : strong || line.state == .error ? XbinColor.text : XbinColor.muted)
                    .lineLimit(stacked ? 2 : 1)
                    .truncationMode(StepsRules.cut(line.title) == .middle ? .middle : .tail)
                    .contentTransition(.opacity)
                if stacked, !line.detail.isEmpty { LineDetail(text: line.detail) }
            }
            Spacer(minLength: 4)
            if !stacked, !line.detail.isEmpty { LineDetail(text: line.detail).layoutPriority(1) }
            LineState(state: line.state)
        }
        .padding(.vertical, stacked ? 6 : 0) // (two lines of words, close to the next two)
        .animation(reduceMotion ? nil : Animation.easeOut(duration: 0.18), value: line)
    }
}

/// A `step` among the steps: its glyph where theirs is, its words whole.
private struct StepNote: View {
    let node: XbinNode
    @ScaledMetric(relativeTo: .subheadline) private var side = StepMetrics.icon
    @ScaledMetric(relativeTo: .subheadline) private var height = StepMetrics.line

    var body: some View {
        let step = ChatStep(props: node.props)
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            Text(verbatim: step.glyph)
                .fontWeight(.semibold)
                .foregroundStyle(step.tone.map(XbinColor.toneText) ?? XbinColor.muted)
                .frame(minWidth: side)
            Text(verbatim: step.text)
                .foregroundStyle(XbinColor.muted)
                .fixedSize(horizontal: false, vertical: true)
        }
        .font(.subheadline)
        .frame(minHeight: height, alignment: .leading)
        .accessibilityElement(children: .combine)
    }
}

/// The quiet word at a line's end.
private struct LineDetail: View {
    let text: String

    var body: some View {
        Text(verbatim: text).font(.footnote).monospacedDigit().foregroundStyle(XbinColor.subtle).lineLimit(1).fixedSize()
    }
}

/// A line's state, only where it runs, failed or was stopped: each a shape
/// of its own.
private struct LineState: View {
    let state: ToolState?

    var body: some View {
        switch state {
        case .writing?, .running?:
            ProgressView().controlSize(.mini).accessibilityLabel("Running")
        case .error?:
            Image(systemName: XbinIcons.UI.stateError).font(.footnote.weight(.semibold)).foregroundStyle(XbinColor.tone(.danger)).accessibilityLabel("Failed")
        case .canceled?:
            Image(systemName: XbinIcons.UI.stateCanceled).font(.footnote).foregroundStyle(XbinColor.muted).accessibilityLabel("Stopped")
        case .ok?, nil:
            EmptyView()
        }
    }
}

/// A turn that went wrong or was stopped, on its folded line.
private struct StepTone: View {
    let tone: XbinTone?

    var body: some View {
        switch tone {
        case .danger?: glyph(XbinIcons.symbol("error") ?? "xmark.octagon", "Failed")
        case .warn?: glyph(XbinIcons.UI.stateCanceled, "Stopped")
        case .ok?: glyph(XbinIcons.UI.checkmark, "Done")
        default: EmptyView()
        }
    }

    private func glyph(_ symbol: String, _ word: String) -> some View {
        Image(systemName: symbol).font(.footnote).foregroundStyle(tone.map(XbinColor.tone) ?? XbinColor.muted).accessibilityLabel(word)
    }
}

private struct LineChevron: View {
    let open: Bool

    /// The same, read out with the line.
    static func words(opens: Bool, open: Bool) -> String { opens ? (open ? "expanded" : "collapsed") : "" }

    var body: some View {
        Image(systemName: XbinIcons.UI.chevronForward)
            .font(.caption2.weight(.semibold))
            .foregroundStyle(XbinColor.subtle)
            .rotationEffect(.degrees(open ? 90 : 0))
            .accessibilityHidden(true)
    }
}

/// A line under a finger: quieter, without a plate that would frame it.
private struct LineButtonStyle: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label.opacity(configuration.isPressed ? 0.55 : 1)
    }
}

/// A toolcard's `line`: a tap anywhere on it opens it in place; ↗, where
/// the tile listens to `open`, goes to it — the whole line does when there
/// is nothing in it to open here.
private struct ToolLine: View {
    let node: XbinNode
    @State private var probe = LineProbe()
    @Environment(\.xbin) private var cx
    @Environment(\.xbinTranscriptHold) private var hold
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ScaledMetric(relativeTo: .subheadline) private var height = StepMetrics.line

    var body: some View {
        let open = TranscriptRows.isOpen(node)
        let card = ChatToolCard(id: node.key, props: node.props)
        let mark = LiveMark(prop: card.live)
        let goes: (@MainActor () -> Void)? = cx?.action(node, "open")
        VStack(alignment: .leading, spacing: 0) {
            HStack(spacing: 0) {
                line(card, open: open, mark: mark, goes: goes)
                if let goes, !node.children.isEmpty { ToolLineGoes(height: height, action: goes) }
            }
            .overlay(alignment: .leading) {
                if let mark { MarginMark(mark: mark).offset(x: -CGFloat(TranscriptRows.indent)).transition(.opacity) }
            }
            if open, !card.chips.isEmpty { ToolLineChips(chips: card.chips) }
        }
    }

    private func line(_ card: ChatToolCard, open: Bool, mark: LiveMark?, goes: (@MainActor () -> Void)?) -> some View {
        let opens = !node.children.isEmpty
        let nothing: @MainActor () -> Void = {}
        let act: @MainActor () -> Void = opens ? toggle(open) : goes ?? nothing
        return Button(action: act) {
            HStack(spacing: 8) {
                StepFace(line: face(node.props), muted: card.muted && mark != .needs, strong: open || mark == .needs)
                if opens { LineChevron(open: open) }
            }
            .frame(minHeight: height)
            .contentShape(Rectangle().inset(by: -StepMetrics.reach))
        }
        .buttonStyle(LineButtonStyle())
        .disabled(!opens && goes == nil)
        .accessibilityElement(children: .combine)
        .accessibilityValue(LineChevron.words(opens: opens, open: open))
        .accessibilityIdentifier("tool-line")
        .background { LineProbeView(probe: probe) }
    }

    /// (its chips show once it is open: only `detail` stands at its end)
    private func face(_ p: Props) -> XbinStepLine {
        var line = XbinStepLine(type: "toolcard", props: p)
        line.detail = p.string("detail") ?? ""
        return line
    }

    private func toggle(_ open: Bool) -> @MainActor () -> Void {
        let n = node, context = cx, still = reduceMotion, probe = probe
        let change: @MainActor () -> Void = { context?.emit(n, "toggle", ["open": .bool(!open)]) }
        guard let hold else { return change }
        return { hold.fold(probe, still: still, change) }
    }
}

/// ↗ at a tool line's end: goes to what it stands for (a sub-agent).
private struct ToolLineGoes: View {
    let height: CGFloat
    let action: @MainActor () -> Void

    var body: some View {
        Button(action: action) {
            Image(systemName: XbinIcons.symbol("external") ?? "arrow.up.right.square")
                .font(.footnote)
                .foregroundStyle(XbinColor.accentText)
                .frame(width: 36, height: height, alignment: .trailing)
                .contentShape(Rectangle().inset(by: -StepMetrics.reach))
        }
        .buttonStyle(.plain)
        .accessibilityLabel("Open")
        .accessibilityIdentifier("toolcard-open")
    }
}

/// An open tool line's chips, over what came of it.
private struct ToolLineChips: View {
    let chips: [ChatChip]

    var body: some View {
        FlowLayout(spacing: 4) {
            ForEach(Array(chips.enumerated()), id: \.offset) { _, chip in Pill(text: chip.text, tone: chip.tone, small: true) }
        }
        .padding(.leading, CGFloat(TranscriptRows.indent))
        .padding(.vertical, 2)
        .background(alignment: .leading) { StepGuides(depth: 1) }
    }
}

/// A `thinking` among the steps: a line as they are, its words under it.
private struct ThinkingLine: View {
    let node: XbinNode
    @State private var probe = LineProbe()
    @Environment(\.xbin) private var cx
    @Environment(\.xbinTranscriptHold) private var hold
    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    @ScaledMetric(relativeTo: .subheadline) private var height = StepMetrics.line

    var body: some View {
        let thought = ChatThinking(id: node.key, props: node.props)
        let opens = !thought.text.isEmpty
        let open = opens && node.value("open")?.boolValue == true
        VStack(alignment: .leading, spacing: 0) {
            Button(action: toggle(open)) {
                HStack(spacing: 8) {
                    StepFace(line: XbinStepLine(node), muted: thought.muted, strong: open)
                    if opens { LineChevron(open: open) }
                }
                .frame(minHeight: height)
                .contentShape(Rectangle().inset(by: -StepMetrics.reach))
            }
            .buttonStyle(LineButtonStyle())
            .disabled(!opens)
            .accessibilityElement(children: .combine)
            .accessibilityValue(LineChevron.words(opens: opens, open: open))
            .background { LineProbeView(probe: probe) }
            if open {
                Text(verbatim: thought.text)
                    .font(.subheadline)
                    .foregroundStyle(Quiet.secondary(thought.muted))
                    .fixedSize(horizontal: false, vertical: true)
                    .textSelection(.enabled)
                    .padding(.leading, CGFloat(TranscriptRows.indent))
                    .padding(.vertical, 4)
                    .background(alignment: .leading) { StepGuides(depth: 1) }
            }
        }
    }

    private func toggle(_ open: Bool) -> @MainActor () -> Void {
        let n = node, context = cx, still = reduceMotion, probe = probe
        let change: @MainActor () -> Void = { context?.emit(n, "toggle", ["open": .bool(!open)]) }
        guard let hold else { return change }
        return { hold.fold(probe, still: still, change) }
    }
}
#endif
