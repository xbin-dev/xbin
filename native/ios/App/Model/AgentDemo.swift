import Foundation
import XbinCore

// A Debug build's `-XbinAgentDemo <state>` (D233; the precedent is
// `-XbinPairingDemo`): the workspace agent's chrome drawn from canned
// answers — what xbind would say, shaped as docs/protocol/delegation.md
// shapes it and taken from the corpus the delegation words' vectors are
// made of (AgentDemoData.swift, generated) — for the states a test xbind
// can't be put in: an admin before setup, an agent held after a restart or
// a downgrade, workspace agents turned off, no language model, a lost
// connection, the recent-sign-in step of an admin batch, a tile agent's
// start in a mode that never asks.
//
// With a demo on, WorkspaceAgentModel sends NOTHING of its own to the
// network: every read and every decision is answered here. (The rest of the
// app — sign-in, Home, tiles — is the workspace's, live.) A Release build
// has none of this.
//
//   setup       an admin before setup (workspace agents never on, no model)
//   setup-who   on, and nobody was given an agent yet (the third step)
//   off         turned off for the workspace
//   nomodel     no language model connected
//   locked      held: locked after a restart
//   older       held: waiting for a newer xbin
//   held        held, with xbind's own reason
//   none        an admin who gave others an agent and not themselves: nothing shown
//   paused      paused by the person
//   grants      a tile call, a start in a mode that never asks, a start in a
//               mode xbind doesn't vouch for, a start that asks, and a
//               proposed admin batch whose apply asks for the password
//               (`demo-password` is the right one) and then partly fails
//   offline     live until the app has been to the background once; from
//               then on xbind can't be reached
//   followups   a tile agent's start with xbind's choices (the pickers), a
//               follow-up that continues the agent's own session, a message
//               short, long and clipped, and a start that failed and may be
//               tried again (D253); an Allow of a message is held to all of
//               its text as xbind holds it (409 reload otherwise)
//   rows        what a row of Needs you decides (D266): a tile call, a new
//               tile, a web page, an MCP tool and a start it allows whole; a
//               start whose saved sign-in only its sheet ticks; a start that
//               replaced an earlier one (D265); a long body (Review… only); a
//               plan (Reject) — with the saved sign-ins, one refused (D267).
//               Every text an approval binds is held to all of it, as xbind
//               holds it (`rows-paused`: the same, the agent paused — no row
//               offers Allow, Deny stays)
//   signin      starts whose Start accepts the sign-in they name (D268): a
//               row that starts one with the warning, one with the tile's
//               trust line (Review…), a sheet with the pickers (Codex names
//               none; Gemini CLI signs a needed sign-in in) and a Try again
//               of one; an approve that says the word is held to the sign-in
//               shown, as xbind holds it (400 without, 409 another)
//   select      several to decide at once (D269): starts on two of the
//               person's sign-ins, one an older xbind filed, a call, a long
//               body, a start only its sheet decides, a tool, a message — in
//               runs of one conversation — and a plan
//   plan-nine   a plan of nine lines with the arguments xbind keeps of them
//               (D471): its contents at the top, each line as elements
//   plan-kinds  …and one line of each look: a wait, an import, a screen,
//               hidden characters, one it can't draw
//   plan-signin a plan whose start lines run on the person's sign-in (D268):
//               Apply accepts it for each; its `signin` and `seen` are held
//               to the lines as xbind holds them
//   plan-danger a plan that deletes a tile beside a binding (D353): its approve
//               is held as xbind holds it — the kinds known, the tile's path
//               in confirm, a recent sign-in (`demo-password`); the first one
//               that passes is refused as changed (a binding came since: the
//               line is described anew), the next one deletes it
//   plan-disable a plan that switches a tile off (D353), held the same way
//   several     starts on several tiles: six at once, one more for a session
//               it has open, and a plan's line on three (AgentDemoSeveral)
// Any demo's Deny and Reject keep the person's words (D269): the request's
// settled line says it was denied with a note.

#if DEBUG
@MainActor
final class AgentDemo {
    /// The demo this launch runs, if any.
    static let shared: AgentDemo? = {
        guard let name = UserDefaults.standard.string(forKey: "XbinAgentDemo"), !name.isEmpty else { return nil }
        return AgentDemo(name)
    }()

    /// The password the batch's recent-sign-in step accepts.
    static let password = "demo-password"

    let name: String
    private let data: JSONValue
    private var state: [String: JSONValue]
    private var llm: JSONValue
    private var requests: [[String: JSONValue]] = []
    private var changesets: [[String: JSONValue]] = []
    private var approvals: [JSONValue] = []
    /// `followups`: the starts that failed and may be tried again.
    private var failed: [[String: JSONValue]] = []
    private var prefs: [String: JSONValue] = ["start": "ask"]
    /// The preference "Summarise a conversation after it has rested" (D327): nil unset.
    private var idleCompact: JSONValue?
    /// The preference "Let my agent send its tile agents on after a failure" (D334): nil unset (on).
    private var nudge: JSONValue?
    /// The preference "Let my agent see and arrange my screens" (D362): nil unset (on).
    private var screens: JSONValue?
    /// The person's agent preferences as the demo's xbind answers them.
    private func demoPrefs() -> JSONValue {
        var out: [String: JSONValue] = ["agentSessions": .object(prefs)]
        if let idleCompact { out["idleCompact"] = idleCompact }
        if let nudge { out["nudge"] = nudge }
        if let screens { out["screens"] = screens }
        return .object(out)
    }
    /// `offline`: set once the app has been to the background.
    private var cut = false
    /// `plan-danger`: the first approve that passes xbind's checks is refused
    /// as changed — what the line does moved since it was proposed (D353).
    private var dangerStale = false
    private var observer: NSObjectProtocol?

    private init(_ name: String) {
        self.name = name
        data = (try? JSONValue(parsing: AgentDemoData.json)) ?? .null
        let pick: [String: String] = ["setup": "never-on-admin", "setup-who": "nobody-chosen", "off": "off", "nomodel": "no-model",
                                      "locked": "locked", "older": "older", "held": "held-other", "none": "admin-without-one",
                                      "paused": "paused", "grants": "page", "net": "page", "followups": "page", "rows": "page", "rows-paused": "paused",
                                      "signin": "page", "select": "page", "several": "page"]
        let chosen = data["states"]?[pick[name] ?? "page"]
        state = chosen?["state"]?.objectValue ?? [:]
        llm = chosen?["llm"] ?? ["configured": true]
        if llm.isNull { llm = ["configured": true] }
        if name == "net" {
            // the web and MCP tools (D239): the workspace's policy has both on; the person hasn't yet
            state["net"] = data["net"] ?? .null
            let now = Date()
            requests = (data["netRequests"]?.arrayValue ?? []).compactMap(\.objectValue).map { r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-60)))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 60)))
                return r
            }
        }
        if name == "grants" {
            // times of now: asked a moment ago, a day (a week) to decide
            let now = Date()
            requests = (data["requests"]?.arrayValue ?? []).compactMap(\.objectValue).enumerated().map { i, r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(Double(-120 + i * 20))))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 120)))
                return r
            }
            if var cs = data["changeset"]?.objectValue {
                cs["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-300)))
                cs["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400 - 300)))
                changesets = [cs]
            }
            approvals = data["approvals"]?.arrayValue ?? []
            state["canAdminChanges"] = true
            state["adminChanges"] = true
        }
        if name == "followups" {
            // asked a moment ago, oldest first, a day to decide
            let now = Date()
            requests = (data["followups"]?.arrayValue ?? []).compactMap(\.objectValue).enumerated().map { i, r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(Double(-300 + i * 30))))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 300)))
                return r
            }
            failed = (data["followupsFailed"]?.arrayValue ?? []).compactMap(\.objectValue).map { r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-600)))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 600)))
                return r
            }
        }
        if name == "rows" || name == "rows-paused" {
            // asked a moment ago, oldest first, a day to decide; the plan a week
            let now = Date()
            requests = (data["rows"]?.arrayValue ?? []).compactMap(\.objectValue).enumerated().map { i, r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(Double(-300 + i * 20))))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 300)))
                return r
            }
            if var cs = data["rowsPlan"]?.objectValue {
                cs["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-30)))
                cs["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400 - 30)))
                changesets = [cs]
            }
            state["canAdminChanges"] = true
        }
        if name == "signin" {
            // asked a moment ago, oldest first, a day to decide; the Try again a moment before
            let now = Date()
            requests = (data["signin"]?.arrayValue ?? []).compactMap(\.objectValue).enumerated().map { i, r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(Double(-300 + i * 20))))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 300)))
                return r
            }
            failed = (data["signinFailed"]?.arrayValue ?? []).compactMap(\.objectValue).map { r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-600)))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 600)))
                return r
            }
        }
        if name == "select" {
            // the corpus's order kept, asked minutes ago; the plan last
            let now = Date()
            let list = (data["select"]?.arrayValue ?? []).compactMap(\.objectValue)
            requests = list.enumerated().map { i, r in
                var r = r
                r["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(Double(-600 + i * 30))))
                r["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(86_400 - 600)))
                return r
            }
            if var cs = data["selectPlan"]?.objectValue {
                cs["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-10)))
                cs["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400 - 10)))
                changesets = [cs]
            }
        }
        if let plan = data["plans"]?[name]?.objectValue {
            // a plan to review (D238): as an admin who never opted in, as a
            // person who is no admin, or as an admin asked by someone else
            var cs = plan
            let now = Date()
            cs["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-120)))
            cs["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400 - 120)))
            changesets = [cs]
            state["canAdminChanges"] = .bool(name != "plan-user")
            state["adminChanges"] = false
        }
        if name == "plan-danger" || name == "plan-disable" {
            // a plan that deletes or disables a tile (D353): written here, not in the corpus — what xbind would describe
            var cs = (try? JSONValue(parsing: name == "plan-danger" ? Self.dangerPlan : Self.disablePlan))?.objectValue ?? [:]
            let now = Date()
            cs["created"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(-60)))
            cs["expires"] = .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400 - 60)))
            changesets = [cs]
            dangerStale = name == "plan-danger"
            state["canAdminChanges"] = true
            state["adminChanges"] = false
        }
        if name == "several" {
            requests = AgentDemoSeveral.requests(now: Date())
            changesets = [AgentDemoSeveral.plan(now: Date())]
        }
        if name == "offline" {
            observer = NotificationCenter.default.addObserver(forName: Notification.Name("UIApplicationDidEnterBackgroundNotification"),
                                                              object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.cut = true }
            }
        }
    }

    /// The answer to `req`, as xbind would give it. nil: not the demo's to
    /// answer (`offline`, before the connection is cut): the network's.
    func answer(_ req: APIRequest) throws -> APIResponse? {
        if name == "offline" {
            if cut { throw URLError(.notConnectedToInternet) }
            return nil
        }
        let path = req.path.split(separator: "?", maxSplits: 1).first.map(String.init) ?? req.path
        let body = (try? JSONValue(parsing: req.body ?? Data("{}".utf8))) ?? .object([:])
        let d = "/api/xbin/delegate"
        func ok(_ v: JSONValue) -> APIResponse { APIResponse(status: 200, headers: ["Content-Type": "application/json"], body: v.jsonData) }
        func err(_ status: Int, _ v: JSONValue) -> APIResponse { APIResponse(status: status, headers: ["Content-Type": "application/json"], body: v.jsonData) }
        let parts = path.hasPrefix(d + "/") ? path.dropFirst(d.count + 1).split(separator: "/").map(String.init) : []

        switch (req.method, path) {
        case ("GET", d + "/state"): return ok(stateNow)
        case ("PUT", d + "/state"):
            if let p = body["paused"]?.boolValue {
                state["paused"] = .bool(p)
                state["pausedAt"] = p ? .string(DelegateTime.rfc3339(Date())) : nil
            }
            if let a = body["adminChanges"]?.boolValue { state["adminChanges"] = .bool(a) }
            for k in ["web", "mcp", "mcpReadOnly"] { if let v = body[k]?.boolValue { state[k] = .bool(v) } }
            return ok(stateNow)
        case ("GET", "/api/xbin/llm"): return ok(llm)
        case ("GET", "/api/xbin/components"): return ok([])
        case ("GET", "/api/xbin/agent/providers"): return ok([])
        case ("GET", "/api/xbin/agent/signins"):
            return name == "followups" ? ok(data["signins"] ?? .object([:])) : name.hasPrefix("rows") ? ok(data["rowsSignins"] ?? .object([:]))
                : ["signin", "select", "plan-signin"].contains(name) ? ok(data["withSignins"] ?? .object([:])) : err(404, ["error": "not in the demo"])
        case ("GET", "/api/xbin/term/sessions"): return ok([])
        case ("GET", "/api/xbin/agent/prefs"): return ok(demoPrefs())
        case ("PUT", "/api/xbin/agent/prefs"):
            for (k, v) in body["agentSessions"]?.objectValue ?? [:] { prefs[k] = v }
            if let v = body["idleCompact"] { idleCompact = v.isNull ? nil : v } // (D327)
            if let v = body["nudge"] { nudge = v.isNull ? nil : v } // (D334)
            if let v = body["screens"] { screens = v.isNull ? nil : v } // (D362)
            return ok(demoPrefs())
        case ("GET", d + "/requests"):
            // ?failed=1: the starts that failed and may be tried again come with them
            let withFailed = req.path.contains("failed=1") ? failed.filter { $0["state"] == "failed" } : []
            return ok(["requests": .array((requests.filter { $0["state"] == "pending" } + withFailed).map { .object($0) })])
        case ("GET", d + "/changesets"): return ok(["changesets": .array(changesets.map { .object($0) })])
        case ("GET", d + "/approvals"): return ok(["approvals": .array(approvals)])
        case ("GET", d + "/audit"): return ok(["calls": data["audit"] ?? []])
        default: break
        }
        guard parts.count >= 2 else { return err(404, ["error": "not in the demo"]) }
        let id = parts[1], verb = parts.count > 2 ? parts[2] : ""
        switch parts[0] {
        case "requests":
            if let f = failed.firstIndex(where: { $0["id"]?.stringValue == id }) {
                // a start that failed: read, or tried again — a ticket again (xbind's retry)
                if req.method == "GET" { return ok(.object(failed[f])) }
                guard verb == "retry", failed[f]["state"] == "failed" else { return err(409, ["error": "it can't be tried again"]) }
                // decided like an approval: the sign-in its sheet named, unless started without (D268)
                if let refused = Self.signinRefusal(failed[f], body) { return err(refused.status, refused.body) }
                failed[f]["state"] = "approved"
                failed[f]["decided"] = .string(DelegateTime.rfc3339(Date()))
                return ok(["request": .object(failed[f])])
            }
            guard let i = requests.firstIndex(where: { $0["id"]?.stringValue == id }) else { return err(404, ["error": "no such request"]) }
            if req.method == "GET" {
                let left = AgentDemoSeveral.asked(req.path)
                if !left.isEmpty, AgentDemoSeveral.failsOnce() { return err(503, ["error": "the workspace is restarting"]) }
                return ok(.object(AgentDemoSeveral.on(left, requests[i])))
            }
            guard requests[i]["state"] == "pending" else { return err(409, ["error": "no longer pending"]) }
            if verb == "deny" {
                requests[i]["state"] = "denied"
                // the person's words for their agent (D269): kept with the decision
                if let n = body["note"]?.stringValue, !n.isEmpty { requests[i]["note"] = .string(n) }
            } else if verb == "approve" {
                // xbind's rule for a text: all of it on screen, or nothing decided (D252, D253)
                if let refused = Self.textRefusal(requests[i], body) { return err(refused.status, refused.body) }
                // …and for a start whose Start accepts the sign-in it names: the one its sheet showed (D268)
                if let refused = Self.signinRefusal(requests[i], body) { return err(refused.status, refused.body) }
                if let refused = AgentDemoSeveral.refusal(requests[i], body) { return err(refused.status, refused.body) }
                if let left = body["tiles"]?.arrayValue { // (it has the ones left ticked from then on)
                    requests[i] = AgentDemoSeveral.on(left.compactMap(\.stringValue), requests[i])
                    requests[i]["tiles"] = left.count > 1 ? .array(left) : nil
                }
                let grant = body["grant"]?.stringValue ?? "once"
                requests[i]["state"] = "approved"
                requests[i]["grant"] = .string(grant)
                if grant != "once" {
                    var a: [String: JSONValue] = ["id": .string("ap_\(id)"), "tile": requests[i]["tile"] ?? "", "scope": body["scope"] ?? "call",
                                                  "created": .string(DelegateTime.rfc3339(Date()))]
                    if body["scope"] != "tile" { a["method"] = requests[i]["method"]; a["path"] = requests[i]["target"] }
                    if grant == "hour" { a["until"] = .string(DelegateTime.rfc3339(Date().addingTimeInterval(3600))) }
                    approvals.append(.object(a))
                }
            } else {
                return err(404, ["error": "not in the demo"])
            }
            requests[i]["decided"] = .string(DelegateTime.rfc3339(Date()))
            return ok(["request": .object(requests[i])])
        case "approvals":
            approvals.removeAll { $0["id"]?.stringValue == id }
            return APIResponse(status: 204)
        case "changesets":
            guard let i = changesets.firstIndex(where: { $0["id"]?.stringValue == id }) else { return err(404, ["error": "no such change set"]) }
            if req.method == "GET" { return ok(.object(changesets[i])) }
            guard changesets[i]["state"] == "proposed" || verb == "undo" || verb == "ask" else { return err(409, ["error": "no longer proposed"]) }
            switch verb {
            case "reject":
                changesets[i]["state"] = "rejected"
                if let n = body["note"]?.stringValue, !n.isEmpty { changesets[i]["note"] = .string(n) } // (D269)
                return ok(.object(changesets[i]))
            case "ask":
                // the lines that need an admin go to the admins: marked "asked"
                changesets[i]["items"] = .array((changesets[i]["items"]?.arrayValue ?? []).map { item in
                    guard var it = item.objectValue, it["needsAdmin"] == true, it["result"] == nil else { return item }
                    it["result"] = "asked"
                    return .object(it)
                })
                return ok(.object(changesets[i]))
            case "approve" where changesets[i]["plan"] == true && (changesets[i]["items"]?.arrayValue ?? []).contains(where: Self.undecidedDanger):
                return dangerApprove(i, body)
            case "approve" where changesets[i]["plan"] == true:
                // a plan: an admin's line needs the recent sign-in — the admin's own tick is the consent for it —;
                // personal lines need nothing
                let ticked = (body["items"]?.arrayValue ?? []).compactMap { $0.intValue.map(Int.init) }
                let items = (changesets[i]["items"]?.arrayValue ?? []).compactMap(\.objectValue)
                // the start lines whose sign-in goes in, held to what each line names (D268, plan-seen)
                for n in (body["signin"]?.arrayValue ?? []).compactMap({ $0.intValue.map(Int.init) }) {
                    guard ticked.contains(n), let it = items.first(where: { Int($0["n"]?.intValue ?? 0) == n }), it["kind"] == "agent.start" else {
                        return err(400, ["error": .string("line \(n) is not a tile agent's start you chose to apply: nothing to tick there")])
                    }
                    if let seen = body["seen"]?[String(n)], seen["signInId"]?.stringValue != it["start"]?["signInId"]?.stringValue {
                        return err(409, ["error": .string("line \(n) names another saved sign-in than your review showed: look again — nothing was applied"),
                                         "changed": "signin", "reload": true])
                    }
                }
                let admin = items.contains { ticked.contains(Int($0["n"]?.intValue ?? 0)) && $0["admin"] == true }
                if admin, body["password"]?.stringValue != Self.password {
                    return err(403, ["error": body["password"] == nil ? "a recent sign-in is needed" : "wrong password", "stepUp": "password"])
                }
                changesets[i]["items"] = .array(items.map { item in
                    var it = item
                    if it["needsAdmin"] == true || it["result"] == "asked" { return .object(it) }
                    it["result"] = ticked.contains(Int(it["n"]?.intValue ?? 0)) ? "applied" : "rejected"
                    return .object(it)
                })
                changesets[i]["state"] = "applied"
                changesets[i]["decided"] = .string(DelegateTime.rfc3339(Date()))
                return ok(.object(changesets[i]))
            case "approve":
                // xbind's recent-sign-in rule: this sign-in is older than ten minutes
                guard body["password"]?.stringValue == Self.password else {
                    return err(403, ["error": body["password"] == nil ? "a recent sign-in is needed" : "wrong password", "stepUp": "password"])
                }
                changesets[i] = applied(changesets[i], ticked: (body["items"]?.arrayValue ?? []).compactMap { $0.intValue.map(Int.init) })
                return ok(.object(changesets[i]))
            case "undo":
                let items = (changesets[i]["items"]?.arrayValue ?? []).filter { $0["result"] == "applied" && !($0["inverse"]?.isNull ?? true) }
                guard !items.isEmpty else { return err(409, ["error": "nothing of it can be undone"]) }
                let undone: [JSONValue] = items.enumerated().map { n, it in
                    ["n": .int(Int64(n + 1)), "kind": "grant.revoke", "args": .object([:]),
                     "line": .string("Undo: \(it["line"]?.stringValue ?? "")"), "before": it["after"] ?? .null, "after": it["before"] ?? .null]
                }
                let now = Date()
                let set: [String: JSONValue] = ["id": .string("\(id)_undo"), "user": changesets[i]["user"] ?? "", "title": "", "undoOf": .string(id),
                                                "state": "proposed", "created": .string(DelegateTime.rfc3339(now)),
                                                "expires": .string(DelegateTime.rfc3339(now.addingTimeInterval(7 * 86_400))), "items": .array(undone)]
                changesets.append(set)
                return ok(.object(set))
            default:
                return err(404, ["error": "not in the demo"])
            }
        default:
            return err(404, ["error": "not in the demo"])
        }
    }

    // MARK: A plan that deletes or disables a tile (D353)

    private static func undecidedDanger(_ it: JSONValue) -> Bool {
        DangerWords.kinds.contains(it["kind"]?.stringValue ?? "") && it["result"] == nil
    }

    /// An approve of a plan holding a line that deletes or disables a tile,
    /// as xbind holds it (internal/server/changeset_danger.go): a client that
    /// draws the kind, each chosen such line confirmed with its tile's path,
    /// the line as described now (`plan-danger`: once not), a recent sign-in.
    private func dangerApprove(_ i: Int, _ body: JSONValue) -> APIResponse {
        func json(_ status: Int, _ v: JSONValue) -> APIResponse { APIResponse(status: status, headers: ["Content-Type": "application/json"], body: v.jsonData) }
        let ticked = (body["items"]?.arrayValue ?? []).compactMap { $0.intValue.map(Int.init) }
        var items = (changesets[i]["items"]?.arrayValue ?? []).compactMap(\.objectValue)
        let knows = (body["knows"]?.arrayValue ?? []).compactMap(\.stringValue)
        let unknown = Set(items.filter { Self.undecidedDanger(.object($0)) }.compactMap { $0["kind"]?.stringValue }).subtracting(knows)
        if !unknown.isEmpty {
            return json(409, ["error": "this plan holds a line that disables or deletes a tile, which this app or page can't show: nothing was applied", "kinds": .array(unknown.sorted().map { .string($0) })])
        }
        let lines = items.filter { ticked.contains(Int($0["n"]?.intValue ?? 0)) && DangerWords.kinds.contains($0["kind"]?.stringValue ?? "") }
        var want: [String: JSONValue] = [:]
        for it in lines {
            let n = String(it["n"]?.intValue ?? 0), tile = it["args"]?["tile"]?.stringValue ?? ""
            if body["confirm"]?[n]?.stringValue != tile { want[n] = .string(tile) }
        }
        if !want.isEmpty {
            return json(409, ["error": "a line that disables or deletes a tile is approved with its tile's path: type it on the line to confirm — nothing was applied", "confirm": .object(want)])
        }
        if !lines.isEmpty, dangerStale {
            // a binding came since it was proposed: xbind describes the line anew, and refuses
            dangerStale = false
            if let k = items.firstIndex(where: { $0["kind"] == "tile.delete" }) {
                let more = "unbinds apps/new-report's slot source (bound to apps/old-export)"
                items[k]["effects"] = .array((items[k]["effects"]?.arrayValue ?? []) + [.string(more)])
                changesets[i]["items"] = .array(items.map { .object($0) })
            }
            return json(409, ["error": "what line 1 does changed since your agent proposed it: read it again, and confirm it again — nothing was applied", "changed": [1], "danger": true])
        }
        if !lines.isEmpty, body["password"]?.stringValue != Self.password {
            return json(403, ["error": body["password"] == nil ? "a recent sign-in is needed" : "wrong password", "stepUp": "password"])
        }
        changesets[i]["items"] = .array(items.map { item in
            var it = item
            let n = Int(it["n"]?.intValue ?? 0)
            it["result"] = ticked.contains(n) ? "applied" : "rejected"
            if ticked.contains(n), it["kind"] == "tile.delete" {
                it["out"] = ["id": "d20261216T120000Z-0a1b2c3d", "tile": it["args"]?["tile"] ?? "", "wipesAt": .string(DelegateTime.rfc3339(Date().addingTimeInterval(7 * 86_400)))]
            }
            return .object(it)
        })
        changesets[i]["state"] = "applied"
        changesets[i]["decided"] = .string(DelegateTime.rfc3339(Date()))
        return json(200, .object(changesets[i]))
    }

    static let dangerPlan = #"""
    {"id":"pl_danger","user":"demo","agent":"xbin/wsagent","plan":true,"session":"h1","title":"Remove the old export","state":"proposed","items":[
     {"n":1,"kind":"tile.delete","args":{"tile":"apps/old-export"},"line":"Delete the tile apps/old-export","beforeText":"a tile, on","afterText":"deleted: held 7 days, then wiped",
      "effects":["its backend stops now","its terminals and agent sessions end","unbinds apps/reports's slot export (bound to apps/old-export)","revokes apps/reports's reader access to apps/old-export",
       "2 people and orgs lose their access to it: bob, org:fin","held 7 days, then its data is wiped: until then a workspace admin or its managers restore it in place (the admin console's Deleted tiles, or bx tile restore)",
       "the path apps/old-export is free at once: a new tile there starts with nothing of this one"],
      "warnings":["PUBLIC: its public hosts go offline"],"why":"You asked me to remove the old export tile: the new one replaced it last week.",
      "undoByHand":"restoring apps/old-export is a workspace admin's or its managers', within 7 days of the delete: the admin console's Deleted tiles, or bx tile restore"},
     {"n":2,"kind":"binding.set","args":{"component":"apps/reports","slot":"export","provider":"apps/export"},"line":"Bind apps/reports's export to apps/export","beforeText":"apps/old-export","afterText":"apps/export",
      "effects":["apps/reports's backend restarts"],"why":"Point the reports at the new export."}]}
    """#

    static let disablePlan = #"""
    {"id":"pl_disable","user":"demo","agent":"xbin/wsagent","plan":true,"session":"h1","title":"Pause the crawler","state":"proposed","items":[
     {"n":1,"kind":"tile.disable","args":{"tile":"apps/crawler"},"line":"Disable the tile apps/crawler","beforeText":"on, and listed","afterText":"switched off: not listed, its backend stopped",
      "effects":["its backend stops now","it leaves the tile listing and every screen, for everyone (a screen keeps its place)","its terminals and agent sessions keep working: that is how it is repaired",
       "nothing is deleted or unbound: a workspace admin turns it back on in the admin console (components, Enable), or bx enable apps/crawler"],
      "why":"You asked me to stop it until the API key is renewed."}]}
    """#

    /// What xbind answers an approve of a text that doesn't say all of it was
    /// on screen: knows "seen-text" without a length is 400; another length
    /// than the text's is 409 {changed: "text", reload}; a message without
    /// the word from a device is 409 (decided on the web). nil: decided.
    private static func textRefusal(_ r: [String: JSONValue], _ body: JSONValue) -> (status: Int, body: JSONValue)? {
        // a brief, a message — and since D266 a call's or a new tile's body, a page's address, a tool's arguments
        // (internal/server boundText), held only where the approve says seen-text, as xbind holds them
        let req = DelegateRequest(json: .object(r))
        let bound = req.map(StartWords.boundText) ?? ""
        let text = r["kind"] == "message" ? r["preview"]?["message"]?["text"]?.stringValue ?? ""
            : r["kind"] == "session" ? r["preview"]?["session"]?["prompt"]?.stringValue ?? "" : bound
        guard !text.isEmpty else { return nil }
        if r["kind"] != "message", r["kind"] != "session", body["knows"]?.arrayValue?.contains("seen-text") != true { return nil }
        let says = body["knows"]?.arrayValue?.contains("seen-text") == true
        let len = body["seen"]?["textLen"]?.intValue
        if says, len == nil { return (400, ["error": "an approval that knows \"seen-text\" says how much of the text was on screen"]) }
        if !says, r["kind"] == "message" { return (409, ["error": "this app can't show a message to a tile agent: decide this one on the web — nothing was decided"]) }
        if let len, len != Int64(text.utf8.count) {
            return (409, ["error": .string("not all of the text this would send was on screen (\(len) of its \(text.utf8.count) bytes): show all of it, then allow — nothing was decided"),
                          "changed": "text", "reload": true])
        }
        return nil
    }

    /// What xbind answers an approve of a start whose Start accepts the
    /// sign-in it names (D268, internal/server signinstrust.go): an approval
    /// that says the word says which sign-in its sheet showed (400 without),
    /// and only the one offered now for the coding agent picked (409 {changed:
    /// signin, reload} for another). nil: decided — an older client's, as before.
    private static func signinRefusal(_ r: [String: JSONValue], _ body: JSONValue) -> (status: Int, body: JSONValue)? {
        let s = r["preview"]?["session"]
        guard r["kind"] == "session", s?["signInWithStart"] == true, body["knows"]?.arrayValue?.contains("signin-with-start") == true else { return nil }
        guard let seen = body["seen"]?["signInId"]?.stringValue else {
            return (400, ["error": "an approval that knows \"signin-with-start\" says which saved sign-in its sheet named: seen {signInId, net} — \"\" for none"])
        }
        let provider = s?["provider"]?.stringValue ?? ""
        let harness = body["harness"]?.stringValue ?? provider
        let h = s?["choices"]?["harnesses"]?.arrayValue?.first { $0["id"]?.stringValue == harness }
        let offered = (h?["signInId"]?.stringValue).flatMap { $0.isEmpty ? nil : $0 } ?? (harness == provider ? s?["signInId"]?.stringValue ?? "" : "")
        guard seen == offered else {
            return (409, ["error": "the saved sign-in this start would use isn't the one your sheet showed: look again — nothing was decided", "changed": "signin", "reload": true])
        }
        return nil
    }

    /// The state with its counts as they are now.
    private var stateNow: JSONValue {
        var s = state
        if name == "grants" || name == "net" || name == "followups" || name.hasPrefix("plan") || name.hasPrefix("rows") || name == "signin" || name == "select" || name == "several" {
            s["pendingRequests"] = .int(Int64(requests.filter { $0["state"] == "pending" }.count))
            s["openChangeSets"] = .int(Int64(changesets.filter { $0["state"] == "proposed" }.count))
            s["standingApprovals"] = .int(Int64(approvals.count))
        }
        return .object(s)
    }

    /// The batch after an apply, as xbind answers one that partly failed:
    /// the first ticked change applied, the second failed, the ones after it
    /// skipped; what the person left out, rejected; a blocked one, blocked.
    private func applied(_ set: [String: JSONValue], ticked: [Int]) -> [String: JSONValue] {
        var set = set
        var seen = 0
        let items: [JSONValue] = (set["items"]?.arrayValue ?? []).map { item in
            guard var it = item.objectValue else { return item }
            let n = Int(it["n"]?.intValue ?? 0)
            if !(it["blocked"]?.stringValue ?? "").isEmpty {
                it["result"] = "blocked"
            } else if !ticked.contains(n) {
                it["result"] = "rejected"
            } else {
                seen += 1
                if seen == 1 {
                    it["result"] = "applied"
                    it["inverse"] = ["method": "DELETE", "path": "/grants"]
                } else if seen == 2 {
                    it["result"] = "failed"
                    it["error"] = "the tile was changed since the agent proposed this"
                } else {
                    it["result"] = "skipped"
                }
            }
            return .object(it)
        }
        set["items"] = .array(items)
        set["state"] = seen > 1 ? "partial" : "applied"
        set["decided"] = .string(DelegateTime.rfc3339(Date()))
        return set
    }
}
#endif
