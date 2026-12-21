import Foundation
import Testing
import XbinCore

// The events socket's state as Connection shows it (D395), reported by the
// driver (native/ios/App/Model/WorkspaceEvents.swift) on every change:
// connecting, open since, reconnecting at, signing in again, stopped and
// why — and off while nothing wants it.

@Suite @MainActor struct EventsStateTests {
    @Test func reportsEveryChange() async {
        let (_, _, auth, _) = await makeEvents()
        let sockets = ScriptedSockets()
        let t0 = Date(timeIntervalSince1970: 1_800_000_000)
        // a retry that never comes by itself: the state stays "reconnecting at"
        let events = WorkspaceEvents(auth: auth, makeSocket: sockets.factory,
                                     sleep: { _ in try? await Task.sleep(nanoseconds: 3_600_000_000_000) }, jitter: { 1 },
                                     now: { t0 })
        var seen: [EventStreamState] = []
        events.onState = { seen.append($0) }
        #expect(events.state == .off)
        events.setWanted(true)
        await until("a socket") { sockets.opened.count == 1 }
        #expect(seen == [.connecting])
        sockets.opened[0].signal(.opened)
        #expect(seen.last == .connected(since: t0))
        sockets.opened[0].signal(.closed(.dropped))
        #expect(seen.last == .retrying(at: t0.addingTimeInterval(0.5), why: .dropped))
        #expect(events.state.words(now: t0) == "Reconnecting in 1 s (the socket closed)")
        events.nudge()
        await until("a second socket") { sockets.opened.count == 2 }
        #expect(seen.last == .connecting)
        sockets.opened[1].signal(.closed(.refused(status: 403)))
        #expect(seen.last == .stopped(.refused(403)))
        events.setWanted(false)
        #expect(seen.last == .off)
        #expect(seen.map(\.kind) == ["connecting", "connected", "retrying", "connecting", "stopped", "off"], "one report per change")
    }

    @Test func aFailedReSignIsNoSessionNotARefusal() async {
        let (events, sockets, auth, _) = await makeEvents()
        events.setWanted(true)
        await until("a socket") { sockets.opened.count == 1 }
        await auth.adopt(nil) // a token session, gone: the re-sign finds none
        sockets.opened[0].signal(.closed(.refused(status: 401)))
        await until("stopped") { events.state == .stopped(.noSession) }
        events.setWanted(false)
    }
}
