import Foundation
import Testing
@testable import XbinCore

// The control kit's half in XbinCore (D350): the actions the app runs
// (native/spec/action-vectors.json, as web/xb/actions.js answers them), the
// per-tile store (native/spec/store-vectors.json, as web/xb/store-memory.js),
// the bridge's new messages and calls, and the ready swap's diff.

private func spec(_ name: String) throws -> JSONValue {
    try JSONValue(parsing: Data(contentsOf: repoFile("native/spec/\(name)")))
}

@Suite struct NativeActionTests {
    @Test func vectors() throws {
        let v = try spec("action-vectors.json")
        let tile = try #require(v["self"]?.stringValue)
        let all = try #require(v["actions"]?.arrayValue)
        #expect(all.count > 20)
        for x in all {
            let about = x["about"]?.stringValue ?? "?"
            let known = (x["known"]?.arrayValue ?? []).compactMap(\.stringValue)
            // every kind, the link included (D350's second round)
            let r = NativeCardAction.check(x["action"] ?? .null, tile: tile, known: known, valued: x["valued"] == true)
            switch r {
            case .success(let a):
                #expect(x["refused"] == nil, "\(about): runs, the vectors refuse it")
                #expect(a.json == x["ok"], "\(about): \(a.json.jsonString)")
            case .failure(let e):
                #expect(x["refused"] == true, "\(about): refused (\(e)), the vectors run it")
            }
        }
        for b in try #require(v["bodies"]?.arrayValue) {
            #expect((NativeAction.callBody(b["body"], value: b["value"]) ?? .null) == b["sends"], "\(b.jsonString)")
        }
    }

    /// A link is no NativeAction: the check the app's runner used before
    /// refuses it, so an app that doesn't open links runs nothing for one.
    @Test func linkOnlyThroughTheCardAction() throws {
        let link: JSONValue = ["link": "https://github.com/acme/api/pull/142"]
        if case .success = NativeAction.check(link, tile: "apps/gh") { Issue.record("NativeAction.check ran a link") }
        guard case .success(.link(let l)) = NativeCardAction.check(link, tile: "apps/gh") else { Issue.record("not a link"); return }
        #expect(l.host == "github.com" && l.accessibilityWords == "opens github.com outside the app")
        #expect(try l.open(canOpenLinks: true).get().absoluteString == "https://github.com/acme/api/pull/142")
        if case .success = l.open(canOpenLinks: false) { Issue.record("opened without cap:open-links") }
        #expect(NativeCardAction.check(["copy": "x"], tile: "apps/gh") == .success(.action(.copy(text: "x"))))
        #expect(NativeCaps.linkFeature == "action.link")
    }

    /// The deciding routes and xbind's API are never a call's target, however
    /// the path is spelled — the frame token they would refuse never leaves.
    @Test func neverXbindOrAnotherTile() {
        for path in ["/api/xbin/delegate/requests/r1/approve", "/api/xbin/delegate/changesets/c1/approve",
                     "/api/xbin/delegate/approvals", "/api/xbin/whoami", "/api/apps/other/x", "../../xbin/whoami",
                     "%2e%2e/xbin/whoami", "/api/apps/counter/../other/x", "https://evil.example/", "//evil.example/x"] {
            let r = NativeAction.check(["call": ["path": .string(path)]], tile: "apps/counter")
            if case .success(let a) = r { Issue.record("\(path) ran as \(a.json.jsonString)") }
        }
    }

    @Test func actionOfAKvRowAndEvents() {
        let rows: JSONValue = [["label": "a"], ["label": "b", "action": ["copy": "x"]]]
        #expect(NativeAction.of(type: "kv", props: ["rows": rows], payload: ["index": 1]) == ["copy": "x"])
        #expect(NativeAction.of(type: "kv", props: ["rows": rows], payload: ["index": 0]) == nil)
        #expect(NativeAction.of(type: "kv", props: ["rows": rows], payload: ["index": 9]) == nil)
        #expect(NativeAction.of(type: "button", props: ["action": ["open": "x"]]) == ["open": "x"])
        #expect(NativeAction.event(for: "stepper") == "change" && NativeAction.event(for: "stat") == "tap")
        #expect(NativeActionResult(ok: false, status: 409, body: ["error": "no"]).donePayload(index: 2)
            == ["status": 409, "ok": false, "body": ["error": "no"], "index": 2])
    }
}

@Suite struct NativeTileStoreTests {
    @Test func vectors() throws {
        let v = try spec("store-vectors.json")
        let l = try #require(v["limits"])
        let limits = NativeTileStore.Limits(key: Int(l["key"]!.intValue!), value: Int(l["value"]!.intValue!),
                                            tile: Int(l["tile"]!.intValue!), workspace: Int(l["workspace"]!.intValue!))
        let store = NativeTileStore(backend: MemoryStoreBackend(), limits: limits)
        for st in try #require(v["steps"]?.arrayValue) {
            let req = st["req"]!
            switch store.handle(req, scope: "apps/heat") {
            case .success(let got):
                #expect(st["error"] == nil, "\(req.jsonString): answered \(got.jsonString)")
                #expect(got == st["result"], "\(req.jsonString)")
            case .failure(let e):
                #expect(st["error"]?.stringValue == e.code, "\(req.jsonString): \(e.message)")
                #expect(e.message.hasPrefix("\(e.code): "))
            }
            #expect(store.used("apps/heat") == Int(st["used"]!.intValue!), "used after \(req.jsonString)")
        }
    }

    @Test func scopesAreApartAndFilesPersist() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("xbin-store-\(UUID().uuidString)")
        defer { try? FileManager.default.removeItem(at: dir) }
        let a = NativeTileStore(backend: FileStoreBackend(directory: dir))
        _ = a.handle(["op": "set", "key": "api:/x", "value": ["etag": "\"1\"", "body": [1, 2.5, true, "ü"]]], scope: "apps/a")
        _ = a.handle(["op": "set", "key": "draft", "value": "hi"], scope: "apps/b/c")
        let b = NativeTileStore(backend: FileStoreBackend(directory: dir))
        #expect(try b.handle(["op": "get", "key": "api:/x"], scope: "apps/a").get() == ["etag": "\"1\"", "body": [1, 2.5, true, "ü"]])
        #expect(try b.handle(["op": "get", "key": "api:/x"], scope: "apps/b/c").get() == .null)
        #expect(try b.handle(["op": "keys"], scope: "apps/b/c").get() == ["draft"])
        #expect(Set(b.backend.scopes()) == ["apps/a", "apps/b/c"])
        b.remove("apps/a")
        #expect(b.backend.scopes() == ["apps/b/c"])
        b.removeAll()
        #expect(b.backend.scopes().isEmpty)
    }

    /// Past the workspace's limit the least recently used OTHER tiles go.
    @Test func workspaceLimitEvictsTheLeastRecentlyUsed() throws {
        var t = Date(timeIntervalSince1970: 1_790_000_000)
        let store = NativeTileStore(backend: MemoryStoreBackend(), limits: .init(value: 100, tile: 100, workspace: 125), now: { t })
        let v: JSONValue = .string(String(repeating: "x", count: 38)) // 40 bytes + a 1-byte key
        for s in ["apps/old", "apps/mid", "apps/new"] {
            t += 10
            #expect((try? store.handle(["op": "set", "key": "k", "value": v], scope: s).get()) == true)
        }
        #expect(Set(store.backend.scopes()) == ["apps/old", "apps/mid", "apps/new"]) // 123 bytes of 125
        t += 10
        _ = store.handle(["op": "get", "key": "k"], scope: "apps/old") // used again: now the newest
        t += 10
        _ = store.handle(["op": "set", "key": "k2", "value": "y"], scope: "apps/new") // 128 > 125: mid, the least recently used, goes
        #expect(Set(store.backend.scopes()) == ["apps/old", "apps/new"], "\(store.backend.scopes())")
        #expect(try store.handle(["op": "get", "key": "k"], scope: "apps/mid").get() == .null)
    }
}

@Suite struct KitBridgeTests {
    @Test func readyAndCardState() throws {
        let store = TreeStore()
        var events: [TreeStoreEvent] = []
        let obs = store.observe { events.append($0) }
        defer { obs.cancel() }
        #expect(try BridgeMessage(parsing: #"{"op":"ready"}"#) == .ready)
        store.apply(try BridgeMessage(parsing: #"{"op":"ready"}"#))
        store.apply(.ready)
        #expect(store.isReady && events == [.ready])
        let cs = try BridgeMessage(parsing: #"{"op":"cardState","state":"error","text":"The backend is down"}"#)
        #expect(cs.json == ["op": "cardState", "state": "error", "text": "The backend is down"])
        store.apply(cs)
        #expect(store.cardState?.state == .error && store.cardState?.words == "The backend is down")
        store.apply(try BridgeMessage(parsing: #"{"op":"cardState","state":null}"#))
        #expect(store.cardState == nil)
        #expect(events.count == 3)
        // a widget store takes trees only
        store.widget!.apply(.ready)
        #expect(!store.widget!.isReady)
        store.reset()
        #expect(!store.isReady)
        #expect(NativeCardState(.loading).words == "Loading")
        #expect(NativeMeta(fields: ["live": "needs"]).live == "needs" && NativeMeta(fields: ["live": "x"]).live == nil)
    }

    @Test func capsAndCalls() throws {
        let box = NativeCardBox(span: 2, rows: .count(3), cols: 4, width: 167, height: 104)
        let caps = NativeCaps(renderer: "swiftui", app: "2.0", prims: ["stat": 1]).withCard(box).withStoreAndChanged()
        #expect(caps.widgetSize == .small && caps.card == box)
        #expect(Set(caps.features) == ["widget", "cards", "store", "changed"])
        let back = try NativeCaps(json: caps.json)
        #expect(back.card == box && Set(back.features) == Set(caps.features) && back.widgetSize == .small)
        #expect(box.json == ["span": 2, "rows": 3, "cols": 4, "width": 167, "height": 104])
        #expect(NativeCardBox(json: ["span": 4, "rows": "auto"])?.rows == .auto)
        #expect(NativeCardBox(json: ["span": 13, "rows": 3]) == nil && NativeCardBox(json: ["span": 2, "rows": 9]) == nil)
        #expect(RuntimeCall.card(box).javaScript == #"xbn.card?.({"cols":4,"height":104,"rows":3,"span":2,"width":167})"#)
        // the reader's text size and the grown box (D350's second round): kept current with xbn.card
        let large = NativeCardBox(span: 2, rows: .count(3), cols: 4, width: 167, height: 104, textScale: 1.353, grownRows: 5, grownHeight: 208)
        #expect(large.json == ["span": 2, "rows": 3, "cols": 4, "width": 167, "height": 104, "textScale": 1.353, "grownRows": 5, "grownHeight": 208])
        #expect(NativeCardBox(json: large.json) == large)
        #expect(RuntimeCall.card(large).javaScript == #"xbn.card?.({"cols":4,"grownHeight":208,"grownRows":5,"height":104,"rows":3,"span":2,"textScale":1.353,"width":167})"#)
        #expect(NativeCardBox(json: ["span": 2, "rows": 3, "textScale": -1, "grownRows": 5])?.grownRows == nil, "no scale: no grown box")
        #expect(try NativeCaps(json: caps.withCard(large).json).card == large)
        #expect(RuntimeCall.changed(keys: ["orders"]).javaScript == #"xbn.changed?.({"keys":["orders"]})"#)
        #expect(RuntimeCall.refresh("action").javaScript == #"xbn.refresh?.("action")"#)
        #expect(RuntimeCall.refresh("nonsense").javaScript == #"xbn.refresh?.("pull")"#)
    }
}

@Suite struct TreeDiffTests {
    /// Applying the diff of two random trees to the first gives the second;
    /// equal trees give no op.
    @Test func randomTrees() throws {
        var r = SeededRNG(seed: 350)
        var mounted = 0
        for _ in 0..<400 {
            let a = Gen.tree(&r)
            let b = Gen.target(from: a, &r)
            #expect(TreeDiff.ops(from: a, to: a)?.isEmpty == true)
            guard let ops = TreeDiff.ops(from: a, to: b) else { mounted += 1; continue }
            var t = try Tree(root: a)
            try t.apply(ops)
            #expect(t.root == b, "ops \(ops.count)")
        }
        #expect(mounted < 400)
    }

    /// The ready swap (D350): an unchanged tree changes nothing; a changed
    /// prop is one updated key — what the views of the rest keep.
    @Test func adopt() throws {
        let store = TreeStore()
        let shown = Node(key: "r", type: "stack", children: [
            Node(key: "r.0", type: "stat", props: ["label": "Open", "value": "3"]),
            Node(key: "r.1", type: "meter", props: ["value": 0.4]),
        ])
        store.apply(.mount(version: 1, root: shown))
        #expect(store.adopt(shown) == nil)
        var next = shown
        next.children[0].props["value"] = "4"
        guard case .tree(_, let d)? = store.adopt(next) else { Issue.record("no change"); return }
        #expect(d.updated == ["r.0"] && d.inserted.isEmpty && d.removed.isEmpty && !d.remounted)
        guard case .tree(_, let m)? = store.adopt(Node(key: "r", type: "grid")) else { Issue.record("no mount"); return }
        #expect(m.remounted)
    }
}
