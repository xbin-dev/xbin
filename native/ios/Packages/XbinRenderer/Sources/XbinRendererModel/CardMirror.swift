import Foundation
import Observation
import XbinCore

/// What a card of the app's mobile screens draws (D350; docs/native.md §Paint
/// from the kept copy): ONE tree, kept for the card's life — first the card
/// its tile drew last (a **kept copy**, from the device), then its live
/// runtime's, **adopted by key** (``TreeStore/adopt(_:version:)``) — so a
/// kept card whose runtime comes up changes only where its data did: what
/// didn't change keeps its node objects, hence its views, and an unchanged
/// card changes nothing on screen. Never a swap of the whole view (the
/// owner's "only fully refresh the tiles when there is a legit change").
///
/// A tile seen to say `ready()` keeps its kept copy until this runtime says
/// it too; any other is adopted at its first tree. While live, the
/// person's acts on the card go to the runtime as the widget's events —
/// with the runtime's own tree sequence, and a controlled value noted in
/// the runtime's store as well (it is what the next adopt diffs against) —
/// and the renderer runs the tile's handlers (``live``); while not live,
/// every act is the node's action, which the app runs.
@MainActor
@Observable
public final class XbinCardMirror {
    /// The shown tree's store: the one the card's ``model`` draws.
    @ObservationIgnored public let store: TreeStore
    /// The model the card's view draws, for the card's whole life.
    public let model: XbinTreeModel
    /// The shown tree is the live runtime's.
    public private(set) var live = false
    /// When the kept copy shown was drawn (nil: none, or live).
    public private(set) var keptAt: Date?
    /// How many times the shown tree was mounted whole rather than adopted
    /// by key: once for the first tree, then only when the root itself
    /// changed (a test's measure of "no flash").
    public private(set) var mounts = 0

    @ObservationIgnored private var widget: TreeStore?
    @ObservationIgnored private var main: TreeStore?
    @ObservationIgnored private var toRuntime: (@MainActor (RuntimeCall) -> Void)?
    @ObservationIgnored private var holdsForReady = false
    @ObservationIgnored private var watches: [TreeStoreObservation] = []

    public init() {
        let s = TreeStore()
        store = s
        model = XbinTreeModel(store: s)
        model.send = { [weak self] c in self?.forward(c) }
    }

    /// Whether a tree is shown (a kept copy or the runtime's).
    public var hasTree: Bool { model.root != nil }

    /// Shows a kept copy — `root`, drawn at `at` — while nothing live is
    /// shown; adopted by key over what is shown (a copy of another size,
    /// or a newer one, changes only where it differs).
    public func showKept(_ root: Node, version: Int, at: Date) {
        guard !live else { return }
        if keptAt == at && store.isMounted { return }
        adopt(root, version: version)
        keptAt = at
    }

    /// Follows a runtime's card: its `widget` store (and its `main` one,
    /// for `ready` and resets); acts while live go through `send`. nil
    /// stores: no runtime — what is shown stays, no longer live (a kept
    /// copy then: ``showKept(_:version:at:)`` dates it). `holdsForReady`:
    /// the tile says `ready()`, so its kept copy stays until the runtime
    /// does.
    public func follow(widget w: TreeStore?, main m: TreeStore?, holdsForReady hold: Bool,
                       send: (@MainActor (RuntimeCall) -> Void)? = nil) {
        holdsForReady = hold
        if let w, w === widget {
            take()
            return
        }
        watches = []
        widget = w
        main = m
        toRuntime = send
        if live { live = false }
        guard let w, let m else { return }
        watches = [w.observe { [weak self] e in MainActor.assumeIsolated { self?.changed(e) } },
                   m.observe { [weak self] e in MainActor.assumeIsolated { self?.changed(e) } }]
        take()
    }

    /// No more waiting for `ready()` (the tile drew its card and didn't
    /// say it in time): its tree is adopted now.
    public func stopHolding() {
        guard holdsForReady else { return }
        holdsForReady = false
        take()
    }

    /// Still showing the kept copy while the runtime has drawn the card
    /// (waiting for its `ready()`).
    public var holding: Bool { !live && store.isMounted && widget?.tree.root != nil }

    private func changed(_ e: TreeStoreEvent) {
        switch e {
        case .reset:
            // the runtime starts over (a reload, a crash): what is shown stays until its next tree
            if live { live = false }
        case .tree, .ready:
            take()
        default:
            break
        }
    }

    /// Adopts the runtime's tree when it may be shown.
    private func take() {
        guard let w = widget, let root = w.tree.root, w.failure == nil else { return }
        if !live, store.isMounted, holdsForReady, main?.isReady != true { return }
        adopt(root, version: w.version ?? 1)
        if !live { live = true }
        if keptAt != nil { keptAt = nil }
    }

    private func adopt(_ root: Node, version: Int) {
        if case .tree(_, let d)? = store.adopt(root, version: version), d.remounted { mounts += 1 }
    }

    /// A call of the shown model, for the runtime: a node's event becomes
    /// the widget's event (the runtime's tree sequence, its controlled
    /// value noted there too); anything else goes as it is. Nothing while
    /// not live (a kept copy's acts are its actions, run by the app).
    private func forward(_ c: RuntimeCall) {
        guard live, let w = widget, let send = toRuntime else { return }
        guard case .event(let key, let type, let payload, _, _) = c else {
            send(c)
            return
        }
        if let t = store.tree[key]?.type, let r = XbinVocabulary.report(t, type), let v = r.value(in: payload) {
            w.noteReported(key, r.prop, v)
        }
        send(w.event(key, type, payload: payload))
    }
}
