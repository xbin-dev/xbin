import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// `field` rev 4 (the marks and the month of a calendar, code) and `row` rev 7
// (a small picture), held to native/spec/field-vectors.json as
// web/xb/field-rules.js is; the picture's rule to render-lists.js.
@Suite struct ExtrasTests {
    private func string(_ v: JSONValue?) -> String { v?.stringValue ?? "" }
    private func range(_ v: JSONValue?) -> Range<Int> { Int(v?[0]?.intValue ?? -1)..<Int(v?[1]?.intValue ?? -1) }

    @Test func marksUnderDays() throws {
        for x in try #require(specVectors("field")["days"]?.arrayValue) {
            let got = try #require(DayMark.all(Props(["days": x[0] ?? .null])))
            let want = (x[1]?.objectValue ?? [:]).mapValues { v in
                DayMark(dots: (v[0]?.arrayValue ?? []).compactMap { XbinTone($0.stringValue) }, words: string(v[1]))
            }
            #expect(got == want, "\(x.jsonString)")
        }
        #expect(DayMark.all(Props([:])) == nil, "no `days`: no room kept for them")
        let a = DayMark(dots: [.ok], words: "1"), b = DayMark(dots: [.ok, .ok], words: "2")
        #expect(DayMark.changed(from: ["2026-12-01": a, "2026-12-02": a, "2026-12-03": a], to: ["2026-12-01": a, "2026-12-02": b, "2026-12-04": b])
                == ["2026-12-02", "2026-12-03", "2026-12-04"])
        #expect(DayMark.changed(from: nil, to: [:]).isEmpty)
    }

    @Test func theMonthShown() throws {
        for steps in try #require(specVectors("field")["month"]?.arrayValue) {
            var m: CalendarMonth?
            for x in steps.arrayValue ?? [] {
                let (asked, day) = (string(x[0]), string(x[1]))
                let turned = m?.follow(asked: asked, day: day) ?? false
                if m == nil { m = CalendarMonth(asked: asked, day: day, first: string(x[2])) }
                #expect(m?.month == x[3]?.stringValue && turned == x[4]?.boolValue, "\(steps.jsonString): \(m?.month ?? "") \(turned)")
            }
        }
        // the calendar view tells of every turn: the tile's own is none of the person's
        var m = CalendarMonth(asked: "", day: "2026-12-26", first: "")
        let same = m.turned(to: "2026-12"), other = m.turned(to: "2027-01"), none = m.turned(to: "0000-00")
        #expect(!same && other && !none && m.month == "2027-01")
        let told = m.follow(asked: "2027-01", day: "2026-12-26")
        #expect(!told && m.month == "2027-01", "the render that follows leaves it there")
    }

    @Test func theMonthIsThePersonsOwn() throws {
        var own = Calendar(identifier: .buddhist)
        own.timeZone = try #require(TimeZone(identifier: "America/Los_Angeles"))
        own.firstWeekday = 2
        let c = FieldValue.monthCalendar(own)
        #expect(c.identifier == .gregorian && c.firstWeekday == 2 && c.timeZone == own.timeZone)
        // the bounds are days there: the first from its start, the last to its end
        let range = FieldValue.days(FieldValue.bounds(from: "2026-12-04", to: "2026-12-20", kind: "date"), in: c)
        let low = c.dateComponents([.month, .day, .hour], from: range.start), high = c.dateComponents([.month, .day, .hour], from: range.end)
        #expect(low.day == 4 && low.hour == 0 && high.day == 20 && high.hour == 23)
        #expect(FieldValue.days((nil, nil), in: c) == DateInterval(start: .distantPast, end: .distantFuture))
    }

    @Test func code() throws {
        let v = try specVectors("field")
        for x in try #require(v["inserted"]?.arrayValue) {
            let got = TextSnippet(string(x[2]), after: string(x[3])).put(into: string(x[0]), range(x[1]))
            #expect(got == .init(text: string(x[4]), selection: range(x[5])), "\(x.jsonString) gave \(got)")
        }
        for x in try #require(v["indented"]?.arrayValue) {
            let got = CodeText.newline(in: string(x[0]), selection: range(x[1]))
            #expect(got == x[2]?.arrayValue.map { .init(text: string($0[0]), selection: range($0[1])) }, "\(x.jsonString) gave \(String(describing: got))")
        }
    }

    @Test func aRowsPicture() {
        func picture(_ p: [String: JSONValue]) -> XbinRowPicture? { XbinRowPicture(Props(p)) }
        let both: JSONValue = ["src": "a.png", "low": "a-small.png"]
        #expect(picture(["icon": "doc"]) == nil && picture(["picture": "a.png"]) == nil)
        #expect(picture(["picture": both])?.from == ["a-small.png", "a.png"], "its small copy first")
        #expect(picture(["picture": [:]])?.from == [], "none: the icon stands in its square")
        #expect(picture(["picture": both, "avatar": ["name": "Ada"]]) == nil, "whom it is from goes first")
        #expect(picture(["picture": both])?.lines == 1 && picture(["picture": both, "badge": "2"])?.lines == 1)
        #expect(picture(["picture": both, "subtitle": "s"])?.lines == 2 && picture(["picture": both, "badge": "2", "detailPlace": "title"])?.lines == 2)
        #expect(picture(["picture": both, "text": "t"])?.lines == 3 && picture(["picture": both, "chips": [["text": "c"]]])?.lines == 3)
        #expect(picture(["picture": both, "level": 2])?.side(dense: false) == nil, "one line: the icon's column")
    }

    /// The squares' sides are the reference's (web/xb/render-lists.js).
    @Test func referenceSides() throws {
        guard let js = RowMetricsParityTests.source("render-lists.js") else { return }
        func side(_ lines: String, _ dense: Bool) -> Int {
            let p: [String: JSONValue] = lines == "2" ? ["picture": [:], "subtitle": "s"] : ["picture": [:], "text": "t"]
            return Int(XbinRowPicture(Props(p))?.side(dense: dense) ?? 0)
        }
        #expect(js.contains("--xb-pic-2: \(side("2", false))px; --xb-pic-3: \(side("3", false))px; }"))
        #expect(js.contains(".dense { --xb-pic-2: \(side("2", true))px; --xb-pic-3: \(side("3", true))px; }"))
    }
}
