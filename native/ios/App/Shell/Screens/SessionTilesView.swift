import SwiftUI
import XbinAgent
import XbinCore
import XbinRenderer
import XbinTerm

// The tiles of a session that has several, on its own screen: their icons at
// its head, the list behind them, and the name of a tile where something in
// the session is about one of them.

private struct SessionTilesKey: EnvironmentKey {
    static let defaultValue = SessionTiles("")
}

extension EnvironmentValues {
    /// The tiles of the session on this screen.
    var sessionTiles: SessionTiles {
        get { self[SessionTilesKey.self] }
        set { self[SessionTilesKey.self] = newValue }
    }
}

/// Which of the session's tiles something is about, or how many: nothing
/// where it has one, or it isn't known.
struct TileTag: View {
    let tiles: [String]
    @Environment(\.sessionTiles) private var on

    init(tile: String) { tiles = tile.isEmpty ? [] : [tile] }
    init(tiles: [String]) { self.tiles = tiles }

    var body: some View {
        if on.several, let one = tiles.first {
            Text(verbatim: tiles.count == 1 ? on.label(of: one) : SessionTiles.countWords(tiles.count)).font(.caption2.weight(.semibold)).foregroundStyle(XbinColor.muted)
                .lineLimit(1).truncationMode(.middle)
                .padding(.horizontal, 5).padding(.vertical, 1)
                .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1))
                .accessibilityLabel(Text(verbatim: tiles.count == 1 ? one : tiles.joined(separator: ", ")))
                .accessibilityIdentifier("tile-tag:\(tiles.joined(separator: ","))")
        }
    }
}

/// The session's tiles as its head shows them: the first three's icons and
/// how many more; the list on a press.
struct SessionTilesButton: View {
    let workspace: WorkspaceModel
    let on: SessionTiles
    let open: @MainActor () -> Void
    static let icons = 3

    var body: some View {
        Button(action: open) {
            HStack(spacing: 3) {
                ForEach(on.all.prefix(on.count == Self.icons + 1 ? on.count : Self.icons), id: \.self) { t in
                    TilePlate(workspace: workspace, path: t, points: 16, relativeTo: .caption, place: "session") { LiveSquare(on: true) }
                }
                if on.count > Self.icons + 1 {
                    Text(verbatim: "+\(on.count - Self.icons)").font(.caption.monospacedDigit().weight(.semibold)).foregroundStyle(XbinColor.text)
                        .padding(.leading, 2)
                }
                Image(systemName: "chevron.down").font(.caption2).foregroundStyle(XbinColor.muted).padding(.leading, 2)
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: on.countWords))
        .accessibilityAddTraits(.isButton)
        .accessibilityIdentifier("session-tiles")
    }
}

/// A session's tiles: what it changed in each, where each stands, a press
/// opens it; and Add tiles.
struct SessionTilesSheet: View {
    let workspace: WorkspaceModel
    let on: SessionTiles
    /// What it changed in each (nil: a terminal, which nobody counts).
    var tally: TileTally?
    /// It is at work now.
    var working = false
    /// Its Add tiles (nil: a past session's list).
    var add: (@MainActor () -> Void)?
    let go: @MainActor (String) -> Void
    /// Where each stands, read and followed while the list is open.
    @State private var model: SessionTilesModel?
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            List {
                Section {
                    ForEach(on.all, id: \.self) { t in row(t) }
                    if let add {
                        Button { dismiss(); add() } label: { Label("Add tiles", systemImage: "plus").foregroundStyle(XbinColor.accentText) }
                            .compactRow()
                            .accessibilityIdentifier("session-tiles-add")
                    }
                }
            }
            .environment(\.defaultMinListRowHeight, 40)
            .concreteBackground()
            .navigationTitle(Text(verbatim: on.countWords))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar { ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() }.accessibilityIdentifier("session-tiles-done") } }
        }
        .presentationDetents([.medium, .large])
        .task {
            let m = SessionTilesModel(workspace: workspace, on: on)
            model = m
            await m.follow()
        }
    }

    private func row(_ tile: String) -> some View {
        let w = workspace, name = w.tile(tile)?.title ?? TileInfo.humanize(tile)
        let standing = model?.standing(tile, working: working), l = tally?.of(tile)
        return Button { dismiss(); go(tile) } label: {
            HStack(spacing: 10) {
                TilePlate(workspace: w, path: tile, points: 22, place: "session-list") { LiveSquare(on: true) }.frame(minWidth: 22)
                VStack(alignment: .leading, spacing: 1) {
                    Text(verbatim: name).foregroundStyle(XbinColor.text).lineLimit(1)
                    Text(verbatim: tile).font(.caption.monospaced()).foregroundStyle(XbinColor.muted).lineLimit(1).truncationMode(.head)
                    if case .failed(let why) = standing, !why.isEmpty {
                        Text(verbatim: why).font(.caption.monospaced()).foregroundStyle(XbinColor.danger).lineLimit(2)
                    }
                }
                Spacer(minLength: 4)
                VStack(alignment: .trailing, spacing: 1) {
                    if let standing {
                        HStack(spacing: 5) {
                            if standing == .building { WorkingMark(size: 7) }
                            Text(verbatim: standing.word).font(.caption.weight(.semibold)).foregroundStyle(tone(standing)).multilineTextAlignment(.trailing)
                        }
                    }
                    if let l, !l.isEmpty { ReviewCounts(added: l.added, removed: l.removed) }
                }
            }
            .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .compactRow()
        .accessibilityElement(children: .ignore)
        .accessibilityLabel(Text(verbatim: [name, tile, standing?.word ?? "", Self.lines(l)].filter { !$0.isEmpty }.joined(separator: ", ")))
        .accessibilityAddTraits(.isButton)
        .accessibilityHint(Text("Opens the tile"))
        .accessibilityIdentifier("session-tile:\(tile)")
    }

    static func lines(_ l: TileTally.Lines?) -> String {
        guard let l, !l.isEmpty else { return "" }
        return "\(l.added) \(l.added == 1 ? "line" : "lines") added, \(l.removed) removed"
    }

    private func tone(_ s: TileStanding) -> Color {
        switch s {
        case .failed: return XbinColor.danger
        case .building: return XbinColor.text
        case .live: return XbinColor.ok
        case .shared, .waiting, .paused: return XbinColor.muted
        }
    }
}
