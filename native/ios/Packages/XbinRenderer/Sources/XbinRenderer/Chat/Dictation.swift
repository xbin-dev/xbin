#if canImport(UIKit)
import SwiftUI
import XbinRendererModel

/// The app's mic as a composer sees it (D241, D426): the engine, on-device
/// system speech, and who is heard (``DictationDesk``) are the app's
/// (App/Tiles/Dictation.swift). A composer names itself by its key and learns
/// of its own dictation alone. Observable, so what a view reads redraws it.
@MainActor
public protocol XbinDictation: AnyObject {
    /// On-device recognition is there, and the person hasn't refused it.
    var available: Bool { get }
    /// The input's level, 0…1.
    var level: Double { get }
    /// When the mic went on.
    var startedAt: Date? { get }
    /// The words so far; nil: this composer isn't dictated into.
    func state(_ composer: String) -> DictationState?
    /// Why it couldn't start, in a line.
    func problem(_ composer: String) -> String?
    /// The person tapped its mic. Nothing else calls this.
    func start(_ composer: String)
    /// ✓: the words, for its draft; the mic goes off.
    func accept(_ composer: String) -> String
    /// ✕, or the composer went: nothing of it is kept.
    func cancel(_ composer: String)
}

/// The app's mic for one composer.
@MainActor
public struct ComposerEar {
    public let app: any XbinDictation
    public let composer: String

    public init(app: any XbinDictation, composer: String) {
        self.app = app
        self.composer = composer
    }

    var state: DictationState? { app.state(composer) }
    func start() { app.start(composer) }
    func accept() -> String { app.accept(composer) }
    func cancel() { app.cancel(composer) }
}

/// What replaces a composer bar's field while dictating: the level, the time,
/// the words so far as a dashed draft, Cancel and ✓. (A box shows the words in
/// the text's own place: ``ComposerBoxView``.)
struct DictationBar: View {
    let ear: ComposerEar
    let heard: DictationState
    let done: @MainActor (String) -> Void

    var body: some View {
        HStack(alignment: .center, spacing: 8) {
            Button { ear.cancel() } label: {
                Image(systemName: XbinIcons.UI.close).font(.footnote.weight(.bold)).foregroundStyle(XbinColor.muted)
                    .frame(width: 36, height: 36)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Cancel dictation")
            VStack(alignment: .leading, spacing: 4) {
                EarLine(ear: ear, heard: heard)
                HeardText(heard: heard)
                    .font(.callout)
                    .lineLimit(4)
                    .frame(maxWidth: .infinity, alignment: .leading)
                    .padding(8)
                    .overlay(RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, style: StrokeStyle(lineWidth: 1, dash: [4, 3])))
            }
            Button { done(ear.accept()) } label: {
                Image(systemName: "checkmark").font(.body.weight(.semibold)).foregroundStyle(XbinColor.onAccent)
                    .frame(width: 36, height: 36).background(XbinColor.accent, in: .xbinPlate)
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Use these words")
            .accessibilityIdentifier("composer-dictation-done")
        }
        .accessibilityElement(children: .contain)
    }
}

/// The words so far.
struct HeardText: View {
    let heard: DictationState

    var body: some View {
        Text(verbatim: heard.words.isEmpty ? "Listening" : heard.words)
            .foregroundStyle(heard.words.isEmpty ? XbinColor.muted : XbinColor.text)
            .accessibilityLabel(Text(verbatim: heard.words.isEmpty ? "Listening" : "Heard: \(heard.words)"))
            .accessibilityIdentifier("composer-heard")
    }
}

/// The level and the time while the mic is on; that it is off, where the
/// words wait to be accepted.
struct EarLine: View {
    let ear: ComposerEar
    let heard: DictationState
    @Environment(\.accessibilityReduceMotion) private var reduceMotion

    var body: some View {
        HStack(spacing: 6) {
            if heard.hearing {
                if !reduceMotion { LevelMeter(level: ear.app.level) }
                TimelineView(.periodic(from: .now, by: 1)) { ctx in
                    Text(verbatim: Dictated.clock(ear.app.startedAt, now: ctx.date)).monospacedDigit()
                }
            } else {
                Image(systemName: "mic.slash").accessibilityHidden(true)
                Text(verbatim: "Paused")
            }
        }
        .font(.footnote)
        .foregroundStyle(XbinColor.muted)
        .accessibilityElement(children: .combine)
        .accessibilityIdentifier("composer-ear")
    }
}

/// Five bars that follow the input's level (the one moving element; a
/// static line with reduced motion).
private struct LevelMeter: View {
    let level: Double

    var body: some View {
        HStack(alignment: .bottom, spacing: 2) {
            ForEach(0..<5, id: \.self) { i in
                Rectangle()
                    .fill(Double(i) / 5 < level ? XbinColor.accent : XbinColor.border)
                    .frame(width: 3, height: 4 + CGFloat(i) * 2)
            }
        }
        .accessibilityHidden(true)
    }
}
#endif
