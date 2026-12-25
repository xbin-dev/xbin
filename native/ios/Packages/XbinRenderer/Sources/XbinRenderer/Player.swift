#if canImport(UIKit)
import AVFoundation
import SwiftUI
import XbinCore
import XbinRendererModel

/// `player` (D419): sound with its play button, a scrubber, the times and the
/// speed; film in a box of its own shape, a poster until it plays and again at
/// its end, its controls over the picture, full screen from there in the
/// system's player. The app keeps what plays
/// (``XbinServices/player``), so it goes on when this is scrolled away.
struct PlayerNodeView: View {
    let node: XbinNode
    @Environment(\.xbin) private var cx
    @Environment(\.xbinPlacement) private var placement

    var body: some View {
        let p = node.props
        let src = p.string("src") ?? ""
        let video = p.string("kind") == "video"
        let request = XbinPlayerRequest(key: node.key, src: src, video: video, duration: p.number("duration"))
        // (without the app's player: the controls alone, still)
        let player = src.isEmpty ? nil : cx?.services.player?(request)
        let title = p.string("title") ?? ""
        let model = player?.model ?? PlayerModel(duration: request.duration)
        let send: @MainActor (PlayerModel.Event) -> Void = { player?.send($0) }
        Group {
            if video {
                FilmView(title: title, poster: p.string("poster") ?? "", box: Self.box(p), model: model, player: player?.player, last: player?.last, send: send) { player?.openFull(from: $0) }
            } else {
                SoundView(title: title, model: model, plate: placement != .list && placement != .card, send: send)
            }
        }
        .onAppear { player?.onEnded = ended }
        .onChange(of: player.map(ObjectIdentifier.init)) { _, _ in player?.onEnded = ended }
    }

    private var ended: @MainActor () -> Void {
        { [weak cx, node] in if node.listens(to: "ended") { cx?.emit(node, "ended") } }
    }

    /// The film's shape: its own, else 16:9.
    private static func box(_ p: Props) -> CGFloat {
        guard let w = p.number("w"), let h = p.number("h"), w >= 1, h >= 1 else { return 16 / 9 }
        return CGFloat(w / h)
    }
}

private struct SoundView: View {
    let title: String
    let model: PlayerModel
    let plate: Bool
    let send: @MainActor (PlayerModel.Event) -> Void

    var body: some View {
        HStack(spacing: 12) {
            Button { send(.toggle) } label: { PlayFace(model: model, side: 44) }
                .buttonStyle(.plain)
                .accessibilityLabel(model.showsPause ? "Pause" : "Play")
                .accessibilityIdentifier("player-play")
            VStack(alignment: .leading, spacing: 2) {
                if !title.isEmpty { Text(verbatim: title).font(.subheadline.weight(.semibold)).lineLimit(2) }
                Scrubber(model: model, send: send)
                foot.font(.footnote).monospacedDigit().foregroundStyle(XbinColor.muted)
            }
        }
        .padding(.horizontal, plate ? 12 : 0).padding(.vertical, plate ? 10 : 2)
        .background(plate ? XbinColor.surface : Color.clear, in: .xbinPlate)
        .overlay { if plate { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1).allowsHitTesting(false) } }
        .accessibilityElement(children: .contain)
        .accessibilityLabel(Text(verbatim: title.isEmpty ? "Sound" : title))
    }

    /// Where it is, or why it isn't played; how long it is; how fast.
    private var foot: some View {
        HStack(spacing: 12) {
            if let why = model.problem {
                Text(verbatim: why).foregroundStyle(XbinColor.toneText(.danger))
            } else {
                Text(verbatim: PlayerModel.time(model.shown)).accessibilityIdentifier("player-at")
            }
            Spacer(minLength: 0)
            Text(verbatim: model.duration == nil ? "–:––" : PlayerModel.time(model.duration))
                .accessibilityHidden(model.duration == nil)
                .accessibilityIdentifier("player-long")
            Button { send(.faster) } label: {
                Text(verbatim: PlayerModel.rate(model.rate)).fontWeight(.semibold).foregroundStyle(XbinColor.text)
                    .padding(.horizontal, 8).padding(.vertical, 3)
                    .frame(minWidth: 44)
                    .background(XbinColor.fill, in: .xbinPlate)
                    .padding(.vertical, 6)
                    .contentShape(Rectangle())
            }
            .buttonStyle(.plain)
            .accessibilityLabel("Speed")
            .accessibilityValue(PlayerModel.rate(model.rate))
            .accessibilityIdentifier("player-rate")
        }
    }
}

/// Where it is, to be moved: by hand, or a step at a time with VoiceOver.
private struct Scrubber: View {
    let model: PlayerModel
    let send: @MainActor (PlayerModel.Event) -> Void

    var body: some View {
        let at = mainBinding(get: { min(model.shown, model.duration ?? 1) }, set: { (v: Double) in send(.scrub(v)) })
        return Slider(value: at, in: 0...max(model.duration ?? 1, 0.1)) { editing in if !editing { send(.scrubbed) } }
            .controlSize(.small)
            .tint(XbinColor.accent)
            .disabled(!model.canSeek)
            .accessibilityLabel("Position")
            .accessibilityValue("\(PlayerModel.spokenTime(model.shown)) of \(PlayerModel.spokenTime(model.duration))")
            .accessibilityAdjustableAction { d in send(.skip(d == .increment ? PlayerModel.step : -PlayerModel.step)) }
            .accessibilityIdentifier("player-seek")
    }
}

/// The play button: play, pause, or how much of the file is here.
private struct PlayFace: View {
    let model: PlayerModel
    let side: CGFloat

    var body: some View {
        RoundedRectangle.xbinPlate.fill(XbinColor.accent)
            .frame(width: side, height: side)
            .overlay {
                if case .loading(let part) = model.phase, model.wants {
                    if let part {
                        ZStack {
                            Circle().stroke(XbinColor.onAccent.opacity(0.35), lineWidth: 3)
                            Circle().trim(from: 0, to: max(0.03, part)).stroke(XbinColor.onAccent, lineWidth: 3).rotationEffect(.degrees(-90))
                        }
                        .frame(width: side * 0.45, height: side * 0.45)
                    } else {
                        ProgressView().tint(XbinColor.onAccent)
                    }
                } else {
                    Image(systemName: model.isPlaying ? "pause.fill" : model.phase == .ended ? "arrow.counterclockwise" : "play.fill")
                        .font(side > 50 ? .title2 : .title3).foregroundStyle(XbinColor.onAccent)
                }
            }
            .contentShape(Rectangle())
    }
}

private struct FilmView: View {
    let title: String
    let poster: String
    let box: CGFloat
    let model: PlayerModel
    let player: AVPlayer?
    /// What it ended on.
    let last: UIImage?
    let send: @MainActor (PlayerModel.Event) -> Void
    /// To full screen, from the view it is shown in.
    let full: @MainActor (UIView) -> Void
    @Environment(\.xbinImages) private var images
    @Environment(\.accessibilityVoiceOverEnabled) private var voiceOver
    @State private var picture: UIImage?
    /// There is a picture of the film to see.
    @State private var drawn = false
    @State private var stage = FilmStage()
    /// It was touched, or began, a moment ago; and how often.
    @State private var touched = false
    @State private var touches = 0

    var body: some View {
        let shown = model.problem == nil ? player : nil
        // the poster until there is a picture to see, and again at its end: the box is never black
        let covered = shown == nil || !drawn || model.phase == .ended
        VStack(alignment: .leading, spacing: 6) {
            Color.clear
                .aspectRatio(box, contentMode: .fit)
                .overlay {
                    ZStack {
                        if let shown { FilmSurface(player: shown, stage: stage, drawn: $drawn).accessibilityHidden(true) }
                        if covered { still } else if model.showsControls(touched: touched, voiceOver: voiceOver) { controls }
                    }
                    .contentShape(Rectangle())
                    .onTapGesture {
                        if covered { if !model.isPlaying { send(.toggle) } } else if touched, model.isPlaying { touched = false } else { touch() }
                    }
                }
                .background(Color.black)
                .clipShape(.xbinPlate)
                .frame(maxHeight: 420)
                .accessibilityElement(children: .contain)
                .accessibilityLabel(Text(verbatim: title.isEmpty ? "Film" : title))
                .accessibilityIdentifier("film-box")
            if !title.isEmpty { Text(verbatim: title).font(.subheadline.weight(.semibold)).lineLimit(2) }
        }
        .onChange(of: shown.map(ObjectIdentifier.init)) { _, _ in drawn = false } // (loaded anew)
        .onChange(of: model.isPlaying) { _, on in if on { touch() } }
        .onChange(of: model.held == nil) { _, _ in touch() }
        .task(id: touches) {
            guard touched else { return }
            try? await Task.sleep(for: .seconds(PlayerModel.controlsStay))
            if !Task.isCancelled { touched = false }
        }
        .task(id: poster) {
            guard !poster.isEmpty else { picture = nil; return }
            let l = await XbinImages.load(poster, with: images)
            if !Task.isCancelled { picture = l?.image }
        }
    }

    private func touch() {
        touched = true
        touches += 1
    }

    /// Its poster, or what it ended on, and the way to play it.
    private var still: some View {
        ZStack {
            if let p = picture ?? last { Image(uiImage: p).resizable().scaledToFill() }
            VStack(spacing: 10) {
                if !model.isPlaying { // (it plays: the first picture is a moment away)
                    Button { send(.toggle) } label: { PlayFace(model: model, side: 56) }
                        .buttonStyle(.plain)
                        .accessibilityLabel(Text(verbatim: model.wants ? "Loading" : "\(model.phase == .ended ? "Play again" : "Play") \(title.isEmpty ? "film" : title)"))
                        .accessibilityIdentifier("film-play")
                }
                if let why = model.problem {
                    Text(verbatim: why).font(.footnote).foregroundStyle(XbinColor.toneText(.danger))
                        .padding(.horizontal, 8).padding(.vertical, 3)
                        .background(XbinColor.surface, in: .xbinPlate)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .overlay(alignment: .bottomTrailing) {
            if let d = model.duration, !model.isPlaying {
                Text(verbatim: PlayerModel.time(d)).font(.caption).monospacedDigit().foregroundStyle(XbinColor.text)
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(XbinColor.surface, in: .xbinPlate)
                    .padding(8)
                    .accessibilityLabel(Text(verbatim: PlayerModel.spokenTime(d)))
            }
        }
    }

    /// Over the picture: play and pause in its middle, where it is and full screen at its foot.
    private var controls: some View {
        ZStack(alignment: .bottom) {
            Button { touch(); send(.toggle) } label: { PlayFace(model: model, side: 56) }
                .buttonStyle(.plain)
                .accessibilityLabel(model.showsPause ? "Pause" : "Play")
                .accessibilityIdentifier("film-toggle")
                .frame(maxWidth: .infinity, maxHeight: .infinity)
            HStack(spacing: 8) {
                Text(verbatim: PlayerModel.time(model.shown)).accessibilityIdentifier("film-at")
                Scrubber(model: model, send: send)
                Text(verbatim: model.duration == nil ? "–:––" : PlayerModel.time(model.duration)).accessibilityHidden(model.duration == nil)
                Button { if let v = stage.view { full(v) } } label: {
                    Image(systemName: "arrow.up.left.and.arrow.down.right").font(.footnote.weight(.semibold))
                        .frame(width: 44, height: 36)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .accessibilityLabel("Full screen")
                .accessibilityIdentifier("film-full")
            }
            .font(.caption).monospacedDigit().lineLimit(1).minimumScaleFactor(0.5).foregroundStyle(XbinColor.text)
            .padding(.leading, 10)
            .background(XbinColor.surface, in: .xbinPlate)
            .padding(8)
        }
    }
}

/// The view a film is in: full screen opens over what that is in.
@MainActor
private final class FilmStage { weak var view: UIView? }

/// The film's picture in its box, no more. (The system's player would bring
/// its controls; inside a tile's list it brought them without the picture.)
private struct FilmSurface: UIViewRepresentable {
    let player: AVPlayer
    let stage: FilmStage
    /// It has a picture to show.
    @Binding var drawn: Bool

    func makeCoordinator() -> Coordinator { Coordinator() }

    func makeUIView(context: Context) -> FilmPicture {
        let v = FilmPicture(frame: .zero)
        v.film?.player = player
        stage.view = v
        context.coordinator.watch(v) { drawn = $0 }
        return v
    }

    func updateUIView(_ v: FilmPicture, context: Context) {
        stage.view = v
        if v.film?.player !== player { v.film?.player = player }
    }

    @MainActor
    final class Coordinator {
        private var watching: NSKeyValueObservation?
        private var told = false
        private var tell: (@MainActor (Bool) -> Void)?

        func watch(_ v: FilmPicture, _ tell: @escaping @MainActor (Bool) -> Void) {
            self.tell = tell
            watching = v.film?.observe(\.isReadyForDisplay, options: [.initial, .new]) { [weak self, weak v] _, _ in
                Task { @MainActor in if let film = v?.film { self?.now(film.isReadyForDisplay) } }
            }
        }

        private func now(_ ready: Bool) {
            guard ready != told else { return }
            told = ready
            tell?(ready)
        }
    }
}

private final class FilmPicture: UIView {
    override class var layerClass: AnyClass { AVPlayerLayer.self }
    var film: AVPlayerLayer? { layer as? AVPlayerLayer }
}
#endif
