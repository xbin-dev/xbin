import AVFoundation
import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
import UniformTypeIdentifiers
import XbinCore
import XbinRenderer

/// Sound and film of a tile's (D419): the first part of the file is asked
/// for. A backend that sends parts (206) feeds the player as it plays, so a
/// long one starts at once and is never whole on the device; from one that
/// doesn't, the whole file comes first, how far is shown, and plays from disk.
enum TileMedia {
    /// What is asked for first: all of a short voice message.
    static let first: Int64 = 256 << 10

    @MainActor
    static func open(_ r: XbinPlayerRequest, loader: TileFileLoader, progress: @escaping @MainActor @Sendable (Double) -> Void) async throws -> XbinMedia {
        do {
            let ref = XbinFileRef(src: r.src, name: r.src.hasPrefix("data:") ? "media" : TileResource.shareName(r.src), mime: r.src.hasPrefix("data:") ? DataURL.mime(r.src) : nil)
            var got = try await loader.fetch(ref, range: r.src.hasPrefix("data:") ? nil : ByteRangeAnswer.header(from: 0, to: first), progress: progress)
            if let part = got.range, part.total == nil { // (a part of it doesn't say of how much: the whole, then)
                TileFilesFolder.remove(got.url)
                got = try await loader.fetch(ref, progress: progress)
            }
            if let total = got.range?.total, total > Int64(got.bytes) {
                defer { TileFilesFolder.remove(got.url) }
                let feed = MediaFeed(loader: loader, src: r.src, start: try Data(contentsOf: got.url), total: total, type: type(got, video: r.video))
                return XbinMedia(asset: feed.asset(), keep: feed)
            }
            // AVFoundation goes by the extension of a file on disk
            var url = got.url
            let want = type(got, video: r.video)
            if UTType(filenameExtension: url.pathExtension)?.conforms(to: .audiovisualContent) != true, let ext = want.preferredFilenameExtension {
                let named = url.appendingPathExtension(ext)
                try FileManager.default.moveItem(at: url, to: named)
                url = named
            }
            return XbinMedia(asset: AVURLAsset(url: url), keep: Kept(url))
        } catch let p as TileFileProblem {
            throw XbinMediaProblem(p.words)
        }
    }

    /// What kind of sound or film it is: as the server says, else by its name.
    private static func type(_ got: TileFileLoader.Got, video: Bool) -> UTType {
        let mime = got.mime.split(separator: ";").first.map { $0.trimmingCharacters(in: .whitespaces) } ?? ""
        for t in [UTType(mimeType: mime), UTType(filenameExtension: (got.name as NSString).pathExtension)] {
            if let t, t.conforms(to: .audiovisualContent) { return t }
        }
        return video ? .mpeg4Movie : .mpeg4Audio
    }

    /// A file on disk, there as long as its player.
    private final class Kept {
        let url: URL
        init(_ url: URL) { self.url = url }
        deinit { TileFilesFolder.remove(url) }
    }
}

/// Answers AVFoundation's requests for parts of a file with parts asked of
/// the tile's backend. What it holds is touched on its queue only.
final class MediaFeed: NSObject, AVAssetResourceLoaderDelegate, @unchecked Sendable {
    /// A scheme of our own, which AVFoundation asks this delegate about.
    static let scheme = "xbin-media"
    private let queue = DispatchQueue(label: "dev.xbin.media")
    private let loader: TileFileLoader
    private let src: String
    /// The file's first bytes, which are here already.
    private let start: Data
    private let total: Int64
    private let type: UTType
    private var parts: [ObjectIdentifier: Part] = [:]

    init(loader: TileFileLoader, src: String, start: Data, total: Int64, type: UTType) {
        self.loader = loader
        self.src = src
        self.start = start
        self.total = total
        self.type = type
    }

    func asset() -> AVURLAsset {
        let ext = type.preferredFilenameExtension.map { "." + $0 } ?? ""
        let a = AVURLAsset(url: URL(string: "\(Self.scheme)://tile/\(UUID().uuidString)\(ext)")!)
        a.resourceLoader.setDelegate(self, queue: queue)
        return a
    }

    func resourceLoader(_ resourceLoader: AVAssetResourceLoader, shouldWaitForLoadingOfRequestedResource loadingRequest: AVAssetResourceLoadingRequest) -> Bool {
        if let info = loadingRequest.contentInformationRequest {
            info.contentType = type.identifier
            info.contentLength = total
            info.isByteRangeAccessSupported = true
        }
        guard let want = loadingRequest.dataRequest else { loadingRequest.finishLoading(); return true }
        var from = want.requestedOffset
        let to = want.requestsAllDataToEndOfResource ? total : min(total, from + Int64(want.requestedLength))
        if from < Int64(start.count) {
            let end = min(to, Int64(start.count))
            want.respond(with: start.subdata(in: Int(from)..<Int(end)))
            from = end
        }
        guard from < to else { loadingRequest.finishLoading(); return true }
        let part = Part(loadingRequest, from: from, to: to, queue: queue) { [weak self] r in self?.parts[ObjectIdentifier(r)] = nil }
        parts[ObjectIdentifier(loadingRequest)] = part
        part.go(loader, src)
        return true
    }

    func resourceLoader(_ resourceLoader: AVAssetResourceLoader, didCancel loadingRequest: AVAssetResourceLoadingRequest) {
        parts.removeValue(forKey: ObjectIdentifier(loadingRequest))?.cancel()
    }

    deinit { for p in parts.values { p.cancel() } }
}

/// One request of AVFoundation's, on its way. Everything on the feed's queue.
private final class Part: ByteSink, @unchecked Sendable {
    private let request: AVAssetResourceLoadingRequest
    private let from: Int64
    private let to: Int64
    private let queue: DispatchQueue
    private let ended: (AVAssetResourceLoadingRequest) -> Void
    private var load: StreamingLoad?
    private var starting: Task<Void, Never>?
    private var over = false
    private var good = false
    private var again: (() -> Void)?

    init(_ request: AVAssetResourceLoadingRequest, from: Int64, to: Int64, queue: DispatchQueue, ended: @escaping (AVAssetResourceLoadingRequest) -> Void) {
        self.request = request
        self.from = from
        self.to = to
        self.queue = queue
        self.ended = ended
    }

    func go(_ loader: TileFileLoader, _ src: String, attempt: Int = 0) {
        starting = Task {
            do {
                let token = try await loader.token(attempt)
                let r = try await loader.request(src, token: token, range: ByteRangeAnswer.header(from: from, to: to))
                queue.async { [self] in
                    guard !over else { return }
                    // The token died with its session: once more with a new one.
                    again = attempt > 0 ? nil : { [weak self] in
                        Task {
                            await loader.frameTokens.invalidate(loader.tile, token: token)
                            self?.go(loader, src, attempt: 1)
                        }
                    }
                    load = try? loader.stream(r, sink: self)
                }
            } catch {
                queue.async { [self] in end(error) }
            }
        }
    }

    func head(_ h: HTTPURLResponse) {
        queue.async { [self] in
            guard !over else { return }
            if h.statusCode == 401, let again {
                load?.cancel()
                self.again = nil
                return again()
            }
            let a = ByteRangeAnswer(status: h.statusCode, contentRange: h.value(forHTTPHeaderField: "Content-Range"))
            good = a?.start == from
            if !good { end(TileFileProblem(words: TileDownload.words(status: h.statusCode))) }
        }
    }

    func data(_ d: Data) { queue.async { [self] in if good, !over { request.dataRequest?.respond(with: d) } } }
    func done(_ e: (any Error)?) { queue.async { [self] in end(e) } }

    private func end(_ e: (any Error)?) {
        guard !over else { return }
        over = true
        load?.cancel()
        if let e { request.finishLoading(with: e) } else { request.finishLoading() }
        ended(request)
    }

    func cancel() {
        over = true
        starting?.cancel()
        load?.cancel()
    }
}
