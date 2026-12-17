import Foundation
import Testing
@testable import XbinCore

/// DeviceSignInWords is a port of web/agent-signin-device.js (Codex's "Sign in
/// with ChatGPT"): the vectors are that module's own output
/// (native/tools/device-words.mjs; `make js-test` fails while they are stale) —
/// the port must say and decide exactly the same: the words, which page is a
/// link, which message holds a code.
@Suite struct DeviceSignInWordsTests {
    let v: JSONValue

    init() throws { v = try Resources.json("device-words.json") }

    private var codex: DeviceSignin { DeviceSignin(json: v["device"])! }

    @Test func words() {
        #expect(DeviceSignInWords.whereWords("Codex") == v["where"]?.stringValue)
        #expect(DeviceSignInWords.starting("Codex") == v["starting"]?.stringValue)
        #expect(DeviceSignInWords.waiting == v["waiting"]?.stringValue)
        #expect(DeviceSignInWords.open == v["open"]?.stringValue)
        #expect(DeviceSignInWords.copyLink == v["copyLink"]?.stringValue)
        #expect(DeviceSignInWords.copyCode == v["copyCode"]?.stringValue)
        #expect(DeviceSignInWords.copied == v["copied"]?.stringValue)
        #expect(DeviceSignInWords.codeLabel == v["codeLabel"]?.stringValue)
        #expect(DeviceSignInWords.notRecognised(codex.page) == v["notRecognised"]?.stringValue)
        #expect(DeviceSignInWords.done("Codex") == v["done"]?.stringValue)
        #expect(DeviceSignInWords.cancelled == v["cancelled"]?.stringValue)
        for c in v["lifetimes"]?.arrayValue ?? [] {
            let ttl = c["ttl"]?.intValue.map { Int($0) }
            #expect(DeviceSignInWords.lifetime(ttl) == c["words"]?.stringValue, "ttl \(String(describing: ttl))")
        }
        for c in v["failed"]?.arrayValue ?? [] {
            #expect(DeviceSignInWords.failed(c["why"]?.stringValue ?? "") == c["words"]?.stringValue)
        }
        #expect(!DeviceSignInWords.waiting.contains("·"))
    }

    /// The page is a link only when it is the provider's own, exactly.
    @Test func pages() throws {
        let cases = try #require(v["pages"]?.arrayValue)
        #expect(cases.count >= 10)
        for c in cases {
            let url = c["url"]?.stringValue ?? ""
            #expect(DeviceSignInWords.isPage(codex, url) == (c["link"]?.boolValue == true), "\(url)")
        }
        // xbind's link alone is not enough: the page must be the catalog's
        let st = DeviceState(json: try JSONValue(parsing: Data(#"{"state":"waiting","device":{"url":"https://evil.example/codex/device","code":"ABCD-12345","message":"m","link":true},"until":1797511563832}"#.utf8)))
        #expect(!st.isLink(codex) && st.code == "ABCD-12345" && st.state == "waiting" && st.until != nil)
    }

    @Test func codes() throws {
        for c in try #require(v["codes"]?.arrayValue) {
            let m = c["message"]?.stringValue ?? ""
            #expect(DeviceSignInWords.codeOf(m) == c["code"]?.stringValue, "\(m)")
        }
    }

    /// The routes, and Settings' word on a home login.
    @Test func routesAndOwnLogin() throws {
        #expect(DelegateRoute.deviceSignin(session: "s/1").path == "/api/xbin/term/sessions/s%2F1/signin/device")
        #expect(DelegateRoute.deviceSigninCancel(session: "x").method == "DELETE")
        let l = SignInsList(json: try JSONValue(parsing: Data(#"{"available":true,"harnesses":[{"id":"codex","name":"Codex","keys":[{"label":"OpenAI API key","kind":"api-key"},{"label":"ChatGPT workspace access token","kind":"access-token"}],"signins":[],"ownLogin":{"via":"chatgpt","wins":true,"tile":"apps/x","logout":"codex logout"}},{"id":"claude","name":"Claude Code","keys":[],"signins":[]}]}"#.utf8)))
        let own = try #require(l.harness("codex")?.ownLogin)
        #expect(own.wins && own.tile == "apps/x" && own.logout == "codex logout")
        #expect(DeviceSignInWords.ownText(own) == "ChatGPT, signed in in your home")
        #expect(l.harness("claude")?.ownLogin == nil)
        #expect(SignInWords.kind("access-token") == "workspace access token")
    }

    /// Settings' home-login row and the paste form's access-token sentence say the web's words.
    @Test func ownLoginAndAccessTokenWords() throws {
        for c in try #require(v["own"]?.arrayValue) {
            let own = SignInsList.OwnLogin(json: c["own"])
            #expect(DeviceSignInWords.ownText(own) == c["text"]?.stringValue)
            #expect(DeviceSignInWords.ownTitle(own, name: "Codex") == c["title"]?.stringValue)
        }
        #expect(DeviceSignInWords.accessTokenWho == v["accessTokenWho"]?.stringValue)
    }
}
