import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer
import XbinRendererModel

// The parts a workflow's card and its screens are drawn from (D411;
// AgentFlow.swift, AgentFlowSheet.swift): an agent's mark, a phase's agents
// as cells, a time that moves, an agent's row, a value laid out. Each takes
// plain values and is Equatable on them: an update of one agent of sixty
// draws its row and its phase's cells again, and nothing else.

/// An agent's mark: its shape says its state as well as its colour does
/// (web/chat/workflow-css.js): a full square answered, a ring at work, a
/// cross failed, a triangle waits for you, an outline queued, a bar
/// stopped, a half square taken from an earlier run.
enum FlowGlyph {
    static func color(_ s: WorkflowAgentState) -> Color {
        switch s {
        case .done, .reused: return XbinColor.ok
        case .running: return XbinColor.accent
        case .failed: return XbinColor.danger
        case .waiting: return XbinColor.warn
        case .queued, .canceled: return XbinColor.borderStrong
        }
    }

    /// The word beside it.
    static func tone(_ s: WorkflowAgentState) -> Color {
        switch s {
        case .failed: return XbinColor.danger
        case .waiting: return XbinColor.warn
        default: return XbinColor.muted
        }
    }

    static func add(_ s: WorkflowAgentState, _ r: CGRect, to p: inout Path) {
        let w = r.width
        func at(_ x: CGFloat, _ y: CGFloat) -> CGPoint { CGPoint(x: r.minX + x * w, y: r.minY + y * w) }
        func ring(_ t: CGFloat, bottom: CGFloat) {
            p.addRect(CGRect(x: r.minX, y: r.minY, width: w, height: t))
            p.addRect(CGRect(x: r.minX, y: r.maxY - bottom, width: w, height: bottom))
            p.addRect(CGRect(x: r.minX, y: r.minY + t, width: t, height: w - t - bottom))
            p.addRect(CGRect(x: r.maxX - t, y: r.minY + t, width: t, height: w - t - bottom))
        }
        func polygon(_ pts: [CGPoint]) {
            p.move(to: pts[0])
            for q in pts.dropFirst() { p.addLine(to: q) }
            p.closeSubpath()
        }
        switch s {
        case .done: p.addRect(r)
        case .running: ring(w * 0.3, bottom: w * 0.3)
        case .queued: ring(1, bottom: 1)
        case .reused: ring(1, bottom: w * 0.5)
        case .canceled: p.addRect(CGRect(x: r.minX, y: r.minY + w * 0.35, width: w, height: w * 0.3))
        case .waiting: polygon([at(0.5, 0), at(1, 1), at(0, 1)])
        case .failed:
            polygon([at(0.2, 0), at(0.5, 0.3), at(0.8, 0), at(1, 0.2), at(0.7, 0.5), at(1, 0.8), at(0.8, 1), at(0.5, 0.7), at(0.2, 1), at(0, 0.8), at(0.3, 0.5), at(0, 0.2)])
        }
    }
}

/// The marks of the agents in one state, each in its cell of the grid.
struct FlowCellsShape: Shape {
    let state: WorkflowAgentState
    let at: [Int]
    let side: CGFloat
    let gap: CGFloat

    func path(in rect: CGRect) -> Path {
        let cols = FlowCellsLayout.columns(rect.width, side: side, gap: gap)
        var p = Path()
        for i in at {
            FlowGlyph.add(state, CGRect(x: rect.minX + CGFloat(i % cols) * (side + gap), y: rect.minY + CGFloat(i / cols) * (side + gap), width: side, height: side), to: &p)
        }
        return p
    }
}

/// As tall as `count` cells need at the width there is.
struct FlowCellsLayout: Layout {
    let count: Int
    let side: CGFloat
    let gap: CGFloat

    static func columns(_ width: CGFloat, side: CGFloat, gap: CGFloat) -> Int { max(1, Int((width + gap) / (side + gap))) }

    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        let all = CGFloat(count) * (side + gap) - gap
        let w = proposal.width.flatMap { $0.isFinite ? min($0, all) : nil } ?? all
        let cols = Self.columns(w, side: side, gap: gap)
        let rows = CGFloat((count + cols - 1) / cols)
        return CGSize(width: max(0, w), height: max(0, rows * (side + gap) - gap))
    }

    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        for s in subviews { s.place(at: CGPoint(x: bounds.minX, y: bounds.minY), anchor: .topLeading, proposal: ProposedViewSize(bounds.size)) }
    }
}

/// A phase's agents, a cell each: how far it is, at a glance. A picture: the
/// phase's row says it in words.
struct FlowCells: View, Equatable {
    let states: [WorkflowAgentState]
    @ScaledMetric(relativeTo: .footnote) private var side: CGFloat = 11

    nonisolated static func == (a: FlowCells, b: FlowCells) -> Bool { a.states == b.states }

    var body: some View {
        FlowCellsLayout(count: states.count, side: side, gap: 3) {
            ZStack(alignment: .topLeading) {
                ForEach(WorkflowAgentState.allCases, id: \.self) { s in
                    let at = states.indices.filter { states[$0] == s }
                    if !at.isEmpty { FlowCellsShape(state: s, at: at, side: side, gap: 3).fill(FlowGlyph.color(s)) }
                }
            }
        }
        .accessibilityHidden(true)
    }
}

/// What a line of the card begins with — the workflow's icon, a phase's
/// caret, an agent's mark —, in one column: every name starts at one edge.
struct FlowLead<Content: View>: View {
    let content: Content
    @ScaledMetric(relativeTo: .footnote) private var width: CGFloat = 15

    init(@ViewBuilder content: () -> Content) { self.content = content() }

    var body: some View { content.frame(width: width).accessibilityHidden(true) }
}

/// Facts side by side; at the accessibility text sizes one under another,
/// each whole (side by side one wider than the line would be cut).
struct FlowFacts: View {
    let texts: [Text]
    let spoken: [String]
    @Environment(\.dynamicTypeSize) private var type

    init(_ texts: [Text], spoken: [String]) {
        self.texts = texts
        self.spoken = spoken
    }

    init(_ words: [String]) {
        spoken = words.filter { !$0.isEmpty }
        texts = spoken.map { Text(verbatim: $0) }
    }

    var body: some View {
        if type.isAccessibilitySize {
            VStack(alignment: .leading, spacing: 2) { ForEach(Array(texts.enumerated()), id: \.offset) { _, t in t.fixedSize(horizontal: false, vertical: true) } }
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: spoken.joined(separator: ", ")))
        } else {
            FactsRow(texts: texts, spoken: spoken)
        }
    }
}

/// How long: a clock that moves by itself while `ended` is 0 (seconds since
/// the epoch), so nothing is drawn again for it.
struct FlowClock: View, Equatable {
    let started: Double
    var ended: Double = 0

    nonisolated static func == (a: FlowClock, b: FlowClock) -> Bool { a.started == b.started && a.ended == b.ended }

    /// Since when, never ahead of this device's clock (the server's may be).
    static func since(_ started: Double) -> Date { min(Date(timeIntervalSince1970: started), Date()) }

    var body: some View {
        if started > 0 {
            Group {
                if ended > 0 { Text(verbatim: Workflow.clock(ended - started)) } else { Text(Self.since(started), style: .timer) }
            }
            .monospacedDigit()
            .lineLimit(1)
            .fixedSize()
        }
    }
}

/// An agent of a workflow on its row: its mark and name, what it does now
/// or what it came to, the word its state needs, its figures and its time.
/// Two lines on a phone; a table's columns where the card is wide; one under
/// another at the accessibility text sizes.
struct FlowAgentLines: View, Equatable {
    let row: WorkflowRow
    /// The names' column of a table's row (0: two lines).
    var names: CGFloat = 0
    /// What it waits for is in this session: the row leads there.
    var leads = false
    @Environment(\.dynamicTypeSize) private var type
    @ScaledMetric(relativeTo: .footnote) private var side: CGFloat = 11

    nonisolated static func == (a: FlowAgentLines, b: FlowAgentLines) -> Bool { a.row == b.row && a.names == b.names && a.leads == b.leads }

    var body: some View {
        #if DEBUG
        let _ = FlowDraws.count("row")
        #endif
        let a = row.agent
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            FlowLead {
                FlowCellsShape(state: row.state, at: [0], side: side, gap: 0).fill(FlowGlyph.color(row.state))
                    .frame(width: side, height: side)
                    .alignmentGuide(.firstTextBaseline) { d in d[.bottom] }
            }
            if type.isAccessibilitySize {
                VStack(alignment: .leading, spacing: 4) {
                    name
                    word
                    if !row.line.isEmpty { line.lineLimit(3) }
                    facts
                }
                Spacer(minLength: 0)
            } else if names > 0 {
                HStack(alignment: .firstTextBaseline, spacing: 8) { name.lineLimit(1); fork }.frame(width: names, alignment: .leading)
                line.lineLimit(1).frame(maxWidth: .infinity, alignment: .leading)
                word.fixedSize()
                FlowColumns(steps: a.steps, tokens: a.tokens, started: row.timed ? a.started : 0, ended: a.ended)
            } else {
                VStack(alignment: .leading, spacing: 2) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        name.lineLimit(2)
                        Spacer(minLength: 4)
                        time
                    }
                    if second {
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            fork
                            word.fixedSize()
                            // (its figures end the line; with nothing said of it, they begin it)
                            if !row.line.isEmpty { line.lineLimit(1).frame(maxWidth: .infinity, alignment: .leading) }
                            // (one that waits says so in their place: the row is short)
                            if a.steps > 0, row.state != .waiting { figure(Workflow.stepWords(a.steps)) }
                            if a.tokens > 0 { figure("\(Workflow.tokenWords(a.tokens)) tokens") }
                        }
                    }
                }
            }
            if leads { Image(systemName: "arrow.down").font(.caption.weight(.semibold)).foregroundStyle(XbinColor.warn).accessibilityHidden(true) }
        }
        .contentShape(Rectangle())
    }

    private var second: Bool { row.agent.fork || !row.word.isEmpty || !row.line.isEmpty || row.agent.steps > 0 || row.agent.tokens > 0 }

    private var name: some View {
        Text(verbatim: row.agent.name).font(.subheadline)
            .foregroundStyle(row.state == .queued || row.state == .canceled ? XbinColor.muted : XbinColor.text)
            .fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private var fork: some View {
        if row.agent.fork { Text(verbatim: WorkflowWords.fork).font(.caption).foregroundStyle(XbinColor.muted).fixedSize() }
    }

    @ViewBuilder private var word: some View {
        if !row.word.isEmpty { Text(verbatim: row.word).font(.caption.weight(.medium)).foregroundStyle(FlowGlyph.tone(row.state)) }
    }

    private var line: some View {
        Text(verbatim: row.line).font(XbinFont.mono(.caption)).foregroundStyle(XbinColor.muted).truncationMode(.tail)
    }

    private var time: some View {
        FlowClock(started: row.timed ? row.agent.started : 0, ended: row.agent.ended).font(.caption).foregroundStyle(XbinColor.muted)
    }

    private func figure(_ s: String) -> some View {
        Text(verbatim: s).font(.caption).monospacedDigit().foregroundStyle(XbinColor.muted).lineLimit(1).fixedSize()
    }

    @ViewBuilder private var facts: some View {
        FlowFacts([row.agent.fork ? WorkflowWords.fork : "", Workflow.stepWords(row.agent.steps), row.agent.tokens > 0 ? "\(Workflow.tokenWords(row.agent.tokens)) tokens" : ""])
            .font(.caption).foregroundStyle(XbinColor.muted)
        time
    }
}

/// The figures' columns of a wide card, the same for a phase and an agent;
/// empty (`head`), their names.
struct FlowColumns: View {
    var head = false
    var steps = 0
    var tokens = 0
    var started: Double = 0
    var ended: Double = 0
    @ScaledMetric(relativeTo: .caption) private var unit: CGFloat = 46

    var body: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            cell(head ? "steps" : steps > 0 ? String(steps) : "")
            cell(head ? "tokens" : Workflow.tokenWords(tokens))
            Group { if started > 0 { FlowClock(started: started, ended: ended) } else { Text(verbatim: head ? "time" : " ") } }
                .frame(width: unit * 1.15, alignment: .trailing)
        }
        .font(.caption)
        .foregroundStyle(XbinColor.muted)
    }

    private func cell(_ s: String) -> some View {
        Text(verbatim: s).monospacedDigit().lineLimit(1).frame(width: unit, alignment: .trailing)
    }
}

/// A result or an answer laid out for reading: an object's members under
/// their names, a list's texts a line each; anything deeper as its JSON; a
/// text as the markdown it is.
struct FlowValue: View {
    let text: String
    let value: XbinAgent.JSONValue?
    let blocks: (String) -> [MarkdownBlock]

    init(text: String, blocks: @escaping (String) -> [MarkdownBlock]) {
        self.text = text
        value = Workflow.json(text)
        self.blocks = blocks
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            if let o = value?.object, !o.isEmpty {
                ForEach(o.entries, id: \.key) { e in
                    VStack(alignment: .leading, spacing: 2) {
                        Text(verbatim: e.key).font(XbinFont.mono(.caption)).foregroundStyle(XbinColor.muted)
                        plain(e.value)
                    }
                }
            } else if let value {
                plain(value)
            } else {
                MarkdownView(blocks: blocks(text)).textSelection(.enabled)
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading)
    }

    @ViewBuilder private func plain(_ v: XbinAgent.JSONValue) -> some View {
        if let a = v.array, !a.isEmpty, a.allSatisfy({ $0.text != nil }) {
            ForEach(Array(a.enumerated()), id: \.offset) { _, x in
                HStack(alignment: .firstTextBaseline, spacing: 8) {
                    Image(systemName: "circle.fill").font(.system(size: 4)).foregroundStyle(XbinColor.muted).accessibilityHidden(true)
                    said(x.text ?? "")
                }
            }
        } else if let t = v.text {
            said(t)
        } else {
            Text(verbatim: v.prettyString()).font(XbinFont.mono(.caption)).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
        }
    }

    private func said(_ s: String) -> some View {
        Text(verbatim: s).font(.subheadline).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
    }
}

/// The lines of a workflow's log, each at its time since the start.
struct FlowLogLines: View, Equatable {
    let lines: [WorkflowLogLine]
    let started: Double
    @Environment(\.dynamicTypeSize) private var type

    nonisolated static func == (a: FlowLogLines, b: FlowLogLines) -> Bool { a.lines == b.lines && a.started == b.started }

    var body: some View {
        if type.isAccessibilitySize {
            VStack(alignment: .leading, spacing: 8) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, l in VStack(alignment: .leading, spacing: 0) { time(l); text(l) } }
            }
        } else {
            Grid(alignment: .leadingFirstTextBaseline, horizontalSpacing: 8, verticalSpacing: 3) {
                ForEach(Array(lines.enumerated()), id: \.offset) { _, l in
                    GridRow {
                        time(l).gridColumnAlignment(.trailing)
                        text(l).frame(maxWidth: .infinity, alignment: .leading)
                    }
                    .accessibilityElement(children: .combine)
                }
            }
        }
    }

    private func time(_ l: WorkflowLogLine) -> some View {
        Text(verbatim: started > 0 && l.at > 0 ? Workflow.clock(l.at - started) : "").foregroundStyle(XbinColor.muted)
            .font(XbinFont.mono(.caption)).monospacedDigit()
    }

    private func text(_ l: WorkflowLogLine) -> some View {
        Text(verbatim: l.text).font(XbinFont.mono(.caption)).foregroundStyle(XbinColor.text).textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
    }
}

/// A section's small head inside a card.
struct FlowSectionHead: View {
    let title: String
    init(_ title: String) { self.title = title }
    var body: some View {
        Text(verbatim: title).font(.caption2.weight(.semibold)).textCase(.uppercase).foregroundStyle(XbinColor.muted)
            .accessibilityAddTraits(.isHeader)
    }
}

#if DEBUG
/// How often a part of the card was drawn since the last read: what the
/// UI test of sixty moving agents counts (`-XbinAgentPlay`, AgentPlay.swift).
@MainActor enum FlowDraws {
    static var counts: [String: Int] = [:]
    static func count(_ part: String) { if AgentPlay.on { counts[part, default: 0] += 1 } }
}
#endif
