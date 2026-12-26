import Foundation
import Observation
import XbinCore

/// One node of the tree as the renderer shows it: an observable object per
/// key, so a SwiftUI view re-renders when *its* node changes and nothing
/// else. Children are the child node objects, in order.
///
/// ``props`` is what the app shows — the tile's props plus the values the
/// user reported for bound controlled props (a typed text, a flipped
/// toggle), exactly like the reference renderer's copy of the tree
/// (native/spec/tree.md §6). A value the user reported for a prop the tile
/// did *not* bind lives in ``ui`` (renderer-owned state). Read both through
/// ``value(_:)``.
///
/// What is observed changes first and is told of then (``Held``). The macro
/// tells first, and SwiftUI may draw in that very moment: as the first
/// keyboard of a session came up it did, drew what was there before, and had
/// nothing left to hear — a line the tile had changed stayed as it was until
/// the next change (one start in ten, 2026-12-26).
@MainActor
@Observable
public final class XbinNode: Identifiable {
    /// The node's key (`k`), unique in the tree and stable across renders.
    public let key: String
    /// The primitive (`t`).
    public private(set) var type: String {
        get { access(keyPath: \.type); return held.type }
        set { held.type = newValue; withMutation(keyPath: \.type) {} }
    }
    /// The props the app shows (see the type's doc).
    public private(set) var props: Props {
        get { access(keyPath: \.props); return held.props }
        set { held.props = newValue; withMutation(keyPath: \.props) {} }
    }
    /// The events the tile listens to (`e`).
    public private(set) var events: [String] {
        get { access(keyPath: \.events); return held.events }
        set { held.events = newValue; withMutation(keyPath: \.events) {} }
    }
    /// Child nodes, in order.
    public internal(set) var children: [XbinNode] {
        get { access(keyPath: \.children); return held.children }
        set { held.children = newValue; withMutation(keyPath: \.children) {} }
    }
    /// Renderer-owned values of controlled props the tile left unbound.
    public private(set) var ui: [String: JSONValue] {
        get { access(keyPath: \.ui); return held.ui }
        set { held.ui = newValue; withMutation(keyPath: \.ui) {} }
    }
    /// Counts the changes of a list's (a section's) children that are to be
    /// seen moving (``ListMotion``).
    public internal(set) var motion: Int {
        get { access(keyPath: \.motion); return held.motion }
        set { held.motion = newValue; withMutation(keyPath: \.motion) {} }
    }

    private struct Held {
        var type: String
        var props: Props
        var events: [String]
        var children: [XbinNode]
        var ui: [String: JSONValue] = [:]
        var motion = 0
    }
    @ObservationIgnored private var held: Held
    @ObservationIgnored var motionRule = ListMotion()

    /// What the app remembers of it whatever becomes of its view (D419).
    @ObservationIgnored public var memory = NodeMemory()

    /// The props as the runtime last sent them (the store's entry).
    @ObservationIgnored private var tileProps: [String: JSONValue]
    @ObservationIgnored var childKeys: [String]

    /// Identity is the object: a node removed and re-inserted under the
    /// same key (a type change) is a new view with fresh state.
    public nonisolated var id: ObjectIdentifier { ObjectIdentifier(self) }

    /// A detached node (previews and tests): not part of any tree.
    public init(key: String, type: String, props: [String: JSONValue] = [:], events: [String] = [],
                children: [XbinNode] = []) {
        self.key = key
        held = Held(type: type, props: Props(props), events: events, children: children)
        tileProps = props
        childKeys = children.map(\.key)
    }

    convenience init(entry: Tree.Entry) {
        self.init(key: entry.key, type: entry.type, props: entry.props, events: entry.events)
        childKeys = entry.children
    }

    /// Whether the tile listens to `event` here.
    public func listens(to event: String) -> Bool { events.contains(event) }

    /// Whether the tile binds `prop` (it is in the tile's props): a bound
    /// controlled prop is the tile's; an unbound one is the renderer's.
    public func binds(_ prop: String) -> Bool { props.raw[prop] != nil }

    /// A controlled prop's shown value: the tile's (as reported back) when
    /// bound, else the renderer's own, else nil.
    public func value(_ prop: String) -> JSONValue? { props.raw[prop] ?? ui[prop] }

    /// The children of type `type`.
    public func children(of type: String) -> [XbinNode] { children.filter { $0.type == type } }

    // MARK: - Updates

    /// Takes the store's entry after a patch. A prop takes the tile's value
    /// when the tile's value changed or the patch restated it
    /// (``TreeDelta/restated``); otherwise a value the user reported stays.
    func refresh(from e: Tree.Entry, restated: Set<String>) {
        var shown = props.raw
        var changed = false
        for name in Set(tileProps.keys).union(e.props.keys) {
            let new = e.props[name]
            guard new != tileProps[name] || restated.contains(name) else { continue }
            if shown[name] != new {
                shown[name] = new
                changed = true
            }
        }
        tileProps = e.props
        if changed { props = Props(shown) }
        if events != e.events { events = e.events }
        if type != e.type { type = e.type }
        childKeys = e.children
    }

    /// Shows a value the user reported for `prop`: in the props when the
    /// tile binds it, else as renderer state. Returns whether it was bound.
    @discardableResult
    func show(_ prop: String, _ value: JSONValue) -> Bool {
        if props.raw[prop] != nil {
            if props.raw[prop] != value {
                var p = props.raw
                p[prop] = value
                props = Props(p)
            }
            return true
        }
        if ui[prop] != value { ui[prop] = value }
        return false
    }
}

/// The observable tree a SwiftUI renderer draws: a ``TreeStore`` (fed by
/// the tile's runtime) turned into ``XbinNode`` objects, updated from each
/// ``TreeDelta`` in the order it prescribes — drop removed, build inserted,
/// refresh updated/restated, re-list changed children — and the app → tile
/// half: ``emit(_:_:_:)`` applies the user's change to the shown props and
/// sends the event through the app's `send`.
///
/// Feed runtime messages to the store as usual (`store.receive(body:)`);
/// the model observes it. Main actor only, like the store.
@MainActor
@Observable
public final class XbinTreeModel {
    /// The store this model shows.
    public let store: TreeStore
    /// Sends an app → runtime call (the app: `callAsyncJavaScript(call.functionBody…)`
    /// on the tile's runtime WebView).
    @ObservationIgnored public var send: @MainActor (RuntimeCall) -> Void

    // (each changed first and told of then, as a node's: XbinNode)
    /// The root node; nil before the first mount (and after a reset).
    public private(set) var root: XbinNode? {
        get { access(keyPath: \.root); return heldRoot }
        set { heldRoot = newValue; withMutation(keyPath: \.root) {} }
    }
    /// Why the native view gave up (the app shows the web tile), if it did.
    public private(set) var failure: TreeStoreFailure? {
        get { access(keyPath: \.failure); return heldFailure }
        set { heldFailure = newValue; withMutation(keyPath: \.failure) {} }
    }
    /// The store revision last applied.
    public private(set) var revision: Int {
        get { access(keyPath: \.revision); return heldRevision }
        set { heldRevision = newValue; withMutation(keyPath: \.revision) {} }
    }
    @ObservationIgnored private var heldRoot: XbinNode?
    @ObservationIgnored private var heldFailure: TreeStoreFailure?
    @ObservationIgnored private var heldRevision = 0
    /// Seconds, for ``ListMotion`` (tests set their own).
    @ObservationIgnored var clock: () -> Double = { ProcessInfo.processInfo.systemUptime }

    @ObservationIgnored private var nodes: [String: XbinNode] = [:]
    /// What the tabs one is not looking at held (``park(_:)``), by the tab's key.
    @ObservationIgnored private var parked: [String: Set<String>] = [:]
    /// Screens that came to the front before the runtime had built their tab again.
    @ObservationIgnored private var appeared: Set<String> = []
    @ObservationIgnored private var observation: TreeStoreObservation?
    /// A drop is under way: the list moves the row itself.
    @ObservationIgnored private var dropping = false

    public init(store: TreeStore, send: @escaping @MainActor (RuntimeCall) -> Void = { _ in }) {
        self.store = store
        self.send = send
        rebuild()
        failure = store.failure
        observation = store.observe { [weak self] event in
            MainActor.assumeIsolated { self?.handle(event) }
        }
    }

    /// The node with `key`, if it is in the tree.
    public func node(_ key: String) -> XbinNode? { nodes[key] }

    /// The number of nodes.
    public var count: Int { nodes.count }

    // MARK: - App → tile

    /// The user acted on `key`. When the event reports a controlled prop
    /// (``XbinVocabulary/report(_:_:)``), the new value is shown first —
    /// bound props in the node's props, unbound ones as renderer state.
    /// The event goes to the tile when it listens or when the prop is bound
    /// (the runtime's shadow must stay true, tree.md §6), carrying the tree
    /// sequence the app has applied. Returns whether it was sent.
    @discardableResult
    public func emit(_ key: String, _ type: String, _ payload: JSONValue = [:]) -> Bool {
        guard let node = nodes[key] else { emitTrace(key, type, "dropped: no such node"); return false }
        if parked.values.contains(where: { $0.contains(key) }) {
            if type == "appear" { appeared.insert(key) } // (said once the tab is there again)
            emitTrace(key, type, "dropped: its tab is not built")
            return false
        }
        var bound = false
        if let report = XbinVocabulary.report(node.type, type), let v = report.value(in: payload) {
            bound = node.show(report.prop, v)
            if bound { store.noteReported(key, report.prop, v) }
        }
        guard bound || node.listens(to: type) else { emitTrace(key, type, "dropped: not listened"); return false }
        send(store.event(key, type, payload: payload))
        emitTrace(key, type, "sent")
        return true
    }

    /// Debug builds: what became of a person's act (the UI tests read `xbin-emit` lines from the app's log).
    private func emitTrace(_ key: String, _ type: String, _ what: String) {
        #if DEBUG
        if type != "input" { NSLog("xbin-emit %@ %@ %@", key, type, what) }
        #endif
    }

    /// Sets a renderer-owned value for `prop` on `key` without telling the
    /// tile — only when the tile doesn't bind the prop (an unbound composer
    /// clears itself after `send`, as the reference renderer's does).
    public func setRendererValue(_ key: String, _ prop: String, _ value: JSONValue) {
        guard let node = nodes[key], !node.binds(prop) else { return }
        node.show(prop, value)
    }

    /// Puts a controlled prop's shown value back without telling the tile
    /// (D350: a kept card's control whose action's call failed — no runtime
    /// to say otherwise).
    public func revert(_ key: String, _ prop: String, to value: JSONValue) {
        nodes[key]?.show(prop, value)
    }

    /// The person dropped a row of `list` (list rev 3 `reorder`): it stands
    /// there at once — in the store's tree, so every view of it shows the
    /// same — and the tile hears `move {key, before}`; the runtime's shadow
    /// moves it too, so a tile that keeps its old order gets the row put
    /// back by its next render (tree.md §6). Nothing for a row that isn't in
    /// the list, or a `before` outside its group.
    public func move(_ drop: XbinListRows.Drop, in list: XbinNode) {
        guard list.listens(to: "move"), let group = XbinListRows.groups(list).first(where: { $0.childKeys.contains(drop.key) }) else { return }
        dropping = true
        defer { dropping = false }
        guard store.noteMoved(drop.key, in: group.key, before: drop.before) else { return }
        emit(list.key, "move", ["key": .string(drop.key), "before": drop.before.map(JSONValue.string) ?? .null])
    }

    /// Answers a ``BridgeCall`` (copy/share/open): the value, or an error
    /// that rejects the tile's promise.
    public func resolve(_ call: BridgeCall, value: JSONValue, error: String? = nil) {
        send(.resolve(id: call.id, value: value, error: error))
    }

    // MARK: - Store → nodes

    private func handle(_ event: TreeStoreEvent) {
        switch event {
        case .tree(let rev, let delta):
            apply(delta)
            revision = rev
            if failure != nil { failure = nil }
        case .failed(let f):
            failure = f
        case .reset(let rev):
            rebuild()
            revision = rev
            failure = nil
        default:
            break
        }
    }

    /// A whole tree sent again (`mount`) is read as what became of the one
    /// shown: a node of the same key and type is the same node, so its view
    /// stays — what was typed, the caret, a list's place, a fold — as the
    /// reference renderer keeps what it knows by key. The runtime sends one
    /// each time a sheet opens beside a tile's one view, or closes (the root
    /// is a fragment while there are two): with new nodes for all of it, the
    /// box of a new chat was another box, asked for the caret as it appeared,
    /// and the keyboard stood over the sheet that had just opened (2026-12-26).
    private func apply(_ d: TreeDelta) {
        let tree = store.tree
        let whole = d.remounted
        let inserted = whole ? Array(tree.keysInOrder) : Array(d.inserted)
        let removed = whole ? nodes.keys.filter { tree[$0] == nil } : Array(d.removed)
        park(whole ? inserted : Array(d.childrenChanged), removed: Set(removed))
        let keep = parked.values.reduce(into: Set<String>()) { $0.formUnion($1) }
        for k in removed where !keep.contains(k) { nodes[k] = nil }
        var born: [XbinNode] = []
        for k in inserted {
            guard let e = tree[k] else { continue }
            if whole || keep.contains(k), let kept = nodes[k], kept.type == e.type {
                // its tab is in front again, or the whole tree was sent: the same node, so its view — a list’s place — is the same
                kept.refresh(from: e, restated: Set(e.props.keys))
                born.append(kept)
                continue
            }
            let n = XbinNode(entry: e)
            nodes[k] = n
            born.append(n)
        }
        let back = unpark()
        for n in born where parked[n.key] == nil { link(n) }
        if whole {
            let r = tree.rootKey.flatMap { nodes[$0] }
            if root !== r { root = r }
            for k in back where nodes[k]?.listens(to: "appear") == true { emit(k, "appear") }
            return
        }
        for k in d.updated.union(d.restated.keys) where !d.inserted.contains(k) {
            guard let n = nodes[k], let e = tree[k] else { continue }
            n.refresh(from: e, restated: d.restated[k] ?? [])
        }
        for k in d.childrenChanged where parked[k] == nil {
            guard let n = nodes[k], let e = tree[k] else { continue }
            let was = n.children.map(\.key)
            n.childKeys = e.children
            link(n)
            if ListMotion.types.contains(n.type), n.motionRule.animates(from: was, to: n.childKeys, at: clock()), !dropping { n.motion += 1 }
        }
        for k in back where nodes[k]?.listens(to: "appear") == true { emit(k, "appear") }
    }

    /// Of `tabs`, only the selected tab is built (the runtime's rule), so a
    /// tab one leaves loses its children in the tree — and its list its
    /// place, its fields what was typed, if the view went with them. They are
    /// kept here instead, out of the tree: what the tab showed stays drawn
    /// behind the others, takes no event, and is the same nodes when the
    /// runtime builds the tab again.
    private func park(_ changed: [String], removed: Set<String>) {
        let tree = store.tree
        for k in changed {
            guard let e = tree[k], e.type == "tab", e.children.isEmpty, let tab = nodes[k], !tab.children.isEmpty, parked[k] == nil,
                  let tabs = nodes.values.first(where: { $0.type == "tabs" && $0.childKeys.contains(k) }),
                  let now = tree[tabs.key], let selected = Props.text(now.props["selected"] ?? tabs.ui["selected"]),
                  selected != Props.text(e.props["key"]) else { continue }
            var under: Set<String> = []
            func add(_ n: XbinNode) { for c in n.children where under.insert(c.key).inserted { add(c) } }
            add(tab)
            parked[k] = under
        }
        // (a tab that is gone itself takes what it held along)
        for k in Array(parked.keys) where removed.contains(k) && tree[k] == nil { drop(k) }
    }

    /// The tabs built again: what they no longer hold goes. Returns the
    /// screens that came to the front meanwhile.
    private func unpark() -> [String] {
        let tree = store.tree
        var came: [String] = []
        for k in Array(parked.keys) where tree[k]?.children.isEmpty == false {
            came += (parked[k] ?? []).filter { tree[$0] != nil && appeared.contains($0) }
            drop(k)
        }
        return came
    }

    private func drop(_ tab: String) {
        for k in parked.removeValue(forKey: tab) ?? [] {
            appeared.remove(k)
            if store.tree[k] == nil { nodes[k] = nil }
        }
    }

    private func link(_ n: XbinNode) {
        let kids = n.childKeys.compactMap { nodes[$0] }
        if kids.count != n.children.count || !zip(kids, n.children).allSatisfy({ $0 === $1 }) {
            n.children = kids
        }
    }

    /// Everything anew: the first tree, or none (a reset: the tile's code was loaded again).
    private func rebuild() {
        let tree = store.tree
        var fresh: [String: XbinNode] = [:]
        fresh.reserveCapacity(tree.count)
        for k in tree.keysInOrder {
            if let e = tree[k] { fresh[k] = XbinNode(entry: e) }
        }
        nodes = fresh
        parked = [:]
        appeared = []
        for n in fresh.values { n.children = n.childKeys.compactMap { fresh[$0] } }
        let r = tree.rootKey.flatMap { fresh[$0] }
        if root !== r { root = r }
        revision = store.revision
    }
}
