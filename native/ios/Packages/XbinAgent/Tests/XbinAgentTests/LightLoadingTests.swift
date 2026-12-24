import Foundation
import Testing
@testable import XbinAgent

// A long conversation with pictures on a slow link (D416): what is asked, in
// which order, and how much of it comes. Against a fake that keeps to the
// contract (SlowXbind); nothing here reads a clock.

@Suite struct PictureReferenceTests {
    /// Both forms of an item say the same of a picture; the new one says it
    /// without the bytes, and knows whose log it is in.
    @Test func bothFormsReadTheSame() throws {
        let evs = imageRead(1, "r", picture(100_000, w: 1600, h: 900))
        let old = AgentWindow(events: evs)
        let page = try #require(EventsPage(json: ["events": [evs[0].json, j(#"""
        {"seq": 2, "ts": 200, "type": "tool.update", "data": {"id": "r", "status": "completed", "content": [
          {"type": "content", "content": {"type": "image", "mimeType": "image/png", "ref": "2.0", "bytes": 100000, "w": 1600, "h": 900}}]}}
        """#)]], session: "s1"))
        let new = AgentWindow(events: page.events)
        func image(_ w: AgentWindow) -> ToolImage? { Media.items(w.items).first?.image }
        let a = try #require(image(old)), b = try #require(image(new))
        #expect(a.held != nil && a.ref == nil && b.held == nil)
        #expect(b.ref == PictureRef(session: "s1", ref: "2.0"))
        #expect(a.facts == b.facts && a.sizeText == b.sizeText && b.facts == ["PNG", "1600 × 900", "98 KB"])
        #expect(Media.items(old.items).map(\.id) == Media.items(new.items).map(\.id))
        #expect(a.name != b.name && b.name == "s1/2.0")
        // the same page read again: the same rows, so nothing is drawn anew
        #expect(AgentWindow(events: page.events).items == new.items)
        // from history, and from the socket
        #expect(image(AgentWindow(events: page.events.map { AgentEvent(json: $0.json)!.named(session: "h", past: true) }))?.ref == PictureRef(session: "h", past: true, ref: "2.0"))
        let hub = try #require(SessionHubEvent(json: ["type": "session", "topic": "session.s9", "data": page.events[1].json]))
        guard case .toolUpdate(let u) = hub.event.payload, case .picture(let p)? = u.content?.first else { Issue.record("no picture"); return }
        #expect(p.ref?.session == "s9")
    }

    /// What is no picture drawn here is counted, never drawn; facts that
    /// make no sense read as not known.
    @Test func othersAndNonsense() {
        func item(_ s: String) -> ToolContent { ToolContent(json: ["type": "content", "content": j(s)]) }
        #expect(item(#"{"type":"image","mimeType":"","other":true}"#) == .otherPicture(mimeType: ""))
        #expect(item(#"{"type":"image","mimeType":"image/png","ref":""}"#) == .otherPicture(mimeType: "image/png"))
        #expect(item(#"{"type":"image","mimeType":"image/svg+xml","ref":"4.0"}"#) == .otherPicture(mimeType: "image/svg+xml"))
        guard case .picture(let p) = item(#"{"type":"image","mimeType":"image/gif","ref":"4.1","bytes":-3,"w":-5,"h":20}"#) else { Issue.record("no picture"); return }
        #expect(p.bytes == 0 && p.width == 0 && p.height == 0 && p.facts == ["GIF"])
        // one that stands in the list by itself
        let bare = ToolContent(json: j(#"{"type":"image","mimeType":"image/png","ref":"4.0","bytes":9,"w":5,"h":20}"#))
        guard case .picture(let q) = bare else { Issue.record("no picture"); return }
        #expect(q.ref?.ref == "4.0" && ToolContent(json: j(#"{"type":"image","mimeType":"","other":true}"#)) == .otherPicture(mimeType: ""))
        // text left where base64 was is text
        #expect(ToolCallUpdate(json: j(#"{"id":"a","rawOutput":"(40960 bytes not sent)"}"#))?.rawOutput == "(40960 bytes not sent)")
    }
}

@Suite struct LightFeedTests {
    /// The first page is small and holds no picture's bytes; the page before
    /// it is another request; everything asks for references.
    @Test func theFirstPageIsSmall() async throws {
        let x = SlowXbind(pictureLog(turns: 200))
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s")
        await feed.catchUp()
        #expect(x.asked == ["events?limit=60&bytes=131072"])
        #expect(x.bytes < 131_072 + 4096, "\(x.bytes) bytes")
        let w = await feed.window
        #expect(w.hasOlder && w.items.last != nil && w.lastSeq == x.all.last?.seq)
        #expect(Media.items(w.items).contains { $0.image?.ref != nil })
        #expect(await feed.loadOlder())
        #expect(x.asked.last == "events?before=\(w.firstSeq)&limit=200&bytes=262144")
        #expect(x.bytes < 131_072 + 262_144 + 8192, "\(x.bytes) bytes with the page before it")
        // the rows that were there are the same rows: their ids and what they hold
        let more = await feed.window
        #expect(Array(more.items.suffix(w.items.count)) == w.items)
    }

    /// A page by weight can hold a status alone, the card before it heavier
    /// than a page: the page with that card is asked for at once, and what
    /// is published meanwhile says there is more above.
    @Test func aPageWithNothingToReadBringsTheOneBefore() async throws {
        let heavy = longLog(turns: 6) + [ev(68, "tool.call", ["id": "big", "title": "cat log", "kind": "execute", "status": "completed", "output": .string(String(repeating: "x", count: 200_000))]),
                                         ev(69, "status", ["status": "idle"])]
        let t = FakeTransport { r in
            let before = r.q("before").flatMap(UInt64.init) ?? 0
            var p = Pager(events: heavy).page(before: before, limit: before == 0 ? 1 : 20).object!
            if before == 0 { // cut after the heavy card
                p["events"] = .array([heavy.last!.json])
                p["nextBefore"] = 69
                p["hasOlder"] = true
            }
            return ok(.object(p))
        }
        let feed = AgentSessionFeed(client: AgentClient(transport: t), sessionID: "s")
        let seen = Task { () -> [Bool] in
            var out: [Bool] = []
            for await w in await feed.updates() where w.isOpen { out.append(w.items.isEmpty && !w.hasOlder); if !w.items.isEmpty { return out } }
            return out
        }
        await feed.openTail()
        #expect(t.requests.map { $0.q("before") ?? "" } == ["", "69"])
        #expect(await feed.window.items.count > 1)
        #expect(await seen.value.allSatisfy { !$0 }, "never empty with nothing above")
    }

    /// An older xbind ignores all of it: its pictures are read as ever.
    @Test func anOlderXbindStillReads() async throws {
        let x = SlowXbind(pictureLog(turns: 20), old: true)
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s")
        await feed.catchUp()
        let images = Media.items(await feed.window.items).compactMap(\.image)
        #expect(!images.isEmpty && images.allSatisfy { $0.held?.data()?.count == 200_000 })
    }

    /// Each live event comes once, on the stream, by reference.
    @Test func eachLiveEventComesOnce() async throws {
        let x = SlowXbind(pictureLog(turns: 10))
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s", sleep: { _ in })
        let run = Task { await feed.run() }
        #expect(await eventually { await feed.followState == .live })
        let base = x.all.last!.seq
        x.log(imageRead(base + 1, "live", picture(1 << 20)))
        #expect(await eventually { await feed.window.lastSeq == base + 2 })
        #expect(x.asked == ["events?limit=60&bytes=131072", "events?since=\(base - 1)&follow=1"] + Array(repeating: "events?", count: 3),
                "the page, the stream, the event it is asked from and two more: \(x.asked)")
        #expect(x.sent.suffix(2).reduce(0) { $0 + $1.bytes } < 1000)
        #expect(Media.items(await feed.window.items).last?.image?.ref == PictureRef(session: "s", ref: "\(base + 2).0"))
        run.cancel()
        x.cut()
        _ = await run.value
    }

    /// A stream that drops goes on from the cursor; the app in front again
    /// (`reconnect`) opens it anew at once, whatever the old one looks like.
    @Test func goesOnWhereItWas() async throws {
        let x = SlowXbind(pictureLog(turns: 10))
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s", sleep: { _ in })
        let run = Task { await feed.run() }
        #expect(await eventually { await feed.followState == .live })
        let base = x.all.last!.seq
        x.cut()
        x.log([ev(base + 1, "message.delta", j(#"{"role":"user","text":"while away"}"#))])
        #expect(await eventually { await feed.window.lastSeq == base + 1 })
        let streams = x.sent.count { $0.request.q("follow") == "1" }
        #expect(streams == 2)
        await feed.reconnect()
        #expect(await eventually { x.sent.count { $0.request.q("follow") == "1" } == 3 })
        x.log([ev(base + 2, "message.delta", j(#"{"role":"agent","text":"here"}"#))])
        #expect(await eventually { await feed.window.lastSeq == base + 2 })
        let ids = await feed.window.items.map(\.id)
        #expect(ids == AgentTranscript(events: x.all).items.map(\.id).suffix(ids.count))
        run.cancel()
        x.cut()
        _ = await run.value
    }

    /// The night's work is not streamed: past a page's weight the stream is
    /// let go and the tail page read; the reader is at its end again.
    @Test func aNightsWorkComesAsItsLastPage() async throws {
        let x = SlowXbind(longLog(turns: 5))
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s", sleep: { _ in })
        let run = Task { await feed.run() }
        #expect(await eventually { await feed.followState == .live })
        let base = x.all.last!.seq
        let long = String(repeating: "word ", count: 2000)
        let night = longLog(turns: 400).map { e in
            ev(base + e.seq, e.type, e.type == "message.delta" ? ["role": "agent", "text": .string(long), "messageId": .string("n\(e.seq)")] : e.data)
        }
        x.log(night)
        #expect(await eventually { await feed.window.lastSeq == base + UInt64(night.count) })
        #expect(await eventually { await feed.followState == .live })
        let w = await feed.window
        #expect(w.hasOlder && w.segmentCount == 1 && w.firstSeq > base + 1, "it starts over from the tail page")
        #expect(x.asked.contains("events?limit=60&bytes=131072") && x.asked.filter { $0.contains("follow") }.count >= 2)
        run.cancel()
        x.cut()
        _ = await run.value
        // a reader up in the text keeps their place: everything comes, in order
        let y = SlowXbind(longLog(turns: 5))
        let up = AgentSessionFeed(client: AgentClient(transport: y), sessionID: "s", sleep: { _ in })
        let run2 = Task { await up.run() }
        #expect(await eventually { await up.followState == .live })
        await up.setAtBottom(false)
        let first = await up.window.items.first?.id
        y.log(night)
        #expect(await eventually { await up.window.lastSeq == base + UInt64(night.count) })
        #expect(await up.window.items.first?.id == first && y.asked.count { $0.contains("follow") } == 1)
        run2.cancel()
        y.cut()
        _ = await run2.value
    }

    @Test func aFloodIsABurstNotADaysWork() {
        let t0 = ContinuousClock.now
        var f = AgentSessionFeed.Flood(limit: 100_000, at: t0)
        for i in 0..<60 { f.took(10_000, at: t0 + .seconds(i)) }
        #expect(!f.over, "600 KB in a minute is an agent at work")
        for _ in 0..<12 { f.took(10_000, at: t0 + .seconds(60)) }
        #expect(f.over)
    }

    /// The directory's word that the session moved, with nothing on the
    /// stream: it is opened anew. A word the stream has overtaken does nothing.
    @Test func aStreamHeldUpIsFoundOut() async throws {
        let x = SlowXbind(longLog(turns: 3))
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s", sleep: { _ in })
        let run = Task { await feed.run() }
        #expect(await eventually { await feed.followState == .live })
        @Sendable func streams() -> Int { x.sent.count { $0.request.q("follow") == "1" } }
        await feed.told(status: .idle)
        #expect(streams() == 1, "it is idle here too")
        await feed.told(status: .running)
        #expect(await eventually { streams() == 2 })
        run.cancel()
        x.cut()
        _ = await run.value
    }

    /// A past session comes a page at a time too.
    @Test func aPastSessionComesInPages() async throws {
        let x = SlowXbind(pictureLog(turns: 100))
        x.over = true
        let feed = AgentSessionFeed(client: AgentClient(transport: x), sessionID: "s", past: true)
        await feed.run()
        #expect(x.asked == ["past events?limit=60&bytes=131072"])
        #expect(await feed.ended)
        #expect(await feed.meta?.cwd == "apps/x")
        #expect(await feed.window.hasOlder)
        #expect(Media.items(await feed.window.items).allSatisfy { $0.image?.ref?.past == true })
        while await feed.loadOlder() {}
        #expect(await feed.window.items.map(\.id) == AgentTranscript(events: x.all).items.map(\.id))
        #expect(x.asked.allSatisfy { $0.hasPrefix("past events?") && !$0.contains("WITH") })
    }
}

@MainActor
@Suite struct PictureLoaderTests {
    func images(_ x: SlowXbind) -> [ToolImage] {
        Media.items(AgentWindow(events: x.all.map { e in
            // as this xbind would send them
            guard e.type == "tool.update", let n = e.data["content"]?.array?.count else { return e }
            return AgentEvent(json: ["seq": .number(Double(e.seq)), "type": "tool.update", "data": ["id": e.data["id"]!, "status": "completed", "content": .array((0..<n).map { i in
                ["type": "content", "content": ["type": "image", "mimeType": "image/png", "ref": .string("\(e.seq).\(i)"), "bytes": 200_000, "w": 1600, "h": 900]]
            })]])!.named(session: "s")
        }).items).compactMap(\.image)
    }

    func xbind(_ n: Int) -> SlowXbind { SlowXbind((0..<n).flatMap { imageRead(UInt64($0) * 2 + 1, "r\($0)", picture(200_000, seed: UInt8($0))) }) }

    @Test func widths() {
        #expect(PictureLoader.width(points: 46, scale: 3) == 128, "a row's thumbnail")
        #expect(PictureLoader.width(points: 165, scale: 3) == 256 && PictureLoader.width(points: 190, scale: 2) == 512, "a gallery's cell")
        #expect(PictureLoader.width(points: 340, scale: 3) == 512, "an opened card on a phone")
        #expect(PictureLoader.width(points: 20, scale: 1) == 64 && PictureLoader.width(points: 900, scale: 2) == 512, "never more: the large view reads the picture itself")
    }

    /// Forty boxes at once: three on their way at a time, each picture once,
    /// and what forty copies weigh, not what forty pictures do.
    @Test func threeAtATime() async throws {
        let x = xbind(40), l = PictureLoader(client: AgentClient(transport: x)), all = images(x)
        #expect(all.count == 40)
        x.hold()
        let tasks = all.map { i in Task { try await l.copy(i, width: 256) } } + all.prefix(5).map { i in Task { try await l.copy(i, width: 256) } }
        #expect(await eventually { x.open == 3 })
        x.release()
        for t in tasks { _ = try await t.value }
        #expect(x.most == 3 && x.sent.count == 40 && Set(x.begun.prefix(3)) == ["2.0", "4.0", "6.0"], "the first three boxes first")
        #expect(x.bytes < 40 * 10_000, "\(x.bytes) bytes")
        // what is here is not asked for again: the same width, a narrower box; a wider one is
        #expect(l.kept(all[0], width: 128) != nil && l.kept(all[0], width: 512) == nil && l.best(all[0]) != nil)
        _ = try await l.copy(all[0], width: 128)
        #expect(x.sent.count == 40)
        _ = try await l.copy(all[0], width: 512)
        #expect(x.sent.count == 41)
    }

    /// A box that scrolled away before its turn costs nothing.
    @Test func whatScrolledAwayIsNotAskedFor() async throws {
        let x = xbind(12), l = PictureLoader(client: AgentClient(transport: x)), all = images(x)
        x.hold()
        let tasks = all.map { i in Task { try await l.copy(i, width: 256) } }
        #expect(await eventually { x.open == 3 })
        for t in tasks[3..<10] { t.cancel() }
        for t in tasks[3..<10] { await #expect(throws: CancellationError.self) { _ = try await t.value } }
        x.release()
        for i in [0, 1, 2, 10, 11] { _ = try await tasks[i].value }
        #expect(x.sent.map { $0.request.q("ref") ?? "" }.sorted() == ["2.0", "4.0", "6.0", "22.0", "24.0"].sorted())
    }

    /// The picture itself: only when asked, its part said as it comes, and it serves every box from then on.
    @Test func thePictureItself() async throws {
        let x = xbind(2), l = PictureLoader(client: AgentClient(transport: x)), i = images(x)[0]
        _ = try await l.copy(i, width: 256)
        #expect(!l.hasWhole(i))
        var parts: [Double] = []
        let b = try await l.whole(i) { parts.append($0) }
        #expect(b.count == 200_000 && b.data() == picture(200_000, seed: 0) && l.hasWhole(i))
        #expect(await eventually { @MainActor in parts.last == 1 })
        #expect(parts.count == 4 && parts == parts.sorted())
        #expect(x.asked == ["image?ref=2.0&w=256", "image?ref=2.0"])
        _ = try await l.whole(i)
        #expect(l.best(i) === l.kept(i, width: 2048) && x.sent.count == 2)
    }

    /// No copy to be had, gone, and a session that ended: said, and not asked again.
    @Test func refusals() async throws {
        let x = xbind(4), l = PictureLoader(client: AgentClient(transport: x), sleep: { _ in }), all = images(x)
        x.refuse = ["2.0": 422, "4.0": 410]
        for _ in 0..<2 {
            await #expect(throws: PictureProblem.noCopy) { _ = try await l.copy(all[0], width: 256) }
            await #expect(throws: PictureProblem.gone) { _ = try await l.copy(all[1], width: 256) }
        }
        #expect(x.sent.count == 2)
        _ = try await l.whole(all[0]) // …opened large, the picture itself is read
        #expect(x.sent.count == 3)
        x.over = true
        _ = try await l.copy(all[2], width: 256)
        #expect(x.asked.suffix(2) == ["image?ref=6.0&w=256", "past image?ref=6.0&w=256"])
        _ = try await l.whole(all[2])
        #expect(x.asked.last == "past image?ref=6.0", "the session is known to be over")
        // the server in trouble: three tries, then said; the next box asks anew
        x.refuse["8.0"] = 503
        let before = x.sent.count
        await #expect(throws: PictureProblem.unreached) { _ = try await l.copy(all[3], width: 512) }
        #expect(x.sent.count == before + 3)
        x.refuse["8.0"] = nil
        _ = try await l.copy(all[3], width: 512)
    }

    /// What came goes with the loader, and its oldest past the limit.
    @Test func nothingOutlivesTheScreen() async throws {
        let x = xbind(4), store = PictureStore()
        var l: PictureLoader? = PictureLoader(client: AgentClient(transport: x), store: store, keep: 450_000)
        let all = images(x)
        for i in all { _ = try await l!.whole(i) }
        #expect(store.held == (400_000, 2))
        #expect(!l!.hasWhole(all[1]) && l!.hasWhole(all[2]))
        l = nil
        #expect(store.held == (0, 0))
    }

    /// One whose file went because the store was full is asked for again: xbind has it still.
    @Test func whatTheStoreLetGoIsAskedForAgain() async throws {
        let x = xbind(2), store = PictureStore(limit: 300_000), l = PictureLoader(client: AgentClient(transport: x), store: store), all = images(x)
        _ = try await l.whole(all[0])
        _ = try await l.whole(all[1]) // (past the limit: the first's file goes)
        #expect(l.best(all[0]) == nil && l.best(all[1]) != nil)
        #expect(try await l.whole(all[0]).data()?.count == 200_000)
        #expect(x.sent.count == 3)
    }

    /// An older xbind's picture is here: nothing is asked for.
    @Test func whatIsHereIsNotAskedFor() async throws {
        let x = xbind(1), l = PictureLoader(client: AgentClient(transport: x))
        let i = try #require(ToolImage(data: picture(50_000)))
        #expect(try await l.copy(i, width: 128) === i.held)
        #expect(try await l.whole(i) === i.held && l.kept(i, width: 2048) === i.held && l.hasWhole(i) && x.sent.isEmpty)
    }

    /// The gallery's items by reference weigh nothing on the shelf.
    @Test func theShelfKeepsReferences() {
        let evs = xbind(30)
        var s = MediaShelf(max: 100_000)
        let list = images(evs).enumerated().map { n, i in
            MediaItem(id: "tool\(n):0", call: "tool\(n)", row: "tool\(n)", image: i, path: "a.png", name: "a.png", standing: .seen, who: "", sub: false, at: Int64(n + 1), from: "", index: 0)
        }
        s.put(list, live: true)
        s.put([], live: true)
        #expect(s.items.count == 30)
    }
}
