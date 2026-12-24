import XCTest

/// A long conversation with pictures on a slow link (D416), against the e2e
/// xbind's fake agent and its `workday` script (sdk/acp/acptest/workday.go: a
/// 1.4 MB screenshot every fourth step).
/// - test01: it opens at its end, the composer there; no picture itself was
///   fetched, and what was asked for is what is near the view.
/// - test02: a row's picture and an opened call's keep their boxes: nothing
///   on the screen moves when the picture comes. In light and dark.
/// - test03: Recent media: the cells near the view alone, copies only, the
///   cells as they were when their pictures come.
/// - test04: one large: the copy at once, enlarged, a line saying the picture
///   is on its way, then the picture in the same place; the next one starts
///   from its copy.
/// - test05: a tile's own picture (image rev 2): its small copy in its box,
///   and in the viewer a tap opens, until the picture takes its place in both.
/// The pictures are slow by the app's own hand (Debug's -XbinCopyDelay and
/// -XbinWholeDelay). `hack/demo/latency` in front of the xbind makes the whole
/// link slow, to measure: what test01 took is written beside its pictures
/// (`slowlink.txt`) and held to nothing.
final class XbinAgentSlowLinkTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    /// The conversation: one named `workday` that is there already (a
    /// measuring run makes it beside the xbind, not over the slow link), else a new one.
    @MainActor private func workday(_ e: E2E) async throws -> String {
        let s = e.server
        let list = try JSONSerialization.jsonObject(with: await s.send("GET", "/api/xbin/term/sessions?cwd=\(Self.tile)")) as? [[String: Any]] ?? []
        if let have = list.first(where: { $0["name"] as? String == "workday" })?["id"] as? String { return have }
        let sid = try await s.startAgent(cwd: Self.tile)
        addTeardownBlock { await s.end(sid) }
        try await s.prompt(sid, "workday 40")
        let ended = try await s.waitForTurnEnd(sid, timeout: 180)
        XCTAssertTrue(ended, "the fake agent's workday")
        return sid
    }

    private func note(_ line: String) {
        print("slowlink: \(line)")
        guard let dir = ProcessInfo.processInfo.environment["E2E_DIR"], !dir.isEmpty else { return }
        let f = URL(fileURLWithPath: dir).appendingPathComponent("slowlink.txt")
        let was = (try? String(contentsOf: f, encoding: .utf8)) ?? ""
        try? (was + line + "\n").write(to: f, atomically: true, encoding: .utf8)
    }

    @MainActor private func id(_ e: E2E, _ name: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: name).firstMatch }

    /// What the screen fetched of its pictures: "copies 3 wholes 0 waiting 2 bytes 41230".
    @MainActor private func pictures(_ e: E2E) -> [String: Int] {
        let all = e.app.descendants(matching: .any).matching(identifier: "agent-pictures")
        guard all.count > 0 else { return [:] }
        let w = all.element(boundBy: all.count - 1).label.split(separator: " ")
        return Dictionary(stride(from: 0, to: w.count - 1, by: 2).map { (String(w[$0]), Int(w[$0 + 1]) ?? 0) }, uniquingKeysWith: { $1 })
    }

    @MainActor private func open(_ e: E2E, _ sid: String, _ args: [String]) {
        e.app.launchArguments += args
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(sid)")!)
        XCTAssertTrue(e.containing("workday: 40 steps").waitForExistence(timeout: 120), "the conversation's last message")
    }

    /// The rows on screen that a person reads: label → place. One snapshot, so they are of one moment.
    @MainActor private func places(_ e: E2E) throws -> [String: CGRect] {
        let window = e.app.windows.firstMatch.frame
        var out: [String: CGRect] = [:]
        func walk(_ s: any XCUIElementSnapshot) {
            if [.button, .staticText, .textView].contains(s.elementType), !s.label.isEmpty, window.contains(s.frame), !s.label.hasPrefix("copies ") { out[s.label] = s.frame }
            s.children.forEach(walk)
        }
        walk(try e.app.snapshot())
        return out
    }

    /// What was on screen both times is where it was.
    @MainActor private func assertStill(_ a: [String: CGRect], _ b: [String: CGRect], _ what: String, file: StaticString = #filePath, line: UInt = #line) {
        let both = a.keys.filter { b[$0] != nil }
        XCTAssertGreaterThan(both.count, 3, "\(what): something to compare", file: file, line: line)
        for k in both {
            guard let x = a[k], let y = b[k] else { continue }
            let off = max(abs(x.minX - y.minX), abs(x.minY - y.minY), abs(x.width - y.width), abs(x.height - y.height))
            XCTAssertLessThan(off, 0.5, "\(what): \(k.prefix(60)) went from \(x) to \(y)", file: file, line: line)
        }
    }

    /// A read of a screenshot, in reach: scrolled up to from the end.
    @MainActor private func shotRow(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) -> XCUIElement {
        let row = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", "Read shots/step-40.png")).firstMatch
        for _ in 0..<14 where !(row.exists && e.hittableInWindow(row)) { e.app.swipeDown(velocity: .slow) }
        XCTAssertTrue(row.exists && e.hittableInWindow(row), "the last screenshot's row", file: file, line: line)
        e.settled(row)
        return row
    }

    /// Recent media, from the ⋯: there once a picture is loaded.
    @MainActor private func openGallery(_ e: E2E, file: StaticString = #filePath, line: UInt = #line) {
        let more = e.app.buttons.matching(NSPredicate(format: "label == %@ OR identifier == %@", "More", "ellipsis.circle")).firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20), "the agent's ⋯", file: file, line: line)
        let media = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Recent media")).firstMatch
        XCTAssertTrue(e.until(30) {
            more.tap()
            if media.waitForExistence(timeout: 2) { return true }
            e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.3, dy: 0.5)).tap()
            return false
        }, "Recent media", file: file, line: line)
        media.tap()
    }

    @MainActor
    func test01OpensAtItsEnd() async throws {
        let e = try E2E(self)
        let sid = try await workday(e)
        e.app.launchArguments += ["-XbinAppearance", "light"]
        e.launch()
        e.ensureWorkspace()
        _ = e.until(20) { false } // (what the workspace itself reads first is not what is measured)
        let t0 = Date()
        e.app.open(URL(string: "xbin://\(e.server.authority)/agent/\(sid)")!)
        let last = e.containing("workday: 40 steps")
        XCTAssertTrue(last.waitForExistence(timeout: 120), "the conversation's last message")
        note("opened: \(Int(Date().timeIntervalSince(t0) * 1000)) ms as the test sees it, from \(ISO8601DateFormatter().string(from: t0)); \(e.windowState)")
        e.shot("slowlink-01-opened")
        XCTAssertTrue(e.agentComposer(timeout: 5).isEnabled, "the composer")
        XCTAssertEqual(last.frame.minX - id(e, "agent-window").frame.minX, 16, "the list lies at its margin: \(last.frame)")
        XCTAssertTrue(e.until(30) { self.pictures(e)["waiting"] == 0 }, "the pictures near the view")
        XCTAssertTrue(e.windowState.contains("following true"), e.windowState)
        XCTAssertTrue(e.hittableInWindow(last), "still at its end")
        let p = pictures(e)
        note("then: \(e.windowState); \(p)")
        XCTAssertEqual(p["wholes"], 0, "no picture itself")
        XCTAssertLessThanOrEqual(p["copies"] ?? 99, 6, "only what is near the view")
        e.shot("slowlink-02-later")
        // up in the text the page before it comes, out of sight
        for _ in 0..<8 where e.windowState.contains("segments 1 ") {
            e.app.swipeDown(velocity: .slow)
            _ = e.until(2) { !e.windowState.contains("segments 1 ") }
        }
        XCTAssertFalse(e.windowState.contains("segments 1 "), "the page before it: \(e.windowState)")
    }

    @MainActor
    func test02PicturesComeIntoTheirBoxes() async throws {
        for look in ["light", "dark"] {
            let e = try E2E(self)
            let sid = try await workday(e)
            open(e, sid, ["-XbinAppearance", look, "-XbinCopyDelay", "9000"])
            let row = shotRow(e)
            XCTAssertEqual(pictures(e)["copies"], 0, "none has come yet")
            XCTAssertTrue(row.label.contains(" by "), "its size is known before it: \(row.label)")
            let before = try places(e)
            e.shot("slowlink-\(look)-03-row-before")
            XCTAssertTrue(e.until(20) { (self.pictures(e)["copies"] ?? 0) > 0 && self.pictures(e)["waiting"] == 0 }, "the row's picture")
            e.shot("slowlink-\(look)-04-row-after")
            assertStill(before, try places(e), "a row's picture came")

            row.tap()
            let shot = id(e, "media-shot:0")
            XCTAssertTrue(shot.waitForExistence(timeout: 10), "the opened card's picture")
            e.settled(shot)
            let had = pictures(e)["copies"] ?? 0
            let box = shot.frame, words = try places(e)
            e.shot("slowlink-\(look)-05-card-before")
            XCTAssertTrue(e.until(20) { (self.pictures(e)["copies"] ?? 0) > had && self.pictures(e)["waiting"] == 0 }, "the card's picture")
            _ = e.until(0.6) { false }
            e.shot("slowlink-\(look)-06-card-after")
            XCTAssertEqual(shot.frame, box, "the card's box is the same")
            assertStill(words, try places(e), "an opened call's picture came")
            XCTAssertEqual(pictures(e)["wholes"], 0, "copies only")
            e.app.terminate()
        }
    }

    @MainActor
    func test03TheGalleryFetchesWhatIsNear() async throws {
        for look in ["light", "dark"] {
            let e = try E2E(self)
            let sid = try await workday(e)
            open(e, sid, ["-XbinAppearance", look, "-XbinCopyDelay", "4000"])
            openGallery(e)
            let older = id(e, "media-older")
            let cells = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "media-item:"))
            XCTAssertTrue(cells.firstMatch.waitForExistence(timeout: 10), "a cell")
            for _ in 0..<20 where cells.count < 6 {
                guard older.exists else { break }
                if !e.hittableInWindow(older) { e.app.swipeUp(velocity: .slow) }
                if older.isEnabled { older.tap() }
                _ = e.until(1) { older.exists && older.isEnabled }
            }
            // (the cells that just came: their pictures are on their way)
            e.settled(cells.element(boundBy: max(0, cells.count - 1)))
            XCTAssertTrue(id(e, "media-done").exists, "the gallery")
            let before = try places(e)
            e.shot("slowlink-\(look)-07-gallery-before")
            XCTAssertTrue(e.until(60) { self.pictures(e)["waiting"] == 0 }, "the pictures near the view")
            _ = e.until(0.6) { false }
            e.shot("slowlink-\(look)-08-gallery-after")
            assertStill(before, try places(e), "the gallery's pictures came")
            let p = pictures(e)
            note("gallery (\(look)): \(cells.count) cells, \(p)")
            XCTAssertEqual(p["wholes"], 0, "copies only")
            XCTAssertLessThan(p["bytes"] ?? .max, (p["copies"] ?? 0) * 40_960 + 1, "at most 40 KB each")
            e.app.terminate()
        }
    }

    @MainActor
    func test04LargeStartsFromTheCopy() async throws {
        for look in ["light", "dark"] {
            let e = try E2E(self)
            let sid = try await workday(e)
            open(e, sid, ["-XbinAppearance", look, "-XbinWholeDelay", "7000"])
            let row = shotRow(e)
            openGallery(e) // (it reads older pictures, to turn to)
            let done = id(e, "media-done")
            XCTAssertTrue(done.waitForExistence(timeout: 10), "the gallery")
            XCTAssertTrue(e.until(20) { e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "media-item:")).count > 2 }, "its first view filled by itself")
            XCTAssertTrue(e.until(20) { self.pictures(e)["waiting"] == 0 }, "…with copies")
            done.tap()
            XCTAssertTrue(done.waitForNonExistence(timeout: 10), "closed")
            XCTAssertTrue(e.until(20) { (self.pictures(e)["copies"] ?? 0) > 0 && self.pictures(e)["waiting"] == 0 }, "the row's picture")
            row.tap()
            let shot = id(e, "media-shot:0")
            XCTAssertTrue(shot.waitForExistence(timeout: 10), "the opened card's picture")
            for _ in 0..<3 where !e.hittableInWindow(shot) { e.app.swipeUp(velocity: .slow) }
            XCTAssertTrue(e.until(20) { self.pictures(e)["waiting"] == 0 }, "…its copy")
            shot.tap()
            let picture = id(e, "media-large-picture"), way = id(e, "media-large-progress")
            XCTAssertTrue(picture.waitForExistence(timeout: 10), "the copy, large at once")
            XCTAssertTrue(way.exists, "the picture is on its way")
            XCTAssertEqual(pictures(e)["wholes"], 0)
            e.settled(picture)
            let at = picture.frame
            e.shot("slowlink-\(look)-09-large-on-its-way")
            XCTAssertTrue(e.until(30) { self.pictures(e)["wholes"] == 1 && !way.exists }, "the picture itself")
            XCTAssertEqual(picture.frame, at, "in the same place")
            e.shot("slowlink-\(look)-10-large")
            let elder = id(e, "media-elder")
            XCTAssertTrue(e.until(10) { elder.exists && elder.isEnabled }, "an older one beside it")
            elder.tap()
            let turned = e.until(10) { picture.exists && !picture.label.contains("step-40.png") }
            XCTAssertTrue(turned, "the older one: \(picture.exists ? picture.label : "none")")
            XCTAssertTrue(way.exists, "from its copy, the picture on its way")
            XCTAssertEqual(pictures(e)["wholes"], 1)
            e.app.terminate()
        }
    }

    /// How much of the screen is of a colour: the board's teal (the picture) or orange (its small copy).
    @MainActor private func share(_ e: E2E, teal: Bool) -> Double {
        #if canImport(UIKit)
        guard let cg = XCUIScreen.main.screenshot().image.cgImage else { return 0 }
        let n = 60
        var px = [UInt8](repeating: 0, count: n * n * 4)
        CGContext(data: &px, width: n, height: n, bitsPerComponent: 8, bytesPerRow: n * 4, space: CGColorSpace(name: CGColorSpace.sRGB)!,
                  bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue)?.draw(cg, in: CGRect(x: 0, y: 0, width: n, height: n))
        let hits = stride(from: 0, to: px.count, by: 4).count { i in
            let (r, g, b) = (Int(px[i]), Int(px[i + 1]), Int(px[i + 2]))
            return teal ? r < 90 && g > 80 && b > 80 && abs(g - b) < 50 : r > 150 && g > 70 && g < 150 && b < 90
        }
        return Double(hits) / Double(n * n)
        #else
        return 0
        #endif
    }

    @MainActor
    func test05ATilesPictureTakesItsCopysPlace() async throws {
        let e = try E2E(self)
        guard try await e.server.components().contains("apps/pictures") else { throw XCTSkip("no apps/pictures on this xbind (e2e-xbind.sh start)") }
        e.app.launchArguments += ["-XbinAppearance", "light"]
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/pictures")!)
        let under = e.app.staticTexts["Under the board"], board = e.app.descendants(matching: .any).matching(NSPredicate(format: "label == %@", "The board")).firstMatch
        XCTAssertTrue(under.waitForExistence(timeout: 30), "the tile's view")
        XCTAssertTrue(e.app.staticTexts["image 2, message 3"].exists, "this app has both revisions")
        XCTAssertTrue(e.until(5) { self.share(e, teal: false) > 0.03 }, "the small copy in the box")
        let box = board.frame, words = under.frame
        XCTAssertLessThan(abs(box.width / box.height - 16.0 / 9.0), 0.02, "the picture's shape: \(box)")
        e.shot("slowlink-11-tile-copy")
        board.tap() // the viewer (Quick Look), on the copy: as large as the picture will be
        XCTAssertTrue(e.until(10) { self.share(e, teal: false) > 0.1 && !under.isHittable }, "the viewer is open, on the copy")
        let copy = share(e, teal: false)
        e.shot("slowlink-12-viewer-copy")
        XCTAssertTrue(e.until(20) { self.share(e, teal: true) > 0.1 }, "the picture takes its place there")
        XCTAssertLessThan(abs(share(e, teal: true) - copy), 0.02, "…in the same box")
        e.shot("slowlink-13-viewer")
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.5, dy: 0.5)).tap() // (its bar comes with a tap)
        _ = e.until(1.5) { false }
        e.app.coordinate(withNormalizedOffset: CGVector(dx: 0.09, dy: 0.095)).tap()
        XCTAssertTrue(e.until(10) { under.exists && under.isHittable }, "back in the tile")
        XCTAssertTrue(e.app.staticTexts["the picture is there"].exists)
        XCTAssertTrue(e.until(5) { self.share(e, teal: false) == 0 }, "the picture in the tile's box too")
        e.shot("slowlink-14-tile")
        XCTAssertEqual(board.frame, box)
        XCTAssertEqual(under.frame, words, "nothing moved")
        e.app.terminate()
    }
}
