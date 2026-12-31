#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The app's notification diagnostics (D394; plans/push-diagnostics.md):
/// Settings → the workspace's Notifications — the status line, Send a test
/// notification with each phone's answer, Diagnostics — against the e2e
/// xbind. The pushes are real (XBIN_E2E_PUSH=1: xbind seals them to this
/// install's key, the development relay spools them, mac-remote.sh hands each
/// to the simulator with simctl push, and the app in front opens and draws
/// them with the extension's own code, `-XbinDrawPushInApp`, recording what
/// the extension records).
///
/// - test01: not allowed on this iPhone (Debug's `-XbinPushPermission
///   denied`: a simulator's permission can't be scripted) — the line, Open
///   Settings beside it, and the permission's parts on the screen.
/// - test02: push off for the workspace (the admin's `DELETE /push/config`,
///   put back after) — xbind's words (`GET /push/status`, D391), or an older
///   xbind's `enabled: false` in the app's words; the same line at the top
///   of Needs you, opening Diagnostics; the admin's Turn on, then On, the
///   test's answer, and no line in Needs you.
/// - test03: registered and on — the test's answer (each phone's words, or
///   an older xbind's count), the test push arriving and listed in Received
///   as shown, and the screen's sections.
/// - test04: a notification whose tile says it is done leaves the phone and is
///   listed in Received as taken back; the workspace's record, where xbind keeps one.
///
/// Each state is shot light and dark (`pd-<light|dark>-NN-<what>.png`).
final class XbinPushDiagnosticsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    var relay: String { ProcessInfo.processInfo.environment["XBIN_E2E_PUSH_RELAY"] ?? "" }

    static let appearances = ["light", "dark"]

    /// What the diagnostics call the device the test runs on (D394: the idiom).
    @MainActor func noun(_ e: E2E) -> String { e.isPad ? "iPad" : "iPhone" }

    @MainActor
    func test01NotAllowedOnThisIPhone() async throws {
        let e = try E2E(self)
        // (nothing reaches the relay: not allowed comes first — any relay will do)
        let r = relay.isEmpty ? "http://127.0.0.1:9" : relay
        for a in Self.appearances {
            e.app.launchArguments = ["-pushRelay", r, "-XbinPushPermission", "denied", "-XbinAppearance", a]
            e.launch()
            e.ensureWorkspace()
            // a fresh simulator's sign-in leaves iOS's Save Password sheet over Home (no permission alert comes
            // to take it away: the seam asks nothing)
            e.dismissSavePassword()
            e.pdOpenNotifications()
            XCTAssertEqual(e.pdStatus().label, "Not allowed on this \(noun(e)).")
            // the line's row can be the last a sheet shows (an iPad's form sheet): its fix, the row under it, is made
            // only once it scrolls in
            let fix = e.app.buttons.matching(identifier: "push-status-fix").firstMatch
            e.pdScrollTo(fix)
            e.expect(fix, 10, "Open Settings beside the line")
            XCTAssertEqual(fix.label, "Open Settings")
            e.pdInWindow(fix, "Open Settings")
            e.shot("pd-\(a)-01-not-allowed")
            e.pdOpenDiagnostics()
            XCTAssertEqual(e.pdValue("pd-permission"), "Not allowed")
            for id in ["pd-lock-screen", "pd-notification-centre", "pd-banners", "pd-sounds"] {
                XCTAssertEqual(e.pdValue(id), "Off", id)
            }
            XCTAssertEqual(e.pdValue("pd-token"), "None yet", "no token asked for: not allowed")
            e.shot("pd-\(a)-02-diagnostics-not-allowed")
            e.app.terminate()
        }
    }

    @MainActor
    func test02OffForTheWorkspace() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        let s = e.server
        addTeardownBlock { _ = try? await s.send("PUT", "/api/xbin/push/config", json: [:]) }
        try await s.pdOnlyThisInstall()
        for a in Self.appearances {
            _ = try await s.send("DELETE", "/api/xbin/push/config")
            // xbind's words (D391); an older xbind says none: the app's
            let status = try await s.pdPushStatus()
            let words = (status?["words"] as? String).flatMap { $0.isEmpty ? nil : $0 } ?? "Phone notifications are off for this workspace."
            print("xbin-e2e: GET /push/status \(status == nil ? "absent (an older xbind)" : "answered"): expecting \(words)")
            try await e.pdPushReady(relay, appearance: a)

            // Needs you says it first, and its line opens Diagnostics
            e.goHome()
            e.openNeedsYou()
            let inboxLine = e.pdInboxLine()
            e.expect(inboxLine, 30, "the line at the top of Needs you")
            XCTAssertTrue(e.until(10) { inboxLine.label.contains(words) }, "the status line's own words: \(inboxLine.label)")
            e.pdInWindow(inboxLine, "the inbox's line")
            e.shot("pd-\(a)-10-inbox-line")
            inboxLine.tap()
            e.expect(e.app.descendants(matching: .any).matching(identifier: "pd-environment").firstMatch, 20, "Diagnostics, from the line")
            e.tapNavBackIfAny()
            e.tapSheetDone()

            e.pdOpenNotifications()
            let line = e.pdStatus()
            XCTAssertTrue(e.until(20) { line.label == words }, "the line is xbind's words: \(line.label)")
            let fix = e.app.buttons.matching(identifier: "push-status-fix").firstMatch
            guard status?["admin"] as? Bool == true else {
                XCTAssertFalse(fix.exists, "no fix the app can make for someone who may not turn it on")
                e.shot("pd-\(a)-03-off")
                e.app.terminate()
                continue
            }
            // an admin turns it on from the line: then this device registers at once (its row scrolled in first)
            e.pdScrollTo(fix)
            e.expect(fix, 10, "Turn on beside the line")
            XCTAssertEqual(fix.label, "Turn on")
            e.pdInWindow(fix, "Turn on")
            e.shot("pd-\(a)-03-off")
            fix.tap()
            XCTAssertTrue(e.until(60) { line.exists && line.label == "On for this \(self.noun(e))" }, "on once turned on: \(line.label)")
            XCTAssertFalse(e.app.staticTexts.matching(identifier: "push-status-fix-error").firstMatch.exists, "nothing refused")
            await e.eventually("push on for the workspace", timeout: 20) { try await s.pdPushStatus()?["enabled"] as? Bool == true }
            let test = e.app.buttons.matching(identifier: "push-test").firstMatch
            e.pdScrollTo(test)
            test.tap()
            let now = try await s.pdPushStatus()
            let id = try XCTUnwrap((now?["devices"] as? [[String: Any]])?.first?["deviceId"] as? String)
            let answer = e.app.descendants(matching: .any).matching(identifier: "push-test-answer:\(id)").firstMatch
            e.expect(answer, 40, "the test's answer after Turn on")
            XCTAssertTrue(answer.label.contains("Sent to this phone.") || answer.label.contains("No answer yet: it may still arrive."),
                          "xbind's words: \(answer.label)")
            e.shot("pd-\(a)-03b-turned-on")
            e.tapSheetDone()
            // and Needs you says nothing now
            e.goHome()
            e.openNeedsYou()
            _ = e.app.navigationBars["Needs you"].waitForExistence(timeout: 10)
            XCTAssertTrue(e.until(10) { !e.pdInboxLine().exists }, "no line while notifications are on")
            e.shot("pd-\(a)-11-inbox-on")
            e.app.terminate()
        }
    }

    @MainActor
    func test03OnAndTheTestNotification() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        let s = e.server
        _ = try? await s.send("PUT", "/api/xbin/push/config", json: [:]) // on (test02 puts it back too)
        try await s.pdOnlyThisInstall()
        for a in Self.appearances {
            try await e.pdPushReady(relay, appearance: a)
            e.pdOpenNotifications()
            let line = e.pdStatus()
            XCTAssertTrue(e.until(30) { line.label == "On for this \(self.noun(e))" }, "on: \(line.label)")
            e.shot("pd-\(a)-04-on")
            let test = e.app.buttons.matching(identifier: "push-test").firstMatch
            e.pdScrollTo(test)
            e.pdInWindow(test, "Send a test notification")
            test.tap()
            // each phone's answer: xbind's words (D391); an older xbind's 202 has only its count
            if let st = try await s.pdPushStatus() {
                let devices = st["devices"] as? [[String: Any]] ?? []
                XCTAssertEqual(devices.count, 1, "this install's registration alone")
                let id = try XCTUnwrap(devices.first?["deviceId"] as? String)
                let answer = e.app.descendants(matching: .any).matching(identifier: "push-test-answer:\(id)").firstMatch
                e.expect(answer, 40, "this device's answer")
                // xbind's words, verbatim: the development relay takes every push (no answer within 10 s: pending's)
                XCTAssertTrue(answer.label.contains("This \(noun(e))"), "this device named: \(answer.label)")
                XCTAssertTrue(answer.label.contains("Sent to this phone.") || answer.label.contains("No answer yet: it may still arrive."),
                              "xbind's words: \(answer.label)")
                e.pdInWindow(answer, "the answer")
            } else {
                print("xbin-e2e: GET /push/status absent (an older xbind): the 202's count")
                let answer = e.app.staticTexts.matching(identifier: "push-test-answer").firstMatch
                e.expect(answer, 40, "the test's answer")
                XCTAssertEqual(answer.label, "Sent — it should arrive in a few seconds.")
                e.pdInWindow(answer, "the answer")
            }
            e.shot("pd-\(a)-05-test-answer")
            // the test push itself: spooled, handed to the simulator, drawn in front
            e.expect(e.notifyBanner("Test notification"), 90, "the test push's banner")
            e.pdOpenDiagnostics()
            e.shot("pd-\(a)-06-diagnostics")
            // the screen's sections, top to bottom (a list makes its rows as they scroll in): this device's facts
            XCTAssertTrue(e.element("This \(noun(e))").exists || e.containing("This \(noun(e))").exists, "the section This \(noun(e))")
            XCTAssertEqual(e.pdValue("pd-permission"), "Allowed")
            XCTAssertTrue(e.pdValue("pd-token").hasPrefix("Yes, abababab"), "the token's first 8 characters: \(e.pdValue("pd-token"))")
            XCTAssertFalse(e.pdValue("pd-token").contains(String(repeating: "ab", count: 5)), "never more of it")
            XCTAssertEqual(e.pdValue("pd-environment"), "Development")
            XCTAssertEqual(e.pdValue("pd-relay"), "127.0.0.1")
            XCTAssertEqual(e.pdValue("pd-handle"), "Made")
            XCTAssertEqual(e.pdValue("pd-registered"), "Yes")
            XCTAssertEqual(e.pdValue("pd-needs-handle"), "No")
            XCTAssertTrue(e.pdValue("pd-kinds").contains("tile"), "the kinds: \(e.pdValue("pd-kinds"))")
            // the secret the app made with this xbind once it was registered (push.md §1.1)…
            XCTAssertEqual(e.pdValue("pd-encryption"), "ML-KEM-768 and X25519")
            // …and the second key its sign-in was signed with, too (device-login.md §3)
            let phones = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/devices")) as? [String: Any]
            let signed = (phones?["devices"] as? [[String: Any]] ?? []).filter { $0["mldsa65"] as? Bool == true }
            XCTAssertFalse(signed.isEmpty, "this device signs in with both keys: \(phones ?? [:])")
            XCTAssertTrue(e.element("This workspace").exists || e.containing("This workspace").exists, "the section This workspace")
            // Received: the test push, shown
            let shown = e.app.descendants(matching: .any).matching(NSPredicate(
                format: "identifier BEGINSWITH %@ AND label CONTAINS %@ AND label CONTAINS %@", "pd-received:", "Shown", "Test")).firstMatch
            e.pdScrollTo(shown)
            e.expect(shown, 30, "the test push in Received, shown")
            e.pdInWindow(shown, "the test push's row")
            XCTAssertTrue(e.element("Received").exists || e.containing("Received").exists, "the section Received")
            let again = e.app.buttons.matching(identifier: "pd-register-again").firstMatch
            e.pdScrollTo(again)
            e.pdInWindow(again, "Register again")
            XCTAssertTrue(e.app.buttons.matching(identifier: "pd-copy").firstMatch.exists, "Copy diagnostics")
            e.shot("pd-\(a)-07-diagnostics-end")
            e.app.terminate()
        }
    }

    @MainActor
    func test04DoneIsTakenBack() async throws {
        try XCTSkipIf(relay.isEmpty, "XBIN_E2E_PUSH unset: no push relay spooling to the simulator (e2e-xbind.sh)")
        let e = try E2E(self)
        let s = e.server
        _ = try? await s.send("PUT", "/api/xbin/push/config", json: [:])
        try await s.inboxPrepare()
        try await s.pdOnlyThisInstall()
        for a in Self.appearances {
            try await e.pdPushReady(relay, appearance: a, probe: true)
            e.goHome()
            let title = "E2E diag gets done \(a)"
            let row = try await s.tileNotify("apps/welcome", title: title, body: "its tile says so", collapse: "e2e-pd-\(a)")
            XCTAssertTrue(e.until(90) { e.probe().contains(title + "|") }, "delivered: \(e.probe())")
            // away from the app, its tile says it is done
            e.toBackground()
            try await s.tileResolve("apps/welcome", "e2e-pd-\(a)")
            try await Task.sleep(nanoseconds: 2_000_000_000)
            e.app.activate()
            XCTAssertTrue(e.until(30) { !e.probe().contains(title + "|") }, "taken back at the next activation (\(e.probe()))")
            e.pdOpenNotifications()
            e.pdOpenDiagnostics()
            let removed = e.app.descendants(matching: .any).matching(identifier: "pd-received:\(row)").firstMatch
            e.pdScrollTo(removed)
            e.expect(removed, 30, "the row that was done, in Received")
            XCTAssertTrue(e.until(10) { removed.label.contains("Taken back: it was done") }, "taken back: \(removed.label)")
            XCTAssertTrue(removed.label.contains("Tile"), "its kind: \(removed.label)")
            e.pdInWindow(removed, "the removed row")
            e.shot("pd-\(a)-08-received-removed")
            // the workspace's record (D391): what xbind did with it — sent, then taken back once the relay took the
            // clearing push (xbind sends one at most every 30 s); the screen reads it when it opens
            if try await s.pdPushStatus() != nil {
                let record = e.app.descendants(matching: .any).matching(identifier: "pd-record:\(row)").firstMatch
                let taken = "Taken back from your phone: handled where it came from."
                var seen = ""
                let ok = e.until(90) {
                    e.pdScrollTo(record)
                    seen = record.exists ? record.label : "(no row)"
                    if seen.contains(taken) { return true }
                    e.tapNavBackIfAny()
                    e.pdOpenDiagnostics()
                    return false
                }
                XCTAssertTrue(ok, "the record says it was sent and taken back: \(seen)")
                XCTAssertTrue(seen.contains("Sent to 1 phone."), "xbind's words for the push: \(seen)")
                e.pdInWindow(record, "the record's row")
                e.shot("pd-\(a)-09-record")
            } else {
                XCTAssertFalse(e.containing("The workspace's record").exists, "no record from an xbind without one")
            }
            e.app.terminate()
        }
    }
}

// MARK: - Driving the app

extension E2E {
    /// Push on through the spooling relay (a stand-in APNs token), the
    /// pushes drawn in the app, registered with the workspace.
    @MainActor
    func pdPushReady(_ relay: String, appearance: String, probe: Bool = false) async throws {
        app.launchArguments = ["-pushRelay", relay, "-XbinFakeAPNsToken", String(repeating: "ab", count: 32),
                               "-XbinDrawPushInApp", "YES", "-XbinAppearance", appearance] + (probe ? ["-XbinInboxProbe", "YES"] : [])
        launch()
        ensureWorkspace()
        // push starts at a launch with a workspace (a fresh simulator's first has none)
        app.terminate()
        launch()
        notifyAllowPermission()
        await eventually("this install registered for push", timeout: 120) { try await self.server.pushDevices() > 0 }
    }

    /// Home's Settings, scrolled to the workspace's Notifications.
    func pdOpenNotifications(file: StaticString = #filePath, line: UInt = #line) {
        goHome()
        let settings = app.buttons["Settings"]
        expect(settings, 30, "Home's Settings", file: file, line: line)
        if !settings.isHittable { app.swipeUp() }
        settings.tap()
        let status = pdStatus()
        pdScrollTo(status)
        expect(status, 20, "the status line under Notifications", file: file, line: line)
        pdInWindow(status, "the status line", file: file, line: line)
    }

    /// The status line (its label: the words).
    func pdStatus() -> XCUIElement { app.descendants(matching: .any).matching(identifier: "push-status").firstMatch }

    /// The line at the top of Needs you.
    func pdInboxLine() -> XCUIElement { app.descendants(matching: .any).matching(identifier: "push-inbox-line").firstMatch }

    /// Notifications → Diagnostics.
    func pdOpenDiagnostics(file: StaticString = #filePath, line: UInt = #line) {
        let link = app.buttons.matching(identifier: "push-diagnostics").firstMatch
        pdScrollTo(link)
        expect(link, 20, "Diagnostics under the test", file: file, line: line)
        link.tap()
        expect(app.descendants(matching: .any).matching(identifier: "pd-environment").firstMatch, 20, "the Diagnostics screen",
               file: file, line: line)
    }

    /// A fact's value on the Diagnostics screen.
    func pdValue(_ id: String) -> String {
        let el = app.descendants(matching: .any).matching(identifier: id).firstMatch
        pdScrollTo(el)
        return el.waitForExistence(timeout: 10) ? (el.value as? String ?? "") : "(no \(id))"
    }

    /// Drags the list in front until `element` is whole inside the window.
    func pdScrollTo(_ element: XCUIElement) {
        let window = app.windows.firstMatch
        for _ in 0..<12 where !(element.exists && window.frame.contains(element.frame) && element.isHittable) {
            let up = !element.exists || element.frame.midY > window.frame.midY
            let from = window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: up ? 0.7 : 0.35))
            from.press(forDuration: 0.05, thenDragTo: window.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: up ? 0.45 : 0.6)))
            _ = element.waitForExistence(timeout: 2)
        }
        settled(element)
    }

    /// `element` lies whole inside the window, with a size (isHittable alone
    /// holds for an element a point inside it).
    func pdInWindow(_ element: XCUIElement, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let f = element.frame, w = app.windows.firstMatch.frame
        XCTAssertTrue(element.exists && f.width > 20 && f.height > 10 && w.contains(f), "\(what) whole in the window: \(f) in \(w)",
                      file: file, line: line)
    }
}

extension E2EServer {
    /// The account's push registrations removed before the test registers
    /// this install (`DELETE /api/xbin/devices/push/<id>`, the person's own):
    /// a test that counts phones owns its precondition — "this install's
    /// registration alone" and "Sent to 1 phone." stay exact assertions. An
    /// earlier install on the same account (another run, the other device's
    /// simulator) stays registered otherwise, and a push goes to 2 phones.
    /// This install registers again at its next launch (the app's upkeep sees
    /// the workspace no longer lists it). Says how many there were.
    func pdOnlyThisInstall() async throws {
        let o = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/devices/push")) as? [String: Any]) ?? [:]
        let ids = ((o["devices"] as? [[String: Any]]) ?? []).compactMap { $0["deviceId"] as? String }
        for id in ids { _ = try await send("DELETE", "/api/xbin/devices/push/\(id)") }
        print("xbin-e2e: push registrations on the account before the test: \(ids.count), removed")
    }

    /// `GET /api/xbin/push/status` (D391); nil from an xbind without it.
    func pdPushStatus() async throws -> [String: Any]? {
        var r = URLRequest(url: URL(string: address + "/api/xbin/push/status")!)
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        if status == 404 || status == 405 { return nil }
        guard status == 200 else { throw Failure(description: "GET /api/xbin/push/status → \(status)") }
        return try JSONSerialization.jsonObject(with: data) as? [String: Any]
    }
}
