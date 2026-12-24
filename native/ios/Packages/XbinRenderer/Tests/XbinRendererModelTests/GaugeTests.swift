import Foundation
import Testing
import XbinCore
@testable import XbinRendererModel

// D414: the gauge's figures and tones and a tip's docs pages, held to
// native/spec/gauge-vectors.json (as web/chat/gauge-model.js answers it), and
// a composer's own row of controls (composer rev 3).
@Suite struct GaugeTests {
    private func vectors() throws -> JSONValue {
        let url = try #require(XbinFixtures.locate(from: #filePath)).root.deletingLastPathComponent()
            .appendingPathComponent("spec/gauge-vectors.json")
        return try JSONValue(parsing: Data(contentsOf: url))
    }

    private func num(_ v: JSONValue?) -> Double { v?.doubleValue ?? v?.intValue.map(Double.init) ?? 0 }

    @Test func vectorsAgree() throws {
        let v = try vectors()
        for x in try #require(v["amounts"]?.arrayValue) {
            #expect(XbinGauge.amount(num(x[0])) == x[1]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["figures"]?.arrayValue) {
            #expect(XbinGauge.figures(used: num(x[0]), of: num(x[1])) == x[2]?.stringValue, "\(x.jsonString)")
        }
        for x in try #require(v["tones"]?.arrayValue) {
            let want: XbinTone = switch x[2]?.stringValue { case "warn": .warn; case "bad": .danger; default: .accent }
            #expect(XbinGauge(used: num(x[0]), of: num(x[1])).shown == want, "\(x.jsonString)")
        }
        for x in try #require(v["docs"]?.arrayValue) {
            #expect(XbinTip.isDoc(x[0]?.stringValue ?? "") == x[1]?.boolValue, "\(x.jsonString)")
        }
    }

    @Test func propsRead() {
        #expect(XbinGauge(.object(["value": .double(1.4)]))?.value == 1)
        #expect(XbinGauge(.object(["value": .double(0.2), "tone": "danger"]))?.shown == .danger)
        #expect(XbinGauge(nil) == nil && XbinGauge("x") == nil)
        #expect(XbinGauge(value: 0.001).arc == 0.04 && XbinGauge(value: 0).arc == 0)
        #expect(XbinTip(.object(["text": "What it is.", "doc": "https://elsewhere.example/docs/x.md"])) == XbinTip(text: "What it is."))
        #expect(XbinTip(.object(["doc": "/docs/x.md"])) == nil, "a link without words is no tip")
    }

    @Test func aMetersTicks() {
        let marks = XbinKit.marks(.array([["at": 118, "label": "Instructions"], ["at": 0, "label": "nothing"], ["at": 1200, "label": "past the end"], ["at": 500]]), max: 1000)
        #expect(marks.map(\.at) == [0.118, 0.5] && marks.map(\.label) == ["Instructions", ""])
        #expect(XbinKit.marks(nil, max: 10).isEmpty)
    }

    @Test @MainActor func aRowOfATree() throws {
        let model = XbinTreeModel(store: try XbinFixtures.store("file-tree", in: fixtureSet()))
        let rows = try #require(model.root?.children.first { $0.type == "section" }).children
        #expect(rows.map { XbinTreeRow($0.props).map { "\($0.level) \($0.state ?? "")" } } == ["0 expanded", "1 collapsed", "1 ", "0 "])
        #expect(XbinTreeRow(Props(["title": "plain"])) == nil)
    }

    @Test @MainActor func aComposersOwnControls() throws {
        let model = XbinTreeModel(store: try XbinFixtures.store("composer-controls", in: fixtureSet()))
        let composer = try #require(model.root?.children.last { $0.type == "composer" })
        let bar = ComposerBar(composer)
        #expect(bar.controls.map(\.type) == ["picker", "picker", "menu", "button"])
        #expect(bar.gauges.map { $0.props.string("label") } == ["Context 62%"], "the ring keeps the row's end")
        #expect(bar.chips.map { $0.props.string("label") } == ["Retry"], "its other children stay chips above the box")
    }
}
