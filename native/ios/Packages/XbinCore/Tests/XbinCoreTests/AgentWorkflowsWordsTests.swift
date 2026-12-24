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
        #expect(AgentWorkflowsWords.off == w["off"]?.stringValue)
        #expect(AgentWorkflowsWords.said(on: true) == AgentWorkflowsWords.about)
        #expect(AgentWorkflowsWords.said(on: false).hasSuffix("Off: they work alone or with a few sub-agents."))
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
