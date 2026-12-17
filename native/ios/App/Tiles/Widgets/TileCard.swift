import SwiftUI
import XbinCore
import XbinRenderer

/// One tile on a mobile screen (D125, D348, D350): the app's title bar (the
/// tile's name and marks; a tap opens the tile) over the card's body — the
/// tile's own card when it draws one (its widget tree, drawn by the control
/// kit in the card's box), else the default body (its status line; a tap
/// anywhere opens the tile).
///
/// A tile whose card is its own code's (a native tile, or a card alone:
/// ``WorkspaceModel/cardRuns(_:)``) runs its runtime while the card is on
/// screen (``NativeRuntimePool``: a few at most, least recently used first
/// out). The card draws ONE tree for its whole life (``XbinCardMirror``):
/// the card the tile drew last (``WidgetCache``), at once, then the live
/// runtime's adopted by key — so it changes only where the data did, never
/// swapped whole; a tile that says `ready()` keeps its kept copy until its
/// runtime says it. While the kept copy is being revalidated the title bar
/// carries the one working mark; a kept copy nothing revalidates (the pool's
/// room is taken, the workspace can't be reached) says "kept". A kept kit
/// card still acts: its actions are the app's to run (CardActionRunner — a
/// call to the tile's own API with its frame token); a classic widget's
/// controls need the runtime, so its kept copy takes no taps. A card that
/// needs a newer app keeps its copy and says so. Only the bar navigates.
struct TileCard: View {
    let tile: TileInfo
    /// The card's box (`xbin.native.card`): its span, rows, the screen's
    /// columns, the content's size, the reader's text scale and the box it
    /// grows to (XbinCardGrid).
    let box: NativeCardBox
    let workspace: WorkspaceModel
    /// Opens the tile at a route (`""`: its root) — the bar, the default
    /// body, a card's `open` action (an inner screen; a card alone's web page
    /// at that fragment).
    let open: (String) -> Void
    /// Opens the tile's web page at a sub-path and fragment (a card's `web` action).
    var web: (_ sub: String, _ fragment: String?) -> Void = { _, _ in }
    /// An `auto` card's content as drawn, in points: its grid sizes the card to it (D350).
    var measured: (CGFloat) -> Void = { _ in }

    /// On screen as far as the pool knows (appeared and scrolled into view).
    @State private var shown = false
    /// What the body draws, kept for the card's life.
    @State private var mirror = XbinCardMirror()

    /// The widget size class an app before cards tells a tile (span ≤ 2: small).
    private var size: CardSize { box.span <= 2 ? .small : .wide }

    var body: some View {
        let runs = workspace.cardRuns(tile)
        let live = runtime(runs: runs)
        let cache = NativeRuntimePool.shared.widgets(workspace)
        let kept = runs ? cache.snapshot(tile.path, size: size) : nil
        // (a tile seen to draw no card is no longer waited for)
        let refreshing = Self.refreshing(runs: runs, live: live, mirror: mirror) && (mirror.hasTree || cache.shouldProbe(tile.path))
        VStack(spacing: 0) {
            CardTitleBar(workspace: workspace, tile: tile, keptAt: refreshing || !runs ? nil : mirror.keptAt,
                         live: live?.liveMark.flatMap(LiveMark.init(rawValue:)), refreshing: refreshing) { open("") }
            content(runs: runs, live: live, waiting: refreshing)
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
                .clipped()
        }
        .background { MirrorProbe(path: tile.path, mirror: mirror) }
        .onAppear { setShown(runs) }
        .onDisappear { setShown(false) }
        .onScrollVisibilityChange(threshold: 0.2) { setShown($0 && runs) }
        // the runtime that came or went, a newer kept copy: the mirror follows (adopting by key)
        .task(id: Follow(runtime: live.map(ObjectIdentifier.init), failed: live?.widgetModel.failure != nil, kept: kept?.at)) {
            follow(live, kept: kept)
        }
        // a tile that said ready() before but draws its card and doesn't say it now: shown anyway after a while
        .task(id: live.map(ObjectIdentifier.init)) {
            guard let rt = live else { return }
            var drawn: ContinuousClock.Instant?
            while !Task.isCancelled, !mirror.live, !rt.stopped {
                if !mirror.holding { drawn = nil } else if drawn == nil { drawn = .now }
                if let d = drawn, ContinuousClock.now - d >= Self.readyWait, !rt.store.isReady {
                    cache.forgetReady(tile.path)
                    mirror.stopHolding()
                    return
                }
                try? await Task.sleep(for: .milliseconds(500))
            }
        }
        // Paused (a partition mode switch waiting for a manager, D181): the
        // default body, and the card's runtime goes; it comes back when the
        // card next scrolls into view.
        .onChange(of: runs) { _, now in if !now { setShown(false) } }
        // a new box — the person resized the card, or the reader's text size changed it (D350): the runtime is told
        .onChange(of: box) { if shown { NativeRuntimePool.shared.resize(workspace, tile.path, size: size, box: box) } }
    }

    /// How long a kept card waits for its runtime's `ready()` once that has
    /// drawn the card.
    static let readyWait: Duration = .seconds(20)

    private struct Follow: Equatable {
        let runtime: ObjectIdentifier?
        let failed: Bool
        let kept: Date?
    }

    /// The live runtime of the tile, if any (never under Debug's -XbinCardsKept).
    private func runtime(runs: Bool) -> NativeTileRuntime? {
        guard runs, !CardActionRunner.keptOnly else { return nil }
        return NativeRuntimePool.shared.runtime(workspace, tile.path)
    }

    /// A kept copy (or nothing yet) is on the card while its runtime comes
    /// up behind it: the one working mark on the bar, nothing else moves.
    static func refreshing(runs: Bool, live: NativeTileRuntime?, mirror: XbinCardMirror) -> Bool {
        guard runs, let rt = live, !rt.stopped, rt.widgetModel.failure == nil, rt.lifecycle.unreachable == nil else { return false }
        return !mirror.live
    }

    /// The mirror follows `rt` (nil, or one whose card failed: none) and
    /// shows `kept` while nothing live is shown.
    private func follow(_ rt: NativeTileRuntime?, kept: WidgetStore.Snapshot?) {
        let holds = NativeRuntimePool.shared.widgets(workspace).usesReady(tile.path)
        if let rt, rt.widgetModel.failure == nil {
            mirror.follow(widget: rt.store.widget, main: rt.store, holdsForReady: holds) { [weak rt] c in rt?.call(c) }
        } else {
            mirror.follow(widget: nil, main: nil, holdsForReady: holds)
        }
        if let kept { mirror.showKept(kept.root, version: kept.version, at: kept.at) }
    }

    /// `waiting`: its runtime is coming up (``refreshing(runs:live:mirror:)``).
    @ViewBuilder private func content(runs: Bool, live: NativeTileRuntime?, waiting: Bool) -> some View {
        let failure = live?.widgetModel.failure
        if runs, mirror.hasTree, failure.map(Self.needsNewerApp) ?? true {
            // the tile's card: kept, then live, in one view; one that needs a newer app keeps its copy and says so
            cardTree
                .overlay(alignment: .bottom) { if failure != nil { XbinCardUpdateNotice() } }
                .overlay { if mirror.live, let s = live?.widgetCardState { XbinCardStateView(state: s) } }
        } else if runs, failure == nil, let rt = live, rt.widgetCardState != nil || waiting {
            // its runtime comes up with nothing kept: its card state (`empty` over an empty tree, D350), else grey shapes
            // (an `auto` card keeps the height it had, its bound the first time: the tree measures it)
            XbinCardStateView(state: rt.widgetCardState ?? NativeCardState(.loading))
        } else {
            // no card of its own, or its card's render failed (the runtime is asked for its last good tree)
            DefaultCardBody(workspace: workspace, tile: tile, opensNative: workspace.surfaceKind(for: tile) == .native)
                .modifier(AutoHeight(on: box.rows == .auto, report: measured))
                .contentShape(Rectangle())
                .onTapGesture { open("") }
                .accessibilityAddTraits(.isButton)
                .accessibilityAction(named: Text("Open")) { open("") }
        }
    }

    /// The card's tree in its box: taps on its controls only while live, or
    /// when a kept copy's nodes carry actions (a classic widget's controls
    /// need the runtime); an `auto` card reports its content's height.
    private var cardTree: some View {
        let acts = mirror.live || (mirror.store.tree.root?.hasActions ?? false)
        return XbinTreeView(model: mirror.model, services: cardServices, options: XbinRenderOptions(card: box, live: mirror.live))
            .modifier(AutoHeight(on: box.rows == .auto, report: measured))
            .xbinCardInset()
            .allowsHitTesting(acts)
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

    /// The card's services (D350): its actions run by the app; its images
    /// fetched with the tile's frame token; a refresh reaches the live
    /// runtime, or starts it for a kept copy. The tree's view keeps the first
    /// it is given, so each looks up what runs when it is called.
    private var cardServices: XbinServices {
        let ws = workspace, info = tile
        let runner = CardActionRunner(workspace: ws, tile: info.path, open: open, refresh: {
            NativeRuntimePool.shared.refreshCard(ws, info)
        }, web: web)
        let imageData: @MainActor (String) async throws -> Data = { src in try await runner.tileData(src) }
        var s = XbinServices(imageData: imageData)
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

/// An `auto` card's body (D350): drawn at its content's own height (clipped
/// at the card's bound) and that height reported — the grid sizes the card
/// to it, so it carries no blank band. Any other card fills its box.
struct AutoHeight: ViewModifier {
    let on: Bool
    let report: (CGFloat) -> Void

    func body(content: Content) -> some View {
        if on {
            content
                .fixedSize(horizontal: false, vertical: true)
                .onGeometryChange(for: CGFloat.self) { $0.size.height } action: { report($0) }
                .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
        } else {
            content
        }
    }
}

/// Debug builds under the UI tests (`-XbinUITesting`): the card's mirror as
/// an element of its own — `card-mirror:<path>`, its value "<mounts>
/// <live|kept|none>" — so a test can tell a kept card adopted its live tree
/// by key (one mount) from one swapped whole (a second).
private struct MirrorProbe: View {
    let path: String
    let mirror: XbinCardMirror

    var body: some View {
        #if DEBUG
        if UserDefaults.standard.bool(forKey: "XbinUITesting") {
            Color.clear.frame(width: 1, height: 1)
                .accessibilityElement()
                .accessibilityLabel(Text(verbatim: "card mirror"))
                .accessibilityValue(Text(verbatim: "\(mirror.mounts) \(mirror.live ? "live" : mirror.hasTree ? "kept" : "none")"))
                .accessibilityIdentifier("card-mirror:\(path)")
        }
        #endif
    }
}
