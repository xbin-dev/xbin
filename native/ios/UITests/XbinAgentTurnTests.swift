import XCTest

/// A turn of the agent template's from its first moment to its answer, in
/// the app (D425, D426, D428): the scripted model (hack/fakeopenai/ws.go)
/// makes a call, waits, says a word beside another, asks for a third — the
/// e2e agent set to ask before a call — and answers in a paragraph.
///
/// - test01: the live line says what it is at and stays where it is; the
///   approval stands over the message box with all of what would run, while
///   the conversation scrolls; approved, the turn ends as one quiet line and
///   the answer; the line opens to its steps, a step to what came back; then
///   the next message is spoken (the recognizer played: -XbinDictates),
///   accepted and sent.
/// - test02: words of an answer asked about: a quote over the message.
/// - test04: a search's hit, thirty-four turns up: the conversation opens
///   there, and the round button goes back to its end.
/// - test03: light and dark, `turn-<light|dark>-NN-<what>.png`.
final class XbinAgentTurnTests: XCTestCase {
    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    private static let answer = "Nothing is late. The counter has been asked and stands where it stood yesterday, the files are the ones of last week, and the note says so for whoever looks next."
    /// The turn, as the model plays it.
    private static var script: String {
        """
        What is late?
        ws: sleep 2500 ;; file_list {"summary":"List the files"} ;; sleep 3000 ;; note {"$say":"Nothing in the files.","text":"files: none","summary":"Note what the files say"} ;; sleep 3000 ;; xbin_call {"method":"GET","path":"/api/apps/counter/count","summary":"Ask the counter"} ;; answer {"text":"\(answer)"}
        """
    }

    /// The e2e agent asks before a call that leaves it; as it was, afterwards.
    @MainActor private func asksFirst(_ s: E2EServer) async throws {
        _ = try await s.send("PATCH", "/api/apps/agent/config", json: ["approve": true])
        addTeardownBlock { _ = try? await s.send("PATCH", "/api/apps/agent/config", json: ["approve": false]) }
    }

    @MainActor private func open(_ e: E2E, _ id: Int, said: String = "Hello from the fake model.") {
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.app.open(URL(string: "xbin://\(e.server.authority)/c/apps/agent#c=\(id)")!)
        e.expect(e.said(said), 60, "the conversation")
    }

    /// The last turn's line.
    @MainActor private func line(_ e: E2E) -> XCUIElement {
        let all = e.app.buttons.matching(identifier: "steps")
        return all.count > 1 ? all.element(boundBy: all.count - 1) : all.firstMatch
    }

    @MainActor private func dock(_ e: E2E) -> XCUIElement { e.app.descendants(matching: .any)["dock"].firstMatch }

    @MainActor
    func test01FromTheFirstMomentToTheAnswer() async throws {
        let e = try E2E(self), s = e.server
        try await s.prepareAgent()
        try await asksFirst(s)
        let id = try await s.ask("hello", title: "E2E turn")
        try await s.waitForAnswer(id, "Hello from the fake model.")
        e.app.launchArguments += ["-XbinDictates", "what else is there"]
        open(e, id)
        try await s.message(id, Self.script)
        let live = e.app.buttons.matching(NSPredicate(format: "identifier == 'steps' AND label CONTAINS 'working'")).firstMatch
        e.expect(live, 20, "the live line, at once")
        e.shot("turn-01-live")
        var words: Set<String> = [], heights: Set<Int> = []
        let waits = dock(e)
        let until = Date().addingTimeInterval(25)
        while Date() < until, !waits.exists {
            // (its words and its height of one moment: it asks for approval at any time, and is no live line then)
            guard live.exists, let now = try? live.snapshot() else { continue }
            words.insert(now.label)
            heights.insert(Int(now.frame.height.rounded()))
        }
        print("agent-turn: the live line said \(words.count) things, high \(heights)")
        XCTAssertGreaterThan(words.count, 1, "it says what it is at")
        XCTAssertEqual(heights.count, 1, "as high as it was")

        // what waits, over the box: the call whole, whatever is scrolled
        e.expect(waits, 20, "the approval, docked")
        XCTAssertTrue(e.containing("Ask the counter").exists, "what it is for")
        XCTAssertTrue(e.containing("GET /api/apps/counter/count").exists, "all of what would run")
        e.shot("turn-02-approval")
        e.app.swipeDown()
        let approve = e.app.buttons["Approve"]
        XCTAssertTrue(e.until(10) { approve.exists && approve.isHittable }, "it stays while the conversation scrolls")
        approve.tap()
        XCTAssertTrue(waits.waitForNonExistence(timeout: 5), "answered: it goes at once")

        // the answer, and one line for the work
        e.expect(e.said("Nothing is late."), 30, "the answer")
        let done = line(e)
        XCTAssertTrue(e.until(20) { done.label.contains("Worked for") && done.label.contains("3 steps") }, "how long it took and how many: \(done.label)")
        let glyphs = e.app.buttons.matching(NSPredicate(format: "identifier == 'message-glyph' AND label == 'Copy as Markdown'"))
        XCTAssertTrue(e.until(10) { glyphs.count >= 1 }, "what to do with it, under it")
        e.shot("turn-03-answer")
        for _ in 0..<2 where !e.hittableInWindow(done) { e.app.swipeDown() }
        e.settled(done)
        let at = done.frame.origin
        done.tap()
        let step = e.agentStep("Noted what the files say")
        e.expect(step, 10, "its steps, each by what it did")
        XCTAssertTrue(e.agentStep("Listed the files").exists && e.containing("Nothing in the files.").exists, "…and what was said on the way")
        e.settled(done)
        XCTAssertLessThan(abs(done.frame.minY - at.y), 2, "opened under the finger")
        e.shot("turn-04-steps")
        step.tap()
        XCTAssertTrue(e.containing("text: files: none").waitForExistence(timeout: 10), "a step opens to what it was asked")
        e.settled(done)
        XCTAssertLessThan(abs(done.frame.minX - at.x), 1, "…and nothing goes sideways for it")
        XCTAssertLessThan(abs(done.frame.minY - at.y), 2, "…nor up or down")
        e.shot("turn-05-a-step")

        // spoken: heard by the app, sent once the person says so
        e.app.buttons["Dictate"].tap()
        let accept = e.app.buttons.matching(identifier: "composer-dictation-done").firstMatch
        XCTAssertTrue(e.until(10) { e.containing("what else is there").exists }, "the words as they are heard")
        e.expect(accept, 5, "use these words")
        e.shot("turn-06-heard")
        accept.tap()
        let send = e.app.buttons["Send"]
        XCTAssertTrue(e.until(10) { send.exists && send.isEnabled }, "in the box, not sent")
        let before = try await s.said(id, "what else is there")
        XCTAssertFalse(before, "nothing is sent before Send")
        e.tapAfterTyping(send)
        e.expect(e.said("ok: what else is there"), 60, "answered")
    }

    @MainActor
    func test02AskedAbout() async throws {
        let e = try E2E(self), s = e.server
        try await s.prepareAgent()
        // (words the scripted model has no answer of its own for: the quote goes along with the question)
        let words = "ok: a pelican came by"
        let id = try await s.ask("a pelican came by", title: "E2E quote")
        try await s.waitForAnswer(id, words)
        open(e, id, said: words)
        e.app.buttons.matching(NSPredicate(format: "identifier == 'message-glyph' AND label == 'Quote'")).allElementsBoundByIndex.last?.tap()
        XCTAssertTrue(e.app.keyboards.firstMatch.waitForExistence(timeout: 10), "the caret is in the box")
        let box = e.app.textViews.firstMatch
        XCTAssertTrue(e.until(5) { (box.value as? String ?? "").hasPrefix("> \(words)") }, "the words quoted: \(box.value ?? "")")
        box.typeText("quick")
        e.tapAfterTyping(e.app.buttons["Send"])
        e.expect(e.said("Quick answer."), 60, "answered")
        XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "message-quote").firstMatch.exists, "what it was about, over the message")
        e.shot("turn-07-quoted")
    }

    @MainActor
    func test03Gallery() async throws {
        let server = try XCTUnwrap(E2EServer.fromEnvironment())
        try await server.prepareAgent()
        try await asksFirst(server)
        for mode in ["light", "dark"] {
            let id = try await server.ask("hello", title: "E2E turn \(mode)")
            try await server.waitForAnswer(id, "Hello from the fake model.")
            let e = try E2E(self)
            var n = 0
            func shot(_ what: String) { n += 1; e.shot(String(format: "turn-%@-%02d-%@", mode, n, what)) }
            e.app.launchArguments += ["-XbinAppearance", mode]
            open(e, id)
            try await server.message(id, Self.script)
            _ = e.app.buttons.matching(NSPredicate(format: "identifier == 'steps' AND label CONTAINS 'working'")).firstMatch.waitForExistence(timeout: 20)
            _ = e.until(4) { false }
            shot("live")
            e.expect(dock(e), 30, "the approval")
            _ = e.until(1) { false }
            shot("approval")
            e.app.buttons["Approve"].tap()
            e.expect(e.said("Nothing is late."), 30, "the answer")
            _ = e.until(2) { false }
            shot("answer")
            line(e).tap()
            _ = e.until(1) { false }
            shot("steps")
            e.agentDetails()
            _ = e.until(1) { false }
            shot("details")
            e.app.terminate()
        }
    }

    @MainActor
    func test04OpenedWhereItWasFound() async throws {
        let e = try E2E(self), s = e.server
        try await s.prepareAgent()
        let id = try await s.ask("a pelican came by", title: "E2E found")
        try await s.waitForAnswer(id, "ok: a pelican came by")
        // (more than a page of messages: its place has to be read)
        for i in 1...34 {
            try await s.message(id, "and then \(i)")
            try await s.waitForAnswer(id, "ok: and then \(i)")
        }
        e.launch()
        e.ensureWorkspace()
        e.goHome()
        e.openAgent()
        let row = e.agentRow("E2E found")
        e.backToList(row)
        e.expect(row, 60, "the list")
        let field = e.app.searchFields["Search"] // (Home, kept aside, has "Search tiles")
        if !field.waitForExistence(timeout: 3) { e.app.buttons.matching(NSPredicate(format: "label == 'Search'")).firstMatch.tap() }
        e.expect(field, 10, "the search field")
        field.tap()
        field.typeText("pelican")
        XCTAssertTrue(e.until(20) { row.exists && (row.label.contains("pelican") || e.containing("a pelican came by").exists) }, "found by what was said in it: \(row.label)")
        row.tap()
        let found = e.said("ok: a pelican came by")
        XCTAssertTrue(e.until(30) { e.hittableInWindow(found) }, "open where it was said")
        XCTAssertFalse(e.said("ok: and then 34").exists, "not at its end")
        e.shot("turn-08-found")
        let back = e.app.buttons["transcript-jump"].firstMatch
        e.expect(back, 10, "the way back to the end")
        back.tap()
        let last = e.said("ok: and then 34")
        XCTAssertTrue(e.until(30) { e.hittableInWindow(last) }, "at the end")
    }
}

extension E2EServer {
    /// Whether the conversation holds a message with `text`.
    func said(_ id: Int, _ text: String) async throws -> Bool {
        let o = try JSONSerialization.jsonObject(with: await send("GET", "/api/apps/agent/runs/\(id)")) as? [String: Any]
        return (o?["messages"] as? [[String: Any]] ?? []).contains { ($0["content"] as? String ?? "").contains(text) }
    }
}
