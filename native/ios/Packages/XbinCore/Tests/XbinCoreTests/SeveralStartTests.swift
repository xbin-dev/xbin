import Foundation
import Testing
@testable import XbinCore

/// A tile agent's start on several tiles, as its person approves it in the
/// app: the rows and their ticks, what is sent, what it is called, and that
/// neither a row of Needs you nor a notification ever allows one.
@Suite struct SeveralStartTests {
    static let orders = #"{"tile":"apps/orders","name":"Orders","level":"write","owner":"user:ana","first":true}"#
    static let shop = #"{"tile":"apps/shop","name":"Shop","reason":"It lists the invoices","level":"write","others":["bob","ann","eve"]}"#
    static let stock = #"{"tile":"apps/stock","level":"write","trusted":true,"others":["bob"],"working":1}"#
    static let question = #"{"tile":"apps/shop","name":"Shop","basis":"b1","ownerKind":"person","owner":"bob","editors":["bob","ann"],"past":["eve"],"allowed":true}"#
    static let choices = #"{"harnesses":[{"id":"claude","name":"Claude Code","defaultMode":"auto","modes":[{"id":"auto","asks":false}],"models":[{"id":"sonnet"}],"signIn":"needed","signInId":"si_1"},{"id":"codex","name":"Codex","defaultMode":"auto","modes":[{"id":"auto","asks":false}],"models":[{"id":""}]}]}"#

    static func start(_ tiles: [String], state: String = "pending", session: String = "", more: String = "") throws -> DelegateRequest {
        let json = #"{"id":"rq_1","kind":"session","method":"POST","target":"xbin/term/sessions","tile":"apps/orders","tiles":["apps/orders","apps/shop","apps/stock"],"user":"ana","state":"\#(state)","preview":{"session":{"tile":"apps/orders","provider":"claude","providerName":"Claude Code","mode":"auto","asks":false,"model":"sonnet","net":"internet","prompt":"Goal: one API.","choices":\#(choices),"signInId":"si_1","signIn":"needed","signInWithStart":true,"tiles":[\#(tiles.joined(separator: ","))]\#(session)}}\#(more)}"#
        return try #require(DelegateRequest(json: try JSONValue(parsing: json)))
    }
    static func three(_ session: String = "") throws -> DelegateRequest { try start([orders, shop, stock], session: session) }

    @Test func theRowsAndTheirTicks() throws {
        let r = try Self.three(), rows = SeveralWords.tiles(r)
        #expect(r.tiles.count == 3 && rows.map(\.tile) == ["apps/orders", "apps/shop", "apps/stock"] && rows.map(\.name) == ["Orders", "Shop", "Stock"])
        #expect(SeveralWords.facts(rows[0]) == ["starts here"])
        #expect(SeveralWords.facts(rows[1]) == ["bob and 2 more can change it"] && SeveralWords.othersSpoken(rows[1]) == "bob, ann and eve can change it")
        #expect(SeveralWords.facts(rows[2]) == ["bob can change it", "an agent works there now"] && SeveralWords.othersSpoken(rows[2]) == "bob can change it, you trust it")
        #expect(rows.map { SeveralWords.ticks($0, continuing: false) } == [false, true, true])
        #expect(SeveralWords.left(rows, without: ["apps/orders", "apps/stock"]) == ["apps/orders", "apps/shop"], "the tile it starts in stays")
        #expect(SeveralWords.left(rows, without: []) == ["apps/orders", "apps/shop", "apps/stock"])
        // read again for fewer: the request goes on asking for all three
        #expect(try StartWords.sheetHeading(SeveralWords.drawn(Self.start([Self.orders, Self.shop]), for: ["apps/orders", "apps/shop"])).plain == "Start an agent on 2 tiles?")
        #expect(try StartWords.sheetHeading(SeveralWords.drawn(Self.start([]), for: ["apps/orders"])).plain == "Start a tile agent in Orders?")
        // one tile: nothing of this
        #expect(SeveralWords.tiles(try Self.start([Self.orders])) == [])
        #expect(SeveralWords.tiles(start: .null) == [])
    }

    /// What a session has already keeps its row and has no tick; a new one instead has none of it yet.
    @Test func alsoOneMore() throws {
        let has = Self.shop.replacingOccurrences(of: #""tile":"apps/shop""#, with: #""tile":"apps/shop","has":true"#)
        let r = try Self.start([Self.orders, has, Self.stock], session: #","continue":{"session":"ts_1","provider":"claude","tiles":["apps/orders","apps/shop"],"adds":["apps/stock"]}"#)
        let rows = SeveralWords.tiles(r)
        #expect(rows.map { SeveralWords.ticks($0, continuing: true) } == [false, false, true] && rows.map { SeveralWords.ticks($0, continuing: false) } == [false, true, true])
        #expect(SeveralWords.left(rows, without: ["apps/shop"], continuing: true).count == 3)
        let adds = SeveralWords.adds(r)
        #expect(adds == ["apps/stock"] && SeveralWords.facts(rows[2], adds: adds, continuing: true).first == "new to it" && SeveralWords.facts(rows[0], adds: adds, continuing: true) == [])
        #expect(SeveralWords.order(rows, adds: adds, continuing: true).map(\.tile) == ["apps/stock", "apps/orders", "apps/shop"] && SeveralWords.order(rows, adds: adds, continuing: false) == rows)
        #expect(DelegationWords.needTitle(r) == "Give an agent 1 more tile")
        let v = StartWords.startView(r, StartWords.pickOf(r))
        #expect(v.continuing && StartWords.sheetHeading(r, v).plain == "Give this agent 1 more tile?")
        let anew = StartWords.contChoice(StartWords.pickOf(r), r, false)
        #expect(StartWords.sheetHeading(r, StartWords.startView(r, anew)).plain == "Start an agent on 3 tiles?")
        #expect(StartWords.repick(anew, r) == anew, "read again for fewer, a new one stays a new one")
    }

    @Test func whatItIsCalled() throws {
        let r = try Self.three()
        #expect(DelegationWords.needTitle(r) == "Start an agent on 3 tiles" && StartWords.sheetHeading(r).plain == "Start an agent on 3 tiles?")
        #expect(DelegationWords.needTitle(try Self.start([Self.orders])) == "Start an agent on 3 tiles", "xbind's own list says it too")
        let again = try Self.start([Self.orders, Self.shop, Self.stock], state: "failed", more: #","failure":{"why":"x","retry":true}"#)
        #expect(StartWords.sheetHeading(again).plain == "Try again to start an agent on 3 tiles?")
        let said = DelegationWords.sessionRows(r)
        #expect(!said.modeText.contains("this tile") && !said.others.contains("this tile"))
        #expect(StartWords.startView(r, StartWords.pickOf(r)).fact == said.modeText)
        let m = try #require(DelegateRequest(json: try JSONValue(parsing: #"{"id":"rq_2","kind":"message","tile":"apps/orders","tiles":["apps/orders","apps/shop","apps/stock"],"state":"pending","preview":{"message":{"providerName":"Codex","text":"go on"}}}"#)))
        #expect(DelegationWords.needTitle(m) == "Send a message to Codex on 3 tiles" && StartWords.inPlace(m) != nil, "a message is shown whole on its row")
        #expect(DelegationWords.heading(m).plain == "Send this message to the Codex session on 3 tiles?")
        let end = try #require(DelegateRequest(json: try JSONValue(parsing: #"{"id":"rq_3","kind":"end","state":"pending","preview":{"end":{"sessions":[{"id":"ts_1","tile":"apps/orders","tiles":["apps/orders","apps/shop","apps/stock"],"kind":"agent","providerName":"Codex"}]}}}"#)))
        #expect(EndWords.rows(end)[0].place == "apps/orders and 2 more" && DelegationWords.needTitle(end) == "End your Codex session on 3 tiles")
    }

    /// Never from a row, whatever it shows; one tile's start with the same preview has its Start.
    @Test func neverFromARow() throws {
        let r = try Self.three()
        #expect(RowWords.rowAllow(r) == nil && RowWords.appRowAllow(r) == nil)
        var one = try Self.start([Self.orders])
        one.tiles = []
        #expect(RowWords.appRowAllow(one)?.label == "Start")
        let c = #","continue":{"session":"ts_1","provider":"claude","tiles":["apps/orders"],"adds":["apps/shop","apps/stock"]}"#
        let more = try Self.three(c)
        #expect(StartWords.inPlace(more) == nil && StartWords.appInPlace(more) == nil, "one tile more is a row on the sheet, never a Send here")
        var cont = try Self.start([Self.orders], session: c)
        cont.tiles = []
        #expect(StartWords.appInPlace(cont) != nil, "a follow-up on one tile as before")
        #expect(RowWords.rowDeny(kind: "request", review: true, request: r) == "Deny", "denying needs no reading")
    }

    @Test func whatIsSent() throws {
        let r = try Self.three(), pick = StartWords.pickOf(r)
        let base = DelegationWords.approveBody(StartWords.picked(r, pick), choice: .once)
        let sheet = StartWords.sheetBody(r, pick: pick, onScreen: "Goal: one API.", base: base)
        let rows = SeveralWords.tiles(r)
        #expect(SeveralWords.body(sheet, left: rows.map(\.tile), of: rows)["tiles"] == nil, "all of them: not said")
        let body = SeveralWords.body(sheet, left: ["apps/orders", "apps/shop"], of: rows)
        #expect(body["tiles"] == .array([.string("apps/orders"), .string("apps/shop")]))
        let knows = (body["knows"]?.arrayValue ?? []).compactMap(\.stringValue)
        #expect(knows.contains("tiles") && knows.contains("continue") && knows.contains("signin-with-start") && Set(knows).count == knows.count)
        #expect(body["grant"]?.stringValue == "once" && body["seen"]?["textLen"]?.intValue == 14)
        // a retry's too, with nothing it doesn't take
        let failed = try Self.start([Self.orders, Self.shop, Self.stock], state: "failed", more: #","failure":{"why":"x","retry":true},"chosen":{"provider":"claude","mode":"auto","model":"sonnet"}"#)
        let again = SeveralWords.body(StartWords.sheetBody(failed, pick: StartWords.pickOf(failed), onScreen: "", base: base), left: ["apps/orders"], of: rows)
        #expect(again["grant"] == nil && again["tiles"]?.arrayValue?.count == 1)
        #expect(DelegateRoute.request("rq_1", tiles: ["apps/orders", "apps/a b"]).path == "/api/xbin/delegate/requests/rq_1?tiles=apps%2Forders&tiles=apps%2Fa%20b")
        let apply = try JSONValue(parsing: DelegateRoute.apply("cs_1", items: [1]).body ?? Data())
        #expect(apply["knows"]?.arrayValue?.contains(.string("tiles")) == true, "a plan's line on several is drawn, a row each")
    }

    /// One question for all the tiles others can change; its answer in the approval.
    @Test func whoseCode() throws {
        let q = #"{"tile":"apps/shop","basis":"b1","tiles":[\#(Self.question),{"tile":"apps/stock","basis":"b2","ownerKind":"you","editors":["bob"],"allowed":true}]}"#
        let r = try Self.three(#","home":{"mode":"fresh","trust":\#(q)}"#)
        let t = try #require(SeveralWords.trust(r))
        #expect(t.home && t.question.tiles.map(\.tile) == ["apps/shop", "apps/stock"] && t.line == "Others can change Shop and Stock")
        #expect(t.question.tiles.map(\.said) == [["bob", "ann", "eve (before)"], ["bob"]], "everyone who can, or could, each once")
        let theirs = try #require(TileHomeQuestion(trust: JSONValue(parsing: #"{"basis":"b","ownerKind":"workspace","admin":true,"past":["adm"],"pastAdmins":["adm"],"pastMore":true}"#), tile: "a"))
        #expect(theirs.said == ["adm (was a workspace admin)", "others (before)"])
        #expect(TileHomeQuestion(trust: try JSONValue(parsing: #"{"basis":"b","ownerKind":"org","owner":"sales","editors":["bob"]}"#), tile: "a")?.said == ["org sales", "bob"])
        #expect(SeveralWords.answer(["grant": "once"], t, trusted: false) == ["grant": "once", "home": "fresh"])
        #expect(SeveralWords.answer(["grant": "once"], t, trusted: true) == ["grant": "once", "home": "trust", "shown": "signin+home", "seen": ["trust": ["b1", "b2"]]])
        let seen = SeveralWords.answer(["seen": ["net": "internet"]], t, trusted: true)["seen"]
        #expect(seen?["net"]?.stringValue == "internet" && seen?["trust"]?.arrayValue?.count == 2, "beside what else the sheet showed")
        // no home question: the sign-in alone waits for it
        let s = try #require(SeveralWords.trust(try Self.three(#","home":{"mode":"own"},"signInTrust":\#(Self.question)"#)))
        #expect(!s.home && s.question.tiles.count == 1)
        #expect(SeveralWords.answer(["grant": "once"], s, trusted: true) == ["grant": "once", "trust": true, "shown": "signin+home", "seen": ["trust": ["b1"]]])
        #expect(SeveralWords.answer(["grant": "once"], s, trusted: false) == ["grant": "once"])
        #expect(SeveralWords.trust(try Self.three()) == nil && SeveralWords.answer(["grant": "once"], nil, trusted: true) == ["grant": "once"])
        var one = try Self.start([Self.orders], session: #","home":{"mode":"fresh","trust":\#(Self.question)}"#)
        one.tiles = []
        #expect(SeveralWords.trust(one) == nil, "on one tile it is the web's, as it was")
    }

    /// The notification says how many, and offers no Allow whatever it is told.
    @Test func theNotification() throws {
        let agent = try JSONValue(parsing: #"{"v":1,"request":{"id":"0123456789abcdef01234567","kind":"session","tile":"apps/orders","tileName":"Orders","tiles":6,"offer":"once","method":"POST","target":"/api/x","body":"","bodySize":0}}"#)
        let data = try #require(AgentNoticeData(json: agent))
        let r = try #require(data.request)
        #expect(r.tiles == 6 && !AgentNotice.eligible(r))
        #expect(AgentNotice.words(kind: "session", tile: "“Orders”", tiles: 6) == "Your workspace agent wants to start an agent on 6 tiles: “Orders” and 5 more. Open to see exactly what.")
        #expect(AgentNotice.words(kind: "session", tile: "“Orders”", tiles: 1) == AgentNotice.words(kind: "session", tile: "“Orders”"))
        var prefs = AgentNotifyPrefs()
        prefs.lockAllowOnce = true
        #expect(!AgentNotice.offersAllow(AgentNotice.category(kind: "agent.approval", data: data, prefs: prefs, device: AgentNoticeDevice())))
    }

    /// Read again for the tiles left: what the person changed stands while it can still be had.
    @Test func thePickOverFewerTiles() throws {
        let r = try Self.three()
        let changed = StartWords.choose(StartWords.choose(StartWords.pickOf(r), r, field: "harness", value: "claude"), r, field: "model", value: "sonnet")
        #expect(StartWords.repick(changed, r) == changed)
        var gone = changed
        gone.model = "opus"
        #expect(StartWords.repick(gone, r).model == StartWords.pickOf(r).model, "one of the tiles left doesn't allow it")
        gone = changed
        gone.harness = "gemini"
        #expect(StartWords.repick(gone, r).harness == "claude")
        #expect(StartWords.repick(StartWords.pickOf(r), r) == StartWords.pickOf(r))
        var asWas = StartWords.pickOf(r)
        asWas.harness = "codex"
        asWas.model = ""
        #expect(StartWords.repick(asWas, r).harness == "claude", "what nobody changed is what xbind preselects now")
        #expect(!StartWords.startView(r, changed).remember.shown, "nothing of a start on several is kept for a tile")
    }

    /// A plan's line on several: how many on its row once decided, and its tiles seen before it is applied.
    @Test func aPlansLine() throws {
        let set = try #require(AdminChangeSet(json: try JSONValue(parsing: #"{"id":"pl_1","plan":true,"state":"proposed","items":[{"n":1,"kind":"tile.create","args":{"path":"apps/new"},"line":"Create it"},{"n":2,"kind":"agent.start","args":{"tile":"apps/orders"},"line":"Start it","start":{"tile":"apps/orders","provider":"claude","tiles":[\#(Self.orders),\#(Self.shop)]}},{"n":3,"kind":"agent.start","args":{"tile":"apps/x"},"line":"Start it","start":{"tile":"apps/x","provider":"claude"}}]}"#)))
        #expect(SeveralWords.planKeys(set, [1, 2, 3]) == ["2 apps/orders", "2 apps/shop"] && SeveralWords.planKeys(set, [1, 3]) == [])
        let rows = PageWords.lines(of: set)
        #expect(PageWords.rowParts(rows[1])?.els.first?.text == "and 1 more tile" && PageWords.rowParts(rows[2])?.els.first?.text == "claude")
    }

    @Test func itsRowSaysWhatItIsCalled() throws {
        let r = try Self.three(#","name":"Orders by customer id""#)
        #expect(StartWords.batch(requests: [r], failed: []).first?.parts.first == "Orders by customer id")
        let need = AgentNeed.rows(requests: [r], changesets: []).first
        #expect(need?.parts.first == "Orders by customer id" && need?.allow == nil && need?.inline == nil && need?.deny == "Deny")
        let waits = StartWords.signinRow(["id": "ts_1", "cwd": "apps/orders", "tiles": ["apps/orders", "apps/shop"], "provider": "claude", "needsSignin": true, "origin": "agent"])
        #expect(waits?.title == "Claude Code on apps/orders and 1 more needs you to sign in")
    }
}

private extension TileHomeQuestion {
    /// Who can change it, in words.
    var said: [String] { can.map { $0.who + ($0.via.isEmpty ? "" : " through \($0.via)") + $0.was } }
}
