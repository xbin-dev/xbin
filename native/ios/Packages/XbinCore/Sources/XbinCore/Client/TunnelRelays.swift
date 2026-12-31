import Foundation

/// Which relays a workspace may be found at (D404). Its ticket names one, and
/// is brought up to date only over the tunnel; on n0's public relays the
/// workspace moves to another by itself (whichever is nearest, or up), so a
/// phone that was away meanwhile holds the name of a relay where nobody
/// answers — and would for good, as only a connection renews the ticket.
public enum TunnelRelays {
    /// How long the ticket's relay is tried alone.
    public static let patience: Double = 2

    /// The relay itself, without a path its URL may have: a phone may have been
    /// paired when the workspace's setting read "https://relay.example.org/relay".
    /// IrohLib before 2.0.0 looked for the relay at the root all the same; since
    /// then it looks under the path, where there is nothing.
    public static func root(_ url: String) -> String {
        guard var c = URLComponents(string: url), c.host != nil else { return url }
        c.path = "/"
        return c.string ?? url
    }

    /// n0's relays to try beside `ticketRelay`: the rest of `known` when the
    /// ticket's is n0's too. None for a relay of one's own (it never moves,
    /// and n0 is not told about it), nor with a token (it belongs to one relay).
    public static func others(than ticketRelay: String, known: [String], token: String?) -> [String] {
        guard token == nil, isN0(ticketRelay, known: known) else { return [] }
        var seen: Set<String> = [key(ticketRelay)]
        return known.filter { seen.insert(key($0)).inserted }
    }

    /// One of n0's: on the list this build knows, or under its domain (a
    /// relay n0 has since retired is the one to look past).
    static func isN0(_ url: String, known: [String]) -> Bool {
        if known.contains(where: { key($0) == key(url) }) { return true }
        return host(url)?.hasSuffix(".relay.n0.iroh.link") ?? false
    }

    /// A relay's host without the root's dot, for a line in the diagnostics.
    public static func host(_ url: String) -> String? {
        URLComponents(string: url)?.host.map { h in (h.hasSuffix(".") ? String(h.dropLast()) : h).lowercased() }
    }

    private static func key(_ url: String) -> String {
        guard let h = host(url) else { return url }
        return "\(h):\(URLComponents(string: url)?.port ?? 0)"
    }

    /// `dial` on `first`; without an answer after `patience` seconds, or as
    /// soon as it fails, on every one of `others` as well (`widened` is told).
    /// The first connection wins, and one that comes after it goes to
    /// `discard`. When all fail the error is `first`'s. A cancelled caller
    /// returns at once.
    public static func dial<C: Sendable>(_ first: String, others: [String], patience: Double = patience,
                                         sleep: @escaping Deadline.Sleep = Deadline.realSleep,
                                         widened: @escaping @Sendable () -> Void = {},
                                         discard: @escaping @Sendable (C) async -> Void,
                                         dial: @escaping @Sendable (String) async throws -> C) async throws -> C {
        let race = Race(first: first, others: others, widened: widened, discard: discard, dial: dial)
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { k in
                Task { await race.start(k, patience: patience, sleep: sleep) }
            }
        } onCancel: {
            Task { await race.settle(.failure(CancellationError())) }
        }
    }

    private actor Race<C: Sendable> {
        private let first: String
        private var others: [String]
        private let widened: @Sendable () -> Void
        private let discard: @Sendable (C) async -> Void
        private let dial: @Sendable (String) async throws -> C
        private var waiting: CheckedContinuation<C, any Error>?
        private var result: Result<C, any Error>?
        private var running = 0
        private var firstError: (any Error)?
        private var timer: Task<Void, Never>?

        init(first: String, others: [String], widened: @escaping @Sendable () -> Void,
             discard: @escaping @Sendable (C) async -> Void, dial: @escaping @Sendable (String) async throws -> C) {
            self.first = first
            self.others = others
            self.widened = widened
            self.discard = discard
            self.dial = dial
        }

        func start(_ k: CheckedContinuation<C, any Error>, patience: Double, sleep: @escaping Deadline.Sleep) {
            // (cancelled before it began)
            if let result { return k.resume(with: result) }
            waiting = k
            run(first)
            guard !others.isEmpty else { return }
            timer = Task { [weak self] in
                try? await sleep(patience)
                guard !Task.isCancelled else { return }
                await self?.widen()
            }
        }

        private func widen() {
            guard result == nil, !others.isEmpty else { return }
            let more = others
            others = []
            widened()
            for relay in more { run(relay) }
        }

        private func run(_ relay: String) {
            running += 1
            Task {
                do {
                    let c = try await dial(relay)
                    if result == nil { settle(.success(c)) } else { await discard(c) }
                } catch {
                    failed(relay, error)
                }
            }
        }

        private func failed(_ relay: String, _ error: any Error) {
            running -= 1
            if relay == first {
                firstError = error
                widen()
            }
            if running == 0 { settle(.failure(firstError ?? error)) }
        }

        func settle(_ r: Result<C, any Error>) {
            guard result == nil else { return }
            result = r
            timer?.cancel()
            waiting?.resume(with: r)
            waiting = nil
        }
    }
}
