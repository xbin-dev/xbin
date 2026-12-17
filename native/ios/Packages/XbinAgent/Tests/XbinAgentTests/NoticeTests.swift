import Foundation
import Testing
@testable import XbinAgent

/// xbin's own lines in a session (docs/protocol/agents.md → `notice`): a row
/// of their own where they come, ending the agent's run of text as the web's
/// agent-fold does, `info` kept (the app's × hides those by their words).
@Suite struct NoticeTests {
    @Test func foldsAsARowOfItsOwn() {
        let evs = [
            ev(1, "message.delta", j(#"{"role":"agent","text":"Hello"}"#)),
            ev(2, "notice", j(#"{"text":"The workspace's LLM connector serves this session.","info":true,"llm":"connector"}"#)),
            ev(3, "message.delta", j(#"{"role":"agent","text":" there"}"#)),
            ev(4, "notice", j(#"{"text":"Your saved sign-in expired."}"#)),
        ]
        let t = AgentTranscript(events: evs)
        #expect(t.items.map(summarize) == [
            ["kind": "msg", "role": "agent", "text": "Hello", "mid": ""],
            ["kind": "notice", "text": "The workspace's LLM connector serves this session.", "info": true],
            ["kind": "msg", "role": "agent", "text": " there", "mid": ""],
            ["kind": "notice", "text": "Your saved sign-in expired.", "info": false],
        ])
        #expect(t.items[1].id == "notice2")
        // an info that isn't true is not information alone
        #expect(AgentEvent(seq: 9, type: "notice", data: j(#"{"text":"x","info":"yes"}"#)).payload == .notice(NoticeLine(id: "", text: "x", info: false)))
    }
}
