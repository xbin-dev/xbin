import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

/// The composer's box, the dock over it, an approval's rev 2 (D425, D426).
@MainActor
@Suite struct ComposerBoxTests {
    // MARK: The box

    @Test func oneLineOnlyWhileNobodyWrites() {
        #expect(ComposerBox.oneLine(typing: false, draft: "", hearing: false))
        #expect(!ComposerBox.oneLine(typing: true, draft: "", hearing: false), "it grows with the keyboard, not at the first key")
        #expect(!ComposerBox.oneLine(typing: false, draft: "a", hearing: false))
        #expect(!ComposerBox.oneLine(typing: false, draft: "", hearing: true))
    }

    @Test func whatTheBoxEndsWith() {
        func end(_ draft: String = "", composing: Bool = false, busy: Bool = false, canStop: Bool = true, disabled: Bool = false, mic: Bool = false) -> ComposerBox.End {
            ComposerBox.end(draft: draft, composing: composing, busy: busy, canStop: canStop, disabled: disabled, mic: mic)
        }
        #expect(end() == .init(stop: false, last: .send(ready: false)))
        #expect(end("hi") == .init(stop: false, last: .send(ready: true)))
        #expect(end(" \n") == .init(stop: false, last: .send(ready: false)))
        #expect(end(mic: true) == .init(stop: false, last: .mic))
        #expect(end("hi", mic: true) == .init(stop: false, last: .send(ready: true)), "the mic's place is Send's once something is written")
        #expect(end(composing: true, mic: true) == .init(stop: false, last: .send(ready: true)))
        // a turn runs: Stop, and Send beside it once something is written (the tile queues it)
        #expect(end(busy: true) == .init(stop: true, last: nil))
        #expect(end(busy: true, mic: true) == .init(stop: true, last: .mic))
        #expect(end("then the tests", busy: true) == .init(stop: true, last: .send(ready: true)))
        #expect(end(busy: true, canStop: false) == .init(stop: false, last: .send(ready: false)), "a tile that can't stop shows no Stop")
        // nothing is said or sent into one that is off
        #expect(end("hi", disabled: true, mic: true) == .init(stop: false, last: .send(ready: false)))
        #expect(end(disabled: true, mic: true) == .init(stop: false, last: .send(ready: false)))
    }

    @Test func theControlsShareTheLineWhereTheyFit() throws {
        // a phone: 354 inside, +, the mic, "Follow up" and two pickers
        let l = try #require(ComposerLine(width: 354, plus: 40, end: 40, placeholder: 74, bar: 170))
        #expect(l.textX == 40)
        #expect(l.barX + l.barWidth == 314, "they stand at the end, before the mic")
        #expect(l.barWidth == 170)
        #expect(l.textX + l.textWidth <= l.barX)
        #expect(l.textWidth >= 74)
        // more of them than fit scroll in what is left of the line
        let many = try #require(ComposerLine(width: 354, plus: 40, end: 40, placeholder: 74, bar: 420))
        #expect(many.textWidth >= 74)
        #expect(many.barWidth == 354 - 80 - 74 - 8)
        // long words, or large ones: the controls have the row under them
        #expect(ComposerLine(width: 354, plus: 40, end: 40, placeholder: 230, bar: 170) == nil)
        // …unless they are whole beside words cut to a few: a long placeholder ends in "…", no control is cut
        let cut = try #require(ComposerLine(width: 354, plus: 0, end: 40, placeholder: 190, bar: 175))
        #expect(cut.barWidth == 175)
        #expect(cut.textWidth >= ComposerLine.leastWords && cut.textWidth < 190)
        for bar in stride(from: 20.0, through: 270, by: 10) {
            for words in stride(from: 40.0, through: 400, by: 20) {
                guard let l = ComposerLine(width: 354, plus: 40, end: 40, placeholder: words, bar: bar) else { continue }
                #expect(l.barWidth == bar, "\(bar) of controls beside \(words) of words are cut to \(l.barWidth)")
            }
        }
        // (in large text the words need more: the controls go under them)
        #expect(ComposerLine(width: 354, plus: 40, end: 40, placeholder: 190, bar: 150, least: 160) == nil)
        // a short row of controls still fits beside them
        #expect(ComposerLine(width: 354, plus: 40, end: 40, placeholder: 200, bar: 60) != nil)
        // none: the words have the line, however long
        let bare = try #require(ComposerLine(width: 354, plus: 0, end: 40, placeholder: 900, bar: 0))
        #expect(bare.textX == 8 && bare.textWidth == 354 - 8 - 40 - 8)
    }

    @Test func theTreesComposer() throws {
        func composer(_ p: [String: JSONValue]) -> ChatComposer { ChatComposer(props: Props(p)) }
        let old = composer(["placeholder": "Follow up"])
        #expect(!old.box && !old.dictate && !old.sendWhileBusy)
        #expect(!composer(["style": "bar"]).box)
        let box = composer(["style": "box", "dictate": true, "busy": true])
        #expect(box.box && box.dictate && box.sendWhileBusy)
    }

    // MARK: The dock

    @Test func aDockTakesHalfTheScreenAndNoMoreThanIsLeft() throws {
        // an iPhone, the keyboard down: half of it
        #expect(DockRoom.fit(full: 874, free: 720, composer: 60) == .open(437))
        // the keyboard up: what it and the composer leave, less two lines of the transcript
        #expect(DockRoom.fit(full: 874, free: 400, composer: 100) == .open(244))
        // on its side with the keyboard up there is no room: it folds to a line, or waits for the keyboard to go
        #expect(DockRoom.fit(full: 402, free: 140, composer: 90) == .line)
        #expect(DockRoom.fit(full: 402, free: 90, composer: 96) == .away)
        // on its side without: half
        #expect(DockRoom.fit(full: 402, free: 330, composer: 60) == .open(201))
        // a small sheet: never less than one can decide by
        #expect(DockRoom.fit(full: 240, free: 200, composer: 60) == .open(DockRoom.least))
    }

    func tree(_ json: String) throws -> XbinNode { try #require(mounted(try node(json)).1.root) }

    @Test func whatADockSaysAndWhoseAnswersStayAtItsFoot() throws {
        let dock = try tree(#"""
        {"k":"d","t":"dock","p":{"tone":"warn"},"c":[
          {"k":"d.0","t":"plan","p":{"title":"Release"}},
          {"k":"d.1","t":"approval","p":{"title":"Run a command","settled":{"id":"yes"}}},
          {"k":"d.2","t":"approval","p":{"title":"Write a file","code":"a"}}]}
        """#)
        let w = DockWords(dock)
        #expect(DockWords.answered(dock)?.key == "d.2")
        #expect(w.line == "Write a file")
        #expect(w.spoken == "Waits for you: Write a file")
        let plain = try tree(#"{"k":"d","t":"dock","c":[{"k":"d.0","t":"plan","p":{"title":"Release"}},{"k":"d.1","t":"question","p":{"settled":true}}]}"#)
        #expect(DockWords.answered(plain) == nil)
        #expect(DockWords(plain).spoken == "Release")
        #expect(DockWords(plain).asks != w.asks)
        // something under what is asked: it stands in its place, answers and all, and is still what waits
        let amid = try tree(#"{"k":"d","t":"dock","p":{"tone":"warn"},"c":[{"k":"d.0","t":"question","p":{"title":"Which shop?"}},{"k":"d.1","t":"row","p":{"title":"Notes"}}]}"#)
        #expect(DockWords.answered(amid) == nil)
        #expect(DockWords(amid).spoken == "Waits for you: Which shop?")
    }

    @Test func aScreenDocksItAndLetsTheRowsRunUnder() throws {
        let s = ScreenLayout(try tree(#"""
        {"k":"r","t":"screen","c":[{"k":"r.0","t":"transcript"},{"k":"r.1","t":"dock"},{"k":"r.2","t":"composer","p":{"style":"box"}}]}
        """#))
        #expect(s.docked.map(\.type) == ["dock", "composer"])
        #expect(s.body.map(\.type) == ["transcript"])
        #expect(s.floats)
        let bar = ScreenLayout(try tree(#"{"k":"r","t":"screen","c":[{"k":"r.0","t":"transcript"},{"k":"r.2","t":"composer"}]}"#))
        #expect(!bar.floats, "a composer that is a bar stands on the bar's material, as before")
    }

    // MARK: An approval, rev 2

    func approval(_ p: [String: JSONValue]) -> ChatApproval { ChatApproval(id: "a", props: Props(p)) }
    static let three: JSONValue = [["id": "yes", "label": "Approve", "kind": "allow_once"], ["id": "always", "label": "Always", "kind": "allow_always"],
                                   ["id": "no", "label": "Deny", "kind": "reject_once"]]

    @Test func theLikelyAnswerStandsUnderTheThumb() {
        let a = approval(["options": Self.three])
        #expect(a.inARow.map { a.options[$0].id } == ["no", "always", "yes"])
        // the tile's own order the other way round comes out the same
        let b = approval(["options": [["id": "no", "kind": "reject_once"], ["id": "yes", "kind": "allow_once"]]])
        #expect(b.inARow.map { b.options[$0].id } == ["no", "yes"])
        // and its options stay in the order it gave (D77)
        #expect(a.options.map(\.id) == ["yes", "always", "no"])
    }

    @Test func codeSaysHowMuchThereIs() {
        #expect(!approval(["title": "x"]).hasNewLook)
        #expect(approval(["icon": "terminal"]).hasNewLook)
        let one = approval(["code": "npm test\n"])
        #expect(one.code == "npm test")
        #expect(one.codeMore(all: false) == "Show all")
        let many = approval(["code": .string((1...13).map { "line \($0)" }.joined(separator: "\n") + "\n")])
        #expect(many.codeMore(all: false) == "Show all 13 lines")
        #expect(many.codeMore(all: true) == "Show less")
    }
}
