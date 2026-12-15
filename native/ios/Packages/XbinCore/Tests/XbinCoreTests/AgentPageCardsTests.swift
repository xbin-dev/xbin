import Foundation
import Testing
@testable import XbinCore

/// The agent's own record of its cards, as the app reads it beside xbind's
/// (D325): the words are the template's ws/words.js (planLines, requestCard's
/// Dismiss), held by its own output over a corpus (`page` in
/// end-words.json); the routes and the lookup are the app's.
@Suite struct AgentPageCardsTests {
    let v: JSONValue
    let utc = TimeZone(identifier: "UTC")!

    init() throws { v = try Resources.json("end-words.json") }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }

    /// A decided plan's card: its lines, the failure mark and Dismiss until
    /// it is dismissed, then the quiet record — the web page's, case by case.
    @Test func theWebPagesWords() throws {
        let page = try #require(v["page"])
        #expect(PageWords.dismiss == s(page["words"], "dismiss") && PageWords.dismissed == s(page["words"], "dismissed") && PageWords.picked == s(page["words"], "picked"))
        let cases = try #require(page["cases"]?.arrayValue)
        #expect(cases.count >= 9)
        for c in cases {
            let row = try #require(c["json"])
            let id = row["id"]?.intValue ?? 0
            let card = PageWords.planCard(lines: row["lines"]?.arrayValue ?? [], dismissedMs: row["dismissedMs"]?.intValue ?? 0, zone: utc)
            let want = c["lines"]?.arrayValue ?? []
            #expect(card.lines.count == want.count, "\(id)")
            for (a, b) in zip(card.lines, want) {
                #expect(Int64(a.n) == b["n"]?.intValue && a.text == s(b, "text") && a.result == s(b, "result"), "\(id): \(a)")
                #expect(a.glyph == s(b, "glyph") && a.tone == s(b, "tone") && a.word == s(b, "word") && a.picked == s(b, "picked") && a.note == s(b, "note")
                    && a.open == b["open"]?.boolValue, "\(id): \(a)")
            }
            #expect(card.glyph == s(c, "glyph") && card.tone == s(c, "tone") && card.todo == s(c, "todo"), "\(id): \(card)")
            #expect(card.dismiss == c["dismiss"]?.boolValue && card.dismissed == s(c, "dismissed") && card.dismissedAt == s(c, "dismissedAt"), "\(id): \(card)")
        }
    }

    /// A tile agent the workspace agent ended: the page card's words (its
    /// `agentCard`), where xbind's directory says only that it ended.
    @Test func endedByTheAgent() throws {
        let cases = try #require(v["page"]?["agents"]?.arrayValue)
        #expect(cases.count >= 4)
        for c in cases {
            let a = try #require(PageCards.agents(["agents": .array([c["json"] ?? .null])]).first)
            if let w = PageWords.endedByAgent(a, zone: utc) {
                #expect(w.glyph == s(c, "glyph") && w.word == s(c, "word") && w.tone == s(c, "tone"), "\(a.session): \(w)")
            } else {
                #expect(!s(c, "word").hasPrefix("ended by your agent"), "\(a.session): the page says \(s(c, "word"))")
            }
        }
        #expect(PageCards.agents(["agents": [["id": 1, "status": "starting"], ["session": "ts-1", "endedBy": "agent", "endedMs": 5, "status": "ended"]]])
            == [PageAgent(session: "ts-1", status: "ended", endedBy: "agent", endedMs: 5)])
    }

    /// xbind's change set in the backend's shape (ws_tools_plan.go
    /// wsPlanLines): the same card from either reading.
    @Test func xbindsItemsAsLines() throws {
        let cs = try #require(AdminChangeSet(json: [
            "id": "cs_a", "state": "partial", "plan": true, "session": "h9", "title": "Two tiles",
            "items": [
                ["n": 1, "kind": "tile.create", "line": "Create the tile apps/a", "result": "applied"],
                ["n": 2, "kind": "tile.create", "line": "Create the tile apps/b", "result": "failed", "error": "apps/b exists already"],
                ["n": 3, "kind": "binding.set", "line": "Bind apps/c", "result": "skipped", "picked": true],
                ["n": 4, "kind": "binding.set", "line": "Bind apps/d", "result": "waiting", "wait": ["tile": "apps/dice", "service": "mcp"]],
                ["n": 5, "kind": "slot.bind", "line": "Bind the slot", "result": "waiting", "wait": ["on": "slot", "component": "apps/bot", "slot": "crm"]],
                ["n": 8, "kind": "binding.set", "line": "Bind apps/bot's leads to apps/leads", "result": "waiting",
                 "wait": ["on": "both", "component": "apps/bot", "slot": "leads", "tile": "apps/leads", "service": "leads"]],
                ["n": 9, "kind": "binding.set", "line": "Bind apps/bot's x to apps/x", "result": "waiting", "wait": ["on": "later", "tile": "apps/x", "service": "x"]],
                ["n": 6, "kind": "grant.add", "line": "Give X read", "blocked": "above the ceiling"],
                ["n": 7, "kind": "grant.add", "line": "", "needsAdmin": true],
            ],
        ]))
        #expect(cs.session == "h9")
        let lines = PageWords.lines(of: cs)
        #expect(lines[1] == ["n": 2, "kind": "tile.create", "line": "Create the tile apps/b", "result": "failed", "error": "apps/b exists already"])
        #expect(lines[2]["picked"] == true && lines[3]["waits"]?.stringValue == "apps/dice to provide mcp" && lines[4]["waits"]?.stringValue == "apps/bot to declare its crm slot")
        // a both-ends wait (D336) in the backend's words (wsWaitsFor); an `on` this app doesn't know, as what it waits for
        #expect(lines[5]["waits"]?.stringValue == "apps/bot to declare its leads slot and apps/leads to provide leads" && lines[6]["waits"]?.stringValue == "apps/x to provide x")
        #expect(lines[7]["blocked"] == true && lines[8]["needsAdmin"] == true)
        let card = PageWords.planCard(lines: lines, dismissedMs: 0, zone: utc)
        #expect(card.dismiss && card.tone == "bad" && card.glyph == "error" && card.todo == PageWords.todo)
        #expect(card.lines.map(\.word) == ["applied", "failed", "skipped", "waits for apps/dice to provide mcp", "waits for apps/bot to declare its crm slot",
                                            "waits for apps/bot to declare its leads slot and apps/leads to provide leads", "waits for apps/x to provide x", "can’t be applied", "needs an admin"])
        #expect(card.lines[1].note == "apps/b exists already" && card.lines[2].picked == PageWords.picked && card.lines[8].text == "grant.add")
        // dismissed: the record stays, the mark goes
        let quiet = PageWords.planCard(lines: lines, dismissedMs: 1_763_288_100_000, zone: utc)
        #expect(!quiet.dismiss && quiet.todo.isEmpty && quiet.tone.isEmpty && quiet.dismissed == "Dismissed" && quiet.dismissedAt == "10:15" && quiet.lines == card.lines)
    }

    @Test func readings() throws {
        let sessions = PageCards.sessions(["sessions": [
            ["id": 1, "main": true, "handle": "h1"], ["id": 4, "handle": "h4", "archivedAt": 1_700_000_000_000], ["id": 2, "handle": "h2"],
            ["id": 0, "handle": "bad"], ["handle": "none"],
        ]])
        #expect(sessions == [PageSession(id: 1, handle: "h1"), PageSession(id: 4, handle: "h4", archived: true), PageSession(id: 2, handle: "h2")])
        // the conversation xbind recorded first, then the open ones, the archived last
        #expect(PageCards.lookOrder(sessions, handle: "h2") == [2, 1, 4])
        #expect(PageCards.lookOrder(sessions, handle: "h4") == [4, 1, 2])
        #expect(PageCards.lookOrder(sessions, handle: "") == [1, 2, 4])
        #expect(PageCards.lookOrder(sessions, handle: "gone") == [1, 2, 4])
        let many = (1...40).map { PageSession(id: $0, handle: "h\($0)") }
        #expect(PageCards.lookOrder(many, handle: "h40").count == PageCards.maxReads && PageCards.lookOrder(many, handle: "h40").first == 40)
        let cards = PageCards.cards(["requests": [
            ["id": 7, "kind": "changeset", "ref": "0123456789abcdef01234567", "state": "partial", "dismissedMs": 1_763_288_100_000],
            ["id": 8, "kind": "end", "ref": "89abcdef0123456789abcdef", "state": "used", "result": "Approved — ended: …"],
            ["id": 9, "kind": "session", "ref": "", "state": "pending"], ["kind": "call", "ref": "x"],
        ]], conversation: 3)
        #expect(cards == [PageCard(id: 7, conversation: 3, kind: "changeset", ref: "0123456789abcdef01234567", state: "partial", dismissedMs: 1_763_288_100_000),
                          PageCard(id: 8, conversation: 3, kind: "end", ref: "89abcdef0123456789abcdef", state: "used", result: "Approved — ended: …")])
    }

    /// The backend's routes, under the holder's own API; nothing for a path
    /// that isn't one, a row without ids.
    @Test func routes() {
        #expect(PageRoute.sessions(holder: "xbin/wsagent")?.path == "/api/xbin/wsagent/ws/sessions")
        #expect(PageRoute.cards(holder: "xbin/wsagent", conversation: 3)?.path == "/api/xbin/wsagent/ws/sessions/3/cards")
        let d = PageRoute.dismiss(holder: "xbin/wsagent", PageCard(id: 7, conversation: 3))
        #expect(d?.method == "POST" && d?.path == "/api/xbin/wsagent/ws/sessions/3/requests/7/dismiss")
        for bad in ["", "/", "xbin/../admin", "xbin//x", "xbin/./x", "a b", "xbin/wsagent?x=1", "é"] {
            #expect(PageRoute.sessions(holder: bad) == nil, "\(bad)")
        }
        #expect(PageRoute.cards(holder: "xbin/wsagent", conversation: 0) == nil)
        #expect(PageRoute.dismiss(holder: "xbin/wsagent", PageCard(id: 0, conversation: 3)) == nil)
        // a dismiss changes nothing of xbind's: no grant route
        #expect(!DelegateRoute.isGrant(method: "POST", path: d?.path ?? ""))
    }
}
