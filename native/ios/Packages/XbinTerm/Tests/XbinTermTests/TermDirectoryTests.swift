import Foundation
import Testing
@testable import XbinTerm

@Suite struct TermDirectoryTests {
    /// Captured from a real xbind (GET /api/xbin/term/sessions, one shell open).
    static let captured = #"""
[{"id":"766d985801b967a2","cwd":"apps/welcome","net":"internet","label":"internet","scopes":[{"id":"internet","label":"internet","desc":"public internet through the egress relay (no LAN)"},{"id":"host","label":"host net","desc":"the host's own network stack — LAN and host services, no relay, no metering"},{"id":"none","label":"offline","desc":"no network at all (xbind unreachable)"}],"gpu":"none","api":true,"name":"","created":"2026-09-26T07:51:01Z","lastActive":"2026-09-26T07:51:01Z","clients":1,"envHeld":false,"kind":"shell","vm":false}]
"""#

    /// The sessions a row goes on from: who shows one of them shows this one.
    @Test func whatItGoesOnFrom() throws {
        let rows = TermDirectory.decode(Data(#"[{"id":"n","cwd":"a","kind":"agent","was":["o","p"]},{"id":"x","cwd":"a","was":3}]"#.utf8))
        #expect(rows.map(\.was) == [["o", "p"], []])
        #expect(rows[0].stands(for: "n") && rows[0].stands(for: "p") && !rows[0].stands(for: "q") && !rows[0].stands(for: ""))
    }

    @Test func decodesTheServersList() throws {
        let list = TermDirectory.decode(Data(Self.captured.utf8))
        #expect(list.count == 1)
        let s = try #require(list.first)
        #expect(s.cwd == "apps/welcome" && s.kind == .shell && s.net == "internet" && s.clients == 1)
        #expect(s.scopes.map(\.id) == ["internet", "host", "none"] && s.scopes[2].label == "offline")
        #expect(s.api && !s.vm && s.gpu == "none" && s.title == "shell")
        #expect(s.created == ISO8601DateFormatter().date(from: "2026-09-26T07:51:01Z"))
        #expect(!s.needsYou)
    }

    @Test func agentRowsAndTolerance() {
        let json = #"""
        [{"id":"a1","cwd":"apps/x","kind":"agent","provider":"claude","status":"waiting_permission","pending":2,"name":"fix bug",
          "lastActive":"2026-09-26T08:00:00Z","scopes":[{"id":"org"}]},
         {"id":"a2","cwd":"apps/x","kind":"agent","provider":"codex","status":"running","lastActive":"2026-09-26T09:00:00Z"},
         {"cwd":"no id"},
         {"id":"s1","cwd":"apps/x","kind":"shell","lastActive":"2026-09-26T07:00:00Z","api":"yes","clients":"3"},
         {"id":"s2","cwd":"apps/x","lastActive":"2026-09-26T10:00:00Z","future":{"x":1}}]
        """#
        let list = TermDirectory.decode(Data(json.utf8))
        #expect(list.map(\.id) == ["a1", "a2", "s1", "s2"])
        #expect(list[0].needsYou && list[0].title == "fix bug" && list[0].scopes == [TermScope(id: "org", label: "org")])
        #expect(list[1].isAgentBusy && !list[1].needsYou && list[1].title == "codex")
        #expect(list[2].api && list[2].clients == 0)                    // wrong types read as defaults
        #expect(TermDirectory.forTile(list, cwd: "apps/x").map(\.id) == ["s2", "s1", "a2", "a1"])
        #expect(TermDirectory.decode(Data("{}".utf8)).isEmpty)

        // Per tile, counted (Home's rows, a screen's cards; D128).
        var more = list
        more.append(TermDirectoryEntry(id: "a3", cwd: "apps/y", kind: .agent, status: "idle"))
        more.append(TermDirectoryEntry(id: "s3", cwd: "", kind: .shell))                       // no tile: not counted
        let by = TermDirectory.byTile(more)
        #expect(by["apps/x"] == TileSessions(shells: 2, agents: 2, needsYou: 1, busy: 1))
        #expect(by["apps/y"] == TileSessions(shells: 0, agents: 1) && by.count == 2)
        #expect(by["apps/x"]?.spoken == "2 terminals, 2 agents, waiting for you, 1 working" && by["apps/y"]?.spoken == "1 agent")
        #expect(by["apps/x"]?.total == 4 && TileSessions().isEmpty)
        // What the long-press list says of each.
        #expect(list.map(\.statusText) == ["waiting: 2 permissions", "working", "running", "running"])
        #expect(TermDirectoryEntry(id: "s", cwd: "a", clients: 1).statusText == "open")
        #expect(["idle", "", "error", "exited", "cancelling", "starting", "future"].map {
            TermDirectoryEntry(id: "a", cwd: "a", kind: .agent, status: $0).statusText
        } == ["idle", "idle", "error", "ended", "stopping", "starting", "future"])
    }

    /// The web Agent tab's guided sign-in runs a CLI's login in a shell
    /// session xbind marks with purpose "signin" (D178): it is no tab, badge
    /// or inbox row here either — the web's visibleRows drops it the same
    /// way. A name hides nothing (anyone who may rename could give one),
    /// and an agent session is never hidden.
    /// D255: a row says which home its session mounts — the person's own, or
    /// the tile's fresh home ("copy", D245's word, read as it) — and the
    /// app's words for it; an unknown mode, a malformed or absent `home`
    /// read as "says nothing".
    @Test func rowsCarryTheSessionsHome() {
        let json = #"""
        [{"id":"own","cwd":"apps/mine","kind":"shell","home":{"mode":"own","docs":"/docs/agent-signins.md"}},
         {"id":"fresh","cwd":"apps/theirs","kind":"agent","provider":"claude","status":"idle",
          "home":{"mode":"fresh","why":"apps/theirs isn't only yours — it belongs to bob","ask":true,"trust":{"tile":"apps/theirs","basis":"tb2_1","allowed":true},"docs":"/docs/agent-signins.md"}},
         {"id":"kept","cwd":"apps/theirs","kind":"agent","status":"running","home":{"mode":"fresh","kept":true}},
         {"id":"copy","cwd":"apps/theirs","kind":"shell","home":{"mode":"copy"}},
         {"id":"old","cwd":"apps/x","kind":"shell"},
         {"id":"odd","cwd":"apps/x","kind":"shell","home":{"mode":"shared"}},
         {"id":"bad","cwd":"apps/x","kind":"shell","home":"fresh"}]
        """#
        let list = TermDirectory.decode(Data(json.utf8))
        let by = Dictionary(uniqueKeysWithValues: list.map { ($0.id, $0) })
        #expect(list.count == 7)
        #expect(by["own"]?.home == "own" && by["own"]?.homeIsFresh == false)
        #expect(by["fresh"]?.home == "fresh" && by["fresh"]?.homeIsFresh == true)
        #expect(by["kept"]?.homeIsFresh == true)
        #expect(by["copy"]?.home == "fresh" && by["copy"]?.homeIsFresh == true)
        #expect(by["old"]?.home == "" && by["odd"]?.home == "" && by["bad"]?.home == "")
        // the second line: the status, and the fresh home where it is one — never for the person's own home;
        // an element each, or a sentence where only plain text fits
        #expect(by["own"]?.statusFacts == ["running"] && by["own"]?.statusLine == by["own"]?.statusText)
        #expect(by["fresh"]?.statusFacts == ["idle", "home: fresh here"] && by["fresh"]?.statusLine == "idle, home: fresh here")
        #expect(by["kept"]?.statusFacts == ["working", "home: fresh here"] && by["kept"]?.statusLine == "working, home: fresh here")
        #expect(by["old"]?.statusFacts == [by["old"]!.statusText] && by["old"]?.statusLine == by["old"]?.statusText)

        // the words, as every client says them
        #expect(SessionHomeWords.own == "home: yours")
        #expect(SessionHomeWords.freshShort == "home: fresh here")
        #expect(SessionHomeWords.line("own") == SessionHomeWords.own && SessionHomeWords.line("fresh") == SessionHomeWords.fresh && SessionHomeWords.line("x") == "")
        #expect(SessionHomeWords.freshMeans == "Nothing from your home is visible to this tile")
        // trust is decided on the web: the app says where, and what it means — two things
        #expect(SessionHomeWords.trustOnWeb.contains("on the web"))
        #expect(SessionHomeWords.trustOnWeb.contains("your saved sign-in is used here"))
        #expect(SessionHomeWords.trustOnWeb.contains("this tile's code can read and change your home"))
        #expect(!SessionHomeWords.trustOnWeb.lowercased().contains("copy it over") && !SessionHomeWords.trustOnWeb.lowercased().contains("merge"))
    }

    @Test func guidedSigninSessionsAreNotListed() {
        let json = #"""
        [{"id":"s1","cwd":"apps/x","kind":"shell","name":"build"},
         {"id":"g1","cwd":"apps/x","kind":"shell","name":"xbin:sign-in","purpose":"signin","clients":1},
         {"id":"a1","cwd":"apps/x","kind":"agent","provider":"claude","status":"error"},
         {"id":"a2","cwd":"apps/x","kind":"agent","provider":"claude","purpose":"signin"},
         {"id":"s2","cwd":"apps/x","kind":"shell","name":"xbin:sign-in"}]
        """#
        let list = TermDirectory.decode(Data(json.utf8))
        #expect(TermDirectory.signinPurpose == "signin")
        #expect(list.map(\.id) == ["s1", "a1", "a2", "s2"])             // a shell with the purpose only
        #expect(list.first { $0.id == "a2" }?.purpose == "signin")
        #expect(TermDirectory.byTile(list)["apps/x"] == TileSessions(shells: 2, agents: 2))
        #expect(TermDirectory.forTile(list, cwd: "apps/x").map(\.id).contains("g1") == false)
    }

    /// A session waiting only on a question (an elicitation) needs the user
    /// too: the server's row carries `questions` (internal/term/sessions.go).
    @Test func questionsCountAsNeedingYou() throws {
        let json = #"""
        [{"id":"q1","cwd":"apps/x","kind":"agent","provider":"claude","status":"running","pending":0,"questions":1},
         {"id":"q2","cwd":"apps/x","kind":"agent","provider":"claude","status":"idle","questions":"2"},
         {"id":"p1","cwd":"apps/x","kind":"agent","status":"running","pending":2,"questions":1},
         {"id":"s1","cwd":"apps/x","kind":"shell","questions":4}]
        """#
        let list = TermDirectory.decode(Data(json.utf8))
        #expect(list.map(\.questions) == [1, 0, 1, 4])
        #expect(list[0].needsYou && list[0].waitingFor == "waiting: 1 question")
        #expect(!list[1].needsYou && list[1].waitingFor == "")          // a string isn't a count
        #expect(list[2].needsYou && list[2].waitingFor == "waiting: 2 permissions, 1 question")
        #expect(!list[3].needsYou)                                      // shells never wait on the user
        let waiting = TermDirectoryEntry(id: "w", cwd: "a", kind: .agent, status: "waiting_permission")
        #expect(waiting.needsYou && waiting.waitingFor == "waiting for you")
        #expect(TermDirectoryEntry(id: "q", cwd: "a", kind: .agent, questions: 3).waitingFor == "waiting: 3 questions")
    }

    /// A session the person's workspace agent started that waits for their
    /// sign-in (D267: xbind's `needsSignin`) waits on them — the inbox, the
    /// badges — and only one their agent started does; a status event says
    /// it each time (absent: no longer).
    @Test func signedOutAgentSessionsWaitForTheirPerson() throws {
        let json = #"""
        [{"id":"a1","cwd":"apps/crm","kind":"agent","provider":"claude","status":"idle","origin":"agent","needsSignin":true},
         {"id":"a2","cwd":"apps/crm","kind":"agent","provider":"claude","status":"idle","needsSignin":true},
         {"id":"a3","cwd":"apps/crm","kind":"agent","provider":"claude","status":"idle","origin":"agent","needsSignin":"yes"}]
        """#
        let list = TermDirectory.decode(Data(json.utf8))
        #expect(list[0].waitsForSignin && list[0].needsYou && list[0].waitingFor == "needs you to sign in" && list[0].statusText == "needs you to sign in")
        #expect(list[1].needsSignin && !list[1].waitsForSignin && !list[1].needsYou, "a person's own session shows them the card: not a row")
        #expect(!list[2].needsSignin, "only a boolean says it")
        let signedIn = try #require(TermDirectory.apply(statusOf: "a1", status: "running", pending: 0, questions: 0, needsSignin: false, to: list))
        #expect(!signedIn[0].needsYou && signedIn[0].status == "running")
        let again = try #require(TermDirectory.apply(statusOf: "a1", status: "idle", pending: 0, questions: 0, needsSignin: true, to: signedIn))
        #expect(again[0].needsYou && TermDirectory.change(from: signedIn[0], to: again[0]) == .needsYou)
        #expect(list[0].applying(status: "idle", pending: nil, questions: nil).waitsForSignin, "a caller that doesn't say keeps it")
    }

    /// `/ws/events` `term` `status` events update a row in place (the inbox
    /// follows them without re-listing); an unknown id means re-list.
    @Test func statusEventsApplyInPlace() throws {
        let list = [TermDirectoryEntry(id: "a", cwd: "apps/x", kind: .agent, status: "running"),
                    TermDirectoryEntry(id: "s", cwd: "apps/x")]
        let asked = try #require(TermDirectory.apply(statusOf: "a", status: "waiting_permission", pending: 0, questions: 1, to: list))
        #expect(asked[0].needsYou && asked[0].questions == 1 && asked[0].status == "waiting_permission")
        #expect(asked[1] == list[1])
        let answered = try #require(TermDirectory.apply(statusOf: "a", status: "running", pending: 0, questions: 0, to: asked))
        #expect(!answered[0].needsYou && answered[0].isAgentBusy)
        // Fields the event leaves out stay as they were; counts never go negative.
        let partial = try #require(TermDirectory.apply(statusOf: "a", status: nil, pending: -3, questions: nil, to: asked))
        #expect(partial[0].status == "waiting_permission" && partial[0].pending == 0 && partial[0].questions == 1)
        // No status drops a row (the web shell's rule): a failed prompt
        // (`error`) leaves the session alive and listed — it stays in the
        // Agents list and the tile's pickers with its status — and an ended
        // one is re-listed by the `close` that follows.
        let failed = try #require(TermDirectory.apply(statusOf: "a", status: "error", pending: nil, questions: nil, to: list))
        #expect(failed.map(\.id) == ["a", "s"] && failed[0].status == "error" && !failed[0].isAgentBusy)
        #expect(TermDirectory.forTile(failed, cwd: "apps/x").map(\.id) == ["s", "a"])
        let recovered = try #require(TermDirectory.apply(statusOf: "a", status: "running", pending: 0, questions: 0, to: failed))
        #expect(recovered[0].status == "running" && recovered[0].isAgentBusy)
        let exited = try #require(TermDirectory.apply(statusOf: "a", status: "exited", pending: nil, questions: nil, to: list))
        #expect(exited.map(\.id) == ["a", "s"] && exited[0].status == "exited")
        #expect(TermDirectory.apply(statusOf: "zz", status: "idle", pending: 0, questions: 0, to: list) == nil)
    }

    @Test func statusChangesWorthATap() {
        func agent(_ st: String, pending: Int = 0, questions: Int = 0) -> TermDirectoryEntry {
            TermDirectoryEntry(id: "a", cwd: "x", kind: .agent, status: st, pending: pending, questions: questions)
        }
        #expect(TermDirectory.change(from: agent("running"), to: agent("idle")) == .settled)
        #expect(TermDirectory.change(from: agent("cancelling"), to: agent("idle")) == .settled)
        #expect(TermDirectory.change(from: agent("waiting_permission"), to: agent("idle")) == .settled)
        #expect(TermDirectory.change(from: agent("running"), to: agent("waiting_permission", pending: 1)) == .needsYou)
        #expect(TermDirectory.change(from: agent("running"), to: agent("running", questions: 1)) == .needsYou)
        #expect(TermDirectory.change(from: agent("running"), to: agent("error")) == .failed)
        #expect(TermDirectory.change(from: agent("idle"), to: agent("idle")) == nil)
        #expect(TermDirectory.change(from: agent("starting"), to: agent("idle")) == nil)   // a new session is ready: no turn ran
        #expect(TermDirectory.change(from: agent("idle"), to: agent("running")) == nil)
        #expect(TermDirectory.change(from: agent("waiting_permission", pending: 1), to: agent("waiting_permission", pending: 2)) == nil)
        #expect(TermDirectory.change(from: nil, to: agent("idle")) == nil)
        let shell = TermDirectoryEntry(id: "s", cwd: "x")
        #expect(TermDirectory.change(from: shell, to: shell) == nil)
    }

    @Test func paths() throws {
        #expect(TermDirectory.listPath() == "/api/xbin/term/sessions")
        #expect(TermDirectory.listPath(cwd: "apps/a b") == "/api/xbin/term/sessions?cwd=apps%2Fa%20b")
        #expect(TermDirectory.sessionPath("x/y") == "/api/xbin/term/sessions/x%2Fy")
        let body = try JSONSerialization.jsonObject(with: TermDirectory.renameBody("  build  ")) as? [String: String]
        #expect(body == ["name": "build"])
    }

    @Test func pickers() {
        let info = TermSessionInfo(id: "s", net: "internet", label: "internet",
                                   scopes: [TermScope(id: "internet", label: "internet"), TermScope(id: "none", label: "offline")],
                                   netNote: "", baseOutdated: false, vm: false, echoAck: true)
        #expect(TermNetChoice.choices(info).map(\.current) == [true, false])
        #expect(TermNetChoice.choices(nil).isEmpty)
        let off = TermVMChoice(env: TermEnvState(vm: TermVMStatus(available: false, reason: "no qemu")), session: info)
        #expect(!off.available && off.note == "no qemu")
        let emu = TermVMChoice(env: TermEnvState(vm: TermVMStatus(available: true, emulated: true)), session: info)
        #expect(emu.available && emu.note.contains("Emulated"))
        var host = info
        host.net = "host"
        #expect(!TermVMChoice(env: TermEnvState(vm: TermVMStatus(available: true)), session: host).available)
    }
}
