import Foundation

/// The permission requests of one session that wait at once, as ONE
/// approval (D372) — a port of web/chat/permgroup.js (chat kit 10), held
/// to hack/chat-permgroup.test.mjs's cases by PermGroupTests: which go in
/// it, what each line says, what starts ticked, what one tap answers, the
/// standing choices it offers, and when each control may answer.
///
/// A permission gate with the misclick guard (`armMs`):
///   - a line is ARMED once it has been on screen `armMs` — and the
///     person's attention has been on the screen that long (`settledAt`);
///     one that joined once the group had been on screen `armMs` — when
///     its first lines could be answered — is `late` (the tail of the
///     burst the group came with, drawn a frame later, is not);
///   - Allow answers exactly the lines ticked and armed when it is tapped,
///     each with its plain allow_once — never an "always", never an option
///     that raises the mode; it waits again whenever what it would allow
///     changes, so a tap already on its way never takes a line that just
///     arrived; a line left unticked keeps waiting;
///   - Deny answers only armed lines: nothing the person has not seen;
///   - an "Always allow ‹what›" is the agent's own allow_always of the
///     first line it covers (xbind's rule then answers the others it
///     covers), armed like Allow.
public enum PermGroup {
    /// How long a control that allows something answers nothing after it appears (ms).
    public static let armMs: Double = 600

    /// ask.js PERM_VERB: a request's kind in a single approval's words.
    public static let verbs: [String: String] = [
        "execute": "run a command", "edit": "edit a file", "delete": "delete a file", "move": "move a file", "read": "read a file",
        "search": "search", "fetch": "fetch a page", "think": "start a subagent", "switch_mode": "switch mode", "other": "use a tool",
    ]

    /// What one line is answered with: an option id, or a bare decision where the agent sent no options.
    public enum Answer: Sendable, Hashable {
        case option(String)
        case decision(String)
        public var wire: PermissionAnswer {
            switch self {
            case .option(let id): return .option(id)
            case .decision(let d): return .decision(PermissionOptionKind(rawValue: d))
            }
        }
    }

    /// A scoped rule xbind would remember for a request (nil: none can be).
    public static func rule(_ r: PermissionRequest) -> PermissionRule? {
        guard let x = r.rule, x.scoped, !(x.kind.isEmpty && x.title.isEmpty) else { return nil }
        return x
    }

    static func isPlan(_ r: PermissionRequest) -> Bool { PermissionRules.isPlanApproval(r) || r.toolCall.kind == "switch_mode" }

    /// What Allow answers `r` with: its plain allow_once, a bare allow_once without options; nil when it has none a group may send.
    public static func allowAnswer(_ r: PermissionRequest) -> Answer? {
        let os = r.options.filter { !$0.optionId.isEmpty }
        if os.isEmpty { return .decision("allow_once") }
        return os.first { $0.kind.rawValue == "allow_once" && !$0.explicit }.map { .option($0.optionId) }
    }

    /// What a line's Deny answers: its reject_once, else any rejection; a bare reject_once without options.
    public static func denyAnswer(_ r: PermissionRequest) -> Answer? {
        let os = r.options.filter { !$0.optionId.isEmpty }
        if os.isEmpty { return .decision("reject_once") }
        let o = os.first { $0.kind.rawValue == "reject_once" } ?? os.first { $0.kind.rawValue.hasPrefix("reject") }
        return o.map { .option($0.optionId) }
    }

    /// `r`'s "always" a group may offer: its allow_always that raises nothing, where xbind scopes it to a rule.
    public static func alwaysOf(_ r: PermissionRequest) -> (optionId: String, name: String)? {
        guard rule(r) != nil, !isPlan(r) else { return nil }
        guard let o = r.options.first(where: { !$0.optionId.isEmpty && $0.kind.rawValue == "allow_always" && !$0.explicit }) else { return nil }
        return (o.optionId, o.name.isEmpty ? "Always allow" : o.name)
    }

    /// A waiting request that may be a line: no plan approval or mode switch, an allow the group may send.
    public static func groupable(_ r: PermissionRequest) -> Bool { !isPlan(r) && allowAnswer(r) != nil }

    /// Why a line starts unticked: the agent marks it to refuse by default (its description, else words that say so).
    public static func caution(_ r: PermissionRequest) -> String {
        guard r.meta?.defaultToNo == true else { return "" }
        let d = (r.meta?.description ?? "").trimmingCharacters(in: .whitespacesAndNewlines)
        return d.isEmpty ? "The agent marks this request as one to refuse unless you are sure." : d
    }

    /// The session's waiting requests (oldest first) → the lines one approval holds — when two or more may
    /// be grouped, else none — and the ones drawn as cards of their own.
    public static func group(_ waiting: [PermissionRequest]) -> (lines: [PermissionRequest], out: [PermissionRequest]) {
        let lines = waiting.filter(groupable)
        if lines.count < 2 { return ([], waiting) }
        let ids = Set(lines.map(\.pid))
        return (lines, waiting.filter { !ids.contains($0.pid) })
    }

    /// A line in a single approval's words: {verb, what} — the request's own title, else its call's.
    public static func lineWords(_ r: PermissionRequest) -> (verb: String, what: String) {
        let t = r.toolCall
        let command = ToolReading.command(rawInput: t.rawInput, kind: nil, title: "")
        let what = [r.meta?.title ?? "", t.title, command, t.name].first { !$0.isEmpty } ?? ""
        return (verbs[t.kind] ?? verbs["other"]!, what.trimmingCharacters(in: .whitespacesAndNewlines))
    }

    /// What an "always" covers, in words: "‘npm test’", "every request to run a command".
    public static func ruleWords(kind: String, title: String) -> String {
        if !title.isEmpty { return "‘\(title)’" }
        // a rule of a whole kind, without a title (permgroup.js RULE_EVERY: xbind's RuleFor, file changes only)
        if let every = ["edit": "every edit", "delete": "every deletion", "move": "every move"][kind] { return every }
        return "every request to \(verbs[kind] ?? (kind.isEmpty ? "call" : verbs["other"]!))"
    }

    /// The group's heading: "Claude Code asks for 10 things in apps/notes".
    public static func heading(_ n: Int, name: String = "the agent", where place: String = "") -> String {
        "\(name) asks for \(n) things" + (place.isEmpty ? "" : " in \(place)")
    }

    /// The group's Deny: "Deny all" (every line, or none armed yet), else "Deny 3" (asks.js).
    public static func denyLabel(_ count: Int, of total: Int) -> String { count == total || count == 0 ? "Deny all" : "Deny \(count)" }

    /// Under the buttons while lines are unticked (asks.js): they stay waiting.
    public static func untickedWords(_ n: Int) -> String {
        n == 1 ? "One unticked request stays waiting: tick it or deny it on its line."
            : "\(n) unticked requests stay waiting: tick them or deny them on their lines."
    }

    /// The Allow button's words: "Allow 10"; "Tick one to allow" with none ticked.
    public static func allowLabel(_ count: Int) -> String { count > 0 ? "Allow \(count)" : "Tick one to allow" }

    /// Who answered a request a rule answered: "your ‘Always allow’ for ‘npm test’" (nil: not a rule's answer).
    public static func settledWords(_ res: PermissionResolved) -> String? {
        guard res.by.isRule, let r = res.rule else { return nil }
        return "your ‘Always allow’ for \(ruleWords(kind: r.kind, title: r.title))"
    }

    // MARK: the group as drawn

    /// What the host keeps for a group between draws (updated by ``state``).
    public struct Memory: Sendable, Equatable {
        public var seen: [String: Double] = [:]
        public var first: Double?
        /// The person's own ticks.
        public var ticks: [String: Bool] = [:]
        /// When the person's attention last came back (the screen shown, the app active).
        public var settledAt: Double = 0
        var allowKey: String?
        var allowAt: Double = 0
        var standing: [String: (pids: String, at: Double)] = [:]
        public init() {}
        public static func == (a: Memory, b: Memory) -> Bool {
            a.seen == b.seen && a.first == b.first && a.ticks == b.ticks && a.settledAt == b.settledAt && a.allowKey == b.allowKey
                && a.allowAt == b.allowAt && a.standing.mapValues { "\($0.pids)@\($0.at)" } == b.standing.mapValues { "\($0.pids)@\($0.at)" }
        }
    }

    public struct Row: Sendable, Equatable, Identifiable {
        public var pid: String
        public var ticked: Bool
        public var armed: Bool
        public var late: Bool
        public var caution: String
        public var verb: String
        public var what: String
        /// The tiles it is about, where the session has several (all of them where nothing says which).
        public var tiles: [String] = []
        public var id: String { pid }
    }

    public struct Standing: Sendable, Equatable, Identifiable {
        public var key: String
        public var words: String
        public var pids: [String]
        /// The line whose allow_always is sent, and that option.
        public var viaPid: String
        public var optionId: String
        public var name: String
        public var armed: Bool
        public var id: String { key }
    }

    public struct View: Sendable, Equatable {
        public var rows: [Row]
        /// The lines Allow answers now (empty until armed).
        public var allowPids: [String]
        public var allowCount: Int
        public var allowArmed: Bool
        /// The lines Deny answers now (the armed ones).
        public var denyPids: [String]
        public var unticked: Int
        public var standing: [Standing]
        /// The next moment something arms (nil: nothing waits).
        public var armsAt: Double?
    }

    /// The group as drawn at `now` (a monotonic ms clock), from what the host
    /// keeps for it. `tiles`: the session's, where it has several.
    public static func state(_ lines: [PermissionRequest], _ st: inout Memory, now: Double, arm: Double = armMs, tiles: [String] = []) -> View {
        if st.first == nil { st.first = now }
        let settled = st.settledAt
        var armsAt: Double?
        func due(_ t: Double) { if t > now, armsAt == nil || t < armsAt! { armsAt = t } }
        var rows: [Row] = []
        for r in lines {
            if st.seen[r.pid] == nil { st.seen[r.pid] = now }
            let seen = st.seen[r.pid]!
            let from = max(seen, settled) + arm
            due(from)
            let c = caution(r)
            let (verb, what) = lineWords(r)
            rows.append(Row(pid: r.pid, ticked: st.ticks[r.pid] ?? c.isEmpty, armed: now >= from, late: seen >= (st.first ?? now) + arm,
                            caution: c, verb: verb, what: what, tiles: TilePlace.asked(r.toolCall, tiles: tiles)))
        }
        let ticked = rows.filter(\.ticked)
        let key = ticked.map(\.pid).joined(separator: ",")
        if key != st.allowKey { st.allowKey = key; st.allowAt = now }
        let allowFrom = max(st.allowAt, settled) + arm
        due(allowFrom)
        let allowArmed = !ticked.isEmpty && now >= allowFrom && ticked.allSatisfy(\.armed)
        // the standing choices: a rule two or more lines share, offered once for them
        var order: [String] = []
        var byRule: [String: [(PermissionRequest, Row)]] = [:]
        for (r, row) in zip(lines, rows) {
            guard let x = rule(r) else { continue }
            let k = "\(x.kind):\(x.title)"
            if byRule[k] == nil { order.append(k) }
            byRule[k, default: []].append((r, row))
        }
        var standing: [Standing] = []
        for k in order {
            let rs = byRule[k]!
            guard rs.count >= 2, let via = rs.first(where: { alwaysOf($0.0) != nil }), let always = alwaysOf(via.0), let x = rule(via.0) else { continue }
            let pids = rs.map(\.1.pid)
            if st.standing[k]?.pids != pids.joined(separator: ",") { st.standing[k] = (pids.joined(separator: ","), now) }
            let from = max(st.standing[k]!.at, settled) + arm
            due(from)
            standing.append(Standing(key: k, words: ruleWords(kind: x.kind, title: x.title), pids: pids, viaPid: via.1.pid,
                                     optionId: always.optionId, name: always.name, armed: now >= from && rs.allSatisfy(\.1.armed)))
        }
        let armed = rows.filter(\.armed)
        return View(rows: rows, allowPids: allowArmed ? ticked.map(\.pid) : [], allowCount: ticked.count, allowArmed: allowArmed,
                    denyPids: armed.map(\.pid), unticked: rows.count - ticked.count, standing: standing, armsAt: armsAt)
    }
}
