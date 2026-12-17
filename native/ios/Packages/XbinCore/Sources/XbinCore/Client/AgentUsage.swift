import Foundation

// A person's coding agents' account and plan usage, as the running adapter
// last reported it over ACP and xbind keeps it for them alone (D360;
// docs/protocol/signins.md §Plan usage and the account): GET /agent/usage,
// GET /agent/usage?session=<id>, and the `agent-usage` event. xbind asks
// no provider for it, and nothing here asks anything either: the app
// draws what xbind answers.
//
// AgentUsageWords is the port of web/agent-usage-words.js, held to it by
// the vectors native/tools/usage-words.mjs writes (Resources/
// usage-words.json; AgentUsageTests) — Settings → Coding agents and the
// agent screen's header say exactly what the web says. Separate
// elements, never a "·" between them.

/// The account the coding agent names (every field but `label` optional).
public struct UsageAccount: Sendable, Equatable {
    public var label: String
    public var description: String
    public var name: String
    public var email: String
    public var organization: String
    /// claude-agent-acp's kind (account | api_key | gateway | external), its raw plan word.
    public var kind: String
    public var plan: String
}

/// One measurement of a pool: a window's used percentage, an amount
/// against a limit, a balance; nil where not reported.
public struct UsageMeter: Sendable, Equatable {
    public var meterId: String
    public var label: String
    public var usedPercent: Double?
    public var used: Double?
    public var limit: Double?
    public var remaining: Double?
    public var unit: String
    public var window: String
    public var resetsAt: Date?
    /// ok | warning | exceeded | "".
    public var status: String
}

public struct UsagePool: Sendable, Equatable {
    public var poolId: String
    public var label: String
    public var description: String
    /// available | exhausted | unavailable | "" (a word the app doesn't know reads as unavailable).
    public var state: String
    public var meters: [UsageMeter]
}

/// One sign-in source's snapshot (`GET /agent/usage` → usage[]).
public struct AgentUsage: Sendable, Equatable, Identifiable {
    public var id: String { key }
    /// "saved:<id>" | "home:<harness>" | "home:<harness>:tile:<id>".
    public var key: String
    public var harness: String
    /// saved | home.
    public var source: String
    public var signin: String
    public var tile: String
    public var state: String
    public var account: UsageAccount?
    public var accountAt: Date?
    /// nil: no snapshot said; empty: none known (a key; Claude before a turn).
    public var pools: [UsagePool]?
    public var quotaAt: Date?
    public var exceeded: (poolId: String, meterId: String, resetsAt: Date?)?
    public var exceededAt: Date?

    public static func == (a: AgentUsage, b: AgentUsage) -> Bool {
        a.key == b.key && a.harness == b.harness && a.source == b.source && a.signin == b.signin && a.tile == b.tile && a.state == b.state &&
            a.account == b.account && a.accountAt == b.accountAt && a.pools == b.pools && a.quotaAt == b.quotaAt && a.exceededAt == b.exceededAt &&
            a.exceeded?.poolId == b.exceeded?.poolId && a.exceeded?.meterId == b.exceeded?.meterId && a.exceeded?.resetsAt == b.exceeded?.resetsAt
    }

    /// One snapshot from its JSON (nil: no key — not a snapshot).
    public init?(json j: JSONValue) {
        guard let key = j["key"]?.stringValue, !key.isEmpty else { return nil }
        self.key = key
        harness = j["harness"]?.stringValue ?? ""
        source = j["source"]?.stringValue ?? ""
        signin = j["signin"]?.stringValue ?? ""
        tile = j["tile"]?.stringValue ?? ""
        state = j["state"]?.stringValue ?? ""
        if let a = j["account"], a.objectValue != nil, let label = a["label"]?.stringValue {
            account = UsageAccount(label: label, description: a["description"]?.stringValue ?? "", name: a["name"]?.stringValue ?? "",
                                   email: a["email"]?.stringValue ?? "", organization: a["organization"]?.stringValue ?? "",
                                   kind: a["kind"]?.stringValue ?? "", plan: a["plan"]?.stringValue ?? "")
        }
        accountAt = Self.ms(j["accountAt"])
        if let ps = j["quota"]?["pools"]?.arrayValue {
            pools = ps.compactMap { p in
                guard let id = p["poolId"]?.stringValue else { return nil }
                let meters: [UsageMeter] = (p["meters"]?.arrayValue ?? []).compactMap { m in
                    guard let mid = m["meterId"]?.stringValue else { return nil }
                    return UsageMeter(meterId: mid, label: m["label"]?.stringValue ?? "", usedPercent: m["usedPercent"]?.doubleValue, used: m["used"]?.doubleValue,
                                      limit: m["limit"]?.doubleValue, remaining: m["remaining"]?.doubleValue, unit: m["unit"]?.stringValue ?? "",
                                      window: m["window"]?.stringValue ?? "", resetsAt: Self.date(m["resetsAt"]?.stringValue), status: m["status"]?.stringValue ?? "")
                }
                return UsagePool(poolId: id, label: p["label"]?.stringValue ?? "", description: p["description"]?.stringValue ?? "", state: p["state"]?.stringValue ?? "", meters: meters)
            }
        }
        quotaAt = Self.ms(j["quotaAt"])
        if let e = j["exceeded"], e.objectValue != nil {
            exceeded = (e["poolId"]?.stringValue ?? "", e["meterId"]?.stringValue ?? "", Self.date(e["resetsAt"]?.stringValue))
        }
        exceededAt = Self.ms(j["exceededAt"])
    }

    static func ms(_ v: JSONValue?) -> Date? {
        guard let n = v?.doubleValue, n > 0 else { return nil }
        return Date(timeIntervalSince1970: n / 1000)
    }

    static func date(_ s: String?) -> Date? {
        guard let s, !s.isEmpty else { return nil }
        let f = ISO8601DateFormatter()
        if let d = f.date(from: s) { return d }
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.date(from: s)
    }

    /// `GET /agent/usage`'s answer → its snapshots (a 403 — view-as, a token — is the caller's to treat as none).
    public static func list(_ j: JSONValue) -> [AgentUsage] {
        (j["usage"]?.arrayValue ?? []).compactMap { AgentUsage(json: $0) }
    }

    /// `GET /agent/usage?session=<id>` → (key, snapshot): key "" where none is kept.
    public static func forSession(_ j: JSONValue) -> (key: String, usage: AgentUsage?) {
        let u = j["usage"].flatMap { $0.isNull ? nil : AgentUsage(json: $0) }
        return (j["key"]?.stringValue ?? "", u)
    }
}

/// The web's words (web/agent-usage-words.js), for Settings → Coding agents and the agent screen.
extension DelegateRoute {
    /// `GET /agent/usage`: every sign-in source of the person's that reported.
    public static let agentUsage = APIRequest("GET", "/api/xbin/agent/usage")
    /// `GET /agent/usage?session=<id>`: the row that session reports into.
    public static func agentUsage(session: String) -> APIRequest {
        APIRequest("GET", "/api/xbin/agent/usage?session=" + URLComponent.encode(session))
    }
}

public enum AgentUsageWords {
    public static let tokenPlan = "Claude subscription"
    public static let tokenNoUsage = "usage appears after the first turn"
    public static let keyNoUsage = "an API key has no plan usage"
    public static let noUsageYet = "no usage reported yet"
    public static let signedOut = "not signed in"
    public static let exceeded = "Plan limit reached"
    public static let showEmail = "Show my account's email"
    public static let showEmailAbout = "On this device: your coding agents' sign-ins show the account's email (else its name). Off, they show the plan alone — for a shared screen."
    public static let usageTitle = "Plan usage, as the coding agent last reported it"

    public struct Meter: Sendable, Equatable {
        public var pool, id, label, amount: String
        public var fill: Double?
        /// ok | warn | bad.
        public var tone: String
        public var reset: String
    }

    public struct Row: Sendable, Equatable {
        public var plan, account: String
        public var meters: [Meter]
        public var note, seen: String
        public var exceeded: (text: String, reset: String)?
        public static func == (a: Row, b: Row) -> Bool {
            a.plan == b.plan && a.account == b.account && a.meters == b.meters && a.note == b.note && a.seen == b.seen && a.exceeded?.text == b.exceeded?.text && a.exceeded?.reset == b.exceeded?.reset
        }
    }

    public struct Header: Sendable, Equatable {
        public var plan: String
        public var meter: Meter?
        public var exceeded: (text: String, reset: String)?
        public var seen: String
        public static func == (a: Header, b: Header) -> Bool {
            a.plan == b.plan && a.meter == b.meter && a.seen == b.seen && a.exceeded?.text == b.exceeded?.text && a.exceeded?.reset == b.exceeded?.reset
        }
    }

    /// "45 min", "3 h 10 min", "4 days".
    public static func span(_ seconds: Double) -> String {
        let min = max(1, Int((seconds / 60).rounded()))
        if min < 60 { return "\(min) min" }
        let h = min / 60, m = min % 60
        if h < 24 { return m > 0 ? "\(h) h \(m) min" : "\(h) h" }
        let d = Int((Double(h) / 24).rounded())
        return d == 1 ? "1 day" : "\(d) days"
    }

    public static func reset(_ at: Date?, now: Date) -> String {
        guard let at else { return "" }
        return at <= now ? "resets now" : "resets in \(span(at.timeIntervalSince(now)))"
    }

    public static func seen(_ at: Date?, now: Date) -> String {
        guard let at else { return "" }
        let d = now.timeIntervalSince(at)
        return d < 60 ? "seen just now" : "seen \(span(d)) ago"
    }

    /// PT5H → "5h", P7D → "weekly", P1M → "monthly".
    public static func window(_ w: String) -> String {
        guard let re = try? NSRegularExpression(pattern: "^P(?:(\\d+)([DWMY]))?(?:T(\\d+)([HMS]))?$"),
              let m = re.firstMatch(in: w, range: NSRange(w.startIndex..., in: w)) else { return "" }
        func g(_ i: Int) -> String? { Range(m.range(at: i), in: w).map { String(w[$0]) } }
        if let n = g(3), let u = g(4) { return n + u.lowercased() }
        guard let n = g(1), let u = g(2) else { return "" }
        if (u == "D" && n == "7") || (u == "W" && n == "1") { return "weekly" }
        if u == "M" && n == "1" { return "monthly" }
        return n + u.lowercased()
    }

    static func num(_ v: Double) -> String {
        v == v.rounded() && abs(v) < 1e15 ? String(Int64(v)) : String(v)
    }

    public static func amount(_ m: UsageMeter) -> String {
        if let p = m.usedPercent { return "\(Int(p.rounded(.toNearestOrAwayFromZero)))%" }
        let unit = m.unit.isEmpty ? "" : " \(m.unit)"
        if let u = m.used, let l = m.limit { return "\(num(u)) / \(num(l))\(unit)" }
        if let r = m.remaining { return "\(num(r))\(unit) left" }
        if let u = m.used { return "\(num(u))\(unit) used" }
        return ""
    }

    public static func tone(_ m: UsageMeter) -> String {
        if m.status == "exceeded" || (m.usedPercent ?? 0) >= 100 { return "bad" }
        if m.status == "warning" || (m.usedPercent ?? 0) >= 80 { return "warn" }
        return "ok"
    }

    public static func fill(_ m: UsageMeter) -> Double? {
        if let p = m.usedPercent { return min(100, max(0, p)) }
        if let u = m.used, let l = m.limit, l != 0 { return min(100, max(0, u / l * 100)) }
        return nil
    }

    public static func meters(_ u: AgentUsage?, now: Date) -> [Meter] {
        var out: [Meter] = []
        for p in u?.pools ?? [] {
            for m in p.meters {
                let a = amount(m)
                if a.isEmpty { continue }
                out.append(Meter(pool: p.poolId, id: m.meterId, label: !m.label.isEmpty ? m.label : (window(m.window).isEmpty ? m.meterId : window(m.window)),
                                 amount: a, fill: fill(m), tone: tone(m), reset: reset(m.resetsAt, now: now)))
            }
        }
        return out
    }

    /// The meter closest to its limit (an exceeded one first; ties: the first).
    public static func binding(_ u: AgentUsage?, now: Date) -> Meter? {
        let rank = ["bad": 2, "warn": 1, "ok": 0]
        var best: Meter?
        for m in meters(u, now: now) {
            guard let b = best else { best = m; continue }
            let rm = rank[m.tone] ?? 0, rb = rank[b.tone] ?? 0
            if rm > rb || (rm == rb && (m.fill ?? -1) > (b.fill ?? -1)) { best = m }
        }
        return best
    }

    static func isKey(_ kind: String) -> Bool { kind == "api-key" || kind == "api_key" }

    static func keyAccount(_ a: UsageAccount?) -> Bool {
        guard let a else { return false }
        if isKey(a.kind) { return true }
        let l = a.label.lowercased()
        return l.hasSuffix(" api key") || l == "api key" || l.hasSuffix(" access token") || l == "access token"
    }

    public static func accountWords(_ u: AgentUsage?, showEmail: Bool) -> String {
        guard let a = u?.account else { return "" }
        if showEmail && !a.email.isEmpty { return a.email }
        if !a.name.isEmpty { return a.name }
        return showEmail ? a.organization : ""
    }

    public static func plan(_ u: AgentUsage?, kind: String) -> String {
        if let l = u?.account?.label, !l.isEmpty { return l }
        if u?.state == "unauthenticated" { return signedOut }
        return kind == "setup-token" ? tokenPlan : ""
    }

    public static func exceededWords(_ u: AgentUsage?, now: Date) -> (text: String, reset: String)? {
        guard let e = u?.exceeded else { return nil }
        if let at = e.resetsAt, at <= now { return nil }
        return (exceeded, reset(e.resetsAt, now: now))
    }

    static func lastSeen(_ u: AgentUsage) -> Date? {
        switch (u.quotaAt, u.accountAt) {
        case let (q?, a?): return max(q, a)
        case let (q?, nil): return q
        case let (nil, a?): return a
        default: return nil
        }
    }

    /// A sign-in's row in Settings → Coding agents (kind: the saved sign-in's; "" a home login).
    public static func row(_ u: AgentUsage?, kind: String = "", showEmail: Bool = true, now: Date) -> Row {
        let ms = meters(u, now: now)
        let key = isKey(kind) || keyAccount(u?.account)
        var note = ""
        if key { note = keyNoUsage }
        else if ms.isEmpty && (kind == "setup-token" || u?.account?.description == "OAuth token") { note = tokenNoUsage }
        else if ms.isEmpty && u?.account != nil { note = noUsageYet }
        return Row(plan: plan(u, kind: kind), account: accountWords(u, showEmail: showEmail), meters: key ? [] : ms, note: note,
                   seen: u.map { seen(lastSeen($0), now: now) } ?? "", exceeded: exceededWords(u, now: now))
    }

    /// The agent screen's header: the plan and the binding meter, or the limit reached; nil: nothing to say.
    public static func header(_ u: AgentUsage?, now: Date) -> Header? {
        guard let u else { return nil }
        let h = Header(plan: plan(u, kind: ""), meter: binding(u, now: now), exceeded: exceededWords(u, now: now), seen: seen(lastSeen(u), now: now))
        return h.plan.isEmpty && h.meter == nil && h.exceeded == nil ? nil : h
    }
}
