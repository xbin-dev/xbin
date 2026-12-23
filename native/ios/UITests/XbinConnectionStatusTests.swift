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
                // (the word's accessibility frame has some of the tap's room around it)
                XCTAssertGreaterThan(s.midX, t.maxX, "beside the word, not over it: \(t) \(s)")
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
                XCTAssertGreaterThanOrEqual(r.minX, t.maxX - 0.5, "when it tries again, after the word: \(t) \(r)")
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
            let m = mark(e, "refreshing-mark") { $0.label("mark-title") == "Connecting" }
            XCTAssertEqual(m?.value("mark-title"), "starting the local forwarder", "VoiceOver hears what the transport does; the bar has the word")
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

    /// The bar's title gives nothing up for the mark (D402): with a failed
    /// or a working mark showing, the workspace's name on Home and a
    /// screen's name stand where they stand with none — the same width, the
    /// same place across the bar — and the mark is under them, whole, in the
    /// window; a name of ordinary length and one too long for the bar alike.
    @MainActor
    func test06TheTitleKeepsItsRoom() async throws { try await titlesStand(screen: Self.longScreen, title: "", shots: 14) }

    @MainActor
    func test07LongTitlesKeepTheMark() async throws { try await titlesStand(screen: Self.longerScreen, title: Self.longTitle, shots: 16) }

    @MainActor
    private func titlesStand(screen: String, title: String, shots n: Int) async throws {
        let e = try E2E(self)
        let server = e.server
        try await server.seedScreens(name: screen)
        if !title.isEmpty {
            _ = try await server.send("PUT", "/api/xbin/branding", json: ["title": title])
            addTeardownBlock { _ = try? await server.send("PUT", "/api/xbin/branding", json: ["title": ""]) } // the other classes see the host again
        }
        signedIn(e)
        let header = element(e, "workspace-header"), name = element(e, "screen-title")
        XCTAssertTrue(e.until(60) { header.exists && (title.isEmpty || header.label == title) }, "Home names the workspace: \(words(header))")
        let home0 = header.frame
        e.openScreen()
        XCTAssertTrue(name.waitForExistence(timeout: 20), "the screen's name in its bar")
        XCTAssertEqual(name.label, screen)
        let screen0 = name.frame
        for (args, id, word) in [(["-XbinFailStep", "whoami"], "failed-mark", "Can't connect"),
                                 (["-XbinHoldStep", "whoami", "-XbinHoldSeconds", "600"], "refreshing-mark", "Loading tiles")] {
            relaunch(e, args, appearance: "light")
            e.goHome()
            expectMarkUnder(e, header, at0: home0, id, word, "Home")
            shot(e, "status-light-\(n)-home-\(id)") { self.element(e, id).exists }
            e.openScreen()
            XCTAssertTrue(name.waitForExistence(timeout: 20), "the screen's name in its bar")
            expectMarkUnder(e, name, at0: screen0, id, word, "a screen")
            shot(e, "status-light-\(n + 1)-screen-\(id)") { self.element(e, id).exists }
            e.goHome() // the next class starts where a person would, not on this screen (it restores the panel)
        }
        e.app.terminate()
    }

    /// The header stands still while a step runs, with the working line
    /// MOVING (`-XbinLiveMarks`: every other UI test freezes it, which is how
    /// a header that slid about for as long as a sign-in lasted passed them
    /// all, D402): the workspace's icon and name are the same pixels at the
    /// same place in every picture from before the seconds show until they
    /// have two digits. Pictures of the screen, not queries: XCUITest waits
    /// for an app to idle before a query, and this one doesn't.
    @MainActor
    func test08TheHeaderStandsStill() async throws {
        let e = try E2E(self)
        signedIn(e)
        relaunch(e, ["-XbinHoldStep", "signIn", "-XbinHoldSeconds", "600"], appearance: "dark")
        e.goHome()
        XCTAssertNotNil(mark(e, "refreshing-mark") { $0.label("mark-title") != nil })
        let name = element(e, "workspace-header").frame
        XCTAssertFalse(name.isEmpty, "the workspace's name")
        // the icon (22 pt and its gap) and the name
        let area = CGRect(x: name.minX - 30, y: name.midY - 11, width: name.width + 30, height: 22)
        e.app.terminate()
        e.app.launchArguments = ["-XbinHoldStep", "signIn", "-XbinHoldSeconds", "600", "-XbinLiveMarks", "YES", "-XbinAppearance", "dark"]
        e.launch()
        try await Task.sleep(nanoseconds: 2_000_000_000)
        var first: Data?
        var moved: [Int] = []
        for i in 0..<48 {
            let shot = XCUIScreen.main.screenshot().image
            let px = CGRect(x: area.minX * shot.scale, y: area.minY * shot.scale, width: area.width * shot.scale,
                            height: area.height * shot.scale).integral
            guard let cut = shot.cgImage?.cropping(to: px), let png = UIImage(cgImage: cut).pngData() else { // (the picture's pixels, whatever its file's)
                XCTFail("no picture \(i)")
                return
            }
            if i % 12 == 0 { e.shot("status-dark-19-live-\(i / 12)") }
            if first == nil { first = png } else if png != first { moved.append(i) }
            try await Task.sleep(nanoseconds: 230_000_000)
        }
        XCTAssertEqual(moved, [], "the icon and the name moved in these of 48 pictures")
        e.app.terminate()
    }

    /// The mark `id` under `name` (a bar's title), its word whole and in the
    /// window, the name as wide and as far across as with no mark (`at0`).
    @MainActor
    private func expectMarkUnder(_ e: E2E, _ name: XCUIElement, at0: CGRect, _ id: String, _ word: String, _ what: String,
                                 file: StaticString = #filePath, line: UInt = #line) {
        guard let m = mark(e, id, { $0.label("mark-title") == word }), let t = m.parts["mark-title"]?.frame else {
            XCTFail("\(what): the mark with its word, \(word)", file: file, line: line)
            return
        }
        // (a long name is wider before the agent's button is in the bar: never narrower, never further across)
        // (an iPad's bar has a long name in its middle until the agent's button comes, then on the left)
        let movesAside = e.isPad && name.label == Self.longTitle && id == "refreshing-mark"
        XCTAssertTrue(e.until(5) { (name.frame.minX < at0.minX + 1 || movesAside) && name.frame.width > at0.width - 0.5 },
                      "\(what): the name where it stands with no mark: \(name.frame) vs \(at0)", file: file, line: line)
        XCTAssertGreaterThan(t.midY, name.frame.maxY, "\(what): the mark under the name: \(t) \(name.frame)", file: file, line: line)
        let w = e.app.windows.firstMatch.frame
        XCTAssertTrue(m.frame.minX >= w.minX && m.frame.maxX <= w.maxX, "\(what): the mark in the window: \(m.frame)", file: file, line: line)
        XCTAssertTrue(e.until(10) { e.hittableInWindow(self.anyMark(e)) }, "\(what): the mark is hittable", file: file, line: line)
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
