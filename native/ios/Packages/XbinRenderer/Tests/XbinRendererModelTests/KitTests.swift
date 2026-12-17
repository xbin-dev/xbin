import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// The control kit's model (D350): what its primitives compute, held to
// native/spec/kit-vectors.json (as web/xb/kit-format.js answers it), the
// card grid (kit-format.js cardBox, card-grid.js), the chart kinds, and
// the card vocabulary against vocab.json.
@Suite struct KitTests {
    private func vectors() throws -> JSONValue {
        let url = try #require(XbinFixtures.locate(from: #filePath)).root.deletingLastPathComponent()
            .appendingPathComponent("spec/kit-vectors.json")
        return try JSONValue(parsing: Data(contentsOf: url))
    }

    private func num(_ v: JSONValue?) -> Double? { v?.doubleValue ?? v?.intValue.map(Double.init) }

    @Test func vectorsAgree() throws {
        let v = try vectors()
        for x in try #require(v["relative"]?.arrayValue) {
            let now = Date(timeIntervalSince1970: num(x["now"])! / 1000)
            let words = XbinKit.date(x["at"]).flatMap { XbinKit.relativeWords($0, now: now) }
            #expect(words == x["words"]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["initials"]?.arrayValue) {
            #expect(XbinKit.initials(x["name"]?.stringValue) == x["initials"]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["fraction"]?.arrayValue) {
            let f = XbinKit.fraction(num(x["value"]), max: num(x["max"]))
            #expect(abs(f - num(x["fraction"])!) < 1e-12 && XbinKit.percent(f) == x["percent"]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["step"]?.arrayValue) {
            let dir = Int(x["dir"]!.intValue!)
            #expect(XbinKit.step(num(x["value"]), dir, min: num(x["min"]), max: num(x["max"]), step: num(x["step"])) == num(x["next"]), "\(x.jsonString)")
            #expect(XbinKit.canStep(num(x["value"]), dir, min: num(x["min"]), max: num(x["max"])) == x["can"]?.boolValue, "\(x.jsonString)")
        }
        for x in try #require(v["snap"]?.arrayValue) {
            #expect(XbinKit.snap(num(x["value"]), min: num(x["min"]), max: num(x["max"]), step: num(x["step"])) == num(x["snapped"]), "\(x.jsonString)")
        }
        for x in try #require(v["figure"]?.arrayValue) {
            #expect(XbinKit.figure(x["value"], unit: x["unit"]?.stringValue) == x["figure"]?.stringValue, "\(x.jsonString)")
        }
    }

    /// D350's second round: the kit's own clock, a label's time slot, a
    /// card's box at a text size — as kit-format.js answers them.
    @Test func vectorsAgreeClockSlotsCards() throws {
        let v = try vectors()
        for x in try #require(v["clock"]?.arrayValue) {
            let tz = try #require(TimeZone(identifier: x["tz"]!.stringValue!))
            let text = XbinKit.date(x["at"]).map { XbinKit.clock($0, hour12: x["hour12"] == true, timeZone: tz) } ?? ""
            #expect(text == x["text"]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["slots"]?.arrayValue) {
            #expect(XbinKit.fillTime(x["text"]!.stringValue!, x["time"]!.stringValue!) == x["filled"]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["cards"]?.arrayValue) {
            let spec = x["spec"]!.stringValue!.split(separator: "x")
            let rows: NativeCardBox.Rows = spec[1] == "auto" ? .auto : .count(Int(spec[1])!)
            let box = XbinCardGrid.box(span: Int(spec[0])!, rows: rows, screenWidth: num(x["width"])!, textScale: num(x["textScale"]))
            #expect(box.json == x["box"], "\(x.jsonString): \(box.json.jsonString)")
        }
        #expect(XbinCardGrid.textScale(scaledBody: 23) == 1.353 && XbinCardGrid.textScale(scaledBody: 17) == 1)
    }

    /// A time with `hour12` reads on the kit's clock, whatever the locale.
    @Test func timeTextHour12() throws {
        let utc = try #require(TimeZone(identifier: "UTC"))
        let at = try #require(XbinKit.date("2026-09-21T14:05:00Z"))
        let gb = Locale(identifier: "en_GB")
        #expect(XbinKit.timeText(at, format: "time", hour12: true, now: at, locale: gb, timeZone: utc) == "2:05 PM")
        #expect(XbinKit.timeText(at, format: nil, hour12: false, now: at, locale: gb, timeZone: utc, fallback: "time") == "14:05")
        #expect(XbinKit.timeText(at, format: nil, now: at.addingTimeInterval(240), locale: gb, timeZone: utc) == "4 min ago")
        #expect(XbinKit.timeText(at, format: "datetime", hour12: false, now: at, locale: Locale(identifier: "en_US"), timeZone: utc).hasSuffix(", 14:05"))
    }

    /// The phone's grid: what fixture-lib's cardBoxOf gives the card fixtures.
    @Test func cardGrid() {
        #expect(XbinCardGrid.columns(390) == 4 && XbinCardGrid.columns(820) == 8 && XbinCardGrid.columns(1366) == 12)
        #expect(XbinCardGrid.box(span: 2, rows: .count(3), screenWidth: 390) == NativeCardBox(span: 2, rows: .count(3), cols: 4, width: 167, height: 104))
        #expect(XbinCardGrid.box(span: 4, rows: .count(5), screenWidth: 390) == NativeCardBox(span: 4, rows: .count(5), cols: 4, width: 358, height: 208))
        #expect(XbinCardGrid.box(span: 2, rows: .auto, screenWidth: 390) == NativeCardBox(span: 4, rows: .auto, cols: 4, width: 358, height: 364))
        #expect(XbinCardGrid.box(span: 9, rows: .count(2), screenWidth: 390).span == 4)
        // larger text grows a card by whole rows (xxxLarge: 23 / 17; a point's slack: 200.2 points are 4 rows)
        #expect(XbinCardGrid.grownRows(3, textScale: 1) == 3 && XbinCardGrid.grownRows(3, textScale: 23.0 / 17) == 4)
        #expect(XbinCardGrid.grownRows(2, textScale: 23.0 / 17) == 3)
        #expect(XbinCardGrid.bodySize(NativeCardBox(span: 2, rows: .count(3), width: 167, height: 104)) == (183, 120))
    }

    @Test func charts() {
        let donut = ChartModel(props: Props(["kind": "donut", "series": [["name": "s", "points": [["Compute", 2210], ["Storage", 980], ["Free", 0]]]]]))
        #expect(donut.x == .category && donut.slices.map(\.label) == ["Compute", "Storage"])
        #expect(abs(donut.slices[0].share - 2210.0 / 3190) < 1e-12)
        let stacked = ChartModel(props: Props(["kind": "stackedBar", "x": "category", "height": "s",
            "series": [["name": "a", "points": [["W1", 10], ["W2", 20]]], ["name": "b", "points": [["W1", 5], ["W2", -3]]]]]))
        #expect(stacked.stacks.map(\.total) == [15, 20] && stacked.yRange == 0...20)
        #expect(stacked.yTicks.first == 0)
    }

    /// The card vocabulary and the wire feature, as vocab.json has them.
    @Test func cardVocabulary() throws {
        let card = try #require(try vocabJSON()["card"])
        #expect(card["feature"]?.stringValue == NativeCaps.cardsFeature)
        #expect(Set((card["prims"]?.arrayValue ?? []).compactMap(\.stringValue)) == XbinVocabulary.cardPrimitives)
        for p in XbinVocabulary.cardPrimitives { #expect(XbinVocabulary.primitives[p] != nil, "card primitive \(p)") }
        #expect(!XbinVocabulary.features.contains(NativeCaps.cardsFeature))
        #expect(XbinVocabulary.report("stepper", "change")?.prop == "value")
    }
}
