import Foundation

// A picture of a session's log, by its reference (D416; docs/protocol/agents.md
// §A picture): xbind answers its bytes, or a copy at most so wide.

extension AgentClient {
    private func picturePath(_ r: PictureRef) -> String {
        (r.past ? "/agent/history/" + seg(r.session) : sessionPath(r.session)) + "/image"
    }

    /// `GET …/image?ref=&w=` — a copy at most `width` pixels wide. 422: xbind
    /// can't make one; 404 no such event or image; 410 it isn't kept any more.
    func copy(of r: PictureRef, width: Int) async throws -> Data {
        let res = try await transport.send(HTTPRequest(method: "GET", path: prefix + picturePath(r), query: [("ref", r.ref), ("w", String(width))],
                                                       headers: ["Accept": "image/*"]))
        guard (200..<300).contains(res.status) else { throw AgentAPIError(res) }
        return res.body
    }

    /// `GET …/image?ref=` — the picture itself; `got`: the bytes so far, as they come.
    func whole(_ r: PictureRef, got: @Sendable (Int) -> Void) async throws -> Data {
        let chunks = try await transport.stream(HTTPRequest(method: "GET", path: prefix + picturePath(r), query: [("ref", r.ref)], headers: ["Accept": "image/*"]))
        var data = Data()
        for try await c in chunks {
            data.append(c)
            got(data.count)
        }
        try Task.checkCancellation() // (a cancelled stream ends like a whole one)
        return data
    }
}
