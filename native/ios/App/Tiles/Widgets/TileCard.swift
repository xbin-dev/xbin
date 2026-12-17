import SwiftUI
import XbinCore
import XbinRenderer

/// One tile on a mobile screen (D125, D348, D350): the app's title bar (the
/// tile's name and marks; a tap opens the tile) over the card's body — the
/// tile's own card when it draws one (its widget tree, drawn by the control
/// kit in the card's box), else the default body (its status line; a tap
/// anywhere opens the tile).
///
/// A native tile's card runs the tile's runtime while it is on screen
/// (``NativeRuntimePool``: a few at most, least recently used first out)
/// and draws its card live; otherwise — the pool's room is taken, the
/// runtime is still starting, the app just launched, the workspace can't be
/// reached — the card it drew last (``WidgetCache``), which the bar marks
/// "kept". A kept kit card still acts: its actions are the app's to run
/// (CardActionRunner — a call to the tile's own API with its frame token);
/// a classic widget's controls need the runtime, so its kept copy takes no
/// taps. A tile that draws no card of its own, or whose card just failed to
/// render, gets the default body; a card that needs a newer app keeps its
/// copy and says so. Only the bar navigates.
struct TileCard: View {
    let tile: TileInfo
    /// The card's box (`xbin.native.card`): its span, rows, the screen's
    /// columns and the content's size in points (XbinCardGrid).
    let box: NativeCardBox
    let workspace: WorkspaceModel
    /// Opens the tile at a route (`""`: its root) — the bar, the default
    /// body, a card's `open` action (an inner screen).
    let open: (String) -> Void
    /// Opens the tile's web page at a sub-path and fragment (a card's `web` action).
    var web: (_ sub: String, _ fragment: String?) -> Void = { _, _ in }

    /// On screen as far as the pool knows (appeared and scrolled into view).
    @State private var shown = false

    /// The widget size class an app before cards tells a tile (span ≤ 2: small).
    private var size: CardSize { box.span <= 2 ? .small : .wide }

    var body: some View {
        let native = workspace.surfaceKind(for: tile) == .native
        let live = runtime(native: native)
        VStack(spacing: 0) {
            CardTitleBar(workspace: workspace, tile: tile, keptAt: keptAt(native: native, live: live),
                         live: live?.liveMark.flatMap(LiveMark.init(rawValue:))) { open("") }
            content(native: native, live: live)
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
        .onChange(of: box) { if shown { NativeRuntimePool.shared.resize(workspace, tile.path, size: size, box: box) } }
    }

    /// The live runtime of the tile, if any (never under Debug's -XbinCardsKept).
    private func runtime(native: Bool) -> NativeTileRuntime? {
        guard native, !CardActionRunner.keptOnly else { return nil }
        return NativeRuntimePool.shared.runtime(workspace, tile.path)
    }

    @ViewBuilder private func content(native: Bool, live: NativeTileRuntime?) -> some View {
        let pool = NativeRuntimePool.shared
        let kept = native ? pool.widgets(workspace).snapshot(tile.path, size: size) : nil
        if let rt = live, let failure = rt.widgetModel.failure {
            // The card's render failed: one that needs a newer app keeps its
            // copy and says so (D350); anything else the default body while
            // the runtime is asked for its last good tree.
            if let kept, Self.needsNewerApp(failure) {
                CachedWidget(snapshot: kept, box: box, services: services(refresh: {}, base: XbinServices()))
                    .overlay(alignment: .bottom) { XbinCardUpdateNotice() }
            } else {
                defaultBody
            }
        } else if let rt = live, rt.widgetModel.root != nil || rt.widgetCardState != nil,
                  !Self.holdsKept(rt, kept: kept, tile: tile.path, in: workspace) {
            // (a card state over an empty tree too: `empty`, D350)
            XbinTreeView(model: rt.widgetModel,
                         services: services(refresh: { [weak rt] in rt?.call(.refresh("action")) }, base: rt.widgetServices),
                         options: XbinRenderOptions(card: box, live: true))
                .xbinCardInset()
                .overlay { if let s = rt.widgetCardState { XbinCardStateView(state: s) } }
                .id(ObjectIdentifier(rt))
        } else if let kept {
            // a kept copy (its bar says so): its actions still run; after a call that asks, the runtime starts
            let ws = workspace, info = tile, b = box
            CachedWidget(snapshot: kept, box: box, services: services(refresh: {
                NativeRuntimePool.shared.refresh(ws, info, size: b.span <= 2 ? .small : .wide, box: b)
            }, base: XbinServices()))
                .id(kept.at)
        } else {
            defaultBody
        }
    }

    /// A tile that says `ready()` (D350) keeps its kept copy on screen until
    /// this runtime says it too; any other gives way at its first mount.
    /// SEAM (the kit's `TreeStore.adopt`): the change could be diffed into
    /// the shown tree by key instead of swapping the view.
    static func holdsKept(_ rt: NativeTileRuntime, kept: WidgetStore.Snapshot?, tile: String, in ws: WorkspaceModel) -> Bool {
        kept != nil && !rt.widgetReady && NativeRuntimePool.shared.widgets(ws).usesReady(tile)
    }

    /// A card the app's renderer can't draw because it is older than the
    /// tile's (an unsupported primitive or tree version).
    static func needsNewerApp(_ f: TreeStoreFailure) -> Bool {
        switch f {
        case .runtime(let e): return e.kind == "unsupported"
        case .unsupportedVersion: return true
        default: return false
        }
    }

    /// When the kept copy the body shows was drawn (nil: the body is live,
    /// or the default one).
    private func keptAt(native: Bool, live: NativeTileRuntime?) -> Date? {
        guard native else { return nil }
        if let rt = live, rt.widgetModel.root != nil, rt.widgetModel.failure == nil,
           !Self.holdsKept(rt, kept: NativeRuntimePool.shared.widgets(workspace).snapshot(tile.path, size: size), tile: tile.path, in: workspace) {
            return nil
        }
        return NativeRuntimePool.shared.widgets(workspace).snapshot(tile.path, size: size)?.at
    }

    private var defaultBody: some View {
        DefaultCardBody(workspace: workspace, tile: tile)
            .contentShape(Rectangle())
            .onTapGesture { open("") }
            .accessibilityAddTraits(.isButton)
            .accessibilityAction(named: Text("Open")) { open("") }
    }

    /// The card's services with its actions run by the app (D350).
    private func services(refresh: @escaping @MainActor () -> Void, base: XbinServices) -> XbinServices {
        var s = base
        let runner = CardActionRunner(workspace: workspace, tile: tile.path, open: open, refresh: refresh, web: web)
        s.action = { req in await runner.run(req) }
        return s
    }

    private func setShown(_ on: Bool) {
        guard !CardActionRunner.keptOnly || !on else { return }
        guard on != shown else { return }
        shown = on
        if on {
            NativeRuntimePool.shared.show(workspace, tile, size: size, box: box)
        } else {
            NativeRuntimePool.shared.hide(workspace, tile.path)
        }
    }
}

/// The card a tile drew last, while its runtime isn't live: drawn as it
/// was. A kit card's kept copy takes taps — its actions run without the
/// runtime (D350); a classic widget's doesn't (its controls need it).
struct CachedWidget: View {
    @State private var model: XbinTreeModel
    private let box: NativeCardBox
    private let services: XbinServices
    private let acts: Bool

    init(snapshot: WidgetStore.Snapshot, box: NativeCardBox, services: XbinServices) {
        let store = TreeStore()
        store.apply(.mount(version: snapshot.version, root: snapshot.root))
        _model = State(initialValue: XbinTreeModel(store: store))
        self.box = box
        self.services = services
        acts = snapshot.root.hasActions
    }

    var body: some View {
        XbinTreeView(model: model, services: services, options: XbinRenderOptions(card: box, live: false))
            .xbinCardInset()
            .allowsHitTesting(acts)
    }
}
