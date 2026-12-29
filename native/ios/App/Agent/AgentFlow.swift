import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer
import XbinRendererModel

// A workflow of xbin Agent in the transcript (D411; the web's
// web/chat/workflow.js): the card of the call that started a script that
// runs many agents. Its line says whether it moves and for how long, how
// many agents have answered, what waits for the person, what failed, what it
// spent of its budget; under it the phases, each with a cell an agent, the
// agents at work with their last step and those that failed; the last lines
// of its log; its script. Done, it folds to its line and what it came to.
// A row opens its agent, "Show all" every one of them (AgentFlowSheet.swift);
// the row of one that waits for the person leads to its request. XbinAgent's
// `Workflow` decides everything said here (WorkflowFigures.swift).

/// What the reader opened in one workflow's card, kept while the screen is
/// (a row far from the reader is unloaded and comes back).
@MainActor
@Observable
final class FlowCardState {
    var phases: [Int: Bool] = [:]
    var log = false
    /// The agents at work of each large phase, on the rows they have.
    @ObservationIgnored var lanes: [Int: [String]] = [:]
}

/// The session's workflows as its screen shows them.
@MainActor
@Observable
final class AgentFlowModel {
    /// Where a workflow's own screens open.
    enum Page: Hashable {
        /// One agent, by its row's key.
        case agent(String)
        case script
    }

    struct Open: Identifiable {
        let id = UUID()
        let row: AgentRow
        var path: [Page] = []
        /// The phase to bring into view.
        var phase: Int?
    }

    var open: Open?
    /// The transcript is wide enough for a card's rows to be a table's: how
    /// wide the names' column is (0: two lines a row). Steps of 20 pt, so a
    /// window resized draws the cards a few times, not at each point.
    var names: CGFloat = 0
    /// The request to bring into view once the sheet is gone.
    @ObservationIgnored var next: String?
    @ObservationIgnored private var cards: [String: FlowCardState] = [:]

    nonisolated static func names(in width: CGFloat) -> CGFloat { width < 592 ? 0 : min(max(200, (width * 0.28 / 20).rounded(.down) * 20), 320) }

    func card(_ id: String) -> FlowCardState {
        if let c = cards[id] { return c }
        let c = FlowCardState()
        cards[id] = c
        return c
    }
}

extension AgentScreenModel {
    /// The row of the request an agent of a workflow waits on: its card, or
    /// the one it is grouped in (D372: where the first of them stands).
    func request(of agent: WorkflowRow, in tool: ToolCall) -> String? {
        guard agent.state == .waiting, let r = rows.request(ofAgent: agent.agent.run, under: tool.toolCallId) else { return nil }
        let group = PermGroup.group(rows.asked).lines
        let first = group.contains { $0.pid == r.pid } ? group.first?.pid : nil
        return "perm:\(first ?? r.pid)"
    }

    func show(request row: String) { jump = TranscriptJump(token: UUID().uuidString, target: .row(rows.listID(row))) }
}

struct AgentFlowCard: View {
    let model: AgentScreenModel
    let tool: ToolCall
    let flow: Workflow
    let isOpen: Binding<Bool>
    @Environment(\.dynamicTypeSize) private var type

    var body: some View {
        let w = flow, open = isOpen.wrappedValue, kept = model.flows.card(tool.id), names = type.isAccessibilitySize ? 0 : model.flows.names
        let head = FlowHead(flow: w, name: name, isOpen: open)
        // what waits is on its row; folded, the card wears the mark
        let mark: LiveMark? = head.waits && !open ? .needs : w.isOver ? nil : .agent
        VStack(alignment: .leading, spacing: 0) {
            HStack(alignment: .top, spacing: 4) {
                Button { withAnimation(.snappy) { isOpen.wrappedValue.toggle() } } label: { head.equatable() }
                    .buttonStyle(.plain)
                    .accessibilityElement(children: .ignore)
                    .accessibilityLabel(Text(verbatim: head.spoken))
                    .accessibilityValue(Text(verbatim: open ? "expanded" : "collapsed"))
                    .accessibilityAddTraits(.isButton)
                    .accessibilityIdentifier("flow-head")
                Button { show() } label: {
                    Image(systemName: XbinIcons.UI.expandFull).font(.footnote).padding(.top, 3).frame(minWidth: 32, minHeight: 36, alignment: .top).contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .accessibilityLabel("Open")
                .accessibilityIdentifier("flow-open")
            }
            .padding(EdgeInsets(top: 10, leading: 12, bottom: 10, trailing: 6))
            if open {
                if !w.error.isEmpty { section { FlowErrorText(text: w.error) } }
                if w.isOver, let r = w.outcome {
                    section {
                        FlowSectionHead(WorkflowWords.result)
                        FlowValue(text: r.text) { model.memo.blocks(id: "flow:\(tool.id)", text: $0) }
                    }
                }
                phases(kept, names: names)
                log(kept)
                if let script = FlowScript(tool: tool, flow: w) {
                    Divider()
                    Button { show([.script]) } label: { FlowLink(title: script.title) }
                        .buttonStyle(.plain)
                        .accessibilityIdentifier("flow-script")
                }
            }
        }
        .background(mark == .needs ? XbinColor.warnBackground : XbinColor.surface, in: .xbinPlate)
        .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 0.5))
        .liveMark(mark)
        .accessibilityElement(children: .contain)
        .accessibilityIdentifier("flow:\(tool.toolCallId)")
        .accessibilityValue(Text(verbatim: w.state.rawValue))
    }

    /// The workflow's own name; before it says one, its script's.
    private var name: String { flow.name.isEmpty ? Workflow.scriptName(tool.rawInput?["script"]?.string ?? "") : flow.name }

    private func show(_ path: [AgentFlowModel.Page] = [], phase: Int? = nil) {
        guard let row = model.rows.row(tool.id) else { return }
        model.flows.open = AgentFlowModel.Open(row: row, path: path, phase: phase)
    }

    private func section(@ViewBuilder _ content: () -> some View) -> some View {
        VStack(alignment: .leading, spacing: 0) {
            Divider()
            VStack(alignment: .leading, spacing: 6) { content() }
                .frame(maxWidth: .infinity, alignment: .leading)
                .padding(.horizontal, 12).padding(.vertical, 10)
        }
    }

    /// The reader opened something in it: it stays open when the workflow ends.
    private func touched() { isOpen.wrappedValue = true }

    @ViewBuilder private func phases(_ kept: FlowCardState, names: CGFloat) -> some View {
        let all = flow.phases
        if !all.isEmpty {
            VStack(alignment: .leading, spacing: 0) {
                Divider()
                if names > 0 {
                    HStack { Spacer(); FlowColumns(head: true) }.padding(.horizontal, 12).padding(.top, 6).accessibilityHidden(true)
                }
                ForEach(all) { p in
                    if p.id != all.first?.id { Divider().padding(.leading, 12) }
                    phase(p, kept, names: names)
                }
            }
        }
    }

    @ViewBuilder private func phase(_ p: WorkflowPhaseFigures, _ kept: FlowCardState, names: CGFloat) -> some View {
        let open = !p.rows.isEmpty && (kept.phases[p.id] ?? (p.state == .running || (flow.state == .failed && !p.failed.isEmpty)))
        let head = FlowPhaseHead(phase: p, isOpen: open, names: names)
        if p.rows.isEmpty {
            head.equatable()
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: [p.spoken, p.detail].filter { !$0.isEmpty }.joined(separator: ", ")))
                .accessibilityIdentifier("flow-phase:\(p.id)")
        } else {
            Button {
                touched()
                withAnimation(.snappy) { kept.phases[p.id] = !open }
            } label: { head.equatable() }
                .buttonStyle(.plain)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: p.spoken))
                .accessibilityValue(Text(verbatim: open ? "expanded" : "collapsed"))
                .accessibilityAddTraits(.isButton)
                .accessibilityIdentifier("flow-phase:\(p.id)")
        }
        if open {
            let shown = Workflow.shown(p, lanes: &kept.lanes[p.id, default: []])
            VStack(alignment: .leading, spacing: 0) {
                ForEach(shown.rows) { r in agent(r, names: names) }
                if shown.hidden > 0 {
                    HStack(spacing: 8) {
                        FlowLead { Color.clear.frame(height: 1) }
                        HStack(spacing: 16) {
                            if shown.moreFailed > 0 { more(WorkflowWords.moreFailed(shown.moreFailed), p.id, "flow-failed") }
                            more(WorkflowWords.allRows(p.rows.count), p.id, "flow-all")
                        }
                    }
                    .padding(.leading, 12)
                }
            }
            .padding(.bottom, 4)
        }
    }

    private func more(_ words: String, _ phase: Int, _ id: String) -> some View {
        Button { show(phase: phase) } label: { Text(verbatim: words).font(.footnote).frame(minHeight: 36).contentShape(Rectangle()) }
            .buttonStyle(.borderless)
            .accessibilityIdentifier("\(id):\(phase)")
    }

    private func agent(_ r: WorkflowRow, names: CGFloat) -> some View {
        let request = model.request(of: r, in: tool)
        return Button {
            if let request { model.show(request: request) } else { show([.agent(r.id)]) }
        } label: {
            FlowAgentLines(row: r, names: names, leads: request != nil).equatable()
                .padding(.horizontal, 12).padding(.vertical, names > 0 ? 5 : 7)
                .liveMark(r.state == .waiting ? .needs : nil)
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: r.spoken))
        .accessibilityHint(Text(verbatim: request == nil ? "" : AgentFlowWords.toRequest))
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("flow-agent:\(r.id)")
        .accessibilityValue(Text(verbatim: r.state.rawValue))
    }

    @ViewBuilder private func log(_ kept: FlowCardState) -> some View {
        let all = flow.log
        if !all.isEmpty {
            section {
                HStack(alignment: .firstTextBaseline) {
                    FlowSectionHead(WorkflowWords.log)
                    Spacer(minLength: 8)
                    if all.count > Self.logLines {
                        Button {
                            touched()
                            withAnimation(.snappy) { kept.log.toggle() }
                        } label: { Text(verbatim: kept.log ? WorkflowWords.lastLines : WorkflowWords.allLines(all.count)).font(.footnote) }
                            .buttonStyle(.borderless)
                            .accessibilityIdentifier("flow-log")
                    }
                }
                FlowLogLines(lines: kept.log ? all : Array(all.suffix(Self.logLines)), started: flow.started).equatable()
            }
        }
    }

    /// The last lines of its log a card shows (web `LOG_ROWS`).
    static let logLines = 3
}

/// The app's own words around a workflow: what a tap does.
enum AgentFlowWords {
    static let toRequest = "Goes to its request"
    static let request = "Go to its request"
    static let atWork = "At work"
    static let empty = "This workflow is not here any more."
}

/// What a workflow runs: its script (the call's own input, or a file of the
/// tile) and the arguments it was given; nil when nothing says.
struct FlowScript {
    let text: String
    let path: String
    let args: String

    init?(tool: ToolCall, flow: Workflow) {
        let raw = tool.rawInput
        text = flow.script.isEmpty ? raw?["script"]?.string ?? "" : flow.script
        path = text.isEmpty ? raw?["path"]?.string ?? "" : ""
        args = Workflow.argsText(flow.args ?? raw?["args"])
        if text.isEmpty, path.isEmpty, args.isEmpty { return nil }
    }

    var title: String { !path.isEmpty ? "\(WorkflowWords.script) \(path)" : text.isEmpty ? WorkflowWords.args : WorkflowWords.script }
}

/// A line that opens a page of its own.
struct FlowLink: View {
    let title: String
    var body: some View {
        HStack {
            Text(verbatim: title).font(.footnote).foregroundStyle(XbinColor.text).lineLimit(1).truncationMode(.middle)
            Spacer(minLength: 8)
            Image(systemName: XbinIcons.UI.chevronForward).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted).accessibilityHidden(true)
        }
        .padding(.horizontal, 12)
        .frame(minHeight: 40)
        .contentShape(Rectangle())
    }
}

struct FlowErrorText: View {
    let text: String
    var body: some View {
        Text(verbatim: text).font(.footnote).foregroundStyle(XbinColor.danger).textSelection(.enabled)
            .fixedSize(horizontal: false, vertical: true)
            .accessibilityIdentifier("flow-error")
    }
}

/// A workflow's line: its name, what it is, where it stands — an element a
/// fact — and, folded, what it came to.
struct FlowHead: View, Equatable {
    let id: Int
    let name: String
    let about: String
    let state: Workflow.State
    let started: Double
    let ended: Double
    let facts: [WorkflowFact]
    /// Its result, or why it failed, in a line (the folded card's).
    let gist: String
    let isOpen: Bool
    @Environment(\.dynamicTypeSize) private var type

    nonisolated static func == (a: FlowHead, b: FlowHead) -> Bool {
        a.id == b.id && a.name == b.name && a.about == b.about && a.state == b.state && a.started == b.started && a.ended == b.ended
            && a.facts == b.facts && a.gist == b.gist && a.isOpen == b.isOpen
    }

    init(flow w: Workflow, name: String, isOpen: Bool) {
        id = w.id
        self.name = name
        about = w.description
        state = w.state
        started = w.started
        ended = w.ended
        facts = w.facts
        gist = isOpen || !w.isOver ? "" : w.state == .failed ? Workflow.gist(.string(w.error)) : w.state == .done ? w.outcome?.gist ?? "" : ""
        self.isOpen = isOpen
    }

    var waits: Bool { facts.contains { $0.id == "waiting" } }

    var body: some View {
        #if DEBUG
        let _ = FlowDraws.count("head")
        #endif
        HStack(alignment: .top, spacing: 8) {
            // (at the accessibility text sizes the words need its room)
            if !type.isAccessibilitySize {
                FlowLead { Image(systemName: XbinIcons.symbol("branch") ?? "arrow.triangle.branch").font(.footnote).foregroundStyle(XbinColor.muted) }.padding(.top, 2)
            }
            VStack(alignment: .leading, spacing: 3) {
                title
                if !about.isEmpty {
                    Text(verbatim: about).font(.footnote).foregroundStyle(XbinColor.muted).lineLimit(isOpen ? 4 : 2)
                }
                FlowFacts(standing, spoken: said).font(.footnote)
                if !gist.isEmpty { cameTo.font(.footnote).lineLimit(type.isAccessibilitySize ? 8 : 2).padding(.top, 1).accessibilityIdentifier("flow-gist") }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Image(systemName: XbinIcons.UI.chevronForward)
                .font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .rotationEffect(.degrees(isOpen ? 90 : 0))
                .padding(.top, 4)
        }
        .contentShape(Rectangle())
    }

    /// What it came to, or why it failed.
    private var cameTo: Text {
        let words = Text(verbatim: gist)
        if state == .failed { return words.foregroundStyle(XbinColor.danger) }
        let head = Text(verbatim: WorkflowWords.result.uppercased()).font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.muted)
        return Text("\(head) \(words)").foregroundStyle(XbinColor.text)
    }

    private var title: some View {
        let noun = Text(verbatim: WorkflowWords.noun).foregroundStyle(XbinColor.muted), called = Text(verbatim: name).fontWeight(.semibold)
        let number = Text(verbatim: "#\(id)").font(XbinFont.mono(.caption)).foregroundStyle(XbinColor.muted)
        return Group { if id > 0 { Text("\(noun) \(called) \(number)") } else { Text("\(noun) \(called)") } }
            .font(.subheadline).foregroundStyle(XbinColor.text).fixedSize(horizontal: false, vertical: true)
    }

    /// "running 2:46", "done in 3:35", "failed after 1:37".
    private var stands: Text {
        let word = WorkflowWords.state(state)
        switch state {
        case .running:
            return started > 0 ? Text("\(word) \(FlowClock.since(started), style: .timer)").monospacedDigit() : Text(verbatim: word)
        case .done: return Text("\(Text(Image(systemName: XbinIcons.UI.stateOK)).foregroundStyle(XbinColor.ok)) \(Text(verbatim: over).monospacedDigit())")
        case .failed: return Text("\(Text(Image(systemName: XbinIcons.UI.stateError))) \(Text(verbatim: over).monospacedDigit())").foregroundStyle(XbinColor.danger)
        case .canceled: return Text(verbatim: over).monospacedDigit()
        }
    }

    /// Where it stands once it is over.
    private var over: String {
        let word = WorkflowWords.state(state)
        return started > 0 && ended > 0 ? "\(word) \(WorkflowWords.after(state)) \(Workflow.clock(ended - started))" : word
    }

    /// Where it stands and its facts, an element each, and what each says.
    var standing: [Text] { [stands] + facts.map { Text(verbatim: $0.text).foregroundStyle(Self.color($0.tone)) } }
    var said: [String] {
        let clock = Workflow.spent(started, ended, now: Date().timeIntervalSince1970).map(Workflow.clock) ?? ""
        return [state == .running ? "\(WorkflowWords.state(state)) \(clock)" : over] + facts.map(\.text)
    }

    /// For a screen reader: the line in one sentence.
    var spoken: String {
        (["\(WorkflowWords.noun) \(name)", about] + said + [gist]).filter { !$0.isEmpty }.joined(separator: ", ")
    }

    static func color(_ t: WorkflowFact.Tone) -> Color {
        switch t {
        case .plain: return XbinColor.muted
        case .warn: return XbinColor.warn
        case .bad: return XbinColor.danger
        }
    }
}

/// A phase's line: its name, how many of its agents have answered, what
/// failed, how long; a cell an agent.
struct FlowPhaseHead: View, Equatable {
    let phase: WorkflowPhaseFigures
    let isOpen: Bool
    /// The names' column in a table (0: two lines).
    var names: CGFloat = 0
    @Environment(\.dynamicTypeSize) private var type

    /// What its agents do now is on their rows: the phase's line is the same.
    nonisolated static func == (a: FlowPhaseHead, b: FlowPhaseHead) -> Bool {
        a.isOpen == b.isOpen && a.names == b.names && a.phase.title == b.phase.title && a.phase.detail == b.phase.detail && a.phase.state == b.phase.state
            && a.phase.count == b.phase.count && a.phase.failed == b.phase.failed && a.phase.waiting == b.phase.waiting
            && a.phase.started == b.phase.started && a.phase.ended == b.phase.ended && a.phase.counts == b.phase.counts
            && (a.names == 0 || (a.phase.steps == b.phase.steps && a.phase.tokens == b.phase.tokens))
            && a.phase.rows.elementsEqual(b.phase.rows) { $0.state == $1.state }
    }

    var body: some View {
        #if DEBUG
        let _ = FlowDraws.count("phase")
        #endif
        let p = phase, none = p.rows.isEmpty, stacked = type.isAccessibilitySize
        HStack(alignment: names > 0 ? .center : .firstTextBaseline, spacing: 8) {
            FlowLead {
                Image(systemName: XbinIcons.UI.chevronForward).font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.muted)
                    .rotationEffect(.degrees(isOpen ? 90 : 0)).opacity(none ? 0 : 1)
            }
            if stacked {
                VStack(alignment: .leading, spacing: 6) {
                    title
                    FlowFacts([Text(verbatim: p.count).foregroundStyle(none ? XbinColor.muted : XbinColor.text)]
                        + (p.failed.isEmpty ? [] : [Text(verbatim: p.failed).foregroundStyle(XbinColor.danger)]), spoken: [p.count, p.failed])
                        .font(.footnote)
                    cells
                    time
                }
                Spacer(minLength: 0)
            } else if names > 0 {
                title.lineLimit(1).frame(width: names, alignment: .leading)
                ZStack(alignment: .leading) { Color.clear.frame(height: 1); cells } // (its column stands with nothing in it)
                counts
                FlowColumns(steps: p.steps, tokens: p.tokens, started: p.started, ended: p.ended)
            } else {
                VStack(alignment: .leading, spacing: 6) {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        title.lineLimit(2)
                        Spacer(minLength: 4)
                        counts
                        time
                    }
                    cells
                }
            }
        }
        .padding(.horizontal, 12).padding(.vertical, 9)
        .contentShape(Rectangle())
    }

    private var title: some View {
        Text(verbatim: phase.title).font(.subheadline.weight(phase.rows.isEmpty ? .regular : .semibold))
            .foregroundStyle(phase.rows.isEmpty ? XbinColor.muted : XbinColor.text)
    }

    private var counts: some View {
        HStack(alignment: .firstTextBaseline, spacing: 8) {
            if !phase.waiting.isEmpty, !isOpen { Text(verbatim: phase.waiting).foregroundStyle(XbinColor.warn) }
            if !phase.failed.isEmpty { Text(verbatim: phase.failed).foregroundStyle(XbinColor.danger) }
            Text(verbatim: phase.count).foregroundStyle(phase.rows.isEmpty ? XbinColor.muted : XbinColor.text)
        }
        .font(.footnote).monospacedDigit().lineLimit(1).fixedSize()
    }

    private var time: some View { FlowClock(started: phase.started, ended: phase.ended).font(.caption).foregroundStyle(XbinColor.muted) }

    /// Its agents; before it has any, what it will do.
    @ViewBuilder private var cells: some View {
        if !phase.rows.isEmpty {
            FlowCells(states: phase.rows.map(\.state)).equatable()
        } else if !phase.detail.isEmpty {
            Text(verbatim: phase.detail).font(.caption).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
        }
    }
}
