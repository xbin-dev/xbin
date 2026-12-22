import Foundation
import Testing
import XbinCore

// A request's way through the app tunnel (XbinCore's TunnelStreams, D395):
// a stream that can't be opened on the connection in use within its 10 s
// fails over to a new connection — before, the request sat in URLSession's
// 60 s idle timeout. With this file's doubles (MemoryStream, Gate, Seen) and
// a clock the test moves: nothing here waits for real time.

/// A clock whose sleeps end when the test says.
final class StepClock: @unchecked Sendable {
    private let lock = NSLock()
    private var sleepers: [UUID: (s: Double, k: CheckedContinuation<Void, Never>)] = [:]
    var waiting: [Double] { lock.lock(); defer { lock.unlock() }; return sleepers.values.map(\.s).sorted() }

    func sleep(_ s: Double) async {
        let id = UUID()
        await withTaskCancellationHandler {
            await withCheckedContinuation { (k: CheckedContinuation<Void, Never>) in
                lock.lock()
                if Task.isCancelled { lock.unlock(); k.resume(); return }
                sleepers[id] = (s, k)
                lock.unlock()
            }
        } onCancel: {
            lock.lock()
            let k = sleepers.removeValue(forKey: id)?.k
            lock.unlock()
            k?.resume()
        }
    }

    /// Every sleep of `s` seconds is over.
    func elapse(_ s: Double) {
        lock.lock()
        let due = sleepers.filter { $0.value.s == s }
        for id in due.keys { sleepers[id] = nil }
        lock.unlock()
        for v in due.values { v.k.resume() }
    }
}

/// A connection whose streams don't open until its gate does (a peer at
/// its stream limit, a connection dead without having said so).
struct StallingConnection: TunnelConnection {
    let localId = Data(repeating: 1, count: 32)
    var remoteId = Data(repeating: 2, count: 32)
    let gate: Gate
    let asked = Seen()
    let opened: MemoryStream
    func openStream() async throws -> any ByteStream {
        asked.add("open")
        await gate.wait()
        return opened
    }
    func close() async {}
}

@Suite struct TunnelStreamsTests {
    @Test func aStreamThatDoesntOpenInTimeFailsOverToANewConnection() async throws {
        let clock = StepClock()
        let stalled = Gate()
        let (late, _) = MemoryStream.pair()
        let first = StallingConnection(gate: stalled, opened: late)
        let (good, _) = MemoryStream.pair()
        let open = Gate()
        await open.open()
        let second = StallingConnection(remoteId: Data(repeating: 3, count: 32), gate: open, opened: good)
        let dead = Seen()

        let result = Task { @MainActor () -> Int in
            var given = 0
            return try await TunnelStreams.failover(connection: {
                given += 1
                return given == 1 ? (id: 1, connection: first) : (id: 2, connection: second)
            }, open: { c in
                _ = try await TunnelStreams.open(c, sleep: { await clock.sleep($0) })
                return c.remoteId == second.remoteId ? 2 : 1
            }, dead: { id, error, attempt in
                dead.add("\(id) attempt \(attempt): \(error)")
            })
        }
        // the first connection's open is in, its deadline armed: the time runs out
        while first.asked.all.isEmpty || clock.waiting != [10] { await Task.yield() }
        clock.elapse(10)
        #expect(try await result.value == 2, "the request went through the new connection")
        #expect(dead.all == ["1 attempt 1: the tunnel didn't open a stream in 10 s"])
        #expect(second.asked.all == ["open"])
        // the stream the first connection opens after all is cancelled, never used
        await stalled.open()
        while !(await late.outbound.isCancelled) { await Task.yield() }
    }

    @Test func theLastTrysErrorIsThrown() async {
        struct Refused: Error, CustomStringConvertible { var description: String { "refused" } }
        let tries = Seen()
        await #expect(throws: Refused.self) {
            _ = try await TunnelStreams.failover(connection: {
                (id: 7, connection: FakeConnection(localId: Data(), remoteId: Data(), serve: { _ in }) as any TunnelConnection)
            },
                                                 open: { _ -> Int in throw Refused() },
                                                 dead: { id, _, attempt in tries.add("\(id)/\(attempt)") })
        }
        #expect(tries.all == ["7/1", "7/2"], "two tries, each connection let go of")
        // no connection to be had: nothing opened, the tunnel's words
        await #expect(throws: DeadlineExceeded.self) {
            _ = try await TunnelStreams.failover(connection: { nil }, open: { _ in 1 }, dead: { _, _, _ in })
        }
    }

    @Test func aStreamThatOpensInTimeIsUsed() async throws {
        let clock = StepClock()
        let (s, _) = MemoryStream.pair()
        let ok = Gate()
        await ok.open()
        let c = StallingConnection(gate: ok, opened: s)
        let got = try await TunnelStreams.open(c, sleep: { await clock.sleep($0) })
        #expect((got as? MemoryStream)?.outbound === s.outbound)
        #expect(clock.waiting.isEmpty, "its deadline let go of")
        #expect(TunnelStreams.openWords(10) == "the tunnel didn't open a stream in 10 s")
    }
}
