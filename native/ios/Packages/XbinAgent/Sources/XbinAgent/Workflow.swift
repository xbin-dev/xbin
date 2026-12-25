import Foundation

// A workflow of xbin Agent as its call's updates carry it (D411;
// docs/protocol/agents.md `tool.call` → `workflow`): a script that runs many
// agents, said whole in one JSON at each update — its phases, the agents of
// each, its log, what it spent, its result. This file reads that JSON;
// WorkflowFigures.swift says it in words and numbers, the port of
// web/chat/workflow-model.js. It comes from another process and a newer
// engine may say more: what is missing reads as its zero value, a state this
// app doesn't know as running while the workflow runs, else stopped.

/// How a sub-agent's or an agent of a workflow's state reads. The order is
/// the one a phase's words name them in.
public enum WorkflowAgentState: String, Sendable, Hashable, CaseIterable {
    case waiting, running, failed, done, reused, queued, canceled

    /// It still has something to do.
    public var isLive: Bool { self == .running || self == .waiting || self == .queued }
    /// It has settled: there is an answer, or there won't be one.
    public var isSettled: Bool { self == .done || self == .failed || self == .reused }
    /// At work now, waiting for its person included.
    public var isAtWork: Bool { self == .running || self == .waiting }
}

/// One agent of a workflow. Times are seconds since the epoch, 0: not yet.
public struct WorkflowAgent: Sendable, Hashable {
    /// Its run (0: it has none yet, or never had one: queued, reused).
    public var run: Int
    public var label: String
    /// As sent; ``Workflow/state(of:)`` is the one to show.
    public var said: String
    /// It started with the whole conversation (D410).
    public var fork: Bool
    public var steps: Int
    public var tokens: Int
    /// Its last step, in a line.
    public var last: String
    public var started: Double
    public var ended: Double
    /// What it answered; nil: the view doesn't have it (a session's events
    /// never do), "": it gave none.
    public var answer: String?

    public init(json: JSONValue) {
        run = figure(json["run"])
        label = words(json["label"])
        said = words(json["state"])
        fork = json["fork"]?.truthy ?? false
        steps = figure(json["steps"])
        tokens = figure(json["tokens"])
        last = words(json["last"])
        started = seconds(json["started"])
        ended = seconds(json["ended"])
        answer = json["answer"].flatMap { $0.isNull ? nil : words($0) }
    }

    /// The name on its row.
    public var name: String { label.isEmpty ? "agent" : label }
    /// What it answered as it is read: a text the engine kept as the JSON
    /// string it is, unquoted.
    public var answerText: String? { answer.map(Workflow.unquoted) }
}

public struct WorkflowPhase: Sendable, Hashable {
    public var title: String
    public var detail: String
    public var agents: [WorkflowAgent]

    public init(json: JSONValue) {
        title = trim(words(json["title"]))
        detail = trim(words(json["detail"]))
        agents = (json["agents"]?.array ?? []).map(WorkflowAgent.init(json:))
    }
}

public struct WorkflowLogLine: Sendable, Hashable {
    public var at: Double
    public var text: String
}

/// A workflow's view.
public struct Workflow: Sendable, Hashable {
    public enum State: String, Sendable, Hashable { case running, done, failed, canceled }

    public var id: Int
    public var name: String
    public var description: String
    /// As sent (``state`` is the one to show).
    public var said: String
    /// As the script declared them, one nobody named and with no agent included.
    public var declared: [WorkflowPhase]
    public var log: [WorkflowLogLine]
    /// What the view says of itself, for one that doesn't list every agent.
    public var agents: Int
    public var queued: Int
    public var running: Int
    public var done: Int
    public var failed: Int
    public var tokens: Int
    /// Past it no more agents start; 0: no limit.
    public var budget: Int
    /// Past it the workflow is called large, and goes on; 0: never (D418).
    public var warn: Int
    public var started: Double
    public var ended: Double
    public var result: String
    public var error: String
    /// The detail's alone (an event leaves them out: the call's own input has them).
    public var script: String
    public var args: JSONValue?

    /// nil for anything but an object.
    public init?(json: JSONValue?) {
        guard let json, json.object != nil else { return nil }
        id = figure(json["id"])
        name = words(json["name"])
        description = words(json["description"])
        said = words(json["state"])
        declared = (json["phases"]?.array ?? []).map(WorkflowPhase.init(json:))
        log = (json["log"]?.array ?? []).compactMap { l in
            let t = words(l["text"])
            return t.isEmpty ? nil : WorkflowLogLine(at: seconds(l["at"]), text: t)
        }
        agents = figure(json["agents"])
        queued = figure(json["queued"])
        running = figure(json["running"])
        done = figure(json["done"])
        failed = figure(json["failed"])
        tokens = figure(json["tokens"])
        budget = figure(json["budget"])
        warn = figure(json["warn"])
        started = seconds(json["started"])
        ended = seconds(json["ended"])
        result = words(json["result"])
        error = words(json["error"])
        script = words(json["script"])
        args = json["args"].flatMap { $0.isNull ? nil : $0 }
    }

    /// Nothing of it runs any more.
    public var isOver: Bool { said != State.running.rawValue }
    public var state: State { State(rawValue: said) ?? .running }

    /// An agent's state as it is shown: none is at work in a workflow that is over.
    public func state(of a: WorkflowAgent) -> WorkflowAgentState {
        let s = WorkflowAgentState(rawValue: a.said) ?? .running
        return isOver && s.isLive ? .canceled : s
    }
}

/// What a sub-agent used so far, by its harness's count (`stats`, D409).
public struct ToolStats: Sendable, Hashable {
    public var steps: Int?
    public var tokens: Int?

    public init(steps: Int? = nil, tokens: Int? = nil) {
        self.steps = steps
        self.tokens = tokens
    }

    public init?(json: JSONValue?) {
        guard let json, json.object != nil else { return nil }
        steps = json["steps"]?.int
        tokens = json["tokens"]?.int
    }

    /// A later one's figures replace the earlier ones it names.
    mutating func merge(_ s: ToolStats) {
        steps = s.steps ?? steps
        tokens = s.tokens ?? tokens
    }
}

// MARK: - reading (web/chat/workflow-model.js `num`, `str`)

private func figure(_ v: JSONValue?) -> Int {
    let n = seconds(v)
    return n < 9e15 ? Int(n.rounded()) : 0
}

private func seconds(_ v: JSONValue?) -> Double {
    let n: Double
    switch v {
    case .number(let x)?: n = x
    case .string(let s)?: n = Double(trim(s)) ?? 0
    default: n = 0
    }
    return n.isFinite && n > 0 ? n : 0
}

private func words(_ v: JSONValue?) -> String { v?.text ?? "" }

// MARK: - a view in the log

extension AgentEvent {
    /// The call whose workflow this event carries the view of (nil: none).
    var viewOf: String? {
        guard type == AgentEventType.toolUpdate.rawValue || type == AgentEventType.toolCall.rawValue,
              data["workflow"]?.object != nil, let id = data["id"]?.text else { return nil }
        return id
    }

    /// The event less the view and its words: its seq and what else it said stay.
    func withoutView() -> AgentEvent {
        guard let o = data.object else { return self }
        return AgentEvent(self, data: .object(JSONObject(o.entries.filter { $0.key != "workflow" && $0.key != "content" })), pictures: [:])
    }
}
