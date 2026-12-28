import Foundation
import Testing
@testable import XbinCore

// The app's notification diagnostics (D394): the status line is the first
// thing that is wrong; the test's answer is each phone's in xbind's words
// (a 409's by its code); the received record is a bounded, content-free ring
// two writers share; the copy holds no whole token, key or handle.

@Suite struct PushDiagnosticsTests {
    /// Everything right: on.
    static let good = PushHealthFacts(relaySet: true, permission: PushPermission(status: .authorized), token: String(repeating: "ab", count: 32),
                                      handle: true, relay: PushStep(at: 10), registered: true, xbind: PushStep(at: 11), enabled: true)

    @Test func theStatusLineIsTheFirstThingWrong() {
        var f = Self.good
        #expect(PushStatusLine.decide(f) == PushStatusLine(.on, "On for this iPhone"))

        // each wrong thing, with all the later ones wrong too: the earliest wins
        f = PushHealthFacts(relaySet: false, permission: PushPermission(status: .denied), token: nil, handle: false,
                            registered: false, enabled: false)
        #expect(PushStatusLine.decide(f).code == .noRelay)
        f.relaySet = true
        #expect(PushStatusLine.decide(f) == PushStatusLine(.notAllowed, "Not allowed on this iPhone.", fix: .openSettings))
        f.permission = PushPermission(status: .notDetermined)
        #expect(PushStatusLine.decide(f) == PushStatusLine(.notAsked, "Not asked on this iPhone yet.", fix: .allow))
        f.permission = PushPermission(status: .authorized, lockScreen: .disabled, notificationCenter: .disabled, alert: .disabled, alertStyle: .none)
        #expect(PushStatusLine.decide(f).code == .shownNowhere && PushStatusLine.decide(f).fix == .openSettings)
        f.permission = PushPermission(status: .authorized, lockScreen: .disabled, notificationCenter: .enabled, alert: .disabled)
        #expect(PushStatusLine.decide(f) == PushStatusLine(.noToken, "No token from Apple yet.", fix: .registerAgain))
        f.apns = PushStep(at: 5, error: "no valid aps-environment entitlement")
        #expect(PushStatusLine.decide(f) == PushStatusLine(.noToken, "No token from Apple: no valid aps-environment entitlement",
                                                            fix: .registerAgain, at: 5))
        f.token = "00ff"
        #expect(PushStatusLine.decide(f) == PushStatusLine(.relay, "Not registered at the relay yet.", fix: .registerAgain))
        f.relay = PushStep(at: 7, error: "The Internet connection appears to be offline.")
        f.handle = true // a handle kept from before, but its last step failed: the error says so
        #expect(PushStatusLine.decide(f) == PushStatusLine(.relay, "Not registered at the relay: The Internet connection appears to be offline.",
                                                            fix: .registerAgain, at: 7))
        f.relay = PushStep(at: 8)
        // the relay took it and the workspace refused it: no handle is kept, and the workspace's refusal is what's wrong
        f.handle = false
        f.xbind = PushStep(at: 9, error: "429: too many push registrations; try later")
        #expect(PushStatusLine.decide(f).words == "Not registered with this workspace: 429: too many push registrations; try later")
        f.xbind = nil
        #expect(PushStatusLine.decide(f).code == .relay)
        f.handle = true
        #expect(PushStatusLine.decide(f) == PushStatusLine(.workspace, "Not registered with this workspace yet.", fix: .registerAgain))
        f.needsNewHandle = true
        #expect(PushStatusLine.decide(f).words == "Not registered with this workspace: it needs a new relay handle.")
        f.xbind = PushStep(at: 9, error: "409: that device id is bound to another login")
        #expect(PushStatusLine.decide(f) == PushStatusLine(.workspace, "Not registered with this workspace: 409: that device id is bound to another login",
                                                            fix: .registerAgain, at: 9))
        f.xbind = PushStep(at: 10)
        f.needsNewHandle = false
        f.registered = true
        // off: xbind's words verbatim; an older xbind's (no words): the app's
        #expect(PushStatusLine.decide(f) == PushStatusLine(.off, "Phone notifications are off for this workspace."))
        f.serverWords = "Phone notifications are off for this workspace. An admin turns them on."
        #expect(PushStatusLine.decide(f) == PushStatusLine(.off, "Phone notifications are off for this workspace. An admin turns them on."))
        f.enabled = true
        #expect(PushStatusLine.decide(f) == PushStatusLine(.on, "On for this iPhone"))
        // on, but the last one didn't reach it: xbind's words beside the line
        f.lastResult = "apple"
        f.lastWords = "Not delivered: Apple refused it (BadDeviceToken)."
        #expect(PushStatusLine.decide(f) == PushStatusLine(.on, "On for this iPhone", detail: "Not delivered: Apple refused it (BadDeviceToken)."))
        f.lastResult = "ok"
        #expect(PushStatusLine.decide(f).detail.isEmpty)
        // still on its way is no failure; a code the app doesn't know is shown as xbind says it
        for wait in ["pending", "turn", "resolved"] {
            f.lastResult = wait
            #expect(PushStatusLine.decide(f).detail.isEmpty, "\(wait)")
        }
        f.lastResult = "restart"
        f.lastWords = "Not delivered: xbin restarted before it went out."
        #expect(PushStatusLine.decide(f).detail == "Not delivered: xbin restarted before it went out.")
        // what the workspace knows and the phone doesn't: xbind's why, in its words
        f.lastResult = "ok"
        f.serverWhy = "stale"
        f.serverWords = "Your phone has to register again."
        #expect(PushStatusLine.decide(f) == PushStatusLine(.workspace, "Your phone has to register again.", fix: .registerAgain))
        f.serverWhy = "off"
        f.serverWords = "Phone notifications are off for this workspace."
        #expect(PushStatusLine.decide(f) == PushStatusLine(.off, "Phone notifications are off for this workspace."))
        f.serverWhy = ""
        f.serverWords = "Phone notifications are on for this workspace."
        #expect(PushStatusLine.decide(f) == PushStatusLine(.on, "On for this iPhone"))
    }

    @Test func anAdminTurnsPushOnFromTheLine() throws {
        var f = Self.good
        f.enabled = false
        f.serverWhy = "off"
        f.serverWords = "Phone notifications are off for this workspace. A workspace admin turns them on."
        #expect(PushStatusLine.decide(f).fix == .none, "a person who may not: xbind's words, no button")
        f.admin = true
        f.serverWords = "Phone notifications are off for this workspace."
        #expect(PushStatusLine.decide(f) == PushStatusLine(.off, "Phone notifications are off for this workspace.", fix: .turnOn))
        #expect(PushDiagnosticsWords.fix(.turnOn) == "Turn on")
        let r = PushServerStatus.turnOn
        #expect(r.method == "PUT" && r.path == "/api/xbin/push/config" && r.body.flatMap { try? JSONValue(parsing: $0) } == .object([:]))
    }

    @Test func theInboxSaysItWhenNotOnButNotForANewInstall() {
        // on: nothing
        #expect(PushStatusLine.inbox(Self.good) == nil)
        // off for the workspace: the status line itself
        var off = Self.good
        off.enabled = false
        #expect(PushStatusLine.inbox(off)?.code == .off)
        // a new install: never asked, never registered — not a fault
        let fresh = PushHealthFacts(relaySet: true, permission: PushPermission(status: .notDetermined))
        #expect(!fresh.everRegistered && PushStatusLine.inbox(fresh) == nil)
        // never asked, but registered before (a handle kept, a step made, or listed): it says so
        for was in [PushHealthFacts(relaySet: true, permission: PushPermission(status: .notDetermined), handle: true),
                    PushHealthFacts(relaySet: true, permission: PushPermission(status: .notDetermined), xbind: PushStep(at: 1)),
                    PushHealthFacts(relaySet: true, permission: PushPermission(status: .notDetermined), registered: true)] {
            #expect(was.everRegistered && PushStatusLine.inbox(was)?.code == .notAsked)
        }
        // denied on a new install is a fault (the person said no)
        #expect(PushStatusLine.inbox(PushHealthFacts(relaySet: true, permission: PushPermission(status: .denied)))?.code == .notAllowed)
        // a build without a relay: push is off by configuration
        #expect(PushStatusLine.inbox(PushHealthFacts(relaySet: false, permission: PushPermission(status: .denied))) == nil)
    }

    @Test func unknownsDoNotAccuse() {
        // not read yet, offline: nothing is claimed wrong that isn't known
        let f = PushHealthFacts(relaySet: true, permission: nil, token: "ab", handle: true, registered: nil, enabled: nil)
        #expect(PushStatusLine.decide(f).code == .on)
    }

    @Test func permissionParts() {
        #expect(PushPermission(status: .provisional).allowed && PushPermission(status: .ephemeral).allowed)
        #expect(!PushPermission(status: .denied).allowed && !PushPermission(status: .notDetermined).allowed)
        #expect(PushPermission(status: .authorized, lockScreen: .disabled, notificationCenter: .disabled, alert: .enabled, alertStyle: .banner).shownSomewhere)
        #expect(!PushPermission(status: .authorized, lockScreen: .disabled, notificationCenter: .disabled, alert: .enabled, alertStyle: .none).shownSomewhere)
        #expect(PushPermission.seam("denied") == PushPermission(status: .denied, lockScreen: .disabled, notificationCenter: .disabled,
                                                                alert: .disabled, alertStyle: .none, sound: .disabled))
        #expect(PushPermission.seam("authorized")?.shownSomewhere == true)
        #expect(PushPermission.seam("nonsense") == nil)
        #expect(PushDiagnosticsWords.banners(PushPermission(status: .authorized, alertStyle: .alert), .iPhone) == "On, until dismissed")
        #expect(PushDiagnosticsWords.part(.notSupported, .iPhone) == "Not on this iPhone")
    }

    /// The device is the app's idiom: an iPad's sentences say iPad, every one
    /// of D394's — the line, its parts, the received rows, the copy.
    @Test func anIPadIsCalledAnIPad() throws {
        var f = Self.good
        f.device = .iPad
        #expect(PushStatusLine.decide(f) == PushStatusLine(.on, "On for this iPad"))
        f.permission = PushPermission(status: .denied)
        #expect(PushStatusLine.decide(f) == PushStatusLine(.notAllowed, "Not allowed on this iPad.", fix: .openSettings))
        #expect(PushStatusLine.inbox(f)?.words == "Not allowed on this iPad.")
        f.permission = PushPermission(status: .notDetermined)
        #expect(PushStatusLine.decide(f).words == "Not asked on this iPad yet.")
        f.permission = PushPermission(status: .authorized, lockScreen: .disabled, notificationCenter: .disabled, alert: .disabled, alertStyle: .none)
        #expect(PushStatusLine.decide(f).words == "Allowed, but shown nowhere on this iPad.")
        for d in DeviceNoun.allCases {
            #expect(PushDiagnosticsWords.part(.notSupported, d) == "Not on this \(d.name)")
            #expect(PushDiagnosticsWords.thisDevice(d) == "This \(d.name)")
            #expect(PushUnopened.locked.words(d) == "the \(d.name) wasn't unlocked since it started")
            #expect(PushUnopened.noKeys.words(d) == "this \(d.name) holds no workspace key")
            #expect(PushReceivedRow.words(.unopened, reason: "no-key", d) == "Shown as New activity: no key on this \(d.name) opens it")
        }
        #expect(DeviceNoun.allCases.map(\.name) == ["iPhone", "iPad"])
        // no iPhone left in an iPad's words
        let all = [PushDiagnosticsWords.notAsked(.iPad), PushDiagnosticsWords.notAllowed(.iPad), PushDiagnosticsWords.shownNowhere(.iPad),
                   PushDiagnosticsWords.on(.iPad), PushDiagnosticsWords.thisDevice(.iPad), PushDiagnosticsWords.part(.notSupported, .iPad)]
            + PushUnopened.allCases.map { $0.words(.iPad) }
        #expect(all.allSatisfy { !$0.contains("iPhone") })
    }

    @Test func theWorkspaceStatusReadsBothRoutes() throws {
        // D391's GET /push/status
        let full = try JSONValue(parsing: """
        {"enabled": false, "why": "off", "words": "Phone notifications are off for this workspace.", "workspace": "Zm9v", "admin": true,
         "devices": [{"deviceId": "d1", "kinds": ["agent", "inbox"], "created": 1766330000, "updated": 1766330100, "lastSent": 1766330200,
                      "lastTry": 1766330200, "lastResult": "apple", "lastWords": "Not delivered: Apple refused it (BadTopic).", "sent": 3, "failed": 1}],
         "log": [{"id": "p1", "at": 1766330200, "row": "n_0123456789abcdefghij", "kind": "tile", "source": "apps/welcome",
                  "push": {"state": "failed", "why": "apple", "words": "Not delivered: Apple refused it (BadTopic).", "devices": 1, "delivered": 0},
                  "devices": [{"deviceId": "d1", "result": "apple", "words": "Not delivered: Apple refused it (BadTopic).", "at": 1766330201}]},
                 {"id": "p0", "at": 1766330100, "kind": "test", "source": "xbind", "push": {"state": "none", "why": "off",
                  "words": "Not sent to a phone: phone notifications are off for this workspace."}}]}
        """)
        let s = PushServerStatus(json: full)
        #expect(!s.enabled && s.why == "off" && s.admin && s.workspace == "Zm9v")
        #expect(s.words == "Phone notifications are off for this workspace.")
        let d = try #require(s.device("d1"))
        #expect(d.kinds == ["agent", "inbox"] && d.registeredAt == 1766330100 && d.lastSent == 1766330200)
        #expect(d.lastResult == "apple" && d.lastWords == "Not delivered: Apple refused it (BadTopic)." && d.sent == 3 && d.failed == 1)
        #expect(s.log.count == 2 && s.log[0].source == "apps/welcome" && s.log[0].state == "failed" && s.log[0].row == "n_0123456789abcdefghij")
        #expect(s.log[0].devices == [PushLogEntry.Device(deviceId: "d1", result: "apple", words: "Not delivered: Apple refused it (BadTopic).", at: 1766330201)])
        #expect(s.log[1].words == "Not sent to a phone: phone notifications are off for this workspace." && s.log[1].row.isEmpty)
        #expect(s.log[0].clearedWords.isEmpty)
        let cleared = try #require(PushLogEntry(json: try JSONValue(parsing: """
        {"id": "p2", "at": 5, "kind": "tile", "source": "apps/welcome", "push": {"state": "pushed", "words": "Sent to 1 phone.",
         "cleared": {"at": 9, "via": "web", "words": "Taken back from your phone: read on the web."}}}
        """)))
        #expect(cleared.words == "Sent to 1 phone." && cleared.clearedWords == "Taken back from your phone: read on the web.")

        // GET /devices/push (every xbind): no words, no log; POST's `device`
        let old = PushServerStatus(json: try JSONValue(parsing: #"{"workspace":"Zm9v","enabled":true,"devices":[{"deviceId":"d1","kinds":[],"created":5,"updated":0}],"features":["inbox/1"]}"#))
        #expect(old.enabled && old.words.isEmpty && old.log.isEmpty && old.device("d1")?.registeredAt == 5)
        let reg = PushServerStatus(json: try JSONValue(parsing: #"{"device":{"deviceId":"d2","kinds":["tile"],"needsNewHandle":true,"relayError":"handle_bound"},"workspace":"w","enabled":true}"#))
        #expect(reg.device("d2")?.needsNewHandle == true && reg.device("d2")?.relayError == "handle_bound")
    }

    @Test func theTestAnswerIsEachPhonesOwn() throws {
        let final = try JSONValue(parsing: """
        {"devices": 2, "results": [{"deviceId": "d1", "result": "ok", "words": "Sent to 1 phone."},
                                   {"deviceId": "d2", "result": "apple", "words": "Not delivered: Apple refused it (BadDeviceToken)."}],
         "words": "Sent to 1 phone."}
        """)
        let a = PushTestAnswer.from(status: 202, json: final, error: "")
        #expect(a.sent && a.words.isEmpty)
        #expect(a.phones == [PushTestAnswer.Phone(deviceId: "d1", result: "ok", words: "Sent to 1 phone."),
                             PushTestAnswer.Phone(deviceId: "d2", result: "apple", words: "Not delivered: Apple refused it (BadDeviceToken).")])
        // an older xbind's 202: the count alone — the app's words, as before
        #expect(PushTestAnswer.from(status: 202, json: try JSONValue(parsing: #"{"devices":1}"#), error: "")
                == PushTestAnswer(words: "Sent — it should arrive in a few seconds.", sent: true))
        // a phone with no answer within the bound: pending, its words as they come
        let late = PushTestAnswer.from(status: 202, json: try JSONValue(parsing: """
        {"devices": 1, "results": [{"deviceId": "d1", "result": "pending", "words": "No answer yet: it may still arrive."}]}
        """), error: "")
        #expect(late.phones.first?.waiting == true && late.phones.first?.ok == false && late.phones.first?.words == "No answer yet: it may still arrive.")
        // 409s carry a code and no words: the status sentence held for that code, else the refusal's error
        let held: (String) -> String? = { $0 == "off" ? "Phone notifications are off for this workspace." : nil }
        for code in ["off", "no-device", "stale"] {
            let body = try JSONValue(parsing: #"{"error":"no device is registered for push","code":"\#(code)"}"#)
            #expect(PushTestAnswer.from(status: 409, json: body, error: "", held: held).words
                    == (code == "off" ? "Phone notifications are off for this workspace." : "no device is registered for push"))
        }
        // xbind's own words when it sends them; an older xbind's 409 (no code)
        #expect(PushTestAnswer.from(status: 409, json: try JSONValue(parsing: #"{"code":"off","words":"Off here."}"#), error: "").words == "Off here.")
        #expect(PushTestAnswer.from(status: 409, json: try JSONValue(parsing: #"{"error":"no device is registered for push"}"#), error: "").words
                == "Push isn't on for this workspace yet (an admin turns it on), or this device isn't registered.")
        #expect(PushTestAnswer.from(status: 429, json: nil, error: "").words == "Too many test pushes — wait a minute.")
        #expect(PushTestAnswer.from(status: 503, json: nil, error: "503: the push queue is full; try later")
                == PushTestAnswer(words: "503: the push queue is full; try later", sent: false))
    }

    // MARK: the received record

    static func receipt(_ id: String, _ o: PushReceipt.Outcome, at: Double, ws: String = "w1", row: String = "", kind: String = "tile",
                        reason: String = "") -> PushReceipt {
        PushReceipt(id: id, row: row, kind: kind, workspace: ws, at: at, outcome: o, reason: reason)
    }

    @Test func theRingKeepsTheNewestFifty() {
        var log = PushReceiptLog()
        for i in 0..<60 { log.add(Self.receipt("n\(i)", .shown, at: Double(i))) }
        #expect(log.entries.count == 50 && log.entries.first?.id == "n10" && log.entries.last?.id == "n59")
        // stored and read back: the same ring; garbage reads as an empty one
        #expect(PushReceiptLog(data: log.data) == log)
        #expect(PushReceiptLog(data: Data("not json".utf8)).entries.isEmpty && PushReceiptLog(data: nil).entries.isEmpty)
    }

    @Test func aReceiptIsSmallAndContentFree() throws {
        let r = Self.receipt("6F1E2D3C-4B5A-4978-8695-A4B3C2D1E0F9", .unopened, at: 1766330000.4, ws: "", row: "", kind: "", reason: "no-key")
        let json = String(decoding: try JSONEncoder().encode(r), as: UTF8.self)
        // short keys, empty fields left out, the time in whole seconds
        let back = try JSONValue(parsing: json)
        #expect(Set(back.objectValue?.keys.map { $0 } ?? []) == ["i", "t", "o", "x"])
        #expect(back["t"]?.doubleValue == 1766330000)
        // fifty as they come (a UUID, a row id, a kind, the app's workspace id): a Keychain item of a few KB
        var log = PushReceiptLog()
        for i in 0..<50 {
            log.add(PushReceipt(id: UUID().uuidString, row: "n_0123456789abcdefghij", kind: "agent.permission",
                                workspace: UUID().uuidString.lowercased(), at: 1766330000 + Double(i), outcome: .removed))
        }
        #expect(log.data.count < 10_000, "\(log.data.count) bytes")
        // …and the worst case, every field clipped at its longest
        for i in 0..<50 {
            log.add(PushReceipt(id: String(repeating: "x", count: 200) + "\(i)", row: String(repeating: "r", count: 200),
                                kind: String(repeating: "k", count: 200), workspace: String(repeating: "w", count: 200),
                                at: 1766330000, outcome: .unopened, reason: String(repeating: "z", count: 200)))
        }
        #expect(log.data.count < 20_000, "\(log.data.count) bytes")
        // Debug's in-app draw keeps the push's own identifier
        #expect(PushReceipt(id: "drawn.ABC", at: 1, outcome: .removed).id == "ABC")
    }

    @Test func twoWritersMakeOneRowPerNotification() {
        // the extension's ring and the app's
        let nse = PushReceiptLog([Self.receipt("a", .shown, at: 100, row: "n_a"), Self.receipt("b", .shown, at: 110, kind: "agent.turn"),
                                  Self.receipt("c", .unopened, at: 120, ws: "", kind: "", reason: "no-key"),
                                  Self.receipt("d", .shown, at: 130, ws: "w2")])
        let app = PushReceiptLog([Self.receipt("b", .here, at: 110, kind: ""), Self.receipt("a", .removed, at: 200, kind: ""),
                                  Self.receipt("e", .opened, at: 140, kind: "test")])
        let merged = PushReceiptLog.merged([nse, app])
        #expect(merged.map(\.at) == merged.map(\.at).sorted())
        let rows = PushReceivedRow.rows(merged, workspace: "w1")
        // newest first by when it came; w2's left out, the unopened one (no workspace) kept
        #expect(rows.map(\.id) == ["e", "c", "b", "a"])
        let a = rows[3], b = rows[2], c = rows[1]
        #expect(a.at == 100 && a.outcome == .removed && a.row == "n_a" && a.kind == "tile" && a.words(.iPhone) == "Taken back: read elsewhere")
        #expect(b.outcome == .here && b.kind == "agent.turn" && b.words(.iPhone) == "No banner: you were looking at it")
        #expect(c.words(.iPhone) == "Shown as New activity: no key on this iPhone opens it")
        #expect(rows[0].words(.iPhone) == "Opened")
        #expect(PushReceivedRow.rows(merged).count == 5)
        #expect(PushReceivedRow.words(.shown, reason: "", .iPhone) == "Shown")
        // every reason has words of its own
        #expect(Set(PushUnopened.allCases.map { $0.words(.iPhone) }).count == PushUnopened.allCases.count)
    }

    @Test func openingSaysWhyNot() {
        let env = PushEnvelope(epk: Data(count: 32), nonce: Data(count: 12), sealed: Data(count: 16))
        let good = Data(#"{"v":1,"ws":"push-1","kind":"tile","title":"t"}"#.utf8)
        #expect(PushOpener.openReporting(env, candidates: [], open: { _ in nil }) == .unopened(.noKeys))
        #expect(PushOpener.openReporting(env, candidates: [("a", "push-1")], open: { _ in nil }) == .unopened(.noKey))
        #expect(PushOpener.openReporting(env, candidates: [("a", "push-1")], open: { _ in Data("{}".utf8) }) == .unopened(.payload))
        #expect(PushOpener.openReporting(env, candidates: [("a", "push-2")], open: { _ in good }) == .unopened(.workspace))
        let o = PushOpener.openReporting(env, candidates: [("x", "push-9"), ("a", "push-1")], open: { $0 == "a" ? good : nil })
        #expect(o.opened?.appWorkspace == "a" && o.opened?.payload.kind == "tile")
        // the old entry point agrees
        #expect(PushOpener.open(env, candidates: [("a", "push-1")], open: { _ in good })?.appWorkspace == "a")
        #expect(PushOpener.open(env, candidates: [("a", "push-2")], open: { _ in good }) == nil)
    }

    // MARK: the inbox's `push` op (a row's trail changed, nothing else)

    @Test func aTrailsChangeIsNoNewNotification() throws {
        func row(_ id: String, seq: Int, updated: Int, push: JSONValue? = nil) throws -> InboxRow {
            var o: [String: JSONValue] = ["id": .string(id), "sender": "tile", "source": "apps/cal", "tile": "apps/cal", "kind": "tile",
                                          "title": .string("T \(id)"), "link": "c/apps/cal/", "level": "normal", "state": "unread",
                                          "seq": .int(Int64(seq)), "created": .int(Int64(updated)), "updated": .int(Int64(updated)), "count": 1]
            if let push { o["push"] = push }
            return try #require(InboxRow(json: .object(o)))
        }
        var m = InboxMirror()
        let counts = InboxCounts(unread: 2, badge: 2)
        m.apply(list: [try row("n_a", seq: 3, updated: 100), try row("n_b", seq: 4, updated: 200)], counts: counts, seq: 4)
        let before = m.live.map(\.id)
        // the event: op push, the counts inline as they were, a new seq (any op reads so)
        let e = try #require(InboxEvent(json: try JSONValue(parsing: #"{"op":"push","ids":["n_a"],"counts":{"unread":2,"badge":2},"seq":5}"#)))
        #expect(e.op == "push" && e.counts == counts && e.seq == 5)
        m.apply(counts: e.counts, seq: e.seq)
        // the sweep re-sends the row: its trail and a new seq, nothing else changed
        let trail: JSONValue = ["state": "pushed", "words": "Sent to 1 phone.", "cleared": ["at": 9, "via": "web", "words": "Taken back"]]
        let changed = m.apply(sweep: InboxSweep(items: [try row("n_a", seq: 5, updated: 100, push: trail)], seq: 5, counts: counts))
        #expect(changed && m.rows.count == 2 && m.counts == counts && m.live.map(\.id) == before, "no new row, no new count, the same order")
        // and the phone keeps its notification: the row is still unread
        let d = InboxDelivered(identifier: "x", app: "w", nid: "n_a", date: Date(timeIntervalSince1970: 50))
        #expect(InboxSweepRule.stale([d], app: "w", mirror: m, sweptAt: Date(timeIntervalSince1970: 60)).isEmpty)
    }

    // MARK: the copy

    @Test func theCopyHoldsNoSecretAndNoMiddot() throws {
        let token = String(repeating: "c0ffee", count: 10) + "abcd"
        let handle = "hAnDlE-0123456789abcdefghijklmnop"
        let received = PushReceivedRow.rows([Self.receipt("6F1E2D3C-4B5A-4978-8695-A4B3C2D1E0F9", .shown, at: 1766330000, row: "n_0123456789abcdefghij")])
        let i = PushDiagnosticsReport.Input(
            app: "0.3.102 (202612210101)", workspace: "ws.example", line: PushStatusLine.decide(Self.good),
            permission: PushPermission(status: .authorized), token: token, apns: nil, production: true, relayHost: "notif-fwd.xbin.dev",
            handle: handle, steps: PushSteps.Workspace(relay: PushStep(at: 1766330000), handleAt: 1766329000, xbind: PushStep(at: 1766330001)),
            device: PushServerDevice(deviceId: "d1", kinds: ["agent", "tile"], updated: 1766330001, lastSent: 1766330002, lastResult: "ok"),
            registered: true, received: received,
            log: [try #require(PushLogEntry(json: ["at": 1766330002, "kind": "tile", "source": "apps/welcome", "push": ["state": "pushed", "words": "Sent to 1 phone."]]))],
            noun: .iPhone)
        let text = PushDiagnosticsReport.text(i)
        #expect(!text.contains(token) && !text.contains(handle) && !text.contains("c0ffeec0f"))
        #expect(text.contains("Apple's token: Yes, c0ffeec0…") && text.contains("Relay handle: hAnDlE-0… made 2025-12-21"))
        #expect(text.contains("Environment: Production") && text.contains("Relay: notif-fwd.xbin.dev"))
        #expect(text.contains("Status: On for this iPhone") && text.contains("Kinds: agent, tile") && text.contains("Received (1)"))
        #expect(text.contains("Tile: Shown") && text.contains("apps/welcome tile: Sent to 1 phone."))
        #expect(!text.contains("·"))
        // no workspace record from an xbind without the route
        var old = i
        old.log = nil
        #expect(!PushDiagnosticsReport.text(old).contains("The workspace's record"))
        // an iPad's copy names it so
        var pad = i
        pad.noun = .iPad
        #expect(PushDiagnosticsReport.text(pad).contains("\nThis iPad\n") && !PushDiagnosticsReport.text(pad).contains("This iPhone"))
    }

    @Test func noWordHereHasAMiddot() {
        var all = [PushDiagnosticsWords.noRelay, PushDiagnosticsWords.notAsked(.iPhone), PushDiagnosticsWords.notAllowed(.iPad),
                   PushDiagnosticsWords.shownNowhere(.iPhone), PushDiagnosticsWords.noToken(nil), PushDiagnosticsWords.notAtRelay(nil),
                   PushDiagnosticsWords.notWithWorkspace(nil), PushDiagnosticsWords.offFallback, PushDiagnosticsWords.on(.iPad),
                   PushDiagnosticsWords.testSentOld, PushDiagnosticsWords.testTooMany]
        all += PushUnopened.allCases.map { $0.words(.iPad) }
        #expect(all.allSatisfy { !$0.contains("·") && !$0.isEmpty })
        #expect(PushDiagnosticsWords.kind("agent.permission") == "Agent permission" && PushDiagnosticsWords.kind("tile.partition-switch") == "Tile")
        #expect(PushDiagnosticsWords.kind("") == "Unknown kind" && PushDiagnosticsWords.short("abcdefghij") == "abcdefgh…")
    }
}
