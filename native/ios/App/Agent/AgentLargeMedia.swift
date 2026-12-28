import SwiftUI
import UIKit
import XbinAgent
import XbinRenderer
import XbinTerm

/// One image large: zoomed by hand, the newer and the older beside it.
struct LargeMediaView: View {
    let media: AgentMediaModel
    @State private var at: String
    @State private var actual = false
    /// What is on the stage, and of which picture: a copy enlarged, then the picture.
    @State private var drawn: (name: String, image: UIImage)?
    /// The part of the picture that came, while it is on its way.
    @State private var part: Double?
    @State private var problem: PictureProblem?
    @State private var tries = 0
    @Environment(\.dismiss) private var dismiss
    @Environment(\.dynamicTypeSize) private var type
    @Environment(\.sessionTiles) private var on

    init(media: AgentMediaModel, start: String) {
        self.media = media
        _at = State(initialValue: start)
    }

    var body: some View {
        let list = media.drawable
        let i = list.firstIndex { $0.id == at }
        let it = i.map { list[$0] } ?? media.items.first { $0.id == at }
        let pic = it.flatMap { media.picture($0) }
        NavigationStack {
            VStack(spacing: 0) {
                stage(it, pic, turn: { d in go(d, list, i) })
                Divider()
                if let it {
                    // (at the largest text the words scroll, so the picture keeps its half)
                    if type.isAccessibilitySize {
                        ScrollView { bar(it, pic, list, i) }.frame(maxHeight: 320).background(XbinColor.surface)
                    } else {
                        bar(it, pic, list, i)
                    }
                }
            }
            .background(XbinColor.background)
            .navigationTitle(Text(verbatim: it?.name ?? ""))
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if let i, list.count > 1 {
                    ToolbarItem(placement: .topBarLeading) {
                        Text(verbatim: MediaWords.of(i + 1, list.count)).font(.footnote).foregroundStyle(XbinColor.muted).fixedSize()
                            .accessibilityIdentifier("media-place")
                    }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }.accessibilityIdentifier("media-large-done")
                }
            }
        }
        .task(id: "\(pic?.name ?? "") \(tries)") {
            guard let pic else { return }
            await show(pic, beside: i.map { n in [n + 1, n - 1].filter(list.indices.contains).compactMap { media.picture(list[$0]) } } ?? [])
        }
        #if DEBUG
        .overlay(alignment: .bottomLeading) { if PictureProbeView.on { PictureProbeView(media: media) } }
        #endif
        #if DEBUG && canImport(Darwin)
        .overlay(alignment: .topLeading) { if MemoryProbe.on { MemoryProbeView() } }
        #endif
    }

    /// The width of the copy a picture starts from when nothing of it is
    /// here; and of the better one, a second's wait on a phone's slow link,
    /// for a picture heavier than `heavy`, which takes many.
    private static let first = 512, better = 1024, heavy = 256 << 10

    /// What there is of it at once, enlarged; else a small copy of it. Then a
    /// better copy of a heavy one, then the picture itself, each in the same
    /// place (never kept decoded: one large picture at a time), the copies of
    /// those beside it meanwhile.
    private func show(_ pic: ToolImage, beside: [ToolImage]) async {
        let from = media.pictures, decoder = PictureDecoder.shared
        problem = nil
        part = nil
        if drawn?.name != pic.name { drawn = nil }
        do {
            if !from.hasWhole(pic), drawn == nil {
                var copy = from.best(pic)
                if copy == nil { copy = try? await from.copy(pic, width: Self.first) }
                if let copy, let i = try? await decoder.image(copy, side: 1024, keep: true) { drawn = (pic.name, i) }
            }
            try Task.checkCancellation()
            if !from.hasWhole(pic) { part = 0 }
            if !from.hasWhole(pic), pic.bytes > Self.heavy, let copy = try? await from.copy(pic, width: Self.better),
               let i = try? await decoder.image(copy, side: Self.better, keep: false) { drawn = (pic.name, i) }
            try Task.checkCancellation()
            let others = Task { for i in beside { _ = try? await from.copy(i, width: Self.first) } }
            defer { others.cancel() }
            let bytes = try await from.whole(pic) { if part != nil { part = $0 } }
            let i = try await decoder.image(bytes, side: PictureDecoder.largest, keep: false)
            drawn = (pic.name, i)
            part = nil
            await others.value
        } catch let p as PictureProblem {
            (problem, part) = (p, nil)
        } catch {}
    }

    private func go(_ d: Int, _ list: [MediaItem], _ i: Int?) {
        guard let i, list.indices.contains(i + d) else { return }
        actual = false
        at = list[i + d].id
    }

    @ViewBuilder private func stage(_ it: MediaItem?, _ pic: ToolImage?, turn: @escaping @MainActor (Int) -> Void) -> some View {
        let here = drawn?.name == pic?.name ? drawn?.image : nil
        ZStack {
            if let it, let pic, let here {
                let size = pic.width > 0 && pic.height > 0 ? CGSize(width: pic.width, height: pic.height) : here.size
                ZoomPicture(image: here, size: size, actual: $actual, label: MediaSpoken.item(it, pic, media.standing(it)), turn: turn)
            } else {
                Text(verbatim: problem?.words ?? MediaWords.loading).font(.callout).foregroundStyle(XbinColor.muted)
                    .accessibilityIdentifier("media-large-wait")
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
        .clipped()
        .overlay(alignment: .top) {
            if let part {
                ProgressView(value: max(0.03, part)).progressViewStyle(.linear).tint(.accentColor)
                    .accessibilityLabel(Text(verbatim: MediaWords.loading))
                    .accessibilityIdentifier("media-large-progress")
            }
        }
        .overlay(alignment: .bottom) { if let problem { failed(problem, over: here != nil) } }
    }

    /// The picture didn't come: why, over the copy that stays, and once more where that may help.
    @ViewBuilder private func failed(_ p: PictureProblem, over copy: Bool) -> some View {
        if copy || p == .unreached {
            HStack(spacing: 12) {
                if copy { Text(verbatim: p.words).font(.footnote).foregroundStyle(XbinColor.text).accessibilityIdentifier("media-large-failed") }
                if p == .unreached {
                    Button("Try again") { tries += 1 }.font(.footnote).xbinSecondary().accessibilityIdentifier("media-large-again")
                }
            }
            .padding(.horizontal, 12).padding(.vertical, 8)
            .background(XbinColor.surface, in: .xbinPlate)
            .overlay { RoundedRectangle.xbinPlate.strokeBorder(XbinColor.border, lineWidth: 1) }
            .padding(12)
        }
    }

    private func bar(_ it: MediaItem, _ pic: ToolImage?, _ list: [MediaItem], _ i: Int?) -> some View {
        VStack(alignment: .leading, spacing: 10) {
            // the buttons first: at the largest text the rest scrolls
            ViewThatFits(in: .horizontal) {
                HStack(spacing: 8) { turns(list, i, words: true); acts(it) }
                HStack(spacing: 8) { turns(list, i, words: false); acts(it) }
                VStack(alignment: .leading, spacing: 8) {
                    HStack(spacing: 8) { turns(list, i, words: false) }
                    acts(it)
                }
            }
            .font(.footnote)
            .xbinSecondary()
            FactsRow((it.tile.isEmpty ? [] : [on.label(of: it.tile)]) + (pic?.facts ?? []) + [MediaWords.readBy(MediaWords.time(it.at), it.who)]).font(.footnote).foregroundStyle(XbinColor.muted)
            StandingLabel(standing: media.standing(it)).font(.footnote).foregroundStyle(XbinColor.text)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
        .background(XbinColor.surface)
    }

    /// The newer and the older, in words where there is room.
    @ViewBuilder private func turns(_ list: [MediaItem], _ i: Int?, words: Bool) -> some View {
        if list.count > 1 {
            Button { go(-1, list, i) } label: {
                HStack(spacing: 6) {
                    Image(systemName: "chevron.left")
                    if words { Text(verbatim: MediaWords.newerImage) }
                }.frame(minWidth: 28, minHeight: 28)
            }
            .disabled((i ?? 0) <= 0)
            .keyboardShortcut(.leftArrow, modifiers: [])
            .accessibilityLabel(Text(verbatim: MediaWords.newerImage))
            .accessibilityIdentifier("media-newer")
            Button { go(1, list, i) } label: {
                HStack(spacing: 6) {
                    if words { Text(verbatim: MediaWords.olderImage) }
                    Image(systemName: "chevron.right")
                }.frame(minWidth: 28, minHeight: 28)
            }
            .disabled(i.map { $0 >= list.count - 1 } ?? true)
            .keyboardShortcut(.rightArrow, modifiers: [])
            .accessibilityLabel(Text(verbatim: MediaWords.olderImage))
            .accessibilityIdentifier("media-elder")
        }
    }

    @ViewBuilder private func acts(_ it: MediaItem) -> some View {
        Button { actual.toggle() } label: {
            // (as wide as its longer word, so nothing moves as it changes)
            ZStack {
                Text(verbatim: MediaWords.actual).opacity(actual ? 0 : 1)
                Text(verbatim: MediaWords.fit).opacity(actual ? 1 : 0)
            }.frame(minHeight: 28)
        }
        .disabled(drawn == nil)
        .accessibilityLabel(Text(verbatim: actual ? MediaWords.fit : MediaWords.actual))
        .accessibilityIdentifier("media-actual")
        Button { goTo(it) } label: { Text(verbatim: MediaWords.goTo).frame(minHeight: 28) }
            .accessibilityIdentifier("media-goto")
    }

    private func goTo(_ it: MediaItem) { media.goTo(it) }
}
