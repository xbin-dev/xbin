import Foundation
import Testing
@testable import XbinCore

/// AgentSwitchWords is a port of web/agent-switch-words.js (D361): the
/// vectors are that module's own output over a corpus of GET
/// /agent/signins?session= answers (native/tools/switch-words.mjs; `make
/// js-test` fails while they are stale) — the agent screen's sign-in menu
/// says exactly what the Agent tab's says. The words the vectors don't
/// carry are held to the web module's source itself.
@Suite struct AgentSigninSwitchTests {
    let v: JSONValue
    let now: Date

    init() throws {
        v = try Resources.json("switch-words.json")
        now = Date(timeIntervalSince1970: (v["now"]?.doubleValue ?? 0) / 1000)
    }

    private func meter(_ j: JSONValue?) -> AgentSwitchWords.Meter? {
        guard let j, !j.isNull else { return nil }
        return AgentSwitchWords.Meter(label: j["label"]?.stringValue ?? "", amount: j["amount"]?.stringValue ?? "", tone: j["tone"]?.stringValue ?? "")
    }

    @Test func words() throws {
        let states = try #require(v["states"]?.objectValue)
        #expect(Set(states.keys) == Set(AgentSwitchWords.states.keys))
        for (k, w) in states { #expect(AgentSwitchWords.states[k] == w.stringValue, "\(k)") }
        #expect(AgentSwitchWords.fresh == v["fresh"]?.stringValue)
    }

    /// Every case: the menu the web draws from that answer, row by row — and none from an older xbind's.
    @Test func menus() throws {
        let cases = try #require(v["cases"]?.arrayValue)
        #expect(cases.count >= 4)
        for c in cases {
            let name = c["name"]?.stringValue ?? "?"
            let got = AgentSwitchWords.menu(SigninSwitch(json: c["switch"]), provider: c["provider"]?.stringValue ?? "The agent", now: now)
            guard let want = c["menu"], !want.isNull else { #expect(got == nil, "\(name): no menu"); continue }
            let m = try #require(got, "\(name): a menu")
            let rows = want["rows"]?.arrayValue ?? []
            #expect(m.rows.count == rows.count, "\(name): rows")
            for (r, w) in zip(m.rows, rows) {
                let id = "\(name) \(w["use"]?.stringValue ?? "")"
                #expect(r.use == w["use"]?.stringValue, "\(id): use")
                #expect(r.label == w["label"]?.stringValue, "\(id): label")
                #expect(r.kind == w["kind"]?.stringValue, "\(id): kind")
                #expect(r.plan == w["plan"]?.stringValue, "\(id): plan")
                #expect(r.meter == meter(w["meter"]), "\(id): meter")
                #expect(r.state == w["state"]?.stringValue, "\(id): state")
                #expect(r.note == w["note"]?.stringValue, "\(id): note")
                #expect(r.why == w["why"]?.stringValue, "\(id): why")
                #expect(r.checked == w["checked"]?.boolValue, "\(id): checked")
                #expect(r.disabled == w["disabled"]?.boolValue, "\(id): disabled")
                let t = w["trust"].flatMap { $0.isNull ? nil : $0 }
                #expect(r.trust?.json == t, "\(id): trust")
                #expect(!r.label.contains("·") && !r.kind.contains("·") && !r.note.contains("·"), "\(id): no middot")
            }
            #expect(m.note == want["note"]?.stringValue, "\(name): note")
            #expect(m.busy == want["busy"]?.boolValue, "\(name): busy")
            #expect(m.fixed == want["fixed"]?.stringValue, "\(name): fixed")
        }
        // a sub-agent's (or a scheduled job's run): no rows, the reason said in their place
        #expect(cases.contains { !($0["menu"]?["fixed"]?.stringValue ?? "").isEmpty && $0["menu"]?["rows"]?.arrayValue?.isEmpty == true })
    }

    /// What waits for the turn's end, on more tiles, with another sign-in, or both: the web's words.
    @Test func whatWaits() throws {
        let cases = try #require(v["waits"]?.arrayValue)
        #expect(cases.count >= 8)
        for c in cases {
            let w = RestartWords(tiles: c["tiles"]?.arrayValue?.count ?? 0, use: c["signin"]?["use"]?.stringValue ?? "", name: c["signin"]?["name"]?.stringValue ?? "")
            let says = c["says"]
            #expect([w.line, w.now, w.title, w.body, w.ok, RestartWords.cancel] == ["line", "now", "title", "body", "ok", "cancel"].map { says?[$0]?.stringValue ?? "?" })
        }
    }

    /// A past session that went on, and the one a conversation goes on from: the words of the web's views.
    @Test func whereItWentOn() throws {
        let web = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../../../../web")
        let tiles = try String(contentsOf: web.appendingPathComponent("agent-tiles.js"), encoding: .utf8), fold = try String(contentsOf: web.appendingPathComponent("agent-fold.js"), encoding: .utf8)
        #expect(tiles.contains(">\(RestartWords.wentOn)<") && tiles.contains(">\(RestartWords.openLater)<") && fold.contains("'\(RestartWords.openEarlier)'"))
    }

    /// The server's `ok` alone decides; a trust row is choosable only while trusting is allowed (the web's own cases).
    @Test func serverDecides() throws {
        func sw(_ s: String) throws -> SigninSwitch? { SigninSwitch(json: try JSONValue(parsing: s)) }
        let off = try #require(AgentSwitchWords.menu(try sw(#"{"options":[{"use":"si_x","source":"saved","name":"X","ok":false,"state":"trust","trust":{"tile":"a","allowed":false}}]}"#)))
        #expect(off.rows[0].disabled && off.rows[0].trust == nil)
        let flipped = try #require(AgentSwitchWords.menu(try sw(#"{"options":[{"use":"si_x","source":"saved","name":"X","ok":true},{"use":"si_y","source":"saved","name":"Y","ok":false}]}"#)))
        #expect(flipped.rows.map(\.disabled) == [false, true])
        #expect(flipped.rows[1].state == "unavailable" && flipped.rows[1].note == AgentSwitchWords.states["unavailable"])
        // a name-less saved sign-in is called by its id; an unknown kind is said as itself
        let bare = try #require(AgentSwitchWords.menu(try sw(#"{"options":[{"use":"si_z","source":"saved","kind":"odd","ok":true}]}"#)))
        #expect(bare.rows[0].label == "si_z" && bare.rows[0].kind == "odd")
    }

    /// What choosing a row does on the app: nothing, the trust question on the web, after the turn, or now.
    @Test func choices() throws {
        let cases = try #require(v["cases"]?.arrayValue)
        let idle = try #require(AgentSwitchWords.menu(SigninSwitch(json: cases[0]["switch"]), provider: "Claude Code", now: now))
        let row = { (use: String) in idle.rows.first { $0.use == use }! }
        #expect(AgentSwitchWords.choose(row("si_1"), in: idle) == .none) // in use
        #expect(AgentSwitchWords.choose(row("si_3"), in: idle) == .none) // refused
        #expect(AgentSwitchWords.choose(row("si_4"), in: idle) == .none) // expired
        #expect(AgentSwitchWords.choose(row("si_5"), in: idle) == .trustOnWeb)
        #expect(AgentSwitchWords.choose(row("si_2"), in: idle) == .restart("si_2"))
        #expect(AgentSwitchWords.choose(row("home"), in: idle) == .restart(SigninSwitch.home))
        let busy = try #require(AgentSwitchWords.menu(SigninSwitch(json: cases[1]["switch"]), provider: "Codex", now: now))
        #expect(busy.busy)
        #expect(AgentSwitchWords.choose(try #require(busy.rows.first { $0.use == "connector" }), in: busy) == .afterTurn(SigninSwitch.connector))
        #expect(AgentSwitchWords.choose(try #require(busy.rows.first { $0.use == "si_6" }), in: busy) == .none) // home-first
        // the screen's live turn state wins over the menu's, read earlier
        #expect(AgentSwitchWords.choose(try #require(busy.rows.first { $0.use == "si_7" }), in: busy, busy: false) == .restart("si_7"))
        #expect(AgentSwitchWords.choose(row("si_2"), in: idle, busy: true) == .afterTurn("si_2"))
        // the anchor names the one in use; signed out: none
        #expect(idle.current?.use == "si_1" && busy.current?.label == "Codex's own login")
        let out = try #require(AgentSwitchWords.menu(SigninSwitch(json: cases[2]["switch"]), provider: "Gemini CLI", now: now))
        #expect(out.current == nil)
    }

    /// The wire: the whole GET answer with `switch` and without (an older xbind's, or no ?session=).
    @Test func wire() throws {
        let cases = try #require(v["cases"]?.arrayValue)
        let sw = try #require(cases[1]["switch"])
        let answer = JSONValue.object(["available": .bool(true), "harnesses": .array([]), "switch": sw])
        let list = SignInsList(json: answer)
        let s = try #require(list.sessionSwitch)
        #expect(s == SigninSwitch.of(answer))
        #expect(s.session == "s2" && s.harness == "codex" && s.current == SigninSwitch.home && s.busy && s.conversation == "new")
        #expect(s.why == "Codex can't reopen this conversation")
        #expect(s.options.map(\.use) == ["si_6", "si_7", "home", "connector"])
        let home = s.options[2]
        #expect(home.current && !home.ok && home.source == "home" && home.usage?.account?.label == "ChatGPT Plus")
        #expect(s.options[0].state == "home-first" && s.options[0].kind == "api-key" && !s.options[0].isDefault)
        let first = try #require(SigninSwitch(json: cases[0]["switch"]))
        #expect(first.options[0].isDefault && first.options[4].trust?.tile == "apps/crm" && first.options[4].trust?.editors == ["carol"])
        #expect(first.options[4].trust?.allowed == true && first.options[4].trust?.ownerKind == "person" && first.fixed == "")
        let sub = try #require(cases.lazy.compactMap { SigninSwitch(json: $0["switch"]) }.first { !$0.fixed.isEmpty })
        #expect(sub.options.isEmpty && sub.current == SigninSwitch.connector)

        let older = try JSONValue(parsing: #"{"available":true,"harnesses":[{"id":"claude","signins":[{"id":"si_1","name":"Personal","default":true}]}]}"#)
        #expect(SignInsList(json: older).sessionSwitch == nil && SigninSwitch.of(older) == nil)
        #expect(SignInsList(json: older).harnesses.first?.signins.first?.id == "si_1")
        #expect(SigninSwitch.of(try JSONValue(parsing: #"{"switch":null}"#)) == nil)
        #expect(SigninSwitch.of(try JSONValue(parsing: #"{"switch":{"session":"s","options":"no"}}"#)) == nil)
        #expect(SigninSwitch.of(nil) == nil)
        // leniently: an entry that isn't an object is no option; a usage with no key is no snapshot
        let odd = try #require(SigninSwitch.of(try JSONValue(parsing: #"{"switch":{"options":[1,null,{"use":"si_1","source":"saved","ok":true,"usage":{"harness":"claude"},"extra":true}]}}"#)))
        #expect(odd.options.count == 1 && odd.options[0].usage == nil && odd.current == "" && !odd.busy)
    }

    @Test func route() {
        let r = DelegateRoute.signins(session: "a b/c")
        #expect(r.method == "GET" && r.path == "/api/xbin/agent/signins?session=a%20b%2Fc")
        #expect(SigninSwitch.home == "home" && SigninSwitch.connector == "connector")
    }

    /// The words the vectors don't carry, held to web/agent-switch-words.js's own source: each Swift word is
    /// one of its string literals, and its SWITCH has no word the port lacks.
    @Test func webWords() throws {
        let src = URL(fileURLWithPath: #filePath).deletingLastPathComponent().appendingPathComponent("../../../../../../web/agent-switch-words.js")
        let js = try String(contentsOf: src, encoding: .utf8)
        func literal(_ w: String) -> Bool { js.contains("'\(w)'") || js.contains("\"\(w)\"") || js.contains("`\(w)`") }
        let W = AgentSwitchWords.self
        for w in [W.title, W.homeKind, W.connector, W.connectorKind, W.inUse, W.fresh, W.busy, W.add, W.list, W.cancel, W.switchNow,
                  W.confirmBody, W.confirmOk, W.home("${provider}"), W.pending("${label}"), W.confirmTitle("${label}")] {
            #expect(literal(w), "\(w)")
        }
        for (k, w) in W.kinds { #expect(js.contains("'\(k)': '\(w)'"), "\(k)") }
        for (k, w) in W.states { #expect(js.contains("\(k.contains("-") ? "'\(k)'" : k): '\(w)'"), "\(k)") }
        // SWITCH's own keys (two-space indented in its frozen object): every one is ported (`now` is `switchNow`)
        let start = try #require(js.range(of: "export const SWITCH = Object.freeze({"))
        let end = try #require(js.range(of: "\n});", range: start.upperBound..<js.endIndex))
        let block = String(js[start.upperBound..<end.lowerBound])
        let re = try NSRegularExpression(pattern: "^  ([A-Za-z]+):", options: .anchorsMatchLines)
        let keys = re.matches(in: block, range: NSRange(block.startIndex..., in: block)).compactMap { Range($0.range(at: 1), in: block).map { String(block[$0]) } }
        #expect(Set(keys) == ["title", "kinds", "home", "homeKind", "connector", "connectorKind", "inUse", "states", "fresh", "busy", "add", "list",
                              "pending", "cancel", "now", "confirmTitle", "confirmBody", "confirmOk"], "a word added to the web's SWITCH: port it")
    }

    /// The app's own: the anchor's words, a sub-agent's and a signed-out session's too; the web tab's link.
    @Test func anchorAndAppWords() throws {
        let cases = try #require(v["cases"]?.arrayValue)
        let sw = { (i: Int) in try #require(SigninSwitch(json: cases[i]["switch"])) }
        let menu = { (s: SigninSwitch, p: String) in try #require(AgentSwitchWords.menu(s, provider: p, now: self.now)) }
        let a0 = try sw(0), a1 = try sw(1), a2 = try sw(2)
        #expect(AgentSwitchWords.anchor(a0, menu: try menu(a0, "Claude Code"), provider: "Claude Code") == ("Personal", "token"))
        #expect(AgentSwitchWords.anchor(a1, menu: try menu(a1, "Codex"), provider: "Codex") == ("Codex's own login", "in this home"))
        #expect(AgentSwitchWords.anchor(a2, menu: try menu(a2, "Gemini CLI"), provider: "Gemini CLI") == ("Sign in with", ""))
        // a sub-agent's (no rows): what `current` names
        var sub = try #require(cases.lazy.compactMap { SigninSwitch(json: $0["switch"]) }.first { !$0.fixed.isEmpty })
        let subMenu = try menu(sub, "Claude Code")
        #expect(subMenu.rows.isEmpty && subMenu.fixed == sub.fixed)
        #expect(AgentSwitchWords.anchor(sub, menu: subMenu, provider: "Claude Code") == ("Workspace models", "the workspace's LLM connector"))
        sub.current = SigninSwitch.home
        #expect(AgentSwitchWords.anchor(sub, menu: subMenu, provider: "Claude Code") == ("Claude Code's own login", "in this home"))
        sub.current = "si_9"
        #expect(AgentSwitchWords.anchor(sub, menu: subMenu, provider: "Claude Code") == ("your saved sign-in", ""))
        sub.current = "none"
        #expect(AgentSwitchWords.anchor(sub, menu: subMenu, provider: "Claude Code").label == "Sign in with")
        #expect(AgentSwitchWords.freshTitle("Work") == "Switch to Work?" && AgentSwitchWords.freshOk == "Switch")
        #expect(AgentSwitchWords.webPath(tile: "apps/my crm", session: "9c1e&x") == "/?tile=apps%2Fmy%20crm&session=9c1e%26x")
    }

    @Test func noMiddots() {
        let W = AgentSwitchWords.self
        let all = [W.title, W.homeKind, W.connector, W.connectorKind, W.inUse, W.fresh, W.busy, W.add, W.list, W.cancel, W.switchNow, W.confirmBody,
                   W.confirmOk, W.trustOnWeb, W.home("Codex"), W.pending("Work"), W.confirmTitle("Work"),
                   W.freshTitle("Work"), W.freshOk, W.leaveCancels, W.openOnWeb, W.savedUnnamed] + Array(W.kinds.values) + Array(W.states.values)
        for w in all { #expect(!w.contains("·"), "\(w)") }
    }
}
