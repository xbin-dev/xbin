import XCTest

/// What the app does when a tile's code asks (D420–D422, native/spec/tree.md
/// §5), end to end on a simulator with `apps/ux-calls` (scripts/testdata/
/// e2e-tiles/ux-calls): a toast above whatever is at the screen's foot, an
/// undo by its button, a shake and ⌘Z, the system's sheet of actions, a
/// scanned code that is or isn't the tile's to have, a calendar entry, links
/// out by the grant — and nothing of it while the tile isn't what the person
/// looks at. The tile says what it heard in its row "Heard".
final class XbinUxCallsTests: XCTestCase {
    private static let tile = "apps/ux-calls"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    private func open(_ arguments: [String] = []) async throws -> E2E {
        let e = try E2E(self)
        let has = try await e.server.components().contains(Self.tile)
        try XCTSkipIf(!has, "no \(Self.tile) on this xbind")
        e.app.launchArguments += arguments
        e.launch()
        e.ensureWorkspace()
        e.openTile(Self.tile)
        XCTAssertTrue(e.app.buttons["Archive"].waitForExistence(timeout: 60), "the tile's view")
        return e
    }

    /// The tile heard `text` (its row at the top of the tab says so; a list
    /// keeps no row that is far off the screen: back up to it).
    @MainActor
    private func heard(_ e: E2E, _ text: String, timeout: TimeInterval = 15, file: StaticString = #filePath, line: UInt = #line) {
        let row = e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", text)).firstMatch
        let first = e.app.descendants(matching: .any).matching(NSPredicate(format: "label BEGINSWITH %@", "Heard")).firstMatch
        for _ in 0..<4 where !first.exists { e.app.swipeDown(velocity: .fast) }
        if row.waitForExistence(timeout: timeout) { return }
        e.shot("calls-not-heard-\(line)")
        XCTFail("the tile heard \(text); it says: \(first.exists ? first.label : "-")", file: file, line: line)
    }

    /// Taps a button of the tile's, scrolled into view and clear of the bars.
    @MainActor
    private func tap(_ e: E2E, _ name: String, file: StaticString = #filePath, line: UInt = #line) {
        let b = e.app.buttons.matching(NSPredicate(format: "label == %@", name)).firstMatch
        let bar = e.app.tabBars.firstMatch
        _ = b.waitForExistence(timeout: 20) // (the tile comes up behind the picture the device kept: a swipe before it is one too many)
        // (a row under the title's bar is called hittable, and the tap there is the bar's: the list goes to its top)
        let title = e.app.navigationBars.firstMatch
        let ready = { b.exists && b.isHittable && (!bar.exists || b.frame.maxY < bar.frame.minY) && (!title.exists || b.frame.minY > title.frame.maxY) }
        for _ in 0..<5 where !ready() { e.app.swipeUp(velocity: .slow) }
        for _ in 0..<8 where !ready() { e.app.swipeDown(velocity: .slow) }
        XCTAssertTrue(ready(), "the button \(name)", file: file, line: line)
        e.settled(b)
        b.tap()
    }

    /// Another tab of the tile's: at the foot on a phone, at the top on an iPad.
    @MainActor
    private func tab(_ e: E2E, _ name: String) {
        let b = e.app.tabBars.firstMatch.exists ? e.app.tabBars.buttons[name] : e.app.buttons.matching(NSPredicate(format: "label == %@", name)).firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 5), "the tab \(name)")
        b.tap()
    }

    @MainActor private func toast(_ e: E2E) -> XCUIElement { e.app.staticTexts.matching(identifier: "tile-toast").firstMatch }
    @MainActor private func toastButton(_ e: E2E) -> XCUIElement { e.app.buttons.matching(identifier: "tile-toast-action").firstMatch }
    @MainActor private func gone(_ e: E2E, _ x: XCUIElement, _ timeout: TimeInterval) -> Bool { e.until(timeout) { !x.exists } }

    /// The simulator's own shake (Device → Shake): UIKit there listens for this.
    private func shake() {
        CFNotificationCenterPostNotification(CFNotificationCenterGetDarwinNotifyCenter(), CFNotificationName("com.apple.UIKit.SimulatorShake" as CFString),
                                             nil, nil, true)
    }

    /// A toast's Undo undoes and says `action`; the next one goes by itself,
    /// and a shake still offers it, by its name.
    @MainActor
    func test01ToastAndUndo() async throws {
        let e = try await open()
        tap(e, "Archive")
        XCTAssertTrue(toast(e).waitForExistence(timeout: 5), "the toast")
        XCTAssertEqual(toast(e).label, "Archived")
        e.shot("calls-01-toast")
        let bar = e.app.tabBars.firstMatch
        // (an iPad's tab bar is at the top)
        if bar.exists { XCTAssertLessThanOrEqual(toast(e).frame.maxY, bar.frame.minY, "the toast is above the tab bar: \(toast(e).frame) \(bar.frame)") }
        toastButton(e).tap()
        heard(e, "toast: action")
        heard(e, "Undone, 1")
        XCTAssertTrue(gone(e, toast(e), 5), "the toast went with its tap")

        tap(e, "Archive")
        XCTAssertTrue(toast(e).waitForExistence(timeout: 5))
        XCTAssertTrue(gone(e, toast(e), 14), "it goes by itself")
        heard(e, "toast: gone")
        shake()
        let undo = e.app.buttons["Undo"]
        XCTAssertTrue(undo.waitForExistence(timeout: 5), "a shake offers the undo")
        XCTAssertTrue(e.containing("Undo Archived").exists, "by its name")
        e.shot("calls-01-shake")
        undo.tap()
        heard(e, "undid Archive")
        heard(e, "Undone, 2")
    }

    /// ⌘Z takes the newest first, each once; a field being edited keeps its own.
    @MainActor
    func test08Keys() async throws {
        let e = try await open()
        tap(e, "Offer two")
        heard(e, "offered: Label")
        e.app.typeKey("z", modifierFlags: .command)
        heard(e, "undid Label")
        e.app.typeKey("z", modifierFlags: .command)
        heard(e, "undid Move")
        heard(e, "Undone, 2")
        e.app.typeKey("z", modifierFlags: .command)
        XCTAssertFalse(e.containing("Undone, 3").waitForExistence(timeout: 2), "each runs once")

        // typing's own undo, while it is the field's turn
        tap(e, "Offer two")
        let note = e.element("Note", in: e.app.textFields)
        note.tap()
        note.typeText("abc")
        e.app.typeKey("z", modifierFlags: .command)
        XCTAssertTrue(e.until(5) { (note.value as? String ?? "") != "abc" }, "the field undid its typing: \(note.value ?? "-")")
        XCTAssertFalse(e.containing("Undone, 3").exists, "the tile's undo waited")
    }

    /// The toast's place: above the keyboard, a composer, a bottom bar, inside
    /// the tile's own sheet; a new one takes the old one's place; a swipe
    /// takes it away; its words whole at the largest text.
    @MainActor
    func test02ToastPlaces() async throws {
        let e = try await open()
        e.element("Note", in: e.app.textFields).tap()
        _ = e.until(8) { e.softKeyboard() != nil }
        tap(e, "Long toast")
        XCTAssertTrue(toast(e).waitForExistence(timeout: 5))
        if let kb = e.softKeyboard() {
            XCTAssertTrue(e.until(5) { self.toast(e).frame.maxY <= kb.minY }, "above the keyboard: \(toast(e).frame) \(kb)")
        }
        e.shot("calls-02-keyboard")
        let at = toast(e).coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5))
        at.press(forDuration: 0.05, thenDragTo: at.withOffset(CGVector(dx: 0, dy: 90)))
        XCTAssertTrue(gone(e, toast(e), 5), "swiped away")
        heard(e, "toast: gone")
        // (the tab bar is under the keyboard)
        let hide = e.app.buttons.matching(NSPredicate(format: "label == %@", "Hide keyboard")).firstMatch
        if hide.exists { hide.tap() }
        XCTAssertTrue(e.until(10) { e.softKeyboard() == nil })

        tab(e, "Chat")
        e.app.buttons["Move"].tap()
        XCTAssertTrue(toast(e).waitForExistence(timeout: 5))
        let input = e.element("Message")
        XCTAssertTrue(input.waitForExistence(timeout: 5), "the composer")
        XCTAssertTrue(e.until(5) { self.toast(e).frame.maxY <= input.frame.minY }, "above the composer: \(toast(e).frame) \(input.frame)")
        e.shot("calls-02-composer")

        tab(e, "Bar")
        e.app.buttons["File"].tap()
        XCTAssertTrue(e.until(5) { self.toast(e).exists && self.toast(e).label == "Filed" }, "the new one, alone")
        XCTAssertEqual(e.app.staticTexts.matching(identifier: "tile-toast").count, 1)
        heard(e, "toast: replaced")
        let file = e.app.buttons["File"]
        XCTAssertTrue(e.until(5) { self.toast(e).frame.maxY <= file.frame.minY }, "above the bottom bar: \(toast(e).frame) \(file.frame)")
        e.shot("calls-02-bottom-bar")

        tab(e, "Calls")
        tap(e, "Sheet")
        let here = e.app.buttons["Toast here"]
        XCTAssertTrue(here.waitForExistence(timeout: 10), "the tile's sheet")
        here.tap()
        XCTAssertTrue(e.until(5) { self.toast(e).exists && self.toast(e).label == "Draft saved" && self.toast(e).isHittable }, "over the tile's own sheet")
        e.shot("calls-02-sheet")
        e.app.buttons["Close and tell"].tap()
        XCTAssertTrue(e.until(8) { self.toast(e).exists && self.toast(e).label == "Archived" && !here.exists }, "the sheet closed, the toast after it")
        e.app.terminate()

        let big = try await open(["-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXL"])
        tap(big, "Long toast")
        XCTAssertTrue(toast(big).waitForExistence(timeout: 5))
        XCTAssertGreaterThanOrEqual(toastButton(big).frame.minY, toast(big).frame.maxY - 1, "the button under the words")
        XCTAssertTrue(big.app.windows.firstMatch.frame.contains(toast(big).frame), "on the screen whole: \(toast(big).frame)")
        big.shot("calls-02-largest")
    }

    /// A tile that is a bar of tabs: the app's bar has the buttons and the
    /// search of the tab in front.
    @MainActor
    func test09TheBarOfEachTab() async throws {
        let e = try await open()
        let move = e.app.buttons["Move"], file = e.app.buttons["File"], search = e.app.buttons["Search"]
        XCTAssertFalse(move.exists || search.exists, "the first has none")
        tab(e, "Chat")
        XCTAssertTrue(move.waitForExistence(timeout: 5), "Chat's")
        XCTAssertLessThan(move.frame.maxY, 130, "…in the app's bar")
        tab(e, "Bar")
        XCTAssertTrue(search.waitForExistence(timeout: 5), "Bar's search")
        XCTAssertTrue(e.until(5) { !move.exists }, "Chat's are gone")
        let tabs = e.app.tabBars.firstMatch
        if tabs.exists { XCTAssertLessThanOrEqual(file.frame.maxY, tabs.frame.minY + 1, "its bottom toolbar stands above the tabs") }
        e.shot("calls-09-search")
        search.tap()
        let field = e.app.searchFields["Search"] // (Home, kept aside, has "Search tiles")
        XCTAssertTrue(field.waitForExistence(timeout: 5), "the field")
        field.typeText("ab")
        heard(e, "search: ab")
        e.shot("calls-09-searching")
    }

    /// The system's sheet of actions: an option, one that can't be taken,
    /// Cancel; one at a time; over the tile's own sheet; a tile that asks
    /// again and again is told no.
    @MainActor
    func test03Choose() async throws {
        let e = try await open()
        let evening = e.app.buttons["This evening"]
        // the way out: Cancel, or a tap beside a popover, which has none
        let cancel = {
            if e.app.buttons["Cancel"].exists { e.app.buttons["Cancel"].tap() } else { e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.12)).tap() }
        }
        tap(e, "Choose")
        XCTAssertTrue(evening.waitForExistence(timeout: 5), "the options")
        XCTAssertTrue(e.containing("Snooze until").exists && e.containing("It comes back then.").exists)
        XCTAssertFalse(e.app.buttons["Never"].isEnabled, "a disabled option")
        e.shot("calls-03-choose")
        evening.tap()
        heard(e, "choose: evening")
        tap(e, "Choose")
        XCTAssertTrue(evening.waitForExistence(timeout: 5))
        cancel()
        heard(e, "choose: null")

        tap(e, "Choose twice")
        XCTAssertTrue(evening.waitForExistence(timeout: 5))
        evening.tap()
        heard(e, #"two: ["evening",null]"#)

        tap(e, "Choose forever")
        for _ in 0..<3 {
            XCTAssertTrue(evening.waitForExistence(timeout: 5))
            cancel()
            XCTAssertTrue(gone(e, e.app.buttons["Delete"], 5) || evening.exists)
        }
        heard(e, "loop: 3 then choose: not again")

        tap(e, "Sheet")
        let here = e.app.buttons["Choose here"]
        XCTAssertTrue(here.waitForExistence(timeout: 10))
        here.tap()
        XCTAssertTrue(evening.waitForExistence(timeout: 5), "over the tile's own sheet")
        e.app.buttons["Delete"].tap()
        heard(e, "choose: delete")
    }

    /// Nothing of a tile's comes up over what isn't the tile: from Home, over
    /// the switcher — the call is refused, the toast is gone before it came.
    @MainActor
    func test04OnlyInFront() async throws {
        let e = try await open()
        let evening = e.app.buttons["This evening"]
        tap(e, "Choose later")
        heard(e, "later: waiting")
        e.goHome()
        XCTAssertFalse(evening.waitForExistence(timeout: 10), "no choice over Home")
        e.openTile(Self.tile)
        heard(e, "only while the tile is in front")

        tap(e, "Choose later")
        heard(e, "later: waiting")
        e.openSwitcher(showing: e.app.buttons["Settings"])
        XCTAssertFalse(evening.waitForExistence(timeout: 10), "no choice over the switcher")
        e.shot("calls-04-switcher")
        e.app.terminate()

        let f = try await open()
        tap(f, "Toast later")
        heard(f, "later: waiting")
        f.goHome()
        XCTAssertFalse(toast(f).waitForExistence(timeout: 10), "no toast over Home")
        f.openTile(Self.tile)
        heard(f, "toast: gone")
        // its undos went with the screen
        tap(f, "Offer two")
        heard(f, "offered: Label")
        f.goHome()
        shake()
        XCTAssertFalse(f.app.buttons["Undo"].waitForExistence(timeout: 3), "no undo of a tile that isn't there")
    }

    /// The scanner says whose it is; xbin's own code stays the person's and
    /// the screen goes on looking; the next is the tile's. (No camera on a
    /// simulator: Debug's -XbinScanDemo puts the codes on the screen.)
    @MainActor
    func test05Scan() async throws {
        let own = "xbin://enroll?u=https%3A%2F%2Fws.example&c=ABCD-EFGH"
        let e = try await open(["-XbinScanDemo", "\(own)|PL-4417-0093"])
        tap(e, "Scan")
        let code = e.app.buttons[own]
        XCTAssertTrue(code.waitForExistence(timeout: 10), "the scanner")
        XCTAssertTrue(e.containing("Scan a code").exists, "what it is for")
        code.tap()
        let refused = e.app.descendants(matching: .any).matching(identifier: "scan-refused").firstMatch
        XCTAssertTrue(refused.waitForExistence(timeout: 5), "said on the screen")
        e.shot("calls-05-scan-refused")
        XCTAssertTrue(e.app.buttons["PL-4417-0093"].isHittable, "still looking")
        e.app.buttons["PL-4417-0093"].tap()
        heard(e, #"scan: {"#)
        heard(e, "PL-4417-0093")
        XCTAssertFalse(e.containing("ABCD-EFGH").exists, "the tile never saw the other")
        tap(e, "Scan")
        XCTAssertTrue(code.waitForExistence(timeout: 10))
        e.app.swipeDown(velocity: .fast)
        XCTAssertTrue(gone(e, code, 5), "swiped away")
        heard(e, "scan: null")
        tap(e, "Scan")
        XCTAssertTrue(code.waitForExistence(timeout: 10))
        e.app.buttons["Cancel"].tap()
        heard(e, "scan: null")
    }

    /// The system's calendar sheet, filled in, with no permission asked:
    /// Cancel, then Add.
    @MainActor
    func test06Event() async throws {
        let e = try await open()
        tap(e, "Add event")
        // (a text field on iOS 27.0, a text view from 27.2 on)
        let title = e.app.descendants(matching: .any).matching(NSPredicate(format: "value == %@", "Design review")).firstMatch
        XCTAssertTrue(title.waitForExistence(timeout: 20), "the system's sheet with the entry's title")
        e.shot("calls-06-event")
        let springboard = XCUIApplication(bundleIdentifier: "com.apple.springboard")
        XCTAssertFalse(springboard.alerts.firstMatch.exists, "no permission is asked")
        e.app.buttons["Cancel"].tap()
        let discard = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Discard")).firstMatch
        if discard.waitForExistence(timeout: 3) { discard.tap() }
        heard(e, "event: cancelled")
        tap(e, "Add event")
        XCTAssertTrue(title.waitForExistence(timeout: 20))
        // the way to add it: "Add", or a check mark that says Done
        let add = e.app.buttons.matching(NSPredicate(format: "label == 'Add' OR label == 'Done'")).firstMatch
        XCTAssertTrue(add.waitForExistence(timeout: 5), "the way to add it")
        add.tap()
        heard(e, "event: saved")
    }

    /// Out of the app: only with the grant, only by the rule; Messages opens
    /// with the words, for the person to send.
    @MainActor
    func test07Open() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        try await server.grantLinks(Self.tile, false)
        addTeardownBlock { try? await server.grantLinks(Self.tile, false) }
        let messages = XCUIApplication(bundleIdentifier: "com.apple.MobileSMS")
        var e = try await open()
        tap(e, "Open Messages")
        heard(e, "cap:open-links")
        XCTAssertNotEqual(messages.state, .runningForeground)
        tap(e, "Open script")
        heard(e, "https, http, mailto, tel or sms only")
        tap(e, "Buzz")
        heard(e, "haptic: asked")
        e.app.terminate()

        try await server.grantLinks(Self.tile, true)
        e = try await open()
        e.waitForScreenRefreshed()
        tap(e, "Open Messages")
        XCTAssertTrue(e.until(20) { messages.state == .runningForeground }, "Messages is in front")
        let draft = messages.descendants(matching: .any).matching(NSPredicate(format: "value CONTAINS %@ OR label CONTAINS %@", "On my way", "On my way")).firstMatch
        XCTAssertTrue(draft.waitForExistence(timeout: 15), "with the words, unsent")
        e.shot("calls-07-messages")
        e.app.activate()
        heard(e, "open: true")
    }
}
