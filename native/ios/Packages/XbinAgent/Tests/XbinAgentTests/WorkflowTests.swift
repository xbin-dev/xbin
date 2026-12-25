import Foundation
import Testing
@testable import XbinAgent

/// Workflows, forks and sub-agents' figures (D409-D411): the card's words
/// and figures are the web's (Fixtures/workflow-views.json: what
/// web/chat/workflow-model.js says of the agent template's fixtures), the
/// reducer keeps the newest view, and which rows a card opens by itself.
@Suite struct WorkflowTests {
    let f: JSONValue
    init() throws { f = try fixture("workflow-views") }

    func view(_ name: String, _ kind: String = "view") throws -> Workflow {
        try #require(Workflow(json: f["views"]?[name]?[kind]))
    }

    // MARK: the web's words

    @Test func everyViewReadsAsTheWebReadsIt() throws {
        let now = try #require(f["now"]?.double)
        let views = try #require(f["views"]?.object)
        #expect(views.count == 5)
        for (name, v) in views {
            let w = try view(name), got = summarize(w)
            #expect(got == v["out"], "\(name):\n  swift \(got.compactString)\n  web   \(v["out"]?.compactString ?? "")")
            #expect(Workflow.clock(try #require(Workflow.spent(w.started, w.ended, now: now))) == v["spent"]?.string, "\(name): how long")
        }
    }

    @Test func figures() throws {
        for c in try #require(f["tokens"]?.array) {
            #expect(Workflow.tokenWords(try #require(c.array?[0].int)) == c.array?[1].string, "tokens \(c.compactString)")
        }
        for c in try #require(f["clocks"]?.array) {
            #expect(Workflow.clock(try #require(c.array?[0].double)) == c.array?[1].string, "clock \(c.compactString)")
        }
        for c in try #require(f["lanes"]?.array) {
            func keys(_ k: String) -> [String] { (c[k]?.array ?? []).compactMap(\.string) }
            #expect(Workflow.lanes(keys("prev"), keys("live")) == keys("out"), "lanes \(c.compactString)")
        }
        for c in try #require(f["gists"]?.array) {
            #expect(Workflow.gist(c["in"] ?? .null) == c["out"]?.string, "gist \(c.compactString)")
        }
        for c in try #require(f["names"]?.array) {
            #expect(Workflow.scriptName(c["script"]?.string ?? "") == c["out"]?.string)
        }
        #expect(Workflow.rowLimit == f["rows"]?.int && Workflow.failedLimit == f["failedRows"]?.int)
    }

    @Test func words() throws {
        let w = try #require(f["words"])
        for s in [Workflow.State.running, .done, .failed, .canceled] { #expect(WorkflowWords.state(s) == w["state"]?[s.rawValue]?.string) }
        #expect(WorkflowAgentState.allCases.count == w["agent"]?.object?.count)
        for s in WorkflowAgentState.allCases { #expect(WorkflowWords.agent(s) == w["agent"]?[s.rawValue]?.string) }
        let same: [(String, String)] = [
            ("noun", WorkflowWords.noun), ("reusedTitle", WorkflowWords.reusedTitle), ("noTitle", WorkflowWords.noTitle), ("large", WorkflowWords.large), ("notStarted", WorkflowWords.notStarted),
            ("notReached", WorkflowWords.notReached), ("result", WorkflowWords.result), ("answer", WorkflowWords.answer), ("log", WorkflowWords.log),
            ("script", WorkflowWords.script), ("args", WorkflowWords.args), ("noAnswer", WorkflowWords.noAnswer), ("answerElsewhere", WorkflowWords.answerElsewhere),
        ]
        for (k, v) in same { #expect(v == w[k]?.string, "\(k)") }
    }

    // MARK: what the web's model says beyond the fixtures

    @Test func aViewThatSaysMoreOrLessThanThisAppKnows() throws {
        #expect(Workflow(json: nil) == nil && Workflow(json: "x") == nil && Workflow(json: .null) == nil)
        let bare = try #require(Workflow(json: j("{}")))
        #expect(bare.phases.isEmpty && bare.facts.isEmpty && bare.outcome == nil && bare.state == .running)
        // an agent's state it doesn't know: at work while the workflow runs, stopped once it is over; a phase nobody named
        let w = try #require(Workflow(json: j(#"{"state":"running","phases":[{"title":"","agents":[{"run":7,"state":"thinking","label":null}]},{"title":" "},null]}"#)))
        #expect(w.phases.map(\.title) == ["Agents"] && w.phases[0].rows[0].state == .running && w.phases[0].rows[0].agent.name == "agent")
        let over = try #require(Workflow(json: j(#"{"state":"done","phases":[{"title":"A","agents":[{"run":7,"state":"thinking"}]}]}"#)))
        #expect(over.phases[0].rows[0].state == .canceled && over.phases[0].state == .done)
        // more agents than it lists: its own counts
        let big = try #require(Workflow(json: j(#"{"state":"running","agents":200,"done":120,"failed":3,"queued":60,"running":8,"phases":[{"title":"A","agents":[{"run":1,"state":"failed"}]}]}"#)))
        #expect(big.facts.map(\.text) == ["120 of 200 agents", "3 failed"])
        // near its budget: said in the warning's tone, while it can still spend
        func tone(_ s: String) throws -> WorkflowFact.Tone? { Workflow(json: j(#"{"state":"\#(s)","tokens":2500000,"budget":3000000}"#))?.facts.first?.tone }
        #expect(try tone("running") == .warn && tone("done") == .plain)
        // no limit: past the soft figure it is large, and only then (D418)
        func large(_ s: String, _ n: Int) throws -> [String] {
            let w = try #require(Workflow(json: j(#"{"state":"\#(s)","tokens":\#(n),"budget":0,"warn":3000000}"#)))
            return w.facts.map { "\($0.text)/\($0.tone)" }
        }
        #expect(try large("running", 2_999_999) == ["3M tokens/plain"] && large("running", 3_200_000) == ["large workflow/warn", "3.2M tokens/plain"])
        #expect(try large("done", 3_200_000) == ["large workflow/plain", "3.2M tokens/plain"])
    }

    @Test func answersAndResults() throws {
        // an answer the engine kept as the JSON string it is, cut at its limit or not
        #expect(Workflow.unquoted(#""It **holds**.\nTwice.""#) == "It **holds**.\nTwice.")
        #expect(Workflow.unquoted(#""It holds"#) == "It holds" && Workflow.unquoted(#""It holds\u00"#) == "It holds" && Workflow.unquoted(#""It holds\"#) == "It holds")
        #expect(Workflow.unquoted("plain") == "plain" && Workflow.unquoted("") == "")
        let detail = try view("done", "detail")
        let rows = detail.phases.flatMap(\.rows)
        #expect(rows.allSatisfy { $0.agent.answer != nil } && rows[0].line.hasPrefix("items: 2"), "\(rows[0].line)")
        #expect(detail.outcome?.value?.object != nil)
        #expect(try view("done").phases[0].rows[0].line.isEmpty, "an event's view has no answers: nothing is said of one")
        let small = try view("small").phases.flatMap(\.rows)
        #expect(small.map(\.word) == ["", "", "failed", "", "waiting for you", ""])
        #expect(small[2].line == #"grep "ALTER TABLE""# && small[4].line == "bash: go test -race ./...")
        for (r, text) in [("null", nil), ("", nil), ("\"Two hold.\"", "Two hold."), ("[1,2", "[1,2"), ("7", "7")] as [(String, String?)] {
            #expect(Workflow(json: ["state": "done", "result": .string(r)])?.outcome?.text == text, "\(r)")
        }
        #expect(Workflow.argsText(#"{"files":["a.go"]}"#) == "{\n  \"files\": [\n    \"a.go\"\n  ]\n}" && Workflow.argsText("two words") == "two words")
        #expect(Workflow.argsText(nil).isEmpty && Workflow.argsText("").isEmpty && Workflow.argsText(["a": 1]) == "{\n  \"a\": 1\n}")
    }

    /// Sixty agents: the rows are those at work, each where it was, and the first that failed.
    @Test func whichAgentsHaveARow() throws {
        let w = try view("big"), move = try #require(w.phases.first { $0.title == "Move" })
        var lanes: [String] = []
        let a = Workflow.shown(move, lanes: &lanes)
        #expect(a.rows.prefix(lanes.count).allSatisfy(\.state.isAtWork) && lanes.count == 8 && a.rows.count == 11 && a.moreFailed == 0 && a.hidden == 27)
        // the second of them answers and another starts: the new one takes its row, no other moves
        var next = move
        let gone = try #require(next.rows.firstIndex { $0.id == lanes[1] }), new = try #require(next.rows.firstIndex { $0.state == .queued })
        next.rows[gone].state = .done
        next.rows[new].state = .running
        let before = lanes
        let b = Workflow.shown(next, lanes: &lanes)
        #expect(lanes.count == 8 && zip(lanes, before).filter { $0 != $1 }.count == 1 && lanes[1] == next.rows[new].id)
        #expect(b.rows.map(\.id).prefix(8) == lanes[...])
        // a small phase: all of them, in their order
        var none: [String] = []
        let small = try view("small").phases[0]
        #expect(Workflow.shown(small, lanes: &none) == Workflow.Shown(rows: small.rows, moreFailed: 0, hidden: 0) && none.isEmpty)
        // many that failed: the first few, the rest counted
        var bad = move
        for i in bad.rows.indices { bad.rows[i].state = .failed }
        let c = Workflow.shown(bad, lanes: &none)
        #expect(c.rows.count == 5 && c.moreFailed == 33 && c.hidden == 33)
    }

    // MARK: the reducer

    @Test func eachUpdateCarriesTheWholeView() throws {
        let log = try events("workflow")
        var t = AgentTranscript()
        var seen: [String] = []
        for e in log {
            t.receiveLive(e)
            if e.type == "tool.update" || e.type == "tool.call", e.data["id"]?.string == "w", case .tool(let c)? = t.items.last, let w = c.workflow {
                seen.append("\(w.state.rawValue) \(w.facts.map(\.text).joined(separator: ", "))")
                if !w.isOver { #expect(t.activity() == "Running workflow review…") }
            }
        }
        #expect(seen == ["running 0 of 3 agents, 2.1k tokens", "running 1 waiting for you, 2 of 6 agents, 1 failed, 197k tokens",
                         "done 5 of 6 agents, 1 failed, 197k tokens"], "\(seen)")
        // folded at once, in pages, or live: the same
        #expect(AgentTranscript(events: log).items == t.items)
        // the log keeps the newest view alone; a refold (a late event) ends where it was
        let views = t.events.filter { $0.data["workflow"] != nil }
        #expect(views.map(\.seq) == [17] && t.events.count == log.count)
        #expect(t.events.first { $0.seq == 16 }?.data.object?.keys == ["id"], "what else it said stays")
        #expect(t.events.first { $0.seq == 15 }?.data["rawInput"]?["script"] != nil)
        var late = AgentTranscript(events: log.filter { $0.seq != 3 })
        late.apply(events: log.filter { $0.seq == 3 })
        #expect(late.items == t.items)
    }

    @Test func aForkBothWaysItIsSaid() throws {
        func call(_ s: String) -> ToolCall {
            var t = ToolCall(id: "x", toolCallId: "a")
            t.fold(ToolCallUpdate(json: j(s))!)
            return t
        }
        #expect(call(#"{"id":"a","subagent":true,"fork":true}"#).isFork)
        #expect(call(#"{"id":"a","subagent":true,"rawInput":{"fork":true}}"#).isFork)
        #expect(!call(#"{"id":"a","subagent":true,"rawInput":{"fork":"yes"}}"#).isFork)
        var t = call(#"{"id":"a","subagent":true,"stats":{"steps":2,"tokens":9120}}"#)
        #expect(t.workWords == ["2 steps", "9.1k tokens"])
        t.fold(ToolCallUpdate(json: j(#"{"id":"a","stats":{"steps":1}}"#))!)
        #expect(t.workWords == ["1 step", "9.1k tokens"], "a figure an update doesn't name stays")
        #expect(call(#"{"id":"a","subagent":true}"#).workWords.isEmpty)
    }

    // MARK: side by side

    func spawn(_ seq: UInt64, _ id: String, _ more: String = "") -> AgentEvent {
        ev(seq, "tool.call", j(#"{"id":"\#(id)","title":"\#(id)","kind":"other","status":"in_progress","subagent":true\#(more)}"#))
    }

    @Test func threeStartedTogetherAreACrowd() {
        func marked(_ evs: [AgentEvent]) -> [String] {
            let t = AgentTranscript(events: evs)
            return SubagentCrowd.marked(t.items).sorted()
        }
        let say = ev(3, "message.delta", ["role": "agent", "text": "and"])
        #expect(marked([spawn(1, "a"), spawn(2, "b")]).isEmpty)
        #expect(marked([spawn(1, "a"), spawn(2, "b"), say, spawn(4, "c")]) == ["tool1", "tool2", "tool4"], "the agent's own words are between them")
        #expect(marked([spawn(1, "a"), spawn(2, "b"), ev(3, "message.delta", ["role": "user", "text": "stop"]), spawn(4, "c")]).isEmpty, "a person's are not")
        #expect(marked([spawn(1, "a"), spawn(2, "b"), ev(3, "tool.call", ["id": "r", "kind": "read", "status": "completed"]), spawn(4, "c")]).isEmpty, "nor is another call")
        #expect(marked([spawn(1, "a"), spawn(2, "b"), ev(3, "subagent", ["id": "s1", "state": "working"])]).count == 3, "a session of its own is one of them")
    }

    @MainActor @Test func whatOpensByItself() throws {
        let rows = AgentRows()
        func apply(_ evs: [AgentEvent]) { rows.apply(AgentWindow(events: evs)) }
        func open(_ id: String) -> Bool? { rows.row(id)?.isOpen }
        let done = { (seq: UInt64, id: String, status: String) in ev(seq, "tool.update", ["id": .string(id), "status": .string(status)]) }
        // one sub-agent: open while it works, folded once it answered
        apply([spawn(1, "a")])
        #expect(open("tool1") == true)
        apply([spawn(1, "a"), done(2, "a", "completed")])
        #expect(open("tool1") == false)
        apply([spawn(1, "a"), done(2, "a", "failed")])
        #expect(open("tool1") == true, "a failed one says why")
        // three at once: lines; the reader's own choice stays through it all
        let three = [spawn(1, "a"), spawn(2, "b"), spawn(3, "c")]
        apply(three)
        #expect([open("tool1"), open("tool2"), open("tool3")] == [false, false, false])
        rows.setOpen(try #require(rows.row("tool2")), true)
        apply(three + [done(4, "b", "completed")])
        #expect([open("tool1"), open("tool2"), open("tool3")] == [false, true, false])
        // a workflow: open while it runs, folded to its line when done, open when it failed
        func flow(_ s: String) -> AgentEvent { ev(9, "tool.call", ["id": "w", "kind": "other", "status": "in_progress", "workflow": ["id": 1, "state": .string(s)]]) }
        for (s, want) in [("running", true), ("done", false), ("failed", true), ("canceled", false)] {
            let r = AgentRows()
            r.apply(AgentWindow(events: [flow(s)]))
            #expect(r.row("tool9")?.isOpen == want, "\(s)")
        }
        // an ordinary call stays folded, failed or not
        apply([ev(1, "tool.call", ["id": "x", "kind": "read", "status": "failed"])])
        #expect(open("tool1") == false)
    }

    // MARK: what waits for the person

    func ask(_ seq: UInt64, _ pid: String, _ call: String, parent: String = "") -> AgentEvent {
        var c: JSONValue = ["id": .string(call), "kind": "execute", "title": "go test"]
        if !parent.isEmpty, case .object(var o) = c { o["parent"] = .string(parent); c = .object(o) }
        return ev(seq, "permission.request", ["pid": .string(pid), "toolCall": c, "options": []])
    }

    @MainActor @Test func aWaitingAgentsRequest() throws {
        let rows = AgentRows()
        let w = ev(1, "tool.call", ["id": "w", "kind": "other", "status": "in_progress", "workflow": f["views"]?["small"]?["view"] ?? .null])
        rows.apply(AgentWindow(events: [w, ask(2, "p1", "10-c1", parent: "w"), ask(3, "p2", "105-c1", parent: "w"), ask(4, "p3", "104-c1", parent: "other")]))
        #expect(rows.request(ofAgent: 105, under: "w")?.pid == "p2", "its own, not run 10's")
        #expect(rows.request(ofAgent: 104, under: "w") == nil, "another call's")
        #expect(rows.request(ofAgent: 0, under: "w") == nil)
        // answered: nothing to lead to
        rows.apply(AgentWindow(events: [w, ask(3, "p2", "105-c1"), ev(4, "permission.resolved", ["pid": "p2", "optionId": "allow", "by": "user:a"])]))
        #expect(rows.request(ofAgent: 105, under: "w") == nil)
    }

    @MainActor @Test func aSubagentWhoseCallAsksWaits() {
        let kid = ev(2, "tool.call", ["id": "a-1", "parent": "a", "kind": "execute", "status": "pending"])
        func waits(_ evs: [AgentEvent]) -> Bool {
            let rows = AgentRows()
            rows.apply(AgentWindow(events: evs))
            return rows.row("tool1")?.waits ?? false
        }
        #expect(waits([spawn(1, "a"), kid, ask(3, "p1", "a-1")]), "a call nested in it asks")
        #expect(waits([spawn(1, "a"), ask(3, "p1", "9-1", parent: "a")]), "the request says whose it is")
        #expect(!waits([spawn(1, "a"), kid, ask(3, "p1", "b-1")]))
        #expect(!waits([spawn(1, "a"), kid, ask(3, "p1", "a-1"), ev(4, "permission.resolved", ["pid": "p1", "by": "user:a"])]), "answered")
    }
}
