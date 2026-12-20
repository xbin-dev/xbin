import Foundation

// What the app's chrome for the workspace agent says, and the rules it
// decides by — a port of the web chrome's /vendor/agent-chrome-words.js
// (D232), so the app and the dock say the same things from the same
// answers of xbind (D233). Pure; DelegationWordsTests holds it to the JS
// with vectors made by native/tools/delegation-words.mjs.
//
// Everything is said from xbind's own reading: a request's `preview`, a
// change set's `line` / `before` / `after` / `warnings` / `blocked`, the
// audit rows. The agent's own text (`summary`, `why`, a set's `title`) is
// never mixed into a sentence: the views quote it, labelled as unchecked.

/// The design's recommendations where the owner has not decided otherwise
/// (the UX plan's open questions) — the web's `CHOICES`, and the app's own.
public enum AgentChoices {
    /// Allow is not armed before this long after the sheet is fully shown.
    public static let armSeconds: Double = 0.6
    /// A standing choice's default duration: until taken back for the exact
    /// action, one hour for the whole tile (Q5).
    public static func duration(for choice: GrantChoice.ID) -> String { choice == .tile ? "hour" : "always" }
    /// A change with a warning starts unticked (Q7).
    public static let warnedStartUnticked = true
    /// While paused the composer is off: one meaning for pause (Q10).
    public static let typeWhilePaused = false
    /// "An admin can fix this: A or B" (Q15).
    public static let adminsNamed = 2
    // The app's own (D233):
    /// The agent opens as a sheet, large first (Q1); medium keeps the tile usable.
    public static let sheetOpensLarge = true
    /// An iPad shows it as a trailing column — no sidebar is built for it (Q2).
    public static let iPadColumnFraction: Double = 0.4
    /// The wider grant and applying admin changes ask Face ID, as a local
    /// gate: it never counts as the server's recent sign-in (Q4).
    public static let biometricsForWider = true
    public static let biometricsForAdminChanges = true
    /// From the lock screen: Review and Deny only (Q3) — notification
    /// actions are not part of this stage.
    public static let allowFromLockScreen = false
}

/// When a control that grants or widens may be pressed (the web chrome's
/// arming rule, docs/protocol/delegation.md §The chrome): not for
/// ``AgentChoices/armSeconds`` after it appears, and not while something
/// covers it or the app is not in front. Pure: the view keeps the timer.
public struct ArmingClock: Sendable, Equatable {
    /// When what it guards was last shown, uncovered, with the app in
    /// front; nil while it is covered or the app is elsewhere.
    public private(set) var since: Date?

    public init() {}

    /// It appeared, was uncovered, the app came back, or what the control
    /// means changed: the wait starts again.
    public mutating func shown(at now: Date) { since = now }
    /// Something covers it, or the app left the front.
    public mutating func covered() { since = nil }

    public func isArmed(at now: Date, delay: Double = AgentChoices.armSeconds) -> Bool {
        guard let since else { return false }
        return now.timeIntervalSince(since) >= max(delay, AgentChoices.armSeconds)
    }

    /// How long until it arms (0: armed; nil: never while covered).
    public func remaining(at now: Date, delay: Double = AgentChoices.armSeconds) -> Double? {
        guard let since else { return nil }
        return max(0, max(delay, AgentChoices.armSeconds) - now.timeIntervalSince(since))
    }
}

/// What WIDENS what the agent may do — the controls that are armed like
/// Allow. Narrowing is never held up.
public enum AgentWidening {
    /// Choosing a grant: once < always this exact action < every change.
    public static func widens(from: GrantChoice.ID, to: GrantChoice.ID) -> Bool { rank(to) > rank(from) }
    private static func rank(_ c: GrantChoice.ID) -> Int {
        switch c {
        case .once: return 0
        case .call, .tool: return 1
        case .tile: return 2
        }
    }

    /// A standing approval's duration: "until I take it back" is wider than
    /// "for one hour".
    public static func widens(fromDuration a: String, toDuration b: String) -> Bool { a != "always" && b == "always" }

    /// Starting tile agents: "allow" (without asking) is wider than "ask".
    public static func widens(fromStart a: String, toStart b: String) -> Bool { a != "allow" && b == "allow" }

    /// A switch that gives the agent more when on (the admin opt-in, other
    /// tiles' APIs) — or when off (`widerWhenOn: false`: "its model only, no
    /// internet").
    public static func widens(from a: Bool, to b: Bool, widerWhenOn: Bool = true) -> Bool { a != b && b == widerWhenOn }

    /// Whether a change goes through now: narrowing always, widening only armed.
    public static func takes(widening: Bool, armed: Bool) -> Bool { !widening || armed }
}

/// One way to allow a tile call.
public struct GrantChoice: Sendable, Equatable, Identifiable {
    public enum ID: String, Sendable { case once, call, tile, tool }
    public var id: ID
    public var label: String
    public var text: String
    public var wider: Bool
}

/// The heading of an approval: the tile's name is the strong part.
public struct ApprovalHeading: Sendable, Equatable {
    public var before: String
    public var strong: String
    public var after: String
    public var plain: String { before + strong + after }
}

public enum DelegationWords {
    // MARK: Small words

    /// "10:14" in `zone`'s time.
    public static func clock(_ d: Date, zone: TimeZone = .current) -> String {
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = zone
        let c = cal.dateComponents([.hour, .minute], from: d)
        return String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
    }

    /// How long from now: "23 h 58 min", "7 days", "4 min", "less than a minute".
    public static func left(_ seconds: TimeInterval) -> String {
        let m = Int((seconds / 60).rounded(.down))
        if m < 1 { return "less than a minute" }
        if m < 60 { return "\(m) min" }
        let h = m / 60
        if h < 48 { return m % 60 != 0 ? "\(h) h \(m % 60) min" : "\(h) h" }
        return "\(h / 24) days"
    }

    /// "asked 10:14 · expires in 23 h 58 min" (what of it is known).
    public static func asked(created: Date?, expires: Date?, now: Date = Date(), zone: TimeZone = .current) -> String {
        askedParts(created: created, expires: expires, now: now, zone: zone).joined(separator: " · ")
    }

    /// The same facts, each its own: "asked 09:12", "expires in 23 h 59 min"
    /// (new UI draws them as separate elements, never joined with "·").
    public static func askedParts(created: Date?, expires: Date?, now: Date = Date(), zone: TimeZone = .current) -> [String] {
        var parts: [String] = []
        if let created { parts.append("asked \(clock(created, zone: zone))") }
        if let expires { parts.append(expires > now ? "expires in \(left(expires.timeIntervalSince(now)))" : "expired") }
        return parts
    }

    /// "48 bytes", "14 KiB", "3.2 MiB".
    public static func bytes(_ n: Int) -> String {
        if n < 1024 { return "\(n) byte\(n == 1 ? "" : "s")" }
        if n < 1024 * 1024 { return "\(trim(Double(n) / 1024, digits: n < 10240 ? 1 : 0)) KiB" }
        return "\(trim(Double(n) / 1_048_576, digits: 1)) MiB"
    }

    /// JavaScript's `+(x).toFixed(d)`: fixed, then without trailing zeros.
    static func trim(_ x: Double, digits: Int) -> String {
        var s = String(format: "%.\(digits)f", x)
        if s.contains(".") {
            while s.hasSuffix("0") { s.removeLast() }
            if s.hasSuffix(".") { s.removeLast() }
        }
        return s
    }

    static func plural(_ n: Int, _ one: String) -> String { "\(n) \(n == 1 ? one : one + "s")" }

    /// A tile's name from its path: the last segment, capitalised.
    public static func lastOf(_ path: String) -> String {
        guard let s = path.split(separator: "/", omittingEmptySubsequences: true).last, let f = s.first else { return "" }
        return f.uppercased() + s.dropFirst()
    }

    /// The tile a request is about: its name, path and org.
    public static func tile(_ r: DelegateRequest) -> (name: String, path: String, org: String) {
        let t = r.preview["tile"] ?? r.preview["session"]?["tile"]
        if let t, t.objectValue != nil {
            let path = t["path"]?.stringValue ?? ""
            let name = t["name"]?.stringValue ?? t["title"]?.stringValue ?? ""
            return (name.isEmpty ? lastOf(path) : name, path, t["org"]?.stringValue ?? "")
        }
        let path = t?.stringValue ?? r.tilePath
        return (lastOf(path), path, "")
    }

    /// The person's own level on the tile, in words.
    public static func levelWords(_ level: String) -> String {
        switch level {
        case "owner": return "you own it"
        case "admin": return "you manage it"
        case "terminal", "write", "full": return "you can write here"
        case "read": return "you can only read here"
        default: return level.isEmpty ? "" : "your level: \(level)"
        }
    }

    // MARK: A request

    /// A request as a row of Needs you.
    public static func needTitle(_ r: DelegateRequest) -> String {
        let t = tile(r).name.isEmpty ? "a tile" : tile(r).name
        switch r.kind {
        case .session: return r.isResume ? "Continue the tile agent in \(t)" : "Start a tile agent in \(t)"
        case .template: return "Create a tile"
        case .call: return "Approve a change to \(t)"
        case .message: return "Send a message to \(messageAgent(r)) in \(messageTile(r))"
        case .end: return EndWords.title(r)
        case .web, .mcp, .unknown: return netNeedTitle(r)
        }
    }

    // a message to a tile agent's session (D250): its coding agent and its tile, as xbind previews them (the web's msgOf)
    static func messageAgent(_ r: DelegateRequest) -> String {
        let m = r.preview["message"]
        return nonEmpty(m?["providerName"]?.stringValue) ?? nonEmpty(m?["provider"]?.stringValue) ?? "the tile agent"
    }
    static func messageTile(_ r: DelegateRequest) -> String {
        r.tilePath.split(separator: "/", omittingEmptySubsequences: true).last.map(String.init) ?? "the tile"
    }

    public static func heading(_ r: DelegateRequest) -> ApprovalHeading {
        let t = tile(r).name.isEmpty ? "a tile" : tile(r).name
        switch r.kind {
        case .session:
            return r.isResume ? ApprovalHeading(before: "Continue the tile agent in ", strong: t, after: "?")
                              : ApprovalHeading(before: "Start a tile agent in ", strong: t, after: "?")
        case .template: return ApprovalHeading(before: "Your agent wants to create a tile", strong: "", after: "")
        case .call: return ApprovalHeading(before: "Your agent wants to change something in ", strong: t, after: "")
        case .message: return ApprovalHeading(before: "Send this message to the \(messageAgent(r)) session in ", strong: messageTile(r), after: "?")
        case .end: return EndWords.heading(r)
        case .web, .mcp, .unknown: return netHeading(r)
        }
    }

    /// The most of a body or a brief a sheet shows before Show all, in
    /// characters (Unicode scalars, as the web counts code points) — one
    /// length for both chromes.
    public static let clip = 4000

    /// `text` as a sheet shows it: all of it, or its first ``clip``
    /// characters (`all`: the person asked for all of it).
    public static func clipText(_ text: String, all: Bool = false) -> (text: String, clipped: Bool, shown: Int, total: Int) {
        let total = text.unicodeScalars.count
        guard !all, total > clip else { return (text, false, total, total) }
        return (String(String.UnicodeScalarView(text.unicodeScalars.prefix(clip))), true, clip, total)
    }

    /// The note under clipped text: "first 4000 of 9321 characters".
    public static func clipNote(_ c: (text: String, clipped: Bool, shown: Int, total: Int)) -> String {
        c.clipped ? "first \(c.shown) of \(c.total) characters" : ""
    }

    /// What the call carries: the body as text with how much of it is
    /// shown — "shown in full" only when it is — or, for bytes nobody can
    /// read, no text and its size and hash.
    public static func sends(_ r: DelegateRequest, all: Bool = false) -> (text: String, note: String, binary: Bool, clipped: Bool) {
        let pb = r.preview["body"]
        if r.bodyBinary || pb?["binary"]?.boolValue == true {
            let sha = pb?["sha256"]?.stringValue ?? r.bodySha256
            let size = Int(pb?["size"]?.intValue ?? 0)
            return ("", "not text — \(bytes(size > 0 ? size : r.bodySize))\(sha.isEmpty ? "" : ", sha256 \(sha)")", true, false)
        }
        if r.bodySize == 0, r.body.isEmpty { return ("", "nothing: the call has no body", false, false) }
        // (xbind's bodyShown is a boolean: `body` is the whole body, as text)
        let c = clipText(r.body, all: all)
        return (c.text, "\(bytes(r.bodySize)) · \(c.clipped ? clipNote(c) : "shown in full")", false, c.clipped)
    }

    // MARK: The agent's text, as a sheet shows it

    /// One part of the agent's text: drawn as it is, or a character never
    /// drawn as it is — its escape, "U+202E".
    public enum RevealPart: Sendable, Equatable {
        case text(String)
        case hidden(String)
    }

    /// The line above text that holds a hidden character.
    public static let hiddenNote = "contains hidden characters — shown as ⟨U+…⟩"

    /// Whether `c` is never drawn as it is in the agent's text: a control
    /// character but newline and tab, or any format character (Cf) — the
    /// bidi embeddings, overrides and isolates, the zero-width ones, the
    /// word joiner, the byte order mark — or the line and paragraph
    /// separators, U+2028 and U+2029 (D252) (the web's `reveal`).
    public static func isHidden(_ c: Unicode.Scalar) -> Bool {
        if c == "\n" || c == "\t" { return false }
        switch c.properties.generalCategory {
        case .control, .format, .lineSeparator, .paragraphSeparator: return true
        default: return false
        }
    }

    /// The agent's text in parts: runs drawn as they are between the hidden
    /// characters, each of those a part of its own.
    public static func reveal(_ text: String) -> (parts: [RevealPart], hidden: Int) {
        var parts: [RevealPart] = []
        var run = String.UnicodeScalarView()
        var n = 0
        for c in text.unicodeScalars {
            guard isHidden(c) else { run.append(c); continue }
            if !run.isEmpty { parts.append(.text(String(run))); run = String.UnicodeScalarView() }
            let hex = String(c.value, radix: 16, uppercase: true)
            parts.append(.hidden("U+" + String(repeating: "0", count: max(0, 4 - hex.count)) + hex))
            n += 1
        }
        if !run.isEmpty { parts.append(.text(String(run))) }
        return (parts, n)
    }

    /// The text with each hidden character as its escape, ⟨U+202E⟩ — what
    /// VoiceOver reads.
    public static func revealed(_ text: String) -> String {
        reveal(text).parts.map { p in
            switch p {
            case .text(let t): return t
            case .hidden(let code): return "⟨\(code)⟩"
            }
        }.joined()
    }

    public static func undoWords(_ r: DelegateRequest) -> String {
        let t = tile(r).name.isEmpty ? "the tile" : tile(r).name
        return "xbin can't undo this. Whether \(t) can is up to \(t)."
    }

    /// The three ways to allow a tile call; a session start and a tile
    /// create have none (they are asked every time).
    public static func grantChoices(_ r: DelegateRequest) -> [GrantChoice] {
        if r.kind == .mcp { return mcpChoices(r) }
        guard r.kind == .call else { return [] }
        let t = tile(r).name.isEmpty ? "this tile" : tile(r).name
        let st = r.preview["standing"]
        let call = st?["call"]?.stringValue ?? ""
        let whole = st?["tile"]?.stringValue ?? ""
        return [
            GrantChoice(id: .once, label: "Once", text: "This request only. The agent has 15 minutes to use it.", wider: false),
            GrantChoice(id: .call, label: "Always, this exact action",
                        text: call.isEmpty ? "\(r.method) to this path on \(t), whatever it sends, without asking again." : call, wider: false),
            GrantChoice(id: .tile, label: "Always, every change to \(t)",
                        text: whole.isEmpty ? "Any create, change or delete in \(t) that you could do yourself, without asking again." : whole, wider: true),
        ]
    }

    /// How long a standing approval lasts — the contract's `hour` and `always`.
    public static let durations: [(id: String, label: String)] = [("hour", "For one hour"), ("always", "Until I take it back")]

    /// The Allow button's words — they follow the choice.
    public static func allowLabel(_ r: DelegateRequest, choice: GrantChoice.ID = .once) -> String {
        switch r.kind {
        case .session: return "Start" // whatever its mode: the mode is a fact the sheet states (D251)
        case .message: return "Send" // exactly that text, once (D250)
        case .end: return EndWords.label(EndWords.rows(r).count) // (the sheet's follows its ticks: EndWords.label)
        case .template: return "Create the tile"
        case .web, .mcp, .unknown: return netAllowLabel(r, choice: choice)
        case .call:
            switch choice {
            case .once: return "Allow once"
            case .call: return "Allow always"
            case .tile, .tool: return "Allow every change to \(tile(r).name.isEmpty ? "the tile" : tile(r).name)"
            }
        }
    }

    /// …and as VoiceOver says them.
    public static func allowSpoken(_ r: DelegateRequest, choice: GrantChoice.ID = .once) -> String {
        if r.kind == .mcp { return choice == .tool ? "Allow always, this tool" : "Allow once" }
        guard r.kind == .call else { return allowLabel(r, choice: choice) }
        return choice == .call ? "Allow always, this exact action" : allowLabel(r, choice: choice)
    }

    /// What `POST …/approve` sends: `{grant, scope?, unseen?}`. A body
    /// nobody could read is approved only by saying so. `onScreen`: a
    /// start's brief as the sheet showed it when the person tapped (all of
    /// it, or its clipped part) — said as `seen.textLen` with `knows:
    /// ["seen-text"]`: xbind allows only a brief that was all on screen
    /// (D252; the web's withSeenText).
    ///
    /// `signin`: a start's own "Use my … sign-in for this session", ticked
    /// (D230; the app's since D266) — sent only where xbind offers one
    /// (`preview.session.signInId`), never by default; `r` is the start as
    /// picked (``StartWords/picked(_:_:)``).
    ///
    /// A start whose Start accepts the sign-in it names (D268,
    /// ``StartWords/withStart``): `knows: ["signin-with-start"]` and `seen:
    /// {signInId, net}` — the sign-in the sheet showed, which xbind holds it
    /// to — and `without` ("Start without my sign-in"): `signin: false`. An
    /// older xbind's start only with its line ticked (`signin: true`).
    public static func approveBody(_ r: DelegateRequest, choice: GrantChoice.ID = .once, duration: String = "", onScreen: String? = nil,
                                   signin: Bool = false, without: Bool = false, takes: Set<String> = StartWords.currentTakes) -> JSONValue {
        var o: [String: JSONValue] = [:]
        if sends(r).binary { o["unseen"] = true }
        let id = r.kind == .session ? r.session["signInId"]?.stringValue ?? "" : ""
        let withStart = StartWords.withStart(r, takes: takes) && !id.isEmpty
        if withStart {
            if without { o["signin"] = false }
            o["knows"] = .array([.string(StartWords.signinStart)])
            o["seen"] = .object(["signInId": .string(id), "net": .string(r.session["net"]?.stringValue ?? "")])
        } else if signin, !id.isEmpty {
            o["signin"] = true
        }
        if r.kind == .session, let onScreen { o = StartWords.withSeenText(o, onScreen: onScreen) }
        let tool = r.kind == .mcp && choice == .tool // an MCP tool: always, this tool (D239)
        // an end's (D321): the approve says its sheet showed each session it ends; the sheet adds the ones left ticked
        // (EndWords.approveBody)
        if r.kind == .end, !tool { return ["grant": "once", "knows": .array([.string(EndWords.knowsEnd)])] }
        if !tool, r.kind != .call || choice == .once {
            o["grant"] = "once"
            return .object(o)
        }
        o["grant"] = .string(duration == "hour" || duration == "always" ? duration : AgentChoices.duration(for: choice))
        o["scope"] = tool ? "tool" : choice == .tile ? "tile" : "call"
        return .object(o)
    }

    /// Whose a tile an approved creation makes would be, from xbind's own
    /// check (`preview.create.owner`) — "you", "the org sales", "the
    /// workspace"; an xbind that doesn't say is not guessed at (the web's
    /// ownerWords).
    public static func ownerWords(_ r: DelegateRequest) -> String {
        guard let owner = r.preview["create"]?["owner"]?.stringValue else { return "xbin decides when it is created" }
        if owner.isEmpty { return "the workspace" }
        if owner == "user:\(r.user)" { return "you" }
        let parts = owner.split(separator: ":", omittingEmptySubsequences: false).map(String.init)
        let kind = parts.first ?? "", id = parts.count > 1 ? parts[1] : ""
        return kind == "org" ? "the org \(id)" : kind == "user" ? "\(id) (another person)" : owner
    }

    /// The second step of the wider grant.
    public static func widerWords(_ r: DelegateRequest) -> (heading: String, means: String, ends: String, back: String, allow: String) {
        let t = tile(r).name.isEmpty ? "this tile" : tile(r).name
        return ("Allow every change to \(t)?",
                "From now on your agent can create, change and delete anything in \(t) that you can, without asking.",
                "It ends by itself after the time you pick. You can take it back sooner in Approvals.",
                "Go back", "Allow every change")
    }

    /// What a mode that acts without asking means, said plainly where it
    /// is shown (the web's MODE_FACT, D251) — a fact, never a warning.
    public static let modeFact = "It edits files and runs commands in this tile's sandbox without asking you. You approve what your agent tells it."

    /// A tile agent's start as the sheet's rows: the mode leads, as a
    /// neutral tag and one plain line — acting without asking is the
    /// ordinary default of a tile agent the workspace agent starts (D251);
    /// Allow is the ordinary primary "Start".
    public struct SessionRows: Sendable, Equatable {
        public var agent: String
        public var modeTag: String
        public var modeAsks: Bool
        public var modeText: String
        public var modeName: String
        public var network: String
        public var others: String
        public var brief: String
        public var comes: String
        /// Who wrote what it is told first, as xbind says (the web's
        /// `briefBy`): xbind's update brief, or the agent — whatever the
        /// text says. "" with no brief.
        public var briefBy: String = ""
        /// Where xbind marked xbin's standing lines at the brief's end (D270,
        /// `briefStanding`; ``DelegationWords/briefParts(_:mark:)``): the text
        /// above them — drawn, measured and clipped as the brief — and the
        /// lines with the blank line before them, drawn as one closed element
        /// under it. Both "" where the brief is one text.
        public var briefText: String = ""
        public var standing: String = ""
        /// What the session would sign in with, when that is the person's
        /// to know before allowing (D230): "Uses your saved … sign-in" with
        /// `signInHolds` — who will hold it; approving is what puts it into
        /// the session — or "Needs your … sign-in". "" otherwise.
        public var signIn: String = ""
        public var signInHolds: String = ""
        /// A saved sign-in is only OFFERED on a start (xbind's `signInId`;
        /// the rule of 2026-11-17): a line the person ticks, with the tile's
        /// trust line under it where the tile isn't only theirs. The app
        /// draws the tick where xbind asks no trust (D267,
        /// ``StartWords/tickableSignIn``); the trust line is the web's
        /// sheet's: `signIn` then says what the session runs on as it
        /// stands, `signInTrust` where to go for the tick, and
        /// `signInTrustWhose` whose tile it is and who can change it (the
        /// web's words). "" where nothing is offered, or no trust is asked.
        public var signInTrustWhose: String = ""
        public var signInTrust: String = ""
        /// Where xbind offers the person a pick of coding agent, model and
        /// mode on the approval (D250's `choices`): the app approves xbind's
        /// preselection, and says where the pick is. "" where none is offered.
        public var picks: String = ""
        /// A resume whose last mode was a bypass one resumes in its coding
        /// agent's work mode (xbind's `resumeModeNotTaken`, D251 review M2):
        /// said, the web's words. "" otherwise.
        public var resumed: String = ""
        /// Which home the session has (D255; xbind's `home`): the tile's
        /// fresh home, or the person's real one on a tile they trust — a
        /// fact here; the choice is the web's sheet's Home line. "" on the
        /// person's own tile, or from an xbind before it.
        public var home: String = ""
    }

    /// The session's home, as a fact (the web's HOME_FACT).
    public static let homeFresh = "A fresh home on this tile"
    public static let homeTrusted = "Your real home (you trust this tile)"

    /// The app's line under a start's sign-in where its coding agent would
    /// begin signed out and nothing is saved for it (D267): the app has no
    /// sign-in of its own to run here.
    public static let signInOnWeb = "To sign in first, save a sign-in on the web: your next start here offers it."

    /// What the app says of a start whose coding agent, model and mode the
    /// person may pick on the web's sheet (D250).
    public static let picksOnWeb = "The coding agent, model and mode are as xbin preselected them. To pick others, review this start on the web."


    /// Whose tile it is and who else can change it — the web's
    /// `trustWords(...).whose`, from xbind's trust question.
    public static func trustWhose(_ t: JSONValue?) -> String {
        guard let t, t.objectValue != nil else { return "" }
        // account and org ids — what xbind enforces — with the display name beside them, never instead
        func beside(_ id: String, _ name: String?) -> String { (name ?? "").isEmpty || name == id ? id : "\(id) (\(name ?? ""))" }
        let kind = t["ownerKind"]?.stringValue ?? ""
        let admin = t["admin"]?.boolValue == true
        let owner = beside(t["owner"]?.stringValue ?? "", t["ownerName"]?.stringValue)
        let whose = kind == "you" ? "This tile is yours." : kind == "person" ? "This tile belongs to \(owner)."
            : kind == "org" ? "This tile belongs to the org \(owner)."
            : admin ? "This tile belongs to the workspace, which you administer." : "This tile belongs to the workspace."
        let names = (t["editors"]?.arrayValue ?? []).compactMap(\.stringValue).map { beside($0, t["names"]?[$0]?.stringValue) }
        guard let last = names.last else { return whose }
        let list = names.count == 1 ? last : names.dropLast().joined(separator: ", ") + " and " + last
        return "\(whose) \(list) can \(kind == "you" || admin ? "" : "also ")change it."
    }

    /// Who wrote what a tile agent is told first (the web's BRIEF_BY_*).
    public static let briefByXbin = "xbin's update brief — written by xbin for this tile's update, not by your agent"
    public static let briefByAgent = "Written by your agent"
    /// …the agent's own text, ending with the standing lines xbin adds to
    /// every brief (xbind's `briefBy: "agent+xbin"`, D270).
    public static let briefByAgentXbin = "Written by your agent, ending with xbin's standing lines"
    /// Who wrote a brief, from xbind's `briefBy` ("" with no brief): any
    /// value but xbind's two is the agent's.
    public static func briefByWords(_ by: String?, brief: String) -> String {
        brief.isEmpty ? "" : by == "xbin" ? briefByXbin : by == "agent+xbin" ? briefByAgentXbin : briefByAgent
    }

    public static func sessionRows(_ r: DelegateRequest) -> SessionRows {
        let s = r.session
        let t = tile(r).name.isEmpty ? "the tile" : tile(r).name
        let asks = s["asks"]?.boolValue == true
        let who = nonEmpty(s["providerName"]?.stringValue) ?? nonEmpty(s["provider"]?.stringValue) ?? "A coding agent"
        let modelName = s["model"]?.stringValue ?? ""
        let model = modelName.isEmpty ? "" : " · model \(modelName)"
        let credentials = s["credentials"]?.stringValue ?? ""
        let signIn = s["signIn"]?.stringValue ?? ""
        let offered = !(s["signInId"]?.stringValue ?? "").isEmpty
        // an xbind before the 2026-11-17 rule says "saved" where approving the start is what puts the sign-in in
        let saved = signIn == "saved" && offered
        // since then a saved sign-in is only OFFERED on a start — a line the person ticks, on the web: a start allowed here
        // has none. The sheet says what the session runs on, and where to go for the tick (and the tile's trust, where asked)
        let offer = offered && !saved
        let whose = offer ? trustWhose(s["signInTrust"]) : ""
        let runs = signIn == "connector" ? "Runs on the workspace's model." : signIn == "own" ? "Runs on this tile's own \(who) login."
            : signIn == "needed" ? "Starts signed out: \(who) isn't served by the workspace's model here." : "Runs without your saved sign-in."
        let cred = signIn == "saved" || signIn == "needed" ? ""
            : credentials == "own" ? ", on your own sign-in"
            : credentials == "connector" || !modelName.isEmpty ? ", through the workspace's connector" : ""
        // what the session will be told is xbind's reading of the body (preview.session.prompt) — never the app's own
        // reading of the bytes, which a body with a key in another case or twice could make another text (D252)
        let brief = s["prompt"]?.stringValue ?? ""
        let net = s["net"]?.stringValue ?? ""
        // where xbind says xbin's standing lines end it (D270): the text above them, and the lines — drawn apart
        let by = s["briefBy"]?.stringValue
        let parts = by == "agent+xbin" || by == "xbin" ? briefParts(brief, mark: s["briefStanding"]) : (text: brief, standing: "")
        return SessionRows(
            agent: "\(who)\(model)\(cred)",
            modeTag: asks ? "asks before acting" : "acts without asking", modeAsks: asks,
            modeText: asks ? "It asks you before it edits a file or runs a command." : modeFact,
            modeName: s["mode"]?.stringValue ?? "",
            network: net.isEmpty || net == "none" ? "Its model only. No internet." : "Network: \(net)",
            others: s["api"]?.boolValue == false ? "It can call no other tile." : "It can call the tile APIs this tile is granted.",
            brief: brief,
            comes: "Its questions and permission requests come to you, in \(t) and in Needs you. Your workspace agent can't answer them.",
            briefBy: briefByWords(s["briefBy"]?.stringValue, brief: brief),
            briefText: parts.standing.isEmpty ? "" : parts.text, standing: parts.standing,
            signIn: offer ? runs : saved ? "Uses your saved \(who) sign-in"
                : signIn == "needed" && s["provider"]?.stringValue != nil ? "Needs your \(who) sign-in: without it the tile agent starts signed out." : "",
            signInHolds: saved ? "The tile's coding agent will hold that sign-in: it, and anything it runs in \(t), can read it." : "",
            signInTrustWhose: whose,
            // (D268: where approving the start accepts the sign-in, the web's sheet has the tile's trust line beside its warning)
            signInTrust: !offer || whose.isEmpty ? ""
                : StartWords.withStart(r) ? "To use your saved \(who) sign-in for this session, allow it on the web, where the tile's trust line is ticked with it. Allowed here, the session has no saved sign-in."
                : "To use your saved \(who) sign-in for this session, allow it on the web: it is a line you tick there, with the tile's trust line under it. Allowed here, the session has no saved sign-in.",
            picks: s["choices"]?.objectValue != nil ? picksOnWeb : "",
            resumed: (s["resumeModeNotTaken"]?.stringValue ?? "").isEmpty ? ""
                : "It was in \(s["resumeModeNotTaken"]?.stringValue ?? ""), which skips every check; it resumes in \(nonEmpty(s["mode"]?.stringValue) ?? "its own default mode").",
            home: homeFact(s["home"]))
    }

    // MARK: xbin's standing lines (D270)

    /// xbin's standing lines as the chrome draws them under a brief's text —
    /// one element, closed until its person opens it (the web's STANDING).
    public enum Standing {
        public static let label = "xbin's standing lines"
        public static let note = "The same lines end every brief: xbin's, not your agent's."
    }

    /// A brief as xbind marked it (`briefStanding: {at, len}`, UTF-8 bytes):
    /// the text above xbin's standing lines (the bytes before `at`) and the
    /// lines with the blank line before them (the bytes from `at` to the
    /// end). Only by xbind's mark, never the chrome's own search for the
    /// words: no mark, or one that isn't the brief's own end or cuts a
    /// character, is the brief as one text (the web's briefParts).
    public static func briefParts(_ prompt: String, mark: JSONValue?) -> (text: String, standing: String) {
        let none = (text: prompt, standing: "")
        func whole(_ v: JSONValue?) -> Int? {
            switch v {
            case .int(let i)?: return Int(i)
            case .double(let d)? where d.rounded() == d && abs(d) < 1e15: return Int(d)
            default: return nil
            }
        }
        guard let mark, mark.objectValue != nil, let at = whole(mark["at"]), let len = whole(mark["len"]), at >= 0, len > 0,
              at + len == prompt.utf8.count else { return none }
        let i = prompt.utf8.index(prompt.utf8.startIndex, offsetBy: at)
        guard let si = i.samePosition(in: prompt.unicodeScalars) else { return none } // (a cut through a character: no mark)
        let text = String(prompt.unicodeScalars[..<si]), standing = String(prompt.unicodeScalars[si...])
        // (the web decodes each part on its own, which drops a leading byte-order mark — and then reads no mark)
        if text.hasPrefix("\u{FEFF}") || standing.hasPrefix("\u{FEFF}") { return none }
        return (text, standing)
    }

    /// The standing lines as drawn: without the blank line before them.
    public static func standingLines(_ standing: String) -> String { String(standing.drop { $0 == "\n" }) }

    /// A start's brief as a sheet shows it (the web's briefShown): the box
    /// (the text above xbin's standing lines where xbind marked them, else
    /// all of it — its first ``clip`` characters until `all`), the lines
    /// drawn under it as one element, and `text`: how much of the brief is
    /// on screen — all of it once the box shows its text whole (the element
    /// drawn with it, closed or open), else the part shown.
    public struct BriefShown: Sendable, Equatable {
        public var text: String
        public var clipped: Bool
        public var shown: Int
        public var total: Int
        public var box: String
        public var standing: String
    }

    public static func briefShown(_ r: SessionRows, all: Bool = false) -> BriefShown {
        let c = clipText(r.standing.isEmpty ? r.brief : r.briefText, all: all)
        return BriefShown(text: !r.standing.isEmpty && !c.clipped ? r.brief : c.text, clipped: c.clipped, shown: c.shown, total: c.total, box: c.text, standing: r.standing)
    }

    /// The session's home as a fact (D255): fresh — "copy", D245's word,
    /// reads as fresh — or the real home where the person trusts the tile.
    static func homeFact(_ h: JSONValue?) -> String {
        guard let h, h.objectValue != nil else { return "" }
        let mode = h["mode"]?.stringValue ?? ""
        return mode == "fresh" || mode == "copy" ? homeFresh : h["trusted"]?.boolValue == true ? homeTrusted : ""
    }

    private static func nonEmpty(_ s: String?) -> String? { (s ?? "").isEmpty ? nil : s }

    /// A decided request in a few words.
    public static func settled(_ r: DelegateRequest, zone: TimeZone = .current) -> String {
        let at = r.decided.map { " · \(clock($0, zone: zone))" } ?? ""
        switch r.state {
        case .approved where r.under.hasPrefix("approval:"):
            // swept by a standing approval while it waited (D372), the words the web and the docs say
            return "Allowed by your standing approval" + (r.decided.map { ", \(clock($0, zone: zone))" } ?? "")
        case .approved: return "Allowed\(r.grant == "once" || r.grant.isEmpty ? " once" : "") by you\(at)"
        case .used: return "Allowed by you, and used\(at)"
        case .denied: return "Denied by you\(r.note.isEmpty ? "" : ", with a note for your agent")\(at)" // (D269: the words are theirs, not repeated)
        case .expired: return "Expired — not approved within 24 hours."
        case .withdrawn:
            return r.withdrawnBy == "xbin" ? "Withdrawn by xbin when your agent was stopped"
                : !r.replacedBy.isEmpty ? "Replaced by your agent with a newer request" : "Withdrawn by the agent" // (D265)
        case .pending: return "Waiting for your approval"
        case .failed: return r.failureWhy.isEmpty ? failedHead : "\(failedHead): \(r.failureWhy)"
        case .unknown: return unknownState.text
        }
    }

    /// A start that was approved and didn't open, for a reason that isn't
    /// the agent's (the web's FAILED_HEAD); its person tries it again on the
    /// sheet (``tryAgain``) where xbind says it may be.
    public static let failedHead = "Approved, but the tile agent didn’t start"
    public static let tryAgain = "Try again"

    /// A request or change set in a state this app doesn't know (a newer
    /// xbind's): never read as one that can be decided — no Allow, no
    /// Apply, and this line.
    public static let unknownState = (title: "A state this app doesn't know",
                                      text: "This app is older than the workspace — open it on the web.")

    /// A pending request of a kind this app can't show — a message to a
    /// tile agent: nothing of it is drawn here, so it is never allowed here
    /// (xbind refuses an app's Allow of a message too, D252).
    public static let unknownKindOnWeb = "This app can't show this request — decide this one on the web."

    // MARK: When nothing can be allowed

    /// Why the person can't ALLOW anything for their agent now, from
    /// `GET /delegate/state` — the refusal xbind answers Allow, Always and
    /// Apply with then: "workspace-off", "no-agent", "paused", "held"; ""
    /// when nothing stops it. Deny and Reject always work.
    public static func stopRefusal(_ state: DelegateState?) -> String {
        guard let state else { return "" }
        if !state.workspace { return "workspace-off" }
        if state.access == false { return "no-agent" }
        if state.paused { return "paused" }
        if !state.held.isEmpty { return "held" }
        return ""
    }

    /// What a sheet says in place of Allow (`changeset`: Apply) while the
    /// agent is stopped; nil for no refusal. A refusal this app doesn't
    /// know is said in general words.
    public static func stopWords(_ refusal: String, changeset: Bool = false) -> (title: String, text: String, still: String)? {
        guard !refusal.isEmpty else { return nil }
        let text: String
        switch refusal {
        case "workspace-off": text = "Workspace agents are turned off for this workspace, so nothing can be allowed until an admin turns them on again."
        case "paused": text = "Your agent is paused. Resume it first; then this can be allowed."
        case "held": text = "Your agent is held on this xbin right now, so nothing can be allowed."
        case "no-agent": text = "You no longer have a workspace agent, so nothing can be allowed for it."
        default: text = "Your agent can't act on this xbin right now, so nothing can be allowed."
        }
        return (changeset ? "Can't be applied now" : "Can't be allowed now", text, changeset ? "You can still reject it." : "You can still deny it.")
    }

    /// The whole line, as the sheet shows it.
    public static func stopLine(_ refusal: String, changeset: Bool = false) -> String {
        guard let w = stopWords(refusal, changeset: changeset) else { return "" }
        return "\(w.title). \(w.text) \(w.still)"
    }

    /// A request's card in the conversation (the app draws it for a
    /// `request` node): a glyph, a tone, a head line and a quiet one.
    public struct RequestCard: Sendable, Equatable {
        public var head: String
        public var what: String
        public var line: String
        /// An icon of the vocabulary: shield, clock, check, xmark.
        public var glyph: String
        /// "", warn, ok.
        public var tone: String
        public var waits: Bool
        /// "Review…" while it waits, "" after.
        public var button: String
        /// While it waits: the quiet line's facts, each its own ("asked
        /// 09:12", "expires in …") — `line` is them joined; new UI (the
        /// approval docked at the composer, D302) draws them apart.
        public var facts: [String] = []
    }

    public static func requestCard(_ r: DelegateRequest, now: Date = Date(), zone: TimeZone = .current) -> RequestCard {
        let what = needTitle(r)
        switch r.kind == .unknown ? .unknown : r.state { // a kind this app doesn't know is never one to decide
        case .pending:
            let facts = askedParts(created: r.created, expires: r.expires, now: now, zone: zone)
            return RequestCard(head: "Waiting for your approval", what: what, line: facts.joined(separator: " · "),
                               glyph: "shield", tone: "warn", waits: true, button: "Review…", facts: facts)
        case .approved:
            return RequestCard(head: settled(r, zone: zone), what: what, line: "running now…", glyph: "clock", tone: "", waits: false, button: "")
        case .used:
            return RequestCard(head: settled(r, zone: zone), what: what, line: r.kind == .call ? "\(r.method) \(r.target)" : r.kind == .web ? webOf(r).url : "",
                               glyph: "check", tone: "ok", waits: false, button: "")
        case .denied, .withdrawn:
            return RequestCard(head: settled(r, zone: zone), what: what, line: "", glyph: "xmark", tone: "", waits: false, button: "")
        case .expired:
            return RequestCard(head: settled(r, zone: zone), what: what, line: "", glyph: "clock", tone: "", waits: false, button: "")
        case .failed:
            // approved and not started, not the agent's doing: tried again on the sheet, where xbind says it may be
            return RequestCard(head: failedHead, what: what, line: r.failureWhy, glyph: "error", tone: "warn", waits: r.failureRetry,
                               button: r.failureRetry ? tryAgain : "")
        case .unknown:
            return RequestCard(head: unknownState.title, what: what, line: unknownState.text, glyph: "info", tone: "", waits: false, button: "")
        }
    }

    /// A change set's card in the conversation.
    public static func changeSetCard(_ c: AdminChangeSet, now: Date = Date()) -> RequestCard {
        let w = needChangeTitle(c)
        switch c.state {
        case .proposed:
            let exp = c.expires.map { $0 > now ? "expires in \(left($0.timeIntervalSince(now)))" : "expired" } ?? ""
            let facts = [w.note, exp].filter { !$0.isEmpty }
            return RequestCard(head: w.title, what: "", line: facts.joined(separator: " · "),
                               glyph: "shield", tone: "warn", waits: true, button: "Review…", facts: facts)
        case .applying: return RequestCard(head: w.title, what: "", line: "applying now…", glyph: "clock", tone: "", waits: false, button: "")
        case .applied, .partial:
            return RequestCard(head: resultsWords(c).title, what: "", line: "", glyph: c.state == .applied ? "check" : "warning",
                               tone: c.state == .applied ? "ok" : "warn", waits: false, button: "Results")
        case .rejected: return RequestCard(head: "Rejected by you", what: "", line: "", glyph: "xmark", tone: "", waits: false, button: "")
        case .expired: return RequestCard(head: "Expired — not approved within 7 days.", what: "", line: "", glyph: "clock", tone: "", waits: false, button: "")
        case .withdrawn:
            return RequestCard(head: c.withdrawnBy == "xbin" ? "Withdrawn by xbin when your agent was stopped" : "Withdrawn by the agent",
                               what: "", line: "", glyph: "xmark", tone: "", waits: false, button: "")
        case .unknown:
            return RequestCard(head: unknownState.title, what: "", line: unknownState.text, glyph: "info", tone: "", waits: false, button: "")
        }
    }

    // MARK: Standing approvals

    public struct StandingRow: Sendable, Equatable {
        public var tile: String
        public var text: String
        public var wider: Bool
        public var until: String
    }

    public static func standingRow(_ a: StandingApproval, now: Date = Date()) -> StandingRow {
        let name = a.serverName.isEmpty ? lastOf(a.tile) : a.serverName, outside = a.serverName.isEmpty ? "" : " — outside this workspace (\(a.serverHost))"
        return StandingRow(
            tile: name.isEmpty ? a.tile : name,
            text: a.scope == "tile" ? "Always · every change" : a.scope == "tool" ? "Always · this tool: \(a.path)\(outside)"
                : "Always · this action: \(a.method) \(a.path)".trimmingCharacters(in: .whitespaces),
            wider: a.scope == "tile",
            until: a.until.map { $0 > now ? "ends in \(left($0.timeIntervalSince(now)))" : "ended" } ?? "until you take it back")
    }

    public static let standingNote = "Starting a tile agent, creating a tile and reading a web page are asked every time. Taking an approval back stops a change that is running under it."

    // MARK: Change sets

    /// "grant" · "binding" · "org share" · "limit".
    public static func kindTag(_ kind: String) -> String {
        switch kind {
        case "grant.add", "grant.revoke": return "grant"
        case "binding.set", "binding.remove": return "binding"
        case "org.share": return "org share"
        case "limits.set": return "limit"
        case "tile.create": return "new tile"
        case "agent.start": return "tile agent"
        case "builtin.update": return "update"
        case "tile.import": return "import"
        case "import.update": return "update"
        case "import.settings": return "settings"
        case "import.attach": return "follow"
        case "import.detach": return "stop following"
        case "tile.disable": return "disable" // (D353)
        case "tile.delete": return "delete"
        case "screen.new": return "new screen" // (D362)
        case "screen.layout": return "screen layout"
        case "screen.set": return "screen"
        default: return kind.split(separator: ".").first.map(String.init) ?? ""
        }
    }

    /// xbind's warning as a caps tag, an icon and its sentence
    /// ("PUBLIC: anyone on the internet…").
    public static func warning(_ w: String) -> (tag: String, icon: String, text: String) {
        var tag = "WARNING"
        var text = w
        if let colon = w.firstIndex(of: ":") {
            let head = String(w[..<colon])
            let ok = head.count >= 2 && head.count <= 21 && (head.first?.isUppercase ?? false) && (head.first?.isASCII ?? false)
                && head.allSatisfy { ($0.isASCII && $0.isUppercase) || $0 == " " }
            if ok {
                tag = head.trimmingCharacters(in: .whitespaces)
                text = String(w[w.index(after: colon)...]).trimmingCharacters(in: .whitespaces)
            }
        }
        let icons = ["PUBLIC": "globe", "OPEN PORT": "network", "EGRESS": "external", "CODE": "code", "REVIEW": "eye"] // (CODE, REVIEW: an imported tile's, D291)
        return (tag, icons[tag] ?? "warning", text)
    }

    public static func tickable(_ item: AdminChangeSet.Item) -> Bool { item.blocked.isEmpty }

    /// The items ticked when the review opens: never a blocked one, never
    /// (Q7) one with a warning.
    public static func initialTicks(_ c: AdminChangeSet) -> [Int] {
        c.items.filter { tickable($0) && !(AgentChoices.warnedStartUnticked && !$0.warnings.isEmpty) }.map(\.n)
    }

    public static func reviewWords(_ c: AdminChangeSet, ticked: Int) -> (heading: String, intro: String, footer: String, apply: String) {
        let total = c.items.count
        return ("Your agent proposes \(plural(total, "admin change"))",
                "Each line, its before and after and its warnings are written by xbin from the change itself. Nothing has been applied.",
                "\(ticked) of \(total) ticked · applied in order as you. If one fails, later ones are skipped and earlier ones stay.",
                ticked > 0 ? "Apply \(plural(ticked, "change"))…" : "Apply none")
    }

    public static func needChangeTitle(_ c: AdminChangeSet) -> (title: String, note: String) {
        let w = c.items.filter { !$0.warnings.isEmpty }.count
        let b = c.items.filter { !$0.blocked.isEmpty }.count
        let na = c.items.filter { $0.needsAdmin && $0.result.isEmpty }.count
        let note = [w > 0 ? "\(w) \(w == 1 ? "has" : "have") a warning" : "", b > 0 ? "\(b) can't be applied" : "",
                    na > 0 ? "\(na) \(na == 1 ? "needs" : "need") an admin" : ""].filter { !$0.isEmpty }
        // a plan, or another person's request to an admin, says which it is
        let title = !c.from.isEmpty ? "\(c.from) asks for \(plural(c.items.count, "admin change"))"
            : c.plan ? "A plan of \(plural(c.items.count, "change"))" : "\(plural(c.items.count, "admin change")) proposed"
        return (title, note.joined(separator: " · "))
    }

    /// An item's result: a word, an icon, a tone, and a sentence where one
    /// is due ("xbin said: …" for a failure).
    public static func resultOf(_ item: AdminChangeSet.Item) -> (word: String, icon: String, tone: String, text: String) {
        switch item.result {
        case "applied": return ("applied", "check", "ok", builtinText(item))
        case "failed": return ("failed", "error", "danger", "xbin said: “\(item.error.isEmpty ? "it failed" : item.error)”")
        case "skipped": return ("skipped", "minus", "", "")
        case "stale":
            return ("out of date", "refresh", "warn",
                    "Someone changed this after the agent proposed it. What you ticked no longer matches, so xbin left it alone.")
        case "rejected": return ("left out by you", "minus", "", "")
        case "blocked": return ("couldn't be applied", "lock", "warn", item.blocked.isEmpty ? item.error : item.blocked)
        case "asked": return ("sent to an admin", "clock", "", "")
        // a plan's line that waits: approved, applied by xbin once its tile declares what was approved — or never
        case "waiting": return ("waiting", "clock", "warn", waitText(item))
        case "lapsed": return ("lapsed — never applied", "clock", "", item.error)
        case "cancelled": return ("cancelled — never applied", "minus", "", item.error)
        default: return item.needsAdmin && item.result.isEmpty ? ("needs an admin", "lock", "", "") : (item.result, "", "", "")
        }
    }

    /// What an applied builtin.update line made (D248), from xbind's out —
    /// updated, installed, or filed as a proposal on its tile because it
    /// conflicts with the tile's own changes ("" for any other line).
    public static func builtinText(_ item: AdminChangeSet.Item) -> String {
        guard item.kind == "builtin.update", item.result == "applied", let o = item.builtinOut else { return "" }
        let tile = o.tile.isEmpty ? "its tile" : o.tile
        let f = "\(o.files) file\(o.files == 1 ? "" : "s")"
        switch o.update {
        case "proposed":
            return "It conflicts with changes made in \(tile), so xbin filed it there as change proposal #\(o.proposal) instead: nothing in the tile changed. The tile's coding agent applies it in the tile — your agent can start one on xbin's brief — and its changes show in the tile's Agent tab and history."
        case "installed": return "Installed in \(tile): \(f)."
        case "updated": return "Updated \(tile): \(f), keeping its own changes."
        default: return ""
        }
    }

    /// What a waiting line waits for, from xbind's fields: "apps/dice
    /// provides mcp", for a slot wait (D279) "apps/bot declares the slot
    /// crm", for a both-ends wait (D336) "apps/bot declares the slot crm
    /// and apps/crm provides crm". An `on` this app doesn't know reads as a
    /// provide wait: what the line waits for, never that it applied.
    public static func waitWhat(_ item: AdminChangeSet.Item) -> String {
        switch item.waitOn {
        case "slot": return "\(item.waitComponent) declares the slot \(item.waitSlot)"
        case "both": return "\(item.waitComponent) declares the slot \(item.waitSlot) and \(item.waitTile) provides \(item.waitService)"
        default: return "\(item.waitTile) provides \(item.waitService)"
        }
    }

    /// Where a waiting line stands, from xbind's fields ("" for a line
    /// that doesn't wait).
    public static func waitText(_ item: AdminChangeSet.Item) -> String {
        guard item.result == "waiting", !item.waitTile.isEmpty else { return "" }
        let what = waitWhat(item)
        return item.waitHeld.isEmpty ? "xbin applies it by itself once \(what); nothing is bound until then."
            : "Not bound — \(item.waitHeld). xbin applies it once \(what) as you approved it."
    }

    private static let numbers = ["none", "one", "two", "three", "four", "five", "six", "seven", "eight", "nine", "ten"]
    private static func num(_ n: Int) -> String { numbers.indices.contains(n) ? numbers[n] : String(n) }

    /// The results' title, the banner of a partial outcome, and the Undo
    /// button ("" when nothing can be undone).
    public static func resultsWords(_ c: AdminChangeSet) -> (title: String, banner: String, undo: String) {
        let chosen = c.items.filter { ["applied", "failed", "skipped", "stale"].contains($0.result) }
        let applied = c.items.filter { $0.result == "applied" }
        let failed = chosen.filter { $0.result == "failed" }.count
        let skipped = chosen.filter { $0.result == "skipped" }.count
        let title = applied.isEmpty ? "Nothing was applied"
            : applied.count == chosen.count ? "All \(applied.count) change\(applied.count == 1 ? "" : "s") applied"
            : "\(applied.count) of \(chosen.count) changes applied"
        var banner = ""
        if failed > 0 {
            let n = num(failed)
            banner = "\(n.prefix(1).uppercased() + n.dropFirst()) change\(failed == 1 ? "" : "s") failed"
            if skipped > 0 {
                banner += ", so the \(skipped == 1 ? "one" : num(skipped)) after \(failed == 1 ? "it" : "them") \(skipped == 1 ? "was" : "were") skipped"
            }
            banner += "."
            if !applied.isEmpty {
                banner += " The \(applied.count == 1 ? "one that was" : "\(num(applied.count)) that were") applied \(applied.count == 1 ? "stays" : "stay")."
            }
        }
        let undoable = applied.filter(\.hasInverse).count
        return (title, banner, undoable > 0 ? "Undo the \(undoable) applied…" : "")
    }

    /// How a set that was not applied ended ("" for one applied, in part or
    /// whole, or still waiting).
    public static func endedWords(_ c: AdminChangeSet) -> String {
        switch c.state {
        case .rejected: return "Rejected by you. Nothing was applied."
        case .expired: return "Expired. Nothing was applied."
        case .withdrawn:
            return c.withdrawnBy == "xbin" ? "Withdrawn by xbin when your agent was stopped. Nothing was applied." : "Withdrawn by the agent. Nothing was applied."
        case .unknown: return unknownState.text
        default: return ""
        }
    }

    /// The recent-sign-in step, as the server asked for it.
    public static func stepUp(_ kind: String) -> (heading: String, text: String, action: String, password: Bool) {
        kind == "signin"
            ? ("Sign in again first.", "Applying admin changes needs a sign-in from the last ten minutes.", "Sign in again", false)
            : ("Confirm it's you", "Applying admin changes needs your password, or a sign-in from the last ten minutes.", "Continue", true)
    }

    // MARK: What my agent did

    public struct Did: Sendable, Equatable {
        public var text: String
        /// The tile's name inside the sentence, said after `text`.
        public var strong: String
        public var detail: String
        public var icon: String
        /// change | refused | read.
        public var group: String
        public var at: Date?
    }

    private static func grantWords(_ under: String) -> String {
        let parts = under.split(separator: " ").map(String.init)
        let g = ["once": "once", "hour": "for one hour", "always": "until you take it back"][parts.first ?? ""]
        guard let g else { return "" }
        let sc = parts.count > 1 ? parts[1] : ""
        return g + (sc == "tile" ? ", every change" : sc == "call" ? ", this action" : "")
    }

    static func underWords(_ row: AuditRow) -> String {
        let u = row.under
        if u == "preference" { return "without asking: your preference" }
        if u.hasPrefix("approval:") { return "under a standing approval of yours" }
        if !u.isEmpty { return "under “always, \(u == "tile" ? "every change" : "this action")”" }
        return row.ticket.isEmpty ? "" : "you allowed it once"
    }

    private static func asking(_ row: AuditRow) -> String {
        let prefix = "/api/xbin/delegate/"
        guard row.path.hasPrefix(prefix), !row.dryRun, !row.method.isEmpty, row.method != "GET" else { return "" }
        // what a turn filed, announced at its end (D383): the notifications it held go; nothing is decided or changed
        if row.path == prefix + "announce", row.method == "POST" { return "Announced what it asked at its turn's end" }
        let tail = row.path.dropFirst(prefix.count)
        let what = tail.split(separator: "/", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
        guard ["requests", "changesets", "sessions"].contains(what) else { return "" }
        let rest = tail.count > what.count
        if what == "sessions" {
            return row.method == "POST" && !rest ? "Began a session" : row.method == "DELETE" ? "Ended a session" : "Updated its session's record"
        }
        if row.method == "POST", !rest { return what == "requests" ? "Asked for your approval" : "Proposed admin changes" }
        if row.method == "DELETE", row.under == "replaced" { // (D265)
            return what == "requests" ? "Replaced a request with a new one" : "Replaced proposed changes with new ones"
        }
        return row.method == "DELETE" ? (what == "requests" ? "Withdrew a request" : "Withdrew proposed admin changes") : ""
    }

    /// The person's log's sentence for each decision class xbind writes
    /// (`decision:<what>`; the web's DECISION_WORDS): an approve and a deny,
    /// a standing approval given, a failed start tried again, proposed
    /// changes rejected, a plan's lines asked of the admins and taken back.
    public static let decisionWords: [String: String] = [
        "approved": "You allowed a request", "denied": "You denied a request", "approval": "You gave your agent a standing approval",
        "covered": "Your standing approval allowed a request that was waiting", "voided": "Taking an approval back cancelled a request it had allowed",
        "retry": "You tried a start again", "rejected": "You rejected proposed changes", "ask": "You asked an admin to apply lines of your plan",
        "retract": "You took back what you asked of the admins",
    ]

    /// A decision's sentence: xbind's class's own; an older log's verbs by
    /// their stem; "" for a class this app doesn't know.
    static func decisionWords(_ d: String, _ row: AuditRow) -> String {
        if d == "rejected", !row.from.isEmpty { return "You declined admin changes \(row.from) asked for" } // (an admin's Decline: D269)
        if let w = decisionWords[d] { return w }
        return d.hasPrefix("den") ? decisionWords["denied"] ?? "" : d.hasPrefix("revoke") ? "You took an approval back"
            : d.hasPrefix("approve") ? decisionWords["approved"] ?? "" : ""
    }

    /// One row of the audit log as a sentence.
    public static func did(_ row: AuditRow) -> Did {
        let t = lastOf(row.tile)
        let call = "\(row.method) \(row.path)".trimmingCharacters(in: .whitespaces)
        if row.cls.hasPrefix("decision:") {
            let d = String(row.cls.dropFirst(9)), verb = decisionWords(d, row)
            // (with words for the agent, the log says so and never what they were: D269; a class this app doesn't know is
            // said as a decision, never as an Allow, and named)
            return Did(text: (verb.isEmpty ? "You made a decision" : verb) + (row.note ? ", with a note for your agent" : ""), strong: "",
                       detail: [t, verb.isEmpty ? d : "", grantWords(row.under)].filter { !$0.isEmpty }.joined(separator: " · "),
                       icon: "person", group: "change", at: row.ts)
        }
        if let d = netDid(row) { return d }
        if row.cls.hasPrefix("changeset:") {
            // (a screen line: D362)
            return Did(text: row.cls.hasPrefix("changeset:screen.") ? "Changed a screen as you" : "Applied an admin change as you", strong: "",
                       detail: kindTag(String(row.cls.dropFirst(10))) + (row.status >= 400 ? " · failed" : ""),
                       icon: "shield", group: "change", at: row.ts)
        }
        if !row.refused.isEmpty {
            return Did(text: "Was refused: ", strong: t.isEmpty ? call : t, detail: row.refused, icon: "lock", group: "refused", at: row.ts)
        }
        let under = underWords(row)
        if row.cls == "session" || row.path.hasSuffix("/term/sessions") {
            return Did(text: "Started a tile agent in ", strong: t, detail: under, icon: "agent", group: "change", at: row.ts)
        }
        // xbind's own preset words to a tile agent it started (D334): named by the preset, never the words
        if AgentNudgeWords.isNudge(row.path), !row.dryRun {
            return Did(text: AgentNudgeWords.did(row.preset), strong: t, detail: AgentNudgeWords.didDetail, icon: "agent", group: "change", at: row.ts)
        }
        let own = asking(row)
        if !own.isEmpty {
            return Did(text: own, strong: "", detail: "", icon: own.contains("session") ? "agent" : "shield", group: "read", at: row.ts)
        }
        if !row.method.isEmpty, row.method != "GET", !row.dryRun {
            return Did(text: "Changed ", strong: t.isEmpty ? call : t, detail: [call, under].filter { !$0.isEmpty }.joined(separator: " · "),
                       icon: "pencil", group: "change", at: row.ts)
        }
        return Did(text: row.dryRun ? "Checked what a change would do in " : "Read ", strong: t.isEmpty ? call : t,
                   detail: call + (row.n > 0 ? " · \(row.n) more before this weren't listed" : ""), icon: "eye", group: "read", at: row.ts)
    }

    public static let didFilters: [(id: String, label: String)] = [("change", "Changes"), ("refused", "Refused"), ("all", "Everything")]
    public static let didNote = "Kept by xbin for 13 months. Your agent and its page can't read or change this list. It never holds what was sent, only what was called."

    // MARK: The agent's own state

    /// What the app shows in place of the agent's view, or `.page`.
    public enum Dock: String, Sendable { case hidden, setup, unavailable, off, paused, held, offline, soon, page }

    /// The web chrome's `dockState`: `llmConfigured` nil = not read (taken
    /// as connected), `admin` the person is a workspace admin.
    public static func dock(state: DelegateState?, llmConfigured: Bool?, admin: Bool, unreachable: Bool = false) -> Dock {
        guard let state else { return unreachable ? .offline : .hidden }
        if unreachable { return .offline }
        let wsAdmin = admin || state.who != nil
        let anyAdmin = wsAdmin || state.canAdminChanges
        if state.access == false, !wsAdmin { return .hidden }
        if !state.workspace { return state.workspaceAt != nil ? .off : anyAdmin ? .setup : .hidden }
        if let who = state.who, !who.chosen { return .setup }
        // an admin who gave others one and not themselves: administering it isn't having one
        if state.access == false { return .hidden }
        if llmConfigured == false { return .unavailable }
        if state.paused { return .paused }
        if !state.held.isEmpty { return .held }
        return state.agent.isEmpty ? .soon : .page
    }

    /// The entry button: whether it shows, what VoiceOver says, its count.
    public struct Chip: Sendable, Equatable {
        public var shown: Bool
        public var spoken: String
        public var count: Int
        public var paused: Bool
        public var setup: Bool
    }

    public static func chip(_ dock: Dock, count: Int) -> Chip {
        switch dock {
        case .hidden: return Chip(shown: false, spoken: "", count: 0, paused: false, setup: false)
        case .setup: return Chip(shown: true, spoken: "Set up the workspace agent", count: 0, paused: false, setup: true)
        case .paused: return Chip(shown: true, spoken: "Workspace agent, paused", count: count, paused: true, setup: false)
        default:
            return Chip(shown: true, spoken: count > 0 ? "Workspace agent, \(count) need\(count == 1 ? "s" : "") you" : "Workspace agent",
                        count: count, paused: false, setup: false)
        }
    }

    /// Home's row under the agent's name: "working · 2 tile agents · 2 need
    /// you", "idle", "paused".
    public static func homeStatus(_ dock: Dock, tileAgents: Int, working: Int, count: Int) -> String {
        switch dock {
        case .paused: return "paused"
        case .setup: return "not set up yet"
        case .off: return "turned off for this workspace"
        case .unavailable, .held, .soon: return "not available right now"
        case .offline: return "can't reach xbin"
        case .hidden: return ""
        case .page:
            var parts = [working > 0 ? "working" : "idle"]
            if tileAgents > 0 { parts.append(plural(tileAgents, "tile agent")) }
            if count > 0 { parts.append("\(count) need\(count == 1 ? "s" : "") you") }
            return parts.joined(separator: " · ")
        }
    }

    /// "Mira Okafor or Jonas Lind" (the first two, "and 3 more"); "an admin" when none are known.
    public static func admins(_ names: [String]) -> String {
        let n = names.filter { !$0.isEmpty }
        if n.isEmpty { return "an admin" }
        let shown = n.prefix(AgentChoices.adminsNamed).joined(separator: " or ")
        return n.count > AgentChoices.adminsNamed ? "\(shown) and \(n.count - AgentChoices.adminsNamed) more" : shown
    }

    /// §10's words for what shows in place of the conversation.
    public static func stateWords(_ dock: Dock, state: DelegateState?, admins names: [String] = [], zone: TimeZone = .current)
        -> (title: String, text: String, more: String)? {
        let known = names.contains { !$0.isEmpty }
        let fix = known ? "An admin can fix this: \(admins(names))." : "An admin can fix this."
        func at(_ d: Date?) -> String { d.map { " at \(clock($0, zone: zone))" } ?? "" }
        switch dock {
        case .unavailable:
            return ("Not available right now.",
                    "The workspace agent needs a language model, and this workspace has none connected at the moment. Your earlier conversations and the notebook are kept.", fix)
        case .off:
            return ("Turned off for this workspace.",
                    "An admin turned workspace agents off\(at(state?.workspaceAt)). Nothing an agent started is running on your behalf. Your conversations and notebook are kept for when it is turned on again.", "")
        case .paused:
            return ("Paused by you\(at(state?.pausedAt)).",
                    "Your agent can't read or change anything in the workspace until you resume. Tile agents that are already running keep going; their questions still come to you.", "")
        case .held:
            switch state?.held ?? "" {
            case "older":
                return ("Waiting for a newer xbin.",
                        "This workspace is running an older xbin than the one that last saved your agent's data. To keep that data safe the agent stays off until xbin is updated again. Nothing has been changed or removed.", "")
            case "unavailable":
                var why = state?.heldWhy ?? ""
                if why.hasSuffix(".") { why.removeLast() }
                return ("Not available on this xbin.",
                        "The workspace agent can't run here right now\(why.isEmpty ? "" : ": \(why)"). Your conversations and notebook are kept.", fix)
            default:
                return ("Locked after a restart.",
                        "Your agent's conversations and notebook are encrypted, and the workspace was restarted. They stay locked until an admin unlocks the workspace. Nothing is lost.", fix)
            }
        case .offline:
            return ("Can't reach xbin.", "Showing what was loaded before. Approvals need a connection.", "")
        case .soon:
            return ("Workspace agents are on.",
                    "Approvals, what your agent did and your preferences work here already. The agent's own conversation is not part of this xbin yet: it arrives with an update.", "")
        case .hidden, .setup, .page:
            return nil
        }
    }

    /// Who changes the switch that is on, and where — the app's own line
    /// under ``stateWords`` (the web's dock has the controls beside the
    /// words; the app has none of an admin's, so it says where they are).
    /// "": nothing to add (the person's own Resume is on the screen).
    public static func whoChanges(_ dock: Dock, state: DelegateState?) -> String {
        switch dock {
        case .off: return "A workspace admin turns workspace agents on again: on the web, in the workspace agent's setup."
        case .unavailable: return "A workspace admin connects a language model: on the web, under Language models."
        case .held:
            switch state?.held ?? "" {
            case "older": return "Whoever runs this workspace updates xbin; nothing here can."
            case "unavailable": return "Whoever runs this workspace changes how xbin is run; nothing here can."
            default: return "A workspace admin unlocks the workspace, on the web."
            }
        case .offline: return "It comes back by itself once xbin can be reached."
        case .hidden, .setup, .paused, .soon, .page: return ""
        }
    }

    /// The three setup steps an admin sees, read-only in the app (setup is
    /// the web's: "Open the setup on the web").
    public static func setupSteps(state: DelegateState?, llmConfigured: Bool, hosted: Bool) -> [(title: String, text: String, done: Bool, tag: String)] {
        let on = state?.workspace ?? false
        let who = state?.who
        let chosen = who?.chosen ?? false
        let n = who?.entries ?? 0
        return [
            ("Connect a language model",
             llmConfigured ? (hosted ? "Your host provides the models and sets the limits; those can't be changed here." : "Connected.")
                           : "None is connected. Use a provider key, or a model your organisation runs itself.",
             llmConfigured, hosted ? "Set by your host" : ""),
            ("Turn workspace agents on",
             on ? "On. You can turn it off again at any time; every agent stops at once." : "Off. You can turn it off again at any time; every agent stops at once.",
             on, ""),
            ("Choose who gets one",
             chosen ? ((who?.everyone ?? false) ? "Everyone in this workspace." : "\(n) \(n == 1 ? "person or org" : "people and orgs") so far.")
                    : "Nobody has one yet. Everyone, or the people and orgs you pick. Orgs can add their own rules.",
             chosen, ""),
        ]
    }

    public static let setupIntro = (title: "Set up the workspace agent",
                                    text: "One agent per person that plans work across tiles and asks before anything changes. It is off until you finish these three steps. Nobody else sees it yet.")

    // MARK: A tile agent's card (a `session` node)

    public struct SessionCard: Sendable, Equatable {
        public var tile: String
        public var harness: String
        /// An icon of the vocabulary and a word.
        public var glyph: String
        public var word: String
        /// "", warn, ok, danger.
        public var tone: String
        public var line: String
        public var note: String
        /// "Open" or "Answer".
        public var button: String
        public var waits: Bool
    }

    /// What a tile agent's card says, from xbind's compact session row
    /// (the web page's `agentCard`, with the app's capitalisation left to
    /// the view): Answer when it waits for the person — only they can.
    public static func sessionCard(_ s: AgentSessionRow, tileName: String, harnessName: String) -> SessionCard {
        let harness = harnessName.isEmpty ? (s.provider.isEmpty ? "Coding agent" : s.provider) : harnessName
        var c = SessionCard(tile: tileName, harness: harness, glyph: "pause", word: "stopped", tone: "", line: s.last, note: "",
                            button: "Open", waits: false)
        if s.waits {
            c.glyph = "bell"; c.word = "waiting for you"; c.tone = "warn"; c.waits = true
            c.line = s.questions > 0 && s.pending == 0 ? "It asks you a question." : "It asks your permission."
            c.note = "Only you can answer."
            c.button = "Answer"
            return c
        }
        // it came up signed out (the row's needsSignin, D267): its brief is held, and only its person signs it in
        if s.needsSignin, s.status != "ended", s.status != "exited" {
            c.glyph = "bell"; c.word = "waiting for your sign-in"; c.tone = "warn"; c.waits = true
            c.line = "\(harness) isn’t signed in here. Its brief is held and goes in once you sign in."
            c.note = "Only you can sign it in."
            c.button = "Sign in…"
            return c
        }
        switch s.status {
        case "starting": c.glyph = "clock"; c.word = "starting"
        case "running", "cancelling": c.glyph = "clock"; c.word = "working"
        case "idle": c.glyph = "check"; c.word = "finished"; c.tone = "ok"
        case "error": c.glyph = "error"; c.word = "failed"; c.tone = "danger"
        case "ended", "exited":
            if s.endedBy == "restart" {
                c.glyph = "pause"; c.word = "stopped for the update"; c.tone = "warn"
                c.line = "It didn't finish, and it can't be continued: xbin has no transcript of it. Brief a new one."
            } else {
                c.glyph = "check"; c.word = "finished"; c.tone = "ok"
            }
        default: break
        }
        return c
    }
}

/// What waits for the person because of their agent — the rows the app's
/// inbox adds above the sessions (the web tray's `needs`, and the decisions
/// its batch's rows offer: D266), oldest first.
public struct AgentNeed: Sendable, Equatable, Identifiable {
    /// `retry`: a start that was approved and didn't open, which its person
    /// tries again on the sheet (D250 review L3; the app's since D253).
    public enum Kind: String, Sendable { case request, changeset, retry }
    public var kind: Kind
    public var id: String
    public var title: String
    /// The facts joined in one line (the web tray's `note`) — what an older
    /// row drew; the rows now draw ``parts``, each an element of its own.
    public var note: String
    public var at: Date?
    /// A follow-up the app's row allows (D253; ``StartWords/appInPlace(_:)``):
    /// its text whole on the row, Send beside Deny and Review…. nil: the
    /// row's Review… opens the sheet.
    public var inline: InPlace?
    /// The row's facts, each an element of its own (an in-place follow-up's
    /// session, the asked and expires times, that it replaces an earlier
    /// request; a Try again's why; a proposal's notes).
    public var chips: [String] = []
    public var parts: [String] = []
    public var signInId: String = ""
    /// Another request the app's row allows because it shows all its
    /// approval binds (D266; ``RowWords/appRowAllow(_:takes:)``): its
    /// line, parts and text whole, and Allow beside Deny and Review….
    public var allow: RowAllow?
    /// The row's quiet decision: "Deny" a request of a kind the app knows,
    /// "Reject" a proposed plan or admin changes, "" none (``RowWords/rowDeny``).
    public var deny: String = ""
    /// The agent's conversation that filed a request (xbind's `session`;
    /// "" unknown, and for a proposal): consecutive rows of one share a
    /// header (D269, ``DecideWords/groupsOf``).
    public var conversation: String = ""
    /// A proposal that disables or deletes a tile (D353): "delete" |
    /// "disable" — the row says what is asked, in the danger tone; "" none.
    public var danger: String = ""

    public init(kind: Kind, id: String, title: String, note: String, at: Date?, inline: InPlace? = nil, chips: [String] = [], parts: [String] = [], signInId: String = "",
                allow: RowAllow? = nil, deny: String = "", conversation: String = "") {
        self.kind = kind
        self.id = id
        self.title = title
        self.note = note
        self.at = at
        self.inline = inline
        self.chips = chips
        self.parts = parts
        self.signInId = signInId
        self.allow = allow
        self.deny = deny
        self.conversation = conversation
    }

    /// What the row decides in place, if anything: the kind of its Allow
    /// ("message" | "continue" | a RowAllow's kind) — "" none. A change of it
    /// moves what is under the person's finger: the list arms again.
    public var decides: String { inline?.kind ?? allow?.kind ?? "" }

    public static func rows(requests: [DelegateRequest], changesets: [AdminChangeSet], failed: [DelegateRequest] = [], now: Date = Date(), zone: TimeZone = .current,
                            takes: Set<String> = StartWords.currentTakes) -> [AgentNeed] {
        var rows: [AgentNeed] = []
        for r in requests where r.isPending {
            let inline = StartWords.appInPlace(r, takes: takes)
            let allow = inline == nil ? RowWords.appRowAllow(r, takes: takes) : nil
            rows.append(AgentNeed(kind: .request, id: r.id, title: inline?.title ?? DelegationWords.needTitle(r),
                                  note: DelegationWords.asked(created: r.created, expires: r.expires, now: now, zone: zone), at: r.created,
                                  inline: inline, chips: inline?.chips ?? allow?.chips ?? StartWords.startChips(r),
                                  parts: StartWords.askedParts(created: r.created, expires: r.expires, replaces: r.replaces != nil, now: now, zone: zone),
                                  signInId: inline == nil ? "" : StartWords.signInIdOf(r), allow: allow,
                                  deny: RowWords.rowDeny(kind: "request", review: true, request: r), conversation: r.conversation))
        }
        for b in StartWords.batch(requests: [], failed: failed, now: now, zone: zone) {
            rows.append(AgentNeed(kind: .retry, id: b.id, title: b.title, note: "", at: b.at, parts: b.parts))
        }
        for c in changesets where c.isProposed {
            let w = DelegationWords.needChangeTitle(c)
            let exp = c.expires.flatMap { $0 > now ? "expires in \(DelegationWords.left($0.timeIntervalSince(now)))" : nil } ?? ""
            let danger = DangerWords.act(c) // a plan that disables or deletes a tile says what it asks (D353)
            // (the shared words join a proposal's notes with "·": the row shows each as its own element, as the web's batch does)
            var row = AgentNeed(kind: .changeset, id: c.id, title: danger.isEmpty ? w.title : DangerWords.need(c), note: [w.note, exp].filter { !$0.isEmpty }.joined(separator: " · "),
                                at: c.created, parts: (w.note.components(separatedBy: " · ") + [exp]).filter { !$0.isEmpty },
                                deny: RowWords.rowDeny(kind: "changeset", review: true))
            row.danger = danger
            rows.append(row)
        }
        return rows.sorted { ($0.at ?? .distantPast) < ($1.at ?? .distantPast) }
    }
}
