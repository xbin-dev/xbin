import XCTest

/// xbin's own slash commands in the app's Agent tab (D316), a start that
/// fails (D315) and a session refused at a limit (D320), end to end on a
/// simulator against the e2e xbind and its fake coding agent (native/
/// AGENTS.md → "The UI tests against a real xbind"). The fake advertises
/// review, compact and init; its `commands a,b` prompt advertises exactly
/// that list from then on (so a test can take /compact away), `stall` runs
/// a turn until it is stopped, and `run: <cmd>` runs a command in the
/// session's sandbox — which can leave ~/.fakeacp/start-dies, so the next
/// start of the fake fails once, after a pause (sdk/acp/acptest).
///
/// Each test runs light and dark (`-XbinAppearance`) and leaves
/// `cmd-<light|dark>-NN-<what>.png`.
final class XbinAgentCommandsTests: XCTestCase {
    static let tile = "apps/welcome"
    static let fakeName = "Fake agent (tests)"

    override func setUpWithError() throws {
        continueAfterFailure = false
        try XCTSkipIf(E2EServer.fromEnvironment() == nil,
                      "XBIN_E2E_URL / _USER / _PASSWORD unset: no xbind to test against (native/AGENTS.md → Mac mini)")
    }

    // MARK: the flows

    /// Typing "/" lists xbin's commands with the agent's (the agent's own
    /// /compact in xbin's place, one xbin's command can't run now with
    /// why); /help is drawn here and sends nothing; "/etc/hosts is broken"
    /// is a message.
    @MainActor
    func test01MenuHelpAndAMessage() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await endEverything(e)
            let input = try start(e, mode: mode)
            input.tap()
            input.typeText("/")
            let menu = e.app.descendants(matching: .any).matching(identifier: "agent-slash-menu").firstMatch
            XCTAssertTrue(menu.waitForExistence(timeout: 20), "typing / opens the menu")
            for n in ["clear", "stop", "model", "mode", "effort", "help"] {
                XCTAssertTrue(e.app.buttons["slash:xbin:\(n)"].waitForExistence(timeout: 10), "xbin's /\(n) in the menu")
            }
            XCTAssertTrue(e.until(30) { e.app.buttons["slash:agent:compact"].exists && e.app.buttons["slash:agent:review"].exists },
                          "the agent's own commands beside xbin's (its /compact in xbin's place)")
            XCTAssertFalse(e.app.buttons["slash:xbin:compact"].exists, "xbin's /compact gives way to the agent's")
            XCTAssertTrue(e.app.buttons["slash:xbin:stop"].label.contains("nothing is running"), "a command that can't run now says why")
            XCTAssertTrue(e.app.buttons["slash:xbin:clear"].label.contains("xbin"), "xbin's rows wear the xbin tag")
            shot(e, mode, 1, "menu")

            input.typeText("help")
            e.tapAfterTyping(e.app.buttons["Send"])
            let help = e.app.descendants(matching: .any).matching(identifier: "agent-help").firstMatch
            XCTAssertTrue(help.waitForExistence(timeout: 10), "/help shows the commands here")
            // (the sheet opens at its medium height: its first rows — the agent's own /compact, then xbin's /clear — are in view)
            XCTAssertTrue(e.element("help:compact").waitForExistence(timeout: 5) && e.element("help:clear").exists, "the agent's and xbin's rows")
            XCTAssertTrue(e.element("help:clear").label.contains("xbin"), "xbin's wear the tag")
            shot(e, mode, 2, "help")
            // its last line, under the rows: the sheet scrolled to its end
            let escape = e.containing("A message that starts with // or a space is sent as it is.")
            for _ in 0..<4 where !escape.exists { e.app.swipeUp() }
            XCTAssertTrue(escape.waitForExistence(timeout: 5), "the line about //")
            e.tapSheetDone()
            XCTAssertTrue(e.until(10) { !help.exists }, "Done closes it")

            send(e, input, "/etc/hosts is broken")
            XCTAssertTrue(e.containing("echo: /etc/hosts is broken").waitForExistence(timeout: 60), "/etc/hosts is broken goes to the agent as a message")
            let id = try await Self.agentSession(e.server)
            let log = try await e.server.eventsText(session: id)
            XCTAssertFalse(log.contains("/help"), "nothing of /help reached the agent")
            try await endEverything(e)
            e.app.terminate()
        }
    }

    /// /compact where the agent advertises none is refused in words and
    /// nothing is sent; with its own /compact advertised again it goes to
    /// the agent as text.
    @MainActor
    func test02CompactIsTheAgentsOwn() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await endEverything(e)
            let input = try start(e, mode: mode)
            send(e, input, "commands review,init")
            XCTAssertTrue(e.containing("commands: review,init").waitForExistence(timeout: 60), "the fake advertises review and init only")
            send(e, input, "/compact")
            let said = e.app.descendants(matching: .any).matching(identifier: "agent-said").firstMatch
            XCTAssertTrue(said.waitForExistence(timeout: 10), "the line that says what came of it")
            XCTAssertTrue(e.containing("\(Self.fakeName) has no /compact").exists, "…in words: the agent has no /compact")
            XCTAssertTrue((input.value as? String ?? "").contains("/compact"), "a command that can't run keeps its text in the box")
            shot(e, mode, 3, "compact-refused")
            let id = try await Self.agentSession(e.server)
            let log = try await e.server.eventsText(session: id)
            XCTAssertFalse(log.contains("echo: /compact"), "nothing was sent")
            clearBox(input)

            send(e, input, "commands review,compact,init")
            XCTAssertTrue(e.containing("commands: review,compact,init").waitForExistence(timeout: 60), "the fake's /compact again")
            send(e, input, "/compact")
            XCTAssertTrue(e.containing("echo: /compact").waitForExistence(timeout: 60), "the agent's own /compact is sent to it as text")
            try await endEverything(e)
            e.app.terminate()
        }
    }

    /// /clear: a new session of the same agent in this one's place (the
    /// tab follows it), the old one ended and in History; refused while a
    /// turn runs, /stop stops it.
    @MainActor
    func test03ClearStartsOverInPlace() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await endEverything(e)
            let input = try start(e, mode: mode)
            send(e, input, "hello before clear")
            XCTAssertTrue(e.containing("echo: hello before clear").waitForExistence(timeout: 60), "the first session answers")
            let old = try await Self.agentSession(e.server)

            send(e, input, "/clear")
            XCTAssertTrue(e.containing("this one is ended and kept in History").waitForExistence(timeout: 10), "/clear says what it does")
            var new = ""
            await e.eventually("a new fake session in the old one's place", timeout: 60) {
                let agents = try await e.server.sessions(cwd: Self.tile).filter { $0.kind == "agent" }
                guard agents.count == 1, let s = agents.first, s.id != old, s.provider == "fake" else { return false }
                new = s.id
                return true
            }
            await e.eventually("the old session in History", timeout: 30) { try await e.server.agentHistory(cwd: Self.tile).contains(old) }
            XCTAssertEqual(e.sessionTabs.count, 1, "one tab: the new session took the old one's place")
            send(e, input, "hello after clear")
            XCTAssertTrue(e.containing("echo: hello after clear").waitForExistence(timeout: 60), "the screen follows the new session")
            let newLog = try await e.server.eventsText(session: new)
            XCTAssertTrue(newLog.contains("hello after clear"), "…which got the message")
            shot(e, mode, 4, "cleared")

            send(e, input, "stall here")
            XCTAssertTrue(e.app.buttons["Stop"].waitForExistence(timeout: 60), "a turn runs")
            send(e, input, "/clear")
            XCTAssertTrue(e.containing("/clear: a turn is running: /stop it first").waitForExistence(timeout: 10), "/clear is refused while a turn runs")
            shot(e, mode, 5, "clear-refused")
            clearBox(input)
            send(e, input, "/stop")
            XCTAssertTrue(e.until(30) { !e.app.buttons["Stop"].exists }, "/stop stops the turn")
            let still = try await Self.agentSession(e.server)
            XCTAssertEqual(still, new, "…and the session stays")
            try await endEverything(e)
            e.app.terminate()
        }
    }

    /// A start that fails says why, whole, once (D315, D329): the next
    /// start of the fake fails once, after a pause. With nobody sending,
    /// the session's last status carries xbind's sentence (`why`) — how the
    /// process ended and what it wrote — and the ended line says it in
    /// place of the driver's own words; a message sent meanwhile meets the
    /// same sentence as its refusal, said once too. Either way /clear's
    /// "Starting a new … session" goes with the session it started.
    @MainActor
    func test04AFailedStartSaysWhy() async throws {
        let line = "fakeacp: cannot create the log directory under the new home: no child processes (the start this test breaks)"
        for mode in ["light", "dark"] {
            // nobody sends: the tab reads why from the session's last status
            var e = try E2E(self)
            try await endEverything(e)
            var input = try start(e, mode: mode)
            try await breakNextStart(e, input, line: line)
            XCTAssertTrue(e.until(60) { e.element("agent-ended").exists }, "the tab is in its ended state, with nothing sent")
            let sentence = e.containing("before it answered xbin")
            XCTAssertTrue(sentence.waitForExistence(timeout: 10), "xbind's sentence (D329), not only the driver's words")
            XCTAssertTrue(sentence.label.contains("cannot create the log directory"), "…with what the agent wrote")
            XCTAssertFalse(e.containing("read/write on closed pipe").exists, "the driver's words give way to it")
            XCTAssertTrue(e.until(5) { !e.containing("Starting a new").exists },
                          "/clear's \"Starting a new … session\" goes with the session it started: the ended line is the news")
            _ = e.until(2) { false }
            shot(e, mode, 9, "failed-start-nobody-sent")
            XCTAssertEqual(saidCount(e, "before it answered xbin"), 1, "said once, to VoiceOver too")
            XCTAssertEqual(saidCount(e, "cannot create the log directory"), 1, "what it wrote, once")
            XCTAssertFalse(e.containing("Its transcript is kept in History").exists, "a session that never had a prompt isn't kept in History")
            try await endEverything(e)
            e.app.terminate()

            // a message sent meanwhile meets the same sentence as its refusal
            e = try E2E(self)
            input = try start(e, mode: mode)
            try await breakNextStart(e, input, line: line)
            send(e, input, "hello")
            let why = e.containing("the agent did not start")
            XCTAssertTrue(why.waitForExistence(timeout: 60), "the start's failure in xbind's words")
            XCTAssertTrue(e.containing("cannot create the log directory").exists, "…with what the agent wrote")
            XCTAssertTrue(e.until(30) { e.element("agent-ended").exists }, "the tab is in its ended state")
            XCTAssertFalse(e.containing("Starting a new").exists, "no \"starting\" line over the ended one")
            _ = e.until(2) { false }
            shot(e, mode, 6, "failed-start")
            XCTAssertEqual(saidCount(e, "the agent did not start"), 1, "said once, not twice")
            XCTAssertEqual(saidCount(e, "cannot create the log directory"), 1, "the refusal holds the sentence: not said again beside it")
            try await endEverything(e)
            e.app.terminate()
        }
    }

    /// Arms the fake's failed start (its `run:` leaves ~/.fakeacp/start-dies)
    /// and puts the next session in this one's place with /clear: its start
    /// fails 10 s in (acptest.FailStartAfter).
    @MainActor
    private func breakNextStart(_ e: E2E, _ input: XCUIElement, line: String) async throws {
        send(e, input, "run: mkdir -p \"$HOME/.fakeacp\" && printf '%s' '\(line)' > \"$HOME/.fakeacp/start-dies\" && echo armed")
        XCTAssertTrue(e.containing("run: armed").waitForExistence(timeout: 60), "the next start will fail")
        let first = try await Self.agentSession(e.server)
        send(e, input, "/clear")
        XCTAssertTrue(e.containing("this one is ended and kept in History").waitForExistence(timeout: 10), "/clear starts the next one")
        await e.eventually("the new session", timeout: 10) {
            try await e.server.sessions(cwd: Self.tile).contains { $0.kind == "agent" && $0.id != first }
        }
    }

    /// How many elements the accessibility tree has whose label says `words`.
    @MainActor
    private func saidCount(_ e: E2E, _ words: String) -> Int {
        e.app.descendants(matching: .any).matching(NSPredicate(format: "label CONTAINS %@", words)).count
    }

    /// A session refused at a limit on open sessions says which, whose and
    /// what to do (D320): the e2e account's own limit set to 1, one agent
    /// open, then a terminal and a second agent on the same tile.
    @MainActor
    func test05LimitRefusalSaysWhich() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await endEverything(e)
            try await e.server.setOwnSessionLimit(1)
            let server = e.server
            addTeardownBlock { try? await server.setOwnSessionLimit(nil) } // a failure must not leave the account at 1
            _ = try start(e, mode: mode)
            _ = try await Self.agentSession(e.server)

            let plus = e.app.buttons.matching(identifier: "sessions-plus").firstMatch
            XCTAssertTrue(plus.waitForExistence(timeout: 10), "the strip's +")
            plus.tap()
            XCTAssertTrue(e.launcherBox("Terminal").waitForExistence(timeout: 10), "the launcher")
            e.launcherBox("Terminal").tap()
            let words = e.containing("Not started: you have 1 terminal or agent session open")
            XCTAssertTrue(words.waitForExistence(timeout: 60), "the terminal says the limit in xbind's words")
            XCTAssertTrue(words.label.contains("your own limit in this workspace"), "…whose limit it is")
            shot(e, mode, 7, "limit-terminal")

            plus.tap()
            XCTAssertTrue(e.launcherBox("Agent").waitForExistence(timeout: 10), "the launcher again")
            e.launcherBox("Agent").tap()
            let problem = e.app.descendants(matching: .any).matching(identifier: "launcher-problem").firstMatch
            XCTAssertTrue(problem.waitForExistence(timeout: 30), "the agent's start is refused")
            XCTAssertTrue(e.containing("you have 1 terminal or agent session open").exists, "…in xbind's words")
            XCTAssertTrue(e.containing("close some, or ask a workspace admin to raise it").exists, "…with what to do")
            shot(e, mode, 8, "limit-agent")
            try await e.server.setOwnSessionLimit(nil)
            try await endEverything(e)
            e.app.terminate()
        }
    }

    /// A /clear whose new session xbind refuses keeps saying why (D326):
    /// a terminal open beside the agent and the account's limit at 1 — the
    /// old session ends, the new one's start is refused at the limit, and
    /// the refusal stays, in the bad tone, over the old session's ended line.
    @MainActor
    func test06ClearRefusedSaysWhy() async throws {
        for mode in ["light", "dark"] {
            let e = try E2E(self)
            try await endEverything(e)
            let server = e.server
            addTeardownBlock { try? await server.setOwnSessionLimit(nil) } // a failure must not leave the account at 1
            let input = try start(e, mode: mode)
            _ = try await Self.agentSession(e.server)
            _ = try await e.server.openTerminal(cwd: Self.tile)
            try await e.server.setOwnSessionLimit(1)

            send(e, input, "/clear")
            let words = e.containing("you have 1 terminal or agent session open")
            XCTAssertTrue(words.waitForExistence(timeout: 30), "the new session's start refused, in xbind's words")
            XCTAssertTrue(e.app.descendants(matching: .any).matching(identifier: "agent-said").firstMatch.exists, "…said as what /clear came to")
            XCTAssertTrue(e.until(30) { e.element("agent-ended").exists }, "over the old session, ended")
            _ = e.until(3) { false }
            XCTAssertTrue(words.exists, "the refusal stays")
            XCTAssertFalse(e.containing("Starting a new").exists, "nothing says a session is starting")
            shot(e, mode, 10, "clear-start-refused")
            try await e.server.setOwnSessionLimit(nil)
            try await endEverything(e)
            e.app.terminate()
        }
    }

    // MARK: helpers

    @MainActor
    private func shot(_ e: E2E, _ mode: String, _ n: Int, _ what: String) {
        e.shot(String(format: "cmd-%@-%02d-%@", mode, n, what))
    }

    /// The app in `mode`, an agent session of the fake on the tile, its composer.
    @MainActor
    private func start(_ e: E2E, mode: String) throws -> XCUIElement {
        e.app.launchArguments += ["-XbinAppearance", mode]
        e.launch()
        e.ensureWorkspace()
        e.newSession(Self.tile, "Agent")
        let composer = e.element("Message the agent", in: e.app.textViews)
        let field = e.element("Message the agent", in: e.app.textFields)
        guard let which = e.first(of: [composer, field], timeout: 30) else {
            e.shot("cmd-no-composer")
            XCTFail("the agent's composer")
            throw E2EServer.Failure(description: "no agent composer")
        }
        return which == 0 ? composer : field
    }

    @MainActor
    private func send(_ e: E2E, _ input: XCUIElement, _ text: String) {
        input.tap()
        input.typeText(text)
        e.tapAfterTyping(e.app.buttons["Send"])
    }

    /// Empties the composer (a command that couldn't run kept its text).
    @MainActor
    private func clearBox(_ input: XCUIElement) {
        let n = (input.value as? String ?? "").count
        guard n > 0 else { return }
        input.tap()
        input.typeText(String(repeating: "\u{8}", count: n + 2))
    }

    /// The one live agent session on the tile.
    private static func agentSession(_ server: E2EServer) async throws -> String {
        let agents = try await server.sessions(cwd: Self.tile).filter { $0.kind == "agent" }
        guard let s = agents.first else { throw E2EServer.Failure(description: "no agent session on \(Self.tile)") }
        return s.id
    }

    /// Ends every session of the account (the limit counts them all).
    @MainActor
    private func endEverything(_ e: E2E) async throws {
        for s in try await e.server.allSessions() { await e.server.end(s.id) }
        await e.eventually("no sessions open", timeout: 30) { try await e.server.allSessions().isEmpty }
    }
}

extension E2EServer {
    struct HistoryRow: Decodable, Sendable { let id: String }

    /// The account's past agent sessions on a tile (GET /api/xbin/agent/history?cwd=).
    func agentHistory(cwd: String) async throws -> [String] {
        let q = cwd.addingPercentEncoding(withAllowedCharacters: .urlQueryAllowed) ?? cwd
        return try JSONDecoder().decode([HistoryRow].self, from: await send("GET", "/api/xbin/agent/history?cwd=\(q)")).map(\.id)
    }

    /// An agent session's log as text (GET /api/xbin/term/sessions/<id>/events).
    func eventsText(session id: String) async throws -> String {
        String(decoding: try await send("GET", "/api/xbin/term/sessions/\(id)/events"), as: UTF8.self)
    }

    /// Every live session of the account, on any tile (GET /api/xbin/term/sessions).
    func allSessions() async throws -> [Session] {
        try JSONDecoder().decode([Session].self, from: await send("GET", "/api/xbin/term/sessions"))
    }

    /// The account's own limit on open sessions in the workspace (D320); nil: back to the default.
    func setOwnSessionLimit(_ n: Int?) async throws {
        _ = try await send("PUT", "/api/xbin/limits/sessions/people/\(user)", json: ["limit": n.map { $0 as Any } ?? NSNull()])
    }
}
