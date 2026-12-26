import Foundation
import Testing
@testable import XbinRendererModel

/// Who is heard, and who is told (D426): one listener, begun by a tap; what
/// was said is its composer's alone, and leaves the app by ✓ only.
@Suite struct DictationTests {
    let mail = DictationSeat(view: UUID(), composer: "r.2")
    let agent = DictationSeat(view: UUID(), composer: "r.2") // (the same key in another tile's tree)

    func desk(_ seat: DictationSeat, saying words: String...) -> (DictationDesk, DictationDesk.Turn) {
        var d = DictationDesk()
        let t = d.tapped(seat, inFront: true)!
        d.began(t)
        for w in words { d.heard(w, ended: false, t) }
        return (d, t)
    }

    @Test func aTapInFrontAndNothingElse() {
        var d = DictationDesk()
        #expect(d.tapped(mail, inFront: false) == nil)
        #expect(d.on == nil && d.state(mail) == nil)
        let t = d.tapped(mail, inFront: true)
        #expect(t != nil)
        #expect(d.state(mail) == nil, "nothing shows before the mic is on: the system may still ask")
        d.began(t!)
        #expect(d.state(mail) == DictationState(words: "", hearing: true))
    }

    @Test func aComposerSeesItsOwnWordsAlone() {
        let (d, _) = desk(mail, saying: "the", "the salary list")
        #expect(d.state(mail)?.words == "the salary list")
        #expect(d.state(agent) == nil)
        #expect(d.state(DictationSeat(view: mail.view, composer: "r.0.2")) == nil, "nor does another composer of the same tile")
        var other = d
        #expect(other.accept(agent) == "", "and ✓ on another gives it nothing")
        #expect(other.state(mail)?.words == "the salary list")
    }

    @Test func acceptedOnce() {
        var (d, t) = desk(mail, saying: "send it")
        #expect(d.accept(mail) == "send it")
        #expect(d.on == nil && d.state(mail) == nil)
        #expect(d.accept(mail) == "")
        d.heard("send it now", ended: false, t)
        #expect(d.state(mail) == nil, "what the recognizer says afterwards is nobody's")
    }

    @Test func anotherTapTakesTheMicAndLeavesTheWords() {
        var (d, t) = desk(mail, saying: "half a sentence")
        let u = d.tapped(agent, inFront: true)!
        #expect(d.on == agent)
        #expect(d.state(mail) == DictationState(words: "half a sentence", hearing: false))
        d.began(u)
        d.heard("other words", ended: false, u)
        d.heard("half a sentence and more", ended: false, t) // a late report of the first
        #expect(d.state(agent)?.words == "other words")
        #expect(d.state(mail)?.words == "half a sentence")
        #expect(d.accept(mail) == "half a sentence")
        #expect(d.on == agent, "✓ on the one that waits doesn't stop the one that is heard")
    }

    @Test func theBackgroundTurnsItOffAndKeepsTheWords() {
        var (d, t) = desk(mail, saying: "a long ask")
        d.hush()
        #expect(d.on == nil)
        d.heard("a long ask that goes on", ended: false, t)
        #expect(d.state(mail) == DictationState(words: "a long ask", hearing: false))
        // nothing said: nothing to wait for
        var (e, _) = desk(mail)
        e.hush()
        #expect(e.state(mail) == nil)
    }

    @Test func aTileThatLeftIsNotHeardAndKeepsNothing() {
        var (d, t) = desk(mail, saying: "a secret")
        d.left(agent.view)
        #expect(d.on == mail, "another tile's leaving is nothing to it")
        d.left(mail.view)
        #expect(d.on == nil && d.state(mail) == nil)
        d.heard("a secret and more", ended: false, t)
        #expect(d.state(mail) == nil)
        // held words go as well
        var (e, _) = desk(mail, saying: "held")
        e.hush()
        e.left(mail.view)
        #expect(e.state(mail) == nil)
    }

    @Test func aTileThatLeftWhileTheSystemAsked() {
        var d = DictationDesk()
        let t = d.tapped(mail, inFront: true)!
        d.left(mail.view)
        #expect(!d.wants(t), "the mic is not opened once the permission is there")
        // nor for a start that another one overtook
        let first = d.tapped(mail, inFront: true)!, second = d.tapped(mail, inFront: true)!
        #expect(!d.wants(first) && d.wants(second))
        d.began(first)
        #expect(d.state(mail) == nil)
    }

    @Test func cancelDropsIt() {
        var (d, _) = desk(mail, saying: "never mind")
        d.drop(mail)
        #expect(d.on == nil && d.state(mail) == nil)
    }

    // MARK: The recognizer's reports

    func words(_ reports: [(String, Bool)]) -> String {
        var h = HeardWords()
        for (t, ended) in reports { h.partial(t, ended: ended) }
        return h.text
    }

    @Test func aRecognizerThatBeginsAgainAfterAPause() {
        #expect(words([("check", false), ("check the exports", false), ("Check the exports.", true), ("and", false), ("and tell finance", false)])
            == "Check the exports. and tell finance")
        #expect(words([("One.", true), ("two", false), ("Two.", true), ("three", false)]) == "One. Two. three")
        // the same beginning again: a phrase of its own, for its first report is short
        #expect(words([("Add a test.", true), ("Add", false), ("Add a test for Monday", false)]) == "Add a test. Add a test for Monday")
    }

    @Test func aRecognizerThatGoesOn() {
        #expect(words([("Check the exports.", true), ("Check the exports and", false), ("Check the exports and tell finance", true)])
            == "Check the exports and tell finance")
        #expect(words([("check", false), ("", false)]) == "check", "an empty report takes nothing back")
        #expect(words([("check", false), ("cheque", false), ("check it", false)]) == "check it", "within a phrase it corrects itself")
    }

    @Test func intoTheDraft() {
        #expect(Dictated.joined("", " and more ") == "and more")
        #expect(Dictated.joined("Check it", "and more") == "Check it and more")
        #expect(Dictated.joined("Check it\n", "and more") == "Check it\nand more")
        #expect(Dictated.joined("Check it", "  ") == "Check it")
        let from = Date(timeIntervalSince1970: 0)
        #expect(Dictated.clock(from, now: Date(timeIntervalSince1970: 7.9)) == "0:07")
        #expect(Dictated.clock(from, now: Date(timeIntervalSince1970: 125)) == "2:05")
        #expect(Dictated.clock(nil, now: from) == "0:00")
    }
}
