import Foundation
import Testing
@testable import XbinCore

// What the mark and Connection say (D395), for every state: the steps'
// words, the seconds from 5 s on, a failure's headline, its reason in the
// transport's own words and when it tries again, Offline only for a phone
// without a network; the tunnel's phases and attempts; live updates.

@Suite struct RefreshWordsTests {
    let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    func running(_ p: RefreshPhase, since: Date) -> RefreshStatus {
        var s = RefreshStatus()
        s.running = true
        s.phase = p
        s.since = since
        return s
    }

    func failed(_ f: RefreshFailure, at step: RefreshStep, retryAt: Date? = nil) -> RefreshStatus {
        var s = RefreshStatus()
        s.lastError = f
        s.failedStep = step
        s.retryAt = retryAt
        return s
    }

    @Test func eachStepsWord() {
        #expect(RefreshPhase.allCases.map(\.words) == ["Connecting", "Signing in", "Loading tiles", "Loading the rest"])
        for p in RefreshPhase.allCases {
            var s = running(p, since: t0)
            s.signingIn = p == .signingIn // (the step alone is still connecting: RefreshMachineTests, D402)
            #expect(WorkspaceMark.make(online: true, status: s, transport: nil, now: t0) == WorkspaceMark(kind: .working, title: p.words))
        }
        // every step has a phase, a deadline and a name
        #expect(RefreshStep.allCases.filter(\.required) == [.connect, .signIn, .whoami, .catalog])
        #expect(RefreshStep.allCases.filter(\.isPreamble) == [.connect, .signIn, .whoami])
        #expect(RefreshStep.allCases.allSatisfy { $0.deadline >= 15 && !$0.name.isEmpty })
        #expect(RefreshStep.connect.deadlineWords == "couldn't reach the workspace in 75 s")
        #expect(RefreshStep.catalog.deadlineWords == "the workspace didn't answer in 30 s")
    }

    @Test func secondsFromFiveOn() {
        let s = running(.loadingTiles, since: t0)
        #expect(WorkspaceMark.make(online: true, status: s, transport: nil, now: t0.addingTimeInterval(4.9))?.seconds == nil)
        #expect(WorkspaceMark.make(online: true, status: s, transport: nil, now: t0.addingTimeInterval(5))?.seconds == "5 s")
        #expect(WorkspaceMark.make(online: true, status: s, transport: nil, now: t0.addingTimeInterval(61.7))?.seconds == "61 s")
    }

    @Test func connectingSaysWhatTheTransportDoes() {
        var a = TransportActivity()
        a.begin(.reaching, attempt: 3, at: t0)
        let m = WorkspaceMark.make(online: true, status: running(.connecting, since: t0), transport: a, now: t0.addingTimeInterval(7))
        #expect(m == WorkspaceMark(kind: .working, title: "Connecting", seconds: "7 s", detail: "reaching the workspace through its relay",
                                   brief: "through its relay"))
        #expect(m?.spoken == "Connecting, 7 s, reaching the workspace through its relay")
        // another phase says nothing of the transport
        #expect(WorkspaceMark.make(online: true, status: running(.loadingTiles, since: t0), transport: a, now: t0)?.detail == nil)
        // a direct workspace's transport reports nothing: no second line
        #expect(WorkspaceMark.make(online: true, status: running(.connecting, since: t0), transport: nil, now: t0)?.detail == nil)
    }

    /// As IrohLib 1.2 says them (a tunnel run's log), never shown so (D402).
    @Test func irohsErrorsInWords() {
        #expect(IrohWords.plain(#"IrohError { kind: Connect, message: "timed out", debug_message: "timed out" }"#)
                == "reaching the workspace through its relay timed out")
        #expect(IrohWords.plain(#"IrohError { kind: Stream, message: "ConnectionLost(ApplicationClosed(ApplicationClose { error_code: 0, reason: b\"\" }))", debug_message: "x" }"#)
                == "the workspace closed the connection")
        #expect(IrohWords.plain(#"IrohError { kind: Connect, message: "no \"relay\" for it", debug_message: "x" }"#)
                == #"reaching the workspace through its relay failed: no "relay" for it"#)
        // as Home shows it: under the URL error the tunnel's failure becomes
        struct IrohError: Error, CustomStringConvertible {
            var description: String { #"IrohError { kind: Connect, message: "timed out", debug_message: "timed out" }"# }
        }
        #expect(RefreshWords.sentence(RefreshFailure(NetworkFailure.wrap(IrohError(), as: .cannotConnectToHost)))
                == "Could not connect to the server. Reaching the workspace through its relay timed out.")
        #expect(IrohWords.plain("the tunnel's ticket names no relay") == "the tunnel's ticket names no relay")
    }

    @Test func offlineIsOnlyAPhoneWithoutANetwork() {
        #expect(WorkspaceMark.make(online: false, status: RefreshStatus(), transport: nil, now: t0)
                == WorkspaceMark(kind: .offline, title: "Offline"))
        // the URL error "offline" with a network there is a failure to connect, with its words
        let f = RefreshFailure(NetworkFailure.error(.notConnectedToInternet))
        #expect(f == .network(text: "The Internet connection appears to be offline.", reason: nil, offline: true))
        #expect(WorkspaceMark.make(online: true, status: failed(f, at: .whoami), transport: nil, now: t0)?.title == "Can't connect")
        #expect(WorkspaceMark.make(online: true, status: RefreshStatus(), transport: nil, now: t0) == nil)
    }

    @Test func failuresInTheTransportsWords() {
        // a tunnel's: the reason under the URL error
        let tunnel = RefreshFailure(NetworkFailure.error(.cannotConnectToHost, underlying: DeadlineExceeded(
            what: "the tunnel's probe", seconds: 8, words: "the workspace didn't answer through the tunnel in 8 s")))
        let m = WorkspaceMark.make(online: true, status: failed(tunnel, at: .connect, retryAt: t0.addingTimeInterval(3.2)),
                                   transport: nil, now: t0)
        #expect(m == WorkspaceMark(kind: .failed, title: "Can't connect", detail: "the workspace didn't answer through the tunnel in 8 s",
                                   retry: "trying again in 4 s"))
        #expect(RefreshWords.sentence(tunnel) == "Could not connect to the server. The workspace didn't answer through the tunnel in 8 s.")
        // a direct one's: URLSession's own
        let direct = RefreshFailure(NSError(domain: "NSURLErrorDomain", code: -1003,
                                            userInfo: [NSLocalizedDescriptionKey: "A server with the specified hostname could not be found."]))
        #expect(RefreshWords.reason(direct) == "A server with the specified hostname could not be found.")
        #expect(RefreshWords.sentence(direct) == "A server with the specified hostname could not be found.")
        // signing in
        let sso = RefreshFailure(SignInError.ssoRequired)
        #expect(RefreshWords.headline(sso, step: .whoami) == "Can't sign in")
        #expect(RefreshWords.reason(sso) == "This workspace wants you to sign in with SSO again.")
        #expect(RefreshWords.headline(.http(status: 401, message: "unauthorized"), step: .whoami) == "Can't sign in")
        // the workspace answered, badly
        let boom = RefreshFailure(APIError(status: 500, message: "internal error: the store is locked"))
        #expect(RefreshWords.headline(boom, step: .catalog) == "Can't load")
        #expect(RefreshWords.reason(boom) == "the workspace answered 500: internal error: the store is locked")
        #expect(RefreshWords.reason(.http(status: 502, message: "")) == "the workspace answered 502")
        #expect(RefreshWords.sentence(boom) == "The workspace answered 500: internal error: the store is locked.")
        // deadlines: before the workspace answered at all it is the way in; after, the load
        let late = RefreshFailure.deadline(DeadlineExceeded(what: "whoami", seconds: 20, words: "the workspace didn't answer in 20 s"))
        #expect(RefreshWords.headline(late, step: .whoami) == "Can't connect")
        #expect(RefreshWords.headline(late, step: .catalog) == "Can't load")
        #expect(RefreshWords.headline(.other("x"), step: .connect) == "Can't connect")
        #expect(RefreshWords.headline(.other("x"), step: .catalog) == "Can't load")
    }

    @Test func whenItTriesAgain() {
        let f = RefreshFailure.network(text: "Could not connect to the server.", reason: nil, offline: false)
        // the refresh's own retry
        var m = WorkspaceMark.make(online: true, status: failed(f, at: .whoami, retryAt: t0.addingTimeInterval(16)), transport: nil, now: t0)
        #expect(m?.retry == "trying again in 16 s")
        // the transport's when it comes first
        var a = TransportActivity()
        a.failed("x", retryIn: 1.5, at: t0)
        m = WorkspaceMark.make(online: true, status: failed(f, at: .connect, retryAt: t0.addingTimeInterval(16)), transport: a, now: t0)
        #expect(m?.retry == "trying again in 2 s")
        // nothing due, or the time passed: nothing said
        #expect(WorkspaceMark.make(online: true, status: failed(f, at: .whoami), transport: nil, now: t0)?.retry == nil)
        #expect(WorkspaceMark.make(online: true, status: failed(f, at: .whoami, retryAt: t0), transport: nil, now: t0)?.retry == nil)
        // while the next try runs, the mark says its step again
        var s = failed(f, at: .whoami)
        s.running = true
        s.phase = .connecting
        s.since = t0
        #expect(WorkspaceMark.make(online: true, status: s, transport: nil, now: t0)?.title == "Connecting")
    }

    @Test func theRecordsWords() {
        #expect(RefreshWords.duration(0.1234) == "123 ms" && RefreshWords.duration(1.44) == "1.4 s" && RefreshWords.duration(21.4) == "21 s")
        #expect(RefreshWords.outcome(.ok) == "OK")
        #expect(RefreshWords.outcome(.skipped("had a session")) == "Skipped: had a session")
        #expect(RefreshWords.outcome(.failed(.http(status: 404, message: "not found"))) == "Failed: the workspace answered 404")
        #expect(RefreshWhy.transportBack.words == "the way to the workspace came back")
        #expect(!"\(RefreshPhase.allCases.map(\.words))\(RefreshStep.allCases.map(\.name))".contains("\u{00B7}"))
    }

    @Test func theReportForABugReport() {
        #expect(RefreshWords.report(RefreshStatus()) == ["last refresh: none yet"])
        var s = RefreshStatus()
        s.startedAt = t0
        s.endedAt = t0.addingTimeInterval(20.2)
        s.why = .front
        s.attempt = 2
        s.steps = [RefreshStepRecord(step: .connect, started: t0, ended: t0.addingTimeInterval(0.004), outcome: .ok),
                   RefreshStepRecord(step: .whoami, started: t0, ended: t0.addingTimeInterval(20.1),
                                     outcome: .failed(.deadline(DeadlineExceeded(what: "whoami", seconds: 20,
                                                                                 words: "the workspace didn't answer in 20 s"))))]
        s.lastError = .deadline(DeadlineExceeded(what: "whoami", seconds: 20, words: "the workspace didn't answer in 20 s"))
        s.failedStep = .whoami
        #expect(RefreshWords.report(s) == [
            "last refresh: 2027-01-15 08:00:00.000Z (the app came to the front), try 2, took 20 s",
            "  connect: OK in 4 ms",
            "  whoami: Failed: the workspace didn't answer in 20 s after 20 s",
            "last error: The workspace didn't answer in 20 s. (at whoami)",
        ])
    }

    @Test func retriesOnlyWhatMayHeal() {
        #expect(RefreshFailure.network(text: "", reason: nil, offline: false).retries)
        #expect(RefreshFailure.deadline(DeadlineExceeded(what: "x", seconds: 1)).retries)
        #expect(RefreshFailure.http(status: 503, message: "").retries && RefreshFailure.http(status: 429, message: "").retries)
        #expect(!RefreshFailure.http(status: 403, message: "").retries && !RefreshFailure.signIn("x").retries)
    }
}

@Suite struct TransportActivityTests {
    let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    /// The tunnel's bring-up as its session reports it: the phases it can
    /// tell apart, the attempt from the policy, the retry's due time.
    @Test func aBringUpThatFailsThenComesUp() {
        var policy = TunnelReconnectPolicy()
        var a = TransportActivity()
        #expect(policy.attempt == 1)
        a.begin(.forwarder, attempt: policy.attempt, at: t0)
        #expect(a.words == "starting the local forwarder" && a.since == t0)
        a.begin(.reaching, attempt: policy.attempt, at: t0.addingTimeInterval(0.01))
        #expect(a.line(now: t0) == "Reaching the workspace through its relay")
        let delay = policy.failed()
        a.failed("reaching the workspace through its relay took longer than 30 s", retryIn: delay, at: t0.addingTimeInterval(30))
        #expect(a.phase == nil && a.retryAt == t0.addingTimeInterval(30.5))
        #expect(a.line(now: t0.addingTimeInterval(30)) == "Reaching the workspace through its relay took longer than 30 s. Trying again in 1 s.")
        #expect(policy.attempt == 2)
        a.retryStarted()
        a.begin(.reaching, attempt: policy.attempt, at: t0.addingTimeInterval(31))
        #expect(a.line(now: t0) == "Reaching the workspace through its relay (attempt 2)")
        a.begin(.checking, attempt: policy.attempt, at: t0.addingTimeInterval(32))
        #expect(a.words == "checking that the workspace answers")
        policy.succeeded()
        a.cameUp(at: t0.addingTimeInterval(33))
        #expect(a.up && a.attempt == 1 && a.lastFailure == nil && a.line(now: t0) == "Up and answering")
        #expect(policy.attempt == 1)
        a.stopped()
        #expect(!a.up && a.phase == nil && a.retryAt == nil)
        // the background: no retry
        policy.setActive(false)
        a.failed("gone", retryIn: policy.failed(), at: t0)
        #expect(a.retryAt == nil && a.line(now: t0) == "Gone.")
    }
}

@Suite struct EventStreamStateTests {
    let t0 = Date(timeIntervalSince1970: 1_800_000_000)

    @Test func fromThePolicy() {
        var p = EventSocketPolicy()
        #expect(EventStreamState.from(p, retryAt: nil, openedAt: nil, lastClose: nil, reauthenticating: false) == .off)
        _ = p.setWanted(true)
        #expect(EventStreamState.from(p, retryAt: nil, openedAt: nil, lastClose: nil, reauthenticating: false) == .connecting)
        _ = p.opened()
        #expect(EventStreamState.from(p, retryAt: nil, openedAt: t0, lastClose: nil, reauthenticating: false) == .connected(since: t0))
        _ = p.closed(.dropped)
        let r = EventStreamState.from(p, retryAt: t0.addingTimeInterval(0.5), openedAt: t0, lastClose: .dropped, reauthenticating: false)
        #expect(r == .retrying(at: t0.addingTimeInterval(0.5), why: .dropped))
        #expect(r.words(now: t0) == "Reconnecting in 1 s (the socket closed)")
        _ = p.retryDue()
        _ = p.closed(.refused(status: 403))
        let stop = EventStreamState.from(p, retryAt: nil, openedAt: t0, lastClose: .refused(status: 403), reauthenticating: false)
        #expect(stop == .stopped(.refused(403)) && stop.words(now: t0) == "Stopped: the workspace refused them (403)")
        #expect(EventStreamState.stopped(.refused(404)).words(now: t0) == "Stopped: this workspace has no live updates (404)")
        #expect(EventStreamState.stopped(.noSession).words(now: t0) == "Stopped: no session to connect with")
        #expect(EventStreamState.connected(since: t0).words(now: t0) == "Connected" && EventStreamState.off.logLine == "events: off")
    }
}
