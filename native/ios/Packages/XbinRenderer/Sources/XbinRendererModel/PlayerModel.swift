import Foundation
import XbinCore

/// What a `player` does (D419), apart from the sound: its state, what each
/// thing that happens makes of it, and what the engine is told. The view and
/// the AVPlayer behind it (Player.swift) follow it.
public struct PlayerModel: Sendable, Equatable {
    public enum Phase: Sendable, Equatable {
        /// Nothing asked of it yet.
        case idle
        /// Its file is on its way; how much is here (0 to 1), where it must all come first.
        case loading(Double?)
        case paused
        case playing
        /// It played to its end: a play begins again.
        case ended
        /// It can't be played, and why.
        case failed(String)
    }

    /// What happened.
    public enum Event: Sendable, Equatable {
        /// The person's play or pause.
        case toggle
        /// Part of the file is here.
        case loaded(Double)
        /// It can play; how long it is, in seconds.
        case ready(Double?)
        /// The engine started or stopped by itself (a call came in, the headphones went).
        case engine(playing: Bool)
        case time(Double)
        case ended
        case failed(String)
        /// The person holds the scrubber at a moment, or let go of it.
        case scrub(Double)
        case scrubbed
        /// A step from where it is (VoiceOver's up and down, the arrow keys).
        case skip(Double)
        /// The next speed.
        case faster
        /// Another player started, or the screen went.
        case pause
    }

    /// What the engine does about it, in order.
    public enum Effect: Sendable, Equatable {
        case load, play(rate: Double), pause, seek(Double), rate(Double), reportEnded
    }

    public static let rates: [Double] = [1, 1.5, 2]
    /// A step of VoiceOver's, in seconds.
    public static let step = 15.0

    public private(set) var phase: Phase = .idle
    public private(set) var position = 0.0
    /// Seconds; nil: not known.
    public private(set) var duration: Double?
    public private(set) var rate = 1.0
    /// Where the person holds the scrubber.
    public private(set) var held: Double?
    /// A play waits for the file.
    public private(set) var wants = false

    /// `duration`: what the tile says, until the file says.
    public init(duration: Double? = nil) {
        self.duration = duration.flatMap { $0.isFinite && $0 > 0 ? $0 : nil }
    }

    public var isPlaying: Bool { phase == .playing }
    public var isLoading: Bool { if case .loading = phase { return true } else { return false } }
    public var problem: String? { if case .failed(let why) = phase { return why } else { return nil } }
    /// The play button shows pause: it plays, or will as soon as it can.
    public var showsPause: Bool { phase == .playing || (isLoading && wants) }
    /// The moment shown.
    public var shown: Double { held ?? position }
    /// A film's controls lie over its picture: while it stands still, a
    /// moment after a touch, while the scrubber is held, and always for VoiceOver.
    public func showsControls(touched: Bool, voiceOver: Bool) -> Bool { !isPlaying || touched || voiceOver || held != nil }
    /// How long after a touch, in seconds.
    public static let controlsStay = 3.0
    /// The scrubber can be moved.
    public var canSeek: Bool { (duration ?? 0) > 0 && problem == nil }

    public mutating func on(_ e: Event) -> [Effect] {
        switch e {
        case .toggle:
            switch phase {
            case .idle, .failed:
                (phase, wants) = (.loading(nil), true)
                return [.load]
            case .loading:
                wants.toggle()
                return []
            case .playing:
                phase = .paused
                return [.pause]
            case .paused:
                phase = .playing
                return [.play(rate: rate)]
            case .ended:
                (phase, position) = (.playing, 0)
                return [.seek(0), .play(rate: rate)]
            }
        case .loaded(let part):
            guard isLoading else { return [] }
            phase = .loading(min(1, max(0, part)))
            return []
        case .ready(let seconds):
            if let s = seconds, s.isFinite, s > 0 { duration = s }
            guard isLoading else { return [] }
            phase = wants ? .playing : .paused
            var out: [Effect] = position > 0 ? [.seek(position)] : []
            if wants { out.append(.play(rate: rate)) }
            wants = false
            return out
        case .engine(let playing):
            if playing, phase == .paused || phase == .ended { phase = .playing }
            if !playing, phase == .playing { phase = .paused }
            return []
        case .time(let t):
            guard t.isFinite, held == nil, phase == .playing || phase == .paused else { return [] }
            position = clamp(t)
            return []
        case .ended:
            guard phase == .playing || phase == .paused else { return [] }
            phase = .ended
            if let duration { position = duration }
            return [.pause, .reportEnded]
        case .failed(let why):
            (phase, wants, held) = (.failed(why), false, nil)
            return [.pause]
        case .scrub(let t):
            guard canSeek else { return [] }
            held = clamp(t)
            return []
        case .scrubbed:
            guard let t = held else { return [] }
            held = nil
            return seek(t)
        case .skip(let by):
            guard canSeek else { return [] }
            return seek(position + by)
        case .faster:
            rate = Self.rates[((Self.rates.firstIndex(of: rate) ?? -1) + 1) % Self.rates.count]
            return phase == .playing ? [.rate(rate)] : []
        case .pause:
            wants = false
            guard phase == .playing else { return [] }
            phase = .paused
            return [.pause]
        }
    }

    /// Goes to a moment: at once where the file is there, else when it is.
    private mutating func seek(_ t: Double) -> [Effect] {
        position = clamp(t)
        switch phase {
        case .playing, .paused: return [.seek(position)]
        case .ended:
            phase = .paused
            return [.seek(position)]
        default: return []
        }
    }

    private func clamp(_ t: Double) -> Double { min(max(0, t), duration ?? .greatestFiniteMagnitude) }

    // MARK: words

    /// 0:07, 3:20, 1:02:03.
    public static func time(_ seconds: Double?) -> String {
        let t = seconds.map { $0.isFinite && $0 > 0 ? Int(min($0, 359_999)) : 0 } ?? 0
        func two(_ x: Int) -> String { x < 10 ? "0\(x)" : "\(x)" }
        let h = t / 3600, m = t / 60 % 60
        return h > 0 ? "\(h):\(two(m)):\(two(t % 60))" : "\(m):\(two(t % 60))"
    }

    /// The same, read out: "3 minutes 20 seconds".
    public static func spokenTime(_ seconds: Double?) -> String {
        let t = seconds.map { $0.isFinite && $0 > 0 ? Int(min($0, 359_999)) : 0 } ?? 0
        func part(_ n: Int, _ one: String) -> String? { n == 0 ? nil : n == 1 ? "1 \(one)" : "\(n) \(one)s" }
        let parts = [part(t / 3600, "hour"), part(t / 60 % 60, "minute"), part(t % 60, "second")].compactMap { $0 }
        return parts.isEmpty ? "0 seconds" : parts.joined(separator: " ")
    }

    /// 1×, 1.5×, 2×.
    public static func rate(_ r: Double) -> String { "\(Props.number(r))×" }
}
