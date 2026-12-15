import Foundation
import Testing
@testable import XbinCore

/// Settings → Coding agents (D340, the app's half): reading the routes
/// leniently (an xbind before D339/D340 sends no version and no hidden),
/// the rows, the sign-in state each row shows, the merge patches, and that
/// what the PUT answered is what the screen shows — hiding the default
/// clears it.
@Suite struct CodingAgentsTests {
    let utc = TimeZone(identifier: "UTC")!
    let now = Date(timeIntervalSince1970: 1_797_336_000) // 2026-12-15 12:00 UTC

    func parse(_ s: String) throws -> JSONValue { try JSONValue(parsing: s) }

    /// A D339/D340 xbind's rows: version, hidden, llm, saved, savable.
    let current = """
    [{"id":"claude","name":"Claude Code","modes":[{"id":"default","name":"Ask"},{"id":"auto","name":"Auto"},{"id":"bypassPermissions","name":"Bypass","explicit":true}],
      "defaultMode":"auto","login":"claude auth login","version":"2.1.347","savable":true,
      "saved":{"id":"si_1","name":"Work","kind":"setup-token","inject":true}},
     {"id":"codex","name":"Codex","modes":[{"id":"agent","name":"Agent"}],"defaultMode":"agent","version":"0.98.0","hidden":true,"savable":true},
     {"id":"gemini","name":"Gemini CLI","modes":[],"defaultMode":"","llm":{"use":"connector","connector":true}},
     {"id":"opencode","name":"OpenCode","llm":{"use":"signin","connector":false,"note":"its model isn't the connector's"}}]
    """

    @Test func readsCurrentRows() throws {
        let a = CodingAgent.list(try parse(current))
        #expect(a.map(\.id) == ["claude", "codex", "gemini", "opencode"])
        #expect(a[0].name == "Claude Code" && a[0].version == "2.1.347" && !a[0].hidden && a[0].savable)
        #expect(a[0].modes.map(\.id) == ["default", "auto", "bypassPermissions"])
        #expect(a[0].modes[2].explicit && !a[0].modes[1].explicit)
        #expect(a[0].saved == CodingAgent.Saved(id: "si_1", name: "Work", kind: "setup-token"))
        #expect(a[1].hidden && a[1].version == "0.98.0")
        #expect(a[2].llm == CodingAgent.LLM(use: "connector", connector: true))
        #expect(a[3].llm?.use == "signin" && a[3].llm?.note == "its model isn't the connector's")
    }

    /// An xbind before D339/D340 (and odd types): every new field reads as
    /// its zero value, a row without an id is left out, and nothing throws.
    @Test func readsOlderRowsLeniently() throws {
        let a = CodingAgent.list(try parse("""
        [{"id":"claude","name":"Claude Code","modes":[{"id":"auto"}],"defaultMode":"auto","login":"claude auth login"},
         {"name":"no id"}, {"id":""},
         {"id":"codex","version":12,"hidden":"yes","savable":1,"llm":"x","saved":[],"modes":"none"}]
        """))
        #expect(a.map(\.id) == ["claude", "codex"])
        #expect(a[0].version == "" && !a[0].hidden && !a[0].savable && a[0].llm == nil && a[0].saved == nil)
        #expect(a[0].modes == [CodingAgent.Mode(id: "auto", name: "auto")])
        #expect(a[1].name == "codex" && a[1].version == "" && !a[1].hidden && !a[1].savable && a[1].llm == nil && a[1].saved == nil && a[1].modes.isEmpty)
        #expect(CodingAgent.list(try parse(#"{"error":"nope"}"#)).isEmpty)
        #expect(CodingAgent.list(nil).isEmpty)
    }

    @Test func readsPrefs() throws {
        let p = CodingAgentPrefs(json: try parse("""
        {"harness":"claude","lastKind":"agent","harnesses":{"claude":{"mode":"auto","model":"opus","options":{"effort":"high","n":3}},
         "gemini":{"hidden":true},"codex":{"credentials":"connector","future":{"x":1}}},"agentSessions":{"start":"ask"}}
        """))
        #expect(p.harness == "claude")
        #expect(p.of("claude") == CodingAgentPrefs.Harness(mode: "auto", model: "opus", options: ["effort": "high", "n": "3"]))
        #expect(p.of("claude").optionList.map(\.id) == ["effort", "n"])
        #expect(p.of("gemini").hidden && p.of("gemini").mode.isEmpty)
        #expect(p.of("codex").credentials == "connector")
        #expect(p.of("opencode") == CodingAgentPrefs.Harness())
        #expect(CodingAgentPrefs(json: nil) == CodingAgentPrefs())
        #expect(CodingAgentPrefs(json: try parse("[]")) == CodingAgentPrefs())
    }

    @Test func rowsAndTheDefault() throws {
        let a = CodingAgent.list(try parse(current))
        let prefs = CodingAgentPrefs(harness: "claude", harnesses: ["codex": .init(hidden: true), "claude": .init(mode: "auto")])
        let signins = [SavedSignIn(id: "si_2", harness: "claude", name: "Spare", kind: "api-key"),
                       SavedSignIn(id: "si_1", harness: "claude", name: "Work", kind: "setup-token", isDefault: true)]
        let rows = CodingAgents.rows(a, prefs: prefs, signins: signins, now: now, zone: utc)
        #expect(rows.map(\.id) == ["claude", "codex", "gemini", "opencode"])
        #expect(rows[0].isDefault && !rows[0].hidden && rows[0].prefs.mode == "auto")
        #expect(rows[0].signins.map(\.id) == ["si_1", "si_2"]) // the default first
        #expect(rows[1].hidden && !rows[1].isDefault)
        #expect(rows.filter(\.isDefault).count == 1)
        // the default is never a hidden one, whatever the file says
        let odd = CodingAgents.rows(a, prefs: CodingAgentPrefs(harness: "codex", harnesses: ["codex": .init(hidden: true)]), signins: [], now: now)
        #expect(odd.filter(\.isDefault).isEmpty)
        // prefs not read: the provider rows say what is hidden
        let unread = CodingAgents.rows(a, prefs: CodingAgentPrefs(), prefsKnown: false, signins: [], now: now)
        #expect(unread.map(\.hidden) == [false, true, false, false])
    }

    /// Each sign-in state is one the routes report, said in words; refused
    /// and expired defaults wait for the person.
    @Test func signInStates() throws {
        let claude = CodingAgent(id: "claude", name: "Claude Code", savable: true)
        func state(_ a: CodingAgent, _ s: [SavedSignIn] = []) -> CodingAgentSignIn { CodingAgents.signIn(a, saved: s, now: now, zone: utc) }

        let work = SavedSignIn(id: "si_1", harness: "claude", name: "Work", kind: "setup-token", isDefault: true)
        #expect(state(claude, [work]) == CodingAgentSignIn(kind: .saved, words: "Saved sign-in", name: "Work"))
        #expect(!state(claude, [work]).needsYou)

        var refused = work
        refused.refusedAt = now.addingTimeInterval(-2 * 86_400)
        let r = state(claude, [refused])
        #expect(r.kind == .refused && r.name == "Work" && r.words == "Refused 2 days ago: sign in again" && r.needsYou)

        var expired = work
        expired.expiresAt = now.addingTimeInterval(-60)
        #expect(state(claude, [expired]) == CodingAgentSignIn(kind: .expired, words: "Expired: sign in again", name: "Work"))
        #expect(state(claude, [expired]).needsYou)

        // a saved one that isn't the default doesn't speak for the agent
        var spare = work
        spare.isDefault = false
        #expect(state(claude, [spare]).kind == .unsaved)
        // another agent's default neither
        #expect(state(CodingAgent(id: "codex", savable: true), [work]).kind == .unsaved)
        // the list unread: the provider row's own `saved`
        #expect(state(CodingAgent(id: "claude", saved: .init(id: "si_1", name: "Work"))).name == "Work")

        func llm(_ use: String, connector: Bool = false, signedIn: Bool? = nil, reason: String = "") -> CodingAgent {
            CodingAgent(id: "x", savable: true, llm: .init(use: use, connector: connector, reason: reason, signedIn: signedIn))
        }
        #expect(state(llm("connector", connector: true)) == CodingAgentSignIn(kind: .connector, words: "Runs on the workspace's model"))
        #expect(state(llm("own")).kind == .own)
        #expect(state(llm("own", signedIn: false)).kind == .needed)
        #expect(state(llm("own-first", connector: true)).kind == .connector)
        #expect(state(llm("own-first", connector: true, signedIn: true)).kind == .own)
        #expect(state(llm("own-first")).kind == .needed)
        #expect(state(llm("signin")) == CodingAgentSignIn(kind: .needed, words: "Needs your sign-in"))
        #expect(state(llm("unavailable", reason: "Finance allows private models only")).words == "Can't run for you here: Finance allows private models only")
        #expect(state(llm("unavailable")).words == "Can't run for you here")
        // a saved default speaks before the connector
        var withLLM = llm("connector", connector: true)
        withLLM.id = "claude"
        #expect(state(withLLM, [work]).kind == .saved)
        // nothing known
        #expect(state(CodingAgent(id: "fake")) == CodingAgentSignIn(kind: .unknown, words: ""))
        for k in [state(claude, [work]), r, state(llm("connector", connector: true)), state(llm("signin")), state(claude)] { #expect(!k.words.contains("·")) }
    }

    @Test func patches() throws {
        #expect(CodingAgents.defaultPatch("claude") == .object(["harness": "claude"]))
        #expect(CodingAgents.defaultPatch("codex", unhide: true) == .object(["harness": "codex", "harnesses": .object(["codex": .object(["hidden": .null])])]))
        #expect(CodingAgents.hiddenPatch("gemini", true) == .object(["harnesses": .object(["gemini": .object(["hidden": true])])]))
        #expect(CodingAgents.hiddenPatch("gemini", false) == .object(["harnesses": .object(["gemini": .object(["hidden": .null])])]))
        #expect(CodingAgents.modePatch("claude", "auto") == .object(["harnesses": .object(["claude": .object(["mode": "auto"])])]))
        #expect(CodingAgents.modePatch("claude", "") == .object(["harnesses": .object(["claude": .object(["mode": .null])])]))
        #expect(CodingAgents.modelPatch("claude", "") == .object(["harnesses": .object(["claude": .object(["model": .null])])]))
        #expect(CodingAgents.optionPatch("claude", "effort", "") == .object(["harnesses": .object(["claude": .object(["options": .object(["effort": .null])])])]))
        #expect(CodingAgents.optionPatch("claude", "effort", "low") == .object(["harnesses": .object(["claude": .object(["options": .object(["effort": "low"])])])]))
        #expect(CodingAgents.credentialsPatch("claude", "own") == .object(["harnesses": .object(["claude": .object(["credentials": "own"])])]))
        #expect(CodingAgents.credentialsPatch("claude", "") == .object(["harnesses": .object(["claude": .object(["credentials": .null])])]))
        #expect(CodingAgents.credentialsPatch("claude", "mine") == nil)
    }

    /// What the PUT answered is what the screen shows: hiding the default
    /// leaves no default (xbind clears it), and an xbind that didn't keep
    /// `hidden` (before D340) says so.
    @Test func thePutsAnswerIsShown() throws {
        let a = CodingAgent.list(try parse(current))
        // the answer to {"harnesses":{"claude":{"hidden":true}}} on a D340 xbind
        let answer = CodingAgentPrefs(json: try parse(#"{"harness":"","harnesses":{"claude":{"mode":"auto","hidden":true}}}"#))
        let rows = CodingAgents.rows(a, prefs: answer, signins: [], now: now)
        #expect(rows[0].hidden && !rows[0].isDefault && rows.filter(\.isDefault).isEmpty)
        #expect(CodingAgents.hideKept(asked: true, id: "claude", now: answer) == "")
        // an older xbind answered without it: the switch goes back, in words
        let older = CodingAgentPrefs(json: try parse(#"{"harness":"claude","harnesses":{"claude":{"mode":"auto"}}}"#))
        #expect(CodingAgents.hideKept(asked: true, id: "claude", now: older) == CodingAgents.Words.olderXbind)
        #expect(!CodingAgents.rows(a, prefs: older, signins: []).first!.hidden)
        // showing again: the entry may be gone from the answer altogether
        let shown = CodingAgentPrefs(json: try parse(#"{"harness":""}"#))
        #expect(CodingAgents.hideKept(asked: false, id: "codex", now: shown) == "")
        #expect(!CodingAgents.rows(a, prefs: shown, signins: [])[1].hidden)
    }

    @Test func startModesAndTheSavedMode() throws {
        let a = CodingAgent.list(try parse(current))[0]
        #expect(CodingAgents.startModes(a).map(\.id) == ["default", "auto"]) // never the bypass one
        #expect(CodingAgents.savedMode(a, .init(mode: "auto")) == "auto")
        #expect(CodingAgents.savedMode(a, .init(mode: "bypassPermissions")) == "")
        #expect(CodingAgents.savedMode(a, .init(mode: "gone")) == "")
        #expect(CodingAgents.savedMode(CodingAgent(id: "x"), .init(mode: "any")) == "any") // no catalog modes: as saved (web startWith)
        #expect(a.modeName("auto") == "Auto" && a.modeName("zzz") == "zzz")
    }

    @Test func credentialsChoice() throws {
        let both = CodingAgent(id: "claude", llm: .init(use: "own-first", connector: true))
        let c = try #require(CodingAgents.credentialsChoice(both, .init(credentials: "own")))
        #expect(c.value == "own" && c.options.map(\.value) == ["", "own", "connector"])
        #expect(c.options.map(\.name) == ["Workspace default", "Your sign-in", "LLM by xbin"])
        #expect(CodingAgents.credentialsChoice(both, .init(credentials: "odd"))?.value == "")
        #expect(CodingAgents.credentialsChoice(CodingAgent(id: "c", llm: .init(use: "connector", connector: true, forced: true)), .init()) == nil)
        #expect(CodingAgents.credentialsChoice(CodingAgent(id: "c", llm: .init(use: "signin")), .init()) == nil)
        #expect(CodingAgents.credentialsChoice(CodingAgent(id: "c", llm: .init(use: "unavailable", connector: true)), .init()) == nil)
        #expect(CodingAgents.credentialsChoice(CodingAgent(id: "c"), .init()) == nil)
    }

    @Test func words() {
        #expect(CodingAgents.Words.hiddenLine([]) == "")
        #expect(CodingAgents.Words.hiddenLine(["Codex"]) == "Hidden by you: Codex")
        #expect(CodingAgents.Words.hiddenLine(["Codex", "OpenCode"]) == "Hidden by you: Codex and OpenCode")
        #expect(CodingAgents.Words.hiddenLine(["Codex", "Gemini CLI", "OpenCode"]) == "Hidden by you: Codex, Gemini CLI and OpenCode")
        #expect(CodingAgents.Words.agentDefaultMode("Auto") == "The agent's own default (Auto)")
        let all = [CodingAgents.Words.title, CodingAgents.Words.lead, CodingAgents.Words.shownFooter, CodingAgents.Words.startsFooter,
                   CodingAgents.Words.bypassFooter, CodingAgents.Words.olderXbind, CodingAgents.Words.allHidden, CodingAgents.Words.noneDefault]
        for w in all { #expect(!w.contains("·"), "\(w)") }
    }
}
