import Foundation
import Testing
@testable import XbinCore

/// AgentIdleWords is a port of web/agent-prefs.js's "Summarise a
/// conversation after it has rested" (D327): the vectors are that module's
/// own output over a corpus of values (native/tools/idle-words.mjs;
/// `make js-test` fails while they are stale) — the port must say and
/// decide exactly the same.
@Suite struct AgentIdleWordsTests {
    let v: JSONValue

    init() throws { v = try Resources.json("idle-words.json") }

    private func options(_ j: JSONValue?) -> [AgentIdleWords.Option] {
        (j?.arrayValue ?? []).map { AgentIdleWords.Option(value: $0["value"]?.stringValue ?? "", name: $0["name"]?.stringValue ?? "", custom: $0["custom"]?.boolValue == true) }
    }

    private func prefs(_ value: JSONValue?) -> JSONValue {
        guard let value, !value.isNull else { return .object([:]) }
        return .object(["idleCompact": value])
    }

    @Test func words() {
        #expect(AgentIdleWords.title == v["title"]?.stringValue)
        #expect(AgentIdleWords.line == v["line"]?.stringValue)
        #expect(AgentIdleWords.unset == v["unset"]?.stringValue)
        #expect(AgentIdleWords.choices == options(v["choices"]))
        #expect(AgentIdleWords.custom("90 minutes") == v["customExample"]?.stringValue)
        #expect(AgentIdleWords.choices.map(\.name) == ["1 hour", "6 hours (default)", "1 day", "1 week", "Never"])
        #expect(!AgentIdleWords.line.contains("·") && !AgentIdleWords.title.contains("·"))
    }

    /// Every value: what the engine reads it as, and the control it makes.
    @Test func values() throws {
        let cases = try #require(v["values"]?.arrayValue)
        #expect(cases.count >= 30)
        for c in cases {
            let raw = c["idleCompact"]
            let id = raw?.stringValue ?? "(unset)"
            let wantMs = c["ms"].flatMap { $0.isNull ? nil : $0.intValue }
            #expect(AgentIdleWords.ms(raw?.stringValue) == wantMs, "\(id): ms")
            let got = AgentIdleWords.choice(prefs(raw)), want = c["choice"]
            #expect(got.value == want?["value"]?.stringValue, "\(id): value \(got.value)")
            #expect(got.custom == (want?["custom"]?.boolValue == true), "\(id): custom")
            #expect(got.options == options(want?["options"]), "\(id): options \(got.options.map(\.name))")
        }
    }

    @Test func spans() throws {
        for c in try #require(v["spans"]?.arrayValue) {
            let ms = try #require(c["ms"]?.intValue)
            #expect(AgentIdleWords.span(ms) == c["span"]?.stringValue, "\(ms)")
        }
    }

    /// A pick: the patch it saves, or none when it changes nothing.
    @Test func patches() throws {
        for c in try #require(v["patches"]?.arrayValue) {
            let value = c["value"]?.stringValue ?? ""
            let want = c["patch"].flatMap { $0.isNull ? nil : $0 }
            #expect(AgentIdleWords.patch(c["prefs"], value) == want, "\(c["prefs"]?.jsonString ?? "") → \(value)")
        }
    }
}
