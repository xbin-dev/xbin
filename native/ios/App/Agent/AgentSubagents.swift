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
        if model.workspace.sessions.contains(where: { $0.id == id }) {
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
