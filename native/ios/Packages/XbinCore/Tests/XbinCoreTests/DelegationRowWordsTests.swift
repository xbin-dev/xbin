import Foundation
import Testing
@testable import XbinCore

/// RowWords is a port of the web chrome's /vendor/agent-row-words.js (D266):
/// the vectors are that module's own output over a corpus of requests of
/// every kind (native/tools/delegation-words.mjs --start-words: `rowAllow`,
/// `rowDeny`) — which Allow a row of Needs you offers, its Deny, what it
/// sends (the sheet's Allow as it first shows: the generator checks that
/// too) and the app's own fit. Also the rows of sessions that wait for
/// their person's sign-in, and the saved sign-ins as the app names them
/// (D267: `signinRows`, `signins`).
@Suite struct DelegationRowWordsTests {
    let v: JSONValue
    let now: Date
    let utc = TimeZone(identifier: "UTC")!

    init() throws {
        v = try Resources.json("start-words.json")
        now = try #require(DelegateTime.date(v["now"]))
    }

    private func s(_ j: JSONValue?, _ k: String) -> String { j?[k]?.stringValue ?? "" }
    private func strings(_ j: JSONValue?) -> [String] { (j?.arrayValue ?? []).compactMap(\.stringValue) }

    @Test func rowAllow() throws {
        let cases = try #require(v["rowAllow"]?.arrayValue)
        #expect(cases.count >= 50)
        var allowed = Set<String>()
        for c in cases {
            let r = try #require(DelegateRequest(json: c["json"]))
            let id = r.id
            let got = RowWords.rowAllow(r)
            let want = c["allow"]
            if let want, !want.isNull {
                let a = try #require(got, "\(id): the web's row allows it")
                allowed.insert(a.kind)
                #expect(a.kind == s(want, "kind") && a.title == s(want, "title") && a.label == s(want, "label") && a.spoken == s(want, "spoken"), "\(id): \(a.kind) \(a.title) \(a.label)")
                #expect(a.chips == strings(want["chips"]) && a.line == s(want, "line") && a.parts == strings(want["parts"]), "\(id): \(a.chips) \(a.line) \(a.parts)")
                #expect(a.textLabel == s(want, "textLabel") && a.text == s(want, "text") && a.empty == s(want, "empty") && a.byXbin == want["byXbin"]?.boolValue, "\(id)")
                #expect(a.body == want["body"] && a.seenText == want["seenText"]?.boolValue, "\(id): \(a.body)")
                // the saved sign-in's tick the web's row carries (D267): marked here, and never the app's row
                let ticks = want["tick"].map { !$0.isNull } ?? false
                #expect(a.tick == ticks && (!ticks || RowWords.appRowAllow(r) == nil), "\(id): tick \(a.tick)")
                // the sign-in its Start accepts (D268): the sheet's warning on the row — and the app's row has it too
                if let ws = want["signin"], !ws.isNull {
                    let got = try #require(a.signin, "\(id): the row's warning")
                    #expect(got == RowSignin(id: s(ws, "id"), name: s(ws, "name"), fact: s(ws, "fact"), risk: s(ws, "risk")), "\(id): \(got)")
                    #expect(RowWords.appRowAllow(r)?.signin == got || !StartWords.appRowFits(a.text), "\(id): the app's row warns as the web's")
                } else {
                    #expect(a.signin == nil, "\(id): no warning")
                }
                // what the row's Allow sends: its body with all of its text on screen — the sheet's Allow as it first shows
                let body = RowWords.rowBody(a)
                #expect(body == c["rowBody"], "\(id): \(body)")
                let pick = r.kind == .session ? StartWords.pickOf(r) : nil
                #expect(a.standing == s(want, "standing"), "\(id): standing")
                let sheet = StartWords.sheetBody(r, pick: pick, onScreen: StartWords.rowSeen(text: a.text, standing: a.standing, all: true),
                                                 base: DelegationWords.approveBody(pick.map { StartWords.picked(r, $0) } ?? r, choice: .once))
                #expect(sheet == body, "\(id): the sheet sends \(sheet)")
            } else {
                #expect(got == nil, "\(id): Deny and Review… only, the web's row says (\(got?.kind ?? ""))")
            }
            // the app's own gate: the whole text on a phone's row, with what this xbind takes
            #expect((RowWords.appRowAllow(r) != nil) == c["app"]?.boolValue, "\(id): the app's row")
            #expect(RowWords.rowDeny(kind: "request", review: true, request: r) == s(c, "deny"), "\(id): Deny")
            #expect(StartWords.boundText(r) == s(c, "boundText"), "\(id): the bound text")
            #expect(StartWords.signinDecision(r) == c["signinDecision"]?.boolValue, "\(id): signinDecision")
            #expect(StartWords.askedParts(created: r.created, expires: r.expires, replaces: r.replaces != nil, now: now, zone: utc) == strings(c["parts"]), "\(id): parts")
        }
        #expect(allowed == ["call", "template", "web", "mcp", "start"], "every kind a row allows is in the corpus")
        for c in v["rowDeny"]?.arrayValue ?? [] {
            let row = c["row"]
            #expect(RowWords.rowDeny(kind: s(row, "kind"), review: row?["review"]?.boolValue == true) == s(c, "deny"), "\(String(describing: row))")
        }
        #expect(RowWords.freshHome == s(v, "freshHome"))
    }

    /// The app's row asks more of its xbind than the web's: the text's
    /// length held for the kind (seen-text, and seen-text-kinds but for a
    /// start), and a start it could hold to what the row shows.
    @Test func appRowAllowAndTakes() throws {
        let cases = try #require(v["rowAllow"]?.arrayValue)
        func req(_ id: String) throws -> DelegateRequest { try #require(DelegateRequest(json: cases.first { $0["json"]?["id"]?.stringValue == id }?["json"])) }
        let call = try req("rq_row_call"), start = try req("rq_row_start"), web = try req("rq_row_web"), mcp = try req("rq_row_mcp")
        let before: Set<String> = ["seen-text", "seen-session", "retry-continue", "device-message"] // v0.3.86 before D266
        for r in [call, web, mcp] {
            #expect(RowWords.appRowAllow(r) != nil && RowWords.appRowAllow(r, takes: before) == nil, "\(r.id): only where xbind holds its text's length")
            #expect(RowWords.appRowAllow(r, takes: []) == nil)
        }
        #expect(RowWords.appRowAllow(start, takes: before) != nil, "a start's brief was always held (D252)")
        #expect(RowWords.appRowAllow(start, takes: []) == nil, "nor on an xbind that takes no length at all")
        // the sheet's body: the bound text's length only where xbind takes it — so an older xbind is never sent what it reads strictly
        let old = StartWords.sheetBody(call, pick: nil, onScreen: call.body, base: DelegationWords.approveBody(call), takes: before)
        #expect(old == ["grant": "once"])
        let now = StartWords.sheetBody(call, pick: nil, onScreen: call.body, base: DelegationWords.approveBody(call))
        #expect(now["knows"] == ["seen-text"] && now["seen"]?["textLen"] == .int(Int64(call.body.utf8.count)))
        #expect(StartWords.currentTakes.contains("seen-text-kinds") && StartWords.seenTextKinds == "seen-text-kinds")
        // a long text is the sheet's on a phone: its row shows it whole or not at all
        let long = try req("rq_row_call_long")
        #expect(RowWords.rowAllow(long) != nil && RowWords.appRowAllow(long) == nil)
    }

    /// A request that replaced an earlier one (D265): xbind's sentence as it
    /// is, the row's own words among its parts; the one it replaced says so.
    @Test func replaced() throws {
        let r = try #require(DelegateRequest(json: ["id": "rq_n", "kind": "call", "state": "pending", "created": "2026-11-16T10:14:00Z",
                                                    "replaces": ["id": "rq_o", "created": "2026-11-16T10:00:00Z", "line": "This replaces an earlier request from your agent, which is now withdrawn: nothing you allowed for that one carries over."]]))
        #expect(r.replaces?.id == "rq_o" && r.replaces?.line.hasPrefix("This replaces an earlier request") == true && r.replaces?.created != nil)
        let need = try #require(AgentNeed.rows(requests: [r], changesets: [], now: now, zone: utc).first)
        #expect(need.parts.last == "replaces an earlier request" && !need.parts.contains { $0.contains("·") })
        let old = try #require(DelegateRequest(json: ["id": "rq_o", "kind": "call", "state": "withdrawn", "replacedBy": "rq_n"]))
        #expect(DelegationWords.settled(old) == "Replaced by your agent with a newer request")
        #expect(DelegateRequest(json: ["id": "x", "replaces": "rq_o"])?.replaces == nil, "only xbind's object is read")
        let set = try #require(AdminChangeSet(json: ["id": "cs_n", "state": "proposed", "replaces": ["id": "cs_o", "line": "This replaces an earlier proposal from your agent, which is now withdrawn."]]))
        #expect(set.replaces?.line == "This replaces an earlier proposal from your agent, which is now withdrawn.")
        let c = try #require(AgentNeed.rows(requests: [], changesets: [set], now: now, zone: utc).first)
        #expect(c.deny == "Reject" && c.allow == nil, "a proposal: Reject and Review… only")
    }

    /// A session the person's agent started that waits for their sign-in:
    /// its row, the web's words (D267).
    @Test func signinRows() throws {
        let b = try #require(v["signinRows"])
        let want = b["rows"]?.arrayValue ?? []
        var got: [BatchRow] = []
        for s in b["sessions"]?.arrayValue ?? [] { if let row = StartWords.signinRow(s) { got.append(row) } }
        #expect(got.count == want.count && got.count >= 4, "\(got.map(\.id))")
        for w in want {
            let id = s(w, "id")
            let row = try #require(got.first { $0.id == id }, "\(id)")
            #expect(row.kind == "session" && row.tile == s(w, "tile") && row.title == s(w, "title"), "\(id): \(row.title)")
            #expect(row.chips == strings(w["chips"]) && row.parts == strings(w["parts"]) && row.action == s(w, "action") && row.review == w["review"]?.boolValue, "\(id)")
            #expect(row.at.map { Int64(($0.timeIntervalSince1970 * 1000).rounded()) } == w["at"]?.intValue, "\(id): at")
        }
    }

    /// The saved sign-ins: which one a session's card offers (D267: never
    /// mint beside a usable one), and a refused one said as refused.
    @Test func savedSignIns() throws {
        let w = try #require(v["signins"])
        let list = SavedSignIns.list(w["json"])
        #expect(list.count == 5)
        for h in w["harnesses"]?.arrayValue ?? [] {
            let id = s(h, "id")
            #expect((SavedSignIns.usable(list, harness: id, now: now)?.id ?? "") == s(h, "usable"), "\(id): usable")
            for sg in h["signins"]?.arrayValue ?? [] {
                let one = try #require(list.first { $0.id == s(sg, "id") })
                #expect(one.harness == id && one.refusedWords(now: now, zone: utc) == s(sg, "refused"), "\(one.id): \(one.refusedWords(now: now, zone: utc))")
            }
        }
        for pair in w["days"]?.arrayValue ?? [] {
            let ms = pair[0]?.doubleValue ?? 0
            #expect(SavedSignIns.dayWords(ms > 0 ? Date(timeIntervalSince1970: ms / 1000) : nil, now: now, zone: utc) == pair[1]?.stringValue, "\(ms)")
        }
        let here: JSONValue = ["harnesses": [["id": "claude", "here": ["inject": false, "why": "the tile's source isn't only yours", "trust": ["tile": "apps/crm"]]], ["id": "codex"]]]
        #expect(SavedSignIns.here(here, harness: "claude") == SavedSignIns.Here(inject: false, why: "the tile's source isn't only yours", trust: true))
        #expect(SavedSignIns.here(here, harness: "codex") == nil && DelegateRoute.signins(tile: "apps/crm").path == "/api/xbin/agent/signins?tile=apps%2Fcrm")
    }
}
