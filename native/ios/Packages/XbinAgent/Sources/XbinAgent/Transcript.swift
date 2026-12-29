import Foundation

// AgentTranscript folds a session's event log into what the agent screen
// shows — the port of web/bx-agent.js `_blocks()` (D74/D75/D77), made
// incremental: deltas of one run concatenate, a thought ends (and gets its
// duration) when anything else arrives, tool updates land on their call
// (ids scoped per turn — an agent may reuse them), a subagent's messages,
// thoughts and calls nest under its Task call by `parent`, a plan replaces
// the turn's plan, files.changed lands on its call or before its turn's
// divider, requests settle in place.
//
// Seq discipline (docs/protocol.md §Agent session events): the log is the
// source of truth. A live event is applied only when it is the next seq —
// anything else returns `.refetch(since:)` and the caller re-reads
// `GET …/events?since=<cursor>`; pages merge by seq (duplicates ignored, an
// earlier unseen event re-folds the whole log). What a truncated page, a kept
// log's or a follow stream's `gap` says is lost is kept as ranges of seqs, each
// drawn as a GapMarker where its events are missing, until late events have
// filled it; a number missing in the log by itself is no gap.
//
// A page that starts in the middle of a sub-agent's work (a card longer than
// what xbind reads for one page): what it says goes into a card made from
// what is known (`strays`), which the window names once the call's own page
// is loaded (Window.swift) — never into the conversation.

public enum SyncAction: Sendable, Hashable {
    case none
    /// Re-read `GET …/events?since=` from this cursor (a skipped seq).
    case refetch(since: UInt64)
}

public struct AgentTranscript: Sendable, Hashable {
    /// The transcript, top level (subagents hold their own items).
    public private(set) var items: [TranscriptItem] = []
    public private(set) var state = AgentSessionState()
    /// The newest seq applied — the cursor for `?since=`.
    public private(set) var lastSeq: UInt64 = 0

    // the applied log, in order (gap markers sort after their `before`)
    private var log: [AgentEvent] = []
    private var seen: Set<UInt64> = []
    /// Seqs xbind no longer had when asked, ascending, apart from each other.
    private var lost: [Lost] = []
    private var allowJump = false
    // the seq of the newest view of each workflow in the log, by its call (keepView)
    private var views: [String: UInt64] = [:]
    private var r = Reducer()
    // what the fold starts from (a page's state header; D130)
    private var seedState = AgentSessionState()
    private var isSealed = false

    public init() {}

    /// A transcript of these events (a replay, a past session).
    public init(events: [AgentEvent], truncated: Bool = false, truncatedBy: String = "") {
        apply(events: events, since: 0, truncated: truncated, truncatedBy: truncatedBy)
    }

    /// A fold that starts mid-log, at a page the server cut (D130): the
    /// page's state header first (its status as a status event, the last
    /// turn's usage and number), then the page's events. Item ids derive
    /// from seqs, so a page folded on its own gives the items (and ids) the
    /// whole log gives there.
    public init(seed: PageState?, events: [AgentEvent] = [], truncated: Bool = false, truncatedBy: String = "", since: UInt64 = 0) {
        if let seed {
            var s = AgentSessionState()
            s.seed(seed)
            seedState = s
            state = s
        }
        apply(events: events, since: since, truncated: truncated, truncatedBy: truncatedBy)
    }

    /// Two folds of this one's log: before `cut` (sealed, same seed) and
    /// from it (seeded with `newerSeed`, the state header of the page the
    /// server starts at `cut`). Ids are the same as here.
    func split(at cut: UInt64, newerSeed: PageState?) -> (AgentTranscript, AgentTranscript) {
        var a = AgentTranscript()
        a.seedState = seedState
        var b = AgentTranscript(seed: newerSeed)
        a.lost = lost.filter { $0.from < cut }
        b.lost = lost.filter { $0.from >= cut }
        for e in log where e.type != AgentEventType.gap.rawValue {
            if e.seq < cut { a.take(e) } else { b.take(e) }
        }
        a.isSealed = true
        a.rebuild()
        b.rebuild()
        return (a, b)
    }

    /// Adds a logged event as is — `rebuild()` folds it.
    private mutating func take(_ e: AgentEvent) {
        log.append(e)
        if let id = e.viewOf { views[id] = e.seq }
        seen.insert(e.seq)
        lastSeq = max(lastSeq, e.seq)
    }

    /// Nothing more will be appended (a page with a newer one after it): its
    /// last message stops streaming — in the whole log the next page's
    /// first event would have closed it. Kept through a refold.
    public mutating func seal() {
        isSealed = true
        r.closeRuns(&items)
    }

    /// The calls whose cards here are made from what is known (they began
    /// before this fold), and a call's newest card here.
    var strays: Set<String> { r.strays }
    func call(_ id: String) -> ToolCall? {
        guard let p = r.byId[id], case .tool(let t)? = Reducer.get(items, p) else { return nil }
        return t
    }
    /// The sub-agents' cards here, by their calls.
    var subagentCalls: [(id: String, call: ToolCall)] {
        r.byId.keys.compactMap { id in call(id).flatMap { $0.isSubagent ? (id, $0) : nil } }
    }

    /// The card of a call that began before this fold takes what the call's
    /// own card says and it doesn't know. Whether that was something; kept
    /// through a refold.
    mutating func nameStray(_ id: String, from: ToolCall) -> Bool {
        guard r.strays.contains(id), r.named[id] == nil, let p = r.byId[id], case .tool(var t)? = Reducer.get(items, p), t.name(from: from) else { return false }
        r.named[id] = from
        Reducer.update(&items, p) { $0 = .tool(t) }
        return true
    }

    /// Every event applied, gap markers aside.
    var eventCount: Int { seen.count }
    /// The first seq applied (0: none).
    var firstSeq: UInt64 { log.first { $0.seq > 0 }?.seq ?? 0 }
    /// Whether a seq was applied.
    func has(_ seq: UInt64) -> Bool { seen.contains(seq) }

    /// Earlier events were dropped somewhere (show "… earlier events dropped").
    public var truncated: Bool { !lost.isEmpty }
    /// Every applied event, in seq order (gap markers included).
    public var events: [AgentEvent] { log }

    // MARK: applying

    /// A live event (a `/ws/events` `session` frame): applied when it is the
    /// next seq; an old one is ignored; a skipped seq asks for a refetch.
    @discardableResult
    public mutating func receiveLive(_ e: AgentEvent) -> SyncAction {
        if e.type == AgentEventType.gap.rawValue { return receiveStream(e) }
        if e.seq <= lastSeq { return .none }
        if e.seq == lastSeq + 1 {
            append(e)
            return .none
        }
        return .refetch(since: lastSeq)
    }

    /// A line of a `?follow=1` stream: consecutive from the cursor, except
    /// right after a `gap` line (the ring dropped what came before).
    @discardableResult
    public mutating func receiveStream(_ e: AgentEvent) -> SyncAction {
        if e.type == AgentEventType.gap.rawValue {
            lose(after: e.data["before"]?.uint64 ?? lastSeq, upTo: .max) // to the next event, whatever its seq
            allowJump = true
            return .none
        }
        if e.seq <= lastSeq { return .none }
        if e.seq == lastSeq + 1 || allowJump {
            allowJump = false
            if e.seq != lastSeq + 1 { lose(after: lastSeq, upTo: e.seq) }
            append(e)
            return .none
        }
        return .refetch(since: lastSeq)
    }

    /// A page of `GET …/events?since=<since>`.
    public mutating func apply(page: EventsPage, since: UInt64) {
        apply(events: page.events, since: since, truncated: page.truncated)
    }

    /// Merges events by seq (duplicates ignored; one older than the cursor
    /// that was never seen re-folds the log). `truncated`: the cursor
    /// predated the ring — what lies between `since` and the first of these
    /// events and was not seen is lost; `truncatedBy`, a page's reason (D371:
    /// ring, cap, reader, disk), says why on its line.
    public mutating func apply(events: [AgentEvent], since: UInt64 = 0, truncated: Bool = false, truncatedBy: String = "") {
        let events = events.sorted { $0.seq < $1.seq }
        if truncated {
            lose(after: since, upTo: events.first { $0.seq > 0 }?.seq ?? since + 2, by: truncatedBy.isEmpty ? "ring" : truncatedBy)
        }
        var needRebuild = false
        for e in events {
            if e.type == AgentEventType.gap.rawValue { lose(after: e.gapBefore(or: since), upTo: (e.data["to"]?.uint64 ?? .max - 1) + 1); continue }
            guard e.seq > 0, !seen.contains(e.seq) else { continue }
            if e.seq > lastSeq, !needRebuild {
                append(e)
            } else {
                insertSorted(e)
                needRebuild = true
            }
        }
        if needRebuild { rebuild() }
    }

    /// Starts over (a session replaced by its restart, a reconnect that lost trust).
    public mutating func reset() { self = AgentTranscript() }

    private mutating func append(_ event: AgentEvent) {
        let e = event.lifted() // (a picture's bytes are kept aside, never in the log: Pictures.swift)
        let refold = found(e.seq)
        keepView(e)
        log.append(e)
        seen.insert(e.seq)
        lastSeq = max(lastSeq, e.seq)
        if refold { rebuild() } else { r.fold(e, into: &items, state: &state) }
    }

    /// (`rebuild()` follows.)
    private mutating func insertSorted(_ event: AgentEvent) {
        let e = event.lifted()
        _ = found(e.seq)
        seen.insert(e.seq)
        lastSeq = max(lastSeq, e.seq)
        let k = orderKey(e)
        let at = log.firstIndex { orderKey($0) > k } ?? log.count
        log.insert(e, at: at)
    }

    /// Of a workflow's views only the newest stays in the log (D411; what
    /// xbind's own log does): each is the whole of it, tens of KB once a
    /// second for as long as it runs, and a refold ends at the newest anyway.
    private mutating func keepView(_ e: AgentEvent) {
        guard let id = e.viewOf else { return }
        if let old = views[id], let i = log.lastIndex(where: { $0.seq == old }) { log[i] = log[i].withoutView() }
        views[id] = e.seq
    }

    /// The seqs `from…to` xbind no longer had; `by`, a page's reason.
    private struct Lost: Sendable, Hashable {
        var from: UInt64
        var to: UInt64
        var by: String

        /// As the event a fold draws, right before the first it lacks.
        var marker: AgentEvent {
            var d = JSONObject([("before", .number(Double(from - 1)))])
            if !by.isEmpty { d["by"] = .string(by) }
            return AgentEvent(seq: 0, type: AgentEventType.gap.rawValue, data: .object(d))
        }
    }

    /// The events after `after` and before `upTo` are lost, but for those
    /// that were seen. `.max`: up to the next event that comes.
    private mutating func lose(after: UInt64, upTo: UInt64, by: String = "") {
        var new: [Lost] = []
        var from = after + 1
        for e in log where e.seq > after && e.seq < upTo {
            if e.seq > from { new.append(Lost(from: from, to: e.seq - 1, by: by)) }
            from = e.seq + 1
        }
        if from < upTo { new.append(Lost(from: from, to: upTo == .max ? .max : upTo - 1, by: by)) }
        guard !new.isEmpty else { return }
        let had = lost
        for g in new {
            if let i = lost.firstIndex(where: { $0.from <= g.to && g.from <= $0.to }) { // said before: one range, both reasons' words the first's
                lost[i].from = min(lost[i].from, g.from)
                lost[i].to = lost[i].to == .max ? g.to : max(lost[i].to, g.to)
            } else {
                lost.append(g)
            }
        }
        lost.sort { $0.from < $1.from }
        guard lost.map(\.from) != had.map(\.from) else { return } // drawn already
        if new.count == 1, had.count + 1 == lost.count, new[0].from > lastSeq {
            log.append(new[0].marker)
            r.fold(new[0].marker, into: &items, state: &state)
        } else {
            rebuild()
        }
    }

    /// A lost event came after all: its range is what is left of it. Whether
    /// a gap drawn is no longer right.
    private mutating func found(_ seq: UInt64) -> Bool {
        guard let i = lost.firstIndex(where: { $0.from <= seq && seq <= $0.to }) else { return false }
        let g = lost.remove(at: i)
        if g.to != .max, seq < g.to { lost.insert(Lost(from: seq + 1, to: g.to, by: g.by), at: i) }
        if g.from < seq { lost.insert(Lost(from: g.from, to: seq - 1, by: g.by), at: i) }
        return g.from == seq || (g.to != .max && seq < g.to)
    }

    private mutating func rebuild() {
        log.removeAll { $0.type == AgentEventType.gap.rawValue }
        for g in lost {
            let m = g.marker, k = orderKey(m)
            log.insert(m, at: log.firstIndex { orderKey($0) > k } ?? log.count)
        }
        items = []
        state = seedState
        let named = r.named
        r = Reducer()
        r.named = named
        for e in log { r.fold(e, into: &items, state: &state) }
        if isSealed { r.closeRuns(&items) }
    }

    /// Events sort by seq; a gap sits right after the seq it follows.
    private func orderKey(_ e: AgentEvent) -> (UInt64, Int) {
        e.type == AgentEventType.gap.rawValue ? (e.data["before"]?.uint64 ?? 0, 1) : (e.seq, 0)
    }

    // MARK: reading

    /// The items grouped by turn (each ends with its divider; the last group
    /// is the turn in progress, when there is one).
    public var turns: [TurnGroup] {
        var out: [TurnGroup] = []
        var cur: [TranscriptItem] = []
        for it in items {
            cur.append(it)
            if case .turnEnd(let d) = it {
                out.append(TurnGroup(id: "g" + d.id, number: d.turn, items: cur, end: d))
                cur = []
            }
        }
        if !cur.isEmpty { out.append(TurnGroup(id: "g-open-\(out.count)", number: nil, items: cur, end: nil)) }
        return out
    }

    /// Unanswered permission requests, oldest first (the inbox, the Live Activity).
    public var pendingPermissions: [PermissionCard] {
        items.compactMap { if case .permission(let p) = $0, p.isPending { return p }; return nil }
    }

    /// Unanswered questions, oldest first.
    public var pendingQuestions: [QuestionCard] {
        items.compactMap { if case .question(let q) = $0, q.isPending { return q }; return nil }
    }

    /// The line under a running turn: the in-flight tool ("Running npm test…"),
    /// else "Working…"; nil when idle or while a thought streams (it shows itself).
    public func activity(ended: Bool = false) -> String? { activity(ended: ended, status: state.status) }

    /// `activity(ended:)` under a status known elsewhere (a window's digest).
    func activity(ended: Bool, status: SessionStatus) -> String? {
        guard !ended, status == .running else { return nil }
        if case .thought(let t)? = items.last, !t.done { return nil }
        for it in items.reversed() {
            if case .tool(let t) = it, t.status == .inProgress {
                if let w = t.workflow { return "Running workflow \(w.name)…" } // (its script is no headline)
                return "Running \(t.headline)…"
            }
        }
        return "Working…"
    }

    /// The last status reported after `seq` (e.g. a plan's "keep planning"
    /// feedback is sent once the rejected turn settles to idle).
    public func lastStatus(after seq: UInt64) -> SessionStatus? {
        var s: SessionStatus?
        for e in log where e.seq > seq && e.type == AgentEventType.status.rawValue {
            if let v = e.data["status"]?.string, !v.isEmpty { s = SessionStatus(rawValue: v) }
        }
        return s
    }

    /// The markdown of a message, for its Copy as Markdown (the web's
    /// agent-fold.js `messageText`): a person's words as they sent them;
    /// the agent's text as it wrote it — the deltas of one message in order,
    /// and where the agent names its messages (`messageId`), every part of
    /// that message a thought or a call split into bubbles in that turn,
    /// joined with a blank line (chat/copy.js `joinParts`) — never a
    /// thought, a call or a notice. One still being written: what has
    /// arrived. "" when no message has the id.
    public func markdown(ofMessage id: String) -> String { Self.markdown(ofMessage: id, in: items) }

    /// ``markdown(ofMessage:)`` over a list of items (a window's loaded ones).
    public static func markdown(ofMessage id: String, in items: [TranscriptItem]) -> String {
        func find(_ list: [TranscriptItem]) -> ([TranscriptItem], Int)? {
            for (i, it) in list.enumerated() {
                if it.id == id {
                    if case .message = it { return (list, i) }
                    return nil
                }
                if case .tool(let t) = it, !t.children.isEmpty, let hit = find(t.children) { return hit }
            }
            return nil
        }
        guard let hit = find(items) else { return "" }
        let (list, i) = hit
        guard case .message(let m) = list[i] else { return "" }
        guard m.role == .agent, !m.messageId.isEmpty else { return m.text }
        func same(_ x: TranscriptItem) -> Bool {
            if case .message(let o) = x { return o.role == .agent && o.messageId == m.messageId }
            return false
        }
        func ends(_ x: TranscriptItem) -> Bool {
            switch x {
            case .turnEnd, .gap: return true
            case .message: return !same(x)
            default: return false
            }
        }
        var lo = i, hi = i
        var j = i - 1
        while j >= 0, !ends(list[j]) { if same(list[j]) { lo = j }; j -= 1 }
        j = i + 1
        while j < list.count, !ends(list[j]) { if same(list[j]) { hi = j }; j += 1 }
        let parts = list[lo...hi].compactMap { x -> String? in
            if case .message(let o) = x, same(x) { return o.text }
            return nil
        }
        return AgentTranscript.joinParts(parts)
    }

    /// The parts of one message as one text: each as written, a blank line
    /// between two, none doubled (the web's chat/copy.js `joinParts`).
    public static func joinParts(_ texts: [String]) -> String {
        let parts = texts.filter { !$0.isEmpty }
        guard parts.count > 1 else { return parts.first ?? "" }
        return parts.enumerated().map { i, t in
            guard i < parts.count - 1 else { return t }
            var s = Substring(t)
            while s.hasSuffix("\n") { s = s.dropLast() }
            return String(s)
        }.joined(separator: "\n\n")
    }

    /// Finds an item anywhere (subagents included) by id.
    public func item(id: String) -> TranscriptItem? {
        func find(_ list: [TranscriptItem]) -> TranscriptItem? {
            for it in list {
                if it.id == id { return it }
                if case .tool(let t) = it, !t.children.isEmpty, let f = find(t.children) { return f }
            }
            return nil
        }
        return find(items)
    }
}

// MARK: - the fold

/// Where things are while folding: paths of indices into the item tree
/// (top level, then a subagent's children, …).
private struct Reducer: Sendable, Hashable {
    typealias Path = [Int]
    var toolsByKey: [String: Path] = [:] // "<epoch>/<id>"
    var byId: [String: Path] = [:] // a call's latest record: files.changed may land after its turn ended
    var perms: [String: Path] = [:]
    var asks: [String: Path] = [:]
    var plan: Path?
    var cur: Path? // the open top-level message/thought
    var boxCur: [String: Path] = [:] // a subagent's open message/thought, by the subagent's path
    var subs: [String: Path] = [:] // a sub-agent's own card (D345), by its id, where no tool call holds it
    var strays: Set<String> = [] // the calls that began before this fold, by their ids
    var named: [String: ToolCall] = [:] // … what their own cards say, once known (nameStray)
    var epoch = 0 // turns ended so far: scopes tool ids

    static func key(_ p: Path) -> String { p.map(String.init).joined(separator: ".") }

    /// A placeholder a slot holds while its value is mutated outside it: the
    /// value's buffers (a message's text, a call's output) are then uniquely
    /// referenced and a delta appends in place instead of copying.
    static let hole = TranscriptItem.gap(GapMarker(id: "", before: 0))

    // MARK: tree access

    static func get(_ items: [TranscriptItem], _ p: Path) -> TranscriptItem? {
        guard let i = p.first, i < items.count else { return nil }
        if p.count == 1 { return items[i] }
        guard case .tool(let t) = items[i] else { return nil }
        return get(t.children, Array(p.dropFirst()))
    }

    static func update(_ items: inout [TranscriptItem], _ p: Path, _ f: (inout TranscriptItem) -> Void) {
        guard let i = p.first, i < items.count else { return }
        if p.count == 1 { f(&items[i]); return }
        guard case .tool(var t) = items[i] else { return }
        items[i] = hole // release the reference: the children mutate in place
        update(&t.children, Array(p.dropFirst()), f)
        items[i] = .tool(t)
    }

    /// Appends into a subagent's children (box) or the top level; returns the new path.
    static func append(_ items: inout [TranscriptItem], _ it: TranscriptItem, box: Path?) -> Path {
        guard let box else {
            items.append(it)
            return [items.count - 1]
        }
        var n = 0
        update(&items, box) { b in
            if case .tool(var t) = b {
                t.children.append(it)
                n = t.children.count - 1
                b = .tool(t)
            }
        }
        return box + [n]
    }

    func isThought(_ items: [TranscriptItem], _ p: Path?) -> Bool {
        guard let p, case .thought? = Self.get(items, p) else { return false }
        return true
    }

    func endThought(_ items: inout [TranscriptItem], _ p: Path, ts: Int64?) {
        Self.update(&items, p) { it in
            if case .thought(var t) = it {
                if let ts, ts != 0 { t.endedAt = ts }
                t.done = true
                it = .thought(t)
            }
        }
    }

    /// Moves a list's "open" run: the previous message stops streaming.
    mutating func setCur(_ items: inout [TranscriptItem], box: Path?, to p: Path?) {
        let old = box.map { boxCur[Self.key($0)] } ?? cur
        if let old, old != p {
            Self.update(&items, old) { it in
                if case .message(var m) = it { m.open = false; it = .message(m) }
            }
        }
        if let box { boxCur[Self.key(box)] = p } else { cur = p }
    }

    /// The open runs (top level and every subagent's) stop streaming.
    mutating func closeRuns(_ items: inout [TranscriptItem]) {
        for (k, _) in boxCur {
            let kp = k.split(separator: ".").compactMap { Int($0) }
            setCur(&items, box: kp, to: nil)
        }
        boxCur = [:]
        setCur(&items, box: nil, to: nil)
    }

    /// A top-level insertion at `at` shifted everything after it.
    mutating func shift(from at: Int) {
        func sh(_ p: Path) -> Path { p.first.map { $0 >= at ? [$0 + 1] + p.dropFirst() : p } ?? p }
        toolsByKey = toolsByKey.mapValues(sh)
        byId = byId.mapValues(sh)
        perms = perms.mapValues(sh)
        asks = asks.mapValues(sh)
        subs = subs.mapValues(sh)
        plan = plan.map(sh)
        cur = cur.map(sh)
        var bc: [String: Path] = [:]
        for (k, v) in boxCur {
            let kp = k.split(separator: ".").compactMap { Int($0) }
            bc[Self.key(sh(kp))] = sh(v)
        }
        boxCur = bc
    }

    /// The subagent call a parent id names, when it is one; a call this fold
    /// never saw begin gets a card made from what is known (the web's `_box`).
    mutating func box(_ items: inout [TranscriptItem], _ e: AgentEvent, parent: String?) -> Path? {
        guard let parent, !parent.isEmpty else { return nil }
        if byId[parent] == nil {
            var t = ToolCall(id: e.seq > 0 ? "stray\(e.seq)" : "stray\(epoch):\(parent)", toolCallId: parent)
            t.title = ToolCall.straySubagent
            t.status = .inProgress
            t.isSubagent = true
            t.updatedAt = e.ts
            let p = Self.append(&items, .tool(t), box: nil)
            toolsByKey["\(epoch)/\(parent)"] = p
            byId[parent] = p
            stray(&items, parent, p)
        }
        guard let bp = byId[parent], case .tool(let t)? = Self.get(items, bp), t.isSubagent else { return nil }
        return bp
    }

    /// A card of a call that began before this fold: it takes what its own
    /// card says, where that is known.
    mutating func stray(_ items: inout [TranscriptItem], _ id: String, _ p: Path) {
        strays.insert(id)
        guard let from = named[id] else { return }
        Self.update(&items, p) { it in
            if case .tool(var t) = it { t.name(from: from); it = .tool(t) }
        }
    }

    // MARK: fold

    mutating func fold(_ e: AgentEvent, into items: inout [TranscriptItem], state: inout AgentSessionState) {
        // a top-level thought ends when anything else arrives: that is its duration
        if e.type != "thought.delta", e.type != "status", e.type != "files.changed", e.type != "queue", e.type != "restart", e.type != "subagent", isThought(items, cur) {
            endThought(&items, cur!, ts: e.ts)
        }
        switch e.payload {
        case .messageDelta(let d):
            // a steered message joins the running turn: its start stays
            if d.role == .user, d.parent.isEmpty, !d.steered { state.userPrompted(ts: e.ts) }
            delta(&items, e, parent: d.parent, text: d.text) { id in
                .message(Message(id: id, role: d.role, messageId: d.messageId, text: d.text, parent: d.parent, ts: e.ts, open: true,
                                 files: d.attachments, steered: d.steered, from: d.from, preset: d.preset, child: d.child))
            } merge: { it in
                // a steered message (D197) is a bubble of its own, as on the web; so is one of xbin's preset words (D334),
                // and xbind's own about a sub-agent (D345)
                if case .message(var m) = it, m.role == d.role, m.messageId == d.messageId, m.files.isEmpty, d.attachments.isEmpty,
                   !m.steered, !d.steered, m.from == d.from, m.preset.isEmpty, d.preset.isEmpty, m.child.isEmpty, d.child.isEmpty {
                    it = Self.hole
                    m.text += d.text
                    it = .message(m)
                    return true
                }
                return false
            }
        case .thoughtDelta(let d):
            delta(&items, e, parent: d.parent, text: d.text) { id in
                .thought(Thought(id: id, text: d.text, parent: d.parent, startedAt: e.ts, endedAt: e.ts, done: false))
            } merge: { it in
                if case .thought(var t) = it {
                    it = Self.hole
                    t.text += d.text
                    if e.ts != 0 { t.endedAt = e.ts }
                    it = .thought(t)
                    return true
                }
                return false
            }
        case .toolCall(let u), .toolUpdate(let u):
            tool(&items, e, u)
        case .filesChanged(let f):
            if let tc = f.toolCallId {
                if let p = toolsByKey["\(epoch)/\(tc)"] ?? byId[tc] {
                    Self.update(&items, p) { it in
                        if case .tool(var t) = it { t.files = f; it = .tool(t) }
                    }
                }
                return
            }
            let blk = TranscriptItem.changes(TurnChanges(id: "changes\(e.seq > 0 ? e.seq : UInt64(items.count))", turn: f.turn, files: f))
            let at = items.lastIndex { if case .turnEnd(let d) = $0 { return d.turn == f.turn }; return false }
            if let at {
                items.insert(blk, at: at)
                shift(from: at)
            } else {
                items.append(blk)
            }
        case .plan(let entries):
            setCur(&items, box: nil, to: nil)
            if plan == nil {
                items.append(.plan(PlanChecklist(id: "plan\(e.seq)", entries: [])))
                plan = [items.count - 1]
            }
            Self.update(&items, plan!) { it in
                if case .plan(var p) = it { p.entries = entries; it = .plan(p) }
            }
        case .permissionRequest(let p):
            setCur(&items, box: nil, to: nil)
            items.append(.permission(PermissionCard(id: "perm:" + p.pid, request: p, resolution: nil)))
            perms[p.pid] = [items.count - 1]
        case .permissionResolved(let res):
            if let p = perms[res.pid] {
                Self.update(&items, p) { it in
                    if case .permission(var c) = it { c.resolution = res; it = .permission(c) }
                }
            }
        case .elicitationRequest(let q):
            setCur(&items, box: nil, to: nil)
            items.append(.question(QuestionCard(id: "ask:" + q.eid, request: q, fields: FormField.fields(schema: q.schema), resolution: nil)))
            asks[q.eid] = [items.count - 1]
        case .elicitationResolved(let res):
            if let p = asks[res.eid] {
                Self.update(&items, p) { it in
                    if case .question(var c) = it { c.resolution = res; it = .question(c) }
                }
            }
        case .turnEnd(let t):
            if isThought(items, cur) { endThought(&items, cur!, ts: nil) }
            setCur(&items, box: nil, to: nil)
            for (k, _) in boxCur { // a subagent's open text stops streaming with its turn
                let kp = k.split(separator: ".").compactMap { Int($0) }
                setCur(&items, box: kp, to: nil)
            }
            boxCur = [:]
            plan = nil // a new turn starts a fresh plan
            epoch += 1 // tool ids in the next turn don't collide with this one's
            items.append(.turnEnd(TurnDivider(id: "turn\(e.seq)", turn: e.data["turn"]?.int, stopReason: t.stopReason, usage: t.usage, error: t.error)))
            state.apply(t)
        case .gap(let before, let by):
            setCur(&items, box: nil, to: nil)
            items.append(.gap(GapMarker(id: "gap\(before)", before: before, by: by)))
        case .status(let s):
            state.apply(s, ts: e.ts)
        case .queue(let q): // the held messages (D197): state, not a row
            state.queue = q.items
        case .restart(let r): // what waits for the turn's end: state too
            (state.restart, state.to) = (r.waits, r.to)
        case .subagent(let d): // a sub-agent as xbind follows it (D345): the spawn call's card, else a card of its own
            subagent(&items, e, d)
        case .notice(let n): // xbin's own line (the web's agent-fold: a block of its own; a run of text ends at it)
            setCur(&items, box: nil, to: nil)
            items.append(.notice(NoticeLine(id: "notice\(e.seq)", text: n.text, info: n.info, from: n.from)))
        case .unknown:
            break
        }
    }

    /// A `subagent` event: onto the agent_spawn call that started it (its
    /// `toolCallId`), else onto its own card, made where its first event is.
    mutating func subagent(_ items: inout [TranscriptItem], _ e: AgentEvent, _ d: SubagentInfo) {
        if !d.toolCallId.isEmpty, let tp = byId[d.toolCallId] {
            Self.update(&items, tp) { it in
                if case .tool(var t) = it {
                    if t.sub == nil { t.sub = d } else { t.sub?.merge(.object(d.json)) }
                    it = .tool(t)
                }
            }
            return
        }
        if let p = subs[d.id] {
            Self.update(&items, p) { it in
                if case .subagent(var c) = it { c.sub.merge(.object(d.json)); it = .subagent(c) }
            }
            return
        }
        items.append(.subagent(SubagentCard(id: "sub\(e.seq > 0 ? String(e.seq) : d.id)", sub: d)))
        subs[d.id] = [items.count - 1]
    }

    /// A message or thought delta: into its subagent's children when `parent`
    /// names one, merged into the open run when it continues it.
    mutating func delta(_ items: inout [TranscriptItem], _ e: AgentEvent, parent: String, text: String,
                        make: (String) -> TranscriptItem, merge: (inout TranscriptItem) -> Bool)
    {
        let bx = box(&items, e, parent: parent)
        let c = bx.map { boxCur[Self.key($0)] } ?? cur
        if let c, e.type != "thought.delta", isThought(items, c) { endThought(&items, c, ts: e.ts) }
        var merged = false
        if let c { Self.update(&items, c) { merged = merge(&$0) } }
        if merged { return }
        let id = (e.type == "thought.delta" ? "th" : "m") + String(e.seq)
        let p = Self.append(&items, make(id), box: bx)
        setCur(&items, box: bx, to: p)
    }

    mutating func tool(_ items: inout [TranscriptItem], _ e: AgentEvent, _ u: ToolCallUpdate) {
        let tkey = "\(epoch)/\(u.id)"
        var tp = toolsByKey[tkey]
        var bx = box(&items, e, parent: u.parent)
        if bx != nil, bx == tp { bx = nil }
        if let bx {
            let k = Self.key(bx)
            if let bc = boxCur[k], isThought(items, bc) { endThought(&items, bc, ts: nil) }
            setCur(&items, box: bx, to: nil)
        } else {
            setCur(&items, box: nil, to: nil)
        }
        let made = tp == nil
        if made {
            // the id is the seq of the event that opened the card (D130): a
            // page folded on its own, or again, keeps it
            var t = ToolCall(id: e.seq > 0 ? "tool\(e.seq)" : "tool\(epoch):\(u.id)", toolCallId: u.id)
            t.startedAt = e.ts
            tp = Self.append(&items, .tool(t), box: bx)
            toolsByKey[tkey] = tp
        }
        Self.update(&items, tp!) { it in
            guard case .tool(var t) = it else { return }
            it = Self.hole
            t.fold(u)
            if e.ts != 0 { t.updatedAt = e.ts }
            if t.isSubagent, !t.status.isRunning {
                for i in t.children.indices { // a finished subagent thinks no more
                    if case .thought(var th) = t.children[i] { th.done = true; t.children[i] = .thought(th) }
                    if case .message(var m) = t.children[i] { m.open = false; t.children[i] = .message(m) }
                }
            }
            it = .tool(t)
        }
        let known = byId[u.id] != nil
        byId[u.id] = tp
        if made, !known, e.type == AgentEventType.toolUpdate.rawValue { stray(&items, u.id, tp!) } // begun before this fold
    }
}
