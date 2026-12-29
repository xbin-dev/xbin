import Foundation
import Observation

// The transcript as a screen observes it (D130, E3): one observable object
// per row, so an event re-renders the row it touched and nothing else. The
// feed publishes a value (AgentWindow) on every change; `AgentRows.apply`
// diffs it into the rows it holds — by id (ids derive from seqs, so a row
// keeps its object, and a card its open state, through an unload and a
// reload) and by value (a row whose item didn't change isn't touched). The
// session-wide facts a few views read (status, the pill's count, the
// activity line, the whole state for the composer and toolbar) are their own
// properties, each set only when it changed, so a row never depends on them
// unless it reads them (a streaming message reads `status`).

/// One transcript row. Its `id` is its name in the list: its item's, or —
/// in a session that goes on from another — the one it had there
/// (``AgentRows/goOn(_:)``).
@MainActor
@Observable
public final class AgentRow: Identifiable {
    public nonisolated let id: String
    public fileprivate(set) var item: TranscriptItem
    /// Its card is open: as the reader left it (kept by id across an
    /// unload), else as the item starts (``ToolCall/opensByItself(crowded:)``).
    public fileprivate(set) var isOpen: Bool
    /// A sub-agent's: something of it waits for the person (D409).
    public fileprivate(set) var waits = false

    init(_ id: String, item: TranscriptItem, isOpen: Bool) {
        self.id = id
        self.item = item
        self.isOpen = isOpen
    }
}

/// The rows of one session's window, on the main actor.
@MainActor
@Observable
public final class AgentRows {
    /// The loaded items, in order (the list's ForEach reads only this).
    public private(set) var rows: [AgentRow] = []
    /// `rows` without the thoughts folded into the agent message after them
    /// (drawn on that message's meta line): what the list draws, so a folded
    /// thought leaves no empty row (and no spacing) behind.
    public private(set) var shown: [AgentRow] = []
    public private(set) var status: SessionStatus = .starting
    /// The session is over (its final status, or the feed says so).
    public private(set) var ended = false
    /// The agent's name as it reports it (a message's sender).
    public private(set) var agentName: String?
    /// Older pages can be loaded above the rows.
    public private(set) var hasOlder = false
    /// Rows below were unloaded (or the live tail): scrolling down or the
    /// pill brings them back.
    public private(set) var hasNewer = false
    /// Entries that arrived while the reader was away from the bottom.
    public private(set) var fresh = 0
    /// The line under a running turn.
    public private(set) var activity: String?
    /// Everything the status events say (the composer, the toolbar, the header).
    public private(set) var state = AgentSessionState()
    /// The requests that wait for the person among the loaded rows, oldest
    /// first: what a card that leads to one reads, never the rows.
    public private(set) var asked: [PermissionRequest] = []
    /// A window was applied (the first read came back).
    public private(set) var loaded = false

    @ObservationIgnored private var byID: [String: AgentRow] = [:]
    @ObservationIgnored private var indexByID: [String: Int] = [:]
    /// What the reader opened or folded, by row.
    @ObservationIgnored private var chosen: [String: Bool] = [:]
    /// The window last applied.
    @ObservationIgnored public private(set) var window = AgentWindow()
    /// Which log of the conversation this is (0 the first shown), and its
    /// items whose rows have another name in the list.
    @ObservationIgnored private var log = 0
    @ObservationIgnored private var names: [String: String] = [:]

    public init() {}

    /// Takes the feed's window: rows by id, each touched only when its item
    /// changed; the session's facts only when they changed.
    public func apply(_ w: AgentWindow, ended feedEnded: Bool = false) {
        window = w
        let items = w.items
        var same = items.count == rows.count
        if same {
            for i in items.indices where rows[i].item.id != items[i].id {
                same = false
                break
            }
        }
        if same {
            for i in items.indices where rows[i].item != items[i] { rows[i].item = items[i] }
        } else {
            var next: [AgentRow] = []
            next.reserveCapacity(items.count)
            var keep: [String: AgentRow] = [:]
            var index: [String: Int] = [:]
            for (i, it) in items.enumerated() {
                let r: AgentRow
                if let old = byID[it.id] {
                    if old.item != it { old.item = it }
                    r = old
                } else {
                    let id = listID(it.id)
                    r = AgentRow(id, item: it, isOpen: chosen[id] ?? false)
                }
                keep[it.id] = r
                index[it.id] = i
                next.append(r)
            }
            byID = keep
            indexByID = index
            rows = next
        }
        sync(items)
        let visible = rows.indices.filter { !folds(at: $0) }.map { rows[$0] }
        if visible.count != shown.count || zip(visible, shown).contains(where: { $0 !== $1 }) { shown = visible }
        let end = feedEnded || w.state.isEnded && !w.state.goesOn
        if status != w.state.status { status = w.state.status }
        if ended != end { ended = end }
        let name = w.state.agent.flatMap { $0.name.isEmpty ? nil : $0.name }
        if agentName != name { agentName = name }
        if hasOlder != w.hasOlder { hasOlder = w.hasOlder }
        if hasNewer != w.hasNewer { hasNewer = w.hasNewer }
        if fresh != w.fresh { fresh = w.fresh }
        let a = w.activity(ended: end)
        if activity != a { activity = a }
        if state != w.state { state = w.state }
        if !loaded, w.isOpen { loaded = true }
    }

    /// An item's name in the list: what a jump goes to and what the list says
    /// is on screen.
    public func listID(_ item: String) -> String { names[item] ?? (log == 0 ? item : "\(log)/\(item)") }

    /// Another conversation is shown from here on: nothing of the last one's
    /// rows is said of its.
    public func startOver() {
        (log, names, chosen) = (0, [:], [:])
    }

    /// `w` is the conversation's next log (the session was opened again as
    /// another): its rows take the place of the ones here, and the ones that
    /// are the same keep their name in the list, so the list holds the
    /// reader's place and what they opened stays open.
    public func goOn(_ w: AgentWindow, ended: Bool = false) {
        let kept = SameRows.pairs(old: rows.map(\.item), new: w.items).mapValues { listID($0) }
        log += 1
        names = kept
        byID = [:]
        rows = []
        apply(w, ended: ended)
    }

    /// The rows of those on screen that the next log `w` has, as far as it is
    /// loaded: none, and its older pages are wanted first.
    public func finds(_ onScreen: [String], in w: AgentWindow) -> Bool {
        let kept = Set(SameRows.pairs(old: rows.map(\.item), new: w.items).values.map { listID($0) })
        return onScreen.contains { kept.contains($0) }
    }

    /// Opens or folds a row's card (remembered by id: an unloaded row comes
    /// back as the reader left it).
    public func setOpen(_ row: AgentRow, _ open: Bool) {
        chosen[row.id] = open
        if row.isOpen != open { row.isOpen = open }
    }

    /// The calls' cards that start open or wear a mark by what they are: a
    /// sub-agent and a workflow while they work (three or more sub-agents
    /// started together are a line each), as long as the reader didn't say
    /// otherwise.
    private func sync(_ items: [TranscriptItem]) {
        let crowd = SubagentCrowd.marked(items)
        let waiting = items.compactMap { it -> PermissionRequest? in
            if case .permission(let p) = it, p.isPending { return p.request }
            return nil
        }
        if asked != waiting { asked = waiting }
        let calls = waiting.map(\.toolCall)
        for r in rows {
            guard case .tool(let t) = r.item, t.isSubagent || t.workflow != nil else { continue }
            let open = chosen[r.id] ?? t.opensByItself(crowded: crowd.contains(r.item.id)), waits = t.waits(on: calls)
            if r.isOpen != open { r.isOpen = open }
            if r.waits != waits { r.waits = waits }
        }
    }

    /// The place of an item's row (nil: not loaded).
    public func index(of id: String) -> Int? { indexByID[id] ?? rows.firstIndex { $0.item.id == id } }

    /// Row `i` is a thought right before an agent message with text: that
    /// message's meta line carries it.
    private func folds(at i: Int) -> Bool {
        guard i + 1 < rows.count, case .thought = rows[i].item,
              case .message(let m) = rows[i + 1].item, m.role == .agent, !m.text.isEmpty else { return false }
        return true
    }

    /// The thought row this agent message carries on its meta line, if any.
    public func thought(foldedInto id: String) -> AgentRow? {
        guard let i = index(of: id), i > 0, folds(at: i - 1) else { return nil }
        return rows[i - 1]
    }

    /// The row (nil: not loaded). Reading it follows that row alone.
    public func row(_ id: String) -> AgentRow? { byID[id] }

    /// The request the agent `run` of the workflow a call started waits on,
    /// while it waits among the loaded rows (nil: answered, or asked
    /// elsewhere). Its call's id is the agent's own, `<run>-<id>`, made under
    /// the workflow's.
    public func request(ofAgent run: Int, under call: String) -> PermissionRequest? {
        guard run != 0 else { return nil }
        return asked.first { $0.toolCall.id.hasPrefix("\(run)-") && ($0.toolCall.parent.isEmpty || $0.toolCall.parent == call) }
    }

    /// The first and last of these rows in order, as items (`ids`: the rows
    /// the reader sees, by their names in the list).
    public func span(_ ids: some Sequence<String>) -> (first: String, last: String)? {
        var lo: (Int, String)?, hi: (Int, String)?
        let at = log == 0 ? indexByID : Dictionary(rows.enumerated().map { ($1.id, $0) }, uniquingKeysWith: { a, _ in a })
        for id in ids {
            guard let i = at[id], rows.indices.contains(i) else { continue }
            let item = rows[i].item.id
            if lo == nil || i < lo!.0 { lo = (i, item) }
            if hi == nil || i > hi!.0 { hi = (i, item) }
        }
        guard let lo, let hi else { return nil }
        return (lo.1, hi.1)
    }
}
