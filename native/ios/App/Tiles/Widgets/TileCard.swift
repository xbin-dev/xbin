import SwiftUI
import XbinCore
import XbinRenderer

/// One tile on a phone screen (D125): the tile's native widget when it has
/// sent one, else the standard card, with the tile's sessions badged in
/// its corner (D128). The screen grid (App/Shell/Screens) draws every tile
/// through this.
///
/// A native tile's card runs the tile's runtime while it is on screen
/// (``NativeRuntimePool``: a few at most, least recently used first out)
/// and draws the widget live; otherwise — the pool's room is taken, the
/// runtime is still starting, the app just launched — the widget it drew
/// last (``WidgetCache``), which doesn't take taps. A tile that draws no
/// widget, or whose widget just failed to render, gets the standard card. The grid gives either one its frame, its
/// card background and its tap (open the tile); taps on the widget's
/// controls go to the tile instead (`target:"widget"` events).
struct TileCard: View {
    let tile: TileInfo
    let size: CardSize
    let workspace: WorkspaceModel
    /// Opens the tile at an inner screen (a card's `open` action, D350).
    var open: (String) -> Void = { _ in }

    /// On screen as far as the pool knows (appeared and scrolled into view).
    @State private var shown = false

    var body: some View {
        let native = workspace.surfaceKind(for: tile) == .native
        let pool = NativeRuntimePool.shared
        let live = native && !CardActionRunner.keptOnly ? pool.runtime(workspace, tile.path) : nil
        Group {
            if live?.widgetModel.failure != nil {
                // The widget's render failed (the runtime is asked for its
                // last good tree): the standard card meanwhile.
                StandardCard(tile: tile, size: size, workspace: workspace)
            } else if let rt = live, rt.widgetModel.root != nil {
                XbinTreeView(model: rt.widgetModel, services: services(refresh: { [weak rt] in rt?.call(.refresh("action")) }, base: rt.widgetServices),
                             options: XbinRenderOptions(compact: size))
                    .xbinWidgetInset()
                    .id(ObjectIdentifier(rt))
            } else if native, let snap = pool.widgets(workspace).snapshot(tile.path, size: size) {
                // a kept copy (D350): its actions still run; a classic widget's taps open the tile
                CachedWidget(snapshot: snap, services: services(refresh: {}, base: XbinServices()))
                    .xbinWidgetInset()
                    .id(snap.at)
            } else {
                StandardCard(tile: tile, size: size, workspace: workspace)
            }
        }
        // What runs on the tile (D128), in the card's corner — over the
        // widget, never inside its tree; it takes no taps (the card's do) —
        // after the partitioned marker (D181), the web sidebar's order.
        .overlay(alignment: .bottomTrailing) {
            let s = workspace.tileSessions[tile.path]
            if tile.isPartitioned || s?.isEmpty == false {
                HStack(spacing: 6) {
                    if tile.isPartitioned { PartitionMark(size: 9, label: tile.partition?.markTitle) }
                    if let s, !s.isEmpty { SessionsBadge(sessions: s) }
                }
                .padding(8).allowsHitTesting(false)
            }
        }
        .onAppear { setShown(native) }
        .onDisappear { setShown(false) }
        .onScrollVisibilityChange(threshold: 0.2) { setShown($0 && native) }
        // Paused (a partition mode switch waiting for a manager, D181): the
        // standard card, and the widget's runtime goes; it comes back when
        // the card next scrolls into view.
        .onChange(of: native) { _, now in if !now { setShown(false) } }
        .onChange(of: size) { if shown { pool.resize(workspace, tile.path, size: size) } }
    }

    /// The card's services with its actions run by the app (D350).
    private func services(refresh: @escaping @MainActor () -> Void, base: XbinServices) -> XbinServices {
        var s = base
        let runner = CardActionRunner(workspace: workspace, tile: tile.path, open: open, refresh: refresh)
        s.action = { req in await runner.run(req) }
        return s
    }

    private func setShown(_ on: Bool) {
        guard !CardActionRunner.keptOnly || !on else { return }
        guard on != shown else { return }
        shown = on
        if on {
            NativeRuntimePool.shared.show(workspace, tile, size: size)
        } else {
            NativeRuntimePool.shared.hide(workspace, tile.path)
        }
    }
}

/// The widget a tile drew last, while its runtime isn't live: drawn as it
/// was, without taps (the card's tap opens the tile).
private struct CachedWidget: View {
    @State private var model: XbinTreeModel
    private let size: CardSize
    private let services: XbinServices
    /// A kit card's kept copy takes taps (its actions run without the
    /// runtime, D350); a classic widget's doesn't (its controls need it).
    private let acts: Bool

    init(snapshot: WidgetStore.Snapshot, services: XbinServices) {
        let store = TreeStore()
        store.apply(.mount(version: snapshot.version, root: snapshot.root))
        _model = State(initialValue: XbinTreeModel(store: store))
        size = snapshot.size
        self.services = services
        acts = snapshot.root.hasActions
    }

    var body: some View {
        XbinTreeView(model: model, services: services, options: XbinRenderOptions(compact: size, live: false))
            .allowsHitTesting(acts)
    }
}
