#if canImport(UIKit)
import AVKit
import SwiftUI
import XbinCore
import XbinRendererModel

/// `player` (D419): sound with its play button, a scrubber, the times and the
/// speed; film in a box of its own shape, a poster until it plays, then the
/// system's player, full screen from there. The app keeps what plays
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
                FilmView(title: title, poster: p.string("poster") ?? "", box: Self.box(p), model: model, player: player?.player, send: send)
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
                scrubber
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

    private var scrubber: some View {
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
    let send: @MainActor (PlayerModel.Event) -> Void
    @Environment(\.xbinImages) private var images
    @State private var picture: UIImage?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Color.clear
                .aspectRatio(box, contentMode: .fit)
                .overlay {
                    if let player, model.problem == nil {
                        FilmSurface(player: player)
                    } else {
                        still
                    }
                }
                .background(Color.black)
                .clipShape(.xbinPlate)
                .frame(maxHeight: 420)
            if !title.isEmpty { Text(verbatim: title).font(.subheadline.weight(.semibold)).lineLimit(2) }
        }
        .task(id: poster) {
            guard !poster.isEmpty else { picture = nil; return }
            let l = await XbinImages.load(poster, with: images)
            if !Task.isCancelled { picture = l?.image }
        }
    }

    private var still: some View {
        ZStack {
            if let picture { Image(uiImage: picture).resizable().scaledToFill() }
            VStack(spacing: 10) {
                Button { send(.toggle) } label: { PlayFace(model: model, side: 56) }
                    .buttonStyle(.plain)
                    .accessibilityLabel(Text(verbatim: model.wants ? "Loading" : "Play \(title.isEmpty ? "film" : title)"))
                    .accessibilityIdentifier("film-play")
                if let why = model.problem {
                    Text(verbatim: why).font(.footnote).foregroundStyle(XbinColor.toneText(.danger))
                        .padding(.horizontal, 8).padding(.vertical, 3)
                        .background(XbinColor.surface, in: .xbinPlate)
                }
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .overlay(alignment: .bottomTrailing) {
            if let d = model.duration {
                Text(verbatim: PlayerModel.time(d)).font(.caption).monospacedDigit().foregroundStyle(XbinColor.text)
                    .padding(.horizontal, 6).padding(.vertical, 2)
                    .background(XbinColor.surface, in: .xbinPlate)
                    .padding(8)
                    .accessibilityLabel(Text(verbatim: PlayerModel.spokenTime(d)))
            }
        }
    }
}

/// The system's player in the film's box, with its own way to full screen.
private struct FilmSurface: UIViewControllerRepresentable {
    let player: AVPlayer

    func makeUIViewController(context: Context) -> AVPlayerViewController {
        let c = AVPlayerViewController()
        c.player = player
        c.allowsPictureInPicturePlayback = false // (it stops when the tile's screen goes)
        c.speeds = PlayerModel.rates.map { AVPlaybackSpeed(rate: Float($0), localizedName: PlayerModel.rate($0)) }
        return c
    }

    func updateUIViewController(_ c: AVPlayerViewController, context: Context) {
        if c.player !== player { c.player = player }
    }
}
#endif
