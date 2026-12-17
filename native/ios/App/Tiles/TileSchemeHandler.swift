import Foundation
import WebKit
import XbinCore

/// The per-workspace `xbin-ws` scheme handler (plans/native.md §6.1): every
/// request a tile page or runtime document makes — the document, its assets,
/// `fetch`/XHR to `/api/…`, `/vendor/…` — goes to the workspace's xbind
/// (through its transport: the server, or its tunnel, D204) with *that
/// tile's* frame token (never the user's session, §2 invariant 1). Bodies
/// stream through as they arrive (SSE over fetch works); responses pass
/// through unchanged but for cookies, CSP sandbox included, so each page
/// stays an opaque origin. A 401 on a replayable request renews the frame
/// token once (the session behind it was re-signed) and retries.
///
/// A native runtime's module requests are answered from the device when
/// the workspace serves packs (D349, docs/native.md §Packs): its document's
/// `X-XBin-Native-Pack` names the pack; a file that pack lists comes from
/// the workspace's ``PackLibrary`` (kept by hash, fetched by hash and
/// checked when missing); anything else — the document itself, a file the
/// pack doesn't list, a failed fetch — goes to the network as before.
@MainActor
final class TileSchemeHandler: NSObject, WKURLSchemeHandler {
    private weak var workspace: WorkspaceModel?
    /// Web view → the tile it shows (its frame token signs every request).
    private var tiles: [ObjectIdentifier: String] = [:]
    /// Web view → the pack its runtime document named (D349).
    private var packs: [ObjectIdentifier: String] = [:]
    private var loads: [ObjectIdentifier: StreamingLoad] = [:]
    /// The task each key stands for now. A key is an ObjectIdentifier — an
    /// address, reused by a later task once WebKit frees a stopped one — so
    /// a stopped load's late callbacks must not reach the task (or the load
    /// entry) of the same key: they check its serial. Without this an
    /// aborted fetch's cancellation, landing after the next fetch started at
    /// the same address (the agent's stream reconnecting for a new
    /// conversation), took that fetch's load away and every chunk of it was
    /// dropped (2026-10-07).
    private var serials: [ObjectIdentifier: Int] = [:]
    private var nextSerial = 0
    /// Event streams (text/event-stream) by key, and each one's latest
    /// chunk: see ``nudge(_:_:_:)``.
    private var eventStreams: [ObjectIdentifier: Int] = [:]
    /// Largest request body read from a stream (uploads).
    nonisolated static let maxBody = 64 << 20

    init(workspace: WorkspaceModel) {
        self.workspace = workspace
    }

    func register(_ webView: WKWebView, tile: String) { tiles[ObjectIdentifier(webView)] = tile }
    func unregister(_ webView: WKWebView) {
        tiles[ObjectIdentifier(webView)] = nil
        packs[ObjectIdentifier(webView)] = nil
    }

    func webView(_ webView: WKWebView, start urlSchemeTask: any WKURLSchemeTask) {
        let key = ObjectIdentifier(urlSchemeTask)
        nextSerial += 1
        let serial = nextSerial
        serials[key] = serial
        let task = UncheckedTask(task: urlSchemeTask)
        guard let ws = workspace, let tile = tiles[ObjectIdentifier(webView)], let url = urlSchemeTask.request.url,
              let path = TileScheme.serverPath(for: url, workspace: ws.id) else {
            fail(task, key, serial, status: 404, message: "not a page of this workspace")
            return
        }
        let request = urlSchemeTask.request
        let view = ObjectIdentifier(webView)
        // A module of a pack the device holds (or fetches by hash): from the device.
        if ws.packsServed, (request.httpMethod ?? "GET").uppercased() == "GET", let pack = packs[view],
           let packKey = PackKey.of(serverPath: path, tile: tile) {
            let library = ws.packs
            Task {
                if let hit = await library.answer(tile: tile, pack: pack, key: packKey) {
                    self.serveFromDevice(task, key, serial, data: hit.data, file: hit.file, request: request)
                } else {
                    await self.load(task, key, serial, request: request, body: nil, path: path, tile: tile, in: ws, attempt: 0, view: view)
                }
            }
            return
        }
        Task {
            let body = await Self.body(of: request)
            await self.load(task, key, serial, request: request, body: body, path: path, tile: tile, in: ws, attempt: 0, view: view)
        }
    }

    /// A pack's file answered from the device, as xbind answers it by hash.
    private func serveFromDevice(_ task: UncheckedTask, _ key: ObjectIdentifier, _ serial: Int, data: Data, file: PackManifest.File,
                                 request: URLRequest) {
        var headers = PackRoute.responseHeaders(file, requestHeaders: request.allHTTPHeaderFields ?? [:])
        headers["Content-Length"] = String(data.count)
        guard serials[key] == serial, let url = request.url,
              let resp = HTTPURLResponse(url: url, statusCode: 200, httpVersion: "HTTP/1.1", headerFields: headers)
        else { return }
        serials[key] = nil
        task.task.didReceive(resp)
        task.task.didReceive(data)
        task.task.didFinish()
    }

    /// A runtime document named its pack: the web view's later requests are
    /// answered from it, and what the device lacks of it is fetched now, a
    /// few files at a time (the document's imports then find them there).
    private func documentNamed(_ pack: String, view: ObjectIdentifier, tile: String, in ws: WorkspaceModel) {
        guard ws.packsServed, tiles[view] == tile else { return }
        packs[view] = pack
        let library = ws.packs
        Task {
            await library.documentNamed(pack, tile: tile)
            let held = await library.holds(pack)
            if !held { await library.ensure(tile: tile, pack: pack) }
        }
    }

    func webView(_ webView: WKWebView, stop urlSchemeTask: any WKURLSchemeTask) {
        let key = ObjectIdentifier(urlSchemeTask)
        serials[key] = nil
        eventStreams[key] = nil
        loads.removeValue(forKey: key)?.cancel()
    }

    private func load(_ task: UncheckedTask, _ key: ObjectIdentifier, _ serial: Int, request: URLRequest, body: Data?, path: String,
                      tile: String, in ws: WorkspaceModel, attempt: Int, view: ObjectIdentifier) async {
        let token: String
        do {
            token = attempt == 0 ? try await ws.frameTokens.token(for: tile) : try await ws.frameTokens.renew(tile)
        } catch {
            // No way to the workspace: a lost connection, as below (D213).
            if NetworkFailure.isNetwork(error) { failConnection(task, key, serial, error) } else {
                fail(task, key, serial, status: 401, message: ws.describe(error))
            }
            return
        }
        // Where the workspace's requests go (a tunnel comes up first, D204;
        // one that can't is a network failure, D213).
        let at: ServerOrigin
        do {
            at = try await ws.transport.ready()
        } catch {
            failConnection(task, key, serial, error)
            return
        }
        guard serials[key] == serial, let url = at.url(path: path) else { return }
        var out = URLRequest(url: url)
        out.httpMethod = request.httpMethod ?? "GET"
        out.httpBody = body
        out.timeoutInterval = 3600 // streams (SSE, long polls) stay open
        let pageHeaders = request.allHTTPHeaderFields ?? [:]
        for (k, v) in TileScheme.forwardHeaders(pageHeaders, frameToken: token, client: AppInfo.clientHeader) {
            out.setValue(v, forHTTPHeaderField: k)
        }
        let method = out.httpMethod ?? "GET"
        let publicOrigin = ws.origin
        let retry = attempt == 0 && TileScheme.isReplayable(method: method)
        let pageURL = request.url
        let load = ws.transport.stream(out, allowRedirect: { TileScheme.redirect(to: $0, origin: at, publicOrigin: publicOrigin) },
            onResponse: { [weak self] h in
                let status = h.statusCode
                let headers = TileScheme.pageResponseHeaders(AppTransport.headers(h))
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        guard let self, self.serials[key] == serial else { return }
                        if status == 401, retry {
                            // The frame token died with its session: renew it and ask again.
                            self.loads.removeValue(forKey: key)?.cancel()
                            Task { await ws.frameTokens.invalidate(tile, token: token) }
                            Task { await self.load(task, key, serial, request: request, body: body, path: path, tile: tile, in: ws, attempt: 1, view: view) }
                            return
                        }
                        if let pack = PackRoute.pack(fromHeaders: headers) { self.documentNamed(pack, view: view, tile: tile, in: ws) }
                        guard let pageURL,
                              let resp = HTTPURLResponse(url: pageURL, statusCode: status, httpVersion: "HTTP/1.1", headerFields: headers)
                        else { return }
                        if TileScheme.isEventStream(headers) { self.eventStreams[key] = 0 }
                        task.task.didReceive(resp)
                    }
                }
            },
            onData: { [weak self] data in
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        guard let self, self.serials[key] == serial, self.loads[key] != nil else { return }
                        task.task.didReceive(data)
                        self.nudge(task, key, serial)
                    }
                }
            },
            onDone: { [weak self] error in
                let failure = error.map { ($0 as NSError).localizedDescription }
                DispatchQueue.main.async {
                    MainActor.assumeIsolated {
                        guard let self, self.serials[key] == serial, self.loads.removeValue(forKey: key) != nil else { return }
                        self.serials[key] = nil
                        self.eventStreams[key] = nil
                        if let failure {
                            task.task.didFailWithError(URLError(.networkConnectionLost, userInfo: [NSLocalizedDescriptionKey: failure]))
                        } else {
                            task.task.didFinish()
                        }
                    }
                }
            })
        loads[key] = load
    }

    /// WebKit hands a scheme task's body to a page's `fetch` reader a chunk
    /// behind: the last chunk of a burst waits until more bytes come. On an
    /// event stream that is the newest event — the agent's finished turn
    /// still showed as working, its title stale, for as long as the stream
    /// stayed quiet (every few runs on a simulator, 2026-10-07). So a quiet
    /// event stream gets an SSE comment line (`:`), which every parser skips
    /// (the format says so) and which pushes the held chunk through.
    private func nudge(_ task: UncheckedTask, _ key: ObjectIdentifier, _ serial: Int) {
        guard let n = eventStreams[key] else { return }
        eventStreams[key] = n + 1
        DispatchQueue.main.asyncAfter(deadline: .now() + .milliseconds(150)) { [weak self] in
            MainActor.assumeIsolated {
                guard let self, self.serials[key] == serial, self.loads[key] != nil, self.eventStreams[key] == n + 1 else { return }
                task.task.didReceive(Data(":\n\n".utf8))
            }
        }
    }

    /// The way to the workspace failed (no network, a tunnel that can't come
    /// up — the same to the page, D213): the request fails as a lost
    /// connection does, never with a page of the app's own.
    private func failConnection(_ task: UncheckedTask, _ key: ObjectIdentifier, _ serial: Int, _ error: any Error) {
        guard serials[key] == serial else { return }
        serials[key] = nil
        eventStreams[key] = nil
        let e = NetworkFailure.isNetwork(error) && !(error is CancellationError) ? error
            : NetworkFailure.error(.networkConnectionLost, underlying: error)
        task.task.didFailWithError(e)
    }

    private func fail(_ task: UncheckedTask, _ key: ObjectIdentifier, _ serial: Int, status: Int, message: String) {
        guard serials[key] == serial, let url = task.task.request.url else { return }
        let body = Data("<!doctype html><meta name=viewport content='width=device-width'><title>\(status)</title>\(message.htmlEscaped)".utf8)
        let resp = HTTPURLResponse(url: url, statusCode: status, httpVersion: "HTTP/1.1",
                                   headerFields: ["Content-Type": "text/html; charset=utf-8",
                                                  "Content-Security-Policy": "sandbox"])!
        task.task.didReceive(resp)
        task.task.didReceive(body)
        task.task.didFinish()
        serials[key] = nil
    }

    /// The request body: in memory, or read from WebKit's stream (bounded).
    nonisolated static func body(of request: URLRequest) async -> Data? {
        if let b = request.httpBody { return b }
        guard let stream = request.httpBodyStream else { return nil }
        let box = UncheckedStream(stream: stream)
        return await Task.detached {
            let s = box.stream
            s.open()
            defer { s.close() }
            var out = Data()
            var buf = [UInt8](repeating: 0, count: 65536)
            while out.count < maxBody {
                let n = s.read(&buf, maxLength: buf.count)
                if n <= 0 { break }
                out.append(buf, count: n)
            }
            return out
        }.value
    }
}

/// WebKit's scheme task, carried into Sendable closures (only ever touched
/// on the main thread).
struct UncheckedTask: @unchecked Sendable {
    let task: any WKURLSchemeTask
}

private struct UncheckedStream: @unchecked Sendable {
    let stream: InputStream
}

extension String {
    var htmlEscaped: String {
        replacingOccurrences(of: "&", with: "&amp;").replacingOccurrences(of: "<", with: "&lt;")
            .replacingOccurrences(of: ">", with: "&gt;").replacingOccurrences(of: "\"", with: "&quot;")
    }
}
