#if canImport(ObjectiveC)
import ObjectiveC
#endif
#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// Rows and lists (D419) in the app, with the real gestures, on the tile
/// apps/ux-lists (scripts/testdata/e2e-tiles/ux-lists), which says in its
/// first line what it heard last: swipes in their colours and all the way, a
/// swiped menu's sheet, the menu by long press; rows picked by taps, down the
/// circles and with two fingers, which elsewhere open the switcher; a row
/// dragged; the strip of letters.
final class XbinUxListsTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    @MainActor
    func open(_ scene: String) throws -> E2E {
        let e = try E2E(self)
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/ux-lists#\(scene)")!)
        return e
    }

    /// The tile's first line says it heard `what`.
    @MainActor
    private func assertHeard(_ e: E2E, _ what: String, _ why: String, file: StaticString = #filePath, line: UInt = #line) {
        let ok = e.app.staticTexts["heard \(what)"].waitForExistence(timeout: 10)
        XCTAssertTrue(ok, "\(why): the tile says \(e.containing("heard ").label)", file: file, line: line)
    }

    /// A row of the list by a word of it: a button, whose label has all its
    /// words (not its handle, "Reorder …").
    @MainActor
    func row(_ e: E2E, _ text: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@ AND NOT label BEGINSWITH %@", text, "Reorder")).firstMatch
    }

    @MainActor
    private func swipe(_ row: XCUIElement, from x0: CGFloat, to x1: CGFloat) {
        row.coordinate(withNormalizedOffset: CGVector(dx: x0, dy: 0.5))
            .press(forDuration: 0.05, thenDragTo: row.coordinate(withNormalizedOffset: CGVector(dx: x1, dy: 0.5)), withVelocity: .slow, thenHoldForDuration: 0.1)
    }

    /// How far what `x` shows is from grey on the whole: 0, to 255 for a pure colour.
    @MainActor
    private func colour(_ x: XCUIElement) -> Int {
        guard let image = x.screenshot().image.cgImage, let space = CGColorSpace(name: CGColorSpace.sRGB) else { return 255 }
        var p = [UInt8](repeating: 0, count: 4)
        p.withUnsafeMutableBytes { buf in
            CGContext(data: buf.baseAddress, width: 1, height: 1, bitsPerComponent: 8, bytesPerRow: 4, space: space,
                      bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)?.draw(image, in: CGRect(x: 0, y: 0, width: 1, height: 1))
        }
        return Int(max(p[0], p[1], p[2])) - Int(min(p[0], p[1], p[2]))
    }

    @MainActor
    func test01SwipesAndTheMenu() throws {
        let e = try open("mail")
        let ada = row(e, "Ada Okafor")
        XCTAssertTrue(ada.waitForExistence(timeout: 60), "the inbox")
        for word in ["Unread", "has a file", "Launch checklist", "Two things left", "Launch"] {
            XCTAssertTrue(ada.label.contains(word), "a row is read out whole: \(word) in \(ada.label)")
        }
        XCTAssertFalse(e.app.buttons["Actions"].exists, "no ⋯: the row keeps the width")
        e.shot("lists-01-inbox")
        ada.tap()
        assertHeard(e, "tap m:1", "a tap opens the letter")

        // a swipe uncovers the buttons; Snooze opens its times
        swipe(ada, from: 0.8, to: 0.35)
        let snooze = e.app.buttons["Snooze"]
        XCTAssertTrue(snooze.waitForExistence(timeout: 5), "the swipe's buttons")
        XCTAssertTrue(e.app.buttons["Flag"].exists && e.app.buttons["Archive"].exists, "…all three")
        XCTAssertFalse(e.app.buttons["Junk"].exists, "`place=\"menu\"` is not among them")
        e.shot("lists-02-swiped")
        snooze.tap()
        let week = e.app.buttons["Next week"]
        XCTAssertTrue(week.waitForExistence(timeout: 5), "a swiped menu's choices as a sheet of actions")
        e.shot("lists-03-choices")
        week.tap()
        assertHeard(e, "snooze m:1 next week", "the choice")

        // held: the menu, with the snooze times a level down
        ada.press(forDuration: 1.1)
        let junk = e.app.buttons["Junk"]
        XCTAssertTrue(junk.waitForExistence(timeout: 5), "the menu by a long press")
        XCTAssertFalse(e.app.buttons["Flag"].exists, "`place=\"swipe\"` is not in it")
        e.shot("lists-04-menu")
        e.app.buttons["Snooze"].tap()
        let tomorrow = e.app.buttons["Tomorrow"]
        XCTAssertTrue(tomorrow.waitForExistence(timeout: 5), "the submenu")
        e.shot("lists-05-submenu")
        tomorrow.tap()
        assertHeard(e, "snooze m:1 tomorrow", "the submenu's choice")

        // all the way: the first one runs
        let bank = row(e, "Northwind Bank")
        swipe(bank, from: 0.95, to: 0.02)
        assertHeard(e, "archive m:2", "a full swipe")
        XCTAssertTrue(e.until(5) { !bank.exists }, "the row is gone")
        swipe(ada, from: 0.05, to: 0.98)
        assertHeard(e, "read m:1", "a full swipe from the leading edge")
        XCTAssertTrue(e.until(5) { !ada.label.contains("Unread") }, "read now: \(ada.label)")

        // a header's own button; rows that come
        e.app.buttons["See all"].tap()
        assertHeard(e, "see all", "the header's button")
        e.app.buttons["New mail"].tap()
        XCTAssertTrue(row(e, "New sender 1").waitForExistence(timeout: 10), "a new row")
        e.shot("lists-06-after")
    }

    @MainActor
    func test02Picking() throws {
        let e = try open("pick")
        let one = row(e, "Step one"), three = row(e, "Step three")
        XCTAssertTrue(one.waitForExistence(timeout: 60), "the steps")
        one.tap()
        assertHeard(e, "tap one", "not picking: a tap is the row's")
        XCTAssertTrue(e.app.buttons.matching(identifier: "Actions").count > 0 || e.app.buttons.matching(NSPredicate(format: "label == %@", "Actions")).count > 0, "a ⋯ by default")
        e.app.buttons["Select"].tap()
        XCTAssertTrue(e.app.buttons["Done"].waitForExistence(timeout: 10))
        XCTAssertTrue(e.until(5) { !e.app.buttons["Actions"].exists }, "picking: no menus")
        e.settled(three)
        e.shot("lists-07-picking")
        three.tap()
        assertHeard(e, "select three", "a tap picks")
        XCTAssertTrue(e.until(5) { three.isSelected }, "picked, and read out so")
        XCTAssertTrue(e.until(5) { self.colour(three) < 40 }, "on a quiet plate its words can be read on, not the accent: \(colour(three))")
        one.tap()
        assertHeard(e, "select one three", "…another, in the list's order")
        e.shot("lists-08-picked")
        three.tap()
        assertHeard(e, "select one", "…and lets go")
        swipe(row(e, "Step two"), from: 0.8, to: 0.3)
        XCTAssertFalse(e.app.buttons["Finish"].exists, "picking: no swipes")
        assertHeard(e, "select one two", "a finger on a row picks it, whichever way it moves")
        // down the circles
        // (a row that is picked is as wide as its card: its circle is 28 points in)
        let circle = { (r: XCUIElement) in r.coordinate(withNormalizedOffset: CGVector(dx: 0, dy: 0.5)).withOffset(CGVector(dx: 28, dy: 0)) }
        circle(three).press(forDuration: 0.1, thenDragTo: circle(row(e, "Step five")), withVelocity: .slow, thenHoldForDuration: 0.2)
        assertHeard(e, "select one two three four five", "a drag down the circles")
        e.shot("lists-08-circles")
        e.app.buttons["Done"].tap()
        XCTAssertTrue(e.app.buttons["Select"].waitForExistence(timeout: 10))
        XCTAssertTrue(e.app.staticTexts["heard select one two three four five"].exists, "leaving the mode reports nothing of itself")
        // two fingers down the rows start it
        e.settled(one)
        try TwoFingers.pan(from: CGPoint(x: one.frame.midX, y: one.frame.midY), to: CGPoint(x: one.frame.midX, y: three.frame.midY))
        XCTAssertTrue(e.app.buttons["Done"].waitForExistence(timeout: 10), "two fingers started the picking: \(e.containing("heard ").label)")
        assertHeard(e, "select one two three", "…and picked the rows they went over")
        e.shot("lists-09-two-fingers")
        // the app's own two fingers down (a quick swipe: the switcher) stay
        // out of a list that can be picked, picking or not…
        let switcher = e.app.buttons["Add a workspace"]
        for picking in [true, false] {
            if !picking {
                e.app.buttons["Done"].tap()
                XCTAssertTrue(e.app.buttons["Select"].waitForExistence(timeout: 10))
                e.settled(one)
            }
            try TwoFingers.pan(from: CGPoint(x: one.frame.midX, y: one.frame.midY), to: CGPoint(x: one.frame.midX, y: one.frame.midY + 200), time: 0.2)
            XCTAssertFalse(switcher.waitForExistence(timeout: 2), "no switcher over it, picking \(picking)")
        }
        // …and open it over any other
        e.openInRunningApp("xbin://\(e.server.authority)/c/apps/ux-lists#mail")
        let ada = row(e, "Ada Okafor")
        XCTAssertTrue(ada.waitForExistence(timeout: 30), "the inbox")
        e.settled(ada)
        try TwoFingers.pan(from: CGPoint(x: ada.frame.midX, y: ada.frame.midY), to: CGPoint(x: ada.frame.midX, y: ada.frame.midY + 200), time: 0.2)
        XCTAssertTrue(switcher.waitForExistence(timeout: 5), "the switcher, over a list nobody picks in")
    }

    @MainActor
    func test03Dragging() throws {
        let e = try open("pick")
        // held, then moved — a row with a ⋯, and one whose menu opens by the
        // same long press, held longer
        for scene in ["pick", "press"] {
            e.openInRunningApp("xbin://\(e.server.authority)/c/apps/ux-lists#\(scene)")
            XCTAssertTrue(e.app.staticTexts["heard nothing"].waitForExistence(timeout: 60), "the steps, #\(scene)")
            let rows = ["one", "two", "three", "four", "five", "six"].map { row(e, "Step \($0)") }.sorted { $0.frame.minY < $1.frame.minY }
            let word = { (r: XCUIElement) in r.label.replacingOccurrences(of: "Step ", with: "") }
            let first = word(rows[0]), fifth = word(rows[4])
            rows[0].coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.5))
                .press(forDuration: 0.6, thenDragTo: rows[3].coordinate(withNormalizedOffset: CGVector(dx: 0.4, dy: 0.8)), withVelocity: .slow, thenHoldForDuration: 0.4)
            XCTAssertTrue(e.until(10) { e.containing("heard move \(first) before \(fifth)").exists }, "the drop, #\(scene): \(e.containing("heard ").label)")
            XCTAssertTrue(e.until(5) { row(e, "Step \(first)").frame.minY > rows[3].frame.minY }, "the row stands where it was dropped")
        }
        e.shot("lists-10-dropped")
        // picking, by its handle, to the end
        e.app.buttons["Select"].tap()
        let handle = { (n: String) in e.app.buttons.matching(NSPredicate(format: "label == %@", "Reorder Step \(n)")).firstMatch }
        XCTAssertTrue(handle("two").waitForExistence(timeout: 10), "a handle while picking")
        e.settled(handle("two"))
        e.shot("lists-11-handles")
        let to = handle("six").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.9))
        handle("two").coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).press(forDuration: 0.3, thenDragTo: to, withVelocity: .slow, thenHoldForDuration: 0.4)
        XCTAssertTrue(e.until(10) { e.containing("heard move two before the end").exists }, "by the handle: \(e.containing("heard ").label)")
    }

    @MainActor
    func test04LettersAndSeparators() throws {
        let e = try open("letters")
        XCTAssertTrue(e.containing("Ada").waitForExistence(timeout: 60), "the names")
        e.shot("lists-12-letters")
        let strip = e.app.otherElements.matching(NSPredicate(format: "label ==[c] %@", "Section index")).firstMatch
        XCTAssertTrue(strip.waitForExistence(timeout: 5), "the strip of letters")
        strip.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.98)).tap()
        XCTAssertTrue(e.until(5) { e.containing("Zoe").exists && e.containing("Zoe").isHittable }, "a letter goes to its section")
        e.shot("lists-13-letters-end")

        e.openInRunningApp("xbin://\(e.server.authority)/c/apps/ux-lists#card")
        let day = row(e, "Day b")
        XCTAssertTrue(day.waitForExistence(timeout: 30), "a list among other things")
        XCTAssertTrue(e.containing("Today").exists && e.containing("New").exists, "its separators")
        day.tap()
        assertHeard(e, "select b", "picked there too")
        e.shot("lists-14-card")
    }
}

/// Two fingers drawn together over the screen: XCUITest has pinches and
/// two-finger taps, no such pan, so the event is built with the classes behind
/// them (the UI tests alone; nothing of the app).
@MainActor
enum TwoFingers {
    struct Missing: Error {}

#if canImport(ObjectiveC)
    /// `time`: how long they take, in seconds (a quick one is a swipe).
    static func pan(from: CGPoint, to: CGPoint, time: Double = 0.9) throws {
        guard let path = NSClassFromString("XCPointerEventPath") as? NSObject.Type,
              let record = NSClassFromString("XCSynthesizedEventRecord") as? NSObject.Type else { throw Missing() }
        let steps = 20, hold = 0.05
        let paths = try [-24.0, 24.0].map { dx -> NSObject in
            let start = Selector(("initForTouchAtPoint:offset:"))
            guard let raw = path.perform(NSSelectorFromString("alloc"))?.takeUnretainedValue() as? NSObject,
                  let m = class_getInstanceMethod(path, start) else { throw Missing() }
            typealias Start = @convention(c) (NSObject, Selector, CGPoint, Double) -> NSObject
            let p = unsafeBitCast(method_getImplementation(m), to: Start.self)(raw, start, CGPoint(x: from.x + dx, y: from.y), 0)
            let move = Selector(("moveToPoint:atOffset:")), lift = Selector(("liftUpAtOffset:"))
            guard let mm = class_getInstanceMethod(path, move), let ml = class_getInstanceMethod(path, lift) else { throw Missing() }
            typealias Move = @convention(c) (NSObject, Selector, CGPoint, Double) -> Void
            typealias Lift = @convention(c) (NSObject, Selector, Double) -> Void
            for i in 1...steps {
                let f = Double(i) / Double(steps)
                unsafeBitCast(method_getImplementation(mm), to: Move.self)(p, move, CGPoint(x: from.x + dx, y: from.y + (to.y - from.y) * f), hold + time * f)
            }
            unsafeBitCast(method_getImplementation(ml), to: Lift.self)(p, lift, hold + time + 0.2)
            return p
        }
        let start = Selector(("initWithName:interfaceOrientation:"))
        guard let raw = record.perform(NSSelectorFromString("alloc"))?.takeUnretainedValue() as? NSObject,
              let m = class_getInstanceMethod(record, start) else { throw Missing() }
        typealias Start = @convention(c) (NSObject, Selector, NSString, Int) -> NSObject
        let r = unsafeBitCast(method_getImplementation(m), to: Start.self)(raw, start, "two fingers", 1)
        for p in paths { _ = r.perform(Selector(("addPointerEventPath:")), with: p) }
        let go = Selector(("synthesizeWithError:"))
        guard let mg = class_getInstanceMethod(record, go) else { throw Missing() }
        typealias Go = @convention(c) (NSObject, Selector, UnsafeMutableRawPointer?) -> Bool
        guard unsafeBitCast(method_getImplementation(mg), to: Go.self)(r, go, nil) else { throw Missing() }
    }
#else
    static func pan(from: CGPoint, to: CGPoint, time: Double = 0.9) throws { throw Missing() } // (the stub check, on Linux)
#endif
}
