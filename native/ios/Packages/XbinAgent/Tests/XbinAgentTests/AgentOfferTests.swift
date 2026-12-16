import Foundation
import Testing
@testable import XbinAgent

/// What a launcher offers (D340) and what a new session starts with (D229):
/// a provider row's new `version`, `hidden` and `unavailable` read
/// leniently (an xbind before D339/D340 sends none of them and the app
/// works unchanged), the hidden ones left out with their names for the
/// line that leads to Settings, the person's default first, and the
/// person's saved mode, model and settings applied as the web's `startWith`
/// does — never a bypass mode, never on a resume.
@Suite struct AgentOfferTests {
    func provider(_ json: String) throws -> AgentProvider { try #require(AgentProvider(json: try JSONValue.parse(json))) }

    let catalog = """
    [{"id":"claude","name":"Claude Code","modes":[{"id":"default"},{"id":"auto"},{"id":"bypassPermissions","explicit":true}],"defaultMode":"auto","version":"2.1.347"},
     {"id":"codex","name":"Codex","modes":[{"id":"agent"}],"hidden":true},
     {"id":"gemini","name":"Gemini CLI","unavailable":"the tile's orgs allow Claude Code only"},
     {"id":"opencode","name":"OpenCode","hidden":true},
     {"id":"fake","name":"Fake agent"}]
    """

    @Test func readsTheNewFieldsLeniently() throws {
        let ps = try JSONValue.parse(catalog).list(AgentProvider.self) ?? []
        #expect(ps.map(\.id) == ["claude", "codex", "gemini", "opencode", "fake"])
        #expect(ps[0].version == "2.1.347" && !ps[0].hidden && ps[0].unavailable.isEmpty)
        #expect(ps[1].hidden && ps[1].version.isEmpty)
        #expect(ps[2].unavailable == "the tile's orgs allow Claude Code only")
        // an xbind before D339/D340, and odd types
        let old = try provider(#"{"id":"claude","name":"Claude Code","modes":[],"defaultMode":"default","login":"claude /login"}"#)
        #expect(old.version.isEmpty && !old.hidden && old.unavailable.isEmpty && old.login == "claude /login")
        let odd = try provider(#"{"id":"x","version":3,"hidden":"true","unavailable":false}"#)
        #expect(odd.version.isEmpty && !odd.hidden && odd.unavailable.isEmpty && odd.name == "x")
    }

    @Test func theOfferLeavesTheHiddenOutAndPutsTheDefaultFirst() throws {
        let ps = try JSONValue.parse(catalog).list(AgentProvider.self) ?? []
        // (an xbind before D342 marks no row default: the person's saved default, else the first offered)
        #expect(AgentOffer.offered(ps).map(\.id) == ["claude", "fake"], "the hidden and the ones that can't start are left out")
        #expect(AgentOffer.offered(ps, savedDefault: "fake").map(\.id) == ["fake", "claude"])
        #expect(AgentOffer.offered(ps, savedDefault: "claude").map(\.id) == ["claude", "fake"])
        // a hidden default (a file written by hand) stays out; an unknown one changes nothing
        #expect(AgentOffer.offered(ps, savedDefault: "codex").map(\.id) == ["claude", "fake"])
        #expect(AgentOffer.offered(ps, savedDefault: "nope").map(\.id) == ["claude", "fake"])
        #expect(AgentOffer.hiddenNames(ps) == ["Codex", "OpenCode"])
        #expect(AgentOffer.notOffered(ps).map(\.id) == ["gemini"])
        #expect(AgentOffer.notOfferedLine(ps[2]) == "Gemini CLI isn\u{2019}t offered here: the tile's orgs allow Claude Code only")
        // an older xbind hides nothing: everything that can start is offered, as before
        let old = ps.map { p -> AgentProvider in
            var o = p.json.object ?? JSONObject()
            o["hidden"] = nil
            return AgentProvider(json: .object(o))!
        }
        #expect(AgentOffer.offered(old).count == 4 && AgentOffer.hiddenNames(old).isEmpty)
    }

    /// D342: xbind marks the row a start that names no coding agent opens on
    /// (`default`); every launcher takes it — never the person's saved pick
    /// or the first row of its own reckoning. xbin Agent, which runs on the
    /// workspace's models alone, is listed with its reason where it can't.
    @Test func theDefaultIsTheRowXbindMarks() throws {
        let rows = try JSONValue.parse("""
        [{"id":"xbin","name":"xbin Agent","modes":[{"id":"auto","name":"Work without asking"},{"id":"ask","name":"Ask before changes"}],
          "defaultMode":"auto","hostProgram":true,"connectorOnly":true,"version":"0.4.0","default":true},
         {"id":"claude","name":"Claude Code"},{"id":"codex","name":"Codex","hidden":true},{"id":"fake","name":"Fake agent (tests)"}]
        """).list(AgentProvider.self) ?? []
        #expect(rows[0].isDefault && rows[0].connectorOnly && rows[0].hostProgram && rows[0].available)
        #expect(!rows[1].isDefault && !rows[1].connectorOnly && !rows[1].hostProgram)
        #expect(AgentOffer.defaultRow(rows, savedDefault: "claude")?.id == "xbin", "xbind's mark, not the saved pick")
        #expect(AgentOffer.offered(rows, savedDefault: "fake").map(\.id) == ["xbin", "claude", "fake"])
        // the person's own default, as xbind marks it
        var marked = rows.map { $0.json }
        marked[0] = .object({ var o = marked[0].object!; o["default"] = nil; return o }())
        marked[3] = .object({ var o = marked[3].object!; o["default"] = true; return o }())
        let mine = marked.compactMap(AgentProvider.init(json:))
        #expect(AgentOffer.offered(mine).map(\.id) == ["fake", "xbin", "claude"])
        // xbin Agent without a model for the person: not offered, said with its reason; the default is another row
        let none = try JSONValue.parse("""
        [{"id":"xbin","name":"xbin Agent","connectorOnly":true,"hostProgram":true,"unavailable":"no language model is connected for you here: a workspace admin connects one in Settings, Language models."},
         {"id":"claude","name":"Claude Code","default":true},{"id":"fake","name":"Fake agent (tests)"}]
        """).list(AgentProvider.self) ?? []
        #expect(AgentOffer.offered(none).map(\.id) == ["claude", "fake"])
        #expect(AgentOffer.notOffered(none).map(\.id) == ["xbin"])
        #expect(AgentOffer.notOfferedLine(none[0]).hasPrefix("xbin Agent isn\u{2019}t offered here: no language model"))
        #expect(AgentOffer.defaultRow(none)?.id == "claude")
        // nothing can start: no default
        let nothing = try JSONValue.parse(#"[{"id":"xbin","name":"xbin Agent","unavailable":"x"}]"#).list(AgentProvider.self) ?? []
        #expect(AgentOffer.defaultRow(nothing) == nil && AgentOffer.offered(nothing).isEmpty)
    }

    @Test func theClientAsksAboutTheTile() async throws {
        let t = FakeTransport { _ in ok(#"[{"id":"xbin","name":"xbin Agent","default":true}]"#) }
        let c = AgentClient(transport: t)
        #expect(try await c.providers().first?.isDefault == true)
        _ = try await c.providers(cwd: "apps/notes", all: true)
        _ = try await c.providers(cwd: "apps/notes")
        #expect(t.requests.map(\.target) == ["/api/xbin/agent/providers", "/api/xbin/agent/providers?cwd=apps/notes&all=1", "/api/xbin/agent/providers?cwd=apps/notes"])
    }

    @Test func readsPrefs() throws {
        let p = AgentStartPrefs(json: try JSONValue.parse("""
        {"harness":"claude","lastKind":"agent","harnesses":{"claude":{"mode":"auto","model":"opus","options":{"effort":"high","n":2,"e":""}},"codex":{"hidden":true}}}
        """))
        #expect(p.harness == "claude")
        #expect(p.harnesses["claude"] == AgentStartPrefs.Harness(mode: "auto", model: "opus", options: ["effort": "high"]))
        #expect(p.harnesses["codex"]?.hidden == true)
        #expect(AgentStartPrefs(json: nil) == AgentStartPrefs())
        #expect(AgentStartPrefs(json: .array([])) == AgentStartPrefs())
    }

    /// web/agent-prefs.js `startWith`, checked against its own output: the
    /// saved mode only while the provider lists it and it isn't explicit.
    @Test func startWith() throws {
        let claude = try provider(#"{"id":"claude","modes":[{"id":"auto"},{"id":"bypass","explicit":true}]}"#)
        func p(_ h: AgentStartPrefs.Harness) -> AgentStartPrefs { AgentStartPrefs(harness: "", harnesses: ["claude": h]) }
        let a = p(.init(mode: "bypass", model: "opus", options: ["effort": "high"])).startWith(claude)
        #expect(a.mode == nil && a.model == "opus" && a.options == ["effort": "high"])
        #expect(p(.init(mode: "auto")).startWith(claude).mode == "auto")
        #expect(p(.init(mode: "gone")).startWith(claude).mode == nil)
        #expect(p(.init(mode: "x")).startWith(try provider(#"{"id":"claude","modes":[]}"#)).mode == "x")
        let none = AgentStartPrefs().startWith(claude)
        #expect(none.mode == nil && none.model == nil && none.options.isEmpty)
    }

    @Test func theCreateCarriesThemExceptOnAResume() throws {
        let claude = try provider(#"{"id":"claude","modes":[{"id":"auto"}]}"#)
        let prefs = AgentStartPrefs(harness: "claude", harnesses: ["claude": .init(mode: "auto", model: "opus", options: ["effort": "high"])])
        let c = AgentOffer.create(cwd: "apps/x", provider: claude, prefs: prefs, vm: true)
        #expect(c.body == .object(JSONObject([("cwd", "apps/x"), ("kind", "agent"), ("provider", "claude"), ("mode", "auto"), ("model", "opus"),
                                              ("options", .object(JSONObject([("effort", "high")]))), ("vm", true)])))
        let r = AgentOffer.create(cwd: "apps/x", provider: claude, prefs: prefs, resume: "h1")
        #expect(r.mode == nil && r.model == nil && r.options.isEmpty && r.resume == "h1")
        let plain = AgentOffer.create(cwd: "apps/x", provider: claude, prefs: nil)
        #expect(plain.body == .object(JSONObject([("cwd", "apps/x"), ("kind", "agent"), ("provider", "claude")])))
    }

    @Test func theClientReadsPrefsOrNone() async throws {
        let t = FakeTransport { r in
            r.path == "/api/xbin/agent/prefs" ? ok(#"{"harness":"codex","harnesses":{"codex":{"model":"o4"}}}"#) : refuse(404, "no")
        }
        #expect(await AgentClient(transport: t).prefs()?.harness == "codex")
        let old = FakeTransport { _ in refuse(404, "404 page not found") }
        #expect(await AgentClient(transport: old).prefs() == nil)
        let odd = FakeTransport { _ in ok("[]") }
        #expect(await AgentClient(transport: odd).prefs() == nil)
    }
}
