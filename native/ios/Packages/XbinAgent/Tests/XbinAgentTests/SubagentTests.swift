import Foundation
import Testing
@testable import XbinAgent

/// D345: sub-agents of xbin Agent in the parent's transcript — xbind's
/// `subagent` events folded onto the agent_spawn call that started one
/// (`toolCallId`), else onto a card of its own where the first event is;
/// later events replace the earlier one's fields; its messages from and to
/// the parent are said so and never merged with their neighbours. And a
/// message's Copy as Markdown (the web's messageText): its source.
@Suite struct SubagentTests {
    func spawnCall(_ seq: UInt64, id: String = "call1") -> AgentEvent {
        ev(seq, "tool.call", j(#"{"id":"\#(id)","title":"agent_spawn","kind":"other","status":"in_progress","name":"mcp__xbin__agent_spawn","rawInput":{"task":"Fix the parser's paragraphs","label":"Parser fix","wait":false}}"#))
    }

    func sub(_ seq: UInt64, _ fields: String) -> AgentEvent { ev(seq, "subagent", j(fields)) }

    @Test func onTheSpawnCallThatStartedIt() throws {
        let t = AgentTranscript(events: [
            ev(1, "message.delta", j(#"{"role":"user","text":"start a sub-agent"}"#)),
            spawnCall(2),
            sub(3, #"{"id":"s-child","toolCallId":"call1","label":"Parser fix","task":"paras 3","harness":"fake","harnessName":"Fake agent (tests)","state":"starting","turn":0,"runsOn":"connector","filesKnown":false}"#),
            sub(4, #"{"id":"s-child","toolCallId":"call1","state":"working","turn":1}"#),
        ])
        #expect(t.items.count == 2, "no card of its own: the call is its card")
        guard case .tool(let call) = t.items[1], let info = call.sub else { Issue.record("the call holds it"); return }
        #expect(info.harnessName == "Fake agent (tests)" && info.label == "Parser fix", "the first event's fields stay")
        let v = SubagentView(info, task: call.rawInput?["task"]?.string ?? "")
        #expect(v.state == .running && v.working && !v.needsYou)
        #expect(v.statusWord == "working, turn 1" && v.title == "Parser fix" && v.provider == "Fake agent (tests)" && v.ref == "s-child")
        #expect(v.task == "Fix the parser's paragraphs", "the call's own task")
        #expect(v.peek.isEmpty, "nothing peeks while it works")
    }

    @Test func aCardOfItsOwnWithoutTheCall() throws {
        var t = AgentTranscript()
        for e in [
            ev(1, "message.delta", j(#"{"role":"agent","text":"On it."}"#)),
            sub(2, #"{"id":"s-2","label":"Asker","task":"perm please","harness":"claude","state":"needs","needs":"approval","turn":1}"#),
            ev(3, "message.delta", j(#"{"role":"agent","text":"Waiting for it."}"#)),
        ] { t.receiveLive(e) }
        // (the web's fold: the two runs of one message stay one bubble — the card doesn't end a run — and
        // the card comes after it, as js-parity's xbinsub holds)
        #expect(t.items.count == 2)
        guard case .subagent(let card) = t.items[1] else { Issue.record("its own card at its first event"); return }
        let v = SubagentView(card.sub)
        #expect(v.state == .approval && v.needsYou && v.statusWord == "needs you: an approval" && v.provider == "claude" && v.task == "perm please")
        // answered, it finishes: the same card moves, nothing new is added
        t.receiveLive(sub(4, #"{"id":"s-2","state":"idle","stop":"end_turn","answer":"\n  I listed the files.\nThen more.","files":2,"filesKnown":true}"#))
        #expect(t.items.count == 2)
        guard case .subagent(let done) = t.items[1] else { Issue.record("the card"); return }
        let d = SubagentView(done.sub)
        #expect(d.state == .done && d.statusWord == "done" && d.peek == "I listed the files." && d.title == "Asker")
        #expect(done.sub.files == 2 && done.sub.filesKnown)
    }

    /// web/agent-fold.js `subBlock`, case by case.
    @Test func theStatesInTheCardsWords() {
        func view(_ s: String) -> SubagentView { SubagentView(SubagentInfo(json: j(s))) }
        #expect(view(#"{"id":"a","state":"starting"}"#).statusWord == "starting")
        #expect(view(#"{"id":"a","state":"working"}"#).statusWord == "working, turn 1")
        #expect(view(#"{"id":"a","state":"needs","needs":"question"}"#).needs == "needs you: a question")
        #expect(view(#"{"id":"a","state":"needs","needs":"signin"}"#).needs == "needs you to sign in")
        #expect(view(#"{"id":"a","state":"needs"}"#).needs == "needs you")
        #expect(view(#"{"id":"a","state":"idle","stop":"cancelled"}"#).state == .stopped)
        #expect(view(#"{"id":"a","state":"error","error":"it crashed\nbadly"}"#).statusWord == "failed")
        #expect(view(#"{"id":"a","state":"error","error":"it crashed\nbadly"}"#).answer == "*it crashed\nbadly*")
        #expect(view(#"{"id":"a","state":"error","error":"it crashed\nbadly"}"#).peek == "it crashed")
        #expect(view(#"{"id":"a","state":"ended"}"#).statusWord == "cancelled")
        #expect(view(#"{"id":"a","state":"ended","answer":"ok"}"#).state == .done)
        #expect(view(#"{"id":"a","state":"ended","answer":"ok","stop":"end_turn"}"#).state == .done)
        #expect(view(#"{"id":"a","state":"ended","stop":"ended"}"#).state == .error)
        #expect(view(#"{"id":"a","state":"???"}"#).state == .running, "a state this app doesn't know reads as working")
        #expect(view(#"{"id":"a"}"#).title == "Sub-agent")
        let long = String(repeating: "x", count: 200)
        #expect(view(#"{"id":"a","state":"idle","answer":"\#(long)"}"#).peek == String(repeating: "x", count: 159) + "…")
        // an event without an id is none
        #expect(AgentEvent(seq: 1, type: "subagent", data: j(#"{"state":"working"}"#)).payload == .unknown(type: "subagent", data: j(#"{"state":"working"}"#)))
    }

    @Test func messagesFromAndToTheParentAreTheirOwnBubbles() {
        let t = AgentTranscript(events: [
            ev(1, "message.delta", j(#"{"role":"user","text":"paras 3","from":"parent"}"#)),
            ev(2, "message.delta", j(#"{"role":"user","text":" and more","from":"parent"}"#)),
            ev(3, "message.delta", j(#"{"role":"user","text":"The sub-agent Parser fix finished: ok","from":"subagent","child":"s-1"}"#)),
            ev(4, "message.delta", j(#"{"role":"user","text":"The sub-agent Asker waits for you","from":"subagent","child":"s-2"}"#)),
            ev(5, "message.delta", j(#"{"role":"user","text":"mine"}"#)),
        ])
        let msgs = t.items.compactMap { it -> Message? in if case .message(let m) = it { return m }; return nil }
        #expect(msgs.map(\.text) == ["paras 3 and more", "The sub-agent Parser fix finished: ok", "The sub-agent Asker waits for you", "mine"],
                "a child's message is never merged, not even with another child's")
        #expect(msgs[0].fromWords == "from the session that started this sub-agent")
        #expect(msgs[1].fromWords == "from a sub-agent of this session, sent by xbin" && msgs[1].child == "s-1")
        #expect(msgs[3].fromWords == nil)
        #expect(AgentFrom.words(from: "xbin", preset: "") == "sent by xbin", "what doesn't build after a turn (D441)")
        #expect(AgentFrom.words(from: "agent", preset: "resume") == "xbin\u{2019}s resume words, sent by your workspace agent")
    }

    /// The web's agent-fold.js `messageText` (ta/copy): the message's source,
    /// its parts joined when a thought or a call split it.
    @Test func copyAsMarkdownIsTheSource() {
        let t = AgentTranscript(events: [
            ev(1, "message.delta", j(#"{"role":"user","text":"Fix **this**\n\n- a\n- b"}"#)),
            ev(2, "message.delta", j(#"{"role":"agent","text":"First I look.\n","messageId":"m1"}"#)),
            ev(3, "thought.delta", j(#"{"text":"hmm"}"#)),
            ev(4, "message.delta", j(#"{"role":"agent","text":"Then I *fix*.","messageId":"m1"}"#)),
            ev(5, "tool.call", j(#"{"id":"t1","title":"Read a","kind":"read","status":"completed"}"#)),
            ev(6, "message.delta", j(#"{"role":"agent","text":"| a | b |\n|---|---|\n| 1 | 2 |","messageId":"m1"}"#)),
            ev(7, "message.delta", j(#"{"role":"agent","text":"Another message.","messageId":"m2"}"#)),
            ev(8, "message.delta", j(#"{"role":"agent","text":"No id ","messageId":""}"#)),
            ev(9, "message.delta", j(#"{"role":"agent","text":"at all."}"#)),
        ])
        let msgs = t.items.compactMap { it -> Message? in if case .message(let m) = it { return m }; return nil }
        #expect(t.markdown(ofMessage: msgs[0].id) == "Fix **this**\n\n- a\n- b", "a person's words as sent")
        let joined = "First I look.\n\nThen I *fix*.\n\n| a | b |\n|---|---|\n| 1 | 2 |"
        #expect(t.markdown(ofMessage: msgs[1].id) == joined)
        #expect(t.markdown(ofMessage: msgs[2].id) == joined, "from any of its parts")
        #expect(t.markdown(ofMessage: msgs[3].id) == joined)
        #expect(t.markdown(ofMessage: msgs[4].id) == "Another message.", "the next message stops it")
        #expect(t.markdown(ofMessage: msgs[5].id) == "No id at all.", "deltas of one run, in order")
        #expect(t.markdown(ofMessage: "nope").isEmpty)
        #expect(AgentTranscript.joinParts(["a\n\n", "", "b\n"]) == "a\n\nb\n")
        #expect(AgentTranscript.joinParts(["only"]) == "only" && AgentTranscript.joinParts([]).isEmpty)
    }
}
