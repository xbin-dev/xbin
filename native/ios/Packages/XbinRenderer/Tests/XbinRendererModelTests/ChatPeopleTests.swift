import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

/// A chat between people (message rev 4, D419): the rules its views draw.
@Suite struct ChatPeopleTests {
    func message(_ json: String) throws -> ChatMessage {
        ChatMessage(id: "m", props: Props(try #require(try JSONValue(parsing: json).objectValue)))
    }

    @Test func aMessageOfBeforeHasNoneOfIt() throws {
        let m = try message(#"{"role":"user","text":"Hi"}"#)
        #expect(m.person == nil && m.delivery == nil && m.quote == nil && m.reactions.isEmpty)
        #expect(ChatPressRules(items: 3, menu: nil, emojis: [], reacts: false, replies: false)
            == ChatPressRules(items: 1, menu: "button", emojis: [], reacts: true, replies: false))
        let r = ChatPressRules(items: 3, menu: nil, emojis: [], reacts: false, replies: false)
        #expect(r.button && !r.press && !r.reply)
        #expect(ChatRuns.beside([nil, nil]) == [.none, .none])
    }

    @Test func whomItIsFrom() throws {
        let m = try message(#"{"avatar":{"name":"Ben Ochieng","src":"people/ben.png","tone":"ok"}}"#)
        #expect(m.person == ChatPerson(name: "Ben Ochieng", src: "people/ben.png", tone: .ok))
        // the person's own message and a system note have no picture
        #expect(try message(#"{"role":"user","avatar":{"name":"Ana"}}"#).person == nil)
        #expect(try message(#"{"role":"system","avatar":{"name":"Ana"}}"#).person == nil)
        #expect(try message(#"{"avatar":{}}"#).person == nil && message(#"{"avatar":{"tone":"ok"}}"#).person == nil)
        #expect(try message(#"{"avatar":{"src":"a.png","tone":"loud"}}"#).person == ChatPerson(name: "", src: "a.png"))
    }

    @Test func thePictureShowsOnceByTheLastOfARun() {
        let ben = ChatPerson(name: "Ben"), chloe = ChatPerson(name: "Chloé")
        #expect(ChatRuns.beside([ben, ben, ben]) == [.held, .held, .shown])
        #expect(ChatRuns.beside([ben, chloe, chloe, nil, chloe]) == [.shown, .held, .shown, .none, .shown])
        // a separator (or a card) between two of one sender ends the run
        #expect(ChatRuns.beside([ben, nil, ben]) == [.shown, .none, .shown])
        #expect(ChatRuns.beside([]) == [])
        // another picture under the same name is another
        #expect(ChatRuns.beside([ben, ChatPerson(name: "Ben", src: "b.png")]) == [.shown, .shown])
    }

    @Test func whatBecameOfIt() throws {
        #expect(ChatDelivery.allCases.map(\.word) == ["Sending…", "Sent", "Delivered", "Read", "Not sent"])
        #expect(try message(#"{"role":"user","status":"failed"}"#).delivery == .failed)
        // the person's own message alone has one
        #expect(try message(#"{"role":"assistant","status":"read"}"#).delivery == nil)
        #expect(try message(#"{"role":"user","status":"lost"}"#).delivery == nil)
    }

    @Test func whatItAnswers() throws {
        let q = try #require(try message(#"{"quote":{"sender":"Ana","text":"At six?\n\n  By the gate"}}"#).quote)
        #expect(q.sender == "Ana" && q.text == "At six? By the gate")
        #expect(q.spoken == "In reply to Ana: At six? By the gate")
        #expect(ChatQuote(sender: "", text: "Hi").spoken == "In reply: Hi" && ChatQuote(sender: "Ana", text: "").spoken == "In reply to Ana")
        #expect(try message(#"{"quote":{}}"#).quote == nil && message(#"{"role":"system","quote":{"text":"x"}}"#).quote == nil)
    }

    @Test func reactions() throws {
        let m = try message(##"""
        {"reactions":[{"emoji":"❤️","count":3,"mine":true,"label":"Ana, Ben and you"},{"emoji":"👍"},{"emoji":"👍","count":9},
                      {"emoji":"😮","count":0},{"emoji":""},{"count":2},{"emoji":"🎉","count":2,"mine":true},7]}
        """##)
        #expect(m.reactions == [ChatReaction(emoji: "❤️", count: 3, mine: true, label: "Ana, Ben and you"), ChatReaction(emoji: "👍"),
                                ChatReaction(emoji: "🎉", count: 2, mine: true)])
        #expect(m.reactions.map(\.spoken) == ["❤️, 3, Ana, Ben and you", "👍", "🎉, 2, yours too"])
        #expect(ChatReaction(emoji: "👍", mine: true).spoken == "👍, yours")
    }

    @Test func aLongPressAndItsMenu() {
        // `press`: nothing stands by the message
        var r = ChatPressRules(items: 3, menu: "press", emojis: ["👍", "👍", "", "❤️"], reacts: true, replies: true)
        #expect(r.press && !r.button && r.reply && r.emojis == ["👍", "❤️"])
        // the ⋯ stays where the tile didn't ask for `press`, and a press opens the menu too
        r = ChatPressRules(items: 2, menu: nil, emojis: [], reacts: false, replies: true)
        #expect(r.press && r.button)
        // without actions: Reply or the reactions alone make one
        r = ChatPressRules(items: 0, menu: nil, emojis: ["👍"], reacts: true, replies: false)
        #expect(r.press && !r.button)
        // reactions nobody hears aren't offered; six at most; an empty `actions` is no menu
        #expect(!ChatPressRules(items: 0, menu: "press", emojis: ["👍"], reacts: false, replies: false).press)
        #expect(ChatPressRules(items: 0, menu: nil, emojis: "abcdefgh".map(String.init), reacts: true, replies: false).emojis.count == 6)
    }

    @Test @MainActor func theMenuForVoiceOver() {
        func button(_ label: String, _ props: [String: JSONValue] = [:]) -> XbinNode {
            XbinNode(key: label, type: "button", props: props.merging(["label": .string(label)]) { a, _ in a })
        }
        let menu = XbinNode(key: "a", type: "actions", props: ["menu": "press"], children: [
            button("Copy"), XbinNode(key: "d", type: "divider"),
            XbinNode(key: "s", type: "menu", props: ["label": "Remind me"], children: [button("Tonight"), button("Tomorrow", ["disabled": true])]),
            button("Delete"),
        ])
        #expect(MenuItems.flat(menu).map(\.words) == ["Copy", "Remind me: Tonight", "Delete"])
    }

    @Test func whatScrollsSidewaysIsScrolledFirst() {
        // code 1470 points long in a bubble of 282: at its start only the left end is to be had, scrolled both
        let start = SidewaysRoom(offset: 0, content: 1470, width: 282), midway = SidewaysRoom(offset: 128, content: 1470, width: 282)
        #expect(start.scrolls && !start.gives(toTheRight: true) && start.gives(toTheRight: false), "at its start a drag to the right is a reply, or Back")
        #expect(midway.gives(toTheRight: true) && midway.gives(toTheRight: false), "scrolled, it is the code's")
        let end = SidewaysRoom(offset: 1188, content: 1470, width: 282)
        #expect(end.gives(toTheRight: true) && !end.gives(toTheRight: false))
        // a hair off its start is its start; so is a bounce past it
        #expect(!SidewaysRoom(offset: 0.6, content: 1470, width: 282).gives(toTheRight: true))
        #expect(!SidewaysRoom(offset: -20, content: 1470, width: 282).gives(toTheRight: true))
        // margins: a line of chips starts at minus its margin
        #expect(!SidewaysRoom(offset: -16, content: 900, width: 402, before: 16, after: 16).gives(toTheRight: true))
        #expect(SidewaysRoom(offset: 0, content: 900, width: 402, before: 16, after: 16).gives(toTheRight: true))
        // what fits, and the transcript itself, never are
        for fits in [SidewaysRoom(offset: 0, content: 200, width: 282), SidewaysRoom(offset: 0, content: 402, width: 402)] {
            #expect(!fits.scrolls && !fits.gives(toTheRight: true) && !fits.gives(toTheRight: false))
        }
    }

    @Test func aSwipeToReply() {
        // to the right and clearly so; the rest is the transcript's scrolling, or a swipe the other way
        #expect(ReplySwipe.begins(vx: 300, vy: 40) && ReplySwipe.begins(vx: 300, vy: -199))
        #expect(!ReplySwipe.begins(vx: 300, vy: 220) && !ReplySwipe.begins(vx: -300, vy: 0) && !ReplySwipe.begins(vx: 0, vy: 0))
        // a finger that goes 30, 60 (past the point of no return), 200, trembles back to 50, back to 40, out to 70
        var s = ReplySwipe()
        var haptic: [Bool] = [], armed: [Bool] = [], offsets: [Double] = [], arrow: [Double] = []
        for x in [30.0, 60, 200, 50, 40, 70] {
            haptic.append(s.moved(x))
            armed.append(s.armed)
            offsets.append(s.offset)
            arrow.append(s.progress)
        }
        #expect(haptic == [false, true, false, false, false, true], "once, as it passes the point")
        #expect(armed == [false, true, true, true, false, true], "no flutter at the point; back far enough lets go of it")
        #expect(offsets[0] == 30 && offsets[2] > ReplySwipe.point && offsets[2] < ReplySwipe.point + ReplySwipe.give)
        #expect(arrow[0] > 0.5 && arrow[0] < 0.6 && arrow[1] == 1)
        func letGo(at x: Double, cancelled: Bool = false) -> (reply: Bool, left: ReplySwipe) {
            var s = ReplySwipe()
            _ = s.moved(x)
            let reply = s.ended(cancelled: cancelled)
            return (reply, s)
        }
        #expect(letGo(at: 70).reply && letGo(at: 70).left == ReplySwipe())
        #expect(!letGo(at: 40).reply && !letGo(at: 90, cancelled: true).reply && letGo(at: 90, cancelled: true).left.offset == 0)
        #expect(!letGo(at: -50).reply)
        _ = s.moved(-50)
        #expect(s.offset == 0 && !s.armed)
    }

    @Test func aSeparatorPartsNoThoughtFromItsAnswer() {
        #expect(ChatFold.thoughts([("thinking", nil), ("separator", nil), ("message", "assistant")]) == [0: 2])
        #expect(ChatFold.thoughts([("message", "user"), ("separator", nil), ("thinking", nil), ("message", nil)]) == [2: 3])
        #expect(ChatFold.thoughts([("thinking", nil), ("separator", nil), ("message", "user")]).isEmpty)
        #expect(ChatFold.thoughts([("thinking", nil), ("separator", nil)]).isEmpty && ChatFold.thoughts([("thinking", nil)]).isEmpty)
    }

    @Test @MainActor func aSeparatorCanBeJumpedTo() throws {
        let (_, model, _) = mounted(try node("""
        {"k":"r","t":"transcript","p":{"scrollTo":"new"},"c":[{"k":"r.0:m1","t":"message"},{"k":"r.0:new","t":"separator","p":{"text":"New"}},{"k":"r.0:m2","t":"message"}]}
        """))
        let root = try #require(model.root)
        #expect(ScrollKeys.child(of: root, key: "new")?.type == "separator")
    }

    @Test func files() throws {
        let m = try message(#"{"files":[{"name":"a.pdf","src":"f/1"},{"name":"b.txt"},{"name":"c.png","mime":"image/png","src":"f/3"}]}"#)
        #expect(m.opening(0)?.files.map(\.name) == ["a.pdf", "c.png"] && m.opening(0)?.at == 0)
        #expect(m.opening(2)?.at == 1)
        #expect(m.opening(1) == nil && m.opening(3) == nil && m.opening(-1) == nil)
    }

    @Test func words() throws {
        #expect(try message(#"{"text":"plain"}"#).words == "plain")
        #expect(try message(#"{"text":"**b** c","markdown":true,"tokens":[{"t":"paragraph","c":[{"t":"strong","c":[{"t":"text","text":"b"}]},{"t":"text","text":" c"}]}]}"#).words == "b c")
    }

    @Test func focusToken() {
        func takes(_ values: [String?]) -> [Bool] {
            var t = FocusToken()
            return values.map { t.take($0) }
        }
        #expect(takes(["1", "1", "2"]) == [true, false, true], "a first value counts, the same one again doesn't")
        #expect(takes([nil, "", "1", nil, "1"]) == [false, false, true, false, true])
        // two views of one node: each may ask until one has the caret
        var t = FocusToken()
        #expect(t.asks("1") && t.asks("1"))
        t.had("1")
        #expect(!t.asks("1") && !t.asks(nil) && !t.asks("") && t.asks("2"))
    }
}
