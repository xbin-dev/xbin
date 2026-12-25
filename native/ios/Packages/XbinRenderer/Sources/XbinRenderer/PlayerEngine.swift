#if canImport(UIKit)
import AVFoundation
import AVKit
import Observation
import UIKit
import XbinRendererModel

/// What a player plays, as the app loaded it: the asset, and what must live
/// as long as it does (a loader that feeds it from the workspace).
public struct XbinMedia {
    public let asset: AVURLAsset
    public let keep: AnyObject?

    public init(asset: AVURLAsset, keep: AnyObject? = nil) {
        self.asset = asset
        self.keep = keep
    }
}

/// The player of one `player` element (D419): ``PlayerModel`` decides, an
/// AVPlayer plays. The app makes it, feeds it (`load`, which throws a
/// ``XbinMediaProblem`` with the words to show) and stops it when the tile's
/// screen goes (``stop()``); the element's view shows it wherever it is
/// scrolled to. One plays at a time in the whole app.
@MainActor
@Observable
public final class XbinPlayer {
    public typealias Load = @MainActor (XbinPlayerRequest, @escaping @MainActor @Sendable (Double) -> Void) async throws -> XbinMedia

    public let request: XbinPlayerRequest
    public private(set) var model: PlayerModel
    /// The engine, once its file can be played.
    public private(set) var player: AVPlayer?
    /// A film's last picture, once it has played to its end.
    public private(set) var last: UIImage?
    /// It played to its end (the element's `ended`).
    @ObservationIgnored public var onEnded: (@MainActor () -> Void)?

    @ObservationIgnored private let load: Load
    @ObservationIgnored private var media: XbinMedia?
    @ObservationIgnored private var loading: Task<Void, Never>?
    /// It is to play once the phone's sound is its own.
    @ObservationIgnored private var taking = false
    @ObservationIgnored private var clock: Any?
    @ObservationIgnored private var watching: [NSKeyValueObservation] = []
    @ObservationIgnored private var notices: [any NSObjectProtocol] = []
    /// The film's full screen, while it is open.
    @ObservationIgnored private weak var full: UIViewController?

    public init(request: XbinPlayerRequest, load: @escaping Load) {
        self.request = request
        self.load = load
        model = PlayerModel(duration: request.duration)
    }

    public func send(_ e: PlayerModel.Event) {
        let was = model.isPlaying
        let effects = model.on(e)
        guard model.isPlaying, !was else {
            for x in effects { perform(x) }
            if was, !model.isPlaying { SoundFocus.release(self) }
            return
        }
        // the phone's sound first, then the player's
        taking = true
        SoundFocus.take(self) { [weak self] in
            guard let self else { return }
            taking = false
            if model.isPlaying { for x in effects { perform(x) } }
        }
    }

    /// The end: the sound stops and the file goes.
    public func stop() {
        loading?.cancel()
        loading = nil
        send(.pause)
        drop()
        full?.dismiss(animated: false)
    }

    /// The same film in the system's player, over everything; its own close
    /// comes back to where it was opened.
    public func openFull(from view: UIView) {
        guard let player, full == nil, var top = view.window?.rootViewController else { return }
        while let next = top.presentedViewController { top = next }
        guard !top.isBeingDismissed else { return }
        let c = AVPlayerViewController()
        c.player = player
        c.allowsPictureInPicturePlayback = false // (it stops when the tile's screen goes)
        c.speeds = PlayerModel.rates.map { AVPlaybackSpeed(rate: Float($0), localizedName: PlayerModel.rate($0)) }
        c.modalPresentationStyle = .overFullScreen // (.fullScreen takes the tile's screen away, and the tile stops)
        full = c
        top.present(c, animated: true)
    }

    private func perform(_ x: PlayerModel.Effect) {
        switch x {
        case .load: start()
        case .play: player?.playImmediately(atRate: Float(model.rate)) // (a speed chosen since counts)
        case .rate(let rate): player?.rate = Float(rate)
        case .pause: player?.pause()
        case .seek(let t): player?.seek(to: CMTime(seconds: t, preferredTimescale: 600), toleranceBefore: .zero, toleranceAfter: .zero)
        case .reportEnded:
            if request.video, last == nil { keepLast() }
            onEnded?()
        }
    }

    /// The picture the film ends on: what its box shows then, with no poster.
    private func keepLast() {
        guard let asset = media?.asset, let end = player?.currentItem?.duration, end.isNumeric else { return }
        Task { [weak self] in
            let shot = await Self.picture(of: asset, at: end)
            self?.last = shot
        }
    }

    nonisolated private static func picture(of asset: AVURLAsset, at time: CMTime) async -> UIImage? {
        let g = AVAssetImageGenerator(asset: asset)
        g.appliesPreferredTrackTransform = true
        g.maximumSize = CGSize(width: 1280, height: 1280)
        g.requestedTimeToleranceBefore = .positiveInfinity // (the last one there is)
        return (try? await g.image(at: time).image).map { UIImage(cgImage: $0) }
    }

    private func start() {
        loading?.cancel()
        drop()
        loading = Task { [weak self] in
            guard let self else { return }
            do {
                let m = try await self.load(self.request) { [weak self] part in self?.send(.loaded(part)) }
                let (length, plays) = try await m.asset.load(.duration, .isPlayable)
                guard !Task.isCancelled else { return }
                guard plays else { throw XbinMediaProblem("It can't be played") }
                self.begin(m)
                self.send(.ready(length.seconds))
            } catch {
                guard !Task.isCancelled else { return }
                self.send(.failed((error as? XbinMediaProblem)?.words ?? "It can't be played"))
            }
        }
    }

    private func begin(_ m: XbinMedia) {
        media = m
        let item = AVPlayerItem(asset: m.asset)
        item.audioTimePitchAlgorithm = .timeDomain // (a voice at double speed keeps its pitch)
        let p = AVPlayer(playerItem: item)
        player = p
        clock = p.addPeriodicTimeObserver(forInterval: CMTime(seconds: 0.25, preferredTimescale: 600), queue: .main) { [weak self] t in
            MainActor.assumeIsolated { self?.send(.time(t.seconds)) }
        }
        // It stops by itself (a call, the headphones out, the film's own
        // controls): what it does by the time this is heard, not what it did.
        watching = [p.observe(\.timeControlStatus) { [weak self] _, _ in Task { @MainActor in self?.look() } },
                    item.observe(\.status) { [weak self] _, _ in Task { @MainActor in self?.look() } }]
        let center = NotificationCenter.default
        notices = [
            center.addObserver(forName: AVPlayerItem.didPlayToEndTimeNotification, object: item, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.send(.ended) }
            },
            center.addObserver(forName: AVPlayerItem.failedToPlayToEndTimeNotification, object: item, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.send(.failed("The rest didn't come")) }
            },
            center.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { [weak self] _ in
                MainActor.assumeIsolated { self?.send(.pause) }
            },
        ]
    }

    private func look() {
        guard let player else { return }
        if player.currentItem?.status == .failed { return send(.failed("It can't be played")) }
        guard !taking else { return }
        send(.engine(playing: player.timeControlStatus != .paused))
    }

    private func drop() {
        if let clock { player?.removeTimeObserver(clock) }
        clock = nil
        watching = []
        notices.forEach { NotificationCenter.default.removeObserver($0) }
        notices = []
        player?.replaceCurrentItem(with: nil)
        player = nil
        last = nil
        media = nil
    }
}

/// Why a file can't be played, in a few words.
public struct XbinMediaProblem: Error, Sendable, Equatable {
    public let words: String
    public init(_ words: String) { self.words = words }
}

/// Whose sound it is: one player's at a time, and the phone's audio session
/// only while it plays — music another app plays goes on after. The session
/// is turned on and off on a queue of its own (either may take a while), in
/// the order it was asked.
@MainActor
enum SoundFocus {
    private static weak var holder: XbinPlayer?
    private static let session = SoundSession()

    static func take(_ p: XbinPlayer, then play: @escaping @MainActor @Sendable () -> Void) {
        let other = holder
        holder = p // (first: the other's pause then gives nothing back)
        if let other, other !== p { other.send(.pause) }
        session.on(film: p.request.video, then: play)
    }

    static func release(_ p: XbinPlayer) {
        guard holder === p else { return }
        holder = nil
        session.off()
    }
}

/// The audio session, on its queue.
private final class SoundSession: @unchecked Sendable {
    private let queue = DispatchQueue(label: "dev.xbin.sound")
    /// What the app's session was before a player's.
    private var before: (AVAudioSession.Category, AVAudioSession.Mode, AVAudioSession.CategoryOptions)?

    func on(film: Bool, then play: @escaping @MainActor @Sendable () -> Void) {
        queue.async { [self] in
            let s = AVAudioSession.sharedInstance()
            if before == nil { before = (s.category, s.mode, s.categoryOptions) }
            try? s.setCategory(.playback, mode: film ? .moviePlayback : .default)
            try? s.setActive(true)
            Task { @MainActor in play() }
        }
    }

    func off() {
        queue.async { [self] in
            let s = AVAudioSession.sharedInstance()
            try? s.setActive(false, options: .notifyOthersOnDeactivation)
            if let b = before { try? s.setCategory(b.0, mode: b.1, options: b.2) }
            before = nil
        }
    }
}
#endif
