import Foundation
#if canImport(UIKit)
import UIKit
#endif
import XCTest

// The UI tests' two halves: E2EServer talks to the xbind over HTTP (the
// e2e account's own session) to check what the app did; E2E drives the app.
// native/AGENTS.md → "Mac mini" has the recipe (mac-remote.sh e2e); the
// tests skip when XBIN_E2E_URL is unset, which is how the hosted CI builds
// them without an xbind to talk to.

/// The xbind under test, from the test runner's environment (xcodebuild
/// passes TEST_RUNNER_XBIN_E2E_URL / _USER / _PASSWORD as XBIN_E2E_*): its
/// address and an admin account, which the app signs in with through Log
/// in (there is no token login) and the checks use too.
struct E2EServer: Sendable {
    let url: URL
    let user: String
    let password: String
    private let sessionBox = SessionBox()

    /// The workspace address as the app's address field takes it.
    var address: String { url.absoluteString.hasSuffix("/") ? String(url.absoluteString.dropLast()) : url.absoluteString }

    static func fromEnvironment() -> E2EServer? {
        let env = ProcessInfo.processInfo.environment
        guard let raw = env["XBIN_E2E_URL"], !raw.isEmpty, let url = URL(string: raw),
              let user = env["XBIN_E2E_USER"], !user.isEmpty,
              let password = env["XBIN_E2E_PASSWORD"], !password.isEmpty else { return nil }
        return E2EServer(url: url, user: user, password: password)
    }

    struct Failure: Error, CustomStringConvertible {
        let description: String
    }

    struct Count: Decodable, Sendable {
        let count: Int
    }

    /// A row of GET /api/xbin/term/sessions (docs/protocol.md).
    struct Session: Decodable, Sendable {
        let id: String
        let cwd: String?
        let kind: String?
        let provider: String?
    }

    /// The checks' session: one POST /api/xbin/login per test process.
    final class SessionBox: @unchecked Sendable {
        private let lock = NSLock()
        private var token: String?
        var value: String? {
            get { lock.lock(); defer { lock.unlock() }; return token }
            set { lock.lock(); token = newValue; lock.unlock() }
        }
    }

    struct Login: Decodable, Sendable { let token: String }

    private func session() async throws -> String {
        if let t = sessionBox.value { return t }
        var r = URLRequest(url: URL(string: address + "/api/xbin/login")!)
        r.httpMethod = "POST"
        r.setValue("application/json", forHTTPHeaderField: "Content-Type")
        r.httpBody = try JSONSerialization.data(withJSONObject: ["username": user, "password": password])
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        guard (response as? HTTPURLResponse)?.statusCode == 200 else {
            throw Failure(description: "POST /api/xbin/login as \(user) → \((response as? HTTPURLResponse)?.statusCode ?? 0)")
        }
        let t = try JSONDecoder().decode(Login.self, from: data).token
        sessionBox.value = t
        return t
    }

    /// The checks' own session token, for what `send` can't carry (a
    /// WebSocket's upgrade: XbinWorkspaceAgentEndTests' terminals).
    func bearer() async throws -> String { try await session() }

    func send(_ method: String, _ path: String, json: [String: Any]? = nil, headers: [String: String] = [:]) async throws -> Data {
        var r = URLRequest(url: URL(string: address + path)!)
        r.httpMethod = method
        r.setValue("Bearer \(try await session())", forHTTPHeaderField: "Authorization")
        for (k, v) in headers { r.setValue(v, forHTTPHeaderField: k) }
        if let json {
            r.setValue("application/json", forHTTPHeaderField: "Content-Type")
            r.httpBody = try JSONSerialization.data(withJSONObject: json)
        }
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        guard (200..<300).contains(status) else {
            throw Failure(description: "\(method) \(path) → \(status): \(String(decoding: data.prefix(200), as: UTF8.self))")
        }
        return data
    }

    /// examples/counter-go's value (GET /api/apps/counter/count).
    func counter() async throws -> Int {
        try JSONDecoder().decode(Count.self, from: await send("GET", "/api/apps/counter/count")).count
    }

    /// A pref of the e2e account's `root` bucket — the web shell's, which
    /// the app reads (`layout`, `mobile-screens`); nil when unset.
    func pref(_ key: String) async throws -> Any? {
        var r = URLRequest(url: URL(string: address + "/api/xbin/prefs/\(key)")!)
        r.setValue("Bearer \(try await session())", forHTTPHeaderField: "Authorization")
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        let status = (response as? HTTPURLResponse)?.statusCode ?? 0
        if status == 404 { return nil }
        guard status == 200 else { throw Failure(description: "GET /api/xbin/prefs/\(key) → \(status)") }
        return try JSONSerialization.jsonObject(with: data)
    }

    /// The account's layout written as a seed: an informed write. xbind
    /// mends a layout save made without reading the layout (D363): it keeps
    /// a screen the workspace agent made that the save didn't see — so a
    /// seed written blind is not the state it says (XbinWorkspaceAgentScreensTests
    /// test02's "Desk" stayed through every later seed, and Home was not
    /// empty for XbinMobileScreensTests test01). Read first, then written,
    /// both with one writer id (`X-Prefs-Writer`), so the save has seen
    /// every line and stands as it is.
    func seedLayout(_ value: [String: Any]) async throws {
        let writer = ["X-Prefs-Writer": "e2e-seed"]
        _ = try? await send("GET", "/api/xbin/prefs/layout", headers: writer) // (none yet: 404, nothing to have seen)
        _ = try await send("PUT", "/api/xbin/prefs/layout", json: value, headers: writer)
    }

    func setPref(_ key: String, _ value: [String: Any]?) async throws {
        if let value {
            _ = try await send("PUT", "/api/xbin/prefs/\(key)", json: value)
        } else {
            _ = try? await send("DELETE", "/api/xbin/prefs/\(key)")
        }
    }

    /// The screen the screens tests start from (D348): a mobile screen of
    /// three tiles in the account's layout pref — beside the web screen it
    /// was copied from, as the app writes it (mode "mobile", parked, each
    /// card's place in `mobile`) — and no old phone arrangement.
    static let screenID = "e2escr1"
    static let screenName = "E2E screen"
    /// The web screen beside it (what "From a web screen…" offers).
    static let webScreenID = "e2eweb1"
    static let webScreenName = "E2E web"

    static func tile(_ path: String, _ x: Int, _ y: Int, _ card: (i: Int, span: Int, rows: Int)? = nil) -> [String: Any] {
        var t: [String: Any] = ["path": path, "x": x, "y": y, "w": 576, "h": 384]
        if let c = card { t["mobile"] = ["i": c.i, "span": c.span, "rows": c.rows] }
        return t
    }

    /// `folder`: also a personal sidebar folder, open, filing the counter
    /// and the screen — All tiles' tree then has a folder (D128). `name`:
    /// the mobile screen's (a long one for a crowded bar, D395).
    func seedScreens(folder: Bool = false, name: String = E2EServer.screenName) async throws {
        let folders: [Any] = folder ? [["id": "e2efold", "name": "E2E folder", "items": ["apps/counter", "#mobile:\(Self.screenID)"],
                                        "open": true]] : []
        let web: [String: Any] = ["id": Self.webScreenID, "name": Self.webScreenName,
                                  "tiles": [Self.tile("apps/welcome", 0, 0), Self.tile("apps/counter", 576, 0), Self.tile("apps/wide", 0, 384)]]
        let mobile: [String: Any] = ["id": Self.screenID, "name": name, "mode": "mobile", "parked": true,
                                     "arrange": ["mobile": ["v": 1]],
                                     "tiles": [Self.tile("apps/welcome", 0, 0, (0, 2, 2)), Self.tile("apps/counter", 576, 0, (1, 2, 3)),
                                               Self.tile("apps/wide", 0, 384, (2, 4, 2))]]
        try await seedLayout(["screens": [web, mobile], "active": Self.webScreenID, "side": ["folders": folders]])
        try await setPref("mobile-screens", nil)
    }

    /// The account as the update leaves it (D348): web screens only — one
    /// the old app had arranged for the phone (the `mobile-screens` pref,
    /// D125: the counter wide first, the welcome page hidden) — and no
    /// mobile screen.
    func seedWebScreensOnly() async throws {
        let web: [String: Any] = ["id": Self.webScreenID, "name": Self.webScreenName,
                                  "tiles": [Self.tile("apps/welcome", 0, 0), Self.tile("apps/counter", 576, 0), Self.tile("apps/wide", 0, 384)]]
        try await seedLayout(["screens": [web], "active": Self.webScreenID, "side": ["folders": []]])
        try await setPref("mobile-screens", ["v": 1, "screens": [Self.webScreenID: ["tiles": [["path": "apps/counter", "size": "wide"],
                                                                                              ["path": "apps/wide", "size": "small"]],
                                                                                    "hidden": ["apps/welcome"]]]])
    }

    /// A mobile screen's cards in the layout pref, in their order: path,
    /// columns, rows (0 for "auto").
    func mobileCards(_ screen: String) async throws -> [(path: String, span: Int, rows: Int)] {
        try await mobileScreens().first { $0["id"] as? String == screen }.map(Self.cards) ?? []
    }

    /// The layout pref's mobile screens, as stored.
    func mobileScreens() async throws -> [[String: Any]] {
        let l = try await pref("layout") as? [String: Any]
        return ((l?["screens"] as? [[String: Any]]) ?? []).filter { $0["mode"] as? String == "mobile" }
    }

    static func cards(_ screen: [String: Any]) -> [(path: String, span: Int, rows: Int)] {
        let tiles = (screen["tiles"] as? [[String: Any]]) ?? []
        return tiles.compactMap { t -> (Int, String, Int, Int)? in
            guard let p = t["path"] as? String, let m = t["mobile"] as? [String: Any], let i = m["i"] as? Int else { return nil }
            return (i, p, m["span"] as? Int ?? 0, m["rows"] as? Int ?? 0)
        }.sorted { $0.0 < $1.0 }.map { ($0.1, $0.2, $0.3) }
    }

    /// The components the account sees (GET /api/xbin/components).
    func components() async throws -> [String] {
        let list = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/components")) as? [[String: Any]] ?? []
        return list.compactMap { $0["path"] as? String }
    }

    /// The owner's live terminal and agent sessions on a tile.
    func sessions(cwd: String) async throws -> [Session] {
        let q = cwd.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? cwd
        return try JSONDecoder().decode([Session].self, from: await send("GET", "/api/xbin/term/sessions?cwd=\(q)"))
    }

    /// Ends a session of either kind (DELETE /api/xbin/term/sessions/<id>).
    func end(_ id: String) async {
        _ = try? await send("DELETE", "/api/xbin/term/sessions/\(id)")
    }

    struct Invited: Decodable, Sendable {
        let inviteUrl: String?
        let inviteLink: String?
    }

    /// A new account with an invite and no password (POST /api/xbin/users):
    /// its id and the invite link as the admin console shows it.
    func invite(name: String) async throws -> (id: String, link: String) {
        let id = "invitee-\(Int(Date().timeIntervalSince1970))-\(Int.random(in: 100...999))"
        let d = try JSONDecoder().decode(Invited.self, from: await send("POST", "/api/xbin/users", json: ["id": id, "name": name]))
        guard let link = d.inviteLink ?? d.inviteUrl.map({ address + $0 }) else {
            throw Failure(description: "POST /api/xbin/users: no invite link")
        }
        return (id, link)
    }

    struct User: Decodable, Sendable {
        let id: String
        let invitePending: Bool?
        let deviceCount: Int?
    }

    struct Users: Decodable, Sendable { let users: [User] }

    /// An account as the admin console sees it (GET /api/xbin/users).
    func account(_ id: String) async throws -> User? {
        try JSONDecoder().decode(Users.self, from: await send("GET", "/api/xbin/users")).users.first { $0.id == id }
    }
}

/// Drives the app. Every query is by what a person sees (labels, the
/// placeholder of a field), so the tests need nothing from the app's code.
@MainActor
final class E2E {
    let app: XCUIApplication
    let server: E2EServer
    private let test: XCTestCase

    init(_ test: XCTestCase) throws {
        guard let server = E2EServer.fromEnvironment() else {
            throw XCTSkip("XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
        }
        self.server = server
        self.test = test
        self.app = XCUIApplication()
    }

    /// Drives the app as another account of the e2e xbind (a test's own,
    /// signed in by ``signIn(shots:file:line:)`` in a fresh start).
    init(_ test: XCTestCase, as server: E2EServer) {
        self.server = server
        self.test = test
        self.app = XCUIApplication()
    }

    /// Every test runs with -XbinUITesting (Debug builds): the terminal's
    /// cursor doesn't blink, so the app idles and XCUITest's steps don't
    /// each wait 60 s for animations to end. With XBIN_E2E_TUNNEL_FORWARD=1
    /// (mac-remote.sh passes it) the app reaches the xbind through its
    /// loopback forwarder, as through an app tunnel (Debug's
    /// -XbinTunnelForward, D204): the whole suite then runs that way.
    func launch() {
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-XbinUITesting", "YES"]
        if ProcessInfo.processInfo.environment["XBIN_E2E_TUNNEL_FORWARD"] == "1" {
            app.launchArguments += ["-XbinTunnelForward", "YES"]
        }
        app.launch()
    }

    /// Launches as a fresh install would start (Debug builds'
    /// -XbinFreshStart: no workspace, the saved list untouched), in `appearance`
    /// (light or dark; nil = the simulator's).
    func launchFresh(appearance: String? = nil) {
        app.launchArguments += ["-XbinFreshStart", "YES"]
        if let appearance { app.launchArguments += ["-XbinAppearance", appearance] }
        launch()
    }

    // MARK: Screenshots

    /// A screenshot, kept in the result bundle and, when the run names one,
    /// written to E2E_DIR as <name>.png (mac-remote.sh pulls that back).
    func shot(_ name: String) {
        let screenshot = XCUIScreen.main.screenshot()
        let attachment = XCTAttachment(screenshot: screenshot)
        attachment.name = name
        attachment.lifetime = .keepAlways
        test.add(attachment)
        if let dir = ProcessInfo.processInfo.environment["E2E_DIR"], !dir.isEmpty {
            let file = URL(fileURLWithPath: dir).appendingPathComponent(name + ".png")
            try? screenshot.pngRepresentation.write(to: file)
        }
    }

    // MARK: Finding things

    /// Any element whose label, identifier or placeholder is `text`.
    func element(_ text: String, in query: XCUIElementQuery? = nil) -> XCUIElement {
        let predicate = NSPredicate(format: "label == %@ OR identifier == %@ OR placeholderValue == %@", text, text, text)
        return (query ?? app.descendants(matching: .any)).matching(predicate).firstMatch
    }

    /// Taps the Done of the sheet in front. On an iPhone Duo a sheet's bar
    /// minimizes as its list scrolls down and comes back when it scrolls the
    /// other way (D275): Done is not in the tree until then — a short drag
    /// back first.
    func tapSheetDone(file: StaticString = #filePath, line: UInt = #line) {
        let done = app.buttons["Done"]
        if !(done.exists && done.isHittable) {
            let w = app.windows.firstMatch
            w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.45))
                .press(forDuration: 0.05, thenDragTo: w.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.6)))
        }
        XCTAssertTrue(until(10) { done.exists && done.isHittable }, "the sheet's Done", file: file, line: line)
        done.tap()
    }

    /// Any element whose label contains `text`.
    func containing(_ text: String) -> XCUIElement {
        app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
    }

    /// The first of `elements` to exist within `timeout` seconds, or nil.
    func first(of elements: [XCUIElement], timeout: TimeInterval) -> Int? {
        let deadline = Date().addingTimeInterval(timeout)
        repeat {
            for (i, e) in elements.enumerated() where e.exists { return i }
            // waitForExistence polls without blocking the app.
            _ = elements[0].waitForExistence(timeout: 0.5)
        } while Date() < deadline
        return nil
    }

    /// `element` is in the window and can be tapped — never asked of one
    /// outside it (a panel kept aside: asking fails the test).
    func hittableInWindow(_ element: XCUIElement) -> Bool {
        guard element.exists else { return false }
        let f = element.frame, window = app.windows.firstMatch.frame
        return !f.isEmpty && window.intersects(f) && element.isHittable
    }

    /// The first element of `query` that can be tapped, within `timeout`
    /// seconds — a panel under the one in front keeps its elements in
    /// XCUITest's snapshot (not hittable), before the front panel's.
    func firstHittable(_ query: XCUIElementQuery, timeout: TimeInterval) -> XCUIElement? {
        var found: XCUIElement?
        _ = until(timeout) {
            for i in 0..<query.count {
                let el = query.element(boundBy: i)
                if el.exists, el.isHittable { found = el; return true }
            }
            return false
        }
        return found
    }

    /// Polls `condition` (an on-screen check) until it holds or `timeout`
    /// seconds pass; whether it held.
    func until(_ timeout: TimeInterval, _ condition: () -> Bool) -> Bool {
        let deadline = Date().addingTimeInterval(timeout)
        repeat {
            if condition() { return true }
            // waitForExistence polls without blocking the app.
            _ = app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 0.3)
        } while Date() < deadline
        return condition()
    }

    /// Waits (up to `timeout` s) until `element` holds still between two
    /// reads ~0.3 s apart: a drag's fling goes on after XCUITest's "idle",
    /// and a row judged mid-fling had moved under the sheet's edge by the
    /// time it was asked again (2026-12-01). Without the element yet, a
    /// moment for the fling to run out.
    func settled(_ element: XCUIElement, timeout: TimeInterval = 3) {
        guard element.exists else { _ = app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 0.6); return }
        var last = element.frame
        _ = until(timeout) {
            let now = element.exists ? element.frame : .null
            defer { last = now }
            return now == last
        }
    }

    // MARK: The terminal

    /// The key row's keys, by their accessibility labels (AccessorySlot).
    static let rowKeys = ["Escape", "Control, sticky", "Tab", "Left arrow", "Down arrow", "Up arrow", "Right arrow"]

    /// The software keyboard's frame while one is on screen — nil while it
    /// is hidden or still sliding in (its element exists then, off screen).
    /// Its element is the key plane (226 pt on an iPhone 18 Pro).
    func softKeyboard() -> CGRect? {
        let kb = app.keyboards.firstMatch
        guard kb.exists else { return nil }
        let f = kb.frame, window = app.windows.firstMatch.frame
        return f.height > 120 && f.minY < window.maxY - 120 && f.maxY <= window.maxY + 1 ? f : nil
    }

    /// Puts `text` at the end of `field` with ⌘V, pressed until it is there:
    /// what a test does before the key with ⌘ it is about, into a field.
    /// XCUITest plugs a keyboard in for the time of each `typeKey`. While
    /// the keyboard on the screen is up iOS gives such keys to SpringBoard
    /// (the simulator's log, backboardd: "KeyPress … keyboardFocus … pid")
    /// until the app has noticed one of the keyboards, which is about every
    /// second time: the app's `UIApplication.sendEvent` hears of none before,
    /// in up to five presses, and of every one after (93 of 93, 2026-12-25).
    /// Neither a tap on the field nor a longer press changes it. A letter
    /// doesn't do: it is typed another way, and always comes. `text` begins
    /// with a space or a new line (a text view puts a space of its own
    /// between two words).
    func plugInKeyboard(pasting text: String, into field: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        let want = (field.value as? String ?? "") + text
        let there = { field.value as? String == want }
        UIPasteboard.general.string = text
        let end = Date().addingTimeInterval(60)
        var presses = 0
        while !there(), Date() < end {
            app.typeKey("v", modifierFlags: .command)
            presses += 1
            _ = until(1.5, there)
        }
        print("xbin-e2e: the hardware keyboard's keys came at press \(presses)")
        XCTAssertEqual(field.value as? String, want, "the hardware keyboard's first key", file: file, line: line)
    }

    /// Taps `element` right after typing. XCUITest types with key presses:
    /// the software keyboard hides while typeText types and slides back
    /// 1–3.5 s later, moving what sits above it — the composer's Send, a
    /// form scrolled to its field. A tap resolved while it was away lands
    /// where the keyboard then is: on a key (test01's Connect and test05's
    /// Send, 2026-09-27; the simulator's log has each tap's point). So: wait
    /// (up to 12 s) until the keyboard is back and it and the element have
    /// stayed put for a second, scroll the element out from under it if it
    /// is covered, then tap; with no keyboard coming back, tap where the
    /// element is.
    func tapAfterTyping(_ element: XCUIElement) {
        var seen: (element: CGRect, keyboard: CGRect?)?
        var since = Date()
        let settled = until(12) {
            let now = (element: element.frame, keyboard: softKeyboard())
            guard let s = seen, s.element == now.element, s.keyboard == now.keyboard else {
                seen = now
                since = Date()
                return false
            }
            return now.keyboard != nil && Date().timeIntervalSince(since) >= 1
        }
        if !element.isHittable {
            app.swipeUp() // out from under the keyboard: a form or list scrolls it into view
            _ = until(5) { element.isHittable }
        }
        print("xbin-e2e: tap \(element.frame) after typing (settled \(settled)), keyboard \(softKeyboard().map { "\($0)" } ?? "none")")
        element.tap()
    }

    /// A key at `f` sits on the keyboard at `kb`: not overlapping it, and no
    /// further above it than the row's own height. The keyboard's element
    /// is its key plane, a little under the glass's top edge — a 46 pt row
    /// on the glass starts about 60 pt above it (iPhone 18 Pro, iOS 27.0).
    static func onTop(_ f: CGRect, of kb: CGRect) -> Bool { f.maxY <= kb.minY + 1 && f.minY >= kb.minY - 80 }

    /// The terminal's key row is on top of the software keyboard: every key
    /// of it on screen, hittable, just above the keyboard's top edge (not
    /// behind it, not floating away from it). It waits for the keyboard to
    /// come to rest first: it slides in, and XCUITest's typing can hide it
    /// for a moment. The frames go to the log.
    func keyRowAboveKeyboard(file: StaticString = #filePath, line: UInt = #line) {
        var seen = ""
        let ends = [Self.rowKeys[0], Self.rowKeys[Self.rowKeys.count - 1]]
        let above = until(20) {
            // (an iPad whose software keyboard was put away by its own Hide key keeps it minimized, the key row docked
            // at the bottom as with a hardware keyboard, for every later test in that simulator: XbinDuoBarTests no
            // longer uses that key)
            guard let kb = softKeyboard() else { seen = "no keyboard on screen"; return false }
            seen = "keyboard \(kb)"
            for label in ends {
                let f = app.buttons[label].frame
                seen += ", \(label) \(f)"
                if !Self.onTop(f, of: kb) { return false }
            }
            return true
        }
        print("xbin-e2e: key row: \(seen)")
        XCTAssertTrue(above, "the key row sits right above the keyboard: \(seen)", file: file, line: line)
        guard above, let kb = softKeyboard() else { return }
        for label in Self.rowKeys {
            let key = rowKey(label, keyboard: kb)
            XCTAssertTrue(key.exists && key.isHittable, "the key row's \(label)", file: file, line: line)
            let f = key.frame
            print("xbin-e2e: key \(label) \(f), keyboard \(kb)")
            XCTAssertTrue(Self.onTop(f, of: kb), "\(label) sits right above the keyboard: \(f), keyboard \(kb)", file: file, line: line)
        }
    }

    /// The key row's key labelled `label`, not the software keyboard's: an
    /// iPad's keyboard has a Tab of its own, labelled the same (2026-12-01).
    func rowKey(_ label: String, keyboard kb: CGRect) -> XCUIElement {
        let keys = app.buttons.matching(NSPredicate(format: "label == %@", label))
        return keys.allElementsBoundByIndex.first { $0.exists && !kb.intersects($0.frame) } ?? keys.firstMatch
    }

    /// Sends the app to the background: Home — or, where the simulator
    /// ignores that press, Settings opened in front of it. On a closed
    /// iPhone Duo the press left the app in front, its scene never left the
    /// foreground, and nothing a return to the app does happened
    /// (XbinOnboardingTests.test08's sign-in problem bar, 2026-12-01).
    func toBackground() {
        XCUIDevice.shared.press(.home)
        if until(3, { app.state != .runningForeground }) { return }
        XCUIApplication(bundleIdentifier: "com.apple.Preferences").activate()
        _ = until(10) { app.state != .runningForeground }
    }

    /// Taps through a system alert (Save Password?, a permission) if one is up.
    func dismissSystemAlerts() {
        let springboard = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        let alert = springboard.alerts.firstMatch
        guard alert.exists else { return }
        for title in ["Not Now", "Don’t Allow", "Don't Allow", "OK", "Allow"] {
            let button = alert.buttons[title]
            if button.exists {
                button.tap()
                return
            }
        }
    }

    // MARK: The workspace

    /// The app shows a workspace: when it has none (a fresh simulator), signs
    /// in to the xbind under test as a person does — Log in → Enter workspace
    /// address → the password — which enrolls this device too.
    func ensureWorkspace(file: StaticString = #filePath, line: UInt = #line) {
        let workspaces = app.buttons["Workspaces"]
        let login = app.buttons["Log in"]
        guard let seen = first(of: [workspaces, login], timeout: 30) else {
            shot("00-no-start-screen")
            XCTFail("neither a workspace nor the Welcome after launch", file: file, line: line)
            return
        }
        if seen == 0 { return }
        signIn(file: file, line: line)
    }

    /// From the Welcome: Log in → Enter workspace address → Continue →
    /// the account's name and password → the workspace opens.
    func signIn(shots prefix: String? = nil, file: StaticString = #filePath, line: UInt = #line) {
        app.buttons["Log in"].tap()
        enterAddress(server.address, file: file, line: line)
        let user = element("Username", in: app.textFields)
        guard user.waitForExistence(timeout: 30) else {
            shot("01-sign-in-no-form")
            XCTFail("the password form after the address (the page's error is in the screenshot)", file: file, line: line)
            return
        }
        if let prefix { shot(prefix + "-methods") }
        fill(user, server.user)
        let password = element("Password", in: app.secureTextFields)
        password.tap()
        password.typeText(server.password + "\n")
        dismissSystemAlerts()
        if !app.buttons["Workspaces"].waitForExistence(timeout: 60) {
            shot("01-sign-in-failed")
            XCTFail("the workspace did not open after signing in (the page's error is in the screenshot)", file: file, line: line)
            return
        }
        dismissSavePassword()
    }

    /// Opens the workspace switcher (the bar's Workspaces) until `shown`
    /// appears. Right after signing in the button can be there but not
    /// hittable — the Save Password sheet still sliding away, or a second
    /// match off screen — and a tap then lands nowhere (XCUITest: "hit
    /// point {-1, -1}"; test09 failed so in two full runs): tap a hittable
    /// one, and again if the switcher didn't open.
    @discardableResult
    func openSwitcher(showing shown: XCUIElement, file: StaticString = #filePath, line: UInt = #line) -> Bool {
        let buttons = app.buttons.matching(NSPredicate(format: "label == %@", "Workspaces"))
        for attempt in 0..<4 {
            var hittable: XCUIElement?
            _ = until(10) {
                for i in 0..<buttons.count {
                    let b = buttons.element(boundBy: i)
                    if b.exists, b.isHittable { hittable = b; return true }
                }
                return false
            }
            guard let b = hittable else { continue }
            b.tap()
            if shown.waitForExistence(timeout: 5) { return true }
            print("xbin-e2e: the switcher didn't open (attempt \(attempt + 1)), tapping Workspaces again")
        }
        XCTFail("the switcher opens (showing \(shown))", file: file, line: line)
        return false
    }

    /// Relaunches as a fresh start, which forgets the workspaces the last
    /// fresh start added — device revoked, key, session and web data
    /// deleted (Debug builds, AppModel.forget(freshLeftovers:)) — waits until
    /// it has, and quits: a test that added workspaces leaves none behind.
    static func forgetFreshWorkspaces() {
        let app = XCUIApplication()
        app.launchArguments += ["-AppleLanguages", "(en)", "-AppleLocale", "en_US", "-XbinUITesting", "YES", "-XbinFreshStart", "YES"]
        app.launch()
        _ = app.buttons["Log in"].waitForExistence(timeout: 30)
        let cleaning = app.descendants(matching: .any).matching(identifier: "xbin-fresh-cleanup").firstMatch
        if !cleaning.waitForNonExistence(timeout: 45) { print("xbin-e2e: the fresh start is still forgetting workspaces after 45 s") }
        app.terminate()
    }

    /// iOS offers to keep a password just typed in its Passwords app ("Save
    /// Password?", over the workspace): Not Now.
    func dismissSavePassword() {
        let inApp = app.buttons["Not Now"]
        let onBoard = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Not Now"]
        guard let i = first(of: [inApp, onBoard], timeout: 8) else { return }
        (i == 0 ? inApp : onBoard).tap()
    }

    /// Types `text` into a plain text field and checks it landed: the first
    /// typing on a freshly erased simulator sometimes goes nowhere (seen in
    /// the username field on a full run's first sign-in), so it clears what
    /// is there and types once more.
    func fill(_ field: XCUIElement, _ text: String) {
        for _ in 0..<3 {
            field.tap()
            field.typeText(text)
            let now = field.value as? String ?? ""
            if now == text { return }
            field.tap()
            field.typeText(String(repeating: "\u{8}", count: now.count + 2))
        }
    }

    /// On Log in: Enter workspace address → `address` → Continue.
    func enterAddress(_ address: String, file: StaticString = #filePath, line: UInt = #line) {
        let enter = app.buttons["Enter workspace address"]
        XCTAssertTrue(enter.waitForExistence(timeout: 10), "Log in's Enter workspace address", file: file, line: line)
        enter.tap()
        let field = element("Workspace address", in: app.textFields)
        XCTAssertTrue(field.waitForExistence(timeout: 10), "the address field", file: file, line: line)
        field.tap()
        field.typeText(address + "\n")
    }

    // MARK: Panels (Home → screen → tile)

    /// The bar's way back: ‹ the screen's name (on a tile), ▦ Home (on a screen).
    var backButton: XCUIElement { app.buttons.matching(identifier: "panel-back").firstMatch }
    var homeButton: XCUIElement { app.buttons.matching(identifier: "panel-home").firstMatch }

    /// Back to Home by the bar's buttons, from wherever the window is.
    func goHome() {
        for _ in 0..<4 {
            if backButton.exists, backButton.isHittable { backButton.tap() }
            else if homeButton.exists, homeButton.isHittable { homeButton.tap() }
            else { return }
            _ = app.otherElements["xbin-e2e-never"].waitForExistence(timeout: 0.6) // the slide
        }
    }

    /// A screen's row on Home.
    func screenRow(_ id: String = E2EServer.screenID) -> XCUIElement {
        app.buttons.matching(identifier: "screen:\(id)").firstMatch
    }

    /// A tile's card on a screen.
    func card(_ path: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: "card:\(path)").firstMatch
    }

    /// A card's title bar (D348): the tile's name; a tap opens the tile.
    func cardBar(_ path: String) -> XCUIElement {
        app.descendants(matching: .any).matching(identifier: "card-bar:\(path)").firstMatch
    }

    /// Opens a screen from Home.
    func openScreen(_ id: String = E2EServer.screenID, file: StaticString = #filePath, line: UInt = #line) {
        goHome()
        let row = screenRow(id)
        XCTAssertTrue(row.waitForExistence(timeout: 30), "Home lists screen \(id)", file: file, line: line)
        row.tap()
        // The first launch's notification permission can come up as the row is tapped: XCUITest's interruption
        // handler answers it, and the tap then goes to hit point {-1, -1} — nothing opened (a closed Duo, the run's
        // first test, 2026-12-01). Home's row still in front a moment later: tap it again.
        if !until(3, { !hittableInWindow(row) }) {
            dismissSystemAlerts()
            if hittableInWindow(row) { row.tap() }
        }
    }

    /// An edge swipe: from the left edge (back) or the right (forward),
    /// `fraction` of the width across, at `speed` points a second, held a
    /// moment before the finger lifts — a slow short one is a peek.
    func edgeSwipe(fromLeft: Bool, fraction: CGFloat, speed: CGFloat = 900) {
        let y: CGFloat = 0.55
        let start = app.coordinate(withNormalizedOffset: CGVector(dx: fromLeft ? 0 : 1, dy: y))
            .withOffset(CGVector(dx: fromLeft ? 2 : -2, dy: 0))
        let end = app.coordinate(withNormalizedOffset: CGVector(dx: fromLeft ? fraction : 1 - fraction, dy: y))
        start.press(forDuration: 0.05, thenDragTo: end, withVelocity: XCUIGestureVelocity(speed), thenHoldForDuration: 0.2)
    }

    // MARK: Tiles

    /// Search's row for a tile: a button whose label holds its path (a
    /// row shows the name only; the path is in its accessibility label).
    func tileRow(_ path: String) -> XCUIElement {
        app.buttons.matching(NSPredicate(format: "label CONTAINS %@", path)).firstMatch
    }

    /// Finds a tile by Home's search (the field at the bottom).
    func findTile(_ path: String, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        goHome()
        let row = tileRow(path)
        let search = app.searchFields["Search tiles"]
        // An iPhone Duo's vertical bar folds the search into a button at its
        // foot (2026-11-16): the field shows once it is tapped.
        if !search.waitForExistence(timeout: 10) {
            let button = app.buttons.matching(NSPredicate(format: "label == %@ OR identifier == %@", "Search", "Search")).firstMatch
            if button.exists, button.isHittable {
                button.tap()
                _ = search.waitForExistence(timeout: 10)
            }
        }
        if search.exists {
            // Right after a first sign-in iOS's Save Password sheet may still
            // be sliding away over Home: the field is there but a tap on it
            // lands nowhere ("hit point {-1, -1}") and the typing then has no
            // focus (test03 on a freshly erased simulator, 2026-11-15).
            _ = until(10) { search.isHittable }
            search.tap()
            // Home keeps its last search: clear it first.
            if let now = search.value as? String, !now.isEmpty, now != "Search tiles" {
                search.typeText(String(repeating: "\u{8}", count: now.count))
            }
            search.typeText(path)
        }
        XCTAssertTrue(row.waitForExistence(timeout: 15), "search lists \(path)", file: file, line: line)
        return row
    }

    func openTile(_ path: String, file: StaticString = #filePath, line: UInt = #line) {
        findTile(path, file: file, line: line).tap()
    }

    /// A new session on a tile from its long press: New session… opens
    /// the tile's sessions screen on its launcher (D132), whose box for
    /// `kind` starts it — "Terminal" (Bash) or "Agent" (the fake agent,
    /// the provider the e2e xbind scripts). `shot` names a screenshot of
    /// the menu. The tile screen's ⋯ menu (its New session…) when the long
    /// press shows none.
    func newSession(_ path: String, _ kind: String, shot name: String? = nil,
                    file: StaticString = #filePath, line: UInt = #line) {
        openLauncher(path, shot: name, file: file, line: line)
        let box = launcherBox(kind)
        XCTAssertTrue(box.waitForExistence(timeout: 30), "the launcher's \(kind) box", file: file, line: line)
        box.tap()
    }

    /// The launcher's box for "Terminal" (Bash) or "Agent" (the fake agent).
    func launcherBox(_ kind: String) -> XCUIElement {
        app.buttons.matching(identifier: kind == "Agent" ? "launch:agent:fake" : "launch:shell").firstMatch
    }

    /// The tile's sessions screen on its launcher: long press → New
    /// session…, else the tile's ⋯ menu → New session….
    func openLauncher(_ path: String, shot name: String? = nil, file: StaticString = #filePath, line: UInt = #line) {
        let row = findTile(path, file: file, line: line)
        row.press(forDuration: 1.2)
        let menu = app.buttons["New session…"]
        if menu.waitForExistence(timeout: 5) {
            if let name { shot(name) }
            menu.tap()
            return
        }
        // Fallback: close whatever the press opened (a tap by the status
        // bar), open the tile, then its ⋯ menu.
        app.coordinate(withNormalizedOffset: CGVector(dx: 0.05, dy: 0.02)).tap()
        openTile(path, file: file, line: line)
        let more = element("More", in: app.buttons)
        XCTAssertTrue(more.waitForExistence(timeout: 20), "the tile's ⋯ menu", file: file, line: line)
        more.tap()
        let item = app.buttons["New session…"]
        XCTAssertTrue(item.waitForExistence(timeout: 5), "New session… in the tile's menu", file: file, line: line)
        item.tap()
    }

    /// The sessions screen's tabs (their labels: "Bash, terminal", …).
    var sessionTabs: XCUIElementQuery { app.buttons.matching(identifier: "session-tab") }

    // MARK: Waiting on the server

    /// Polls `condition` (a server check) until it holds or `timeout` passes.
    func eventually(_ what: String, timeout: TimeInterval, file: StaticString = #filePath, line: UInt = #line,
                    _ condition: () async throws -> Bool) async {
        let deadline = Date().addingTimeInterval(timeout)
        var last: (any Error)?
        while Date() < deadline {
            do {
                if try await condition() { return }
            } catch {
                last = error
            }
            try? await Task.sleep(nanoseconds: 500_000_000)
        }
        XCTFail("\(what): not within \(Int(timeout)) s\(last.map { " (\($0))" } ?? "")", file: file, line: line)
    }
}
