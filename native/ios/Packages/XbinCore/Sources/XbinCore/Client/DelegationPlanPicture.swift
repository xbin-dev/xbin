import Foundation

/// A line of a plan as a picture (D471; docs/workspace-agent.md §The
/// review): who or what it is about, what it joins that to, and what comes
/// with it — elements, each fact once. A port of the web chrome's
/// `agent-plan-picture.js`, held to it by the vectors
/// `native/tools/delegation-words.mjs --plan-pictures` makes
/// (plan-pictures.json, DelegationPlanPictureTests); the sheet
/// (App/Shell/AgentPlanPicture.swift) draws it.
///
/// It is drawn from the line's own arguments and states, which are what
/// xbind applies. xbind's whole sentences (the line, its warnings and its
/// effects) stay one tap away, and nothing of them is dropped for want of a
/// shorter form: a warning or an effect this app doesn't recognise is shown
/// whole, and a line whose arguments it can't read is shown as xbind's
/// sentence.
public struct PlanPicture: Sendable, Equatable {
    /// One thing the line names.
    public struct Element: Sendable, Equatable {
        /// tile | net | model | power | org | person | role | value | template | repo | screen | ref.
        public var t: String
        /// The web's icon name ("" none).
        public var icon: String = ""
        public var name: String
        /// A tile's folder, before its name.
        public var dir: String = ""
        /// What belongs to the name: a port, an instance, whose it is.
        public var sub: String = ""
        /// A tile's path ("" for anything else).
        public var tile: String = ""
        /// What it is, for who asks: its whole name and a sentence ("" none).
        public var title: String = ""
        public var text: String = ""
        /// As it is said and searched: `apps/news`, `news.example.com:443`.
        public var whole: String { dir + name + sub }
    }

    /// What else happens, in a word or two.
    public struct Mark: Sendable, Equatable, Identifiable {
        /// restart | later | people | owner | beside | wait.
        public var id: String
        public var icon: String
        public var text: String
        /// xbind's own sentence of it.
        public var full: String
    }

    /// One of xbind's warnings: few words where they are known, else its own, whole.
    public struct Risk: Sendable, Equatable {
        public var tag: String
        public var icon: String
        public var text: String
        public var full: String
        public var whole: Bool
    }

    public var verb = ""
    public var icon = "pencil"
    /// The tile it is about ("" none).
    public var tile = ""
    public var from: Element?
    /// The slot, or the limit, of `from`.
    public var slot = ""
    /// What a new tile is made of.
    public var source: Element?
    /// What stood there, what stands there now, and what that goes through.
    public var was: [Element] = []
    public var to: [Element] = []
    public var through: [Element] = []
    public var role: Element?
    public var roleWas = ""
    /// …as an element, where there was one.
    public var roleBefore: Element? { roleWas.isEmpty ? nil : Element(t: "role", name: roleWas) }
    /// A limit's share of what it becomes (0 none).
    public var ratio = 0.0
    /// xbind's sentence, where the line can't be drawn ("" else).
    public var plain = ""
    /// Its few letters in the contents.
    public var label = ""
    public var facts: [String] = []
    public var marks: [Mark] = []
    /// What xbind says that the picture says already.
    public var more: [String] = []
    /// Before and after are to be shown: the picture doesn't say them.
    public var states = false
    /// xbind's sentence of the line, always.
    public var said = ""
    public var risks: [Risk] = []

    // MARK: The line

    typealias Item = AdminChangeSet.Item

    /// The line as elements.
    public init(_ item: AdminChangeSet.Item, in set: AdminChangeSet) {
        let drawn = Draw.line(item, set)
        self = drawn ?? PlanPicture()
        said = item.line.isEmpty ? item.kind : item.line
        if drawn == nil {
            verb = DelegationWords.kindTag(item.kind)
            plain = said
            states = true
        }
        if label.isEmpty { label = DelegationWords.kindTag(item.kind) }
        let wait = Effects.waiting(item.effects)
        if let wait { marks.append(wait.mark) }
        for e in item.effects {
            if let wait, wait.all.contains(e) { continue }
            if let m = Effects.mark(e) { marks.append(m) } else if drawn != nil, Effects.said(e) { more.append(e) } else { facts.append(e) }
        }
        // (the two states side by side only where the picture doesn't say them)
        states = states && (item.before != nil || item.after != nil)
        risks = item.warnings.map(Self.risk)
    }

    init() {}

    // MARK: The contents

    /// A plan of this many lines gets its contents listed at the top.
    public static let contentsFrom = 3

    /// What one tile's part of the plan is: a line each, in the plan's order.
    public struct Contents: Sendable, Equatable, Identifiable {
        public struct Step: Sendable, Equatable, Identifiable {
            public var n: Int
            public var icon: String
            public var label: String
            public var verb: String
            public var said: String
            /// on | off | no (it can't be ticked), or a decided line's result.
            public var state: String
            public var risks: [String]
            public var admin: Bool
            public var id: Int { n }
        }
        /// "" for the lines about no tile.
        public var tile: String
        public var name: String
        public var dir: String
        public var steps: [Step]
        public var id: String { tile }
    }

    /// The plan by what it is about: a row for each tile, in the order the
    /// plan first names them, and one for what is about none.
    public static func contents(_ set: AdminChangeSet, ticks: [Int] = []) -> [Contents] {
        var rows: [Contents] = []
        for it in set.items {
            let p = PlanPicture(it, in: set), k = p.tile
            if !rows.contains(where: { $0.tile == k }) {
                let cut = Ref.cut(k)
                rows.append(Contents(tile: k, name: k.isEmpty ? "The workspace" : cut.name, dir: cut.dir, steps: []))
            }
            let state = !it.result.isEmpty ? it.result : PlanWords.lineState(it) != .ok ? "no" : ticks.contains(it.n) ? "on" : "off"
            let i = rows.firstIndex { $0.tile == k }!
            rows[i].steps.append(.init(n: it.n, icon: p.icon, label: p.label, verb: p.verb, said: p.said, state: state, risks: p.risks.map(\.text), admin: it.admin || it.needsAdmin))
        }
        return rows
    }

    /// A step's state in words, as it is said.
    public static func stateWords(_ state: String) -> String {
        switch state {
        case "on": return "Ticked"
        case "off": return "Not ticked"
        case "no": return "Can’t be ticked"
        default: return state
        }
    }

    // MARK: What stands behind it

    /// One thing the card's Details say: what an element is, or xbind's own
    /// sentence where the card has few words for it (what the web shows on
    /// hover).
    public struct Detail: Sendable, Equatable {
        /// The web's icon name, or "admin": whose rights it takes.
        public var icon: String
        /// "" | warn | danger.
        public var tone = ""
        /// A tile's path, for its icon ("" none).
        public var tile = ""
        public var title = ""
        public var text = ""
    }

    /// The line behind its picture: xbind's whole sentence with what the
    /// picture says already, its whole warnings, what each element is, its
    /// effects, whose rights it takes and which lines hang on it. `mode`: a
    /// start line's, whose sentence the card has as a tag.
    public func details(_ item: AdminChangeSet.Item, in set: AdminChangeSet, mode: String = "") -> [Detail] {
        var out: [Detail] = []
        func add(_ d: Detail) { if !out.contains(where: { $0.title == d.title && $0.text == d.text }) { out.append(d) } }
        if plain.isEmpty, !said.isEmpty { add(Detail(icon: icon, title: said)) }
        for m in more { add(Detail(icon: icon, text: m)) }
        for r in risks where !r.whole { add(Detail(icon: r.icon, tone: "danger", text: r.full)) }
        let elements = [from, source].compactMap { $0 } + was + to + through + [role].compactMap { $0 }
        for e in elements where !e.title.isEmpty { add(Detail(icon: e.icon, tile: e.tile, title: e.title, text: e.text)) }
        for m in marks { add(Detail(icon: m.icon, title: m.full.contains(m.text) ? "" : m.text, text: m.full)) }
        if !mode.isEmpty { add(Detail(icon: "agent", text: mode)) }
        let notes = set.plan ? PlanWords.lineNotes(set, item: item) : (tag: "", needs: "", neededBy: "", why: "")
        if !notes.tag.isEmpty { add(Detail(icon: "admin", tone: "warn", text: notes.why.isEmpty ? "Takes an admin’s rights" : notes.why)) }
        for n in [notes.needs, notes.neededBy] where !n.isEmpty { add(Detail(icon: "link", text: n)) }
        return out
    }

    // MARK: Warnings

    /// A warning in few words where the picture already says the rest.
    public static func risk(_ w: String) -> Risk {
        let x = DelegationWords.warning(w)
        let tag = x.tag == "WARNING" && !w.hasPrefix("WARNING:") ? "" : x.tag
        let known = Warnings.short.first { $0.tag == tag && $0.re.matches(x.text) }?.words
        let holds = tag.isEmpty ? Warnings.holds.match(x.text)?[1] : nil
        let own = tag == "EGRESS" && x.text.hasPrefix("the sandboxes ") ? "its sandboxes: " : ""
        let text = known.map { own + $0 } ?? holds.map { "can ask it to use what it holds: \($0)" } ?? x.text
        return Risk(tag: x.tag, icon: x.icon, text: text, full: x.text, whole: text == x.text)
    }
}

// MARK: - Patterns

/// A pattern as the web's: `.` takes a line's end too, `\z` is the end.
private struct Pattern: @unchecked Sendable {
    private let re: NSRegularExpression
    init(_ pattern: String) { re = try! NSRegularExpression(pattern: pattern, options: [.dotMatchesLineSeparators]) } // (a literal of this file)

    /// The groups of its first match ("" for one that took no part); nil none.
    func match(_ s: String) -> [String]? {
        guard let m = re.firstMatch(in: s, range: NSRange(s.startIndex..., in: s)) else { return nil }
        return (0..<m.numberOfRanges).map { i in Range(m.range(at: i), in: s).map { String(s[$0]) } ?? "" }
    }
    func matches(_ s: String) -> Bool { match(s) != nil }
}

private enum Warnings {
    /// xbind's warnings in few words, where the picture already says the rest: its tag, its sentence, the words.
    static let short: [(tag: String, re: Pattern, words: String)] = [
        ("EGRESS", Pattern("^(.*) can reach the whole internet — and send anything it can read there\\z"), "can send what it reads to any site"),
        ("EGRESS", Pattern("^(.*) can reach .+ on the internet — and send anything it can read there\\z"), "can send what it reads there"),
        ("EGRESS", Pattern("^(.*) can reach .+ on this machine's local network\\z"), "reaches into your local network"),
        ("EGRESS", Pattern("^(.*) can reach every network in .+, as that is set now and as it is changed later\\z"), "reaches whatever is added to it later"),
        ("EGRESS", Pattern("^(.*)'s traffic goes out through .+, wherever that tile sends it\\z"), "its traffic goes wherever that tile sends it"),
        ("PUBLIC", Pattern("^anyone who can reach .+ — without signing in to this workspace\\z"), "open to anyone, with no sign-in"),
        ("OPEN PORT", Pattern("^.+ anyone who can reach that port reaches it, with no sign-in\\z"), "open to anyone who reaches the port, with no sign-in"),
        ("SPEND", Pattern("^.+'s calls to the LLM connector spend the workspace's LLM quota, on the models the connector serves — and send them whatever .+ sends\\z"), "spends the workspace’s LLM quota"),
        ("TERMINAL", Pattern("^.+ can run code in .+ and change it — and every tile inside it — and with it everything those tiles can reach\\z"), "can run and change its code, and use all it reaches"),
        ("WRITE", Pattern("^.+ can change .+'s code — and every tile inside it; that code runs with everything those tiles can reach\\z"), "can change its code, and so use all it reaches"),
        ("SCAFFOLD", Pattern("^.+ is part of this workspace's own chrome — .+ updating it changes what everyone here sees\\z"), "changes what everyone here sees"),
        ("", Pattern("^terminal level lets them run code in .+ and change it — and every tile inside it\\z"), "they can run and change its code, and every tile inside it"),
        ("", Pattern("^write level lets them change .+'s code — and every tile inside it\\z"), "they can change its code, and every tile inside it"),
    ]
    static let holds = Pattern("^.+? holds (.+): whatever its API does with that, .+ can now ask it to do\\z")
}

// MARK: - Effects

private enum Effects {
    /// An effect as a mark of few words; nil: it is none.
    static let marks: [(re: Pattern, mark: @Sendable ([String]) -> (id: String, icon: String, text: String))] = [
        (Pattern("^.+'s backend restarts\\z"), { _ in ("restart", "refresh", "restarts") }),
        (Pattern("^.+'s backend may restart\\z"), { _ in ("restart", "refresh", "may restart") }),
        (Pattern("^.+'s backend rebuilds and restarts\\z"), { _ in ("restart", "refresh", "rebuilds and restarts") }),
        (Pattern("^it applies when .+'s backend next starts\\z"), { _ in ("later", "clock", "from its next start") }),
        (Pattern("^the ([0-9]+) member\\(s\\) of .+ (?:get|lose) .+\\z"), { m in ("people", "people", m[1] == "1" ? "1 person" : "\(m[1]) people") }),
    ]
    static func mark(_ e: String) -> PlanPicture.Mark? {
        for (re, f) in marks {
            guard let m = re.match(e) else { continue }
            let x = f(m)
            return .init(id: x.id, icon: x.icon, text: x.text, full: e)
        }
        return nil
    }

    /// What the picture says already.
    static let told = [
        Pattern("^.+'s code, and everyone who can change it, can (?:use|call) .+\\z"), Pattern("^.+ may use up to .+ of .+ \\(now .+\\)\\z"),
        Pattern("^.+ can no longer use .+ as .+\\z"), Pattern("^they can use .+ — their own entry, which overrides .+\\z"), Pattern("^they are excluded from .+\\z"),
        Pattern("^it starts with nothing bound, and with no access to another tile\\z"),
        Pattern("^What runs is this line's coding agent, model and mode\\. To run others, .+\\z"), Pattern("^Its tiles: .+\\z"), // (a start on several: its rows name them)
    ]
    static func said(_ e: String) -> Bool { told.contains { $0.matches(e) } }

    /// What xbind says of a line that waits for a tile to declare its end
    /// (D279, D336): the first sentence is the mark, the rest stands behind it.
    static let wait = Pattern("^applies once (.+); nothing is bound until then\\z")
    static let waits = [
        wait, Pattern("^xbin applies it by itself, as you, when .+ — and only that: .+, and you are told\\z"), Pattern("^it waits at most [0-9]+ hours after you apply this plan, then lapses\\z"),
        Pattern("^it is applied as you, with an admin's rights, only if you still have them then\\z"),
        Pattern("^once bound: .+'s backend restarts, and its code, and everyone who can change it, can call .+ as .+\\z"),
    ]
    static func waiting(_ effects: [String]) -> (all: [String], mark: PlanPicture.Mark)? {
        guard let first = effects.lazy.compactMap({ wait.match($0) }).first else { return nil }
        let all = effects.filter { e in waits.contains { $0.matches(e) } }
        return (all, .init(id: "wait", icon: "clock", text: "waits until \(first[1])", full: all.map { $0.prefix(1).uppercased() + $0.dropFirst() }.joined(separator: ". ") + "."))
    }
}

// MARK: - What a reference names

private enum Ref {
    typealias Element = PlanPicture.Element

    /// Folder and name.
    static func cut(_ path: String) -> (dir: String, name: String) {
        guard let i = path.lastIndex(of: "/") else { return ("", path) }
        return (String(path[...i]), String(path[path.index(after: i)...]))
    }

    static let tilePath = Pattern("^[^:\\s]+/[^:\\s]+\\z")
    static func isTile(_ ref: String) -> Bool { tilePath.matches(ref) }

    private static func nums(_ ns: [Int]) -> String {
        let s = ns.map(String.init)
        return s.count < 2 ? s.joined() : "\(s.dropLast().joined(separator: ", ")) and \(s[s.count - 1])"
    }

    /// The tile a tile.create or tile.import line makes.
    static func made(_ it: AdminChangeSet.Item) -> String {
        let after = it.afterValue?["tile"]?.stringValue ?? ""
        return after.isEmpty ? it.args?[it.kind == "tile.create" ? "path" : "name"]?.stringValue ?? "" : after
    }

    /// The tiles a line is about, by its own arguments.
    static func tiles(of it: AdminChangeSet.Item) -> [String] {
        let a = it.args
        let refs = [a?["component"], a?["tile"], a?["path"], a?["from"], a?["target"], a?["provider"]] + (a?["providers"]?.arrayValue ?? []).map { $0 } + [it.start?["tile"]]
        return refs.map { String(($0?.stringValue ?? "").prefix { $0 != "#" }) }.filter(isTile)
    }

    /// A tile, its folder apart from its name, and which other lines are about it.
    static func tile(_ ref: String, _ set: AdminChangeSet, _ n: Int) -> Element {
        let parts = ref.split(separator: "#", omittingEmptySubsequences: false).map(String.init)
        let path = parts.first ?? "", instance = parts.count > 1 ? parts[1] : ""
        let maker = set.items.first { ["tile.create", "tile.import"].contains($0.kind) && made($0) == path }
        let also = set.items.filter { $0.n != n && $0.n != maker?.n && tiles(of: $0).contains(path) }.map(\.n)
        let text = [maker.map { $0.n != n ? "New: line \($0.n) makes it." : "" } ?? "", also.isEmpty ? "" : "Also in line \(nums(also))."].filter { !$0.isEmpty }.joined(separator: " ")
        let c = cut(path)
        return Element(t: "tile", icon: "window", name: c.name, dir: c.dir, sub: instance.isEmpty ? "" : "#\(instance)", tile: path, title: path, text: text)
    }

    private static let ports = ["22": "SSH", "25": "mail", "53": "DNS", "80": "HTTP", "443": "HTTPS", "465": "mail", "587": "mail", "993": "mail", "3306": "MySQL", "5432": "PostgreSQL", "6379": "Redis"]
    private static let hostPort = Pattern("^(\\[[^\\]]+\\]|[^:]+)(?::([0-9]+))?\\z")

    /// One rule of internet:… or lan:…: a host, a glob, an address or a range, and its port.
    private static func host(_ rule: String, lan: Bool) -> Element {
        let m = hostPort.match(rule), name = m?[1] ?? rule, port = m?[2] ?? ""
        let what = name.hasPrefix("*.") ? "Every name under \(name.dropFirst(2))" : name.contains("/") ? "A range of addresses" : lan ? "On this server’s local network" : "On the internet"
        let known = ports[port].map { " (\($0))" } ?? ""
        return Element(t: "net", icon: lan ? "network" : "globe", name: name, sub: port.isEmpty ? "" : ":\(port)", title: name,
                       text: "\(what), \(port.isEmpty ? "any port" : "port \(port)\(known) only").")
    }
    private static func hosts(_ rules: Substring, lan: Bool) -> [Element] {
        rules.split(separator: ",").map { host($0.trimmingCharacters(in: .whitespacesAndNewlines), lan: lan) }
    }

    /// What a binding or a grant names: one element, or one for each host of a network rule.
    static func elements(_ ref: String, _ set: AdminChangeSet, _ n: Int) -> [Element] {
        func one(_ t: String, _ icon: String, _ name: String, _ title: String, _ text: String) -> [Element] { [Element(t: t, icon: icon, name: name, title: title, text: text)] }
        switch ref {
        case "internet": return one("net", "globe", "the whole internet", "The whole internet", "Any host, any port.")
        case "none": return one("net", "lock", "no network", "No network", "It reaches nothing outside its own sandbox.")
        case "org": return one("net", "org", "its org’s networks", "Its org’s networks", "The network sets of the org that owns the tile, as they are set now and later.")
        case "personal": return one("net", "person", "its owner’s networks", "Its owner’s networks", "The personal network sets of the tile’s owner, as they are set now and later.")
        case "xbin:llm": return one("model", "bolt", "LLM connector", "The workspace’s LLM connector", "The models this workspace offers its tiles, on the workspace’s own keys and quota.")
        case "runtime": return one("net", "server", "xbin’s own address", "xbin’s own address", "Served by xbin itself, where people open this workspace.")
        default: break
        }
        if ref.hasPrefix("internet:") { return hosts(ref.dropFirst(9), lan: false) }
        if ref.hasPrefix("lan:") { return hosts(ref.dropFirst(4), lan: true) }
        if ref.hasPrefix("set:") { let s = String(ref.dropFirst(4)); return one("net", "network", s, "Network set \(s)", "The networks in this set, as it is set now and later.") }
        if ref.hasPrefix("cap:") { let s = String(ref.dropFirst(4)); return one("power", "shield", s, "The power \(s)", "A right over the workspace or the server, beyond a tile’s own sandbox.") }
        if isTile(ref) { return [tile(ref, set, n)] }
        return one("ref", "link", ref, ref, "")
    }

    /// What the contents call it: a tile by its name, a power by its own.
    static func tail(_ ref: String) -> String { isTile(ref) ? cut(ref).name : ref.hasPrefix("cap:") ? String(ref.dropFirst(4)) : ref }

    static func value(_ name: String, icon: String = "") -> Element {
        let suffix = " (the default)"
        return name.hasSuffix(suffix) ? Element(t: "value", icon: icon, name: String(name.dropLast(suffix.count)), sub: ", the default") : Element(t: "value", icon: icon, name: name)
    }
    static func org(_ id: String) -> Element { Element(t: "org", icon: "org", name: id, title: "The org \(id)") }
    static func repo(_ source: String) -> Element { Element(t: "repo", icon: "branch", name: source, title: source, text: "The git repository its code comes from.") }
    static func role(_ role: String) -> Element { Element(t: "role", name: role, title: "The role \(role)", text: "What the tile lets a caller of this role do is its own to say.") }
    private static let levels = ["read": "Open and use it.", "write": "Use it and change its code.", "terminal": "Use it, change its code and run commands in it.", "none": "Kept out, whatever their orgs give."]
    static func level(_ level: String) -> Element {
        Element(t: "role", name: level == "none" ? "excluded" : level, title: level == "none" ? "Excluded" : "Level \(level)", text: levels[level] ?? "")
    }
}

// MARK: - The kinds

/// Each kind's drawing; nil: the line is xbind's sentence.
private enum Draw {
    typealias Item = AdminChangeSet.Item
    typealias Element = PlanPicture.Element

    /// What stood there before, where something did.
    private static let nothing = Pattern("^(no access|not bound|not shared|nothing at |not installed|runs its own code)")
    private static func wasText(_ it: Item) -> String { it.before.map { nothing.matches($0) ? "" : $0 } ?? "" }

    /// The text after the first `sep` ("" none), and that up to the last `end`.
    private static func after(_ s: String, _ sep: String) -> String { s.range(of: sep, options: .literal).map { String(s[$0.upperBound...]) } ?? "" }
    private static func between(_ s: String, _ a: String, _ b: String) -> String {
        let t = after(s, a)
        return t.range(of: b, options: [.literal, .backwards]).map { String(t[..<$0.lowerBound]) } ?? ""
    }
    private static func some(_ s: String) -> [String] { s.isEmpty ? [] : [s] }

    static func line(_ it: Item, _ set: AdminChangeSet) -> PlanPicture? {
        func a(_ k: String) -> String { it.args?[k]?.stringValue ?? "" }
        func tile(_ path: String) -> Element { Ref.tile(path, set, it.n) }
        var p = PlanPicture()
        /// The line is about one tile, which it changes in itself.
        func about(_ path: String, _ verb: String, _ icon: String, _ label: String) {
            p.verb = verb
            p.icon = icon
            p.tile = path
            p.from = tile(path)
            p.label = label
        }
        switch it.kind {
        case "grant.add", "grant.revoke":
            let from = a("from"), target = a("target")
            guard !from.isEmpty, !target.isEmpty else { return nil }
            let add = it.kind == "grant.add", what = Ref.elements(target, set, it.n)
            about(from, add ? "Allow" : "Take away", "key", Ref.tail(target))
            p.from = Ref.elements(from, set, it.n).first
            if add { p.to = what } else { p.was = what }
            p.role = a("role").isEmpty ? nil : Ref.role(a("role"))
            if add { p.roleWas = wasText(it) }
        case "binding.set", "binding.remove":
            return binding(it, set, remove: it.kind == "binding.remove")
        case "org.share":
            let org = a("org"), level = a("level")
            guard !org.isEmpty, !a("tile").isEmpty else { return nil }
            about(a("tile"), level.isEmpty ? "Stop sharing" : "Share", "org", org)
            if level.isEmpty {
                p.was = [Ref.org(org)]
            } else {
                p.to = [Ref.org(org)]
                p.role = Ref.level(level)
                p.roleWas = drop(prefix: "shared at ", wasText(it))
            }
        case "access.set":
            guard !a("tile").isEmpty, !a("user").isEmpty else { return nil }
            about(a("tile"), "Access", "person", "access")
            // who it is: xbind's account id, and the name that account gave itself beside it
            let named = named.match(it.line), id = named?[1] ?? unnamed.match(it.line)?[1] ?? a("user"), own = named?[2] ?? ""
            p.from = Element(t: "person", icon: "person", name: id, sub: own.isEmpty ? "" : " \(own)", title: own.isEmpty ? id : "\(own) (\(id))", text: "The account this is about.")
            p.to = [tile(a("tile"))]
            p.role = a("level").isEmpty ? Ref.value(some(it.after ?? "").first ?? "own entry removed") : Ref.level(a("level"))
            p.roleWas = drop(suffix: " by their own entry", wasText(it))
        case "limits.set":
            guard !a("tile").isEmpty, !a("kind").isEmpty else { return nil }
            let said = between(it.line, "\(a("tile"))'s ", " limit to "), what = said.isEmpty ? a("kind") : said
            about(a("tile"), "Raise limit", "gauge", what)
            p.slot = what
            p.was = some(wasText(it)).map { Ref.value($0) }
            let next = [it.after ?? "", after(it.line, " limit to "), it.args?["value"]?.stringValue ?? it.args?["value"]?.jsonString ?? ""].first { !$0.isEmpty } ?? ""
            p.to = [Ref.value(next)]
            if let now = it.beforeValue?["value"]?.doubleValue, let then = (it.afterValue?["value"] ?? it.args?["value"])?.doubleValue, now > 0, then > now {
                p.ratio = ((now / then) * 1000).rounded() / 1000
            }
        case "tile.create":
            guard !a("path").isEmpty else { return nil }
            about(a("path"), "Create", "plus", "new")
            if !a("template").isEmpty {
                let name = between(it.line, "from the template ", " (")
                p.source = Element(t: "template", icon: "copy", name: name.isEmpty ? a("template") : name, title: "The template \(a("template"))", text: "The new tile starts as a copy of it.")
            }
            let whose = drop(prefix: "a new tile, ", it.afterSaid)
            if !whose.isEmpty { p.marks = [.init(id: "owner", icon: whose.hasPrefix("yours") ? "person" : "org", text: whose, full: "Who the new tile belongs to")] }
        case "tile.import":
            guard !a("source").isEmpty else { return nil }
            let path = Ref.made(it), source = it.afterValue?["source"]?.stringValue ?? ""
            about(path, "Import", "download", "import")
            if path.isEmpty { p.from = nil }
            p.source = Ref.repo(source.isEmpty ? a("source") : source)
            p.facts = some(after(it.line, " — it "))
        case "import.update":
            guard !a("tile").isEmpty else { return nil }
            about(a("tile"), "Update", "refresh", "update")
            versions(it, told: false, &p)
        case "import.settings":
            let what = a("tile").isEmpty ? "" : after(it.line, "\(a("tile")): ")
            guard !what.isEmpty else { return nil }
            about(a("tile"), "Updates", "settings", "updates")
            p.facts = [what]
        case "import.attach":
            guard !a("tile").isEmpty, !a("source").isEmpty else { return nil }
            about(a("tile"), "Follow", "branch", "follow")
            p.to = [Ref.repo(a("source"))]
            p.facts = some(after(it.line, ", pinned to ")).map { "pinned to \($0)" }
        case "import.detach":
            guard !a("tile").isEmpty else { return nil }
            about(a("tile"), "Stop following", "branch", "stop following")
            let repo = between(it.line, " stops following ", "; ")
            p.was = [Ref.value(repo.isEmpty ? "its repository" : repo, icon: "branch")]
            p.facts = some(after(it.line, "; "))
        case "builtin.update":
            guard let path = (inBrackets.match(it.line) ?? inTiles.match(it.line))?[1] else { return nil }
            about(path, it.line.hasPrefix("Install ") ? "Install" : "Update", "refresh", "update")
            versions(it, told: true, &p)
            p.facts = some(after(it.line, ": "))
        case "agent.start":
            let path = it.start?["tile"]?.stringValue ?? "", on = path.isEmpty ? a("tile") : path
            guard !on.isEmpty else { return nil }
            about(on, "Start agent", "agent", "agent")
        case "tile.disable":
            guard !a("tile").isEmpty else { return nil }
            about(a("tile"), "Switch off", "power", "switch off")
        case "tile.delete":
            guard !a("tile").isEmpty else { return nil }
            about(a("tile"), "Delete", "trash", "delete")
        case "screen.new": return screen(it, "New", label: "new screen")
        case "screen.layout": return screen(it, "Arrange", label: "screen")
        case "screen.set": return screen(it, "Change", label: "screen")
        default: return nil
        }
        return p
    }

    private static let named = Pattern("^(\\S+) — “(.*?)”: "), unnamed = Pattern("^(\\S+): ")
    private static let inBrackets = Pattern("\\(([^()\\s]+/[^()\\s]+)\\)"), inTiles = Pattern("\\b(tiles/[^\\s:]+)")
    private static func drop(prefix: String, _ s: String) -> String { s.hasPrefix(prefix) ? String(s.dropFirst(prefix.count)) : s }
    private static func drop(suffix: String, _ s: String) -> String { s.hasSuffix(suffix) ? String(s.dropLast(suffix.count)) : s }

    // what reads as one element: v1.3.0, a commit
    private static let word = Pattern("^\\S{1,40}\\z"), digit = Pattern("[0-9]")
    private static func isVersion(_ t: String) -> Bool { word.matches(t) && digit.matches(t) }

    /// From one version to another; states that are no versions are said as
    /// xbind says them, both sides — or, where the line says it all (`told`),
    /// behind it.
    private static func versions(_ it: Item, told: Bool, _ p: inout PlanPicture) {
        let b = drop(prefix: "runs ", it.before ?? ""), a = drop(prefix: "runs ", it.after ?? "")
        if !isVersion(a) || (!b.isEmpty && !nothing.matches(b) && !isVersion(b)) {
            if told { p.more = [b, a].filter { !$0.isEmpty } } else { p.states = true }
            return
        }
        p.was = isVersion(b) ? [Ref.value(b)] : []
        p.to = [Ref.value(a)]
    }

    // a screen's line: its name, whose it is, what changes on it — a line that names more than one (a rename) is xbind's sentence
    private static let screenLine = Pattern("^([^“”]*)“([^“”]*)”([^“”]*?)(?:: ([^“”]*))?\\z")
    private static let your = Pattern("\\byour\\b"), phoneWord = Pattern("\\bphone\\b")
    private static func screen(_ it: Item, _ verb: String, label: String) -> PlanPicture? {
        guard let m = screenLine.match(it.line) else { return nil }
        let rest = m[3].trimmingCharacters(in: .whitespacesAndNewlines), yours = your.matches(m[1]), phone = phoneWord.matches(m[1])
        // "Make your screen “Home” Tiled (it is a Canvas now)": what follows the name is the change; of an org's, its sentence
        let mode = m[1].hasPrefix("Make ") ? rest : ""
        if !mode.isEmpty, !yours { return nil }
        let whose = !mode.isEmpty || (rest.isEmpty && yours) ? "yours" : rest
        var p = PlanPicture()
        p.verb = verb == "Arrange" ? verb : "\(verb)\(phone ? " phone" : "") screen"
        p.icon = "grid"
        p.label = label
        p.from = Element(t: "screen", icon: "grid", name: m[2], sub: whose.isEmpty ? "" : " \(whose)", title: "The \(phone ? "phone screen" : "screen") \(m[2])")
        p.facts = some(mode) + some(m[4])
        p.states = mode.isEmpty
        return p
    }

    // MARK: Bindings

    private struct Entry: Hashable {
        var provider = "", host = "", zone = "", listen = ""
        init(provider: String = "", host: String = "", zone: String = "", listen: String = "") {
            (self.provider, self.host, self.zone, self.listen) = (provider, host, zone, listen)
        }
        init(_ j: JSONValue) {
            self.init(provider: j["provider"]?.stringValue ?? "", host: j["host"]?.stringValue ?? "", zone: j["zone"]?.stringValue ?? "", listen: j["listen"]?.stringValue ?? "")
        }
    }

    /// Where a binding is reached, and through what — or what it is bound to.
    private static func entries(_ bs: [Entry], _ set: AdminChangeSet, _ n: Int) -> (to: [Element], through: [Element]) {
        var to: [Element] = [], through: [Element] = []
        for b in bs {
            let at: Element? = !b.host.isEmpty ? Element(t: "net", icon: "globe", name: b.host, title: b.host, text: "A public address of this workspace.")
                : !b.zone.isEmpty ? Element(t: "net", icon: "globe", name: b.zone, title: "Every name matching \(b.zone)", text: "Public addresses of this workspace.")
                : !b.listen.isEmpty ? Element(t: "net", icon: "plug", name: b.listen, title: "Port \(b.listen)", text: "Opened on this server itself.") : nil
            if let at {
                to.append(at)
                if !b.provider.isEmpty { through += Ref.elements(b.provider, set, n) }
            } else {
                to += Ref.elements(b.provider, set, n)
            }
        }
        return (to, through)
    }

    private static func binding(_ it: Item, _ set: AdminChangeSet, remove: Bool) -> PlanPicture? {
        guard let a = it.args, let tile = a["component"]?.stringValue, let slot = a["slot"]?.stringValue, !tile.isEmpty, !slot.isEmpty else { return nil }
        let refs = ((a["providers"]?.arrayValue ?? []) + [a["provider"] ?? .null]).compactMap(\.stringValue).filter { !$0.isEmpty }
        let route = Entry(host: a["host"]?.stringValue ?? "", zone: a["zone"]?.stringValue ?? "", listen: a["listen"]?.stringValue ?? "")
        let asked = refs.isEmpty ? (route == Entry() ? [] : [route]) : refs.map { Entry(provider: $0, host: route.host, zone: route.zone, listen: route.listen) }
        let was = (it.beforeValue?["binding"]?.arrayValue ?? []).map { Entry($0) }, stays = Set((it.afterValue?["binding"]?.arrayValue ?? []).map { Entry($0) })
        let gone = was.filter { !stays.contains($0) }, kept = was.filter { stays.contains($0) }
        var p = PlanPicture()
        p.icon = "link"
        p.tile = tile
        p.from = Ref.tile(tile, set, it.n)
        p.slot = slot
        p.label = slot
        if remove {
            p.verb = "Unbind"
            p.was = entries(gone.isEmpty ? asked : gone, set, it.n).to
            return p
        }
        guard !asked.isEmpty else { return nil }
        let add = StartWords.truthy(a["add"]), now = entries(asked, set, it.n)
        p.verb = add ? "Also bind" : "Bind"
        p.was = entries(gone, set, it.n).to
        p.to = now.to
        p.through = now.through
        if add, !kept.isEmpty {
            p.marks = [.init(id: "beside", icon: "plus", text: "beside \(kept.count) more", full: "It stays bound to \(entries(kept, set, it.n).to.map(\.whole).joined(separator: ", "))")]
        }
        return p
    }
}
