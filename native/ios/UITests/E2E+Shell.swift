import Foundation
import XCTest

extension E2EServer {
    /// Runs `line` in a shell of this account's on `tile` that no tab shows
    /// (`/ws/term?…&purpose=signin`, as the app's and the web's Sign out
    /// do) and returns what it printed once the shell is gone: for a test's
    /// setup of the person's home (the fake agent's `~/.fakeacp/*.json`, a
    /// CLI's login) where no agent session can run it — one signed out.
    func shell(_ tile: String, _ line: String, timeout: TimeInterval = 60) async throws -> String {
        var c = try XCTUnwrap(URLComponents(string: address))
        c.scheme = c.scheme == "https" ? "wss" : "ws"
        c.path = "/ws/term"
        c.queryItems = [URLQueryItem(name: "cwd", value: tile), URLQueryItem(name: "gpu", value: "none"),
                        URLQueryItem(name: "api", value: "0"), URLQueryItem(name: "purpose", value: "signin")]
        var r = URLRequest(url: try XCTUnwrap(c.url))
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        let ws = URLSession.shared.webSocketTask(with: r)
        ws.resume()
        defer { ws.cancel(with: .goingAway, reason: nil) }
        var text = ""
        let deadline = Date().addingTimeInterval(timeout)
        while Date() < deadline {
            switch try await ws.receive() {
            case .string(let s):
                guard let o = try? JSONSerialization.jsonObject(with: Data(s.utf8)) as? [String: Any], let op = o["op"] as? String else { continue }
                if op == "session" { try await ws.send(.data(Data("\(line); exit\r".utf8))) }
                if op == "exit" { return text }
            case .data(let d):
                text += String(decoding: d, as: UTF8.self)
            @unknown default: break
            }
        }
        throw Failure(description: "the shell on \(tile) did not finish within \(Int(timeout)) s")
    }

    /// A person of the workspace's own (a plain user, a password of its own)
    /// for what another signed-in person may see: made by this (admin)
    /// account, removed by `removeUser`.
    func makeUser(_ prefix: String) async throws -> E2EServer {
        let n = Int.random(in: 100_000...999_999)
        let user = "\(prefix)\(n)", password = "e2e-\(prefix)-\(Int.random(in: 100_000...999_999))"
        _ = try await send("POST", "/api/xbin/users", json: ["id": user, "name": "E2E \(prefix)", "role": "user", "password": password])
        return E2EServer(url: url, user: user, password: password)
    }

    func removeUser(_ id: String) async {
        _ = try? await send("DELETE", "/api/xbin/users/\(id)")
    }

    /// One request's status and body, whatever the status (a refusal is what a gate check reads).
    func raw(_ method: String, _ path: String) async throws -> (status: Int, body: String) {
        var r = URLRequest(url: URL(string: address + path)!)
        r.httpMethod = method
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        r.timeoutInterval = 15
        let (data, response) = try await URLSession.shared.data(for: r)
        return ((response as? HTTPURLResponse)?.statusCode ?? 0, String(decoding: data, as: UTF8.self))
    }
}

@MainActor
extension E2E {
    /// The agent screen's composer (its text view, or a field).
    func agentComposer(timeout: TimeInterval = 30, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let composer = element("Message the agent", in: app.textViews)
        let field = element("Message the agent", in: app.textFields)
        guard let which = first(of: [composer, field], timeout: timeout) else {
            XCTFail("the agent's composer", file: file, line: line)
            return composer
        }
        return which == 0 ? composer : field
    }

    /// Types `text` into the agent's composer and sends it.
    func sendToAgent(_ text: String, file: StaticString = #filePath, line: UInt = #line) {
        let input = agentComposer(file: file, line: line)
        input.tap()
        input.typeText(text)
        tapAfterTyping(app.buttons["Send"])
    }

    /// Home → Settings → Coding agents (its rows shown). Launched again first: Home keeps the query findTile
    /// typed, and with a query it lists only the tiles that match — Settings, one of Home's own rows, isn't there
    /// (2026-12-17: the restore test's mgr-01b; m10).
    func openCodingAgents(file: StaticString = #filePath, line: UInt = #line) {
        app.terminate()
        launch()
        ensureWorkspace()
        goHome()
        let settings = app.buttons["Settings"]
        XCTAssertTrue(settings.waitForExistence(timeout: 30), "Home's Settings", file: file, line: line)
        settings.tap()
        let row = app.buttons.matching(identifier: "settings-coding-agents").firstMatch
        XCTAssertTrue(row.waitForExistence(timeout: 20), "Settings → Coding agents", file: file, line: line)
        row.tap()
        XCTAssertTrue(app.buttons.matching(identifier: "coding-agent:fake").firstMatch.waitForExistence(timeout: 30), "the coding agents' rows", file: file, line: line)
    }

    /// Turns a switch to `on`: a tap on the Toggle's own switch inside the row's element, which XCUITest
    /// scrolls into view first (where there is none, the row's tap and one at its knob's end, as
    /// XbinCodingAgentSettingsTests).
    /// A Form's switch brought into reach (its lower sections are made only as they scroll in, and a tap
    /// scrolls an element in only once it exists). False: not there.
    func revealSwitch(_ sw: XCUIElement) -> Bool {
        var n = 0
        while !sw.exists, n < 10 { app.swipeUp(velocity: .slow); n += 1 }
        return sw.exists
    }

    func setSwitch(_ sw: XCUIElement, _ on: Bool, file: StaticString = #filePath, line: UInt = #line) {
        let want = on ? "1" : "0"
        guard revealSwitch(sw), (sw.value as? String) != want else { return }
        // The knob itself, never a point guessed on the row: on an iPad's small Settings card the row stood half
        // under the card's bottom edge — XCUITest saw it in view (its top was), tapped its label's place (no
        // switch), and the tap at the row's middle landed on the dimmed window below and closed the card
        // (2026-12-18, XbinPlanUsageTests on iPad: row y 913-965, the card's edge near 934). A tap on the knob lands on
        // what shows of it (XCUITest scrolls it in where none does).
        let knob = sw.switches.firstMatch
        print("xbin-e2e switch \(sw.identifier): row \(sw.frame), knob \(knob.exists ? "\(knob.frame)" : "none")")
        if knob.exists {
            knob.tap()
        } else {
            sw.tap() // (scrolls it in; on its label's place it doesn't switch)
            if !until(3, { sw.exists && (sw.value as? String) == want }) { sw.coordinate(withNormalizedOffset: CGVector(dx: 0.85, dy: 0.5)).tap() }
        }
        if !until(10, { sw.exists && (sw.value as? String) == want }) { shot("switch-\(want)-failed") }
        XCTAssertTrue(sw.exists && (sw.value as? String) == want, "\(sw) is \(want)", file: file, line: line)
    }

    /// Back from the Settings page titled `title` (its own bar's first button).
    func back(from title: String, file: StaticString = #filePath, line: UInt = #line) {
        let b = app.navigationBars[title].buttons.firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 10) && b.isHittable, "\(title)'s Back", file: file, line: line)
        b.tap()
        XCTAssertTrue(until(10) { !self.app.navigationBars[title].exists }, "left \(title)", file: file, line: line)
    }
}

@MainActor
extension E2E {
    /// Home's search ended: findTile typed a path into it, and while Home
    /// has a query it lists only the tiles that match — its other rows,
    /// Settings among them, aren't there (2026-12-17: after a delete the
    /// query matched nothing and Home was empty). The query cleared and the
    /// keyboard put away.
    func endSearch() {
        let search = app.searchFields["Search tiles"]
        guard search.exists, let v = search.value as? String, !v.isEmpty, v != "Search tiles" else { return }
        search.tap()
        search.typeText(String(repeating: "\u{8}", count: v.count) + "\n")
    }
}

extension E2EServer {
    /// A tile made for the test, whose sessions mount this account's real
    /// home: an e2e workspace's tiles weren't always only the account's (its
    /// admin made them), so a session there gets the tile's fresh home until
    /// the person trusts its source (D255) — trusted here as the web's card
    /// answers (`shown` "signin+home"). Where a CLI's own login and a fake's
    /// `~/.fakeacp/*.json` land with the agent's home, and where Settings
    /// names a home login. `drop` untrusts and deletes it (a teardown's).
    func trustedTile(_ tag: String) async throws -> TrustedTile {
        let path = "apps/e2e\(tag)\(Int(Date().timeIntervalSince1970) % 100000)"
        _ = try await send("POST", "/api/xbin/create", json: ["path": path, "title": "E2E \(tag)"])
        let q = path.addingPercentEncoding(withAllowedCharacters: .alphanumerics) ?? path
        let home = try JSONSerialization.jsonObject(with: try await send("GET", "/api/xbin/agent/signins/home?tile=\(q)")) as? [String: Any]
        var trust = ""
        if let basis = ((home?["home"] as? [String: Any])?["trust"] as? [String: Any])?["basis"] as? String {
            let t = try JSONSerialization.jsonObject(with: try await send("POST", "/api/xbin/agent/signins/trust",
                                                                            json: ["tile": path, "basis": basis, "shown": "signin+home"])) as? [String: Any]
            trust = (t?["trust"] as? [String: Any])?["id"] as? String ?? ""
        }
        return TrustedTile(path: path, trust: trust)
    }

    /// The test's tile untrusted and deleted (its data wiped at once).
    func drop(_ t: TrustedTile) async {
        if !t.trust.isEmpty { _ = try? await send("DELETE", "/api/xbin/agent/signins/trust/\(t.trust)") }
        _ = try? await send("POST", "/api/xbin/tiles/delete", json: ["tile": t.path, "confirm": t.path, "wipe": "now", "confirmWipe": t.path])
    }
}

struct TrustedTile: Sendable {
    let path: String
    let trust: String
}
