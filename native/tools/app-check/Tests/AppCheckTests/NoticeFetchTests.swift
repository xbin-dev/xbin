import Foundation
import Testing
import XbinCore
#if canImport(Glibc)
import Glibc
#else
import Darwin
#endif

/// The notification extension's one request (D438; Shared/NoticeFetch.swift,
/// the app's own file), against a server on this machine that gives the
/// picture, and each way it could be something else. What a request says is
/// read as it came over the socket.
@Suite struct NoticeFetchTests {
    static let png = Data(base64Encoded: "iVBORw0KGgoAAAANSUhEUgAAAEAAAABAAQMAAACQp+OdAAAABlBMVEWKH+D///8uPekIAAAAKklEQVR42szPoREAMBDDMO+/tDrCk4AaieXSLmUA4CNU3TDCvTX6tekNAHC7xzkb5y/QAAAAAElFTkSuQmCC")!

    static func head(_ status: String, _ type: String = "image/png", length: Int? = nil, more: String = "") -> Data {
        Data("HTTP/1.1 \(status)\r\nContent-Type: \(type)\r\n\(length.map { "Content-Length: \($0)\r\n" } ?? "")\(more)Connection: close\r\n\r\n".utf8)
    }

    func get(_ s: OneAnswerServer, limit: Double = 5) async -> Result<Data, NoticePicture.WhyError> {
        await NoticeFetch.get(URL(string: "http://127.0.0.1:\(s.port)/api/xbin/push/picture/tok")!, limit: limit)
    }

    @Test func thePictureAndWhatIsAsked() async throws {
        let s = try OneAnswerServer(Self.head("200 OK", length: Self.png.count, more: "Set-Cookie: a=b\r\n") + Self.png)
        #expect(await get(s) == .success(Self.png))
        let asked = s.requests.first ?? ""
        #expect(asked.hasPrefix("GET /api/xbin/push/picture/tok HTTP/1.1\r\n"), "\(asked)")
        for word in ["authorization", "cookie", "x-xbin", "referer"] { #expect(!asked.lowercased().contains(word), "\(word) in \(asked)") }
        // (a cookie it was given isn't kept for the next one)
        #expect(await get(s) == .success(Self.png))
        #expect(s.requests.count == 2 && !s.requests[1].lowercased().contains("cookie"))
    }

    /// A redirect is an answer, not a place to go: the other server is never asked.
    @Test func noRedirect() async throws {
        let other = try OneAnswerServer(Self.head("200 OK", length: Self.png.count) + Self.png)
        for status in ["301 Moved Permanently", "302 Found", "307 Temporary Redirect"] {
            let s = try OneAnswerServer(Self.head(status, length: 0, more: "Location: http://127.0.0.1:\(other.port)/x.png\r\n"))
            #expect(await get(s) == .failure(.init(.redirect)), "\(status)")
        }
        #expect(other.requests.isEmpty)
    }

    @Test func whatIsNoPicture() async throws {
        func why(_ answer: Data) async throws -> NoticePicture.Why? {
            if case .failure(let e) = await get(try OneAnswerServer(answer)) { return e.why }
            return nil
        }
        #expect(try await why(Self.head("404 Not Found", "application/json", length: 2) + Data("{}".utf8)) == .gone)
        #expect(try await why(Self.head("429 Too Many Requests", "application/json", length: 2) + Data("{}".utf8)) == .busy)
        #expect(try await why(Self.head("500 Oops", length: 2) + Data("{}".utf8)) == .status)
        #expect(try await why(Self.head("200 OK", "text/html", length: 6) + Data("<html>".utf8)) == .type)
        #expect(try await why(Self.head("200 OK", length: 6) + Data("<html>".utf8)) == .type, "said to be a PNG")
    }

    /// Too large by its own word, and with none: read no further than the bound.
    @Test func tooLarge() async throws {
        // (with the start of a body: Darwin says nothing of an answer until some of it came)
        let said = try OneAnswerServer(Self.head("200 OK", length: 10 << 20) + Self.png + Data(count: 4096), hold: true)
        #expect(await get(said) == .failure(.init(.size)))
        let endless = try OneAnswerServer(Self.head("200 OK") + Self.png, then: Data(count: 32 << 10))
        #expect(await get(endless) == .failure(.init(.size)))
    }

    /// A server that takes the request and says nothing, or never ends: out of time.
    @Test func outOfTime() async throws {
        let silent = try OneAnswerServer(Data(), hold: true)
        #expect(await get(silent, limit: 1) == .failure(.init(.time)))
        let trickle = try OneAnswerServer(Self.head("200 OK", length: 1000) + Self.png.prefix(20), hold: true)
        #expect(await get(trickle, limit: 1) == .failure(.init(.time)))
    }

    @Test func nobodyThere() async throws {
        let s = try OneAnswerServer(Data())
        s.stop()
        let r = await get(s)
        #expect(r == .failure(.init(.offline)))
    }
}

/// A server that gives every connection the same answer (`then`: that again
/// and again until the other side is gone; `hold`: and never closes), and
/// keeps what it was asked.
final class OneAnswerServer: @unchecked Sendable {
    let port: Int
    private let fd: Int32
    private let lock = NSLock()
    private var asked: [String] = []

    var requests: [String] { lock.withLock { asked } }

    init(_ answer: Data, then: Data? = nil, hold: Bool = false) throws {
        signal(SIGPIPE, SIG_IGN)
        #if canImport(Glibc)
        let s = socket(AF_INET, Int32(SOCK_STREAM.rawValue), 0)
        #else
        let s = socket(AF_INET, SOCK_STREAM, 0)
        #endif
        fd = s
        var a = sockaddr_in()
        a.sin_family = sa_family_t(AF_INET)
        a.sin_addr.s_addr = inet_addr("127.0.0.1")
        var len = socklen_t(MemoryLayout<sockaddr_in>.size)
        let bound = withUnsafeMutablePointer(to: &a) {
            $0.withMemoryRebound(to: sockaddr.self, capacity: 1) { p in bind(s, p, len) == 0 && listen(s, 8) == 0 && getsockname(s, p, &len) == 0 }
        }
        guard bound else { throw URLError(.cannotConnectToHost) }
        port = Int(UInt16(bigEndian: a.sin_port))
        Thread.detachNewThread { [self] in
            while true {
                let c = accept(fd, nil, nil)
                guard c >= 0 else { close(fd); return }
                Thread.detachNewThread { [self] in serve(c, answer, then, hold) }
            }
        }
    }

    private func serve(_ c: Int32, _ answer: Data, _ then: Data?, _ hold: Bool) {
        var got = Data()
        var buf = [UInt8](repeating: 0, count: 4096)
        while !got.suffix(4).elementsEqual(Data("\r\n\r\n".utf8)) {
            let n = read(c, &buf, buf.count)
            guard n > 0 else { return done(c) }
            got.append(contentsOf: buf[0..<n])
        }
        lock.withLock { asked.append(String(decoding: got, as: UTF8.self)) }
        guard send(c, answer) else { return done(c) }
        if let then { while send(c, then) {} }
        if hold { while read(c, &buf, buf.count) > 0 {} } // (until the other side goes)
        done(c)
    }

    private func send(_ c: Int32, _ d: Data) -> Bool {
        var from = 0
        let b = [UInt8](d)
        while from < b.count {
            let n = b.withUnsafeBytes { write(c, $0.baseAddress! + from, b.count - from) }
            guard n > 0 else { return false }
            from += n
        }
        return true
    }

    private func done(_ c: Int32) { close(c) }

    /// Nobody listens any more. (The descriptor is the accepting thread's to
    /// close: closed here, its number could be another server's by the time
    /// that thread asks for it.)
    func stop() { shutdown(fd, Int32(SHUT_RDWR)) }
}
