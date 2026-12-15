import Foundation
import Testing
@testable import XbinCore

/// Settings → Sign-ins (D340, the app's half): `GET /agent/signins` read
/// leniently, the web's words for a row (kindWords, expiryWords, the
/// refusal), why nothing can be saved (whyNot), the routes' bodies, and
/// what each answer comes to — a guided sign-in's 409 asks for the code
/// again, elsewhere it is a refusal in xbind's words. The words were
/// checked against web/agent-signins.js's own functions.
@Suite struct SignInsManagerTests {
    let utc = TimeZone(identifier: "UTC")!
    let now = Date(timeIntervalSince1970: 1_797_336_000) // 2026-12-15 12:00 UTC
    var nowMs: Int64 { Int64(now.timeIntervalSince1970 * 1000) }
    let day: Int64 = 86_400_000

    func parse(_ s: String) throws -> JSONValue { try JSONValue(parsing: s) }

    @Test func readsTheList() throws {
        let j = try parse("""
        {"available":true,"vault":"open","policy":{"enabled":true,"trust":{"allowed":true}},"admin":true,
         "notice":{"at":1,"text":"Your saved sign-in Work was removed by root."},
         "harnesses":[
          {"id":"claude","name":"Claude Code","guided":true,"login":"claude auth login","max":8,
           "keys":[{"env":"CLAUDE_CODE_OAUTH_TOKEN","label":"Claude subscription token (claude setup-token)","kind":"setup-token"},
                   {"env":"ANTHROPIC_API_KEY","label":"Anthropic API key","kind":"api-key"}],
           "signins":[{"id":"si_2","harness":"claude","name":"Spare","kind":"api-key","createdAt":\(nowMs - 3 * day)},
                      {"id":"si_1","name":"Work","kind":"setup-token","default":true,"createdAt":\(nowMs - 10 * day),"lastUsedAt":\(nowMs - day),
                       "expiresAt":\(nowMs + 355 * day),"refusedAt":0,"refused":""}]},
          {"id":"codex","name":"Codex","login":"codex login","keys":[{"label":"OpenAI API key","kind":"api-key"}],"signins":[]},
          {"name":"no id"}],
         "flows":[{"id":"sf_1","harness":"claude","url":"https://claude.com/cai/oauth/authorize?x=1","paste":true,"expiresAt":1}]}
        """)
        let l = SignInsList(json: j)
        #expect(l.available && l.whyNot.isEmpty && !l.unisolated)
        #expect(l.notice == "Your saved sign-in Work was removed by root.")
        #expect(l.harnesses.map(\.id) == ["claude", "codex"])
        let c = try #require(l.harness("claude"))
        #expect(c.guided && c.canPaste && c.max == 8 && c.canAdd && c.login == "claude auth login")
        #expect(c.signins.map(\.id) == ["si_1", "si_2"]) // the default first
        let work = c.signins[0]
        #expect(work.harness == "claude" && work.isDefault && work.kind == "setup-token" && work.refusedAt == nil)
        #expect(work.createdAt == Date(timeIntervalSince1970: Double(nowMs - 10 * day) / 1000))
        #expect(c.signins[1].lastUsedAt == nil)
        let x = try #require(l.harness("codex"))
        #expect(!x.guided && x.max == 8 && x.signins.isEmpty) // no max: xbind's 8
        #expect(l.flows == [SignInsList.Flow(id: "sf_1", harness: "claude", url: "https://claude.com/cai/oauth/authorize?x=1", paste: true)])
        #expect(l.all.map(\.id) == ["si_1", "si_2"])
    }

    @Test func readsLeniently() throws {
        let l = SignInsList(json: try parse(#"{"harnesses":"x","flows":[{"url":"https://a"}]}"#))
        #expect(!l.available && l.harnesses.isEmpty && l.flows.isEmpty && l.whyNot == "This workspace keeps no saved sign-ins.")
        #expect(SignInsList(json: nil).whyNot == "This workspace keeps no saved sign-ins.")
        // a full harness is one that can't take another
        let full = SignInsList(json: try parse(#"{"available":true,"harnesses":[{"id":"c","max":1,"signins":[{"id":"a"}]}]}"#))
        #expect(full.harness("c")?.canAdd == false)
    }

    /// web/agent-signins.js `whyNot`, case by case.
    @Test func whyNot() throws {
        func w(_ s: String) throws -> String { SignInsList(json: try parse(s)).whyNot }
        #expect(try w(#"{"available":false,"why":"saved sign-ins need sandboxes"}"#) == "saved sign-ins need sandboxes")
        #expect(try w(#"{"available":true,"policy":{"enabled":false}}"#) == "Saving sign-ins is switched off for this workspace — a workspace admin can switch it on.")
        #expect(try w(#"{"available":true,"policy":{"enabled":false,"locked":true}}"#) == "Saving sign-ins is switched off for this workspace by its host.")
        #expect(try w(#"{"available":true,"vault":"sealed","policy":{"enabled":true}}"#) == "The workspace vault is sealed: saved sign-ins can be used and changed again once an admin unseals it.")
        #expect(try w(#"{"available":true,"vault":"locked"}"#) == "The workspace vault is not set up yet, and a sign-in is never kept unsealed — an admin sets the vault up first.")
        #expect(try w(#"{"available":true,"vault":"plaintext","policy":{"enabled":true}}"#) == "")
    }

    @Test func rowWords() throws {
        #expect(SignInWords.kind("setup-token") == "subscription token" && SignInWords.kind("api-key") == "API key" && SignInWords.kind("") == "API key")
        let d = 86_400.0
        func exp(_ secs: Double?) -> String { SignInWords.expiry(SavedSignIn(id: "a", harness: "c", name: "n", expiresAt: secs.map { now.addingTimeInterval($0) }), now: now) }
        #expect(exp(40 * d) == "" && exp(12 * d) == "expires in 12 days" && exp(d) == "expires tomorrow" && exp(0.5 * d) == "expires tomorrow")
        #expect(exp(-1) == "expired — sign in again" && exp(nil) == "")

        let sg = SavedSignIn(id: "si_1", harness: "claude", name: "Work", kind: "setup-token", isDefault: true,
                             expiresAt: now.addingTimeInterval(12 * d), createdAt: now.addingTimeInterval(-10 * d), lastUsedAt: now.addingTimeInterval(-d))
        #expect(SignInWords.facts(sg, now: now, zone: utc) == [.init(text: "subscription token", tone: ""), .init(text: "saved 10 days ago", tone: ""),
                                                               .init(text: "used yesterday", tone: ""), .init(text: "expires in 12 days", tone: "warn")])
        var refused = SavedSignIn(id: "si_3", harness: "codex", name: "Key", kind: "api-key", refusedAt: now.addingTimeInterval(-3600))
        #expect(SignInWords.facts(refused, now: now, zone: utc).map(\.text) == ["API key", "saved never", "not used yet", "refused today: sign in again"])
        #expect(SignInWords.facts(refused, now: now, zone: utc).last?.tone == "bad")
        #expect(SignInWords.needsYou(refused, now: now))
        refused.refusedAt = nil
        #expect(!SignInWords.needsYou(refused, now: now))
        var expired = sg
        expired.expiresAt = now.addingTimeInterval(-1)
        #expect(SignInWords.needsYou(expired, now: now) && SignInWords.facts(expired, now: now, zone: utc).last == .init(text: "expired — sign in again", tone: "bad"))
        for f in SignInWords.facts(sg, now: now, zone: utc) { #expect(!f.text.contains("·")) }
    }

    @Test func sectionWords() throws {
        let l = SignInsList(json: try parse("""
        {"available":true,"harnesses":[{"id":"claude","name":"Claude Code","guided":true,"keys":[{"label":"Claude subscription token (claude setup-token)"},{"label":"Anthropic API key"}]},
                                       {"id":"codex","name":"Codex","login":"codex login","keys":[{"label":"OpenAI API key"}]}]}
        """))
        #expect(SignInWords.none(l.harnesses[0]) == "None saved. Sign in once and xbind uses it for your Claude Code sessions.")
        #expect(SignInWords.none(l.harnesses[1]) == "None saved. Codex takes a pasted key (OpenAI API key); its own subscription login stays on the tile — codex login.")
        #expect(SignInWords.pasteLine(l.harnesses[0]) == "Paste your Claude subscription token (claude setup-token), or Anthropic API key. It is sealed with the workspace vault and never shown again.")
        #expect(SignInWords.keyWords(nil) == "the key")
        let sg = SavedSignIn(id: "si_1", harness: "claude", name: "Work", kind: "setup-token")
        #expect(SignInWords.removeTitle(sg) == "Remove Work?")
        #expect(SignInWords.removeConfirm(sg, harness: "Claude Code") == "Coding agents running on it are ended. The subscription token itself stays valid at Claude Code's provider until it expires or you revoke it there.")
    }

    /// A sign-in saved where the default can't serve any more takes its place.
    @Test func replacesAStaleDefault() throws {
        func list(_ sg: String) throws -> SignInsList { SignInsList(json: try parse(#"{"available":true,"harnesses":[{"id":"claude","signins":[\#(sg)]}]}"#)) }
        #expect(try !list(#"{"id":"a","default":true}"#).replacesDefault("claude", now: now))
        #expect(try list(#"{"id":"a","default":true,"refusedAt":5}"#).replacesDefault("claude", now: now))
        #expect(try list(#"{"id":"a","default":true,"expiresAt":5}"#).replacesDefault("claude", now: now))
        #expect(try !list(#"{"id":"a","refusedAt":5}"#).replacesDefault("claude", now: now)) // not the default
        #expect(try !list("").replacesDefault("claude", now: now))
    }

    @Test func routes() throws {
        func body(_ r: APIRequest) throws -> JSONValue { try JSONValue(parsing: try #require(r.body)) }
        let p = SignInRoute.paste(harness: "claude", secret: "sk-ant-oat01-x", name: "Work", makeDefault: true)
        #expect(p.method == "POST" && p.path == "/api/xbin/agent/signins")
        #expect(try body(p) == .object(["harness": "claude", "secret": "sk-ant-oat01-x", "name": "Work", "default": true]))
        #expect(try body(SignInRoute.paste(harness: "codex", secret: "k")) == .object(["harness": "codex", "secret": "k"]))
        let r = SignInRoute.rename("si/1", name: "Home")
        let rb = try body(r)
        #expect(r.method == "PUT" && r.path == "/api/xbin/agent/signins/si%2F1" && rb == .object(["name": "Home"]))
        #expect(try body(SignInRoute.makeDefault("si_1")) == .object(["default": true]))
        #expect(SignInRoute.remove("si_1").method == "DELETE" && SignInRoute.remove("si_1").path == "/api/xbin/agent/signins/si_1")
        #expect(SignInRoute.dismissNotice.path == "/api/xbin/agent/signins/notice")
        let g = SignInRoute.guided(harness: "claude", makeDefault: true)
        let gb = try body(g)
        #expect(g.path == "/api/xbin/agent/signins/guided" && gb == .object(["harness": "claude", "default": true]))
        #expect(SignInRoute.code("sf_1", code: "abc").path == "/api/xbin/agent/signins/guided/sf_1")
        #expect(try body(SignInRoute.code("sf_1", code: "abc")) == .object(["code": "abc"]))
        #expect(SignInRoute.cancel("sf_1").method == "DELETE")
    }

    @Test func outcomes() throws {
        func resp(_ status: Int, _ body: String) -> APIResponse { APIResponse(status: status, body: Data(body.utf8)) }
        if case .done(let sg) = SignInOutcome.read(resp(201, #"{"signin":{"id":"si_9","harness":"claude","name":"Work","default":true}}"#)) {
            #expect(sg?.id == "si_9" && sg?.isDefault == true)
        } else { Issue.record("201 is done") }
        #expect(SignInOutcome.read(resp(200, #"{"ok":true,"ended":0}"#)) == .done(nil))
        // the guided code: 409 asks again; a paste's 409 is a refusal in xbind's words
        #expect(SignInOutcome.read(resp(409, #"{"error":"the CLI asks again"}"#), code: true) == .again(SignInWords.notWhole))
        #expect(SignInOutcome.read(resp(409, #"{"error":"8 are kept already"}"#)) == .failed("8 are kept already"))
        #expect(SignInOutcome.read(resp(400, #"{"error":"the secret is one line of printable ASCII"}"#)) == .failed("the secret is one line of printable ASCII"))
        #expect(SignInOutcome.read(resp(503, #"{"error":"the vault is sealed"}"#)) == .failed("the vault is sealed Ask a workspace admin to unseal the vault."))
        #expect(SignInOutcome.read(resp(502, #"{"error":"the CLI refused the sign-in"}"#), code: true)
                == .failed("the CLI refused the sign-in Start again; if it keeps failing, paste a key instead or sign in on the tile in a terminal."))
        #expect(SignInOutcome.read(resp(500, "")) == .failed("the request failed (500)"))

        switch SignInOutcome.flow(resp(202, #"{"flow":{"id":"sf_1","harness":"claude","url":"https://claude.com/cai/oauth/authorize?a=b","paste":false}}"#)) {
        case .success(let f): #expect(f.id == "sf_1" && !f.paste && f.url.hasPrefix("https://claude.com/"))
        case .failure: Issue.record("202 is a flow")
        }
        if case .failure(let e) = SignInOutcome.flow(resp(429, #"{"error":"8 sign-ins run at once"}"#)) {
            #expect(e.words == "8 sign-ins run at once Wait a minute, then start again.")
        } else { Issue.record("429 is a failure") }
        if case .failure = SignInOutcome.flow(resp(202, "{}")) {} else { Issue.record("a 202 without a flow is a failure") }
    }

    @Test func onlyAnHTTPSPageOpens() {
        #expect(SignInWords.openable("https://claude.com/cai/oauth/authorize?x=1")?.host == "claude.com")
        #expect(SignInWords.openable("http://claude.com/cai") == nil)
        #expect(SignInWords.openable("javascript:alert(1)") == nil)
        #expect(SignInWords.openable("https://user@claude.com/") == nil)
        #expect(SignInWords.openable("") == nil)
    }

    @Test func noMiddots() {
        for w in [SignInWords.title, SignInWords.lead, SignInWords.unisolated, SignInWords.trustOnWeb, SignInWords.waiting, SignInWords.notWhole] {
            #expect(!w.contains("·"), "\(w)")
        }
    }
}
