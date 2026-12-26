import Foundation
import Testing
@testable import XbinRendererModel

/// A row's metrics outside a list (XbinRowMetrics) are the reference
/// renderer's (web/xb/render-structure.js): at least 44 pt, its text 10 pt
/// from top and bottom, no side padding on a card — so the heights a card
/// budget counts on are the same in both (D350's second round). Read from
/// the repository; skips where the tests don't see the source tree.
@Suite struct RowMetricsParityTests {
    static func source(_ name: String = "render-structure.js") -> String? {
        var dir = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        for _ in 0..<10 {
            let f = dir.appendingPathComponent("web/xb/\(name)")
            if let s = try? String(contentsOf: f, encoding: .utf8) { return s }
            dir = dir.deletingLastPathComponent()
        }
        return nil
    }

    @Test func referenceRowMetrics() throws {
        guard let js = Self.source() else { return }
        let h = Int(XbinRowMetrics.minHeight), pad = Int(XbinRowMetrics.freePadding)
        #expect(js.contains("min-height: \(h)px; padding: \(pad)px 16px;"), "the reference's row: min-height \(h)px, padding \(pad)px")
        #expect(Self.source("render-lists.js")?.contains(".dense xb-row.still:not(:only-child), .dense xb-row.still:not(:only-child) > .row-main { min-height: \(Int(XbinRowMetrics.denseStillHeight))px; }") == true, "a compact list's row with nothing to tap")
        #expect(js.contains(":host([compact]) xb-row.lone > .row-main { padding: \(pad)px 0; }"), "a card's row: \(pad)px, no side padding")
    }

    @Test func lineLimits() {
        #expect(XbinRowMetrics.lines(nil) == nil && XbinRowMetrics.lines(.nan) == nil)
        #expect(XbinRowMetrics.lines(1, large: true) == 2 && XbinRowMetrics.lines(3, large: true) == 3 && XbinRowMetrics.lines(nil, large: true) == nil)
        #expect(XbinRowMetrics.lines(0) == 1 && XbinRowMetrics.lines(2) == 2 && XbinRowMetrics.lines(2.4) == 2 && XbinRowMetrics.lines(9) == 4)
    }
}
