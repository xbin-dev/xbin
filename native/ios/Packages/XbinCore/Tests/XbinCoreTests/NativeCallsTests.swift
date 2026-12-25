import Foundation
import Testing
@testable import XbinCore

// What a tile's code may ask the app to do (D420–D422): the shared vectors of
// native/spec/action-vectors.json (`opens`, `calls` — hack/xb-native-calls.test.mjs
// answers the same), and the cases an attacker writing the tile's code would
// try: he posts to the app directly, so nothing here trusts the runtime.

private func vectors() throws -> JSONValue {
    try JSONValue(parsing: Data(contentsOf: repoFile("native/spec/action-vectors.json")))
}

@Suite struct NativeCallsTests {
    @Test func openVectors() throws {
        let all = try #require(try vectors()["opens"]?.arrayValue)
        #expect(all.count >= 60)
        for x in all {
            let about = x["about"]?.stringValue ?? "?"
            switch NativeLink.checkOpen(x["url"]?.stringValue ?? "") {
            case .success(let l):
                guard let ok = x["ok"] else { Issue.record("\(about): opens \(l.url), the vectors refuse it"); continue }
                #expect(l.url == ok["url"]?.stringValue && l.scheme.rawValue == ok["scheme"]?.stringValue, "\(about): \(l)")
                #expect(l.host == ok["host"]?.stringValue ?? "" && l.number == ok["number"]?.stringValue ?? "", "\(about): \(l)")
                #expect(l.accessibilityWords == x["says"]?.stringValue, "\(about): \(l.accessibilityWords)")
                #expect(l.systemURL?.scheme == l.scheme.rawValue, "\(about): the system takes it: \(String(describing: l.systemURL))")
            case .failure(let e):
                #expect(x["refused"] == true, "\(about): refused (\(e)), the vectors open it")
            }
        }
    }

    @Test func callVectors() throws {
        let v = try vectors()
        let tile = try #require(v["self"]?.stringValue)
        for x in try #require(v["calls"]?.arrayValue) {
            let about = x["about"]?.stringValue ?? "?"
            switch NativeTileCall.check(x["what"]?.stringValue ?? "", x["args"] ?? .null, tile: tile) {
            case .success(let c): #expect(c.json == x["ok"], "\(about): \(c.json.jsonString)")
            case .failure(let e): #expect(x["refused"] == true, "\(about): refused (\(e)), the vectors take it")
            }
        }
    }

    /// The system's parsers cut a URL at bytes, Swift at characters: a
    /// separator with an accent on it is still a separator there.
    @Test func separatorsWithAccents() {
        for url in ["mailto:?subject=a&\u{301}attach=/etc/passwd", "mailto:a@example.com?\u{301}attach=x", "mailto:a@example.com,\u{301}",
                    "sms:+48500100200?\u{301}service=x", "https://good.example/\u{301}@evil.example/x@", "https://good.example@\u{301}evil.example/",
                    "tel:+\u{301}48", "tel:1\u{20E3}2"] {
            guard case .success(let l) = NativeLink.checkOpen(url) else { continue }
            // (an accent in a path is a path's)
            #expect(l.scheme == .https && l.host == "good.example", "\(url) opened as \(l)")
        }
        guard case .failure = NativeLink.checkOpen("mailto:?subject=a&\u{301}attach=/etc/passwd") else { Issue.record("attach"); return }
        guard case .failure = NativeLink.checkOpen("mailto:a@example.com?\u{301}attach=x") else { Issue.record("a query in the address"); return }
    }

    /// What the system is handed is what was checked: no fragment eats a
    /// number's end, a message's words go where iOS reads them.
    @Test func whatTheSystemGets() throws {
        func sys(_ s: String) throws -> String { try NativeLink.checkOpen(s).get().open(canOpenLinks: true).get().absoluteString }
        #expect(try sys("tel:+18005550100,,1234#") == "tel:+18005550100,,1234%23")
        #expect(try sys("sms:+48500100200?body=On%20my%20way") == "sms:+48500100200&body=On%20my%20way")
        #expect(try sys("sms:+48500100200") == "sms:+48500100200")
        #expect(try sys("mailto:ada@example.com?subject=Hi%20there") == "mailto:ada@example.com?subject=Hi%20there")
        #expect(try sys("HTTP://Example.com/a") == "http://Example.com/a")
        if case .success = try NativeLink.checkOpen("tel:112").get().open(canOpenLinks: false) { Issue.record("a call without cap:open-links") }
    }

    /// `open` by its grant, and a card's link by the same rule; http in no link.
    @Test func openAndLinkAgree() {
        func call(_ url: String) -> BridgeCall { BridgeCall(id: "c1", what: "open", args: ["url": .string(url)]) }
        #expect(NativeCallAction.decide(call("mailto:ada@example.com"), canOpenLinks: true) == .open(URL(string: "mailto:ada@example.com")!))
        #expect(NativeCallAction.decide(call("http://example.com/a"), canOpenLinks: true) == .open(URL(string: "http://example.com/a")!))
        for url in ["mailto:ada@example.com", "tel:112", "sms:112", "http://example.com/", "https://example.com/"] {
            guard case .refuse(let why) = NativeCallAction.decide(call(url), canOpenLinks: false) else { Issue.record("\(url) without the grant"); continue }
            #expect(why.contains("cap:open-links"))
        }
        for url in ["javascript:alert(1)", " https://example.com/", "file:///etc/passwd", "xbin://enroll?u=x&c=y", "https://a:b@example.com/", "tel:*21*0900#"] {
            if case .refuse = NativeCallAction.decide(call(url), canOpenLinks: true) {} else { Issue.record("opened \(url)") }
        }
        if case .success = NativeCardAction.check(["link": "http://example.com/"], tile: "apps/x") { Issue.record("an http link action") }
        guard case .success(.link(let l)) = NativeCardAction.check(["link": "tel:+48221234567"], tile: "apps/x") else { Issue.record("a number"); return }
        #expect(l.place == "+48221234567" && l.accessibilityWords == "calls +48221234567")
        if case .success = NativeCardAction.check(["link": "tel:+48221234567"], tile: "apps/x", valued: true) { Issue.record("a link on a control") }
    }

    /// Arguments of shapes the runtime never sends.
    @Test func argumentsOfOtherShapes() {
        let odd: [JSONValue] = [.null, 3, "x", [1, 2], [:], ["options": "x"], ["options": [[]]], ["options": [["id": ["a"], "label": "A"]]], ["files": [[["src": "a"]]]],
                                ["files": 7], ["text": ["a": 1]], ["title": "x", "start": "soon"], ["title": "x", "start": .double(.infinity)], ["id": 4, "label": "x"]]
        for a in odd {
            for what in NativeTileCall.names {
                guard case .success(let c) = NativeTileCall.check(what, a, tile: "apps/x") else { continue }
                #expect(what == "scan" || what == "contact" || (what == "undo" && false), "\(what) took \(a.jsonString): \(c)")
            }
        }
        #expect(NativeTileCall.check("open", ["url": "x"], tile: "apps/x") == .failure("no such call"))
    }

    /// A nested tile's file is not this tile's, though the path begins the same.
    @Test func aNestedTilesFile() {
        let known = ["apps/mail", "apps/mail/vault"]
        func ok(_ src: String) -> Bool { if case .success = NativeTileCall.check("preview", ["files": .string(src)], tile: "apps/mail", known: known) { return true } else { return false } }
        #expect(ok("files/a.pdf") && ok("/api/apps/mail/raw?path=vault/x"))
        #expect(!ok("vault/a.pdf") && !ok("/api/apps/mail/vault/secret") && !ok("/api/apps/mail/%76ault/secret"))
    }

    @Test func aToastsTime() {
        #expect(NativeToast(text: "x").stays(voiceOver: false) == 4 && NativeToast(text: "x", action: "Undo").stays(voiceOver: false) == 8)
        #expect(NativeToast(text: "x").stays(voiceOver: true) == 12 && NativeToast(text: "x", action: "Undo").stays(voiceOver: true) == 24)
        #expect(NativeToast(text: "x", seconds: 2).stays(voiceOver: false) == 2 && NativeToast(text: "x", seconds: 2).stays(voiceOver: true) == 12)
        #expect(NativeToast(text: "Archived", action: "Undo").announcement == "Archived. Undo available.")
        #expect(NativeToast(text: "x", tone: "danger").glyph == "error" && NativeToast(text: "x", icon: "mail", tone: "ok").glyph == "mail" && NativeToast(text: "x").glyph == nil)
    }

    @Test func anEntrysDates() throws {
        var warsaw = Calendar(identifier: .gregorian)
        warsaw.timeZone = try #require(TimeZone(identifier: "Europe/Warsaw"))
        func event(_ a: JSONValue) throws -> NativeEvent {
            guard case .addEvent(let e) = try NativeTileCall.check("addEvent", a, tile: "apps/x", calendar: warsaw).get() else { throw NativeActionError("not an event") }
            return e
        }
        // a day is the phone's day, whatever its zone
        let day = try event(["title": "Offsite", "start": "2026-12-27", "end": "2026-12-28"])
        #expect(day.dates(warsaw).0 == Date(timeIntervalSince1970: 1_798_326_000) && day.dates(warsaw).1 == Date(timeIntervalSince1970: 1_798_412_400))
        // a late moment, all day: the day it is there
        #expect(try event(["title": "x", "start": 1_798_327_800_000, "allDay": true]).start == .day("2026-12-27"))
        #expect(try event(["title": "x", "start": 1_798_192_800_000]).dates(warsaw).1 == Date(timeIntervalSince1970: 1_798_196_400))
    }

    @Test func howOftenATileMayAsk() {
        var g = NativeCallGate()
        let t = Date(timeIntervalSince1970: 1000)
        var buzzed = 0
        for _ in 0..<30 where g.admitHaptic(at: t) { buzzed += 1 }
        #expect(buzzed == 10)
        let soon = g.admitHaptic(at: t.addingTimeInterval(0.99)), later = g.admitHaptic(at: t.addingTimeInterval(1))
        #expect(!soon && later)
        // the clock set back leaves nothing stuck
        let back = g.admitHaptic(at: t.addingTimeInterval(-3600))
        #expect(back)
        var shown = 0
        for _ in 0..<9 where g.admitScreen() { shown += 1 }
        #expect(shown == 3, "three screens in a row, then a touch")
        g.acted()
        let again = g.admitScreen()
        #expect(again)
        // from its card: for a touch, once
        var card = NativeCallGate()
        let byItself = card.admitScreen(card: true)
        card.acted()
        let touched = card.admitScreen(card: true), more = card.admitScreen(card: true)
        #expect(!byItself && touched && !more)
    }

    /// xbin's own codes stay the person's, however they are written.
    @Test func xbinsOwnCodes() {
        for own in ["xbin://enroll?u=https%3A%2F%2Fws.example&c=ABCD", " XBIN://ENROLL?U=HTTPS://WS.EXAMPLE&C=ABCD", "xbin:enroll", "Join us: xbin://enroll?u=x&c=y",
                    "xbin://ws.example/c/apps/mail", "xbin://sso?ticket=abc", "https://evil.example/?next=xbin%3A%2F%2Fenroll%3Fu%3Dx%26c%3Dy",
                    "https://evil.example/?n=xbin%253A%252F%252Fenroll", "xb\u{200B}in://enroll?u=x&c=y", "https://ws.example/login?invite=tok", "https://ws.example/login/?next=/&ticket=t",
                    "https://ws.example/login?impersonate=tok", "https://t.ws.example/c/x/?xbin_ticket=t", "https://ws.example/api/~tick/files/a"] {
            #expect(NativeScan.isOwn(own), "\(own) reached a tile")
        }
        for free in ["https://example.com/menu", "5901234123457", "WIFI:S:guest;T:WPA;P:secret;;", "PL-4417-0093", "https://example.com/login?next=/", "100% cotton", "BEGIN:VCARD\nFN:Ada\nEND:VCARD", ""] {
            #expect(!NativeScan.isOwn(free), "\(free) is anybody's")
        }
    }

    @Test func theWire() {
        #expect(RuntimeCall.undo("u\"1").javaScript == #"xbn.undo?.("u\"1")"#)
        let caps = NativeCaps(renderer: "ios", app: "1", prims: [:]).withCalls().withCalls()
        #expect(caps.features == NativeTileCall.names && caps.supports("toast") && caps.supports("addEvent"))
    }
}
