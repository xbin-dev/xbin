import Foundation

/// The person's switch for workflows (D411): whether xbin Agent, in a tile
/// and as their workspace agent, may write a script that runs many agents
/// of its own — `workflows` of the person's agent preferences (GET/PUT
/// /api/xbin/agent/prefs), "on" | "off", on unless they turned it off.
///
/// A port of web/workflow-words.js, held to it by
/// `Resources/workflow-words.json` (`node native/tools/workflow-words.mjs`;
/// `make js-test` fails while that is stale, `swift test` while this
/// differs).
public enum AgentWorkflowsWords {
    public static let name = "Let xbin Agent run workflows"
    public static let about = "Up to 200 agents and 3M tokens a workflow"
    /// What a workflow is, on demand (the web's tip).
    public static let tip = "For a large task it writes a script that runs many agents, 8 at a time. Your workspace agent follows this too."

    /// The xbind knows the switch: its answer has the key. One that doesn't
    /// say it has no such switch, and the app shows none.
    public static func known(_ prefs: JSONValue?) -> Bool { prefs?["workflows"] != nil }

    /// Whether the switch is on: only "off" (and false) is off.
    public static func on(_ prefs: JSONValue?) -> Bool {
        switch prefs?["workflows"] {
        case .string("off")?, .bool(false)?: return false
        default: return true
        }
    }

    /// The merge patch that saves the switch, or nil when it changes
    /// nothing: off is kept as "off", on as never set (null).
    public static func patch(_ prefs: JSONValue?, on next: Bool) -> JSONValue? {
        guard next != on(prefs) else { return nil }
        return .object(["workflows": next ? .null : .string("off")])
    }
}
