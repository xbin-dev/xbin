import SwiftUI
import XbinCore
import XbinRenderer

/// A native tile loading (D348): what the device kept of its view, drawn at
/// once as a still picture (taking no taps until the runtime is live), else the spinner; and
/// once nothing new has shown for ``NativeTileLifecycle/stuckAfter`` (12 s
/// over a kept copy) the stuck bar — why, and the web page for this visit
/// if the person wants it. Nothing opens by itself. SEAM (the control kit:
/// `native.ready()`): a tile that says when it is ready keeps the kept
/// copy until then, and the change is diffed in place.
struct NativeLoadingView: View {
    let workspace: WorkspaceModel
    let runtime: NativeTileRuntime
    let kept: WidgetStore.Snapshot?
    /// The web page for this visit (the person's tap).
    let openWeb: () -> Void

    var body: some View {
        TimelineView(.periodic(from: .now, by: 1)) { ctx in
            let lc = runtime.lifecycle
            ZStack(alignment: .bottom) {
                KeptScreen(snapshot: kept)
                if lc.isStuck(at: ctx.date, keptShown: kept != nil) {
                    StuckBar(reason: NativeStuckReason.pick(online: NetworkWatch.shared.online, documentLoaded: lc.documentLoaded,
                                                            waited: lc.waited(at: ctx.date), download: runtime.codeProgress,
                                                            build: workspace.building[runtime.tile.path]),
                             openWeb: openWeb)
                        .transition(.opacity)
                }
            }
        }
    }
}

/// A tile's view as the device kept it (inert), with the note that says
/// so; the spinner when nothing was kept.
struct KeptScreen: View {
    let snapshot: WidgetStore.Snapshot?

    var body: some View {
        if let snapshot {
            KeptTree(snapshot: snapshot)
                .overlay(alignment: .top) { KeptCopyNote(at: snapshot.at).padding(.top, 6) }
        } else {
            ProgressView().controlSize(.large).frame(maxWidth: .infinity, maxHeight: .infinity)
        }
    }
}

private struct KeptTree: View {
    @State private var model: XbinTreeModel

    init(snapshot: WidgetStore.Snapshot) {
        let store = TreeStore()
        store.apply(.mount(version: snapshot.version, root: snapshot.root))
        _model = State(initialValue: XbinTreeModel(store: store))
    }

    var body: some View {
        // a still picture (D348): what was in front, no stack, column or sheet of its own — a kept split's or nav's own
        // stack pushed its kept screen onto the panel's, where it outlived the copy without the panel's bar items
        XbinTreeView(model: model, options: XbinRenderOptions(still: true))
            .allowsHitTesting(false)
            .opacity(0.85)
            // nothing in it acts yet: VoiceOver (and the UI tests) meet the live view's controls, the note says what this is
            .accessibilityHidden(true)
    }
}
