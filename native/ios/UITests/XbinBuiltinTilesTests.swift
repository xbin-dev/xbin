#if canImport(ObjectiveC)
import ObjectiveC
#endif
import XCTest

/// The builtin tiles' own views in the app, each opened and used for what a
/// person opens it for. The class imports them into the e2e xbind and binds
/// what they need there (llm-gw, seeded with the scripted model).
///
/// What can't happen on that xbind (no isolation, no network, no storage) is
/// held elsewhere, in the tiles' Go tests and hack/tile-views.test.mjs: a
/// destination that asks (egress-approver: no tile's traffic goes through
/// it), a backup (s3-archiver: no bucket), a certificate (traefik), a
/// terminal onto a sandbox (sandbox-terminal: no manager; the page it is in is
/// the UI harness's sandboxTerminal pass).
final class XbinBuiltinTilesTests: XCTestCase {
    nonisolated(unsafe) private static var ready = false

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The tiles, imported once: a 409 says one is there from a run before.
    private static func imported(_ server: E2EServer) async {
        guard !ready else { return }
        for name in ["chat", "prometheus-viewer", "webhooks", "egress-approver", "s3-archiver", "sandbox-terminal", "traefik"] {
            _ = try? await server.send("POST", "/api/xbin/builtins/import", json: ["name": name])
        }
        for (tile, slot) in [("apps/chat", "llm"), ("apps/prometheus-viewer", "sources")] {
            _ = try? await server.send("POST", "/api/xbin/bindings", json: ["component": tile, "slot": slot, "providers": ["apps/llm-gw"]])
        }
        ready = true
    }

    @MainActor
    private func open(_ tile: String, _ hash: String = "") async throws -> E2E {
        let e = try E2E(self)
        await Self.imported(e.server)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/\(tile)\(hash)")!)
        return e
    }

    @MainActor
    private func button(_ e: E2E, _ label: String) -> XCUIElement { e.app.buttons[label].firstMatch }

    @MainActor
    private func row(_ e: E2E, _ words: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", words)).firstMatch
    }

    /// Asked, answered, and there again a step back.
    @MainActor
    func test01Chat() async throws {
        let e = try await open("chat", "#new")
        let box = e.app.textViews.firstMatch
        XCTAssertTrue(box.waitForExistence(timeout: 90), "the box")
        XCTAssertTrue(e.until(30) { box.isEnabled && e.containing("fake").exists }, "a model to ask")
        e.shot("tile-chat-01-new")
        box.tap()
        box.typeText("hello from the phone")
        button(e, "Send").tap()
        XCTAssertTrue(e.containing("Hello from the fake model").waitForExistence(timeout: 60), "the answer")
        XCTAssertTrue(button(e, "Copy").waitForExistence(timeout: 20), "its glyphs, once it is done")
        e.shot("tile-chat-02-answer")
        if !e.isPad { button(e, "Chats").tap() } // (an iPad has the list beside the chat)
        XCTAssertTrue(row(e, "hello from the phone").waitForExistence(timeout: 15), "the chat, kept")
        // (first seen by going back to it: the bar was small over it, and the list had no name)
        let name = e.app.navigationBars.staticTexts["Chats"].firstMatch
        XCTAssertTrue(e.until(10) { name.exists && name.isHittable }, "the list's large title")
        e.shot("tile-chat-03-chats")
    }

    /// The gateway: what was used, the providers, a model found by its name.
    @MainActor
    func test02Gateway() async throws {
        let e = try await open("llm-gw")
        XCTAssertTrue(e.containing("Providers").waitForExistence(timeout: 90))
        XCTAssertTrue(e.until(30) { row(e, "Models").exists })
        e.shot("tile-llm-gw-01-home")
        let models = row(e, "Models")
        for _ in 0..<5 where !e.hittableInWindow(models) { e.app.swipeUp() }
        models.tap()
        // (by its name: Home's own field stays in the tree under the tile, and comes first)
        let search = e.element("Search models", in: e.app.searchFields)
        XCTAssertTrue(search.waitForExistence(timeout: 15))
        search.tap()
        search.typeText("fake-chat")
        XCTAssertTrue(row(e, "fake-chat").waitForExistence(timeout: 15), "found")
        e.shot("tile-llm-gw-02-models")
    }

    /// The gateway's metrics by their readable names; one kept, and its graph
    /// read with a finger.
    @MainActor
    func test03Metrics() async throws {
        let e = try await open("prometheus-viewer")
        let requests = row(e, "Active requests")
        XCTAssertTrue(requests.waitForExistence(timeout: 90), "a metric by its name")
        e.shot("tile-metrics-01-list")
        for _ in 0..<5 where !e.hittableInWindow(requests) { e.app.swipeUp() }
        requests.tap()
        let keep = button(e, "Keep on top")
        XCTAssertTrue(keep.waitForExistence(timeout: 15))
        keep.tap()
        XCTAssertTrue(button(e, "Don't keep").waitForExistence(timeout: 10), "kept")
        // a line needs two scrapes, 3 s apart; then a finger held on it
        let w = e.app.windows.firstMatch
        let reading = e.app.descendants(matching: .any).matching(identifier: "chart-reading").firstMatch
        XCTAssertTrue(e.until(40) {
            w.coordinate(withNormalizedOffset: CGVector(dx: 0.55, dy: 0.42)).press(forDuration: 0.6)
            return reading.exists
        }, "held, the graph says its value")
        e.shot("tile-metrics-02-reading")
        // (an iPad has the list beside it; a bar's first button is the app's there: Workspaces)
        if !e.isPad { e.tapNavBack(listShows: e.containing("Kept"), "back to the list") }
        XCTAssertTrue(e.until(15) { e.hittableInWindow(e.containing("Kept")) }, "on top of the list")
        e.shot("tile-metrics-03-kept")
    }

    /// An endpoint made, its secret shown once, a test sent; what was sent is
    /// kept only once someone switches that on.
    @MainActor
    func test04Webhooks() async throws {
        let e = try await open("webhooks", "#new")
        let name = e.element("Name", in: e.app.textFields)
        XCTAssertTrue(name.waitForExistence(timeout: 120), "the sheet (its backend built the first time)")
        // (a run before may have switched it on: off, as a tile comes)
        _ = try await e.server.send("PUT", "/api/apps/webhooks/config", json: ["keep": false])
        let called = "ui\(Int(Date().timeIntervalSince1970) % 100_000)"
        e.fill(name, called)
        button(e, "Create").tap()
        XCTAssertTrue(e.containing("Shown this once").waitForExistence(timeout: 30), "the secret")
        e.shot("tile-webhooks-01-secret")
        e.app.buttons.matching(NSPredicate(format: "label == %@ OR label == %@", "Copy address", "Copy secret")).firstMatch.tap()
        XCTAssertTrue(button(e, "Copied").waitForExistence(timeout: 10))
        e.tapSheetDone()
        let came = try sendATest(e)
        e.shot("tile-webhooks-02-endpoint")
        came.tap()
        let keep = button(e, "Keep what comes in")
        XCTAssertTrue(keep.waitForExistence(timeout: 20), "nothing is kept as it comes")
        XCTAssertTrue(e.containing("Not kept").exists)
        XCTAssertFalse(e.containing("A test of \(called)").exists, "not a word of what was sent")
        e.shot("tile-webhooks-03-not-kept")
        keep.tap()
        XCTAssertTrue(e.until(20) { !keep.exists }, "switched on")
        // to the endpoint again: Back, or on an iPad its row in the list beside it
        if e.isPad {
            e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", called)).firstMatch.tap()
        } else {
            e.tapNavBack(listShows: button(e, "Send a test"), "back to the endpoint")
        }
        try sendATest(e).tap()
        XCTAssertTrue(e.containing("A test of \(called)").waitForExistence(timeout: 20), "what was sent")
        XCTAssertTrue(button(e, "Send again").waitForExistence(timeout: 10))
        e.shot("tile-webhooks-04-delivery")
    }

    /// Send a test on an endpoint's own screen → the newest of its deliveries.
    @MainActor
    private func sendATest(_ e: E2E) throws -> XCUIElement {
        let test = button(e, "Send a test")
        XCTAssertTrue(test.waitForExistence(timeout: 15), "the endpoint's own screen")
        for _ in 0..<4 where !e.hittableInWindow(test) { e.app.swipeUp() }
        let before = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Not delivered")).count
        test.tap()
        let sent = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Not delivered"))
        XCTAssertTrue(e.until(30) { sent.count > before }, "no agent is connected here: it says so")
        let came = sent.firstMatch // (newest first)
        for _ in 0..<4 where !e.hittableInWindow(came) { e.app.swipeUp() }
        return came
    }

    /// A rule removed by a swipe, and taken back.
    @MainActor
    func test05Egress() async throws {
        let e = try await open("egress-approver")
        // (no tile's traffic goes through it on this xbind: a rule made as its page would)
        await e.eventually("the approver takes a rule", timeout: 120) {
            _ = try await e.server.send("POST", "/api/apps/egress-approver/approve", json: ["ip": "203.0.113.77"])
            return true
        }
        let rule = row(e, "203.0.113.77")
        XCTAssertTrue(rule.waitForExistence(timeout: 30), "it is there without a pull: the backend said so")
        e.shot("tile-egress-01-rules")
        rule.coordinate(withNormalizedOffset: CGVector(dx: 0.85, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: rule.coordinate(withNormalizedOffset: CGVector(dx: 0.02, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
        let undo = button(e, "Undo")
        XCTAssertTrue(undo.waitForExistence(timeout: 10), "removed, with a way back")
        undo.tap()
        XCTAssertTrue(rule.waitForExistence(timeout: 15), "it is back")
        rule.tap()
        XCTAssertTrue(button(e, "Block").waitForExistence(timeout: 15), "its own screen")
        e.shot("tile-egress-02-one")
    }

    /// Without a bucket it opens where one is set; nothing to save yet.
    @MainActor
    func test06Backups() async throws {
        let e = try await open("s3-archiver")
        let save = button(e, "Save")
        XCTAssertTrue(save.waitForExistence(timeout: 120), "the settings")
        XCTAssertFalse(save.isEnabled, "nothing changed")
        let address = e.element("Address", in: e.app.textFields)
        XCTAssertTrue(address.waitForExistence(timeout: 15))
        e.fill(address, "s3.example.com")
        XCTAssertTrue(e.containing("An address starts with https://").waitForExistence(timeout: 10), "said before it is sent")
        e.shot("tile-backups-01-settings")
    }

    /// A key added, and removed after a question.
    @MainActor
    func test07SandboxKeys() async throws {
        let e = try await open("sandbox-terminal", "#keys")
        XCTAssertTrue(button(e, "Add a key").waitForExistence(timeout: 120))
        button(e, "Add a key").tap()
        let field = e.app.textViews.firstMatch
        XCTAssertTrue(field.waitForExistence(timeout: 15))
        field.tap()
        field.typeText("not a key")
        button(e, "Add").tap()
        XCTAssertTrue(e.containing("doesn't look like an OpenSSH public key").waitForExistence(timeout: 10))
        field.tap()
        field.typeText(String(repeating: "\u{8}", count: 12) + "ssh-ed25519 AAAAC3NzaC1lZDI1NTE5AAAAIOMqqnkVzrm0SdG6UOoqKLsabgH5C9okWi0dh2l9GKJl uitest@phone")
        e.shot("tile-sandboxes-01-key")
        button(e, "Add").tap()
        // its row, by how it begins: the toast says "Added uitest@phone"
        let key = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "uitest@phone")).firstMatch
        XCTAssertTrue(e.until(20) { key.exists && !e.app.textViews.firstMatch.exists }, "it is listed")
        e.shot("tile-sandboxes-02-keys")
        key.press(forDuration: 1.2)
        button(e, "Remove").tap()
        // the question: an alert, or a sheet of actions, with the same word
        XCTAssertTrue(e.containing("Its SSH connections end now.").waitForExistence(timeout: 10), "asked first")
        guard let sure = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Remove")), timeout: 5) else { return XCTFail("Remove") }
        sure.tap()
        XCTAssertTrue(e.until(20) { !key.exists }, "gone")
    }

    /// The public door: how it is as a whole, and its settings.
    @MainActor
    func test08PublicHTTPS() async throws {
        let e = try await open("traefik")
        XCTAssertTrue(e.containing("No site yet").waitForExistence(timeout: 180), "its state")
        e.shot("tile-https-01-home")
        // (Home has a Settings of its own, still in the tree under the tile: the one that can be tapped)
        guard let settings = e.firstHittable(e.app.buttons.matching(NSPredicate(format: "label == %@", "Settings")), timeout: 10) else { return XCTFail("Settings") }
        settings.tap()
        XCTAssertTrue(e.containing("Test certificates").waitForExistence(timeout: 15))
        XCTAssertFalse(button(e, "Save").isEnabled, "nothing changed")
        e.shot("tile-https-02-settings")
    }
}
