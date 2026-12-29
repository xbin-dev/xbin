import Foundation
import Testing
@testable import XbinCore

/// The xbin-tile-agent programme in the app's Settings and tile state:
/// xbin Agent's row (D342: "Workspace models" or "Not available" with the
/// reason; the default falls back to the row xbind marks; the Version
/// column only where another CLI has a version), the sub-agent settings
/// (D345, the web's subagent-words.js), and a tile held while an agent
/// works (D344, the web's frame-hold.js and the admin's switch).
@Suite struct TileAgentFeaturesTests {
    let now = Date(timeIntervalSince1970: 1_797_336_000)

    func parse(_ s: String) throws -> JSONValue { try JSONValue(parsing: s) }

    let catalog = """
    [{"id":"xbin","name":"xbin Agent","modes":[{"id":"auto","name":"Work without asking"},{"id":"ask","name":"Ask before changes"}],"defaultMode":"auto",
      "version":"0.4.0","hostProgram":true,"connectorOnly":true,"default":true},
     {"id":"claude","name":"Claude Code","modes":[{"id":"default","name":"Ask"}],"savable":true,"llm":{"use":"connector","connector":true}},
     {"id":"codex","name":"Codex","hidden":true,"llm":{"use":"own","connector":false}},
     {"id":"opencode","name":"OpenCode","llm":{"use":"signin","connector":false}}]
    """

    // MARK: D342

    @Test func xbinAgentsRow() throws {
        let a = CodingAgent.list(try parse(catalog))
        #expect(a[0].isDefault && a[0].connectorOnly && a[0].hostProgram && !a[1].isDefault && !a[1].connectorOnly)
        let rows = CodingAgents.rows(a, prefs: CodingAgentPrefs(), signins: [], now: now)
        #expect(rows[0].signIn.kind == .workspaceModels && rows[0].signIn.words == "Workspace models" && !rows[0].signIn.needsYou)
        #expect(CodingAgents.credentialsChoice(a[0], .init()) == nil, "no sign-in to choose")
        // without a model for the person: "Not available" and xbind's reason, a line of its own
        var off = a[0]
        off.unavailable = "no language model is connected for you here"
        let s = CodingAgents.signIn(off, saved: [], now: now)
        #expect(s.kind == .notAvailable && s.words == "Not available" && s.reason == "no language model is connected for you here")
        #expect(CodingAgents.Words.noSignIn("xbin Agent", unavailable: "") == "xbin Agent has no sign-in: it runs on the workspace's language models, metered to you.")
        #expect(CodingAgents.Words.noSignIn("xbin Agent", unavailable: "none is connected").hasSuffix(" Not available now: none is connected"))
    }

    @Test func theDefaultFallsBackToXbindsRow() throws {
        let a = CodingAgent.list(try parse(catalog))
        // none picked: xbind's default row, said in the footer as xbin's
        let none = CodingAgents.rows(a, prefs: CodingAgentPrefs(), signins: [], now: now)
        #expect(none.map(\.isDefault) == [true, false, false, false] && !none[0].picked)
        #expect(CodingAgents.defaultFooter(none, prefs: CodingAgentPrefs(), prefsKnown: true) == "New sessions start xbin Agent: xbin's default while you have picked none.")
        // picked: the person's own, whatever xbind marks
        let mine = CodingAgentPrefs(harness: "claude")
        let picked = CodingAgents.rows(a, prefs: mine, signins: [], now: now)
        #expect(picked.map(\.isDefault) == [false, true, false, false] && picked[1].picked)
        #expect(CodingAgents.defaultFooter(picked, prefs: mine, prefsKnown: true).isEmpty)
        // a hidden row never wears the mark, xbind's or not (its rows read before the hide)
        let hiddenX = CodingAgentPrefs(json: try parse(#"{"harness":"","harnesses":{"xbin":{"hidden":true}}}"#))
        #expect(CodingAgents.rows(a, prefs: hiddenX, signins: [], now: now).filter(\.isDefault).isEmpty)
        // the preferences unread: no default shown (the web's)
        #expect(CodingAgents.rows(a, prefs: CodingAgentPrefs(), prefsKnown: false, signins: [], now: now).filter(\.isDefault).isEmpty)
        // nothing marked (nothing can start, an xbind before D342): the old words
        let bare = a.map { x -> CodingAgent in var x = x; x.isDefault = false; return x }
        #expect(CodingAgents.defaultFooter(CodingAgents.rows(bare, prefs: CodingAgentPrefs(), signins: [], now: now), prefs: CodingAgentPrefs(), prefsKnown: true) == CodingAgents.Words.noneDefault)
    }

    @Test func theVersionColumnOnlyWhereAnotherCLIHasOne() throws {
        let a = CodingAgent.list(try parse(catalog))
        let rows = CodingAgents.rows(a, prefs: CodingAgentPrefs(), signins: [], now: now)
        #expect(!CodingAgents.showsVersions(rows), "xbin Agent's version alone: no column")
        var b = a
        b[1].version = "2.1.347"
        #expect(CodingAgents.showsVersions(CodingAgents.rows(b, prefs: CodingAgentPrefs(), signins: [], now: now)))
    }

    // MARK: D345

    @Test func subagentPrefsAndRows() throws {
        let a = CodingAgent.list(try parse(catalog))
        let prefs = CodingAgentPrefs(json: try parse(#"{"harness":"","harnesses":{"codex":{"hidden":true}},"subagents":{"on":true,"harness":"claude","use":{"claude":"signin","opencode":"signin","odd":3}}}"#))
        #expect(prefs.subagents == SubagentPrefs(on: true, harness: "claude", use: ["claude": "signin", "opencode": "signin"]))
        #expect(CodingAgentPrefs(json: try parse("{}")).subagents == SubagentPrefs(), "absent: off, the first that can run, the workspace's models")
        let rows = CodingAgents.rows(a, prefs: prefs, signins: [], now: now)
        let subs = Subagents.rows(rows, prefs: prefs.subagents, signins: [], now: now)
        #expect(subs.map(\.id) == ["xbin", "claude", "opencode"], "never a hidden one")
        #expect(subs[0].fixed && subs[0].use == .connector && subs[0].note == "The workspace's models only")
        #expect(subs[1].use == .signin && subs[1].isDefault && subs[1].note == "No saved sign-in: the workspace's models until you save one")
        #expect(subs[2].use == .signin && subs[2].note == "Can't start: save a sign-in first")
        // a saved sign-in that serves: no note; a refused or expired one doesn't serve
        let ok = SavedSignIn(id: "s1", harness: "claude", name: "Work", kind: "setup-token", isDefault: true)
        #expect(Subagents.rows(rows, prefs: prefs.subagents, signins: [ok], now: now)[1].note.isEmpty)
        var refused = ok
        refused.refusedAt = now
        #expect(!Subagents.saved([refused], "claude", now: now))
        var expired = ok
        expired.expiresAt = now.addingTimeInterval(-1)
        #expect(!Subagents.saved([expired], "claude", now: now) && Subagents.saved([ok], "claude", now: now))
        // on the workspace's models where they can't serve it
        let plain = Subagents.rows(rows, prefs: SubagentPrefs(), signins: [], now: now)
        #expect(plain[2].use == .connector && plain[2].note == "Can't start here but on your sign-in")
        #expect(plain.allSatisfy { !$0.isDefault })
    }

    @Test func subagentPatchesAndPolicy() throws {
        #expect(Subagents.onPatch(true) == (try parse(#"{"subagents":{"on":true}}"#)))
        #expect(Subagents.usePatch("claude", .signin) == (try parse(#"{"subagents":{"use":{"claude":"signin"}}}"#)))
        #expect(Subagents.usePatch("claude", .connector) == (try parse(#"{"subagents":{"use":{"claude":null}}}"#)), "the default: the key goes")
        #expect(Subagents.harnessPatch("codex") == (try parse(#"{"subagents":{"harness":"codex"}}"#)))
        #expect(Subagents.harnessPatch("") == (try parse(#"{"subagents":{"harness":null}}"#)))
        let off = try parse(#"{"subagents":"off"}"#), on = try parse(#"{"subagents":"on"}"#)
        #expect(Subagents.policyOff(off) && !Subagents.policyOff(on) && !Subagents.policyOff(nil))
        for w in [Subagents.Words.name, Subagents.Words.about, Subagents.Words.off, Subagents.Words.signinWord, Subagents.Words.modelsWord,
                  Subagents.Words.firstWord, Subagents.Words.fixedNote, Subagents.Words.noSavedNote, Subagents.Words.connectorCant] {
            #expect(!w.contains("·"), "\(w)")
        }
    }

    // MARK: D344

    @Test func theHoldAsReadAndFollowed() throws {
        let h = TileHold(json: try parse(#"{"tile":"apps/notes","enabled":true,"held":true,"changed":3,"paths":["a","b","c"],"sessions":1,"liveReload":"main"}"#))
        #expect(h == TileHold(held: true, changed: 3, sessions: 1, building: false, enabled: true, paused: false))
        #expect(h.shown() && !TileHold(held: true).shown() && TileHold(held: true).shown(busy: true) && !TileHold(changed: 2).shown())
        #expect(TileHold(held: true, building: true).shown(), "a build now runs")
        // the event moves it; the setting stays as read
        guard case .hold(let c, let e)? = AppEvent.parse(#"{"type":"hold","component":"apps/notes","data":{"held":true,"changed":5,"sessions":2,"building":false}}"#) else {
            Issue.record("the hold event"); return
        }
        #expect(c == "apps/notes" && e.changed == 5 && e.enabled == nil)
        #expect(h.updated(by: e) == TileHold(held: true, changed: 5, sessions: 2, building: false, enabled: true, paused: false))
        #expect(AppEvent.parse(#"{"type":"hold","data":{"held":true}}"#) == .other(type: "hold"), "no tile: nothing to follow")
        #expect(TileHold.path("apps/my notes") == "/api/xbin/tile-build?tile=apps%2Fmy%20notes")
    }

    @Test func theHoldsWords() throws {
        #expect(TileHoldWords.files(1) == "1 file" && TileHoldWords.files(3) == "3 files")
        #expect(TileHoldWords.explanation(TileHold(held: true, changed: 1, sessions: 1)) == "A coding agent works on this tile: saves wait for the end of the turn to reload and rebuild it (1 file changed). Reload now builds and reloads it at once.")
        #expect(TileHoldWords.explanation(TileHold(held: true, changed: 4, sessions: 2)).hasPrefix("2 coding agents work on this tile"))
        let bad = TileBuildResult(json: try parse(#"{"tile":"apps/x","ok":false,"backend":true,"phase":"build","error":"\n./main.go:3:1: syntax error\nmore","gen":4,"durationMs":900}"#))
        #expect(!bad.ok && bad.failure == "The build failed: ./main.go:3:1: syntax error" && bad.gen == 4)
        let real = TileBuildResult(json: try parse(#"{"ok":false,"phase":"build","error":"build failed:\n# counter/backend\nbackend/main.go:17:2: undefined: thing"}"#))
        #expect(real.failure == "The build failed: backend/main.go:17:2: undefined: thing", "its headings say nothing")
        #expect(TileHoldWords.firstLine("build failed:\ngo: downloading github.com/x/y v1.2.3\nmain.go:8:2: no required module") == "main.go:8:2: no required module")
        #expect(TileHoldWords.firstLine("build failed:\n") == "build failed:" && TileHoldWords.firstLine("") == "", "nothing else to say")
        let start = TileBuildResult(json: try parse(#"{"ok":false,"phase":"start","error":"exit status 2"}"#))
        #expect(start.failure == "It built, and the backend didn't start: exit status 2")
        let good = TileBuildResult(json: try parse(#"{"ok":true,"backend":false,"durationMs":12}"#))
        #expect(good.ok && good.failure.isEmpty && !good.backend)
        #expect(TileHoldWords.refused(status: 409, error: "live reload is paused") == "live reload is paused")
        #expect(TileHoldWords.refused(status: 500, error: "") == "Reload now didn't work (500).")
        #expect(TileHoldWords.Setting.value(try parse(#"{"agentTurnHold":false}"#)) == false)
        #expect(TileHoldWords.Setting.value(try parse(#"{"baseAutoUpdate":true}"#)) == nil, "an xbind before D344: no row")
        #expect(TileHoldWords.Setting.patch(true) == (try parse(#"{"agentTurnHold":true}"#)))
        for w in [TileHoldWords.label, TileHoldWords.Setting.about, TileHoldWords.Setting.name, TileHoldWords.explanation(TileHold(held: true, changed: 2, sessions: 1))] {
            #expect(!w.contains("·"), "\(w)")
        }
    }
}
