import Foundation
@testable import XbinAgent

/// An xbind as D416 describes it, over a log whose events carry their
/// pictures: with `images=ref` a picture goes as its facts and a reference,
/// `bytes=` ends a page by weight, `GET …/image` answers copies and pictures.
/// `old`: one before that, which ignores all three. It counts what it sent.
final class SlowXbind: AgentTransport, @unchecked Sendable {
    private let lock = NSLock()
    private var evs: [AgentEvent]
    private var _sent: [(request: HTTPRequest, bytes: Int)] = []
    private var follower: AsyncThrowingStream<Data, any Error>.Continuation?
    private var asking = 0
    private var _begun: [String] = []
    private var _most = 0
    private var gate: CheckedContinuation<Void, Never>?
    private var held: [CheckedContinuation<Void, Never>] = []
    private var holding = false
    let old: Bool
    /// Answers for pictures in place of the picture (a status), by reference.
    var refuse: [String: Int] = [:]
    /// The session ended: its routes are gone, its history is there.
    var over = false

    init(_ e: [AgentEvent], old: Bool = false) { (evs, self.old) = (e, old) }

    var all: [AgentEvent] { lock.withLock { evs } }
    var sent: [(request: HTTPRequest, bytes: Int)] { lock.withLock { _sent } }
    var bytes: Int { sent.reduce(0) { $0 + $1.bytes } }
    /// Requests as "path-tail?query", without `images=ref` where it belongs (one that lacks it says so).
    var asked: [String] {
        sent.map { s in
            let q = s.request.query.filter { $0.0 != "images" }.map { "\($0.0)=\($0.1)" }.joined(separator: "&")
            let events = s.request.path.hasSuffix("/events") && s.request.q("images") != "ref"
            return (s.request.path.contains("/agent/history/") ? "past " : "") + (s.request.path.split(separator: "/").last.map(String.init) ?? "")
                + "?" + q + (events ? " WITH ITS PICTURES" : "")
        }
    }
    /// The references of the picture requests, in the order they came.
    var begun: [String] { lock.withLock { _begun } }
    /// The most picture requests open at one time.
    var most: Int { lock.withLock { _most } }
    var open: Int { lock.withLock { asking } }

    /// Picture requests wait from here on, until ``release()``.
    func hold() { lock.withLock { holding = true } }
    func release() {
        let h: [CheckedContinuation<Void, Never>] = lock.withLock { holding = false; defer { held = [] }; return held }
        h.forEach { $0.resume() }
    }

    /// Logs events; the open follow stream carries them.
    func log(_ e: [AgentEvent]) {
        let f = lock.withLock { evs += e; return follower }
        for x in e { count(HTTPRequest(method: "LIVE", path: "/follow/events", query: [("images", "ref")]), line(x), f) }
    }

    /// The follow stream ends as a cut connection does.
    func cut() { lock.withLock { let f = follower; follower = nil; return f }?.finish(throwing: URLError(.networkConnectionLost)) }

    private func count(_ r: HTTPRequest, _ d: Data, _ f: AsyncThrowingStream<Data, any Error>.Continuation?) {
        lock.withLock { _sent.append((r, d.count)) }
        f?.yield(d)
    }

    private func line(_ e: AgentEvent) -> Data { wire(e, !old).data + Data([0x0A]) }

    /// An event as it is sent.
    private func wire(_ e: AgentEvent, _ byRef: Bool) -> JSONValue {
        guard byRef, let list = e.data["content"]?.array, var d = e.data.object, var o = e.json.object else { return e.json }
        var i = 0
        d["content"] = .array(list.map { it in
            guard let data = it["content"]?["data"]?.string else { return it }
            defer { i += 1 }
            guard let img = ToolImage(base64: data) else { return ["type": "content", "content": ["type": "image", "mimeType": "", "other": true]] }
            return ["type": "content", "content": ["type": "image", "mimeType": .string(img.mime), "ref": .string("\(e.seq).\(i)"),
                                                  "bytes": .number(Double(img.bytes)), "w": .number(Double(img.width)), "h": .number(Double(img.height))]]
        })
        o["data"] = .object(d)
        return .object(o)
    }

    private func answer(_ r: HTTPRequest) -> HTTPResponse {
        let evs = all
        let past = r.path.contains("/agent/history/")
        if over, !past { return XbinAgentTests.refuse(404, "no such session") }
        if r.path.hasSuffix("/image") {
            let ref = r.q("ref") ?? "", at = ref.split(separator: ".").compactMap { UInt64($0) }
            if let s = refuse[ref], s != 422 || r.q("w") != nil { return XbinAgentTests.refuse(s, "no") }
            guard at.count == 2, let e = evs.first(where: { $0.seq == at[0] }) else { return XbinAgentTests.refuse(404, "no such event") }
            let images = (e.data["content"]?.array ?? []).compactMap { $0["content"]?["data"]?.string }.compactMap { Data(base64Encoded: $0) }
            guard Int(at[1]) < images.count else { return XbinAgentTests.refuse(404, "no such image") }
            if let w = r.q("w").flatMap(Int.init) { return HTTPResponse(status: 200, body: picture(w * 30, w: w, h: w * 9 / 16, seed: UInt8(at[0] % 200))) }
            return HTTPResponse(status: 200, body: images[Int(at[1])])
        }
        guard r.path.hasSuffix("/events") else { return ok(#"{"ok":true}"#) }
        let byRef = !old && r.q("images") == "ref"
        var o: JSONObject
        if let s = r.q("since").flatMap(UInt64.init) {
            let list = evs.filter { $0.seq > s }
            o = JSONObject([("events", .array(list.map { wire($0, byRef) })), ("next", .number(Double(list.last?.seq ?? s))), ("truncated", false)])
        } else {
            let pager = Pager(events: evs), before = r.q("before").flatMap(UInt64.init) ?? 0
            var limit = r.q("limit").flatMap(Int.init) ?? 200
            let most = old ? 0 : r.q("bytes").flatMap(Int.init) ?? 0
            var page = pager.page(before: before, limit: limit)
            while most > 0, limit > 1 {
                let list = page["events"]?.list(AgentEvent.self) ?? []
                if list.reduce(0, { $0 + wire($1, byRef).data.count }) <= most { break }
                limit = min(limit, list.count) / 2 // (a shorter page: the cut before is close enough here)
                page = pager.page(before: before, limit: max(1, limit))
            }
            o = page.object ?? JSONObject()
            o["events"] = .array((page["events"]?.list(AgentEvent.self) ?? []).map { wire($0, byRef) })
        }
        if past { o["meta"] = ["id": "s", "cwd": "apps/x", "provider": "fake"] }
        return ok(.object(o))
    }

    func send(_ r: HTTPRequest) async throws -> HTTPResponse {
        let image = r.path.hasSuffix("/image")
        if image {
            lock.withLock { _begun.append(r.q("ref") ?? ""); asking += 1; _most = max(_most, asking) }
            await withCheckedContinuation { c in
                let now = lock.withLock { if holding { held.append(c) }; return !holding }
                if now { c.resume() }
            }
        }
        let a = answer(r)
        lock.withLock { _sent.append((r, a.body.count)); if image { asking -= 1 } }
        try Task.checkCancellation()
        return a
    }

    func stream(_ r: HTTPRequest) async throws -> AsyncThrowingStream<Data, any Error> {
        if r.path.hasSuffix("/image") {
            let a = try await send(r)
            guard a.status == 200 else { throw AgentAPIError(a) }
            return AsyncThrowingStream { c in
                var i = 0
                while i < a.body.count {
                    c.yield(a.body.subdata(in: i..<min(a.body.count, i + (64 << 10))))
                    i += 64 << 10
                }
                c.finish()
            }
        }
        if over { throw AgentAPIError(status: 404, message: "no such session") }
        let since = r.q("since").flatMap(UInt64.init) ?? 0
        let (s, c) = AsyncThrowingStream<Data, any Error>.makeStream()
        let backlog = lock.withLock { follower = c; _sent.append((r, 0)); return evs.filter { $0.seq > since } }
        for e in backlog { count(HTTPRequest(method: "LIVE", path: "/follow/events", query: [("images", "ref")]), line(e), c) }
        return s
    }
}

/// A conversation whose every `each`th turn looked at a picture of `bytes`.
func pictureLog(turns: Int, each: Int = 4, bytes: Int = 200_000) -> [AgentEvent] {
    var out: [AgentEvent] = [], seq: UInt64 = 0
    for e in longLog(turns: turns) {
        seq += 1
        out.append(ev(seq, e.type, e.data))
        guard e.type == "tool.update", e.data["status"]?.string == "completed" else { continue }
        let k = UInt64(out.count)
        guard out.count { $0.type == "tool.update" && $0.data["status"]?.string == "completed" } % each == 0 else { continue }
        out += imageRead(seq + 1, "r\(k)", picture(bytes, seed: UInt8(k % 200)))
        seq += 2
    }
    return out
}
