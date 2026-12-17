import Foundation

// "Keep my agent sessions' model requests for Diagnose context" (D354): the
// person's switch in Settings → Coding agents (agent prefs `keepRequests`,
// on by default) and the workspace's for an admin (the LLM connector's
// `sessions.keep`, GET/PUT /llm/config, on by default). The words and the
// rules are the web's (web/keep-requests.js), held to it by
// native/tools/app-words.mjs's vectors (keep-words.json).

public enum KeepRequests {
    // The person's switch (keep-requests.js `KEEP`).
    public static let name = "Keep my agent sessions' model requests for Diagnose context"
    public static let about = "What Codex, OpenCode and the other coding agents on the workspace's models send their model, kept exactly as sent with each session: sealed, for you alone, deleted with the session. xbin Agent keeps its own."
    public static let offWorkspace = "This workspace keeps no agent session's model requests: a workspace admin switched it off."
    public static let ask = "Delete the model requests kept so far? The sessions and their transcripts stay."
    public static let deleteWord = "Delete them"
    public static let leaveWord = "Keep them"
    public static let deleted = "Deleted. Nothing your agent sessions sent their models is kept now."
    public static let offSaid = "New sessions keep nothing, and running ones stop keeping."

    // The workspace's switch (keep-requests.js `KEEP_WS`).
    public static let wsName = "Model requests of agent sessions"
    public static let wsAbout = "Keep: what each coding agent on the workspace's models sends its model is kept, sealed, with its session, for that session's person alone — no admin reads it — and deleted with the session. People can switch it off for their own. Off: nobody's is kept from now on."
    public static let wsLabel = "Keep for Diagnose context"
    public static let wsHost = "Set by your host"

    /// `keepOn(prefs)`: absent (never set) and true are on.
    public static func on(_ prefs: JSONValue?) -> Bool { prefs?["keepRequests"]?.boolValue != false }

    /// `keepPatch(prefs, on)`: the merge patch that saves it, or nil when it
    /// already says so (on removes the key: the default).
    public static func patch(_ prefs: JSONValue?, on want: Bool) -> JSONValue? {
        guard want != on(prefs) else { return nil }
        return ["keepRequests": want ? .null : .bool(false)]
    }

    /// `wsKeep(status)`: the workspace's switch from GET /llm or GET
    /// /llm/config — nil where it isn't said (an xbind before D354).
    public static func workspace(_ status: JSONValue?) -> Bool? { status?["sessions"]?["keep"]?.boolValue }

    /// The host's file sets it (`locks['sessions.keep']`, or `*`).
    public static func hostLocked(_ config: JSONValue?) -> Bool {
        let l = config?["locks"]
        return (l?["sessions.keep"]?["locked"]?.boolValue ?? false) || (l?["*"]?["locked"]?.boolValue ?? false)
    }

    /// Every model request the connector kept of the caller's sessions goes
    /// (their transcripts stay) → 204.
    public static let deleteRequest = APIRequest("DELETE", "/api/xbin/agent/requests")
    /// The person's view of the connector: its `sessions.keep` (the switch
    /// is off, and says so, where the workspace keeps none).
    public static let llmStatus = APIRequest("GET", "/api/xbin/llm")
    /// An admin's connector settings.
    public static let llmConfig = APIRequest("GET", "/api/xbin/llm/config")
    public static func setWorkspace(_ on: Bool) -> APIRequest {
        .json("PUT", "/api/xbin/llm/config", ["sessions": ["keep": .bool(on)]])
    }
}
