import Foundation

// The compact sheet's data (D355, iOS): a trajectory's head, its context
// curve, its findings and its analyses, read leniently from the shapes of
// docs/protocol/trace.md (a reader ignores fields it doesn't know), and the
// words the web debugger says them with (web/trace/words.js: `tok`, `dur`,
// `usd`, `TRUTH`, `truthOf`; web/trace/views/analyses.js: the budget's and
// a refusal's words) — held to the web by native/tools/app-words.mjs's
// vectors (trace-words.json).

/// The debugger's words and numbers (web/trace/words.js).
public enum TraceFormat {
    /// 1234 → "1.2k", 1234567 → "1.23M"; -1 or nil → "–".
    public static func tok(_ v: Double?) -> String {
        guard let v, v >= 0, v.isFinite else { return "–" }
        if v < 1000 { return String(Int(v.rounded(.toNearestOrAwayFromZero))) }
        if v < 10000 { return fixed(v / 1000, 1) + "k" }
        if v < 999_500 { return String(Int((v / 1000).rounded(.toNearestOrAwayFromZero))) + "k" }
        if v < 1e7 { return fixed(v / 1e6, 2) + "M" }
        return fixed(v / 1e6, 1) + "M"
    }

    /// A share: "84%", "<1%"; -1 or nil → "–".
    public static func pct(_ v: Double?) -> String {
        guard let v, v >= 0, v.isFinite else { return "–" }
        if v > 0, v < 0.01 { return "<1%" }
        return "\(Int((v * 100).rounded(.toNearestOrAwayFromZero)))%"
    }

    /// A duration: "840 ms", "4.2 s", "3 min 12 s", "2 h 5 min", "3 d 4 h".
    public static func dur(_ ms: Double?) -> String {
        guard let ms, ms >= 0, ms.isFinite else { return "–" }
        if ms < 1000 { return "\(Int(ms.rounded(.toNearestOrAwayFromZero))) ms" }
        let s = ms / 1000
        if s < 60 { return "\(fixed(s, s < 10 ? 1 : 0)) s" }
        let m = Int(s / 60)
        if m < 60 {
            let r = Int(s.truncatingRemainder(dividingBy: 60).rounded(.toNearestOrAwayFromZero))
            return "\(m) min" + (r != 0 ? " \(r) s" : "")
        }
        let h = m / 60
        if h < 48 { return "\(h) h" + (m % 60 != 0 ? " \(m % 60) min" : "") }
        return "\(h / 24) d" + (h % 24 != 0 ? " \(h % 24) h" : "")
    }

    /// US dollars: "$0.0123", "$4.21", "$1,204"; nil → "–".
    public static func usd(_ v: Double?) -> String {
        guard let v, v >= 0, v.isFinite else { return "–" }
        if v == 0 { return "$0" }
        if v < 0.1 { return "$" + fixed(v, 4) }
        if v < 100 { return "$" + fixed(v, 2) }
        let n = Int(v.rounded(.toNearestOrAwayFromZero))
        var digits = Array(String(n)), out: [Character] = []
        while digits.count > 3 { out = [","] + digits.suffix(3) + out; digits.removeLast(3) }
        return "$" + String(digits + out)
    }

    /// JavaScript's `toFixed(n)`: the decimal nearest the double's exact
    /// value, a tie going up — read off its exact expansion (printf prints
    /// a double's exact digits), never off a product that rounds again.
    static func fixed(_ v: Double, _ n: Int) -> String {
        let exact = String(format: "%.100f", v)
        guard let dot = exact.firstIndex(of: ".") else { return exact }
        var digits = Array(exact[..<dot]) + Array(exact[exact.index(after: dot)...].prefix(n))
        let next = exact[exact.index(after: dot)...].dropFirst(n).first ?? "0"
        if next >= "5" {
            var i = digits.count - 1
            while i >= 0 {
                if digits[i] == "9" { digits[i] = "0"; i -= 1; continue }
                if let d = digits[i].wholeNumberValue { digits[i] = Character(String(d + 1)) }
                break
            }
            if i < 0 { digits.insert("1", at: 0) }
        }
        let intLen = digits.count - n
        let whole = String(digits[..<intLen])
        return n == 0 ? whole : whole + "." + String(digits[intLen...])
    }

    /// The truth chip's words (web/trace/words.js `TRUTH`).
    public struct Truth: Sendable, Equatable {
        public var label: String
        public var long: String
        public var tone: String
    }
    public static let truths: [String: Truth] = [
        "exact": Truth(label: "Exact", long: "Exact: the bytes sent", tone: "ok"),
        "reconstructed": Truth(label: "Reconstructed", long: "Reconstructed: may differ from what was sent", tone: "warn"),
        "inferred": Truth(label: "Inferred", long: "Inferred: derived by a rule from exact data", tone: "info"),
        "estimated": Truth(label: "Estimated", long: "Estimated: computed, not measured", tone: "info"),
        "acp": Truth(label: "As seen over ACP", long: "As xbind saw it over ACP: what the agent reported, not the model's input", tone: "info"),
        "unknown": Truth(label: "Unknown", long: "Not known", tone: "muted"),
    ]

    /// `truthOf(truth, drift)`: the chip, with "Reconstructed: may differ in N ways".
    public static func truthOf(_ truth: String, notes: Int) -> Truth {
        var t = truths[truth] ?? truths["unknown"]!
        if truth == "reconstructed", notes > 0 { t.label = "Reconstructed: may differ in \(notes) way\(notes == 1 ? "" : "s")" }
        return t
    }

    /// What an AnalysisBudget comes to (analyses.js `budgetWords`).
    public static func budget(_ b: TraceBudget?) -> String {
        guard let b else { return "" }
        return "up to \(b.calls) model calls and \(tok(Double(b.tokens))) prompt tokens" + (b.windows > 0 ? ", \(b.windows) windows read side by side" : "")
    }
    /// What it has spent (analyses.js `usedWords`).
    public static func used(_ u: TraceBudget?, of b: TraceBudget?) -> String {
        guard let u else { return "" }
        return "\(u.calls)\(b.map { " of \($0.calls)" } ?? "") calls, \(tok(Double(u.tokens))) tokens"
    }

    /// A refused analysis (analyses.js `REFUSED`, `refusedWords`).
    public static let refusedUnsupported = "Analyses are not served for this trajectory"
    public static let refusedForbidden = "You may read this trajectory, but starting an analysis is a participant's."
    public static let notSupported = "not supported by the request"
    public static let rejectedTitle = "Citations the host rejected"
    /// A head that says no (`caps.analyse` false; analyses.js `paint`): no request seen; xbind's own (a tile
    /// agent session's: the connector or xbin Agent isn't the person's); anyone else's trajectory.
    public static let nothingToAnalyse = "Nothing to analyse: no request of this trajectory was seen."
    public static let cannotStartXbind = "An analysis can't be started here now: this workspace runs one on its LLM connector, with xbin Agent, and one of them isn't available to you."

    /// A refused list or start in its own words (analyses.js `refusedWords`): `unsupported` leads with that
    /// it isn't served, then the source's why (xbind: what was not kept); else the source's words.
    public static func refused(code: String, why: String) -> String {
        if code == "unsupported" { return refusedUnsupported + (why.isEmpty ? "." : ": \(why)") }
        if !why.isEmpty { return why }
        return code == "forbidden" ? refusedForbidden : "It was refused (\(code))."
    }
    /// Why nothing can be started where the head says `caps.analyse` false; `xbind`: xbind serves the
    /// trajectory (a tile agent session's, live or ended).
    public static func cannotStart(source: String, xbind: Bool) -> String {
        source == "acp" ? nothingToAnalyse : xbind ? cannotStartXbind : refusedForbidden
    }
    /// A citation's mark (analyses.js `citeView`): verified, verified and moved, or not.
    public static func citeMark(_ c: TraceCite) -> String { c.ok ? (c.fixed ? "verified, moved" : "verified") : notSupported }
}

/// `Head`, the parts the sheet shows.
public struct TraceHead: Sendable, Equatable {
    public struct Caps: Sendable, Equatable { public var findings = false, analyse = false, watch = false, exact = false }
    public var id = "", kind = "", title = "", agent = "", source = "", truth = "unknown", status = ""
    public var caps = Caps()
    public var calls = 0, tokensIn = 0, tokensOut = 0, reasoning = 0, ms = 0, tools = 0, compactions = 0
    /// nil: not known.
    public var cached: Int?
    public var cost: Double?
    public var window: Int?
    public var models: [String] = []
    /// What the trajectory as a whole cannot show (`notes`: their words).
    public var notes: [String] = []
    public var rev = 0

    public init() {}

    public init(json j: JSONValue?) {
        guard let j, j.objectValue != nil else { return }
        id = j["id"]?.stringValue ?? ""
        kind = j["kind"]?.stringValue ?? ""
        title = j["title"]?.stringValue ?? ""
        agent = j["agent"]?["name"]?.stringValue ?? ""
        source = j["source"]?.stringValue ?? ""
        truth = j["truth"]?.stringValue ?? "unknown"
        status = j["status"]?.stringValue ?? ""
        rev = Self.int(j["rev"])
        let c = j["caps"]
        caps = Caps(findings: c?["findings"]?.boolValue ?? false, analyse: c?["analyse"]?.boolValue ?? false,
                    watch: c?["watch"]?.boolValue ?? false, exact: c?["exact"]?.boolValue ?? false)
        let t = j["totals"]
        calls = Self.int(t?["calls"]); tokensIn = Self.int(t?["in"]); tokensOut = Self.int(t?["out"])
        reasoning = Self.int(t?["reasoning"]); ms = Self.int(t?["ms"]); tools = Self.int(t?["tools"]); compactions = Self.int(t?["compactions"])
        cached = t?["cached"]?.intValue.map { Int($0) }
        cost = t?["cost"]?.doubleValue
        window = j["window"]?["tokens"]?.intValue.map { Int($0) }
        models = (j["models"]?.arrayValue ?? []).compactMap(\.stringValue)
        notes = (j["notes"]?.arrayValue ?? []).compactMap { $0["text"]?.stringValue ?? $0["code"]?.stringValue }
    }

    static func int(_ v: JSONValue?) -> Int { v?.intValue.map { Int($0) } ?? 0 }

    /// The totals as the sheet's facts, in the words of the debugger's head
    /// (web/trace/app-head.js topBar): Calls; Tokens in with the cached
    /// share ("cache not known" without one); New input — in − cached, sent
    /// and billed in full (D366) — with what was missed: the source's
    /// `cache-miss` findings' `missed`, summed ("no miss" where it served
    /// findings and found none; nothing where it serves none: the compact
    /// sheet runs no detector of its own); Out with its reasoning; Cost;
    /// Model time; Tools; Compactions.
    public func facts(findings: [TraceFinding]? = nil) -> [TraceFact] {
        var f: [TraceFact] = [TraceFact("Calls", String(calls))]
        let share = cached.map { tokensIn > 0 ? Double($0) / Double(tokensIn) : -1 } ?? -1
        f.append(TraceFact("Tokens in", TraceFormat.tok(Double(tokensIn)),
                           small: share >= 0 ? "\(TraceFormat.pct(share)) cached" : "cache not known"))
        if let c = cached {
            var small = ""
            var warn = false
            if let findings {
                let misses = findings.filter { $0.detector == "cache-miss" }
                let missed = misses.reduce(0) { $0 + $1.missed }
                small = misses.isEmpty ? "no miss" : "\(TraceFormat.tok(Double(missed))) missed"
                warn = !misses.isEmpty
            }
            f.append(TraceFact("New input", TraceFormat.tok(Double(max(0, tokensIn - c))), small: small, warn: warn))
        }
        f.append(TraceFact("Out", TraceFormat.tok(Double(tokensOut)), small: reasoning > 0 ? "\(TraceFormat.tok(Double(reasoning))) reasoning" : ""))
        if let cost { f.append(TraceFact("Cost", TraceFormat.usd(cost))) }
        f.append(TraceFact("Model time", TraceFormat.dur(Double(ms))))
        if tools > 0 { f.append(TraceFact("Tools", String(tools))) }
        if compactions > 0 { f.append(TraceFact("Compactions", String(compactions))) }
        return f
    }

    public var truthChip: TraceFormat.Truth { TraceFormat.truthOf(truth, notes: truth == "reconstructed" ? notes.count : 0) }
}

/// One fact of the sheet's head: its label, its value, the small words
/// beside the value (`warn`: in the caution colour).
public struct TraceFact: Sendable, Equatable {
    public var label: String, value: String, small: String, warn: Bool
    public init(_ label: String, _ value: String, small: String = "", warn: Bool = false) {
        self.label = label; self.value = value; self.small = small; self.warn = warn
    }
}

/// The context's size over the calls (`calls`' `in` and `flags` columns):
/// the sheet's sparkline, compactions marked where a call's flags say one
/// ended right before it.
public struct TraceCurve: Sendable, Equatable {
    /// Prompt tokens per call, in call order (-1: not known).
    public var tokens: [Int] = []
    /// Indexes into `tokens` of the calls a compaction came right before.
    public var compactions: [Int] = []
    public var next: Int?

    public init() {}

    public init(json j: JSONValue?) {
        guard let cols = j?["cols"] else { return }
        tokens = (cols["in"]?.arrayValue ?? []).map { $0.intValue.map { Int($0) } ?? -1 }
        let flags = (cols["flags"]?.arrayValue ?? []).map { $0.intValue.map { Int($0) } ?? 0 }
        compactions = flags.enumerated().filter { $0.element & 8 != 0 }.map(\.offset)
        next = j?["next"]?.intValue.map { Int($0) }
    }

    /// The largest known value (0: none).
    public var peak: Int { tokens.max() ?? 0 }
}

/// A `Finding`, the parts the sheet lists.
public struct TraceFinding: Sendable, Equatable, Identifiable {
    public var id: String, detector: String, severity: String, title: String, text: String, possible: Bool
    /// A `cache-miss` finding's tokens that could have been read from the
    /// cache and were sent in full (its `data.missed`; 0 for any other).
    public var missed: Int
    public init?(json j: JSONValue) {
        guard let id = j["id"]?.stringValue else { return nil }
        self.id = id
        missed = j["data"]?["missed"]?.intValue.map { max(0, Int($0)) } ?? 0
        detector = j["detector"]?.stringValue ?? ""
        severity = j["severity"]?.stringValue ?? "info"
        title = j["title"]?.stringValue ?? ""
        text = j["text"]?.stringValue ?? ""
        possible = j["possible"]?.boolValue ?? false
    }
    public static func list(_ j: JSONValue?) -> [TraceFinding] {
        let all = (j?["items"]?.arrayValue ?? []).compactMap(TraceFinding.init(json:))
        let rank = ["bad": 0, "warn": 1, "info": 2]
        return all.enumerated().sorted { (rank[$0.element.severity] ?? 3, $0.offset) < (rank[$1.element.severity] ?? 3, $1.offset) }.map(\.element)
    }
}

/// `AnalysisBudget`.
public struct TraceBudget: Sendable, Equatable {
    public var calls: Int, tokens: Int, windows: Int
    public init(calls: Int, tokens: Int, windows: Int = 0) { self.calls = calls; self.tokens = tokens; self.windows = windows }
    public init?(json j: JSONValue?) {
        guard let j, j.objectValue != nil else { return nil }
        calls = TraceHead.int(j["calls"]); tokens = TraceHead.int(j["tokens"]); windows = TraceHead.int(j["windows"])
    }
}

/// `AnalysisOffer`: what this reader may start. Models and budgets are the
/// server's — never the app's.
public struct TraceOffer: Sendable, Equatable {
    public var models: [String], model: String, overview: TraceBudget?, why: TraceBudget?, running: Int, perPerson: Int
    public init?(json j: JSONValue?) {
        guard let j, j.objectValue != nil else { return nil }
        models = (j["models"]?.arrayValue ?? []).compactMap(\.stringValue)
        model = j["model"]?.stringValue ?? ""
        overview = TraceBudget(json: j["overview"]); why = TraceBudget(json: j["why"])
        running = TraceHead.int(j["running"]); perPerson = TraceHead.int(j["perPerson"])
    }
    /// The model an analysis uses: the one the offer names first.
    public var pick: String { models.first ?? model }
}

/// One `Cite`.
public struct TraceCite: Sendable, Equatable {
    public var part: String, start: Int, end: Int, quote: String, ok: Bool, fixed: Bool
    /// Why the host rejected it ('' none).
    public var why = ""
    public init(part: String, start: Int, end: Int, quote: String, ok: Bool, fixed: Bool, why: String = "") {
        self.part = part; self.start = start; self.end = end; self.quote = quote; self.ok = ok; self.fixed = fixed; self.why = why
    }
    init(json x: JSONValue) {
        self.init(part: x["part"]?.stringValue ?? "", start: TraceHead.int(x["start"]), end: TraceHead.int(x["end"]),
                  quote: x["quote"]?.stringValue ?? "", ok: x["ok"]?.boolValue ?? false, fixed: x["fixed"]?.boolValue ?? false,
                  why: x["why"]?.stringValue ?? "")
    }
}

/// One `Claim`.
public struct TraceClaim: Sendable, Equatable {
    public var text: String, supported: Bool, cites: [TraceCite]
    /// The verified citations: the sheet quotes each.
    public var verified: [TraceCite] { cites.filter(\.ok) }
}

/// One `Phase` of an overview.
public struct TracePhase: Sendable, Equatable {
    public var title: String, summary: String, kind: String, outcome: String, from: Int, to: Int
}

/// An `AnalysisSummary` or a whole `Analysis`.
public struct TraceAnalysis: Sendable, Equatable, Identifiable {
    public var id: String, kind: String, status: String, question: String, model: String, error: String, progress: String
    public var used: TraceBudget?
    public var phases: [TracePhase] = []
    public var claims: [TraceClaim] = []
    /// Citations the host rejected in the last round (they left their claims).
    public var rejected: [TraceCite] = []

    public init?(json j: JSONValue?) {
        guard let j, let id = j["id"]?.stringValue else { return nil }
        self.id = id
        kind = j["kind"]?.stringValue ?? ""
        status = j["status"]?.stringValue ?? ""
        question = j["question"]?.stringValue ?? ""
        model = j["model"]?.stringValue ?? ""
        error = j["error"]?.stringValue ?? ""
        progress = j["progress"]?.stringValue ?? ""
        used = TraceBudget(json: j["used"])
        phases = (j["overview"]?["phases"]?.arrayValue ?? []).map { p in
            let c = (p["calls"]?.arrayValue ?? []).compactMap { $0.intValue.map { Int($0) } }
            return TracePhase(title: p["title"]?.stringValue ?? "", summary: p["summary"]?.stringValue ?? "", kind: p["kind"]?.stringValue ?? "",
                              outcome: p["outcome"]?.stringValue ?? "", from: c.first ?? 0, to: c.count > 1 ? c[1] : (c.first ?? 0))
        }
        claims = (j["answer"]?["claims"]?.arrayValue ?? []).map { c in
            let cites = (c["cites"]?.arrayValue ?? []).map(TraceCite.init(json:))
            return TraceClaim(text: c["text"]?.stringValue ?? "", supported: c["supported"]?.boolValue ?? cites.contains(where: \.ok), cites: cites)
        }
        rejected = (j["rejected"]?.arrayValue ?? []).map(TraceCite.init(json:))
    }

    /// Still working: the one working mark and Stop.
    public var running: Bool { status == "queued" || status == "running" }

    /// The newest finished overview of a list (newest first), if any.
    public static func newestOverview(_ list: [TraceAnalysis]) -> TraceAnalysis? {
        list.first { $0.kind == "overview" && $0.status == "done" }
    }

    /// Ended without an answer: failed or stopped.
    public var ended: Bool { status == "error" || status == "stopped" }

    /// A failed or stopped run, said once (analyses.js `detail`): its chip
    /// ("failed", "stopped"), why — the source's error, else the web's
    /// words — and the button that asks again.
    public var endChip: String? { ended ? (status == "stopped" ? "stopped" : "failed") : nil }
    public var endWords: String? {
        guard ended else { return nil }
        if !error.isEmpty { return error }
        return status == "stopped" ? "It was stopped before it answered." : "It ended without an answer."
    }
    public var againLabel: String { kind == "overview" ? "Summarise again" : "Ask again" }
    public var againNote: String { "\(kind == "overview" ? "A new overview" : "The same question about the same element"), on your quota." }
}

/// The element a Why is about (D366; analyses.js `targetWords`, `blocksOf`,
/// `elementView`): "About message m40.", then its text under its label — a
/// few lines, Show all; "not kept" where the app has no text for it.
public struct TraceAbout: Sendable, Hashable {
    /// The block's label: "the agent's message", "the agent's thought", "its result"…
    public var label: String
    /// Its text ("" when not kept).
    public var text: String
    public init(label: String, text: String) { self.label = label; self.text = text }

    /// The lines a block shows before Show all (analyses.js LINES).
    public static let lines = 6
    public static let notKept = "not kept: the source does not hold it"

    /// "About message m40." for a ref (`msg:`, `call:`, `tool:`), "" for none.
    public static func words(_ ref: String) -> String {
        guard let i = ref.firstIndex(of: ":") else { return "" }
        let kind = ref[..<i], id = ref[ref.index(after: i)...]
        switch kind {
        case "msg": return "About message \(id)."
        case "call": return "About call \(id)."
        case "tool": return "About tool call \(id)."
        default: return ""
        }
    }

    /// Longer than a block shows at first (the web's rule: more than six
    /// lines, or more than six lines' worth of characters).
    public var isLong: Bool { text.split(separator: "\n", omittingEmptySubsequences: false).count > Self.lines || text.count > Self.lines * 90 }

    /// The first lines a block shows.
    public var head: String {
        let l = text.split(separator: "\n", omittingEmptySubsequences: false).prefix(Self.lines).joined(separator: "\n")
        return l.count > Self.lines * 90 ? String(l.prefix(Self.lines * 90)) + "…" : l
    }
}

/// `AnalysesPage`: the analyses, newest first, and the offer.
public struct TraceAnalyses: Sendable, Equatable {
    public var items: [TraceAnalysis] = []
    public var offer: TraceOffer?
    public init() {}
    public init(json j: JSONValue?) {
        items = (j?["items"]?.arrayValue ?? []).compactMap { TraceAnalysis(json: $0) }
        offer = TraceOffer(json: j?["offer"])
    }
}
