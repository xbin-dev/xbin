import Foundation

/// Reads something again once for a burst of events — and loses none
/// (the catalog after a `reload`, the session directory after a `term`,
/// an agent's session rows). `schedule()` on an event:
///
/// - while the pass waits (`wait`, the burst's 250 ms), the read about to
///   start covers the event: nothing more;
/// - once the read has started (its request may already have been
///   answered from what the server had before the event), the event marks
///   the pass to run again: one more pass follows when this one ends — at
///   most one queued, however many arrive.
///
/// The model's own guard (`task == nil` until the read ended) dropped an
/// event that came during the read: a tile switched off and on again, or a
/// delete's later `reload`, left the catalog in the earlier state until
/// some unrelated event (2026-12-21).
@MainActor
public final class ReadCoalescer {
    public typealias Wait = @Sendable () async -> Void

    private let wait: Wait
    private let read: @MainActor () async -> Void
    private var task: Task<Void, Never>?
    /// The current pass's read has started: a new event can't be in it.
    private var reading = false
    private var again = false

    /// `wait` is the burst's window before each read; `read` the read.
    public init(wait: @escaping Wait, read: @escaping @MainActor () async -> Void) {
        self.wait = wait
        self.read = read
    }

    /// The burst's ordinary window: 250 ms.
    public static let burst: Wait = { try? await Task.sleep(nanoseconds: 250_000_000) }

    public func schedule() {
        if task != nil {
            if reading { again = true }
            return
        }
        task = Task { [weak self] in await self?.passes() }
    }

    /// Nothing waiting or reading.
    public var idle: Bool { task == nil }

    /// Waits until the passes scheduled so far have ended (tests).
    public func settled() async {
        while let t = task { await t.value }
    }

    private func passes() async {
        repeat {
            again = false
            reading = false
            await wait()
            reading = true
            await read()
        } while again
        reading = false
        task = nil
    }
}
