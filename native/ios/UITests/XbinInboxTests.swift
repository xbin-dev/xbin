#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The notification inbox on the phone (D347; native/spec/push.md §2.2,
/// §4.2): against the e2e xbind, whose rows the test makes as a tile's
/// frontend would (`POST /api/xbin/notify` with apps/agent's or
/// apps/welcome's frame token, for the e2e account) and reads and changes
/// as the web would (`/api/xbin/notifications`, the test's own sign-in).
///
/// The push tests need real sealed pushes (XBIN_E2E_PUSH=1: xbind seals
/// them to this install's key, the development relay spools them,
/// mac-remote.sh hands each to the simulator with simctl push, and the app
/// in front opens and draws them with the extension's own code,
/// `-XbinDrawPushInApp`). `-XbinInboxProbe` (Debug) gives the test what
/// Springboard doesn't say: each delivered notification's thread and
/// interruption level, and the badge the app sets.
///
/// - test01: a push for an agent template conversation, important — drawn
///   time-sensitive, in that conversation's thread — tapped: the
///   conversation opens natively, and the row is read on xbind.
/// - test02: a delivered notification whose row the web reads leaves the
///   phone at the app's next activation; the badge follows.
/// - test03: threads per conversation and per tile, and the badge.
/// - test04: the banner shows for another conversation of the tile in
///   view, not for the one in view (whose row is read: the person is there).
/// - test05: Needs you's Notifications section — grouped by source, Dismiss
///   by a swipe, Mark all read, History with Restore — and the `xbin/inbox`
///   and `agent-jobs/<id>` links.
/// - test06: Mute this tile from a notification, the way back in Settings ›
///   Notifications › Sources (All), quiet hours as stored.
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
        try await e.server.inboxPrepare()
        try await e.server.prepareAgent()
        let conv = try await e.server.ask("hello", title: "E2E inbox chat")
        try await e.server.waitForAnswer(conv, "Hello from the fake model.")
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
        await e.eventually("the row read on xbind, from this device", timeout: 30) {
            let r = try await e.server.inboxRow(row)
            return r?["state"] as? String == "read" && (r?["via"] as? String ?? "").hasPrefix("device:")
        }
    }

    @MainActor
    func test02ReadOnTheWebLeavesThePhone() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        try await e.inboxPushReady(relay)
        e.goHome()
        let a = try await e.server.tileNotify("apps/welcome", title: "E2E read elsewhere", body: "the web reads it", collapse: "e2e-web-a")
        let b = try await e.server.tileNotify("apps/welcome", title: "E2E stays here", body: "nobody reads it", collapse: "e2e-web-b")
        XCTAssertTrue(e.until(90) { e.probe().contains("E2E read elsewhere|") && e.probe().contains("E2E stays here|") }, "both delivered: \(e.probe())")
        XCTAssertTrue(e.probe().contains("badge=2"), "the badge counts both: \(e.probe())")
        // away from the app, the web reads one (as its inbox does)
        e.toBackground()
        try await e.server.inboxRead([a])
        try await Task.sleep(nanoseconds: 2_000_000_000)
        e.app.activate()
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E read elsewhere|") }, "read on the web: gone from the phone at the next activation (\(e.probe()))")
        XCTAssertTrue(e.probe().contains("E2E stays here|\(e.probeThread(b))"), "the other stays")
        XCTAssertTrue(e.until(10) { e.probe().contains("badge=1") }, "the badge follows: \(e.probe())")
        // and dismissed there while the app is in front: the event, a sweep
        _ = try await e.server.send("POST", "/api/xbin/notifications/dismiss", json: ["ids": [b]])
        XCTAssertTrue(e.until(30) { !e.probe().contains("E2E stays here|") }, "dismissed on the web: gone (\(e.probe()))")
        XCTAssertTrue(e.until(10) { e.probe().contains("badge=0") }, "the badge is 0: \(e.probe())")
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
        XCTAssertTrue(e.probe().contains("badge=4"), "the badge: four unread rows, nothing waits: \(e.probe())")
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
        try await e.server.inboxPrepare()
        try await e.server.prepareAgent()
        let here = try await e.server.ask("hello", title: "E2E in view")
        try await e.server.waitForAnswer(here, "Hello from the fake model.")
        try await e.inboxPushReady(relay)
        // at conversation `here`, in the agent's native view
        e.openInRunningApp("xbin://\(e.server.authority)/c/apps/agent#c=\(here)")
        e.expect(e.containing("Hello from the fake model."), 60, "the conversation in view")
        // another conversation of the same tile: a banner
        _ = try await e.server.tileNotify("apps/agent", title: "E2E elsewhere", link: "#c=\(here + 1000)", group: "c=\(here + 1000)", collapse: "away")
        e.expect(e.notifyBanner("E2E elsewhere"), 90, "a banner for another conversation of the tile in view")
        e.shot("inbox-04-banner-elsewhere")
        try await Task.sleep(nanoseconds: 6_000_000_000) // (the banner goes up)
        // this conversation: no banner, and its row is read (the person is at it)
        let at = try await e.server.tileNotify("apps/agent", title: "E2E right here", link: "#c=\(here)", group: "c=\(here)", collapse: "here")
        await e.eventually("the row about the place in view read on xbind", timeout: 90) {
            try await e.server.inboxRow(at)?["state"] as? String == "read"
        }
        XCTAssertFalse(e.notifyBanner("E2E right here").exists, "no banner where the person is")
    }

    @MainActor
    func test05TheInboxSection() async throws {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        let important = try await e.server.tileNotify("apps/agent", title: "E2E section important", body: "Answer by noon",
                                                      link: "#c=77", level: "important", group: "c=77", groupTitle: "Plan the offsite", collapse: "s1")
        let normal = try await e.server.tileNotify("apps/welcome", title: "E2E section normal", body: "A digest", collapse: "s2")
        let quiet = try await e.server.tileNotify("apps/welcome", title: "E2E section quiet", level: "quiet", collapse: "s3")
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openNeedsYou()
        let first = e.app.descendants(matching: .any).matching(identifier: "inbox-row:\(important)").firstMatch
        e.expect(first, 30, "the important row in Needs you's Notifications")
        XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "inbox-row:\(normal)").firstMatch.exists)
        XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "inbox-row:\(quiet)").firstMatch.exists, "quiet rows are kept")
        XCTAssertTrue(e.containing("Plan the offsite").exists, "the group's title over its rows")
        XCTAssertTrue((first.value as? String ?? "").contains("Important"), "the level, spoken: \(first.value ?? "")")
        e.shot("inbox-05-section")

        // swipe to dismiss
        let n = e.app.descendants(matching: .any).matching(identifier: "inbox-row:\(normal)").firstMatch
        n.swipeLeft()
        let dismiss = e.app.buttons["Dismiss"]
        e.expect(dismiss, 10, "Dismiss under the swipe")
        dismiss.tap()
        await e.eventually("dismissed on xbind", timeout: 20) { try await e.server.inboxRow(normal)?["state"] as? String == "dismissed" }
        XCTAssertTrue(e.until(10) { !n.exists }, "…and gone from the section")

        // Mark all read
        let all = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "inbox-read-all:")).firstMatch
        e.expect(all, 10, "Mark all read")
        all.tap()
        await e.eventually("every row read on xbind", timeout: 20) {
            let i = try await e.server.inboxRow(important)?["state"] as? String
            let q = try await e.server.inboxRow(quiet)?["state"] as? String
            return i == "read" && q == "read"
        }

        // History, Restore
        let history = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "inbox-history:")).firstMatch
        e.inboxScrollTo(history)
        history.tap()
        let restore = e.app.buttons.matching(identifier: "inbox-restore:\(normal)").firstMatch
        e.expect(restore, 20, "the dismissed row in History with Restore")
        e.shot("inbox-06-history")
        restore.tap()
        await e.eventually("restored on xbind: back, read", timeout: 20) { try await e.server.inboxRow(normal)?["state"] as? String == "read" }
        XCTAssertTrue(e.until(10) { !restore.exists }, "…and out of History")
        e.tapNavBackIfAny()
        e.expect(n, 20, "back in the section")

        // the inbox's own link opens it, and a scheduled job's lands on the job
        e.tapSheetDone()
        e.openInRunningApp("xbin://\(e.server.authority)/xbin/inbox")
        e.expect(e.app.descendants(matching: .any).matching(identifier: "inbox-row:\(important)").firstMatch, 30, "xbin/inbox opens Needs you's Notifications")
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

    @MainActor
    func test07Gallery() async throws {
        let e = try E2E(self)
        try await e.server.inboxPrepare()
        _ = try await e.server.tileNotify("apps/agent", title: "Approval needed for the deploy", body: "3 services, 1 migration",
                                          link: "#c=12", level: "important", group: "c=12", groupTitle: "Release v2.3", collapse: "g1")
        _ = try await e.server.tileNotify("apps/agent", title: "The nightly check found 2 failures", body: "go test ./... in apps/cal",
                                          link: "#c=13", group: "c=13", groupTitle: "Nightly checks", collapse: "g2")
        _ = try await e.server.tileNotify("apps/welcome", title: "Weekly digest ready", body: "12 changes this week", collapse: "g3")
        let old = try await e.server.tileNotify("apps/welcome", title: "Last week's digest", level: "quiet", collapse: "g4")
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
        if !ids.isEmpty { _ = try await send("POST", "/api/xbin/notifications/dismiss", json: ["ids": ids]) }
    }

    /// Whether the e2e account's inbox holds a live row linking to `link`.
    func inboxHasRow(link: String) async throws -> Bool {
        let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/notifications?view=inbox&limit=500")) as? [String: Any]
        return (o?["items"] as? [[String: Any]] ?? []).contains { $0["link"] as? String == link }
    }

    /// A clean inbox: every live row dismissed, no caps (quiet hours kept off).
    func inboxPrepare() async throws {
        let who = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/whoami")) as? [String: Any]) ?? [:]
        let features = who["features"] as? [String] ?? []
        guard features.contains("inbox/1") else { throw XCTSkip("the e2e xbind lists no inbox/1") }
        _ = try await send("POST", "/api/xbin/notifications/dismiss", json: ["all": true])
        _ = try await send("PUT", "/api/xbin/notifications/prefs", json: ["sources": [:]])
        _ = try? await send("PUT", "/api/xbin/push/prefs", json: ["mutedTiles": []])
    }

    /// The e2e account's id.
    func userID() async throws -> String {
        let who = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/whoami")) as? [String: Any]) ?? [:]
        return try XCTUnwrap(who["id"] as? String, "whoami's id")
    }

    /// A notification from `tile`'s frontend to the e2e account (its frame
    /// token, as a page of the tile sends one): its row's id.
    func tileNotify(_ tile: String, title: String, body: String = "", link: String = "", level: String = "normal",
                    group: String = "", groupTitle: String = "", collapse: String = "", actions: String = "") async throws -> String {
        let tok = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/frame-token?component=\(tile.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? tile)")) as? [String: Any]) ?? [:]
        let token = try XCTUnwrap(tok["token"] as? String, "a frame token for \(tile)")
        var body: [String: Any] = ["user": try await userID(), "title": title, "body": body, "level": level]
        if !link.isEmpty { body["link"] = link }
        if !collapse.isEmpty { body["collapseId"] = collapse }
        if !group.isEmpty { body["group"] = ["key": group, "title": groupTitle] }
        if !actions.isEmpty { body["actions"] = try JSONSerialization.jsonObject(with: Data(actions.utf8)) }
        var r = URLRequest(url: URL(string: address + "/api/xbin/notify")!)
        r.httpMethod = "POST"
        r.setValue(token, forHTTPHeaderField: "X-XBin-Frame-Token")
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONSerialization.data(withJSONObject: body)
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            throw Failure(description: "POST /api/xbin/notify as \(tile) → \(status): \(String(decoding: data.prefix(200), as: UTF8.self))")
        }
        let o = (try JSONSerialization.jsonObject(with: data) as? [String: Any]) ?? [:]
        return try XCTUnwrap(o["id"] as? String, "the row's id (\(String(decoding: data, as: UTF8.self)))")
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
