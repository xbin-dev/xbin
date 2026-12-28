import Foundation
import Testing
@testable import XbinTerm

/// D301: the app's note on a tile says what web/frame-agent-note.js says,
/// by the same rules — the cases of hack/ui-harness/passes/tileagentnote.js
/// (b)–(e), played on the store, and the rule's table.
@Suite struct TileAgentNoteTests {
    typealias Row = TileAgentNote.Row
    typealias Sum = TileAgentNote.Summary

    static let t0 = Date(timeIntervalSince1970: 1_800_000_000)
    static func at(_ s: TimeInterval) -> Date { t0.addingTimeInterval(s) }
    static func sum(_ status: String, pending: Int = 0, questions: Int = 0, signin: Bool = false, turn: Int? = nil) -> Sum {
        Sum(status: status, pending: pending, questions: questions, needsSignin: signin, turn: turn)
    }

    /// The rule, first that holds (D301 "The contract").
    @Test func theRule() {
        func st(_ status: String, p: Int = 0, q: Int = 0, signin: Bool = false, worked: Bool = false) -> AgentNoteState? {
            TileAgentNote.state(status: status, pending: p, questions: q, needsSignin: signin, worked: worked)
        }
        #expect(st("exited", p: 1, signin: true, worked: true) == nil)           // exited: nothing, whatever else
        #expect(st("running", signin: true) == .signin)                          // a sign-in first
        #expect(st("idle", p: 1, signin: true) == .signin)
        #expect(st("waiting_permission") == .answer)
        #expect(st("running", p: 1) == .answer && st("idle", q: 1) == .answer && st("error", q: 2, worked: true) == .answer)
        #expect(st("running") == .working && st("starting") == .working && st("cancelling") == .working)
        #expect(st("error", worked: true) == .error && st("error") == nil)        // failed only after it worked
        #expect(st("idle", worked: true) == .finished && st("idle") == nil)       // finished only after it worked
        #expect(st("") == nil && st("future", worked: true) == nil)

        // The badge's reading of a list row (no history): working or waiting now.
        #expect(TileAgentNote.state(of: TermDirectoryEntry(id: "a", cwd: "t", kind: .agent, status: "cancelling")) == .working)
        #expect(TileAgentNote.state(of: TermDirectoryEntry(id: "a", cwd: "t", kind: .agent, status: "idle")) == nil)
        #expect(TileAgentNote.state(of: TermDirectoryEntry(id: "s", cwd: "t", kind: .shell, status: "running")) == nil)
    }

    /// The words, the web's word for word; the order across sessions.
    @Test func wordsAndOrder() {
        let w = AgentNoteState.allCases.map(\.words)
        #expect(w.map(\.word) == ["needs you to sign in", "needs your answer", "failed", "is working on this tile", "finished"])
        #expect(w.map(\.short) == ["sign in", "needs you", "failed", "working", "finished"])
        #expect(w.map(\.button) == ["Sign in", "Answer", "Open", "Open", "Open"])
        #expect(w.map(\.verb) == ["Sign in to", "Answer", "Open", "Open", "Open"])
        #expect(w.map(\.tone) == [.warn, .warn, .danger, .work, .ok])
        #expect(AgentNoteState.allCases.map(\.rank) == [4, 4, 3, 2, 1])
        #expect(TileAgentNote.originWords == "started by your workspace agent")
        #expect(TileAgentNote.name(provider: "claude", catalog: ["claude": "Claude Code"]) == "Claude Code")
        #expect(TileAgentNote.name(provider: "fake", catalog: [:]) == "fake")
        #expect(TileAgentNote.name(provider: "", catalog: [:]) == "A coding agent")
        #expect(TileAgentNote.listPath(tile: "apps/note tile") == "/api/xbin/term/sessions?cwd=apps%2Fnote%20tile&several=1&compact=1")
    }

    /// The compact listing as xbind writes it (internal/server/termsessions.go).
    @Test func decodesTheCompactListing() throws {
        let json = #"""
        [{"id":"a1","cwd":"apps/x","kind":"agent","provider":"claude","mode":"default","status":"running","origin":"agent",
          "pending":0,"questions":0,"asks":false,"turn":2,"last":"Writing main.go"},
         {"id":"s1","cwd":"apps/x","kind":"shell","provider":"","mode":"","status":"","origin":""},
         {"id":"a2","cwd":"apps/x","kind":"agent","provider":"codex","status":"idle","needsSignin":true,"turn":"x","pending":"2"},
         {"cwd":"no id"}]
        """#
        let rows = try #require(TileAgentNote.decode(Data(json.utf8)))
        #expect(rows.map(\.id) == ["a1", "s1", "a2"])
        var first = Row(id: "a1", provider: "claude", origin: "agent", status: "running", turn: 2, last: "Writing main.go")
        first.on = SessionTiles("apps/x")
        #expect(rows[0] == first)
        #expect(rows[1].kind == "shell")
        #expect(rows[2].needsSignin && rows[2].turn == nil && rows[2].pending == 0 && rows[2].last == nil) // wrong types: absent
        #expect(TileAgentNote.decode(Data("{}".utf8)) == nil && TileAgentNote.decode(Data("[]".utf8)) == [])
    }

    /// (b) a session that starts and idles says nothing; a turn says it
    /// works, with who started it and its last line; shells never count.
    @Test func aTurnSaysItWorks() throws {
        var s = TileAgentNoteStore()
        s.apply(listing: [Row(id: "a1", provider: "fake", origin: "agent", status: "starting", turn: 0),
                          Row(id: "sh", kind: "shell")], asked: Self.at(0), now: Self.at(0))
        #expect(s.sessions.map(\.id) == ["a1"])
        #expect(s.shown()?.state == .working)                                   // starting is working…
        s.status("a1", Self.sum("idle", turn: 0), at: Self.at(1))
        #expect(s.shown() == nil)                                               // …but alone it isn't "worked"
        #expect(!s.polls)
        s.status("a1", Self.sum("running", turn: 1), at: Self.at(2))
        s.apply(listing: [Row(id: "a1", provider: "fake", origin: "agent", status: "running", turn: 1, last: "stalling")],
                asked: Self.at(2.5), now: Self.at(3))
        let v = try #require(s.shown())
        #expect(v.state == .working && v.count == 1 && v.session.last == "stalling" && v.session.startedByAgent)
        #expect(s.polls)
    }

    /// (c) × hides it in that state; a new state shows again; "finished"
    /// leaves after a minute, or when opened.
    @Test func dismissFinishExpire() throws {
        var s = TileAgentNoteStore()
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 0)], asked: Self.at(0), now: Self.at(0))
        s.status("a1", Self.sum("running", turn: 1), at: Self.at(1))
        s.dismiss("a1")
        #expect(s.shown() == nil && !s.polls)                                   // dismissed: its line isn't asked for
        s.status("a1", Self.sum("cancelling", turn: 1), at: Self.at(2))
        #expect(s.shown() == nil)                                               // still working: still hidden
        s.status("a1", Self.sum("idle", turn: 1), at: Self.at(3))
        #expect(s.shown()?.state == .finished)                                  // a new state shows again
        #expect(s.nextExpiry == Self.at(63))
        s.expire(now: Self.at(62))
        #expect(s.shown()?.state == .finished)
        s.expire(now: Self.at(63))
        #expect(s.shown() == nil && s.nextExpiry == nil)
        // a new turn: working, then finished again — opened, it is seen
        s.status("a1", Self.sum("running", turn: 2), at: Self.at(70))
        s.status("a1", Self.sum("idle", turn: 2), at: Self.at(71))
        #expect(s.shown()?.state == .finished)
        s.opened("a1", now: Self.at(72))
        #expect(s.shown() == nil)
        // dismissed while finished: no expiry is due
        s.status("a1", Self.sum("running", turn: 3), at: Self.at(80))
        s.status("a1", Self.sum("idle", turn: 3), at: Self.at(81))
        s.dismiss("a1")
        #expect(s.shown() == nil && s.nextExpiry == nil)
    }

    /// (d) a permission: "needs your answer"; an agent screen that shows the
    /// session says it there (the note leaves it out) and sees it finish.
    @Test func answerAndSeen() throws {
        var s = TileAgentNoteStore()
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 1)], asked: Self.at(0), now: Self.at(0))
        s.status("a1", Self.sum("waiting_permission", pending: 1, turn: 2), at: Self.at(1))
        #expect(s.shown()?.state == .answer)
        #expect(s.shown(except: ["a1"]) == nil)
        s.status("a1", Self.sum("idle", turn: 2), at: Self.at(2))
        s.seen(["a1"], now: Self.at(2))
        #expect(s.shown() == nil)
        // a question alone counts too
        s.status("a1", Self.sum("running", questions: 1, turn: 3), at: Self.at(3))
        #expect(s.shown()?.state == .answer)
    }

    /// (e) two sessions: who needs the person first, then failed, then
    /// working, then finished — the listing's order within one; a sign-in.
    @Test func twoSessions() throws {
        var s = TileAgentNoteStore()
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 1), Row(id: "a2", status: "idle", turn: 1)],
                asked: Self.at(0), now: Self.at(0))
        s.status("a1", Self.sum("running", turn: 2), at: Self.at(1))
        s.status("a2", Self.sum("running", turn: 2), at: Self.at(1))
        #expect(s.shown()?.session.id == "a1" && s.shown()?.count == 2)          // same state: the listing's order
        s.status("a2", Self.sum("waiting_permission", pending: 1, turn: 2), at: Self.at(2))
        #expect(s.shown()?.session.id == "a2" && s.shown()?.state == .answer && s.shown()?.count == 2)
        s.status("a2", Self.sum("error", turn: 2), at: Self.at(3))
        #expect(s.shown()?.session.id == "a2" && s.shown()?.state == .error)    // failed outranks working
        s.status("a1", Self.sum("running", signin: true, turn: 2), at: Self.at(4))
        #expect(s.shown()?.session.id == "a1" && s.shown()?.state == .signin)
        s.status("a1", Self.sum("running", turn: 2), at: Self.at(5))
        #expect(s.shown()?.state == .error)
        s.dismiss("a2")                                                          // failed stays until dismissed
        #expect(s.shown()?.session.id == "a1" && s.shown()?.state == .working && s.shown()?.count == 1)
        s.status("a1", Self.sum("idle", turn: 2), at: Self.at(6))
        #expect(s.shown()?.state == .finished)
        s.status("a2", Self.sum("running", turn: 3), at: Self.at(7))
        #expect(s.shown()?.session.id == "a2" && s.shown()?.state == .working)  // working outranks finished
    }

    /// What happened before the note looked says nothing: a session that
    /// finished, or failed, before it was first listed. A turn that moved
    /// since (its count) did work.
    @Test func historyBeforeTheNote() {
        var s = TileAgentNoteStore()
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 3), Row(id: "a2", status: "error", turn: 1)],
                asked: Self.at(0), now: Self.at(0))
        #expect(s.shown() == nil)
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 4), Row(id: "a2", status: "error", turn: 1)],
                asked: Self.at(5), now: Self.at(5))
        #expect(s.shown()?.session.id == "a1" && s.shown()?.state == .finished) // a turn ran between two listings
        // a session no listing has any more goes
        s.apply(listing: [Row(id: "a2", status: "error", turn: 1)], asked: Self.at(6), now: Self.at(6))
        #expect(s.sessions.map(\.id) == ["a2"] && s.shown() == nil)
    }

    /// The listing and the events race: a status newer than the listing's
    /// question keeps its word; a status that came before its session was
    /// listed lands with the listing; one a listing should have known and
    /// didn't is another person's and is ignored from then on.
    @Test func listingAndEventsRace() {
        var s = TileAgentNoteStore()
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 1)], asked: Self.at(0), now: Self.at(0))
        let asks = s.status("a1", Self.sum("running", turn: 2), at: Self.at(2))
        #expect(asks)
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 1, last: "old")], asked: Self.at(1), now: Self.at(3))
        #expect(s.sessions[0].status == "running" && s.sessions[0].last == "old") // the event's word, the listing's line
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 2)], asked: Self.at(4), now: Self.at(4))
        #expect(s.sessions[0].status == "idle" && s.shown()?.state == .finished)

        // a new session's status before any listing has it
        let early = s.status("a2", Self.sum("running", turn: 1), at: Self.at(10))
        #expect(early)
        #expect(s.sessions.count == 1)
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 2), Row(id: "a2", status: "starting", turn: 0)],
                asked: Self.at(9), now: Self.at(11))
        #expect(s.sessions.map(\.status) == ["idle", "running"])                 // the newer status won
        // another person's (an admin hears every session's status)
        let unknown = s.status("b1", Self.sum("running"), at: Self.at(20))
        #expect(unknown)
        s.apply(listing: [Row(id: "a1", status: "idle", turn: 2), Row(id: "a2", status: "running", turn: 1)],
                asked: Self.at(21), now: Self.at(21))
        let again = s.status("b1", Self.sum("running"), at: Self.at(22))
        #expect(!again)                                                          // ignored from now on
        #expect(s.sessions.count == 2)
    }
}
