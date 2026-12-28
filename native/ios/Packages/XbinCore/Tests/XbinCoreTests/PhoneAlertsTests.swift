import Foundation
import Testing
@testable import XbinCore

/// What the person put away on the phone (D438; native/spec/push.md §4 step
/// 7): told by iOS for one alert, found by comparing for the rest of a stack
/// — and never one that went for another reason.
@Suite struct PhoneAlertsTests {
    let t0: Double = 1_800_000_000

    func a(_ id: String, row: String? = nil, app: String = "w", count: Int = 1, at: Double? = nil, counted: Bool = true) -> PhoneAlert {
        PhoneAlert(id: id, app: app, row: row ?? "n_" + id, count: count, at: at ?? t0, counted: counted)
    }

    func ledger(_ data: Data? = nil, device: String = "phone", build: String = "1", now: Double? = nil) -> AlertLedger {
        AlertLedger(data: data, device: device, build: build, now: now ?? t0)
    }

    /// Notification Center holding these.
    func center(_ alerts: PhoneAlert...) -> [String: PhoneAlert?] { Dictionary(uniqueKeysWithValues: alerts.map { ($0.id, Optional($0)) }) }

    /// A ledger that saw `alerts` in Notification Center.
    func holding(_ alerts: PhoneAlert...) -> AlertLedger {
        var l = ledger()
        let there: [String: PhoneAlert?] = Dictionary(uniqueKeysWithValues: alerts.map { ($0.id, Optional($0)) })
        let look = l.look(there, shown: true, summary: false, now: t0 + 20)
        #expect(look == AlertLedger.Look())
        return l
    }

    func look(_ l: inout AlertLedger, _ there: [String: PhoneAlert?], _ after: Double, shown: Bool = true, summary: Bool = false) -> AlertLedger.Look {
        l.look(there, shown: shown, summary: summary, now: t0 + after)
    }

    /// Three alerts, the stack cleared: iOS tells of one; the other two are
    /// found missing, and put away once they have been for a moment.
    @Test func aStackClearedTogether() {
        var l = holding(a("1"), a("2", count: 3), a("3", counted: false))
        l.putAway(a("1"), now: t0 + 100)
        #expect(l.untold("w") == ["n_1": 1])
        let first = look(&l, [:], 100)
        #expect(first.away.isEmpty && first.again, "missing now: a tap's own word may still come")
        let early = look(&l, [:], 100 + AlertLedger.settle - 0.5)
        #expect(early.away.isEmpty && early.again)
        let second = look(&l, [:], 100 + AlertLedger.settle)
        #expect(second.away.map(\.id) == ["2", "3"] && !second.again)
        #expect(l.untold("w") == ["n_1": 1, "n_2": 3, "n_3": 1] && l.alerts.isEmpty)
        #expect(look(&l, [:], 200) == AlertLedger.Look(), "each once")
    }

    @Test func whatIsStillThereStays() {
        var l = holding(a("1"), a("2"))
        _ = look(&l, center(a("2")), 100)
        #expect(look(&l, center(a("2")), 110).away.map(\.id) == ["1"])
        #expect(l.alerts.keys.sorted() == ["2"])
    }

    // MARK: gone for another reason

    /// Tapped: iOS takes it too. Its own word (`left`) may come after the
    /// comparison began, but not after the settling.
    @Test func aTapIsNoDismissal() {
        var l = holding(a("tapped"), a("other"))
        #expect(look(&l, center(a("other")), 100).again)
        l.left(["tapped"], now: t0 + 101)
        #expect(look(&l, center(a("other")), 110) == AlertLedger.Look())
        #expect(l.untold("w").isEmpty)
    }

    /// Tapped before the app had read what the extension delivered.
    @Test func aTapBeforeTheExtensionsWordIsRead() {
        var l = ledger()
        var d = DeliveredAlerts()
        l.take(d) // (from here on)
        d.add(a("tapped"))
        l.take(d)
        l.left(["tapped"], now: t0 + 1)
        l.take(d) // read again: each is taken once
        #expect(l.alerts.isEmpty)
        #expect(look(&l, [:], 100) == AlertLedger.Look())
    }

    /// Notification Center may list an alert for a moment after it went.
    @Test func stillListedForAMoment() {
        var l = holding(a("tapped"), a("1"))
        l.left(["tapped"], now: t0 + 100)
        _ = look(&l, center(a("tapped"), a("1")), 100.2) // (not gone yet)
        _ = look(&l, center(a("1")), 101)
        #expect(look(&l, center(a("1")), 110) == AlertLedger.Look() && l.untold("w").isEmpty)
        // …while a new send of it after that is an alert again
        _ = look(&l, center(a("tapped", count: 2, at: t0 + 120), a("1")), 121)
        _ = look(&l, center(a("1")), 200)
        #expect(look(&l, center(a("1")), 210).away.map(\.count) == [2])
    }

    @Test func takenBackByTheApp() {
        var l = holding(a("1"), a("2"))
        l.left(["1", "2"], now: t0 + 90) // (a sweep, a clearing push, the app's own list)
        #expect(look(&l, [:], 100) == AlertLedger.Look() && look(&l, [:], 200).away.isEmpty)
    }

    /// The row sent again: the same identifier, a new alert.
    @Test func replacedIsNotPutAway() {
        var l = holding(a("1", count: 1))
        #expect(look(&l, center(a("1", count: 2, at: t0 + 50)), 100) == AlertLedger.Look())
        #expect(l.alerts["1"]?.count == 2)
        // the new one put away: the send that was seen is told
        _ = look(&l, [:], 200)
        #expect(look(&l, [:], 210).away.map(\.count) == [2])
        // another notification that took the identifier and has no row (a follow-up of the app's own)
        var f = holding(a("1"))
        #expect(look(&f, ["1": nil], 100) == AlertLedger.Look())
        #expect(look(&f, [:], 110) == AlertLedger.Look() && look(&f, [:], 120).away.isEmpty)
    }

    /// After a week iOS lets go of one by itself.
    @Test func expiredAfterAWeek() {
        var l = holding(a("old"), a("new", at: t0 + 5 * 86400))
        let week = AlertLedger.expiry
        _ = look(&l, [:], week)
        #expect(look(&l, [:], week + 10).away.map(\.id) == ["new"])
        #expect(l.alerts.isEmpty)
    }

    /// Notifications turned off, or none kept in Notification Center: iOS
    /// emptied it, or never held them there.
    @Test func aPhoneThatShowsNone() {
        var l = holding(a("1"))
        #expect(look(&l, [:], 100, shown: false) == AlertLedger.Look())
        // allowed again: nothing of before is missing
        #expect(look(&l, [:], 200) == AlertLedger.Look() && look(&l, [:], 300).away.isEmpty)
        // what iOS says itself still counts
        l.putAway(a("2"), now: t0)
        #expect(l.untold("w") == ["n_2": 1])
        #expect(!PushPermission(status: .authorized, notificationCenter: .disabled).keepsAlerts && !PushPermission(status: .denied).keepsAlerts)
        #expect(PushPermission(status: .authorized).keepsAlerts && PushPermission(status: .provisional).keepsAlerts)
    }

    /// Kept by iOS for its scheduled summary: not there yet is not gone.
    @Test func theScheduledSummary() {
        var l = ledger()
        var d = DeliveredAlerts()
        l.take(d)
        d.add(a("held"))
        l.take(d)
        #expect(look(&l, [:], 3600, summary: true) == AlertLedger.Look() && look(&l, [:], 3700, summary: true).away.isEmpty)
        // handed over, then put away
        _ = look(&l, center(a("held")), 7200, summary: true)
        _ = look(&l, [:], 7300, summary: true)
        #expect(look(&l, [:], 7310, summary: true).away.map(\.id) == ["held"])
    }

    /// The extension says it as it hands it to iOS: it takes a moment to be there.
    @Test func arriving() {
        var l = ledger()
        var d = DeliveredAlerts()
        l.take(d)
        d.add(a("1"))
        l.take(d)
        let now = look(&l, [:], 1)
        #expect(now.away.isEmpty && now.again)
        #expect(look(&l, [:], 6).away.isEmpty, "missing for longer than a tap takes to say so, and still on its way")
        #expect(look(&l, center(a("1")), 9) == AlertLedger.Look())
        // never there, though it had the time: put away while the app slept
        d.add(a("2"))
        l.take(d)
        _ = look(&l, center(a("1")), AlertLedger.arriving)
        #expect(look(&l, center(a("1")), AlertLedger.arriving + 5).away.map(\.id) == ["2"])
    }

    // MARK: the extension's word

    @Test func theExtensionsRing() throws {
        var d = DeliveredAlerts()
        for i in 0..<100 { d.add(a("\(i)")) }
        #expect(d.items.count == DeliveredAlerts.capacity && d.through == 100)
        #expect(d.data.count < 16 << 10, "a Keychain item: \(d.data.count)")
        #expect(DeliveredAlerts(data: d.data) == d && DeliveredAlerts(data: Data("x".utf8)) == DeliveredAlerts())
        // a book that starts now knows nothing of those before
        var l = ledger()
        l.take(d)
        #expect(l.alerts.isEmpty)
        d.add(a("new"))
        l.take(d)
        #expect(l.alerts.keys.sorted() == ["new"])
        // unreadable once: nothing is forgotten, and nothing taken twice
        l.left(["new"], now: t0 + 1)
        l.take(DeliveredAlerts(data: nil))
        l.take(d)
        #expect(l.alerts.isEmpty)
        // started over (the Keychain was emptied): all of the new one's are new
        var fresh = DeliveredAlerts()
        fresh.add(a("later"))
        l.take(fresh)
        #expect(l.alerts.keys.sorted() == ["later"])
    }

    @Test func fromANotification() {
        let info = ["nid": "n_0p6v3m8k4s2g000cq1x7", "app": "w", "count": "3"]
        #expect(PhoneAlert(id: "i", info: info, at: 5, quiet: true) == PhoneAlert(id: "i", app: "w", row: "n_0p6v3m8k4s2g000cq1x7", count: 3, at: 5, counted: false))
        #expect(PhoneAlert(id: "i", info: ["nid": "n_0p6v3m8k4s2g000cq1x7", "app": "w"], at: 5, quiet: false)?.count == 0)
        #expect(PhoneAlert(id: "i", info: ["app": "w", "kind": "agent.followup"], at: 5, quiet: false) == nil, "not a row's")
        #expect(PhoneAlert(id: "i", info: ["nid": "../x", "app": "w"], at: 5, quiet: false) == nil)
    }

    // MARK: telling

    /// Kept until xbind took it, over restarts; what was put away again since stays.
    @Test func toldLate() {
        var l = holding(a("1"), a("2", app: "v"))
        l.putAway(a("1"), now: t0)
        l.putAway(a("2", app: "v", count: 0), now: t0)
        l = ledger(l.data, now: t0 + 86400)
        #expect(l.waiting == ["v", "w"] && l.untold("w") == ["n_1": 1] && l.untold("v") == ["n_2": 0])
        let sent = l.untold("w")
        l.putAway(a("1", count: 2), now: t0 + 86401) // (sent again and swiped again while it was told)
        l.told("w", sent)
        #expect(l.untold("w") == ["n_1": 2])
        l.told("w", l.untold("w"))
        l.told("v", ["n_2": 0])
        #expect(l.waiting.isEmpty)
        // …but not for ever
        l.putAway(a("3"), now: t0)
        #expect(ledger(l.data, now: t0 + 31 * 86400).waiting.isEmpty)
    }

    @Test func inTheAppsList() {
        var l = holding(a("1"), a("2"), a("3", row: "n_1"), a("4", row: "n_1", app: "v"))
        l.putAway(app: "w", rows: ["n_1": 2], now: t0)
        #expect(l.untold("w") == ["n_1": 2] && l.alerts.keys.sorted() == ["2", "4"], "its alerts go with it")
        l.forget("w", rows: ["n_1"]) // brought back
        #expect(l.waiting.isEmpty)
        l.putAway(a("2"), now: t0)
        l.forget("w", alerts: false, now: t0) // an xbind with inbox/1 alone: a swipe tells nothing
        #expect(l.waiting.isEmpty)
        l.forget("v", alerts: true, now: t0)
        #expect(l.alerts.isEmpty)
    }

    /// Another phone's book (a restored backup), the app installed again, an
    /// update: this Notification Center says nothing about it.
    @Test func anotherPhoneAnotherBuild() {
        var l = holding(a("1"))
        l.putAway(a("2"), now: t0)
        var d = DeliveredAlerts()
        d.add(a("3"))
        var updated = ledger(l.data, build: "2")
        updated.take(d)
        #expect(updated.alerts.isEmpty && updated.untold("w") == ["n_2": 1], "what was put away is still told")
        #expect(look(&updated, [:], 100) == AlertLedger.Look())
        let other = ledger(l.data, device: "new phone")
        #expect(other.alerts.isEmpty && other.waiting.isEmpty)
        let same = ledger(l.data)
        #expect(same.alerts.count == 1)
        #expect(ledger(Data("junk".utf8)).alerts.isEmpty)
    }
}

/// A notification's picture (push.md §2.4).
@Suite struct NoticePictureTests {
    func payload(_ name: String) throws -> PushPayload {
        let all = try #require(try Resources.json("push-vectors.json")["vectors"]?.arrayValue)
        let v = try #require(all.first { $0["name"]?.stringValue == name }, "vector \(name)")
        let plain = try #require(v["plaintext"]?.stringValue)
        return try #require(PushPayload(plaintext: Data(plain.utf8)))
    }

    @Test func theVectors() throws {
        let icon = try payload("tile notification with the tile's icon")
        #expect(icon.icon.flatMap(NoticePicture.type(of:)) == .png && icon.picture == "" && icon.person == "")
        let ann = try payload("tile notification from a person, with a picture")
        #expect(ann.person == "Ann Smith" && ann.picture == "3q2-7wABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhs" && ann.icon != nil && ann.actions.count == 1 && ann.count == 2)
        let old = try payload("tile notification, inbox row")
        #expect(old.icon == nil && old.picture == "" && old.person == "")
    }

    /// Of a wrong shape: none, and the rest of the notification is read.
    @Test func malformed() throws {
        func p(_ extra: String) throws -> PushPayload {
            try #require(PushPayload(plaintext: Data(#"{"v":1,"ws":"w","kind":"tile","title":"T","link":"c/apps/x/","id":"n_ok"\#(extra)}"#.utf8)))
        }
        for bad in [#""../../../../etc/passwd""#, #""3q2-7wABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGh/""#, #""short""#, "7", #""""#] {
            #expect(try p(#","picture":\#(bad)"#).picture == "", "\(bad)")
        }
        let gif = Data("GIF89a......".utf8).base64EncodedString()
        let large = (Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A]) + Data(count: 5000)).base64EncodedString()
        for bad in [gif, large, "%%%", ""] { #expect(try p(#","icon":"\#(bad)""#).icon == nil && p(#","icon":"\#(bad)""#).title == "T") }
        #expect(try p(#","person":"Ann""#).person == "" && p(#","person":{"name":7}"#).person == "" && p(#","person":{"name":"  "}"#).person == "")
        #expect(try p(#","person":{"name":"\#(String(repeating: "x", count: 200))"}"#).person.count == 80)
        #expect(try p(#","person":{"name":"Ann\u202e\nSmith"}"#).person == "AnnSmith")
    }

    /// The workspace's own address, and nothing else.
    @Test func whereItIsFetched() throws {
        let t = "3q2-7wABAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhs"
        #expect(try NoticePicture.url(token: t, address: "https://ws.example.com").get().absoluteString == "https://ws.example.com/api/xbin/push/picture/\(t)")
        #expect(try NoticePicture.url(token: t, address: "http://192.168.1.4:9700").get().absoluteString == "http://192.168.1.4:9700/api/xbin/push/picture/\(t)")
        #expect(NoticePicture.url(token: t, address: nil) == .failure(.init(.address)) && NoticePicture.url(token: t, address: "") == .failure(.init(.tunnel)))
        #expect(NoticePicture.url(token: t, address: "nonsense://x") == .failure(.init(.address)))
        func w(_ server: String, tunnel: Bool) throws -> WorkspaceRecord {
            var r = WorkspaceRecord(server: try ServerOrigin(string: server), user: WorkspaceUser(id: "u", name: "U"))
            if tunnel { r.tunnel = TunnelInfo(endpoint: "e", port: 1) }
            return r
        }
        #expect(NoticePicture.address(of: try w("https://ws.example.com", tunnel: false)) == "https://ws.example.com")
        #expect(NoticePicture.address(of: try w("http://192.168.1.4:9700", tunnel: false)) == "http://192.168.1.4:9700")
        #expect(NoticePicture.address(of: try w("https://ws.example.com", tunnel: true)) == "https://ws.example.com")
        #expect(NoticePicture.address(of: try w("http://192.168.1.4:9700", tunnel: true)) == "", "another network's address when the phone is away")
    }

    @Test func theAnswer() {
        #expect(NoticePicture.refusal(status: 200, type: "image/png", length: 900) == nil && NoticePicture.refusal(status: 200, type: "image/JPEG; q=1", length: nil) == nil)
        #expect(NoticePicture.refusal(status: 302, type: "image/png", length: 9) == .redirect)
        #expect(NoticePicture.refusal(status: 404, type: "", length: 0) == .gone && NoticePicture.refusal(status: 429, type: "", length: 0) == .busy)
        #expect(NoticePicture.refusal(status: 500, type: "image/png", length: 9) == .status && NoticePicture.refusal(status: 206, type: "image/png", length: 9) == .status)
        #expect(NoticePicture.refusal(status: 200, type: "image/svg+xml", length: 9) == .type && NoticePicture.refusal(status: 200, type: "text/html", length: 9) == .type)
        #expect(NoticePicture.refusal(status: 200, type: "image/png", length: 200_000) == .size)
        #expect(NoticePicture.refusal(Data([0xFF, 0xD8, 0xFF, 0xE0])) == nil && NoticePicture.refusal(Data("<svg".utf8)) == .type)
        #expect(NoticePicture.refusal(Data([0xFF, 0xD8, 0xFF]) + Data(count: 128 << 10)) == .size, "whatever it said of its length")
    }

    /// A person's message: their name where the title was, and nothing of the title lost.
    @Test func aPersonsWords() {
        func w(_ t: String, _ p: String = "Ann Smith") -> [String] {
            let x = NoticePerson.words(person: p, title: t, body: "By the canal")
            return [x.title, x.body]
        }
        #expect(w("Ann Smith: lunch on Friday?") == ["Ann Smith", "lunch on Friday?\nBy the canal"])
        #expect(w("ann smith — hello") == ["Ann Smith", "hello\nBy the canal"])
        #expect(w("Ann Smith") == ["Ann Smith", "By the canal"] && w("Ann Smith:") == ["Ann Smith", "By the canal"])
        #expect(w("Lunch on Friday?") == ["Ann Smith", "Lunch on Friday?\nBy the canal"])
        #expect(w("Ann Smithson: hello") == ["Ann Smith", "Ann Smithson: hello\nBy the canal"])
        #expect(w("Ann Smith wrote to you") == ["Ann Smith", "Ann Smith wrote to you\nBy the canal"])
        #expect(NoticePerson.words(person: "Ann", title: "Lunch?", body: "").body == "Lunch?")
        let h = NoticePerson.handle(app: "w", tile: "apps/mail", person: "Ann Smith")
        #expect(h.count == 64 && h != NoticePerson.handle(app: "v", tile: "apps/mail", person: "Ann Smith") && !h.contains("Ann"))
    }

    /// Every outcome fits the record's field and comes back from it.
    @Test func outcomes() {
        var all: [NoticePictureOutcome] = []
        for d in [NoticePictureOutcome.Drawn.own, .icon, .none] { for w in [nil] + NoticePicture.Why.allCases.map(Optional.some) { for p in [nil, true, false] { all.append(.init(d, why: w, person: p)) } } }
        for o in all {
            #expect(o.code.count <= 16 && NoticePictureOutcome(code: o.code) == o, "\(o.code)")
            for s in o.words { #expect(!s.contains("·") && !s.isEmpty) }
        }
        #expect(NoticePictureOutcome(.own, person: true).words == ["With its picture", "As a person's message"])
        #expect(NoticePictureOutcome(.icon, why: .tunnel).words == ["With the tile's icon", "Its own picture: the workspace is reached through its tunnel"])
        #expect(NoticePictureOutcome(.none).words.isEmpty && NoticePictureOutcome(code: "") == nil && NoticePictureOutcome(code: "later") == nil)
        #expect(Set(NoticePicture.Why.allCases.map(\.words)).count == NoticePicture.Why.allCases.count)
    }

    /// The record says it once a notification, content-free, and what became
    /// of each on this phone.
    @Test func theRecord() throws {
        func r(_ id: String, _ o: PushReceipt.Outcome, reason: String = "", picture: String = "", at: Double = 1) -> PushReceipt {
            PushReceipt(id: id, row: "n_" + id, kind: "tile", workspace: "w", at: at, outcome: o, reason: reason, picture: picture)
        }
        var ext = PushReceiptLog()
        ext.add(r("a", .shown))
        ext.add(r("a", .shown, picture: "own+p"))
        #expect(ext.entries.count == 1 && ext.entries[0].picture == "own+p", "said as it is opened, and with its picture: one entry")
        ext.add(r("b", .shown, picture: "icon/gone"))
        #expect(PushReceiptLog(data: ext.data) == ext)
        #expect(String(decoding: ext.data, as: UTF8.self).contains(#""p":"icon\/gone""#) || String(decoding: ext.data, as: UTF8.self).contains(#""p":"icon/gone""#))
        var app = PushReceiptLog()
        app.add(r("a", .dismissed, at: 5))
        app.add(r("b", .removed, reason: InboxTaken.done.rawValue, at: 6))
        let rows = PushReceivedRow.rows(PushReceiptLog.merged([ext, app]), workspace: "w").sorted { $0.id < $1.id }
        #expect(rows.map { $0.words(.iPhone) } == ["Dismissed on this iPhone", "Taken back: it was done"])
        #expect(rows.map(\.pictureWords) == [["With its picture", "As a person's message"], ["With the tile's icon", "Its own picture: it was gone"]])
        #expect(PushReceivedRow.words(.dismissed, reason: PushReceipt.inApp, .iPad) == "Dismissed in the app")
        #expect(Set(InboxTaken.allCases.map { PushReceivedRow.words(.removed, reason: $0.rawValue, .iPhone) }).count == InboxTaken.allCases.count)
        #expect(PushReceivedRow.words(.removed, reason: "", .iPhone) == "Taken back: read elsewhere", "an entry from before")
    }
}
