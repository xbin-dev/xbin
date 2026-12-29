import Foundation

// A tile's sessions screen in the app (D132): the web terminal window's
// counterpart — its tabs (the tile's shells and agents together, as
// the web window's pane tabs show them) and its launcher (web/frame-launcher.js
// `launcher`: a box for Bash and one per agent provider, the VM switch, the
// tile's recent agent sessions with Resume). Pure: the app feeds it the
// session directory (D73), the providers, the history and the terminal
// environment, and draws what comes out.

/// One tab of a tile's sessions screen.
public struct SessionTab: Equatable, Sendable, Identifiable {
    public enum Kind: String, Sendable { case shell, agent }

    /// Stable for the tab's life (a new shell has no session id yet).
    public var key: String
    public var id: String { key }
    public var kind: Kind
    /// The session; nil while a new shell's socket opens it.
    public var session: String?
    /// The user's name for it (the directory's `name`; "" = none).
    public var name: String
    /// An agent's provider id.
    public var provider: String
    public var vm: Bool
    /// Its session is gone (it ended here or elsewhere): the tab stays —
    /// an agent's transcript, a shell's last screen — until closed.
    public var ended: Bool
    /// The directory has listed its session at least once: only then does
    /// a listing without it mean it ended (a listing can race a new one).
    public var listed: Bool
    /// A sub-agent's tab (D345): its parent session's id ("" none). Its tab
    /// sits right after its parent's, and leads with ↳.
    public var parent: String = ""
    /// Its session's tiles, as the directory lists them.
    public var on = SessionTiles("")

    public init(key: String, kind: Kind, session: String? = nil, name: String = "", provider: String = "", vm: Bool = false,
                ended: Bool = false, listed: Bool = false) {
        self.key = key; self.kind = kind; self.session = session; self.name = name; self.provider = provider
        self.vm = vm; self.ended = ended; self.listed = listed
    }

    /// The tab's label (web/frame-status.js `sessionLabel`): its name, else
    /// "orders and 5 more" on several tiles, Bash for a shell, the
    /// provider's name for an agent.
    public func label(providerName: (String) -> String? = { _ in nil }) -> String {
        if !name.isEmpty { return name }
        if on.several { return on.name }
        if kind == .shell { return "Bash" }
        if !provider.isEmpty { return providerName(provider) ?? provider }
        return "Agent"
    }
}

/// A tile's tabs, kept in step with the session directory: every live
/// session on the tile is a tab, oldest first, unless the user closed its
/// tab here (it keeps running; the launcher lists it under Running); a
/// session that goes away leaves its tab ended, one that was opened again as
/// another keeps it; a new shell's tab waits for its session id.
public struct SessionTabs: Equatable, Sendable {
    public private(set) var tabs: [SessionTab] = []
    /// Live sessions whose tab the user closed on this screen.
    public private(set) var closed: Set<String> = []
    private var serial = 0

    public init() {}

    public var isEmpty: Bool { tabs.isEmpty }

    public func tab(_ key: String) -> SessionTab? { tabs.first { $0.key == key } }

    public func tab(session: String) -> SessionTab? { tabs.first { $0.session == session } }

    private mutating func nextKey() -> String {
        serial += 1
        return "t\(serial)"
    }

    /// Takes a listing of the caller's sessions (the directory, any tile):
    /// this tile's rows update their tabs, new ones get a tab at the end,
    /// and a listed tab whose session is missing ends.
    public mutating func sync(_ entries: [TermDirectoryEntry], cwd: String) {
        let rows = entries.filter { $0.cwd == cwd }
        let ids = Set(rows.map(\.id))
        closed = Set(closed.compactMap { id in ids.contains(id) ? id : rows.first { $0.stands(for: id) }?.id })
        for i in tabs.indices {
            guard let s = tabs[i].session else { continue }
            if let r = rows.first(where: { $0.id == s }) ?? rows.first(where: { r in r.stands(for: s) && !tabs.contains { $0.session == r.id } }) {
                tabs[i].session = r.id
                tabs[i].name = r.name
                tabs[i].vm = r.vm
                tabs[i].parent = r.parent
                tabs[i].on = r.on
                if r.kind == .agent, !r.provider.isEmpty { tabs[i].provider = r.provider }
                tabs[i].listed = true
                tabs[i].ended = false
            } else if tabs[i].listed {
                tabs[i].ended = true
            }
        }
        for r in rows where tab(session: r.id) == nil && !closed.contains(r.id) {
            var t = SessionTab(key: nextKey(), kind: r.kind == .agent ? .agent : .shell, session: r.id, name: r.name,
                               provider: r.provider, vm: r.vm, listed: true)
            t.parent = r.parent
            t.on = r.on
            // a sub-agent's tab goes right after its parent's and its siblings' (D345, the web's frame-ide.js sync)
            if !r.parent.isEmpty, var at = tabs.firstIndex(where: { $0.session == r.parent }) {
                while at + 1 < tabs.count, tabs[at + 1].parent == r.parent { at += 1 }
                tabs.insert(t, at: at + 1)
            } else {
                tabs.append(t)
            }
        }
    }

    /// What the tab of `key` says waits for the person (D345): its session,
    /// or a sub-agent of it (the web's tab "needs you" on both).
    public func needs(_ key: String, _ entries: [TermDirectoryEntry]) -> NestedNeeds? {
        guard let t = tab(key), let s = t.session, !t.ended else { return nil }
        return TermDirectory.needs(s, in: entries)
    }

    /// A tab for a new shell (its socket makes the session): its key.
    public mutating func newShell(vm: Bool) -> String {
        let key = nextKey()
        tabs.append(SessionTab(key: key, kind: .shell, vm: vm))
        return key
    }

    /// A tab for an existing session (an agent just created, a session
    /// opened from a list): its key — the tab it already has, if any.
    @discardableResult
    public mutating func open(session: String, kind: SessionTab.Kind, provider: String = "", name: String = "") -> String {
        closed.remove(session)
        if let t = tab(session: session) { return t.key }
        let key = nextKey()
        tabs.append(SessionTab(key: key, kind: kind, session: session, name: name, provider: provider))
        return key
    }

    /// A new shell's tab learned its session id (the session frame); a tab
    /// a listing made for it meanwhile goes.
    public mutating func bind(_ key: String, session: String) {
        guard let i = tabs.firstIndex(where: { $0.key == key }), tabs[i].session != session else { return }
        tabs.removeAll { $0.key != key && $0.session == session }
        guard let j = tabs.firstIndex(where: { $0.key == key }) else { return }
        tabs[j].session = session
        tabs[j].ended = false
    }

    /// The tab's session ended (here: the user ended it).
    public mutating func end(_ key: String) {
        guard let i = tabs.firstIndex(where: { $0.key == key }) else { return }
        tabs[i].ended = true
    }

    /// Closes a tab on this screen; a live session keeps running (Running
    /// in the launcher). The key of the tab to show next (its neighbour),
    /// or nil when none is left.
    @discardableResult
    public mutating func close(_ key: String) -> String? {
        guard let i = tabs.firstIndex(where: { $0.key == key }) else { return nil }
        let t = tabs.remove(at: i)
        if let s = t.session, !t.ended { closed.insert(s) }
        guard !tabs.isEmpty else { return nil }
        return tabs[min(i, tabs.count - 1)].key
    }

    /// The tab after (step 1) or before (-1) `key`, wrapping around.
    public func neighbour(of key: String, step: Int) -> String? {
        guard let i = tabs.firstIndex(where: { $0.key == key }), tabs.count > 1 else { return nil }
        return tabs[(i + step % tabs.count + tabs.count) % tabs.count].key
    }

    /// The tile's live sessions without a tab here: the ones closed on this
    /// screen, and the ones that have it among their other tiles — their tab
    /// is in their first tile's screen.
    public func running(_ entries: [TermDirectoryEntry], cwd: String) -> [TermDirectoryEntry] {
        entries.filter { $0.cwd == cwd ? closed.contains($0.id) : $0.on.has(cwd) }
    }
}

/// The launcher of a tile's sessions screen (web/frame-launcher.js
/// `launcher`): shown when the tile has no session, and on `+`.
public struct TileLauncher: Equatable, Sendable {
    /// A session kind to start: Bash, or an agent provider.
    public struct Box: Equatable, Sendable, Identifiable {
        public var kind: SessionTab.Kind
        /// The provider's id (agents).
        public var provider: String
        public var title: String
        /// Its line's facts, an element each (frame-launcher.js `subFacts`):
        /// what it is, then what a new session calls.
        public var facts: [String]
        public var id: String { kind == .shell ? "shell" : "agent:" + provider }
    }

    /// A past agent session of the tile (`GET /agent/history?cwd=`).
    public struct Past: Equatable, Sendable {
        public var id: String
        public var provider: String
        public var name: String
        public var preview: String
        public var turns: Int
        /// RFC 3339.
        public var ended: String
        public var loadable: Bool
        /// A sub-agent's (D345): the session that started it ("" none).
        public var parent: String
        /// The tiles it had.
        public var on: SessionTiles

        public init(id: String, provider: String, name: String = "", preview: String = "", turns: Int = 0, ended: String = "",
                    loadable: Bool = false, parent: String = "", on: SessionTiles = SessionTiles("")) {
            self.id = id; self.provider = provider; self.name = name; self.preview = preview; self.turns = turns
            self.ended = ended; self.loadable = loadable; self.parent = parent; self.on = on
        }
    }

    /// A recent session's row: Resume when the agent can reopen it.
    public struct Recent: Equatable, Sendable, Identifiable {
        public var id: String
        public var provider: String
        public var title: String
        /// Its line's facts, an element each: the agent, its turns, when.
        public var facts: [String]
        public var resumable: Bool
        /// A sub-agent's (D345), listed right after the session that started it.
        public var sub: Bool = false
        /// The tiles it had: a resume opens it on them again.
        public var on: SessionTiles = SessionTiles("")
    }

    /// The VM switch, where VMs can run.
    public struct VMSwitch: Equatable, Sendable {
        public var on: Bool
        public var title: String
        /// Its line's facts, an element each: the kernel, the size, emulated.
        public var facts: [String]
    }

    public var heading: String
    public var boxes: [Box]
    /// No provider known yet (the list is loading, or the server has none).
    public var loadingAgents: Bool
    public var vm: VMSwitch?
    public var recent: [Recent]
    /// The coding agents that can't start here, each in a line with xbind's
    /// reason (`?all=1`, D229, D342): said, never offered.
    public var notOffered: [String]

    /// `others`: the tiles added to this one, which every start here has too.
    /// `target`: what a new session calls, the last fact of each box's
    /// line (deploy-state.js `launcher().subtitle`, "target: dev"; "" when
    /// the tile has no deployments).
    public init(tile: String, others: [String] = [], providers: [(id: String, name: String)], history: [Past], vmStatus: TermVMStatus?,
                vmPref: Bool, target: String = "", notOffered: [String] = [], names: [String: String] = [:], now: Date = Date()) {
        self.notOffered = notOffered
        let vm = Self.wantVM(pref: vmPref, status: vmStatus)
        let tail = target.isEmpty ? [] : [target]
        let on = SessionTiles(tile, others)
        heading = "Start a session in \(on.several ? on.name : tile)"
        var boxes = [Box(kind: .shell, provider: "", title: "Bash",
                         facts: [vm ? "a shell in a VM sandbox" : "a shell in the sandbox"] + tail)]
        for p in providers {
            boxes.append(Box(kind: .agent, provider: p.id, title: p.name,
                             facts: [vm ? "coding agent, in a VM" : "coding agent"] + tail))
        }
        self.boxes = boxes
        loadingAgents = providers.isEmpty
        if let st = vmStatus, st.available {
            self.vm = VMSwitch(on: vm, title: "VM sandbox: \(vm ? "on" : "off")",
                               facts: ["root in its own kernel", st.memMiB > 0 ? "\(st.memMiB) MiB, \(st.vcpus) vCPU" : "",
                                       st.emulated ? "emulated — several times slower" : ""].filter { !$0.isEmpty })
        } else {
            self.vm = nil
        }
        // (a past session's coding agent by name, offered here or not)
        let name = { (id: String) in names[id] ?? providers.first { $0.id == id }?.name ?? id }
        recent = Self.nested(Array(history.prefix(8))).map { r in
            let title = !r.name.isEmpty ? r.name : !r.preview.isEmpty ? r.preview : r.on.several ? r.on.name : "\(r.provider) session"
            let when = Self.ago(r.ended, now: now)
            return Recent(id: r.id, provider: r.provider, title: title,
                          facts: [name(r.provider), r.on.several ? r.on.countWords : "", "\(r.turns) turn\(r.turns == 1 ? "" : "s")", when].filter { !$0.isEmpty },
                          resumable: r.loadable, sub: !r.parent.isEmpty && history.contains { $0.id == r.parent }, on: r.on)
        }
    }

    /// Past sessions in their order, a sub-agent's right after the one that
    /// started it (D345); one whose parent isn't listed stays where it is.
    static func nested(_ rows: [Past]) -> [Past] {
        let ids = Set(rows.map(\.id))
        var out: [Past] = []
        var placed = Set<String>()
        func put(_ r: Past) {
            guard placed.insert(r.id).inserted else { return }
            out.append(r)
            for c in rows where c.parent == r.id { put(c) }
        }
        for r in rows where r.parent.isEmpty || !ids.contains(r.parent) { put(r) }
        for r in rows { put(r) }
        return out
    }

    /// Whether new sessions on the tile start in a VM sandbox: the user's
    /// remembered choice, while VMs can run here at all (`wantVM`).
    public static func wantVM(pref: Bool, status: TermVMStatus?) -> Bool { pref && (status?.available ?? false) }

    /// The per-user pref holding that choice, shared with the web
    /// (term-sessions.js `vmPrefKey`): `termvm:apps:crm`.
    public static func vmPrefKey(_ cwd: String) -> String { "termvm:" + cwd.replacingOccurrences(of: "/", with: ":") }

    /// A short relative time for a listing (frame-launcher.js `ago`).
    public static func ago(_ iso: String, now: Date) -> String {
        guard let t = TermDirectory.date(iso) else { return "" }
        let s = max(0, now.timeIntervalSince(t))
        if s < 60 { return "now" }
        if s < 3600 { return "\(Int(s / 60))m ago" }
        if s < 86400 { return "\(Int(s / 3600))h ago" }
        return "\(Int(s / 86400))d ago"
    }
}
