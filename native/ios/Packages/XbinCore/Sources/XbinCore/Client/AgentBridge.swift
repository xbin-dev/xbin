import Foundation

// What the workspace agent's native view may ask of the app's chrome, and
// what the chrome tells it (D233; docs/protocol/delegation.md §The chrome).
// The view is a tile's runtime — it renders what a model wrote — so, as on
// the web, it can only ASK the chrome to show something of the chrome's own,
// by id: the app reads the request, the change set or the session from
// xbind with the person's session and draws that. No message approves,
// denies, resumes or changes a preference.
//
// This is the app's reading of `xbin.native.agent(msg)` (a `{op:"call",
// what:"agent", args:{msg}}`, ``BridgeCall/agentMessage``), held to the web
// chrome's own `pageMessage()` (web/agent-chrome-words.js): the same shapes,
// the same fields and no other.

/// The ids the app reads by from what a tile says — a `request` or
/// `session` node of the agent's tree, a message of its view — before any
/// of them goes into a URL with the person's session. The shapes xbind
/// issues and nothing else: a dot segment (`..`), a slash or any other
/// path character never passes (the web chrome's `ID` and `SESSION`).
public enum DelegateID {
    /// A request's or a change set's id: 24 lowercase hex digits, as xbind
    /// mints them (`util.RandomToken(12)`, internal/delegation).
    public static func isRequest(_ s: String) -> Bool {
        let u = s.unicodeScalars
        return u.count == 24 && u.allSatisfy { ("0"..."9").contains($0) || ("a"..."f").contains($0) }
    }

    /// A tile agent's session id, or `new`: letters, digits, `_` and `-`,
    /// at most 64 (xbind's are 16 hex digits) — never a dot or a slash.
    public static func isSession(_ s: String) -> Bool {
        let u = s.unicodeScalars
        return (1...64).contains(u.count) && u.allSatisfy { c in
            switch c {
            case "A"..."Z", "a"..."z", "0"..."9", "_", "-": return true
            default: return false
            }
        }
    }
}

/// The app's decision about one `agent` message of a native tile.
public enum AgentBridge {
    /// The chrome's views a message may ask for — the ones that change
    /// nothing (the web chrome's `PAGE_VIEWS`). Never Preferences: where the
    /// agent's reach widens opens from the app's own menu alone.
    public enum View: String, Sendable, Equatable, CaseIterable {
        case needs
        case approvals
        case activity
    }

    /// How a new session's draft that came from the agent's view is labelled
    /// wherever the app shows it (the web chrome's `DRAFT_FROM`): the view
    /// renders what a model wrote, so the text is what it SUGGESTS, for the
    /// person to read and edit — never presented as their own words.
    public static let draftLabel = "Suggested by your agent’s page, not your words"
    public static let draftNote = "Nothing is sent until you press Send"

    public enum Action: Sendable, Equatable {
        /// Show the approval of one request (the app fetches it by id; an id
        /// that isn't the person's shows nothing).
        case openRequest(String)
        /// Show the review of one change set.
        case openChangeset(String)
        /// Show one of the person's sessions in its tile — or, for
        /// `session` `"new"`, a new session of the tile's own agent with
        /// `draft` (plain text, the person's own words) waiting unsent in
        /// its composer. `draft` is nil for an existing session.
        case openSession(session: String, tile: String, draft: String?)
        /// Show Approvals, What my agent did or Preferences.
        case openView(View)
        /// The conversation on screen (`xbin:agent-waits`' `run`, D355): the
        /// chrome's own Diagnose context opens on it (nil: none said). The
        /// app reads nothing else of the message: what waits it reads from
        /// xbind itself.
        case shown(run: Int?)
        /// The context debugger, which only shows (`xbin:agent-trace`, D355):
        /// a conversation of the agent's (its own page in debug mode), or a
        /// tile agent's session (xbind's debugger); `at` a node, `view` a view.
        case trace(TraceOpen)
        /// Do nothing; reject the tile's promise with this.
        case refuse(String)
    }

    public static let openRequestType = "xbin:agent-open-request"
    public static let openChangesetType = "xbin:agent-open-changeset"
    public static let openSessionType = "xbin:open-session"
    public static let openViewType = "xbin:agent-open"
    public static let contextType = "xbin:agent-context"
    public static let dockedType = "xbin:agent-docked"
    public static let showType = "xbin:agent-show"
    public static let waitsType = "xbin:agent-waits"
    public static let traceType = "xbin:agent-trace"

    /// The words of the control beside a docked approval's Not now that
    /// sets it aside and puts the caret in the message box — the web
    /// chrome's own (web/agent-foot-words.js `FOOT.tell`, D302): the
    /// message the person then sends takes the place of what waits (D335).
    public static let insteadLabel = "Or tell your agent what to do instead…"

    /// What a docked approval says while the agent's turn still runs
    /// (D381) — shown from the moment it is filed, its Review… waiting —
    /// the web chrome's own words (web/agent-foot-words.js `HOLD`), held
    /// equal by hack/agent-foot.test.mjs: why and when, then, smaller, that
    /// the agent may still change it. `holdRow` is Needs you's line on a
    /// row of the conversation on screen, whose buttons stay live (the way
    /// out: xbind keeps no record of the agent's turn).
    public static let holdLine = "Available when your agent finishes its turn"
    public static let holdSub = "Until then your agent can still change or withdraw it."
    public static let holdRow = "Your agent can still change or withdraw this until it finishes its turn."

    /// The most of a person's words a new session's draft carries, in
    /// characters (UTF-16 units, as the web counts them).
    public static let draftMax = 8000

    /// What `msg` — the `msg` of an `agent` call from the native tile at
    /// `tile` — asks for. `holder` is the component xbind names as the
    /// person's agent (`agent` of `GET /delegate/state`; nil: they have
    /// none): any other tile can ask the chrome nothing.
    public static func decide(_ msg: JSONValue, tile: String, holder: String?) -> Action {
        guard let holder, !holder.isEmpty, tile == holder else {
            return .refuse("agent: only the person's workspace agent may ask the app's chrome")
        }
        guard case .object(let o) = msg, case .string(let type)? = o["type"] else {
            return .refuse("agent: a message {type, …}")
        }
        let id = o["id"]?.stringValue.flatMap { isID($0) ? $0 : nil }
        switch type {
        case openRequestType:
            guard let id else { return .refuse("agent: not a request id") }
            return .openRequest(id)
        case openChangesetType:
            guard let id else { return .refuse("agent: not a change set id") }
            return .openChangeset(id)
        case openSessionType:
            guard let t = tilePath(o["tile"]), let s = o["session"]?.stringValue, isSession(s) else {
                return .refuse("agent: not a session of a tile")
            }
            if s == "new" { return .openSession(session: s, tile: t, draft: plainDraft(o["draft"])) }
            return .openSession(session: s, tile: t, draft: nil)
        case openViewType:
            guard let v = o["view"]?.stringValue.flatMap(View.init(rawValue:)) else { return .refuse("agent: not a view") }
            return .openView(v)
        case waitsType:
            return .shown(run: runOf(o["run"]))
        case traceType:
            let at = o["at"]?.stringValue ?? "", view = o["view"]?.stringValue ?? ""
            if let run = runOf(o["run"]) { return .trace(TraceOpen(.run(tile: holder, run: run), at: at, view: view)) }
            if let s = o["session"]?.stringValue, isSession(s), s != "new" { return .trace(TraceOpen(.session(s), at: at, view: view)) }
            return .refuse("agent: not a conversation or a session")
        default:
            return .refuse("agent: \(String(type.prefix(64))) is not something the app's chrome does")
        }
    }

    /// The decision about a runtime's call: ``decide(_:tile:holder:)`` on
    /// its message; a call that isn't an `agent` call with a message is
    /// refused.
    public static func decide(_ call: BridgeCall, tile: String, holder: String?) -> Action {
        guard let msg = call.agentMessage else { return .refuse("agent: a message {type, …}") }
        return decide(msg, tile: tile, holder: holder)
    }

    /// What the chrome tells the agent's view it was opened about
    /// (``RuntimeCall/agent(_:)``): `{type: "xbin:agent-context", tile}`,
    /// else `{…, screen}` (a name of at most 200 characters), else the bare
    /// type — opened about nothing, which clears the view's chip.
    public static func context(tile: String?, screen: String?) -> JSONValue {
        if let t = tile.flatMap({ tilePath(.string($0)) }) {
            return ["type": .string(contextType), "tile": .string(t)]
        }
        if let s = screen, !s.isEmpty, s.utf16.count <= 200 {
            return ["type": .string(contextType), "screen": .string(s)]
        }
        return ["type": .string(contextType)]
    }

    /// The views of the agent's own the app's menu asks its view for (D412),
    /// as the web dock's ⋯ does (web/agent-page-words.js `showMessage`).
    public enum PageView: String, Sendable, Equatable, CaseIterable {
        case notebook, can
    }

    /// `{type: "xbin:agent-show", view}`: the app's menu was tapped. It shows
    /// one of the view's own screens, and changes nothing.
    public static func show(_ view: PageView) -> JSONValue {
        ["type": .string(showType), "view": .string(view.rawValue)]
    }

    /// What the chrome tells the agent's view of its docked approval, as
    /// the web dock says it (web/agent-page-words.js `dockedMessage`):
    /// `{type: "xbin:agent-docked", expanded}`, with `focus` when the
    /// message box takes the caret and `instead` — only with `focus`, never
    /// over an expanded approval — when the person chose
    /// ``insteadLabel``: the view sends its next message with the ids of
    /// what waits then, and the agent withdraws them before that turn
    /// (D335). Any other such message disarms it (the app sends
    /// `expanded: true` when the person opens the review again).
    public static func docked(expanded: Bool, focus: Bool = false, instead: Bool = false) -> JSONValue {
        var o: [String: JSONValue] = ["type": .string(dockedType), "expanded": .bool(expanded)]
        if focus { o["focus"] = .bool(true) }
        if focus && instead && !expanded { o["instead"] = .bool(true) }
        return .object(o)
    }

    // MARK: The shapes (web/agent-chrome-words.js: ID, SESSION, tilePath, plainDraft)

    static func isID(_ s: String) -> Bool { DelegateID.isRequest(s) }

    /// A run id as the page says it: a whole number above 0 (ws/dock.js).
    /// A conversation's run id: a positive whole number up to 2^53 − 1, as
    /// the view's own rule (`Number.isSafeInteger`) — a partitioned agent's
    /// runs (every person's workspace agent) carry their home in 2^40 and up
    /// (homes.js PARTITION_BASE), so a bound at Int32 refused every one of
    /// them and the shield's Diagnose context never showed (A1, 2026-12-17).
    static let maxRun: Int64 = 9_007_199_254_740_991
    static func runOf(_ v: JSONValue?) -> Int? {
        guard let n = v?.intValue, n > 0, n <= maxRun else { return nil }
        return Int(n)
    }
    static func isSession(_ s: String) -> Bool { DelegateID.isSession(s) }

    /// A tile's path: slashes trimmed at the ends, at most 512 UTF-16
    /// units, no empty, `.` or `..` segment — or nil.
    static func tilePath(_ v: JSONValue?) -> String? {
        guard case .string(let raw)? = v else { return nil }
        var t = Substring(raw)
        while t.first == "/" { t = t.dropFirst() }
        while t.last == "/" { t = t.dropLast() }
        guard !t.isEmpty, t.utf16.count <= 512 else { return nil }
        for seg in t.split(separator: "/", omittingEmptySubsequences: false) where seg.isEmpty || seg == "." || seg == ".." {
            return nil
        }
        return String(t)
    }

    /// Words for a new session's composer, as plain text — never markup,
    /// never a command: line ends made `\n`, control characters (but
    /// newline and tab) and the invisible ones that reorder or hide text
    /// dropped, trimmed, at most ``draftMax`` characters; `""` for
    /// anything that isn't a string.
    static func plainDraft(_ v: JSONValue?) -> String {
        guard case .string(let raw)? = v else { return "" }
        var out = String.UnicodeScalarView()
        var afterCR = false
        for c in raw.unicodeScalars {
            if c == "\r" { out.append("\n"); afterCR = true; continue }
            if c == "\n" {
                if !afterCR { out.append("\n") }
                afterCR = false
                continue
            }
            afterCR = false
            if !unseen(c) { out.append(c) }
        }
        let trimmed = trimJS(String(out))
        return cut(trimmed, utf16: draftMax)
    }

    /// `[\u0000-\u0008\u000B-\u001F\u007F-\u009F​-‏‪-‮⁦-⁩﻿]`
    private static func unseen(_ c: Unicode.Scalar) -> Bool {
        switch c.value {
        case 0x00...0x08, 0x0B...0x1F, 0x7F...0x9F, 0x200B...0x200F, 0x202A...0x202E, 0x2066...0x2069, 0xFEFF: return true
        default: return false
        }
    }

    /// JavaScript's `String.prototype.trim`: white space and line
    /// terminators at both ends.
    private static func trimJS(_ s: String) -> String {
        func space(_ c: Unicode.Scalar) -> Bool {
            switch c.value {
            case 0x09...0x0D, 0x20, 0xA0, 0x1680, 0x2000...0x200A, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF: return true
            default: return false
            }
        }
        var u = Substring.UnicodeScalarView(s.unicodeScalars)
        while let f = u.first, space(f) { u.removeFirst() }
        while let l = u.last, space(l) { u.removeLast() }
        return String(u)
    }

    /// The first `n` UTF-16 units of `s` (the web's `slice(0, n)`), never
    /// half a surrogate pair.
    private static func cut(_ s: String, utf16 n: Int) -> String {
        guard s.utf16.count > n else { return s }
        var out = String.UnicodeScalarView()
        var used = 0
        for c in s.unicodeScalars {
            let w = c.value > 0xFFFF ? 2 : 1
            if used + w > n { break }
            out.append(c)
            used += w
        }
        return String(out)
    }
}

/// When a coding agent's launcher starts a session by itself (D233). With
/// one coding agent there, a launcher the person opened creates the session
/// at once, so its pickers and slash commands load while they type — but a
/// launcher the workspace agent's VIEW opened (`xbin:open-session {session:
/// "new"}`, model output asking) creates nothing until the person taps Start
/// or Send: the view may only ask the app to show something.
public enum AgentLaunch {
    public static func startsAtOnce(providers: Int, openedByAgentView: Bool) -> Bool {
        providers == 1 && !openedByAgentView
    }
}
