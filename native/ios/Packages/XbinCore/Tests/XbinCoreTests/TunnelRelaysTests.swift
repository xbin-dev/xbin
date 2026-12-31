import Foundation
import Testing
@testable import XbinCore

/// Finding a workspace whose ticket names a relay it has left (D404).
@Suite struct TunnelRelaysTests {
    static let n0 = ["aps1-1", "euc1-1", "use1-1", "usw1-1"].map { "https://\($0).relay.n0.iroh.link./" }

    @Test func onlyN0TicketsLookFurther() {
        #expect(TunnelRelays.others(than: Self.n0[1], known: Self.n0, token: nil) == [Self.n0[0], Self.n0[2], Self.n0[3]])
        #expect(TunnelRelays.others(than: "https://euc1-1.relay.n0.iroh.link", known: Self.n0, token: nil).count == 3)
        // one n0 has retired since: all of today's
        #expect(TunnelRelays.others(than: "https://old1-1.relay.n0.iroh.link./", known: Self.n0, token: nil) == Self.n0)
        // one's own relay, or a token: never n0's
        #expect(TunnelRelays.others(than: "https://relay.example.org/", known: Self.n0, token: nil).isEmpty)
        #expect(TunnelRelays.others(than: "https://relay.n0.iroh.link.example.org/", known: Self.n0, token: nil).isEmpty)
        #expect(TunnelRelays.others(than: Self.n0[1], known: Self.n0, token: "tok").isEmpty)
    }

    @Test func aRelaysPathIsLeftOut() {
        #expect(TunnelRelays.root("https://relay.example.org/relay") == "https://relay.example.org/")
        #expect(TunnelRelays.root("http://127.0.0.1:3340/a/b/") == "http://127.0.0.1:3340/")
        #expect(TunnelRelays.root("https://relay.example.org") == "https://relay.example.org/")
        #expect(TunnelRelays.root(Self.n0[0]) == Self.n0[0])
        #expect(TunnelRelays.root("not a url") == "not a url")
    }

    /// What the race did, and gates the test opens.
    actor Script {
        var dialed: [String] = [], discarded: [String] = []
        private var open: [String: Result<String, any Error>] = [:]
        private var waits: [String: CheckedContinuation<String, any Error>] = [:]
        private var watchers: [(() -> Bool, CheckedContinuation<Void, Never>)] = []

        func dial(_ r: String) async throws -> String {
            dialed.append(r)
            check()
            if let o = open[r] { return try o.get() }
            return try await withCheckedThrowingContinuation { waits[r] = $0 }
        }
        func answer(_ r: String, _ v: Result<String, any Error>) {
            if let w = waits.removeValue(forKey: r) { w.resume(with: v) } else { open[r] = v }
        }
        func discard(_ c: String) { discarded.append(c); check() }
        func dialed(_ n: Int) async { await until { self.dialed.count >= n } }
        func discarded(_ n: Int) async { await until { self.discarded.count >= n } }
        private func until(_ c: @escaping () -> Bool) async {
            if c() { return }
            await withCheckedContinuation { watchers.append((c, $0)) }
        }
        private func check() {
            let ready = watchers.filter { $0.0() }
            watchers.removeAll { $0.0() }
            for w in ready { w.1.resume() }
        }
    }

    struct Bad: Error, Equatable { let why: String }

    static func race(_ s: Script, others: [String] = ["b", "c"], sleep: @escaping Deadline.Sleep) -> Task<String, any Error> {
        Task {
            try await TunnelRelays.dial("a", others: others, sleep: sleep, discard: { await s.discard($0) }, dial: { try await s.dial($0) })
        }
    }
    static let never: Deadline.Sleep = { _ in try? await Task.sleep(nanoseconds: 3_600_000_000_000) }
    static let atOnce: Deadline.Sleep = { _ in }

    @Test func theTicketsRelayAlone() async throws {
        let s = Script()
        await s.answer("a", .success("A"))
        #expect(try await Self.race(s, sleep: Self.never).value == "A")
        #expect(await s.dialed == ["a"])
    }

    @Test func aSilentRelayIsLookedPast() async throws {
        let s = Script()
        let t = Self.race(s, sleep: Self.atOnce)
        await s.dialed(3)
        await s.answer("c", .success("C"))
        #expect(try await t.value == "C")
        // what still arrives is closed, not leaked
        await s.answer("a", .success("A"))
        await s.answer("b", .success("B"))
        await s.discarded(2)
        #expect(await Set(s.discarded) == ["A", "B"])
    }

    @Test func aFailedRelayIsLookedPastAtOnce() async throws {
        let s = Script()
        await s.answer("a", .failure(Bad(why: "a")))
        await s.answer("b", .success("B"))
        await s.answer("c", .failure(Bad(why: "c")))
        #expect(try await Self.race(s, sleep: Self.never).value == "B")
    }

    @Test func theFirstIsStillWaitedForWhenTheOthersFail() async throws {
        let s = Script()
        await s.answer("b", .failure(Bad(why: "b")))
        await s.answer("c", .failure(Bad(why: "c")))
        let t = Self.race(s, sleep: Self.atOnce)
        await s.dialed(3)
        await s.answer("a", .success("A"))
        #expect(try await t.value == "A")
    }

    @Test func allFailedSaysTheTicketsError() async {
        let s = Script()
        for r in ["a", "b", "c"] { await s.answer(r, .failure(Bad(why: r))) }
        await #expect(throws: Bad(why: "a")) { try await Self.race(s, sleep: Self.never).value }
        let alone = Script()
        await alone.answer("a", .failure(Bad(why: "a")))
        await #expect(throws: Bad(why: "a")) { try await Self.race(alone, others: [], sleep: Self.never).value }
    }

    @Test func aCancelledCallerReturnsAndNothingLeaks() async {
        let s = Script()
        let t = Self.race(s, sleep: Self.never)
        await s.dialed(1)
        t.cancel()
        await #expect(throws: CancellationError.self) { try await t.value }
        await s.answer("a", .success("A"))
        await s.discarded(1)
        #expect(await s.dialed == ["a"])
    }
}
