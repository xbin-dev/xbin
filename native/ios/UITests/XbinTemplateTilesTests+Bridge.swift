#if canImport(ObjectiveC)
import ObjectiveC
#endif
import XCTest

/// The agent-messaging-bridge template's native view on `apps/bridge`
/// (scripts/testdata/e2e-tiles/bridge): the template's own files against a
/// bridge played in the page. What can't run here: a chat platform and the
/// agent behind it (the backend's Go tests, the UI harness's channels pass).
extension XbinTemplateTilesTests {
    /// What failed is seen in the list, and sent again by a swipe; a conversation reads as a chat.
    @MainActor
    func test25BridgeMessages() throws {
        let e = try open("apps/bridge", "")
        let ops = row(e, "ops")
        XCTAssertTrue(ops.waitForExistence(timeout: 60), "the conversations")
        XCTAssertTrue(ops.label.contains("Not sent: not_in_channel"), "what failed and why: \(ops.label)")
        let named = isNamed(e, "Slack")
        e.shot("bridge-01-list")
        XCTAssertTrue(named, "what it is connected to, over it")
        ops.coordinate(withNormalizedOffset: CGVector(dx: 0.15, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: ops.coordinate(withNormalizedOffset: CGVector(dx: 0.98, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
        XCTAssertTrue(e.until(20) { !row(e, "ops").label.contains("Not sent") }, "sent again: \(row(e, "ops").label)")

        row(e, "support").tap()
        let last = e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "waits for a lock")).firstMatch
        XCTAssertTrue(last.waitForExistence(timeout: 15), "the chat, at its end")
        e.shot("bridge-02-chat")
    }

    /// From nothing to connected: the banner's button, two credentials, Connect.
    @MainActor
    func test26BridgeConnect() throws {
        let e = try open("apps/bridge", "#new")
        let add = button(e, "Add them")
        let there = atRoot(e, add)
        e.shot("bridge-03-needs")
        XCTAssertTrue(there, "what it needs, with its button")
        add.tap()
        let first = e.app.secureTextFields.element(boundBy: 0)
        XCTAssertTrue(first.waitForExistence(timeout: 10), "the first credential")
        first.tap()
        first.typeText("xoxb-1")
        XCTAssertTrue(e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", "It starts with xapp-")).firstMatch.waitForExistence(timeout: 5),
                      "a wrong one is said at once")
        e.shot("bridge-04-credentials")
        first.typeText(String(repeating: XCUIKeyboardKey.delete.rawValue, count: 6) + "xapp-1")
        let second = e.app.secureTextFields.element(boundBy: 1)
        second.tap()
        second.typeText("xoxb-2")
        let connect = button(e, "Connect")
        XCTAssertTrue(e.until(5) { connect.exists && connect.isEnabled }, "both are there")
        connect.tap()
        let connected = e.app.navigationBars.staticTexts["Connected"].firstMatch.waitForExistence(timeout: 15)
        let named = isNamed(e, "Slack")
        e.shot("bridge-05-connected")
        XCTAssertTrue(connected && named, "back on the list, connected, under its title")
        button(e, "Connection").tap()
        XCTAssertTrue(button(e, "Change the credentials").waitForExistence(timeout: 10), "the connection's own screen, from the bar")
        e.shot("bridge-06-connection")
    }
}
