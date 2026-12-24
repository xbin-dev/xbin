import Foundation
import Testing
@testable import XbinAgent

/// Events xbind no longer had when a page asked for them (its ring moved past
/// them): a gap stands where they are missing and nowhere else, whatever
/// order the answers come in — hack/agent-gaps.test.mjs on the web.
@Suite struct GapTests {
    static func call(_ seq: UInt64) -> AgentEvent {
        ev(seq, "tool.call", ["id": .string("t\(seq)"), "title": "read", "status": "completed"])
    }
    static func calls(_ r: ClosedRange<UInt64>) -> [AgentEvent] { r.map(call) }

    static func opened() -> AgentWindow {
        var w = AgentWindow()
        w.open(tail: EventsPage(json: .object(JSONObject([("events", .array([ev1])), ("next", 1), ("last", 1), ("hasOlder", false), ("truncated", false), ("state", .object(JSONObject()))])))!)
        return w
    }
    static var ev1: JSONValue { j(#"{"seq":1,"ts":100,"type":"tool.call","data":{"id":"t1","title":"read","status":"completed"}}"#) }

    /// The seqs of the calls drawn, and for a gap the seq it stands after, negative.
    static func drawn(_ items: [TranscriptItem]) -> [Int] {
        items.compactMap { switch $0 {
        case .tool(let t): Int(t.toolCallId.dropFirst())
        case .gap(let g): -Int(g.before)
        default: nil
        } }
    }

    /// What must be drawn of 1…last with these calls there.
    static func want(_ items: [TranscriptItem], last: Int) -> [Int] {
        let have = Set(drawn(items).filter { $0 > 0 })
        var out: [Int] = []
        for s in 1...last {
            if have.contains(s) { out.append(s) } else if have.contains(s - 1) { out.append(-(s - 1)) }
        }
        return out
    }

    @Test func aLateAnswerKeepsTheGapInItsPlace() {
        var w = Self.opened()
        w.apply(events: Self.calls(2...3), since: 1)
        w.apply(events: Self.calls(7...11), since: 3, truncated: true)
        #expect(Self.drawn(w.items) == [1, 2, 3, -3, 7, 8, 9, 10, 11])
        w.apply(events: Self.calls(6...10), since: 3, truncated: true)
        #expect(Self.drawn(w.items) == [1, 2, 3, -3, 6, 7, 8, 9, 10, 11])
        w.apply(events: Self.calls(4...4), since: 3)
        #expect(Self.drawn(w.items) == [1, 2, 3, 4, -4, 6, 7, 8, 9, 10, 11])
        w.apply(events: Self.calls(5...5), since: 4)
        #expect(Self.drawn(w.items) == Array(1...11) && !w.truncated)
    }

    @Test func noGapWhereNothingIsMissing() {
        var w = Self.opened()
        w.apply(events: Self.calls(2...4), since: 1)
        w.apply(events: Self.calls(3...6), since: 1, truncated: true) // cut for its cursor; what was before is here
        #expect(Self.drawn(w.items) == Array(1...6))
        w.apply(events: Self.calls(8...9), since: 6) // 7 is not in the log: no answer said it was lost
        w.apply(events: Self.calls(9...10), since: 8, truncated: true)
        #expect(Self.drawn(w.items) == [1, 2, 3, 4, 5, 6, 8, 9, 10])
    }

    @Test func aStreamsGapLastsToTheNextEvent() {
        var w = Self.opened()
        #expect(w.receiveStream(AgentEvent(json: j(#"{"type":"gap","data":{"before":1}}"#))!) == .none)
        #expect(Self.drawn(w.items) == [1, -1])
        #expect(w.receiveStream(Self.call(5)) == .none)
        #expect(Self.drawn(w.items) == [1, -1, 5])
        w.apply(events: Self.calls(2...4), since: 1)
        #expect(Self.drawn(w.items) == Array(1...5))
    }

    @Test func whateverOrderTheAnswersComeIn() {
        let cap: UInt64 = 5, n: UInt64 = 40
        for seed in 1...300 {
            var s = seed
            func r() -> Double { s = (s &* 1_103_515_245 &+ 12345) & 0x7fff_ffff; return Double(s) / Double(0x7fff_ffff) }
            var w = Self.opened()
            var head: UInt64 = 1
            typealias Answer = (since: UInt64, events: [AgentEvent], cut: Bool)
            func ask() -> Answer {
                let since = w.lastSeq, first = head >= cap ? head - cap + 1 : 1
                return (since, max(first, since + 1) <= head ? Self.calls(max(first, since + 1)...head) : [], first > since + 1)
            }
            var live: [AgentEvent] = [], flight: [Answer] = []
            func see(_ e: AgentEvent) { if case .refetch = w.receiveLive(e) { flight.append(ask()) } }
            while head < n || !live.isEmpty || !flight.isEmpty {
                let x = r()
                if x < 0.5, head < n {
                    head += 1
                    if r() < 0.8 { live.append(Self.call(head)) }
                } else if x < 0.75, !live.isEmpty {
                    see(live.removeFirst())
                } else if !flight.isEmpty {
                    let a = flight.remove(at: min(flight.count - 1, Int(r() * Double(flight.count))))
                    w.apply(events: a.events, since: a.since, truncated: a.cut)
                } else if !live.isEmpty {
                    see(live.removeFirst())
                }
            }
            let a = ask()
            w.apply(events: a.events, since: a.since, truncated: a.cut)
            #expect(Self.drawn(w.items) == Self.want(w.items, last: Int(n)), "seed \(seed)")
        }
    }
}

/// A page that starts in the middle of a sub-agent's work: hack/agent-strays.test.mjs on the web.
@Suite struct StrayTests {
    static let log: [AgentEvent] = [
        ev(1, "message.delta", ["role": "user", "text": "audit"]),
        ev(2, "tool.call", ["id": "a", "title": "Sub-agent: stores", "label": "stores", "kind": "other", "status": "in_progress", "subagent": true, "rawInput": ["prompt": "read them"]]),
        ev(3, "thought.delta", ["parent": "a", "text": "a0 "]),
        ev(4, "thought.delta", ["parent": "a", "text": "a1 "]),
        ev(5, "message.delta", ["role": "agent", "text": "it works"]),
        ev(6, "thought.delta", ["parent": "a", "text": "a2"]),
    ]

    static func page(_ evs: [AgentEvent], older: Bool) -> EventsPage {
        EventsPage(json: .object(JSONObject([
            ("events", .array(evs.map { .object(JSONObject([("seq", .number(Double($0.seq))), ("ts", .number(Double($0.ts))), ("type", .string($0.type)), ("data", $0.data)])) })),
            ("next", .number(Double(evs.last!.seq))), ("last", 6), ("hasOlder", .bool(older)), ("truncated", false), ("state", .object(JSONObject()))])))!
    }

    static func card(_ w: AgentWindow) -> ToolCall? {
        for it in w.items.reversed() { if case .tool(let t) = it, t.toolCallId == "a" { return t } }
        return nil
    }

    @Test func theSubAgentHasACardAndItsNameOnceItsPageLoads() throws {
        var w = AgentWindow()
        w.open(tail: Self.page(Array(Self.log[3...]), older: true))
        #expect(w.items.count == 2, "its thoughts are not the conversation's")
        var c = try #require(Self.card(w))
        let id = c.id
        #expect(c.title == "Sub-agent" && c.isSubagent && c.status == .inProgress)
        #expect(c.children.count == 1)
        if case .thought(let t)? = c.children.first { #expect(t.text == "a1 a2") } else { Issue.record("no thought") }
        #expect(w.receiveLive(ev(7, "tool.update", ["id": "a", "status": "completed"])) == .none)
        #expect(Self.card(w)?.status == .completed)

        let ok = w.prepend(Self.page(Array(Self.log[..<3]), older: false), before: 4)
        #expect(ok)
        c = try #require(Self.card(w))
        #expect(c.id == id && c.title == "Sub-agent: stores" && c.label == "stores" && c.subagentPrompt == "read them")

        // the page of its call is let go: it keeps its name, a late event's refold too
        let went = w.keep(w.items.count - 1, w.items.count, canDetach: false)
        #expect(went && w.segmentCount == 1)
        w.apply(events: [ev(9, "tool.update", ["id": "a", "output": "x"])], since: 7)
        w.apply(events: [ev(8, "status", ["status": "running"])], since: 7)
        #expect(Self.card(w)?.title == "Sub-agent: stores")
    }
}
