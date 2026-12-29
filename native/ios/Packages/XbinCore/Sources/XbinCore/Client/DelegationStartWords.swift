import Foundation

// A tile agent's start the person picks on the sheet, a follow-up that
// continues the agent's own session, a message to a tile agent that acts
// without asking, and a start tried again (D250–D253) — a port of the web
// chrome's /vendor/agent-start-words.js, so the app's sheet and its Needs
// you rows decide by the same rules and say the same words as the web's.
// Pure; DelegationStartWordsTests holds it to the JS with the vectors made
// by native/tools/delegation-words.mjs (`starts`, `messages`, `rows`,
// `batch`, `sheet`).
//
// Everything is read from xbind's answers (docs/protocol/delegation.md): a
// start's preview.session — what it opens with, `choices` (what may be
// picked), `from` (where each part came from), `suggested`, `modeNotTaken`,
// `modelNotTaken` and `modeHeld` (the agent's suggestion, and xbind's lines for
// a model it couldn't take and a mode it held to asking: D380), `continue` (the agent's own idle
// session the start would continue) — and a message's preview.message.
// A fact is never joined to another with "·": lists of facts, each drawn as
// an element of its own.

/// What the person has picked on a start's sheet so far (the web's `pick`).
public struct StartPick: Sendable, Equatable {
    public var harness: String
    public var model: String
    public var mode: String
    /// "Remember for this tile", ticked.
    public var remember: Bool
    /// Continuing the session the start offers (`preview.session.continue`).
    public var cont: Bool
    /// The pickers the person changed, in the order they did ("harness",
    /// "model", "mode").
    public var changed: [String]
    /// The model and mode a coding agent the person switched to reset to
    /// its own defaults: the defaults, not the person's pick.
    public var defaulted: [String]
    /// Where the model a coding agent the person switched to came with came
    /// from — xbind's `modelFrom` on it (D380: "agent", "tile",
    /// "preference"); "" none.
    public var modelFrom: String = ""
    /// Likewise its mode — xbind's `modeFrom` on it (D380: "preference",
    /// "tile", "agent", "held"); "" none.
    public var modeFrom: String = ""

    public init(harness: String, model: String, mode: String, remember: Bool = false, cont: Bool = false, changed: [String] = [], defaulted: [String] = [], modelFrom: String = "", modeFrom: String = "") {
        self.harness = harness
        self.model = model
        self.mode = mode
        self.remember = remember
        self.cont = cont
        self.changed = changed
        self.defaulted = defaulted
        self.modelFrom = modelFrom
        self.modeFrom = modeFrom
    }
}

/// One of the sheet's pickers: Coding agent, Model or Mode.
public struct StartPicker: Sendable, Equatable, Identifiable {
    public struct Option: Sendable, Equatable, Hashable {
        public var value: String
        public var label: String
    }
    /// "harness" | "model" | "mode".
    public var id: String
    public var label: String
    public var value: String
    public var options: [Option]
    /// Where the value came from, as the sheet says it under the picker
    /// ("remembered for this tile", "your pick", …; "" none).
    public var from: String
    /// A plain note under it ("" none).
    public var note: String
    /// What the agent suggested and isn't picked for the person ("" none).
    public var warn: String
    /// The note is xbind's line for a mode held to asking (D380): neutral,
    /// never drawn as a warning.
    public var held: Bool = false

    /// The option that is picked ("" — a value no option has).
    public var valueLabel: String { options.first { $0.value == value }?.label ?? "" }
}

/// The sheet's choosing part for a start (the web's `startView`).
public struct StartView: Sendable, Equatable {
    /// The session a start would continue.
    public struct Cont: Sendable, Equatable {
        public var session: String
        /// "Continue the Claude Code session from 10:52 with this follow-up".
        public var label: String
        /// "Start a new session instead".
        public var sub: String
        /// Its facts: coding agent, model, mode, the sign-in it carries.
        public var chips: [String]
        /// Which saved sign-in it carries, by id ("" none).
        public var signInId: String
    }
    public struct Remember: Sendable, Equatable {
        public var shown: Bool
        public var label: String
        public var note: String
        public var keepsMode: Bool
    }
    /// None while it continues a session (that session keeps its own).
    public var pickers: [StartPicker]
    public var cont: Cont?
    public var continuing: Bool
    public var remember: Remember
    /// The picked mode asks before acting.
    public var asks: Bool
    /// The mode as a fact: "asks before acting" | "acts without asking".
    public var modeChip: String
    /// The plain line under it ("" when it asks).
    public var fact: String
    /// Allow's words: "Start" | "Send" (continuing).
    public var label: String
    /// The call, for Details: "POST /api/xbin/term/sessions".
    public var details: String
}

/// A message to a tile agent's session, as the sheet shows it.
public struct MessageView: Sendable, Equatable {
    public var heading: ApprovalHeading
    public var title: String
    /// The session's facts as chips.
    public var agent: [String]
    public var signInId: String
    public var text: String
    public var why: String
    public var label: String
}

/// A follow-up's text as a Needs you row shows it (the web's `rowText`).
public struct RowText: Sendable, Equatable {
    /// All of it is shown.
    public var whole: Bool
    public var lead: String
    /// xbin's own brief's opening paragraph, moved after the goal ("" none).
    public var opening: String
    public var note: String
    /// The part on screen: what `seen.textLen` counts.
    public var shown: String
}

/// A follow-up its person may allow on its row (the web's `inPlace`).
public struct InPlace: Sendable, Equatable {
    /// "message" | "continue".
    public var kind: String
    public var title: String
    public var chips: [String]
    public var text: String
    public var byXbin: Bool
    /// What Send sends (before how much of the text was on screen).
    public var body: JSONValue
    /// A continue's brief, where xbind marked xbin's standing lines at its
    /// end (D270): those lines, drawn as one closed element under `text`
    /// (what is above them) — "" none.
    public var standing: String = ""
}

/// One row of the batch of what waits (the web's `batch`) — the requests
/// that wait and the starts that may be tried again.
public struct BatchRow: Sendable, Equatable, Identifiable {
    /// "request" | "retry" | "session" (one that waits for its person's sign-in).
    public var kind: String
    public var id: String
    public var title: String
    public var chips: [String]
    public var signInId: String
    /// Its facts, each an element of its own (asked, expires; why it failed).
    public var parts: [String]
    /// "Review…" | "Send" | "Try again" | "Sign in…".
    public var action: String
    public var review: Bool
    public var inline: InPlace?
    public var at: Date?
    /// A session's row: its tile ("" for the rest).
    public var tile: String = ""
}

public enum StartWords {
    /// Where a start's choice came from, as the sheet says it under each picker.
    public static let from: [String: String] = [
        "tile": "remembered for this tile", "preference": "your preference", "agent": "suggested by your agent", "default": "the default", "you": "your pick",
        // a mode held to asking: the coding agent the agent named would have acted without asking where the person's own asks (D380)
        "held": "asks, as your own choice does",
    ]
    /// A model's and a coding agent's `from` the list says beside it: the person's own, and the agent's (a connector's says nothing).
    static let modelFrom: Set<String> = ["tile", "preference", "agent"]

    /// The words the sheet says around a text it sends (the web's SHEET).
    public enum Sheet {
        public static let unread = "Show all of the text to allow it"
        public static let reachEnd = "Scroll to the end of the text to allow it"
        public static let sent = "sent exactly like this"
        public static let sentOnce = "sent exactly like this, once"
        public static let whereItGoes = "Where it goes"
        public static let agentRow = "Tile agent"
        public static let messageRow = "Message"
        public static let details = "Details"
        /// A row's: xbin's own brief's opening paragraph, after the goal (``rowText``).
        public static let opensWith = "It opens with: "
        /// The app's, where its workspace's xbind is older than what it would
        /// have to say (``olderRefusal(_:pick:takes:)``).
        public static let olderXbind = "This xbin is out of date: update it, or use the web"
    }

    /// What an approve and a Try again may carry beyond v0.3.84's, as this
    /// app's xbind says it (`GET /delegate/state` `takes`, D253): the text's
    /// length (seen-text), a continue's session (seen-session), a Try
    /// again's continue (retry-continue), an app's decision of a message
    /// (device-message). An xbind that says none is older: the app sends it
    /// only what it takes and declines what it couldn't hold the app to.
    /// …and since D266 the text's length for a tile call's, a new tile's, a
    /// web page's and an MCP tool's text too (seen-text-kinds: ``boundText``);
    /// since D268 an approval that accepts the sign-in a start names
    /// (``signinStart``) and a plan's apply that says which sign-in each line
    /// showed (``planSeen``); since D269 a denial's words (``denyNote``).
    public static let currentTakes: Set<String> = ["seen-text", "seen-session", "retry-continue", "device-message", "seen-text-kinds", signinStart, denyNote, planSeen]

    /// The approve's word (knows) that approving a start accepts the saved
    /// sign-in its sheet named (D268; the web's SIGNIN_START): with it xbind
    /// puts the sign-in it offers (held to `seen.signInId`) into the session
    /// unless the approval says `signin: false` — "Start without my sign-in".
    public static let signinStart = "signin-with-start"
    /// `takes`: a deny and a reject take `{note}`, the person's words for
    /// their agent (D269) — sent only where listed (an older xbind reads the
    /// body strictly).
    public static let denyNote = "deny-note"
    /// `takes`: a plan's apply says, per line in `signin`, which saved sign-in
    /// its review showed (`seen: {"<n>": {signInId}}`, D268).
    public static let planSeen = "plan-seen"

    /// The start's Start is the acceptance of the sign-in it names (D268):
    /// xbind filed it so (`preview.session.signInWithStart`) and takes the
    /// word that says it. A start an older xbind filed — or one filed by an
    /// xbind that doesn't take the word — keeps its line to tick (D267).
    public static func withStart(_ r: DelegateRequest, takes: Set<String> = currentTakes) -> Bool {
        r.kind == .session && session(r)["signInWithStart"]?.boolValue == true && takes.contains(signinStart)
    }

    /// The word in `takes` that an approve's `seen.textLen` is held for the
    /// kinds ``boundText`` reads (D266): with it, a sheet and a row of those
    /// kinds say how much of their text was on screen.
    public static let seenTextKinds = "seen-text-kinds"

    /// The approve's word that `seen.textLen` says how much of the text was
    /// on screen (D252).
    public static let seenText = "seen-text"

    /// A follow-up shown whole on the web's row: at most 12 lines and 1,200
    /// characters; a longer one shows 3 lines (at most 280 characters).
    public static let rowFitLines = 12
    public static let rowFitChars = 1200
    public static let rowLines = 3
    public static let rowChars = 280
    /// …and on the app's Needs you row (D253): at most 6 lines and 400
    /// characters — any other opens the sheet.
    public static let appRowLines = 6
    public static let appRowChars = 400

    // MARK: Reading a start

    static func session(_ r: DelegateRequest) -> JSONValue { r.preview["session"] ?? .object([:]) }
    static func str(_ v: JSONValue?) -> String { v?.stringValue ?? "" }
    /// JavaScript's truthiness, for a value read from xbind.
    static func truthy(_ v: JSONValue?) -> Bool {
        guard let v else { return false }
        switch v {
        case .null: return false
        case .bool(let b): return b
        case .int(let i): return i != 0
        case .double(let d): return d != 0 && !d.isNaN
        case .string(let s): return !s.isEmpty
        case .array, .object: return true
        }
    }
    static func harnesses(_ s: JSONValue) -> [JSONValue] { s["choices"]?["harnesses"]?.arrayValue ?? [] }
    /// The agent's own idle session the start would continue, when it offers one.
    static func contOf(_ s: JSONValue) -> JSONValue? {
        guard let c = s["continue"], c.objectValue != nil, truthy(c["session"]) else { return nil }
        return c
    }
    static func modes(_ h: JSONValue?) -> [JSONValue] { h?["modes"]?.arrayValue ?? [] }

    /// The mode as the one fact the sheet, the batch and the app show of it (D251).
    public static func modeChip(_ asks: Bool) -> String { asks ? "asks before acting" : "acts without asking" }

    /// The sheet's first pick: what xbind preselected — continuing the
    /// session there when the start offers one — remember unticked; a Try
    /// again (state failed) preselects the picks that were approved, never
    /// the sign-in tick.
    public static func pickOf(_ r: DelegateRequest) -> StartPick {
        let s = session(r)
        if r.state == .failed, let ch = r.chosen {
            return StartPick(harness: nonEmpty(str(ch["provider"])) ?? str(s["provider"]), model: str(ch["model"]), mode: str(ch["mode"]),
                             cont: truthy(ch["continue"]))
        }
        let c = contOf(s)
        return StartPick(harness: nonEmpty(str(c?["provider"])) ?? str(s["provider"]), model: str(s["model"]), mode: str(s["mode"]), cont: c != nil)
    }

    /// The person continues the session there, or starts a new one — on what
    /// xbind preselected for a new one.
    public static func contChoice(_ pick: StartPick, _ r: DelegateRequest, _ cont: Bool) -> StartPick {
        let s = session(r)
        var next = pick
        if cont, let c = contOf(s) {
            next.cont = true
            next.harness = str(c["provider"])
            next.changed = pick.changed.filter { $0 != "harness" }
            return next
        }
        next.cont = false
        next.harness = str(s["provider"])
        next.model = str(s["model"])
        next.mode = str(s["mode"])
        next.changed = []
        next.defaulted = []
        next.modelFrom = ""
        next.modeFrom = ""
        return next
    }

    /// The pick after the person changed one picker — a coding agent changed
    /// brings the model and mode the chain preselects for it, xbind's `model`,
    /// `modelFrom`, `mode` and `modeFrom` on it (D380), or — from an xbind
    /// that doesn't say them — its default model and default mode.
    public static func choose(_ pick: StartPick, _ r: DelegateRequest, field: String, value: String) -> StartPick {
        var next = pick
        if !next.changed.contains(field) { next.changed.append(field) }
        next.defaulted = pick.defaulted.filter { $0 != field }
        switch field {
        case "harness":
            next.harness = value
            if let h = harnesses(session(r)).first(where: { str($0["id"]) == value }) {
                let chain = h["model"]?.stringValue ?? ""
                let modeFrom = str(h["modeFrom"]), chainMode = h["mode"]?.stringValue
                let mode = !modeFrom.isEmpty && modes(h).contains(where: { str($0["id"]) == chainMode }) ? chainMode : nil
                next.model = chain
                next.mode = mode ?? str(h["defaultMode"])
                next.changed = next.changed.filter { $0 != "model" && $0 != "mode" }
                next.defaulted = (chain.isEmpty ? ["model"] : []) + (mode == nil ? ["mode"] : [])
                next.modelFrom = chain.isEmpty ? "" : str(h["modelFrom"])
                next.modeFrom = mode == nil ? "" : modeFrom
            }
        case "model": next.model = value
        case "mode": next.mode = value
        default: break
        }
        next.remember = true // a pick of their own: offered to keep — they can untick it
        return next
    }

    /// The pick once its start was read again for fewer tiles (the web's
    /// repick): what the person changed stays where it can still be had, else
    /// what the start preselects now; a new session they chose stays one.
    public static func repick(_ pick: StartPick, _ r: DelegateRequest) -> StartPick {
        let s = session(r)
        if continuing(s, pick) != nil { return pick }
        func has(_ list: [JSONValue], _ id: String) -> Bool { list.contains { str($0["id"]) == id } }
        if !pick.cont, !pick.changed.isEmpty, let h = harnesses(s).first(where: { str($0["id"]) == pick.harness }),
           has(h["models"]?.arrayValue ?? [], pick.model), has(modes(h), pick.mode) { return pick }
        return pick.cont ? pickOf(r) : contChoice(pickOf(r), r, false)
    }

    /// Whether the pick continues the session the start offers.
    static func continuing(_ s: JSONValue, _ pick: StartPick) -> JSONValue? {
        guard let c = contOf(s), pick.cont, pick.harness == str(c["provider"]) else { return nil }
        return c
    }

    /// The start as the person has picked it so far: the request with its
    /// preview.session drawn for that pick (the coding agent's name, the
    /// mode and whether it asks, the model, and THAT coding agent's sign-in
    /// offer and network). A request without choices is itself.
    public static func picked(_ r: DelegateRequest, _ pick: StartPick) -> DelegateRequest {
        let s = session(r)
        guard var o = s.objectValue else { return r }
        if let c = continuing(s, pick) {
            // continuing the session there: its own sign-in, a fact of that session (D251: no tick again, nothing
            // accepted: D268)
            o["signInId"] = .string(str(c["signInId"]))
            o["signInTrust"] = .null
            o["signInWithStart"] = false
            return with(r, o)
        }
        guard let h = harnesses(s).first(where: { str($0["id"]) == pick.harness }) else { return r }
        let mode = modes(h).first { str($0["id"]) == pick.mode }
        let same = str(h["id"]) == str(s["provider"])
        o["provider"] = h["id"] ?? .string("")
        o["providerName"] = h["name"] ?? .null
        o["mode"] = .string(pick.mode)
        o["asks"] = .bool(mode?["asks"]?.boolValue == true)
        o["model"] = .string(pick.model)
        for k in ["net", "netLabel"] { if let n = h[k], !n.isNull { o[k] = n } } // (else the start's own)
        if let si = h["signIn"], !si.isNull { o["signIn"] = si } else if !same { o["signIn"] = .string("") }
        o["signInId"] = .string(nonEmpty(str(h["signInId"])) ?? (same ? str(s["signInId"]) : ""))
        if let t = h["signInTrust"], truthy(t) { o["signInTrust"] = t } else if same, let t = s["signInTrust"], truthy(t) { o["signInTrust"] = t } else { o["signInTrust"] = .null }
        return with(r, o)
    }

    private static func with(_ r: DelegateRequest, _ session: [String: JSONValue]) -> DelegateRequest {
        var out = r
        var p = r.preview.objectValue ?? [:]
        p["session"] = .object(session)
        out.preview = .object(p)
        return out
    }

    /// A session a start (or a message) goes to, as its facts — coding
    /// agent, model, mode, the sign-in it carries, and its own reach as
    /// xbind recorded it (``reachChips(_:)``).
    public static func contChips(_ c: JSONValue?) -> [String] {
        let name = nonEmpty(str(c?["providerName"])) ?? nonEmpty(str(c?["provider"])) ?? "the tile agent"
        let model = str(c?["model"])
        return ([name, model.isEmpty ? "" : "model \(model)", modeChip(c?["asks"]?.boolValue == true),
                 str(c?["signInId"]).isEmpty ? "" : "uses your \(name) sign-in"] + reachChips(c)).filter { !$0.isEmpty }
    }

    /// A continued session's own reach, from xbind's record of it
    /// (`continue.net`, `netLabel`, `api`) — in place of a new session's
    /// Network and Other tiles rows, which the sheet hides while it
    /// continues one: its network ("its model only" offline), and whether
    /// it can call tile APIs (a token, and a network that reaches xbind).
    /// Nothing where xbind said nothing (a request filed before D253). The
    /// web's reachChips.
    public static func reachChips(_ c: JSONValue?) -> [String] {
        guard let c else { return [] }
        let net = c["net"]?.stringValue
        let label = nonEmpty(str(c["netLabel"])) ?? net ?? ""
        let place = net == nil ? "" : net == "none" ? "its model only" : label == "internet" ? "internet" : label.isEmpty ? "" : "network \(label)"
        let api = c["api"]?.boolValue.map { $0 && net != "none" ? "can call tile APIs" : "can call no other tile" } ?? ""
        return [place, api].filter { !$0.isEmpty }
    }

    private static func modeOptions(_ h: JSONValue) -> [StartPicker.Option] {
        modes(h).map { x in
            let name = nonEmpty(str(x["name"])) ?? nonEmpty(str(x["id"])) ?? "its own default"
            return StartPicker.Option(value: str(x["id"]), label: "\(name), \(x["explicit"]?.boolValue == true ? "skips every check" : modeChip(x["asks"]?.boolValue == true))")
        }
    }

    private static func explicitNote(_ m: JSONValue?, _ h: JSONValue) -> String {
        guard let m, m["explicit"]?.boolValue == true else { return "" }
        return "\(nonEmpty(str(m["name"])) ?? str(m["id"])) skips every check of \(str(h["name"]))'s own"
    }

    /// "Remember for this tile" as the sheet offers it: it keeps only what
    /// the person changed — any mode but a bypass one (D251).
    /// The coding agent picked is the one the agent named, left as xbind
    /// preselected it: nothing of it is the person's to keep (D380).
    static func agentsHarness(_ r: DelegateRequest, _ pick: StartPick) -> Bool {
        let s = session(r)
        return str(s["from"]?["harness"]) == "agent" && pick.harness == str(s["provider"])
    }

    private static func rememberWords(_ continuing: Bool, _ hs: [JSONValue], _ h: JSONValue?, _ pick: StartPick, agents: Bool = false) -> StartView.Remember {
        let mode = modes(h).first { str($0["id"]) == pick.mode }
        let explicit = mode?["explicit"]?.boolValue == true
        let note = mode != nil && explicit
            ? "Your next start here preselects the coding agent and model you changed. A mode that skips every check is picked each time."
            : "Your next start here preselects what you changed."
        return .init(shown: !continuing && !agents && !hs.isEmpty && h != nil, label: "Remember for this tile", note: note, keepsMode: mode != nil && !explicit)
    }

    /// The sheet's choosing part for a start.
    public static func startView(_ r: DelegateRequest, _ pick: StartPick, zone: TimeZone = .current) -> StartView {
        let s = session(r)
        let fromOf = s["from"], sug = s["suggested"]
        let hs = harnesses(s)
        let h = hs.first { str($0["id"]) == pick.harness }
        let c = contOf(s)
        let isContinuing = continuing(s, pick) != nil
        func fromWords(_ f: String) -> String {
            let key = pick.changed.contains(f) ? "you" : pick.defaulted.contains(f) ? "default" : f == "model" && !pick.modelFrom.isEmpty ? pick.modelFrom
                : f == "mode" && !pick.modeFrom.isEmpty ? pick.modeFrom : str(fromOf?[f])
            return from[key] ?? ""
        }
        var pickers: [StartPicker] = []
        if DelegateRequest.resumes(s), let h {
            // a resume keeps its coding agent and model; its mode is picked again — a bypass one it ran in last is never
            // taken: it resumes in its coding agent's work mode, and says what it was in (D251 review M2)
            let m = modes(h).first { str($0["id"]) == pick.mode }
            let was = str(s["resumeModeNotTaken"])
            pickers.append(StartPicker(id: "mode", label: "Mode", value: pick.mode, options: modeOptions(h), from: "", note: explicitNote(m, h),
                                       warn: was.isEmpty ? "" : "Resumes in \(nonEmpty(str(s["mode"])) ?? "its own default mode"), not \(was) (skips every check)"))
        } else if !isContinuing, !hs.isEmpty {
            let suggested = str(sug?["harness"])
            // whose each coding agent is beside each one not picked — the person's own (remembered, preferred) one pick from the
            // agent's preselected one (D380: xbind's `from` on it; an older xbind's, the suggestion only)
            pickers.append(StartPicker(id: "harness", label: "Coding agent", value: pick.harness,
                                       options: hs.map { x in
                                           let id = str(x["id"])
                                           let whose = nonEmpty(str(x["from"])) ?? (id == suggested ? "agent" : "")
                                           return .init(value: id, label: modelFrom.contains(whose) && id != pick.harness ? "\(str(x["name"])) (\(from[whose] ?? whose))" : str(x["name"]))
                                       },
                                       from: fromWords("harness"), note: "", warn: ""))
            if let h {
                // whose a model is beside each one not picked — the person's own (remembered, preferred) one pick from the
                // agent's preselected suggestion (D380); the picked one's says it under the picker
                let models: [StartPicker.Option] = (h["models"]?.arrayValue ?? []).map { m in
                    let id = str(m["id"]), whose = str(m["from"])
                    return .init(value: id, label: id.isEmpty ? "its default" : modelFrom.contains(whose) && id != pick.model ? "\(id) (\(from[whose] ?? whose))" : id)
                }
                // xbind's line for a model the agent suggested that the start isn't on (D380): beside the coding agent it was said of
                let notTakenLine = str(s["modelNotTaken"])
                let modelNotTaken = !notTakenLine.isEmpty && str(h["id"]) == str(s["provider"]) ? notTakenLine : ""
                pickers.append(StartPicker(id: "model", label: "Model", value: pick.model, options: models, from: fromWords("model"),
                                           note: h["modelsKnown"]?.boolValue == true ? "" : "The models xbin knows of; \(str(h["name"])) lists its own once it runs",
                                           warn: modelNotTaken))
                let notTakenOf = str(s["modeNotTaken"])
                let notTaken = !notTakenOf.isEmpty && str(h["id"]) == str(s["provider"]) && pick.mode != notTakenOf ? notTakenOf : ""
                // xbind's line for the agent's coding agent held to a mode that asks, as theirs asks (D380): while it and that mode are picked
                let heldLine = str(s["modeHeld"])
                let held = !heldLine.isEmpty && str(h["id"]) == str(s["provider"]) && pick.mode == str(s["mode"]) ? heldLine : ""
                // held TO its asking mode (from.mode "held"): xbin did the safe thing — a neutral note, said once (in the from
                // words' place); one with no mode that asks keeps a mode that acts without asking — a warning
                let asking = !held.isEmpty && str(fromOf?["mode"]) == "held"
                let m = modes(h).first { str($0["id"]) == pick.mode }
                let notTakenWords = notTaken.isEmpty ? "" : "Your agent suggested \(notTaken), which skips every check: not picked."
                let explicit = explicitNote(m, h)
                pickers.append(StartPicker(id: "mode", label: "Mode", value: pick.mode, options: modeOptions(h), from: asking ? "" : fromWords("mode"),
                                           note: !explicit.isEmpty ? explicit : asking ? held : "",
                                           // the agent's suggestion of a bypass mode, never preselected (only the person names one); the
                                           // line for one with no mode that asks
                                           warn: [notTakenWords, asking ? "" : held].filter { !$0.isEmpty }.joined(separator: " "),
                                           held: asking && explicit.isEmpty))
            }
        }
        let ps = session(picked(r, pick))
        let asks = isContinuing ? c?["asks"]?.boolValue == true : ps["asks"]?.boolValue == true
        var cont: StartView.Cont?
        if let c {
            let name = nonEmpty(str(c["providerName"])) ?? str(c["provider"])
            let started = DelegateTime.date(c["started"])
            cont = .init(session: str(c["session"]),
                         label: "Continue the \(name) session\(started.map { " from \(DelegationWords.clock($0, zone: zone))" } ?? "") with this follow-up",
                         sub: "Start a new session instead", chips: contChips(c), signInId: str(c["signInId"]))
        }
        return StartView(pickers: pickers, cont: cont, continuing: isContinuing,
                         // a resume picks its mode only; a Try again remembers nothing (a retry takes no remember: D253), nor a start on several tiles
                         remember: DelegateRequest.resumes(s) || r.state == .failed || SeveralWords.on(r) > 1 ? .init(shown: false, label: "", note: "", keepsMode: false)
                             : rememberWords(isContinuing, hs, h, pick, agents: agentsHarness(r, pick)),
                         asks: asks, modeChip: modeChip(asks), fact: asks ? "" : SeveralWords.on(r) > 1 ? SeveralWords.acts : DelegationWords.modeFact, label: isContinuing ? "Send" : "Start",
                         details: "\(nonEmpty(r.method) ?? "POST") \(nonEmpty(r.target) ?? "/api/xbin/term/sessions")")
    }

    /// What the approval sends of the pick (POST …/approve): `{knows:
    /// ["continue"], seen: {signInId, net[, harness, mode]}, harness, model,
    /// mode, remember?, continue: false?}` — only for a start with choices;
    /// `{}` for anything else, and for an older xbind's start (it takes no pick).
    public static func pickBody(_ r: DelegateRequest, _ pick: StartPick, takes: Set<String> = currentTakes) -> [String: JSONValue] {
        let s = session(r)
        guard r.kind == .session, !harnesses(s).isEmpty else { return [:] }
        // seen: what this sheet shows of what xbind resolves again when it is decided — the sign-in it offers, the
        // network — held to it there: a change since is refused, nothing decided, and the sheet looks again (D250 review L2)
        let ps = session(picked(r, pick))
        var seen: [String: JSONValue] = ["signInId": .string(str(ps["signInId"])), "net": .string(str(ps["net"]))]
        var out: [String: JSONValue] = ["knows": ["continue"]]
        // approving a new session is accepting the sign-in it names (D268): said, and held to seen.signInId — a continue
        // carries its session's own (D251); an xbind that doesn't take the word keeps the tick
        if withStart(r, takes: takes), continuing(s, pick) == nil { out["knows"] = ["continue", .string(signinStart)] }
        if DelegateRequest.resumes(s) { // a resume picks its mode again, nothing else (D251 review M2)
            out["seen"] = .object(seen)
            out["mode"] = .string(pick.mode)
            return out
        }
        if let c = continuing(s, pick) {
            // continuing: the session keeps its own — held to it as shown: its coding agent and mode (D251)
            if takes.contains("seen-session") {
                seen["harness"] = .string(str(c["provider"]))
                seen["mode"] = .string(str(c["mode"]))
            }
            out["seen"] = .object(seen)
            out["continue"] = true // said, not left to a default (a Try again continues only when told: D253)
            return out
        }
        out["seen"] = .object(seen)
        if contOf(s) != nil { out["continue"] = false }
        out["harness"] = .string(pick.harness)
        out["model"] = .string(pick.model)
        out["mode"] = .string(pick.mode)
        if pick.remember && !agentsHarness(r, pick) { out["remember"] = true } // (nothing of the agent's coding agent is kept: D380)
        return out
    }

    /// A text's length as xbind counts it: UTF-8 bytes (seen.textLen).
    public static func textBytes(_ text: String) -> Int { text.utf8.count }

    /// An approve body that says how much of the text was on screen when
    /// its person clicked (`onScreen`, the part shown): knows "seen-text".
    public static func withSeenText(_ body: [String: JSONValue], onScreen: String) -> [String: JSONValue] {
        var out = body
        var knows = (body["knows"]?.arrayValue ?? []).compactMap(\.stringValue)
        if !knows.contains(seenText) { knows.append(seenText) }
        out["knows"] = .array(knows.map { .string($0) })
        var seen = body["seen"]?.objectValue ?? [:]
        seen["textLen"] = .int(Int64(textBytes(onScreen)))
        out["seen"] = .object(seen)
        return out
    }

    /// An approve body of `base` (``DelegationWords/approveBody``'s) with a
    /// start's pick (``pickBody``'s) over it — their `knows` and `seen`
    /// joined, never one dropped for the other (the web's joinBody, D268).
    public static func joinBody(_ base: [String: JSONValue], _ pick: [String: JSONValue]) -> [String: JSONValue] {
        var out = base.merging(pick) { _, new in new }
        if let b = base["knows"]?.arrayValue, let p = pick["knows"]?.arrayValue {
            var seen = Set<JSONValue>(), knows: [JSONValue] = []
            for k in p + b where seen.insert(k).inserted { knows.append(k) }
            out["knows"] = .array(knows)
        }
        if let b = base["seen"]?.objectValue, let p = pick["seen"]?.objectValue { out["seen"] = .object(b.merging(p) { _, new in new }) }
        return out
    }

    /// What the sheet's Allow sends: `base` (``DelegationWords/approveBody``'s
    /// `{grant, scope?, unseen?}`) with the pick, how much of the text it
    /// sends was on screen (a start's brief, a message; a Try again's too:
    /// xbind holds it to all of a brief as an approve), and for a Try again
    /// (state failed: `POST …/retry`) only what a retry takes — no grant,
    /// nothing remembered, and continue as the sheet shows it, said either
    /// way where the start offers a session. The web's sheet
    /// sends the same (sheetBody). `takes`: what this app's xbind takes
    /// (``currentTakes``); an older one gets only what it takes — and what it
    /// can't be held to is declined beforehand (``olderRefusal``), never sent
    /// stripped.
    public static func sheetBody(_ r: DelegateRequest, pick: StartPick?, onScreen: String, base: JSONValue = ["grant": "once"],
                                 takes: Set<String> = currentTakes) -> JSONValue {
        var body = base.objectValue ?? [:]
        if let pick { body = joinBody(body, pickBody(r, pick, takes: takes)) }
        // (an xbind before D252 reads an approve strictly: the length goes only to one that takes it; the other kinds' bound
        // text to one that says it holds it there too — D266)
        if takes.contains(seenText), r.kind == .message || r.kind == .session || (!boundText(r).isEmpty && takes.contains(seenTextKinds)) {
            body = withSeenText(body, onScreen: onScreen)
        }
        // a Try again keeps the pick's continue — true or false, as its sheet shows: absent, xbind opens a new session
        if r.state == .failed { for k in ["grant", "scope", "unseen", "remember"] { body[k] = nil } }
        return .object(body)
    }

    /// The text a person reads of a request whose approval sends no brief
    /// and no message but binds a text all the same, as xbind shows it (""
    /// none) — a tile call's or a new tile's body when it is text, a web
    /// page's address, an MCP tool's arguments. Its sheet and its row say
    /// how much of it was on screen (``withSeenText``), and xbind holds them
    /// to all of it, as for a brief (D266; the web's boundText, xbind's
    /// internal/server boundText).
    public static func boundText(_ r: DelegateRequest) -> String {
        switch r.kind {
        case .call, .template:
            return r.bodyBinary || !r.bodyShown || truthy(r.preview["body"]?["binary"]) ? "" : r.body
        case .web: return str(r.preview["url"])
        case .mcp: return str(r.preview["arguments"])
        default: return ""
        }
    }

    /// Why this app won't send `r`'s approval to an xbind that takes
    /// `takes` ("" it will): what the sheet shows couldn't be held to as
    /// shown there — a message (v0.3.84 can't tell an app that shows it
    /// from one that doesn't), a continue (nor hold it to the session
    /// shown), a Try again of a start that offers a session (it would
    /// continue that one by default). Never sent stripped (D253).
    public static func olderRefusal(_ r: DelegateRequest, pick: StartPick?, takes: Set<String>) -> String {
        switch r.kind {
        case .message where !takes.contains("device-message"): return Sheet.olderXbind
        case .session:
            let s = session(r)
            if let pick, continuing(s, pick) != nil, !takes.contains("seen-session") { return Sheet.olderXbind }
            if r.state == .failed, contOf(s) != nil, !takes.contains("retry-continue") { return Sheet.olderXbind }
            return ""
        default: return ""
        }
    }

    /// The sheet's heading: a message's; a start the person continues
    /// ("Continue the session in …?"); a start tried again ("Try again to
    /// start a tile agent in …?"); else the request's own.
    public static func sheetHeading(_ r: DelegateRequest, _ view: StartView? = nil) -> ApprovalHeading {
        let h = DelegationWords.heading(r)
        guard r.kind == .session else { return h }
        if let on = SeveralWords.heading(r, continuing: view.map(\.continuing)) { return on }
        if view?.continuing == true { return ApprovalHeading(before: "Continue the session in ", strong: h.strong, after: "?") }
        if r.state == .failed, r.failureRetry { return ApprovalHeading(before: "Try again to start a tile agent in ", strong: h.strong, after: "?") }
        return h
    }

    /// What a start's session is told first — xbind's reading (preview.session.prompt).
    public static func briefOf(_ r: DelegateRequest) -> String { str(session(r)["prompt"]) }

    // MARK: A start's sign-in (D266, D267)

    /// A start as picked (``pickOf(_:)``'s, unless said) asks its person
    /// something about its sign-in that only its sheet can — the saved
    /// sign-in's tick, a trust line, a sign-in first: its sheet draws a
    /// Sign-in row (the web's sessionRows' `signin`). A row of Needs you
    /// never starts such a start (D266): it is Deny and Review… there. The
    /// web's signinDecision — the one predicate.
    public static func signinDecision(_ r: DelegateRequest, pick: StartPick? = nil, takes: Set<String> = currentTakes) -> Bool {
        guard r.kind == .session else { return false }
        let s = session(picked(r, pick ?? pickOf(r)))
        // its Start accepts the sign-in it names (D268): only a trust line is left to ask
        if signinWith(r, pick: pick, takes: takes) != nil { return truthy(s["signInTrust"]) }
        let offered = !(s["signInId"]?.stringValue ?? "").isEmpty
        let needed = s["signIn"]?.stringValue == "needed" && s["provider"]?.stringValue != nil
        return offered || needed || truthy(s["signInTrust"])
    }

    /// The saved sign-in approving a start accepts (D268; the web's
    /// signinWith).
    public struct SigninWith: Sendable, Equatable {
        /// The sign-in's id — the chrome names it from the person's own list.
        public var id: String
        /// The coding agent's name.
        public var name: String
        /// The tile's trust question, a separate answer (nil none): the web's
        /// sheet's line — in the app, without it the session runs without
        /// the sign-in.
        public var trust: JSONValue?
    }

    /// The saved sign-in approving the start as picked accepts — where xbind
    /// says its Start is the acceptance (``withStart``) and names one for the
    /// coding agent picked (`signInId`). nil for anything else: a session the
    /// start continues (it carries its own), a pick that names none, and a
    /// start an older xbind filed (its line is ticked: ``signinTick``).
    public static func signinWith(_ r: DelegateRequest, pick: StartPick? = nil, takes: Set<String> = currentTakes) -> SigninWith? {
        guard withStart(r, takes: takes) else { return nil }
        let pk = pick ?? pickOf(r)
        if continuing(session(r), pk) != nil { return nil }
        let ps = session(picked(r, pk))
        guard let id = ps["signInId"]?.stringValue, !id.isEmpty else { return nil }
        let t = ps["signInTrust"]
        return SigninWith(id: id, name: nonEmpty(str(ps["providerName"])) ?? nonEmpty(str(ps["provider"])) ?? "coding agent", trust: t?.objectValue != nil ? t : nil)
    }

    /// The saved sign-in's own tick is the start's ONE sign-in decision: a
    /// saved sign-in is offered and no trust line comes with it (the web's
    /// signinTick, D267) — never on a start whose Start accepts the sign-in
    /// (D268: no tick). The web's row of Waiting for you carries that
    /// tick; the app's row doesn't (``RowWords/appRowAllow``): its sheet does.
    public static func signinTick(_ r: DelegateRequest, pick: StartPick? = nil, takes: Set<String> = currentTakes) -> Bool {
        guard r.kind == .session, !withStart(r, takes: takes) else { return false }
        let s = session(picked(r, pick ?? pickOf(r)))
        return !(s["signInId"]?.stringValue ?? "").isEmpty && !truthy(s["signInTrust"])
    }

    /// The sheet's words for a start whose coding agent would begin signed
    /// out (the web's SIGNED_OUT, D267): said above its buttons, and its
    /// Allow's own words for starting so — the secondary choice.
    public enum SignedOut {
        public static func line(_ name: String) -> String {
            "\(name) would start signed out: its brief waits until you sign in"
        }
        public static let start = "Start signed out"
        /// The web's row, where its tick would sign it in.
        public static func row(_ name: String) -> String { "\(name) would start signed out: tick your sign-in to start it" }
        /// The web's row, where there is no saved sign-in to tick.
        public static func review(_ name: String) -> String { "\(name) isn't signed in here: Review… to sign in" }
        /// A start that names the sign-in, its person chose "Start without my
        /// sign-in" (D268).
        public static func without(_ name: String) -> String {
            "Without your sign-in \(name) starts signed out: its brief waits"
        }
    }

    /// The coding agent's name when the start as picked would begin signed
    /// out — xbind says it needs a sign-in (`signIn` "needed") and no saved
    /// sign-in goes in: none is ticked for it (an older xbind's start), or
    /// its person starts it without the one its Start would accept (D268:
    /// `without`) — else "". Not for a session the start continues (it has
    /// its own), nor a Try again. The web's signedOutStart.
    public static func signedOutStart(_ r: DelegateRequest, pick: StartPick?, signinTicked: Bool = false, without: Bool = false,
                                      takes: Set<String> = currentTakes) -> String {
        guard r.kind == .session, r.state != .failed else { return "" }
        let p = pick.map { picked(r, $0) } ?? r
        let s = session(p)
        if truthy(s["continuing"]) { return "" }
        if let pick, let c = contOf(s), pick.cont, pick.harness == str(c["provider"]) { return "" }
        let id = str(s["signInId"])
        let signed = withStart(p, takes: takes) ? !id.isEmpty && !without : signinTicked && !id.isEmpty
        guard s["signIn"]?.stringValue == "needed", !signed else { return "" }
        return nonEmpty(str(s["providerName"])) ?? nonEmpty(str(s["provider"])) ?? "The coding agent"
    }

    /// The saved sign-in this app may tick onto a start as picked (D267, the
    /// app's since D266): the one xbind OFFERS for that coding agent
    /// (`signInId`) — only where it asks no trust (`signInTrust`: that line is
    /// the web's sheet's), the start doesn't continue a session (that one
    /// keeps its own) and its Start isn't the acceptance (D268: a warning,
    /// ``signinWith``); "" none. Ticked, the approval carries `signin: true`
    /// (``DelegationWords/approveBody``'s `signin`), never by default.
    public static func tickableSignIn(_ r: DelegateRequest, pick: StartPick, takes: Set<String> = currentTakes) -> String {
        guard r.kind == .session, r.isDecidable, continuing(session(r), pick) == nil, !withStart(r, takes: takes) else { return "" }
        let s = session(picked(r, pick))
        guard !truthy(s["signInTrust"]) else { return "" }
        return str(s["signInId"])
    }

    /// A start's sign-in on xbin's approval (the web's offerWords): what the
    /// session runs on without it; an older xbind's start's line to tick and
    /// its warning; and where approving the start is accepting it (D268) the
    /// red warning — no tick.
    public struct OfferWords: Sendable, Equatable {
        /// What the session runs on without the sign-in.
        public var runs: String
        /// An older xbind's start: the line to tick (the sign-in's name drawn after it).
        public var line: String
        /// …and why it is a warned line.
        public var warn: String
        /// D268: what the session runs on, stated (the sign-in's name drawn after it, a chip of its own).
        public var fact: String
        /// …why that is a risk, in one sentence.
        public var risk: String
        /// The sheet's one quiet control to start without it.
        public var optOut: String
        /// What the sheet then says instead.
        public var optedOut: String
        /// The control that takes the opt-out back.
        public var optIn: String
    }

    public static func offerWords(name: String, without: String) -> OfferWords {
        let n = name.isEmpty ? "coding agent" : name
        let runs = without == "connector" ? "Runs on the workspace's model." : without == "own" ? "Runs on this tile's own \(n) login."
            : without == "needed" ? "Starts signed out: the workspace's model doesn't serve \(n) here" : "Runs without your saved sign-in."
        return OfferWords(runs: runs, line: "Use my \(n) sign-in for this session",
                          warn: "Your workspace agent directs this session: that could expose your sign-in",
                          fact: "This session runs on your \(n) sign-in.",
                          risk: "Your workspace agent directs it and reads what it prints: that could expose your sign-in.",
                          optOut: "Start without my sign-in", optedOut: "Starts without your sign-in. \(runs)", optIn: "Use my sign-in")
    }

    /// The trust line's words where approving a start accepts its sign-in
    /// (the web's trustWords' `untrusted`).
    public static let trustUntrusted = "Without it, it starts without your sign-in"

    // MARK: A session that waits for its person's sign-in (D267)

    /// The coding agents' names where a row carries only the id (a session
    /// row: GET /term/sessions) — the web's PROVIDER_NAMES.
    public static let providerNames: [String: String] = ["xbin": "xbin Agent", "claude": "Claude Code", "codex": "Codex", "gemini": "Gemini CLI", "opencode": "OpenCode"]

    /// A session the person's workspace agent started that waits for their
    /// sign-in, as its row of what waits (the web's batch, `needsSignin`):
    /// only they can sign it in; its brief goes in once they did.
    /// `more`: how many tiles it has beside `tile`.
    public static func signinRow(id: String, tile: String, more: Int = 0, provider: String, providerName: String = "", at: Date? = nil) -> BatchRow {
        let name = nonEmpty(providerName) ?? providerNames[provider] ?? nonEmpty(provider) ?? "The tile agent"
        return BatchRow(kind: "session", id: id, title: "\(name) on \(tile.isEmpty ? "a tile" : tile)\(more > 0 ? " and \(more) more" : "") needs you to sign in", chips: ["started by your agent"], signInId: "",
                        parts: ["only you can sign in", "its brief is sent once you do"], action: "Sign in…", review: false, inline: nil, at: at, tile: tile)
    }

    /// …from a session row as xbind lists it (`GET /term/sessions`): nil
    /// unless it says `needsSignin` and the person's agent started it.
    public static func signinRow(_ s: JSONValue) -> BatchRow? {
        guard s["needsSignin"]?.boolValue == true, s["origin"]?.stringValue == "agent", let id = s["id"]?.stringValue, !id.isEmpty else { return nil }
        let at = DelegateTime.date(s["waitingSince"]) ?? DelegateTime.date(s["updated"]) ?? DelegateTime.date(s["created"])
        return signinRow(id: id, tile: nonEmpty(str(s["cwd"])) ?? str(s["tile"]), more: max(0, (s["tiles"]?.arrayValue?.count ?? 0) - 1), provider: str(s["provider"]), providerName: str(s["providerName"]), at: at)
    }

    /// A pending start as the batch's chips: the coding agent it would run
    /// on and whether it asks ([] for anything else).
    public static func startChips(_ r: DelegateRequest) -> [String] {
        guard r.kind == .session else { return [] }
        let s = session(r)
        if let c = contOf(s) { return contChips(c) }
        let model = str(s["model"])
        return [nonEmpty(str(s["providerName"])) ?? str(s["provider"]), model.isEmpty ? "" : "model \(model)", modeChip(s["asks"]?.boolValue == true)].filter { !$0.isEmpty }
    }

    // MARK: A message to a tile agent that acts without asking

    /// The saved sign-in a follow-up's session carries — a message's, a
    /// continue's — by id ("" none).
    public static func signInIdOf(_ r: DelegateRequest) -> String {
        if r.kind == .message { return str(r.preview["message"]?["signInId"]) }
        guard r.kind == .session, let c = contOf(session(r)) else { return "" }
        return str(c["signInId"])
    }

    public static func messageView(_ r: DelegateRequest) -> MessageView {
        let m = r.preview["message"]
        let provider = DelegationWords.messageAgent(r)
        let mode = str(m?["mode"]), model = str(m?["model"]), signInId = str(m?["signInId"])
        return MessageView(heading: DelegationWords.heading(r), title: DelegationWords.needTitle(r),
                           agent: [provider, mode.isEmpty ? "" : "mode \(mode)", modeChip(false), model.isEmpty ? "" : "model \(model)",
                                   signInId.isEmpty ? "" : "uses your \(provider) sign-in"].filter { !$0.isEmpty },
                           signInId: signInId, text: str(m?["text"]),
                           why: "Not sent if the session's mode or coding agent changed since.",
                           label: "Send")
    }

    /// The text an approval of `r` sends ("" none): a start's brief, a message.
    public static func approvalText(_ r: DelegateRequest) -> String {
        switch r.kind {
        case .message: return messageView(r).text
        case .session: return briefOf(r)
        default: return ""
        }
    }

    // MARK: A follow-up on its row

    private static let briefOpening = "This is a piece of work in this tile, handed to you by "

    /// "1,200": a count as the web's `toLocaleString('en-US')` writes it.
    static func grouped(_ n: Int) -> String {
        var digits = String(n)
        var out = ""
        while digits.count > 3 {
            out = "," + digits.suffix(3) + out
            digits = String(digits.dropLast(3))
        }
        return digits + out
    }

    /// A follow-up's text as its row shows it: whole when it fits (12
    /// lines, 1,200 characters) or `all`; else its first lines and how long
    /// it is. `byXbin`: xbind says xbin wrote it — its opening paragraph
    /// moves after the goal.
    public static func rowText(_ text: String, all: Bool = false, byXbin: Bool = false) -> RowText {
        let chars = text.unicodeScalars.count
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false).count
        var lead = text, opening = ""
        if byXbin, text.hasPrefix(briefOpening), let cut = text.range(of: "\n\n"), cut.lowerBound > text.startIndex {
            opening = String(text[..<cut.lowerBound])
            lead = String(text[cut.lowerBound...].drop { $0 == "\n" })
        }
        let size = "\(lines) \(lines == 1 ? "line" : "lines"), \(grouped(chars)) characters"
        let over = lines > rowFitLines || chars > rowFitChars
        if all || !over { return RowText(whole: true, lead: lead, opening: opening, note: all && over ? size : "", shown: text) }
        let first = lead.split(separator: "\n", omittingEmptySubsequences: false).prefix(rowLines).joined(separator: "\n")
        let head = String(String.UnicodeScalarView(first.unicodeScalars.prefix(rowChars)))
        return RowText(whole: false, lead: head, opening: "", note: size, shown: head)
    }

    /// How much of a row's text was on screen as the row shows it — what
    /// ``withSeenText`` counts: the part shown (``rowText``) and, once that
    /// text is whole, the standing lines drawn under it as one element (D270:
    /// xbin's fixed lines, marked by xbind; closed or open) — then the whole
    /// brief (the web's rowSeen). The app's row shows its text whole.
    public static func rowSeen(text: String, standing: String, all: Bool = false, byXbin: Bool = false) -> String {
        let t = rowText(text, all: all, byXbin: byXbin)
        return t.whole && !standing.isEmpty ? text + standing : t.shown
    }

    /// The app's Needs you row shows all of `text` (D253): at most
    /// ``appRowLines`` lines and ``appRowChars`` characters.
    public static func appRowFits(_ text: String) -> Bool {
        text.split(separator: "\n", omittingEmptySubsequences: false).count <= appRowLines && text.unicodeScalars.count <= appRowChars
    }

    /// A follow-up its person can allow on its row — a message, or a start
    /// that continues the agent's own session there (D251 B2) — nil for
    /// anything else, and for one the sheet must show: text that holds
    /// hidden characters, a conversation that read the web, a start xbind
    /// offers no choices for, one on several tiles (each is a row there).
    public static func inPlace(_ r: DelegateRequest) -> InPlace? {
        guard r.state == .pending, !truthy(r.preview["readWeb"]) else { return nil }
        if r.kind == .message {
            let m = messageView(r)
            guard !m.text.isEmpty, DelegationWords.reveal(m.text).hidden == 0 else { return nil }
            return InPlace(kind: "message", title: m.title, chips: m.agent, text: m.text, byXbin: false, body: ["grant": "once"])
        }
        let s = session(r)
        guard r.kind == .session, SeveralWords.on(r) < 2, let c = contOf(s), !DelegateRequest.resumes(s), !harnesses(s).isEmpty else { return nil }
        let rows = DelegationWords.sessionRows(r), text = rows.brief
        guard !text.isEmpty, DelegationWords.reveal(text).hidden == 0 else { return nil }
        let tile = r.tilePath.split(separator: "/", omittingEmptySubsequences: true).last.map(String.init) ?? "the tile"
        var body: [String: JSONValue] = ["grant": "once"]
        body.merge(pickBody(r, pickOf(r))) { _, new in new }
        // (where xbind marked xbin's standing lines at its end, the row's text is what is above them and the lines one element
        // under it — D270: rowSeen)
        return InPlace(kind: "continue", title: "Continue the \(nonEmpty(str(c["providerName"])) ?? str(c["provider"])) session in \(tile)", chips: contChips(c),
                       text: rows.standing.isEmpty ? text : rows.briefText, byXbin: str(s["briefBy"]) == "xbin", body: .object(body), standing: rows.standing)
    }

    /// …where the app's row may allow it: its text fits the row
    /// (``appRowFits``), and its xbind takes what the row sends.
    public static func appInPlace(_ r: DelegateRequest, takes: Set<String> = currentTakes) -> InPlace? {
        guard takes.contains(seenText), olderRefusal(r, pick: pickOf(r), takes: takes).isEmpty, let x = inPlace(r), appRowFits(x.text) else { return nil }
        return x
    }

    // MARK: The batch

    /// When it was asked and when it expires — two facts, never one joined
    /// line — and that it replaces an earlier request of the agent's
    /// (xbind's `replaces`, D265: the chrome's own words; the sheet shows
    /// xbind's sentence).
    public static func askedParts(created: Date?, expires: Date?, replaces: Bool = false, now: Date = Date(), zone: TimeZone = .current) -> [String] {
        [created.map { "asked \(DelegationWords.clock($0, zone: zone))" } ?? "",
         expires.map { $0 > now ? "expires in \(DelegationWords.left($0.timeIntervalSince(now)))" : "expired" } ?? "",
         replaces ? replacesPart : ""].filter { !$0.isEmpty }
    }

    /// A row's part for a request that replaced an earlier one (D265).
    public static let replacesPart = "replaces an earlier request"

    /// The batch's rows of requests: each pending one once (a follow-up the
    /// web's row allows: `inline`), and each start that may be tried again,
    /// oldest first.
    public static func batch(requests: [DelegateRequest], failed: [DelegateRequest], now: Date = Date(), zone: TimeZone = .current) -> [BatchRow] {
        var rows: [BatchRow] = []
        for r in requests where r.state == .pending {
            let inline = inPlace(r)
            rows.append(BatchRow(kind: "request", id: r.id, title: inline?.title ?? DelegationWords.needTitle(r), chips: inline?.chips ?? startChips(r),
                                 signInId: signInIdOf(r), parts: [SeveralWords.named(r)].filter { !$0.isEmpty } + askedParts(created: r.created, expires: r.expires, replaces: r.replaces != nil, now: now, zone: zone),
                                 action: inline == nil ? "Review…" : "Send", review: true, inline: inline, at: r.created))
        }
        for r in failed where r.state == .failed && r.failureRetry {
            rows.append(BatchRow(kind: "retry", id: r.id, title: "Didn't start: \(DelegationWords.needTitle(r))", chips: [], signInId: "",
                                 parts: [r.failureWhy, "approved by you"].filter { !$0.isEmpty }, action: DelegationWords.tryAgain, review: false, inline: nil, at: r.created))
        }
        return rows.enumerated().sorted { a, b in
            let x = a.element.at?.timeIntervalSince1970 ?? 0, y = b.element.at?.timeIntervalSince1970 ?? 0
            return x != y ? x < y : a.offset < b.offset
        }.map(\.element)
    }

    private static func nonEmpty(_ s: String?) -> String? { (s ?? "").isEmpty ? nil : s }
}

extension DelegateRequest {
    /// `preview.session.resume`, as the web reads it (truthy).
    static func resumes(_ s: JSONValue) -> Bool { StartWords.truthy(s["resume"]) }
}
