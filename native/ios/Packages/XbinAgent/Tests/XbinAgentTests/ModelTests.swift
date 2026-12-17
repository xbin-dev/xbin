import Foundation
import Testing
@testable import XbinAgent

@Suite struct ModelTests {
    @Test func providers() throws {
        let ps = try #require(fixture("basic")["providers"]?.list(AgentProvider.self))
        #expect(ps.map(\.id).prefix(4) == ["claude", "codex", "gemini", "opencode"])
        #expect(ps[0].modes.last?.explicit == true && ps[0].defaultMode == "default" && ps[0].login == "claude /login")
        #expect(ps.contains { $0.id == "fake" })
    }

    /// D230, D340: a session's button signs in on the tile, and says so; a
    /// sign-in for every tile is saved in the app's Settings → Sign-ins.
    @Test func signInWordsSayTheTruth() {
        #expect(AgentSignInWords.tileOnly.contains("on this tile") && AgentSignInWords.tileOnly.contains("Settings → Sign-ins"))
        #expect(AgentSignInWords.needed("Claude Code") == "Needs your Claude Code sign-in — set it up in Settings → Sign-ins.")
        #expect(AgentSignInWords.needed("") == "Needs your sign-in to the coding agent — set it up in Settings → Sign-ins.")
        // D255: on the tile's fresh home the banner says where a login goes (the web's homeLoginNote, word for word)
        #expect(AgentSignInWords.freshHome == "This session has this tile's fresh home: signing in here stores the login in it, where this tile's code can read it.")
    }

    /// D255: a session row's home — "copy" (D245's word) reads as fresh; absent from an older xbind.
    @Test func sessionHome() {
        func row(_ home: String) -> SessionInfo? { SessionInfo(json: j(#"{"id":"a1","cwd":"apps/x","kind":"agent"\#(home)}"#)) }
        #expect(row(#","home":{"mode":"fresh","ask":false}"#)?.homeIsFresh == true)
        #expect(row(#","home":{"mode":"copy"}"#)?.home == "fresh")
        #expect(row(#","home":{"mode":"own"}"#)?.homeIsFresh == false)
        #expect(row("")?.home == "")
    }

    @Test func sessionAndSnapshot() throws {
        let f = try fixture("permissions")
        let s = try #require(f["session"].flatMap(SessionInfo.init(json:)))
        #expect(s.isAgent && s.provider == "fake" && s.status == .starting && s.cwd == "apps/x" && s.api)
        #expect(s.scopes.map(\.id) == ["internet", "host", "none"])
        #expect(s.createdDate != nil)
        let snap = try #require(f["snapshot"].flatMap(SessionSnapshot.init(json:)))
        #expect(snap.session.status == .waitingPermission && snap.session.pending == 1)
        #expect(snap.permissions.map(\.pid) == ["p1"])
        #expect(snap.permissions[0].request.rule == PermissionRule(kind: "execute", title: "run ls", scoped: true))
        let hs = try #require(f["historyList"]?.list(HistoryEntry.self))
        #expect(hs.count == 1 && hs[0].loadable && hs[0].turns == 4 && hs[0].preview == "perm one" && hs[0].name == "fake: perm one")
        #expect(hs[0].resumeGone.isEmpty && hs[0].resumable)
        // a resume xbind would refuse (D271): said in its words, never offered
        let gone = try #require(HistoryEntry(json: ["id": "h1", "loadable": true, "resumeGone": "its home was replaced by a new, encrypted one"]))
        #expect(gone.loadable && !gone.resumable && gone.resumeGone == "its home was replaced by a new, encrypted one")
        let h = try #require(f["history"].flatMap(HistoryTranscript.init(json:)))
        #expect(h.meta.id == hs[0].id && h.events.count >= f["events"]?.array?.count ?? 0) // + the statuses of its end
    }

    @Test func openEnumsKeepUnknownValues() {
        #expect(SessionStatus(rawValue: "paused") == .other("paused") && SessionStatus(rawValue: "paused").rawValue == "paused")
        #expect(SessionStatus.waitingPermission.label == "waiting for you")
        #expect(ToolKind(rawValue: "browse").rawValue == "browse" && ToolKind(rawValue: "switch_mode") == .switchMode)
        #expect(StopReason(rawValue: "max_tokens").label == "hit the token limit")
        #expect(PermissionOptionKind(rawValue: "reject_always").isReject)
        #expect(FileChangeStatus(rawValue: "renamed").letter == "R")
    }

    @Test func requestBodies() {
        let c = CreateAgentSession(cwd: "apps/x", provider: "claude", mode: "plan", model: "opus", options: ["effort": "high"], net: "none", api: false, name: String(repeating: "n", count: 80), resume: "h1")
        #expect(c.body == j(#"{"cwd":"apps/x","kind":"agent","provider":"claude","mode":"plan","model":"opus","options":{"effort":"high"},"net":"none","api":false,"name":"\#(String(repeating: "n", count: 64))","resume":"h1"}"#))
        #expect(CreateAgentSession(cwd: "a", provider: "p").body.compactString == #"{"cwd":"a","kind":"agent","provider":"p"}"#)
        #expect(RestartOptions(net: "internet", vm: true).body == j(#"{"net":"internet","vm":true}"#))
        #expect(PermissionAnswer.decision(.allowAlways).body == j(#"{"decision":"allow_always"}"#))
    }

    @Test func hubFrames() throws {
        let frame = j(#"{"type":"session","topic":"session.abc","component":"apps/x","data":{"seq":7,"ts":1789,"type":"message.delta","data":{"role":"agent","text":"hi"},"user":"alice","id":"abc"}}"#)
        let h = try #require(SessionHubEvent(json: frame))
        #expect(h.sessionID == "abc" && h.user == "alice" && h.component == "apps/x" && h.event.seq == 7)
        #expect(h.event.payload == .messageDelta(MessageDelta(role: .agent, text: "hi")))
        #expect(SessionHubEvent(json: j(#"{"type":"term","data":{"op":"open"}}"#)) == nil)
    }

    @Test func everyEventTypeReads() throws {
        var seen = Set<String>()
        for name in allFixtures {
            for e in try events(name) {
                seen.insert(e.type)
                if case .unknown = e.payload { Issue.record("\(name) seq \(e.seq): \(e.type) did not read") }
            }
        }
        // the fake sends no plan (TranscriptTests covers it); gap is a follow stream's;
        // queue (D197) and subagent (D345) postdate the captures (QueueTests, SubagentTests and the
        // hand-written xbinsub corpus cover them), and the captures' fake says no notice (NoticeTests)
        #expect(seen == Set(AgentEventType.allCases.map(\.rawValue)).subtracting(["gap", "plan", "queue", "subagent", "notice"]))
    }
}
