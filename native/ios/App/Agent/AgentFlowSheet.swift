import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer
import XbinRendererModel

// A workflow's own screens, over the transcript (D411): every agent — those
// at work first, then phase by phase —, one agent with what the view has of
// it, the script. They follow the workflow while it runs: each reads the
// transcript's row, not a copy of it.

/// The workflow's sheet over the screen, and the request a row in it led to:
/// brought into view once the sheet is gone.
struct AgentFlowSheets: ViewModifier {
    let model: AgentScreenModel

    func body(content: Content) -> some View {
        let flows = model.flows
        content.sheet(item: Binding(get: { flows.open }, set: { flows.open = $0 }), onDismiss: {
            guard let row = flows.next else { return }
            flows.next = nil
            model.show(request: row)
        }) { o in
            FlowSheet(model: model, open: o).presentationSizing(.page)
        }
        #if DEBUG && canImport(Darwin)
        .overlay(alignment: .topTrailing) { if AgentPlay.on { AgentPlayProbe().frame(width: 1, height: 1) } }
        #endif
    }
}

struct FlowSheet: View {
    let model: AgentScreenModel
    let row: AgentRow
    let phase: Int?
    @State private var path: [AgentFlowModel.Page]
    @Environment(\.dismiss) private var dismiss

    init(model: AgentScreenModel, open: AgentFlowModel.Open) {
        self.model = model
        row = open.row
        phase = open.phase
        _path = State(initialValue: open.path)
    }

    var body: some View {
        NavigationStack(path: $path) {
            FlowAllView(model: model, row: row, phase: phase, leave: leave)
                .toolbar { done }
                .navigationDestination(for: AgentFlowModel.Page.self) { p in
                    Group {
                        switch p {
                        case .agent(let key): FlowAgentView(model: model, row: row, key: key, leave: leave)
                        case .script: FlowScriptView(row: row)
                        }
                    }
                    .toolbar { done }
                }
        }
    }

    private var done: some ToolbarContent {
        ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() }.accessibilityIdentifier("flow-done") }
    }

    /// To a request in the transcript: the sheet goes first.
    private func leave(to request: String) {
        model.flows.next = request
        dismiss()
    }
}

extension AgentRow {
    /// The call and the workflow it started, as they stand.
    var flow: (tool: ToolCall, flow: Workflow)? {
        if case .tool(let t) = item, let w = t.workflow { return (t, w) }
        return nil
    }
}

/// Every agent of a workflow.
struct FlowAllView: View {
    let model: AgentScreenModel
    let row: AgentRow
    let phase: Int?
    let leave: (String) -> Void
    /// The phases the reader opened or folded (else: `phase`, and one at work that is short).
    @State private var phases: [Int: Bool] = [:]

    var body: some View {
        if let (tool, w) = row.flow {
            let head = FlowHead(flow: w, name: w.name, isOpen: true)
            ScrollViewReader { list in
                List {
                    Section {
                        VStack(alignment: .leading, spacing: 6) {
                            if !w.description.isEmpty { Text(verbatim: w.description).font(.subheadline).foregroundStyle(XbinColor.text) }
                            FlowStands(head: head)
                            if !w.error.isEmpty { FlowErrorText(text: w.error) }
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("flow-stands")
                    }
                    if w.isOver, let r = w.outcome {
                        Section { FlowValue(text: r.text) { model.memo.blocks(id: "flow:\(tool.id)", text: $0) } } header: { Text(verbatim: "Result") }
                    }
                    let work = w.atWork
                    if !work.isEmpty {
                        Section { ForEach(work) { r in agent(r, tool, "work") } } header: { Text(verbatim: AgentFlowWords.atWork) }
                    }
                    ForEach(w.phases) { p in
                        let open = phases[p.id] ?? (p.id == phase || (p.state == .running && p.rows.count <= Workflow.rowLimit))
                        Section {
                            let line = FlowPhaseHead(phase: p, isOpen: open && !p.rows.isEmpty, wide: false)
                            Button { withAnimation { phases[p.id] = !open } } label: { line.equatable() }
                                .buttonStyle(.plain)
                                .disabled(p.rows.isEmpty)
                                .accessibilityElement(children: .ignore)
                                .accessibilityLabel(Text(verbatim: p.spoken))
                                .accessibilityValue(Text(verbatim: p.rows.isEmpty ? "" : open ? "expanded" : "collapsed"))
                                .accessibilityAddTraits(.isButton)
                                .accessibilityIdentifier("flow-all-phase:\(p.id)")
                                .listRowInsets(EdgeInsets(top: 2, leading: 6, bottom: 2, trailing: 6))
                            if open { ForEach(p.rows) { r in agent(r, tool, "all") } }
                        }
                        .id(p.id)
                    }
                    if !w.log.isEmpty {
                        Section { FlowLogLines(lines: w.log, started: w.started).equatable() } header: { Text(verbatim: "Log") }
                    }
                    if let s = FlowScript(tool: tool, flow: w) {
                        Section { NavigationLink(value: AgentFlowModel.Page.script) { Text(verbatim: s.title).font(.subheadline) } }
                    }
                }
                .listStyle(.insetGrouped)
                .environment(\.defaultMinListRowHeight, 36)
                .concreteBackground()
                .onAppear { if let phase { list.scrollTo(phase, anchor: .top) } }
            }
            .navigationTitle(Text(verbatim: w.name.isEmpty ? "Workflow" : w.name))
            .navigationBarTitleDisplayMode(.inline)
        } else {
            Text(verbatim: AgentFlowWords.empty).foregroundStyle(XbinColor.muted)
        }
    }

    private func agent(_ r: WorkflowRow, _ tool: ToolCall, _ place: String) -> some View {
        NavigationLink(value: AgentFlowModel.Page.agent(r.id)) { FlowAgentLines(row: r).equatable() }
            .listRowBackground(r.state == .waiting ? XbinColor.warnBackground : nil)
            .listRowInsets(EdgeInsets(top: 8, leading: 18, bottom: 8, trailing: 16))
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: r.spoken))
            .accessibilityAddTraits(.isButton)
            .accessibilityIdentifier("flow-\(place)-agent:\(r.id)")
    }
}

/// Where a workflow stands, its facts an element each.
struct FlowStands: View {
    let head: FlowHead
    var body: some View {
        FlowFacts(head.standing, spoken: head.said).font(.footnote)
    }
}

/// One agent: where it stands, what it does now, what it answered where the
/// view has that, and what the workflow's log says of it.
struct FlowAgentView: View {
    let model: AgentScreenModel
    let row: AgentRow
    let key: String
    let leave: (String) -> Void

    var body: some View {
        if let (tool, w) = row.flow, let r = w.phases.flatMap(\.rows).first(where: { $0.id == key }) {
            let a = r.agent, mine = w.log.filter { !a.label.isEmpty && $0.text.hasPrefix(a.label + ":") }
            List {
                Section {
                    VStack(alignment: .leading, spacing: 8) {
                        Text(verbatim: a.name).font(.headline).fixedSize(horizontal: false, vertical: true).textSelection(.enabled)
                        HStack(alignment: .firstTextBaseline, spacing: 8) {
                            FlowCellsShape(state: r.state, at: [0], side: 11, gap: 0).fill(FlowGlyph.color(r.state)).frame(width: 11, height: 11)
                                .accessibilityHidden(true)
                            Text(verbatim: WorkflowWords.agent(r.state)).font(.subheadline.weight(.medium))
                                .foregroundStyle(r.state == .waiting || r.state == .failed ? FlowGlyph.tone(r.state) : XbinColor.text)
                            if r.timed { FlowClock(started: a.started, ended: a.ended).font(.subheadline).foregroundStyle(XbinColor.muted) }
                        }
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("flow-agent-state")
                        FlowFacts(facts(r, w)).font(.footnote).foregroundStyle(XbinColor.muted)
                        if r.state == .reused {
                            Text(verbatim: WorkflowWords.reusedTitle).font(.footnote).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                        }
                    }
                    if let request = model.request(of: r, in: tool) {
                        Button { leave(request) } label: { Label(AgentFlowWords.request, systemImage: "arrow.down") }
                            .accessibilityIdentifier("flow-agent-request")
                    }
                }
                if !r.state.isSettled, !a.last.isEmpty {
                    Section { mono(a.last) } header: { Text(verbatim: "Last step") }
                }
                // (one that failed: why is in the workflow's log, below)
                if r.state.isSettled, r.state != .failed || a.answer != nil || mine.isEmpty {
                    Section { answer(r, tool) } header: { Text(verbatim: "Answer") }
                }
                if r.state == .failed, !a.last.isEmpty { Section { mono(a.last) } header: { Text(verbatim: "Last step") } }
                if !mine.isEmpty {
                    Section { FlowLogLines(lines: mine, started: w.started).equatable() } header: { Text(verbatim: "Log") }
                }
            }
            .listStyle(.insetGrouped)
            .concreteBackground()
            .navigationTitle(Text(verbatim: r.phase.isEmpty ? "Agent" : r.phase))
            .navigationBarTitleDisplayMode(.inline)
        } else {
            Text(verbatim: AgentFlowWords.empty).foregroundStyle(XbinColor.muted)
        }
    }

    private func facts(_ r: WorkflowRow, _ w: Workflow) -> [String] {
        let a = r.agent
        return [a.fork ? "a fork" : "", a.started > 0 && w.started > 0 ? "started at \(Workflow.clock(a.started - w.started))" : "",
                Workflow.stepWords(a.steps), a.tokens > 0 ? "\(Workflow.tokenWords(a.tokens)) tokens" : "", a.run > 0 ? "#\(a.run)" : ""]
    }

    private func mono(_ s: String) -> some View {
        Text(verbatim: s).font(XbinFont.code).foregroundStyle(XbinColor.text).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
    }

    @ViewBuilder private func answer(_ r: WorkflowRow, _ tool: ToolCall) -> some View {
        if let t = r.agent.answerText, !t.isEmpty {
            FlowValue(text: t) { model.memo.blocks(id: "flow:\(tool.id):\(key)", text: $0) }
        } else {
            Text(verbatim: r.agent.answer == nil ? WorkflowWords.answerElsewhere : WorkflowWords.noAnswer)
                .font(.subheadline).foregroundStyle(XbinColor.muted).fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("flow-no-answer")
        }
    }
}

struct FlowScriptView: View {
    let row: AgentRow

    var body: some View {
        if let (tool, w) = row.flow, let s = FlowScript(tool: tool, flow: w) {
            ScrollView {
                VStack(alignment: .leading, spacing: 16) {
                    if !s.path.isEmpty { code(s.path) }
                    if !s.text.isEmpty { code(s.text) }
                    if !s.args.isEmpty {
                        FlowSectionHead(WorkflowWords.args)
                        code(s.args)
                    }
                }
                .padding()
                .frame(maxWidth: .infinity, alignment: .leading)
            }
            .background(XbinColor.surface)
            .navigationTitle(Text(verbatim: "Script"))
            .navigationBarTitleDisplayMode(.inline)
        }
    }

    private func code(_ s: String) -> some View {
        Text(verbatim: s).font(XbinFont.code).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
    }
}
