import XCTest

/// What the app says while it connects and loads (D395), end to end on a
/// simulator against the e2e xbind: the mark in Home's header says the step
/// — Connecting, Signing in, Loading tiles, Loading the rest — each held by
/// Debug's `-XbinHoldStep <step>` (so the test FORCES the state, never
/// races it), and after 5 s its seconds beside it as an element of their
/// own; a whoami that fails (`-XbinFailStep whoami`) reads "Can't connect",
/// its reason and when it tries again; the mark opens Connection, which a
/// direct workspace has too, with the steps of the last refresh, their
/// times and results, live updates, Try again and the diagnostics; with
/// `-XbinTunnelForward` and `-XbinHoldTunnel forwarder` the mark says what
/// the transport does. The mark's state is read in one snapshot
/// (`XCUIElement.snapshot()`), so a retry that starts between two reads
/// can't split it. Screenshots `status-<light|dark>-NN-*.png`.
final class XbinConnectionStatusTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The mark's parts as one snapshot: its kind's identifier and its
    /// children's labels and frames by identifier.
    struct Mark {
        var kind: String
        var frame: CGRect
        var parts: [String: (label: String, value: String, frame: CGRect)]
        func label(_ id: String) -> String? { parts[id]?.label }
        func value(_ id: String) -> String? { parts[id]?.value }
    }

    /// Waits until the header shows a mark of kind `id` (`refreshing-mark`,
    /// `failed-mark`, `offline-mark`) for which `ok` holds, read in one
    /// snapshot; nil when none did within `timeout`.
    @MainActor private func mark(_ e: E2E, _ id: String, timeout: TimeInterval = 30, _ ok: (Mark) -> Bool = { _ in true }) -> Mark? {
        let el = e.app.descendants(matching: .any).matching(identifier: id).firstMatch
        var found: Mark?
        _ = e.until(timeout) {
            guard el.exists, let snap = try? el.snapshot() else { return false }
            var parts: [String: (label: String, value: String, frame: CGRect)] = [:]
            func walk(_ s: any XCUIElementSnapshot) {
                if !s.identifier.isEmpty, s.identifier.hasPrefix("mark-") { parts[s.identifier] = (s.label, (s.value as? String) ?? "", s.frame) }
                for c in s.children { walk(c) }
            }
            walk(snap)
            let m = Mark(kind: id, frame: snap.frame, parts: parts)
            guard ok(m) else { return false }
            found = m
            return true
        }
        return found
    }

    @MainActor private func element(_ e: E2E, _ id: String) -> XCUIElement {
        e.app.descendants(matching: .any).matching(identifier: id).firstMatch
    }

    /// Everything `el` and what it holds say, in one snapshot (a row that
    /// contains its parts says nothing itself).
    @MainActor private func allText(_ el: XCUIElement) -> String {
        guard el.exists, let snap = try? el.snapshot() else { return "(none)" }
        var out: [String] = []
        func walk(_ s: any XCUIElementSnapshot) {
            out.append(s.label)
            if let v = s.value as? String { out.append(v) }
            for c in s.children { walk(c) }
        }
        walk(snap)
        return out.filter { !$0.isEmpty }.joined(separator: " | ")
    }

    /// A row's words: its label and its value (a LabeledContent says its
    /// content as one or the other).
    @MainActor private func words(_ el: XCUIElement) -> String {
        guard el.exists else { return "(none)" }
        return el.label + " " + ((el.value as? String) ?? "")
    }

    /// Scrolls the list in front up until `el` is in the window (a List
    /// makes its rows as they come into view); whether it is.
    @MainActor @discardableResult private func scrollTo(_ e: E2E, _ el: XCUIElement, swipes: Int = 8, whole: Bool = true) -> Bool {
        // whole, and above the bottom edge's rounding (a row cut by it reads as hittable)
        func shown() -> Bool {
            let w = e.app.windows.firstMatch.frame
            return e.hittableInWindow(el) && (!whole || el.frame.maxY < w.maxY - 60)
        }
        for _ in 0..<swipes {
            if shown() { return true }
            e.app.swipeUp()
        }
        return shown()
    }

    /// A screenshot of a state that a retry interrupts for a moment every
    /// few seconds: taken while `holds` holds before and after (else again).
    @MainActor private func shot(_ e: E2E, _ name: String, while holds: () -> Bool) {
        for _ in 0..<5 {
            guard e.until(20, holds) else { break }
            e.shot(name)
            if holds() { return }
        }
        XCTFail("\(name): the state never held still for a screenshot")
    }

    /// A launch with `args` (and the appearance), after the one before ended.
    @MainActor private func relaunch(_ e: E2E, _ args: [String], appearance: String) {
        e.app.terminate()
        e.app.launchArguments = args + ["-XbinAppearance", appearance]
        e.launch()
    }

    /// Signed in, Home painted once from the network (the device keeps it:
    /// the next launches paint from it, under the mark).
    @MainActor private func signedIn(_ e: E2E) {
        e.app.launchArguments = []
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        XCTAssertTrue(e.app.buttons["All tiles"].waitForExistence(timeout: 30), "Home")
        let working = element(e, "refreshing-mark")
        XCTAssertTrue(e.until(60) { !working.exists }, "the first refresh ends")
    }

    /// The mark whatever it says (a retry turns a failed one into a working
    /// one for a moment): each opens Connection.
    @MainActor private func anyMark(_ e: E2E) -> XCUIElement {
        e.app.descendants(matching: .any)
            .matching(NSPredicate(format: "identifier == %@ OR identifier == %@ OR identifier == %@",
                                  "refreshing-mark", "failed-mark", "offline-mark")).firstMatch
    }

    /// Opens Connection from the mark (a tap on it) and lets the held step go.
    @MainActor private func releaseFromConnection(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let m = anyMark(e)
        XCTAssertTrue(m.waitForExistence(timeout: 10), "the mark", file: file, line: line)
        m.tap()
        let release = e.app.buttons.matching(identifier: "debug-release-step").firstMatch
        XCTAssertTrue(release.waitForExistence(timeout: 15), "Connection, with the debug release", file: file, line: line)
        release.tap()
        e.app.buttons.matching(identifier: "connection-done").firstMatch.tap()
    }

    /// Each step's word in Home's header, the step held there; Home stays
    /// live under "Loading the rest" (the tiles are in).
    @MainActor
    func test01EachStepsWord() async throws {
        let e = try E2E(self)
        signedIn(e)
        let steps: [(step: String, word: String)] = [("connect", "Connecting"), ("signIn", "Signing in"),
                                                     ("whoami", "Loading tiles"), ("agent", "Loading the rest")]
        for appearance in ["light", "dark"] {
            for (i, s) in steps.enumerated() {
                relaunch(e, ["-XbinHoldStep", s.step], appearance: appearance)
                e.goHome()
                let m = mark(e, "refreshing-mark") { $0.label("mark-title") != nil }
                XCTAssertEqual(m?.label("mark-title"), s.word, "\(s.step) held: the mark says \(s.word)")
                if s.step == "agent" {
                    let all = e.app.buttons["All tiles"]
                    XCTAssertTrue(all.exists && all.isEnabled && !all.frame.isEmpty, "Loading the rest: Home is live")
                }
                e.shot("status-\(appearance)-0\(i + 1)-\(s.step)")
                releaseFromConnection(e)
                XCTAssertTrue(e.until(60) { !self.element(e, "refreshing-mark").exists }, "the refresh ends once let go (\(s.step))")
            }
        }
        e.app.terminate()
    }

    /// After 5 s in a step its seconds stand beside it: their own element,
    /// right of the word, on its line.
    @MainActor
    func test02SecondsAfterFive() async throws {
        let e = try E2E(self)
        signedIn(e)
        for appearance in ["light", "dark"] {
            relaunch(e, ["-XbinHoldStep", "whoami"], appearance: appearance)
            e.goHome()
            let m = mark(e, "refreshing-mark", timeout: 30) { $0.label("mark-seconds") != nil }
            let secs = m?.label("mark-seconds") ?? ""
            XCTAssertNotNil(secs.range(of: #"^\d+ s$"#, options: .regularExpression), "the seconds: \(secs)")
            XCTAssertGreaterThanOrEqual(Int(secs.split(separator: " ").first ?? "") ?? 0, 5, "from 5 s on: \(secs)")
            if let t = m?.parts["mark-title"]?.frame, let s = m?.parts["mark-seconds"]?.frame {
                // (a Text's accessibility frame can span its line: the start is what is sure)
                XCTAssertGreaterThan(s.minX, t.minX + 20, "beside the word, after it: \(t) \(s)")
                XCTAssertLessThan(abs(s.midY - t.midY), 4, "on its line: \(t) \(s)")
            } else {
                XCTFail("the title and the seconds as elements of their own: \(m.map { Array($0.parts.keys) } ?? [])")
            }
            XCTAssertEqual(m?.label("mark-title"), "Loading tiles")
            e.shot("status-\(appearance)-05-seconds")
            releaseFromConnection(e)
            XCTAssertTrue(e.until(60) { !self.element(e, "refreshing-mark").exists }, "the refresh ends once let go")
        }
        e.app.terminate()
    }

    /// whoami fails: "Can't connect", the reason in the transport's words,
    /// when it tries again; Connection lists the failed step; let go, Try
    /// again loads, and the mark goes.
    @MainActor
    func test03FailedWhoamiSaysWhyAndWhen() async throws {
        let e = try E2E(self)
        signedIn(e)
        for appearance in ["light", "dark"] {
            relaunch(e, ["-XbinFailStep", "whoami"], appearance: appearance)
            e.goHome()
            let m = mark(e, "failed-mark") { $0.label("mark-retry") != nil }
            XCTAssertEqual(m?.label("mark-title"), "Can't connect")
            XCTAssertNil(m?.parts["mark-detail"], "the reason is not in the bar")
            XCTAssertTrue(m?.value("mark-title")?.contains("Could not connect to the server.") == true,
                          "VoiceOver hears the reason with the word: \(m?.value("mark-title") ?? "")")
            let retry = m?.label("mark-retry") ?? ""
            XCTAssertNotNil(retry.range(of: #"^trying again in \d+ s$"#, options: .regularExpression), "when: \(retry)")
            if let r = m?.parts["mark-retry"]?.frame, let t = m?.parts["mark-title"]?.frame {
                XCTAssertGreaterThan(r.minY, t.midY, "when it tries again, on the second line: \(t) \(r)")
            }
            // Home's own row has the reason whole, the transport's words
            let homeError = element(e, "home-error")
            XCTAssertTrue(e.until(10) { homeError.exists && homeError.label.contains("Could not connect to the server.") },
                          "Home's error row: \(words(homeError))")
            XCTAssertFalse(element(e, "offline-mark").exists, "not Offline: the phone has a network")
            shot(e, "status-\(appearance)-06-failed") { self.element(e, "failed-mark").exists }

            // the mark opens Connection: what it says now, and the failed step in the record
            anyMark(e).tap()
            let now = element(e, "connection-now")
            XCTAssertTrue(now.waitForExistence(timeout: 15), "Connection opens from the mark")
            // (the row is a container: what its parts say, in one snapshot)
            XCTAssertTrue(e.until(20) { self.allText(now).contains("Can't connect") }, "Connection says it: \(allText(now))")
            shot(e, "status-\(appearance)-07-connection-failed") { self.allText(now).contains("Can't connect") }
            let row = element(e, "refresh-step:whoami")
            scrollTo(e, row)
            XCTAssertTrue(e.until(20) { row.exists && ((try? row.snapshot())?.label ?? "").contains("Failed") },
                          "Connection's record: whoami failed (\(row.exists ? row.label : "no row"))")
            XCTAssertTrue(element(e, "refresh-step:connect").exists, "…after connect")
            XCTAssertFalse(element(e, "refresh-step:catalog").exists, "…and nothing after whoami")
            shot(e, "status-\(appearance)-08-connection-failed-steps") { ((try? row.snapshot())?.label ?? "").contains("Failed") }
            // again from the mark (the sheet at its top): let the failure go, Try again
            e.app.buttons.matching(identifier: "connection-done").firstMatch.tap()
            let again = anyMark(e)
            XCTAssertTrue(again.waitForExistence(timeout: 20), "the mark again")
            again.tap()
            let release = e.app.buttons.matching(identifier: "debug-release-step").firstMatch
            XCTAssertTrue(release.waitForExistence(timeout: 15), "the debug release")
            release.tap()
            e.app.buttons.matching(identifier: "connection-try-again").firstMatch.tap()
            let catalog = element(e, "refresh-step:catalog")
            XCTAssertTrue(e.until(60) {
                self.scrollTo(e, catalog, swipes: 1)
                return catalog.exists && !((try? catalog.snapshot())?.label ?? "").contains("Running")
            }, "Try again: the refresh goes on past whoami")
            e.app.buttons.matching(identifier: "connection-done").firstMatch.tap()
            XCTAssertTrue(e.until(60) { !self.element(e, "failed-mark").exists && !self.element(e, "refreshing-mark").exists },
                          "the mark goes once it loaded")
        }
        e.app.terminate()
    }

    /// Connection for this workspace (direct unless the run goes through the
    /// forwarder): the steps of the last refresh with their times, live
    /// updates connected, Try again, the diagnostics and their copy.
    @MainActor
    func test04ConnectionHasTheLastRefresh() async throws {
        let e = try E2E(self)
        signedIn(e)
        let mode = ProcessInfo.processInfo.environment["XBIN_E2E_TUNNEL_FORWARD"] == "1" ? "forward" : "direct"
        for appearance in ["light", "dark"] {
            relaunch(e, [], appearance: appearance)
            e.goHome()
            let working = element(e, "refreshing-mark")
            XCTAssertTrue(e.until(60) { !working.exists }, "the launch's refresh ends")
            openConnection(e)
            let live = element(e, "connection-live")
            XCTAssertTrue(e.until(20) { self.words(live).contains("Connected") }, "live updates connected: \(words(live))")
            XCTAssertTrue(element(e, "connection-try-again").exists, "Try again")
            e.shot("status-\(appearance)-09-connection-\(mode)")
            for step in ["connect", "signIn", "whoami", "catalog", "layout", "sessions", "agent", "tunnelUpgrade"] {
                let row = element(e, "refresh-step:\(step)")
                XCTAssertTrue(scrollTo(e, row), "the record's \(step)")
                if step == "whoami" {
                    let w = row.label
                    XCTAssertTrue(w.contains("Your account") && w.range(of: #"\d+(\.\d)? m?s"#, options: .regularExpression) != nil,
                                  "a step's name and its time: \(w)")
                }
                if step == "layout" { e.shot("status-\(appearance)-10-connection-\(mode)-steps") }
            }
            let copy = element(e, "connection-copy-diagnostics")
            XCTAssertTrue(scrollTo(e, copy, whole: false), "Copy diagnostics, for this workspace too")
            e.shot("status-\(appearance)-11-connection-\(mode)-log")
            e.app.terminate()
        }
    }

    /// Through the loopback forwarder (Debug's -XbinTunnelForward), held as
    /// it starts: "Connecting" and the transport's words under it; then
    /// Connection says what the tunnel does.
    @MainActor
    func test05TheTransportsWords() async throws {
        let e = try E2E(self)
        signedIn(e)
        for appearance in ["light", "dark"] {
            relaunch(e, ["-XbinTunnelForward", "YES", "-XbinHoldTunnel", "forwarder"], appearance: appearance)
            e.goHome()
            let m = mark(e, "refreshing-mark") { $0.label("mark-detail") != nil }
            XCTAssertEqual(m?.label("mark-title"), "Connecting")
            XCTAssertEqual(m?.label("mark-detail"), "starting the local forwarder")
            e.shot("status-\(appearance)-12-forwarder")
            releaseFromConnection(e)
            XCTAssertTrue(e.until(60) { !self.element(e, "refreshing-mark").exists }, "up, and loaded")
            openConnection(e)
            let t = element(e, "connection-transport")
            XCTAssertTrue(e.until(20) { self.words(t).contains("Up and answering") }, "the tunnel's line: \(words(t))")
            e.shot("status-\(appearance)-13-connection-forward")
            e.app.terminate()
        }
    }

    /// The bar's title keeps its room (D395): with the failed mark showing,
    /// the workspace's name on Home (of ordinary length) is drawn exactly as
    /// wide as with no mark, the mark after it with its word; a screen's
    /// name gives up at most the mark's least form (its lead and 14 pt) —
    /// and the mark is there, never gone.
    @MainActor
    func test06TheTitleKeepsItsRoom() async throws {
        let e = try E2E(self)
        try await e.server.seedScreens(name: Self.longScreen)
        signedIn(e)
        let header = element(e, "workspace-header")
        XCTAssertTrue(header.waitForExistence(timeout: 10), "Home's name")
        let home0 = header.frame
        e.openScreen()
        let title = element(e, "screen-title")
        XCTAssertTrue(title.waitForExistence(timeout: 20), "the screen's name in its bar")
        XCTAssertEqual(title.label, Self.longScreen)
        let screen0 = title.frame
        for appearance in ["light", "dark"] {
            relaunch(e, ["-XbinFailStep", "whoami"], appearance: appearance)
            e.goHome()
            let home = mark(e, "failed-mark") { $0.label("mark-title") == "Can't connect" }
            XCTAssertNotNil(home, "Home: the failed mark with its word (a name of ordinary length leaves room)")
            XCTAssertLessThan(abs(header.frame.width - home0.width), 0.5,
                              "the workspace's name drawn whole beside the failed mark: \(header.frame) vs \(home0)")
            if let f = home?.frame {
                XCTAssertGreaterThanOrEqual(f.minX, header.frame.maxX - 0.5, "the mark after the name: \(f) \(header.frame)")
                XCTAssertLessThanOrEqual(f.maxX, e.app.windows.firstMatch.frame.maxX, "the mark in the window")
            }
            shot(e, "status-\(appearance)-14-failed-home-title") { self.element(e, "failed-mark").exists }
            e.openScreen()
            XCTAssertTrue(title.waitForExistence(timeout: 20), "the screen's name in its bar")
            XCTAssertEqual(title.label, Self.longScreen)
            expectMarkBeside(e, title, at0: screen0, lead: 6, slack: 20, "the screen")
            shot(e, "status-\(appearance)-15-failed-screen-title") { self.element(e, "failed-mark").exists }
        }
        e.goHome() // the next class starts where a person would, not on this screen (it restores the panel)
        e.app.terminate()
    }

    /// Long titles never cost the mark (D395): Home with a long workspace
    /// title (its branding title, `PUT /branding`) says a held step's word —
    /// the title cut in the middle for it, still on screen; failed, it shows
    /// the glyph and the title gives up at most the glyph's room; a screen
    /// with a name of 20+ letters shows the glyph too.
    @MainActor
    func test07LongTitlesKeepTheMark() async throws {
        let e = try E2E(self)
        let server = e.server
        try await e.server.seedScreens(name: Self.longerScreen)
        _ = try await server.send("PUT", "/api/xbin/branding", json: ["title": Self.longTitle])
        addTeardownBlock { _ = try? await server.send("PUT", "/api/xbin/branding", json: ["title": ""]) } // the other classes see the host again
        signedIn(e)
        let header = element(e, "workspace-header")
        XCTAssertTrue(e.until(60) { header.exists && header.label == Self.longTitle }, "Home names the workspace by its title: \(words(header))")
        let home0 = header.frame
        e.openScreen()
        let title = element(e, "screen-title")
        XCTAssertTrue(title.waitForExistence(timeout: 20), "the screen's name in its bar")
        let screen0 = title.frame

        // a held step: its word, the title cut for it and still in the bar
        relaunch(e, ["-XbinHoldStep", "whoami"], appearance: "light")
        e.goHome()
        let working = mark(e, "refreshing-mark") { $0.label("mark-title") != nil }
        XCTAssertEqual(working?.label("mark-title"), "Loading tiles", "the step's word, never only the line, beside a long title")
        XCTAssertTrue(e.hittableInWindow(header) && header.label == Self.longTitle, "the title still on screen: \(header.frame)")
        if let f = working?.frame { XCTAssertGreaterThanOrEqual(f.minX, header.frame.maxX - 0.5, "the word after the title: \(f) \(header.frame)") }
        e.shot("status-light-16-long-title-working")
        releaseFromConnection(e)
        XCTAssertTrue(e.until(60) { !self.element(e, "refreshing-mark").exists }, "the refresh ends once let go")

        // failed: the glyph, the title gives up at most its room
        relaunch(e, ["-XbinFailStep", "whoami"], appearance: "light")
        e.goHome()
        let homeMark = expectMarkBeside(e, header, at0: home0, lead: 7, slack: 20, "Home with a long title")
        // a phone's bar: only the glyph is left beside the long title (an iPad's has room for the word)
        if !e.isPad { XCTAssertNotNil(homeMark?.parts["mark-least"], "Home with a long title, failed: the glyph") }
        shot(e, "status-light-17-long-title-failed") { self.element(e, "failed-mark").exists }
        e.openScreen()
        XCTAssertTrue(title.waitForExistence(timeout: 20), "the long screen name in its bar")
        let screenMark = expectMarkBeside(e, title, at0: screen0, lead: 6, slack: 20, "a screen with a long name")
        if !e.isPad { XCTAssertNotNil(screenMark?.parts["mark-least"], "a screen with a long name, failed: the glyph") }
        shot(e, "status-light-18-long-screen-failed") { self.element(e, "failed-mark").exists }
        e.goHome() // the next class starts where a person would, not on this screen (it restores the panel)
        e.app.terminate()
    }

    /// The failed mark beside `name` (a bar's title): there and hittable,
    /// after the name. In its least form (`mark-least`) it takes at most its
    /// lead and 14 pt — measured on its own frame, exactly — and the name is
    /// at most that much narrower than with no mark (`at0`), give or take
    /// `slack`: a name cut with "…" ends at a whole glyph, so it can be drawn
    /// narrower than it was offered (middle truncation: a glyph each side;
    /// seen 11 pt). In a larger form the name is whole.
    @MainActor @discardableResult
    private func expectMarkBeside(_ e: E2E, _ name: XCUIElement, at0: CGRect, lead: CGFloat, slack: CGFloat = 0.5,
                                  _ what: String, file: StaticString = #filePath, line: UInt = #line) -> Mark? {
        let failed = mark(e, "failed-mark")
        XCTAssertNotNil(failed, "\(what): the failed mark, never gone", file: file, line: line)
        XCTAssertTrue(e.until(10) { e.hittableInWindow(self.anyMark(e)) }, "\(what): the mark is hittable", file: file, line: line)
        let given = at0.width - name.frame.width
        XCTAssertGreaterThanOrEqual(given, -0.5, "\(what): the name no wider than with no mark", file: file, line: line)
        if let m = failed {
            XCTAssertGreaterThanOrEqual(m.frame.minX, name.frame.maxX - 0.5, "\(what): the mark after the name: \(m.frame) \(name.frame)",
                                        file: file, line: line)
            if m.parts["mark-least"] != nil {
                XCTAssertLessThanOrEqual(m.frame.width, lead + 14 + 0.5, "\(what): the least form takes its lead and 14 pt: \(m.frame)",
                                         file: file, line: line)
                XCTAssertLessThanOrEqual(given, lead + 14 + slack,
                                         "\(what): the name gives up at most the mark's least form: \(name.frame) vs \(at0)", file: file, line: line)
            } else {
                XCTAssertLessThanOrEqual(given, 0.5, "\(what): beside a larger form the name is whole: \(name.frame) vs \(at0)",
                                         file: file, line: line)
            }
        }
        return failed
    }

    /// A screen name about as long as a phone's bar holds beside its buttons.
    static let longScreen = "Team planning"
    /// …one of 20+ letters, and a workspace title as long as a host often is.
    static let longerScreen = "Quarterly planning board"
    static let longTitle = "Northwind logistics operations"

    /// Home → Settings → Connection.
    @MainActor private func openConnection(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let settings = e.app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), "Home's Settings", file: file, line: line)
        settings.tap()
        let row = e.app.buttons.matching(identifier: "settings-connection").firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 20), "Settings → Connection", file: file, line: line)
        row.tap()
        XCTAssertTrue(element(e, "connection-status").waitForExistence(timeout: 20), "Connection", file: file, line: line)
    }
}
