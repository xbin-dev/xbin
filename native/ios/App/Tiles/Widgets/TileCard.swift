import SwiftUI
import XbinCore
import XbinRenderer

/// One tile on a mobile screen (D125, D348): the app's title bar (the
/// tile's name and marks; a tap opens the tile) over the card's body — the
/// tile's own card when it draws one (its widget tree), else the default
/// body (its status line; a tap anywhere opens the tile).
///
/// A native tile's card runs the tile's runtime while it is on screen
/// (``NativeRuntimePool``: a few at most, least recently used first out)
/// and draws its card live; otherwise — the pool's room is taken, the
/// runtime is still starting, the app just launched — the card it drew last
/// (``WidgetCache``), which says it is a kept copy and doesn't take taps
/// until the tile runs (the control kit makes kept cards act: its seam is
/// ``CachedWidget``). A tile that draws no card of its own, or whose card
/// just failed to render, gets the default body. Taps on the card's
/// controls go to the tile (`target:"widget"` events); only the bar
/// navigates.
struct TileCard: View {
    let tile: TileInfo
    /// The widget's size class (span ≤ 2: small): what an app before D348
    /// told a tile, and what `widget()` still reads.
    let size: CardSize
    let workspace: WorkspaceModel
    /// Opens the tile (the bar's tap; the default body's).
    let open: () -> Void

    /// On screen as far as the pool knows (appeared and scrolled into view).
    @State private var shown = false

    var body: some View {
        let native = workspace.surfaceKind(for: tile) == .native
        VStack(spacing: 0) {
            CardTitleBar(workspace: workspace, tile: tile, keptAt: keptAt(native: native), open: open)
            content(native: native)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .clipped()
        }
        .onAppear { setShown(native) }
        .onDisappear { setShown(false) }
        .onScrollVisibilityChange(threshold: 0.2) { setShown($0 && native) }
        // Paused (a partition mode switch waiting for a manager, D181): the
        // default body, and the card's runtime goes; it comes back when the
        // card next scrolls into view.
        .onChange(of: native) { _, now in if !now { setShown(false) } }
        .onChange(of: size) { if shown { NativeRuntimePool.shared.resize(workspace, tile.path, size: size) } }
    }

    @ViewBuilder private func content(native: Bool) -> some View {
        let pool = NativeRuntimePool.shared
        let live = native ? pool.runtime(workspace, tile.path) : nil
        if live?.widgetModel.failure != nil {
            // The card's render failed (the runtime is asked for its last
            // good tree): the default body meanwhile.
            defaultBody
        } else if let rt = live, rt.widgetModel.root != nil {
            XbinTreeView(model: rt.widgetModel, services: rt.widgetServices, options: XbinRenderOptions(compact: size))
                .padding(MobileGrid.inset)
                .id(ObjectIdentifier(rt))
        } else if native, let snap = pool.widgets(workspace).snapshot(tile.path, size: size) {
            // a kept copy: its bar says so (keptAt)
            CachedWidget(snapshot: snap)
                .padding(MobileGrid.inset)
                .id(snap.at)
        } else {
            defaultBody
        }
    }

    /// When the kept copy the body shows was drawn (nil: the body is live,
    /// or the default one).
    private func keptAt(native: Bool) -> Date? {
        guard native else { return nil }
        let pool = NativeRuntimePool.shared
        if let rt = pool.runtime(workspace, tile.path), rt.widgetModel.root != nil || rt.widgetModel.failure != nil { return nil }
        return pool.widgets(workspace).snapshot(tile.path, size: size)?.at
    }

    private var defaultBody: some View {
        DefaultCardBody(workspace: workspace, tile: tile)
            .contentShape(Rectangle())
            .onTapGesture(perform: open)
            .accessibilityAddTraits(.isButton)
            .accessibilityAction(named: Text("Open")) { open() }
    }

    private func setShown(_ on: Bool) {
        guard on != shown else { return }
        shown = on
        if on {
            NativeRuntimePool.shared.show(workspace, tile, size: size)
        } else {
            NativeRuntimePool.shared.hide(workspace, tile.path)
        }
    }
}

/// The card a tile drew last, while its runtime isn't live: drawn as it
/// was, without taps. SEAM (the control kit, nx/mobile-kit): declarative
/// actions the app runs without the runtime make such a card act — the
/// kit's renderer then takes services here and `allowsHitTesting` goes.
struct CachedWidget: View {
    @State private var model: XbinTreeModel
    private let size: CardSize

    init(snapshot: WidgetStore.Snapshot) {
        let store = TreeStore()
        store.apply(.mount(version: snapshot.version, root: snapshot.root))
        _model = State(initialValue: XbinTreeModel(store: store))
        size = snapshot.size
    }

    var body: some View {
        XbinTreeView(model: model, options: XbinRenderOptions(compact: size))
            .allowsHitTesting(false)
    }
}
