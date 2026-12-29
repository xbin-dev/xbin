import Foundation
import Testing
@testable import XbinAgent

/// A session on several tiles: the wire, and which of them a path is in.
@Suite struct SeveralTilesTests {
    static let tiles = ["apps/orders", "apps/shop", "apps/shop/admin", "lab/stock"]

    @Test func theRowsAndTheBodies() throws {
        let s = try #require(SessionInfo(json: j(#"{"id":"s","cwd":"apps/orders","tiles":["apps/orders","apps/shop"],"kind":"agent"}"#)))
        #expect(s.cwd == "apps/orders" && s.tiles == ["apps/orders", "apps/shop"])
        #expect(try #require(SessionInfo(json: j(#"{"id":"s","cwd":"apps/orders"}"#))).tiles == [])
        #expect(try #require(HistoryEntry(json: j(#"{"id":"h","cwd":"a","tiles":["a","b"]}"#))).tiles == ["a", "b"])
        let body = CreateAgentSession(cwd: "a", tiles: ["a", "b"], provider: "claude").body
        #expect(body["tiles"] == .array([.string("a"), .string("b")]))
        // one tile says nothing of a set, byte for byte as before
        #expect(CreateAgentSession(cwd: "a", tiles: ["a"], provider: "claude").body.compactString == #"{"cwd":"a","kind":"agent","provider":"claude"}"#)
        #expect(CreateAgentSession(cwd: "a", provider: "claude", resume: "h").body.compactString == #"{"cwd":"a","kind":"agent","provider":"claude","resume":"h"}"#)
        #expect(RestartOptions(tiles: ["a", "b"]).body.compactString == #"{"tiles":["a","b"]}"#)
        #expect(RestartOptions(signin: "home").body.compactString == #"{"signin":"home"}"#)
        let e = AgentAPIError(HTTPResponse(status: 403, body: Data(#"{"error":"apps/shop: your account doesn't have terminal access to this tile","tile":"apps/shop"}"#.utf8)))
        #expect(e.tile == "apps/shop" && e.description.hasPrefix("apps/shop: "))
        let prefs = AgentOffer.create(cwd: "a", tiles: ["a", "b"], provider: AgentProvider(json: j(#"{"id":"claude","name":"Claude Code"}"#))!, prefs: nil)
        #expect(prefs.tiles == ["a", "b"])
    }

    @Test func theRequests() async throws {
        let t = FakeTransport { _ in ok("[]") }
        let c = AgentClient(transport: t)
        _ = try await c.history(cwd: "apps/shop", several: true)
        _ = try await c.history(cwd: "apps/shop")
        _ = try await c.providers(cwd: "a", tiles: ["a", "b"], all: true)
        #expect(t.requests.map(\.target) == ["/api/xbin/agent/history?cwd=apps/shop&several=1", "/api/xbin/agent/history?cwd=apps/shop",
                                             "/api/xbin/agent/providers?cwd=a&tiles=a&tiles=b&all=1"])
    }

    @Test func aPathSaysItsTile() {
        func find(_ p: String) -> TileFile? { TileFile.find(p, tiles: Self.tiles) }
        #expect(find("/workspace/apps/shop/main.go") == TileFile(tile: "apps/shop", path: "main.go"))
        #expect(find("/workspace/apps/shop/admin/a/b.js") == TileFile(tile: "apps/shop/admin", path: "a/b.js"), "of a tile and one within it, the inner")
        #expect(find("/workspace/lab/stock/apps/orders/x") == TileFile(tile: "lab/stock", path: "apps/orders/x"), "a folder named as another tile")
        #expect(find("/tmp/shot.png") == nil && find("/workspace/apps/shopping/x") == nil)
        #expect(find("../shop/main.go") == TileFile(tile: "apps/shop", path: "main.go"), "from the first one's directory")
        #expect(find("../../lab/stock/a.png") == TileFile(tile: "lab/stock", path: "a.png"))
        #expect(find("../../../etc/passwd") == nil && find("../elsewhere/x") == nil)
        #expect(find("lab/stock/a.png") == TileFile(tile: "lab/stock", path: "a.png"), "the workspace's own path")
        #expect(find("shot.png") == nil, "which one's isn't said")
    }

    /// A relative path was the first tile's, whatever tile the agent stood
    /// in: the wrong picture, where both have one of that name.
    @Test func whereAFileMayBe() {
        #expect(TileFile.places("shot.png", tiles: Self.tiles).map(\.tile) == Self.tiles)
        #expect(TileFile.places("/w/apps/shop/shot.png", tiles: Self.tiles) == [TileFile(tile: "apps/shop", path: "shot.png")])
        #expect(TileFile.places("/tmp/shot.png", tiles: Self.tiles) == [] && TileFile.places("../x/shot.png", tiles: Self.tiles) == [])
        #expect(TileFile.places("/w/apps/shop/.env.png", tiles: Self.tiles) == [], "never a hidden file")
        // one tile: as it always was
        #expect(TileFile.places("shot.png", tiles: ["apps/x"]) == [TileFile(tile: "apps/x", path: "shot.png")])
        #expect(TileFile.places("/tmp/shot.png", tiles: ["apps/x"]) == [] && TileFile.places("a.png", tiles: []) == [])
    }

    @Test func aCallSaysItsTile() {
        func of(_ kind: String, _ raw: String, title: String = "", content: [ToolContent] = []) -> String {
            TileFile.tile(of: ToolCallRef(id: "c", title: title, kind: kind, rawInput: raw.isEmpty ? nil : j(raw), content: content), tiles: Self.tiles)
        }
        #expect(of("edit", #"{"file_path":"/w/apps/shop/main.go"}"#) == "apps/shop")
        #expect(of("edit", "", content: [.diff(path: "/w/lab/stock/a.py", oldText: nil, newText: "x")]) == "lab/stock")
        #expect(of("execute", #"{"command":"go test ./...","cwd":"/w/apps/shop"}"#) == "apps/shop", "the directory itself")
        #expect(of("execute", #"{"command":"cd /w/apps/shop/admin && npm test"}"#) == "apps/shop/admin")
        #expect(of("execute", "", title: "cat apps/orders/main.go") == "apps/orders")
        #expect(of("execute", #"{"command":"diff apps/orders/a apps/shop/a"}"#) == "", "two of them: neither is meant alone")
        #expect(of("execute", #"{"command":"ls apps/shopping"}"#) == "" && of("execute", #"{"command":"ls"}"#) == "")
        #expect(TileFile.tile(of: ToolCallRef(id: "c", kind: "edit", rawInput: j(#"{"file_path":"/w/apps/shop/a"}"#)), tiles: ["apps/shop"]) == "", "one tile: nothing to say")
        let lines = [PermissionRequest(pid: "p1", toolCall: ToolCallRef(id: "c", kind: "edit", rawInput: j(#"{"file_path":"/w/apps/shop/a"}"#)), options: [], rule: nil, meta: nil)]
        var m = PermGroup.Memory(), n = PermGroup.Memory()
        #expect(PermGroup.state(lines, &m, now: 0, tiles: Self.tiles).rows.map(\.tile) == ["apps/shop"])
        #expect(PermGroup.state(lines, &n, now: 0).rows.map(\.tile) == [""])
    }

    // MARK: pictures

    static func read(_ path: String, id: String = "tool1", locations: [String] = []) -> TranscriptItem {
        var t = ToolCall(id: id, toolCallId: id)
        t.kind = .read
        t.status = .completed
        t.rawInput = ["file_path": .string(path)]
        t.locations = locations.compactMap { ToolLocation(json: ["path": .string($0)]) }
        return .tool(t)
    }

    @Test func aPictureIsNamedInItsTile() throws {
        let one = try #require(Media.items([Self.read("/w/apps/shop/web/shot.png")], tiles: Self.tiles).first)
        #expect(one.tile == "apps/shop" && one.name == "web/shot.png")
        let rel = try #require(Media.items([Self.read("shot.png")], tiles: Self.tiles).first)
        #expect(rel.tile == "" && rel.name == "shot.png")
        // the whole path beside a relative one says which
        let both = try #require(Media.items([Self.read("shot.png", locations: ["shot.png", "/w/lab/stock/shot.png"])], tiles: Self.tiles).first)
        #expect(both.tile == "lab/stock" && both.path == "/w/lab/stock/shot.png")
        let alone = try #require(Media.items([Self.read("/w/apps/shop/shot.png")], tile: "apps/shop").first)
        #expect(alone.tile == "" && alone.name == "shot.png")
    }

    // MARK: changes

    static func change(_ tile: String, _ path: String, _ add: Int, _ del: Int) -> FileChange {
        FileChange(json: ["tile": .string(tile), "path": .string(path), "status": "modified", "add": .number(Double(add)), "del": .number(Double(del))])!
    }
    static func part(_ line: String, _ tile: String) -> String { "diff --git a/\(tile)/main.go b/\(tile)/main.go\n--- a/\(tile)/main.go\n+++ b/\(tile)/main.go\n@@ -1 +1 @@\n-x\n+\(line)\n" }

    /// Two of its tiles have a main.go: each row's diff is its own tile's.
    @Test func theSameFileInTwoTiles() async throws {
        let route = Self.part("from the route", "apps/shop")
        let t = FakeTransport { _ in ok(route) }
        let changes = [Self.change("apps/orders", "main.go", 1, 1), Self.change("apps/shop", "main.go", 1, 1)]
        let whole = ChangeSet(id: "c1", files: FilesChanged(changes: changes, patch: FilesPatch(format: "git_patch", text: Self.part("orders", "apps/orders") + Self.part("shop", "apps/shop"), truncated: false), turn: 2))
        #expect(Set(whole.files.map(\.id)) == ["apps/orders/main.go", "apps/shop/main.go"])
        let loader = ReviewLoader(client: AgentClient(transport: t))
        let a = await loader.review(whole, file: whole.files[0], session: "s", live: true), b = await loader.review(whole, file: whole.files[1], session: "s", live: true)
        #expect(a.lines.last?.text == "orders" && b.lines.last?.text == "shop")
        #expect(await loader.loads == [])
        // the patch was cut before this one: the route, by the tile and its own path
        let cut = ChangeSet(id: "c2", files: FilesChanged(changes: changes, patch: FilesPatch(format: "git_patch", text: Self.part("one of them", "apps/orders"), truncated: true), turn: 2))
        let r = await loader.review(cut, file: cut.files[1], session: "s", live: true)
        #expect(r.lines.last?.text == "from the route")
        #expect(t.requests.last?.target == "/api/xbin/term/sessions/s/diff?turn=2&path=main.go&tile=apps/shop")
        // each tile's patch is cut by itself: the last file of the first one may be, though the second one's follows
        let first = ChangeSet(id: "c3", files: FilesChanged(changes: changes, patch: FilesPatch(format: "git_patch", text: Self.part("orders", "apps/orders") + Self.part("shop", "apps/shop"), truncated: true), turn: 2))
        #expect(await loader.review(first, file: first.files[0], session: "s", live: true).lines.last?.text == "from the route")
        #expect(await loader.review(first, file: first.files[0], session: "s3", live: false).cut)
        let gone = await loader.review(cut, file: cut.files[1], session: "s2", live: false)
        #expect(gone.note == ReviewLoader.notKept)
    }

    @Test func anEditIsFoundByItsWholePath() async throws {
        var t = ToolCall(id: "tool3", toolCallId: "c")
        t.content = [.diff(path: "/w/apps/shop/main.go", oldText: "a\n", newText: "b\n"), .diff(path: "/w/apps/orders/main.go", oldText: "a\n", newText: "c\n")]
        let set = try #require(ChangeSet(tool: t, tiles: Self.tiles))
        #expect(set.files.map(\.tile) == ["apps/shop", "apps/orders"] && set.files.map(\.path) == ["main.go", "main.go"])
        let loader = ReviewLoader(client: AgentClient(transport: FakeTransport()))
        let r = await loader.review(set, file: set.files[1], session: nil, live: false)
        #expect(r.lines.contains { $0.kind == .added && $0.text == "c" })
        #expect(try #require(ChangeSet(tool: t)).files.map(\.path) == ["/w/apps/shop/main.go", "/w/apps/orders/main.go"], "one tile: as it was")
    }

    @Test func whatEachTileChanged() {
        func turn(_ id: String, _ c: [FileChange]) -> TranscriptItem { .changes(TurnChanges(id: id, turn: 1, files: FilesChanged(changes: c))) }
        func call(_ id: String, _ c: [FileChange]) -> TranscriptItem {
            var t = ToolCall(id: id, toolCallId: id)
            t.files = FilesChanged(changes: c)
            return .tool(t)
        }
        var tally = TileTally()
        let a = Self.change("apps/orders", "a.go", 3, 1), b = Self.change("apps/shop", "b.go", 5, 0)
        tally.take([call("t1", [a]), turn("c1", [a, b]), call("t2", [Self.change("apps/orders", "a.go", 2, 2)])])
        #expect(tally.of("apps/orders") == { var l = TileTally.Lines(); l.files = ["a.go"]; l.added = 5; l.removed = 3; return l }(), "a turn's, then its running calls'")
        #expect(tally.of("apps/shop").added == 5 && tally.of("lab/stock").isEmpty)
        // the page with the first turn unloaded: it stays counted, the running calls' follow their turn's own word
        tally.take([turn("c2", [Self.change("apps/orders", "a.go", 2, 2)])])
        #expect(tally.of("apps/orders").added == 5 && tally.of("apps/shop").added == 5)
        // opened again with more tiles: a log of its own, whose first change may have an id this one had
        var next = tally.carried
        next.take([turn("c2", [Self.change("lab/stock", "x", 1, 0)])])
        #expect(next.of("apps/orders") == tally.of("apps/orders") && next.of("lab/stock").added == 1)
        #expect(next.carried.of("lab/stock").added == 1)
        tally.take([turn("c2", [Self.change("apps/orders", "a.go", 2, 2)])])
        #expect(tally.of("apps/orders").added == 5)
    }
}
