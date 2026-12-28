import XCTest

/// A tile's buttons on its notification (D423; native/spec/push.md §2.3),
/// against the e2e xbind and a tile that keeps what it hears (apps/buttons,
/// scripts/testdata/e2e-tiles). What a button calls is never on the phone:
/// each test reads from the tile what a press sent.
///
/// The first two need sealed pushes on the simulator, as XbinInboxTests'
/// (XBIN_E2E_PUSH=1): the category is the one the extension's code
/// registers for exactly those buttons, and the press is Springboard's.
///
/// - test01: a push with buttons: held, it shows the tile's, then Open and
///   Mute this tile; Archive runs without the app coming to the front — the
///   tile hears it once, the row is resolved by this device; Reply… sends
///   what was typed.
/// - test02: a tile that fails: a quiet notification says so, with the
///   tile's status and the same buttons; the row stays as it was.
/// - test03: the app's inbox: the row's buttons — Archive (the row isn't
///   opened by it), a reply in place, a failure under the row, a slow tile's
///   working mark, one that opens (which ends nothing).
final class XbinNoticeActionsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    var relay: String { ProcessInfo.processInfo.environment["XBIN_E2E_PUSH_RELAY"] ?? "" }
    let tile = "apps/buttons"

    func mail(_ n: Int) -> String {
        """
        [{"id":"archive","label":"Archive","icon":"archive","call":{"path":"messages/\(n)/archive","body":{"n":\(n)}}},
         {"id":"reply","label":"Reply…","icon":"reply","input":{"placeholder":"Your reply","button":"Send"},"call":{"path":"messages/\(n)/reply"}},
         {"id":"delete","label":"Delete","icon":"trash","destructive":true,"call":{"method":"DELETE","path":"messages/\(n)"}},
         {"id":"thread","label":"See the thread","open":"#thread=\(n)"}]
        """
    }

    @MainActor
    func test01OnTheNotification() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.server.buttonsReady()
        try await e.inboxPushReady(relay)
        e.goHome()

        let row = try await e.server.tileNotify(tile, title: "E2E lunch on Friday?", body: "The place by the canal", link: "#thread=1", collapse: "m-1", actions: mail(1))
        e.expect(e.notifyBanner("E2E lunch on Friday?"), 90, "the push's banner")
        e.notifyActions("E2E lunch on Friday?", until: "Archive")
        for title in ["Archive", "Reply…", "Delete", "See the thread", "Open", "Mute this tile"] {
            XCTAssertTrue(e.springboard.buttons[title].exists, "\(title) under the notification")
        }
        e.shot("actions-01-notification")
        e.springboard.buttons["Archive"].tap()
        await e.eventually("archived, by this device", timeout: 40) {
            let r = try await e.server.inboxRow(row)
            return r?["state"] as? String == "resolved" && (r?["via"] as? String ?? "").hasPrefix("device:")
        }
        let me = try await e.server.userID()
        let heard = try await e.server.buttonsHeard().filter { $0.url.hasPrefix("/messages/1/") }
        XCTAssertEqual(heard, [.init(method: "POST", url: "/messages/1/archive", body: #"{"n":1}"#, user: me)], "the tile heard it once, for the person")
        XCTAssertTrue(e.until(20) { !e.probe().contains("E2E lunch on Friday?|") }, "gone from the phone: \(e.probe())")

        // a reply, typed on the notification
        let second = try await e.server.tileNotify(tile, title: "E2E the contract", body: "Before noon?", collapse: "m-2", actions: mail(2))
        e.expect(e.notifyBanner("E2E the contract"), 90, "the second banner")
        e.notifyActions("E2E the contract", until: "Reply…")
        e.springboard.buttons["Reply…"].tap()
        e.dismissKeyboardTip() // (it lay over Send, on a simulator just erased)
        e.springboard.typeText("Yes at noon")
        e.shot("actions-02-reply")
        let send = e.springboard.buttons["Send"]
        if send.waitForExistence(timeout: 5) { send.tap() } else { e.springboard.typeText("\n") }
        await e.eventually("the reply done", timeout: 40) { try await e.server.inboxRow(second)?["state"] as? String == "resolved" }
        let words = try await e.server.buttonsHeard().last { $0.url == "/messages/2/reply" }
        XCTAssertEqual(words?.body, #"{"text":"Yes at noon"}"#, "the words are the body's text")
        e.expectStillRunning("after two presses")
    }

    @MainActor
    func test02AFailureIsSaid() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.server.buttonsReady()
        try await e.inboxPushReady(relay)
        e.goHome()
        let row = try await e.server.tileNotify(tile, title: "E2E invoice 88", body: "Due today", collapse: "m-3",
                                                actions: #"[{"id":"pay","label":"Pay it","call":{"path":"fail/pay"}}]"#)
        e.expect(e.notifyBanner("E2E invoice 88"), 90, "the banner")
        e.notifyActions("E2E invoice 88", until: "Pay it")
        e.springboard.buttons["Pay it"].tap()
        e.expect(e.notifyFind("Couldn't do 'Pay it'"), 40, "the failure, as a notification")
        XCTAssertTrue(e.notifyContaining("buttons answered 500.").exists, "with the tile's status, never its words")
        XCTAssertFalse(e.notifyContaining("the tile's own words").exists)
        e.shot("actions-03-failed")
        let r = try await e.server.inboxRow(row)
        XCTAssertEqual(r?["state"] as? String, "unread", "the row is as it was")
        XCTAssertEqual((r?["acted"] as? [String: Any])?["state"] as? String, "failed")
        // …and it has the same button: pressed again, it runs again
        e.notifyActions("Couldn't do 'Pay it'", until: "Pay it")
        e.springboard.buttons["Pay it"].tap()
        await e.eventually("the tile heard it twice", timeout: 40) { try await e.server.buttonsHeard().filter { $0.url == "/fail/pay" }.count == 2 }
        XCUIDevice.shared.press(.home)
    }

    @MainActor
    func test03InTheAppsInbox() async throws {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.server.buttonsReady()
        let first = try await e.server.tileNotify(tile, title: "E2E lunch on Friday?", body: "The place by the canal, 12:30?", link: "#thread=5", collapse: "m-5", actions: mail(5))
        let second = try await e.server.tileNotify(tile, title: "E2E the contract", body: "Can you look before noon?", collapse: "m-6", actions: mail(6))
        let third = try await e.server.tileNotify(tile, title: "E2E invoice 88", body: "Due today", collapse: "m-7",
                                                  actions: #"[{"id":"pay","label":"Pay it","call":{"path":"fail/pay"}},{"id":"slow","label":"Export","call":{"path":"slow/export"}}]"#)
        let plain = e.app.launchArguments
        for (look, args) in [("largest", ["-XbinAppearance", "light", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"]),
                             ("light", ["-XbinAppearance", "light"]), ("dark", ["-XbinAppearance", "dark"])] {
            e.app.launchArguments = plain + args
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.openNeedsYou()
            let archive = e.act(second, "archive"), delete = e.act(second, "delete")
            e.expect(e.act(third, "pay"), 30, "the first row's buttons")
            e.inboxScrollTo(delete) // (the largest text puts the second row under the fold)
            e.expect(archive, 10, "the second row's")
            let window = e.app.windows.firstMatch.frame
            for b in [archive, delete, e.act(second, "thread")] where b.exists {
                XCTAssertTrue(b.frame.minX >= window.minX && b.frame.maxX <= window.maxX, "\(look): \(b.label) inside the screen: \(b.frame)")
            }
            if look != "largest" {
                XCTAssertTrue(abs(archive.frame.minY - delete.frame.minY) <= 1, "\(look): on one line")
                XCTAssertLessThan(archive.frame.height, 44, "\(look): a small button: \(archive.frame)")
                XCTAssertGreaterThan(archive.frame.width, archive.frame.height * 1.5, "\(look): its label beside its icon: \(archive.frame)")
            }
            e.shot("actions-04-inbox-\(look)")
            if look != "dark" { e.app.terminate() }
        }
        XCTAssertEqual(e.act(first, "archive").label, "Archive")

        // a press runs, and doesn't open the row
        e.act(first, "archive").tap()
        await e.eventually("archived from the app", timeout: 30) { try await e.server.inboxRow(first)?["state"] as? String == "resolved" }
        XCTAssertTrue(e.until(20) { !e.act(first, "archive").exists }, "the row left the inbox")
        XCTAssertTrue(e.act(second, "reply").exists, "still in Needs you: the press opened nothing")

        // a reply in place
        e.act(second, "reply").tap()
        let field = e.app.descendants(matching: .any).matching(identifier: "inbox-act-field:\(second)").firstMatch
        e.expect(field, 10, "a field in place")
        field.typeText("On my way")
        e.shot("actions-05-inbox-reply")
        e.app.buttons.matching(identifier: "inbox-act-send:\(second)").firstMatch.tap()
        await e.eventually("the reply sent", timeout: 30) {
            try await e.server.buttonsHeard().last { $0.url == "/messages/6/reply" }?.body == #"{"text":"On my way"}"#
        }
        XCTAssertTrue(e.until(20) { !field.exists }, "…and the row is gone")

        // a failure, under its row
        e.act(third, "pay").tap()
        let why = e.app.descendants(matching: .any).matching(identifier: "inbox-act-why:\(third)").firstMatch
        e.expect(why, 30, "why it failed")
        XCTAssertEqual(why.label, "buttons answered 500.")
        XCTAssertTrue(e.act(third, "pay").isEnabled, "it can be pressed again")
        e.shot("actions-06-inbox-failed")

        // a slow one: working, nothing else to press; then done
        e.act(third, "slow").tap()
        XCTAssertTrue(e.until(20) { e.act(third, "slow").value as? String == "Working" && !e.act(third, "pay").isEnabled }, "the working mark, the others off")
        e.shot("actions-07-inbox-working")
        try await e.server.buttonsCall("POST", "release")
        XCTAssertTrue(e.until(30) { !e.act(third, "slow").exists }, "done: the row left")

        // one that opens
        let fourth = try await e.server.tileNotify(tile, title: "E2E photos", body: "8 pictures", collapse: "m-8", actions: mail(8))
        e.expect(e.act(fourth, "thread"), 30, "the new row, by the event")
        e.act(fourth, "thread").tap()
        e.expect(e.containing("at #thread=8"), 60, "the tile, at the thread")
        await e.eventually("opened, and standing", timeout: 20) { (try await e.server.inboxRow(fourth)?["opened"] as? Int ?? 0) > 0 }
        let opened = try await e.server.buttonsHeard().filter { $0.url.hasPrefix("/messages/8") }
        XCTAssertTrue(opened.isEmpty, "it called nothing: \(opened)")
    }
}

extension E2E {
    /// A row's button in the app's inbox.
    func act(_ row: String, _ id: String) -> XCUIElement {
        app.buttons.matching(identifier: "inbox-act:\(row):\(id)").firstMatch
    }
}

extension E2EServer {
    /// A request apps/buttons heard.
    struct Heard: Equatable, Sendable, Decodable {
        let method, url, body, user: String
    }

    /// The tile's backend answers (its first start builds it).
    func buttonsReady() async throws {
        for _ in 0..<120 {
            if (try? await buttonsHeard()) != nil { return }
            try await Task.sleep(nanoseconds: 500_000_000)
        }
        _ = try await buttonsHeard()
    }

    func buttonsHeard() async throws -> [Heard] {
        try JSONDecoder().decode([Heard].self, from: await send("GET", "/api/apps/buttons/heard"))
    }

    func buttonsCall(_ method: String, _ path: String) async throws {
        _ = try await send(method, "/api/apps/buttons/\(path)")
    }
}
