import Foundation

// Sub-agents side by side, and what one's card says of its work (D409,
// D410): the port of web/chat/blocks.js `markCrowd` and web/chat/cards.js
// `subagentView`. A sub-agent of the conversation's own harness is a tool
// call whose children nest under it; one that is a session of its own
// (D345) is Subagent.swift's.

public enum SubagentCrowd {
    /// From how many sub-agents started together each is a line while it
    /// works, not an open card (web `CROWD`).
    public static let from = 3

    /// The sub-agents that were started together: that many or more in a
    /// row, with nothing but the agent's own words between them.
    public static func marked(_ items: [TranscriptItem]) -> Set<String> {
        var out: Set<String> = [], run: [String] = []
        func close() {
            if run.count >= from { out.formUnion(run) }
            run = []
        }
        for it in items {
            switch it {
            case .subagent: run.append(it.id)
            case .tool(let t) where t.isSubagent || t.sub != nil: run.append(it.id)
            case .thought: break
            case .message(let m) where m.role == .agent: break
            default: close()
            }
        }
        close()
        return out
    }
}

extension ToolCall {
    /// The sub-agent it started is a fork: it began with the whole conversation.
    public var isFork: Bool { fork || rawInput?["fork"]?.bool == true }

    /// What the sub-agent has done, an element each: "5 steps", "16k tokens".
    /// The harness's count where it says one, never less than the calls here.
    public var workWords: [String] {
        [Workflow.stepWords(max(subagentSteps, stats?.steps ?? 0)),
         (stats?.tokens ?? 0) > 0 ? "\(Workflow.tokenWords(stats?.tokens ?? 0)) tokens" : ""].filter { !$0.isEmpty }
    }

    /// What it does now, for its folded line: its newest call's words ("" none).
    public var lastStep: String {
        for c in children.reversed() { if case .tool(let t) = c { return t.headline } }
        return ""
    }

    /// Something of it waits for its person: a request that waits names this
    /// call as the one it was made under, or a call nested in it.
    public func waits(on requests: [ToolCallRef]) -> Bool {
        guard isRunning, !requests.isEmpty else { return false }
        return requests.contains { $0.parent == toolCallId } || holds(Set(requests.map(\.id)))
    }

    private func holds(_ ids: Set<String>) -> Bool {
        children.contains { c in
            guard case .tool(let t) = c else { return false }
            return ids.contains(t.toolCallId) || t.holds(ids)
        }
    }

    /// Whether its card starts open: a sub-agent while it works, but not one
    /// of several started together; a workflow while it runs; either once it
    /// failed. Any other call starts folded.
    public func opensByItself(crowded: Bool) -> Bool {
        if let w = workflow { return !w.isOver || w.state == .failed }
        guard isSubagent, sub == nil else { return false }
        return (isRunning && !crowded) || status == .failed
    }
}
