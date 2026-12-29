import Foundation
import Testing
@testable import XbinAgent

/// A session opened again (docs/protocol/agents.md §A session opened again):
/// the restart that waits for the turn's end, the session that takes the
/// old one's place, and the reader's place in it.
@Suite struct RestartTests {
    static let row = #"{"id":"n","kind":"agent","cwd":"apps/a","tiles":["apps/a","apps/b"],"was":["o","p"],"restart":{"at":5,"tiles":["apps/a","apps/b","apps/c"],"signin":{"use":"si_1","name":"Work"}}}"#

    @Test func whatWaitsIsRead() throws {
        let want = RestartWait(at: 5, tiles: ["apps/a", "apps/b", "apps/c"], signin: .init(use: "si_1", name: "Work"))
        let s = try #require(SessionInfo(json: j(Self.row)))
        #expect(s.restart == want && s.was == ["o", "p"])
        #expect(SessionInfo(json: j(#"{"id":"n"}"#))?.restart == nil)
        let page = PageState(json: j(#"{"status":{"status":"running"},"restart":{"at":5,"signin":{"use":"home"}}}"#))
        #expect(page.restart == RestartWait(at: 5, signin: .init(use: "home")))
        let t = AgentTranscript(seed: page, events: [ev(3, "thought.delta", j(#"{"text":"hm"}"#)), ev(4, "restart", j(#"{"waits":{"at":9,"tiles":["a","b"]}}"#))])
        #expect(t.state.restart == RestartWait(at: 9, tiles: ["a", "b"]) && t.items.count == 1, "state, no row")
        guard case .thought(let th)? = t.items.first else { Issue.record("thought"); return }
        #expect(!th.done, "it ends no thought")
        #expect(AgentTranscript(seed: page, events: [ev(4, "restart", j("{}"))]).state.restart == nil, "taken back")
        var w = AgentWindow()
        w.open(tail: EventsPage(json: j(#"{"events":[],"hasOlder":false,"next":4,"state":{"status":{"status":"running"},"restart":{"at":5,"tiles":["a","b"]}}}"#))!)
        #expect(w.state.restart?.tiles == ["a", "b"])
    }

    @Test func theLineThatGoesOnFromAnEarlierConversation() {
        let t = AgentTranscript(events: [ev(1, "notice", j(#"{"text":"Goes on from the earlier conversation.","from":"old1"}"#)), ev(2, "notice", j(#"{"text":"x"}"#))])
        let from = t.items.map { if case .notice(let n) = $0 { return n.from }; return "?" }
        #expect(from == ["old1", ""])
    }

    @Test func asksTakesBackAndIsRefused() async throws {
        let t = FakeTransport { r in
            switch (r.method, r.path) {
            case ("POST", "/api/xbin/term/sessions/o/restart"):
                return HTTPResponse(status: 202, body: Data(#"{"session":{"id":"o"},"waits":true}"#.utf8))
            case ("DELETE", "/api/xbin/term/sessions/o/restart"): return ok(#"{"ok":true}"#)
            case ("GET", "/api/xbin/term/sessions/o"): return HTTPResponse(status: 404, body: Data(#"{"error":"no such session","to":"n"}"#.utf8))
            default: return HTTPResponse(status: 409, body: Data(#"{"error":"which home?","needsHome":{"tile":"apps/b"}}"#.utf8))
            }
        }
        let c = AgentClient(transport: t)
        let r = try await c.restart("o", RestartOptions(signin: "si_1", tiles: ["a", "b"], whenIdle: true, homeAsk: true))
        #expect(r.waits && !r.resumed && r.session.id == "o")
        #expect(t.requests[0].json == j(#"{"signin":"si_1","tiles":["a","b"],"when":"idle","home":"ask"}"#))
        #expect(RestartOptions(tiles: ["a", "b"]).body == j(#"{"tiles":["a","b"]}"#), "at once: as before")
        try await c.cancelRestart("o")
        #expect(t.requests[1].method == "DELETE")
        var kept = RestartOptions(net: "set:x", api: false)
        kept.deployment = "dev"
        _ = try await c.restart("o", kept)
        #expect(t.requests[2].q("deployment") == "dev" && t.requests[2].json == j(#"{"net":"set:x","api":false}"#))
        await #expect { _ = try await c.session("o") } throws: { ($0 as? AgentAPIError)?.to == "n" }
        await #expect { _ = try await c.restart("x") } throws: { ($0 as? AgentAPIError)?.needsHome == true }
    }

    /// What it held goes with it: shown until the next one says what it has.
    @Test func whatItHeldIsHandedOver() {
        var s = AgentSessionState()
        func say(_ t: String, _ d: String) { s.absorb(ev(1, t, j(d))) }
        say("queue", #"{"items":[{"id":"q1","text":"then this"}]}"#)
        say("queue", #"{"items":[]}"#)
        say("status", #"{"status":"exited"}"#)
        say("restart", #"{"to":"n"}"#)
        #expect(s.handed.map(\.id) == ["q1"] && s.queue.isEmpty && s.goesOn)
        // …not what went in, was dropped, or was taken back while it works on
        for (after, then) in [(#"{"items":[],"sent":["q1"]}"#, #"{"status":"exited"}"#), (#"{"items":[],"dropped":1}"#, #"{"status":"exited"}"#),
                              (#"{"items":[],"returned":["q1"]}"#, #"{"status":"exited"}"#), (#"{"items":[]}"#, #"{"status":"running"}"#)] {
            s = AgentSessionState()
            say("queue", #"{"items":[{"id":"q1","text":"then this"}]}"#)
            say("queue", after)
            say("status", then)
            #expect(s.handed.isEmpty, "\(after)")
        }
        // it is over and nobody follows: only a restart that waited, or a name, makes it go on
        s = AgentSessionState()
        say("restart", #"{"waits":{"at":1}}"#)
        #expect(!s.goesOn)
        say("status", #"{"status":"exited"}"#)
        #expect(s.goesOn, "what waited has begun")
        say("restart", "{}")
        #expect(!s.goesOn)
    }

    // MARK: the feed

    private func lines(_ e: [AgentEvent]) -> [Data] { e.map { $0.json.data + Data([0x0A]) } }

    /// A log served until it is gone; then 404 with the word `to` says.
    private func feed(_ log: Log, to: @escaping @Sendable () -> String = { "" }) -> (AgentSessionFeed, FakeTransport) {
        let t = FakeTransport { r in
            if log.gone { return HTTPResponse(status: 404, body: Data(#"{"error":"no such session","to":"\#(to())"}"#.utf8)) }
            return page(log.since(UInt64(r.q("since") ?? "0") ?? 0))
        }
        return (AgentSessionFeed(client: AgentClient(transport: t), sessionID: "o", sleep: { _ in }), t)
    }

    /// Its last word names the next: it goes on, and never ended.
    @Test func theLastWordNamesTheNext() async throws {
        let log = Log()
        let (f, t) = feed(log)
        log.add([ev(1, "message.delta", j(#"{"role":"user","text":"hi"}"#))])
        t.queueStream { _ in
            log.gone = true
            return self.lines([ev(1, "message.delta", j(#"{"role":"user","text":"hi"}"#)), ev(2, "status", j(#"{"status":"exited"}"#)), ev(3, "restart", j(#"{"to":"n"}"#))])
        }
        await f.run()
        #expect(await f.next == "n")
        #expect(await !f.ended)
        #expect(await f.followState == .goesOn("n"))
        #expect(await f.window.items.count == 1, "what was said stays")
        let asked = t.requests.count
        await f.catchUp()
        await f.reconnect()
        #expect(t.requests.count == asked, "it isn't read any more")
    }

    /// Away meanwhile (a phone in the background): the first read says it.
    @Test func aReadSaysTheNext() async throws {
        let log = Log()
        let (f, _) = feed(log, to: { "n2" })
        log.add([ev(1, "message.delta", j(#"{"role":"user","text":"hi"}"#))])
        await f.catchUp()
        log.gone = true
        await f.catchUp()
        #expect(await f.next == "n2")
        #expect(await !f.ended)
        // …also before anything of it was read (a link to the old one)
        let (g, _) = feed(log, to: { "n2" })
        await g.run()
        #expect(await g.next == "n2")
        #expect(await !g.ended)
    }

    /// Its agent is gone and a restart had waited, and the stream was cut before the name came: asked again until it is
    /// known; where none takes its place it has ended.
    @Test func whatWaitedHasBegun() async throws {
        for named in [true, false] {
            let log = Log()
            let (f, t) = feed(log)
            let evs = [ev(1, "restart", j(#"{"waits":{"at":1,"tiles":["a","b"]}}"#)), ev(2, "status", j(#"{"status":"exited"}"#))]
            log.add([evs[0]])
            t.queueStream { _ in log.gone = true; return self.lines(evs) }
            for i in 1...20 {
                t.queueStream { _ in
                    var gone = AgentAPIError(status: 404, message: "no such session")
                    if named, i == 3 { gone.to = "n" }
                    throw gone
                }
            }
            await f.run()
            #expect(t.requests.filter { $0.q("follow") == "1" }.count == (named ? 4 : 1 + AgentSessionFeed.nextAsked))
            #expect(await f.next == (named ? "n" : nil))
            #expect(await f.ended == !named)
            #expect(await f.followState == (named ? .goesOn("n") : .ended))
        }
    }

    /// A past session's log ends with that word as well: it is read all the same, and has ended.
    @Test func aPastSessionIsRead() async throws {
        let t = FakeTransport { _ in
            ok(#"{"meta":{"id":"o"},"events":[{"seq":1,"type":"message.delta","data":{"role":"user","text":"hi"}},{"seq":2,"type":"status","data":{"status":"exited"}},{"seq":3,"type":"restart","data":{"to":"n"}}],"hasOlder":false,"next":3}"#)
        }
        let f = AgentSessionFeed(client: AgentClient(transport: t), sessionID: "o", past: true, sleep: { _ in })
        await f.run()
        #expect(await f.ended)
        #expect(await f.next == nil)
        #expect(await f.window.items.count == 1)
    }

    /// Why none took its place, or what it ended with: nothing while it runs, or where another did.
    @Test func theLastWordOfOneThatEnded() async {
        for (row, want) in [(#"{"id":"o","status":"ended","endedBy":"exit","last":"It could not be opened again: x"}"#, "It could not be opened again: x"),
                            (#"{"id":"o","status":"ended","endedBy":"exit"}"#, nil), (#"{"id":"o","status":"ended","last":"x","to":"n"}"#, nil),
                            (#"{"id":"o","status":"running","last":"x"}"#, nil), (#"{"id":"p","status":"ended","last":"x"}"#, nil)] as [(String, String?)] {
            let t = FakeTransport { _ in ok("[\(row)]") }
            #expect(await AgentClient(transport: t).lastWord("o") == want, "\(row)")
            #expect(t.requests[0].q("compact") == "1" && t.requests[0].q("ids") == "o")
        }
    }

    /// The next one doesn't start: its log alone says why, a moment after the driver said that it is over.
    @Test func whyTheNextOneDidNotStart() async throws {
        let over = ev(2, "status", j(#"{"status":"exited","detail":"the agent process ended"}"#))
        for (said, want) in [([over, ev(3, "status", j(#"{"status":"exited","why":"it exited with status 1: no disk"}"#))], "it exited with status 1: no disk"), ([over], nil)] as [([AgentEvent], String?)] {
            let t = FakeTransport { _ in ok("[]") }
            t.queueStream { _ in self.lines([ev(1, "status", j(#"{"status":"starting"}"#))] + said) }
            #expect(await AgentClient(transport: t).whyNotStarted("n") == want)
            #expect(t.requests.count == 1 && t.requests[0].path == "/api/xbin/term/sessions/n/events" && t.requests[0].q("follow") == "1")
        }
        #expect(await AgentClient(transport: FakeTransport { _ in ok("[]") }).whyNotStarted("n") == nil, "gone already")
    }

    /// A session that ended without that has ended at once, as ever.
    @Test func anEndIsAnEnd() async throws {
        let log = Log()
        let (f, t) = feed(log)
        log.add([ev(1, "status", j(#"{"status":"idle"}"#))])
        t.queueStream { _ in log.gone = true; return self.lines([ev(1, "status", j(#"{"status":"idle"}"#)), ev(2, "status", j(#"{"status":"exited"}"#))]) }
        await f.run()
        #expect(await f.ended)
        #expect(await f.next == nil)
        #expect(t.requests.filter { $0.q("follow") == "1" }.count == 1)
    }

    // MARK: the reader's place

    private static func say(_ n: UInt64, _ role: String, _ text: String) -> AgentEvent {
        ev(n, "message.delta", ["role": .string(role), "text": .string(text), "messageId": .string("m\(n)")])
    }
    private static func call(_ n: UInt64, _ id: String) -> AgentEvent {
        ev(n, "tool.call", ["toolCallId": .string(id), "title": "ls", "kind": "execute", "status": "completed"])
    }

    @MainActor @Test func theRowsKeepTheirNames() throws {
        let old = [Self.say(1, "user", "one"), Self.call(2, "c1"), Self.say(3, "agent", "done"), ev(4, "turn.end", j(#"{"turn":1,"stopReason":"end_turn"}"#)),
                   Self.say(5, "user", "go on"), Self.say(6, "agent", "done"), Self.say(7, "user", "go on"), Self.say(8, "agent", "more")]
        // the next log: something first, the same conversation under other seqs, what came since
        let new = [Self.say(1, "agent", "now on 2 tiles"), Self.say(2, "user", "one"), Self.call(3, "c1"), Self.say(4, "agent", "done"), Self.say(5, "user", "go on"),
                   Self.say(6, "agent", "done"), Self.say(7, "user", "go on"), Self.say(8, "agent", "more"), Self.say(9, "user", "go on")]
        let rows = AgentRows()
        rows.apply(AgentWindow(events: old))
        let was = rows.rows
        rows.setOpen(was[1], true)
        let next = AgentWindow(events: new)
        rows.goOn(next)
        #expect(rows.rows.count == new.count)
        let kept = zip(rows.rows, [nil, was[0], was[1], was[2], was[4], was[5], was[6], was[7], nil] as [AgentRow?])
        for (r, o) in kept { if let o { #expect(r.id == o.id, "\(r.item)") } else { #expect(!was.contains { $0.id == r.id }, "a name of its own: \(r.id)") } }
        #expect(Set(rows.rows.map(\.id)).count == new.count, "each name once")
        #expect(rows.rows[2].isOpen, "what was opened stays open")
        #expect(zip(rows.shown, rows.rows).allSatisfy { $0 === $1 }, "and the list draws the new rows")
        // the list's names lead back to the new log's items
        #expect(rows.span([was[1].id, was[5].id].reversed())?.first == rows.rows[2].item.id)
        #expect(rows.span([was[1].id, was[5].id])?.last == rows.rows[5].item.id)
        #expect(rows.listID(rows.rows[2].item.id) == was[1].id && rows.listID(rows.rows[8].item.id) == rows.rows[8].id)
        // it goes on
        var later = next
        later.apply(events: [Self.say(10, "agent", "yes")])
        rows.apply(later)
        #expect(rows.rows[2].id == was[1].id && rows.rows.count == 10)
        // …another conversation starts over
        let other = AgentRows()
        other.apply(AgentWindow(events: old))
        other.goOn(next)
        other.setOpen(other.rows[2], true)
        other.startOver()
        other.apply(AgentWindow())
        other.apply(AgentWindow(events: new))
        #expect(other.rows.map(\.id) == other.rows.map(\.item.id) && !other.rows[2].isOpen)
        // …and once more
        rows.goOn(AgentWindow(events: new))
        #expect(rows.rows[2].id == was[1].id && rows.rows[2].isOpen)
        #expect(Set(rows.rows.map(\.id)).count == new.count)
    }

    /// The same conversation to the row: the list draws the new log's rows all the same, and nothing ends in between.
    @MainActor @Test func theNextLogIsDrawn() {
        let rows = AgentRows()
        rows.apply(AgentWindow(events: [Self.say(1, "user", "one"), Self.say(2, "agent", "two"), ev(3, "restart", j(#"{"waits":{"at":1}}"#)), ev(4, "status", j(#"{"status":"exited"}"#))]))
        #expect(!rows.ended, "another takes its place in a moment")
        let was = rows.shown.map(\.id)
        rows.goOn(AgentWindow(events: [Self.say(5, "user", "one"), Self.say(6, "agent", "two")]))
        #expect(rows.shown.map(\.id) == was && rows.shown.count == 2 && zip(rows.shown, rows.rows).allSatisfy { $0 === $1 })
    }

    /// The reader is up in the conversation: the next log's tail may not reach down to what they see.
    @MainActor @Test func whatTheReaderSeesIsLookedFor() {
        let old = (1...9).map { Self.say(UInt64($0), $0 % 2 == 0 ? "agent" : "user", "line \($0)") }
        let rows = AgentRows()
        rows.apply(AgentWindow(events: old))
        let sees = rows.rows[1...2].map(\.id)
        #expect(!rows.finds(sees, in: AgentWindow(events: old.suffix(4).map { $0 })))
        #expect(rows.finds(sees, in: AgentWindow(events: old.suffix(8).map { $0 })))
        #expect(!rows.finds(sees, in: AgentWindow(events: [ev(1, "notice", j(#"{"text":"starts anew","from":"o"}"#))])), "an agent that lost it replays nothing")
    }
}
