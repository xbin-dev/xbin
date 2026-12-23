import Foundation

// A workspace's refresh in named steps (D395): what the mark in Home's
// header and a screen's title says while the app connects and loads, and
// what Connection lists of the last refresh. The steps' work is the app's
// (WorkspaceRefresh.swift); their order, deadlines, single flight and
// retries are RefreshMachine's; the words are RefreshWords'.

/// The mark's word for a step: what the person reads.
public enum RefreshPhase: String, Sendable, Equatable, CaseIterable {
    case connecting
    case signingIn
    case loadingTiles
    case loadingRest

    public var words: String {
        switch self {
        case .connecting: return "Connecting"
        case .signingIn: return "Signing in"
        case .loadingTiles: return "Loading tiles"
        case .loadingRest: return "Loading the rest"
        }
    }
}

/// One named step of a refresh, in the order the app runs them (steps of
/// one stage run side by side: RefreshMachine.Stage).
public enum RefreshStep: String, Sendable, Equatable, CaseIterable {
    /// The transport ready (a tunnel brought up; a direct one is at once).
    case connect
    /// A device sign-in when there is no usable session.
    case signIn
    /// `GET /api/xbin/whoami`: the first answer from the workspace.
    case whoami
    /// `GET /api/xbin/components`: the tiles.
    case catalog
    case screens
    case mobileScreens
    case reports
    case theme
    case layout
    case branding
    case sessions
    case partitions
    case agent
    case tunnelUpgrade

    public var phase: RefreshPhase {
        switch self {
        case .connect: return .connecting
        case .signIn: return .signingIn
        case .whoami, .catalog, .screens, .mobileScreens, .reports, .theme, .layout: return .loadingTiles
        case .branding, .sessions, .partitions, .agent, .tunnelUpgrade: return .loadingRest
        }
    }

    /// Its failure fails the refresh: the way in, who the person is and the
    /// tiles. Every other step's failure is recorded and never holds the
    /// mark — once the tiles are in, Home is live.
    public var required: Bool {
        switch self {
        case .connect, .signIn, .whoami, .catalog: return true
        default: return false
        }
    }

    /// Before anything is read but who the person is: a caller that comes
    /// while a refresh is here is answered by it (RefreshMachine.run).
    public var isPreamble: Bool { self == .connect || self == .signIn || self == .whoami }

    /// How long it may take (seconds). The transport's own deadlines are
    /// shorter (a tunnel's dial 30 s a token, its probe 8 s): these are the
    /// backstop that no step outlives — a refresh had none.
    public var deadline: Double {
        switch self {
        case .connect: return 75
        case .signIn: return 120 // (its requests have 15 s each; Face ID waits for the person)
        case .whoami, .screens, .mobileScreens, .reports, .theme, .layout: return 20
        case .catalog, .agent: return 30
        case .branding, .sessions, .partitions: return 15
        case .tunnelUpgrade: return 45
        }
    }

    /// What its running out of time says (the reason line, the record).
    public var deadlineWords: String {
        let s = Deadline.secondsText(deadline)
        switch self {
        case .connect: return "couldn't reach the workspace in \(s)"
        case .signIn: return "the sign-in didn't finish in \(s)"
        default: return "the workspace didn't answer in \(s)"
        }
    }

    /// The record's name for it (Connection → Last refresh).
    public var name: String {
        switch self {
        case .connect: return "Connect"
        case .signIn: return "Sign in"
        case .whoami: return "Your account"
        case .catalog: return "Tiles"
        case .screens: return "Shared screens"
        case .mobileScreens: return "Phone arrangement"
        case .reports: return "Tile status"
        case .theme: return "Theme"
        case .layout: return "Your layout"
        case .branding: return "Branding"
        case .sessions: return "Sessions"
        case .partitions: return "Partitions"
        case .agent: return "Workspace agent"
        case .tunnelUpgrade: return "Tunnel upgrade"
        }
    }
}

/// Why a step failed, kept with its reason in the transport's own words
/// (``RefreshWords/reason(_:)``): built from whatever the step threw.
public enum RefreshFailure: Error, Sendable, Equatable {
    /// A URL error: its text (URLSession's, or the tunnel's as one, D213)
    /// and the transport's reason under it (a tunnel's), and whether it was
    /// the phone's network (`notConnectedToInternet`).
    case network(text: String, reason: String?, offline: Bool)
    /// Signing in failed (``SignInError``'s words).
    case signIn(String)
    /// The workspace answered with an error status.
    case http(status: Int, message: String)
    /// The step ran out of time.
    case deadline(DeadlineExceeded)
    case other(String)

    public init(_ error: any Error) {
        if let f = error as? RefreshFailure { self = f; return }
        if let d = error as? DeadlineExceeded { self = .deadline(d); return }
        if let e = error as? SignInError { self = .signIn(e.description); return }
        if let e = error as? APIError { self = .http(status: e.status, message: e.message); return }
        let ns = error as NSError
        if ns.domain == ConnectProblem.urlErrorDomain {
            self = .network(text: ns.localizedDescription, reason: NetworkFailure.reason(error),
                            offline: ns.code == NetworkFailure.Code.notConnectedToInternet.rawValue)
            return
        }
        if error is CancellationError { self = .other("it was cancelled"); return }
        self = .other(ConnectProblem.text(error))
    }

    /// Worth trying again by itself: the way there or the workspace failing,
    /// not a refusal the person has to act on (a sign-in, a 4xx).
    public var retries: Bool {
        switch self {
        case .network, .deadline, .other: return true
        case .signIn: return false
        case .http(let status, _): return status >= 500 || status == 429 || status == 408
        }
    }
}

/// One step of a refresh as it went.
public struct RefreshStepRecord: Sendable, Equatable, Identifiable {
    public enum Outcome: Sendable, Equatable {
        case running
        case ok
        /// Nothing to do (a session was there already; the workspace has no
        /// such thing): why.
        case skipped(String)
        case failed(RefreshFailure)
    }

    public var step: RefreshStep
    public var started: Date
    public var ended: Date?
    public var outcome: Outcome

    public init(step: RefreshStep, started: Date, ended: Date? = nil, outcome: Outcome = .running) {
        self.step = step
        self.started = started
        self.ended = ended
        self.outcome = outcome
    }

    public var id: String { step.rawValue }
    public var duration: TimeInterval? { ended.map { $0.timeIntervalSince(started) } }
}

/// What started a refresh (the log says it).
public enum RefreshWhy: String, Sendable, Equatable {
    case launch, asked, front, transportBack, streamOpened, retry

    public var words: String {
        switch self {
        case .launch: return "the workspace opened"
        case .asked: return "asked for"
        case .front: return "the app came to the front"
        case .transportBack: return "the way to the workspace came back"
        case .streamOpened: return "live updates reopened"
        case .retry: return "trying again"
        }
    }
}

/// A workspace's refresh as the views observe it: the step in flight and
/// since when, which try in a row this is, the last failure and when the
/// next try is due, and the steps of the last (or current) refresh.
public struct RefreshStatus: Sendable, Equatable {
    public var running = false
    /// The phase of the stage in flight.
    public var phase: RefreshPhase?
    /// When that phase began.
    public var since: Date?
    /// When this refresh began to connect: the sign-in's wait for a first
    /// answer counts on from it.
    public var connectingSince: Date?
    /// The device's key signs now (inside any step; the workspace has
    /// answered): the mark says so.
    public var signingIn = false
    public var signInSince: Date?
    /// 1 for the first try after a success; one more for each failure in a row.
    public var attempt = 1
    /// The last refresh's failure (kept while the next one runs).
    public var lastError: RefreshFailure?
    public var failedStep: RefreshStep?
    /// When the next try is due (nil: none scheduled).
    public var retryAt: Date?
    public var steps: [RefreshStepRecord] = []
    public var startedAt: Date?
    public var endedAt: Date?
    public var why: RefreshWhy?
    /// The tiles are in (this pass got past Home's reads): Home is live.
    public var tilesLoaded = false
    /// A refresh has ended since launch.
    public var ended = false

    public init() {}

    /// The mark's step: signing in over whatever step it happens in — and
    /// only then. The sign-in step until the workspace has answered it is
    /// still connecting (D402): "Signing in" over a way there that was down
    /// sent the person looking at their key.
    public var shownPhase: RefreshPhase? {
        guard running else { return nil }
        if signingIn { return .signingIn }
        return phase == .signingIn ? .connecting : phase
    }

    /// Since when the mark has said ``shownPhase``.
    public var shownSince: Date? {
        if signingIn { return signInSince }
        return shownPhase == .connecting ? connectingSince ?? since : since
    }

    /// The last refresh failed and none has succeeded since.
    public var failed: Bool { lastError != nil }
}
