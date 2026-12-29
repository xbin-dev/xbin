import Foundation

// What a row of Needs you lets its person decide without opening the sheet
// (D266) — a port of the web chrome's /vendor/agent-row-words.js (rowAllow,
// rowDeny), held to it by the vectors native/tools/delegation-words.mjs
// makes (`rowAllow` in start-words.json; DelegationRowWordsTests).
//
// THE RULE: a row offers Allow only where the row itself shows everything
// the approval binds, as xbind reads it — and allows exactly what the sheet
// would allow as it first shows (once, its preselection, no tick, nothing
// remembered) — a start that names a saved sign-in its Start accepts
// (D268) with that sign-in, its warning on the row as on the sheet.
// Anything the sheet would ask a choice of, warn about, or
// show that a row can't, keeps the row at Deny and Review…. Deny (Reject
// for a plan or admin changes) is on every row that decides: denying needs
// no reading. When in doubt, no Allow.
//
// The app's own gate on top (``RowWords/appRowAllow(_:takes:)``): its rows
// have no Show all, so a row allows only a text it shows whole — at most 6
// lines and 400 characters (``StartWords/appRowFits(_:)``) — and only where
// its xbind holds the text's length for that kind; never at an
// accessibility text size (the view's: those rows are Review… alone).

/// The Allow a row offers for a pending request (the web's rowAllow).
public struct RowAllow: Sendable, Equatable {
    /// "call" | "template" | "web" | "mcp" | "start".
    public var kind: String
    public var title: String
    /// Facts, each an element of its own.
    public var chips: [String]
    /// A mono line drawn whole (the call, the tile's or server's path; "" none).
    public var line: String
    /// Small facts, each an element of its own.
    public var parts: [String]
    /// What the row's box is labelled ("Sends", "Address", "Arguments",
    /// "What it will be told").
    public var textLabel: String
    /// What the row's box shows — whole on the app's row (``RowWords/appRowAllow``).
    public var text: String
    /// What the row says in place of the box when the text is empty ("" none).
    public var empty: String
    /// xbind says xbin wrote the text (a start's update brief): its opening
    /// paragraph moves after the goal (``StartWords/rowText``).
    public var byXbin: Bool
    public var label: String
    public var spoken: String
    /// What Allow sends, but how much of the text was on screen, which the
    /// row adds where `seenText` (``RowWords/rowBody(_:)``) — exactly the
    /// sheet's Allow as it first shows (``StartWords/sheetBody``).
    public var body: JSONValue
    public var seenText: Bool
    /// The start's one sign-in decision is its person's saved sign-in's own
    /// tick (``StartWords/signinTick``, D267): the web's row carries that
    /// line, unticked. The app's row never does — such a start is its
    /// sheet's (``RowWords/appRowAllow``), where the tick is.
    public var tick: Bool = false
    /// A start's brief where xbind marked xbin's standing lines at its end
    /// (D270): those lines, one closed element under `text` (what is above
    /// them, the only text measured against the row); "" none.
    public var standing: String = ""
    /// The saved sign-in its Start accepts (D268, ``StartWords/signinWith``):
    /// the sheet's red warning, on the row — and Start uses it. nil for
    /// anything else.
    public var signin: RowSignin?
}

/// A start's sign-in as its row warns of it (D268; the web's row's
/// `signin`): which saved sign-in (named from the person's own list by id),
/// the coding agent, and the sheet's words.
public struct RowSignin: Sendable, Equatable {
    public var id: String
    public var name: String
    /// "This session runs on your Claude Code sign-in."
    public var fact: String
    public var risk: String
}

public enum RowWords {
    /// The request kinds a row may allow — what else xbind files is the
    /// sheet's (a newer kind: Review… alone).
    public static let rowKinds: Set<DelegateRequest.Kind> = [.call, .template, .web, .mcp, .session]
    /// The request kinds this chrome knows, so a row may deny them (a kind
    /// it doesn't know is never decided here).
    public static let decides: Set<DelegateRequest.Kind> = [.call, .session, .template, .message, .web, .mcp, .end]

    // what each kind's preview holds as xbind writes it (delegateapi.go, delegateweb.go, delegatemcp.go): anything else it
    // says — an outside server, a host, a sign-in, a warning, a shape that came later — is the sheet's
    static let preview: [DelegateRequest.Kind: Set<String>] = [
        .call: ["class", "reversible", "tile", "owner", "level", "role", "standing", "readWeb", "warnings"],
        .template: ["class", "reversible", "create", "readWeb"],
        .web: ["class", "reversible", "url", "host", "orgs", "why", "readWeb"],
        .mcp: ["class", "reversible", "tile", "server", "serverName", "tool", "title", "description", "readOnly", "arguments", "pin", "changed", "standing", "readWeb"],
    ]
    static let create: Set<String> = ["template", "path", "owner", "partition"]
    static let textTypes: Set<String> = ["", "application/json", "text/plain"]
    /// A start's part on a tile's fresh home.
    public static let freshHome = "A fresh home: nothing from yours is visible to this tile"

    private static func hides(_ s: String) -> Bool { DelegationWords.reveal(s).hidden > 0 }
    private static func onlyKeys(_ o: JSONValue?, _ keys: Set<String>) -> Bool {
        guard let obj = o?.objectValue else { return false }
        return obj.keys.allSatisfy { keys.contains($0) }
    }
    private static func str(_ v: JSONValue?) -> String { v?.stringValue ?? "" }
    private static func nonEmpty(_ s: String) -> String? { s.isEmpty ? nil : s }

    // a body xbind shows whole, as text the row draws as it is
    private static func plainBody(_ r: DelegateRequest) -> Bool {
        !r.bodyBinary && r.bodyShown && !StartWords.truthy(r.preview["body"]) && !hides(r.body) && StartWords.textBytes(r.body) == r.bodySize
    }

    /// The Allow a row of Needs you offers for a pending request, or nil
    /// (Deny and Review… only).
    public static func rowAllow(_ r: DelegateRequest, takes: Set<String> = StartWords.currentTakes) -> RowAllow? {
        guard r.state == .pending, rowKinds.contains(r.kind) else { return nil }
        let p: JSONValue = r.preview.objectValue != nil ? r.preview : .object([:])
        // the sheet says what it may come from, or the warning
        if StartWords.truthy(p["readWeb"]) || !(p["warnings"]?.arrayValue ?? []).isEmpty { return nil }
        if r.kind != .session, !onlyKeys(p, preview[r.kind] ?? []) { return nil }
        let base = RowAllow(kind: "", title: DelegationWords.needTitle(r), chips: [], line: "", parts: [], textLabel: "", text: "", empty: "", byXbin: false,
                            label: DelegationWords.allowLabel(r, choice: .once), spoken: DelegationWords.allowSpoken(r, choice: .once),
                            body: DelegationWords.approveBody(r, choice: .once), seenText: !StartWords.boundText(r).isEmpty)
        switch r.kind {
        case .call: return callRow(r, p, base)
        case .template: return templateRow(r, p, base)
        case .web: return webRow(r, base)
        case .mcp: return mcpRow(r, base)
        default: return startRow(r, p, base, takes)
        }
    }

    // a tile call: its method and path whole on a line, its body in the box (the lock screen's rule without its size: D241)
    private static func callRow(_ r: DelegateRequest, _ p: JSONValue, _ base: RowAllow) -> RowAllow? {
        let method = r.method, target = r.target
        let ct = (r.contentType.split(separator: ";", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? "")
            .trimmingCharacters(in: .whitespacesAndNewlines).lowercased()
        guard !r.tilePath.isEmpty, !hides(r.tilePath), !method.isEmpty, method != "GET", method != "HEAD", !target.isEmpty, !hides(target),
              !target.unicodeScalars.contains(where: { $0 == "\r" || $0 == "\n" || $0 == "\t" }), plainBody(r), textTypes.contains(ct) else { return nil }
        if let cls = p["class"]?.stringValue, !cls.isEmpty, !cls.hasPrefix("tile-") { return nil } // not a write to a tile's API
        var a = base
        a.kind = "call"; a.line = "\(method) \(target)"; a.textLabel = "Sends"; a.text = r.body; a.empty = "nothing: the call has no body"
        return a
    }

    // a new tile: what xbind read of it — the template, the place, whose — and the body as sent
    private static func templateRow(_ r: DelegateRequest, _ p: JSONValue, _ base: RowAllow) -> RowAllow? {
        let c = p["create"]
        guard onlyKeys(c, create), plainBody(r) else { return nil }
        let template = str(c?["template"]), path = str(c?["path"])
        guard !hides(template), !hides(path) else { return nil }
        var a = base
        a.kind = "template"
        // (an owner xbind doesn't state is xbin's to decide at creation: said as that, not as "owned by …")
        let owner = DelegationWords.ownerWords(r)
        a.chips = [template.isEmpty ? "the default template" : "template \(template)", r.preview["create"]?["owner"]?.stringValue != nil ? "owned by \(owner)" : "owner: \(owner)"]
        a.line = path.isEmpty ? "xbin picks its place" : path
        a.textLabel = "Sends"; a.text = r.body; a.empty = "nothing: the call has no body"
        return a
    }

    // a web page: its whole address in the box, why xbin asks
    private static func webRow(_ r: DelegateRequest, _ base: RowAllow) -> RowAllow? {
        let w = DelegationWords.webRows(r)
        guard !w.url.isEmpty, ![w.url, w.host, w.why].contains(where: hides) else { return nil }
        var a = base
        a.kind = "web"; a.parts = [w.why]; a.textLabel = "Address"; a.text = w.url
        return a
    }

    // an MCP tool of the workspace's own tiles: the server, the tool, its mark, the arguments as sent. An outside server's,
    // a tool that changed since, is the sheet's
    private static func mcpRow(_ r: DelegateRequest, _ base: RowAllow) -> RowAllow? {
        let m = DelegationWords.mcpRows(r)
        guard !m.call.outside, m.call.changed.isEmpty, !m.call.tool.isEmpty,
              ![m.call.server, m.call.path, m.call.tool, m.call.arguments].contains(where: hides) else { return nil }
        var a = base
        a.kind = "mcp"; a.chips = [m.call.server, "tool \(m.call.tool)"]; a.line = m.call.path; a.parts = [m.marked]
        a.textLabel = "Arguments"; a.text = m.call.arguments
        return a
    }

    // a tile agent's start, as its sheet PRESELECTS it — the coding agent, its model and mode, the network, the brief — and
    // nothing else the sheet would have its person choose: no sign-in decision but the saved sign-in's own tick
    // (signinDecision, signinTick: no trust line, no sign-in first), no Home question, no bypass mode, no suggestion not
    // taken, no resume or session to continue (the continue's own row), nothing the sheet doesn't show (a VM, a GPU).
    // The web's row draws that tick; here it only marks the row (tick), which the app leaves to its sheet (appRowAllow).
    // A start whose Start accepts the sign-in it names (D268) carries signin: the sheet's warning, drawn on the row
    private static func startRow(_ r: DelegateRequest, _ p: JSONValue, _ base: RowAllow, _ takes: Set<String>) -> RowAllow? {
        let s = p["session"] ?? .object([:])
        let hs = s["choices"]?["harnesses"]?.arrayValue ?? []
        let t = StartWords.truthy
        let pick = StartWords.pickOf(r)
        let tick = StartWords.signinTick(r, pick: pick, takes: takes)
        // (on several tiles: its sheet's — a row each, and Allow once every one was seen)
        guard SeveralWords.on(r) < 2, !hs.isEmpty, !t(s["continue"]), !t(s["resume"]), !t(s["modeNotTaken"]), !t(s["modelNotTaken"]), !t(s["modeHeld"]), !t(s["resumeModeNotTaken"]), !t(s["vm"]), !t(s["gpu"]),
              homeQuestion(r) == nil, !StartWords.signinDecision(r, pick: pick, takes: takes) || tick else { return nil }
        guard let h = hs.first(where: { $0["id"]?.stringValue == pick.harness }),
              let mode = (h["modes"]?.arrayValue ?? []).first(where: { $0["id"]?.stringValue == pick.mode }), !t(mode["explicit"]) else { return nil }
        let eff = StartWords.picked(r, pick)
        let rows = DelegationWords.sessionRows(eff)
        let tile = nonEmpty(str(s["tile"])) ?? r.tilePath
        guard !hides(rows.brief), !hides(str(h["name"])), !hides(tile) else { return nil }
        let home = homeOf(r)
        var a = base
        a.kind = "start"; a.label = "Start"; a.spoken = "Start"
        a.chips = [nonEmpty(str(h["name"])) ?? str(h["id"]), pick.model.isEmpty ? "its default model" : "model \(pick.model)",
                   "mode \(nonEmpty(str(mode["name"])) ?? nonEmpty(str(mode["id"])) ?? "its own default")", StartWords.modeChip(eff.session["asks"]?.boolValue == true)]
        a.line = tile
        a.parts = ([rows.network, rows.others] + (home != nil && home?["mode"]?.stringValue != "own" ? [freshHome] : []) + [rows.briefBy]).filter { !$0.isEmpty }
        // (where xbind marked xbin's standing lines at the brief's end, the box is what is above them and the lines one element
        // under it, D270: only that text is measured against the row, and rowBody counts the lines once it is whole)
        a.textLabel = "What it will be told"; a.text = rows.standing.isEmpty ? rows.brief : rows.briefText; a.standing = rows.standing
        a.empty = "(nothing: it starts without a message)"
        a.byXbin = s["briefBy"]?.stringValue == "xbin"
        // (the sheet's: sheetBody over allowBase — their knows and seen joined)
        a.body = .object(StartWords.joinBody(DelegationWords.approveBody(eff, choice: .once, takes: takes).objectValue ?? [:], StartWords.pickBody(r, pick, takes: takes)))
        a.seenText = true
        a.tick = tick
        if let sw = StartWords.signinWith(r, pick: pick, takes: takes) {
            let w = StartWords.offerWords(name: sw.name, without: "")
            a.signin = RowSignin(id: sw.id, name: sw.name, fact: w.fact, risk: w.risk)
        }
        return a
    }

    /// A start's home as xbind previewed it (`preview.session.home`: {mode,
    /// trust?}), or nil (D255) — the web's homeOf.
    public static func homeOf(_ r: DelegateRequest) -> JSONValue? {
        guard r.kind == .session, let h = r.session["home"], h.objectValue != nil else { return nil }
        return h
    }

    /// The start's Home question — the tile isn't the person's and they
    /// haven't trusted it — or nil (the web's homeQuestion): its sheet's.
    public static func homeQuestion(_ r: DelegateRequest) -> JSONValue? {
        guard let h = homeOf(r), ["fresh", "copy"].contains(h["mode"]?.stringValue ?? ""), let q = h["trust"], q.objectValue != nil else { return nil }
        return q
    }

    /// A row's quiet decision: "Deny" a request of a kind this chrome knows,
    /// "Reject" a proposed plan or admin changes, "" none (the web's rowDeny).
    public static func rowDeny(kind: String, review: Bool, request: DelegateRequest? = nil) -> String {
        if kind == "changeset" { return review ? "Reject" : "" }
        guard kind == "request", let request, decides.contains(request.kind) else { return "" }
        return "Deny"
    }

    /// What a row's Allow sends: its body, with how much of its text was on
    /// screen where the approval binds one — all of it, on the app's row.
    public static func rowBody(_ a: RowAllow) -> JSONValue {
        a.seenText ? .object(StartWords.withSeenText(a.body.objectValue ?? [:], onScreen: StartWords.rowSeen(text: a.text, standing: a.standing, all: true))) : a.body
    }

    /// The app's row's Allow: ``rowAllow(_:)`` where the row shows its text
    /// whole (no Show all on a phone's row: 6 lines, 400 characters) and its
    /// xbind holds how much of it was on screen — `seen-text`, and
    /// `seen-text-kinds` for the kinds that aren't a start; a start this
    /// xbind can't hold to what the row shows is the sheet's — and so is a
    /// start with a saved sign-in to tick: the app's row carries no tick.
    public static func appRowAllow(_ r: DelegateRequest, takes: Set<String> = StartWords.currentTakes) -> RowAllow? {
        // (a start whose Start accepts the sign-in it names has no tick: its row offers Start with the warning, D268)
        guard let a = rowAllow(r, takes: takes), !a.tick, takes.contains(StartWords.seenText), StartWords.appRowFits(a.text) else { return nil }
        if a.kind == "start" {
            guard StartWords.olderRefusal(r, pick: StartWords.pickOf(r), takes: takes).isEmpty else { return nil }
        } else if !takes.contains(StartWords.seenTextKinds) {
            return nil
        }
        return a
    }
}
