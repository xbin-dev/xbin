// Highlighted words (D433), as the app draws them: every tint stands behind
// its words in light and dark (highlights-*.png), marked text takes the room
// it takes without, and in a text that can be selected a highlight answers a
// tap and VoiceOver as the tile listens for it.
//
// UIKit only (the Apple CI runs this on a simulator); elsewhere the file is
// empty.
#if canImport(UIKit)
import Foundation
import SwiftUI
import Testing
import UIKit
import XbinCore
@testable import XbinRenderer
import XbinRendererModel

@MainActor
@Suite struct HighlightsViewTests {
    typealias Shown = WordsViewTests.Shown

    static func text(_ words: String, _ marks: JSONValue, menu: Bool = false, extra: [String: JSONValue] = [:]) -> Node {
        var p: [String: JSONValue] = ["text": .string(words), "marks": marks]
        if menu { p["selectionMenu"] = [["id": "quote", "label": "Quote"]] }
        p.merge(extra) { _, new in new }
        return Node(key: "r", type: "stack", props: [:], events: [], children: [
            Node(key: "r.0", type: "text", props: p, events: ["highlight", "selection", "link"], children: []),
        ])
    }

    /// How much of a picture is (nearly) one colour.
    static func share(of hex: UInt32, in image: UIImage) throws -> Double {
        let cg = try #require(image.cgImage), w = cg.width, h = cg.height
        var px = [UInt8](repeating: 0, count: w * h * 4)
        let c = try #require(CGContext(data: &px, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: try #require(CGColorSpace(name: CGColorSpace.sRGB)),
                                       bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        c.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
        let want = [Int(hex >> 16 & 0xFF), Int(hex >> 8 & 0xFF), Int(hex & 0xFF)]
        var n = 0
        for i in stride(from: 0, to: px.count, by: 4) where abs(Int(px[i]) - want[0]) < 6 && abs(Int(px[i + 1]) - want[1]) < 6 && abs(Int(px[i + 2]) - want[2]) < 6 { n += 1 }
        return Double(n) / Double(w * h)
    }

    @Test(arguments: [ColorScheme.light, .dark])
    func everyTintIsDrawn(_ scheme: ColorScheme) throws {
        let words = "Some words that stand on the tint of a tone", all: JSONValue = [["start": 0, "end": .int(Int64(words.utf16.count))]]
        for menu in [false, true] {
            for tone in [nil] + XbinTone.allCases.map(Optional.some) {
                var marks = all
                if let tone { marks = [["start": 0, "end": .int(Int64(words.utf16.count)), "tone": .string(tone.rawValue)]] }
                let s = Shown(Self.text(words, marks, menu: menu), scheme: scheme)
                let part = try Self.share(of: XbinPalette.mark(tone).value(dark: scheme == .dark), in: s.picture())
                #expect(part > 0.3, "\(tone.map(\.rawValue) ?? "none") \(scheme) \(menu ? "in a text view" : "in Text"): \(part)")
            }
        }
    }

    @Test func theFixtureInPictures() throws {
        let set = try #require(XbinFixtures.locate(from: #filePath), "native/fixtures not found")
        let root = try set.expected("highlights").root
        for scheme in [ColorScheme.light, .dark] {
            for (key, name) in [("r.1", "letters"), ("r.2", "report"), ("r.3", "agreed")] {
                let part = try #require(root.find(key))
                let s = Shown(Node(key: "r", type: "stack", props: [:], events: [], children: part.type == "section" ? part.children : [part]), scheme: scheme)
                let image = s.picture()
                #expect(try Self.share(of: XbinPalette.mark(nil).value(dark: scheme == .dark), in: image) > 0.001, "\(name): the yellow")
                if let dir = ProcessInfo.processInfo.environment["XBIN_SNAPSHOT_DIR"], let png = image.pngData() {
                    try png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("highlights-\(name)-\(scheme == .dark ? "dark" : "light").png"))
                }
            }
        }
    }

    @Test func markedTextTakesTheRoomItTakesWithout() {
        let words = "A few words over more than one line of a phone, so that a mark may well begin on one and end on the next of them."
        let marks: JSONValue = [["start": 30, "end": 80, "tone": "ok", "id": "x"]]
        for menu in [false, true] {
            #expect(Shown(Self.text(words, marks, menu: menu)).height == Shown(Self.text(words, [], menu: menu)).height)
        }
    }

    @Test func inATextViewAHighlightIsTappedAndSaid() throws {
        let s = Shown(Self.text("Pay by Friday or call ada@example.com today", [["start": 4, "end": 13, "tone": "warn", "id": "due", "label": "a date"], ["start": 22, "end": 43, "id": "who"]],
                                menu: true, extra: ["links": true]))
        let v = try #require(s.views(UITextView.self).first)
        func at(_ i: Int) -> [NSAttributedString.Key: Any] { v.textStorage.attributes(at: i, effectiveRange: nil) }
        let tag = try #require(at(5)[.textItemTag] as? String)
        #expect(MarkLook.id(of: try #require(URL(string: tag))) == "due")
        #expect(at(25)[.link] != nil && at(25)[.textItemTag] == nil && at(25)[.backgroundColor] != nil, "a link in one stays a link")
        #expect(at(40)[.link] == nil && at(40)[.textItemTag] != nil)
        #expect(at(0)[.backgroundColor] == nil)
        let line = try #require(v.accessibilityElements?.first as? UIAccessibilityElement)
        #expect(line.accessibilityLabel == "Pay by Friday or call ada@example.com today" && line.accessibilityHint == "a date: by Friday")
        let action = try #require(line.accessibilityCustomActions?.first { $0.name == "a date" })
        _ = action.actionHandler?(action)
        #expect(s.events.map(\.type) == ["highlight"] && s.events.first?.payload == ["id": "due"])
    }
}
#endif
