import Foundation
import Testing
@testable import XbinCore

/// AgentWorkflowsWords is a port of web/workflow-words.js: the vectors are
/// that module's own output (native/tools/workflow-words.mjs).
@Suite struct AgentWorkflowsWordsTests {
    let v: JSONValue
    init() throws { v = try Resources.json("workflow-words.json") }

    @Test func theWordsAreTheWebs() throws {
        let w = try #require(v["words"])
        #expect(AgentWorkflowsWords.name == w["name"]?.stringValue)
        #expect(AgentWorkflowsWords.about == w["about"]?.stringValue)
        #expect(AgentWorkflowsWords.tip == w["tip"]?.stringValue)
        #expect(AgentWorkflowsWords.unit == w["unit"]?.stringValue && AgentWorkflowsWords.range == w["range"]?.stringValue)
        for k in AgentWorkflowsWords.Tokens.allCases {
            #expect([k.name, k.none, k.tip] == ["Name", "None", "Tip"].map { w[k.rawValue + $0]?.stringValue ?? "?" })
        }
    }

    /// D418: what a field's text is, what is shown of a stored figure, what saves one.
    @Test func theTokensAreReadAndSavedAsTheWebDoes() throws {
        for c in try #require(v["read"]?.arrayValue) {
            let text = try #require(c["text"]?.stringValue)
            #expect(AgentWorkflowsWords.read(text) == c["n"]?.intValue, "\(text)")
        }
        #expect(AgentWorkflowsWords.read(",") == nil && AgentWorkflowsWords.read("٣٠٠٠") == nil)
        for c in try #require(v["tokens"]?.arrayValue) {
            let key = try #require(AgentWorkflowsWords.Tokens(rawValue: c["key"]?.stringValue ?? "")), n = try #require(c["n"]?.intValue)
            #expect(AgentWorkflowsWords.set(c["prefs"], key) == c["set"]?.stringValue, "\(c.jsonString)")
            #expect(AgentWorkflowsWords.patch(c["prefs"], key, n) == c["patch"].flatMap { $0.isNull ? nil : $0 }, "\(c.jsonString)")
        }
    }

    @Test func onUnlessTurnedOff() throws {
        for c in try #require(v["on"]?.arrayValue) {
            #expect(AgentWorkflowsWords.on(c["prefs"]) == c["on"]?.boolValue, "\(c.jsonString)")
        }
        #expect(AgentWorkflowsWords.on(nil))
        for c in try #require(v["patches"]?.arrayValue) {
            let want = c["patch"].flatMap { $0.isNull ? nil : $0 }
            #expect(AgentWorkflowsWords.patch(c["prefs"], on: c["on"]?.boolValue == true) == want, "\(c.jsonString)")
        }
    }

    @Test func anXbindThatDoesNotSayItHasNoSwitch() {
        #expect(!AgentWorkflowsWords.known(nil) && !AgentWorkflowsWords.known(.object([:])) && !AgentWorkflowsWords.known(.object(["nudge": .bool(false)])))
        #expect(AgentWorkflowsWords.known(.object(["workflows": .string("on")])) && AgentWorkflowsWords.known(.object(["workflows": .string("off")])))
    }
}
