import Foundation

/// What a workspace's transport is doing while it comes up (D395), in the
/// words the mark's second line and the Connection screen show. Only what
/// the app can truly tell apart: the tunnel's bring-up is three things it
/// does one after another —
///
/// 1. the loopback forwarder starts listening (on this phone);
/// 2. iroh reaches the workspace: ONE opaque call (`TunnelDialer.connect`)
///    that covers the relay, the dial and any hole-punching — the app can't
///    tell "the relay doesn't answer" from "the workspace doesn't", so it
///    never says which;
/// 3. a probe through the new connection checks that xbind answers (8 s).
///
/// A direct workspace has none of these: its transport reports nothing,
/// and above the transport nothing branches on which kind it is (D213) —
/// it shows the words when there are some.
public enum TransportPhase: String, Sendable, Equatable, CaseIterable {
    case forwarder
    case reaching
    case checking

    public var words: String {
        switch self {
        case .forwarder: return "starting the local forwarder"
        case .reaching: return "reaching the workspace through its relay"
        case .checking: return "checking that the workspace answers"
        }
    }

    /// The same beside "Connecting" in Home's bar (D402), nil for what is
    /// over before it can be read.
    public var brief: String? {
        switch self {
        case .forwarder: return nil
        case .reaching: return "through its relay"
        case .checking: return "waiting for its answer"
        }
    }
}

/// A transport's progress as the views read it: the phase of the attempt in
/// flight, which attempt it is (1 after a success; counts the failures in a
/// row), why the last one failed, and when the next try is due.
public struct TransportActivity: Sendable, Equatable {
    /// nil: nothing in flight (up, or waiting for the next try).
    public var phase: TransportPhase?
    /// When the current phase began.
    public var since: Date?
    public var attempt: Int
    /// The last attempt's failure, in the transport's own words.
    public var lastFailure: String?
    /// When the next try is due (nil: none scheduled).
    public var retryAt: Date?
    /// Up and answering.
    public var up: Bool

    public init(phase: TransportPhase? = nil, since: Date? = nil, attempt: Int = 1, lastFailure: String? = nil,
                retryAt: Date? = nil, up: Bool = false) {
        self.phase = phase
        self.since = since
        self.attempt = attempt
        self.lastFailure = lastFailure
        self.retryAt = retryAt
        self.up = up
    }

    /// An attempt (number `attempt`) entered `phase` at `now`.
    public mutating func begin(_ phase: TransportPhase, attempt: Int, at now: Date) {
        if self.phase != phase { since = now }
        self.phase = phase
        self.attempt = max(1, attempt)
        retryAt = nil
        up = false
    }

    /// The attempt failed (`why`, the transport's words); the next try is in
    /// `retryIn` seconds (nil: none, as in the background).
    public mutating func failed(_ why: String, retryIn: Double?, at now: Date) {
        phase = nil
        since = nil
        up = false
        lastFailure = why
        retryAt = retryIn.map { now.addingTimeInterval($0) }
    }

    /// The due retry started (or was let go of: a new attempt replaces it).
    public mutating func retryStarted() { retryAt = nil }

    /// Up and answering: the failures are behind it.
    public mutating func cameUp(at now: Date) {
        phase = nil
        since = now
        attempt = 1
        lastFailure = nil
        retryAt = nil
        up = true
    }

    /// Torn down (the background): nothing in flight, nothing due.
    public mutating func stopped() {
        phase = nil
        since = nil
        retryAt = nil
        up = false
    }

    /// The mark's second line while it connects: the phase, else nil.
    public var words: String? { phase?.words }

    /// The Connection screen's line, now: the phase and the attempt, or the
    /// last failure and when it tries again, or "up".
    public func line(now: Date) -> String {
        if let p = phase { return attempt > 1 ? "\(Self.capitalized(p.words)) (attempt \(attempt))" : Self.capitalized(p.words) }
        if up { return "Up and answering" }
        if let f = lastFailure {
            if let r = retryAt { return "\(Self.capitalized(f)). \(Self.capitalized(RefreshWords.retry(at: r, now: now)))." }
            return "\(Self.capitalized(f))."
        }
        return "Not started"
    }

    static func capitalized(_ s: String) -> String { s.prefix(1).uppercased() + s.dropFirst() }
}

/// iroh's errors in words (D402): IrohLib's describe themselves as their
/// Rust debug form (`IrohError { kind: Connect, message: "timed out", … }`),
/// which stood on Home as the reason a workspace couldn't be reached.
public enum IrohWords {
    /// `text`, or — when it is that form — its message; for a connect that
    /// ran out of time or was closed by the other side, a sentence.
    public static func plain(_ text: String) -> String {
        guard text.hasPrefix("IrohError {"), let m = field("message", in: text), !m.isEmpty else { return text }
        let connect = text.contains("kind: Connect")
        if m == "timed out" || m == "TimedOut" {
            return connect ? "\(TransportPhase.reaching.words) timed out" : "the connection timed out"
        }
        if m.contains("ApplicationClosed") || m.contains("closed by peer") { return "the workspace closed the connection" }
        return connect ? "\(TransportPhase.reaching.words) failed: \(m)" : m
    }

    private static func field(_ name: String, in s: String) -> String? {
        guard let r = s.range(of: "\(name): \"") else { return nil }
        var out = "", escaped = false
        for c in s[r.upperBound...] {
            if escaped { out.append(c); escaped = false } else if c == "\\" { escaped = true } else if c == "\"" { return out } else { out.append(c) }
        }
        return nil
    }
}

extension TunnelReconnectPolicy {
    /// The number of the next attempt: 1 after a success, one more for every
    /// failure in a row (what the Connection screen calls "attempt N").
    public var attempt: Int { failures + 1 }
}
