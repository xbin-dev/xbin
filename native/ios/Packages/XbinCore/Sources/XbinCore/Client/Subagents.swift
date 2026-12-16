import Foundation

// Sub-agents of xbin Agent in Settings → Coding agents (D345; the web's
// web/subagent-words.js, docs/harnesses.md §Sub-agents): "Let xbin Agent
// start other coding agents" — one switch, off by default — and, per
// coding agent a sub-agent may run, what it runs on (the person's saved
// sign-in, or the workspace's models: the default), beside the coding
// agent a sub-agent starts on when none is named. Kept in `agent/prefs`
// `subagents` ({on, harness, use: {id: "signin"}}); the workspace's
// `GET /agents/policy` `subagents: "off"` switches it off for everyone.

/// The person's sub-agent preferences, defaults filled in (the web's
/// `subPrefsOf`; absent in an xbind before D345).
public struct SubagentPrefs: Sendable, Equatable {
    public var on: Bool
    /// The coding agent a sub-agent starts on when none is named ("" the first that can run).
    public var harness: String
    /// Per coding agent: "signin" (my sign-in); absent: the workspace's models.
    public var use: [String: String]

    public init(on: Bool = false, harness: String = "", use: [String: String] = [:]) {
        self.on = on
        self.harness = harness
        self.use = use
    }

    public init(json: JSONValue?) {
        on = json?["on"]?.boolValue == true
        harness = json?["harness"]?.stringValue ?? ""
        var u: [String: String] = [:]
        for (k, v) in json?["use"]?.objectValue ?? [:] { if let s = v.stringValue { u[k] = s } }
        use = u
    }
}

/// One coding agent in the sub-agents' table (the web's `subRows`).
public struct SubagentRow: Sendable, Equatable, Identifiable {
    public enum Use: String, Sendable { case signin, connector }

    public var id: String
    public var name: String
    public var use: Use
    /// It has no sign-in to use (xbin Agent: the workspace's models only): no choice.
    public var fixed: Bool
    /// A sub-agent that names no coding agent starts on it.
    public var isDefault: Bool
    /// What to know beside the choice ("" none).
    public var note: String
}

public enum Subagents {
    /// The block's words, as Settings shows them (the web's `SUB`).
    public enum Words {
        public static let name = "Let xbin Agent start other coding agents"
        public static let about = "xbin Agent can start Claude Code, Codex and the others as sub-agents on the tile it works on: sessions of their own, for you, that show beside it. Their questions come to you, never to xbin Agent."
        public static let off = "Your workspace doesn't let coding agents start sub-agents. A workspace admin can change that."
        public static let signinWord = "My sign-in"
        public static let modelsWord = "Workspace models"
        public static let firstWord = "The first that can run"
        public static let runsOn = "Runs on"
        public static let defaultWord = "Default"
        public static let fixedNote = "Runs on the workspace's models only."
        public static let noSavedNote = "No saved sign-in: it runs on the workspace's models until you save one."
        public static let noSavedNoConnector = "No saved sign-in, and the workspace's models can't serve it: save one."
        public static let connectorCant = "The workspace's models can't serve it here: it starts only on your sign-in."
        /// The table's spoken name.
        public static let tableLabel = "What sub-agents run on"
    }

    /// The workspace's policy switched sub-agents off (`GET /agents/policy` `subagents`).
    public static func policyOff(_ policy: JSONValue?) -> Bool { policy?["subagents"]?.stringValue == "off" }

    /// Whether the person has a saved sign-in for a coding agent that would
    /// serve: neither refused nor expired (the web's `savedOf`).
    public static func saved(_ signins: [SavedSignIn], _ id: String, now: Date = Date()) -> Bool {
        signins.contains { $0.harness == id && $0.refusedAt == nil && !$0.expired(now: now) }
    }

    /// A row per coding agent a sub-agent may run: the person's rows that
    /// are not hidden from them (the web's `subRows`, over `personRows`
    /// without the switched-off ones, which the app's rows never list).
    public static func rows(_ rows: [CodingAgentRow], prefs: SubagentPrefs, signins: [SavedSignIn], now: Date = Date()) -> [SubagentRow] {
        rows.filter { !$0.hidden }.map { r in
            let a = r.agent
            let fixed = a.connectorOnly || a.hostProgram
            let use: SubagentRow.Use = !fixed && prefs.use[a.id] == "signin" ? .signin : .connector
            let connector = !(a.llm.map { !$0.connector } ?? false)
            var note = ""
            if fixed {
                note = Words.fixedNote
            } else if use == .signin, !saved(signins, a.id, now: now) {
                note = connector ? Words.noSavedNote : Words.noSavedNoConnector
            } else if use == .connector, !connector {
                note = Words.connectorCant
            }
            return SubagentRow(id: a.id, name: a.name, use: use, fixed: fixed, isDefault: prefs.harness == a.id, note: note)
        }
    }

    // MARK: The merge patches (PUT /agent/prefs `subagents`)

    /// The switch.
    public static func onPatch(_ on: Bool) -> JSONValue { .object(["subagents": .object(["on": .bool(on)])]) }

    /// What a coding agent's sub-agents run on: "signin", or the workspace's
    /// models (null: the key goes — what xbind keeps for the default).
    public static func usePatch(_ id: String, _ use: SubagentRow.Use) -> JSONValue {
        .object(["subagents": .object(["use": .object([id: use == .signin ? .string("signin") : .null])])])
    }

    /// The coding agent a sub-agent starts on when none is named ("" the first that can run).
    public static func harnessPatch(_ id: String) -> JSONValue {
        .object(["subagents": .object(["harness": id.isEmpty ? .null : .string(id)])])
    }
}
