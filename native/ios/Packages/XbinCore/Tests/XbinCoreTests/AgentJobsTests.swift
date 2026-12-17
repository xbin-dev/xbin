import Foundation
import Testing
@testable import XbinCore

/// Scheduled tile-agent jobs (D346), the app's half: the routes' answers
/// read leniently, the words held to the web's (web/agent-jobs.js — the
/// cases of hack/agent-jobs.test.mjs, ported; bx-agent-jobs.js and
/// agent-job-card.js), the proposal a tool call names, the person's own
/// acts as requests (on with the device's zone), the event, the push link.
@Suite struct AgentJobsTests {
    func parse(_ s: String) throws -> JSONValue { try JSONValue(parsing: s) }

    let list = """
    {"jobs":[
      {"id":"0123456789abcdef","tile":"apps/crawler","owner":"e2e","name":"Log digest","cadence":"@every 6h","timezone":"Europe/Warsaw",
       "every":"every 6 hours","prompt":"Read the backend log.\\nSummarise new errors.","limitMinutes":30,"state":"on","by":"person",
       "created":"2026-12-16T09:00:00Z","updated":"2026-12-16T09:00:00Z","next":"2026-12-16T15:00:00Z",
       "runs":[{"id":"r2","trigger":"now","start":"2026-12-16T10:00:00Z","end":"2026-12-16T10:00:05Z","outcome":"finished","summary":"echo: Read the backend log.\\nmore","session":"s9"},
               {"id":"r1","trigger":"schedule","due":"2026-12-16T09:00:00Z","start":"2026-12-16T09:00:01Z","outcome":"skipped","reason":"the tile is disabled"}]},
      {"id":"fedcba9876543210","tile":"apps/crawler","owner":"e2e","name":"Morning triage","cadence":"30 7 * * *","every":"every day at 07:30",
       "prompt":"a\\nb\\nc\\nd","limitMinutes":30,"state":"proposed","by":"agent","proposedIn":"s1","needsYou":true,"runs":[]},
      {"id":"aaaaaaaabbbbbbbb","tile":"apps/x","name":"Weekly","cadence":"0 9 * * 1","every":"on Mondays at 09:00","state":"off","offWhy":"the tile is disabled","skips":3,
       "running":{"id":"r5","trigger":"schedule","outcome":"needs-you","session":"s5","needsYou":true},"runs":[]},
      {"tile":"no id"}],
     "on":true,"minEvery":"15 minutes","maxPerTile":8,"defaultLimitMinutes":30,"maxLimitMinutes":120,"timezone":"UTC"}
    """

    @Test func readsTheList() throws {
        let v = try #require(AgentJobList(json: try parse(list)))
        #expect(v.jobs.map(\.id) == ["0123456789abcdef", "fedcba9876543210", "aaaaaaaabbbbbbbb"], "a job without an id is none")
        #expect(v.on && v.minEvery == "15 minutes" && v.maxPerTile == 8 && v.maxLimitMinutes == 120 && v.timezone == "UTC")
        let j = v.jobs[0]
        #expect(j.every == "every 6 hours" && j.isOn && j.next != nil && j.runs.count == 2 && j.last?.id == "r2")
        #expect(j.runs[0].said == "echo: Read the backend log." && j.runs[1].said == "the tile is disabled")
        #expect(j.canRunNow(workspaceOn: true) && !j.canRunNow(workspaceOn: false))
        #expect(v.jobs[1].isProposed && v.jobs[1].by == "agent" && v.jobs[1].proposedIn == "s1")
        #expect(v.jobs[2].state == .off && v.jobs[2].last?.id == "r5" && v.jobs[2].allRuns.map(\.id) == ["r5"])
        #expect(AgentJob(json: try parse(#"{"id":"x1","state":"weird"}"#))?.state == .off, "a state this app doesn't know runs nothing")
        #expect(AgentJobList(json: try parse("[]")) == nil)
        let bare = try #require(AgentJobList(json: try parse("{}")))
        #expect(bare.minEvery == "15 minutes" && bare.maxPerTile == 8 && bare.on)
    }

    /// web/agent-jobs.js `liveOf`: one mark for "needs you", one for "working".
    @Test func theLiveMark() throws {
        func job(_ s: String) throws -> AgentJob { try #require(AgentJob(json: try parse(s))) }
        #expect(try job(#"{"id":"a","state":"proposed"}"#).live == .needs)
        #expect(try job(#"{"id":"a","state":"on","running":{"outcome":"needs-you"}}"#).live == .needs)
        #expect(try job(#"{"id":"a","state":"on","running":{"outcome":"running"}}"#).live == .agent)
        #expect(try job(#"{"id":"a","state":"on","queued":true}"#).live == .agent)
        #expect(try job(#"{"id":"a","state":"off"}"#).live == nil)
    }

    /// web/agent-jobs.js `proposalOf` (hack/agent-jobs.test.mjs's cases).
    @Test func theProposalACallNames() {
        let said = "Proposed the scheduled job \"N\" (xbin-job:0123456789abcdef) on apps/x: every day at 07:30"
        #expect(AgentJobs.proposal(named: ["mcp__xbin__schedule_propose"], said: [said]) == "0123456789abcdef")
        #expect(AgentJobs.proposal(named: ["xbin.schedule_propose"], said: ["", said]) == "0123456789abcdef")
        #expect(AgentJobs.proposal(named: ["execute", "schedule_propose"], said: ["[{\"text\":\"\(said)\"}]"]) == "0123456789abcdef")
        #expect(AgentJobs.proposal(named: ["mcp__xbin__schedule_list"], said: [said]).isEmpty, "another tool")
        #expect(AgentJobs.proposal(named: ["mcp__xbin__schedule_propose"], said: ["the job wasn't proposed: …"]).isEmpty, "a refusal names no job")
        #expect(AgentJobs.jobRef(in: "xbin-job:short xbin-job:abcdef0123456789abcdef0123456789ff") == "abcdef0123456789abcdef0123456789",
                "a too short one is none; a longer run gives its first 32 (the web's regular expression)")
        #expect(AgentJobs.jobRef(in: "xbin-job:ABCDEF0123").isEmpty, "lowercase only, as xbind writes it")
    }

    /// web/agent-jobs.js `when`, `firstLines`, `outcomeOf`.
    @Test func timesAndWords() throws {
        let z = TimeZone(identifier: "Europe/Warsaw")!
        var cal = Calendar(identifier: .gregorian)
        cal.timeZone = z
        func at(_ y: Int, _ m: Int, _ d: Int, _ h: Int, _ mi: Int) -> Date { cal.date(from: DateComponents(year: y, month: m, day: d, hour: h, minute: mi))! }
        let now = at(2026, 12, 16, 12, 0)
        #expect(AgentJobWords.when(at(2026, 12, 16, 9, 5), now: now, zone: z) == "Today 09:05")
        #expect(AgentJobWords.when(at(2026, 12, 17, 9, 0), now: now, zone: z) == "Tomorrow 09:00")
        #expect(AgentJobWords.when(at(2026, 12, 15, 23, 0), now: now, zone: z) == "Yesterday 23:00")
        #expect(AgentJobWords.when(at(2026, 12, 19, 7, 30), now: now, zone: z) == "Sat 07:30")
        #expect(AgentJobWords.when(at(2027, 1, 2, 7, 30), now: now, zone: z) == "2027-01-02 07:30")
        #expect(AgentJobWords.when(nil) == "")
        #expect(AgentJobWords.firstLines("a\nb\nc\nd", 3) == "a\nb\nc\n…")
        #expect(AgentJobWords.firstLines("a\nb", 3) == "a\nb")
        #expect(AgentJobWords.outcome("needs-you") == ("Needs you", "warn"))
        #expect(AgentJobWords.outcome("finished") == ("Finished", "ok") && AgentJobWords.outcome("failed") == ("Failed", "bad"))
        #expect(AgentJobWords.outcome("stopped") == ("Stopped", "warn") && AgentJobWords.outcome("skipped").word == "Skipped")
        #expect(AgentJobWords.outcome("later") == ("later", ""))
        let v = try #require(AgentJobList(json: try parse(list)))
        #expect(AgentJobWords.limits(v) == "Up to 8 jobs of yours on a tile, at least 15 minutes apart.")
        #expect(AgentJobWords.cadenceHint("15 minutes").hasSuffix("at least 15 minutes apart"))
        let j = v.jobs[0]
        #expect(AgentJobWords.switchedOn(j, now: now, zone: z) == "Log digest is on: next run Today 16:00.")
        #expect(AgentJobWords.created(j, now: now, zone: z) == "Log digest: every 6 hours, next run Today 16:00.")
        #expect(AgentJobWords.next(j.next, now: now, zone: z) == "next Today 16:00" && AgentJobWords.next(nil).isEmpty)
        #expect(AgentJobWords.cardSentence(.proposed).hasPrefix("It runs nothing until you enable it"))
        // no middot in any of them
        for w in [AgentJobWords.whoRuns, AgentJobWords.switchedOff, AgentJobWords.emptyAll, AgentJobWords.emptyTile, AgentJobWords.cardProposed,
                  AgentJobWords.cardOn, AgentJobWords.cardOff, AgentJobWords.limits(v), AgentJobWords.cadenceHint(""), AgentJobWords.waits,
                  AgentJobWords.offWhy("x"), AgentJobWords.fromSchedule] {
            #expect(!w.contains("·"), "\(w)")
        }
    }

    @Test func thePersonsActs() throws {
        let v = try #require(AgentJobList(json: try parse(list)))
        let j = v.jobs[0]
        #expect(AgentJobRoute.list(tile: "apps/my tile") == APIRequest("GET", "/api/xbin/agent/jobs?tile=apps%2Fmy%20tile"))
        #expect(AgentJobRoute.list() == APIRequest("GET", "/api/xbin/agent/jobs"))
        let on = AgentJobRoute.on(j.id, timezone: "Europe/Warsaw")
        #expect(on.method == "POST" && on.path == "/api/xbin/agent/jobs/0123456789abcdef/on")
        let ob = try JSONValue(parsing: try #require(on.body)), ow = try parse(#"{"timezone":"Europe/Warsaw"}"#)
        #expect(ob == ow, "the device's zone")
        #expect(AgentJobRoute.off(j.id).path.hasSuffix("/off") && AgentJobRoute.run(j.id).path.hasSuffix("/run"))
        #expect(AgentJobRoute.remove(j.id).method == "DELETE")
        // a new job: the web's fields; deployment and model only when given
        var d = AgentJobDraft(name: " Nightly ", prompt: "Check go.mod.")
        #expect(d.complete && !AgentJobDraft().complete)
        let c = AgentJobRoute.create(d, tile: "apps/crawler", timezone: "UTC")
        let cb = try JSONValue(parsing: try #require(c.body))
        // "Notify me" (D347): a new job's default, failures, preselected — as the web's EMPTY
        let cw = try parse(#"{"tile":"apps/crawler","name":"Nightly","cadence":"0 9 * * 1-5","prompt":"Check go.mod.","limitMinutes":30,"notify":"failures","timezone":"UTC"}"#)
        #expect(cb == cw)
        #expect(AgentJobWords.Notify.choices.map(\.0) == ["failures", "always"])
        #expect(AgentJobWords.Notify.words("always") == "one notification a run, however it ended")
        #expect(AgentJobWords.Notify.words("failures") == "its agent tells you what it finds; a quiet run tells nobody")
        d.deployment = "dev"
        let db = try JSONValue(parsing: try #require(AgentJobRoute.create(d, tile: "apps/crawler", timezone: "").body))
        #expect(db["deployment"]?.stringValue == "dev")
        // a change sends only what changed; nothing changed is no request
        var e = AgentJobDraft(j)
        #expect(AgentJobRoute.update(j.id, from: j, to: e) == nil && !e.changed(from: j))
        // a job from before D347 says always: its draft keeps it, and a change of it is sent
        #expect(e.notify == j.notify)
        var n = e
        n.notify = j.notify == "always" ? "failures" : "always"
        let nb = try JSONValue(parsing: try #require(AgentJobRoute.update(j.id, from: j, to: n)?.body))
        #expect(nb == ["notify": .string(n.notify)])
        e.limitMinutes = 45
        e.cadence = "@every 8h"
        let u = try #require(AgentJobRoute.update(j.id, from: j, to: e))
        let ub = try JSONValue(parsing: try #require(u.body)), uw = try parse(#"{"cadence":"@every 8h","limitMinutes":45}"#)
        #expect(u.method == "PATCH" && ub == uw)
        #expect(AgentJobRoute.absent(status: 404) && !AgentJobRoute.absent(status: 403))
        // the admin's switch
        let ws = try parse(#"{"agentTurnHold":true,"agentJobs":false}"#), old = try parse(#"{"agentTurnHold":true}"#)
        #expect(AgentJobWords.Setting.value(ws) == false && AgentJobWords.Setting.value(old) == nil)
        #expect(AgentJobWords.Setting.patch(true) == (try parse(#"{"agentJobs":true}"#)))
    }

    @Test func theEventAndThePush() throws {
        let e = try #require(AgentJobsEvent(json: try parse(#"{"op":"changed","id":"j1","tile":"apps/crm","owner":"alice","state":"on"}"#)))
        #expect(e == AgentJobsEvent(op: "changed", id: "j1", tile: "apps/crm", owner: "alice", state: "on") && !e.removed)
        #expect(AgentJobsEvent(json: try parse(#"{"op":"removed","id":"j1"}"#), component: "apps/crm")?.tile == "apps/crm")
        #expect(AgentJobsEvent(json: try parse(#"{"op":"removed","id":"j1"}"#))?.removed == true)
        #expect(AgentJobsEvent(json: try parse(#"{"op":"changed"}"#)) == nil)
        // the push's links and collapse ids (internal/push/agentjobs.go)
        #expect(try DeepLink(string: "xbin://ws1/agent-jobs/0123456789abcdef") == .agentJob(workspace: "ws1", id: "0123456789abcdef"))
        #expect(DeepLink.agentJob(workspace: "ws1", id: "j1").string == "xbin://ws1/agent-jobs/j1")
        #expect(DeepLink.agentJob(workspace: "ws1", id: "j1").workspace == "ws1")
        #expect(throws: DeepLink.Invalid.self) { try DeepLink(string: "xbin://ws1/agent-jobs") }
        let p = PushPayload(ws: "w", kind: "agent.turn", title: "Scheduled job switched off", link: AgentJobs.link("j1"), collapseID: AgentJobs.collapseOff(job: "j1"))
        #expect(p.deepLink(appWorkspace: "app1") == .agentJob(workspace: "app1", id: "j1"))
        #expect(PushPayload(ws: "w", kind: "agent.turn", title: "t", link: "agent/s1").deepLink(appWorkspace: "app1") == .agent(workspace: "app1", session: "s1"))
        #expect(AgentJobs.collapse(job: "j1", run: "r1") == "agent-job:j1:run:r1")
        #expect(AgentJobs.job(fromCollapse: "agent-job:j1:run:r1") == "j1" && AgentJobs.job(fromCollapse: "agent-job:j1:off") == "j1")
        #expect(AgentJobs.job(fromCollapse: "agent-conv:x").isEmpty && AgentJobs.job(fromCollapse: "agent-job::off").isEmpty)
    }
}
