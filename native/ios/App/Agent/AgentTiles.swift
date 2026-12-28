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
// turn at work is waited for, or stopped once the person says so.

/// The words of Add tiles over a running session.
enum AddTilesWords {
    static func tiles(_ n: Int) -> String { n == 1 ? "1 tile" : "\(n) tiles" }
    static func pending(_ n: Int) -> String { "\(tiles(n)) added when this turn ends" }
    static let now = "Add now"
    static func confirm(_ n: Int) -> String { "Stop the turn and add \(tiles(n))?" }
    static let confirmBody = "What the turn already did stays; the rest of it is lost"
    static let confirmOk = "Stop and add"
}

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
    /// Tiles that wait for the turn's end, of the session they were chosen for.
    private(set) var pending: Pending?
    var askingNow = false
    private(set) var problem: String?
    /// What runs once the sheet in front has closed: one sheet leaves before the next comes.
    @ObservationIgnored var after: (@MainActor () -> Void)?

    func closed() {
        let then = after
        after = nil
        then?()
    }

    struct Pending: Equatable {
        let session: String
        let all: [String]
        let added: Int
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
        guard let s = screen, let id = s.sessionID, !p.added.isEmpty else { return }
        let next = Pending(session: id, all: p.tiles.all, added: p.added.count)
        Task {
            // others can change one of them: which home, asked once, before anything ends
            guard await home.settle(s.workspace, SessionTiles(s.cwd ?? "", next.all)), s.sessionID == id else { return }
            if s.state?.isBusy == true { pending = next } else { await go(next) }
        }
    }

    func cancelPending() { pending = nil }

    func now() {
        guard let p = pending else { return }
        pending = nil
        Task { await go(p) }
    }

    /// The feed moved: the turn ended — what waited goes; the session ended — it goes nowhere.
    func follow(busy: Bool, ended: Bool) {
        guard let p = pending else { return }
        if ended || p.session != screen?.sessionID {
            pending = nil
        } else if !busy {
            pending = nil
            Task { await go(p) }
        }
    }

    /// The screen went away: what waited goes with it.
    func leave() {
        pending = nil
        open = false
        adding = nil
        askingNow = false
        home.answer(nil)
    }

    private func go(_ p: Pending) async {
        guard let s = screen else { return }
        do { try await s.restart(RestartOptions(tiles: p.all)) } catch {
            problem = s.describe(error) // (it names the tile it is about)
            Haptics.failed()
        }
    }
}

/// Under the head: tiles that wait for the turn's end, a refusal.
struct AgentTilesLines: View {
    @Bindable var model: AgentTilesModel

    var body: some View {
        if model.pending != nil || model.problem != nil {
            VStack(alignment: .leading, spacing: 4) {
                if let p = model.pending {
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        WorkingMark()
                        Text(verbatim: AddTilesWords.pending(p.added)).font(.caption).foregroundStyle(XbinColor.text)
                            .accessibilityIdentifier("agent-tiles-pending")
                        Spacer(minLength: 4)
                        Button("Cancel") { model.cancelPending() }.font(.caption)
                        Button(AddTilesWords.now) { model.askingNow = true }.font(.caption.weight(.semibold))
                            .accessibilityIdentifier("agent-tiles-now")
                    }
                    .padding(.vertical, 2)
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
            .alert(AddTilesWords.confirm(model.pending?.added ?? 0), isPresented: $model.askingNow) {
                Button(AddTilesWords.confirmOk, role: .destructive) { model.now() }
                Button("Cancel", role: .cancel) {}
            } message: {
                Text(verbatim: AddTilesWords.confirmBody)
            }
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
            .environment(\.sessionTiles, model.on)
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
        guard let id = sessionID, !ended, historyID == nil else { return false }
        let row = workspace.sessions.first { $0.id == id }
        return (row?.parent ?? "").isEmpty && (row?.job ?? "").isEmpty
    }
}
