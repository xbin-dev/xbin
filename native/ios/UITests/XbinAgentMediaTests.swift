#if canImport(UIKit)
import UIKit
#endif
import XCTest

/// The images an agent read, in the app (D398), against the e2e xbind's fake
/// agent and its "media" scripts (sdk/acp/acptest/media.go: each adapter's
/// shape of an image read).
/// - test01: an image read's row ends with its thumbnail and size; opened,
///   its card is the picture, its facts and "As the agent saw it"; a tap
///   shows it large, with the older and the newer and its actual size. A
///   read that reported a path alone says so and offers the tile's file as
///   it is now — shown as that, or not there; an SVG said to be a PNG is
///   never drawn.
/// - test02: Recent media beside Diagnose context: its filters, one large,
///   Go to the call (a sub-agent's, inside its card). In light and dark.
/// - test03: thirty 2 MB pictures: the gallery's Load older reaches them,
///   and the app's memory stays bounded.
/// - test04: the largest text: the picture is under the title, every button in reach.
/// - test05: the agent template's native view: the size on a call's card,
///   the picture at the version it saw, Recent media, one large, the older
///   one a swipe away, the call that looked at it in full.
/// - test06: Load older, page by page, and Go to a call far above.
/// - test07: a sub-agent that is a session of its own; a past session.
/// Shots: `media-<light|dark>-NN-<what>.png`.
final class XbinAgentMediaTests: XCTestCase {
    static let tile = "apps/welcome"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: helpers

    @MainActor private func id(_ e: E2E, _ name: String) -> XCUIElement { e.app.descendants(matching: .any).matching(identifier: name).firstMatch }
    @MainActor private func starting(_ e: E2E, _ prefix: String) -> XCUIElement {
        e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", prefix)).firstMatch
    }

    /// A call's row, by its title: the card's header button.
    @MainActor private func row(_ e: E2E, _ title: String) -> XCUIElement {
        e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@", title)).firstMatch
    }

    /// Scrolls the transcript until `x` can be tapped.
    @MainActor private func reveal(_ e: E2E, _ x: XCUIElement, up: Bool = true, file: StaticString = #filePath, line: UInt = #line) {
        for _ in 0..<14 {
            if x.exists, e.hittableInWindow(x) { return }
            if up { e.app.swipeDown(velocity: .slow) } else { e.app.swipeUp(velocity: .slow) }
        }
        XCTAssertTrue(x.exists && e.hittableInWindow(x), "in reach: \(x)", file: file, line: line)
    }

    /// A session whose agent looked at its pictures, open in the app.
    @MainActor private func session(_ e: E2E, _ prompt: String, said: String, args: [String] = []) async throws -> String {
        let s = e.server
        let sid = try await s.startAgent(cwd: Self.tile)
        addTeardownBlock { await s.end(sid) }
        try await s.prompt(sid, prompt)
        let ended = try await s.waitForTurnEnd(sid, timeout: 120)
        XCTAssertTrue(ended, "the fake agent looked at its pictures")
        e.app.launchArguments += args
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(sid)")!)
        XCTAssertTrue(e.containing(said).waitForExistence(timeout: 60), "the agent's last line")
        return sid
    }

    @MainActor private func openMenu(_ e: E2E, _ item: String, file: StaticString = #filePath, line: UInt = #line) {
        let more = e.app.buttons.matching(NSPredicate(format: "label == %@ OR identifier == %@", "More", "ellipsis.circle")).firstMatch
        XCTAssertTrue(more.waitForExistence(timeout: 20), "the agent's ⋯", file: file, line: line)
        more.tap()
        let b = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", item)).firstMatch
        XCTAssertTrue(b.waitForExistence(timeout: 10), "\(item) in the menu", file: file, line: line)
        b.tap()
    }

    /// A small PNG in the tile, where the fake agent's Codex says it read one.
    @MainActor private func seedLogo(_ s: E2EServer) async throws {
        #if canImport(UIKit)
        let png = UIGraphicsImageRenderer(size: CGSize(width: 64, height: 40), format: { let f = UIGraphicsImageRendererFormat(); f.scale = 1; return f }()).pngData { c in
            UIColor.systemIndigo.setFill()
            c.fill(CGRect(x: 0, y: 0, width: 64, height: 40))
            UIColor.white.setFill()
            c.fill(CGRect(x: 12, y: 12, width: 40, height: 16))
        }
        _ = try await s.shell(Self.tile, "mkdir -p design && printf %s \(png.base64EncodedString()) | base64 -d > design/logo.png")
        #endif
    }

    // MARK: tests

    @MainActor
    func test01TheRowTheCardAndLarge() async throws {
        let e = try E2E(self)
        try await seedLogo(e.server)
        _ = try await session(e, "media", said: "media: looked at them", args: ["-XbinAppearance", "light"])

        // Claude Code's: the picture came with the call
        let first = row(e, "Read shots/board-before.png")
        reveal(e, first)
        XCTAssertTrue(first.label.contains("picture, 1600 by 900"), "the row says its picture and its size: \(first.label)")
        e.shot("media-light-01-rows")
        first.tap()
        let shot = id(e, "media-shot:0")
        XCTAssertTrue(shot.waitForExistence(timeout: 10), "the opened card is the picture")
        XCTAssertTrue(e.containing("As the agent saw it").exists, "…as the agent saw it")
        XCTAssertTrue(e.containing("PNG, 1600 × 900").exists, "…with its facts")
        XCTAssertLessThanOrEqual(shot.frame.height, 262, "at most 260 points tall")
        _ = e.until(1.5) { false }
        e.shot("media-light-02-card")

        // large: the older and the newer, its actual size, and back
        shot.tap()
        let place = id(e, "media-place")
        XCTAssertTrue(place.waitForExistence(timeout: 10), "large, among the conversation's")
        let picture = id(e, "media-large-picture")
        XCTAssertTrue(picture.waitForExistence(timeout: 10), "the picture, large")
        XCTAssertTrue(picture.label.contains("shots/board-before.png, 1600 by 900, read") && picture.label.contains("As the agent saw it"), picture.label)
        let fitted = picture.frame.width
        XCTAssertLessThanOrEqual(fitted, e.app.windows.firstMatch.frame.width + 1, "the whole picture fits")
        e.shot("media-light-03-large")
        id(e, "media-actual").tap()
        XCTAssertTrue(e.until(5) { abs(picture.frame.width - 1600) < 4 }, "its actual size: \(picture.frame)")
        e.shot("media-light-04-actual")
        id(e, "media-actual").tap()
        XCTAssertTrue(e.until(5) { abs(picture.frame.width - fitted) < 2 }, "and the whole again: \(picture.frame)")
        picture.doubleTap()
        XCTAssertTrue(e.until(5) { picture.frame.width > fitted * 1.5 || abs(picture.frame.width - 1600) < 4 }, "a double tap zooms: \(picture.frame)")
        picture.doubleTap()
        XCTAssertTrue(e.until(5) { abs(picture.frame.width - fitted) < 2 }, "and back: \(picture.frame)")
        XCTAssertEqual(place.label, "4 of 4", "the oldest of the four with a picture")
        XCTAssertFalse(id(e, "media-elder").isEnabled, "nothing older")
        id(e, "media-newer").tap()
        XCTAssertTrue(e.until(5) { place.label == "3 of 4" && self.id(e, "media-large-picture").label.contains("board-after.jpg") }, "Newer: \(place.label)")
        // fitted, a swipe turns too: to the left is older
        let stage = id(e, "media-large-picture")
        XCTAssertTrue(stage.waitForExistence(timeout: 5), "the newer picture")
        stage.swipeLeft()
        XCTAssertTrue(e.until(5) { place.label == "4 of 4" }, "a swipe to the older: \(place.label)")
        id(e, "media-large-done").tap()
        XCTAssertTrue(first.waitForExistence(timeout: 10), "back on the transcript")

        // Codex's: the path alone, and the tile's file as it is now
        first.tap() // (folded again)
        let codex = row(e, "View Image")
        reveal(e, codex, up: false)
        codex.tap()
        XCTAssertTrue(e.containing("Only the path was reported, not the picture.").waitForExistence(timeout: 10), "a path alone is said")
        XCTAssertFalse(id(e, "media-shot:0").exists, "…and nothing passed off as seen")
        e.shot("media-light-05-path-alone")
        let now = id(e, "media-open-now")
        reveal(e, now, up: false)
        now.tap()
        XCTAssertTrue(id(e, "media-shot:0").waitForExistence(timeout: 15), "the tile's file")
        XCTAssertTrue(e.containing("The file as it is now").exists, "…said to be the file as it is now")
        XCTAssertFalse(e.containing("As the agent saw it").exists, "…never what the agent saw")
        e.shot("media-light-06-file-now")
        codex.tap()

        // the xbin Agent's: its file isn't there
        let xbin = row(e, "Read design/icon.png")
        reveal(e, xbin, up: false)
        xbin.tap()
        let ask = id(e, "media-open-now")
        reveal(e, ask, up: false)
        ask.tap()
        XCTAssertTrue(e.containing("The file is not there now").waitForExistence(timeout: 15), "a file that isn't there says so")
        xbin.tap()

        // an SVG said to be a PNG
        let svg = row(e, "Read design/trap.png")
        reveal(e, svg, up: false)
        XCTAssertFalse(svg.label.contains("picture"), "no thumbnail: \(svg.label)")
        svg.tap()
        XCTAssertTrue(e.containing("The picture is of a type not drawn here").waitForExistence(timeout: 10), "it is never drawn")
        XCTAssertFalse(id(e, "media-shot:0").exists)
    }

    @MainActor
    func test02RecentMedia() async throws {
        let e = try E2E(self)
        for look in ["light", "dark"] {
            _ = try await session(e, "media", said: "media: looked at them", args: ["-XbinAppearance", look])
            e.shot("media-\(look)-10-transcript")
            openMenu(e, "Recent media")
            let filter = id(e, "media-filter")
            XCTAssertTrue(filter.waitForExistence(timeout: 15), "both this agent's and a sub-agent's: the filters")
            let words = filter.buttons.allElementsBoundByIndex.map(\.label)
            XCTAssertEqual(words, ["All 6", "This agent 4", "Sub-agents 2"])
            let items = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "media-item:"))
            XCTAssertEqual(items.count, 4, "four pictures; two paths alone")
            let newest = items.element(boundBy: 0).label
            XCTAssertTrue(newest.hasPrefix("shots/minimized.png, 900 by 1400, read") && newest.contains("by Sub-agent: check floats"), "newest first: \(newest)")
            _ = e.until(1.5) { false } // its pictures drawn
            e.shot("media-\(look)-11-gallery")
            filter.buttons["Sub-agents 2"].tap()
            XCTAssertTrue(e.until(5) { items.count == 2 }, "the sub-agent's two: \(items.count)")
            filter.buttons["This agent 4"].tap()
            XCTAssertTrue(e.until(5) { items.count == 2 }, "this agent's two pictures, and two paths")
            filter.buttons["All 6"].tap()
            XCTAssertTrue(e.until(5) { items.count == 4 })
            // the sub-agent's, large; then its call, inside the card it is in
            items.element(boundBy: 1).tap()
            XCTAssertTrue(id(e, "media-large-picture").waitForExistence(timeout: 10), "one large")
            XCTAssertEqual(id(e, "media-place").label, "2 of 4")
            e.shot("media-\(look)-12-large")
            id(e, "media-goto").tap()
            let call = row(e, "Read shots/float.png")
            XCTAssertTrue(call.waitForExistence(timeout: 15), "the call, in its sub-agent's card")
            XCTAssertFalse(filter.exists, "the gallery is gone")
            XCTAssertTrue(id(e, "media-shot:0").waitForExistence(timeout: 10), "…opened")
            _ = e.until(1.5) { false }
            e.shot("media-\(look)-13-call")
            e.app.terminate()
            e.app.launchArguments.removeLast(2)
        }
    }

    /// Thirty pictures of 2 MB (2.8 MB each in the log). The app's memory
    /// (`phys_footprint`) is read ten times a second from the first screen.
    @MainActor
    func test03ManyLargePictures() async throws {
        let e = try E2E(self)
        let sid = try await session(e, "media big 30 2048", said: "media: 30 big pictures", args: ["-XbinMediaMemory", "YES"])
        func memory() -> (now: Int, peak: Int) {
            let n = id(e, "media-memory").label.split(separator: " ").compactMap { Int($0) }
            return n.count == 2 ? (n[0], n[1]) : (-1, -1)
        }
        let opened = memory()
        // twenty more while the screen follows them
        try await e.server.prompt(sid, "media big 20 2048")
        XCTAssertTrue(e.containing("media: 20 big pictures").waitForExistence(timeout: 90), "they arrive live")
        let live = memory()
        openMenu(e, "Recent media")
        let items = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@", "media-item:"))
        XCTAssertTrue(items.firstMatch.waitForExistence(timeout: 20), "the gallery")
        let older = id(e, "media-older")
        var pages = 0, seen: Set<String> = []
        for _ in 0..<60 {
            for i in items.allElementsBoundByIndex { seen.insert(i.identifier) }
            if older.exists, older.isEnabled, e.hittableInWindow(older) { older.tap(); pages += 1; _ = e.until(20) { !older.exists || older.isEnabled } }
            else if seen.count >= 23, !older.exists { break }
            e.app.swipeUp(velocity: .fast)
        }
        let scrolled = memory()
        // then ten of them large, from the oldest on screen to the newer
        let shown = items.allElementsBoundByIndex.last { e.hittableInWindow($0) }
        try XCTUnwrap(shown, "a picture on screen").tap()
        XCTAssertTrue(id(e, "media-large-picture").waitForExistence(timeout: 20), "one large")
        for _ in 0..<10 where id(e, "media-newer").isEnabled {
            id(e, "media-newer").tap()
            XCTAssertTrue(id(e, "media-large-picture").waitForExistence(timeout: 10))
        }
        let end = memory()
        print("xbin-e2e: memory MB: opened \(opened), twenty more live \(live), gallery of \(seen.count) read in \(pages) more pages \(scrolled), ten large \(end)")
        e.shot("media-20-big")
        XCTAssertGreaterThanOrEqual(seen.count, 20, "the session's pictures were reached: \(seen.count)")
        XCTAssertGreaterThan(end.peak, 0, "the probe reads")
        XCTAssertLessThan(end.peak, 260, "the app's memory stays bounded: fifty of them are 140 MB in the log")
    }

    /// Load older: earlier pages of the log, read for their images alone.
    @MainActor
    func test06LoadOlder() async throws {
        let e = try E2E(self), s = e.server
        let sid = try await s.startAgent(cwd: Self.tile)
        addTeardownBlock { await s.end(sid) }
        for (n, p) in ["media", "long 120", "media"].enumerated() {
            try await s.prompt(sid, p)
            let ended = try await s.waitForTurn(sid, n + 1, timeout: 120)
            XCTAssertTrue(ended, p)
        }
        e.app.launchArguments += ["-XbinAgentPageLimit", "40"]
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(sid)")!)
        XCTAssertTrue(e.containing("media: looked at them").waitForExistence(timeout: 60), "the tail")
        openMenu(e, "Recent media")
        let filter = id(e, "media-filter"), older = id(e, "media-older")
        XCTAssertTrue(filter.buttons["All 6"].waitForExistence(timeout: 15), "the newest look's")
        // (one query for both: the button goes with its last page, and one asked after it went fails the test)
        let ready = e.app.buttons.matching(NSPredicate(format: "identifier == %@ AND enabled == YES", "media-older")).firstMatch
        for _ in 0..<4 where !older.exists || !e.hittableInWindow(older) { e.app.swipeUp() }
        XCTAssertTrue(e.containing("Older events are not loaded.").exists, "said, with Load older")
        e.shot("media-50-older")
        // it has read a few pages by itself, to fill its first view; a press reads on until there are more pictures
        var presses = 0
        while presses < 30, e.until(20, { ready.exists || !older.exists }), ready.exists {
            for _ in 0..<4 where older.exists && !e.hittableInWindow(older) { e.app.swipeUp() }
            guard ready.exists else { break }
            ready.tap()
            presses += 1
            _ = e.until(1) { false }
        }
        print("xbin-e2e: \(presses) presses; \(e.windowState)")
        XCTAssertGreaterThan(presses, 0, "Load older reads on")
        for _ in 0..<6 where !filter.exists || !e.hittableInWindow(filter) { e.app.swipeDown(velocity: .slow) }
        XCTAssertTrue(filter.buttons["All 12"].exists, "both looks: \(filter.buttons.allElementsBoundByIndex.map(\.label))")
        // the oldest's call: its page is read back into the transcript
        for _ in 0..<8 { e.app.swipeUp(velocity: .fast) }
        let oldest = e.app.buttons.matching(NSPredicate(format: "identifier == %@", "media-item:shots/board-before.png")).allElementsBoundByIndex.last { e.hittableInWindow($0) }
        try XCTUnwrap(oldest, "the first look's first").tap()
        XCTAssertTrue(id(e, "media-place").waitForExistence(timeout: 10))
        XCTAssertEqual(id(e, "media-place").label, "8 of 8", "the oldest")
        id(e, "media-goto").tap()
        let there = id(e, "media-shot:0").waitForExistence(timeout: 60)
        e.shot("media-51-its-call")
        XCTAssertTrue(there, "its call, opened, though it was pages above: \(e.windowState)")
        // …and it stays there once the list is at rest and far pages have gone
        _ = e.until(2) { false }
        XCTAssertTrue(row(e, "Read shots/board-before.png").isHittable, "in view: \(e.windowState)")
    }

    /// A sub-agent that is a session of its own (D345): its pictures are in
    /// its parent's gallery, by its name; Go to the call opens its session;
    /// and once both ended, the parent's transcript from history has them.
    @MainActor
    func test07ASubagentsOwnSession() async throws {
        let e = try E2E(self), s = e.server
        // xbin Agent runs on the workspace's models: the e2e's scripted one (e2e-xbind.sh: fakeopenai on the next port)
        let port = try XCTUnwrap(URL(string: s.address)?.port)
        _ = try await s.send("PUT", "/api/xbin/llm/upstreams/e2emedia", json: ["baseURL": "http://127.0.0.1:\(port + 1)/v1", "key": "sk-fake-e2e-media-0000"])
        _ = try await s.send("PUT", "/api/xbin/llm/config", json: ["defaults": ["model": "e2emedia/fake-chat"]])
        _ = try await s.send("PUT", "/api/xbin/agent/prefs", json: ["subagents": ["on": true, "harness": "fake"]])
        addTeardownBlock {
            for x in (try? await s.sessions(cwd: Self.tile)) ?? [] { await s.end(x.id) }
            _ = try? await s.send("PUT", "/api/xbin/agent/prefs", json: ["subagents": NSNull()])
            _ = try? await s.send("DELETE", "/api/xbin/llm/upstreams/e2emedia")
        }
        let made = try JSONSerialization.jsonObject(with: await s.send("POST", "/api/xbin/term/sessions",
                                                                        json: ["kind": "agent", "cwd": Self.tile, "provider": "xbin"])) as? [String: Any]
        let pid = try XCTUnwrap(made?["id"] as? String)
        try await s.prompt(pid, "media")
        let looked = try await s.waitForTurn(pid, 1, timeout: 90)
        XCTAssertTrue(looked, "the parent looked")
        try await s.prompt(pid, #"mcp agent_spawn {"task":"media","label":"Look at them","wait":false}"#)
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(pid)")!)
        XCTAssertTrue(e.containing("from a sub-agent of this session, sent by xbin").waitForExistence(timeout: 90), "the sub-agent is done")
        openMenu(e, "Recent media")
        let filter = id(e, "media-filter")
        XCTAssertTrue(filter.buttons["Sub-agents 8"].waitForExistence(timeout: 30), "its own Task's two, and the session's six: \(filter.buttons.allElementsBoundByIndex.map(\.label))")
        filter.buttons["Sub-agents 8"].tap()
        let its = e.app.buttons.matching(NSPredicate(format: "identifier BEGINSWITH %@ AND label CONTAINS %@", "media-item:", "by Sub-agent: Look at them"))
        XCTAssertTrue(its.firstMatch.waitForExistence(timeout: 10), "by its name")
        _ = e.until(1.5) { false }
        e.shot("media-60-subagent-session")
        its.firstMatch.tap()
        XCTAssertTrue(id(e, "media-goto").waitForExistence(timeout: 10))
        id(e, "media-goto").tap()
        XCTAssertTrue(e.until(30) { !e.containing("from a sub-agent of this session, sent by xbin").exists && e.containing("media: looked at them").exists },
                      "Go to the call opens its session")
        e.shot("media-61-its-session")

        // both over: the past session has them too, the sub-agent's read from its history
        for x in try await s.sessions(cwd: Self.tile) { await s.end(x.id) }
        e.app.terminate()
        e.launch()
        e.ensureWorkspace()
        e.app.open(URL(string: "xbin://\(s.authority)/agent/\(pid)")!)
        XCTAssertTrue(id(e, "agent-history-line").waitForExistence(timeout: 40), "a past session, read-only")
        openMenu(e, "Recent media")
        XCTAssertTrue(filter.buttons["Sub-agents 8"].waitForExistence(timeout: 30), "a past session's: \(filter.buttons.allElementsBoundByIndex.map(\.label))")
        e.shot("media-62-past")
    }

    @MainActor
    func test04TheLargestText() async throws {
        let e = try E2E(self)
        _ = try await session(e, "media", said: "media: looked at them",
                              args: ["-XbinAppearance", "dark", "-UIPreferredContentSizeCategoryName", "UICTContentSizeCategoryAccessibilityXXXL"])
        let first = row(e, "Read shots/board-before.png")
        reveal(e, first)
        e.shot("media-dark-30-largest-row")
        let open = e.app.buttons.matching(identifier: "toolcard-open").firstMatch
        XCTAssertLessThanOrEqual(open.frame.maxX, e.app.windows.firstMatch.frame.width, "the row keeps to the screen, its Open too")
        first.tap()
        let shot = id(e, "media-shot:0")
        reveal(e, shot, up: false)
        e.shot("media-dark-31-largest-card")
        shot.tap()
        XCTAssertTrue(id(e, "media-large-picture").waitForExistence(timeout: 10))
        for b in ["media-newer", "media-elder", "media-actual", "media-goto", "media-large-done"] { XCTAssertTrue(id(e, b).isHittable, "\(b) in reach") }
        e.shot("media-dark-32-largest-large")
        id(e, "media-large-done").tap()
        openMenu(e, "Recent media")
        XCTAssertTrue(starting(e, "media-item:").waitForExistence(timeout: 15))
        _ = e.until(1.5) { false }
        e.shot("media-dark-33-largest-gallery")
    }

    @MainActor
    func test05TheAgentTemplate() async throws {
        let e = try E2E(self), s = e.server
        try await s.prepareAgent()
        let run = try await s.ask("hello", title: "E2E pictures")
        try await s.waitForAnswer(run, "Hello from the fake model.")
        for (i, name) in ["before.png", "after.png"].enumerated() {
            let path = try await s.upload(run, name, Self.board(i))
            try await s.message(run, "look at \(path)")
            let deadline = Date().addingTimeInterval(60)
            while Date() < deadline, try await s.imageRows(run) <= i { try await Task.sleep(for: .milliseconds(300)) }
        }
        // the first file is another by now: the card shows the version it saw
        _ = try await s.upload(run, "before.png", Self.board(2))
        for look in ["light", "dark"] {
            e.app.launchArguments += ["-XbinAppearance", look]
            e.launch()
            e.ensureWorkspace()
            e.app.open(URL(string: "xbin://\(s.authority)/c/apps/agent#c=\(run)")!)
            let card = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", "Look at the picture", "480 × 300")).firstMatch
            e.expect(card, 60, "the call's card says its picture's size")
            card.tap()
            e.expect(e.containing("PNG, 480 × 300"), 20, "opened: the picture's facts")
            XCTAssertTrue(e.containing("As the agent saw it").exists)
            _ = e.until(2) { false }
            e.shot("media-\(look)-40-agtt-card")
            // the pinned task over the conversation keeps the cards' margins
            let pin = e.app.buttons.matching(NSPredicate(format: "label CONTAINS %@ AND label CONTAINS %@", "look at after.png", "+2")).firstMatch
            e.expect(pin, 10, "the pinned task")
            XCTAssertGreaterThanOrEqual(pin.frame.minX, 12)
            XCTAssertLessThanOrEqual(pin.frame.maxX, e.app.windows.firstMatch.frame.maxX - 12)
            let more = e.app.buttons.matching(NSPredicate(format: "label == %@", "More")).allElementsBoundByIndex.last
            more?.tap()
            let item = e.app.buttons.matching(NSPredicate(format: "label BEGINSWITH %@", "Recent media")).firstMatch
            e.expect(item, 10, "Recent media in the conversation's ⋯")
            XCTAssertEqual(item.label, "Recent media 2") // (the menu says how many after the words since D413)
            item.tap()
            // the gallery: a thumbnail each, newest first
            let pics = e.app.descendants(matching: .any).matching(NSPredicate(format: "identifier BEGINSWITH %@", "file:"))
            XCTAssertTrue(e.until(20) { pics.count == 2 }, "its pictures: \(pics.count)")
            _ = e.until(2) { false }
            e.shot("media-\(look)-41-agtt-gallery")
            pics.firstMatch.tap()
            e.expect(e.containing("1 of 2"), 10, "one large, the newest")
            _ = e.until(2) { false }
            e.shot("media-\(look)-42-agtt-large")
            // the older one is a swipe away
            let page = e.app.windows.firstMatch
            page.coordinate(withNormalizedOffset: CGVector(dx: 0.8, dy: 0.45)).press(forDuration: 0.05, thenDragTo: page.coordinate(withNormalizedOffset: CGVector(dx: 0.2, dy: 0.45)), withVelocity: .default, thenHoldForDuration: 0.05)
            e.expect(e.containing("2 of 2"), 10, "the older one")
            // the call that looked at it, in full: how it went, what was asked, the picture
            e.app.buttons["The call"].firstMatch.tap()
            e.expect(e.app.navigationBars["Look at the picture"], 10, "the call")
            XCTAssertTrue(e.containing("before.png").waitForExistence(timeout: 10) && e.containing("As the agent saw it").exists, "what it asked for, and what it saw")
            _ = e.until(2) { false }
            e.shot("media-\(look)-43-agtt-call")
            e.app.terminate()
            e.app.launchArguments.removeLast(2)
        }
    }

    /// A picture of a board, 480 × 300, each `n` another colour.
    private static func board(_ n: Int) -> Data {
        #if canImport(UIKit)
        let f = UIGraphicsImageRendererFormat()
        f.scale = 1
        return UIGraphicsImageRenderer(size: CGSize(width: 480, height: 300), format: f).pngData { c in
            [UIColor.systemIndigo, .systemTeal, .systemPink][n % 3].setFill()
            c.fill(CGRect(x: 0, y: 0, width: 480, height: 300))
            UIColor.white.withAlphaComponent(0.85).setFill()
            for k in 0..<4 { c.fill(CGRect(x: 20 + (k % 2) * 230, y: 20 + (k / 2) * 140, width: 210, height: 120)) }
        }
        #else
        return Data()
        #endif
    }
}

extension E2EServer {
    /// A file into a conversation of apps/agent; the path it has there.
    func upload(_ run: Int, _ name: String, _ data: Data) async throws -> String {
        var r = URLRequest(url: URL(string: address + "/api/apps/agent/runs/\(run)/upload?name=\(name)")!)
        r.httpMethod = "PUT"
        r.httpBody = data
        r.setValue("image/png", forHTTPHeaderField: "Content-Type")
        r.setValue("Bearer \(try await bearer())", forHTTPHeaderField: "Authorization")
        let (d, _) = try await URLSession.shared.data(for: r)
        return try XCTUnwrap((JSONSerialization.jsonObject(with: d) as? [String: Any])?["path"] as? String, String(decoding: d, as: UTF8.self))
    }

    /// How many of a conversation's calls showed the model a picture.
    func imageRows(_ run: Int) async throws -> Int {
        let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/runs/\(run)/view")) as? [String: Any]
        return (o?["messages"] as? [[String: Any]] ?? []).filter { ($0["images"] as? [Any])?.isEmpty == false }.count
    }
}
