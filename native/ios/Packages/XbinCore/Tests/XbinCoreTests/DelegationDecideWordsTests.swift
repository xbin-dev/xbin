import Foundation
import Testing
@testable import XbinCore

/// DecideWords is a port of the web chrome's /vendor/agent-decide-words.js
/// (D269): the vectors are that module's own output (native/tools/
/// delegation-words.mjs --start-words: `decide`) — the words of "Ask for
/// changes…", what a note may be, and the selection over a list as the
/// web's rows draw it: what each row may be selected for, Select all, the
/// runs of one conversation, the bar (its sign-in warning: D268) and a group
/// decision's outcome. The app's own rows are the same requests read by the
/// app's fit (AgentNeed): checked here too.
@Suite struct DelegationDecideWordsTests {
    let v: JSONValue
    let d: JSONValue
    let utc = TimeZone(identifier: "UTC")!

    init() throws {
        v = try Resources.json("start-words.json")
        d = try #require(v["decide"])
    }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func strings(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).compactMap(\.stringValue) }

    /// The web's rows, as the selection reads them.
    private func rows() -> [DecideRow] {
        (d["rows"]?.arrayValue ?? []).map { r in
            let a = r["allow"].flatMap { $0.isNull ? nil : $0 }, i = r["inline"].flatMap { $0.isNull ? nil : $0 }
            return DecideRow(id: s(r, "id"), kind: s(r, "kind"), title: s(r, "title"), deny: s(r, "deny"), allow: a?["body"] ?? i?["body"],
                             text: s(a ?? i, "text"), inline: i != nil, signin: s(a, "signin"), tick: s(a, "tick"), stopped: StartWords.truthy(r["stopped"]))
        }
    }

    private func kinds(_ rows: [DecideRow]) -> [String: String] {
        var out: [String: String] = [:]
        for (r, w) in zip(rows, d["rows"]?.arrayValue ?? []) {
            let k = DecideWords.pickable(r, shown: s(w, "state"))
            if !k.isEmpty { out[r.id] = k }
        }
        return out
    }

    @Test func noteWords() throws {
        #expect(Int64(DecideWords.noteMax) == d["noteMax"]?.intValue)
        let n = d["note"]
        typealias N = DecideWords.Note
        #expect(N.ask == s(n, "ask") && N.label == s(n, "label") && N.hint == s(n, "tip") && N.deny == s(n, "deny") && N.reject == s(n, "reject"))
        #expect(N.long(2400) == s(n, "long"))
        let notes = try #require(d["notes"]?.arrayValue)
        #expect(notes.count >= 10)
        for c in notes {
            let text = s(c, "text")
            let got = DecideWords.noteOf(text)
            #expect(got.note == c["body"]?["note"]?.stringValue, "\(text.prefix(16)): \(got.note ?? "nil")")
            #expect(Int64(got.too) == c["too"]?.intValue, "\(text.prefix(16)): too \(got.too)")
        }
    }

    @Test func groupWords() throws {
        for g in try #require(d["group"]?.arrayValue) {
            let n = Int(g["n"]?.intValue ?? 0)
            typealias G = DecideWords.Group
            #expect(G.selectAll(n) == s(g, "selectAll") && G.from(n) == s(g, "from") && G.allow(n) == s(g, "allow") && G.deny(n) == s(g, "deny"), "\(n)")
            #expect(G.notAll(n) == s(g, "notAll") && G.allowed(n) == s(g, "allowed") && G.denied(n) == s(g, "denied"), "\(n)")
            #expect(G.stopped(n) == s(g, "stopped") && G.gone(n) == s(g, "gone") && G.signin(n) == s(g, "signin") && G.risk(n) == s(g, "risk"), "\(n)")
        }
        let w = d["words"]
        #expect(DecideWords.Group.select == s(w, "select") && DecideWords.Group.selectThese == s(w, "selectThese") && DecideWords.Group.clear == s(w, "clear"))
        #expect(DecideWords.Group.changed("Start a tile agent in apps/eui", "the session changed") == s(w, "changed") && DecideWords.Group.changed("x", "") == s(w, "changedBare"))
    }

    /// What each row may be selected for, what its Allow carries of the
    /// person's sign-in, Select all, the runs and their Select these.
    @Test func selection() throws {
        let rs = rows(), k = kinds(rs)
        #expect(rs.count >= 8)
        for (r, w) in zip(rs, d["rows"]?.arrayValue ?? []) {
            #expect((k[r.id] ?? "") == s(w, "pick"), "\(r.id): pick")
            let c = strings(w["carries"])
            #expect([DecideWords.carries(r), DecideWords.carries(r, ticked: true)] == c, "\(r.id): carries")
        }
        #expect(DecideWords.selectAll(rs, kinds: k).map(\.id) == strings(d["selectAll"]))
        let sessions = Dictionary(uniqueKeysWithValues: (d["rows"]?.arrayValue ?? []).map { (s($0, "id"), s($0, "session")) })
        let groups = DecideWords.groupsOf(rs, sessionOf: { sessions[$0] ?? "" })
        let want = try #require(d["groups"]?.arrayValue)
        #expect(groups.count == want.count && !groups.isEmpty)
        for (g, w) in zip(groups, want) {
            #expect(Int64(g.start) == w["start"]?.intValue && Int64(g.count) == w["count"]?.intValue && g.ids == strings(w["ids"]), "\(g)")
            #expect(DecideWords.selectThese(g, rs, kinds: k).map(\.id) == strings(w["these"]), "\(g): Select these")
        }
        // while the agent is stopped no row offers Allow: every row that decides is Deny's
        for pair in d["stoppedPick"]?.arrayValue ?? [] {
            guard let id = pair[0]?.stringValue, var r = rs.first(where: { $0.id == id }) else { continue }
            r.stopped = true
            #expect(DecideWords.pickable(r) == (pair[1]?.stringValue ?? ""), "\(id): stopped")
        }
    }

    /// The bar over a selection: Deny selected for any two or more, Allow
    /// selected only where every one offers its own — and its warning, with
    /// the starts on the person's sign-in counted and each sign-in once.
    @Test func bars() throws {
        let rs = rows(), k = kinds(rs)
        let cases = try #require(d["bars"]?.arrayValue)
        #expect(cases.count >= 8)
        for c in cases {
            let sel = strings(c["selected"]), ticked = strings(c["ticked"])
            let got = DecideWords.barFor(rs, selected: sel, kinds: k) { id in DecideWords.carries(rs.first { $0.id == id }, ticked: ticked.contains(id)) }
            let w = c["bar"]
            guard let w, !w.isNull else {
                #expect(got == nil, "\(sel): no bar")
                continue
            }
            let b = try #require(got, "\(sel): a bar")
            #expect(Int64(b.count) == w["count"]?.intValue && b.allow == s(w, "allow") && b.deny == s(w, "deny") && b.why == s(w, "why"), "\(sel): \(b)")
            if let ws = w["signin"], !ws.isNull {
                let si = try #require(b.signin, "\(sel): the warning")
                #expect(Int64(si.count) == ws["count"]?.intValue && si.ids == strings(ws["ids"]) && si.fact == s(ws, "fact") && si.risk == s(ws, "risk") && si.key == s(ws, "key"),
                        "\(sel): \(si)")
            } else {
                #expect(b.signin == nil, "\(sel): no warning")
            }
        }
    }

    @Test func outcomes() throws {
        for c in try #require(d["outcomes"]?.arrayValue) {
            let results = (c["results"]?.arrayValue ?? []).map { x in
                DecideWords.Result(verb: s(x, "verb"), title: s(x, "title"), ok: x["ok"]?.boolValue == true, changed: x["changed"]?.boolValue == true,
                                   stopped: StartWords.truthy(x["stopped"]), gone: x["gone"]?.boolValue == true, error: s(x, "error"))
            }
            #expect(DecideWords.outcome(results) == strings(c["parts"]), "\(results.map(\.title))")
        }
    }

    /// The app's own rows of the same requests (its fit: whole on a phone's
    /// row, no tick): a start on the person's sign-in is selected like any
    /// other and carries it; what the app's row can't show is Deny's.
    @Test func theAppsRows() throws {
        let reqs = (d["requests"]?.arrayValue ?? []).compactMap { DelegateRequest(json: $0) }
        let sets = (d["changesets"]?.arrayValue ?? []).compactMap { AdminChangeSet(json: $0) }
        #expect(reqs.count + sets.count == (d["rows"]?.arrayValue ?? []).count, "the same requests and plan")
        let needs = AgentNeed.rows(requests: reqs, changesets: sets, now: Date(timeIntervalSince1970: 0), zone: utc)
        let rs = needs.map { $0.decideRow(stopped: false) }
        var k: [String: String] = [:]
        for r in rs { let x = DecideWords.pickable(r); if !x.isEmpty { k[r.id] = x } }
        // the web's list and the app's agree but where the app's row shows less: a long body, an older start's tick (the
        // app's row has none: its sheet's) — those are Deny's on the app's row
        #expect(rs.map(\.id) == (d["rows"]?.arrayValue ?? []).map { s($0, "id") }, "the list's order")
        #expect(k == ["rq_d_call": "allow", "rq_d_with": "allow", "rq_d_with2": "allow", "rq_d_with3": "allow", "rq_d_tick": "deny", "rq_d_long": "deny",
                      "rq_d_trust": "deny", "rq_d_mcp": "allow", "rq_d_msg": "allow", "pl_dice": "deny"], "\(k)")
        #expect(rs.map { DecideWords.carries($0) } == ["", "si_9", "si_7", "si_9", "", "", "", "", "", ""], "a start on the sign-in carries it")
        // its Allow sends what the web's row sends for the same start (all of its text on screen)
        for (r, w) in zip(rs, d["rows"]?.arrayValue ?? []) where k[r.id] == "allow" {
            let body = w["allow"]?["body"].flatMap { $0.isNull ? nil : $0 } ?? w["inline"]?["body"]
            let text = s(w["allow"].flatMap { $0.isNull ? nil : $0 } ?? w["inline"], "text")
            #expect(r.allow == .object(StartWords.withSeenText(body?.objectValue ?? [:], onScreen: text)) || r.allow == body, "\(r.id): \(String(describing: r.allow))")
        }
        // the bar over Select all: the three starts on two sign-ins
        let bar = try #require(DecideWords.barFor(rs, selected: DecideWords.selectAll(rs, kinds: k).map(\.id), kinds: k) { id in DecideWords.carries(rs.first { $0.id == id }) })
        #expect(bar.allow == "Allow selected (6)" && bar.signin?.count == 3 && bar.signin?.ids == ["si_9", "si_7"], "\(bar)")
        // the runs of one conversation, from each request's own `session`
        let groups = DecideWords.groupsOf(rs) { id in needs.first { $0.id == id }?.conversation ?? "" }
        #expect(groups.map(\.ids) == [["rq_d_call", "rq_d_with", "rq_d_with2", "rq_d_with3"], ["rq_d_tick", "rq_d_long", "rq_d_trust"]], "\(groups)")
        // stopped: no row offers Allow
        #expect(needs.map { DecideWords.pickable($0.decideRow(stopped: true)) }.allSatisfy { $0 == "deny" })
    }

    /// A note goes only to an xbind that takes it (D269), plain and bounded.
    @Test func noteRoutes() throws {
        let deny = DelegateRoute.deny("rq.1", note: "Use staging.")
        #expect(deny.path == "/api/xbin/delegate/requests/rq%2E1/deny" && body(deny) == ["note": "Use staging."])
        #expect(body(DelegateRoute.deny("rq1")) == [:])
        #expect(body(DelegateRoute.reject("cs1", note: "Not this binding.")) == ["note": "Not this binding."] && body(DelegateRoute.reject("cs1")) == [:])
        #expect(StartWords.currentTakes.isSuperset(of: [StartWords.denyNote, StartWords.planSeen, StartWords.signinStart]))
        // a plan's apply: the lines whose sign-in goes in, and what each showed (plan-seen)
        #expect(body(DelegateRoute.apply("cs1", items: [1, 2], signin: [1], seen: [1: "si_9"]))
            == ["items": [1, 2], "knows": ["access.set", "builtin.update", "tile.import", "import.update", "import.settings", "import.attach", "import.detach", "tile.disable", "tile.delete", "screen.new", "screen.layout", "screen.set", "notes", "tiles"], "signin": [1], "seen": ["1": ["signInId": "si_9"]]])
        #expect(body(DelegateRoute.apply("cs1", items: [1], signin: [1])) == ["items": [1], "knows": ["access.set", "builtin.update", "tile.import", "import.update", "import.settings", "import.attach", "import.detach", "tile.disable", "tile.delete", "screen.new", "screen.layout", "screen.set", "notes", "tiles"], "signin": [1]], "an xbind without plan-seen")
        // 409 {changed: "signin", reload}: nothing applied, the review reads it again — and xbind's {changed: true} of a sign-in line too
        let r409 = APIResponse(status: 409, headers: ["Content-Type": "application/json"], body: JSONValue.object(["error": "line 1 names another saved sign-in", "changed": "signin", "reload": true]).jsonData)
        #expect(DelegateOutcome.read(r409) == .changed(what: "signin", message: "line 1 names another saved sign-in"))
        let bool409 = APIResponse(status: 409, headers: ["Content-Type": "application/json"], body: JSONValue.object(["error": "the tile changed", "changed": true]).jsonData)
        #expect(DelegateOutcome.read(bool409) == .changed(what: "", message: "the tile changed"))
    }

    /// The words a decided request and the log say of a note (D269), and
    /// who wrote a brief (D270).
    @Test func noteAndBriefWords() throws {
        let denied = try #require(DelegateRequest(json: ["id": "r", "kind": "call", "state": "denied", "note": "x", "session": "h1"]))
        #expect(denied.note == "x" && denied.conversation == "h1" && DelegationWords.settled(denied) == "Denied by you, with a note for your agent")
        #expect(DelegationWords.briefByWords("agent+xbin", brief: "x") == "Written by your agent, ending with xbin's standing lines")
        #expect(DelegationWords.briefByWords("agent+xbin", brief: "") == "" && DelegationWords.briefByWords("somethingNew", brief: "x") == DelegationWords.briefByAgent)
        #expect(AdminChangeSet(json: ["id": "c", "note": "y"])?.note == "y")
    }
}
