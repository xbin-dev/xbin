import Foundation
import Testing
@testable import XbinAgent

// The images an agent read (D398): the port against the web's own output
// (js-parity.json `media`), and what is the app's own — a picture's bytes
// leave the log as it is folded, live in a file while something refers to
// them, and never pass the store's limit.

/// A picture of `bytes` bytes that starts as a PNG of w × h.
func picture(_ bytes: Int, w: Int = 1600, h: Int = 900, seed: UInt8 = 0) -> Data {
    func be(_ n: Int) -> [UInt8] { [UInt8(n >> 24 & 255), UInt8(n >> 16 & 255), UInt8(n >> 8 & 255), UInt8(n & 255)] }
    var d = Data([0x89, 0x50, 0x4E, 0x47, 0x0D, 0x0A, 0x1A, 0x0A] + be(13) + Array("IHDR".utf8) + be(w) + be(h) + [8, 6, 0, 0, 0])
    d.append(Data(repeating: seed, count: max(0, bytes - d.count)))
    return d
}

/// A Claude Read of an image: the call and its answer, the picture in
/// content and — a log from before xbind dropped it — again in rawOutput.
func imageRead(_ seq: UInt64, _ id: String, _ d: Data, copy: Bool = false) -> [AgentEvent] {
    let b = JSONValue.string(d.base64EncodedString())
    var u = JSONObject([("id", .string(id)), ("status", "completed"), ("content", [["type": "content", "content": ["type": "image", "data": b, "mimeType": "image/png"]]])])
    if copy { u["rawOutput"] = [["type": "image", "source": ["type": "base64", "data": b]], ["type": "text", "text": "kept"]] }
    return [ev(seq, "tool.call", ["id": .string(id), "title": "Read a.png", "kind": "read", "status": "in_progress", "locations": [["path": "/w/apps/x/a.png"]]]),
            ev(seq + 1, "tool.update", .object(u))]
}

@Suite struct MediaParityTests {
    let p: JSONValue
    init() throws { p = try #require(try fixture("js-parity")["media"]) }

    @Test func words() throws {
        let w = try #require(p["words"]?.object)
        let mine: [String: String] = [
            "button": MediaWords.button, "buttonTitle": MediaWords.buttonTitle, "all": MediaWords.all, "own": MediaWords.own, "sub": MediaWords.sub,
            "older": MediaWords.older, "loading": MediaWords.loading, "notAll": MediaWords.notAll, "partial": MediaWords.partial, "noneHere": MediaWords.noneHere,
            "close": MediaWords.close, "newerImage": MediaWords.newerImage, "olderImage": MediaWords.olderImage, "actual": MediaWords.actual, "fit": MediaWords.fit,
            "goTo": MediaWords.goTo, "seen": MediaWords.seen, "unseen": MediaWords.unseen, "now": MediaWords.now, "path": MediaWords.path, "pathLong": MediaWords.pathLong, "other": MediaWords.other,
            "open": MediaWords.open, "gone": MediaWords.gone, "refused": MediaWords.refused, "goneVersion": MediaWords.goneVersion, "bad": MediaWords.bad, "show": MediaWords.show,
        ]
        #expect(mine == Dictionary(uniqueKeysWithValues: w.entries.map { ($0.key, $0.value.string ?? "") }))
        #expect(p["phrases"]?["of"]?.string == MediaWords.of(2, 7))
        for c in try #require(p["phrases"]?["readBy"]?.array) {
            let c = c.array ?? []
            #expect(MediaWords.readBy(c[0].string ?? "", c[1].string ?? "") == c[2].string)
        }
        for c in try #require(p["phrases"]?["subWho"]?.array) { #expect(MediaWords.subWho(c.array?[0].string ?? "") == c.array?[1].string) }
    }

    @Test func headsByTheirBytes() throws {
        let cases = try #require(p["heads"]?.array)
        #expect(cases.count > 14)
        for c in cases {
            let name = c["name"]?.string ?? "", want = c["out"]
            let got = ToolImage(base64: c["data"]?.string ?? "")
            #expect((got == nil) == (want?.isNull ?? true), "\(name)")
            guard let got else { continue }
            #expect(got.mime == want?["mime"]?.string, "\(name)")
            #expect(got.width == want?["w"]?.int && got.height == want?["h"]?.int, "\(name): \(got.width) × \(got.height)")
            #expect(got.bytes == want?["bytes"]?.int, "\(name)")
            #expect(got.facts == want?["facts"]?.array?.compactMap(\.string), "\(name)")
        }
        // a header that points past its end, or is all lengths, reads as unknown and never past the bytes
        for n in 0..<64 {
            var b: [UInt8] = [0xFF, 0xD8, 0xFF, 0xE1, 0, 40] + Array("Exif\0\0MM".utf8) + [0, 42, 0xFF, 0xFF, 0xFF, 0xF0]
            b += [UInt8](repeating: 0xFF, count: n)
            #expect(PictureHead(Data(b))?.mime == "image/jpeg")
        }
    }

    /// An image item by reference reads as the web reads it (D416).
    @Test func itemsByReference() throws {
        let cases = try #require(p["refs"]?.array)
        #expect(cases.count > 8)
        for c in cases {
            let item = try #require(c["item"]), name = item.compactString
            var images: [ToolImage] = [], other = 0
            switch ToolContent(json: item) {
            case .picture(let i): images = [i]
            case .otherPicture: other = 1
            default: break
            }
            #expect(images.map { [$0.ref?.ref ?? "", $0.mime] + $0.facts } == (c["facts"]?.array ?? []).map { f in
                [f["ref"]?.string ?? "", f["mime"]?.string ?? ""] + (f["facts"]?.array ?? []).compactMap(\.string)
            }, "\(name)")
            #expect(other == c["other"]?.int, "\(name)")
        }
    }

    /// A JPEG lies on its side for the EXIF orientations 5 to 8; one past 8 is no orientation.
    @Test func turnedByItsOrientation() {
        func jpeg(_ o: UInt8) -> Data {
            let exif: [UInt8] = Array("Exif\0\0MM".utf8) + [0, 42, 0, 0, 0, 8, 0, 1, 0x01, 0x12, 0, 3, 0, 0, 0, 1, 0, o, 0, 0, 0, 0, 0, 0]
            return Data([0xFF, 0xD8, 0xFF, 0xE1, 0, UInt8(exif.count + 2)] + exif + [0xFF, 0xC0, 0, 17, 8, 0, 90, 0, 160] + [UInt8](repeating: 0, count: 16))
        }
        for o in UInt8(0)...12 {
            let h = PictureHead(jpeg(o)), side = (5...8).contains(o)
            #expect(h?.width == (side ? 90 : 160) && h?.height == (side ? 160 : 90), "orientation \(o)")
        }
        #expect(PictureHead(jpeg(255))?.width == 160)
    }

    @Test func whenItWasRead() throws {
        let utc = try #require(TimeZone(identifier: "UTC")), at: Int64 = 1_766_400_000_000 // 2025-12-22 10:40
        #expect(MediaWords.time(at, now: Date(timeIntervalSince1970: 1_766_440_000), timeZone: utc) == "10:40")
        #expect(MediaWords.time(at, now: Date(timeIntervalSince1970: 1_766_500_000), timeZone: utc) == "Dec 22 10:40")
        #expect(MediaWords.time(0).isEmpty)
    }

    @Test func bytesAndPaths() throws {
        for c in try #require(p["bytes"]?.array) { #expect(ToolImage.bytesText(c.array?[0].int ?? -1) == c.array?[1].string) }
        for c in try #require(p["files"]?.array) {
            let path = c["path"]?.string ?? "", tile = c["tile"]?.string ?? ""
            #expect(Media.tileFile(path, tile: tile) == c["rel"]?.string, "\(path) in \(tile)")
            #expect(Media.shortName(path, tile: tile) == c["name"]?.string, "\(path) in \(tile)")
        }
    }

    @Test func aSessionsItems() throws {
        let s = try #require(p["session"]), tile = s["tile"]?.string ?? ""
        let t = AgentTranscript(events: try #require(s["events"]?.list(AgentEvent.self)))
        func same(_ got: [MediaItem], _ want: [JSONValue]) {
            #expect(got.count == want.count)
            for (g, w) in zip(got, want) {
                let key = w["key"]?.string ?? ""
                #expect(g.id.replacingOccurrences(of: "tool", with: "") == key)
                #expect(g.call == "tool" + (w["k"]?.string ?? "") && g.row == "tool" + (w["row"]?.string ?? ""), "\(key)")
                #expect(g.image?.sizeText == w["size"]?.string && g.image?.mime == w["mime"]?.string, "\(key)")
                #expect(g.path == w["path"]?.string && g.name == w["name"]?.string && g.standing.rawValue == w["standing"]?.string, "\(key)")
                #expect(g.who == w["who"]?.string && g.sub == w["sub"]?.bool && g.at == w["at"]?.int64 && g.from == w["from"]?.string, "\(key)")
            }
        }
        let own = Media.items(t.items, who: "Claude Code", tile: tile), child = Media.items(t.items, who: "Sub-agent: look", sub: true, from: "s2", tile: tile)
        same(own, s["items"]?.array ?? [])
        same(child, s["child"]?.array ?? [])
        var shelf = MediaShelf()
        shelf.put(own, live: true)
        shelf.put(child.map { var x = $0; x.at += 500; return x })
        #expect(shelf.items.map { $0.id.replacingOccurrences(of: "tool", with: "") } == s["shelf"]?.array?.compactMap(\.string))
        #expect(shelf.counts == (14, 6, 8))
        // the SVG said to be a PNG: counted, never a picture, and not "a path alone"
        let svg = try #require(t.items.compactMap { if case .tool(let c) = $0, c.toolCallId == "svg" { return c }; return nil }.first)
        #expect(svg.images.isEmpty && svg.otherImages == 1 && Media.path(of: svg).isEmpty && Media.shows(svg))
        let mixed = try #require(t.items.compactMap { if case .tool(let c) = $0, c.toolCallId == "mixed" { return c }; return nil }.first)
        #expect(mixed.images.count == 2 && mixed.otherImages == 1 && mixed.texts() == ["and a word"])
    }
}

@Suite struct PictureStoreTests {
    @Test func aPictureLeavesTheLog() throws {
        let store = PictureStore(), d = picture(200_000)
        var held: AgentEvent? = imageRead(1, "r", d, copy: true)[1].lifted(into: store)
        let json = held!.json.compactString
        #expect(json.utf8.count < 700, "the event holds no picture: \(json.utf8.count) bytes")
        #expect(json.contains("kept") && json.components(separatedBy: AgentEvent.takenOut).count == 3, "the copy in rawOutput too, and nothing else of it")
        guard case .toolUpdate(let u) = held!.payload, case .picture(let img)? = u.content?.first else { Issue.record("no picture"); return }
        #expect(img.held?.data() == d && img.sizeText == "1600 × 900")
        #expect(held!.lifted(into: store) == held!)
        let file = try #require(img.held?.file)
        #expect(FileManager.default.fileExists(atPath: file.path))
        _ = consume u
        held = nil
        withExtendedLifetime(img) {}
    }

    @Test func aFileGoesWithItsLastReference() throws {
        let store = PictureStore(), d = picture(100_000)
        var a: ToolImage? = ToolImage(data: d, store: store), b: ToolImage? = ToolImage(data: d, store: store)
        #expect(a == b && store.held == (100_000, 1), "the same picture is kept once")
        let file = try #require(a?.held?.file)
        a = nil
        #expect(b != nil && FileManager.default.fileExists(atPath: file.path))
        b = nil
        #expect(store.held == (0, 0) && !FileManager.default.fileExists(atPath: file.path))
        #expect(ToolImage(data: picture(1000), store: store)?.held?.file == nil, "a small one is held in memory")
    }

    @Test func pastTheLimitTheOldestGo() throws {
        let store = PictureStore(limit: 1 << 20)
        let all = (0..<10).compactMap { ToolImage(data: picture(256 << 10, seed: UInt8($0)), store: store) }
        #expect(store.held == (1 << 20, 4))
        #expect(all.map { $0.held?.data() != nil } == Array(repeating: false, count: 6) + Array(repeating: true, count: 4))
        // the same picture asked for again after it went is kept anew
        let again = ToolImage(data: picture(256 << 10, seed: 0), store: store)
        #expect(again?.held?.data() != nil && again == all[0])
    }

    @Test func manyThreadsKeepAndDrop() async {
        let store = PictureStore(limit: 2 << 20)
        await withTaskGroup(of: Void.self) { g in
            for t in 0..<16 { g.addTask { for k in 0..<60 { withExtendedLifetime(ToolImage(data: picture(64 << 10, seed: UInt8((t + k) % 40)), store: store)) {} } } }
        }
        #expect(store.held == (0, 0))
    }

    /// A page folded again gives the same rows; a whole session's pictures
    /// go when its window does.
    @Test func theWindowHoldsReferences() throws {
        let evs = (0..<6).flatMap { imageRead(UInt64($0) * 2 + 1, "r\($0)", picture(100_000 + $0, seed: 77)) }
        var w: AgentWindow? = AgentWindow(events: evs)
        #expect(w!.items == AgentWindow(events: evs).items)
        #expect(w!.events.allSatisfy { $0.json.compactString.utf8.count < 700 })
        #expect(w!.apply(late: evs) == w!.items, "the same events again change nothing")
        let files = Media.items(w!.items).compactMap { $0.image?.held?.file }
        #expect(files.count == 6 && files.allSatisfy { FileManager.default.fileExists(atPath: $0.path) })
        w = nil
        // (the store is the process's: a test beside this one may be in it, and then clears these up as it leaves. Asking it waits for that)
        _ = PictureStore.shared.held
        #expect(files.allSatisfy { !FileManager.default.fileExists(atPath: $0.path) })
    }

    @Test func theShelfKeepsWhatTheWindowLetGo() {
        func items(_ r: Range<Int>) -> [MediaItem] {
            Media.items(AgentWindow(events: r.flatMap { imageRead(UInt64($0) * 2 + 1, "r\($0)", picture(100_000, seed: UInt8(100 + $0))) }).items)
        }
        var s = MediaShelf(max: 450_000)
        let moved = s.put(items(0..<4), live: true)
        #expect(moved)
        let moved2 = s.put(items(0..<4), live: true)
        #expect(!moved2, "nothing moved")
        s.put(items(2..<4), live: true)
        #expect(s.items.map(\.call) == ["tool7", "tool5", "tool3", "tool1"], "newest first, the ones let go kept")
        s.put(items(2..<6), live: true)
        #expect(s.items.count == 6, "what the transcript holds takes none of the shelf's room")
        s.put(items(0..<8), live: true)
        #expect(s.items.count == 8, "…and stays past the limit")
        s.put(items(8..<10), live: true)
        #expect(s.items.map(\.call) == ["tool19", "tool17", "tool15", "tool13", "tool11", "tool9"], "past the limit the oldest not in the transcript go")
        var t = MediaShelf(max: 450_000)
        t.put(items(0..<6), live: true)
        t.put(items(6..<7))
        #expect(t.items.count == 7, "one read back beside a transcript larger than the limit stays")
    }
}

extension AgentWindow {
    /// The items after these events came again.
    func apply(late evs: [AgentEvent]) -> [TranscriptItem] {
        var w = self
        w.apply(events: evs)
        return w.items
    }
}
