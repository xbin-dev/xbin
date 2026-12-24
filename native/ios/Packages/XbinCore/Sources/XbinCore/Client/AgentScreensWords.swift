import Foundation

/// D362's switch in the workspace agent's Preferences: *Let my agent see and
/// arrange my screens* (`screens` of the person's agent preferences, GET/PUT
/// /api/xbin/agent/prefs; absent: on). Off, the person's own screens are not
/// in the agent's map and a line on one is refused when it is proposed; the
/// shared ones (an org's, the workspace default) are not the person's to
/// hide.
///
/// A port of web/agent-prefs.js (`SCREENS`, `screensOn`, `screensPatch`),
/// held to it by `Resources/screen-words.json` (`node
/// native/tools/screen-words.mjs`; `make js-test` fails while that is stale,
/// `swift test` while this differs).
public enum AgentScreensWords {
    public static let title = "Screens"
    public static let label = "Let my agent see and arrange my screens"
    /// On demand, beside its name.
    public static let tip = "New screens and arrangements are plan lines you approve. Off, it sees only shared screens."

    /// Whether the switch is on: absent (never set) and true are on.
    public static func on(_ prefs: JSONValue?) -> Bool {
        if case .bool(false)? = prefs?["screens"] { return false }
        return true
    }

    /// The merge patch that saves the switch, or nil when it changes
    /// nothing: off is kept as false, on as never set (null).
    public static func patch(_ prefs: JSONValue?, on next: Bool) -> JSONValue? {
        guard next != on(prefs) else { return nil }
        return .object(["screens": next ? .null : .bool(false)])
    }
}
