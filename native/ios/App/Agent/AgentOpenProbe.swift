#if DEBUG
import Observation
import XbinAgent

/// How long a conversation took to open, for the UI tests that report it
/// (none holds it to a number): ms from its screen to its last row drawn.
/// A Debug build's readout on `agent-window`; a Release build has none.
@MainActor
@Observable
final class AgentOpenProbe {
    @ObservationIgnored private let born = ContinuousClock.now
    private(set) var ms = -1

    func drew(_ row: AgentRow, in rows: AgentRows) {
        guard ms < 0, rows.shown.last === row else { return }
        let d = ContinuousClock.now - born
        ms = Int(d.components.seconds * 1000 + d.components.attoseconds / 1_000_000_000_000_000)
    }
}
#endif
