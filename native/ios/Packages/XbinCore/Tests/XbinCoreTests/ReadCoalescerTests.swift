import Testing
@testable import XbinCore

/// ReadCoalescer: one read per burst, and no event lost — the catalog's,
/// the session directory's and an agent's session rows' re-reads.
@MainActor @Suite struct ReadCoalescerTests {
    /// Holds whoever passes until it is opened.
    actor Gate {
        private var open = false
        private var waiting: [CheckedContinuation<Void, Never>] = []
        func pass() async {
            if open { return }
            await withCheckedContinuation { waiting.append($0) }
        }
        func release() {
            open = true
            for c in waiting { c.resume() }
            waiting = []
        }
    }

    /// The server and what the model shows: an answer is the list as the
    /// server had it when the request came in.
    @MainActor final class World {
        var list = "old"
        var shown = ""
        var reads = 0
    }

    private func until(_ ok: @MainActor () -> Bool) async {
        for _ in 0..<10_000 where !ok() { await Task.yield() }
    }

    @Test func anEventWhileTheReadIsInFlightReadsAgain() async {
        let w = World(), held = Gate()
        let c = ReadCoalescer(wait: {}, read: {
            w.reads += 1
            let answer = w.list                     // xbind read the list for this answer…
            if w.reads == 1 { await held.pass() }   // …and the GET is held open (a tunnel's round trip)
            w.shown = answer
        })
        c.schedule()
        await until { w.reads == 1 }
        // the change, and its event, while the first read is in flight
        w.list = "new"
        c.schedule()
        await held.release()                        // the first read ends with the OLD list
        await c.settled()
        #expect(w.reads == 2, "one more read for the event that came during the first")
        #expect(w.shown == "new", "the model ends on the new list")
        #expect(c.idle)
    }

    @Test func aBurstDuringTheWaitIsOneRead() async {
        let w = World(), window = Gate()
        let c = ReadCoalescer(wait: { await window.pass() }, read: { w.reads += 1; w.shown = w.list })
        for _ in 0..<5 { c.schedule() }            // a burst, all during the wait: the read about to start covers them
        w.list = "new"
        c.schedule()
        await window.release()
        await c.settled()
        #expect(w.reads == 1 && w.shown == "new")
    }

    @Test func manyEventsDuringTheReadQueueOneMore() async {
        let w = World(), held = Gate()
        let c = ReadCoalescer(wait: {}, read: {
            w.reads += 1
            let answer = w.list
            if w.reads == 1 { await held.pass() }
            w.shown = answer
        })
        c.schedule()
        await until { w.reads == 1 }
        w.list = "newer"
        for _ in 0..<5 { c.schedule() }
        await held.release()
        await c.settled()
        #expect(w.reads == 2 && w.shown == "newer", "at most one queued, however many arrive")
        // and later, idle again: an event starts a pass of its own
        w.list = "newest"
        c.schedule()
        await c.settled()
        #expect(w.reads == 3 && w.shown == "newest")
    }
}
