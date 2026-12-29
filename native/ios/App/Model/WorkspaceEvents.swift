import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
import XbinAgent
import XbinCore

// The app's own `/ws/events` socket for one workspace (plans/native.md §7.7,
// §13; XbinCore Client/Events.swift has the rules). It runs while a
// foreground window shows the workspace and is authenticated with the
// workspace session as a bearer: a human principal, so the socket and what
// it carries stay in the app's Swift code — never handed to a tile, never
// injected into a web view (§2 invariant 1).
//
// Other code hooks in without knowing about sockets:
//
//   // a tile screen (native runtime or web page) — live reload:
//   .task { await workspace.events.onReload(of: tile.path) { runtime?.reload() } }
//   // an agent screen's feed — its status and the gaps: it reads its events itself, on its own stream (D416):
//   tasks.append(workspace.events.deliver(to: feed))
//
// Foundation only (no UIKit/WebKit): native/tools/app-check compiles this
// file on Linux and drives it with a scripted socket.

/// What an agent screen's feed gets from the socket.
enum SessionSignal: Sendable {
    /// The event itself, from an xbind that knows no `skip=` (D416).
    case event(SessionHubEvent)
    /// The session's status, as the directory tells it.
    case status(SessionStatus)
    /// The socket reopened after a gap: the stream may have one too.
    case resync
}

/// What a socket reports (always on the main actor).
enum EventSocketSignal: Sendable, Equatable {
    case opened
    case text(String)
    case closed(EventSocketPolicy.Close)
}

/// One connection attempt.
@MainActor
protocol EventSocket: AnyObject {
    func close()
}

/// Opens a socket to `url` with `bearer`, reporting to `signal`.
typealias EventSocketFactory = @MainActor (_ url: URL, _ bearer: String,
                                           _ signal: @escaping @MainActor (EventSocketSignal) -> Void) -> any EventSocket

@MainActor
final class WorkspaceEvents {
    private let auth: WorkspaceAuth
    /// Where the socket goes: the workspace transport's origin once it is
    /// ready (a tunnel's forwarder, D204), else the session's server.
    private let endpoint: @MainActor () async throws -> ServerOrigin
    private let makeSocket: EventSocketFactory
    private let sleep: @Sendable (Double) async -> Void
    private let jitter: () -> Double
    private let now: () -> Date

    private(set) var policy = EventSocketPolicy()
    /// What Connection shows of it (D395), reported to ``onState`` on every
    /// change: when a retry is due, when the socket opened, the last close.
    private(set) var state: EventStreamState = .off
    private var retryAt: Date?
    private var openedAt: Date?
    private var lastClose: EventSocketPolicy.Close?
    private var reauthenticating = false
    private var socket: (any EventSocket)?
    /// Bumped per connection attempt: signals from an older socket are ignored.
    private var generation = 0
    private var pending: Task<Void, Never>?
    /// The bearer the current socket was opened with (a 401 replaces it).
    private var token: String?
    /// The last mark the workspace gave (docs/protocol/events.md §Missed
    /// reloads): the next socket brings the reloads since, and no others.
    private var mark = ""
    /// The sockets opened, whether the last one said what was missed, and how
    /// many reloads that was (the UI tests read them: EventsProbeView).
    private(set) var catchUp = (opens: 0, done: false, missed: 0)
    /// The way to the workspace failed since a socket was last open
    /// (``onReachable``).
    private var failedSinceOpen = false

    /// A `term` event (the session directory) for this workspace's user.
    var onTerm: ((TermEvent) -> Void)?
    /// The workspace's title or icon changed.
    var onBranding: (() -> Void)?
    /// The workspace's native-runtime switch changed (`native`): re-read
    /// whoami, so tiles fall back to (or return from) their web pages now.
    var onNativeSwitch: (() -> Void)?
    /// A socket reopened after a gap: re-list what may have changed.
    var onResync: (() -> Void)?
    /// A socket opened after the way to the workspace had failed (a drop,
    /// no connection, a gateway's 5xx) — whatever the transport (D213): the
    /// workspace is reachable again. Not after a background, which closes
    /// the socket on purpose.
    var onReachable: (() -> Void)?
    /// A tile's code changed (a `reload` names it): drop what was minted for
    /// it before anything reloads. A frame token is bound to the deployment
    /// that was primary when it was minted (tile deployments), so after the
    /// primary is reassigned a cached one would reach the old primary's
    /// backend (a writer) or be refused (a reader) until it aged out.
    var onCodeChange: ((String) async -> Void)?
    /// Every parsed event (diagnostics and tests).
    var onEvent: ((AppEvent) -> Void)?
    /// The socket's state changed (connected, reconnecting at, stopped and
    /// why): Connection's live updates line, the log, and a refresh that
    /// failed runs again when it opens (D395).
    var onState: ((EventStreamState) -> Void)?
    /// The user whose term events count (an admin's socket carries everyone's).
    var userID: () -> String = { "" }

    private struct ReloadSub { let tile: String; let cont: AsyncStream<Void>.Continuation }
    private struct SessionSub { let id: String; let cont: AsyncStream<SessionSignal>.Continuation }
    private var reloadSubs: [UUID: ReloadSub] = [:]
    private var sessionSubs: [UUID: SessionSub] = [:]
    private var termSubs: [UUID: AsyncStream<TermEvent>.Continuation] = [:]
    private struct DeploySub { let tile: String; let cont: AsyncStream<DeploymentsEvent?>.Continuation }
    private var deploySubs: [UUID: DeploySub] = [:]
    private struct TileSub { let tile: String; let cont: AsyncStream<Void>.Continuation }
    private var prSubs: [UUID: TileSub] = [:]
    private struct HoldSub { let tile: String; let cont: AsyncStream<TileHold?>.Continuation }
    private var holdSubs: [UUID: HoldSub] = [:]
    private var jobSubs: [UUID: AsyncStream<AgentJobsEvent?>.Continuation] = [:]

    /// `endpoint` (default: the session's server, ``WorkspaceAuth/origin``)
    /// answers where each connection attempt goes; when it throws (a tunnel
    /// that can't come up) the attempt counts as unreachable and is retried.
    /// Whether this workspace is the one open in front now: a socket that found it wasn't, as it asked for a session,
    /// tries again if that has changed meanwhile (D408).
    var isOpen: () -> Bool = { false }

    init(auth: WorkspaceAuth, endpoint: (@MainActor () async throws -> ServerOrigin)? = nil, makeSocket: @escaping EventSocketFactory,
         sleep: @escaping @Sendable (Double) async -> Void = { try? await Task.sleep(nanoseconds: UInt64($0 * 1e9)) },
         jitter: @escaping () -> Double = { Double.random(in: 0.8...1.2) }, now: @escaping () -> Date = Date.init) {
        self.auth = auth
        self.endpoint = endpoint ?? { await auth.origin }
        self.makeSocket = makeSocket
        self.sleep = sleep
        self.jitter = jitter
        self.now = now
    }

    var isConnected: Bool { policy.connected }

    private func report() {
        let next = EventStreamState.from(policy, retryAt: retryAt, openedAt: openedAt, lastClose: lastClose,
                                         reauthenticating: reauthenticating)
        guard next != state else { return }
        state = next
        onState?(next)
    }

    // MARK: Hooks for screens

    /// Change notices for `tile` (a tile path): one element per `reload`
    /// that targets it — the most specific open tile covering the changed
    /// component, as the web shell picks — or a grant change naming it.
    /// Ends when the iterating task is cancelled.
    func reloads(of tile: String) -> AsyncStream<Void> {
        let (stream, cont) = AsyncStream<Void>.makeStream(bufferingPolicy: .bufferingNewest(1))
        let key = UUID()
        reloadSubs[key] = ReloadSub(tile: tile, cont: cont)
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.reloadSubs[key] = nil }
        }
        return stream
    }

    /// Runs `perform` on every reload of `tile` until the calling task is
    /// cancelled (a view's `.task`). A save is often several writes (and
    /// several events): it waits 200 ms first, so a burst reloads once or
    /// twice, not once per file.
    func onReload(of tile: String, perform: () -> Void) async {
        for await _ in reloads(of: tile) {
            try? await Task.sleep(nanoseconds: 200_000_000)
            if Task.isCancelled { return }
            perform()
        }
    }

    /// What the socket has to say of agent session `id`: its status as it
    /// changes, and a `.resync` after a gap. Its events come only from an
    /// xbind that doesn't know they were not asked for (``EventsRoute``).
    func sessionSignals(_ id: String) -> AsyncStream<SessionSignal> {
        let (stream, cont) = AsyncStream<SessionSignal>.makeStream(bufferingPolicy: .bufferingNewest(256))
        let key = UUID()
        sessionSubs[key] = SessionSub(id: id, cont: cont)
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.sessionSubs[key] = nil }
        }
        return stream
    }

    /// Tells `feed` what the socket knows until the returned task is
    /// cancelled: its session's status, a reconnect (its stream is opened
    /// anew), and the frames an older xbind sends.
    func deliver(to feed: AgentSessionFeed) -> Task<Void, Never> {
        let stream = sessionSignals(feed.sessionID)
        return Task {
            for await s in stream {
                switch s {
                case .event(let e): await feed.receive(e)
                case .status(let s): Task { await feed.told(status: s) } // (it waits a moment for the stream)
                case .resync: await feed.reconnect()
                }
            }
        }
    }

    /// This user's `term` events as they come (session opened, closed,
    /// renamed; an agent session's status summary) — for followers other
    /// than the workspace's own directory (a Live Activity, say). Ends when
    /// the iterating task is cancelled.
    func termEvents() -> AsyncStream<TermEvent> {
        let (stream, cont) = AsyncStream<TermEvent>.makeStream(bufferingPolicy: .bufferingNewest(64))
        let key = UUID()
        termSubs[key] = cont
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.termSubs[key] = nil }
        }
        return stream
    }

    /// `tile`'s `deployments` events (D127, D131) as they come, and nil
    /// after the socket reconnected (a gap may have hidden some: re-read the
    /// state) — for a tile's sessions screen (D132). Ends when the
    /// iterating task is cancelled.
    func deployments(of tile: String) -> AsyncStream<DeploymentsEvent?> {
        let (stream, cont) = AsyncStream<DeploymentsEvent?>.makeStream(bufferingPolicy: .bufferingNewest(32))
        let key = UUID()
        deploySubs[key] = DeploySub(tile: ReloadTargets.trimmed(tile), cont: cont)
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.deploySubs[key] = nil }
        }
        return stream
    }

    /// One element per `pr` event about `tile` (a proposal to it opened,
    /// got a comment or was decided), and one after a reconnect (re-read):
    /// for the sessions screen's PRs tool (D132). Ends when the iterating
    /// task is cancelled.
    func proposals(of tile: String) -> AsyncStream<Void> {
        let (stream, cont) = AsyncStream<Void>.makeStream(bufferingPolicy: .bufferingNewest(1))
        let key = UUID()
        prSubs[key] = TileSub(tile: ReloadTargets.trimmed(tile), cont: cont)
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.prSubs[key] = nil }
        }
        return stream
    }

    /// `tile`'s `hold` events (D344: its saves wait for a coding agent's
    /// turn) as they come, and nil after the socket reconnected (re-read
    /// the hold). Ends when the iterating task is cancelled.
    func holds(of tile: String) -> AsyncStream<TileHold?> {
        let (stream, cont) = AsyncStream<TileHold?>.makeStream(bufferingPolicy: .bufferingNewest(8))
        let key = UUID()
        holdSubs[key] = HoldSub(tile: ReloadTargets.trimmed(tile), cont: cont)
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.holdSubs[key] = nil }
        }
        return stream
    }

    /// The person's `agent-jobs` events (D346: a scheduled job of theirs
    /// changed or went), and nil after the socket reconnected (re-read):
    /// for the Scheduled lists and the proposal cards. Ends when the
    /// iterating task is cancelled.
    func agentJobs() -> AsyncStream<AgentJobsEvent?> {
        let (stream, cont) = AsyncStream<AgentJobsEvent?>.makeStream(bufferingPolicy: .bufferingNewest(16))
        let key = UUID()
        jobSubs[key] = cont
        cont.onTermination = { [weak self] _ in
            Task { @MainActor in self?.jobSubs[key] = nil }
        }
        return stream
    }

    /// Open tiles that follow reloads (tests, diagnostics).
    var followedTiles: [String] { reloadSubs.values.map(\.tile) }

    // MARK: Lifecycle

    /// True while a foreground window shows this workspace.
    func setWanted(_ on: Bool) { perform(policy.setWanted(on)) }

    /// The way to the workspace is back (its tunnel came up, D211): a
    /// wanted socket that is closed connects now.
    func nudge() { perform(policy.nudge()) }

    private func perform(_ action: EventSocketPolicy.Action) {
        retryAt = nil
        reauthenticating = false
        defer { report() }
        switch action {
        case .none:
            break
        case .disconnect:
            pending?.cancel()
            pending = nil
            generation += 1
            socket?.close()
            socket = nil
        case .connect:
            pending?.cancel()
            generation += 1
            let gen = generation
            pending = Task { [weak self] in await self?.connect(gen) }
        case .retry(let after):
            pending?.cancel()
            retryAt = now().addingTimeInterval(after)
            let sleep = self.sleep
            pending = Task { [weak self] in
                await sleep(after)
                guard !Task.isCancelled, let self else { return }
                self.perform(self.policy.retryDue())
            }
        case .reauthenticate:
            pending?.cancel()
            reauthenticating = true
            let stale = token
            let auth = self.auth
            pending = Task { [weak self] in
                let (fresh, early) = await Self.session(auth, replacing: stale)
                guard !Task.isCancelled, let self else { return }
                if fresh == nil {
                    self.lastClose = nil // (stopped: no session, not a refusal)
                    self.perform(self.policy.reauthFailed())
                    if early, self.isOpen() { self.nudge() }
                } else {
                    self.perform(self.policy.retryDue())
                }
            }
        }
    }

    /// The session, or none; `early`: refused because the workspace wasn't the one open.
    private static func session(_ auth: WorkspaceAuth, replacing stale: String?) async -> (SessionCredential?, early: Bool) {
        do { return (try await auth.session(replacing: stale), false) } catch { return (nil, (error as? SignInError) == .notOpen) }
    }

    private func connect(_ gen: Int) async {
        // The current session — signing in only if there is none (the
        // workspace's own refresh usually got one first).
        let (cred, early) = await Self.session(auth, replacing: nil)
        let origin: ServerOrigin
        do {
            origin = try await endpoint()
        } catch {
            guard gen == generation, !Task.isCancelled else { return }
            failedSinceOpen = true
            lastClose = .unreachable
            perform(policy.closed(.unreachable, jitter: jitter()))
            return
        }
        guard gen == generation, !Task.isCancelled else { return }
        guard let cred, let url = EventsRoute.url(on: origin, mark: mark) else {
            lastClose = nil
            perform(policy.reauthFailed())
            if early, isOpen() { nudge() }
            return
        }
        token = cred.token
        socket?.close()
        socket = makeSocket(url, cred.token) { [weak self] s in self?.handle(s, gen) }
    }

    private func handle(_ s: EventSocketSignal, _ gen: Int) {
        guard gen == generation else { return }
        switch s {
        case .opened:
            openedAt = now()
            catchUp = (catchUp.opens + 1, false, 0)
            lastClose = nil
            let missed = policy.opened()
            report()
            if missed {
                onResync?()
                for sub in sessionSubs.values { sub.cont.yield(.resync) }
                for sub in deploySubs.values { sub.cont.yield(nil) }
                for sub in holdSubs.values { sub.cont.yield(nil) }
                for c in jobSubs.values { c.yield(nil) }
                for sub in prSubs.values { sub.cont.yield(()) }
            }
            if failedSinceOpen {
                failedSinceOpen = false
                onReachable?()
            }
        case .text(let text):
            receive(text)
        case .closed(let why):
            socket = nil
            lastClose = why
            if Self.isFailure(why) { failedSinceOpen = true }
            perform(policy.closed(why, jitter: jitter()))
        }
    }

    /// A close that says the way to the workspace failed (not a refusal of
    /// this socket: 401, 403, 404).
    static func isFailure(_ why: EventSocketPolicy.Close) -> Bool {
        switch why {
        case .dropped, .unreachable: return true
        case .refused(let status): return status >= 500
        }
    }

    // MARK: Routing

    /// One frame (public for tests: the socket calls it).
    func receive(_ text: String) {
        guard let (e, mark) = AppEvent.read(text) else { return }
        if let mark { self.mark = mark }
        if case .other("mark") = e { catchUp.done = true } // (what was missed comes before it)
        if case .reload = e, !catchUp.done { catchUp.missed += 1 }
        onEvent?(e)
        switch e {
        case .reload(let component):
            let target = ReloadTargets.target(for: component, open: reloadSubs.values.map(\.tile))
            let subs = reloadSubs.values.filter { $0.tile == target }
            guard let forget = onCodeChange else {
                for sub in subs { sub.cont.yield(()) }
                return
            }
            // The component and the open tile it reloads, forgotten first.
            let tiles = Set([component, target].compactMap { $0 }.map(ReloadTargets.trimmed))
            Task { @MainActor in
                for tile in tiles.sorted() { await forget(tile) }
                for sub in subs { sub.cont.yield(()) }
            }
        case .grants(let component?):
            // A grant on this very tile changed: reload it so a page that
            // was refused retries (the web shell does the same).
            for sub in reloadSubs.values where ReloadTargets.trimmed(sub.tile) == ReloadTargets.trimmed(component) {
                sub.cont.yield(())
            }
        case .branding:
            onBranding?()
        case .nativeSwitch:
            onNativeSwitch?()
        case .term(let t):
            guard t.isFor(userID: userID()) else { return }
            onTerm?(t)
            if let s = t.status.map(SessionStatus.init(rawValue:)) {
                for sub in sessionSubs.values where sub.id == t.id { sub.cont.yield(.status(s)) }
            }
            for c in termSubs.values { c.yield(t) }
        case .session(let id, _, let frame):
            let subs = sessionSubs.values.filter { $0.id == id }
            guard !subs.isEmpty, let j = try? XbinAgent.JSONValue.parse(frame), let hub = SessionHubEvent(json: j) else { return }
            for sub in subs { sub.cont.yield(.event(hub)) }
        case .deployments(let d):
            let tile = ReloadTargets.trimmed(d.component)
            for sub in deploySubs.values where sub.tile == tile { sub.cont.yield(d) }
        case .pr(let component, _):
            let tile = ReloadTargets.trimmed(component)
            for sub in prSubs.values where sub.tile == tile { sub.cont.yield(()) }
        case .agentJobs(let e): // a scheduled job of the person's (D346): its lists and cards
            for c in jobSubs.values { c.yield(e) }
        case .hold(let component, let h):
            let tile = ReloadTargets.trimmed(component)
            for sub in holdSubs.values where sub.tile == tile { sub.cont.yield(h) }
        default:
            break
        }
    }
}

extension ReloadTargets {
    /// A tile path without leading or trailing slashes.
    static func trimmed(_ s: String) -> String { s.trimmingCharacters(in: CharacterSet(charactersIn: "/")) }
}

// MARK: - The socket

/// `/ws/events` over URLSessionWebSocketTask: the bearer and the client
/// header on the upgrade, no cookies, a ping every 30 s (a dead network
/// otherwise looks open until TCP gives up). Signals arrive on the main
/// actor, never from inside `init` or `close`.
@MainActor
final class URLSessionEventSocket: EventSocket {
    private var session: URLSession?
    private var task: URLSessionWebSocketTask?
    private var pinger: Task<Void, Never>?
    private var opened = false
    private var finished = false
    private let signal: @MainActor (EventSocketSignal) -> Void

    /// `configuration`: the workspace transport's socket configuration
    /// (nil: an ephemeral one with no cookies and no cache, the same).
    init(url: URL, bearer: String, clientHeader: String, configuration: URLSessionConfiguration? = nil,
         signal: @escaping @MainActor (EventSocketSignal) -> Void) {
        self.signal = signal
        var req = URLRequest(url: url)
        req.setValue("Bearer \(bearer)", forHTTPHeaderField: "Authorization")
        req.setValue(clientHeader, forHTTPHeaderField: "X-XBin-Client")
        req.timeoutInterval = 20
        let config: URLSessionConfiguration
        if let configuration {
            config = configuration
        } else {
            config = URLSessionConfiguration.ephemeral
            config.httpCookieStorage = nil
            config.httpShouldSetCookies = false
            config.urlCache = nil
        }
        let delegate = EventSocketDelegate()
        let s = URLSession(configuration: config, delegate: delegate, delegateQueue: .main)
        let t = s.webSocketTask(with: req)
        t.maximumMessageSize = 16 << 20 // (a session's event with a picture is megabytes of base64: past the limit the socket closes)
        session = s
        task = t
        delegate.owner = self
        t.resume()
        receive()
    }

    func close() {
        finished = true
        pinger?.cancel()
        task?.cancel(with: .normalClosure, reason: nil)
        session?.invalidateAndCancel()
        task = nil
        session = nil
    }

    private func receive() {
        task?.receive { [weak self] result in
            DispatchQueue.main.async {
                MainActor.assumeIsolated {
                    guard let self, !self.finished else { return }
                    switch result {
                    case .success(.string(let s)):
                        self.signal(.text(s))
                        self.receive()
                    case .success(.data(let d)):
                        self.signal(.text(String(decoding: d, as: UTF8.self)))
                        self.receive()
                    case .success:
                        self.receive()
                    case .failure:
                        break // didComplete / didClose says why
                    }
                }
            }
        }
    }

    fileprivate func didOpen() {
        guard !finished else { return }
        opened = true
        signal(.opened)
        pinger = Task { [weak self] in
            while !Task.isCancelled {
                try? await Task.sleep(nanoseconds: 30_000_000_000)
                guard !Task.isCancelled, let self, let task = self.task else { return }
                task.sendPing { [weak self] error in
                    guard error != nil else { return }
                    DispatchQueue.main.async { MainActor.assumeIsolated { self?.finish(.dropped) } }
                }
            }
        }
    }

    fileprivate func didClose() { finish(.dropped) }

    fileprivate func didComplete(status: Int?, failed: Bool) {
        if opened { finish(.dropped); return }
        if let status, status >= 300 { finish(.refused(status: status)); return }
        finish(failed ? .unreachable : .dropped)
    }

    private func finish(_ why: EventSocketPolicy.Close) {
        guard !finished else { return }
        finished = true
        pinger?.cancel()
        session?.invalidateAndCancel()
        signal(.closed(why))
    }
}

/// URLSession's delegate for one socket (callbacks on the main queue).
private final class EventSocketDelegate: NSObject, URLSessionWebSocketDelegate, @unchecked Sendable {
    weak var owner: URLSessionEventSocket?

    func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask, didOpenWithProtocol protocol: String?) {
        MainActor.assumeIsolated { owner?.didOpen() }
    }

    func urlSession(_ session: URLSession, webSocketTask: URLSessionWebSocketTask,
                    didCloseWith closeCode: URLSessionWebSocketTask.CloseCode, reason: Data?) {
        MainActor.assumeIsolated { owner?.didClose() }
    }

    func urlSession(_ session: URLSession, task: URLSessionTask, didCompleteWithError error: (any Error)?) {
        let status = (task.response as? HTTPURLResponse)?.statusCode
        let failed = error != nil
        MainActor.assumeIsolated { owner?.didComplete(status: status, failed: failed) }
    }

    /// Never follow a redirect with the bearer: a 3xx is an answer (retried
    /// with backoff), not a place to send the session. (AppTransport's
    /// form; Linux's Foundation has no async variant — there it's unused.)
    func urlSession(_ session: URLSession, task: URLSessionTask, willPerformHTTPRedirection response: HTTPURLResponse,
                    newRequest request: URLRequest) async -> URLRequest? {
        nil
    }
}
