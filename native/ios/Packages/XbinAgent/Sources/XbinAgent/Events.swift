import Foundation

// Agent session events (docs/protocol.md §Agent session events): the log
// entries `{seq, ts, type, data}` that `GET …/events`, `?follow=1` (NDJSON),
// `/ws/events` `session` frames and a past session's transcript all carry.
// `AgentEvent` keeps the raw payload; `payload` is its typed reading
// (EventPayloads.swift, with the open enums of EventEnums.swift).

public struct AgentEvent: JSONBacked, Sendable, Hashable {
    public let json: JSONValue
    /// From 1 per session; 0 only on a follow stream's synthetic `gap`.
    public let seq: UInt64
    /// Unix milliseconds.
    public let ts: Int64
    public let type: String
    public let data: JSONValue
    /// The pictures taken out of `data` (``lifted(into:)``), by their place
    /// in a call's `content`: `.picture` or `.otherPicture`.
    let pictures: [Int: ToolContent]

    /// `e` with other data and its pictures aside.
    init(_ e: AgentEvent, data: JSONValue, pictures: [Int: ToolContent]) {
        var o = e.json.object ?? JSONObject()
        o["data"] = data
        json = .object(o)
        seq = e.seq
        ts = e.ts
        type = e.type
        self.data = data
        self.pictures = pictures
    }

    public init?(json: JSONValue) {
        guard json.object != nil, let type = json["type"]?.string, !type.isEmpty else { return nil }
        self.json = json
        seq = json["seq"]?.uint64 ?? 0
        ts = json["ts"]?.int64 ?? 0
        self.type = type
        data = json["data"] ?? .null
        pictures = [:]
    }

    public init(seq: UInt64, ts: Int64 = 0, type: String, data: JSONValue) {
        var o = JSONObject()
        if seq > 0 { o["seq"] = .number(Double(seq)) }
        if ts != 0 { o["ts"] = .number(Double(ts)) }
        o["type"] = .string(type)
        if !data.isNull { o["data"] = data }
        json = .object(o)
        self.seq = seq
        self.ts = ts
        self.type = type
        self.data = data
        pictures = [:]
    }

    public var eventType: AgentEventType? { AgentEventType(rawValue: type) }
    public var payload: AgentEventPayload {
        let p = AgentEventPayload(type: type, data: data)
        guard !pictures.isEmpty else { return p }
        switch p {
        case .toolCall(var u): u.put(pictures); return .toolCall(u)
        case .toolUpdate(var u): u.put(pictures); return .toolUpdate(u)
        default: return p
        }
    }
}

public enum AgentEventType: String, Sendable, CaseIterable {
    case messageDelta = "message.delta"
    case thoughtDelta = "thought.delta"
    case plan
    case toolCall = "tool.call"
    case toolUpdate = "tool.update"
    case permissionRequest = "permission.request"
    case permissionResolved = "permission.resolved"
    case elicitationRequest = "elicitation.request"
    case elicitationResolved = "elicitation.resolved"
    case filesChanged = "files.changed"
    case turnEnd = "turn.end"
    case status
    case gap
    /// The messages held for the running turn's end (D197): state, not a row.
    case queue
    /// A sub-agent of this session as xbind follows it (D345): its card.
    case subagent
    /// A line xbin itself says in the session, not the agent
    /// (docs/protocol/agents.md → `notice`): a quiet row of its own.
    case notice
    /// The session is opened again: what waits for the running turn's end,
    /// and at the last the session it went on as (docs/protocol/agents.md §A
    /// session opened again). State, not a row.
    case restart
}

public enum AgentEventPayload: Sendable, Hashable {
    case messageDelta(MessageDelta)
    case thoughtDelta(ThoughtDelta)
    case plan([PlanEntry])
    case toolCall(ToolCallUpdate)
    case toolUpdate(ToolCallUpdate)
    case permissionRequest(PermissionRequest)
    case permissionResolved(PermissionResolved)
    case elicitationRequest(ElicitationRequest)
    case elicitationResolved(ElicitationResolved)
    case filesChanged(FilesChanged)
    case turnEnd(TurnEnd)
    case status(StatusUpdate)
    /// `by`: why the events before it are not there (a page's `truncatedBy`), "" a gap inside the log.
    case gap(before: UInt64, by: String)
    case queue(QueueUpdate)
    /// xbin's, not the agent's (D345): a sub-agent of this session moved.
    case subagent(SubagentInfo)
    /// xbin's own line in the session (`notice {text, info?}`); `info`: it
    /// is information alone, which its person may hide by its words.
    case notice(NoticeLine)
    case restart(RestartUpdate)
    /// A type this client does not know, or a known type whose data is unreadable.
    case unknown(type: String, data: JSONValue)

    public init(type: String, data: JSONValue) {
        let d = data
        switch AgentEventType(rawValue: type) {
        case .messageDelta: self = .messageDelta(MessageDelta(json: d))
        case .thoughtDelta: self = .thoughtDelta(ThoughtDelta(json: d))
        case .plan: self = .plan(d["entries"]?.list(PlanEntry.self) ?? [])
        case .toolCall: self = ToolCallUpdate(json: d).map { .toolCall($0) } ?? .unknown(type: type, data: d)
        case .toolUpdate: self = ToolCallUpdate(json: d).map { .toolUpdate($0) } ?? .unknown(type: type, data: d)
        case .permissionRequest: self = PermissionRequest(json: d).map { .permissionRequest($0) } ?? .unknown(type: type, data: d)
        case .permissionResolved: self = PermissionResolved(json: d).map { .permissionResolved($0) } ?? .unknown(type: type, data: d)
        case .elicitationRequest: self = ElicitationRequest(json: d).map { .elicitationRequest($0) } ?? .unknown(type: type, data: d)
        case .elicitationResolved: self = ElicitationResolved(json: d).map { .elicitationResolved($0) } ?? .unknown(type: type, data: d)
        case .filesChanged: self = .filesChanged(FilesChanged(json: d))
        case .turnEnd: self = .turnEnd(TurnEnd(json: d))
        case .status: self = .status(StatusUpdate(json: d))
        case .gap: self = .gap(before: d["before"]?.uint64 ?? d["from"]?.uint64.map { $0 > 0 ? $0 - 1 : 0 } ?? 0, by: d["by"]?.string ?? "")
        case .queue: self = .queue(QueueUpdate(json: d))
        case .subagent: self = (d["id"]?.string ?? "").isEmpty ? .unknown(type: type, data: d) : .subagent(SubagentInfo(json: d))
        case .notice: self = .notice(NoticeLine(id: "", text: d["text"]?.string ?? "", info: d["info"]?.bool == true, from: d["from"]?.string ?? ""))
        case .restart: self = .restart(RestartUpdate(json: d))
        case nil: self = .unknown(type: type, data: d)
        }
    }
}

// MARK: - /ws/events

/// A `session` frame on `/ws/events`: an agent event of one of the user's
/// sessions, `{type:"session", topic:"session.<id>", component, data:{seq,
/// ts, type, data, user, id}}`. A resume's replay arrives as one
/// `{seq:0, type:"replayed", data:{first, last}}` (D130): re-read the tail.
public struct SessionHubEvent: Sendable, Hashable {
    public let sessionID: String
    public let user: String
    /// The tile (cwd) the session runs on.
    public let component: String
    public let event: AgentEvent

    /// The hub's type for a resume's replay (never logged; seq 0).
    public static let replayed = "replayed"

    /// A resume replayed the earlier turns into the log: re-read the tail.
    public var isReplayed: Bool { event.type == Self.replayed }

    public init?(json: JSONValue) {
        guard json["type"]?.string == "session", let d = json["data"], let ev = AgentEvent(json: d),
              ev.seq > 0 || ev.type == Self.replayed else { return nil }
        let topic = json["topic"]?.string ?? ""
        sessionID = d["id"]?.string ?? (topic.hasPrefix("session.") ? String(topic.dropFirst(8)) : "")
        guard !sessionID.isEmpty else { return nil }
        user = d["user"]?.string ?? ""
        component = json["component"]?.string ?? ""
        event = ev.named(session: sessionID)
    }
}

extension AgentEvent {
    /// Where a `gap` sits: right after `before` (a follow stream's); a page's
    /// `{from, to}` (the kept log lacks those events, D371; its seq is
    /// `from`) right before `from`; else `fallback`.
    func gapBefore(or fallback: UInt64) -> UInt64 {
        if let b = data["before"]?.uint64 { return b }
        if let f = data["from"]?.uint64 ?? (seq > 0 ? seq : nil) { return f > 0 ? f - 1 : 0 }
        return fallback
    }
}
