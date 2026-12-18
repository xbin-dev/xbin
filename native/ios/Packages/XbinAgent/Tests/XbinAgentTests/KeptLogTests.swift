import Foundation
import Testing
@testable import XbinAgent

/// The Agent tab back to the first message (D371): the line above the
/// oldest page says what the page says — `truncatedBy` ring, cap, reader,
/// disk in the web's words (web/agent-top.js KEPT_WORDS), never "log limit"
/// where the log is kept; a page's `gap {from, to}` (the kept log fell
/// behind) sits where the events are missing, in the kit's gap words.
@Suite struct KeptLogTests {
    static func gaps(_ items: [TranscriptItem]) -> [GapMarker] {
        items.compactMap { if case .gap(let g) = $0 { return g } else { return nil } }
    }

    static func page(_ json: JSONValue, truncated: Bool, by: String?) -> EventsPage {
        var o = json.object!
        o["truncated"] = .bool(truncated)
        if let by { o["truncatedBy"] = .string(by) }
        return EventsPage(json: .object(o))!
    }

    @Test func theTopLineSaysWhyNothingLiesAbove() {
        let pager = Pager(events: Array(longLog(turns: 3).dropFirst(12)))
        for (by, words) in [("ring", KeptWords.ring), ("cap", KeptWords.cap), ("reader", KeptWords.reader),
                            ("disk", KeptWords.disk), (nil, KeptWords.ring), ("someday", KeptWords.ring)] as [(String?, String)] {
            var w = AgentWindow()
            w.open(tail: Self.page(pager.page(limit: 1000), truncated: true, by: by))
            let g = Self.gaps(w.items)
            #expect(g.count == 1, "\(by ?? "absent"): one line")
            #expect(g.first?.label == words, "\(by ?? "absent") → \(g.first?.label ?? "none")")
            if case .gap? = w.items.first {} else { Issue.record("\(by ?? "absent"): the line is the first row") }
        }
        // the log reaches its first event: no line at all
        var w = AgentWindow()
        w.open(tail: Self.page(Pager(events: longLog(turns: 3)).page(limit: 1000), truncated: false, by: nil))
        #expect(Self.gaps(w.items).isEmpty)
    }

    @Test func anOlderPageCarriesItsReason() {
        let pager = Pager(events: Array(longLog(turns: 6).dropFirst(12)))
        var w = AgentWindow()
        w.open(tail: pager.eventsPage(limit: 20))
        #expect(w.hasOlder)
        #expect(Self.gaps(w.items).isEmpty, "the tail page is not the oldest: no line")
        var guardSteps = 0
        while w.hasOlder, guardSteps < 20 {
            let before = w.firstSeq
            let raw = pager.page(before: before, limit: 20)
            let oldest = raw["hasOlder"]?.bool == false
            let ok = w.prepend(Self.page(raw, truncated: oldest, by: oldest ? "cap" : nil), before: before)
            #expect(ok)
            guardSteps += 1
        }
        let g = Self.gaps(w.items)
        #expect(g.map(\.label) == [KeptWords.cap], "\(g)")
        #expect(!g.contains { $0.label.contains("log limit") }, "never \"log limit\" where the log is kept")
    }

    @Test func aGapInsideAPageSitsWhereEventsAreMissing() {
        let log = longLog(turns: 4)
        // the kept log lacks 20…30: the page carries one gap {from, to} at seq 20
        var evs = log.filter { $0.seq < 20 || $0.seq > 30 }
        evs.insert(ev(20, "gap", ["from": 20, "to": 30]), at: evs.firstIndex { $0.seq > 30 }!)
        var w = AgentWindow()
        w.open(tail: Self.page(Pager(events: evs).page(limit: 1000), truncated: false, by: nil))
        let g = Self.gaps(w.items)
        #expect(g.count == 1)
        #expect(g.first?.before == 19, "right before the first missing event: \(g)")
        #expect(g.first?.label == KeptWords.gap)
        let at = w.items.firstIndex { if case .gap = $0 { return true } else { return false } } ?? 0
        #expect(at > 0 && at < w.items.count - 1, "inside the transcript, not at its top")
    }

    @Test func theWordsAreTheWebs() throws {
        let k = try #require(try fixture("js-parity")["keptWords"])
        #expect(k["ring"]?.string == KeptWords.ring)
        #expect(k["cap"]?.string == KeptWords.cap)
        #expect(k["reader"]?.string == KeptWords.reader)
        #expect(k["disk"]?.string == KeptWords.disk)
        #expect(k["loading"]?.string == KeptWords.loading)
        #expect(k["gap"]?.string == KeptWords.gap)
    }
}
