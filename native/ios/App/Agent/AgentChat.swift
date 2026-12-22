import Foundation
import XbinAgent
import XbinCore
import XbinRendererModel

// The ACP agent screen draws its transcript with the renderer's chat
// components (plans/native.md §8.4: the agent template and the shell's
// agent share them). This maps XbinAgent's reducer output onto the
// renderer's chat view models. UIKit-free; the D77 rules stay in XbinAgent
// (PermissionRules: the agent's own options and order, reject first when
// defaultToNo, "allow for the session" only when scoped, never
// auto-answered, "answered by X").

typealias CoreJSON = XbinCore.JSONValue
typealias AgentJSON = XbinAgent.JSONValue

enum AgentChat {
    /// XbinAgent's JSON → XbinCore's (through the wire form).
    static func core(_ v: AgentJSON?) -> CoreJSON? {
        guard let v else { return nil }
        return try? CoreJSON(parsing: v.compactString)
    }

    /// XbinCore's JSON → XbinAgent's.
    static func agent(_ v: CoreJSON) -> AgentJSON? {
        try? AgentJSON.parse(v.jsonString)
    }

    static func message(_ m: Message, status: SessionStatus, ended: Bool, agentName: String,
                        blocks: (String) -> [MarkdownBlock]) -> ChatMessage {
        let user: Bool
        if case .user = m.role { user = true } else { user = false }
        // A prompt's files show as chips (their bytes are never logged).
        let files = m.files.map { ChatFile(name: $0.name, mime: $0.mime) }
        // who sent a prompt when the person didn't, as its sender: their workspace agent, in its words or xbin's
        // preset ones (D334); xbin about a sub-agent, or the session that started this sub-agent (D345)
        let from = user ? m.fromWords : nil
        // a message the running turn took mid-turn (D197) says so beside its time, an element of its own
        return ChatMessage(id: m.id, role: user ? .user : .assistant, sender: user ? from : agentName, text: m.text,
                           markdown: user ? nil : blocks(m.text), streaming: m.isStreaming(status: status, ended: ended),
                           time: m.ts > 0 ? ChatFormat.time(.int(m.ts)) : nil, files: files, note: m.steered ? "taken in mid-turn" : nil)
    }

    static func thinking(_ t: Thought, status: SessionStatus, ended: Bool) -> ChatThinking {
        let live = t.isLive(status: status, ended: ended)
        return ChatThinking(id: t.id, text: t.text, live: live, seconds: t.done ? Double(t.seconds) : nil)
    }

    static func toolState(_ s: ToolStatus) -> ToolState {
        switch s {
        case .pending, .inProgress: return .running
        case .completed: return .ok
        case .failed: return .error
        case .cancelled: return .canceled
        case .other: return .running
        }
    }

    static func icon(_ k: ToolKind) -> String {
        switch k {
        case .read: return "doc"
        case .edit: return "pencil"
        case .delete: return "trash"
        case .move: return "folder"
        case .search: return "search"
        case .execute: return "terminal"
        case .think: return "chat" // the nearest to the web's thought glyph; never sparkles (brand §9)
        case .fetch: return "globe"
        case .switchMode: return "branch"
        case .other, .unknown: return "wrench"
        }
    }

    /// `large`: at the accessibility text sizes a picture's size is a chip,
    /// which wraps under the title (else it is beside its thumbnail).
    static func toolCard(_ t: ToolCall, large: Bool = false) -> ChatToolCard {
        var chips: [ChatChip] = []
        if large, !t.images.isEmpty { chips.append(ChatChip(text: Media.sizeWords(t), tone: .muted)) }
        if let code = t.failedExit { chips.append(ChatChip(text: "exit \(code)", tone: .danger)) }
        let stat = t.diffStat
        if !stat.isEmpty { chips.append(ChatChip(text: "+\(stat.added) −\(stat.removed)", tone: nil)) }
        if t.isSubagent, t.subagentSteps > 0 { chips.append(ChatChip(text: "\(t.subagentSteps) steps", tone: .muted)) }
        return ChatToolCard(id: t.id, title: t.headline, icon: t.isSubagent ? "agent" : icon(t.kind),
                            family: t.isSubagent ? "agent" : t.kind.rawValue, state: toolState(t.status), chips: chips)
    }

    /// A scheduled job an agent proposed (D346: a `schedule_propose` call
    /// whose text names `xbin-job:<id>`): its id, for the card with Enable.
    static func jobProposal(_ t: ToolCall) -> String? {
        let id = AgentJobs.proposal(named: [t.title, t.name, t.label], said: t.texts() + [t.output, t.rawOutput?.compactString ?? ""])
        return id.isEmpty ? nil : id
    }

    /// What a tool card shows when opened.
    static func hasContent(_ t: ToolCall) -> Bool {
        !t.output.isEmpty || !t.diffs.isEmpty || !t.children.isEmpty || !t.texts().isEmpty || t.files != nil || Media.shows(t)
    }

    // A change set's files and diffs: ChangeSet (XbinAgent Review.swift) and AgentReview.swift (D210).

    static func approval(_ p: PermissionCard) -> ChatApproval {
        let r = p.request
        var text = PermissionRules.description(r)
        let detail = PermissionRules.detail(r)
        if !detail.isEmpty { text = text.isEmpty ? detail : text + "\n\n" + detail }
        if p.isPlanApproval {
            let plan = PermissionRules.planText(r)
            if !plan.isEmpty { text = plan }
        }
        // a request a rule answered names the rule (D372): "your ‘Always allow’ for ‘npm test’"
        let settled = p.settlement.map { s in
            ChatApproval.Settled(by: s.by.displayName, id: s.option ?? "",
                                 text: p.resolution.flatMap(PermGroup.settledWords).map { "\(s.verb) by \($0)" })
        }
        return ChatApproval(id: p.id, title: p.heading, text: text.isEmpty ? nil : text,
                            options: p.choices.map { ApprovalOption(id: $0.id, label: $0.label, kind: $0.kind.rawValue) },
                            note: PermissionRules.ruleNote(r), feedback: p.isPlanApproval, settled: settled)
    }

    static func question(_ q: QuestionCard) -> ChatQuestion {
        let form = QuestionForm(schema: core(q.request.schema))
        let answer = core(q.resolution?.content)?.objectValue ?? [:]
        let title = q.request.message.isEmpty ? (form.title ?? "Question") : q.request.message
        return ChatQuestion(id: q.id, title: title, form: form, settled: !q.isPending, answer: answer)
    }

    static func plan(_ p: PlanChecklist) -> ChatPlan {
        ChatPlan(entries: p.entries.map { e in
            ChatPlan.Entry(text: e.content, status: PlanStatus(rawValue: e.status.rawValue) ?? .pending)
        })
    }

    static func activity(_ text: String?) -> ChatActivity? {
        guard let text, !text.isEmpty else { return nil }
        return ChatActivity(text: text, live: true)
    }

    static func divider(_ d: TurnDivider) -> ChatStep {
        let tone: XbinTone? = d.error != nil ? .danger : .muted
        // the turn and how it stopped, an element each; its error after them (the web's divider)
        return ChatStep(glyph: d.error != nil ? "⚠︎" : "—", text: d.error.map { "— \($0)" } ?? "", tone: tone, facts: d.facts)
    }
}
