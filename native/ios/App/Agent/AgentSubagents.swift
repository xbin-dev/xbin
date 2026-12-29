import SwiftUI
import UIKit
import XbinAgent
import XbinCore
import XbinRenderer

// Sub-agents of xbin Agent in the tile agent's transcript (D345; the web's
// web/agent-fold.js subBlock and web/chat/cards.js agentView): the
// agent_spawn call — or, where xbind couldn't tell which call, a card of
// its own — drawn as the sub-agent's card: the coding agent and the label,
// its state in words, the working mark while it works and the needs-you
// mark while it waits for its person, the answer's first line folded, its
// task and answer open, and Open, which shows its session: its tab on the
// tile's sessions screen, else its screen, or — ended — its transcript
// from history, read-only. XbinAgent's `SubagentView` decides everything
// said here.

/// The words of the app's own around sub-agents.
enum AgentSubagentWords {
    static let open = "Open"
    static let more = "Show the task and answer"
    static let less = "Fold"
    static let task = "Task"
    static let answer = "Answer"
    /// Under a past session's transcript.
    static let historyLine = "This session has ended: its transcript, read-only."
    static let historyTitle = "Past session"
}

/// A sub-agent of the conversation's own harness: a call with what it did
/// nested in it (Claude Code's Task; xbin Agent's `subagent_spawn`, D409).
/// Its line says that it is a fork, how many steps it took and what it
/// spent; folded while it works, what it does now; and when something of it
/// waits for the person. It is open while it works — but one of three or
/// more started together is a line (XbinAgent `SubagentCrowd`).
struct SubagentCallCard: View {
    let model: AgentScreenModel
    let tool: ToolCall
    let isOpen: Binding<Bool>

    var body: some View {
        let t = tool, waits = model.rows.row(t.id)?.waits ?? false
        var card = AgentChat.toolCard(t)
        card.live = waits ? "needs" : t.isRunning ? "agent" : nil
        if waits { card.state = nil } // (it waits for the person: its word says so)
        return ToolCardView(card: card, isOpen: isOpen, hasContent: AgentChat.hasContent(t),
                            under: AnyView(SubagentWork(tool: t, waits: waits, doing: t.isRunning && !isOpen.wrappedValue ? t.lastStep : "").equatable()),
                            onOpen: { model.detail = t }) {
            ToolContentView(tool: t, model: model)
        }
    }
}

/// The line under a sub-agent's name.
struct SubagentWork: View, Equatable {
    let kind: String
    let fork: Bool
    let waits: Bool
    let work: [String]
    let doing: String

    init(tool: ToolCall, waits: Bool, doing: String) {
        kind = tool.subagentType
        fork = tool.isFork
        self.waits = waits
        work = tool.workWords
        self.doing = doing
    }

    nonisolated static func == (a: SubagentWork, b: SubagentWork) -> Bool {
        a.kind == b.kind && a.fork == b.fork && a.waits == b.waits && a.work == b.work && a.doing == b.doing
    }

    var body: some View {
        let waiting = waits ? [WorkflowWords.agent(.waiting)] : []
        let said = [kind, fork ? WorkflowWords.fork : ""].filter { !$0.isEmpty }
        VStack(alignment: .leading, spacing: 2) {
            if !doing.isEmpty {
                Text(verbatim: doing).font(XbinFont.mono(.caption)).foregroundStyle(XbinColor.muted).lineLimit(1).truncationMode(.tail)
                    .accessibilityIdentifier("subagent-doing")
            }
            if !(said + waiting + work).isEmpty {
                FlowFacts(said.map { Text(verbatim: $0) } + waiting.map { Text(verbatim: $0).fontWeight(.semibold).foregroundStyle(XbinColor.warn) }
                    + work.map { Text(verbatim: $0).monospacedDigit() }, spoken: said + waiting + work)
                    .font(.caption).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("subagent-work")
            }
        }
    }
}

/// One sub-agent's card in the parent's transcript.
struct SubagentCardView: View {
    let model: AgentScreenModel
    let view: SubagentView
    let isOpen: Binding<Bool>
    @State private var history: AgentHistoryTarget?
    @Environment(\.sessionTab) private var tab

    var body: some View {
        let v = view
        let mark: String? = v.working ? "agent" : v.needsYou ? "needs" : nil
        CardView(card: CardModel(title: v.title, subtitle: v.provider.isEmpty ? nil : v.provider, icon: "agent", live: mark),
                 buttonCount: v.ref.isEmpty ? 1 : 2) {
            VStack(alignment: .leading, spacing: 6) {
                if !v.statusWord.isEmpty {
                    Text(verbatim: v.statusWord)
                        .font(.footnote.weight(v.needsYou ? .semibold : .regular))
                        .foregroundStyle(v.needsYou ? XbinColor.text : v.state == .error ? XbinColor.danger : XbinColor.muted)
                        .accessibilityIdentifier("subagent-state")
                }
                if isOpen.wrappedValue {
                    if !v.task.isEmpty { labelled(AgentSubagentWords.task, v.task, markdown: false) }
                    if !v.answer.isEmpty, !v.working, !v.needsYou { labelled(AgentSubagentWords.answer, v.answer, markdown: true) }
                } else if !v.peek.isEmpty {
                    Text(verbatim: v.peek).font(.callout).foregroundStyle(XbinColor.muted).lineLimit(2)
                        .accessibilityIdentifier("subagent-peek")
                }
            }
        } buttons: {
            if !v.ref.isEmpty {
                Button(AgentSubagentWords.open) { open(v.ref) }
                    .xbinSecondary()
                    .accessibilityIdentifier("subagent-open:\(v.ref)")
            }
            Button(isOpen.wrappedValue ? AgentSubagentWords.less : AgentSubagentWords.more) { isOpen.wrappedValue.toggle() }
                .xbinSecondary()
                .accessibilityIdentifier("subagent-more:\(v.ref)")
        }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: [v.provider, v.title, v.statusWord].filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityValue(Text(verbatim: v.state.rawValue))
        .accessibilityIdentifier("subagent:\(v.ref)")
        .sheet(item: $history) { t in AgentHistorySheet(workspace: model.workspace, cwd: model.cwd, id: t.id) }
    }

    private func labelled(_ k: String, _ text: String, markdown: Bool) -> some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: k).font(.caption.weight(.semibold)).foregroundStyle(XbinColor.muted)
            if markdown {
                MarkdownView(blocks: model.memo.blocks(id: "sub:\(view.ref):\(k)", text: text))
                    .textSelection(.enabled)
            } else {
                Text(verbatim: text).font(.callout).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
            }
        }
    }

    /// Its session: live — its tab here, else its own screen; ended — its
    /// transcript from history.
    private func open(_ id: String) {
        if model.workspace.session(id) != nil {
            if tab?.show(other: id) == true { return }
            model.openSession(id)
        } else {
            history = AgentHistoryTarget(id: id)
        }
    }
}

struct AgentHistoryTarget: Identifiable, Hashable {
    let id: String
}

/// A past session's transcript, read-only, in a sheet of its own (a
/// sub-agent that ended; a scheduled job's run, D346).
struct AgentHistorySheet: View {
    let workspace: WorkspaceModel
    let cwd: String?
    let id: String
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            AgentScreen(workspace: workspace, cwd: cwd, sessionID: nil, historyID: id)
                .toolbar {
                    ToolbarItem(placement: .confirmationAction) {
                        Button("Done") { dismiss() }.accessibilityIdentifier("agent-history-done")
                    }
                }
        }
    }
}

/// Under a past session's transcript: that it is one — or, where it was opened
/// again as another, that its conversation went on there, and the way to it
/// (the web's agent-tiles.js `wentOn`).
struct AgentPastLine: View {
    let model: AgentScreenModel
    @Environment(\.dismiss) private var dismiss
    @Environment(\.sessionTab) private var tab
    @Environment(WorkspaceNav.self) private var nav

    var body: some View {
        let to = model.rows.state.to
        HStack(alignment: .firstTextBaseline, spacing: 10) {
            Text(verbatim: model.error ?? (to.isEmpty ? AgentSubagentWords.historyLine : RestartWords.wentOn))
                .font(.footnote).foregroundStyle(model.error == nil ? XbinColor.muted : XbinColor.danger)
                .fixedSize(horizontal: false, vertical: true)
                .accessibilityIdentifier("agent-history-line")
            Spacer(minLength: 0)
            if !to.isEmpty {
                Button(RestartWords.openLater) { open(to) }.font(.footnote.weight(.semibold)).fixedSize()
                    .accessibilityIdentifier("agent-history-went-on")
            }
        }
        .frame(maxWidth: .infinity, alignment: .leading).padding(10)
    }

    /// Over the session it went on as, closing is all there is to do.
    private func open(_ to: String) {
        let id = model.workspace.session(to)?.id ?? to
        dismiss()
        if tab?.show(other: id) == true { return }
        if case .agent(_, let shown?)? = nav.surface, shown == id { return }
        model.openSession(id)
    }
}
