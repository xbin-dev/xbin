import Foundation

/// The workspace's live updates (its `/ws/events` socket) as Connection
/// shows them (D395): connected since when, connecting, reconnecting in N
/// s, stopped and why — read from the socket's policy
/// (``EventSocketPolicy``) by its driver, which reports every change.
public enum EventStreamState: Sendable, Equatable {
    /// Not wanted: no window in front shows the workspace (or the app is in
    /// the background).
    case off
    case connecting
    case connected(since: Date)
    /// Waiting out the backoff after `why`; the next try at `at`.
    case retrying(at: Date, why: EventSocketPolicy.Close)
    /// Getting a fresh session after a 401 on the upgrade.
    case reauthenticating
    /// Parked until the app is next in front.
    case stopped(Stop)

    public enum Stop: Sendable, Equatable {
        /// The upgrade was refused with this status (403, 404).
        case refused(Int)
        /// A second 401 in a row: the session is refused.
        case unauthorized
        /// No session to connect with (signing in failed, or none).
        case noSession
    }

    /// The policy's state and what the driver knows beside it: the time a
    /// retry is due, when the socket opened, the last close.
    public static func from(_ p: EventSocketPolicy, retryAt: Date?, openedAt: Date?, lastClose: EventSocketPolicy.Close?,
                            reauthenticating: Bool) -> EventStreamState {
        guard p.wanted else { return .off }
        if p.connected { return .connected(since: openedAt ?? Date()) }
        if p.parked {
            switch lastClose {
            case .refused(let s)? where s == 401: return .stopped(.unauthorized)
            case .refused(let s)?: return .stopped(.refused(s))
            default: return .stopped(.noSession)
            }
        }
        if reauthenticating { return .reauthenticating }
        if p.connecting { return .connecting }
        if let at = retryAt { return .retrying(at: at, why: lastClose ?? .dropped) }
        return .connecting
    }

    /// Connection's "Live updates" line.
    public func words(now: Date) -> String {
        switch self {
        case .off: return "Off while no window shows this workspace"
        case .connecting: return "Connecting"
        case .connected: return "Connected"
        case .retrying(let at, let why):
            let n = max(1, Int(at.timeIntervalSince(now).rounded(.up)))
            return at > now ? "Reconnecting in \(n) s (\(Self.closeWords(why)))" : "Reconnecting (\(Self.closeWords(why)))"
        case .reauthenticating: return "Signing in again"
        case .stopped(let s):
            switch s {
            case .refused(404): return "Stopped: this workspace has no live updates (404)"
            case .refused(let st): return "Stopped: the workspace refused them (\(st))"
            case .unauthorized: return "Stopped: the workspace refused the session twice"
            case .noSession: return "Stopped: no session to connect with"
            }
        }
    }

    /// What the log says of a transition.
    public var logLine: String {
        switch self {
        case .off: return "events: off"
        case .connecting: return "events: connecting"
        case .connected: return "events: open"
        case .retrying(let at, let why):
            return "events: \(Self.closeWords(why)); reconnecting at \(TunnelLog.timestamp(at))"
        case .reauthenticating: return "events: 401 on the upgrade, signing in again"
        case .stopped: return "events: stopped until the app is next in front (\(words(now: Date())))"
        }
    }

    static func closeWords(_ c: EventSocketPolicy.Close) -> String {
        switch c {
        case .dropped: return "the socket closed"
        case .unreachable: return "the workspace couldn't be reached"
        case .refused(let s): return "refused with \(s)"
        }
    }

    /// The same state, ignoring when (for "did it change" checks).
    public var kind: String {
        switch self {
        case .off: return "off"
        case .connecting: return "connecting"
        case .connected: return "connected"
        case .retrying: return "retrying"
        case .reauthenticating: return "reauthenticating"
        case .stopped: return "stopped"
        }
    }
}
