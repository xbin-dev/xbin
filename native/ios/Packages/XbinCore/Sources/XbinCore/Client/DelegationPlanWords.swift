import Foundation

/// The rules and words of a plan's review (docs/protocol/delegation.md
/// §Plans): a port of the web chrome's `agent-plan-words.js`, held to it by
/// the same vectors as DelegationWords (native/tools/delegation-words.mjs;
/// DelegationWordsTests). A plan is a change set whose lines may create
/// tiles and start tile agents, are the person's own to apply or an
/// admin's, and may need earlier lines.
///
/// Nothing here trusts the agent: every sentence is built from xbind's
/// fields, and a kind this app doesn't know is never one that can be
/// ticked — an older app shows such a line and leaves it to the web.
public enum PlanWords {
    /// The kinds this app knows how to show.
    public static let kinds = ["grant.add", "grant.revoke", "binding.set", "binding.remove", "org.share", "limits.set", "tile.create", "agent.start", "access.set", "builtin.update",
                               "tile.import", "import.update", "import.settings", "import.attach", "import.detach", "tile.disable", "tile.delete",
                               "screen.new", "screen.layout", "screen.set"]
    /// The kinds newer than the eight every app knows: an apply names the
    /// ones it shows for what they are (`knows`), and xbind applies a line
    /// of such a kind only then (D246; imported tiles D291) — and a set
    /// that holds an undecided line that disables or deletes a tile only
    /// from a client that names its kind, whatever is chosen of it (D353);
    /// screens the agent makes and arranges (D362).
    public static let newerKinds = ["access.set", "builtin.update", "tile.import", "import.update", "import.settings", "import.attach", "import.detach", "tile.disable", "tile.delete",
                                    "screen.new", "screen.layout", "screen.set"]
    public static func knownKind(_ kind: String) -> Bool { kinds.contains(kind) }

    /// What stands between a line and its tick.
    public enum LineState: String, Sendable {
        case ok, blocked, decided, unknown
        case needsAdmin = "needs-admin"
    }

    private static func plural(_ n: Int, _ one: String) -> String { "\(n) \(n == 1 ? one : one + "s")" }
    private static func list(_ ns: [Int]) -> String {
        let s = ns.map(String.init)
        return s.count < 2 ? s.joined() : "\(s.dropLast().joined(separator: ", ")) and \(s[s.count - 1])"
    }

    /// An admin's line of an admin's own plan is `.ok`: their tick and
    /// their Apply (on a recent sign-in, xbind's rule) are the consent for
    /// that line.
    public static func lineState(_ item: AdminChangeSet.Item) -> LineState {
        if !knownKind(item.kind) { return .unknown }
        if !item.result.isEmpty { return .decided }
        if !item.blocked.isEmpty { return .blocked }
        if item.needsAdmin { return .needsAdmin }
        return .ok
    }

    /// The lines that need line n, directly or through another.
    public static func neededBy(_ c: AdminChangeSet, _ n: Int) -> [Int] {
        var out = Set<Int>()
        var grew = true
        while grew {
            grew = false
            for it in c.items where !out.contains(it.n) && it.needs.contains(where: { $0 == n || out.contains($0) }) {
                out.insert(it.n)
                grew = true
            }
        }
        return out.sorted()
    }

    private static func result(_ c: AdminChangeSet, _ n: Int) -> String {
        c.items.indices.contains(n - 1) ? c.items[n - 1].result : ""
    }

    /// The person may tick it now: nothing stands in its way, and every
    /// line it needs is ticked or applied.
    public static func canTick(_ c: AdminChangeSet, ticks: [Int], item: AdminChangeSet.Item) -> Bool {
        guard lineState(item) == .ok else { return false }
        return item.needs.allSatisfy { ticks.contains($0) || result(c, $0) == "applied" }
    }

    /// The kinds of an admin's line that start ticked on the person's own
    /// plan when they carry no warning (D279; agent-plan-words.js
    /// ADMIN_TICKED).
    public static let adminTicked = ["binding.set", "binding.remove"]
    // (An import and a follow of a repository start ticked like any line —
    // "preselect, one click is sacred" (D294): that they run outside code
    // is xbind's note on the line, `notes`, which leaves it ticked.)

    /// The lines ticked when the review opens: never one with a warning,
    /// one that can't be ticked, or one whose needed line isn't ticked (a
    /// line's notes untick nothing) —
    /// and never an admin's line of the person's own plan but a binding:
    /// ticking a grant, a share, a limit, an access or a builtin's update
    /// is how an admin consents to it, while a binding without a warning
    /// starts ticked like any line, Apply's recent sign-in its consent
    /// (D279). (A request from another person is all
    /// admin lines, opened to apply them: those start as any line does.) A
    /// start line that names the person's saved sign-in starts ticked like
    /// any line without a warning — the sign-in is a fact on the line, with
    /// its warning, accepted by Apply (D268) — unless it asks for the tile's
    /// trust, a separate answer: that one starts unticked.
    public static func planTicks(_ c: AdminChangeSet) -> [Int] {
        var ticks: [Int] = []
        let asked = !c.from.isEmpty
        for it in c.items {
            if DangerWords.isDanger(it) { continue } // never preticked: chosen only by its own confirmation (D353)
            if AgentChoices.warnedStartUnticked, !it.warnings.isEmpty { continue }
            if namesSignin(it), StartWords.truthy(it.start?["signInTrust"]) { continue } // trusting the tile is its own lasting answer
            if it.admin, !asked, !adminTicked.contains(it.kind) { continue }
            if canTick(c, ticks: ticks, item: it) { ticks.append(it.n) }
        }
        return ticks
    }

    /// The ticks after line n is ticked or unticked: unticking a line
    /// unticks the lines that need it.
    public static func setTick(_ c: AdminChangeSet, ticks: [Int], _ n: Int, on: Bool) -> [Int] {
        if on { return Set(ticks + [n]).sorted() }
        let gone = Set([n] + neededBy(c, n))
        return ticks.filter { !gone.contains($0) }
    }

    /// Ticks that still stand, in order.
    public static func keepTicks(_ c: AdminChangeSet, ticks: [Int]) -> [Int] {
        var out: [Int] = []
        for it in c.items where ticks.contains(it.n) && canTick(c, ticks: out, item: it) { out.append(it.n) }
        return out
    }

    /// How long a plan's results stay up before its review closes itself.
    public static let closeAfter: TimeInterval = 1.8
    /// What the results say while they close themselves.
    public static let closingWords = "Applied. This closes by itself — each line’s outcome stays in the conversation."

    /// After Apply the review needs no tap to end: it is the person's own
    /// plan (the conversation's card keeps each line's outcome), every
    /// line they chose was applied, and nothing is left to do here (a line
    /// still to send to an admin). A failure keeps the results open.
    public static func closesItself(_ c: AdminChangeSet, chosen: [Int]) -> Bool {
        guard c.plan, c.from.isEmpty, c.undoOf.isEmpty, !chosen.isEmpty else { return false }
        if c.items.contains(where: { $0.needsAdmin && $0.result.isEmpty }) { return false }
        // (a line that waits was approved and is xbin's to apply: nothing is left for the person to do here)
        return chosen.allSatisfy { ["applied", "waiting"].contains(result(c, $0)) }
    }

    /// The results' line about lines that wait for xbin ("" none) — "once
    /// the tile declares", or where a line waits for both its ends (D336)
    /// "once both its tiles declare" / "once their tiles declare".
    public static func waitingWords(_ c: AdminChangeSet) -> String {
        let waiting = c.items.filter { $0.result == "waiting" }, n = waiting.count
        guard n > 0 else { return "" }
        return "\(plural(n, "line")) \(n == 1 ? "waits" : "wait"): xbin applies \(n == 1 ? "it" : "them") by itself once \(tilesDeclare(waiting)) what you approved. Rejecting the plan from here cancels \(n == 1 ? "it" : "them")."
    }

    private static func tilesDeclare(_ waiting: [AdminChangeSet.Item]) -> String {
        guard waiting.contains(where: { $0.waitOn == "both" }) else { return "the tile declares" }
        return waiting.count == 1 ? "both its tiles declare" : "their tiles declare"
    }

    /// The same line as the app's sheet says it. The app shows what waits
    /// and decides nothing about it (the rule for everything it can't act
    /// on): the web's "Rejecting the plan from here cancels it" names a
    /// control this sheet doesn't have.
    public static func waitingWordsInApp(_ c: AdminChangeSet) -> String {
        let waiting = c.items.filter { $0.result == "waiting" }, n = waiting.count
        guard n > 0 else { return "" }
        return "\(plural(n, "line")) \(n == 1 ? "waits" : "wait"): xbin applies \(n == 1 ? "it" : "them") by itself once \(tilesDeclare(waiting)) what you approved. To cancel \(n == 1 ? "it" : "them"), open this review on the web."
    }

    /// What the review says under a line, beside xbind's own words.
    public static func lineNotes(_ c: AdminChangeSet, item: AdminChangeSet.Item)
        -> (tag: String, needs: String, neededBy: String, why: String) {
        let st = lineState(item)
        let by = neededBy(c, item.n)
        let why: String
        switch st {
        case .unknown: why = "This page is older than this xbin and does not know this kind of change. Reload the page to review it."
        case .needsAdmin: why = "Not yours to apply: it takes an admin’s rights. xbin shows what it would change to an admin."
        case .ok where item.admin: why = "An admin change — applied as you."
        default: why = ""
        }
        return (item.needsAdmin ? "needs an admin" : item.admin ? "admin" : "",
                item.needs.isEmpty ? "" : "Needs line \(list(item.needs))\(item.deferred ? " — checked again once that exists" : "")",
                by.isEmpty ? "" : "Needed by line \(list(by)) — unticking this unticks \(by.count == 1 ? "it" : "them")",
                why)
    }

    public struct Words: Sendable, Equatable {
        public var bar: String
        public var heading: String
        public var intro: String
        public var footer: String
        public var apply: String
        public var reject: String
        /// The Ask an admin row (nil: no line waits for an admin).
        public var ask: Ask?
        public var byHand: [String]

        public struct Ask: Sendable, Equatable {
            public var text: String
            public var button: String
            public var can: Bool
            public var why: String
        }
    }

    /// The review's bar, heading, intro, footer, Apply button, and the Ask
    /// an admin row for lines that take an admin the person is not.
    public static func planWords(_ c: AdminChangeSet, ticks: [Int]) -> Words {
        let total = c.items.count, n = ticks.count
        let asked = !c.from.isEmpty
        let waits = c.items.filter { $0.needsAdmin && $0.result.isEmpty }
        let blockedBy = Set(waits.flatMap { $0.needs.filter { result(c, $0) != "applied" } }).sorted()
        var ask: Words.Ask?
        if !waits.isEmpty {
            ask = .init(text: "\(plural(waits.count, "line")) \(waits.count == 1 ? "needs" : "need") an admin.", button: "Ask an admin", can: blockedBy.isEmpty,
                        why: blockedBy.isEmpty
                            ? "The workspace’s admins get it as a request from you, in xbin’s words. They apply it with their own rights; you can apply the rest now."
                            : "Apply line \(list(blockedBy)) first: what waits for an admin needs it.")
        }
        let these = total == 1 ? "this" : "these", them = total == 1 ? "it" : "them"
        return Words(
            bar: asked ? "xbin: request from \(c.from)" : "xbin: plan",
            heading: asked ? "\(c.from) asks for \(plural(total, "admin change"))" : !c.undoOf.isEmpty ? "Undo: \(plural(total, "change"))" : "Your agent proposes \(plural(total, "change"))",
            intro: asked
                ? "\(c.from)'s workspace agent proposed \(these), and \(c.from) asked the workspace's admins to apply \(them). Each line, its before and after and its warnings are written by xbin from the change itself, as you would apply it. Nothing has been applied."
                : "Each line, its before and after and its warnings are written by xbin from the change itself. Nothing has been applied.",
            footer: "\(n) of \(total) ticked, applied in order as you. If one fails, later ones are skipped and earlier ones stay.",
            apply: n > 0 ? "Apply \(plural(n, "change"))…" : "Apply none",
            reject: asked ? "Decline" : "Reject all",
            ask: ask, byHand: c.byHand)
    }

    // MARK: A start line's sign-in (D268)

    /// An agent.start line that names the person's saved sign-in its session
    /// runs on (xbind's `start.signInWithStart` and `start.signInId`): warned
    /// on the line, no tick of its own — applying the line accepts it
    /// (unless its person starts it without), and the footer says so once
    /// more with the count (the web's namesSignin).
    public static func namesSignin(_ item: AdminChangeSet.Item) -> Bool {
        guard item.kind == "agent.start", let s = item.start else { return false }
        return s["signInWithStart"]?.boolValue == true && !(s["signInId"]?.stringValue ?? "").isEmpty
    }

    /// A start line that asks for its tile's trust with the sign-in it names
    /// (`start.signInTrust`): a separate, lasting answer — it starts
    /// unticked, and without that trust the session runs without the sign-in.
    public static func asksTrust(_ item: AdminChangeSet.Item) -> Bool {
        item.kind == "agent.start" && StartWords.truthy(item.start?["signInTrust"])
    }

    /// A start line's answers on the review: started without its sign-in
    /// (D268's opt-out), an older xbind's line ticked, its trust line ticked.
    public struct LineSignin: Sendable, Equatable {
        public var without = false
        public var signin = false
        public var trust = false
        public init(without: Bool = false, signin: Bool = false, trust: Bool = false) {
            self.without = without
            self.signin = signin
            self.trust = trust
        }
    }

    /// What an Apply sends of the start lines' sign-ins, among the lines
    /// ticked (the web's signinLines): `signin` — each line that names its
    /// sign-in unless started without, an older xbind's only where its own
    /// line was ticked; `trust` — those with their trust line ticked too;
    /// `seen` — the sign-in each line in `signin` showed on the review.
    public static func signinLines(_ c: AdminChangeSet, ticks: [Int], lines: [Int: LineSignin] = [:]) -> (signin: [Int], trust: [Int], seen: [Int: String]) {
        func item(_ n: Int) -> AdminChangeSet.Item? { c.items.indices.contains(n - 1) ? c.items[n - 1] : nil }
        let signin = ticks.filter { n in
            guard let it = item(n) else { return false }
            let l = lines[n] ?? LineSignin()
            return namesSignin(it) ? !l.without : l.signin
        }
        var seen: [Int: String] = [:]
        for n in signin { seen[n] = item(n)?.start?["signInId"]?.stringValue ?? "" }
        return (signin, signin.filter { lines[$0]?.trust == true }, seen)
    }

    /// How many of the ticked lines run on the person's saved sign-in once
    /// applied — those ``signinLines`` sends, but a line that asks for the
    /// tile's trust only with its trust line ticked. The review's footer says
    /// it beside Apply (``signinFoot``), and Apply waits again whenever it moves.
    public static func signinCount(_ c: AdminChangeSet, ticks: [Int], lines: [Int: LineSignin] = [:]) -> Int {
        signinLines(c, ticks: ticks, lines: lines).signin.filter { n in
            let asks = c.items.indices.contains(n - 1) && StartWords.truthy(c.items[n - 1].start?["signInTrust"])
            return !asks || lines[n]?.trust == true
        }.count
    }

    /// The footer's words, beside Apply, for n ticked lines on the person's sign-in.
    public static func signinFoot(_ n: Int) -> String { "\(n) of the ticked lines \(n == 1 ? "runs" : "run") on your sign-in" }

    /// An agent.start line as a single start's sheet draws it
    /// (DelegationWords.sessionRows), from xbind's `start`.
    public static func startRows(_ item: AdminChangeSet.Item) -> DelegationWords.SessionRows? {
        let s = item.start ?? .object([:])
        let tile = s["tile"] ?? .string("")
        guard let r = DelegateRequest(json: .object(["id": .string("line"), "kind": .string("session"), "tile": tile,
                                                      "preview": .object(["tile": tile, "session": s])])) else { return nil }
        return DelegationWords.sessionRows(r)
    }

    /// A plan (or a request from another person) as a row of Needs you (the
    /// web's planNeed): `danger` "delete" | "disable" | "" — a plan that
    /// disables or deletes a tile says what it asks, in the danger tone (D353);
    /// `parts` its notes, each its own fact.
    public static func planNeed(_ c: AdminChangeSet) -> (danger: String, title: String, parts: [String]) {
        let w = c.items.filter { !$0.warnings.isEmpty }.count, a = c.items.filter { $0.admin && !$0.needsAdmin }.count
        let na = c.items.filter { $0.needsAdmin && $0.result.isEmpty }.count
        let act = DangerWords.act(c)
        let title = !c.from.isEmpty ? "\(c.from) asks for \(plural(c.items.count, "admin change"))" : !act.isEmpty ? DangerWords.need(c) : "A plan of \(plural(c.items.count, "change"))"
        let note = [w > 0 ? "\(w) \(w == 1 ? "has" : "have") a warning" : "", c.from.isEmpty && a > 0 ? "\(a) \(a == 1 ? "is" : "are") an admin's" : "",
                    na > 0 ? "\(na) \(na == 1 ? "needs" : "need") an admin" : ""].filter { !$0.isEmpty }
        return (act, title, note)
    }

    /// The results' line about what was sent to, or waits for, an admin.
    public static func askedWords(_ c: AdminChangeSet) -> String {
        let asked = c.items.filter { $0.result == "asked" }.count
        let waits = c.items.filter { $0.needsAdmin && $0.result.isEmpty }.count
        return [asked > 0 ? "\(plural(asked, "line")) \(asked == 1 ? "was" : "were") sent to the workspace's admins. You are told here when one of them decides." : "",
                waits > 0 ? "\(plural(waits, "line")) \(waits == 1 ? "needs" : "need") an admin and \(waits == 1 ? "was" : "were") not applied." : ""]
            .filter { !$0.isEmpty }.joined(separator: " ")
    }

    // MARK: The person's pick of a provider (D280)

    /// The app shows and applies a plan as proposed: it has no picker. A line
    /// whose tile the person changed on the web reads `pickWeb`, and the plan
    /// sheet's footer says where a binding is changed (`appPickFoot`).
    public static let pickWeb = "changed on the web"
    public static let pickWebFoot = "A binding can be changed on the web before you apply."

    /// A line the web's review offers Change… on: xbind marks it pickable, it is
    /// a line of the person's own plan (their agent's — not a request from
    /// another person, not an undo xbind made) and not decided.
    public static func pickable(_ c: AdminChangeSet, _ item: AdminChangeSet.Item) -> Bool {
        c.plan && c.from.isEmpty && !c.agent.isEmpty && item.kind == "binding.set" && item.pickable && item.result.isEmpty
    }

    /// The word beside a line whose tile the person changed on the web ("" any other).
    public static func appPickWord(_ item: AdminChangeSet.Item) -> String { item.picked ? pickWeb : "" }

    /// The plan sheet's footer line where a line could be changed on the web ("" none).
    public static func appPickFoot(_ c: AdminChangeSet) -> String { c.items.contains { pickable(c, $0) } ? pickWebFoot : "" }
}
