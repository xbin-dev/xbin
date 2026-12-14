import Foundation

// xbin's own slash commands in the Agent tab (D316) — the port of
// web/agent-commands.js: what the tab offers (`offer`, xbinOffer), the
// picker a command opens (`picker`, pickerOf) and what running one comes to
// (`decide`, runXbin's choices). The table, the menu, the parse and the
// clash rule are XbinCommands' (the kit's). Each command is a shortcut to
// what the tab already does:
//   /clear (/new)  a new session of the same coding agent in this one's
//                  place, as the launcher starts one; this session is ended
//                  and its transcript stays in History. Not while a turn
//                  runs: /stop first
//   /stop          Stop (what waits comes back into the composer first)
//   /model /mode /effort  the picker, or the choice named (a mode that
//                  stops the agent asking is confirmed first)
//   /compact       the coding agent's own when it advertises one (its row
//                  and its text, as before); xbin has no compaction of its
//                  own for a coding agent, so its row says so
//   /help          drawn by the composer (XbinCommands.step)
// Held to the web's xbinOffer and runXbin by ParityTests (js-parity.json's
// `agentTab` section).

public enum AgentTabCommands {
    /// What a session's tab is now — the facts the offer and the handlers read.
    public struct Facts: Sendable, Hashable {
        /// The coding agent's name as the catalog has it (the web's `_provName()`).
        public var providerName: String
        /// The provider id a new session of the same agent is started with.
        public var provider: String
        /// The tab shows a session (it has an id).
        public var session: Bool
        /// The session is being replaced (a restart, a /clear on its way).
        public var restarting: Bool
        /// The status as the wire says it ("" before the first: "starting" with a session, else "new").
        public var status: String
        /// A past session's read-only transcript.
        public var history: Bool
        public var ended: Bool
        /// The agent's settings, as the last status reported them.
        public var options: [ConfigOption]
        /// Its permission modes (the status's, else the provider's).
        public var modes: [SessionMode]

        public init(providerName: String, provider: String = "", session: Bool, restarting: Bool = false, status: String = "",
                    history: Bool = false, ended: Bool = false, options: [ConfigOption] = [], modes: [SessionMode] = []) {
            self.providerName = providerName
            self.provider = provider
            self.session = session
            self.restarting = restarting
            self.status = status
            self.history = history
            self.ended = ended
            self.options = options
            self.modes = modes
        }

        /// The web's `_status()`.
        var statusWord: String { status.isEmpty ? (session ? "starting" : "new") : status }
        var live: Bool { session && !restarting }
        var busy: Bool { live && ["running", "waiting_permission", "cancelling"].contains(statusWord) }
        var name: String { providerName.isEmpty ? "the agent" : providerName }
    }

    /// The words the tab says of its own (its /clear, its confirmation).
    public enum Say {
        public static let turnRuns = "a turn is running: /stop it first"
        public static let notYet = "the session has not started"
        public static func clearing(_ name: String) -> String { "Starting a new \(name) session; this one is ended and kept in History." }
        public static let cantClear = "A new session can’t be started from here: start one with + in the window."
        /// The confirmation of a mode that stops the agent asking (chat kit's modeConfirm; the dialog's words).
        public static func modeConfirm(_ name: String, _ mode: String) -> String {
            "Switch \(name) to \(mode)? It stops asking before it edits files or runs commands in this conversation."
        }
        public static let confirmTitle = "Let the agent stop asking?"
        public static let confirmAllow = "Allow it"
        public static func notChanged(_ what: String) -> String { "The \(what) was not changed." }
    }

    /// The commands the tab offers now — each with why it can't run now ("" it can).
    public static func offer(_ f: Facts) -> [XbinCommands.Offer] {
        if f.history || f.ended { return [] }
        let notYet = f.live ? "" : Say.notYet
        func has(_ k: String) -> String {
            if !notYet.isEmpty { return notYet }
            if picker(k, options: f.options, modes: f.modes) != nil { return "" }
            return "\(f.name) offers no \(k == "effort" ? "effort setting" : k == "mode" ? "modes" : "model choice")"
        }
        return [
            .init(name: "compact", disabled: XbinCommands.Say.noCompact(f.name)),
            .init(name: "clear", disabled: !f.session ? notYet : f.busy ? Say.turnRuns : ""),
            .init(name: "stop", disabled: f.busy ? "" : XbinCommands.Say.nothingRuns),
            .init(name: "model", disabled: has("model")),
            .init(name: "mode", disabled: has("mode")),
            .init(name: "effort", disabled: has("effort")),
            .init(name: "help"),
        ]
    }

    /// The picker a command opens: the option's id ("mode" for the modes)
    /// and its choices.
    public struct Picker: Sendable, Hashable {
        public var id: String
        public var choices: [XbinCommands.Choice]
    }

    /// The picker `kind` (model, mode, effort) opens, or nil: the agent
    /// offers none. A mode is a config option of category mode, else its
    /// modes (session/set_mode), as the pickers show it.
    public static func picker(_ kind: String, options: [ConfigOption], modes: [SessionMode]) -> Picker? {
        let opts = options.filter { $0.type == "select" && !$0.values.isEmpty }
        func of(_ o: ConfigOption?) -> Picker? {
            o.map { Picker(id: $0.id, choices: $0.values.map { .init(value: $0.value, name: $0.name.isEmpty ? $0.value : $0.name) }) }
        }
        switch kind {
        case "model": return of(opts.first { $0.category == "model" || $0.id == "model" })
        case "effort":
            return of(opts.first { o in
                o.category == "thought_level" || ["effort", "reasoning", "thought"].contains { "\(o.id) \(o.name)".lowercased().contains($0) }
            })
        default:
            if let mo = opts.first(where: { $0.category == "mode" || $0.id == "mode" || $0.name.lowercased() == "mode" }) { return of(mo) }
            return modes.isEmpty ? nil : Picker(id: "mode", choices: modes.map { .init(value: $0.id, name: $0.name.isEmpty ? $0.id : $0.name, explicit: $0.explicit) })
        }
    }

    /// What running xbin's command comes to — the screen does it.
    public enum Outcome: Sendable, Hashable {
        /// A new session of `provider` in this one's place; this one ends (its transcript in History). Say `say` (ok).
        case clear(provider: String, say: String)
        /// Stop: say `say`, take back what waits, then cancel the turn.
        case stop(say: String)
        /// Open the picker `id` and say `say`.
        case openPicker(id: String, say: String)
        /// The name picked no one choice: open the picker `id` and say `say` (bad).
        case refused(openPicker: String, say: String)
        /// Set option `id` to `value` (`name` its words) — once `confirm`, when there is one, was answered yes.
        case set(id: String, value: String, what: String, name: String, confirm: String?)
        /// Nothing to do (a command the tab doesn't run).
        case nothing
    }

    /// What `/name args` comes to on a tab with these facts (the web's runXbin).
    public static func decide(_ name: String, args: String, facts f: Facts) -> Outcome {
        switch name {
        case "clear":
            return .clear(provider: f.provider, say: Say.clearing(f.name))
        case "stop":
            return .stop(say: XbinCommands.Say.stopping)
        case "model", "mode", "effort":
            guard let p = picker(name, options: f.options, modes: f.modes) else { return .nothing }
            if args.isEmpty { return .openPicker(id: p.id, say: XbinCommands.Say.pickerOpen(name)) }
            switch XbinCommands.pick(p.choices, name: args) {
            case .pick(let c):
                return .set(id: p.id, value: c.value, what: name, name: c.name, confirm: c.explicit ? Say.modeConfirm(f.name, c.name) : nil)
            case .many(let cs):
                return .refused(openPicker: p.id, say: XbinCommands.Say.several(name, args, cs.map(\.name)))
            case .none:
                return .refused(openPicker: p.id, say: XbinCommands.Say.noSuch(name, args))
            }
        default:
            return .nothing
        }
    }

    /// What a command came to — a line over the composer, in a tone — and
    /// the session whose start it announces (/clear's line, once that
    /// session exists). The line must not contradict the screen: /clear's
    /// "Starting a new … session" is news only while the session it
    /// started lives. When that one ends — its coding agent died before it
    /// answered (D315) — the ended line, with xbind's why, is the news and
    /// this line goes. A /clear whose start was refused says so in the bad
    /// tone, bound to no session: that stays on the old session, ended.
    /// (The web has no such line to drop: its window closes the old tab and
    /// the new one is the answer.)
    public struct Said: Sendable, Hashable {
        public enum Tone: Sendable, Hashable { case info, ok, bad }
        public var text: String
        public var tone: Tone
        /// The session whose start this line announces (/clear's).
        public var starts: String?

        public init(text: String, tone: Tone, starts: String? = nil) {
            self.text = text
            self.tone = tone
            self.starts = starts
        }

        /// The line once /clear's new session `id` exists: bound to it while
        /// it is still /clear's own line (`words`, ok) — one the person
        /// dismissed, or another command's said since, is left as it is.
        public static func started(_ said: Said?, _ id: String, clearing words: String) -> Said? {
            guard var s = said, s.text == words, s.tone == .ok, s.starts == nil else { return said }
            s.starts = id
            return s
        }

        /// The line once session `id` is seen ended: gone when it announced
        /// that session's start; any other line stays.
        public static func after(_ said: Said?, ended id: String) -> Said? {
            said?.starts == id ? nil : said
        }
    }
}
