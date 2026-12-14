import Foundation

// xbin's own slash commands (D316) — the port of web/chat/commands.js
// (/vendor/chat/commands.js, kit revision 6): one table of names, words and
// arguments, and the pure rules every surface runs them by. Each command is
// a shortcut to an action the surface already has (its Stop, its new
// session, its pickers); the surface runs it, and nothing of it is sent to
// a model.
//
// A surface offers the commands it has (`Offer`: a name and, when it can't
// run one now, why), and the rules here say what the menu lists
// (`menu`), what sending a draft does (`parse`, the web's commandOf), who
// runs a name (`runner`), which choice a name picks (`pick`, pickName) and
// what /help lists (`help`). The coding agent's own command of the same
// name wins for what is done to its own context (its /compact, its
// /clear); a control of the surface itself stays xbin's (`over`).
//
// Held to the web's output by ParityTests (js-parity.json's `commands`
// section, native/tools/agent-parity.mjs); SlashCompletion (Slash.swift) is
// the agent's own completion, unchanged.

public enum XbinCommands {
    /// What may follow a command's name: nothing, or one word naming a choice.
    public enum Args: String, Sendable, Hashable { case none, name }

    /// Whether xbin's command runs although the agent advertises the name:
    /// never, always (/stop, /help), or while the surface can run it — a
    /// picker the session has (/model, /mode, /effort).
    public enum Over: String, Sendable, Hashable {
        case never = ""
        case always
        case able
    }

    /// One command of the table.
    public struct Spec: Sendable, Hashable {
        public let name: String
        /// Other names it answers to (never a menu row of their own).
        public let aliases: [String]
        public let args: Args
        /// What to type after the name ("model"), "" for nothing.
        public let hint: String
        public let over: Over
        /// One line of words; `{thing}` is what the surface calls a conversation.
        public let description: String
    }

    /// The commands, in the menu's order (the web's COMMANDS).
    public static let table: [Spec] = [
        Spec(name: "compact", aliases: [], args: .none, hint: "", over: .never,
             description: "Summarise earlier turns now and keep working in this {thing}"),
        Spec(name: "clear", aliases: ["new"], args: .none, hint: "", over: .never,
             description: "Start over in a new {thing} with the same settings; this one is kept"),
        Spec(name: "stop", aliases: [], args: .none, hint: "", over: .always, description: "Stop the running turn"),
        Spec(name: "model", aliases: [], args: .name, hint: "model", over: .able,
             description: "Open the model picker, or switch to the model you name"),
        Spec(name: "mode", aliases: [], args: .name, hint: "mode", over: .able,
             description: "Open the mode picker, or switch to the mode you name"),
        Spec(name: "effort", aliases: [], args: .name, hint: "level", over: .able,
             description: "Open the reasoning effort picker, or pick the level you name"),
        Spec(name: "retry", aliases: ["resume"], args: .none, hint: "", over: .never,
             description: "Drive this {thing} again after it stopped or failed"),
        Spec(name: "learn", aliases: [], args: .none, hint: "", over: .never, description: "Distil this {thing} into a reusable skill"),
        Spec(name: "help", aliases: [], args: .none, hint: "", over: .always, description: "List the commands you can use here"),
    ]

    /// The words the surfaces say when they run a command, the same everywhere (the web's SAY).
    public enum Say {
        public static let compacting = "Compacting earlier turns…"
        public static let compactQueued = "Earlier turns are summarised when the running turn ends."
        public static let stopping = "Stopping the running turn…"
        public static let nothingRuns = "nothing is running"
        public static let files = "A command takes no files: send the files as a message, or remove them first."
        public static func noCompact(_ name: String) -> String { "\(name.isEmpty ? "the coding agent" : name) has no /compact" }
        public static func pickerOpen(_ what: String) -> String { "The \(what) picker is open." }
        public static func noSuch(_ what: String, _ name: String) -> String { "No \(what) is called ‘\(name)’: pick one in the \(what) picker." }
        public static func several(_ what: String, _ name: String, _ list: [String]) -> String {
            "‘\(name)’ could be \(list.prefix(4).joined(separator: ", "))\(list.count > 4 ? " and more" : ""): pick one in the \(what) picker."
        }
        public static func picked(_ what: String, _ name: String) -> String { "\(what.prefix(1).uppercased())\(what.dropFirst()) set to \(name)." }
        public static let offline = "No connection: the command did not run."
        public static let escape = "A message that starts with // or a space is sent as it is."
        public static let title = "Commands here"
    }

    /// A command a surface offers: `disabled` says why it can't run now
    /// ("" it can); a description or hint of its own replaces the table's.
    public struct Offer: Sendable, Hashable {
        public var name: String
        public var disabled: String
        public var description: String
        public var hint: String

        public init(name: String, disabled: String = "", description: String = "", hint: String = "") {
            self.name = name
            self.disabled = disabled
            self.description = description
            self.hint = hint
        }
    }

    /// One row of the slash menu: xbin's (`xbin`), or the agent's own.
    public struct Row: Sendable, Hashable, Identifiable {
        public var name: String
        public var description: String
        public var hint: String
        public var xbin: Bool
        /// Why it can't run now ("" it can; the agent's rows: always "").
        public var disabled: String
        public var aliases: [String]
        public var id: String { name }

        public init(name: String, description: String, hint: String, xbin: Bool, disabled: String, aliases: [String]) {
            self.name = name
            self.description = description
            self.hint = hint
            self.xbin = xbin
            self.disabled = disabled
            self.aliases = aliases
        }
    }

    /// What sending a draft does when it is a command (the web's commandOf; nil there: a message).
    public enum Parsed: Sendable, Hashable {
        /// The coding agent's own command: sent to it as text, as before.
        case agent(name: String, args: String)
        /// xbin's: the surface runs it (or says `disabled`) and sends nothing.
        case xbin(name: String, alias: String, args: String, disabled: String)
    }

    /// Who runs a name here.
    public enum Runner: String, Sendable, Hashable {
        case agent, xbin
        case none = ""
    }

    /// A choice a name may pick (a model, a mode, an effort level).
    public struct Choice: Sendable, Hashable {
        public var value: String
        public var name: String
        /// A mode that stops the agent asking: confirmed before it is set.
        public var explicit: Bool

        public init(value: String, name: String, explicit: Bool = false) {
            self.value = value
            self.name = name
            self.explicit = explicit
        }
    }

    /// What a typed name picks.
    public enum Pick: Sendable, Hashable {
        case pick(Choice)
        case many([Choice])
        case none
    }

    /// What /help lists, drawn locally.
    public struct Help: Sendable, Hashable {
        public struct Line: Sendable, Hashable {
            public var name: String
            public var also: [String]
            /// "xbin", or the agent's name.
            public var by: String
            public var text: String
            public var disabled: String
        }

        public var title: String
        public var rows: [Line]
        /// Where the agent's commands go ("" when it advertises none).
        public var others: String
        public var escape: String
    }

    // MARK: the rules

    /// The command a name or an alias names (a leading "/" and case aside), or nil.
    public static func spec(_ name: String) -> Spec? {
        let n = clean(name).lowercased()
        return table.first { $0.name == n || $0.aliases.contains(n) }
    }

    /// Who runs a command name here — the agent (its own: sent as text),
    /// xbin (the surface runs it — also where the agent advertises the
    /// name and the command is the surface's own control, `over`), or
    /// neither (it is no command here).
    public static func runner(_ name: String, offer: [Offer], agent: [SlashCommand]) -> Runner {
        let n = clean(name).lowercased()
        if n.isEmpty { return .none }
        let c = spec(n)
        let x = c.flatMap { offerMap(offer)[$0.name] }
        // (an alias the agent advertises is always its own: `over` is about a command's own name)
        if agentNames(agent).contains(n) {
            if let c, n == c.name, xbinOver(c, x) { return .xbin }
            return .agent
        }
        return x != nil ? .xbin : .none
    }

    /// The slash menu's commands, one row per name: xbin's offered ones in
    /// the table's order, each replaced by the agent's own row where it
    /// advertises that name — unless the command is the surface's own
    /// control (`over`) —; then the agent's others, in its order. An alias
    /// the agent advertises is its row (xbin's command keeps its name).
    /// `thing` is what the surface calls a conversation.
    public static func menu(offer: [Offer], agent: [SlashCommand], thing: String = "conversation") -> [Row] {
        let thing = thing.isEmpty ? "conversation" : thing
        let offered = offerMap(offer)
        let ag = agent.filter { !$0.name.isEmpty }.map {
            Row(name: clean($0.name), description: $0.description, hint: $0.hint, xbin: false, disabled: "", aliases: [])
        }
        // by lower-cased name, the last of a name winning (a Map's set)
        var own: [String: Int] = [:]
        for (i, r) in ag.enumerated() { own[r.name.lowercased()] = i }
        var out: [Row] = []
        var used = Set<Int>()
        for c in table {
            guard let x = offered[c.name] else { continue }
            let mine = own[c.name]
            if let mine, !xbinOver(c, x) {
                out.append(ag[mine])
                used.insert(mine)
                continue
            }
            if let mine { used.insert(mine) } // the surface's own control takes the name: the agent's row is not listed twice
            let words = (x.description.isEmpty ? c.description : x.description).replacingOccurrences(of: "{thing}", with: thing)
            out.append(Row(name: c.name, description: words, hint: x.hint.isEmpty ? c.hint : x.hint, xbin: true,
                           disabled: x.disabled, aliases: c.aliases.filter { own[$0] == nil }))
        }
        for (i, r) in ag.enumerated() where !used.contains(i) { out.append(r) }
        return out
    }

    /// What sending `draft` does: nil — a message, sent as typed (as ever);
    /// `.agent` — the coding agent's own command, sent to it as text; or
    /// `.xbin` — the surface runs it (`disabled`: says why instead) and
    /// sends nothing. Only an exact command is one: the draft starts with
    /// "/" and a name — no space before it, not "//" —, trailing blanks
    /// aside it is one line, and what follows the name fits the command.
    public static func parse(_ draft: String, offer: [Offer], agent: [SlashCommand]) -> Parsed? {
        let u = Array(draft.utf16)
        guard u.first == 0x2F, u.count < 2 || u[1] != 0x2F else { return nil }
        let line = trimEnd(Array(draft.unicodeScalars))
        if line.contains(where: { $0 == "\r" || $0 == "\n" }) { return nil }
        var i = 1
        while i < line.count, Slash.isName(line[i]) { i += 1 }
        guard i > 1 else { return nil }
        let name = String(String.UnicodeScalarView(line[1..<i]))
        var rest = Array(line[i...])
        if !rest.isEmpty {
            // "[ \t]+(.*)$": blanks, then the rest of the line — which JavaScript's "." reads up to a line separator
            guard rest[0] == " " || rest[0] == "\t" else { return nil }
            if rest.contains(where: { $0 == "\u{2028}" || $0 == "\u{2029}" }) { return nil }
            rest = trim(rest)
        }
        let args = String(String.UnicodeScalarView(rest))
        switch runner(name, offer: offer, agent: agent) {
        case .agent: return .agent(name: name, args: args)
        case .none: return nil
        case .xbin: break
        }
        guard let c = spec(name), let x = offerMap(offer)[c.name] else { return nil }
        if c.args == .none, !args.isEmpty { return nil }
        // one word: 1–80 UTF-16 units, none of them blank (`/model which one is best?` is a question for the model)
        if c.args == .name, !args.isEmpty, args.utf16.count > 80 || rest.contains(where: isSpace) { return nil }
        let lower = name.lowercased()
        return .xbin(name: c.name, alias: lower == c.name ? "" : lower, args: args, disabled: x.disabled)
    }

    /// The xbin row a draft names in full while it is being typed
    /// ("/clear", "/model ", "/model gpt") — for the line that says what
    /// Send will do — or nil.
    public static func typed(menu: [Row], draft: String) -> Row? {
        var s = Array(draft.unicodeScalars)
        guard s.first == "/" else { return nil }
        var i = 1
        while i < s.count, Slash.isName(s[i]) { i += 1 }
        guard i > 1 else { return nil }
        let name = String(String.UnicodeScalarView(s[1..<i]))
        // "(?:[ \t]+(\S*))?[ \t]*$"
        while let last = s.last, s.count > i, last == " " || last == "\t" { s.removeLast() }
        var word: [Unicode.Scalar] = []
        if s.count > i {
            guard s[i] == " " || s[i] == "\t" else { return nil }
            var j = i
            while j < s.count, s[j] == " " || s[j] == "\t" { j += 1 }
            word = Array(s[j...])
            if word.contains(where: isSpace) { return nil }
        }
        guard let c = spec(name), let row = menu.first(where: { $0.xbin && $0.name == c.name }) else { return nil }
        if c.args == .none, !word.isEmpty { return nil }
        return row
    }

    /// The menu for a draft being typed ("/" and a name so far): rows whose
    /// names start with what is typed first, then names or descriptions
    /// containing it; at most `max` (the composer's 12 with xbin's rows in
    /// it). [] while the draft is no command being typed.
    public static func slashMenu(_ menu: [Row], draft: String, max: Int = 12) -> [Row] {
        guard let q = SlashCompletion.query(draft) else { return [] }
        let list = menu.filter { !$0.name.isEmpty }
        let pre = list.indices.filter { list[$0].name.lowercased().utf16.starts(with: q.utf16) }
        let preSet = Set(pre)
        let sub = q.isEmpty ? [] : list.indices.filter {
            !preSet.contains($0) && (includes(list[$0].name.lowercased(), q) || includes(list[$0].description.lowercased(), q))
        }
        return Array((pre + sub).prefix(max).map { list[$0] })
    }

    /// The choice a typed name picks: exactly one (its value or its name,
    /// case, blanks, "-" and "_" aside; else the one whose value or name
    /// contains it), several, or none.
    public static func pick(_ choices: [Choice], name: String) -> Pick {
        let n = norm(name)
        if n.isEmpty { return .none }
        let exact = uniq(choices.filter { norm($0.value) == n || norm($0.name) == n })
        if exact.count == 1 { return .pick(exact[0]) }
        if exact.count > 1 { return .many(exact) }
        let part = uniq(choices.filter { includes(norm($0.value), n) || includes(norm($0.name), n) })
        return part.count == 1 ? .pick(part[0]) : part.isEmpty ? .none : .many(part)
    }

    /// What /help lists: one row per command — xbin's say they are xbin's,
    /// the agent's are its own (`agentName`) —, a disabled one with why it
    /// can't run now; `others` says where the agent's go.
    public static func help(menu: [Row], agentName: String = "") -> Help {
        let who = agentName.isEmpty ? "the agent" : agentName
        let rows = menu.filter { !$0.name.isEmpty }.map {
            Help.Line(name: $0.name, also: $0.aliases, by: $0.xbin ? "xbin" : who, text: $0.description, disabled: $0.disabled)
        }
        let others = rows.contains { $0.by != "xbin" } ? "The commands without the xbin chip are \(who)’s own: they go to it as a message." : ""
        return Help(title: Say.title, rows: rows, others: others, escape: Say.escape)
    }

    /// /help as plain lines (a log, an accessibility summary).
    public static func helpText(_ h: Help) -> String {
        ([h.title] + h.rows.map { r in
            "/\(r.name)\(r.also.isEmpty ? "" : " (or /\(r.also.joined(separator: ", /")))"): \(r.text)"
                + (r.disabled.isEmpty ? "" : " (not now: \(r.disabled))") + (r.by == "xbin" ? "" : " (\(r.by))")
        } + [h.escape]).joined(separator: "\n")
    }

    // MARK: helpers

    // xbin's command c, offered as x, runs although the agent advertises the name
    static func xbinOver(_ c: Spec, _ x: Offer?) -> Bool {
        guard let x else { return false }
        return c.over == .always || (c.over == .able && x.disabled.isEmpty)
    }

    // a name without its one leading "/"
    static func clean(_ name: String) -> String { name.hasPrefix("/") ? String(name.dropFirst()) : name }

    // what a surface offers, by command name: the first offer of a name kept, unknown names dropped
    static func offerMap(_ offer: [Offer]) -> [String: Offer] {
        var m: [String: Offer] = [:]
        for o in offer {
            if let c = spec(o.name), m[c.name] == nil { m[c.name] = o }
        }
        return m
    }

    // the agent's advertised names, as typed ("/" dropped), lower-cased for the clash rule
    static func agentNames(_ agent: [SlashCommand]) -> Set<String> {
        Set(agent.filter { !$0.name.isEmpty }.map { clean($0.name).lowercased() })
    }

    /// JavaScript's whitespace (`\s`, what `trim` removes): its spaces and line terminators.
    static func isSpace(_ s: Unicode.Scalar) -> Bool {
        switch s.value {
        case 0x09...0x0D, 0x20, 0xA0, 0x1680, 0x2000...0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF: return true
        default: return false
        }
    }

    static func trimEnd(_ s: [Unicode.Scalar]) -> [Unicode.Scalar] {
        var e = s.count
        while e > 0, isSpace(s[e - 1]) { e -= 1 }
        return Array(s[..<e])
    }

    static func trim(_ s: [Unicode.Scalar]) -> [Unicode.Scalar] {
        let t = trimEnd(s)
        var b = 0
        while b < t.count, isSpace(t[b]) { b += 1 }
        return Array(t[b...])
    }

    // a name as it is compared: lower-cased, blanks, "-" and "_" left out
    static func norm(_ s: String) -> String {
        String(String.UnicodeScalarView(s.lowercased().unicodeScalars.filter { !isSpace($0) && $0 != "-" && $0 != "_" }))
    }

    // JavaScript's includes: code units, in order
    static func includes(_ hay: String, _ needle: String) -> Bool {
        let h = Array(hay.utf16), n = Array(needle.utf16)
        if n.isEmpty { return true }
        guard n.count <= h.count else { return false }
        for i in 0...(h.count - n.count) where Array(h[i..<(i + n.count)]) == n { return true }
        return false
    }

    // one choice per value: the first one's place, the last one's words (a Map's set)
    static func uniq(_ xs: [Choice]) -> [Choice] {
        var order: [String] = []
        var by: [String: Choice] = [:]
        for c in xs {
            if by[c.value] == nil { order.append(c.value) }
            by[c.value] = c
        }
        return order.map { by[$0]! }
    }

    private enum Slash {
        static func isName(_ s: Unicode.Scalar) -> Bool { SlashCompletion.isNameScalar(s) }
    }

    // MARK: the composer's part

    /// What the composer does with an exact xbin command (the web
    /// composer's `_command`): files staged refuse it — the files and the
    /// text stay —; a disabled one is said and its text stays in the box;
    /// /help is drawn here; anything else empties the box and goes to the
    /// surface's handler.
    public enum Step: Sendable, Hashable {
        /// Said in the bad tone; the draft and the files stay.
        case refuseFiles(String)
        /// Why it can't run now ("/stop: nothing is running"); the draft stays.
        case disabled(String)
        /// The draft is emptied and /help is drawn locally.
        case help
        /// The draft is emptied and the surface runs it.
        case run(name: String, alias: String, args: String)
    }

    /// The composer's step for xbin's command `name` (as `parse` gave it).
    public static func step(name: String, alias: String, args: String, disabled: String, filesStaged: Bool) -> Step {
        if filesStaged { return .refuseFiles(Say.files) }
        if !disabled.isEmpty { return .disabled("/\(name): \(disabled)") }
        if name == "help" { return .help }
        return .run(name: name, alias: alias, args: args)
    }
}
