import Foundation

// Scheduled tile-agent jobs (D346; docs/agent-jobs.md,
// docs/protocol/agent-jobs.md), the app's half of the web's
// web/agent-jobs.js, web/bx-agent-jobs.js and web/agent-job-card.js: a job
// is a prompt xbind runs on a tile on a schedule, as a turn of xbin Agent
// for its owner, with nobody watching. The app reads them with the
// person's own session (`GET /agent/jobs[?tile=]`), and the person's own
// taps switch one on (with the device's IANA zone), off, run it now, change
// it, make one, remove one — never an agent's or a terminal's. The
// cadence's words (`every`) and the next due time (`next`) are xbind's:
// nothing here reads a cron expression. Words are the web's; none has "·".

/// One run of a job, or a skip.
public struct AgentJobRun: Sendable, Equatable, Identifiable {
    public var id: String
    /// schedule | missed (a due time that passed while xbind was down) | now
    public var trigger: String
    public var due: Date?
    public var start: Date?
    public var end: Date?
    /// running | needs-you | finished | failed | stopped | skipped
    public var outcome: String
    /// Why it failed, stopped or was skipped, in xbind's words.
    public var reason: String
    /// The agent's last answer.
    public var summary: String
    /// Its session: live while it runs, then in the tile's history under the same id ("" none started).
    public var session: String
    public var needsYou: Bool

    public init(id: String, trigger: String = "schedule", due: Date? = nil, start: Date? = nil, end: Date? = nil, outcome: String,
                reason: String = "", summary: String = "", session: String = "", needsYou: Bool = false) {
        self.id = id; self.trigger = trigger; self.due = due; self.start = start; self.end = end; self.outcome = outcome
        self.reason = reason; self.summary = summary; self.session = session; self.needsYou = needsYou
    }

    public init?(json j: JSONValue?) {
        guard let j, j.objectValue != nil else { return nil }
        self.init(id: j["id"]?.stringValue ?? "", trigger: j["trigger"]?.stringValue ?? "", due: DelegateTime.date(j["due"]),
                  start: DelegateTime.date(j["start"]), end: DelegateTime.date(j["end"]), outcome: j["outcome"]?.stringValue ?? "",
                  reason: j["reason"]?.stringValue ?? "", summary: j["summary"]?.stringValue ?? "", session: j["session"]?.stringValue ?? "",
                  needsYou: j["needsYou"]?.boolValue == true)
    }

    /// Its line in a job's last runs: the reason, else the summary's first line ("" none).
    public var said: String { reason.isEmpty ? AgentJobWords.firstLine(summary) : reason }
}

/// One job, as xbind answers it.
public struct AgentJob: Sendable, Equatable, Identifiable {
    public enum State: String, Sendable { case proposed, on, off }

    public var id: String
    public var tile: String
    public var owner: String
    public var name: String
    /// "0 9 * * 1-5", "@every 6h", "@daily"…
    public var cadence: String
    /// The IANA zone the cadence is read in ("" xbind's own).
    public var timezone: String
    /// The cadence in words, xbind's: "on weekdays at 09:00".
    public var every: String
    public var prompt: String
    /// "" the connector's default.
    public var model: String
    /// "" the tile's default.
    public var deployment: String
    public var limitMinutes: Int
    /// When its person is told of a run (D347): `failures` (a failed,
    /// stopped or needs-you run, and what its agent tells them — a new job's
    /// default) or `always` (every run's end; a job from before D347).
    public var notify: String
    /// The state as xbind says it (an unknown one reads as off: nothing to run).
    public var stateRaw: String
    /// person | agent | terminal
    public var by: String
    /// The session an agent proposed it in ("" none).
    public var proposedIn: String
    public var next: Date?
    public var queued: Bool
    public var needsYou: Bool
    /// xbind switched it off after three skips in a row for this reason.
    public var offWhy: String
    public var skips: Int
    /// The run under way.
    public var running: AgentJobRun?
    /// Its last runs and skips, newest first.
    public var runs: [AgentJobRun]

    public init?(json j: JSONValue?) {
        guard let j, let id = j["id"]?.stringValue, !id.isEmpty else { return nil }
        self.id = id
        tile = j["tile"]?.stringValue ?? ""
        owner = j["owner"]?.stringValue ?? ""
        name = j["name"]?.stringValue ?? ""
        cadence = j["cadence"]?.stringValue ?? ""
        timezone = j["timezone"]?.stringValue ?? ""
        every = j["every"]?.stringValue ?? ""
        prompt = j["prompt"]?.stringValue ?? ""
        model = j["model"]?.stringValue ?? ""
        deployment = j["deployment"]?.stringValue ?? ""
        limitMinutes = Int(j["limitMinutes"]?.intValue ?? 30)
        notify = j["notify"]?.stringValue ?? "always"
        stateRaw = j["state"]?.stringValue ?? ""
        by = j["by"]?.stringValue ?? ""
        proposedIn = j["proposedIn"]?.stringValue ?? ""
        next = DelegateTime.date(j["next"])
        queued = j["queued"]?.boolValue == true
        needsYou = j["needsYou"]?.boolValue == true
        offWhy = j["offWhy"]?.stringValue ?? ""
        skips = Int(j["skips"]?.intValue ?? 0)
        running = AgentJobRun(json: j["running"])
        runs = (j["runs"]?.arrayValue ?? []).compactMap { AgentJobRun(json: $0) }
    }

    public var state: State { State(rawValue: stateRaw) ?? .off }
    public var isProposed: Bool { state == .proposed }
    public var isOn: Bool { state == .on }

    /// The run the Last column shows: the running one, else the newest.
    public var last: AgentJobRun? { running ?? runs.first }

    /// Its live mark (the web's liveOf): `needs` — it waits for its
    /// person (a proposal, a run whose agent asked something); `agent` — a
    /// run works, or waits for its turn; nil none.
    public var live: AgentJobs.Live? {
        if needsYou || isProposed || running?.outcome == "needs-you" { return .needs }
        if running != nil || queued { return .agent }
        return nil
    }

    /// Run now may be asked: on, nothing running or waiting, the workspace's switch on.
    public func canRunNow(workspaceOn: Bool) -> Bool { isOn && running == nil && !queued && workspaceOn }

    /// The runs a job's view lists: the running one first, then the last ones.
    public var allRuns: [AgentJobRun] { (running.map { [$0] } ?? []) + runs }
}

/// `GET /agent/jobs[?tile=]`.
public struct AgentJobList: Sendable, Equatable {
    public var jobs: [AgentJob]
    /// The workspace's switch (`agentJobs`).
    public var on: Bool
    /// The shortest gap between two runs, in words ("15 minutes").
    public var minEvery: String
    public var maxPerTile: Int
    public var defaultLimitMinutes: Int
    public var maxLimitMinutes: Int
    /// The zone a job without one is read in.
    public var timezone: String

    public init(jobs: [AgentJob] = [], on: Bool = true, minEvery: String = "15 minutes", maxPerTile: Int = 8, defaultLimitMinutes: Int = 30,
                maxLimitMinutes: Int = 120, timezone: String = "") {
        self.jobs = jobs; self.on = on; self.minEvery = minEvery; self.maxPerTile = maxPerTile
        self.defaultLimitMinutes = defaultLimitMinutes; self.maxLimitMinutes = maxLimitMinutes; self.timezone = timezone
    }

    public init?(json j: JSONValue?) {
        guard let j, j.objectValue != nil else { return nil }
        let minEvery = j["minEvery"]?.stringValue ?? ""
        self.init(jobs: (j["jobs"]?.arrayValue ?? []).compactMap { AgentJob(json: $0) }, on: j["on"]?.boolValue ?? true,
                  minEvery: minEvery.isEmpty ? "15 minutes" : minEvery,
                  maxPerTile: Int(j["maxPerTile"]?.intValue ?? 8), defaultLimitMinutes: Int(j["defaultLimitMinutes"]?.intValue ?? 30),
                  maxLimitMinutes: Int(j["maxLimitMinutes"]?.intValue ?? 120), timezone: j["timezone"]?.stringValue ?? "")
    }
}

/// The `agent-jobs` event on /ws/events (only the job's owner hears it):
/// `{"type":"agent-jobs","component":"<tile>","data":{op, id, tile, owner, state}}`.
public struct AgentJobsEvent: Sendable, Equatable {
    /// changed | removed
    public var op: String
    public var id: String
    public var tile: String
    public var owner: String
    public var state: String

    public init(op: String, id: String, tile: String = "", owner: String = "", state: String = "") {
        self.op = op; self.id = id; self.tile = tile; self.owner = owner; self.state = state
    }

    /// From the event's `data` (`component`: the frame's, where data names no tile). nil without an id.
    public init?(json d: JSONValue?, component: String = "") {
        guard let d, let id = d["id"]?.stringValue, !id.isEmpty else { return nil }
        let tile = d["tile"]?.stringValue ?? ""
        self.init(op: d["op"]?.stringValue ?? "changed", id: id, tile: tile.isEmpty ? component : tile, owner: d["owner"]?.stringValue ?? "",
                  state: d["state"]?.stringValue ?? "")
    }

    public var removed: Bool { op == "removed" }
}

/// The routes (docs/protocol/agent-jobs.md). PATCH, on, off and run are
/// the person's own signed-in session's alone: the app's device session.
public enum AgentJobRoute {
    static let base = "/api/xbin/agent/jobs"
    static func one(_ id: String) -> String { base + "/" + URLComponent.encode(id) }

    public static func list(tile: String = "") -> APIRequest {
        APIRequest("GET", tile.isEmpty ? base : base + "?tile=" + URLComponent.encode(tile))
    }
    public static func get(_ id: String) -> APIRequest { APIRequest("GET", one(id)) }
    /// `{tile, name, cadence, prompt, timezone?, model?, deployment?, limitMinutes?, state?}`: on unless `state: "off"`.
    public static func create(_ draft: AgentJobDraft, tile: String, timezone: String) -> APIRequest {
        var b = draft.body
        b["tile"] = .string(tile)
        if !timezone.isEmpty { b["timezone"] = .string(timezone) }
        return .json("POST", base, .object(b))
    }
    /// Only the fields that changed (an empty patch is no request: nil).
    public static func update(_ id: String, from job: AgentJob, to draft: AgentJobDraft) -> APIRequest? {
        let p = draft.patch(from: job)
        return p.isEmpty ? nil : .json("PATCH", one(id), .object(p))
    }
    /// Switch on — and enable a proposal — in the person's zone.
    public static func on(_ id: String, timezone: String) -> APIRequest {
        .json("POST", one(id) + "/on", .object(timezone.isEmpty ? [:] : ["timezone": .string(timezone)]))
    }
    public static func off(_ id: String) -> APIRequest { APIRequest("POST", one(id) + "/off") }
    public static func run(_ id: String) -> APIRequest { APIRequest("POST", one(id) + "/run") }
    public static func remove(_ id: String) -> APIRequest { APIRequest("DELETE", one(id)) }

    /// An xbind before D346 answers the list 404: it keeps no jobs.
    public static func absent(status: Int) -> Bool { status == 404 || status == 405 }
}

/// A job's fields as a person edits them (the web's form and job view).
public struct AgentJobDraft: Sendable, Equatable {
    public var name: String
    public var cadence: String
    public var timezone: String
    public var deployment: String
    public var limitMinutes: Int
    public var model: String
    public var prompt: String
    /// "Notify me" (D347): `failures` (a new job's default, preselected) or `always`.
    public var notify: String

    /// A new job's fields (the web's EMPTY: weekdays at 09:00, 30 minutes, failures).
    public init(name: String = "", cadence: String = "0 9 * * 1-5", timezone: String = "", deployment: String = "", limitMinutes: Int = 30,
                model: String = "", prompt: String = "", notify: String = "failures") {
        self.name = name; self.cadence = cadence; self.timezone = timezone; self.deployment = deployment
        self.limitMinutes = limitMinutes; self.model = model; self.prompt = prompt; self.notify = notify
    }

    public init(_ j: AgentJob) {
        self.init(name: j.name, cadence: j.cadence, timezone: j.timezone, deployment: j.deployment, limitMinutes: j.limitMinutes, model: j.model,
                  prompt: j.prompt, notify: j.notify)
    }

    static func trim(_ s: String) -> String { s.trimmingCharacters(in: .whitespacesAndNewlines) }

    /// Create (and switch on) may be asked: a name, a cadence and a prompt.
    public var complete: Bool { !Self.trim(name).isEmpty && !Self.trim(cadence).isEmpty && !Self.trim(prompt).isEmpty }

    /// The create's body (the web's: name, cadence, prompt, limitMinutes, deployment when set).
    var body: [String: JSONValue] {
        var b: [String: JSONValue] = ["name": .string(Self.trim(name)), "cadence": .string(Self.trim(cadence)), "prompt": .string(prompt),
                                      "limitMinutes": .int(Int64(limitMinutes > 0 ? limitMinutes : 30)), "notify": .string(notify)]
        if !Self.trim(deployment).isEmpty { b["deployment"] = .string(Self.trim(deployment)) }
        if !Self.trim(model).isEmpty { b["model"] = .string(Self.trim(model)) }
        return b
    }

    /// The fields that differ from `j` (the web's _save: each as typed, the time limit a number).
    func patch(from j: AgentJob) -> [String: JSONValue] {
        var p: [String: JSONValue] = [:]
        if name != j.name { p["name"] = .string(name) }
        if cadence != j.cadence { p["cadence"] = .string(cadence) }
        if timezone != j.timezone { p["timezone"] = .string(timezone) }
        if deployment != j.deployment { p["deployment"] = .string(deployment) }
        if limitMinutes != j.limitMinutes { p["limitMinutes"] = .int(Int64(limitMinutes)) }
        if model != j.model { p["model"] = .string(model) }
        if prompt != j.prompt { p["prompt"] = .string(prompt) }
        if notify != j.notify { p["notify"] = .string(notify) }
        return p
    }

    /// Something to save.
    public func changed(from j: AgentJob) -> Bool { !patch(from: j).isEmpty }
}

public enum AgentJobs {
    /// A job's live mark: the one "needs you" mark, the one "working" mark (D313).
    public enum Live: String, Sendable { case needs, agent }

    /// The proposal a tool call names (the web's `proposalOf`): a call of the
    /// door's `schedule_propose` — read from its title, name and label,
    /// whichever coding agent made it — whose answer holds
    /// `xbin-job:<id>`; "" for any other call, and a refusal.
    public static func proposal(named: [String], said: [String]) -> String {
        guard named.joined(separator: " ").contains("schedule_propose") else { return "" }
        return jobRef(in: said.joined(separator: "\n"))
    }

    /// The first `xbin-job:` followed by 8 to 32 lowercase hex digits in `text` ("" none).
    public static func jobRef(in text: String) -> String {
        let hex = Set("0123456789abcdef")
        var rest = Substring(text)
        while let r = rest.range(of: "xbin-job:") {
            let after = rest[r.upperBound...]
            // (the web's /xbin-job:([a-f0-9]{8,32})/: the first 32 of a longer run)
            let id = String(after.prefix { hex.contains($0) }.prefix(32))
            if id.count >= 8 { return id }
            rest = after
        }
        return ""
    }

    /// A push's link to a job (a run with no session): `agent-jobs/<id>`.
    public static func link(_ id: String) -> String { "agent-jobs/" + id }
    /// A run's push collapse id (its waiting push is replaced by its end's).
    public static func collapse(job: String, run: String) -> String { "agent-job:\(job):run:\(run)" }
    /// The "switched off" push's collapse id.
    public static func collapseOff(job: String) -> String { "agent-job:\(job):off" }
    /// The job a collapse id names ("" none).
    public static func job(fromCollapse c: String) -> String {
        let parts = c.split(separator: ":", omittingEmptySubsequences: false)
        guard parts.count >= 3, parts[0] == "agent-job", !parts[1].isEmpty else { return "" }
        guard (parts.count == 4 && parts[2] == "run") || (parts.count == 3 && parts[2] == "off") else { return "" }
        return String(parts[1])
    }
}

/// The words every surface says about a job (the web's agent-jobs.js,
/// bx-agent-jobs.js, agent-job-card.js).
public enum AgentJobWords {
    /// "Notify me" (D347; web/bx-agent-jobs.js NOTIFY): the choice and what each means.
    public enum Notify {
        public static let label = "Notify me"
        public static let choices: [(String, String)] = [("failures", "Failures, and when its agent tells me"), ("always", "Every run’s end")]
        public static func words(_ v: String) -> String {
            v == "always" ? "one notification a run, however it ended" : "its agent tells you what it finds; a quiet run tells nobody"
        }
    }

    // MARK: outcome, state

    /// An outcome in words and the tone of its chip ("" neutral, ok, warn, bad).
    public static func outcome(_ o: String) -> (word: String, tone: String) {
        switch o {
        case "running": return ("Running", "")
        case "needs-you": return ("Needs you", "warn")
        case "finished": return ("Finished", "ok")
        case "failed": return ("Failed", "bad")
        case "stopped": return ("Stopped", "warn")
        case "skipped": return ("Skipped", "")
        default: return (o, "")
        }
    }

    public static func state(_ s: AgentJob.State) -> String {
        switch s {
        case .proposed: return "Proposed"
        case .on: return "On"
        case .off: return "Off"
        }
    }

    /// What a job is, in one line (the form's and the job view's).
    public static let whoRuns = "Runs as a new xbin Agent session of yours on this tile, with nobody watching: on the workspace\u{2019}s models, never with a saved sign-in. Its changes build when its turn ends."

    // MARK: times

    static let days = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"]

    /// A short local time (the web's `when`): "Today 09:05", "Tomorrow
    /// 09:00", "Yesterday 23:00", "Sat 07:30" within a week, "2027-01-02
    /// 07:30" beyond; "" for none.
    public static func when(_ t: Date?, now: Date = Date(), zone: TimeZone = .current) -> String {
        guard let t else { return "" }
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = zone
        let c = cal.dateComponents([.year, .month, .day, .hour, .minute, .weekday], from: t)
        let hm = String(format: "%02d:%02d", c.hour ?? 0, c.minute ?? 0)
        let days = cal.dateComponents([.day], from: cal.startOfDay(for: now), to: cal.startOfDay(for: t)).day ?? 0
        if days == 0 { return "Today \(hm)" }
        if days == 1 { return "Tomorrow \(hm)" }
        if days == -1 { return "Yesterday \(hm)" }
        if abs(days) < 7 { return "\(Self.days[((c.weekday ?? 1) - 1) % 7]) \(hm)" }
        return String(format: "%04d-%02d-%02d ", c.year ?? 0, c.month ?? 0, c.day ?? 0) + hm
    }

    /// A prompt's first `n` lines (the card's preview), "…" on a line of its own after.
    public static func firstLines(_ text: String, _ n: Int = 3) -> String {
        let lines = text.split(separator: "\n", omittingEmptySubsequences: false)
        return lines.count > n ? lines.prefix(n).joined(separator: "\n") + "\n…" : text
    }

    /// The first line of a text.
    public static func firstLine(_ s: String) -> String {
        s.split(separator: "\n", maxSplits: 1, omittingEmptySubsequences: false).first.map(String.init) ?? ""
    }

    // MARK: the table

    public static let scheduled = "Scheduled"
    public static let yours = "Your scheduled jobs"
    public static let newJob = "New job"
    public static let runNow = "Run now"
    public static let enable = "Enable"
    public static let enabled = "Enabled"
    public static let save = "Save"
    public static let remove = "Remove"
    public static let none = "none"
    public static let neverRan = "never ran"
    public static let waitingTurn = "Waiting its turn"
    public static let lastRuns = "Last runs"
    public static let notRunYet = "It hasn\u{2019}t run yet."
    public static let open = "Open"
    public static let older = "This xbind keeps no scheduled jobs: it is older than them."
    public static let reading = "Reading the scheduled jobs\u{2026}"
    public static let emptyTile = "No scheduled jobs of yours here. New job makes one, and xbin Agent can propose one when you ask it to do something on a schedule."
    public static let emptyAll = "You have no scheduled jobs. A tile\u{2019}s window makes one under Scheduled, and xbin Agent can propose one."
    public static let switchedOff = "Scheduled jobs are switched off for this workspace: nothing runs, and no job can be created or switched on. A workspace admin turns them on in Settings, Workspace, Coding agents."
    public static let runNowTrigger = "Run now"
    public static let missedTrigger = "missed while xbind was down"
    public static let waits = "Its run waits for you: open its session and answer there."
    public static let openSession = "Open its session"
    public static let proposedHere = "Proposed by xbin Agent. It runs nothing until you enable it."

    /// The limits as a line under the list.
    public static func limits(_ v: AgentJobList) -> String {
        "Up to \(v.maxPerTile) jobs of yours on a tile, at least \(v.minEvery) apart."
    }

    /// The cadence field's hint (the web's form).
    public static func cadenceHint(_ minEvery: String) -> String {
        "5-field cron (minute hour day month weekday) or @every 6h; at least \(minEvery.isEmpty ? "15 minutes" : minEvery) apart"
    }

    public static func offWhy(_ why: String) -> String { "Switched off by xbin after three skips in a row: \(why)" }
    public static func removeTitle(_ j: AgentJob) -> String { "Remove the scheduled job \u{201C}\(j.name)\u{201D}?" }
    public static func removeMessage(_ j: AgentJob) -> String {
        j.running != nil ? "Its run is ended with it." : "It runs no more; its runs stay in the tile\u{2019}s history."
    }

    // MARK: what an act came to (the web's messages)

    public static func switchedOn(_ j: AgentJob, now: Date = Date(), zone: TimeZone = .current) -> String {
        let w = when(j.next, now: now, zone: zone)
        return "\(j.name) is on: next run \(w.isEmpty ? "when its cadence comes" : w)."
    }
    public static func switchedOffMessage(_ j: AgentJob) -> String { "\(j.name) is off." }
    public static func runsNow(_ j: AgentJob) -> String { "\(j.name) runs now." }
    public static let saved = "Saved."
    public static func created(_ j: AgentJob, now: Date = Date(), zone: TimeZone = .current) -> String {
        "\(j.name): \(j.every), next run \(when(j.next, now: now, zone: zone))."
    }

    // MARK: the proposal's card (agent-job-card.js)

    public static let cardReading = "Reading the proposed job\u{2026}"
    public static let cardGone = "This proposal is no longer there, or isn\u{2019}t yours to enable."
    public static let cardProposed = "It runs nothing until you enable it: then as a new xbin Agent session of yours on this tile at each due time, with nobody watching, on the workspace\u{2019}s models. Its changes build when its turn ends."
    public static let cardOn = "Enabled. It is in the tile\u{2019}s Scheduled list, where you can change it, run it now or switch it off."
    public static let cardOff = "Switched off. The tile\u{2019}s Scheduled list switches it on again."
    public static func cardSentence(_ s: AgentJob.State) -> String {
        switch s {
        case .proposed: return cardProposed
        case .on: return cardOn
        case .off: return cardOff
        }
    }
    /// "30 min limit".
    public static func limit(_ minutes: Int) -> String { "\(minutes) min limit" }
    /// "on dev".
    public static func on(_ deployment: String) -> String { "on \(deployment)" }
    /// "next Today 09:00".
    public static func next(_ t: Date?, now: Date = Date(), zone: TimeZone = .current) -> String {
        let w = when(t, now: now, zone: zone)
        return w.isEmpty ? "" : "next \(w)"
    }

    /// A run's first message in its transcript (`message.delta` `from: "schedule"`): who sent it.
    public static let fromSchedule = "sent by your scheduled job"

    /// The field labels of the job's view and the form.
    public enum Field {
        public static let name = "Name"
        public static let cadence = "Cadence"
        public static let timezone = "Time zone"
        public static let deployment = "Deployment"
        public static let limit = "Time limit"
        public static let model = "Model"
        public static let prompt = "Prompt"
        public static let minutes = "minutes"
        public static let namePlaceholder = "Nightly dependency check"
        public static let promptPlaceholder = "What each run is asked: everything a session with no memory of this needs"
        public static let deploymentPlaceholder = "the default; dev keeps its runs off what people use"
        public static let modelPlaceholder = "the workspace\u{2019}s default"
        public static func timezonePlaceholder(_ z: String) -> String { z.isEmpty ? "xbind\u{2019}s" : z }
    }
    public static let createAndSwitchOn = "Create and switch on"
    public static let cancel = "Cancel"

    /// The admin's switch (`agentJobs` in `/workspace-settings`, on by
    /// default; the web's harness-admin.js row), beside "Builds while an
    /// agent works".
    public enum Setting {
        public static let name = "Scheduled jobs"
        public static let about = "On: people's scheduled jobs run as xbin Agent sessions of theirs at their times, on the workspace's models. Off: no job runs, and none can be created or switched on."
        public static let toggle = "Run scheduled jobs"
        /// `PUT /workspace-settings`.
        public static func patch(_ on: Bool) -> JSONValue { .object(["agentJobs": .bool(on)]) }
        /// The switch in `GET /workspace-settings`; nil: an xbind before D346 (no row).
        public static func value(_ settings: JSONValue?) -> Bool? { settings?["agentJobs"]?.boolValue }
    }
}
