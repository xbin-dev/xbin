import Foundation

/// When a workspace may have the device's owner confirm a sign-in (Face ID,
/// Touch ID), and that such prompts come one at a time (D408).
///
/// A device sign-in shows the system's prompt, and anything that sends a
/// request can start one: a refresh, the live-updates socket, a push
/// registration, each for every workspace the app has. Two prompts at once
/// cancel each other, and one that goes away brings the app "to the front"
/// again, which starts all of that over: a person with two workspaces was
/// asked for a finger without end (2026-12-23). So:
///
/// - by itself only the workspace open in front asks (``setOpen(_:)``: none
///   in the background or behind the app's lock); another one's request ends
///   as ``SignInError/notOpen``, nothing sent;
/// - a prompt that gave no session is not followed by another until the
///   person does something: every later sign-in ends as the first did
///   (``hold(_:_:)``, ``release(_:)``);
/// - what the person asks for themselves passes both;
/// - one prompt is on screen at a time, whoever's it is (``turn(_:)``).
///
/// Set from the main actor, read from each workspace's auth actor: a lock,
/// so what the app says holds for the very next request.
public final class SignInGate: @unchecked Sendable {
    private let lock = NSLock()
    private var open: String?
    private var held: [String: SignInError] = [:]
    private var busy = false
    private var queue: [(id: UInt64, go: CheckedContinuation<Void, any Error>)] = []
    private var tickets: UInt64 = 0

    public init() {}

    private func locked<T>(_ f: () throws -> T) rethrows -> T {
        lock.lock()
        defer { lock.unlock() }
        return try f()
    }

    // MARK: who may ask

    /// The workspace open in front of the person, or nil: none.
    public func setOpen(_ workspace: String?) { locked { open = workspace } }
    public var openWorkspace: String? { locked { open } }

    /// Throws why `workspace` may not ask by itself now.
    public func check(_ workspace: String) throws {
        try locked {
            guard open == workspace else { throw SignInError.notOpen }
            if let e = held[workspace] { throw e }
        }
    }

    /// A prompt of `workspace`'s ended without a session.
    public func hold(_ workspace: String, _ error: SignInError) { locked { held[workspace] = error } }

    /// The person did something (opened the workspace, asked for a try, came
    /// back to the app), or it signed in: it may ask again. nil: every one —
    /// but one signed out of, which waits to be opened or asked for.
    public func release(_ workspace: String?) {
        locked { if let workspace { held[workspace] = nil } else { held = held.filter { $0.value == .signedOut } } }
    }

    // MARK: one at a time

    /// Runs `body` when no other prompt is up: first come, first served. A
    /// caller cancelled while it waits throws and never runs.
    public func turn<T: Sendable>(_ body: @Sendable () async throws -> T) async throws -> T {
        try await enter()
        defer { leave() }
        return try await body()
    }

    /// Prompts waiting for theirs (tests).
    var waiting: Int { locked { queue.count } }

    private func enter() async throws {
        let id = locked { () -> UInt64 in tickets += 1; return tickets }
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { (k: CheckedContinuation<Void, any Error>) in
                let now: Result<Void, any Error>? = locked {
                    if Task.isCancelled { return .failure(CancellationError()) }
                    if !busy { busy = true; return .success(()) }
                    queue.append((id, k))
                    return nil
                }
                if let now { k.resume(with: now) }
            }
        } onCancel: {
            let k = locked { () -> CheckedContinuation<Void, any Error>? in
                guard let i = queue.firstIndex(where: { $0.id == id }) else { return nil }
                return queue.remove(at: i).go
            }
            k?.resume(throwing: CancellationError())
        }
    }

    private func leave() {
        let next = locked { () -> CheckedContinuation<Void, any Error>? in
            if queue.isEmpty { busy = false; return nil }
            return queue.removeFirst().go
        }
        next?.resume()
    }
}
