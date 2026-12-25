import Foundation

// A workflow in words and numbers: the port of web/chat/workflow-model.js,
// held to it by Fixtures/workflow-views.json (native/tools/agent-parity.mjs;
// WorkflowTests). The card and its screens (App/Agent/AgentFlow*.swift) draw
// what this file says and decide nothing of it.

/// The card's words (the web's `WF`).
public enum WorkflowWords {
    public static let noun = "workflow"
    public static let reusedTitle = "taken from the workflow this one resumes: it did not run again"
    public static let noTitle = "Agents"
    public static let large = "large workflow"
    public static let notStarted = "not started"
    public static let notReached = "not reached"
    public static let result = "result"
    public static let answer = "answer"
    public static let log = "log"
    public static let script = "script"
    public static let args = "arguments"
    public static let noAnswer = "It gave no answer."
    public static let answerElsewhere = "Its answer went to the workflow; it is not kept here."
    public static let fork = "fork"

    public static func state(_ s: Workflow.State) -> String {
        switch s {
        case .running: return "running"
        case .done: return "done"
        case .failed: return "failed"
        case .canceled: return "stopped"
        }
    }

    public static func agent(_ s: WorkflowAgentState) -> String {
        switch s {
        case .queued: return "queued"
        case .running: return "running"
        case .waiting: return "waiting for you"
        case .done: return "done"
        case .failed: return "failed"
        case .canceled: return "stopped"
        case .reused: return "reused"
        }
    }

    /// The word before how long it took: "done in 3:35", "stopped after 21:24".
    public static func after(_ s: Workflow.State) -> String {
        switch s {
        case .running: return ""
        case .done: return "in"
        case .failed, .canceled: return "after"
        }
    }

    public static func allRows(_ n: Int) -> String { "Show all \(n)" }
    public static func moreFailed(_ n: Int) -> String { "\(n) more failed" }
    public static func allLines(_ n: Int) -> String { "Show all \(n) lines" }
    public static let lastLines = "Show the last lines"
}

/// One figure of the card's line, an element of its own.
public struct WorkflowFact: Sendable, Hashable, Identifiable {
    public enum Tone: String, Sendable { case plain = "", warn, bad }
    public var id: String
    public var text: String
    public var tone: Tone
    /// The same in full, for a screen reader.
    public var title: String
}

/// How many of a list of agents are in each state.
public struct WorkflowCounts: Sendable, Hashable {
    public private(set) var total = 0
    private var by: [WorkflowAgentState: Int] = [:]
    public subscript(_ s: WorkflowAgentState) -> Int { by[s] ?? 0 }
    mutating func add(_ s: WorkflowAgentState) {
        total += 1
        by[s, default: 0] += 1
    }

    /// The ones with an answer, a reused one included.
    public var answered: Int { self[.done] + self[.reused] }
}

/// An agent in its place: what its row is remembered by, and how it stands.
public struct WorkflowRow: Sendable, Hashable, Identifiable {
    /// Its run — or, before it has one, its place: phase, position.
    public var id: String
    public var agent: WorkflowAgent
    public var state: WorkflowAgentState
    /// Its phase's title ("" none).
    public var phase: String
}

/// A phase as a card shows it.
public struct WorkflowPhaseFigures: Sendable, Hashable, Identifiable {
    /// None: no agent of it yet; done: all of them are over.
    public enum State: String, Sendable { case none, running, done }
    /// Its place in the view.
    public var id: Int
    public var title: String
    public var detail: String
    public var rows: [WorkflowRow]
    public var counts: WorkflowCounts
    public var state: State
    public var steps: Int
    public var tokens: Int
    /// 0: not yet.
    public var started: Double
    public var ended: Double
    /// "5 of 17", "not started".
    public var count: String
    public var failed: String
    public var waiting: String
    /// The same in full: "Check: 17 agents, 4 running, 1 failed, 5 done, 7 queued".
    public var spoken: String
}

extension Workflow {
    /// A phase of at most this many agents shows each on a row; one of more
    /// shows those worth a row (web `ROWS`).
    public static let rowLimit = 12
    /// …and this many of its failed ones.
    public static let failedLimit = 5

    // MARK: phases

    /// The phases in order. One nobody gave a title is named only where it has agents.
    public var phases: [WorkflowPhaseFigures] {
        declared.enumerated().compactMap { i, p in
            if p.title.isEmpty, p.agents.isEmpty { return nil }
            let rows = p.agents.enumerated().map { k, a in
                WorkflowRow(id: a.run != 0 ? "r\(a.run)" : "p\(i)-\(k)", agent: a, state: state(of: a), phase: p.title)
            }
            var c = WorkflowCounts()
            for r in rows { c.add(r.state) }
            let live = rows.contains { $0.state.isLive }
            let starts = p.agents.map(\.started).filter { $0 > 0 }, ends = p.agents.map(\.ended).filter { $0 > 0 }
            let title = p.title.isEmpty ? WorkflowWords.noTitle : p.title
            let none = isOver ? WorkflowWords.notReached : WorkflowWords.notStarted
            let states = WorkflowAgentState.allCases.filter { c[$0] > 0 }.map { "\(c[$0]) \(WorkflowWords.agent($0))" }
            return WorkflowPhaseFigures(
                id: i, title: title, detail: p.detail, rows: rows, counts: c,
                state: rows.isEmpty ? .none : live ? .running : .done,
                steps: p.agents.reduce(0) { $0 + $1.steps }, tokens: p.agents.reduce(0) { $0 + $1.tokens },
                started: starts.min() ?? 0, ended: live ? 0 : ends.max() ?? 0,
                count: rows.isEmpty ? none : "\(c.answered) of \(c.total)",
                failed: c[.failed] > 0 ? "\(c[.failed]) failed" : "",
                waiting: c[.waiting] > 0 ? WorkflowWords.agent(.waiting) : "",
                spoken: rows.isEmpty ? "\(title): \(none)" : "\(title): \(Self.agents(c.total)), \(states.joined(separator: ", "))")
        }
    }

    // MARK: the whole of it

    struct Totals { var total, done, failed, waiting, running, queued: Int }

    /// The workflow's agents: counted where the view lists them all, else what it says of itself.
    var totals: Totals {
        var c = WorkflowCounts()
        for a in declared.flatMap(\.agents) { c.add(state(of: a)) }
        var t = Totals(total: c.total, done: c.answered, failed: c[.failed], waiting: c[.waiting], running: c[.running], queued: c[.queued])
        if c.total < agents {
            t = Totals(total: agents, done: max(done, t.done), failed: max(failed, t.failed), waiting: t.waiting,
                       running: max(running, t.running), queued: max(queued, t.queued))
        }
        return t
    }

    /// What the card's line says beside its name and its time.
    public var facts: [WorkflowFact] {
        let t = totals
        var out: [WorkflowFact] = []
        if t.waiting > 0 {
            out.append(WorkflowFact(id: "waiting", text: "\(t.waiting) \(WorkflowWords.agent(.waiting))", tone: .warn, title: "an agent of it asks for your permission"))
        }
        if t.total > 0 {
            var said = ["\(t.done) of \(t.total) agents have answered"]
            if !isOver, t.running > 0 { said.append("\(t.running) running") }
            if !isOver, t.queued > 0 { said.append("\(t.queued) queued") }
            out.append(WorkflowFact(id: "done", text: isOver && t.done == t.total ? Self.agents(t.total) : "\(t.done) of \(t.total) agents", tone: .plain,
                                    title: said.joined(separator: ", ")))
        }
        if t.failed > 0 {
            out.append(WorkflowFact(id: "failed", text: "\(t.failed) failed", tone: .bad, title: "the script went on without what they were asked for"))
        }
        if warn > 0, tokens >= warn {
            out.append(WorkflowFact(id: "large", text: WorkflowWords.large, tone: isOver ? .plain : .warn,
                                    title: "\(Self.grouped(tokens)) tokens: past the \(Self.grouped(warn)) set for this warning"))
        }
        let spent = Self.tokenWords(tokens)
        if !spent.isEmpty {
            let near = budget > 0 && Double(tokens) / Double(budget) >= 0.8 && !isOver
            out.append(WorkflowFact(id: "tokens", text: budget > 0 ? "\(spent) of \(Self.tokenWords(budget)) tokens" : "\(spent) tokens", tone: near ? .warn : .plain,
                                    title: budget > 0 ? "\(Self.grouped(tokens)) tokens of the \(Self.grouped(budget)) its agents may spend: past that it starts no more"
                                        : "\(Self.grouped(tokens)) tokens spent by its agents"))
        }
        return out
    }

    /// Every agent at work, in the phases' order.
    public var atWork: [WorkflowRow] { phases.flatMap(\.rows).filter(\.state.isAtWork) }

    static func agents(_ n: Int) -> String { "\(n) agent\(n == 1 ? "" : "s")" }

    // MARK: figures

    /// "840", "12k", "1.2M" ("" for none).
    public static func tokenWords(_ n: Int) -> String {
        func tenths(_ n: Int, _ unit: Double) -> String {
            let t = Int((Double(n) / unit * 10).rounded(.toNearestOrAwayFromZero))
            return t % 10 == 0 ? String(t / 10) : "\(t / 10).\(t % 10)"
        }
        if n <= 0 { return "" }
        if n < 1000 { return String(n) }
        if n < 999_500 { return (n < 9950 ? tenths(n, 1000) : String(Int((Double(n) / 1000).rounded()))) + "k" }
        return (n < 9_950_000 ? tenths(n, 1e6) : String(Int((Double(n) / 1e6).rounded()))) + "M"
    }

    /// "1 step", "9 steps" ("" for none).
    public static func stepWords(_ n: Int) -> String { n > 0 ? "\(n) step\(n == 1 ? "" : "s")" : "" }

    /// A duration as a clock: "0:08", "2:41", "1:02:09".
    public static func clock(_ s: Double) -> String {
        let t = s.isFinite && s > 0 ? Int(min(s, 9e15)) : 0
        func two(_ n: Int) -> String { n < 10 ? "0\(n)" : "\(n)" }
        let h = t / 3600, m = t / 60 % 60
        return h > 0 ? "\(h):\(two(m)):\(two(t % 60))" : "\(m):\(two(t % 60))"
    }

    /// How long something took, or has taken by `now`; nil before it started.
    public static func spent(_ started: Double, _ ended: Double, now: Double) -> Double? {
        started > 0 ? max(0, (ended > 0 ? ended : now) - started) : nil
    }

    static func grouped(_ n: Int) -> String {
        var out: [Character] = []
        for (i, c) in String(n).reversed().enumerated() {
            if i > 0, i % 3 == 0 { out.append(" ") }
            out.append(c)
        }
        return String(out.reversed())
    }

    // MARK: which rows

    /// The rows a phase shows on the card, and what it leaves out.
    public struct Shown: Sendable, Hashable {
        public var rows: [WorkflowRow]
        /// Failed ones past the first few.
        public var moreFailed: Int
        /// Every one not on a row.
        public var hidden: Int
    }

    /// All of a small phase's agents; of a large one's those at work, each
    /// holding the row it had (`lanes`, moved to what they are now), then
    /// the first that failed.
    public static func shown(_ p: WorkflowPhaseFigures, lanes: inout [String]) -> Shown {
        guard p.rows.count > rowLimit else { return Shown(rows: p.rows, moreFailed: 0, hidden: 0) }
        let by = Dictionary(p.rows.map { ($0.id, $0) }, uniquingKeysWith: { a, _ in a })
        lanes = Self.lanes(lanes, p.rows.filter(\.state.isAtWork).map(\.id))
        let failed = p.rows.filter { $0.state == .failed }
        let rows = lanes.compactMap { by[$0] } + failed.prefix(failedLimit)
        return Shown(rows: rows, moreFailed: max(0, failed.count - failedLimit), hidden: p.rows.count - rows.count)
    }

    /// Rows that hold still: an agent keeps the row it had, a new one takes
    /// the first that came free, and only a row nobody takes closes.
    static func lanes(_ prev: [String], _ live: [String]) -> [String] {
        let now = Set(live)
        var out: [String?] = prev.map { now.contains($0) ? $0 : nil }
        let held = Set(out.compactMap(\.self))
        for k in live where !held.contains(k) {
            if let free = out.firstIndex(of: nil) { out[free] = k } else { out.append(k) }
        }
        return out.compactMap(\.self)
    }

    // MARK: its script, its result

    /// The name in a script's `export const meta = {name: '…'}` ("" none):
    /// what its call is headed with before the workflow says its own.
    public static func scriptName(_ script: String) -> String {
        guard let at = try? RX.scriptMeta.firstMatch(in: script) else { return "" }
        guard let m = try? RX.scriptName.firstMatch(in: script[at.range.lowerBound...].prefix(4000)), let s = group(m, 2) else { return "" }
        var out = "", escaped = false
        for c in s {
            if c == "\\", !escaped { escaped = true; continue }
            out.append(c)
            escaped = false
        }
        return trim(out)
    }

    /// What it came to: the result as the view says it, its JSON where it is
    /// an object or a list, and its first words for the folded card; nil
    /// while there is none.
    public struct Result: Sendable, Hashable {
        public var text: String
        public var value: JSONValue?
        public var gist: String
    }

    public var outcome: Result? {
        let text = Self.unquoted(trim(result))
        if text.isEmpty || text == "null" || text == "undefined" { return nil }
        let value = Self.json(text)
        return Result(text: text, value: value, gist: Self.gist(value ?? .string(text)))
    }

    /// A text the engine kept as the JSON string it is ("\"It holds.\""), cut at its limit or not: its words.
    static func unquoted(_ s: String) -> String {
        guard s.hasPrefix("\"") else { return s }
        let cut = s.replacing(RX.cutEscape, with: "")
        for t in [s, s + "\"", cut + "\""] {
            if case .string(let x)? = try? JSONValue.parse(t) { return x }
        }
        return s
    }

    /// The object or list a text is, else nil (a result cut at its limit is text).
    public static func json(_ text: String) -> JSONValue? {
        let s = trim(text)
        guard s.hasPrefix("{") || s.hasPrefix("[") else { return nil }
        return try? JSONValue.parse(s)
    }

    /// Its arguments to read: laid out where they are JSON, else as they are ("" none).
    public static func argsText(_ args: JSONValue?) -> String {
        guard let args, !args.isNull else { return "" }
        if case .string(let s) = args { return json(s)?.prettyString() ?? s }
        return args.object != nil || args.array != nil ? args.prettyString() : args.text ?? ""
    }

    // MARK: a value in one line

    static let gistLimit = 220

    /// A value or a text in one line: a list's length, an object's members, a text's first words.
    public static func gist(_ x: JSONValue) -> String {
        switch x {
        case .string(let s):
            return cut(plain(s), gistLimit)
        case .array(let a):
            if a.isEmpty { return "an empty list" }
            let all = a.compactMap(\.string)
            let first = all.count == a.count ? all.map(plain).joined(separator: ", ") : ""
            return cut("\(a.count) item\(a.count == 1 ? "" : "s")\(first.isEmpty ? "" : ": \(first)")", gistLimit)
        case .object(let o):
            func say(_ y: JSONValue) -> String {
                if let a = y.array { return String(a.count) }
                if let o = y.object { return "\(o.count) fields" }
                return cut(plain(y.text ?? ""), 120)
            }
            return cut(o.entries.filter { !$0.value.isNull && $0.value != .string("") }.map { "\($0.key): \(say($0.value))" }.joined(separator: ", "), gistLimit)
        default:
            return cut(x.text ?? "", gistLimit)
        }
    }

    /// Cut as JavaScript counts (UTF-16), never inside a character.
    private static func cut(_ s: String, _ n: Int) -> String {
        guard s.utf16.count > n else { return s }
        var end = s.utf16.index(s.startIndex, offsetBy: n - 1)
        while end > s.startIndex, end.samePosition(in: s) == nil { end = s.utf16.index(before: end) }
        var t = s[..<end]
        while let c = t.last, c.isWhitespace { t = t.dropLast() }
        return t + "…"
    }

    private static func plain(_ s: String) -> String {
        s.replacing(RX.fenced, with: " ").replacing(RX.heading, with: "").replacing(RX.marks, with: "")
            .split(whereSeparator: \.isWhitespace).joined(separator: " ")
    }
}

extension WorkflowRow {
    /// The agent in one line, for a screen reader.
    public var spoken: String {
        [ "\(agent.name): \(WorkflowWords.agent(state))", agent.fork ? "a fork" : "", state.isAtWork ? agent.last : "",
          Workflow.stepWords(agent.steps), agent.tokens > 0 ? "\(Workflow.tokenWords(agent.tokens)) tokens" : ""]
            .filter { !$0.isEmpty }.joined(separator: ", ")
    }

    /// The word its row needs beside the mark ("" while it works, and once it answered).
    public var word: String { state == .running || state == .done ? "" : WorkflowWords.agent(state) }

    /// What the row says of it: what it does now while it works, what it
    /// answered in a line once it has (where the view holds that), where a
    /// failed one stopped.
    public var line: String {
        if state.isAtWork { return agent.last }
        if let a = agent.answerText, !a.isEmpty { return Workflow.gist(Workflow.json(a) ?? .string(a)) }
        return state == .failed ? agent.last : ""
    }

    /// Whether its time is worth saying: it works, or it ended.
    public var timed: Bool { agent.ended > 0 || state.isAtWork }
}

extension RX {
    nonisolated(unsafe) static let scriptMeta = make(#"\bmeta\s*=\s*\{"#)
    nonisolated(unsafe) static let scriptName = make(#"\bname\s*:\s*(['"`])((?:\\.|(?!\1)[^\\\n])*)\1"#)
    nonisolated(unsafe) static let cutEscape = make(#"\\(?:u[0-9a-fA-F]{0,3})?$"#)
    nonisolated(unsafe) static let fenced = make(#"```[\s\S]*?(?:```|$)"#)
    nonisolated(unsafe) static let heading = make(#"^#{1,6}\s+"#, multiline: true)
    nonisolated(unsafe) static let marks = make(#"\*\*|__|`"#)
}
