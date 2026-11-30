import Foundation

// Two ways of deciding what waits that the owner asked for after a real
// task (D269) — a port of the web chrome's /vendor/agent-decide-words.js,
// held to it by the vectors native/tools/delegation-words.mjs makes
// (`decide` in start-words.json; DelegationDecideWordsTests):
//
//   - Deny with words: "Ask for changes…" beside Deny opens one field,
//     "What should change?", and "Deny and tell my agent" (quiet, like Deny)
//     sends the denial with the person's words — xbind keeps them with the
//     decision and the agent hears them as its person's. Return in the field
//     is a new line and never decides anything.
//   - Group decisions: in Needs you every row that decides has a select box;
//     with two or more selected a bar offers "Allow selected (n)" — only where
//     every one selected offers its own Allow, and each is decided exactly as
//     its row's Allow would — and "Deny selected (n)". xbind sees n ordinary
//     decisions, one at a time. A start whose Allow puts the person's saved
//     sign-in into its session is selected like any other row; the bar then
//     carries the sign-in's red warning before its Allow — how many, which
//     sign-ins, the risk — and its Allow is the acceptance for each (D268).
//
// A fact is never joined to another with "·": lists of parts, each drawn as
// an element of its own.

/// A row of Needs you as the selection reads it (the web's list rows, as
/// agent-row-words.js rows draws them) — what it decides and what its own
/// Allow sends now.
public struct DecideRow: Sendable, Equatable, Identifiable {
    public var id: String
    /// "request" | "changeset" | "retry" | "session".
    public var kind: String
    public var title: String
    /// The row's quiet decision: "Deny" | "Reject" | "" (it decides nothing).
    public var deny: String
    /// What its own Allow sends — its whole body, with how much of its text
    /// was on screen — nil where it offers none.
    public var allow: JSONValue?
    /// The text its Allow binds ("" none).
    public var text: String
    /// A follow-up allowed in place (a message, a continue): it carries no sign-in.
    public var inline: Bool
    /// The saved sign-in its Allow accepts (D268, the row's warning), "" none.
    public var signin: String
    /// An older xbind's start: the sign-in its row's own tick puts in (D267), "" none.
    public var tick: String
    /// The agent is stopped: no row offers Allow now.
    public var stopped: Bool

    public init(id: String, kind: String, title: String, deny: String, allow: JSONValue?, text: String = "", inline: Bool = false, signin: String = "",
                tick: String = "", stopped: Bool = false) {
        self.id = id
        self.kind = kind
        self.title = title
        self.deny = deny
        self.allow = allow
        self.text = text
        self.inline = inline
        self.signin = signin
        self.tick = tick
        self.stopped = stopped
    }

    /// It offers its own Allow now.
    public var offers: Bool { !stopped && allow != nil }
}

public enum DecideWords {
    /// The most a note may be, in UTF-8 bytes — xbind's bound
    /// (internal/server delegatenote.go).
    public static let noteMax = 2000

    /// The words of "Deny and tell my agent", on the sheet, a row and a plan's review.
    public enum Note {
        public static let ask = "Ask for changes…"
        public static let label = "What should change?"
        public static let hint = "Your agent gets these words with the denial, as yours, and nothing is allowed. It can ask again with the change."
        public static let deny = "Deny and tell my agent"
        public static let reject = "Reject and tell my agent"
        public static func long(_ n: Int) -> String { "\(StartWords.grouped(n)) of \(StartWords.grouped(noteMax)) bytes: make it shorter to send it" }
    }

    /// What JavaScript's `trim` takes off a text's ends: its white space and
    /// line terminators (the web reads a note so; xbind trims its own way and
    /// refuses what is still not a note).
    static func isJSTrimmed(_ c: Unicode.Scalar) -> Bool {
        switch c.value {
        case 0x09, 0x0A, 0x0B, 0x0C, 0x0D, 0x20, 0xA0, 0xFEFF, 0x2028, 0x2029: return true
        default: return c.properties.generalCategory == .spaceSeparator
        }
    }

    /// A control character xbind refuses in a note: any but a line break or a tab.
    static func isRefusedControl(_ c: Unicode.Scalar) -> Bool {
        (c.value <= 0x08) || (0x0B...0x1F).contains(c.value) || (0x7F...0x9F).contains(c.value)
    }

    /// The note a denial sends, or nil where it can't go: nothing but
    /// blanks, more than ``noteMax`` bytes, or a control character (but a
    /// line break or a tab) xbind refuses. `too`: its byte count when it is
    /// too long, for the field to say (0 otherwise).
    public static func noteOf(_ text: String) -> (note: String?, too: Int) {
        var s = Array(text.unicodeScalars)
        while let f = s.first, isJSTrimmed(f) { s.removeFirst() }
        while let l = s.last, isJSTrimmed(l) { s.removeLast() }
        let n = String(String.UnicodeScalarView(s))
        let size = n.utf8.count
        if n.isEmpty || size > noteMax || n.unicodeScalars.contains(where: isRefusedControl) { return (nil, size > noteMax ? size : 0) }
        return (n, 0)
    }

    // MARK: Group decisions

    /// The words of a selection and its bar.
    public enum Group {
        public static let select = "Select"
        public static func selectAll(_ n: Int) -> String { "Select all that can be allowed (\(n))" }
        public static func from(_ n: Int) -> String { "\(n) from one conversation" }
        public static let selectThese = "Select these"
        public static func allow(_ n: Int) -> String { "Allow selected (\(n))" }
        public static func deny(_ n: Int) -> String { "Deny selected (\(n))" }
        public static let clear = "Clear selection"
        /// Why Allow selected isn't offered for what is selected.
        public static func notAll(_ k: Int) -> String { "\(k == 1 ? "One selected is" : "\(k) selected are") not allowed from the list: Deny, or Review…" }
        public static func allowed(_ n: Int) -> String { "\(n) allowed" }
        public static func denied(_ n: Int) -> String { "\(n) denied" }
        public static func changed(_ title: String, _ why: String) -> String { "Not decided: \(title)\(why.isEmpty ? "" : " — \(why)")" }
        public static func stopped(_ n: Int) -> String { "\(n) not decided: your agent is stopped" }
        public static func gone(_ n: Int) -> String { "\(n) already decided elsewhere or withdrawn" }
        /// The bar's warning (D268, D269): the selection's starts that run on the person's sign-in.
        public static func signin(_ n: Int) -> String { "\(n) of these \(n == 1 ? "runs" : "run") on your sign-in" }
        public static func risk(_ n: Int) -> String {
            n == 1 ? StartWords.offerWords(name: "", without: "").risk
                : "Your workspace agent directs these sessions and reads what they print, so what it tells their coding agents could expose your sign-in."
        }
    }

    /// The saved sign-in a row's own Allow puts into its session — its id —
    /// or "": a start whose Start accepts the sign-in it names (D268); one an
    /// older xbind filed whose row's own tick its person ticked (`ticked`).
    /// A row that offers no Allow now carries nothing.
    public static func carries(_ row: DecideRow?, ticked: Bool = false) -> String {
        guard let row, row.offers, !row.inline else { return "" }
        if !row.signin.isEmpty { return row.signin }
        return ticked ? row.tick : ""
    }

    /// Whether a row may be selected, and for what: "allow" where it offers
    /// its Allow now and all of its text is on screen (`shown`: "send", as
    /// its Allow is held), "deny" where it decides but offers no Allow (a
    /// plan, admin changes, a start the sheet must decide); "" for a row that
    /// decides nothing, and for one whose text still needs Show all.
    public static func pickable(_ row: DecideRow, shown: String = "send") -> String {
        guard !row.deny.isEmpty else { return "" }
        guard row.offers else { return "deny" }
        return shown == "send" ? "allow" : ""
    }

    /// What a selection of `row` is held to — the decision its own Allow (or
    /// Deny) would send as the list shows it now. A row whose signature
    /// changed under its box (it lost its Allow, its body or text changed)
    /// drops out of the selection.
    public static func pickSig(_ row: DecideRow) -> String {
        guard row.offers, let body = row.allow else { return "deny" }
        return "allow\n\(body.jsonString)\n\(row.text)"
    }

    /// What "Select all that can be allowed" selects — every row that offers
    /// its own Allow now, a start on the person's sign-in among them.
    public static func selectAll(_ rows: [DecideRow], kinds: [String: String]) -> [DecideRow] { rows.filter { kinds[$0.id] == "allow" } }

    /// A run of consecutive requests filed under one conversation.
    public struct Run: Sendable, Equatable {
        /// The first row's index.
        public var start: Int
        public var count: Int
        public var ids: [String]
    }

    /// What a conversation's "Select these" selects — each row of the run that decides.
    public static func selectThese(_ run: Run, _ rows: [DecideRow], kinds: [String: String]) -> [DecideRow] {
        rows.filter { run.ids.contains($0.id) && kinds[$0.id] != nil }
    }

    /// Consecutive requests filed under one conversation of the agent's
    /// (xbind's request `session`, the conversation's handle) — each run of
    /// two or more. xbind records no turn, so a run says only that its
    /// requests come from one conversation.
    public static func groupsOf(_ rows: [DecideRow], sessionOf: (String) -> String) -> [Run] {
        var out: [Run] = []
        var run: (session: String, start: Int, count: Int, ids: [String])?
        for (i, r) in rows.enumerated() {
            let s = r.kind == "request" ? sessionOf(r.id) : ""
            if !s.isEmpty, var x = run, x.session == s, x.start + x.count == i {
                x.count += 1
                x.ids.append(r.id)
                run = x
                continue
            }
            if let x = run, x.count > 1 { out.append(Run(start: x.start, count: x.count, ids: x.ids)) }
            run = s.isEmpty ? nil : (s, i, 1, [r.id])
        }
        if let x = run, x.count > 1 { out.append(Run(start: x.start, count: x.count, ids: x.ids)) }
        return out
    }

    /// The bar's red warning (D268, D269): the selected starts whose Allow
    /// puts the person's saved sign-in into their sessions.
    public struct BarSignin: Sendable, Equatable {
        public var count: Int
        /// Each sign-in once, in the list's order.
        public var ids: [String]
        public var fact: String
        public var risk: String
        /// Moves with what it says: the bar's buttons wait again then.
        public var key: String
    }

    /// The bar over a selection.
    public struct Bar: Sendable, Equatable {
        public var count: Int
        /// "Allow selected (n)", only where every one selected offers its own Allow ("" otherwise: `why` says so).
        public var allow: String
        public var deny: String
        public var why: String
        /// The warning beside Allow selected, which makes it the acceptance for each (nil none, or no Allow selected).
        public var signin: BarSignin?
    }

    /// The bar over a selection (`selected`: the ids, in the order they were
    /// selected) — nil below two. `carriesOf(id)`: the sign-in a row's Allow
    /// puts in (``carries``).
    public static func barFor(_ rows: [DecideRow], selected: [String], kinds: [String: String], carriesOf: (String) -> String = { _ in "" }) -> Bar? {
        var ids: [String] = []
        for id in selected where !ids.contains(id) && rows.contains(where: { $0.id == id }) { ids.append(id) }
        guard ids.count >= 2 else { return nil }
        let notAllow = ids.filter { kinds[$0] != "allow" }.count
        let on = notAllow > 0 ? [] : rows.filter { ids.contains($0.id) }.map { carriesOf($0.id) }.filter { !$0.isEmpty }
        var sids: [String] = []
        for x in on where !sids.contains(x) { sids.append(x) }
        let signin = on.isEmpty ? nil : BarSignin(count: on.count, ids: sids, fact: Group.signin(on.count), risk: Group.risk(on.count),
                                                  key: "\(on.count)\n\(sids.joined(separator: " "))")
        return Bar(count: ids.count, allow: notAllow > 0 ? "" : Group.allow(ids.count), deny: Group.deny(ids.count),
                   why: notAllow > 0 ? Group.notAll(notAllow) : "", signin: signin)
    }

    /// One decision of a group, as it was answered.
    public struct Result: Sendable, Equatable {
        /// "allow" | "deny".
        public var verb: String
        public var title: String
        public var ok: Bool
        public var changed = false
        /// The agent is stopped (the refusal, or a remaining allow not sent).
        public var stopped = false
        /// Decided elsewhere or withdrawn meanwhile.
        public var gone = false
        /// xbind's words ("" none).
        public var error = ""

        public init(verb: String, title: String, ok: Bool, changed: Bool = false, stopped: Bool = false, gone: Bool = false, error: String = "") {
            self.verb = verb
            self.title = title
            self.ok = ok
            self.changed = changed
            self.stopped = stopped
            self.gone = gone
            self.error = error
        }
    }

    /// A group decision's outcome, as its parts, in the order they were sent.
    public static func outcome(_ results: [Result]) -> [String] {
        let allowed = results.filter { $0.ok && $0.verb == "allow" }.count, denied = results.filter { $0.ok && $0.verb == "deny" }.count
        let stopped = results.filter(\.stopped).count, gone = results.filter { $0.gone && !$0.ok }.count
        return ([allowed > 0 ? Group.allowed(allowed) : "", denied > 0 ? Group.denied(denied) : ""]
            + results.filter { !$0.ok && !$0.stopped && !$0.gone }.map { Group.changed($0.title, $0.error) }
            + [stopped > 0 ? Group.stopped(stopped) : "", gone > 0 ? Group.gone(gone) : ""]).filter { !$0.isEmpty }
    }
}

extension AgentNeed {
    /// What the row's own Allow sends: all of its text is on the row (it is
    /// offered only where it fits whole), so its whole length (D252, D266) —
    /// the sheet's body as it first shows. nil where it offers none.
    public var allowBody: JSONValue? {
        if let inline {
            return .object(StartWords.withSeenText(inline.body.objectValue ?? [:], onScreen: StartWords.rowSeen(text: inline.text, standing: inline.standing, all: true)))
        }
        if let allow { return RowWords.rowBody(allow) }
        return nil
    }

    /// The row as the selection reads it (D269): `stopped` — the agent is
    /// stopped, no row offers Allow.
    public func decideRow(stopped: Bool) -> DecideRow {
        DecideRow(id: id, kind: kind.rawValue, title: title, deny: deny, allow: allowBody, text: inline?.text ?? allow?.text ?? "",
                  inline: inline != nil, signin: allow?.signin?.id ?? "", tick: "", stopped: stopped)
    }
}
