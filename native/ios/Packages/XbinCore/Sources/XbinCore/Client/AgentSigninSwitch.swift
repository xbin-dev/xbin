import Foundation

// The agent screen's sign-in menu (D361): what an open session of the
// person's may switch to — their saved sign-ins for its coding agent, the
// CLI's own login in the home it mounts, the workspace's models — as
// `GET /agent/signins?session=<id>` answers it (`switch`, SigninSwitch).
// Choosing one restarts THIS session in place on it (XbinAgent
// `restart(id, RestartOptions(signin: use))`); nothing else changes — not
// the default, not the person's other sessions.
//
// AgentSwitchWords is the port of web/agent-switch-words.js (`SWITCH`,
// `label`, `switchMenu`), held to it by the vectors
// native/tools/switch-words.mjs writes (Resources/switch-words.json;
// AgentSigninSwitchTests). The plan and the meter come from D360's port
// (AgentUsageWords.plan, .binding). The server decides what may be chosen
// (`ok`); this only says it. Separate fields a view lays out as separate
// elements, never a "·" between them.

public enum AgentSwitchWords {
    public static let title = "Sign in with"
    /// A saved sign-in's kind for people (an unknown kind: itself).
    public static let kinds = ["setup-token": "token", "api-key": "API key", "access-token": "access token"]
    public static func home(_ provider: String) -> String { "\(provider)'s own login" }
    public static let homeKind = "in this home"
    public static let connector = "Workspace models"
    public static let connectorKind = "the workspace's LLM connector"
    public static let inUse = "in use"
    /// What an option that can't be chosen says, by its `state`.
    public static let states = [
        "refused": "refused: sign in again",
        "expired": "expired: sign in again",
        "trust": "trust this tile first",
        "home-first": "its own login in this home comes first",
        "unavailable": "not available here",
    ]
    /// Said before a switch that can't keep the conversation (`conversation` "new").
    public static let fresh = "Starts a new conversation; this one stays in Recent sessions"
    public static let busy = "Switches when the running turn ends"
    public static let add = "Add a sign-in…"
    public static let list = "Sign-ins…"
    /// The line while a chosen switch waits for the turn to end (with the working mark).
    public static func pending(_ label: String) -> String { "Switches to \(label) when this turn ends" }
    public static let cancel = "Cancel"
    /// The web's `now`: stop the turn and switch, after asking.
    public static let switchNow = "Switch now"
    public static func confirmTitle(_ label: String) -> String { "Stop the turn and switch to \(label)?" }
    public static let confirmBody = "What the turn already did stays; the rest of it is lost"
    public static let confirmOk = "Stop and switch"
    /// The app's own: a sign-in that waits for the tile's trust is chosen
    /// on the web, where the trust question is asked (the app asks none).
    public static let trustOnWeb = "Whether you trust this tile's source is answered on the web: choose this sign-in in the session's Agent tab there."

    // The app's own words below (the web has none of them: its menu asks
    // nothing before a switch that starts anew, its trust card is in the
    // tab).

    /// Asked before a switch that can't keep the conversation (`conversation`
    /// "new", said by `fresh` as the question's body): a plain question.
    public static func freshTitle(_ label: String) -> String { "Switch to \(label)?" }
    public static let freshOk = "Switch"
    /// Said in the menu while a turn is at work, where the workspace doesn't
    /// keep what waits (an xbind before `restart-waits/1`): it lives on this
    /// screen then.
    public static let leaveCancels = "Leaving this screen cancels a switch that waits."
    /// A sign-in that waits for the tile's trust: the session's tab on the web.
    public static let openOnWeb = "Open on the web"
    /// What the anchor names for a saved sign-in its menu has no row for (a
    /// sub-agent's, a scheduled job's run: the web's signinChip words).
    public static let savedUnnamed = "your saved sign-in"

    /// The session's tab in xbind's web shell (`/?tile=…&session=…`, docs/
    /// compat.md), relative to the workspace's address.
    public static func webPath(tile: String, session: String) -> String {
        "/?tile=" + URLComponent.encode(tile) + "&session=" + URLComponent.encode(session)
    }

    /// The anchor's words — what the session runs on: the row in use; else
    /// (a sub-agent's or a scheduled job's run, whose menu has no rows; a
    /// session signed out or not settled) what `current` names, or `title`.
    public static func anchor(_ sw: SigninSwitch, menu: Menu, provider: String = "The agent") -> (label: String, kind: String) {
        if let c = menu.current { return (c.label, c.kind) }
        switch sw.current {
        case SigninSwitch.connector: return (connector, connectorKind)
        case SigninSwitch.home: return (home(provider), homeKind)
        case "", "none": return (title, "")
        default: return (savedUnnamed, "")
        }
    }

    /// A row's meter: the one closest to its limit (D360's binding).
    public struct Meter: Sendable, Equatable {
        public var label: String
        public var amount: String
        /// ok | warn | bad
        public var tone: String
    }

    public struct Row: Sendable, Equatable, Identifiable {
        public var id: String { use }
        /// What the restart's `signin` names.
        public var use: String
        public var label: String
        public var kind: String
        public var plan: String
        public var meter: Meter?
        /// current | "" (may be chosen) | refused | expired | trust | home-first | unavailable
        public var state: String
        /// "in use", or why it can't be chosen ("" otherwise).
        public var note: String
        /// xbind's sentence for that ("" when it may be chosen, or is in use).
        public var why: String
        /// The one in use: ticked.
        public var checked: Bool
        /// Shown greyed with its note, not choosable.
        public var disabled: Bool
        /// It waits for the tile's trust, which choosing it asks for (on the web).
        public var trust: SigninSwitch.Trust?
    }

    public struct Menu: Sendable, Equatable {
        public var rows: [Row]
        /// What a switch does to the conversation, said before it ("" when it resumes, or there is none).
        public var note: String
        /// A turn is at work: a choice waits for it to end.
        public var busy: Bool
        /// Why this session isn't switched here (a sub-agent, a scheduled job's run: no rows), said in
        /// their place ("" otherwise).
        public var fixed: String
        /// The one in use, which the menu's anchor names (nil: signed out, or not settled).
        public var current: Row? { rows.first(where: \.checked) }
    }

    /// What a row is called: a saved sign-in's name, the home's login, the workspace's models.
    public static func label(_ o: SigninSwitch.Option, provider: String = "The agent") -> String {
        switch o.source {
        case "home": return home(provider)
        case "connector": return connector
        default: return o.name.isEmpty ? o.use : o.name
        }
    }

    /// The menu's model (the web's `switchMenu`); nil without a switch (an
    /// older xbind): no menu. `provider`: the coding agent's name.
    public static func menu(_ sw: SigninSwitch?, provider: String = "The agent", now: Date = Date()) -> Menu? {
        guard let sw else { return nil }
        var rows: [Row] = []
        for o in sw.options {
            if o.source == "connector" && !o.ok && !o.current && o.state == "unavailable" { continue } // not offered here: no row
            let trust = !o.current && !o.ok && o.state == "trust" && o.trust != nil && o.trust?.allowed != false
            let m = o.usage.flatMap { AgentUsageWords.binding($0, now: now) }
            rows.append(Row(
                use: o.use,
                label: label(o, provider: provider),
                kind: o.source == "saved" ? (kinds[o.kind] ?? o.kind) : o.source == "home" ? homeKind : connectorKind,
                plan: o.usage.map { AgentUsageWords.plan($0, kind: o.kind) } ?? "",
                meter: m.map { Meter(label: $0.label, amount: $0.amount, tone: $0.tone) },
                state: o.current ? "current" : o.ok ? "" : (o.state.isEmpty ? "unavailable" : o.state),
                note: o.current ? inUse : o.ok ? "" : (states[o.state] ?? states["unavailable"]!),
                why: o.ok || o.current ? "" : o.why,
                checked: o.current,
                disabled: !o.current && !o.ok && !trust,
                trust: trust ? o.trust : nil))
        }
        return Menu(rows: rows, note: sw.conversation == "new" ? fresh : "", busy: sw.busy, fixed: sw.fixed)
    }

    /// What choosing a row does on the app.
    public enum Choice: Sendable, Equatable {
        /// The one in use, or one that can't be chosen (its note and why say so): nothing.
        case none
        /// It waits for the tile's trust: the app says `trustOnWeb` and trusts nothing.
        case trustOnWeb
        /// A turn is at work: `POST …/restart {signin: use, when: "idle"}` — it waits for the turn's
        /// end with the working mark, Cancel and Switch now (``RestartWords``).
        case afterTurn(String)
        /// `POST …/restart {signin: use}` now.
        case restart(String)
    }

    /// `busy`: the screen's own live turn state where it knows it — it wins
    /// over the menu's, which is the state when the menu was read.
    public static func choose(_ row: Row, in menu: Menu, busy: Bool? = nil) -> Choice {
        if row.checked || row.disabled { return .none }
        if row.trust != nil { return .trustOnWeb }
        return (busy ?? menu.busy) ? .afterTurn(row.use) : .restart(row.use)
    }
}

/// What a session says while it waits to be opened again at its turn's end
/// (docs/protocol/agents.md §A session opened again), and before "now", which
/// stops the turn: on more tiles, with another sign-in, or both. The port of
/// web/agent-switch-words.js (`RESTART`, `waitsWith`; the menu's own words for a
/// sign-in alone), held to it by the same vectors.
public struct RestartWords: Sendable, Equatable {
    /// "Restarts on 3 tiles with Work when this turn ends".
    public var line: String
    public var now: String
    public var title: String
    public var body: String
    public var ok: String
    public static let cancel = AgentSwitchWords.cancel

    /// Under a past session that was opened again as another, and the way
    /// there (web/agent-tiles.js `wentOn`); the title of the press that opens
    /// the one a conversation goes on from (web/agent-fold.js).
    public static let wentOn = "This conversation went on in a later session"
    public static let openLater = "Open that session"
    public static let openEarlier = "Open the earlier session"

    /// `tiles`: how many it has then (0: the ones it has); `use`, `name`: what it signs in with then ("" the same).
    public init(tiles n: Int, use: String = "", name: String = "") {
        let with = Self.with(use: use, name: name)
        body = AgentSwitchWords.confirmBody
        guard n > 0 else {
            line = AgentSwitchWords.pending(with)
            now = AgentSwitchWords.switchNow
            title = AgentSwitchWords.confirmTitle(with)
            ok = AgentSwitchWords.confirmOk
            return
        }
        let on = n == 1 ? "1 tile" : "\(n) tiles"
        line = "Restarts on \(on)\(with.isEmpty ? "" : " with \(with)") when this turn ends"
        now = "Restart now"
        title = "Stop the turn and restart on \(on)?"
        ok = "Stop and restart"
    }

    /// A sign-in after "with" and "to": a saved one's name, or what it is.
    static func with(use: String, name: String) -> String {
        if use.isEmpty { return "" }
        if !name.isEmpty { return name }
        switch use {
        case SigninSwitch.home: return "its own login"
        case SigninSwitch.connector: return "the workspace\u{2019}s models"
        default: return "another sign-in"
        }
    }
}
