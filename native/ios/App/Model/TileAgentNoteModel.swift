import Foundation
import Observation
import XbinCore
import XbinTerm

/// What a coding agent is doing on a tile, said on the tile's screen (D301,
/// the web's frame-agent-note.js): one tile's note — the person's own
/// agent sessions there (`GET /term/sessions?cwd=<tile>&several=1&compact=1`),
/// patched by the `term` `status` events, listed again on the directory's
/// other ops and, for the last line, on a status and every few seconds
/// while one works and the strip is on screen. The rule and its
/// bookkeeping are XbinTerm's ``TileAgentNoteStore``; the strip
/// (TileAgentStrip) draws ``shown``.
///
/// The workspace keeps one per tile it showed (``WorkspaceModel/agentNote(for:)``):
/// what the person dismissed or saw finish stays while the app runs, and
/// two windows on the tile share it. It listens only while a strip shows it.
@MainActor
@Observable
final class TileAgentNoteModel {
    let tile: String
    @ObservationIgnored private weak var workspace: WorkspaceModel?
    private(set) var store = TileAgentNoteStore()
    /// The strips showing it, and whether each is on screen (its panel in
    /// front, the app active).
    @ObservationIgnored private var viewers: [UUID: Bool] = [:]
    @ObservationIgnored private var asking: Task<Void, Never>?
    @ObservationIgnored private var again = false
    @ObservationIgnored private var poll: Task<Void, Never>?
    @ObservationIgnored private var expiry: Task<Void, Never>?

    init(tile: String, workspace: WorkspaceModel) {
        self.tile = tile
        self.workspace = workspace
    }

    var attached: Bool { !viewers.isEmpty }
    private var onScreen: Bool { viewers.values.contains(true) }

    /// What the strip shows: the most urgent session but one an agent
    /// screen shows now (that screen says it).
    var shown: TileAgentNoteStore.Shown? { store.shown(except: onAgentScreens) }

    /// The coding agent's name, as the catalog says it.
    func name(_ provider: String) -> String {
        TileAgentNote.name(provider: provider, catalog: workspace?.codingAgentNames ?? [:])
    }

    // MARK: The strips

    /// A strip shows this tile: the listing is read when the note knows a
    /// session here or the session list has an agent on the tile.
    func attach(_ viewer: UUID, visible: Bool) {
        viewers[viewer] = visible
        if !store.isEmpty || (workspace?.tileSessions[tile]?.agents ?? 0) > 0 { refresh() }
        afterChange()
    }

    /// A strip went off screen or came back (its panel, the app's phase).
    func setVisible(_ viewer: UUID, _ visible: Bool) {
        guard let was = viewers[viewer], was != visible else { return }
        viewers[viewer] = visible
        if visible, !store.isEmpty { refresh() } // what was said while it was away
        afterChange()
    }

    /// The workspace's session list says `count` agent sessions run on the
    /// tile: a note that knows none yet lists them (the list loaded after
    /// the strip appeared).
    func agentsListed(_ count: Int) {
        if count > 0, store.isEmpty { refresh() }
    }

    func detach(_ viewer: UUID) {
        viewers[viewer] = nil
        guard viewers.isEmpty else { return }
        poll?.cancel(); poll = nil
        expiry?.cancel(); expiry = nil
    }

    /// × on the strip: hidden in the session's current state.
    func dismiss(_ id: String) {
        store.dismiss(id)
        poll?.cancel(); poll = nil // its line isn't shown: not asked for (another's may be)
        afterChange()
    }

    /// The strip's button opened the session.
    func opened(_ id: String) {
        store.opened(id, now: Date())
        afterChange()
    }

    // MARK: The listing and the events

    /// A `term` event of this tile: a status patches its session in place
    /// (and asks for its last line); any other op lists again.
    func handle(_ t: TermEvent) {
        guard attached, t.isOn(tile) else { return }
        guard t.op == .status else { refresh(); return }
        let s = TileAgentNote.Summary(status: t.status, pending: t.pending, questions: t.questions, needsSignin: t.needsSignin, turn: t.turn)
        if store.status(t.id, s, at: Date()) { refresh() }
        afterChange()
    }

    /// The listing again — one at a time; asked while one is out, it runs
    /// once more after it (that one may predate what was asked about).
    func refresh() {
        guard attached else { return }
        if asking != nil { again = true; return }
        let asked = Date()
        let path = TileAgentNote.listPath(tile: tile)
        asking = Task { [weak self] in
            let r = try? await self?.workspace?.auth.call(APIRequest("GET", path))
            guard let self else { return }
            if let body = r?.body, let rows = TileAgentNote.decode(body) {
                self.store.apply(listing: rows, asked: asked, now: Date())
                if !self.store.isEmpty { self.workspace?.askCodingAgentNames() }
            }
            self.asking = nil
            if self.again {
                self.again = false
                self.refresh()
                return
            }
            self.afterChange()
        }
    }

    private func afterChange() {
        let shownThere = onAgentScreens
        if !shownThere.isEmpty { store.seen(shownThere, now: Date()) }
        armExpiry()
        schedulePoll()
    }

    /// The sessions an agent screen of this workspace shows now (a window
    /// in front: iPad's side by side).
    private var onAgentScreens: Set<String> {
        guard let id = workspace?.id else { return [] }
        return Set(store.sessions.map(\.id).filter { AppModel.shared.isShowingAgent(workspace: id, session: $0) })
    }

    /// The last line, at most every ``TileAgentNote/pollEvery`` seconds,
    /// while a session works, the note shows it and a strip is on screen.
    private func schedulePoll() {
        guard poll == nil, asking == nil, onScreen, store.polls else { return }
        poll = Task { [weak self] in
            try? await Task.sleep(nanoseconds: UInt64(TileAgentNote.pollEvery * 1e9))
            guard let self, !Task.isCancelled else { return }
            self.poll = nil
            if self.onScreen, self.store.polls { self.refresh() }
        }
    }

    /// One timer: the next "finished" to leave.
    private func armExpiry() {
        expiry?.cancel(); expiry = nil
        guard attached, let next = store.nextExpiry else { return }
        expiry = Task { [weak self] in
            let wait = max(0, next.timeIntervalSinceNow) + 0.05
            try? await Task.sleep(nanoseconds: UInt64(wait * 1e9))
            guard let self, !Task.isCancelled else { return }
            self.expiry = nil
            self.store.expire(now: Date())
            self.afterChange()
        }
    }
}
