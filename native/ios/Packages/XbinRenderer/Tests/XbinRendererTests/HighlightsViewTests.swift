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
import XbinRenderer
import XbinRendererModel

@MainActor
@Suite struct HighlightsViewTests {
    typealias Shown = WordsViewTests.Shown

    static func text(_ words: String, _ marks: JSONValue, menu: Bool = false, extra: [String: JSONValue] = [:]) -> Node {
        var p: [String: JSONValue] = ["text": .string(words), "marks": marks]
        if menu { p["selectionMenu"] = [["id": "quote", "label": "Quote"]] }
        p.merge(extra) { _, new in new }
        return Node(key: "r", type: "stack", props: [:], events: [], children: [
            // (hosted by an app, the top of a window fades under the status bar)
            Node(key: "r.above", type: "text", props: ["text": .string(String(repeating: "above\n", count: 6))], events: [], children: []),
            Node(key: "r.0", type: "text", props: p, events: ["highlight", "selection", "link"], children: []),
        ])
    }

    /// How much of a picture is (nearly) one colour, in square points.
    static func area(of hex: UInt32, in image: UIImage) throws -> Double {
        let cg = try #require(image.cgImage), w = cg.width, h = cg.height
        let space = try #require(CGColorSpace(name: CGColorSpace.sRGB))
        let c = try #require(CGContext(data: nil, width: w, height: h, bitsPerComponent: 8, bytesPerRow: w * 4, space: space,
                                       bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue))
        c.draw(cg, in: CGRect(x: 0, y: 0, width: w, height: h))
        let px = UnsafeRawBufferPointer(start: try #require(c.data), count: w * h * 4)
        let want = [Int(hex >> 16 & 0xFF), Int(hex >> 8 & 0xFF), Int(hex & 0xFF)]
        var n = 0
        for i in stride(from: 0, to: px.count, by: 4) where abs(Int(px[i]) - want[0]) < 6 && abs(Int(px[i + 1]) - want[1]) < 6 && abs(Int(px[i + 2]) - want[2]) < 6 { n += 1 }
        return Double(n) / Double(image.scale * image.scale)
    }

    @Test(arguments: [ColorScheme.light, .dark])
    func everyTintIsDrawn(_ scheme: ColorScheme) throws {
        let words = "Some words that stand on the tint of a tone", all: JSONValue = [["start": 0, "end": .int(Int64(words.utf16.count))]]
        for menu in [false, true] {
            for tone in [nil] + XbinTone.allCases.map(Optional.some) {
                var marks = all
                if let tone { marks = [["start": 0, "end": .int(Int64(words.utf16.count)), "tone": .string(tone.rawValue)]] }
                let s = Shown(Self.text(words, marks, menu: menu), scheme: scheme)
                guard s.window.windowScene != nil else { continue }
                let part = try Self.area(of: XbinPalette.mark(tone).value(dark: scheme == .dark), in: s.picture())
                // (a line of some 320 by 20 points, less its letters)
                #expect(part > 3000, "\(tone.map(\.rawValue) ?? "none") \(scheme) \(menu ? "in a text view" : "in Text"): \(part)")
            }
        }
    }

    @Test func theFixtureInPictures() throws {
        let set = try #require(XbinFixtures.locate(from: #filePath), "native/fixtures not found")
        SnapshotTests.registerFaces(set)
        let root = try set.expected("highlights").root
        for scheme in [ColorScheme.light, .dark] {
            for (key, name) in [("r.1", "letters"), ("r.2", "report"), ("r.3", "agreed")] {
                let part = try #require(root.find(key))
                let s = Shown(Node(key: "r", type: "stack", props: [:], events: [], children: part.type == "section" ? part.children : [part]), scheme: scheme)
                guard s.window.windowScene != nil else { continue } // (offscreen it is blank)
                let image = s.picture()
                #expect(try Self.area(of: XbinPalette.mark(nil).value(dark: scheme == .dark), in: image) > 100, "\(name): the yellow")
                if let out = SnapshotTests.outputDirectory {
                    try FileManager.default.createDirectory(at: out, withIntermediateDirectories: true)
                    try image.pngData()?.write(to: out.appendingPathComponent("highlights-\(name)-\(scheme == .dark ? "dark" : "light").png"))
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

    /// A link looks the same in both: blue on the card, in the text colour on a mark.
    @Test(arguments: [ColorScheme.light, .dark])
    func aLinkHasItsColourAndLosesItOnAMark(_ scheme: ColorScheme) throws {
        let words = "mmmmmmmmmmmm@example.com", accent = XbinPalette.accent.value(dark: scheme == .dark)
        let marks: JSONValue = [["start": 0, "end": .int(Int64(words.utf16.count))]]
        for menu in [false, true] {
            let plain = Shown(Self.text(words, [], menu: menu, extra: ["links": true]), scheme: scheme)
            guard plain.window.windowScene != nil else { continue }
            let marked = Shown(Self.text(words, marks, menu: menu, extra: ["links": true]), scheme: scheme)
            let (a, b) = (try Self.area(of: accent, in: plain.picture()), try Self.area(of: accent, in: marked.picture()))
            #expect(a > 100 && b < a / 50, "\(scheme) \(menu ? "in a text view" : "in Text"): \(a) blue, \(b) on a mark")
        }
    }

    @Test func inATextViewAHighlightIsTappedAndSaid() throws {
        let s = Shown(Self.text("Pay by Friday or call ada@example.com today", [["start": 4, "end": 13, "tone": "warn", "id": "due", "label": "a date"], ["start": 22, "end": 43, "id": "who"]],
                                menu: true, extra: ["links": true]))
        let v = try #require(s.views(UITextView.self).first) // (what stands above it is SwiftUI's)
        func at(_ i: Int) -> [NSAttributedString.Key: Any] { v.textStorage.attributes(at: i, effectiveRange: nil) }
        let tag = try #require(at(5)[.textItemTag] as? String)
        let tapped = try #require(URL(string: tag))
        #expect(MarkLook.id(of: tapped) == "due")
        #expect(at(25)[.link] != nil && at(25)[.textItemTag] == nil && at(25)[.backgroundColor] != nil, "a link in one stays a link")
        // (a colour that follows the scheme equals only itself)
        let ink = [25, 5].map { (at($0)[.foregroundColor] as? UIColor)?.resolvedColor(with: v.traitCollection) }
        #expect(ink[0] != nil && ink[0] == ink[1] && v.linkTextAttributes.isEmpty, "in the text colour, as in SwiftUI's Text")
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
