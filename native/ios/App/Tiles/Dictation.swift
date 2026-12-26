import AVFoundation
import Foundation
import Observation
import Speech
import UIKit
import XbinRenderer
import XbinRendererModel

// The mic of a composer (D241; any tile's that asks with `dictate` since
// D426): the system's speech recognition, on this device only
// (`requiresOnDeviceRecognition` — no audio leaves the phone, no third-party
// speech), into the draft. The renderer draws it; nothing is sent by voice.
//
// A tile gets no microphone: it gets the words the person accepted, as if
// typed. What was said and what is being said stay here until ✓, and the mic
// goes on by the person's tap alone — the tile has no call for it, and learns
// of none of this. Who is heard is ``DictationDesk``'s (tested on Linux).

/// Who hears in this app, and what.
@MainActor
@Observable
final class DictationRoom {
    static let shared = DictationRoom()

    private(set) var desk = DictationDesk()
    private(set) var available = false
    private(set) var level = 0.0
    private(set) var startedAt: Date?
    private var problems: [DictationSeat: String] = [:]
    @ObservationIgnored private let ear: any Ear
    /// Whether the seat whose mic is on is still before the person: asked as the sound comes in.
    @ObservationIgnored private var inFront: @MainActor () -> Bool = { false }
    @ObservationIgnored private var looked = Date.distantPast
    @ObservationIgnored private var observers: [any NSObjectProtocol] = []

    init() {
        #if DEBUG
        ear = ScriptedEar.asked ?? SpeechEar()
        #else
        ear = SpeechEar()
        #endif
        refreshAvailable()
        let nc = NotificationCenter.default
        // Away from the app, and while a call or Siri has the microphone: off. What was heard waits in its box.
        observers.append(nc.addObserver(forName: UIApplication.didEnterBackgroundNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { DictationRoom.shared.change { $0.hush() } }
        })
        observers.append(nc.addObserver(forName: AVAudioSession.interruptionNotification, object: nil, queue: .main) { _ in
            MainActor.assumeIsolated { DictationRoom.shared.change { $0.hush() } }
        })
    }

    func refreshAvailable() {
        let now = ear.available
        if now != available { available = now }
    }

    func problem(_ seat: DictationSeat) -> String? { problems[seat] }

    /// Every change of who is heard; nobody, and the mic is off.
    @discardableResult
    func change<T>(_ act: (inout DictationDesk) -> T) -> T {
        let was = desk.on
        let r = act(&desk)
        if was != nil, desk.on == nil { close() }
        return r
    }

    private func close() {
        ear.close()
        level = 0
        startedAt = nil
        inFront = { false }
    }

    /// The person tapped the mic of `seat`.
    func start(_ seat: DictationSeat, inFront: @escaping @MainActor () -> Bool) {
        if desk.on != nil { change { $0.hush() } } // one listener at a time
        guard let turn = change({ $0.tapped(seat, inFront: inFront()) }) else { return }
        problems[seat] = nil
        Task { @MainActor in
            let no = await ear.ready() // (the system asks, the first time)
            refreshAvailable()
            guard desk.wants(turn) else { return }
            guard no == nil, inFront(), UIApplication.shared.applicationState != .background else {
                change { $0.hush() }
                problems[seat] = no
                return
            }
            self.inFront = inFront
            looked = Date()
            change { $0.began(turn) }
            startedAt = Date()
            let failed = ear.open { DictationRoom.shared.took($0, turn, seat) }
            if let failed {
                change { $0.drop(seat) }
                problems[seat] = failed
            }
        }
    }

    private func took(_ h: Heard, _ turn: DictationDesk.Turn, _ seat: DictationSeat) {
        guard desk.wants(turn) else { return }
        switch h {
        case .words(let text, let ended): change { $0.heard(text, ended: ended, turn) }
        case .level(let l):
            level = l
            // something came over the tile — the switcher, an approval, another window: it hears no more
            guard Date().timeIntervalSince(looked) > 0.3 else { return }
            looked = Date()
            if !inFront() { change { $0.hush() } }
        case .over(let why):
            change { $0.hush() }
            if let why, desk.state(seat) == nil { problems[seat] = why }
        }
    }

    // MARK: What is heard

    enum Heard: Sendable {
        /// The words of this phrase, or of all of it; `ended`: a pause closed it.
        case words(String, ended: Bool)
        case level(Double)
        /// The recognizer stopped by itself, and why where nothing was heard.
        case over(String?)
    }

    /// What turns sound into words.
    @MainActor
    protocol Ear {
        var available: Bool { get }
        /// The permissions, asked for the first time; why not, in a line.
        func ready() async -> String?
        /// The mic goes on; why it couldn't, in a line.
        func open(_ heard: @escaping @MainActor @Sendable (Heard) -> Void) -> String?
        func close()
    }
}

/// One tile's view of it (``NativeTileRuntime/dictation``): its composers by
/// their keys, and nobody else's words.
@MainActor
final class TileDictation: XbinDictation {
    private let view = UUID()
    private let inFront: @MainActor () -> Bool
    private var room: DictationRoom { .shared }

    init(inFront: @escaping @MainActor () -> Bool) { self.inFront = inFront }

    var available: Bool { room.available }
    var level: Double { room.level }
    var startedAt: Date? { room.startedAt }
    func state(_ composer: String) -> DictationState? { room.desk.state(seat(composer)) }
    func problem(_ composer: String) -> String? { room.problem(seat(composer)) }
    func start(_ composer: String) { room.start(seat(composer), inFront: inFront) }
    func accept(_ composer: String) -> String { room.change { $0.accept(seat(composer)) } }
    func cancel(_ composer: String) { room.change { $0.drop(seat(composer)) } }

    /// The tile's screen went, or its document ended.
    func left() { room.change { $0.left(view) } }

    private func seat(_ composer: String) -> DictationSeat { DictationSeat(view: view, composer: composer) }
}

/// The system's recognizer, on this device alone.
@MainActor
private final class SpeechEar: DictationRoom.Ear {
    private let recognizer = SFSpeechRecognizer(locale: Locale.current)
    private var engine: AVAudioEngine?
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private var task: SFSpeechRecognitionTask?

    var available: Bool {
        recognizer?.supportsOnDeviceRecognition == true
            && SFSpeechRecognizer.authorizationStatus() != .denied && SFSpeechRecognizer.authorizationStatus() != .restricted
            && AVAudioApplication.shared.recordPermission != .denied
    }

    func ready() async -> String? {
        let speech = await withCheckedContinuation { (c: CheckedContinuation<SFSpeechRecognizerAuthorizationStatus, Never>) in
            SFSpeechRecognizer.requestAuthorization { c.resume(returning: $0) }
        }
        guard speech == .authorized else { return "Speech recognition is off for xbin in Settings." }
        guard await AVAudioApplication.requestRecordPermission() else { return "The microphone is off for xbin in Settings." }
        guard let recognizer, recognizer.isAvailable, recognizer.supportsOnDeviceRecognition else {
            return "Dictation isn’t available on this device now."
        }
        return nil
    }

    func open(_ heard: @escaping @MainActor @Sendable (DictationRoom.Heard) -> Void) -> String? {
        guard let recognizer else { return "Dictation isn’t available on this device now." }
        do {
            let session = AVAudioSession.sharedInstance()
            try session.setCategory(.record, mode: .measurement, options: .duckOthers)
            try session.setActive(true, options: .notifyOthersOnDeactivation)
            let req = SFSpeechAudioBufferRecognitionRequest()
            req.requiresOnDeviceRecognition = true
            req.shouldReportPartialResults = true
            let engine = AVAudioEngine()
            let input = engine.inputNode
            let format = input.outputFormat(forBus: 0)
            input.installTap(onBus: 0, bufferSize: 1024, format: format, block: Self.tap(feeding: req, heard))
            engine.prepare()
            try engine.start()
            self.engine = engine
            request = req
            task = recognizer.recognitionTask(with: req, resultHandler: Self.results(heard))
            return nil
        } catch {
            close()
            return "The microphone is busy."
        }
    }

    func close() {
        guard engine != nil || task != nil else { return }
        engine?.stop()
        engine?.inputNode.removeTap(onBus: 0)
        request?.endAudio()
        task?.cancel()
        engine = nil
        request = nil
        task = nil
        try? AVAudioSession.sharedInstance().setActive(false, options: .notifyOthersOnDeactivation)
    }

    // The audio thread's and the recognizer's callbacks, made where nothing
    // is isolated: they run off the main thread, and hop to it.

    nonisolated static func tap(feeding req: SFSpeechAudioBufferRecognitionRequest,
                                _ heard: @escaping @MainActor @Sendable (DictationRoom.Heard) -> Void) -> AVAudioNodeTapBlock {
        nonisolated(unsafe) let feed = req
        return { buffer, _ in
            feed.append(buffer)
            let level = level(of: buffer)
            Task { @MainActor in heard(.level(level)) }
        }
    }

    nonisolated static func results(_ heard: @escaping @MainActor @Sendable (DictationRoom.Heard) -> Void) -> (SFSpeechRecognitionResult?, (any Error)?) -> Void {
        return { result, error in
            let text = result?.bestTranscription.formattedString
            let ended = result?.speechRecognitionMetadata != nil
            let over = error != nil || result?.isFinal == true
            Task { @MainActor in
                if let text { heard(.words(text, ended: ended)) }
                if over { heard(.over("Nothing was heard.")) }
            }
        }
    }

    /// The buffer's loudness, 0…1, for the meter.
    nonisolated static func level(of buffer: AVAudioPCMBuffer) -> Double {
        guard let ch = buffer.floatChannelData?[0], buffer.frameLength > 0 else { return 0 }
        var sum: Float = 0
        for i in 0..<Int(buffer.frameLength) { sum += ch[i] * ch[i] }
        let rms = (sum / Float(buffer.frameLength)).squareRoot()
        return min(1, max(0, Double(rms) * 8))
    }
}

#if DEBUG
/// A Debug build's `-XbinDictates "check the exports | and tell finance"` (the
/// UI tests; a simulator recognizes nothing on the device): these words are
/// heard one after another, a bar being a pause after which the recognizer
/// begins again, then silence. No microphone, no permission.
@MainActor
private final class ScriptedEar: DictationRoom.Ear {
    static var asked: ScriptedEar? { UserDefaults.standard.string(forKey: "XbinDictates").map { ScriptedEar($0) } }

    private let phrases: [[Substring]]
    private var saying: Task<Void, Never>?

    init(_ words: String) { phrases = words.split(separator: "|").map { $0.split(separator: " ") } }

    let available = true
    func ready() async -> String? { nil }

    func open(_ heard: @escaping @MainActor @Sendable (DictationRoom.Heard) -> Void) -> String? {
        saying = Task { @MainActor [phrases] in
            for phrase in phrases {
                for n in phrase.indices {
                    try? await Task.sleep(for: .milliseconds(120))
                    if Task.isCancelled { return }
                    heard(.level(Double(n % 4 + 1) / 5))
                    heard(.words(phrase[...n].joined(separator: " "), ended: n == phrase.count - 1))
                }
            }
            while !Task.isCancelled {
                try? await Task.sleep(for: .milliseconds(200))
                if !Task.isCancelled { heard(.level(0.1)) }
            }
        }
        NSLog("xbin-ear open")
        return nil
    }

    func close() {
        guard saying != nil else { return }
        saying?.cancel()
        saying = nil
        NSLog("xbin-ear closed")
    }
}
#endif
