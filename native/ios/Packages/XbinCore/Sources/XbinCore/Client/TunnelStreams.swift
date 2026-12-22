import Foundation

/// A request's way through the app tunnel (D211, D395): a new stream on
/// the connection in use, opened within ``openDeadline``, then whatever the
/// caller runs on it (the IK handshake). A stream that can't be opened in
/// time — iroh waits while the peer allows no more streams, or the
/// connection is dead without having said so — marks the connection dead,
/// and the request gets one more try on a new connection, instead of
/// sitting in URLSession's 60 s idle timeout as it did.
///
/// The app's TunnelSession supplies the connection (its ``ready()``, which
/// brings a new one up after a dead one) and the handshake; this decides.
public enum TunnelStreams {
    /// How long opening a stream may take on a connection that has answered.
    public static let openDeadline: Double = 10

    /// The words of a stream that didn't open in time.
    public static func openWords(_ seconds: Double) -> String {
        "the tunnel didn't open a stream in \(Deadline.secondsText(seconds))"
    }

    /// A new stream on `connection`, or ``DeadlineExceeded`` after
    /// `deadline`; a stream that arrives after the deadline is cancelled,
    /// never leaked.
    public static func open(_ connection: any TunnelConnection, deadline: Double = openDeadline,
                            sleep: @escaping Deadline.Sleep = Deadline.realSleep) async throws -> any ByteStream {
        let late = LateStream()
        // (a cancelled caller waits as it would have, as for the handshake after it: a stream is never left unowned)
        return try await Deadline.run(deadline, "opening a stream through the tunnel", words: openWords(deadline), sleep: sleep,
                                      followsCancellation: false, onTimeout: { await late.abandon() }) {
            let s = try await connection.openStream()
            guard await late.keep(s) else { throw CancellationError() }
            return StreamBox(s)
        }.stream
    }

    /// One request's tries: each asks `connection` for the connection in use
    /// (it brings one up, a new one after a dead one; nil: none could be had
    /// this time), runs `open` on it, and when that fails tells `dead` which
    /// connection failed and why (it lets go of it) before the next try.
    /// The last try's error is thrown.
    public static func failover<T>(attempts: Int = 2,
                                   isolation: isolated (any Actor)? = #isolation,
                                   connection: () async throws -> (id: Int, connection: any TunnelConnection)?,
                                   open: (any TunnelConnection) async throws -> T,
                                   dead: (_ id: Int, _ error: any Error, _ attempt: Int) async -> Void) async throws -> T {
        var last: any Error = DeadlineExceeded(what: "the tunnel", seconds: 0, words: "the tunnel isn't connected")
        for attempt in 1...max(1, attempts) {
            guard let c = try await connection() else { continue }
            do {
                return try await open(c.connection)
            } catch {
                if error is CancellationError { throw error }
                last = error
                await dead(c.id, error, attempt)
            }
        }
        throw last
    }
}

/// `any ByteStream` through ``Deadline/run`` (its value must be Sendable,
/// which the protocol is).
private struct StreamBox: Sendable {
    let stream: any ByteStream
    init(_ s: any ByteStream) { stream = s }
}

/// A stream opened after nobody waits for it any more is cancelled.
private actor LateStream {
    private var abandoned = false
    private var stream: (any ByteStream)?

    /// The open returned `s`: false when the deadline had passed (then it is cancelled).
    func keep(_ s: any ByteStream) async -> Bool {
        if abandoned {
            await s.cancel()
            return false
        }
        stream = s
        return true
    }

    func abandon() async {
        abandoned = true
        if let s = stream {
            stream = nil
            await s.cancel()
        }
    }
}
