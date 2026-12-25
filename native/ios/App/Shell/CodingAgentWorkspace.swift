import SwiftUI
import XbinCore
import XbinRenderer

// Settings → Coding agents, under the person's rows: xbin Agent's
// workflows (D411), their sub-agent switches (D345; the web's harness-prefs.js "Let xbin Agent start other
// coding agents", subagent-words.js) and, for an admin, the workspace's
// own settings that concern coding agents (D344: "Builds while an agent
// works", the web's harness-admin.js row). The words and rows are XbinCore's
// (Subagents, TileHoldWords); CodingAgentsModel reads and writes.

/// "Let xbin Agent run workflows" (D411; the web's web/workflow-words.js):
/// the person's own switch, and past how many tokens a workflow is marked as
/// large and starts no more agents (D418).
struct WorkflowsSection: View {
    let model: CodingAgentsModel
    let on: Bool

    var body: some View {
        Section {
            TipToggle(name: AgentWorkflowsWords.name, tip: AgentWorkflowsWords.tip, workspace: model.workspace, strong: true, state: AgentWorkflowsWords.about,
                      isOn: Binding(get: { on }, set: { v in Task { await model.setWorkflows(v) } }))
            .disabled(!model.busy.isEmpty)
            .accessibilityIdentifier("workflows-on")
            if on {
                ForEach(AgentWorkflowsWords.Tokens.allCases, id: \.self) { WorkflowTokensRow(model: model, key: $0) }
            }
            if let p = model.problems["workflows"], !p.isEmpty {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger).accessibilityIdentifier("workflows-problem")
            }
        }
    }
}

/// One of the two figures: saved on Return, and when the field is left.
private struct WorkflowTokensRow: View {
    let model: CodingAgentsModel
    let key: AgentWorkflowsWords.Tokens
    @State private var text = ""
    @FocusState private var typing: Bool
    /// What was typed couldn't be saved: it stays as it is, to be put right.
    @State private var refused = false

    var body: some View {
        let said = model.workflowTokens(key)
        HStack(spacing: 8) {
            TipLabel(name: key.name, tip: key.tip, workspace: model.workspace)
            Spacer(minLength: 8)
            TextField(key.none, text: $text)
                .focused($typing)
                .keyboardType(.numbersAndPunctuation).autocorrectionDisabled().textInputAutocapitalization(.never).submitLabel(.done)
                .multilineTextAlignment(.trailing).monospacedDigit()
                .foregroundStyle(refused ? XbinColor.danger : XbinColor.text)
                .frame(minWidth: 96, maxWidth: 140)
                .accessibilityLabel("\(key.name), \(AgentWorkflowsWords.unit)")
                .accessibilityIdentifier("workflow-tokens-\(key.rawValue)")
            Text(verbatim: AgentWorkflowsWords.unit).foregroundStyle(XbinColor.muted).accessibilityHidden(true)
        }
        .disabled(!model.busy.isEmpty && !typing)
        .onAppear { text = said }
        .onChange(of: said) { _, now in if !typing { text = now } }
        .onChange(of: typing) { _, now in if !now { save() } } // (Return leaves the field too)
    }

    private func save() {
        let typed = text
        Task {
            refused = !(await model.setWorkflowTokens(key, typed))
            if !refused, !typing { text = model.workflowTokens(key) }
        }
    }
}

/// "Let xbin Agent start other coding agents": the switch (off by default;
/// off for everyone when the workspace's policy says so, with why), and
/// per coding agent what its sub-agents run on — My sign-in or Workspace
/// models (xbin Agent's fixed) — with what to know beside the choice, and
/// the coding agent a sub-agent starts on when none is named.
struct SubagentsSection: View {
    let model: CodingAgentsModel

    var body: some View {
        let sp = model.prefs.subagents
        let off = model.subagentsOff
        let busy = model.busy == "subagents" || !model.prefsKnown
        let on = sp.on && !off
        Section {
            TipToggle(name: Subagents.Words.name, tip: Subagents.Words.about, workspace: model.workspace, strong: true,
                      isOn: Binding(get: { on }, set: { v in Task { await model.setSubagents(on: v) } }))
            .disabled(off || busy)
            .accessibilityIdentifier("subagents-on")
            if off { Text(verbatim: Subagents.Words.off).font(.footnote).foregroundStyle(XbinColor.muted).accessibilityIdentifier("subagents-about") }
            if let p = model.problems["subagents"], !p.isEmpty {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger).accessibilityIdentifier("subagents-problem")
            }
            ForEach(model.subagentRows) { r in
                SubagentRowView(row: r, busy: busy,
                                setUse: { u in Task { await model.setSubagentUse(r.id, u) } },
                                makeDefault: { Task { await model.setSubagentHarness(r.id) } })
                    .opacity(on ? 1 : 0.6)
            }
            if !model.subagentRows.isEmpty {
                Button { if !sp.harness.isEmpty { Task { await model.setSubagentHarness("") } } } label: {
                    HStack(spacing: 10) {
                        Text(verbatim: Subagents.Words.firstWord).foregroundStyle(XbinColor.muted)
                            .frame(maxWidth: .infinity, alignment: .leading)
                        DefaultMark(on: sp.harness.isEmpty)
                    }
                    .contentShape(Rectangle())
                }
                .buttonStyle(.borderless)
                .disabled(busy)
                .opacity(on ? 1 : 0.6)
                .accessibilityElement(children: .ignore)
                .accessibilityLabel(Text(verbatim: "\(Subagents.Words.defaultWord): \(Subagents.Words.firstWord)"))
                .accessibilityAddTraits(sp.harness.isEmpty ? [.isButton, .isSelected] : .isButton)
                .accessibilityIdentifier("subagent-default:first")
            }
        } header: {
            Text(verbatim: Subagents.Words.tableLabel)
        }
    }
}

/// One coding agent in the sub-agents' table: its name, what its
/// sub-agents run on, the default mark, and the note beside the choice.
struct SubagentRowView: View {
    let row: SubagentRow
    let busy: Bool
    let setUse: (SubagentRow.Use) -> Void
    let makeDefault: () -> Void

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            HStack(spacing: 10) {
                Text(verbatim: row.name).font(.body.weight(.semibold)).frame(maxWidth: .infinity, alignment: .leading)
                Button { if !row.isDefault { makeDefault() } } label: { DefaultMark(on: row.isDefault) }
                    .buttonStyle(.borderless)
                    .disabled(busy)
                    .accessibilityLabel(Text(verbatim: "\(Subagents.Words.defaultWord): \(row.name)"))
                    .accessibilityHint(Text(verbatim: "Start \(row.name) for a sub-agent that names none"))
                    .accessibilityAddTraits(row.isDefault ? [.isSelected] : [])
                    .accessibilityIdentifier("subagent-default:\(row.id)")
            }
            if row.fixed {
                Text(verbatim: Subagents.Words.modelsWord).font(.footnote).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("subagent-fixed:\(row.id)")
            } else {
                Picker(selection: Binding(get: { row.use }, set: { setUse($0) })) {
                    Text(verbatim: Subagents.Words.signinWord).tag(SubagentRow.Use.signin)
                    Text(verbatim: Subagents.Words.modelsWord).tag(SubagentRow.Use.connector)
                } label: {
                    Text(verbatim: "What \(row.name) sub-agents run on")
                }
                .pickerStyle(.segmented)
                .disabled(busy)
                .accessibilityIdentifier("subagent-use:\(row.id)")
            }
            if !row.note.isEmpty {
                Text(verbatim: row.note).font(.footnote).foregroundStyle(XbinColor.muted)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("subagent-note:\(row.id)")
            }
        }
        .padding(.vertical, 2)
    }
}

/// The radio of a default: filled when it is the one.
struct DefaultMark: View {
    let on: Bool

    var body: some View {
        HStack(spacing: 4) {
            Image(systemName: on ? "smallcircle.filled.circle" : "circle")
                .foregroundStyle(on ? XbinColor.accent : XbinColor.muted)
            Text(verbatim: Subagents.Words.defaultWord).font(.caption).foregroundStyle(XbinColor.muted)
        }
        .frame(minHeight: 32)
    }
}

/// The workspace's own settings for coding agents, for an admin: the turn
/// hold's switch (D344), scheduled jobs' (D346) and keeping sessions' model
/// requests (D354), each shown by an xbind that has it.
struct WorkspaceAgentsSection: View {
    let model: CodingAgentsModel

    var body: some View {
        Section {
            if let turnHold = model.turnHold { holdRow(turnHold) }
            if let jobs = model.jobsSwitch {
                TipToggle(name: AgentJobWords.Setting.name, tip: AgentJobWords.Setting.about, doc: "/docs/agent-jobs.md", workspace: model.workspace, strong: true,
                          state: AgentJobWords.Setting.toggle, isOn: Binding(get: { jobs }, set: { v in Task { await model.setJobsSwitch(v) } }))
                .disabled(model.busy == "agent-jobs")
                .accessibilityIdentifier("agent-jobs-switch")
                if let p = model.problems["agent-jobs"], !p.isEmpty {
                    Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger)
                }
            }
            KeepRequestsWorkspaceRow(model: model.keep)
            if let s = model.keep.said, s.of == "ws", !s.ok {
                Text(verbatim: s.text).font(.footnote).foregroundStyle(XbinColor.danger)
            }
        } header: {
            Text(verbatim: TileHoldWords.Setting.section)
        }
    }

    @ViewBuilder private func holdRow(_ turnHold: Bool) -> some View {
            TipToggle(name: TileHoldWords.Setting.name, tip: TileHoldWords.Setting.about, workspace: model.workspace, strong: true,
                      state: TileHoldWords.Setting.toggle, isOn: Binding(get: { turnHold }, set: { v in Task { await model.setTurnHold(v) } }))
            .disabled(model.busy == "turn-hold")
            .accessibilityIdentifier("agent-turn-hold")
            if let p = model.problems["turn-hold"], !p.isEmpty {
                Text(verbatim: p).font(.footnote).foregroundStyle(XbinColor.danger).accessibilityIdentifier("agent-turn-hold-problem")
            }
    }
}
