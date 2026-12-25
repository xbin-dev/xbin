import Foundation
import Observation
import XbinCore

/// Settings → Coding agents and Sign-ins (D340, the app's half): one
/// workspace's coding agents as the person sees them, their preferences
/// and their saved sign-ins — read with the device's session, changed by
/// the person's own taps (`PUT /agent/prefs`, the sign-in routes), and
/// shown as xbind answered: a PUT's answer is the state (hiding the default
/// leaves none), a refusal is xbind's words. The logic is XbinCore's
/// (CodingAgents, SignInsList), tested on Linux.
@MainActor
@Observable
final class CodingAgentsModel {
    let workspace: WorkspaceModel
    private(set) var agents: [CodingAgent] = []
    private(set) var prefs = CodingAgentPrefs()
    /// `GET /agent/prefs` answered (an xbind or a credential without it:
    /// what is hidden is the provider rows').
    private(set) var prefsKnown = false
    /// The answer as it came, for the switches kept beside the agents' own
    /// (workflows, D411), and whether this xbind has that one: it said so
    /// once (an answer after "on" was saved may leave it out).
    private(set) var prefsSaid: JSONValue?
    private(set) var hasWorkflows = false
    /// `GET /agent/signins` (nil: not read, or refused).
    private(set) var signins: SignInsList?
    private(set) var loaded = false
    /// Why the list couldn't be read ("" when it was).
    private(set) var loadProblem = ""
    /// A change in flight (the row's id, or the sign-in's): its controls wait.
    private(set) var busy: String = ""
    /// What the last change came to, where it wasn't what was asked:
    /// xbind's words, by row or sign-in id.
    var problems: [String: String] = [:]
    /// The workspace's policy switched sub-agents off for everyone (D345:
    /// `GET /agents/policy` `subagents`).
    private(set) var subagentsOff = false
    /// The workspace's settings as an admin reads them (`GET
    /// /workspace-settings`; nil: not read, or not an admin): the turn hold's
    /// switch (D344) is shown from it.
    private(set) var workspaceSettings: JSONValue?
    /// Keeping agent sessions' model requests for Diagnose context (D354):
    /// the person's switch, and the workspace's for an admin.
    let keep: KeepRequestsModel

    init(workspace: WorkspaceModel) {
        self.workspace = workspace
        keep = KeepRequestsModel(workspace: workspace)
    }

    var rows: [CodingAgentRow] {
        CodingAgents.rows(agents, prefs: prefs, prefsKnown: prefsKnown, signins: signins?.all ?? [])
    }

    /// The sub-agents' table (D345): a row per coding agent a sub-agent may run.
    var subagentRows: [SubagentRow] { Subagents.rows(rows, prefs: prefs.subagents, signins: signins?.all ?? []) }

    /// The person is an admin of the workspace: the workspace's own settings show.
    var isAdmin: Bool { workspace.whoami?.admin ?? false }

    /// The turn hold's switch (D344); nil: no row (not an admin, an xbind before it).
    var turnHold: Bool? { isAdmin ? TileHoldWords.Setting.value(workspaceSettings) : nil }
    /// Scheduled jobs' switch (D346: `agentJobs`); nil: no row.
    var jobsSwitch: Bool? { isAdmin ? AgentJobWords.Setting.value(workspaceSettings) : nil }

    func row(_ id: String) -> CodingAgentRow? { rows.first { $0.id == id } }

    /// A row needs the person: its default saved sign-in was refused or expired.
    var needsYou: Int { rows.filter { !$0.hidden && $0.signIn.needsYou }.count }

    // MARK: Reading

    func load() async {
        async let p = get(DelegateRoute.providers)
        async let f = get(DelegateRoute.prefs)
        async let s = get(SignInRoute.list)
        async let pol = get(APIRequest("GET", "/api/xbin/agents/policy"))
        async let ws = isAdmin ? get(APIRequest("GET", "/api/xbin/workspace-settings")) : nil
        async let kept: Void = keep.load()
        let (pj, fj, sj) = await (p, f, s)
        await kept
        subagentsOff = Subagents.policyOff(await pol)
        workspaceSettings = await ws
        if let pj {
            agents = CodingAgent.list(pj)
            loadProblem = ""
        } else if agents.isEmpty {
            loadProblem = "The coding agents could not be read. Pull to try again."
        }
        if let fj, fj.objectValue != nil { take(prefs: fj) }
        if let sj { signins = SignInsList(json: sj) }
        loaded = true
    }

    func reloadSignIns() async {
        if let sj = await get(SignInRoute.list) { signins = SignInsList(json: sj) }
        // the provider rows' `saved` follows the list
        if let pj = await get(DelegateRoute.providers) { agents = CodingAgent.list(pj) }
    }

    private func get(_ req: APIRequest) async -> JSONValue? {
        guard let r = try? await workspace.auth.send(req), r.isSuccess else { return nil }
        return try? r.json()
    }

    // MARK: Preferences

    private func take(prefs j: JSONValue?) {
        prefs = CodingAgentPrefs(json: j)
        prefsKnown = true
        prefsSaid = j
        if AgentWorkflowsWords.known(j) { hasWorkflows = true }
    }

    /// One merge patch for row `id`: the answer is the state; a refusal is
    /// shown on the row. Returns the preferences now (nil: not saved).
    @discardableResult
    private func put(_ id: String, _ patch: JSONValue) async -> CodingAgentPrefs? {
        guard busy.isEmpty else { return nil }
        busy = id
        problems[id] = nil
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(DelegateRoute.setPrefs(patch))
            guard r.isSuccess else {
                problems[id] = (try? r.json())?["error"]?.stringValue ?? CodingAgents.Words.unsavedChange
                Haptics.failed()
                return nil
            }
            take(prefs: try? r.json())
            let now = prefs
            workspace.codingAgentsChanged += 1 // (open launchers read their offer again)
            // what the provider rows say of `hidden` follows the answer
            agents = agents.map { a in var a = a; a.hidden = now.of(a.id).hidden; return a }
            // and xbind's `default` row with it (D342: hiding the default, or picking none, moves it)
            if let pj = await get(DelegateRoute.providers) { agents = CodingAgent.list(pj) }
            return now
        } catch {
            problems[id] = workspace.describe(error)
            Haptics.failed()
            return nil
        }
    }

    /// The Default mark: one tap — a hidden one is shown again in the same write.
    func makeDefault(_ id: String) async {
        let hidden = row(id)?.hidden ?? false
        if await put(id, CodingAgents.defaultPatch(id, unhide: hidden)) != nil { Haptics.settle() }
    }

    /// Shown to me. Hiding the default clears it (xbind's answer says so).
    func setHidden(_ id: String, _ hidden: Bool) async {
        guard let now = await put(id, CodingAgents.hiddenPatch(id, hidden)) else { return }
        let kept = CodingAgents.hideKept(asked: hidden, id: id, now: now)
        if !kept.isEmpty { problems[id] = kept }
    }

    func setMode(_ id: String, _ mode: String) async { await put(id, CodingAgents.modePatch(id, mode)) }
    func clearModel(_ id: String) async { await put(id, CodingAgents.modelPatch(id, "")) }
    func clearOption(_ id: String, _ option: String) async { await put(id, CodingAgents.optionPatch(id, option, "")) }

    func setCredentials(_ id: String, _ value: String) async {
        guard let patch = CodingAgents.credentialsPatch(id, value) else { return }
        await put(id, patch)
    }

    // MARK: Workflows (D411)

    /// The switch as it stands; nil: none to show (an xbind without it, xbin Agent not offered here).
    var workflows: Bool? { hasWorkflows && row("xbin") != nil ? AgentWorkflowsWords.on(prefsSaid) : nil }

    func setWorkflows(_ on: Bool) async {
        guard let patch = AgentWorkflowsWords.patch(prefsSaid, on: on) else { return }
        await put("workflows", patch)
    }

    /// What the person set of a workflow's two figures (D418), as its field shows it; "" for nothing.
    func workflowTokens(_ key: AgentWorkflowsWords.Tokens) -> String { AgentWorkflowsWords.set(prefsSaid, key) }

    /// Saves a figure as it was typed; false: it wasn't, `problems["workflows"]` says why.
    func setWorkflowTokens(_ key: AgentWorkflowsWords.Tokens, _ text: String) async -> Bool {
        guard let n = AgentWorkflowsWords.read(text) else {
            problems["workflows"] = "\(key.name): \(AgentWorkflowsWords.range)"
            Haptics.failed()
            return false
        }
        guard let patch = AgentWorkflowsWords.patch(prefsSaid, key, n) else {
            problems["workflows"] = nil
            return true
        }
        while !busy.isEmpty { try? await Task.sleep(for: .milliseconds(50)) } // (the other figure is being saved: one after the other)
        return await put("workflows", patch) != nil
    }

    // MARK: Sub-agents (D345)

    func setSubagents(on: Bool) async { await put("subagents", Subagents.onPatch(on)) }
    func setSubagentUse(_ id: String, _ use: SubagentRow.Use) async { await put("subagents", Subagents.usePatch(id, use)) }
    func setSubagentHarness(_ id: String) async { await put("subagents", Subagents.harnessPatch(id)) }

    // MARK: The workspace's (an admin's)

    /// The turn hold (D344): `PUT /workspace-settings {agentTurnHold}`.
    func setTurnHold(_ on: Bool) async { await putSetting("turn-hold", TileHoldWords.Setting.patch(on)) }
    /// Scheduled jobs (D346): `PUT /workspace-settings {agentJobs}`.
    func setJobsSwitch(_ on: Bool) async { await putSetting("agent-jobs", AgentJobWords.Setting.patch(on)) }

    /// One workspace setting, then the settings read again: what xbind keeps is the state.
    private func putSetting(_ key: String, _ patch: JSONValue) async {
        guard busy.isEmpty else { return }
        busy = key
        problems[key] = nil
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(APIRequest("PUT", "/api/xbin/workspace-settings", headers: ["Content-Type": "application/json"],
                                                             body: Data(patch.jsonString.utf8)))
            guard r.isSuccess else {
                problems[key] = (try? r.json())?["error"]?.stringValue ?? CodingAgents.Words.unsavedChange
                Haptics.failed()
                return
            }
            workspaceSettings = await get(APIRequest("GET", "/api/xbin/workspace-settings")) ?? workspaceSettings
        } catch {
            problems[key] = workspace.describe(error)
            Haptics.failed()
        }
    }

    // MARK: Saved sign-ins

    /// One change of the list, then the list read again. Returns what it came to.
    @discardableResult
    func change(_ key: String, _ req: APIRequest, code: Bool = false) async -> SignInOutcome {
        busy = key
        problems[key] = nil
        defer { busy = "" }
        let out: SignInOutcome
        do {
            out = SignInOutcome.read(try await workspace.auth.send(req), code: code)
        } catch {
            out = .failed(workspace.describe(error))
        }
        switch out {
        case .done:
            Haptics.settle()
            await reloadSignIns()
            workspace.codingAgentsChanged += 1 // (a signed-out session's card reads what it may offer again)
        case .failed(let why):
            problems[key] = why
            Haptics.failed()
        case .again: break
        }
        return out
    }

    func makeDefault(signIn sg: SavedSignIn) async { await change(sg.id, SignInRoute.makeDefault(sg.id)) }
    func rename(_ sg: SavedSignIn, to name: String) async {
        let n = name.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !n.isEmpty, n != sg.name else { return }
        await change(sg.id, SignInRoute.rename(sg.id, name: n))
    }
    func remove(_ sg: SavedSignIn) async { await change(sg.id, SignInRoute.remove(sg.id)) }

    func dismissNotice() async {
        _ = try? await workspace.auth.send(SignInRoute.dismissNotice)
        await reloadSignIns()
    }

    /// A pasted key or token; it takes the default's place where that one
    /// can't serve any more (refused or expired).
    func paste(harness: String, secret: String, name: String) async -> SignInOutcome {
        let replaces = signins?.replacesDefault(harness) ?? false
        return await change("add:\(harness)", SignInRoute.paste(harness: harness, secret: secret, name: name, makeDefault: replaces))
    }

    /// xbind's guided sign-in: the flow, or why not.
    func startGuided(harness: String, name: String) async -> Result<SignInsList.Flow, SignInFailure> {
        let replaces = signins?.replacesDefault(harness) ?? false
        do {
            return SignInOutcome.flow(try await workspace.auth.send(SignInRoute.guided(harness: harness, name: name, makeDefault: replaces)))
        } catch {
            return .failure(SignInFailure(words: workspace.describe(error)))
        }
    }

    func finishGuided(flow: String, code: String, harness: String) async -> SignInOutcome {
        await change("add:\(harness)", SignInRoute.code(flow, code: code), code: true)
    }

    func cancelGuided(flow: String) async {
        _ = try? await workspace.auth.send(SignInRoute.cancel(flow))
    }
}
