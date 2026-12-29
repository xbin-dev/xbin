import Observation
import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer
import XbinTerm

// An agent session's tiles on its screen (docs/protocol/agents.md §Sessions
// on several tiles): the list behind its head's icons, and Add tiles — the
// session opened again in place with its conversation and more tiles
// (`POST …/restart {tiles}`), by the road the sign-in line's switch takes: a
// turn at work is waited for, which xbind sees to, or stopped once the person
// says so (AgentGoesOn.swift).

@MainActor
@Observable
final class AgentTilesModel {
    @ObservationIgnored weak var screen: AgentScreenModel?
    /// The list is up.
    var open = false
    /// The picker is up, over the tiles it has.
    var adding: TilePickModel?
    let home = TilesHomeModel()
    /// What it changed in each tile, as its log tells it.
    private(set) var tally = TileTally()
    private(set) var problem: String?
    /// What runs once the sheet in front has closed: one sheet leaves before the next comes.
    @ObservationIgnored var after: (@MainActor () -> Void)?

    func closed() {
        let then = after
        after = nil
        then?()
    }

    func take(_ items: [TranscriptItem]) {
        guard screen?.on.several == true else { return }
        var t = tally
        t.take(items)
        if t != tally { tally = t }
    }

    /// Another session's log: nothing of the last one's, or — opened again
    /// with its conversation — what that one had changed.
    func reset(after: TileTally? = nil) { tally = after?.carried ?? TileTally() }

    func startAdding() {
        guard let s = screen, let cwd = s.cwd else { return }
        problem = nil
        adding = TilePickModel(workspace: s.workspace, first: cwd, has: s.on.others)
    }

    /// The picker's Add: now, or — while a turn runs — at its end.
    func add(_ p: TilePick) {
        guard let s = screen, !p.added.isEmpty else { return }
        let all = p.tiles.all
        // others can change one of them: which home, asked once, before anything ends
        attempt {
            guard await self.home.settle(s.workspace, SessionTiles(s.cwd ?? "", all), talk: !s.homeIsFresh) else { return }
            try await s.reopen(RestartOptions(tiles: all, homeAsk: true), wait: RestartWait(tiles: all))
        }
    }

    func cancelWait() { attempt { try await self.screen?.takeBackRestart() } }
    func now() { attempt { try await self.screen?.restartNow() } }

    /// The screen went away: what it asks goes with it.
    func leave() {
        open = false
        adding = nil
        home.answer(nil)
    }

    private func attempt(_ f: @escaping @MainActor () async throws -> Void) {
        problem = nil
        Task {
            do { try await f() } catch {
                problem = screen?.describe(error) // (it names the tile it is about)
                Haptics.failed()
            }
        }
    }
}

/// Under the head: tiles that wait for the turn's end (with a sign-in that
/// waits beside them), a refusal.
struct AgentTilesLines: View {
    let model: AgentTilesModel

    var body: some View {
        let w = model.screen?.waits, waits = w.map { !$0.tiles.isEmpty } ?? false
        if waits || model.problem != nil {
            VStack(alignment: .leading, spacing: 4) {
                if waits, let w {
                    AgentWaitLine(words: RestartWords(tiles: w.tiles.count, use: w.signin?.use ?? "", name: w.signin?.name ?? ""), id: "agent-tiles",
                                  cancel: { model.cancelWait() }, now: { model.now() })
                }
                if let p = model.problem {
                    Text(verbatim: p).font(.caption).foregroundStyle(XbinColor.danger).fixedSize(horizontal: false, vertical: true)
                        .textSelection(.enabled)
                        .accessibilityIdentifier("agent-tiles-problem")
                }
            }
            .padding(.horizontal, 10)
            .frame(maxWidth: .infinity, alignment: .leading)
            .background(XbinColor.surface)
        }
    }
}

/// The list, the picker and the home question over an agent's screen.
struct AgentTilesSheets: ViewModifier {
    let model: AgentScreenModel
    @Environment(WorkspaceNav.self) private var nav

    func body(content: Content) -> some View {
        @Bindable var tiles = model.tiles
        content
            .sheet(isPresented: $tiles.open, onDismiss: { tiles.closed() }) {
                SessionTilesSheet(workspace: model.workspace, on: model.on, tally: tiles.tally, working: model.state?.isBusy ?? false,
                                  add: model.canAddTiles ? { tiles.after = { tiles.startAdding() } } : nil) { t in
                    tiles.after = { model.workspace.open(.tile(t), in: nav) }
                }
            }
            .sheet(item: $tiles.adding, onDismiss: { tiles.closed() }) { p in AddTilesSheet(model: p) { tiles.after = { tiles.add(p.pick) } } }
            .sheet(isPresented: Binding(get: { tiles.home.asking }, set: { tiles.home.asking = $0 })) { TilesHomeSheet(model: tiles.home) }
    }
}

extension AgentScreenModel {
    /// The tiles the session is on.
    var on: SessionTiles { SessionTiles(cwd ?? "", several) }

    /// It can be opened again with more tiles: the person's own, running (a
    /// sub-agent has its parent's, a scheduled job's run its job's one).
    var canAddTiles: Bool {
        guard let id = sessionID, !ended, !between, historyID == nil else { return false }
        let row = workspace.sessions.first { $0.id == id }
        return (row?.parent ?? "").isEmpty && (row?.job ?? "").isEmpty
    }
}
