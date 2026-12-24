import Foundation

// Fetching what is drawn of a conversation's pictures (D416). An event names
// a picture; a box asks here for a copy as wide as it needs, once it is near
// the view, and the large view for the picture itself. The rules:
//
// - at most `atOnce` copies are asked for at a time, in the order the boxes
//   came; a box that scrolled away before its turn is never asked for, one
//   that left while its copy was on its way lets it go a moment later;
// - a copy serves every box it is wide enough for;
// - the picture itself doesn't wait for the copies, and only one is on its
//   way at a time: the one the person looks at;
// - what came is in ``PictureStore``'s files (small ones in memory) and goes
//   with this loader, which lives as long as the conversation's screen, the
//   least recently used first past `keep` bytes. Nothing of it outlives the
//   screen, so nothing outlives the sign-in.
//
// A picture whose bytes are here (an older xbind's) is answered as it is.

/// Why a picture isn't drawn.
public enum PictureProblem: Error, Sendable, Hashable {
    /// It isn't kept any more.
    case gone
    /// Its bytes are no picture drawn here, or broken.
    case bad
    /// xbind makes no small copy of it: only opened large it is read.
    case noCopy
    /// No answer, after a few tries.
    case unreached
}

@MainActor
public final class PictureLoader {
    /// The widths of the copies a box is drawn from. xbind makes wider ones,
    /// but a screenshot of 1024 is 110 KB, of 512 35 and of 256 10: what needs
    /// more than 512 is the large view, and that reads the picture itself.
    public nonisolated static let widths = [64, 128, 256, 512]

    /// The copy a box `points` wide is drawn from on a display of `scale`:
    /// the first that has at least 70 % of the pixels it could use, counted
    /// at two to a point — a gallery's cell on a phone takes 256.
    public nonisolated static func width(points: Double, scale: Double) -> Int {
        let want = max(1, points) * min(2, max(1, scale)) * 0.7
        return widths.first { Double($0) >= want } ?? widths.last!
    }

    /// What a picture is drawn from in a box of so many points: the copy to
    /// ask for, and the longest side its pixels are drawn at. In a box of
    /// another shape it is as wide as it lies there: whole in it, or
    /// (`fill`) covering it. One whose size isn't known is taken to fill it.
    public nonisolated static func need(_ i: ToolImage, box: (width: Double, height: Double), fill: Bool = false,
                                        scale: Double) -> (copy: Int, side: Int) {
        var w = max(1, box.width), h = max(1, box.height)
        if i.width > 0, i.height > 0 {
            let kx = w / Double(i.width), ky = h / Double(i.height), k = fill ? max(kx, ky) : min(kx, ky)
            (w, h) = (Double(i.width) * k, Double(i.height) * k)
        }
        return (width(points: w, scale: scale), Int((max(w, h) * max(1, scale)).rounded(.up)))
    }

    private struct Key: Hashable {
        var ref: PictureRef
        var width: Int // 0: the picture itself
    }

    private final class Job {
        let ref: PictureRef
        let width: Int
        var waiting: [Int: CheckedContinuation<PictureBytes, any Error>] = [:]
        var task: Task<Void, Never>?
        init(_ ref: PictureRef, _ width: Int) { (self.ref, self.width) = (ref, width) }
    }

    private let client: AgentClient
    private let store: PictureStore
    private let atOnce: Int
    private let keep: Int
    private let sleep: @Sendable (Duration) async throws -> Void

    private var jobs: [Key: Job] = [:]
    /// The copies waiting for their turn, in order.
    private var line: [Key] = []
    private var running = 0
    private var ids = 0
    /// What came, least recently used first.
    private var have: [(key: Key, bytes: PictureBytes)] = []
    private var held = 0
    /// What there is no use asking for again.
    private var refused: [Key: PictureProblem] = [:]
    /// Copies and pictures that came, and what they weighed (the UI tests read it).
    private var came = (copies: 0, wholes: 0, bytes: 0)
    /// Pictures of a session that ended meanwhile: read from its history.
    private var moved: Set<String> = []

    /// `sleep` is injectable for tests.
    public init(client: AgentClient, store: PictureStore = .shared, atOnce: Int = 3, keep: Int = 48 << 20,
                sleep: @escaping @Sendable (Duration) async throws -> Void = { try await Task.sleep(for: $0) }) {
        self.client = client
        self.store = store
        self.atOnce = atOnce
        self.keep = keep
        self.sleep = sleep
    }

    // MARK: what is here

    /// The picture, or a copy of it at least `width` wide, when it is here
    /// already: the narrowest that does.
    public func kept(_ i: ToolImage, width: Int) -> PictureBytes? {
        guard let r = i.ref else { return i.held }
        return use(r) { $0 == 0 || $0 >= width || (i.width > 0 && i.width <= $0) }
    }

    /// The best there is of it now, however small: what a large view starts with.
    public func best(_ i: ToolImage) -> PictureBytes? {
        guard let r = i.ref else { return i.held }
        return use(r, widest: true) { _ in true }
    }

    /// What was fetched so far, and the boxes that wait for a copy.
    public var counts: (copies: Int, wholes: Int, waiting: Int, bytes: Int) { (came.copies, came.wholes, jobs.count, came.bytes) }

    /// The picture itself is here.
    public func hasWhole(_ i: ToolImage) -> Bool {
        guard let r = i.ref else { return true }
        return have.contains { $0.key == Key(ref: r, width: 0) }
    }

    private func use(_ r: PictureRef, widest: Bool = false, _ fits: (Int) -> Bool) -> PictureBytes? {
        func size(_ w: Int) -> Int { w == 0 ? .max : w }
        let all = have.indices.filter { have[$0].key.ref == r && fits(have[$0].key.width) }
        guard let i = widest ? all.max(by: { size(have[$0].key.width) < size(have[$1].key.width) })
            : all.min(by: { size(have[$0].key.width) < size(have[$1].key.width) }) else { return nil }
        let e = have.remove(at: i)
        if let f = e.bytes.file, !FileManager.default.fileExists(atPath: f.path) { // (the store passed its limit: xbind has it still)
            held -= e.bytes.count
            return use(r, widest: widest, fits)
        }
        have.append(e)
        return e.bytes
    }

    private func put(_ key: Key, _ data: Data) -> PictureBytes {
        if let i = have.firstIndex(where: { $0.key == key }) { held -= have.remove(at: i).bytes.count }
        let b = store.keep(data)
        if key.width == 0 { came.wholes += 1 } else { came.copies += 1 }
        came.bytes += data.count
        have.append((key, b))
        held += b.count
        while held > keep, have.count > 1 { held -= have.removeFirst().bytes.count }
        return b
    }

    // MARK: asking

    /// A copy of the picture for a box that needs `width` pixels. Cancel the
    /// task when the box leaves the view.
    public func copy(_ i: ToolImage, width: Int) async throws -> PictureBytes {
        if let b = kept(i, width: width) { return b }
        guard let r = i.ref else { throw PictureProblem.gone }
        return try await wait(Key(ref: r, width: width))
    }

    /// The picture itself; `progress`: the part of it that came, 0…1.
    public func whole(_ i: ToolImage, progress: @escaping @MainActor (Double) -> Void = { _ in }) async throws -> PictureBytes {
        guard let r = i.ref else {
            guard let b = i.held else { throw PictureProblem.gone }
            return b
        }
        let key = Key(ref: r, width: 0)
        if let b = use(r, { $0 == 0 }) { return b }
        if let p = refused[key] { throw p }
        let size = Double(i.bytes)
        let data = try await fetch(key) { client, r in
            try await client.whole(r) { n in
                guard size > 0 else { return }
                Task { @MainActor in progress(min(1, Double(n) / size)) }
            }
        }
        if i.bytes > 0, data.count < i.bytes { throw PictureProblem.unreached } // (cut short)
        return put(key, data)
    }

    private func wait(_ key: Key) async throws -> PictureBytes {
        if let p = refused[key] { throw p }
        ids += 1
        let id = ids
        return try await withTaskCancellationHandler {
            try await withCheckedThrowingContinuation { c in
                guard !Task.isCancelled else { return c.resume(throwing: CancellationError()) }
                let job = jobs[key] ?? {
                    let j = Job(key.ref, key.width)
                    jobs[key] = j
                    line.append(key)
                    return j
                }()
                job.waiting[id] = c
                next()
            }
        } onCancel: {
            Task { @MainActor in self.leave(key, id) }
        }
    }

    private func leave(_ key: Key, _ id: Int) {
        guard let job = jobs[key], let c = job.waiting.removeValue(forKey: id) else { return }
        c.resume(throwing: CancellationError())
        guard job.waiting.isEmpty else { return }
        if job.task == nil { // its turn never came
            line.removeAll { $0 == key }
            jobs[key] = nil
            return
        }
        let sleep = self.sleep // (a list lays out again: the box may be back at once)
        Task { [weak self, weak job] in
            try? await sleep(.milliseconds(250))
            guard let self, let job, job.waiting.isEmpty, self.jobs[key] === job else { return }
            self.jobs[key] = nil // (a box that comes back from here on asks anew)
            job.task?.cancel()
        }
    }

    private func next() {
        while running < atOnce, !line.isEmpty {
            let key = line.removeFirst()
            guard let job = jobs[key] else { continue }
            running += 1
            job.task = Task { [weak self] in
                let r: Result<Data, any Error>
                do {
                    guard let self else { return }
                    r = .success(try await self.fetch(key) { try await $0.copy(of: $1, width: key.width) })
                } catch { r = .failure(error) }
                self?.done(key, job, r)
            }
        }
    }

    private func done(_ key: Key, _ job: Job, _ r: Result<Data, any Error>) {
        running -= 1
        if jobs[key] === job { jobs[key] = nil }
        let out = r.map { put(key, $0) }
        for c in job.waiting.values { c.resume(with: out) }
        job.waiting = [:]
        next()
    }

    /// Asks, and asks again after a failure on the way (twice, a second and
    /// then four later); a session that ended is read from its history.
    private func fetch(_ key: Key, _ ask: @Sendable (AgentClient, PictureRef) async throws -> Data) async throws -> Data {
        var tries = 0
        var r = key.ref
        if moved.contains(r.session) { r.past = true }
        while true {
            do {
                return try await ask(client, r)
            } catch let e as AgentAPIError where e.status == 404 && !r.past {
                r.past = true
                do {
                    let d = try await ask(client, r)
                    moved.insert(r.session)
                    return d
                } catch let e as AgentAPIError where e.status == 404 || e.status == 403 {
                    refused[key] = .gone
                    throw PictureProblem.gone
                }
            } catch let e as AgentAPIError where e.status >= 400 && e.status < 500 && ![401, 408, 429].contains(e.status) {
                let p: PictureProblem = e.status == 422 ? .noCopy : .gone
                refused[key] = p
                throw p
            } catch {
                try Task.checkCancellation()
                tries += 1
                if tries > 2 { throw PictureProblem.unreached }
                try await sleep(.seconds(tries == 1 ? 1 : 4))
            }
        }
    }
}
