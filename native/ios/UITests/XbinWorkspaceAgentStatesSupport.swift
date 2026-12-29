#if canImport(UIKit)
import UIKit
#endif
import XCTest

// What XbinWorkspaceAgentStatesTests needs of the e2e xbind and of the app:
// the workspace put in a state through its API, and the chrome driven in it.

// MARK: - The e2e account's workspace, put in a state

extension E2EServer {
    /// The e2e account's name, as the app's bars say it.
    var userName: String { "E2E Tester" }

    func wsState() async throws -> [String: Any] {
        (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/delegate/state")) as? [String: Any]) ?? [:]
    }

    /// Who gets an agent: "everyone" | "chosen" (the defaults' entry goes).
    func wsGive(who: String) async throws {
        _ = try await send("PUT", "/api/xbin/delegate/workspace", json: ["who": who])
    }

    /// The workspace's switch.
    func wsSwitch(on: Bool) async throws {
        _ = try await send("PUT", "/api/xbin/delegate/workspace", json: ["enabled": on])
    }

    private static let other = "e2e-ws-other"

    /// Another account is given an agent, and nobody else: the e2e admin
    /// administers it and has none of their own.
    func wsGiveOnlyAnother() async throws {
        _ = try? await send("POST", "/api/xbin/users", json: ["id": Self.other, "name": "Another Person"])
        try await wsGive(who: "chosen")
        _ = try await send("PUT", "/api/xbin/access", json: ["tile": Self.wsAgent, "kind": "user", "id": Self.other, "level": "read"])
    }

    /// That account and its entry, gone.
    func wsDropOther() async {
        _ = try? await send("PUT", "/api/xbin/access", json: ["tile": Self.wsAgent, "kind": "user", "id": Self.other, "level": ""])
        _ = try? await send("DELETE", "/api/xbin/users/\(Self.other)")
    }

    /// How many messages the session's conversation holds.
    func wsMessageCount(_ run: Int) async throws -> Int {
        (try await wsCall("GET", "/runs/\(run)/view")["messages"] as? [[String: Any]] ?? []).count
    }

    /// The turn a tile agent's session is on (0: it has taken no prompt).
    func wsSessionTurn(_ id: String) async throws -> Int {
        let rows = (try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/term/sessions?compact=1")) as? [[String: Any]]) ?? []
        return rows.first { ($0["id"] as? String) == id }?["turn"] as? Int ?? 0
    }

    /// The scripted model proposes two grants on apps/note (the admin opted
    /// in): Welcome as a reader, the Counter as a writer. The change set's
    /// id at xbind.
    func wsProposeGrants(_ run: Int) async throws -> String {
        try await wsSay(run, "Let apps/welcome and apps/counter use apps/note")
        let cards = try await wsCall("GET", "/ws/sessions/\(run)/cards")
        let list = (cards["requests"] as? [[String: Any]] ?? []).filter { ($0["kind"] as? String) == "changeset" && ($0["state"] as? String) == "proposed" }
        return try XCTUnwrap(list.compactMap { $0["ref"] as? String }.last { !$0.isEmpty }, "a proposed change set on the session's cards")
    }

    /// The grants other tiles hold on apps/note.
    func wsGrantsToNote() async throws -> [String] {
        let j = try JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/grants")) as? [String: Any]
        return (j?["grants"] as? [[String: Any]] ?? []).compactMap { g in
            guard (g["target"] as? String) == "apps/note", let from = g["from"] as? String, from.hasPrefix("apps/") else { return nil }
            return "\(from) as \(g["role"] as? String ?? "")"
        }
    }

    /// Every proposed set rejected, and the test's grants on apps/note gone.
    func wsCleanChangeSets() async {
        let sets = ((try? JSONSerialization.jsonObject(with: await send("GET", "/api/xbin/delegate/changesets"))) as? [String: Any])?["changesets"] as? [[String: Any]] ?? []
        for s in sets where (s["state"] as? String) == "proposed" {
            if let id = s["id"] as? String { _ = try? await send("POST", "/api/xbin/delegate/changesets/\(id)/reject", json: [:]) }
        }
        for (from, role) in [("apps/welcome", "reader"), ("apps/counter", "writer")] {
            _ = try? await send("DELETE", "/api/xbin/grants", json: ["from": from, "target": "apps/note", "role": role])
        }
    }
}

// MARK: - Driving the chrome in a state

extension XCUIElement {
    /// Whether the element says it is the selected one (a radio row).
    var wsSelected: Bool { isSelected }
}

extension E2E {
    /// A Debug build's `-XbinAgentDemo <state>` for this launch.
    func wsDemo(_ state: String) {
        app.launchArguments += ["-XbinAgentDemo", state]
    }

    /// A link handed to the running app, as a notification's tap does.
    func wsOpenLink(_ link: String) {
        XCUIDevice.shared.system.open(URL(string: link)!)
        let open = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Open"]
        if open.waitForExistence(timeout: 3) { open.tap() }
    }

    /// iOS asks "Open in xbin?" the first time a link is handed to the app
    /// on a fresh simulator — sometimes a few seconds after the link, over
    /// whatever the test is waiting on by then: Open, if it is up now. (Call
    /// it inside the wait for what the link should show.)
    func wsAcceptOpenPrompt() {
        let open = XCUIApplication(bundleIdentifier: "com.apple.springboard").buttons["Open"]
        if open.exists, open.isHittable { open.tap() }
    }

    /// Home's Needs you → the row `id` → its Review….
    func wsInbox(_ id: String, file: StaticString = #filePath, line: UInt = #line) {
        let needs = app.buttons["Needs you"]
        expect(needs, 60, "Home's Needs you row", file: file, line: line)
        XCTAssertTrue(wsHittable(needs), "Needs you can be tapped", file: file, line: line)
        needs.tap()
        let row = app.buttons.matching(identifier: id).firstMatch
        // (the list is lazy: at a large text size a row further down exists only once it is scrolled to)
        var swipes = 0
        while !row.waitForExistence(timeout: swipes == 0 ? 10 : 1), swipes < 10 {
            let from = app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.7))
            from.press(forDuration: 0.05, thenDragTo: app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.35)))
            swipes += 1
        }
        expect(row, 5, "the inbox's \(id)", file: file, line: line)
        wsScrollTo(row)
        row.tap()
    }

    /// Whether `element` sits at the bottom of the grant sheet in front: on a
    /// phone the sheet reaches the screen's bottom (the last quarter of the
    /// window); on an iPad it is a card centred in the window, so its bottom
    /// is as far from the window's as its top — the trusted bar's — is.
    func wsAtSheetBottom(_ element: XCUIElement) -> Bool {
        let window = app.windows.firstMatch.frame
        guard isPad else { return element.frame.midY > window.height * 0.75 }
        let bar = self.element("approval-bar").frame
        guard bar.height > 0 else { return false }
        let bottom = window.maxY - (bar.minY - window.minY)
        // (the bar's words sit a padding inside the card's top: the estimate is that much short)
        return element.frame.maxY < bottom + 40 && element.frame.maxY > bottom - 120
    }

    /// Scrolls the sheet in front until `element` can be tapped — on a grant
    /// sheet, wholly inside its scrolling band, not just its middle: a tick
    /// whose middle sat on the decision bar's top edge took a tap on the
    /// bar's padding, and nothing was ticked (a plan's line 4, an iPhone,
    /// 2026-12-01). One taller than the band: its middle well inside. The
    /// band is read once (the bars don't move as the sheet scrolls): a test
    /// that times its taps against the arming delay counts on a quick reveal.
    func wsScrollTo(_ element: XCUIElement, file: StaticString = #filePath, line: UInt = #line) {
        let sheet = self.element("approval-bar").exists
        let band = sheet ? wsSheetBand() : .null
        var tries = 0
        while element.exists, tries < 16 {
            var past = false // a drag runs on a little: one that went over the element is taken back
            if element.isHittable {
                guard sheet else { break }
                let f = element.frame, fits = f.height <= band.height
                if fits ? f.minY >= band.minY - 1 && f.maxY <= band.maxY + 1 : f.midY > band.minY + 20 && f.midY < band.maxY - 20 { break }
                // (gone up past it: the drags only go down — take it where it can be tapped)
                if fits ? f.minY < band.minY : f.midY <= band.minY + 20 { break }
            } else if sheet {
                let f = element.frame
                past = f.height > 0 && f.midY < band.minY + 20
            }
            let (low, high) = wsSheetDrag(sheet ? band : nil)
            if past {
                high.press(forDuration: 0.05, thenDragTo: low, withVelocity: .default, thenHoldForDuration: 0.1)
            } else {
                low.press(forDuration: 0.05, thenDragTo: high)
            }
            settled(element)
            tries += 1
        }
        if !(element.exists && element.isHittable) { print("xbin-e2e: \(element) not scrolled into reach:\n\(app.debugDescription)"); shot("fail-\(line)") }
        XCTAssertTrue(element.exists && element.isHittable, "\(element) can be scrolled into reach", file: file, line: line)
    }

    /// The scrolling band of the grant sheet in front: below its trusted
    /// bar, above its decision bar (its note, sign-in foot, Ask for
    /// changes…, Deny — the topmost there — less the bar's padding; decided,
    /// its results' bar). At the largest text size on an iPad it is a band in
    /// the middle of the window.
    func wsSheetBand() -> CGRect {
        let window = app.windows.firstMatch.frame
        // (the decision bar's parts, or — decided — the results' bar: Undo, Done, the closing line; one query)
        let ids = ["approval-note", "approval-signed-out", "approval-ask-changes", "approval-deny", "approval-done", "changeset-signin-foot",
                   "changeset-note", "changeset-ask-changes", "changeset-deny", "changeset-undo", "changeset-done", "changeset-closing",
                   "wider-note", "wider-deny", "danger-decline", "danger-others", "danger-stopped", "danger-band-bottom"]
        let either = NSPredicate(format: ids.map { "identifier == '\($0)'" }.joined(separator: " OR "))
        let tops = app.descendants(matching: .any).matching(either).allElementsBoundByIndex
            .map(\.frame).filter { $0.height > 0 && window.intersects($0) }.map(\.minY)
        let bar = element("approval-bar").frame
        // (at the accessibility sizes the bar's Not now is on a line of its own under its words: a drag down from there closes the sheet)
        let later = app.buttons.matching(identifier: "approval-later").firstMatch
        let top = bar.height > 0 ? max(bar.maxY, later.exists ? later.frame.maxY : 0) + 16 : window.minY + window.height * 0.25
        let bottom = tops.min().map { $0 - 28 } ?? window.minY + window.height * 0.9
        guard bottom - top >= 80 else {
            return CGRect(x: window.minX, y: window.minY + window.height * 0.25, width: window.width, height: window.height * 0.65)
        }
        return CGRect(x: bar.width > 0 ? bar.minX : window.minX, y: top, width: bar.width > 0 ? bar.width : window.width, height: bottom - top)
    }

    /// A short drag up inside `band` (nil: no grant sheet in front — Needs
    /// you's list, a card on an iPad whose middle is inside it — 55 % → 35 %
    /// of the window), never the sheet's grabber or a button. A drag from
    /// 55 % of the window started on an iPad's decision bar at the largest
    /// text size and scrolled nothing (2026-12-01).
    func wsSheetDrag(_ band: CGRect?) -> (XCUICoordinate, XCUICoordinate) {
        guard let band else {
            return (app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.55)), app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.35)))
        }
        let window = app.windows.firstMatch.frame
        let origin = app.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0))
        let from = band.maxY - 16, to = max(band.minY + 16, from - window.height * 0.2)
        return (origin.withOffset(CGVector(dx: band.midX, dy: from)), origin.withOffset(CGVector(dx: band.midX, dy: to)))
    }

    /// `element` is a whole touch target — at least 44 × 44 pt (Apple's
    /// minimum) — and wholly inside the window.
    func wsAssertWholeTarget(_ element: XCUIElement, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let f = element.frame, window = app.windows.firstMatch.frame
        XCTAssertGreaterThanOrEqual(f.width, 43.5, "\(what): \(f.width) pt wide", file: file, line: line)
        XCTAssertGreaterThanOrEqual(f.height, 43.5, "\(what): \(f.height) pt high", file: file, line: line)
        XCTAssertTrue(window.insetBy(dx: -0.5, dy: -0.5).contains(f), "\(what): \(f) inside the window \(window)", file: file, line: line)
    }

    /// `element`, an item of the panel's bar, is as large as the bar's other
    /// items — the workspace switcher's — and wholly inside the window. The
    /// system sizes bar items (36 pt in an iPhone Duo's vertical bar, its
    /// glass a 48 pt circle) and gives them their touch area: what the app
    /// can get wrong is an item drawn smaller, or pushed out of view.
    func wsAssertBarItem(_ element: XCUIElement, _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let f = element.frame, window = app.windows.firstMatch.frame
        // (the switcher in front: on an iPhone Duo a panel kept aside keeps its own in the tree)
        let peer = barItem("Workspaces") ?? app.buttons["Workspaces"]
        XCTAssertTrue(peer.exists, "\(what): the bar's workspace switcher", file: file, line: line)
        XCTAssertGreaterThanOrEqual(f.height, peer.frame.height - 0.5, "\(what): \(f) against the switcher's \(peer.frame)", file: file, line: line)
        // (a lone glyph — Back on the vertical bar — is narrower than high)
        XCTAssertGreaterThanOrEqual(f.width, 20, "\(what): \(f)", file: file, line: line)
        XCTAssertTrue(window.insetBy(dx: -0.5, dy: -0.5).contains(f), "\(what): \(f) inside the window \(window)", file: file, line: line)
    }

    /// Whether the panel's bar is the system's vertical bar (an iPhone Duo,
    /// D200): its items stacked down the side, the agent's button under the
    /// workspace switcher rather than beside it.
    var wsVerticalBar: Bool {
        let switcher = (barItem("Workspaces") ?? app.buttons["Workspaces"]).frame
        return switcher.height > 0 && wsButton.frame.minY >= switcher.maxY - 1
    }

    /// The identifiers among `ids` in the order the accessibility tree has
    /// their elements.
    func wsTreeOrder(of ids: [String]) -> [String] {
        guard let snapshot = try? app.snapshot() else { return [] }
        var out: [String] = []
        var stack: [any XCUIElementSnapshot] = [snapshot]
        while let s = stack.popLast() {
            if ids.contains(s.identifier), !out.contains(s.identifier) { out.append(s.identifier) }
            stack.append(contentsOf: s.children.reversed())
        }
        return out
    }
}
