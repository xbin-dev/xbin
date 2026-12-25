import Foundation

// The runtime bridge of plans/native.md §9 (the runtime's contract:
// native/spec/tree.md; its implementation: web/xb/rt-runtime.js). Runtime →
// app: messages posted to the `xbn` WKScriptMessageHandler, decoded by
// ``BridgeMessage``. App → runtime: JavaScript for `callAsyncJavaScript`,
// built by ``RuntimeCall``; the document-start injection by
// ``RuntimeScript``.

/// A message from a native tile's runtime to the app.
///
/// The runtime should post each message as a JSON **string**
/// (`webkit.messageHandlers.xbn.postMessage(JSON.stringify(msg))`): the
/// string path is lossless (booleans stay booleans, integers stay integers),
/// where WebKit's object bridging turns everything into `NSNumber`s.
/// ``BridgeMessage/init(body:)`` accepts either.
public enum BridgeMessage: Sendable, Equatable {
    /// `{"op":"mount","v":1,"n":1,"root":node}` — replace the tree. `n`
    /// counts the runtime's tree messages (mounts and patches).
    case mount(version: Int, root: Node, n: Int? = nil)
    /// `{"op":"patch","n":2,"ops":[op, …]}` — apply ops in order.
    case patch([PatchOp], n: Int? = nil)
    /// `{"op":"meta","title"?,"icon"?,"badge"?}` — `xbin.native.meta(…)`.
    case meta(NativeMeta)
    /// `{"op":"error","kind","message","where","stack"?}` — the runtime
    /// reports a failure (`module`, `exception`, `uncaught`, `unsupported`).
    case error(RuntimeError)
    /// `{"op":"diag","level","code","message","where"}` — a diagnostic for
    /// the tile's author (unknown prop, raw value, …); the view keeps going.
    case diag(RuntimeDiagnostic)
    /// `{"op":"state","state":…}` — `xbin.native.saveState(…)`: the blob
    /// the app keeps for the tile and injects on the next runtime start.
    case state(JSONValue)
    /// `{"op":"call","id","what","args"}` — the tile asks the app for
    /// something (copy, share, open, …); answer with
    /// ``RuntimeCall/resolve(id:value:error:)``.
    case call(BridgeCall)
    /// A tree message (``mount(version:root:n:)`` or ``patch(_:n:)``) for
    /// the tile's **widget** tree: `{"op":"mount"|"patch","target":"widget",…}`.
    /// The runtime sends these only to an app whose caps list the `widget`
    /// feature (``NativeCaps/widgetFeature``); the widget tree has its own
    /// keys and its own `n`.
    indirect case widget(BridgeMessage)
    /// `{"op":"ready"}` — `xbin.native.ready()` (D350, tree.md §17): the tile
    /// shows real data now. An app showing a kept copy applies the trees
    /// rendered so far from here on, diffed by key against what it shows
    /// (``TreeStore/adopt(_:version:)``). Sent once per runtime, after the
    /// tree messages rendered before it.
    case ready
    /// `{"op":"cardState","state","text"?}` — `xbin.native.cardState(…)`
    /// (D350, tree.md §15): the card's state — loading, error, empty — for
    /// the app to draw in its own look over the tile's tree; `state` null
    /// clears it. Only to an app whose caps list ``NativeCaps/cardsFeature``.
    case cardState(NativeCardState)
    /// An op this version doesn't know — ignored (the bridge only grows).
    /// A tree message for a target this version doesn't know lands here too.
    case unknown(op: String, body: JSONValue)

    /// The wire `op`.
    public var op: String {
        switch self {
        case .mount: return "mount"
        case .patch: return "patch"
        case .meta: return "meta"
        case .error: return "error"
        case .diag: return "diag"
        case .state: return "state"
        case .call: return "call"
        case .widget(let m): return m.op
        case .ready: return "ready"
        case .cardState: return "cardState"
        case .unknown(let op, _): return op
        }
    }

    /// The tree a mount or patch is for (`target`; main when absent).
    public var target: TreeTarget {
        if case .widget = self { return .widget }
        return .main
    }
}

/// Which of a tile's trees a tree message or an event is for
/// (native/spec/tree.md `target`): the tile's own UI, or the small widget
/// a phone screen draws for it.
public enum TreeTarget: String, Sendable, CaseIterable {
    case main
    case widget
}

/// Why a bridge message could not be decoded.
public struct BridgeDecodingError: Error, Equatable, Sendable, CustomStringConvertible {
    public var reason: String
    public init(_ reason: String) { self.reason = reason }
    public var description: String { "bad bridge message: \(reason)" }
}

extension BridgeMessage {
    /// Decodes a message from its JSON.
    public init(json: JSONValue) throws {
        guard case .object(let o) = json else { throw BridgeDecodingError("expected an object, got \(json.kindName)") }
        guard case .string(let op)? = o["op"] else { throw BridgeDecodingError("op must be a string") }
        if op == "mount" || op == "patch", let raw = o["target"], !raw.isNull {
            guard case .string(let t) = raw else { throw BridgeDecodingError("\(op): target must be a string") }
            switch TreeTarget(rawValue: t) {
            case .main?: break
            case .widget?:
                var inner = o
                inner["target"] = nil
                self = .widget(try BridgeMessage(json: .object(inner)))
                return
            case nil:
                self = .unknown(op: op, body: json) // a later target: not ours to draw
                return
            }
        }
        switch op {
        case "mount":
            var v = 1
            if let raw = o["v"], !raw.isNull {
                guard let n = raw.intValue, let i = Int(exactly: n) else { throw BridgeDecodingError("mount: v must be an integer") }
                v = i
            }
            guard let root = o["root"] else { throw BridgeDecodingError("mount: root missing") }
            let n = try Self.sequence(o, "mount")
            do { self = .mount(version: v, root: try Node(json: root), n: n) } catch let e as NodeDecodingError {
                throw BridgeDecodingError("mount: \(e)")
            }
        case "patch":
            guard let ops = o["ops"] else { throw BridgeDecodingError("patch: ops missing") }
            let n = try Self.sequence(o, "patch")
            do { self = .patch(try PatchOp.list(json: ops), n: n) } catch let e as PatchError {
                throw BridgeDecodingError("patch: \(e)")
            }
        case "meta":
            self = .meta(NativeMeta(fields: o))
        case "error":
            self = .error(RuntimeError(fields: o))
        case "diag":
            self = .diag(RuntimeDiagnostic(fields: o))
        case "state":
            self = .state(o["state"] ?? .null)
        case "call":
            guard let id = o["id"], !id.isNull else { throw BridgeDecodingError("call: id missing") }
            guard case .string(let what)? = o["what"] else { throw BridgeDecodingError("call: what must be a string") }
            self = .call(BridgeCall(id: id, what: what, args: o["args"] ?? .null))
        case "ready":
            self = .ready
        case "cardState":
            self = .cardState(NativeCardState(fields: o))
        default:
            self = .unknown(op: op, body: json)
        }
    }

    static func sequence(_ o: [String: JSONValue], _ op: String) throws -> Int? {
        guard let raw = o["n"], !raw.isNull else { return nil }
        guard let n = raw.intValue, let i = Int(exactly: n) else { throw BridgeDecodingError("\(op): n must be an integer") }
        return i
    }

    /// Parses and decodes a message from JSON text.
    public init(parsing text: String) throws {
        try self.init(json: JSONValue(parsing: text))
    }

    /// Decodes a `WKScriptMessage.body`: a JSON string (preferred), UTF-8
    /// `Data`, or a Foundation JSON object (a dictionary), which is
    /// re-serialized first — on Apple platforms `JSONSerialization` writes
    /// `CFBoolean`s as `true`/`false`, but integral doubles come back as
    /// integers.
    public init(body: Any) throws {
        switch body {
        case let s as String: try self.init(parsing: s)
        case let d as Data: try self.init(json: JSONValue(parsing: d))
        default:
            guard JSONSerialization.isValidJSONObject(body) else {
                throw BridgeDecodingError("body is neither a JSON string nor a JSON object")
            }
            let data = try JSONSerialization.data(withJSONObject: body)
            try self.init(json: JSONValue(parsing: data))
        }
    }

    /// The wire JSON.
    public var json: JSONValue {
        switch self {
        case .mount(let v, let root, let n):
            var o: [String: JSONValue] = ["op": "mount", "v": .int(Int64(v)), "root": root.json]
            if let n { o["n"] = .int(Int64(n)) }
            return .object(o)
        case .patch(let ops, let n):
            var o: [String: JSONValue] = ["op": "patch", "ops": .array(ops.map(\.json))]
            if let n { o["n"] = .int(Int64(n)) }
            return .object(o)
        case .meta(let m):
            var o = m.fields
            o["op"] = "meta"
            return .object(o)
        case .error(let e):
            var o = e.fields
            o["op"] = "error"
            return .object(o)
        case .diag(let d):
            var o = d.fields
            o["op"] = "diag"
            return .object(o)
        case .state(let st): return ["op": "state", "state": st]
        case .call(let c): return ["op": "call", "id": c.id, "what": .string(c.what), "args": c.args]
        case .widget(let m):
            guard case .object(var o) = m.json else { return m.json }
            o["target"] = .string(TreeTarget.widget.rawValue)
            return .object(o)
        case .ready: return ["op": "ready"]
        case .cardState(let c):
            var o = c.fields
            o["op"] = "cardState"
            return .object(o)
        case .unknown(_, let body): return body
        }
    }
}

/// `xbin.native.meta({title, icon, badge})`: what the navigator and the
/// switcher show for the tile. Each message carries the fields it changes;
/// ``TreeStore`` merges them (a `null` clears one).
public struct NativeMeta: Sendable, Equatable {
    /// Every field of the message except `op`, verbatim.
    public var fields: [String: JSONValue]

    public init(fields: [String: JSONValue] = [:]) {
        var f = fields
        f["op"] = nil
        self.fields = f
    }

    public var title: String? { fields["title"]?.stringValue }
    /// An icon name (plans/native.md §10.4).
    public var icon: String? { fields["icon"]?.stringValue }
    /// The live mark (D313, D350): `work`, `agent` or `needs` — the app draws
    /// it on the card's title bar and the tile's bar, beside the words that
    /// say the state; nil: none.
    public var live: String? {
        guard let l = fields["live"]?.stringValue, ["work", "agent", "needs"].contains(l) else { return nil }
        return l
    }
    /// The badge as text: a string as is, a number formatted (`3`, `2.5`).
    public var badge: String? {
        switch fields["badge"] {
        case .string(let s)?: return s
        case .int(let i)?: return String(i)
        case .double(let d)?: return d.rounded() == d && abs(d) < 1e15 ? String(Int64(d)) : String(d)
        default: return nil
        }
    }

    /// This meta with `update`'s fields applied: present keys replace,
    /// `null` removes.
    public func merging(_ update: NativeMeta) -> NativeMeta {
        var f = fields
        for (k, v) in update.fields {
            if v.isNull { f.removeValue(forKey: k) } else { f[k] = v }
        }
        return NativeMeta(fields: f)
    }
}

/// A problem the runtime reports (`{"op":"error","kind","message","where"}`).
public struct RuntimeError: Sendable, Equatable {
    /// Every field except `op`, verbatim.
    public var fields: [String: JSONValue]

    public init(fields: [String: JSONValue]) {
        var f = fields
        f["op"] = nil
        self.fields = f
    }

    public init(kind: String, message: String, where location: String? = nil) {
        var f: [String: JSONValue] = ["kind": .string(kind), "message": .string(message)]
        if let location { f["where"] = .string(location) }
        fields = f
    }

    /// The error class: `module` (native.js didn't load), `exception` (a
    /// render threw), `unsupported` (a primitive or prop this app lacks),
    /// `uncaught` (a handler or a promise failed), or a later addition.
    public var kind: String { fields["kind"]?.stringValue ?? "" }

    /// The kinds after which the native view can't be trusted: the app
    /// shows the web tile instead (plans/native.md §7.6, §11).
    public static let fatalKinds: Set<String> = ["module", "exception", "unsupported"]

    public var isFatal: Bool { Self.fatalKinds.contains(kind) }
    public var message: String { fields["message"]?.stringValue ?? "" }
    /// The tree whose render or handler failed (`target`; main when absent):
    /// a widget's failure fails only the widget.
    public var target: TreeTarget {
        fields["target"]?.stringValue.flatMap(TreeTarget.init(rawValue:)) ?? .main
    }
    /// Where it happened (a template location, a module URL); objects are
    /// rendered as JSON.
    public var location: String? {
        switch fields["where"] {
        case nil, .null?: return nil
        case .string(let s)?: return s.isEmpty ? nil : s
        case let other?: return other.jsonString
        }
    }
}

/// A diagnostic from the runtime (`{"op":"diag","level","code","message","where"}`),
/// for the tile's author — shown in a debug overlay or the tile's report,
/// never to end users as an error.
public struct RuntimeDiagnostic: Sendable, Equatable {
    /// Every field except `op`, verbatim.
    public var fields: [String: JSONValue]

    public init(fields: [String: JSONValue]) {
        var f = fields
        f["op"] = nil
        self.fields = f
    }

    /// `info`, `warn` or `error`.
    public var level: String { fields["level"]?.stringValue ?? "" }
    public var code: String { fields["code"]?.stringValue ?? "" }
    public var message: String { fields["message"]?.stringValue ?? "" }
    public var location: String? {
        switch fields["where"] {
        case nil, .null?: return nil
        case .string(let s)?: return s.isEmpty ? nil : s
        case let other?: return other.jsonString
        }
    }
}

/// A request from tile code to the app (`xbin.native.copy/share/open/…`).
/// Answer every call exactly once with ``RuntimeCall/resolve(id:value:error:)``.
public struct BridgeCall: Sendable, Equatable {
    /// The runtime's id for the call, echoed verbatim in the answer.
    public var id: JSONValue
    /// What is asked: `copy {text}`, `share {text?, url?, file?}`,
    /// `open {url}` (``NativeLink/checkOpen(_:)``), `agent {msg}`
    /// (``agentWhat``), D421's (``NativeTileCall/names``), or a later addition.
    public var what: String
    /// The arguments as the runtime sent them.
    public var args: JSONValue

    public init(id: JSONValue, what: String, args: JSONValue = .null) {
        self.id = id
        self.what = what
        self.args = args
    }

    /// `xbin.native.agent(msg)` (D233): the workspace agent's view asks the
    /// app's chrome to show something of its own, by id. The app decides
    /// with ``AgentBridge/decide(_:tile:holder:)``.
    public static let agentWhat = "agent"

    /// `xbin.native.store` (D350, tree.md §16): `args` is the request
    /// `{op: get|set|delete|keys, key?, value?, prefix?}`; answer with
    /// ``NativeTileStore/handle(_:scope:)``'s result. Sent only to an app
    /// whose caps list ``NativeCaps/storeFeature``.
    public static let storeWhat = "store"

    /// The message of an `agent` call: `args.msg`, a JSON object with a
    /// string `type` — nil for any other call or shape.
    public var agentMessage: JSONValue? {
        guard what == Self.agentWhat, case .object(let a) = args, case .object(let m)? = a["msg"],
              case .string? = m["type"] else { return nil }
        return .object(m)
    }

    /// The first argument: `args[0]` when args is an array, else args
    /// itself.
    public var firstArgument: JSONValue {
        if case .array(let a) = args { return a.first ?? .null }
        return args
    }

    /// A named argument: `field` of the first argument when it's an object.
    public func argument(_ field: String) -> JSONValue? { firstArgument[field] }

    /// A string argument: the first argument when it's a string, else its
    /// `field`.
    public func stringArgument(_ field: String) -> String? {
        if case .string(let s) = firstArgument { return s }
        return argument(field)?.stringValue
    }
}

// MARK: - App → runtime

/// `document.visibilityState` values the app sets on a runtime.
public enum RuntimeVisibility: String, Sendable, CaseIterable {
    case visible
    case hidden
}

/// A call from the app into a runtime document, as the JavaScript to pass to
/// `WKWebView.callAsyncJavaScript` (as the function body; its value is
/// returned, a returned promise awaited). Every argument is a canonical JSON
/// literal (``JSONValue/jsLiteral(htmlSafe:)``), so no string the tile or the
/// user controls can escape its argument.
public enum RuntimeCall: Sendable, Equatable {
    /// `xbn.event(k, type, payload, n?, target?)` — a user action on node
    /// `key`. `n` is the last tree message (``TreeStore/treeSequence``) the
    /// renderer had applied when the user acted, so the runtime can tell a
    /// stale report of a controlled value from a fresh one
    /// (``TreeStore/event(_:_:payload:)`` fills it in); `target` the tree
    /// the node is in (a widget's node: `"widget"`; the main tree's calls
    /// omit it, as every runtime understands).
    case event(key: String, type: String, payload: JSONValue, n: Int? = nil, target: TreeTarget = .main)
    /// `xbn.visibility(state)` — the tile went on or off screen.
    case visibility(RuntimeVisibility)
    /// `xbn.resolve(id, value, error?)` — the answer to a ``BridgeCall``; a
    /// non-nil `error` rejects the tile's promise with that message.
    case resolve(id: JSONValue, value: JSONValue, error: String? = nil)
    /// `xbn.frame()` — a tick of the renderer's frame clock (flushes a
    /// pending render at once).
    case frame
    /// `xbn.widgetSize(size)` — the widget's card changed size (the first
    /// size travels in the caps, ``NativeCaps/widgetSize``). A runtime
    /// without widgets has no such function: the call does nothing there.
    case widgetSize(CardSize)
    /// `xbn.remount(target?)` — the app lost its copy of a tree (a patch it
    /// could not apply): the runtime sends it whole again as a mount.
    case remount(TreeTarget = .main)
    /// `xbn.navigate(hash)` — a deep link into the running view (D189): the
    /// document's `location.hash` becomes `hash` and `hashchange` fires. The
    /// first fragment travels in the runtime document's URL
    /// (``TileScheme/runtimeURL(workspace:tile:fragment:)``) instead. A
    /// runtime older than the call has no such function: it does nothing.
    case navigate(String)
    /// `xbn.width(w)` — the screen the tile is drawn on changed width class
    /// (an iPad's Split View, a rotation; the first one travels in the
    /// caps, ``NativeCaps/width``). A runtime older than the call has no
    /// such function: it does nothing.
    case width(WidthClass)
    /// `xbn.agent(msg)` — the app's chrome tells the workspace agent's view
    /// something (D233): what it was opened about
    /// (``AgentBridge/context(tile:screen:)``). Only for the tile whose caps
    /// list ``NativeCaps/agentFeature``. A runtime older than the call has
    /// no such function: it does nothing.
    case agent(JSONValue)
    /// `xbn.open()` — a runtime the app opened for a card (its document's
    /// `xbin.native.surface = 'card'`, D348) imports the tile's full entry
    /// now: the person opened the tile. Once; a runtime opened whole, or
    /// older than the call, does nothing.
    case open
    /// `xbn.card(box)` — the card is shown at another box (D350, tree.md
    /// §15; the first travels in the caps, ``NativeCaps/card``). A runtime
    /// older than the call has no such function: it does nothing.
    case card(NativeCardBox)
    /// `xbn.changed({keys})` — the tile's backend said its data changed
    /// (the `tile-changed` event, D349; tree.md §17): the tile hears
    /// `on('changed')`. Only with ``NativeCaps/changedFeature`` in the caps
    /// (without it the runtime listens on its own document's event stream).
    case changed(keys: [String])
    /// `xbn.refresh(reason)` — the card is to refresh (D350): `pull` (the
    /// person pulled the screen of cards), `action` (an action's call came
    /// back with `then: "refresh"`). The tile hears `on('refresh')`.
    case refresh(String)
    /// `xbn.undo(id)` — the person asked for an undo the tile offered (D421):
    /// a toast's button, a shake, three fingers, ⌘Z. It runs once; an id of an
    /// earlier runtime names nothing.
    case undo(String)

    /// The call expression, e.g. `xbn.event("r.0.1","tap",{})`.
    public var javaScript: String {
        switch self {
        case .event(let k, let t, let p, let n, let target):
            var args = [JSONValue.string(k).jsLiteral(), JSONValue.string(t).jsLiteral(), p.jsLiteral()]
            if target != .main {
                args += [n.map { String($0) } ?? "null", JSONValue.string(target.rawValue).jsLiteral()]
            } else if let n {
                args.append(String(n))
            }
            return "xbn.event(\(args.joined(separator: ",")))"
        case .visibility(let s):
            return "xbn.visibility(\(JSONValue.string(s.rawValue).jsLiteral()))"
        case .resolve(let id, let v, let err):
            if let err { return "xbn.resolve(\(id.jsLiteral()),\(v.jsLiteral()),\(JSONValue.string(err).jsLiteral()))" }
            return "xbn.resolve(\(id.jsLiteral()),\(v.jsLiteral()))"
        case .frame:
            return "xbn.frame()"
        case .widgetSize(let size):
            return "xbn.widgetSize?.(\(JSONValue.string(size.rawValue).jsLiteral()))"
        case .remount(let target):
            if target == .main { return "xbn.remount()" }
            return "xbn.remount(\(JSONValue.string(target.rawValue).jsLiteral()))"
        case .navigate(let hash):
            return "xbn.navigate?.(\(JSONValue.string(TileScheme.hash(hash)).jsLiteral()))"
        case .width(let w):
            return "xbn.width?.(\(JSONValue.string(w.rawValue).jsLiteral()))"
        case .agent(let msg):
            return "xbn.agent?.(\(msg.jsLiteral()))"
        case .open:
            return "xbn.open?.()"
        case .card(let box):
            return "xbn.card?.(\(box.json.jsLiteral()))"
        case .changed(let keys):
            return "xbn.changed?.(\(JSONValue.object(["keys": .array(keys.map(JSONValue.string))]).jsLiteral()))"
        case .refresh(let reason):
            return "xbn.refresh?.(\(JSONValue.string(reason == "action" ? "action" : "pull").jsLiteral()))"
        case .undo(let id):
            return "xbn.undo?.(\(JSONValue.string(id).jsLiteral()))"
        }
    }

    /// `return <call>;` — for callers that want the call's value (or its
    /// promise) back from `callAsyncJavaScript`.
    public var functionBody: String { "return \(javaScript);" }
}

/// Scripts the app injects into a runtime document.
public enum RuntimeScript {
    /// The document-start user script: `window.xbin = {native: {caps,
    /// state}}` — what `xb-native.js` reads before `native.js` runs
    /// (`xbin-client.js` carries `native` over into the frozen `xbin`
    /// object). `state` is the blob the tile last saved (``TreeStore/savedState``),
    /// or nil.
    public static func documentStart(caps: NativeCaps, state: JSONValue?, surface: RuntimeSurface = .full) -> String {
        var native: [String: JSONValue] = ["caps": caps.json, "state": state ?? .null]
        if surface == .card { native["surface"] = "card" }
        let xbin: JSONValue = ["native": .object(native)]
        return "window.xbin = \(xbin.jsLiteral(htmlSafe: true));"
    }

    /// A runtime document's document-start scripts, in order: the caps and
    /// the state (``documentStart(caps:state:)``), then the tile ↔ app
    /// bridge (``TileBridge/userScript``). The app installs them afresh for
    /// every (re)start of the runtime — the Reload menu, live reload, a
    /// grant change — with the store's ``TreeStore/savedState``: the blob
    /// the tile saved LAST, not the one the screen opened with (tree.md
    /// §state), or a reload would bring the old state back and the tile's
    /// next save would overwrite the newer one.
    public static func startScripts(caps: NativeCaps, state: JSONValue?, surface: RuntimeSurface = .full) -> [String] {
        [documentStart(caps: caps, state: state, surface: surface), TileBridge.userScript]
    }
}

/// What a runtime document was opened for (D348): the tile's card on a
/// screen — a tile with a card entry (`mobile.screen`) imports only that,
/// until ``RuntimeCall/open`` — or the whole tile.
public enum RuntimeSurface: String, Sendable, Equatable {
    case full
    case card
}

/// The horizontal size class a native view is drawn at (`xbin.native.width`).
public enum WidthClass: String, Sendable, Equatable {
    case compact
    case regular
}

/// `xbin.native.caps` (plans/native.md §7.4, §11): what this app renders,
/// injected into each runtime before `native.js` runs.
public struct NativeCaps: Sendable, Equatable {
    /// The vocabulary major version.
    public var v: Int
    /// The renderer (`swiftui`, `lit`, …).
    public var renderer: String
    /// The app's version string.
    public var app: String
    /// Primitive name → revision (additive props bump it).
    public var prims: [String: Int]
    /// Feature flags (`chart.area`, `markdown.tables`, …) — and what the
    /// app does with the tile beyond drawing its UI (``widgetFeature``).
    public var features: [String]
    /// The size of the card the widget is drawn in (`small`/`wide`) when
    /// the app draws widgets; later changes go through
    /// ``RuntimeCall/widgetSize(_:)``.
    public var widgetSize: CardSize?
    /// The horizontal size class of the screen the tile is drawn on
    /// (`xbin.native.width`): a phone's `compact`, an iPad's `regular`; later
    /// changes go through ``RuntimeCall/width(_:)``.
    public var width: WidthClass?
    /// The card's box (`xbin.native.card`, D350) when the app shows the
    /// widget as a card of a mobile screen (``cardsFeature``); later changes
    /// go through ``RuntimeCall/card(_:)``.
    public var card: NativeCardBox?

    /// The wire feature for the cards of the app's mobile screens (D350,
    /// tree.md §15): the widget is drawn as a card in ``card``'s box and may
    /// use the card vocabulary (`vocab.json` `card.prims`); `cardState`
    /// messages come. Not `card`: `supports('card')` is the chat family's
    /// primitive.
    public static let cardsFeature = "cards"
    /// The feature flag for the `link` action (D350's second round, tree.md
    /// §14): the app opens an https page in the system browser for a tap
    /// on a node whose action is `{link}` (``NativeCardAction``). An app
    /// lists it only once its action runner opens links; without it the
    /// runtime reports such an action `unsupported`, and a card branches on
    /// `supports('action.link')`.
    public static let linkFeature = "action.link"
    /// The wire feature for `xbin.native.store` (D350, tree.md §16): the app
    /// keeps the tile's store and answers `{op:"call", what:"store"}`.
    public static let storeFeature = "store"
    /// The wire feature for `tile-changed` (D350, tree.md §17): the app
    /// delivers it with ``RuntimeCall/changed(keys:)``.
    public static let changedFeature = "changed"

    /// The feature that asks the runtime for the tile's widget tree
    /// (`target:"widget"` messages). Without it the runtime sends none.
    public static let widgetFeature = "widget"

    public init(v: Int = 1, renderer: String, app: String, prims: [String: Int], features: [String] = [],
                widgetSize: CardSize? = nil) {
        self.v = v
        self.renderer = renderer
        self.app = app
        self.prims = prims
        self.features = features
        self.widgetSize = widgetSize
    }

    /// These caps asking for the tile's widget, drawn at `size`.
    public func withWidget(size: CardSize) -> NativeCaps {
        var c = self
        if !c.features.contains(Self.widgetFeature) { c.features.append(Self.widgetFeature) }
        c.widgetSize = size
        return c
    }

    /// Whether these caps ask for the widget tree.
    public var drawsWidgets: Bool { features.contains(Self.widgetFeature) }

    /// These caps asking for the tile's card at `box` (D350): the widget
    /// feature, the cards feature, the box, and the size class an app
    /// before cards would say (a span of 2 or less is `small`).
    public func withCard(_ box: NativeCardBox) -> NativeCaps {
        var c = withWidget(size: box.span <= 2 ? .small : .wide)
        if !c.features.contains(Self.cardsFeature) { c.features.append(Self.cardsFeature) }
        c.card = box
        return c
    }

    /// These caps with the app's store and its delivery of `tile-changed`
    /// (D350) — what an app that wires ``NativeTileStore`` and forwards the
    /// event lists for every tile.
    public func withStoreAndChanged() -> NativeCaps {
        var c = self
        for f in [Self.storeFeature, Self.changedFeature] where !c.features.contains(f) { c.features.append(f) }
        return c
    }

    /// These caps with what the app does when a tile's code asks (D421,
    /// D422): a wire feature for each call it answers.
    public func withCalls() -> NativeCaps {
        var c = self
        for f in NativeTileCall.names where !c.features.contains(f) { c.features.append(f) }
        return c
    }

    /// The wire feature the app lists for the ONE tile it shows as the
    /// person's workspace agent (D233; tree.md §8) — never in the caps
    /// every tile gets: with it `xbin.native.agent(msg)` asks the app's
    /// chrome and `xbn.agent(msg)` reaches the tile; without it the
    /// runtime rejects the one and ignores the other.
    public static let agentFeature = "agent"

    /// Beside ``agentFeature``: the app's bar has the agent's one menu and
    /// its Approvals (D412) — the view draws no menu of its own, and hears
    /// `xbin:agent-show {view}` when the menu asks for one of its views. An
    /// app before it has the view keep a menu.
    public static let agentMenuFeature = "agent.menu"

    /// These caps for the tile shown as the person's workspace agent.
    public func withAgent() -> NativeCaps {
        var c = self
        for f in [Self.agentFeature, Self.agentMenuFeature] where !c.features.contains(f) { c.features.append(f) }
        return c
    }

    /// Whether these caps show the tile as the person's workspace agent.
    public var isAgent: Bool { features.contains(Self.agentFeature) }

    public var json: JSONValue {
        var o: [String: JSONValue] = [
            "v": .int(Int64(v)),
            "renderer": .string(renderer),
            "app": .string(app),
            "prims": .object(prims.mapValues { .int(Int64($0)) }),
            "features": .array(features.sorted().map(JSONValue.string)),
        ]
        if let widgetSize { o["widgetSize"] = .string(widgetSize.rawValue) }
        if let width { o["width"] = .string(width.rawValue) }
        if let card { o["card"] = card.json }
        return .object(o)
    }

    public init(json: JSONValue) throws {
        guard case .object(let o) = json else { throw BridgeDecodingError("caps: expected an object") }
        v = o["v"]?.intValue.flatMap { Int(exactly: $0) } ?? 1
        renderer = o["renderer"]?.stringValue ?? ""
        app = o["app"]?.stringValue ?? ""
        var p: [String: Int] = [:]
        for (k, rev) in o["prims"]?.objectValue ?? [:] {
            if let r = rev.intValue.flatMap({ Int(exactly: $0) }) { p[k] = r }
        }
        prims = p
        features = (o["features"]?.arrayValue ?? []).compactMap(\.stringValue)
        widgetSize = o["widgetSize"]?.stringValue.flatMap(CardSize.init(rawValue:))
        width = o["width"]?.stringValue.flatMap(WidthClass.init(rawValue:))
        card = o["card"].flatMap(NativeCardBox.init(json:))
    }

    /// `xbin.native.supports(name[, rev])`, app side (revisions start at 1).
    public func supports(_ name: String, revision: Int = 1) -> Bool {
        if let r = prims[name] { return r >= revision }
        return features.contains(name)
    }
}
