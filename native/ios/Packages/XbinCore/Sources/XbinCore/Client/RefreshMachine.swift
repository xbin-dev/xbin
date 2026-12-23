import Foundation

/// A workspace's refresh (D395): one at a time, in named steps
/// (``RefreshStep``) grouped in stages that run one after another (the
/// steps of a stage side by side), each step within its deadline, the
/// status observable as it goes — what the mark says — and the record of
/// the last refresh kept for Connection.
///
/// - **One at a time.** A caller while a refresh is in flight joins it as
///   long as it has read nothing but who the person is (its reads answer
///   for the caller too); later it queues exactly one more refresh after
///   it, which every caller that comes meanwhile shares. Three callers at
///   launch (the window, the scene, the app's front) were three refreshes
///   behind one Bool: the first to end cleared the mark, the last to fail
///   decided "Offline".
/// - **Steps fail out loud.** A required step's failure (the way in, who
///   the person is, the tiles) ends the refresh with it as the last error;
///   any other step's is recorded and never holds the mark.
/// - **It tries again.** After a failure that is worth it
///   (``RefreshFailure/retries``) the next refresh is due after a backoff
///   (2 s doubling to 60 s) while the app is in front and the workspace on
///   screen; and at once when the way to the workspace comes back
///   (``transportCameBack()``: its tunnel answered, its events socket
///   opened).
///
/// The clock and the sleeps are injected (tests hold them); the steps'
/// work is the app's.
@MainActor
public final class RefreshMachine {
    public enum StepResult: Sendable, Equatable {
        case ok
        case skipped(String)
    }

    public typealias Work = @MainActor @Sendable () async throws -> StepResult

    public struct Step: Sendable {
        public var step: RefreshStep
        public var work: Work
        public init(_ step: RefreshStep, _ work: @escaping Work) {
            self.step = step
            self.work = work
        }
    }

    /// Steps that run side by side; the refresh goes on once all have ended.
    public struct Stage: Sendable {
        public var steps: [Step]
        public init(_ steps: [Step]) { self.steps = steps }
        public var phase: RefreshPhase { steps.first?.step.phase ?? .loadingRest }
    }

    public private(set) var status = RefreshStatus() {
        didSet { if status != oldValue { onChange?(status) } }
    }

    /// The status changed (the model's observable copy follows).
    public var onChange: (@MainActor (RefreshStatus) -> Void)?
    /// A line for the diagnostics (scrubbed by the log).
    public var log: (@MainActor (String) -> Void)?
    /// Runs before a step's work and before its deadline starts, once the
    /// step is entered: Debug's hold seam (`-XbinHoldStep`), tests.
    public var before: (@MainActor (RefreshStep) async -> Void)?
    /// A due retry runs only while this says so (the workspace is on screen
    /// in front); else it waits for the next caller.
    public var mayRetry: @MainActor () -> Bool = { true }
    /// A refresh ended (after the status was updated): the model rebuilds
    /// what depends on it.
    public var ended: (@MainActor (RefreshStatus) -> Void)?

    public static let firstRetry = 2.0
    public static let maxRetry = 60.0

    private let plan: @MainActor () -> [Stage]
    private let now: @Sendable () -> Date
    private let sleep: Deadline.Sleep

    private var flight: Task<Void, Never>?
    private var queued: Task<Void, Never>?
    /// The refresh in flight has read nothing but who the person is.
    private var preamble = false
    private var retryTask: Task<Void, Never>?
    private var failures = 0
    private var active = true
    /// Bumped per pass: a late step can't touch a newer pass's record.
    private var passID = 0

    public init(now: @escaping @Sendable () -> Date = Date.init, sleep: @escaping Deadline.Sleep = Deadline.realSleep,
                plan: @escaping @MainActor () -> [Stage]) {
        self.now = now
        self.sleep = sleep
        self.plan = plan
    }

    /// A refresh is in flight or queued.
    public var busy: Bool { flight != nil || queued != nil }

    /// The wait before try number `failures + 1`.
    public static func retryDelay(afterFailures n: Int) -> Double {
        guard n > 0 else { return 0 }
        return min(maxRetry, firstRetry * pow(2, Double(n - 1)))
    }

    // MARK: Running

    /// Runs a refresh — or joins the one in flight, or the one queued after
    /// it (the rules above; a launch's caller joins any) — and returns once
    /// the refresh that covers this call has ended.
    public func run(_ why: RefreshWhy) async {
        // a launch's callers (the window, the scene) want one refresh since launch: any in flight or queued is it
        if why == .launch, let t = queued ?? flight {
            await t.value
            return
        }
        if let f = flight {
            if preamble {
                await f.value
                return
            }
            if let q = queued {
                await q.value
                return
            }
            let q = Task { @MainActor [weak self] in
                await f.value
                guard let self else { return }
                await self.fly(why, promoted: true)
            }
            queued = q
            await q.value
            return
        }
        // the one before has just ended and the queued one hasn't taken over yet
        if let q = queued {
            await q.value
            return
        }
        let t = Task { @MainActor [weak self] in
            guard let self else { return }
            await self.fly(why, promoted: false)
        }
        flight = t
        await t.value
    }

    /// The way to the workspace came back (its tunnel answered, its events
    /// socket opened): a refresh that failed runs again now — unless one is
    /// in flight, which is already trying.
    public func transportCameBack(_ why: RefreshWhy = .transportBack) {
        guard status.failed, !busy, active else { return }
        cancelRetry()
        Task { await self.run(why) }
    }

    /// In front (true) or in the background: no retry runs in the background.
    public func setActive(_ on: Bool) {
        active = on
        if !on { cancelRetry() }
    }

    /// The device's key signs (true: the workspace answered the sign-in), or
    /// the sign-in ended: the mark says "Signing in" while one signs inside a
    /// refresh. One at a time (``WorkspaceAuth/session(replacing:)``).
    public func signIn(_ on: Bool) {
        guard on != status.signingIn else { return }
        status.signingIn = on
        status.signInSince = on ? now() : nil
    }

    private func fly(_ why: RefreshWhy, promoted: Bool) async {
        if promoted {
            flight = queued
            queued = nil
        }
        await pass(why)
        flight = nil
    }

    private func pass(_ why: RefreshWhy) async {
        cancelRetry()
        passID += 1
        let id = passID
        let started = now()
        var s = status
        s.running = true
        s.phase = nil
        s.since = nil
        s.connectingSince = started
        s.steps = []
        s.startedAt = started
        s.endedAt = nil
        s.why = why
        s.tilesLoaded = false
        s.attempt = failures + 1
        status = s
        preamble = true
        log?("refresh: started (\(why.words))\(failures > 0 ? ", try \(failures + 1)" : "")")

        var failure: (step: RefreshStep, error: RefreshFailure)?
        for stage in plan() {
            if stage.steps.contains(where: { !$0.step.isPreamble }) { preamble = false }
            if status.phase != stage.phase {
                status.phase = stage.phase
                status.since = now()
            }
            failure = await run(stage, pass: id)
            if failure != nil { break }
            if stage.steps.contains(where: { $0.step == .layout }) { status.tilesLoaded = true }
        }
        preamble = false

        let end = now()
        let took = RefreshWords.duration(end.timeIntervalSince(started))
        var e = status
        e.running = false
        e.phase = nil
        e.since = nil
        e.endedAt = end
        e.ended = true
        if let failure {
            failures += 1
            e.lastError = failure.error
            e.failedStep = failure.step
            let delay = failure.error.retries && active ? Self.retryDelay(afterFailures: failures) : nil
            e.retryAt = delay.map { end.addingTimeInterval($0) }
            status = e
            var why = RefreshWords.reason(failure.error)
            if why.hasSuffix(".") { why.removeLast() } // (URLSession's sentences end in one: no ".;")
            log?("refresh: failed at \(failure.step.rawValue) after \(took): \(why)"
                 + (delay.map { "; trying again in \(Deadline.secondsText($0))" } ?? ""))
            if let delay { scheduleRetry(delay) }
        } else {
            failures = 0
            e.lastError = nil
            e.failedStep = nil
            e.retryAt = nil
            e.attempt = 1
            status = e
            // one line for the steps that went well (each failure had its own): the ring keeps more that way
            log?("refresh: done in \(took): " + e.steps.map(Self.brief).joined(separator: ", "))
        }
        ended?(status)
    }

    /// One stage: its steps side by side; the first required failure.
    private func run(_ stage: Stage, pass id: Int) async -> (step: RefreshStep, error: RefreshFailure)? {
        let at = now()
        for st in stage.steps { status.steps.append(RefreshStepRecord(step: st.step, started: at)) }
        var failure: (step: RefreshStep, error: RefreshFailure)?
        // side by side, each recording its own end as it comes
        let tasks = stage.steps.map { st in Task { @MainActor [self] in await self.perform(st, pass: id) } }
        for (st, t) in zip(stage.steps, tasks) {
            let outcome = await t.value
            if case .failed(let f) = outcome, st.step.required, failure == nil { failure = (st.step, f) }
        }
        return failure
    }

    private func perform(_ st: Step, pass id: Int) async -> RefreshStepRecord.Outcome {
        if let before { await before(st.step) }
        let work = st.work
        let outcome: RefreshStepRecord.Outcome
        do {
            let r = try await Deadline.run(st.step.deadline, st.step.rawValue, words: st.step.deadlineWords, sleep: sleep,
                                           cancelOnTimeout: true) { try await work() }
            switch r {
            case .ok: outcome = .ok
            case .skipped(let why): outcome = .skipped(why)
            }
        } catch {
            outcome = .failed(RefreshFailure(error))
        }
        if id == passID { record(st.step, outcome) }
        return outcome
    }

    private func record(_ step: RefreshStep, _ outcome: RefreshStepRecord.Outcome) {
        guard let i = status.steps.firstIndex(where: { $0.step == step && $0.ended == nil }) else { return }
        let end = now()
        status.steps[i].ended = end
        status.steps[i].outcome = outcome
        let took = RefreshWords.duration(end.timeIntervalSince(status.steps[i].started))
        if case .failed(let f) = outcome { log?("refresh: \(step.rawValue) failed after \(took): \(RefreshWords.reason(f))") }
    }

    /// `whoami 120 ms`, `signIn skipped`, `screens failed`.
    static func brief(_ r: RefreshStepRecord) -> String {
        switch r.outcome {
        case .ok: return "\(r.step.rawValue) \(r.duration.map(RefreshWords.duration) ?? "")"
        case .skipped: return "\(r.step.rawValue) skipped"
        case .failed: return "\(r.step.rawValue) failed"
        case .running: return "\(r.step.rawValue) running"
        }
    }

    // MARK: Retrying

    private func scheduleRetry(_ delay: Double) {
        retryTask?.cancel()
        let sleep = self.sleep
        retryTask = Task { @MainActor [weak self] in
            await sleep(delay)
            guard let self, !Task.isCancelled else { return }
            self.retryTask = nil
            guard self.active, self.mayRetry() else {
                self.status.retryAt = nil
                self.log?("refresh: a retry was due, but the workspace isn't on screen in front")
                return
            }
            await self.run(.retry)
        }
    }

    private func cancelRetry() {
        retryTask?.cancel()
        retryTask = nil
        if status.retryAt != nil { status.retryAt = nil }
    }
}
