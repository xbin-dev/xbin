import Foundation
import Testing
@testable import XbinCore

// Native code as packs, the app's side (D349; docs/native.md §Packs "What
// an app does with it"): SHA-256, the manifest, which request names which
// file, the store (checked bytes only, bounded, per workspace, kept across
// launches) and the library (the manifest once, only the missing files, a
// few at a time, 409 → the manifest again, anything else → by URL).

@Suite struct PackTests {
    @Test func sha256Vectors() {
        #expect(SHA256Hex.hex(Data()) == "e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855")
        #expect(SHA256Hex.hex(Data("abc".utf8)) == "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad")
        #expect(SHA256Hex.hex(Data("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq".utf8))
            == "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1")
        #expect(SHA256Hex.hex(Data(repeating: 0x61, count: 1_000_000)) == "cdc76e5c9914fb9281a1c7e284d73e67f1809a48a497200e046d39ccc7112cd0")
        #expect(SHA256Hex.isHash(SHA256Hex.hex(Data("x".utf8))) && !SHA256Hex.isHash("ABC") && !SHA256Hex.isHash(String(repeating: "g", count: 64)))
    }

    static func h(_ s: String) -> String { SHA256Hex.hex(Data(s.utf8)) }
    static let files = ["native.js": "import './model.js';\nexport {}\n", "model.js": "export const x = 1;\n",
                        "native/card.js": "export const card = 2;\n"]
    static let vendor = ["/vendor/xb-native.js": "export const xb = 3;\n"]

    static func manifestJSON(pack: String, files: [String: String] = PackTests.files) -> Data {
        var f: [String: JSONValue] = [:]
        for (p, b) in files { f[p] = ["h": .string(h(b)), "size": .int(Int64(b.utf8.count)), "type": "text/javascript; charset=utf-8"] }
        var v: [String: JSONValue] = [:]
        for (p, b) in vendor { v[p] = ["h": .string(h(b)), "size": .int(Int64(b.utf8.count)), "type": "text/javascript; charset=utf-8"] }
        f["../escape.js"] = ["h": .string(h("x")), "size": 1]
        f["bad-hash.js"] = ["h": "nothex", "size": 1]
        return JSONValue.object(["v": 1, "pack": .string(pack), "entry": "native.js", "screen": "native/card.js",
                                 "files": .object(f), "vendor": .object(v), "size": 1]).jsonData
    }

    @Test func manifestAndKeys() throws {
        let pack = Self.h("pack-1")
        let m = try #require(PackManifest(json: JSONValue(parsing: Self.manifestJSON(pack: pack))))
        #expect(m.pack == pack && m.entry == "native.js" && m.screen == "native/card.js")
        #expect(Set(m.files.keys) == ["native.js", "model.js", "native/card.js"], "a path out of the tile or a bad hash: left out")
        #expect(m.file(.vendor("/vendor/xb-native.js"))?.hash == Self.h(Self.vendor["/vendor/xb-native.js"]!))
        #expect(m.all.count == 4 && m.totalBytes > 0)
        #expect(PackManifest(json: ["v": 2, "pack": .string(pack)]) == nil && PackManifest(json: ["v": 1, "pack": "x"]) == nil)

        // which request names which file
        #expect(PackKey.of(serverPath: "/c/apps/shop/native.js", tile: "apps/shop") == .tile("native.js"))
        #expect(PackKey.of(serverPath: "/c/apps/shop/native/card.js", tile: "apps/shop") == .tile("native/card.js"))
        #expect(PackKey.of(serverPath: "/c/~tok123/apps/shop/model.js", tile: "apps/shop") == .tile("model.js"), "the asset-token plane")
        #expect(PackKey.of(serverPath: "/vendor/xb-native.js", tile: "apps/shop") == .vendor("/vendor/xb-native.js"))
        #expect(PackKey.of(serverPath: "/c/apps/shop/?native=1", tile: "apps/shop") == nil, "the document itself")
        #expect(PackKey.of(serverPath: "/c/apps/shop/x.js?v=2", tile: "apps/shop") == nil, "a query: by URL")
        #expect(PackKey.of(serverPath: "/c/apps/other/x.js", tile: "apps/shop") == nil)
        #expect(PackKey.of(serverPath: "/c/apps/shop2/x.js", tile: "apps/shop") == nil)
        #expect(PackKey.of(serverPath: "/api/apps/shop/count", tile: "apps/shop") == nil)
        #expect(PackKey.of(serverPath: "/c/apps/shop/a/../../b.js", tile: "apps/shop") == nil)

        #expect(PackRoute.manifestPath(tile: "apps/my shop") == "/c/apps/my%20shop/?native=pack")
        #expect(PackRoute.filePath(tile: "apps/shop", key: .tile("native/card.js"), hash: "ab") == "/c/apps/shop/native/card.js?h=ab")
        #expect(PackRoute.filePath(tile: "apps/shop", key: .vendor("/vendor/xb/vocab.js"), hash: "ab") == "/vendor/xb/vocab.js?h=ab")
        #expect(PackRoute.packsPath(tiles: ["apps/a", "apps/b+dev"]) == "/api/xbin/native/packs?tiles=apps%2Fa,apps%2Fb%2Bdev")
        #expect(PackRoute.packs(from: ["packs": ["apps/a": .string(pack), "apps/b": "bad"], "errors": ["apps/c": ["status": 403]]]) == ["apps/a": pack])
        #expect(PackRoute.pack(fromHeaders: ["x-xbin-native-pack": pack]) == pack && PackRoute.pack(fromHeaders: ["X-XBin-Native-Pack": "zz"]) == nil)
        #expect(PackRoute.isPackChanged(APIResponse(status: 409, body: Data("{\"error\":\"pack changed: …\",\"pack\":\"changed\"}".utf8))))
        #expect(!PackRoute.isPackChanged(APIResponse(status: 409, body: Data("{\"error\":\"other\"}".utf8))))
        let f = PackManifest.File(hash: pack, size: 10, type: "text/javascript; charset=utf-8")
        let hd = PackRoute.responseHeaders(f, requestHeaders: ["Origin": "null"])
        #expect(hd["Content-Type"] == "text/javascript; charset=utf-8" && hd["Access-Control-Allow-Origin"] == "null" && hd["ETag"] == "\"\(pack)\"")
        #expect(PackRoute.responseHeaders(f, requestHeaders: [:])["Access-Control-Allow-Origin"] == nil)
    }

    static func tempDir() -> URL {
        let u = FileManager.default.temporaryDirectory.appendingPathComponent("xbin-packs-\(UUID().uuidString)", isDirectory: true)
        return u
    }

    @Test func storeKeepsCheckedBytesOnlyBoundedAndAcrossLaunches() throws {
        let dir = Self.tempDir()
        defer { try? FileManager.default.removeItem(at: dir) }
        let s = PackStore(directory: dir, budget: PackStore.maxFile + 10)
        let pack = Self.h("p")
        let m = try #require(s.put(manifest: Self.manifestJSON(pack: pack)))
        #expect(s.missing(in: m).count == 4)
        // bytes that don't hash to their name are never kept
        #expect(throws: PackStore.PutError.self) { try s.put(blob: Data("evil".utf8), hash: Self.h("good")) }
        #expect(!s.has(Self.h("good")))
        for (_, b) in Self.files { try s.put(blob: Data(b.utf8), hash: Self.h(b)) }
        #expect(s.missing(in: m).map(\.key) == [.vendor("/vendor/xb-native.js")])
        s.setCurrentPack(pack, for: "apps/shop")
        s.save()

        // a new launch: the same store from the directory
        let again = PackStore(directory: dir, budget: PackStore.maxFile + 10)
        #expect(again.manifest(pack) == m && again.currentPack("apps/shop") == pack)
        #expect(again.blob(Self.h(Self.files["model.js"]!)) == Data(Self.files["model.js"]!.utf8))
        // a file that went bad on disk is forgotten, not served
        let bad = Self.h(Self.files["native.js"]!)
        try Data("changed on disk".utf8).write(to: dir.appendingPathComponent("blobs/\(bad.prefix(2))/\(bad)"))
        #expect(again.blob(bad) == nil && !again.has(bad))

        // bounded: least recently used out
        let small = PackStore(directory: nil, budget: PackStore.maxFile)
        let big = Data(repeating: 1, count: PackStore.maxFile / 2 + 1)
        let big2 = Data(repeating: 2, count: PackStore.maxFile / 2 + 1)
        try small.put(blob: big, hash: SHA256Hex.hex(big))
        try small.put(blob: big2, hash: SHA256Hex.hex(big2))
        #expect(!small.has(SHA256Hex.hex(big)) && small.has(SHA256Hex.hex(big2)) && small.bytes <= small.budget)

        again.removeAll()
        #expect(!FileManager.default.fileExists(atPath: dir.path))
    }

    /// A fake xbind: the manifest and files by hash, counting what it was asked.
    final class Server: @unchecked Sendable {
        let lock = NSLock()
        var files = PackTests.files
        var pack: String { PackTests.h(files.sorted { $0.key < $1.key }.map { $0.key + $0.value }.joined()) }
        var asked: [String] = []

        func handle(_ tile: String, _ path: String) -> APIResponse {
            lock.lock()
            defer { lock.unlock() }
            asked.append(path)
            if path.hasSuffix("?native=pack") { return APIResponse(status: 200, body: PackTests.manifestJSON(pack: pack, files: files)) }
            guard let q = path.range(of: "?h=") else { return APIResponse(status: 404) }
            let want = String(path[q.upperBound...])
            let file = String(path[..<q.lowerBound])
            let body: String? = file.hasPrefix("/vendor/") ? PackTests.vendor[file]
                : files[String(file.dropFirst("/c/apps/shop/".count))]
            guard let body else { return APIResponse(status: 404) }
            if PackTests.h(body) != want { return APIResponse(status: 409, body: Data("{\"error\":\"pack changed\",\"pack\":\"changed\"}".utf8)) }
            return APIResponse(status: 200, body: Data(body.utf8))
        }

        var count: Int { lock.lock(); defer { lock.unlock() }; return asked.count }
        func reset() { lock.lock(); asked = []; lock.unlock() }
    }

    @Test func libraryFetchesOnlyWhatIsMissing() async throws {
        let server = Server()
        let lib = PackLibrary(store: PackStore(directory: nil)) { tile, path in server.handle(tile, path) }
        let pack = server.pack
        #expect(await lib.documentNamed(pack, tile: "apps/shop") == false)
        // a module request: the manifest, then that file by hash
        let a = try #require(await lib.answer(tile: "apps/shop", pack: pack, key: .tile("model.js")))
        #expect(a.data == Data(Self.files["model.js"]!.utf8) && a.file.type.hasPrefix("text/javascript"))
        #expect(server.asked == ["/c/apps/shop/?native=pack", "/c/apps/shop/model.js?h=\(Self.h(Self.files["model.js"]!))"])
        // a file the manifest doesn't list: by URL
        #expect(await lib.answer(tile: "apps/shop", pack: pack, key: .tile("computed.js")) == nil)
        // the rest, a few at a time; then everything from the device
        server.reset()
        #expect(await lib.ensure(tile: "apps/shop", pack: pack))
        #expect(server.count == 3, "only the three missing files: \(server.asked)")
        server.reset()
        #expect(await lib.answer(tile: "apps/shop", pack: pack, key: .vendor("/vendor/xb-native.js")) != nil)
        let again = await lib.ensure(tile: "apps/shop", pack: pack)
        #expect(again && server.count == 0)
        let holds = await lib.holds(pack)
        let onDevice = await lib.documentNamed(pack, tile: "apps/shop")
        #expect(holds && onDevice)
    }

    @Test func libraryRefetchesTheManifestOn409() async throws {
        let server = Server()
        let lib = PackLibrary(store: PackStore(directory: nil)) { tile, path in server.handle(tile, path) }
        let old = server.pack
        // the manifest is fetched, then the tile is saved: model.js's old hash is a 409
        _ = await lib.answer(tile: "apps/shop", pack: old, key: .tile("native.js"))
        server.files["model.js"] = "export const x = 2;\n"
        let a = try #require(await lib.answer(tile: "apps/shop", pack: old, key: .tile("model.js")))
        #expect(a.data == Data("export const x = 2;\n".utf8), "the new manifest's file, never the old bytes under the new name")
        #expect(await lib.currentPack("apps/shop") == server.pack)
        // a whole pack whose file changed under it: one more manifest, then complete
        let mid = server.pack
        server.files["native/card.js"] = "export const card = 9;\n"
        server.reset()
        #expect(await lib.ensure(tile: "apps/shop", pack: mid))
        #expect(server.asked.filter { $0.hasSuffix("?native=pack") }.count == 1, "the manifest again, once: \(server.asked)")
        #expect(await lib.holds(server.pack))
    }

    @Test func libraryPreloadsAScreen() async throws {
        let server = Server()
        let lib = PackLibrary(store: PackStore(directory: nil)) { tile, path in server.handle(tile, path) }
        let pack = server.pack
        await lib.preload(tiles: ["apps/shop", "apps/web"]) { path in
            #expect(path == "/api/xbin/native/packs?tiles=apps%2Fshop,apps%2Fweb")
            return APIResponse(status: 200, body: JSONValue.object(["packs": ["apps/shop": .string(pack)],
                                                                   "errors": ["apps/web": ["status": 404, "error": "no native"]]]).jsonData)
        }
        let held = await lib.holds(pack)
        let current = await lib.currentPack("apps/shop")
        #expect(held && current == pack)
        server.reset()
        await lib.preload(tiles: ["apps/shop"]) { _ in APIResponse(status: 200, body: JSONValue.object(["packs": ["apps/shop": .string(pack)]]).jsonData) }
        #expect(server.count == 0, "a pack the device holds whole costs nothing more")
    }
}
