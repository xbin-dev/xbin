import Foundation

// What the status events (and turn ends) say about the session as a whole:
// its status, the agent's modes, settings and slash commands, whether it
// needs a sign-in, context usage, the agent's title for the session. The
// transcript keeps it current; the composer and the header bind to it.

public struct AgentSessionState: Sendable, Hashable {
    /// Before the first status: starting (the create answered; the handshake runs).
    public var status: SessionStatus = .starting
    /// The last non-empty detail a status carried (an error names what to do) — sticky, as on the web.
    public var detail = ""
    /// xbind's sentence for a session whose coding agent ended before it
    /// answered xbin (D329: how its process ended, what it wrote) — the
    /// last status that carried one, as the web's fold keeps it.
    public var why = ""
    public var currentMode: String?
    public var modes: [SessionMode] = []
    /// The agent's settings (model, effort, …) in its order.
    public var options: [ConfigOption] = []
    public var commands: [SlashCommand] = []
    public var agent: AgentInfo?
    /// The agent says it is signed out: offer the one-tap sign-in.
    public var login: LoginNeeded?
    /// Context usage: the latest a status or turn end reported.
    public var usage: Usage?
    /// The agent's own title for the session.
    public var title: String?
    /// The latest turn that ended, and how.
    public var lastTurn: Int?
    public var lastStopReason: StopReason?
    public var lastTurnError: String?
    /// Unix ms the running turn started (the prompt's user message, else the
    /// status that said running); nil between turns — a Live Activity's elapsed.
    public var turnStartedAt: Int64?
    /// The messages held for the running turn's end (D197: `POST …/queue`
    /// while the agent can't take them mid-turn) — the composer's chips.
    public var queue: [QueuedMessage] = []
    /// The restart that waits for the running turn's end (nil: none).
    public var restart: RestartWait?
    /// The session it was opened again as: its last word ("" it runs on).
    public var to = ""
    /// The messages it held as it was let go for the next one, which has
    /// them from then on.
    public var handed: [QueuedMessage] = []

    public init() {}

    /// It is over and another takes its place, or does in a moment: its
    /// agent is gone while a restart waited, or it named the next.
    public var goesOn: Bool { !to.isEmpty || status == .exited && restart != nil }

    /// A turn is in flight.
    public var isBusy: Bool { status.isBusy }
    /// The session is over — but not an `error` that carries a device
    /// sign-in (`login.device`): a session whose agent refused to open signed
    /// out stays up for it (docs/protocol/agents.md), and once signed in its
    /// status goes idle. Followed as ended, the screen kept "The session
    /// ended" after the sign-in opened it (2026-12-17).
    public var isEnded: Bool {
        if status == .error, login?.device != nil { return false }
        return status.isFinal
    }

    mutating func apply(_ s: StatusUpdate, ts: Int64) {
        if let v = s.status {
            // a detail says something of the status it came with (a failed turn's error, how a session ended): a
            // status that moves on without one ends it; the same status again without one leaves it (the web's fold)
            if v != status, (s.detail ?? "").isEmpty { detail = "" }
            if v.isBusy, turnStartedAt == nil, ts != 0 { turnStartedAt = ts }
            if !v.isBusy { turnStartedAt = nil }
            status = v
        }
        if let d = s.detail, !d.isEmpty { detail = d }
        if let w = s.why { why = w }
        if let v = s.currentMode { currentMode = v }
        if let v = s.modes { modes = v }
        if let v = s.options { options = v }
        if let v = s.commands { commands = v }
        if let v = s.agent { agent = v }
        if let v = s.usage { usage = v }
        if let v = s.title { title = v }
        // `login` rides every status the driver builds while the agent is
        // signed out — but not its partial updates (commands/usage/title/
        // options alone), which must not clear the sign-in prompt
        if let l = s.login {
            login = l
        } else if !s.isPartial {
            login = nil
        }
    }

    mutating func userPrompted(ts: Int64) {
        if ts != 0 { turnStartedAt = ts }
    }

    /// A page's state header (D130): its status as a status event, the
    /// last turn's usage and number.
    mutating func seed(_ s: PageState) {
        if let st = s.status { apply(StatusUpdate(json: st), ts: 0) }
        if let u = Usage(json: s.usage) { usage = u }
        if s.turn > 0 { lastTurn = s.turn }
        if let q = s.queue { queue = q } // held now; the page's queue events are newer
        if let r = s.restart { restart = r } // the same
    }

    /// What an event says about the session as a whole (the fold's part of
    /// it: statuses, prompts, turn ends) — for a digest kept apart from any
    /// one fold.
    mutating func absorb(_ e: AgentEvent) {
        switch e.type {
        case AgentEventType.status.rawValue, AgentEventType.turnEnd.rawValue, AgentEventType.messageDelta.rawValue,
             AgentEventType.queue.rawValue, AgentEventType.restart.rawValue:
            switch e.payload {
            case .messageDelta(let d): if d.role == .user, d.parent.isEmpty, !d.steered { userPrompted(ts: e.ts) }
            case .queue(let q):
                // emptied without a word of what became of them: they are the next session's
                handed = q.items.isEmpty && q.sent.isEmpty && q.dropped == 0 && !q.gaveBack ? queue : []
                queue = q.items
            case .turnEnd(let t): apply(t)
            case .status(let s): apply(s, ts: e.ts)
            case .restart(let r): (restart, to) = (r.waits, r.to)
            default: break
            }
        default:
            break
        }
        // (taken back by hand the queue empties the same way: the session then works on)
        if !handed.isEmpty, status != .exited, ![AgentEventType.queue.rawValue, AgentEventType.notice.rawValue].contains(e.type) { handed = [] }
    }

    mutating func apply(_ t: TurnEnd) {
        turnStartedAt = nil
        lastTurn = t.turn
        lastStopReason = t.stopReason
        lastTurnError = t.error
        if let u = t.usage { usage = u }
        if t.stopReason != .error { login = nil } // a turn that ran means the agent is signed in
    }

    /// Why an ended session ended, said once in its ended line (D326,
    /// D329): xbind's sentence for a start whose coding agent ended before
    /// it answered (`why`) — or the error, when it already holds that
    /// sentence (a message sent meanwhile met it: "the agent did not
    /// start: <why> (…)") — else the error, else the last status's detail
    /// (the driver's own words). "" when nothing says.
    public func endedWhy(error: String?) -> String {
        let e = error ?? ""
        if !why.isEmpty { return e.contains(why) ? e : why }
        return e.isEmpty ? detail : e
    }

    /// The sign-in to offer: the agent's own report, else — when a create or
    /// prompt failed with an auth-looking error — the provider's login command.
    public func signIn(provider: AgentProvider?, lastError: String?) -> LoginNeeded? {
        if let login { return login }
        if let e = lastError, AgentAPIError.looksLikeAuth(e), let p = provider, !p.login.isEmpty {
            return LoginNeeded(provider: p.name, command: p.login)
        }
        return nil
    }

    /// The permission modes to offer: the agent's (last status that carried
    /// them), else the provider's advertised list (before the first status).
    public func availableModes(provider: AgentProvider?) -> [SessionMode] {
        modes.isEmpty ? (provider?.modes ?? []) : modes
    }

    /// The settings pickers the composer shows: one per `select` option with
    /// values, plus a mode picker only when no option already is the mode
    /// (an agent exposes its mode as modes OR as a config option — never both
    /// pickers). A mode picker's value is set with option id "mode".
    public func pickers(provider: AgentProvider? = nil) -> [SettingPicker] {
        let opts = options.filter { $0.type == "select" && !$0.values.isEmpty }
        var out: [SettingPicker] = []
        if !opts.contains(where: \.isModeOption) {
            let ms = availableModes(provider: provider)
            if !ms.isEmpty {
                out.append(SettingPicker(id: "mode", label: "mode", current: currentMode ?? "", isMode: true,
                                         values: ms.map { .init(value: $0.id, label: $0.name, description: $0.description, warning: $0.explicit) }))
            }
        }
        for o in opts {
            out.append(SettingPicker(id: o.id, label: o.name, current: o.currentValue, isMode: o.isModeOption,
                                     values: o.values.map { .init(value: $0.value, label: $0.name, description: $0.description, warning: false) }))
        }
        return out
    }
}

/// One settings picker (mode, model, effort, …): POST its `id` and the
/// chosen value to …/options.
public struct SettingPicker: Sendable, Hashable, Identifiable {
    public var id: String
    public var label: String
    public var current: String
    public var isMode: Bool
    public var values: [Value]

    public struct Value: Sendable, Hashable, Identifiable {
        public var value: String
        public var label: String
        public var description: String?
        /// An explicit mode (bypass permissions, full access): mark it.
        public var warning: Bool
        public var id: String { value }
    }
}
