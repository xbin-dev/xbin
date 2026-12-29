import Foundation
import Testing
@testable import XbinCore

// A workspace's refresh (D395): named steps in order, each within its
// deadline (an injected clock — nothing here sleeps), one refresh at a time
// for any number of callers (their order forced by held continuations),
// failures recorded and tried again — after a backoff, and at once when
// the way to the workspace comes back.

/// A clock whose sleeps end only when the test moves it.
final class ManualClock: @unchecked Sendable {
    private let lock = NSLock()
    private var t = Date(timeIntervalSince1970: 1_800_000_000)
    private var sleepers: [UUID: (until: Date, k: CheckedContinuation<Void, Never>)] = [:]

    var now: Date { lock.lock(); defer { lock.unlock() }; return t }
    /// Sleeps registered and not yet over.
    var sleeping: Int { lock.lock(); defer { lock.unlock() }; return sleepers.count }
    var sleepingFor: [Double] {
        lock.lock(); defer { lock.unlock() }
        return sleepers.values.map { $0.until.timeIntervalSince(t) }.sorted()
    }

    func sleep(_ s: Double) async {
        let id = UUID()
        await withTaskCancellationHandler {
            await withCheckedContinuation { (k: CheckedContinuation<Void, Never>) in
                lock.lock()
                // (cancelled before it began: onCancel found nothing to end)
                if s <= 0 || Task.isCancelled { lock.unlock(); k.resume(); return }
                sleepers[id] = (t.addingTimeInterval(s), k)
                lock.unlock()
            }
        } onCancel: {
            lock.lock()
            let k = sleepers.removeValue(forKey: id)?.k
            lock.unlock()
            k?.resume()
        }
    }

    /// Moves the time on; every sleep that is over ends.
    func advance(_ s: Double) {
        lock.lock()
        t = t.addingTimeInterval(s)
        let due = sleepers.filter { $0.value.until <= t }
        for id in due.keys { sleepers[id] = nil }
        lock.unlock()
        for (_, v) in due { v.k.resume() }
    }
}

/// Holds whoever passes until it is opened.
actor Held {
    private var open = false
    private var waiting: [CheckedContinuation<Void, Never>] = []
    private(set) var arrived = 0
    func pass() async {
        arrived += 1
        if open { return }
        await withCheckedContinuation { waiting.append($0) }
    }
    func release() {
        open = true
        for c in waiting { c.resume() }
        waiting = []
    }
}

@MainActor
func until(_ what: String, _ ok: @MainActor () async -> Bool) async {
    for _ in 0..<20_000 {
        if await ok() { return }
        await Task.yield()
    }
    Issue.record("never: \(what)")
}

/// The steps' work: what ran, in order, and what each does.
@MainActor final class Script {
    var ran: [RefreshStep] = []
    var fail: [RefreshStep: any Error] = [:]
    var hold: [RefreshStep: Held] = [:]
    var skip: Set<RefreshStep> = []

    func step(_ s: RefreshStep) -> RefreshMachine.Step {
        RefreshMachine.Step(s) { @MainActor [self] in
            self.ran.append(s)
            if let h = self.hold[s] { await h.pass() }
            if let e = self.fail[s] { throw e }
            return self.skip.contains(s) ? .skipped("had a session") : .ok
        }
    }

    /// The app's plan, in its stages.
    var plan: [RefreshMachine.Stage] {
        [RefreshMachine.Stage([step(.connect)]), RefreshMachine.Stage([step(.signIn)]), RefreshMachine.Stage([step(.whoami)]),
         RefreshMachine.Stage([step(.catalog), step(.screens), step(.reports)]), RefreshMachine.Stage([step(.layout)]),
         RefreshMachine.Stage([step(.branding), step(.sessions), step(.agent)]), RefreshMachine.Stage([step(.tunnelUpgrade)])]
    }

    func count(_ s: RefreshStep) -> Int { ran.filter { $0 == s }.count }
}

let cannotConnect = NetworkFailure.error(.cannotConnectToHost)

@MainActor @Suite struct RefreshMachineTests {
    func machine(_ script: Script, _ clock: ManualClock) -> RefreshMachine {
        RefreshMachine(now: { clock.now }, sleep: { await clock.sleep($0) }, plan: { script.plan })
    }

    @Test func stepsRunInTheirOrderAndAreRecorded() async {
        let script = Script(), clock = ManualClock()
        script.skip = [.signIn]
        let m = machine(script, clock)
        var phases: [RefreshPhase] = []
        m.onChange = { s in if let p = s.shownPhase, phases.last != p { phases.append(p) } }
        var lines: [String] = []
        m.log = { lines.append($0) }
        await m.run(.launch)
        #expect(Array(script.ran.prefix(3)) == [.connect, .signIn, .whoami])
        #expect(Set(script.ran[3..<6]) == [.catalog, .screens, .reports])
        #expect(script.ran[6] == .layout && script.ran.last == .tunnelUpgrade)
        #expect(phases == [.connecting, .loadingTiles, .loadingRest], "a sign-in step that signs nothing never says it does (D402)")
        let s = m.status
        #expect(!s.running && s.ended && s.tilesLoaded && s.lastError == nil && s.attempt == 1)
        #expect(s.steps.map(\.step) == [.connect, .signIn, .whoami, .catalog, .screens, .reports, .layout, .branding, .sessions,
                                         .agent, .tunnelUpgrade])
        #expect(s.steps.first { $0.step == .signIn }?.outcome == .skipped("had a session"))
        #expect(s.steps.allSatisfy { $0.ended != nil })
        #expect(lines == ["refresh: started (the workspace opened)",
                          "refresh: done in 0 ms: connect 0 ms, signIn skipped, whoami 0 ms, catalog 0 ms, screens 0 ms, reports 0 ms, "
                          + "layout 0 ms, branding 0 ms, sessions 0 ms, agent 0 ms, tunnelUpgrade 0 ms"], "one line for a refresh that went well")
    }

    /// A step past its deadline fails with its words and the refresh ends
    /// there; the next try is due after the first backoff.
    @Test func aStepPastItsDeadlineFailsTheRefresh() async {
        let script = Script(), clock = ManualClock(), held = Held()
        script.hold[.whoami] = held
        let m = machine(script, clock)
        let run = Task { await m.run(.launch) }
        await until("whoami held, its deadline armed") { await held.arrived == 1 && clock.sleepingFor == [20] }
        #expect(m.status.shownPhase == .loadingTiles)
        clock.advance(20)
        await run.value
        let s = m.status
        #expect(s.failedStep == .whoami)
        #expect(s.lastError == .deadline(DeadlineExceeded(what: "whoami", seconds: 20, words: "the workspace didn't answer in 20 s")))
        #expect(script.count(.catalog) == 0, "nothing after a required step that failed")
        #expect(s.retryAt == clock.now.addingTimeInterval(2))
        let mark = WorkspaceMark.make(online: true, status: s, transport: nil, now: clock.now)
        #expect(mark == WorkspaceMark(kind: .failed, title: "Can't connect", detail: "the workspace didn't answer in 20 s",
                                      retry: "trying again in 2 s"))
        await held.release()
    }

    @Test func anOptionalStepsFailureIsRecordedAndHoldsNothing() async {
        let script = Script(), clock = ManualClock()
        script.fail[.screens] = APIError(status: 500, message: "boom")
        script.fail[.agent] = cannotConnect
        let m = machine(script, clock)
        var lines: [String] = []
        m.log = { lines.append($0) }
        await m.run(.asked)
        #expect(lines.contains("refresh: screens failed after 0 ms: the workspace answered 500: boom"), "a failure has its own line: \(lines)")
        #expect(lines.last?.contains("screens failed") == true)
        #expect(m.status.lastError == nil && m.status.tilesLoaded)
        #expect(m.status.steps.first { $0.step == .screens }?.outcome == .failed(.http(status: 500, message: "boom")))
        #expect(m.status.steps.first { $0.step == .agent }?.outcome
                == .failed(.network(text: "Could not connect to the server.", reason: nil, offline: false)))
        #expect(script.count(.tunnelUpgrade) == 1, "the refresh went on")
        #expect(WorkspaceMark.make(online: true, status: m.status, transport: nil, now: clock.now) == nil)
    }

    /// Three callers at launch: one refresh. A caller once it has read past
    /// who the person is queues one more, which every later caller shares.
    @Test func oneRefreshForThreeCallersThenOneQueued() async {
        let script = Script(), clock = ManualClock()
        let whoami = Held(), catalog = Held()
        script.hold[.whoami] = whoami
        let m = machine(script, clock)
        var returned = 0, called = 0
        var callers: [Task<Void, Never>] = []
        for _ in 0..<3 {
            callers.append(Task { @MainActor in
                called += 1
                await m.run(.launch)
                returned += 1
            })
        }
        await until("three callers in, the first refresh at whoami") {
            let at = await whoami.arrived
            return called == 3 && at == 1
        }
        #expect(returned == 0 && m.busy)
        script.hold[.whoami] = nil
        script.hold[.catalog] = catalog
        await whoami.release()
        await until("the refresh at the catalog") { await catalog.arrived == 1 }
        // two callers while it reads the tiles: one more refresh, shared
        for _ in 0..<2 {
            callers.append(Task { @MainActor in
                called += 1
                await m.run(.asked)
                returned += 1
            })
        }
        await until("both later callers in") { called == 5 }
        #expect(returned == 0, "nobody returns before the refresh that covers them")
        script.hold[.catalog] = nil
        await catalog.release()
        for c in callers { await c.value }
        #expect(script.count(.whoami) == 2, "two refreshes: the launch's, and one queued for both later callers")
        #expect(script.count(.catalog) == 2)
        #expect(returned == 5 && !m.busy)
    }

    /// The launch's two callers (the window's task, the scene's select)
    /// share one refresh, even when the second comes once it read past
    /// whoami (the simulator's log: two refreshes per launch).
    @Test func aLaunchsCallersShareOneRefresh() async {
        let script = Script(), clock = ManualClock(), catalog = Held()
        script.hold[.catalog] = catalog
        let m = machine(script, clock)
        let first = Task { @MainActor in await m.run(.launch) }
        await until("the launch's refresh at the catalog") { await catalog.arrived == 1 }
        var second = false
        let late = Task { @MainActor in
            await m.run(.launch)
            second = true
        }
        await Task.yield()
        #expect(!second, "the late launch caller waits for the refresh in flight")
        script.hold[.catalog] = nil
        await catalog.release()
        await first.value
        await late.value
        #expect(script.count(.whoami) == 1 && second, "one refresh for both")
    }

    /// A failed refresh runs again when the transport comes back — at once,
    /// not at the end of its backoff — and that retry is called off.
    @Test func runsAgainWhenTheTransportComesBack() async {
        let script = Script(), clock = ManualClock()
        script.fail[.connect] = NetworkFailure.error(.cannotConnectToHost, underlying: DeadlineExceeded(
            what: "reaching", seconds: 30, words: "reaching the workspace through its relay took longer than 30 s"))
        let m = machine(script, clock)
        var lines: [String] = []
        m.log = { lines.append($0) }
        await m.run(.launch)
        #expect(lines.last == "refresh: failed at connect after 0 ms: reaching the workspace through its relay took longer than 30 s; "
                + "trying again in 2 s")
        #expect(m.status.failed && m.status.failedStep == .connect && m.status.attempt == 1)
        await until("the retry due in 2 s") { clock.sleepingFor == [2] }
        let mark = WorkspaceMark.make(online: true, status: m.status, transport: nil, now: clock.now)
        #expect(mark?.title == "Can't connect" && mark?.detail == "reaching the workspace through its relay took longer than 30 s")
        script.fail[.connect] = nil
        var ended = 0
        m.ended = { _ in ended += 1 }
        m.transportCameBack()
        await until("the refresh ran again") { ended == 1 }
        #expect(!m.status.failed && m.status.retryAt == nil && m.status.attempt == 1)
        #expect(clock.sleeping == 0, "the backoff's retry was called off")
        #expect(m.status.why == .transportBack)
        // nothing more when it already works
        m.transportCameBack()
        #expect(!m.busy)
    }

    @Test func triesAgainAfterTheBackoffOnlyWhileOnScreen() async {
        let script = Script(), clock = ManualClock()
        script.fail[.whoami] = cannotConnect
        let m = machine(script, clock)
        var ended = 0
        m.ended = { _ in ended += 1 }
        var lines: [String] = []
        m.log = { lines.append($0) }
        await m.run(.launch)
        #expect(lines.last == "refresh: failed at whoami after 0 ms: Could not connect to the server; trying again in 2 s", "no \".;\"")
        await until("the retry due in 2 s") { clock.sleepingFor == [2] }
        clock.advance(2)
        await until("the retry") { ended == 2 }
        #expect(m.status.attempt == 2 && m.status.why == .retry)
        await until("then in 4 s") { clock.sleepingFor == [4] }
        m.mayRetry = { false }
        clock.advance(4)
        await until("the due retry let go") { m.status.retryAt == nil }
        #expect(ended == 2, "not on screen: no refresh")
        // a refusal the person must act on is not tried again
        script.fail[.whoami] = SignInError.ssoRequired
        await m.run(.asked)
        #expect(m.status.retryAt == nil && clock.sleeping == 0)
        #expect(WorkspaceMark.make(online: true, status: m.status, transport: nil, now: clock.now)?.title == "Can't sign in")
    }

    @Test func theBackgroundCallsTheRetryOff() async {
        let script = Script(), clock = ManualClock()
        script.fail[.connect] = cannotConnect
        let m = machine(script, clock)
        await m.run(.launch)
        #expect(m.status.retryAt != nil)
        m.setActive(false)
        #expect(m.status.retryAt == nil && clock.sleeping == 0)
        m.transportCameBack()
        #expect(!m.busy, "nothing runs in the background")
        m.setActive(true)
        await m.run(.front)
        #expect(m.status.attempt == 2)
    }

    @Test func aSignInSaysSoOverItsStep() async {
        let script = Script(), clock = ManualClock(), held = Held()
        script.hold[.whoami] = held
        let m = machine(script, clock)
        let run = Task { await m.run(.launch) }
        await until("whoami held") { await held.arrived == 1 }
        clock.advance(3)
        m.signIn(true)                       // whoami's 401: a re-sign inside it
        #expect(m.status.shownPhase == .signingIn)
        clock.advance(6)
        #expect(WorkspaceMark.make(online: true, status: m.status, transport: nil, now: clock.now)
                == WorkspaceMark(kind: .working, title: "Signing in", seconds: "6 s"))
        m.signIn(false)
        #expect(m.status.shownPhase == .loadingTiles)
        #expect(WorkspaceMark.make(online: true, status: m.status, transport: nil, now: clock.now)?.seconds == "9 s")
        await held.release()
        await run.value
        #expect(m.status.shownPhase == nil)
    }

    /// The sign-in step says Connecting, counting on from the connect, until
    /// the workspace has answered; only then Signing in (D402).
    @Test func aSignInNobodyAnsweredIsStillConnecting() async {
        let script = Script(), clock = ManualClock(), held = Held()
        script.hold[.signIn] = held
        let m = machine(script, clock)
        let run = Task { await m.run(.launch) }
        await until("signIn held") { await held.arrived == 1 }
        clock.advance(7)
        let up = TransportActivity(phase: .reaching)
        #expect(WorkspaceMark.make(online: true, status: m.status, transport: up, now: clock.now)
                == WorkspaceMark(kind: .working, title: "Connecting", seconds: "7 s", detail: "reaching the workspace through its relay",
                                 brief: "through its relay"))
        m.signIn(true)
        #expect(m.status.shownPhase == .signingIn && m.status.shownSince == clock.now)
        m.signIn(false)
        await held.release()
        await run.value
    }

    @Test func theBackoff() {
        #expect((1...7).map { RefreshMachine.retryDelay(afterFailures: $0) } == [2, 4, 8, 16, 32, 60, 60])
        #expect(RefreshMachine.retryDelay(afterFailures: 0) == 0)
    }
}

@Suite struct DeadlineTests {
    @Test func theWorkThatEndsFirstWins() async throws {
        let clock = ManualClock()
        let v = try await Deadline.run(5, "x", sleep: { await clock.sleep($0) }) { 42 }
        #expect(v == 42)
    }

    @Test func theTimeRunsOutFirst() async throws {
        let clock = ManualClock(), held = Held(), timedOut = Box(false)
        let t = Task {
            try await Deadline.run(8, "the tunnel's probe", words: "the workspace didn't answer in 8 s", sleep: { await clock.sleep($0) },
                                   onTimeout: { timedOut.value = true }) {
                await held.pass()
                return 1
            }
        }
        while true {
            let at = await held.arrived
            if clock.sleeping == 1 && at == 1 { break }
            await Task.yield()
        }
        clock.advance(8)
        await #expect(throws: DeadlineExceeded(what: "the tunnel's probe", seconds: 8, words: "the workspace didn't answer in 8 s")) {
            try await t.value
        }
        await until("onTimeout ran") { timedOut.value } // (after the answer, in the timer's task: nobody waits for it)
        #expect(DeadlineExceeded(what: "the dial", seconds: 30).description == "the dial took longer than 30 s")
        #expect(Deadline.secondsText(0.5) == "0.5 s" && Deadline.secondsText(75) == "75 s")
        await held.release()
    }
}
