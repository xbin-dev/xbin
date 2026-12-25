import Foundation
#if canImport(FoundationNetworking)
import FoundationNetworking
#endif
import UIKit
import UniformTypeIdentifiers
import XbinCore
import XbinRenderer

// A native tile's own files on this device (D419): fetched with the tile's
// frame token (never the user's session, never through the bridge), streamed
// to disk, opened in the system's viewer (TileFilePreview), shared, saved,
// copied, dragged out or played (TileMedia) — and gone after.

/// Where the files lie: a folder each in the app's temporary directory,
/// under their real names. What a crash left goes at the next start.
enum TileFilesFolder {
    static let root = FileManager.default.temporaryDirectory.appendingPathComponent("xbin-files", isDirectory: true)
    private static let cleaned: Void = { try? FileManager.default.removeItem(at: root) }()

    static func make() throws -> URL {
        _ = cleaned
        let dir = root.appendingPathComponent(UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        return dir
    }

    /// Removes a file ``make()`` made a folder for, and the folder.
    static func remove(_ file: URL) {
        let dir = file.deletingLastPathComponent()
        guard dir.deletingLastPathComponent().standardizedFileURL == root.standardizedFileURL else { return }
        try? FileManager.default.removeItem(at: dir)
    }
}

/// Why a file isn't there, in a few words.
struct TileFileProblem: LocalizedError, Equatable {
    let words: String
    var errorDescription: String? { words }
}

struct TileFileLoader: Sendable {
    let transport: any WorkspaceTransport
    let tile: String
    /// The workspace's tiles: a path a nested one owns is refused.
    let known: [String]
    let frameTokens: FrameTokenCache

    struct Got: Sendable {
        /// Where it lies (``TileFilesFolder``), under ``name``.
        var url: URL
        var name: String
        var mime: String
        var bytes: Int
        /// What it is part of, where a part was asked for and given.
        var range: ByteRangeAnswer?
    }

    /// A file, whole, on disk — or, with `range`, that part of it from a
    /// server that sends parts, the whole from one that doesn't.
    func fetch(_ ref: XbinFileRef, range: String? = nil, limit: Int = TileDownload.maxBytes,
               progress: @escaping @MainActor @Sendable (Double) -> Void = { _ in }) async throws -> Got {
        let dir = try TileFilesFolder.make()
        let part = dir.appendingPathComponent("part")
        do {
            if ref.src.hasPrefix("data:") {
                guard let data = DataURL.decode(ref.src) else { throw TileFileProblem(words: "The file can't be read") }
                try data.write(to: part)
                return try settle(part, ref, name: nil, mime: ref.mime ?? DataURL.mime(ref.src) ?? "", bytes: data.count, range: nil)
            }
            for attempt in 0..<2 {
                let token = try await token(attempt)
                let sink = try DiskSink(file: part, limit: limit, progress: progress)
                let request = try await request(ref.src, token: token, range: range)
                let head = try await sink.run { try stream(request, sink: $0) }
                if head.statusCode == 401, attempt == 0 {
                    await frameTokens.invalidate(tile, token: token)
                    continue
                }
                guard (200..<300).contains(head.statusCode) else { throw TileFileProblem(words: TileDownload.words(status: head.statusCode)) }
                let mime = head.value(forHTTPHeaderField: "Content-Type") ?? ref.mime ?? ""
                return try settle(part, ref, name: TileResource.dispositionName(head.value(forHTTPHeaderField: "Content-Disposition")),
                                  mime: mime.hasPrefix("application/octet-stream") ? ref.mime ?? mime : mime, bytes: sink.count,
                                  range: ByteRangeAnswer(status: head.statusCode, contentRange: head.value(forHTTPHeaderField: "Content-Range")))
            }
            throw TileFileProblem(words: TileDownload.words(status: 401))
        } catch {
            TileFilesFolder.remove(part)
            throw Self.problem(error)
        }
    }

    /// Its real name: what the server calls it, else what the tile does.
    private func settle(_ part: URL, _ ref: XbinFileRef, name: String?, mime: String, bytes: Int, range: ByteRangeAnswer?) throws -> Got {
        let name = TileResource.fileName(name ?? (ref.name.isEmpty ? TileResource.shareName(ref.src) : ref.name), fallback: "file")
        let url = part.deletingLastPathComponent().appendingPathComponent(name)
        if url != part { try FileManager.default.moveItem(at: part, to: url) }
        return Got(url: url, name: name, mime: mime, bytes: bytes, range: range)
    }

    func token(_ attempt: Int) async throws -> String {
        attempt == 0 ? try await frameTokens.token(for: tile) : try await frameTokens.renew(tile)
    }

    /// A GET of a file of this tile's own; anything else is refused (TileResource).
    func request(_ src: String, token: String, range: String?) async throws -> URLRequest {
        guard let path = TileResource.assetPath(src, tile: tile, known: known) else { throw TileFileProblem(words: "Not a file of this tile's") }
        guard let url = try await transport.ready().url(path: path) else { throw TileFileProblem(words: "Not a file of this tile's") }
        var r = URLRequest(url: url)
        r.timeoutInterval = 60
        r.setValue(token, forHTTPHeaderField: TileScheme.frameTokenHeader)
        r.setValue(AppInfo.clientHeader, forHTTPHeaderField: TileScheme.clientHeader)
        r.setValue("*/*", forHTTPHeaderField: "Accept")
        if let range { r.setValue(range, forHTTPHeaderField: "Range") }
        return r
    }

    func stream(_ request: URLRequest, sink: any ByteSink) throws -> StreamingLoad {
        let at = transport.origin, home = transport.publicOrigin
        return transport.stream(request, allowRedirect: { TileScheme.redirect(to: $0, origin: at, publicOrigin: home) },
                                onResponse: { sink.head($0) }, onData: { sink.data($0) }, onDone: { sink.done($0) })
    }

    static func problem(_ e: any Error) -> any Error {
        if e is CancellationError || e is TileFileProblem { return e }
        return TileFileProblem(words: NetworkFailure.isNetwork(e) ? "Can't connect" : "The file didn't come")
    }
}

/// What a streamed answer goes into, off the main thread.
protocol ByteSink: AnyObject, Sendable {
    func head(_ h: HTTPURLResponse)
    func data(_ d: Data)
    func done(_ e: (any Error)?)
}

/// Writes an answer to a file as it comes, up to a limit.
private final class DiskSink: ByteSink, @unchecked Sendable {
    private let lock = NSLock()
    private let handle: FileHandle
    private let limit: Int
    private let progress: @MainActor @Sendable (Double) -> Void
    private var waiting: CheckedContinuation<HTTPURLResponse, any Error>?
    private var load: StreamingLoad?
    private var answer: HTTPURLResponse?
    private var bytes = 0
    private var told = 0.0
    private var over = false

    init(file: URL, limit: Int, progress: @escaping @MainActor @Sendable (Double) -> Void) throws {
        _ = FileManager.default.createFile(atPath: file.path, contents: nil)
        handle = try FileHandle(forWritingTo: file)
        self.limit = limit
        self.progress = progress
    }

    var count: Int { lock.withLock { bytes } }

    func run(_ start: (DiskSink) throws -> StreamingLoad) async throws -> HTTPURLResponse {
        try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { c in
                lock.withLock { waiting = c }
                do {
                    let l = try start(self)
                    let late = lock.withLock { load = l; return over }
                    if late { l.cancel() }
                } catch { end(.failure(error)) }
                if Task.isCancelled { end(.failure(CancellationError())) }
            }
        } onCancel: { end(.failure(CancellationError())) }
    }

    func head(_ h: HTTPURLResponse) {
        lock.withLock { answer = h }
        if (200..<300).contains(h.statusCode), h.expectedContentLength > Int64(limit) { end(.failure(TileFileProblem(words: TileDownload.tooBig))) }
    }

    func data(_ d: Data) {
        var now: Double?
        let result: Result<Void, any Error> = lock.withLock {
            guard !over, let answer, (200..<300).contains(answer.statusCode) else { return .success(()) }
            bytes += d.count
            guard bytes <= limit else { return .failure(TileFileProblem(words: TileDownload.tooBig)) }
            let whole = answer.expectedContentLength
            if whole > 0 {
                let part = Double(bytes) / Double(whole)
                if part - told >= 0.01 || part >= 1 { (told, now) = (part, min(1, part)) }
            }
            return Result { try handle.write(contentsOf: d) }
        }
        if case .failure(let e) = result { return end(.failure(e)) }
        if let now { Task { @MainActor [progress] in progress(now) } }
    }

    func done(_ e: (any Error)?) {
        let h = lock.withLock { answer }
        if let e { end(.failure(e)) } else if let h { end(.success(h)) } else { end(.failure(URLError(.badServerResponse))) }
    }

    /// Once: the first end counts, and stops the load.
    private func end(_ r: Result<HTTPURLResponse, any Error>) {
        let (w, l): (CheckedContinuation<HTTPURLResponse, any Error>?, StreamingLoad?) = lock.withLock {
            defer { waiting = nil; over = true }
            if !over { try? handle.close() }
            return (waiting, load)
        }
        if case .failure = r { l?.cancel() }
        w?.resume(with: r)
    }
}

// MARK: - a long press on a file, a drag

/// Share, Save to Files, Copy; and a file dragged out on an iPad.
@MainActor
enum TileFileActions {
    /// Fetches `file`, then hands it to the system; `flow` shows how far it
    /// is, or why it didn't come.
    static func run(_ action: XbinFileAction, _ file: XbinFileRef, loader: TileFileLoader, flow: TileAttachFlow) {
        Task {
            flow.fetching(file.name, 0)
            let got: TileFileLoader.Got
            do {
                got = try await loader.fetch(file) { flow.fetching(file.name, $0) }
                flow.fetched()
            } catch {
                flow.fetched()
                return flow.say("\(file.name): \((error as? TileFileProblem)?.words ?? "The file didn't come")")
            }
            switch action {
            case .copy:
                defer { TileFilesFolder.remove(got.url) }
                guard let data = try? Data(contentsOf: got.url), let image = UIImage(data: data) else { return flow.say("\(file.name) can't be copied") }
                // (its own bytes, and what an app that only knows PNG pastes)
                let own = UTType(filenameExtension: got.url.pathExtension)?.identifier ?? UTType.image.identifier
                var item: [String: Any] = [own: data]
                if own != UTType.png.identifier, let png = image.pngData() { item[UTType.png.identifier] = png }
                UIPasteboard.general.setItems([item])
            case .share:
                guard let front = await FrontController.ready() else { return TileFilesFolder.remove(got.url) }
                let c = UIActivityViewController(activityItems: [got.url], applicationActivities: nil)
                c.completionWithItemsHandler = { _, _, _, _ in TileFilesFolder.remove(got.url) }
                middle(c, of: front)
                front.present(c, animated: true)
            case .save:
                guard let front = await FrontController.ready() else { return TileFilesFolder.remove(got.url) }
                let c = UIDocumentPickerViewController(forExporting: [got.url], asCopy: true)
                let after = AfterSave(got.url)
                c.delegate = after
                AfterSave.held = after
                front.present(c, animated: true)
            }
        }
    }

    /// On an iPad a share sheet is a popover, from the middle of what is in front.
    static func middle(_ c: UIViewController, of front: UIViewController) {
        guard let pop = c.popoverPresentationController else { return }
        pop.sourceView = front.view
        pop.sourceRect = CGRect(x: front.view.bounds.midX, y: front.view.bounds.midY, width: 1, height: 1)
        pop.permittedArrowDirections = []
    }

    /// A file to drag: fetched once something takes it.
    static func drag(_ file: XbinFileRef, loader: TileFileLoader) -> NSItemProvider {
        let item = NSItemProvider()
        let type = UTType(filenameExtension: (file.name as NSString).pathExtension) ?? file.mime.flatMap { UTType(mimeType: $0) } ?? .data
        item.suggestedName = file.name
        item.registerFileRepresentation(forTypeIdentifier: type.identifier, fileOptions: [], visibility: .all) { give in
            let task = Task {
                do {
                    let got = try await loader.fetch(file)
                    give(got.url, false, nil) // (the system copies it before this returns)
                    TileFilesFolder.remove(got.url)
                } catch { give(nil, false, error) }
            }
            let p = Progress(totalUnitCount: 1)
            p.cancellationHandler = { task.cancel() }
            return p
        }
        return item
    }

    /// The temporary file goes once Files has its copy.
    private final class AfterSave: NSObject, UIDocumentPickerDelegate {
        static var held: AfterSave?
        let file: URL
        init(_ file: URL) { self.file = file }
        func documentPicker(_ controller: UIDocumentPickerViewController, didPickDocumentsAt urls: [URL]) { end() }
        func documentPickerWasCancelled(_ controller: UIDocumentPickerViewController) { end() }
        private func end() {
            TileFilesFolder.remove(file)
            Self.held = nil
        }
    }
}
