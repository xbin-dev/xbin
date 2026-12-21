import Foundation

/// A step that ran out of its time (a tunnel's dial, its probe, a stream it
/// couldn't open, a refresh's step, D211, D395). ``description`` is what
/// the person reads: ``words`` when the caller gave the sentence (the
/// workspace didn't answer in 8 s), else "`what` took longer than N s".
public struct DeadlineExceeded: Error, Sendable, Equatable, CustomStringConvertible {
    public var what: String
    public var seconds: Double
    public var words: String?

    public init(what: String, seconds: Double, words: String? = nil) {
        self.what = what
        self.seconds = seconds
        self.words = words
    }

    public var description: String { words ?? "\(what) took longer than \(Deadline.secondsText(seconds))" }
}

/// `work`, or ``DeadlineExceeded`` after `seconds`, whichever comes first.
/// The work keeps running when the time ran out (an FFI call doesn't hear
/// cancellation) but nobody waits for it; `onTimeout` runs then (it closes
/// what the work holds), and `cancelOnTimeout` also cancels the work's task
/// (a request that hears cancellation stops). With `followsCancellation`, a
/// caller that is cancelled stops waiting at once and cancels the work;
/// without it, it waits as long as it would have. The clock is injected:
/// tests pass a `sleep` they release themselves, never a real wait.
public enum Deadline {
    public typealias Sleep = @Sendable (Double) async -> Void

    /// The real clock: `Task.sleep`, ended early by cancellation.
    public static let realSleep: Sleep = { s in try? await Task.sleep(nanoseconds: UInt64(max(0, s) * 1e9)) }

    public static func run<T: Sendable>(_ seconds: Double, _ what: String, words: String? = nil, sleep: @escaping Sleep = realSleep,
                                        cancelOnTimeout: Bool = false, followsCancellation: Bool = true,
                                        onTimeout: @escaping @Sendable () async -> Void = {},
                                        _ work: @escaping @Sendable () async throws -> T) async throws -> T {
        let once = OnceResult<T>()
        let job = Task {
            do { once.resume(.success(try await work())) } catch { once.resume(.failure(error)) }
        }
        let timer = Task {
            await sleep(seconds)
            guard !Task.isCancelled else { return }
            if once.resume(.failure(DeadlineExceeded(what: what, seconds: seconds, words: words))) {
                if cancelOnTimeout { job.cancel() }
                await onTimeout()
            }
        }
        defer { timer.cancel() }
        guard followsCancellation else { return try await once.value }
        return try await withTaskCancellationHandler {
            try await once.value
        } onCancel: {
            // the caller went away: so does the work, and nobody waits
            job.cancel()
            once.resume(.failure(CancellationError()))
        }
    }

    /// `8 s`, `0.5 s`, `75 s`.
    public static func secondsText(_ s: Double) -> String {
        s >= 1 && s == s.rounded() ? "\(Int(s)) s" : s < 10 ? "\((s * 10).rounded() / 10) s" : "\(Int(s.rounded())) s"
    }
}

/// A value delivered once and awaited by any number (a race's winner).
final class OnceResult<T: Sendable>: @unchecked Sendable {
    private let lock = NSLock()
    private var result: Result<T, any Error>?
    private var waiters: [CheckedContinuation<T, any Error>] = []

    /// The first call wins (true); later ones are ignored.
    @discardableResult
    func resume(_ r: Result<T, any Error>) -> Bool {
        lock.lock()
        guard result == nil else { lock.unlock(); return false }
        result = r
        let ws = waiters
        waiters = []
        lock.unlock()
        for w in ws { w.resume(with: r) }
        return true
    }

    var value: T {
        get async throws {
            try await withCheckedThrowingContinuation { k in
                lock.lock()
                if let r = result {
                    lock.unlock()
                    k.resume(with: r)
                } else {
                    waiters.append(k)
                    lock.unlock()
                }
            }
        }
    }
}
