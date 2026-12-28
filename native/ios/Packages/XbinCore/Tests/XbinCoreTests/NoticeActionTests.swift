import Foundation
import Testing
@testable import XbinCore

/// A tile's buttons on its notification (D423; native/spec/push.md §2.3):
/// the payload's, against native/spec/push-vectors.json, and a row's; the
/// category iOS draws them from; what a press sends, and what is said of it.
@Suite struct NoticeActionTests {
    func payload(_ name: String) throws -> PushPayload {
        let all = try #require(try Resources.json("push-vectors.json")["vectors"]?.arrayValue)
        let v = try #require(all.first { $0["name"]?.stringValue == name }, "vector \(name)")
        let plain = try #require(v["plaintext"]?.stringValue)
        return try #require(PushPayload(plaintext: Data(plain.utf8)))
    }

    @Test func theVector() throws {
        let p = try payload("tile notification with buttons")
        #expect(p.count == 2 && p.tile == "apps/mail" && p.category == "xbin.tile")
        #expect(p.actions == [
            NoticeAction(id: "archive", label: "Archive", icon: "archive"),
            NoticeAction(id: "reply", label: "Reply…", icon: "reply", input: .init(placeholder: "Your reply", button: "Send")),
            NoticeAction(id: "delete", label: "Delete", destructive: true),
            NoticeAction(id: "open", label: "See the thread", open: "c/apps/mail/#m=42&thread"),
        ])
        #expect(p.userInfo["count"] == "2" && p.userInfo["nid"] == "n_0p6v3m8k4s2g000cq1xa")
        // every other vector has none, and says so by saying nothing
        for name in ["tile notification, inbox row", "test, empty link", "agent turn, inbox row with xbind's group"] {
            let q = try payload(name)
            #expect(q.actions.isEmpty && q.count == 0 && q.userInfo["count"] == nil && q.userInfo["acts"] == nil, "\(name)")
        }
        // the send is said without buttons too (D438): what a dismissal told late names
        let d = try payload("quiet agent turn")
        #expect(d.actions.isEmpty && d.count == 1 && d.userInfo["count"] == "1" && d.userInfo["acts"] == nil)
        #expect(NoticePress.of(info: d.userInfo, action: "do:archive", text: nil) == nil)
    }

    /// All of them, well-formed, or none.
    @Test func wholeOrNone() throws {
        func actions(_ json: String, link: String = "c/apps/mail/", id: String = "n_0p6v3m8k4s2g000cq1xa", count: String = "1") throws -> [NoticeAction] {
            let p = PushPayload(plaintext: Data(#"{"v":1,"ws":"w","kind":"tile","title":"t","link":"\#(link)","id":"\#(id)","count":\#(count),"actions":\#(json)}"#.utf8))
            return try #require(p).actions
        }
        let ok = #"{"id":"a","label":"Archive"}"#
        #expect(try actions("[\(ok)]").count == 1)
        for bad in [#"{"id":"b"}"#, #"{"id":"","label":"x"}"#, #"{"id":"a b","label":"x"}"#, #"{"id":"b","label":"  "}"#, #""b""#, ok,
                    #"{"id":"b","label":"x","open":"c/apps/other/"}"#, #"{"id":"b","label":"x","open":"https://evil.example"}"#,
                    #"{"id":"b","label":"x","open":"xbin/agent#r=1"}"#] {
            #expect(try actions("[\(ok),\(bad)]").isEmpty, "\(bad)")
        }
        #expect(try actions("[]").isEmpty)
        #expect(try actions("{}").isEmpty)
        #expect(try actions("[\((1...5).map { #"{"id":"\#($0)","label":"x"}"# }.joined(separator: ","))]").isEmpty, "five")
        #expect(try actions("[\(ok)]", id: "42").isEmpty, "no row to act on")
        #expect(try actions("[\(ok)]", count: "0").isEmpty, "no send named")
        #expect(try actions("[\(ok)]", link: "agent/s-1").isEmpty, "not a tile's")
    }

    @Test func aRowsButtonsAndWhatBecameOfOne() throws {
        func row(_ extra: String, sender: String = "tile") throws -> InboxRow {
            let j = #"{"id":"n_1","sender":"\#(sender)","tile":"apps/mail","title":"t","count":2,"seq":1,"actions":[{"id":"a","label":"Archive"}]\#(extra)}"#
            return try #require(InboxRow(json: try JSONValue(parsing: Data(j.utf8))))
        }
        let r = try row("")
        #expect(r.actions.map(\.id) == ["a"] && r.acted == nil && InboxActsLook(r) == InboxActsLook(r, here: .init(count: 1, busy: "a")), "a press of an earlier send isn't this one's")
        #expect(try row("", sender: "xbin").actions.isEmpty)
        #expect(InboxActsLook(r, here: .init(count: 2, busy: "a")).busy == "a")
        let running = try row(#","acted":{"action":"a","state":"running","via":"web","at":5}"#)
        #expect(InboxActsLook(running).busy == "a" && InboxActsLook(running).why == "")
        let failed = try row(#","acted":{"action":"a","state":"failed","via":"device:x","at":5,"why":"mail answered 500."}"#)
        #expect(InboxActsLook(failed).why == "mail answered 500." && InboxActsLook(failed).busy == "")
        #expect(InboxActsLook(failed, here: .init(count: 2, busy: "a")).why == "", "pressed again")
        #expect(InboxActsLook(failed, here: .init(count: 2, why: "mail is switched off")).why == "mail is switched off")
        let done = try row(#","acted":{"action":"a","state":"done"}"#)
        #expect(InboxActsLook(done).did == "Archive")
        #expect(try row(#","acted":{"action":"a","state":"exploded"}"#).acted == nil)
    }

    @Test func theCategory() throws {
        let p = try payload("tile notification with buttons")
        let c = NoticeCategory(p.actions, tile: p.tile, appLock: false)
        #expect(c.identifier.hasPrefix("xbin.do.") && c.identifier.count == 24)
        #expect(c.buttons.map(\.identifier) == ["do:archive", "do:reply", "do:delete", "do:open"])
        #expect(c.buttons.map(\.title) == ["Archive", "Reply…", "Delete", "See the thread"])
        // destroying and writing want the phone unlocked; opening comes to the front
        #expect(c.buttons.map(\.unlock) == [false, true, true, false])
        #expect(c.buttons.map(\.destructive) == [false, false, true, false])
        #expect(c.buttons.map(\.foreground) == [false, false, false, true])
        #expect(c.buttons[1].input == .init(placeholder: "Your reply", button: "Send"))
        #expect(NoticeCategory(p.actions, tile: p.tile, appLock: true).buttons.map(\.unlock) == [true, true, true, true], "under the app's lock, every one")
        // one that says so (an approval), and it is another category than the same words without
        let plain = NoticeAction(id: "approve", label: "Approve")
        let json = try JSONValue(parsing: Data(#"[{"id":"approve","label":"Approve","unlock":true}]"#.utf8))
        let locked = NoticeAction.list(json: json, tile: "apps/mail")
        #expect(locked == [NoticeAction(id: "approve", label: "Approve", unlock: true)] && locked[0].json == json.arrayValue?.first)
        let one = NoticeCategory(locked, tile: "apps/mail", appLock: false)
        #expect(one.buttons.map(\.unlock) == [true] && !one.buttons[0].destructive && one.identifier != NoticeCategory([plain], tile: "apps/mail", appLock: false).identifier)
        // the same buttons, the same category; anything of them, or another tile's, another
        #expect(NoticeCategory(p.actions, tile: p.tile, appLock: false).identifier == c.identifier)
        var other = p.actions
        other[0].label = "Archive it"
        let ids = [c.identifier, NoticeCategory(p.actions, tile: p.tile, appLock: true).identifier, NoticeCategory(other, tile: p.tile, appLock: false).identifier,
                   NoticeCategory(p.actions, tile: "apps/other", appLock: false).identifier, NoticeCategory(Array(p.actions.dropLast()), tile: p.tile, appLock: false).identifier]
        #expect(Set(ids).count == ids.count)
    }

    @Test func pruning() {
        let app = ["xbin.tile", "xbin.agent.turn"]
        let few = (0..<23).map { "xbin.do.\($0)" }
        #expect(NoticeCategory.stale(registered: app + few, used: []).isEmpty, "few: left alone")
        let many = (0..<30).map { "xbin.do.\($0)" }
        let gone = NoticeCategory.stale(registered: app + many, used: ["xbin.do.3", "xbin.tile"], adding: "xbin.do.7")
        #expect(gone == Set(many).subtracting(["xbin.do.3", "xbin.do.7"]), "a delivered notification's stays, the new one's, and the app's own")
    }

    @Test func aPress() throws {
        let p = try payload("tile notification with buttons")
        let info = p.userInfo
        guard case .act(let a)? = NoticePress.of(info: info, action: "do:archive", text: nil) else { Issue.record("archive"); return }
        #expect(a.row == "n_0p6v3m8k4s2g000cq1xa" && a.count == 2 && a.action.label == "Archive" && a.text == "" && !a.isEmpty)
        #expect(a.request.method == "POST" && a.request.path == "/api/xbin/notifications/n_0p6v3m8k4s2g000cq1xa/act")
        let sent = try JSONValue(parsing: a.request.body ?? Data())
        #expect(sent == ["action": "archive", "count": 2])
        guard case .act(let r)? = NoticePress.of(info: info, action: "do:reply", text: " Yes\nat noon ") else { Issue.record("reply"); return }
        let words = try JSONValue(parsing: r.request.body ?? Data())
        #expect(words == ["action": "reply", "count": 2, "text": "Yes\nat noon"])
        guard case .act(let e)? = NoticePress.of(info: info, action: "do:reply", text: " ") else { Issue.record("an empty reply"); return }
        #expect(e.isEmpty)
        #expect(NoticePress.of(info: info, action: "do:open", text: nil) == .open(link: "c/apps/mail/#m=42&thread"))
        // not a button of it: the app's own actions, one it hasn't, a notification without
        for action in ["open", "mute", "do:", "do:wipe", "com.apple.UNNotificationDefaultActionIdentifier"] {
            #expect(NoticePress.of(info: info, action: action, text: nil) == nil, "\(action)")
        }
        let without = try payload("tile notification, inbox row").userInfo
        #expect(NoticePress.of(info: without, action: "do:archive", text: nil) == nil)
        var elsewhere = info
        elsewhere["link"] = "c/apps/other/"
        #expect(NoticePress.of(info: elsewhere, action: "do:open", text: nil) == nil, "an open out of the notification's tile")
    }

    let act = NoticeAct(row: "n_1", count: 1, action: NoticeAction(id: "archive", label: "Archive"))
    let reply = NoticeAct(row: "n_1", count: 1, action: NoticeAction(id: "reply", label: "Reply…", input: .init()), text: "On my way")

    @Test func whatItCameTo() throws {
        func outcome(_ act: NoticeAct, _ status: Int, _ json: String) throws -> NoticeActOutcome {
            .of(act, status: status, json: try? JSONValue(parsing: Data(json.utf8)))
        }
        #expect(try outcome(act, 200, #"{"row":{"acted":{"action":"archive","state":"done"}}}"#) == .done)
        #expect(try outcome(act, 200, #"{"row":{"acted":{"action":"archive","state":"failed","why":"mail answered 500."}}}"#) == .failed("mail answered 500."))
        #expect(try outcome(act, 202, #"{"row":{"acted":{"action":"archive","state":"running"}}}"#) == .running)
        #expect(try outcome(act, 409, #"{"error":"mail is switched off","code":"tile"}"#) == .failed("Mail is switched off."))
        #expect(try outcome(act, 404, "<html>") == .failed("xbin refused it (404)."))
        // pressed on the web a moment ago: the same button, done; another, or words of one's own, not
        let done = #"{"error":"this notification was answered: Archive","code":"acted","row":{"acted":{"action":"archive","state":"done"}}}"#
        #expect(try outcome(act, 409, done) == .done)
        #expect(try outcome(reply, 409, done) == .failed("This notification was answered: Archive."))
        #expect(try outcome(reply, 409, #"{"error":"answered","row":{"acted":{"action":"reply","state":"done"}}}"#) == .failed("Answered."), "someone else's words were sent, not these")
    }

    @Test func noAnswer() {
        func row(_ acted: InboxActed?, count: Int = 1) -> InboxRow { InboxRow(id: "n_1", tile: "apps/mail", count: count, acted: acted) }
        let gone = NoticeActOutcome.failed("Acme can't be reached.")
        #expect(NoticeActOutcome.unanswered(act, reread: false, row: nil, workspace: "Acme") == gone)
        #expect(NoticeActOutcome.unanswered(act, reread: true, row: nil, workspace: "Acme") == .done, "it left the inbox")
        #expect(NoticeActOutcome.unanswered(act, reread: true, row: row(nil), workspace: "Acme") == gone)
        #expect(NoticeActOutcome.unanswered(act, reread: true, row: row(.init(action: "archive", state: .running)), workspace: "Acme") == .running)
        #expect(NoticeActOutcome.unanswered(act, reread: true, row: row(.init(action: "archive", state: .failed, why: "mail answered 500.")), workspace: "Acme") == .failed("mail answered 500."))
        #expect(NoticeActOutcome.unanswered(act, reread: true, row: row(.init(action: "reply", state: .running)), workspace: "Acme") == gone, "another button's")
        #expect(NoticeActOutcome.unanswered(act, reread: true, row: row(.init(action: "archive", state: .done), count: 2), workspace: "") == .failed("xbin can't be reached."), "another send's")
    }

    @Test func theWords() {
        #expect(NoticeActWords.failed(act, "mail answered 500.") == .init(title: "Couldn't do 'Archive'", body: "mail answered 500."))
        #expect(NoticeActWords.failed(reply, "Acme can't be reached.").body == "Acme can't be reached.\nYou wrote: On my way", "what was typed is not lost")
        #expect(NoticeActWords.identifier("n_1") == "xbin.act:n_1")
    }
}
