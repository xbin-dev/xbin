import Foundation

// "Diagnose context" in the app (D355, the app's half): what each native
// agent menu opens the context debugger on, where that debugger is, and the
// reads of a trajectory the app's compact sheet makes (docs/protocol/trace.md
// §The read interface, §Transports). The debugger itself is the web's: the
// app shows it in a full-screen web view, signed in — xbind's own page for a
// tile agent session (`/xbin/trace#s=<session>`, `#h=<history id>` for an
// ended one) by the app's web ticket, an agent template conversation's own
// page in debug mode (`#debug&trace=<run>`) as a page of that tile.
//
// An entry shows only where xbind lists `trace/1` (GET /whoami's features)
// and the person may read the trajectory: their own sessions (the session
// directory and an agent's history answer the caller's own, exactly who may
// read a session's trace), their workspace agent's conversation on screen.

/// The entries' words: the web's (web/trace/open.js `WORDS`), and the app's own.
public enum TraceWords {
    public static let item = "Diagnose context"
    public static let why = "Why?"
    public static let whyTitle = "Ask why the agent did this here: the answer points at the words in its request"
    public static let loading = "Opening the context debugger…"
    /// The compact sheet's way to the web debugger (iPhone).
    public static let openFull = "Open the full debugger"
    /// Over the full debugger: the app's way back, whatever the page does.
    public static let done = "Done"
    /// The compact sheet where the source runs no detectors (`caps.findings`
    /// false): they are JavaScript and run in the web debugger.
    public static let findingsInFull = "Findings: open the full debugger for findings — its detectors run there."
    public static let noFindings = "No findings: the detectors found nothing to point at."
    public static let noCalls = "No model calls were seen: xbind has only what the agent reported over ACP."
}

/// Whether this xbind serves the debugger (`trace/1` in GET /whoami's features).
public enum TraceFeature {
    public static let word = "trace/1"
    public static func served(_ who: Whoami?) -> Bool { who?.features.contains(word) ?? false }
}

/// What a debugger opens on.
public enum TraceTarget: Hashable, Sendable {
    /// A live tile agent session (`/api/xbin/term/sessions/<id>/trace/…`).
    case session(String)
    /// An ended one, by its history id (`/api/xbin/agent/history/<id>/trace/…`).
    case history(String)
    /// An agent template conversation: its run on the instance `tile`
    /// (`/api/<tile>/runs/<run>/trace/…`; its debugger the tile's own page).
    case run(tile: String, run: Int)

    /// The trace's id shape (web/trace/open.js `ID`): letters, digits, `.`,
    /// `_`, `:`, `-`, at most 128 — nothing else goes into a URL.
    public static func isID(_ s: String) -> Bool {
        let u = s.unicodeScalars
        return (1...128).contains(u.count) && u.allSatisfy { c in
            switch c {
            case "A"..."Z", "a"..."z", "0"..."9", ".", "_", ":", "-": return true
            default: return false
            }
        }
    }

    /// A tile agent session's debugger: live, or ended (its history id is
    /// its session id, as the web's `traceOf` reads a tab). Nil for an id
    /// that isn't one.
    public static func session(_ id: String?, ended: Bool) -> TraceTarget? {
        guard let id, isID(id) else { return nil }
        return ended ? .history(id) : .session(id)
    }

    /// Where its reads are: the prefix every read path continues.
    public var base: String? {
        switch self {
        case .session(let id): return TraceTarget.isID(id) ? "/api/xbin/term/sessions/\(id)/trace" : nil
        case .history(let id): return TraceTarget.isID(id) ? "/api/xbin/agent/history/\(id)/trace" : nil
        case .run(let tile, let run):
            guard run > 0, !tile.isEmpty, !tile.split(separator: "/", omittingEmptySubsequences: false).contains(where: { $0.isEmpty || $0 == "." || $0 == ".." })
            else { return nil }
            return "/api/\(URLComponent.encodePath(tile))/runs/\(run)/trace"
        }
    }
}

/// One opening of the debugger: what, the node to select first, the view.
public struct TraceOpen: Hashable, Sendable, Identifiable {
    public var target: TraceTarget
    /// A node (`call:12`, `msg:m40`…: docs/protocol/trace.md §Refs), or "".
    public var at: String
    /// A view's id (`why`, `inspector`…), or "".
    public var view: String
    /// What the person calls it (the session's name), for the bar.
    public var title: String
    /// What a Why is about, as the screen that asked has it (its message's
    /// text): shown above the question and beside the answer. Not part of
    /// the id.
    public var about: TraceAbout?

    public init(_ target: TraceTarget, at: String = "", view: String = "", title: String = "", about: TraceAbout? = nil) {
        self.target = target
        self.at = TraceOpen.isRef(at) ? at : ""
        self.view = TraceOpen.isView(view) ? view : ""
        self.title = title
        self.about = about
    }

    public var id: String { "\(target)|\(at)|\(view)" }

    /// web/trace/open.js `REF` and `VIEW`.
    public static func isRef(_ s: String) -> Bool {
        let kinds = ["call", "part", "msg", "tool", "cmp", "run", "session", "step", "analysis", "finding"]
        guard let i = s.firstIndex(of: ":"), kinds.contains(String(s[..<i])) else { return false }
        return TraceTarget.isID(String(s[s.index(after: i)...]))
    }
    public static func isView(_ s: String) -> Bool {
        let u = Array(s.unicodeScalars)
        guard (1...64).contains(u.count), ("a"..."z").contains(u[0]) else { return false }
        return u.allSatisfy { ("a"..."z").contains($0) || ("0"..."9").contains($0) || $0 == "." || $0 == "_" || $0 == "-" }
    }

    /// xbind's page's fragment (web/trace/open.js `linkHash`): `s=<id>` or
    /// `h=<id>`, then `at=`, `view=` — nil for a conversation (its own page).
    public var pageFragment: String? {
        let head: String
        switch target {
        case .session(let id): head = "s=\(id)"
        case .history(let id): head = "h=\(id)"
        case .run: return nil
        }
        var p = [head]
        if !at.isEmpty { p.append("at=\(URLComponent.encode(at))") }
        if !view.isEmpty { p.append("view=\(URLComponent.encode(view))") }
        return p.joined(separator: "&")
    }

    /// A conversation's debugger: its tile's own page in debug mode
    /// (web/agent-dock-trace.js `debugUrl`): `debug&trace=<run>&at=…&view=…`.
    public var tileFragment: String? {
        guard case .run(_, let run) = target, run > 0 else { return nil }
        var p = ["debug", "trace=\(run)"]
        if !at.isEmpty { p.append("at=\(URLComponent.encode(at))") }
        if !view.isEmpty { p.append("view=\(URLComponent.encode(view))") }
        return p.joined(separator: "&")
    }
}

/// The reads the compact sheet makes, and an analysis's start and stop.
public enum TraceRoute {
    public static func head(_ t: TraceTarget) -> APIRequest? { t.base.map { APIRequest("GET", "\($0)/head") } }

    /// The call index's columns the sheet draws: the context's size per call
    /// and its flags (a compaction ended right before it: bit 8).
    public static let curveFields = ["in", "cached", "flags"]

    public static func calls(_ t: TraceTarget, from: Int = 1, limit: Int = 5000) -> APIRequest? {
        t.base.map { APIRequest("GET", "\($0)/calls?from=\(from)&limit=\(limit)&fields=\(curveFields.joined(separator: ","))") }
    }
    public static func findings(_ t: TraceTarget) -> APIRequest? { t.base.map { APIRequest("GET", "\($0)/findings?from=0&limit=200") } }
    public static func analyses(_ t: TraceTarget) -> APIRequest? { t.base.map { APIRequest("GET", "\($0)/analyses?from=0&limit=20") } }
    public static func analysis(_ t: TraceTarget, _ id: String) -> APIRequest? {
        guard TraceTarget.isID(id) else { return nil }
        return t.base.map { APIRequest("GET", "\($0)/analyses/\(id)") }
    }
    public static func stop(_ t: TraceTarget, _ id: String) -> APIRequest? {
        guard TraceTarget.isID(id) else { return nil }
        return t.base.map { APIRequest.json("POST", "\($0)/analyses/\(id)/stop", .object([:])) }
    }

    /// "Ask why" about one message (`AnalyseReq`): the question, the model
    /// the offer names first (never one it doesn't list), the target.
    public static func why(_ t: TraceTarget, question: String, model: String, msg: String) -> APIRequest? {
        guard let b = t.base else { return nil }
        var target: [String: JSONValue] = [:]
        if !msg.isEmpty { target["msg"] = .string(msg) }
        var body: [String: JSONValue] = ["kind": "why", "target": .object(target), "question": .string(String(question.prefix(4000)))]
        if !model.isEmpty { body["model"] = .string(model) }
        return APIRequest.json("POST", "\(b)/analyses", .object(body))
    }
}

/// A refused read (`TraceError`): its code from the body, else the status.
public struct TraceRefusal: Sendable, Equatable {
    public var code: String
    public var error: String
    /// The source said its own words (`error` in the body), not only a status.
    public var said: Bool

    public init(code: String, error: String, said: Bool = true) { self.code = code; self.error = error; self.said = said }

    /// The source's own words, '' where it said none.
    public var why: String { said ? error : "" }

    public static func of(_ r: APIResponse) -> TraceRefusal? {
        guard !r.isSuccess else { return nil }
        let j = try? r.json()
        let byStatus = [400: "bad_request", 403: "forbidden", 404: "not_found", 410: "gone", 413: "too_large", 501: "unsupported", 503: "unavailable"]
        let code = j?["code"]?.stringValue ?? byStatus[r.status] ?? "error"
        let said = j?["error"]?.stringValue
        return TraceRefusal(code: code, error: said ?? "xbind answered \(r.status)", said: said != nil)
    }

    /// What the sheet says in its place (the kit's errors: docs/elements.md §`<bx-trace>`).
    public var words: String {
        switch code {
        case "not_found": return "This trajectory isn't there any more, or it isn't yours to read."
        case "forbidden": return "This trajectory isn't yours to read."
        case "gone": return "Its record is gone: the home it ran on can't be had now, or no longer holds the conversation."
        case "unavailable": return "Ask again once the vault is unsealed: what was kept is sealed with it."
        case "unsupported": return "xbind serves no model requests for this session: the full debugger draws what it saw over ACP."
        default: return error
        }
    }
}
