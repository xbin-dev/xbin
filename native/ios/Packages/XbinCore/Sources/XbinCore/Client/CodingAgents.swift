import Foundation

// Settings → Coding agents (D340, the app's half): the person's own
// coding-agent settings as the app reads and writes them —
// `GET /agent/providers` (each agent's version, D339; what the person hid,
// D340; what a session of theirs would run on: `llm`, D226, and `saved`,
// D230), `GET/PUT /agent/prefs` (the default, and per agent `hidden`, the
// mode, model, options and credentials a new session starts with) and
// `GET /agent/signins` (docs/protocol/agents.md §Agent preferences,
// docs/protocol/signins.md). Reading is lenient: an xbind before D339/D340
// sends no `version` and no `hidden`, and the screens show what is there.
// Words follow the web's where it has them (web/agent-prefs.js,
// web/agent-signins.js, web/agent-signin-list.js); none has "·".

/// One coding agent the workspace offers the person (a row of
/// `GET /agent/providers`, read without a tile: the whole catalog).
public struct CodingAgent: Sendable, Equatable, Identifiable {
    public struct Mode: Sendable, Equatable, Hashable, Identifiable {
        public var id: String
        public var name: String
        /// Never a default (bypass permissions, full access): a session
        /// starts in one only by its own pick, and xbind keeps none as one.
        public var explicit: Bool

        public init(id: String, name: String = "", explicit: Bool = false) {
            self.id = id
            self.name = name.isEmpty ? id : name
            self.explicit = explicit
        }
    }

    /// What a session of the person's would run on (`llm`, D226) — there
    /// only while the workspace's LLM connector is offered to agent sessions.
    public struct LLM: Sendable, Equatable {
        /// connector | own | own-first | signin | unavailable
        public var use: String
        /// The connector can serve this agent.
        public var connector: Bool
        /// The agents policy gives sessions the connector alone.
        public var forced: Bool
        public var reason: String
        public var note: String
        /// Whether the person's home held a sign-in of it when a session
        /// last looked (nil: none has looked).
        public var signedIn: Bool?

        public init(use: String, connector: Bool = false, forced: Bool = false, reason: String = "", note: String = "", signedIn: Bool? = nil) {
            self.use = use
            self.connector = connector
            self.forced = forced
            self.reason = reason
            self.note = note
            self.signedIn = signedIn
        }
    }

    /// The person's default saved sign-in for it (`saved`, D230).
    public struct Saved: Sendable, Equatable {
        public var id: String
        public var name: String
        public var kind: String

        public init(id: String = "", name: String = "", kind: String = "") {
            self.id = id
            self.name = name
            self.kind = kind
        }
    }

    public var id: String
    public var name: String
    /// What a new session runs, as people read it (D339; "" unknown).
    public var version: String
    public var modes: [Mode]
    public var defaultMode: String
    /// The person doesn't want it offered (D340).
    public var hidden: Bool
    /// Why it can't start where it was asked about (`?all=1`; "" none).
    public var unavailable: String
    /// xbind keeps saved sign-ins for it and the person may save one.
    public var savable: Bool
    public var llm: LLM?
    public var saved: Saved?
    /// The row a new session that names no coding agent opens on, as xbind
    /// says it (`default`, D342): the person's own pick, else xbin Agent
    /// where it can start, else the first they haven't hidden.
    public var isDefault: Bool
    /// No sign-in of any kind: it runs on the workspace's LLM connector
    /// alone (xbin Agent, D342).
    public var connectorOnly: Bool
    /// Its program is xbind's own: its version is xbind's (xbin Agent).
    public var hostProgram: Bool

    public init(id: String, name: String = "", version: String = "", modes: [Mode] = [], defaultMode: String = "", hidden: Bool = false,
                unavailable: String = "", savable: Bool = false, llm: LLM? = nil, saved: Saved? = nil, isDefault: Bool = false,
                connectorOnly: Bool = false, hostProgram: Bool = false) {
        self.id = id
        self.name = name.isEmpty ? id : name
        self.version = version
        self.modes = modes
        self.defaultMode = defaultMode
        self.hidden = hidden
        self.unavailable = unavailable
        self.savable = savable
        self.llm = llm
        self.saved = saved
        self.isDefault = isDefault
        self.connectorOnly = connectorOnly
        self.hostProgram = hostProgram
    }

    /// One row; nil without an id. Every other field may be missing or of
    /// another type: it reads as its zero value.
    public init?(json: JSONValue) {
        guard let id = json["id"]?.stringValue, !id.isEmpty else { return nil }
        let modes = (json["modes"]?.arrayValue ?? []).compactMap { m -> Mode? in
            guard let mid = m["id"]?.stringValue, !mid.isEmpty else { return nil }
            return Mode(id: mid, name: m["name"]?.stringValue ?? "", explicit: m["explicit"]?.boolValue == true)
        }
        var llm: LLM?
        if let l = json["llm"], l.objectValue != nil {
            llm = LLM(use: l["use"]?.stringValue ?? "", connector: l["connector"]?.boolValue == true, forced: l["forced"]?.boolValue == true,
                      reason: l["reason"]?.stringValue ?? "", note: l["note"]?.stringValue ?? "", signedIn: l["signedIn"]?.boolValue)
        }
        var saved: Saved?
        if let s = json["saved"], s.objectValue != nil {
            saved = Saved(id: s["id"]?.stringValue ?? "", name: s["name"]?.stringValue ?? "", kind: s["kind"]?.stringValue ?? "")
        }
        self.init(id: id, name: json["name"]?.stringValue ?? "", version: json["version"]?.stringValue ?? "", modes: modes,
                  defaultMode: json["defaultMode"]?.stringValue ?? "", hidden: json["hidden"]?.boolValue == true,
                  unavailable: json["unavailable"]?.stringValue ?? "", savable: json["savable"]?.boolValue == true, llm: llm, saved: saved,
                  isDefault: json["default"]?.boolValue == true, connectorOnly: json["connectorOnly"]?.boolValue == true,
                  hostProgram: json["hostProgram"]?.boolValue == true)
    }

    /// `GET /agent/providers` → its rows, in its order ([] for anything
    /// that isn't a list).
    public static func list(_ json: JSONValue?) -> [CodingAgent] {
        (json?.arrayValue ?? []).compactMap(CodingAgent.init(json:))
    }

    /// A mode's name ("" → the id itself).
    public func modeName(_ id: String) -> String { modes.first { $0.id == id }?.name ?? id }
}

/// What `GET/PUT /agent/prefs` keeps of the person's coding agents: the
/// default, and per agent what a new session of it starts with.
public struct CodingAgentPrefs: Sendable, Equatable {
    public struct Harness: Sendable, Equatable {
        /// The mode a new session starts in ("" the agent's default).
        public var mode: String
        /// The model option's value ("" the agent's own).
        public var model: String
        /// The agent's other settings, by option id.
        public var options: [String: String]
        public var hidden: Bool
        /// "own" | "connector" | "" (the workspace's default).
        public var credentials: String

        public init(mode: String = "", model: String = "", options: [String: String] = [:], hidden: Bool = false, credentials: String = "") {
            self.mode = mode
            self.model = model
            self.options = options
            self.hidden = hidden
            self.credentials = credentials
        }

        /// The options in a stable order (by id).
        public var optionList: [(id: String, value: String)] { options.keys.sorted().map { ($0, options[$0] ?? "") } }
    }

    /// The agent a new session starts with ("" none yet).
    public var harness: String
    public var harnesses: [String: Harness]
    /// The person's sub-agent switches (D345).
    public var subagents: SubagentPrefs

    public init(harness: String = "", harnesses: [String: Harness] = [:], subagents: SubagentPrefs = SubagentPrefs()) {
        self.harness = harness
        self.harnesses = harnesses
        self.subagents = subagents
    }

    /// The preferences as xbind answered them (a GET, or a PUT's answer);
    /// anything else reads as none.
    public init(json: JSONValue?) {
        harness = json?["harness"]?.stringValue ?? ""
        var hs: [String: Harness] = [:]
        for (id, h) in json?["harnesses"]?.objectValue ?? [:] {
            var opts: [String: String] = [:]
            for (k, v) in h["options"]?.objectValue ?? [:] {
                if let s = v.stringValue { opts[k] = s } else if !v.isNull { opts[k] = v.jsonString }
            }
            hs[id] = Harness(mode: h["mode"]?.stringValue ?? "", model: h["model"]?.stringValue ?? "", options: opts,
                             hidden: h["hidden"]?.boolValue == true, credentials: h["credentials"]?.stringValue ?? "")
        }
        harnesses = hs
        subagents = SubagentPrefs(json: json?["subagents"])
    }

    public func of(_ id: String) -> Harness { harnesses[id] ?? Harness() }
}

/// What a coding agent signs in with, for the person, as one element of
/// its row: only what the routes report (`GET /agent/signins`, the provider
/// row's `saved` and `llm`).
public struct CodingAgentSignIn: Sendable, Equatable {
    public enum Kind: String, Sendable {
        /// Their default saved sign-in serves.
        case saved
        /// Its coding agent refused their default saved sign-in.
        case refused
        /// Their default saved sign-in expired.
        case expired
        /// It runs on the workspace's LLM connector.
        case connector
        /// It runs on the person's own login.
        case own
        /// It needs their sign-in: the connector can't serve it and they have none.
        case needed
        /// The rule in force gives it the connector alone, which can't serve it.
        case unavailable
        /// xbind keeps sign-ins for it and they saved none (nothing else known).
        case unsaved
        /// It has no sign-in: it runs on the workspace's models (xbin Agent, D342).
        case workspaceModels
        /// It has no sign-in and the workspace's models can't serve the person (xbin Agent): `reason` says why.
        case notAvailable
        /// Nothing is known.
        case unknown
    }

    public var kind: Kind
    /// What it is, in words ("" for `unknown`: nothing is drawn).
    public var words: String
    /// The saved sign-in it names ("" none) — drawn as an element of its own.
    public var name: String
    /// Why it can't run (`notAvailable`: xbind's sentence) — a line of its own ("" none).
    public var reason: String

    public init(kind: Kind, words: String, name: String = "", reason: String = "") {
        self.kind = kind
        self.words = words
        self.name = name
        self.reason = reason
    }

    /// It waits for the person — the "needs you" mark: their default saved
    /// sign-in was refused or expired.
    public var needsYou: Bool { kind == .refused || kind == .expired }
}

/// One row of Settings → Coding agents.
public struct CodingAgentRow: Sendable, Equatable, Identifiable {
    public var agent: CodingAgent
    public var prefs: CodingAgentPrefs.Harness
    /// Left out of what the person is offered.
    public var hidden: Bool
    /// The agent a new session starts with (never a hidden one).
    public var isDefault: Bool
    public var signIn: CodingAgentSignIn
    /// Its saved sign-ins, the default first.
    public var signins: [SavedSignIn]
    /// The person picked it as their default (`agent/prefs` harness); false
    /// where it is the default only as xbind's while they picked none.
    public var picked: Bool = false

    public var id: String { agent.id }
}

public enum CodingAgents {
    // MARK: Rows

    /// The rows, in the catalog's order. `prefsKnown`: `GET /agent/prefs`
    /// answered — then whether an agent is hidden is the preferences', and
    /// otherwise its provider row's.
    public static func rows(_ agents: [CodingAgent], prefs: CodingAgentPrefs, prefsKnown: Bool = true, signins: [SavedSignIn],
                            now: Date = Date(), zone: TimeZone = .current) -> [CodingAgentRow] {
        agents.map { a in
            let h = prefs.of(a.id)
            let hidden = prefsKnown ? h.hidden : a.hidden
            let mine = signins.filter { $0.harness == a.id }
            // the default: the person's own pick, else the row xbind says is the default (D342) — never decided here;
            // never a hidden one (xbind's mark is read with the rows: hiding the default leaves it on that row until
            // they are read again)
            let picked = prefsKnown && !prefs.harness.isEmpty && prefs.harness == a.id
            let isDefault = prefsKnown && !hidden && (prefs.harness.isEmpty ? a.isDefault : picked)
            return CodingAgentRow(agent: a, prefs: h, hidden: hidden, isDefault: isDefault,
                                  signIn: signIn(a, saved: signins, now: now, zone: zone),
                                  signins: mine.filter(\.isDefault) + mine.filter { !$0.isDefault }, picked: picked)
        }
    }

    /// Whether the rows show their versions (the web's Version column):
    /// only where one of the CLIs has one — xbin Agent's, xbind's own,
    /// alone would read "unknown" for every other row.
    public static func showsVersions(_ rows: [CodingAgentRow]) -> Bool {
        rows.contains { !$0.agent.version.isEmpty && !$0.agent.hostProgram }
    }

    /// The footer under the rows about the default: xbind's while the
    /// person picked none ("" when they picked one; `Words.noneDefault`
    /// when nothing can start).
    public static func defaultFooter(_ rows: [CodingAgentRow], prefs: CodingAgentPrefs, prefsKnown: Bool) -> String {
        guard prefsKnown, prefs.harness.isEmpty, !rows.isEmpty else { return "" }
        guard let d = rows.first(where: \.isDefault) else { return Words.noneDefault }
        return Words.xbinDefault(d.agent.name)
    }

    /// What `agent` signs in with for the person: their default saved
    /// sign-in (refused or expired said so), else what `llm` says a session
    /// of theirs would run on, else that they saved none where they could.
    public static func signIn(_ agent: CodingAgent, saved: [SavedSignIn], now: Date = Date(), zone: TimeZone = .current) -> CodingAgentSignIn {
        // xbin Agent (D342): no sign-in of any kind — the workspace's models, or not at all
        if agent.connectorOnly {
            return agent.unavailable.isEmpty ? CodingAgentSignIn(kind: .workspaceModels, words: Words.workspaceModels)
                : CodingAgentSignIn(kind: .notAvailable, words: Words.notAvailable, reason: agent.unavailable)
        }
        if let d = saved.first(where: { $0.harness == agent.id && $0.isDefault }) {
            if d.refusedAt != nil { return CodingAgentSignIn(kind: .refused, words: capitalized(d.refusedWords(now: now, zone: zone)), name: d.name) }
            if d.expired(now: now) { return CodingAgentSignIn(kind: .expired, words: Words.expired, name: d.name) }
            return CodingAgentSignIn(kind: .saved, words: Words.savedSignIn, name: d.name)
        }
        // (the list wasn't read: the provider row's own word on it)
        if let s = agent.saved, !s.name.isEmpty { return CodingAgentSignIn(kind: .saved, words: Words.savedSignIn, name: s.name) }
        if let l = agent.llm {
            switch l.use {
            case "connector": return CodingAgentSignIn(kind: .connector, words: Words.connector)
            case "own": return l.signedIn == false ? CodingAgentSignIn(kind: .needed, words: Words.needed) : CodingAgentSignIn(kind: .own, words: Words.own)
            case "own-first":
                if l.signedIn == true { return CodingAgentSignIn(kind: .own, words: Words.own) }
                return l.connector ? CodingAgentSignIn(kind: .connector, words: Words.connector) : CodingAgentSignIn(kind: .needed, words: Words.needed)
            case "signin": return CodingAgentSignIn(kind: .needed, words: Words.needed)
            case "unavailable":
                let why = [l.reason, l.note].first { !$0.isEmpty } ?? ""
                return CodingAgentSignIn(kind: .unavailable, words: why.isEmpty ? Words.unavailable : "\(Words.unavailable): \(why)")
            default: break
            }
        }
        if agent.savable { return CodingAgentSignIn(kind: .unsaved, words: Words.unsaved) }
        return CodingAgentSignIn(kind: .unknown, words: "")
    }

    static func capitalized(_ s: String) -> String { s.prefix(1).uppercased() + s.dropFirst() }

    // MARK: What a new session starts with

    /// The modes a new session may start in by default: the catalog's, but
    /// never an explicit (bypass) one — xbind keeps none as a default (a
    /// write of one is 400), and the app's launcher starts none in one: a
    /// session takes one only by its own pick.
    public static func startModes(_ a: CodingAgent) -> [CodingAgent.Mode] { a.modes.filter { !$0.explicit } }

    /// The saved mode a new session starts in — while the agent still lists
    /// it and it isn't explicit (web/agent-prefs.js `startWith`) — else ""
    /// (the agent's own default).
    public static func savedMode(_ a: CodingAgent, _ h: CodingAgentPrefs.Harness) -> String {
        guard !h.mode.isEmpty else { return "" }
        if a.modes.isEmpty { return h.mode }
        return a.modes.contains { $0.id == h.mode && !$0.explicit } ? h.mode : ""
    }

    /// The control for what a new session runs its model calls on (web
    /// `credentialsChoice`): only where both can serve — `llm` says the
    /// connector can and no rule forces it. nil: nothing to choose.
    public struct Choice: Sendable, Equatable {
        public struct Option: Sendable, Equatable, Hashable, Identifiable {
            public var value: String
            public var name: String
            public var id: String { value }
        }
        public var value: String
        public var options: [Option]
    }

    public static func credentialsChoice(_ a: CodingAgent, _ h: CodingAgentPrefs.Harness) -> Choice? {
        // (xbin Agent has no sign-in to choose: xbind refuses "own" for it, D342)
        guard !a.connectorOnly, let l = a.llm, l.connector, !l.forced, l.use != "unavailable" else { return nil }
        return Choice(value: ["own", "connector"].contains(h.credentials) ? h.credentials : "",
                      options: [.init(value: "", name: "Workspace default"), .init(value: "own", name: "Your sign-in"),
                                .init(value: "connector", name: "LLM by xbin")])
    }

    // MARK: The merge patches (PUT /agent/prefs)

    static func harnessPatch(_ id: String, _ fields: [String: JSONValue]) -> JSONValue {
        .object(["harnesses": .object([id: .object(fields)])])
    }

    /// Makes `id` the default; a hidden one is shown again in the same
    /// write (the default is never a hidden one: one tap, not two).
    public static func defaultPatch(_ id: String, unhide: Bool = false) -> JSONValue {
        var o: [String: JSONValue] = ["harness": .string(id)]
        if unhide { o["harnesses"] = .object([id: .object(["hidden": .null])]) }
        return .object(o)
    }

    /// Hides `id` from what the person is offered, or shows it again
    /// (null: the key goes). Hiding the default clears it — xbind's rule;
    /// the answer says so.
    public static func hiddenPatch(_ id: String, _ hidden: Bool) -> JSONValue {
        harnessPatch(id, ["hidden": hidden ? .bool(true) : .null])
    }

    /// The mode a new session starts in; "" goes back to the agent's own.
    public static func modePatch(_ id: String, _ mode: String) -> JSONValue {
        harnessPatch(id, ["mode": mode.isEmpty ? .null : .string(mode)])
    }

    /// The model a new session is set to; "" goes back to the agent's own.
    public static func modelPatch(_ id: String, _ model: String) -> JSONValue {
        harnessPatch(id, ["model": model.isEmpty ? .null : .string(model)])
    }

    /// One of the agent's other settings; "" removes it (the agent's own).
    public static func optionPatch(_ id: String, _ option: String, _ value: String) -> JSONValue {
        harnessPatch(id, ["options": .object([option: value.isEmpty ? .null : .string(value)])])
    }

    /// What a new session runs its model calls on; "" the workspace's default.
    public static func credentialsPatch(_ id: String, _ value: String) -> JSONValue? {
        guard ["", "own", "connector"].contains(value) else { return nil }
        return harnessPatch(id, ["credentials": value.isEmpty ? .null : .string(value)])
    }

    /// Whether xbind's answer to a hide or show kept it: "" when it did,
    /// else the words — an xbind before D340 doesn't keep `hidden`.
    public static func hideKept(asked hidden: Bool, id: String, now: CodingAgentPrefs) -> String {
        now.of(id).hidden == hidden ? "" : Words.olderXbind
    }

    // MARK: The words

    public enum Words {
        public static let title = "Coding agents"
        public static let lead = "The coding agents this workspace offers you: the one a new session starts with, the ones you are offered, and what each starts with."
        public static let defaultMark = "Default"
        public static let makeDefault = "Make default"
        public static let shown = "Shown to me"
        public static let hiddenWord = "Hidden"
        public static let shownFooter = "Hidden: left out when you start a session. Sessions that run keep running, and a start that names it still works."
        public static let none = "This workspace offers you no coding agent."
        public static let noneDefault = "No default yet: a new session starts with the one you pick."
        /// The default while the person picked none (D342): xbind's.
        public static func xbinDefault(_ name: String) -> String { "New sessions start \(name): xbin's default while you have picked none." }
        /// xbin Agent's sign-in column (D342; the web's harness-words.js signinChip).
        public static let workspaceModels = "Workspace models"
        public static let notAvailable = "Not available"
        /// An agent with no sign-in, on its page (the web's harness-prefs.js).
        public static func noSignIn(_ name: String, unavailable: String) -> String {
            "\(name) has no sign-in: it runs on the workspace's language models, metered to you." + (unavailable.isEmpty ? "" : " Not available now: \(unavailable)")
        }
        public static let savedSignIn = "Saved sign-in"
        public static let expired = "Expired: sign in again"
        public static let connector = "Runs on the workspace's model"
        public static let own = "Runs on your own login"
        public static let needed = "Needs your sign-in"
        public static let unavailable = "Can't run for you here"
        public static let unsaved = "No saved sign-in"
        public static let version = "Version"
        public static let startsTitle = "A new session starts with"
        public static let mode = "Mode"
        public static let agentsOwn = "The agent's own default"
        public static let model = "Model"
        public static let options = "Other settings"
        public static let clear = "Clear"
        public static let credentials = "Model calls on"
        public static let startsFooter = "A model or setting you pick in a session on the web is kept here, and your next sessions start with it, in the app too. Clear one to go back to the agent's own default."
        public static let bypassFooter = "Modes that bypass permissions are never a default: a session takes one only when you pick it there."
        public static let olderXbind = "This workspace's xbind is older and doesn't keep this setting."
        public static let unsavedChange = "That couldn't be saved."
        public static let signinsTitle = "Sign-ins"

        /// "Default (Claude Code)" — the mode picker's first option, naming the agent's default mode.
        public static func agentDefaultMode(_ name: String) -> String { name.isEmpty ? agentsOwn : "\(agentsOwn) (\(name))" }

        /// A launcher's line under what it offers, naming what the person
        /// hid ("" none): "Hidden by you: Gemini CLI and OpenCode".
        public static func hiddenLine(_ names: [String]) -> String {
            guard !names.isEmpty else { return "" }
            let list = names.count == 1 ? names[0] : names.dropLast().joined(separator: ", ") + " and " + names[names.count - 1]
            return "Hidden by you: \(list)"
        }
        /// The line's action: it opens Settings → Coding agents.
        public static let hiddenLink = "Settings"
        public static let allHidden = "You hid every coding agent this workspace offers you."
    }
}
