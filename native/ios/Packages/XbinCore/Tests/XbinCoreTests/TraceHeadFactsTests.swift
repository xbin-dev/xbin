import Foundation
import Testing
@testable import XbinCore

/// The compact sheet's head (D366) in the debugger head's words
/// (web/trace/app-head.js): the cached share beside Tokens in, New input
/// (in − cached) with what was missed — the source's cache-miss findings —
/// or "no miss"; nothing claimed where the source serves no findings.
@Suite struct TraceHeadFactsTests {
    static let head = TraceHead(json: ["id": "s", "totals": ["calls": 12, "in": 200_000, "cached": 168_800, "out": 4_200, "reasoning": 1_500,
                                                             "ms": 61_000, "tools": 7, "compactions": 1, "cost": 0.42]])

    static func finding(_ id: String, _ detector: String, missed: Int) -> TraceFinding {
        TraceFinding(json: ["id": .string(id), "detector": .string(detector), "severity": "warn", "title": "t", "text": "x",
                            "data": ["missed": .int(Int64(missed))]])!
    }

    @Test func newInputAndMissed() {
        let none = Self.head.facts(findings: nil)
        #expect(none.map(\.label) == ["Calls", "Tokens in", "New input", "Out", "Cost", "Model time", "Tools", "Compactions"])
        #expect(none[1] == TraceFact("Tokens in", "200k", small: "84% cached"))
        // no findings served: new input alone, nothing said about misses
        #expect(none[2] == TraceFact("New input", "31k"))
        #expect(none[3] == TraceFact("Out", "4.2k", small: "1.5k reasoning"))
        // served, none found
        #expect(Self.head.facts(findings: [Self.finding("f1", "context-growth", missed: 0)])[2] == TraceFact("New input", "31k", small: "no miss"))
        // two misses, summed, in the caution colour
        let two = Self.head.facts(findings: [Self.finding("a", "cache-miss", missed: 12_000), Self.finding("b", "cache-miss", missed: 600),
                                             Self.finding("c", "cache-collapse", missed: 99_999)])
        #expect(two[2] == TraceFact("New input", "31k", small: "13k missed", warn: true))
        for f in two { #expect(!f.small.contains("·") && !f.value.contains("·")) }
    }

    @Test func cacheNotKnown() {
        let h = TraceHead(json: ["id": "s", "totals": ["calls": 2, "in": 900, "out": 10]])
        let f = h.facts(findings: [])
        #expect(f[1] == TraceFact("Tokens in", "900", small: "cache not known"))
        #expect(!f.map(\.label).contains("New input"), "no new input without the cached count")
    }
}
