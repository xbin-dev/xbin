#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The notification inbox on the phone (D347, D438; native/spec/push.md
/// §2.2, §2.4, §4, docs/protocol/notifications.md): against the e2e xbind,
/// whose rows the test makes as a tile's frontend would (`POST
/// /api/xbin/notify` with apps/agent's or apps/welcome's frame token, for the
/// e2e account), and reads and changes as the web would
/// (`/api/xbin/notifications`, the test's own sign-in: the `web` surface,
/// while the app's device session is the `app`).
///
/// The push tests need real sealed pushes (XBIN_E2E_PUSH=1: xbind seals
/// them to this install's key, the development relay spools them,
/// mac-remote.sh hands each to the simulator with simctl push, and the app
/// in front opens and draws them with the extension's own code,
/// `-XbinDrawPushInApp`). `-XbinInboxProbe` (Debug) gives the test what
/// Springboard doesn't say: each delivered notification's thread and
/// interruption level, the picture it has, and the badge the app sets.
///
/// - test01: a push for an agent template conversation, important — drawn
///   time-sensitive, in that conversation's thread — tapped: the
///   conversation opens natively, the row is `opened` and stands: on the
///   badge, in the list, until Dismiss there; the web's stands on.
/// - test02: the web's dismissal and its opening leave the phone's alert;
///   what its tile says is done goes, at the next activation and while in
///   front; the badge follows; History says Done.
/// - test03: threads per conversation and per tile, and the badge.
/// - test04: the banner only away from the place; one that isn't quiet waits
///   in Notification Center at it, a quiet one is over there, and elsewhere
///   comes without a banner.
/// - test05: Needs you's Notifications — what waits, to know, finished —,
///   Dismiss by a swipe (the phone's alone), Dismiss all of what finished,
///   History with where each ended and Restore — and the `xbin/inbox` and
///   `agent-jobs/<id>` links.
/// - test06: Mute this tile from a notification, the way back in Settings ›
///   Notifications › Sources (All), quiet hours as stored, finished work on
///   the phones or not.
/// - test08: Mute on what a tile agent session sent.
/// - test09: swiped away in Notification Center: put away on the phones, the
///   web's stands; Diagnostics says so.
/// - test10: a stack cleared together: whatever iOS tells of it, the app finds
///   all of it gone when it next runs, and nothing else.
/// - test11: swiped with no connection: off the badge at once, told later.
/// - test12: pictures: the tile's icon at the alert's end, the notification's
///   own, a person's as their message; the same in the list; Diagnostics.
/// - test13: a picture that can't be fetched: the notification is whole, with
///   the tile's icon; Diagnostics says why.
/// - test14: the badge set from 1 to 0 with a quiet one in Notification
///   Center: iOS leaves it there, and nothing takes it for put away.
/// - test07Gallery: the section, History and Sources, light and dark
///   (`inbox-<light|dark>-NN-<what>.png`).
final class XbinInboxTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    var relay: String { ProcessInfo.processInfo.environment["XBIN_E2E_PUSH_RELAY"] ?? "" }

    @MainActor
    func test01TapOpensTheConversationAndReadsIt() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let conv = try await e.server.ask("hello", title: "E2E inbox chat")
        try await e.server.waitForAnswer(conv, "Hello from the fake model.")
        try await e.server.inboxPrepare() // (what the turn itself said)
        try await e.inboxPushReady(relay)
        e.goHome()

        let row = try await e.server.tileNotify("apps/agent", title: "E2E inbox question", body: "Which day works?",
                                                link: "#c=\(conv)", level: "important", group: "c=\(conv)", groupTitle: "E2E inbox chat",
                                                collapse: "e2e-inbox-q")
        let banner = e.notifyBanner("E2E inbox question")
        e.expect(banner, 90, "the push's banner, drawn by the extension's code")
        // what the phone holds: time-sensitive, in the conversation's own thread
        let held = e.probeLine("E2E inbox question")
        XCTAssertTrue(held.contains("|timeSensitive|"), "an important row is time-sensitive: \(held)")
        XCTAssertTrue(held.contains("/apps/agent/c=\(conv)|"), "its thread is the conversation's: \(held)")
        XCTAssertTrue(held.hasSuffix("|\(row)"), "it carries its row: \(held)")
        e.shot("inbox-01-banner")
        banner.tap()

        // the conversation, natively
        e.expect(e.containing("Hello from the fake model."), 60, "the linked conversation opens in the agent's native view")
        e.shot("inbox-02-opened")
        await e.eventually("the row opened on xbind, and standing", timeout: 30) {
            let r = try await e.server.inboxRow(row)
            return r?["state"] as? String == "unread" && (r?["opened"] as? Int ?? 0) > 0
        }
        XCTAssertTrue(e.until(20) { !e.probe().contains("E2E inbox question|") }, "iOS took the alert: \(e.probe())")
        XCTAssertTrue(e.until(15) { e.probe().contains("badge=1") }, "…and it still counts: \(e.probe())")
        XCTAssertFalse(e.until(9) { !e.probe().contains("badge=1") }, "…also once the app has looked what is missing: \(e.probe())")
        let after = try await e.server.inboxRow(row)
        XCTAssertNil(after?["away"], "a tap puts nothing away, though the alert is gone: \(after ?? [:])")

        // in the list until it is put away there — on the phones, and nowhere else
        e.openInRunningApp("xbin://\(e.server.authority)/xbin/inbox")
        let r = e.inboxRowElement(row)
        e.expect(r, 30, "the opened row stands in the list")
        XCTAssertTrue((r.value as? String ?? "").contains("Opened"), "drawn as seen: \(r.value ?? "")")
        r.swipeLeft()
        e.expect(e.app.buttons["Dismiss"], 10, "Dismiss under the swipe")
        e.app.buttons["Dismiss"].tap()
        await e.eventually("put away on the phones, standing on the web", timeout: 20) {
            let r = try await e.server.inboxRow(row)
            return r?["state"] as? String == "unread" && e.server.away(r) == ["app"]
        }
        XCTAssertTrue(e.until(10) { !r.exists && e.probe().contains("badge=0") }, "gone from the list and the badge: \(e.probe())")
    }

    @MainActor
    func test02OnlyWhatIsDoneLeavesThePhone() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        let web = try await e.server.tileNotify("apps/welcome", title: "E2E away on the web", body: "the web puts it away", collapse: "e2e-web")
        let seen = try await e.server.tileNotify("apps/welcome", title: "E2E opened on the web", body: "the web opens it", collapse: "e2e-seen")
        let quiet = try await e.server.tileNotify("apps/welcome", title: "E2E quiet one", body: "the web opens it", level: "quiet", collapse: "e2e-quiet")
        let done = try await e.server.tileNotify("apps/welcome", title: "E2E gets done", body: "its tile says so", collapse: "e2e-done")
        _ = try await e.server.tileNotify("apps/welcome", title: "E2E done in front", body: "its tile says so", collapse: "e2e-done2")
        let all = ["E2E away on the web", "E2E opened on the web", "E2E quiet one", "E2E gets done", "E2E done in front"]
        XCTAssertTrue(e.until(120) { all.allSatisfy { e.probe().contains($0 + "|") } }, "all delivered: \(e.probe())")
        XCTAssertTrue(e.until(20) { e.probe().contains("badge=4") }, "the badge counts those that aren't quiet: \(e.probe())")
        XCTAssertTrue(e.probeLine("E2E quiet one").contains("|passive|"), "a quiet one is passive: \(e.probeLine("E2E quiet one"))")
        // away from the app, the web puts one away and opens two; a tile says one is done
        e.toBackground()
        _ = try await e.server.send("POST", "/api/xbin/notifications/dismiss", json: ["ids": [web]])
        try await e.server.inboxRead([seen, quiet])
        try await e.server.tileResolve("apps/welcome", "e2e-done")
        e.app.activate()
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E gets done|") && !e.probe().contains("E2E quiet one|") },
                      "done, and a quiet one that was read: gone at the next activation (\(e.probe()))")
        XCTAssertTrue(e.probe().contains("E2E away on the web|") && e.probe().contains("E2E opened on the web|"), "what stands on the phone stays: \(e.probe())")
        XCTAssertTrue(e.until(10) { e.probe().contains("badge=3") }, "the badge is the phones' own: \(e.probe())")
        // while the app is in front: the event, a sweep
        try await e.server.tileResolve("apps/welcome", "e2e-done2")
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E done in front|") && e.probe().contains("badge=2") }, "done: gone (\(e.probe()))")
        XCTAssertTrue(e.probe().contains("E2E away on the web|"), "still there: \(e.probe())")
        let r = try await e.server.inboxRow(web)
        XCTAssertEqual(e.server.away(r), ["web"], "nothing here put it away")

        // History says how the one ended
        e.openInRunningApp("xbin://\(e.server.authority)/xbin/inbox")
        e.expect(e.inboxRowElement(web), 30, "put away on the web: still in the phone's list")
        e.inboxOpenHistory()
        let past = e.app.descendants(matching: .any).matching(identifier: "inbox-history-row:\(done)").firstMatch
        e.expect(past, 20, "the done one in History")
        XCTAssertTrue(e.saysInside(past, "Done"), "…as done")
    }

    @MainActor
    func test03ThreadsAndTheBadge() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        _ = try await e.server.tileNotify("apps/agent", title: "E2E thread A one", link: "#c=901", group: "c=901", groupTitle: "Trip", collapse: "a1")
        _ = try await e.server.tileNotify("apps/agent", title: "E2E thread A two", link: "#c=901", group: "c=901", groupTitle: "Trip", collapse: "a2")
        _ = try await e.server.tileNotify("apps/agent", title: "E2E thread B", link: "#c=902", group: "c=902", groupTitle: "Offsite", collapse: "b1")
        _ = try await e.server.tileNotify("apps/welcome", title: "E2E tile wide", collapse: "w1")
        XCTAssertTrue(e.until(120) { ["E2E thread A one", "E2E thread A two", "E2E thread B", "E2E tile wide"].allSatisfy { e.probe().contains($0 + "|") } },
                      "all four delivered: \(e.probe())")
        let a1 = e.probeLine("E2E thread A one"), a2 = e.probeLine("E2E thread A two"), b = e.probeLine("E2E thread B"), w = e.probeLine("E2E tile wide")
        XCTAssertEqual(e.thread(a1), e.thread(a2), "one conversation, one thread")
        XCTAssertTrue(e.thread(a1).hasSuffix("/apps/agent/c=901") && e.thread(b).hasSuffix("/apps/agent/c=902"), "per conversation: \(a1) \(b)")
        XCTAssertTrue(e.thread(w).hasSuffix("/apps/welcome"), "a tile-wide one: the tile's thread: \(w)")
        XCTAssertTrue(a1.contains("|active|"), "normal: active")
        XCTAssertTrue(e.until(15) { e.probe().contains("badge=4") }, "the badge: four unread rows, nothing waits: \(e.probe())")
        // Notification Center stacks them
        e.toBackground()
        _ = e.notifyFind("E2E thread B", timeout: 20)
        e.shot("inbox-03-threads")
        XCUIDevice.shared.press(.home)
        e.app.activate()
    }

    @MainActor
    func test04BannerOnlyAwayFromThePlace() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.prepareAgent()
        let here = try await e.server.ask("hello", title: "E2E in view")
        try await e.server.waitForAnswer(here, "Hello from the fake model.")
        try await e.server.inboxPrepare() // (what the turn itself said)
        try await e.inboxPushReady(relay)
        // at conversation `here`, in the agent's native view
        e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#c=\(here)")
        e.expect(e.containing("Hello from the fake model."), 60, "the conversation in view")
        // a quiet one about another place, with nothing else there: it waits, though the badge the app sets is 0
        _ = try await e.server.tileNotify("apps/agent", title: "E2E finished there", link: "#c=\(here + 2000)", level: "quiet", group: "c=\(here + 2000)", collapse: "q-there")
        XCTAssertTrue(e.until(90) { e.probe().contains("E2E finished there|") }, "a quiet one is delivered: \(e.probe())")
        XCTAssertFalse(e.notifyBanner("E2E finished there").exists, "…with no banner")
        XCTAssertFalse(e.until(8) { !e.probe().contains("E2E finished there|") }, "…and stays with a badge of 0: \(e.probe())")
        XCTAssertTrue(e.until(15) { e.probe().contains("badge=0") }, "…which it isn't on: \(e.probe())")
        // another conversation of the same tile: a banner
        _ = try await e.server.tileNotify("apps/agent", title: "E2E elsewhere", link: "#c=\(here + 1000)", group: "c=\(here + 1000)", collapse: "away")
        e.expect(e.notifyBanner("E2E elsewhere"), 90, "a banner for another conversation of the tile in view")
        e.shot("inbox-04-banner-elsewhere")
        try await Task.sleep(nanoseconds: 6_000_000_000) // (the banner goes up)
        // this conversation: no banner — its row is opened (the person is at it) and stands, waiting in Notification Center
        let at = try await e.server.tileNotify("apps/agent", title: "E2E right here", link: "#c=\(here)", group: "c=\(here)", collapse: "here")
        await e.eventually("the row about the place in view opened on xbind", timeout: 90) {
            let r = try await e.server.inboxRow(at)
            return r?["state"] as? String == "unread" && (r?["opened"] as? Int ?? 0) > 0
        }
        XCTAssertFalse(e.notifyBanner("E2E right here").exists, "no banner where the person is")
        XCTAssertTrue(e.until(10) { e.probe().contains("E2E right here|") }, "being there doesn't end it: \(e.probe())")
        // a quiet one about it is over at once; elsewhere it waits, without a banner
        let quiet = try await e.server.tileNotify("apps/agent", title: "E2E finished here", link: "#c=\(here)", level: "quiet", group: "c=\(here)", collapse: "q-here")
        await e.eventually("the quiet one read by being there", timeout: 90) { try await e.server.inboxRow(quiet)?["state"] as? String == "read" }
        XCTAssertFalse(e.until(8) { e.probe().contains("E2E finished here|") }, "nothing of it waits, its push coming after it was read: \(e.probe())")
        XCTAssertTrue(e.until(15) { e.probe().contains("badge=2") }, "quiet ones are off the badge: \(e.probe())")
        e.toBackground()
        e.notifyCenterOpen()
        e.expect(e.notifyContaining("E2E finished there"), 5, "it waits in Notification Center")
        e.shot("inbox-04b-quiet-in-notification-center")
        XCUIDevice.shared.press(.home)
        e.app.activate()
    }

    @MainActor
    func test05TheInboxSection() async throws {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        let waits = try await e.server.tileNotify("apps/agent", title: "E2E section waits", body: "Answer by noon", link: "#c=77", level: "important",
                                                  group: "c=77", groupTitle: "Plan the offsite", collapse: "s1", needs: true)
        let know = try await e.server.tileNotify("apps/welcome", title: "E2E section to know", body: "A disk is full", collapse: "s2")
        let quiet = try await e.server.tileNotify("apps/welcome", title: "E2E section finished", level: "quiet", collapse: "s3")
        let quiet2 = try await e.server.tileNotify("apps/agent", title: "E2E section finished too", level: "quiet", collapse: "s4")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openNeedsYou()
        let first = e.inboxRowElement(waits), second = e.inboxRowElement(know), third = e.inboxRowElement(quiet)
        e.expect(first, 30, "the waiting row in Needs you's Notifications")
        XCTAssertTrue(second.exists && third.exists, "the others too")
        let heads = ["waits", "know", "finished"].map { e.app.descendants(matching: .any).matching(identifier: "inbox-part:\($0)").firstMatch }
        XCTAssertTrue(heads.allSatisfy(\.exists), "three parts")
        let ys = [heads[0], first, heads[1], second, heads[2], third].map(\.frame.minY)
        XCTAssertEqual(ys, ys.sorted(), "what waits, to know, finished: \(ys)")
        XCTAssertTrue(e.containing("Plan the offsite").exists, "the place inside its source")
        XCTAssertTrue((first.value as? String ?? "").contains("Important"), "the level, spoken: \(first.value ?? "")")
        e.shot("inbox-05-section")

        // Dismiss: put away on the phones, and nowhere else
        second.swipeLeft()
        let dismiss = e.app.buttons["Dismiss"]
        e.expect(dismiss, 10, "Dismiss under the swipe")
        dismiss.tap()
        await e.eventually("put away on the phones, standing on the web", timeout: 20) {
            let r = try await e.server.inboxRow(know)
            return e.server.away(r) == ["app"] && r?["state"] as? String == "unread"
        }
        XCTAssertTrue(e.until(10) { !second.exists }, "…and gone from the section")

        // what finished, all of it: quiet ones have one state for both
        let all = e.app.buttons.matching(identifier: "inbox-dismiss-all").firstMatch
        e.expect(all, 10, "Dismiss all over what finished")
        all.tap()
        await e.eventually("both dismissed on xbind", timeout: 20) {
            let a = try await e.server.inboxRow(quiet)?["state"] as? String
            let b = try await e.server.inboxRow(quiet2)?["state"] as? String
            return a == "dismissed" && b == "dismissed"
        }
        XCTAssertTrue(first.exists, "what waits stays")

        // History, Restore
        e.inboxOpenHistory()
        let restore = e.app.buttons.matching(identifier: "inbox-restore:\(know)").firstMatch
        e.expect(restore, 20, "the dismissed row in History with Restore")
        let past = e.app.descendants(matching: .any).matching(identifier: "inbox-history-row:\(know)").firstMatch
        XCTAssertTrue(e.saysInside(past, "Dismissed on this \(e.isPad ? "iPad" : "iPhone")") && e.saysInside(past, "Still on the web"), "how it ended, and where it stands")
        e.shot("inbox-06-history")
        restore.tap()
        await e.eventually("restored on xbind: standing here again", timeout: 20) { e.server.away(try await e.server.inboxRow(know)).isEmpty }
        XCTAssertTrue(e.until(10) { !restore.exists }, "…and out of History")
        e.tapNavBackIfAny()
        e.expect(second, 20, "back in the section")

        // the inbox's own link opens it, and a scheduled job's lands on the job
        e.tapSheetDone()
        e.openInRunningApp("xbin://\(e.server.authority)/xbin/inbox")
        e.expect(e.app.descendants(matching: .any).matching(identifier: "inbox-row:\(waits)").firstMatch, 30, "xbin/inbox opens Needs you's Notifications")
        e.tapSheetDone()
        if let job = try await e.server.inboxJob() {
            e.openInRunningApp("xbin://\(e.server.authority)/agent-jobs/\(job.id)")
            e.expect(e.containing(job.name), 60, "agent-jobs/<id> lands on that job")
            e.shot("inbox-07-job-link")
            _ = try? await e.server.send("DELETE", "/api/xbin/agent/jobs/\(job.id)")
        }
    }

    @MainActor
    func test06MuteAndTheWayBack() async throws {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        _ = try await e.server.send("PUT", "/api/xbin/notifications/prefs",
                                    json: ["sources": [:], "quietHours": ["from": "22:00", "to": "07:00", "tz": "Europe/Warsaw"]])
        if !relay.isEmpty {
            // Mute this tile from a notification (the action the app had before)
            try await e.inboxPushReady(relay)
            e.goHome()
            _ = try await e.server.tileNotify("apps/welcome", title: "E2E mute me", collapse: "mute")
            e.expect(e.notifyBanner("E2E mute me"), 90, "the banner")
            // its actions from the banner while it is up (the app stays in front: Mute acts in the background)
            e.notifyActions("E2E mute me", until: "Mute this tile")
            let mute = e.springboard.buttons["Mute this tile"]
            e.expect(mute, 15, "Mute this tile")
            mute.tap()
            await e.eventually("the tile muted: capped quiet", timeout: 30) {
                (try await e.server.inboxPrefs()["sources"] as? [String: Any])?["apps/welcome"] as? String == "quiet"
            }
            e.app.activate()
        } else {
            _ = try await e.server.tileNotify("apps/welcome", title: "E2E mute me", collapse: "mute")
            _ = try await e.server.send("PUT", "/api/xbin/push/prefs", json: ["mutedTiles": ["apps/welcome"]])
            e.launch()
            e.ensureWorkspace()
        }
        e.inboxOpenSources()
        let cap = e.app.descendants(matching: .any).matching(identifier: "inbox-cap:apps/welcome").firstMatch
        e.expect(cap, 30, "the muted tile among the sources")
        XCTAssertTrue(e.containing("Muted").exists, "it says it is muted")
        let qh = e.app.descendants(matching: .any).matching(identifier: "inbox-quiet-hours").firstMatch
        e.inboxScrollTo(qh)
        XCTAssertTrue(qh.label.contains("22:00–07:00 Europe/Warsaw") || e.containing("22:00–07:00 Europe/Warsaw").exists, "quiet hours as stored: \(qh.label)")
        XCTAssertTrue(e.containing("don't follow them yet").exists, "…and that nothing follows them yet")
        e.shot("inbox-08-sources-muted")
        e.inboxScrollTo(cap)
        cap.tap()
        let all = e.app.buttons["All"]
        e.expect(all, 10, "the caps' menu")
        all.tap()
        await e.eventually("unmuted: no cap, and no muted tile on the push plane", timeout: 30) {
            let src = try await e.server.inboxPrefs()["sources"] as? [String: Any] ?? [:]
            let muted = try await e.server.mutedTiles()
            return src["apps/welcome"] == nil && !muted.contains("apps/welcome")
        }
        e.shot("inbox-09-sources-unmuted")
        // quiet ones: on the phones without a sound, or not at all
        let finished = e.app.descendants(matching: .any).matching(identifier: "inbox-phone-quiet").firstMatch
        e.inboxScrollTo(finished)
        e.expect(finished, 10, "Quiet ones, on your phone")
        finished.tap()
        let not = e.app.buttons["Not at all"]
        e.expect(not, 10, "its choices")
        not.tap()
        await e.eventually("kept for the person", timeout: 20) { try await e.server.inboxPrefs()["phoneQuiet"] as? String == "none" }
        _ = try await e.server.send("PUT", "/api/xbin/notifications/prefs", json: ["sources": [:]])
    }

    /// "Mute this tile" on what a tile agent session sent (its own notify_user
    /// through the door — the fake's `mcp notify_user …` — sender the tile,
    /// link `agent/<session>`): the session's tile is muted (InboxMute).
    @MainActor
    func test08MuteFromATileAgentSession() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        let s = e.server
        try await s.inboxPrepare()
        _ = try await s.send("PUT", "/api/xbin/notifications/prefs", json: ["sources": [:]])
        let id = try await s.startAgent(cwd: "apps/welcome")
        addTeardownBlock {
            await s.end(id)
            _ = try? await s.send("PUT", "/api/xbin/notifications/prefs", json: ["sources": [:]])
            _ = try? await s.send("PUT", "/api/xbin/push/prefs", json: ["mutedTiles": []])
        }
        try await e.inboxPushReady(relay)
        e.goHome()
        try await s.prompt(id, #"mcp notify_user {"title":"E2E session says","body":"from its own notify_user","level":"important"}"#)
        e.expect(e.notifyBanner("E2E session says"), 90, "the session's banner")
        e.notifyActions("E2E session says", until: "Mute this tile")
        let mute = e.springboard.buttons["Mute this tile"]
        e.expect(mute, 15, "Mute this tile")
        e.shot("inbox-12-session-mute")
        mute.tap()
        await e.eventually("the session's tile muted: capped quiet", timeout: 30) {
            (try await s.inboxPrefs()["sources"] as? [String: Any])?["apps/welcome"] as? String == "quiet"
        }
        e.app.activate()
    }

    /// Swiped away in Notification Center: the app is told (the category's
    /// customDismissAction), with the app in the background.
    @MainActor
    func test09SwipedAway() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        let swiped = try await e.server.tileNotify("apps/welcome", title: "E2E swiped away", body: "on the phone", collapse: "sw1")
        let stays = try await e.server.tileNotify("apps/agent", title: "E2E left alone", body: "on the phone", collapse: "sw2")
        XCTAssertTrue(e.until(90) { e.probe().contains("E2E swiped away|") && e.probe().contains("E2E left alone|") }, "both delivered: \(e.probe())")
        e.toBackground()
        e.notifyCenterOpen()
        e.notifyClear("E2E swiped away")
        await e.eventually("put away on the phones, with the app never opened", timeout: 40) {
            let r = try await e.server.inboxRow(swiped)
            return e.server.away(r) == ["app"] && r?["state"] as? String == "unread"
        }
        let other = try await e.server.inboxRow(stays)
        XCTAssertTrue(e.server.away(other).isEmpty, "the other stands: \(other ?? [:])")
        XCUIDevice.shared.press(.home)
        e.app.activate()
        XCTAssertTrue(e.until(20) { e.probe().contains("badge=1") && e.probe().contains("E2E left alone|") }, "the badge is the phones' own: \(e.probe())")
        // (long enough for the app to look what is missing, twice)
        let still = e.until(8) { !e.probe().contains("E2E left alone|") }
        XCTAssertFalse(still, "what is there isn't put away: \(e.probe())")
        // Diagnostics tells it
        e.pdOpenNotifications()
        e.pdOpenDiagnostics()
        let line = e.app.descendants(matching: .any).matching(identifier: "pd-received:\(swiped)").firstMatch
        e.inboxScrollTo(line)
        XCTAssertTrue(line.label.contains("Dismissed on this \(e.isPad ? "iPad" : "iPhone")"), "said in Received: \(line.label)")
        e.shot("inbox-13-diagnostics-dismissed")
    }

    /// A stack cleared together: iOS tells of one alert at most (the
    /// simulator of none: the app isn't woken); the app finds them gone when it
    /// next runs. (One tapped is gone too, and isn't put away: test01.)
    @MainActor
    func test10AStackCleared() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        var stack: [String] = []
        for i in 1...3 {
            stack.append(try await e.server.tileNotify("apps/counter", title: "E2E stack \(i)", body: "of three", group: "stack", groupTitle: "Stack", collapse: "st\(i)"))
        }
        let left = try await e.server.tileNotify("apps/agent", title: "E2E left there", body: "alone", collapse: "alone")
        XCTAssertTrue(e.until(120) { ["E2E stack 1|", "E2E stack 2|", "E2E stack 3|", "E2E left there|"].allSatisfy { e.probe().contains($0) } }, "all delivered: \(e.probe())")
        XCTAssertTrue(e.until(15) { e.probe().contains("badge=4") }, "\(e.probe())")
        // the stack cleared: the app finds it gone when it next runs
        e.toBackground()
        e.notifyCenterOpen()
        e.shot("inbox-14-stack")
        e.notifyClear("E2E stack")
        XCUIDevice.shared.press(.home)
        e.app.activate()
        let ids = stack
        await e.eventually("all three put away on the phones", timeout: 60) {
            for id in ids where e.server.away(try await e.server.inboxRow(id)) != ["app"] { return false }
            return true
        }
        XCTAssertTrue(e.until(10) { e.probe().contains("badge=1") }, "the other is what stands: \(e.probe())")
        let r = try await e.server.inboxRow(left)
        XCTAssertTrue(e.server.away(r).isEmpty, "\(r ?? [:])")
    }

    /// With no connection a swipe is off the badge at once, and told when there is one.
    @MainActor
    func test11SwipedOffline() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        let row = try await e.server.tileNotify("apps/counter", title: "E2E swiped offline", body: "no network", collapse: "off1")
        _ = try await e.server.tileNotify("apps/agent", title: "E2E stays offline", body: "no network", collapse: "off2")
        XCTAssertTrue(e.until(90) { e.probe().contains("E2E swiped offline|") && e.probe().contains("E2E stays offline|") && e.probe().contains("badge=2") }, "both: \(e.probe())")
        e.app.terminate()
        let online = e.app.launchArguments
        e.app.launchArguments += ["-XbinUnreachable", "YES"]
        e.launch()
        XCTAssertTrue(e.until(30) { e.probe().contains("badge=2") }, "nothing read, the last count stays: \(e.probe())")
        e.toBackground()
        e.notifyCenterOpen()
        e.notifyClear("E2E swiped offline")
        XCUIDevice.shared.press(.home)
        e.app.activate()
        XCTAssertTrue(e.until(30) { e.probe().contains("badge=1") }, "off the badge with nothing said to anyone: \(e.probe())")
        let before = try await e.server.inboxRow(row)
        XCTAssertTrue(e.server.away(before).isEmpty, "xbind doesn't know yet")
        e.app.terminate()
        e.app.launchArguments = online
        e.launch()
        await e.eventually("told once there is a connection", timeout: 60) { e.server.away(try await e.server.inboxRow(row)) == ["app"] }
        XCTAssertTrue(e.until(20) { e.probe().contains("badge=1") }, "\(e.probe())")
    }

    @MainActor
    func test12Pictures() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        let ann = E2EPictures.avatar, chart = E2EPictures.chart

        // the tile's icon, at the alert's end
        let icon = try await e.server.tileNotify("apps/agent", title: "Which day for the offsite?", body: "Tuesday or Thursday", link: "#c=7", level: "important", collapse: "p1", needs: true)
        e.expect(e.notifyBanner("Which day for the offsite?"), 90, "the banner")
        XCTAssertTrue(e.until(10) { e.probe().contains("drawn=Which day for the offsite?|1|") }, "its tile's icon is attached: \(e.probe())")
        e.shotSettled("inbox-15-tile-icon-banner")
        try await Task.sleep(nanoseconds: 6_000_000_000) // (the banner goes up)

        // the notification's own
        let own = try await e.server.tileNotify("apps/buttons", title: "Door bell at 14:02", body: "Front door", collapse: "p2", picture: chart)
        e.expect(e.notifyBanner("Door bell at 14:02"), 90, "the second banner")
        XCTAssertTrue(e.until(10) { e.probe().contains("drawn=Door bell at 14:02|1|") }, "its own picture is attached: \(e.probe())")
        e.shotSettled("inbox-16-own-picture-banner")
        try await Task.sleep(nanoseconds: 6_000_000_000)

        // a person's: their name where the title was, the title's words under it, buttons and row kept
        let from = try await e.server.tileNotify("apps/buttons", title: "Ann Smith: lunch on Friday?", body: "The place by the canal, 12:30?", collapse: "p3",
                                                 actions: #"[{"id":"archive","label":"Archive","call":{"path":"messages/42/archive"}}]"#, picture: ann, person: "Ann Smith")
        e.expect(e.notifyBanner("The place by the canal"), 90, "the person's banner")
        e.shotSettled("inbox-17-person-banner")
        print("xbin-e2e: the person's banner: \(e.notifyCell("The place by the canal").label)")
        let held = e.probeLine("Ann Smith")
        XCTAssertTrue(held.hasSuffix("|\(from)"), "as Ann Smith's message, with its row: \(held)")
        XCTAssertTrue(e.notifyCell("The place by the canal").label.contains("lunch on Friday?"), "nothing of the title is lost: \(e.notifyCell("The place by the canal").label)")
        e.notifyActions("lunch on Friday?", until: "Archive")
        XCTAssertTrue(e.springboard.buttons["Archive"].exists, "its button is there")
        e.shot("inbox-18-person-actions")
        XCUIDevice.shared.press(.home)
        e.app.activate()

        // all of them in Notification Center
        e.toBackground()
        e.notifyCenterOpen()
        e.shot("inbox-19-notification-center")
        XCUIDevice.shared.press(.home)
        e.app.activate()

        // the same pictures in the list
        e.openInRunningApp("xbin://\(e.server.authority)/xbin/inbox")
        e.expect(e.inboxRowElement(from), 30, "the list")
        for id in [own, from] { e.expect(e.app.descendants(matching: .any).matching(identifier: "inbox-picture:\(id)").firstMatch, 20, "its own picture in the list") }
        XCTAssertFalse(e.app.descendants(matching: .any).matching(identifier: "inbox-picture:\(icon)").firstMatch.exists, "the tile's icon otherwise")
        e.shot("inbox-20-list-pictures")
        e.tapSheetDone()

        // Diagnostics says what each was drawn with
        e.pdOpenNotifications()
        e.pdOpenDiagnostics()
        for (id, words) in [(from, ["With its picture", "As a person's message"]), (own, ["With its picture"]), (icon, ["With the tile's icon"])] {
            let line = e.app.descendants(matching: .any).matching(identifier: "pd-received:\(id)").firstMatch
            e.inboxScrollTo(line)
            for w in words { XCTAssertTrue(line.label.contains(w), "\(w): \(line.label)") }
        }
        e.shot("inbox-21-diagnostics-pictures")
    }

    /// The workspace doesn't answer where its picture is fetched: the
    /// notification comes all the same, whole — a person's with the tile's icon
    /// for a face, its words, its button, its row.
    @MainActor
    func test13APictureThatCantBeFetched() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        e.app.launchArguments += ["-XbinPictureAddress", "http://127.0.0.1:9"] // (nobody listens there)
        try await e.inboxPushReady(relay)
        e.goHome()
        let own = try await e.server.tileNotify("apps/counter", title: "E2E no picture", body: "Front door", collapse: "np1", picture: E2EPictures.chart)
        XCTAssertTrue(e.until(90) { e.probe().contains("drawn=E2E no picture|1|") }, "it comes, with its tile's icon: \(e.probe())")
        try await Task.sleep(nanoseconds: 6_000_000_000) // (the banner goes up)
        let from = try await e.server.tileNotify("apps/counter", title: "Ann Smith: are you there?", body: "By the canal", collapse: "np2",
                                                 actions: #"[{"id":"archive","label":"Archive","call":{"path":"messages/42/archive"}}]"#, picture: E2EPictures.avatar, person: "Ann Smith")
        e.expect(e.notifyBanner("are you there?"), 90, "the person's banner")
        e.notifyActions("are you there?", until: "Archive")
        XCTAssertTrue(e.springboard.buttons["Archive"].exists, "with its button")
        e.shot("inbox-22-person-tile-icon")
        XCUIDevice.shared.press(.home)
        e.app.activate()
        XCTAssertTrue(e.probeLine("Ann Smith").hasSuffix("|\(from)"), "with its row: \(e.probe())")
        e.pdOpenNotifications()
        e.pdOpenDiagnostics()
        for (id, words) in [(from, ["As a person's message"]), (own, [])] {
            let line = e.app.descendants(matching: .any).matching(identifier: "pd-received:\(id)").firstMatch
            e.inboxScrollTo(line)
            for w in ["With the tile's icon", "Its own picture: the workspace couldn't be reached"] + words { XCTAssertTrue(line.label.contains(w), "\(w): \(line.label)") }
        }
        e.shot("inbox-23-diagnostics-no-picture")
    }

    /// An alert that carries a badge of 0 empties the app's Notification
    /// Center, and `applicationIconBadgeNumber` did; `setBadgeCount(0)` doesn't.
    /// What is quiet isn't counted: 0 is the usual badge beside it, and what
    /// went would be taken for put away.
    @MainActor
    func test14ABadgeOfNoneLeavesTheQuietOnes() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        let quiet = try await e.server.tileNotify("apps/agent", title: "E2E quiet beside none", body: "waits", level: "quiet", collapse: "b0")
        _ = try await e.server.tileNotify("apps/buttons", title: "E2E the only counted", body: "gets done", collapse: "b1")
        XCTAssertTrue(e.until(90) { ["E2E quiet beside none|", "E2E the only counted|", "badge=1"].allSatisfy { e.probe().contains($0) } }, "both, one counted: \(e.probe())")
        XCTAssertTrue(e.probe().contains("drawn=E2E quiet beside none|1|Agent in 127.0.0.1|-"),
                      "an alert never carries a 0: it would empty Notification Center: \(e.probe())")
        // the icon has its 1 (a badge that isn't there takes nothing with it)
        e.toBackground()
        XCTAssertTrue(e.until(10) { (e.springboard.icons["xbin"].value as? String ?? "").contains("1") }, "on the icon: \(e.springboard.icons["xbin"].value ?? "none")")
        e.app.activate()
        // the counted one is done: the app sets 0
        try await e.server.tileResolve("apps/buttons", "b1")
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E the only counted|") && e.probe().contains("badge=0") }, "done, and nothing counted: \(e.probe())")
        e.toBackground()
        XCTAssertTrue(e.until(10) { !(e.springboard.icons["xbin"].value as? String ?? "").contains("1") }, "off the icon: \(e.springboard.icons["xbin"].value ?? "none")")
        e.notifyCenterOpen()
        e.expect(e.notifyContaining("E2E quiet beside none"), 5, "it still waits in Notification Center")
        XCUIDevice.shared.press(.home)
        e.app.activate()
        // (long enough for the app to look what is missing, twice)
        XCTAssertFalse(e.until(12) { !e.probe().contains("E2E quiet beside none|") }, "…and stays: \(e.probe())")
        let r = try await e.server.inboxRow(quiet)
        XCTAssertTrue(r?["state"] as? String == "unread" && e.server.away(r).isEmpty, "nobody put it away: \(r ?? [:])")
    }

    @MainActor
    func test07Gallery() async throws {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        _ = try await e.server.tileNotify("apps/agent", title: "Approval needed for the deploy", body: "3 services, 1 migration", link: "#c=12",
                                          level: "important", group: "c=12", groupTitle: "Release v2.3", collapse: "g1", needs: true)
        _ = try await e.server.tileNotify("apps/welcome", title: "Ann Smith: lunch on Friday?", body: "The place by the canal, 12:30?", collapse: "g5",
                                          picture: E2EPictures.avatar, person: "Ann Smith")
        _ = try await e.server.tileNotify("apps/agent", title: "The nightly check found 2 failures", body: "go test ./... in apps/cal", link: "#c=13",
                                          group: "c=13", groupTitle: "Nightly checks", collapse: "g2")
        _ = try await e.server.tileNotify("apps/welcome", title: "Weekly digest ready", body: "12 changes this week", level: "quiet", collapse: "g3")
        _ = try await e.server.tileNotify("apps/agent", title: "Release notes drafted", body: "Two pages, one question left", link: "#c=14", level: "quiet",
                                          group: "c=14", groupTitle: "Release v2.3", collapse: "g6")
        let old = try await e.server.tileNotify("apps/welcome", title: "Last week's digest", level: "quiet", collapse: "g4")
        _ = try await e.server.tileNotify("apps/counter", title: "The import stopped", body: "Row 214: no date", collapse: "g7")
        try await e.server.tileResolve("apps/counter", "g7")
        _ = try await e.server.send("POST", "/api/xbin/notifications/dismiss", json: ["ids": [old]])
        for appearance in ["light", "dark"] {
            e.app.launchArguments = e.app.launchArguments.filter { $0 != "-XbinAppearance" && $0 != "light" && $0 != "dark" }
            e.app.launchArguments += ["-XbinAppearance", appearance]
            e.launch()
            e.ensureWorkspace()
            e.goHome()
            e.openNeedsYou()
            e.expect(e.containing("Approval needed for the deploy"), 30, "the section")
            e.shot("inbox-\(appearance)-01-section")
            let history = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "inbox-history:")).firstMatch
            e.inboxScrollTo(history)
            history.tap()
            e.expect(e.containing("Last week's digest"), 20, "History")
            e.shot("inbox-\(appearance)-02-history")
            e.app.terminate()
            e.launch()
            e.inboxOpenSources()
            e.expect(e.app.descendants(matching: .any).matching(identifier: "inbox-cap:apps/welcome").firstMatch, 30, "Sources")
            e.shot("inbox-\(appearance)-03-sources")
            e.app.terminate()
        }
    }
}

// MARK: - Driving the app

extension E2E {
    /// Push on, through the spooling relay, with the pushes drawn in the app
    /// and the probe up (test01 of XbinWorkspaceAgentNotifyTests' way).
    @MainActor
    func inboxPushReady(_ relay: String) async throws {
        app.launchArguments += ["-pushRelay", relay, "-XbinFakeAPNsToken", String(repeating: "ab", count: 32),
                                "-XbinDrawPushInApp", "YES", "-XbinInboxProbe", "YES"]
        launch()
        ensureWorkspace()
        // push starts at a launch with a workspace (a fresh simulator's first has none)
        app.terminate()
        launch()
        notifyAllowPermission()
        await eventually("this install registered for push, with the inbox's kind", timeout: 120) {
            try await self.server.pushKinds().contains("inbox")
        }
    }

    /// The probe's text (`-XbinInboxProbe`): `title|thread|level|nid` lines, then `badge=N`.
    func probe() -> String {
        let p = app.descendants(matching: .any).matching(identifier: "inbox-probe").firstMatch
        return p.exists ? p.label : ""
    }

    /// The probe's line for the notification titled `title` ("" none).
    func probeLine(_ title: String) -> String {
        _ = until(20) { probe().contains(title + "|") }
        return probe().split(separator: "\n").map(String.init).first { $0.hasPrefix(title + "|") } ?? ""
    }

    /// The thread of a probe line.
    func thread(_ line: String) -> String {
        let parts = line.split(separator: "|", omittingEmptySubsequences: false)
        return parts.count > 1 ? String(parts[1]) : ""
    }

    /// The thread the probe holds for row `nid`, as `thread|level|nid`'s
    /// tail after the title — what a line ends with.
    func probeThread(_ nid: String) -> String {
        let line = probe().split(separator: "\n").map(String.init).first { $0.hasSuffix("|" + nid) } ?? ""
        return line.split(separator: "|", maxSplits: 1, omittingEmptySubsequences: false).dropFirst().first.map(String.init) ?? nid
    }

    /// A picture of a banner that has come all the way down.
    func shotSettled(_ name: String) {
        Thread.sleep(forTimeInterval: 1)
        shot(name)
    }

    /// A row of Needs you's Notifications.
    func inboxRowElement(_ id: String) -> XCUIElement { app.descendants(matching: .any).matching(identifier: "inbox-row:\(id)").firstMatch }

    /// Needs you's Notifications → History.
    func inboxOpenHistory(file: StaticString = #filePath, line: UInt = #line) {
        let history = app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "inbox-history:")).firstMatch
        inboxScrollTo(history)
        expect(history, 10, "History", file: file, line: line)
        history.tap()
    }

    /// Something inside `element` says `words` (a row that contains its parts says nothing itself).
    func saysInside(_ element: XCUIElement, _ words: String) -> Bool {
        element.label.contains(words) || element.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", words)).firstMatch.exists
    }

    /// Notification Center, down from the top (a banner that is still up goes
    /// first: it isn't the notification there).
    func notifyCenterOpen() {
        let banner = springboard.descendants(matching: .any).matching(identifier: "NotificationShortLookView").firstMatch
        _ = until(12) { !banner.exists }
        springboard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.003))
            .press(forDuration: 0.05, thenDragTo: springboard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7)))
        _ = springboard.descendants(matching: .any).matching(identifier: "ListCell").firstMatch.waitForExistence(timeout: 5)
        // (several lie folded at its foot: a drag up lays them out)
        springboard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.62))
            .press(forDuration: 0.05, thenDragTo: springboard.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.3)))
    }

    /// The notification whose text has `title` in Notification Center's list.
    func notifyListed(_ title: String) -> XCUIElement {
        springboard.descendants(matching: .any).matching(NSPredicate(format: "identifier == %@ AND label CONTAINS %@", "ListCell", title)).firstMatch
    }

    /// Clears the notification whose text has `title`, as a person does: in
    /// Notification Center a swipe to the left, then Clear (a stack's: all of
    /// it at once).
    func notifyClear(_ title: String, file: StaticString = #filePath, line: UInt = #line) {
        let cell = notifyListed(title)
        expect(cell, 10, "\(title) in Notification Center", file: file, line: line)
        let clear = springboard.buttons.matching(NSPredicate(format: "identifier CONTAINS[c] %@ OR label BEGINSWITH %@", "clear", "Clear")).firstMatch
        // (a drag made while the list still settles scrolls it: made again until Clear is there)
        for _ in 0..<3 where cell.exists && !clear.exists {
            cell.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.5))
                .press(forDuration: 0.05, thenDragTo: cell.coordinate(withNormalizedOffset: CGVector(dx: 0.35, dy: 0.5)))
            _ = clear.waitForExistence(timeout: 4)
        }
        if clear.exists { clear.tap() }
        if !until(10, { !cell.exists }) {
            shot("clear-failed")
            print("xbin-e2e: not cleared; Springboard's: \(springboard.debugDescription.split(separator: "\n").filter { $0.contains("Button") || $0.contains("Cell") }.joined(separator: "\n"))")
            XCTFail("\(title) cleared", file: file, line: line)
        }
    }

    /// Home's Needs you.
    func openNeedsYou(file: StaticString = #filePath, line: UInt = #line) {
        let needs = app.buttons["Needs you"]
        expect(needs, 30, "Home's Needs you", file: file, line: line)
        needs.tap()
    }

    /// Settings → the workspace's Notifications → Sources.
    func inboxOpenSources(file: StaticString = #filePath, line: UInt = #line) {
        goHome()
        let settings = app.buttons["Settings"]
        expect(settings, 30, "Home's Settings", file: file, line: line)
        if !settings.isHittable { app.swipeUp() }
        settings.tap()
        let row = app.buttons.matching(identifier: "settings-inbox-sources").firstMatch
        inboxScrollTo(row)
        expect(row, 20, "Sources under Notifications", file: file, line: line)
        row.tap()
    }

    /// Drags the list in front until `element` is hittable (short drags: a
    /// sheet is small, and a long swipe carries a row past).
    func inboxScrollTo(_ element: XCUIElement) {
        let window = app.windows.firstMatch
        for _ in 0..<10 where !(element.exists && element.isHittable) {
            let up = !element.exists || element.frame.midY > window.frame.midY
            let from = window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: up ? 0.7 : 0.35))
            from.press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: up ? 0.45 : 0.6)))
            _ = element.waitForExistence(timeout: 2)
        }
    }

    /// The bar's Back, when there is one.
    func tapNavBackIfAny() {
        if let back = navBack(timeout: 5) { back.tap() }
    }
}

// MARK: - The inbox's API, as the e2e account (and as a tile's frontend for it)

extension E2EServer {
    struct InboxJob: Sendable { let id: String; let name: String }

    /// Dismisses the e2e account's live inbox rows other tests left on this
    /// xbind (finished turns, tile agents' ends, notices — each a thing of
    /// its own, which Home's Needs you rightly counts: D347's badge, each
    /// thing once), all but those whose link is in `keeping`: Needs you then
    /// counts only what the test made. An xbind without the inbox: nothing.
    func inboxDismissLeftovers(keeping: Set<String> = []) async throws {
        guard let data = try? await send("GET", "/api/xbin/notifications?view=inbox&limit=500"),
              let o = try JSONSerialization.jsonObject(with: data) as? [String: Any] else { return }
        let ids = (o["items"] as? [[String: Any]] ?? []).compactMap { r -> String? in
            keeping.contains(r["link"] as? String ?? "") ? nil : r["id"] as? String
        }
        guard !ids.isEmpty else { return }
        try await forgetPhones() // (else they stand on the phone: D438)
        _ = try await send("POST", "/api/xbin/notifications/dismiss", json: ["ids": ids])
    }

    /// Whether the e2e account's inbox holds a live row linking to `link`.
    func inboxHasRow(link: String) async throws -> Bool {
        let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/notifications?view=inbox&limit=500")) as? [String: Any]
        return (o?["items"] as? [[String: Any]] ?? []).contains { $0["link"] as? String == link }
    }

    /// A clean inbox: every live row dismissed, no caps (quiet hours kept off).
    /// Everywhere: with no phone registered, what the web dismisses is
    /// dismissed (the app registers again at its launch).
    func inboxPrepare() async throws {
        let who = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/whoami")) as? [String: Any]) ?? [:]
        let features = who["features"] as? [String] ?? []
        guard features.contains("inbox/1") else { throw XCTSkip("the e2e xbind lists no inbox/1") }
        try await forgetPhones()
        _ = try await send("POST", "/api/xbin/notifications/dismiss", json: ["all": true])
        _ = try await send("PUT", "/api/xbin/notifications/prefs", json: ["sources": [:]])
        _ = try? await send("PUT", "/api/xbin/push/prefs", json: ["mutedTiles": []])
    }

    /// The account's phones, unregistered.
    func forgetPhones() async throws {
        let o = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/devices/push")) as? [String: Any]) ?? [:]
        for d in o["devices"] as? [[String: Any]] ?? [] {
            if let id = d["deviceId"] as? String { _ = try await send("DELETE", "/api/xbin/devices/push/\(id)") }
        }
    }

    /// Where the person put a row away: `web`, `app` ([] nowhere).
    func away(_ row: [String: Any]?) -> [String] { ((row?["away"] as? [String: Any]) ?? [:]).keys.sorted() }

    /// The e2e account's id.
    func userID() async throws -> String {
        let who = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/whoami")) as? [String: Any]) ?? [:]
        return try XCTUnwrap(who["id"] as? String, "whoami's id")
    }

    /// A notification from `tile`'s frontend to the e2e account (its frame
    /// token, as a page of the tile sends one): its row's id.
    func tileNotify(_ tile: String, title: String, body: String = "", link: String = "", level: String = "normal",
                    group: String = "", groupTitle: String = "", collapse: String = "", actions: String = "", needs: Bool = false,
                    picture: String = "", person: String = "") async throws -> String {
        var body: [String: Any] = ["user": try await userID(), "title": title, "body": body, "level": level]
        if !link.isEmpty { body["link"] = link }
        if !collapse.isEmpty { body["collapseId"] = collapse }
        if !group.isEmpty { body["group"] = ["key": group, "title": groupTitle] }
        if !actions.isEmpty { body["actions"] = try JSONSerialization.jsonObject(with: Data(actions.utf8)) }
        if needs { body["needs"] = true }
        if !picture.isEmpty { body["picture"] = picture }
        if !person.isEmpty { body["person"] = ["name": person] }
        let o = try await asTile(tile, "/api/xbin/notify", body)
        // (one source has a budget, 10 at once and 30 an hour that aren't quiet: past it a banner never comes)
        if o["limited"] as? Bool == true { throw Failure(description: "xbind lowered \(tile)'s \(title): \(o["why"] ?? "") — let another tile send some") }
        return try XCTUnwrap(o["id"] as? String, "the row's id (\(o))")
    }

    /// The tile says what it told the person under `ref` is done.
    func tileResolve(_ tile: String, _ ref: String) async throws { _ = try await asTile(tile, "/api/xbin/notify/resolve", ["ref": ref]) }

    /// A POST as `tile`'s frontend, open in front of the e2e account.
    private func asTile(_ tile: String, _ path: String, _ body: [String: Any]) async throws -> [String: Any] {
        let tok = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/frame-token?component=\(tile.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? tile)")) as? [String: Any]) ?? [:]
        let token = try XCTUnwrap(tok["token"] as? String, "a frame token for \(tile)")
        var r = URLRequest(url: URL(string: address + path)!)
        r.httpMethod = "POST"
        r.setValue(token, forHTTPHeaderField: "X-XBin-Frame-Token")
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONSerialization.data(withJSONObject: body)
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            throw Failure(description: "POST \(path) as \(tile) → \(status): \(String(decoding: data.prefix(200), as: UTF8.self))")
        }
        return (try JSONSerialization.jsonObject(with: data) as? [String: Any]) ?? [:]
    }

    /// One row as xbind has it (nil: none of the account's).
    func inboxRow(_ id: String) async throws -> [String: Any]? {
        let o = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/notifications?view=all&limit=500")) as? [String: Any]) ?? [:]
        return (o["items"] as? [[String: Any]] ?? []).first { $0["id"] as? String == id }
    }

    /// Read on the web: `POST /notifications/read {ids}`.
    func inboxRead(_ ids: [String]) async throws {
        _ = try await send("POST", "/api/xbin/notifications/read", json: ["ids": ids])
    }

    func inboxPrefs() async throws -> [String: Any] {
        (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/notifications/prefs")) as? [String: Any]) ?? [:]
    }

    /// The push plane's muted tiles (`GET /push/prefs`).
    func mutedTiles() async throws -> [String] {
        let o = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/push/prefs")) as? [String: Any]) ?? [:]
        return o["mutedTiles"] as? [String] ?? []
    }

    /// The kinds of the account's push registrations, together.
    func pushKinds() async throws -> [String] {
        let o = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/devices/push")) as? [String: Any]) ?? [:]
        return ((o["devices"] as? [[String: Any]]) ?? []).flatMap { $0["kinds"] as? [String] ?? [] }
    }

    /// A scheduled job of the account's on apps/welcome (nil: this xbind has no jobs).
    func inboxJob() async throws -> InboxJob? {
        guard let id = try? await createJob(["tile": "apps/welcome", "name": "E2E inbox job", "cadence": "@daily", "prompt": "Say hello."]) else {
            return nil
        }
        return InboxJob(id: id, name: "E2E inbox job")
    }
}

/// Pictures a tile would send with a notification: data URLs (256 pixels a
/// side, a palette PNG each).
enum E2EPictures {
    /// Two letters on a colour, as a mail tile draws a sender it has no photograph of.
    static let avatar = "data:image/png;base64," +
        "iVBORw0KGgoAAAANSUhEUgAAAQAAAAEABAMAAACuXLVVAAAAMFBMVEX////8/f31+Pjn8O/Y5uXI3Nu0z82ewb+QuLaFsa5wo6Bcl5RLjIg0fnkkc24fcGugO/XAAAAGIElEQVR42u2c" +
        "XWhcRRTHz72760eqEGilKRJYUq1oRVdES4vgWoMVVJqqD+kHGG3FhyoNiFAU2iL6IGhbVHxSK2rsS0v6YlvRNregBLVNtih+VJvEQivYxA20zcd+3PVh986dmT0zO5uZ4EPPfcnuvXfm" +
        "/nbm/M85c+YSrwL/7+EDARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARAAARDA1Q6QdNvdxNfHhkb8jqWdT7eaNqk4PC6+wR67" +
        "6LW8WRtjgL0M2RtV3DKY4X/ZimG3AF1x1/3oDWGfNLapAZcAZW5Ot6F3fF43u6lhhwAFruO7sBu+Q+yrLe8OYIrr9wbk+ixq9U807tjUD4xzn0uIll6YxFp9GTiT4SHed9Rf/lnR+83O" +
        "RiDHj8CYfDV8UdHsQuBqBLJ8m37TAQC405ERloVeZR2GXUqAxKgbgILQq6zDGc0Ib3MDMCV0ukC6ekIDsMCNEY4L32Qd7tG0nJ10kg8M6QBKhzQtS4ETALGXck74WuQ+3/ThyL9/vMlf" +
        "/cSJDDNio33CxXPxhcVVox9sNXbHZgDypD+j8JKJKP59y8687UQFsxJAu3C1t97thD3VE8sG3DiiKxJAiyJXiafmPACAtyHvKByflgCuwQ2ES9bKGYDkRxVX4Xi49ndzJAPhKlO6n47V" +
        "1QsrfnzOWVZcm1E4zIiEUcTi9OWtZmkxNKNC7x/m+/irTHOeYSre9BREjie5EHVMDKASQNOHEUDkBhJ+ZG/HUQDYPc8ASchiVhib3uDY/AD8WfvbARksHMUApccm5wUgij0PxQD8g7hA" +
        "8cujA/MBELAn3RJloTl0BAC+f7j7YHOjYKCUMM3UPx0128lLXury1leHzGVoAhDF+0T8EdZqQhWA333cJcB0HAHCSHI38ilzun5gvfXD7hxROa6meFlEBn4PMrP77/vYmRGejKaAs3hB" +
        "h5tR57FlkyuAyOJXAzBPJOhwCbo0rvSZeAW/KRUCdES98zpM7MIbHt7kRIbM8Pr5FcpOo6XRDhcqKPD5DpPcg8I9u1RVwGEHAFN8ulHCyySFtIJguQMZlvmaZgKVAaT6FI1/DeyN8BSn" +
        "wliHYloIqz7DG4cv2QNEv6GaDkU6LEqhf+N7eOvf7BencTAWYm9O8r1b8VkoWa8Ny2Iielldefh9HfaAdlsVFMRUfFpTriwfQRCutQWIVOjnhdiMlz7CH16RBZnIWwKcE5djrGis+mXj" +
        "+5+UllWWfmBIUCH4WVyH7FjYfeBoVl3caF4FgQgQB2RlCu6t+eZZ7uuYpQqyqpb7dBUNrnK41m4KwsCsbiRZ3gfI4nluU1BquGZHj7as4RRYAJyVvl/kfaPX62oExg3RKkfuF8qF9yBr" +
        "1zkZoboImRCs7mXJN15i991tZ4RBw6oBAMCZzncAzghaRFduc5iCwGATo/LFbQEAzPJGMGE4BY0ApKosyja+ZWOVYweqkbSVDei2AtrlDdNkXKYLsw32OU2D0RUNQItYQgOAB1i7C/HJ" +
        "USuA0xqAWnzkrMTbHWUGsStO2eUDuoSqliHwg5SoFkfLr6vKuk0D9GgLqPWldG/9sfzEV+s0G0zNAYRaE95jACnWNJsGKGr7rgXan3T3NMjIGgHMYDnwXyCWSbSULXZLMza/fFqySFq0" +
        "JXs1PTxvtzzPYWKekbcNzqu7T+btRoAlhLwxsjdvojLJEmXaBitb7daGOfmZwr5EVK703lea4Lt2JZqKnBJXn5eVB+iOLkUHqzJ2JZoiIGVB7pUeVib5G+88Ndow6fbNRLBaOJ2RSwfQ" +
        "9ina/q20ZZHqElqSik9fH69LMXf4uHWplgW6AXwzn4t0xXol3J63BtiL70YVkI3CSlE2xJVGW1hg9P5WSvVCR7+UGHNS2WD0fD0AW4pfp9pMF8skR+MwvOygYble/z7hdswPAcD2aLm1" +
        "WDi95pGTB86OjvhL7+18ynTDxKP/U0oABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABEAABHDVA/wHOpJ4AVTYQLcAAAAASUVO" +
        "RK5CYII="
    /// Five bars.
    static let chart = "data:image/png;base64," +
        "iVBORw0KGgoAAAANSUhEUgAAAQAAAAEAAQMAAABmvDolAAAABlBMVEXy8u0hQP8PKBdaAAAAV0lEQVR42u3WMQrAIAAEQfED+bLPtrtUIoFACiWFzHbCVAeipUiStpckbRzqlwYAYHYl" +
        "6XYAgEXweIcMBQDAmWB8GgwFAMvg5ToZCgAAAAAAANgEpJ+7AUoUFovW3+FHAAAAAElFTkSuQmCC"
}
