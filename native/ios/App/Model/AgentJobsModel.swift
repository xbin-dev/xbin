import Foundation
import Observation
import XbinCore

/// Scheduled tile-agent jobs (D346) in the app: one tile's jobs — the
/// person's own — or all of theirs across tiles (Settings › Coding
/// agents), read with the device's session (`GET /agent/jobs[?tile=]`),
/// changed by the person's own taps only: switch on (with the device's
/// IANA zone) and off, Run now, Save, Remove, New job. What an act came to
/// is said in xbind's words; the list is read again after each, and on the
/// `agent-jobs` event (``AgentJobsFeed``). The words and the requests are
/// XbinCore's (AgentJobs, AgentJobWords, AgentJobRoute), tested on Linux.
@MainActor
@Observable
final class AgentJobsModel {
    let workspace: WorkspaceModel
    /// The tile ("" all of the person's jobs).
    let tile: String
    private(set) var list: AgentJobList?
    /// The xbind keeps no jobs (an xbind before D346).
    private(set) var absent = false
    private(set) var loaded = false
    /// Why the list couldn't be read ("" when it was).
    private(set) var loadProblem = ""
    /// The act under way: "<what>:<id>" ("" none).
    private(set) var busy = ""
    /// What the last act came to: xbind's words, or the web's.
    var message: Message?

    struct Message: Equatable {
        /// The job it is about ("" the list's).
        var id: String
        /// ok | bad
        var tone: String
        var text: String
    }

    init(workspace: WorkspaceModel, tile: String = "") {
        self.workspace = workspace
        self.tile = tile
    }

    var jobs: [AgentJob] { list?.jobs ?? [] }
    var on: Bool { list?.on ?? true }
    func job(_ id: String) -> AgentJob? { jobs.first { $0.id == id } }
    func busy(_ id: String) -> Bool { busy.hasSuffix(":" + id) }

    /// The device's IANA zone: what a job created or switched on here is read in.
    static var deviceZone: String { TimeZone.current.identifier }

    // MARK: Reading

    func load() async {
        do {
            let r = try await workspace.auth.send(AgentJobRoute.list(tile: tile))
            if AgentJobRoute.absent(status: r.status) {
                absent = true
                list = nil
            } else if r.isSuccess, let v = AgentJobList(json: try? r.json()) {
                absent = false
                list = v
                loadProblem = ""
            } else {
                loadProblem = (try? r.json())?["error"]?.stringValue ?? APIError(r).description
            }
        } catch {
            if list == nil { loadProblem = workspace.describe(error) }
        }
        loaded = true
    }

    /// The `agent-jobs` event (nil: the socket came back — a gap may have
    /// hidden some): one of this list's is read again.
    func apply(_ e: AgentJobsEvent?) {
        guard let e else { Task { await load() }; return }
        guard tile.isEmpty || e.tile == tile || job(e.id) != nil else { return }
        if e.removed, var v = list {
            v.jobs.removeAll { $0.id == e.id }
            list = v
        }
        Task { await load() }
    }

    /// Follows the workspace's `agent-jobs` events until cancelled.
    func follow() async {
        for await e in AgentJobsFeed.stream(for: workspace.events) { apply(e) }
    }

    // MARK: The person's acts

    /// One act: its answer is the job, said; a refusal is xbind's words.
    @discardableResult
    private func act(_ key: String, _ req: APIRequest, said: ((AgentJob) -> String)?) async -> AgentJob? {
        guard busy.isEmpty else { return nil }
        busy = key
        let id = String(key.split(separator: ":", maxSplits: 1).dropFirst().first ?? "")
        defer { busy = "" }
        var out: AgentJob?
        do {
            let r = try await workspace.auth.send(req)
            if r.isSuccess {
                out = AgentJob(json: try? r.json())
                message = out.flatMap { j in said.map { Message(id: id, tone: "ok", text: $0(j)) } }
                Haptics.settle()
            } else {
                message = Message(id: id, tone: "bad", text: (try? r.json())?["error"]?.stringValue ?? APIError(r).description)
                Haptics.failed()
            }
        } catch {
            message = Message(id: id, tone: "bad", text: workspace.describe(error))
            Haptics.failed()
        }
        await load()
        return out
    }

    /// The switch: on (a proposal's Enable too) in the device's zone, or off.
    func setOn(_ j: AgentJob, _ on: Bool) async {
        if on {
            await act("switch:\(j.id)", AgentJobRoute.on(j.id, timezone: Self.deviceZone)) { AgentJobWords.switchedOn($0) }
        } else {
            await act("switch:\(j.id)", AgentJobRoute.off(j.id)) { AgentJobWords.switchedOffMessage($0) }
        }
    }

    func runNow(_ j: AgentJob) async {
        await act("run:\(j.id)", AgentJobRoute.run(j.id)) { AgentJobWords.runsNow($0) }
    }

    /// Saves what changed (nothing changed: nothing sent). Whether it saved.
    @discardableResult
    func save(_ j: AgentJob, _ draft: AgentJobDraft) async -> Bool {
        guard let req = AgentJobRoute.update(j.id, from: j, to: draft) else { return true }
        return await act("save:\(j.id)", req) { _ in AgentJobWords.saved } != nil
    }

    /// A new job on the tile, switched on. The job, or nil (the refusal said).
    func create(_ draft: AgentJobDraft) async -> AgentJob? {
        await act("create:", AgentJobRoute.create(draft, tile: tile, timezone: Self.deviceZone)) { AgentJobWords.created($0) }
    }

    func remove(_ j: AgentJob) async {
        guard busy.isEmpty else { return }
        busy = "remove:\(j.id)"
        defer { busy = "" }
        do {
            let r = try await workspace.auth.send(AgentJobRoute.remove(j.id))
            if !r.isSuccess {
                message = Message(id: j.id, tone: "bad", text: (try? r.json())?["error"]?.stringValue ?? APIError(r).description)
                Haptics.failed()
            }
        } catch {
            message = Message(id: j.id, tone: "bad", text: workspace.describe(error))
        }
        await load()
    }
}

/// One proposed job in a transcript (D346: the door's `schedule_propose`):
/// read by its id, Enable as the one tap — the person's own act — and
/// "Enabled" once on; nothing when it is gone.
@MainActor
@Observable
final class AgentJobCardModel {
    let workspace: WorkspaceModel
    let id: String
    private(set) var job: AgentJob?
    /// Why there is none to show ("" there is one, or it is being read).
    private(set) var gone = ""
    private(set) var busy = false
    private(set) var problem = ""

    init(workspace: WorkspaceModel, id: String) {
        self.workspace = workspace
        self.id = id
    }

    func load() async {
        guard let r = try? await workspace.auth.send(AgentJobRoute.get(id)) else { return }
        if r.isSuccess, let j = AgentJob(json: try? r.json()) {
            job = j
            gone = ""
        } else {
            job = nil
            gone = r.status == 404 ? AgentJobWords.cardGone : ((try? r.json())?["error"]?.stringValue ?? APIError(r).description)
        }
    }

    func enable() async {
        guard !busy else { return }
        busy = true
        problem = ""
        defer { busy = false }
        do {
            let r = try await workspace.auth.send(AgentJobRoute.on(id, timezone: AgentJobsModel.deviceZone))
            if r.isSuccess, let j = AgentJob(json: try? r.json()) {
                job = j
                Haptics.settle()
            } else {
                problem = (try? r.json())?["error"]?.stringValue ?? APIError(r).description
                Haptics.failed()
            }
        } catch {
            problem = workspace.describe(error)
        }
    }

    /// Follows this job's `agent-jobs` events until cancelled.
    func follow() async {
        for await e in AgentJobsFeed.stream(for: workspace.events) where e == nil || e?.id == id {
            await load()
        }
    }
}

/// The workspace's `agent-jobs` events, handed on to whatever shows jobs:
/// WorkspaceEvents posts each (and nil once its socket came back: re-read),
/// keyed by that socket's owner; each list and card iterates a stream.
@MainActor
final class AgentJobsFeed {
    private static var feeds: [ObjectIdentifier: AgentJobsFeed] = [:]
    private var subs: [UUID: AsyncStream<AgentJobsEvent?>.Continuation] = [:]

    private static func feed(_ events: WorkspaceEvents) -> AgentJobsFeed {
        let k = ObjectIdentifier(events)
        if let f = feeds[k] { return f }
        let f = AgentJobsFeed()
        feeds[k] = f
        return f
    }

    /// An event (nil: the socket reconnected), from WorkspaceEvents.
    static func post(_ e: AgentJobsEvent?, from events: WorkspaceEvents) {
        for c in feed(events).subs.values { c.yield(e) }
    }

    /// The events of `events`' workspace as they come; ends when the
    /// iterating task is cancelled.
    static func stream(for events: WorkspaceEvents) -> AsyncStream<AgentJobsEvent?> {
        let f = feed(events)
        let (stream, cont) = AsyncStream<AgentJobsEvent?>.makeStream(bufferingPolicy: .bufferingNewest(16))
        let key = UUID()
        f.subs[key] = cont
        cont.onTermination = { _ in
            Task { @MainActor in f.subs[key] = nil }
        }
        return stream
    }
}
