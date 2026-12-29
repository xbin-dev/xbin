import Foundation

// A sub-agent of this session as xbind follows it (D345;
// docs/protocol/agents.md, the `subagent` event): xbin Agent's agent_spawn
// started a session of its own on the same tile for the same person, and
// each time it moves xbind logs a `subagent` event in the parent's log.
// Later events of one sub-agent replace the earlier one's fields. The
// transcript draws it as the spawn call's card (`toolCallId`), or as a card
// of its own where its first event is — the port of web/agent-fold.js's
// `subagent` case and `subBlock`.

/// What xbind says of one sub-agent, its events merged.
public struct SubagentInfo: Sendable, Hashable {
    /// The merged fields, as the events carried them.
    public private(set) var json: JSONObject

    public init(json: JSONValue) {
        self.json = json.object ?? JSONObject()
    }

    /// A later event: its fields replace the earlier ones (the web's `{...prev, ...d}`).
    public mutating func merge(_ d: JSONValue) {
        for (k, v) in d.object ?? JSONObject() { json[k] = v }
    }

    private func str(_ k: String) -> String { json[k]?.string ?? "" }

    /// Its session.
    public var id: String { str("id") }
    /// The agent_spawn call of this log that started it ("" not known).
    public var toolCallId: String { str("toolCallId") }
    public var label: String { str("label") }
    public var task: String { str("task") }
    public var harness: String { str("harness") }
    public var harnessName: String { str("harnessName") }
    /// starting | working | needs | idle | error | ended.
    public var state: String { str("state") }
    /// With `state` needs: question | approval | signin.
    public var needs: String { str("needs") }
    public var turn: Int { json["turn"]?.int ?? 0 }
    /// signin (its person's saved sign-in) | connector (the workspace's models).
    public var runsOn: String { str("runsOn") }
    /// Why the sign-in isn't used where it was chosen.
    public var why: String { str("why") }
    /// The turn's stopReason; `ended`: the session ended first.
    public var stop: String { str("stop") }
    public var error: String { str("error") }
    /// Its answer's first 600 characters.
    public var answer: String { str("answer") }
    public var files: Int? { json["files"]?.int }
    public var filesKnown: Bool { json["filesKnown"]?.bool ?? false }
}

/// A sub-agent's card where no tool call of the log holds it.
public struct SubagentCard: Sendable, Hashable, Identifiable {
    public let id: String
    public var sub: SubagentInfo
}

/// A sub-agent as its card shows it (web/agent-fold.js `subBlock`, the chat
/// kit's agent block, web/chat/cards.js `agentView`): the coding agent, the
/// label, the live state — the working mark while it works, the needs-you
/// mark while it waits for its person —, the answer's first line folded,
/// its task and answer, and its session to open.
public struct SubagentView: Sendable, Hashable {
    public enum State: String, Sendable { case running, approval, done, error, stopped }

    /// Its session (the card opens it).
    public var ref: String
    public var title: String
    /// The coding agent's name ("" none known).
    public var provider: String
    public var state: State
    /// Where it is while it works: "starting", "working, turn 2" ("" none).
    public var phase: String
    /// What it waits on its person for ("needs you: an approval"; "" none).
    public var needs: String
    public var task: String
    /// Its answer, or its error in italics ("" none yet).
    public var answer: String
    /// The answer's first line for the folded card ("" while it works or waits).
    public var peek: String

    static let states: [String: State] = ["starting": .running, "working": .running, "needs": .approval, "idle": .done, "error": .error, "ended": .stopped]
    static let needsWords = ["question": "needs you: a question", "approval": "needs you: an approval", "signin": "needs you to sign in"]

    /// `task`: the spawn call's own (its rawInput's), when the card is that call's.
    public init(_ d: SubagentInfo, task callTask: String = "") {
        var st = Self.states[d.state] ?? .running
        if d.state == "idle", d.stop == "cancelled" { st = .stopped }
        if d.state == "ended", !d.answer.isEmpty, d.stop == "end_turn" || d.stop.isEmpty { st = .done }
        if d.state == "ended", d.stop == "ended" { st = .error }
        state = st
        phase = d.state == "starting" ? "starting" : d.state == "working" ? "working, turn \(d.turn > 0 ? d.turn : 1)" : ""
        needs = d.state == "needs" ? (Self.needsWords[d.needs] ?? "needs you") : ""
        ref = d.id
        title = d.label.isEmpty ? "Sub-agent" : d.label
        provider = d.harnessName.isEmpty ? d.harness : d.harnessName
        task = callTask.isEmpty ? d.task : callTask
        answer = !d.answer.isEmpty ? d.answer : d.error.isEmpty ? "" : "*\(d.error)*"
        let first = (d.answer.isEmpty ? d.error : d.answer).split(separator: "\n", omittingEmptySubsequences: false)
            .map { $0.trimmingCharacters(in: .whitespaces) }.first { !$0.isEmpty } ?? ""
        if st == .running || st == .approval {
            peek = ""
        } else {
            peek = first.count > 160 ? String(first.prefix(159)) + "…" : first
        }
    }

    /// It works: the working mark (the agents' colour).
    public var working: Bool { state == .running }
    /// It waits for its person: the needs-you mark.
    public var needsYou: Bool { state == .approval }

    /// The status word beside its title (the web card's): where it is while
    /// it works, what it waits for, "done", "failed", "cancelled".
    public var statusWord: String {
        switch state {
        case .running: return phase
        case .approval: return needs.isEmpty ? "needs approval" : needs
        case .done: return "done"
        case .error: return "failed"
        case .stopped: return "cancelled"
        }
    }
}

extension AgentFrom {
    /// Who sent a message the person didn't type in this session, on its
    /// bubble (web/chat/blocks.js `fromWords`): their workspace agent (D334),
    /// xbin about a sub-agent of this session, or the session that started
    /// this sub-agent (D345), or their scheduled job (D346), or xbin itself
    /// (what doesn't build after a turn on several tiles). nil: the person.
    public static func words(from: String, preset: String) -> String? {
        switch from {
        case "subagent": return "from a sub-agent of this session, sent by xbin"
        case "parent": return "from the session that started this sub-agent"
        case "schedule": return "sent by your scheduled job" // a scheduled job's run (D346)
        case "xbin": return "sent by xbin"
        case "agent": return words(preset: preset)
        default: return nil
        }
    }
}
