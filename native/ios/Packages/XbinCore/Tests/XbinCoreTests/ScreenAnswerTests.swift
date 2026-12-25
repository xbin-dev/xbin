import Foundation
import Testing
@testable import XbinCore

/// A screen of the system's that may go without a word (``ScreenAnswer``).
@MainActor
struct ScreenAnswerTests {
    private let tick = Duration.microseconds(1)

    @Test func whatItSaid() async {
        let a = ScreenAnswer<[String]>(otherwise: [])
        var looks = 0
        let v = await a.wait(every: tick) {
            looks += 1
            if looks == 3 { a.say(["ada"]); a.say([]) } // (the first word counts)
            return true
        }
        #expect(v == ["ada"] && looks == 3)
    }

    /// Nothing, said, is an answer (an alert's Cancel): the wait is over.
    @Test func saidNothing() async {
        let a = ScreenAnswer<String?>(otherwise: "gone")
        var looks = 0
        let v = await a.wait(every: tick) { looks += 1; a.say(nil); return true }
        #expect(v == nil && looks == 1)
    }

    @Test func goneWithoutAWord() async {
        var looks = 0
        let v = await ScreenAnswer<[String]>(otherwise: []).wait(every: tick, patience: 4) { looks += 1; return looks < 10 }
        #expect(v == [] && looks == 13, "four looks after it went: \(looks)")
    }

    /// One that takes a moment to come up isn't gone; one that never does is, in the end.
    @Test func slowToComeUpOrNever() async {
        let a = ScreenAnswer<[String]>(otherwise: [])
        var looks = 0
        let v = await a.wait(every: tick, start: 20, patience: 3) {
            looks += 1
            if looks == 30 { a.say(["ada"]) }
            return looks > 15
        }
        #expect(v == ["ada"])
        looks = 0
        #expect(await ScreenAnswer<[String]>(otherwise: []).wait(every: tick, start: 20, patience: 3) { looks += 1; return false } == [])
        #expect(looks == 20)
    }

    @Test func aWordAfterItWent() async {
        let a = ScreenAnswer<String?>(otherwise: nil)
        var looks = 0
        let v = await a.wait(every: tick, patience: 5) {
            looks += 1
            if looks == 8 { a.say("late") }
            return looks < 5
        }
        #expect(v == "late")
    }

    /// Put back up before it had gone for good (a swipe let go halfway, a screen changing hands).
    @Test func backAgain() async {
        let up = [true, false, false, true, false, false, false]
        var looks = 0
        _ = await ScreenAnswer<Int>(otherwise: 0).wait(every: tick, patience: 3) { defer { looks += 1 }; return up[min(looks, up.count - 1)] }
        #expect(looks == 7)
    }

    @Test func untilItIsGone() async {
        var looks = 0
        await ScreenAnswer<Int>.gone(every: tick, most: 60) { looks += 1; return looks < 5 }
        #expect(looks >= 5)
        looks = 0
        await ScreenAnswer<Int>.gone(every: tick, most: 7) { looks += 1; return true }
        #expect(looks == 7, "never for ever")
    }
}
